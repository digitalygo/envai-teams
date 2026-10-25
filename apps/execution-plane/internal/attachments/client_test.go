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
	request := Request{ProjectID: "prj_test", APIKeyID: "key_retry", WorkspaceID: "wsp_test", ChatID: "cht_test", Message: "Read", IDs: []string{"file"}, Key: "same-input"}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var got Request
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Fatal(err)
		}
		if got.APIKeyID != "key_retry" {
			t.Fatalf("request api_key_id = %q", got.APIKeyID)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": Prepared{ProjectID: request.ProjectID, APIKeyID: "key_original", InputID: "input", TurnID: "turn", Message: request.Message, Input: "prepared", Manifest: []Manifest{{ID: "file", Revision: 1, SHA256: strings.Repeat("a", 64)}}}})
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
