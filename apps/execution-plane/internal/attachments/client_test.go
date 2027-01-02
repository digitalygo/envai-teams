package attachments

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
)

func TestPrepareValidatesAuthorityAndManifest(t *testing.T) {
	request := Request{ProjectID: "prj_test", APIKeyID: "key_test", WorkspaceID: "workspace", ChatID: "chat", Message: "Read", IDs: []string{"file"}, Key: "stable-key"}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fixture-token" {
			t.Error("missing internal authority")
		}
		var got Request
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Fatal(err)
		}
		if got.ProjectID != request.ProjectID || got.APIKeyID != request.APIKeyID || got.WorkspaceID != request.WorkspaceID || got.ChatID != request.ChatID || got.Key != request.Key {
			t.Fatal(got)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": Prepared{ProjectID: request.ProjectID, APIKeyID: request.APIKeyID, InputID: "input", TurnID: "turn", Message: "Read", Input: "Read complete file", Manifest: []Manifest{{ID: "file", Revision: 1, SHA256: strings.Repeat("a", 64)}}}})
	}))
	defer server.Close()
	client := NewClient(server.URL, "fixture-token")
	got, err := client.Prepare(context.Background(), request)
	if err != nil || got.Input != "Read complete file" {
		t.Fatal(got, err)
	}
}

func TestPrepareBindsStrictModelPolicyToAcceptedResponse(t *testing.T) {
	for _, echoed := range []bool{false, true} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var request Request
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Fatal(err)
			}
			if !request.StrictModel {
				t.Error("strict policy was omitted from preparation request")
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": Prepared{ProjectID: "prj_test", APIKeyID: "key_test", StrictModel: echoed, InputID: "input", TurnID: "turn", Message: "Read", Input: "Read", Accepted: true}})
		}))
		client := NewClient(server.URL, "fixture-token")
		prepared, err := client.Prepare(context.Background(), Request{ProjectID: "prj_test", APIKeyID: "key_test", StrictModel: true, Message: "Read", Key: "stable"})
		server.Close()
		if echoed {
			if err != nil || !prepared.StrictModel || !prepared.Accepted {
				t.Fatalf("matching accepted policy = %+v %v", prepared, err)
			}
		} else if err == nil || err.Error() != "attachment_model_policy_mismatch" {
			t.Fatalf("accepted policy downgrade = %+v %v", prepared, err)
		}
	}
}

func TestPrepareFailsClosedWithoutLeakingProviderBodies(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
	}{
		{"sensitive_code", 409, `{"error":{"code":"secret signed URL"}}`},
		{"empty_error", 502, `{"error":{}}`},
		{"unexpected_status", 201, `{}`},
		{"invalid_manifest", 200, `{"data":{"input_id":"i","turn_id":"t","message":"Read","prepared_input":"x","manifest":[{"attachment_id":"different","revision":0,"sha256":"z"}]}}`},
		{"pending", 409, `{"error":{"code":"attachment_not_ready","message":"secret signed URL"}}`},
		{"foreign", 404, `{"error":{"type":"not_found"}}`},
		{"invalid", 200, `not json`},
		{"incomplete", 200, `{"data":{"input_id":"i","turn_id":"t","message":"Read","prepared_input":"x","manifest":[]}}`},
		{"oversized", 200, strings.Repeat("x", (1<<20)+1)},
		{"redirect", 302, `redirect`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()
			_, err := NewClient(server.URL, "fixture-token").Prepare(context.Background(), Request{ProjectID: "prj_test", APIKeyID: "key_test", Message: "Read", IDs: []string{"file"}})
			if err == nil || strings.Contains(err.Error(), "secret") {
				t.Fatal(err)
			}
		})
	}
	_, err := NewClient("http://unused", "").Prepare(context.Background(), Request{})
	var failure *Error
	if !errors.As(err, &failure) || failure.Status != 503 {
		t.Fatal(err)
	}
}

func TestPrepareRejectsMissingRequestAttribution(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls++ }))
	defer server.Close()
	client := NewClient(server.URL, "service-token")
	for _, request := range []Request{{APIKeyID: "key_test"}, {ProjectID: "prj_test"}} {
		if _, err := client.Prepare(context.Background(), request); !errors.Is(err, ErrAttributionMismatch) {
			t.Fatalf("missing request attribution error = %v", err)
		}
	}
	if calls != 0 {
		t.Fatalf("internal service calls = %d, want 0", calls)
	}
}

func TestPrepareRejectsForeignProjectAttribution(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"data": Prepared{ProjectID: "prj_other", APIKeyID: "key_original", InputID: "input", TurnID: "turn", Message: "Read", Input: "prepared", Manifest: []Manifest{{ID: "file", Revision: 1, SHA256: strings.Repeat("a", 64)}}}})
	}))
	defer server.Close()
	request := Request{ProjectID: "prj_test", APIKeyID: "key_retry", Message: "Read", IDs: []string{"file"}}
	if _, err := NewClient(server.URL, "service-token").Prepare(context.Background(), request); !errors.Is(err, ErrAttributionMismatch) {
		t.Fatalf("foreign project attribution error = %v", err)
	}
}

func TestPreparationTransportErrorsFailClosed(t *testing.T) {
	for _, endpoint := range []string{":invalid", "http://127.0.0.1:1"} {
		_, err := NewClient(endpoint, "fixture").Prepare(context.Background(), Request{ProjectID: "prj_test", APIKeyID: "key_test"})
		if err == nil {
			t.Fatal("invalid transport accepted")
		}
	}
}

func TestRetryKeepsPersistedProjectKeyAttribution(t *testing.T) {
	request := Request{StrictModel: true, NativeTasks: true, ProjectID: "prj_test", APIKeyID: "key_retry", WorkspaceID: "wsp_test", ChatID: "cht_test", Message: "Read", IDs: []string{"file"}, Key: "same-input"}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var got Request
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Fatal(err)
		}
		if got.APIKeyID != "key_retry" || !got.StrictModel || !got.NativeTasks {
			t.Fatalf("request api_key_id = %q", got.APIKeyID)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": Prepared{StrictModel: true, NativeTasks: true, ProjectID: request.ProjectID, APIKeyID: "key_original", InputID: "input", TurnID: "turn", Message: request.Message, Input: "prepared", Manifest: []Manifest{{ID: "file", Revision: 1, SHA256: strings.Repeat("a", 64)}}}})
	}))
	defer server.Close()
	prepared, err := NewClient(server.URL, "fixture-token").Prepare(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if prepared.ProjectID != request.ProjectID || prepared.APIKeyID != "key_original" {
		t.Fatalf("retry attribution = %s/%s", prepared.ProjectID, prepared.APIKeyID)
	}
}

func TestAcceptedContentIsScopedHashedAndBounded(t *testing.T) {
	data := []byte("exact original bytes")
	sum := sha256.Sum256(data)
	digest := hex.EncodeToString(sum[:])
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("Authorization") != "Bearer fixture-token" {
			t.Error("missing internal authority")
		}
		var got map[string]any
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Fatal(err)
		}
		content, ok := got["content"].(map[string]any)
		wantDigest := digest
		if calls == 2 {
			wantDigest = strings.Repeat("a", 64)
		}
		if !ok || got["project_id"] != "prj_test" || got["api_key_id"] != "key_retry" || got["workspace_id"] != "workspace" || got["chat_id"] != "chat" || content["input_id"] != "input" || content["attachment_id"] != "file" || content["revision"] != float64(1) || content["sha256"] != wantDigest || content["bytes"] != float64(len(data)) {
			t.Fatal(got)
		}
		if _, exists := got["user_id"]; exists {
			t.Fatal("content request retained user-scoped authority", got)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"input_id": "input", "attachment_id": "file", "original_name": "notes.txt", "mime_type": "text/plain", "revision": 1, "sha256": digest, "bytes": len(data), "data_base64": base64.StdEncoding.EncodeToString(data)}})
	}))
	defer server.Close()
	client := NewClient(server.URL, "fixture-token")
	ctx := auth.WithIdentity(context.Background(), auth.Identity{ProjectID: "prj_test", KeyID: "key_retry"})
	file := NativeFile{ProjectID: "prj_test", OriginAPIKeyID: "key_revoked_original", WorkspaceID: "workspace", ChatID: "chat", InputID: "input", AttachmentID: "file", Name: "notes.txt", MIME: "text/plain", SHA256: digest, Revision: 1, Bytes: int64(len(data))}
	content, err := client.Resolve(ctx, file)
	if err != nil || string(content) != string(data) {
		t.Fatal(string(content), err)
	}
	file.SHA256 = strings.Repeat("a", 64)
	_, err = client.Resolve(ctx, file)
	var failure *Error
	if !errors.As(err, &failure) || failure.Code != "attachment_checksum_mismatch" {
		t.Fatal(err)
	}
	file.ProjectID = "prj_other"
	if _, err = client.Resolve(ctx, file); !errors.Is(err, ErrAttributionMismatch) {
		t.Fatalf("foreign project reference error = %v", err)
	}
	if calls != 2 {
		t.Fatalf("internal content calls = %d, want 2", calls)
	}
	invalidFile := file
	invalidFile.ProjectID = "prj_test"
	invalidFile.InputID = ""
	if _, err = client.Resolve(ctx, invalidFile); !errors.As(err, &failure) || failure.Code != "attachment_reference_invalid" {
		t.Fatalf("incomplete native file reference error = %v", err)
	}
	if _, err = client.Content(ctx, ContentRequest{}); !errors.Is(err, ErrAttributionMismatch) {
		t.Fatalf("incomplete current content authority error = %v", err)
	}
	validFile := NativeFile{ProjectID: "prj_test", OriginAPIKeyID: "key_original", WorkspaceID: "workspace", ChatID: "chat", InputID: "input", AttachmentID: "file", SHA256: digest, Revision: 1, Bytes: int64(len(data))}
	_, err = NewClient(server.URL, "").Resolve(ctx, validFile)
	if !errors.As(err, &failure) || failure.Status != 503 {
		t.Fatal(err)
	}
	_, err = NewClient("http://127.0.0.1:1", "fixture-token").Resolve(ctx, validFile)
	if !errors.As(err, &failure) || failure.Code != "attachment_service_unavailable" {
		t.Fatal(err)
	}
	if _, err = client.Resolve(context.Background(), validFile); !errors.Is(err, ErrAttributionMismatch) {
		t.Fatalf("missing current key attribution error = %v", err)
	}
}

func TestAcceptedContentFailsClosedOnInvalidResponses(t *testing.T) {
	data := []byte("exact")
	sum := sha256.Sum256(data)
	digest := hex.EncodeToString(sum[:])
	for _, tc := range []struct {
		name   string
		status int
		body   map[string]any
		raw    string
	}{
		{name: "invalid_json", raw: "not json"},
		{name: "service_error", status: http.StatusNotFound, body: map[string]any{"error": map[string]any{"code": "attachment_not_ready"}}},
		{name: "invalid_base64", body: map[string]any{"data": map[string]any{"input_id": "input", "attachment_id": "file", "revision": 1, "sha256": digest, "bytes": 5, "data_base64": "%%%"}}},
		{name: "wrong_length", body: map[string]any{"data": map[string]any{"input_id": "input", "attachment_id": "file", "revision": 1, "sha256": digest, "bytes": 6, "data_base64": base64.StdEncoding.EncodeToString(data)}}},
		{name: "missing_identity", body: map[string]any{"data": map[string]any{"input_id": "other", "attachment_id": "file", "revision": 1, "sha256": digest, "bytes": 5, "data_base64": base64.StdEncoding.EncodeToString(data)}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.status != 0 {
					w.WriteHeader(tc.status)
				}
				if tc.raw != "" {
					_, _ = w.Write([]byte(tc.raw))
					return
				}
				_ = json.NewEncoder(w).Encode(tc.body)
			}))
			defer server.Close()
			_, err := NewClient(server.URL, "fixture-token").Content(context.Background(), ContentRequest{ProjectID: "prj_test", APIKeyID: "key_retry", WorkspaceID: "workspace", ChatID: "chat", InputID: "input", AttachmentID: "file", Revision: 1, SHA256: digest, Bytes: 5})
			if err == nil {
				t.Fatal("invalid content accepted")
			}
		})
	}
}

func TestNativeFilesFiltersLegacyManifests(t *testing.T) {
	manifest := []Manifest{{ID: "native", Mode: "native", MIME: "text/plain", Name: "a.txt", Revision: 2, SHA256: strings.Repeat("a", 64), Bytes: 3}, {ID: "legacy", Revision: 1, SHA256: strings.Repeat("b", 64), Bytes: 4}}
	files := NativeFiles("prj_test", "key_original", "workspace", "chat", "input", manifest)
	if len(files) != 1 || files[0].ProjectID != "prj_test" || files[0].OriginAPIKeyID != "key_original" || files[0].AttachmentID != "native" || files[0].ChatID != "chat" || files[0].InputID != "input" {
		t.Fatalf("files = %+v", files)
	}
}

func TestPrepareBindsNativeTasksPolicyToAcceptedResponse(t *testing.T) {
	for _, requested := range []bool{false, true} {
		for _, echoed := range []bool{false, true} {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
					return
				}
				native, present := body["native_tasks"]
				if requested && (!present || native != true) {
					t.Error("native policy missing")
				}
				if !requested && present {
					t.Error("legacy policy must omit false for old control-plane compatibility")
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"data": Prepared{ProjectID: "prj_test", APIKeyID: "key_test", NativeTasks: echoed, InputID: "input", TurnID: "turn", Message: "Read", Input: "Read", Accepted: true}})
			}))
			prepared, err := NewClient(server.URL, "fixture-token").Prepare(context.Background(), Request{ProjectID: "prj_test", APIKeyID: "key_test", NativeTasks: requested, Message: "Read", Key: "stable"})
			server.Close()
			if requested == echoed {
				if err != nil || prepared.NativeTasks != requested || !prepared.Accepted {
					t.Fatalf("matching policy=%+v %v", prepared, err)
				}
			} else if err == nil || err.Error() != "attachment_execution_policy_mismatch" {
				t.Fatalf("mismatched policy=%+v %v", prepared, err)
			}
		}
	}
}

func TestPrepareBindsExactModelPolicyToAcceptedResponse(t *testing.T) {
	for _, echoed := range []string{"vendor/exact", "vendor/other", ""} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var request Request
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Fatal(err)
			}
			if request.Model == nil || *request.Model != "vendor/exact" {
				t.Error("exact model policy was omitted from preparation request")
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": Prepared{ProjectID: "prj_test", APIKeyID: "key_original", Model: echoed, InputID: "input", TurnID: "turn", Message: "Read", Input: "Read", Accepted: true}})
		}))
		model := "vendor/exact"
		prepared, err := NewClient(server.URL, "fixture-token").Prepare(context.Background(), Request{ProjectID: "prj_test", APIKeyID: "key_retry", Model: &model, Message: "Read", Key: "stable"})
		server.Close()
		if echoed == model {
			if err != nil || prepared.Model != model || prepared.APIKeyID != "key_original" || !prepared.Accepted {
				t.Fatalf("matching exact model=%+v %v", prepared, err)
			}
		} else if err == nil || err.Error() != "attachment_model_policy_mismatch" {
			t.Fatalf("mismatched exact model=%+v %v", prepared, err)
		}
	}
}

func TestReasoningReplayProbeUsesDedicatedReadOnlyEndpoint(t *testing.T) {
	model := "vendor/model"
	for _, tc := range []struct {
		name, body, code string
		status           int
		accepted         bool
	}{
		{"legacy_text_404", "not found", "reasoning_replay_unavailable", 404, false},
		{"legacy_json_404", `{"error":{"code":"resource_not_found"}}`, "reasoning_replay_unavailable", 404, false},
		{"new_absent", `{"error":{"code":"reasoning_replay_not_accepted"}}`, "reasoning_replay_not_accepted", 404, false},
		{"new_conflict", `{"error":{"code":"idempotency_conflict"}}`, "idempotency_conflict", 409, false},
		{"new_unaccepted", `{"data":{"accepted":false}}`, "attachment_response_invalid", 200, false},
		{"new_accepted", "", "", 200, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := make(chan string, 2)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls <- r.URL.Path
				if r.URL.Path != "/api/v1/internal/chat-attachments/replay" {
					t.Error("mutable resolve reached by read-only probe")
				}
				if r.Header.Get("Authorization") != "Bearer fixture-token" {
					t.Error("missing service authority")
				}
				var req Request
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					t.Error(err)
				}
				if !req.ReplayOnly || req.ReasoningEffort != "high" {
					t.Error("missing exact replay policy")
				}
				w.WriteHeader(tc.status)
				if tc.accepted {
					_ = json.NewEncoder(w).Encode(map[string]any{"data": Prepared{ProjectID: "prj_test", APIKeyID: "key_test", InputID: "input", TurnID: "turn", Message: "Read", Input: "Read", Accepted: true, Model: model, ReasoningEffort: "high", Manifest: []Manifest{}}})
				} else {
					_, _ = w.Write([]byte(tc.body))
				}
			}))
			defer server.Close()
			client := NewClient(server.URL, "fixture-token")
			got, err := client.Prepare(context.Background(), Request{ProjectID: "prj_test", APIKeyID: "key_test", WorkspaceID: "workspace", ChatID: "chat", Key: "stable", Message: "Read", Model: &model, ReasoningEffort: "high", ReplayOnly: true})
			if tc.accepted {
				if err != nil || !got.Accepted {
					t.Fatalf("valid replay: %+v %v", got, err)
				}
			} else if err == nil || err.Error() != tc.code {
				t.Fatalf("unexpected failure %v, want %s", err, tc.code)
			}
			if len(calls) != 1 || <-calls != "/api/v1/internal/chat-attachments/replay" {
				t.Fatal("unexpected replay calls")
			}
		})
	}
}

func TestPreparePreservesClientTurnMessageBytes(t *testing.T) {
	const message = " \t\nClient message.\r\n "
	digest := strings.Repeat("a", 64)
	model := "vendor/model"
	for _, tc := range []struct {
		name, echoedMessage, echoedInput string
		valid                            bool
	}{
		{"exact", message, message, true},
		{"trimmed_message", strings.TrimSpace(message), message, false},
		{"trimmed_input", message, strings.TrimSpace(message), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req Request
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Message != message || req.ClientTurnContextDigest != digest {
					t.Errorf("request changed: %+v %v", req, err)
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"data": Prepared{ProjectID: "prj_test", APIKeyID: "key_test", InputID: "input", TurnID: "turn", Model: model, Message: tc.echoedMessage, Input: tc.echoedInput, ClientTurnContextDigest: digest, Manifest: []Manifest{}}})
			}))
			defer server.Close()
			result, err := NewClient(server.URL, "fixture-token").Prepare(context.Background(), Request{ProjectID: "prj_test", APIKeyID: "key_test", Model: &model, Message: message, Key: "stable", ClientTurnContextDigest: digest})
			if tc.valid {
				if err != nil || result.Message != message || result.Input != message {
					t.Fatalf("exact bytes not preserved: %+v %v", result, err)
				}
			} else if err == nil || err.Error() != "attachment_response_invalid" {
				t.Fatalf("modified bytes accepted: %+v %v", result, err)
			}
		})
	}
}

func TestPrepareLargeClientOwnedSummaryResponseBudget(t *testing.T) {
	model := "vendor/model"
	digest := strings.Repeat("a", 64)
	message := strings.Repeat("summary line\n", 50_000)
	req := Request{ProjectID: "prj_test", APIKeyID: "key_test", Model: &model, Message: message, Key: "stable", ContextSummary: true, ClientTurnContextDigest: digest}
	for _, tc := range []struct {
		name      string
		modify    func(*Request)
		oversized bool
		expected  string
	}{
		{"client_owned", nil, false, ""},
		{"over_budget", nil, true, "attachment_response_incomplete"},
		{"legacy", func(r *Request) { r.ClientTurnContextDigest = "" }, false, "attachment_response_incomplete"},
		{"anonymize", func(r *Request) { r.Anonymize = true }, false, "attachment_response_incomplete"},
		{"native_tasks", func(r *Request) { r.NativeTasks = true }, false, "attachment_response_incomplete"},
		{"attachments", func(r *Request) { r.IDs = []string{"file"} }, false, "attachment_response_incomplete"},
		{"no_model", func(r *Request) { r.Model = nil }, false, "attachment_response_incomplete"},
		{"invalid_digest", func(r *Request) { r.ClientTurnContextDigest = strings.Repeat("z", 64) }, false, "attachment_response_incomplete"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := req
			if tc.modify != nil {
				tc.modify(&request)
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.oversized {
					_, _ = w.Write([]byte(strings.Repeat("x", int(prepareResponseLimit(request))+1)))
					return
				}
				var echoed Request
				if err := json.NewDecoder(r.Body).Decode(&echoed); err != nil || echoed.Message != message {
					t.Errorf("large message changed: %v", err)
				}
				response := map[string]any{"data": Prepared{ProjectID: "prj_test", APIKeyID: "key_test", InputID: "input", TurnID: "turn", ContextSummary: true, Model: model, Message: message, Input: message, ClientTurnContextDigest: request.ClientTurnContextDigest, Manifest: []Manifest{}}}
				encoded, err := json.Marshal(response)
				if err != nil || len(encoded) <= maxPrepareResponseBytes {
					t.Errorf("fixture must exceed old limit: %d %v", len(encoded), err)
				}
				_, _ = w.Write(encoded)
			}))
			defer srv.Close()
			result, err := NewClient(srv.URL, "fixture-token").Prepare(context.Background(), request)
			if tc.expected == "" {
				if err != nil || result.Input != message || result.Message != message {
					t.Fatalf("large exact echo failed: %v", err)
				}
			} else if err == nil || err.Error() != tc.expected {
				t.Fatalf("expected %s, got %v", tc.expected, err)
			}
		})
	}
	for _, m := range []string{
		strings.Repeat("é", maxClientTurnMessageBytes/2),
		strings.Repeat("\x01", maxClientTurnMessageBytes),
		strings.Repeat("😀", maxClientTurnMessageBytes/4),
	} {
		request := req
		request.Message = m
		if limit := prepareResponseLimit(request); limit != maxClientTurnPrepareResponseBytes {
			t.Errorf("unexpected capped budget %d", limit)
		}
	}
	request := req
	request.Message = "short"
	if limit := prepareResponseLimit(request); limit != maxPrepareResponseBytes {
		t.Errorf("unexpected short-message budget %d", limit)
	}
}
