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
)

func TestPrepareValidatesAuthorityAndManifest(t *testing.T) {
	request := Request{UserID: "user", WorkspaceID: "workspace", ChatID: "chat", Message: "Read", IDs: []string{"file"}, Key: "stable-key"}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fixture-token" {
			t.Error("missing internal authority")
		}
		var got Request
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Fatal(err)
		}
		if got.UserID != request.UserID || got.WorkspaceID != request.WorkspaceID || got.ChatID != request.ChatID || got.Key != request.Key {
			t.Fatal(got)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": Prepared{InputID: "input", TurnID: "turn", Message: "Read", Input: "Read complete file", Manifest: []Manifest{{ID: "file", Revision: 1, SHA256: strings.Repeat("a", 64)}}}})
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
			_ = json.NewEncoder(w).Encode(map[string]any{"data": Prepared{StrictModel: echoed, InputID: "input", TurnID: "turn", Message: "Read", Input: "Read", Accepted: true}})
		}))
		client := NewClient(server.URL, "fixture-token")
		prepared, err := client.Prepare(context.Background(), Request{StrictModel: true, Message: "Read", Key: "stable"})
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
			_, err := NewClient(server.URL, "fixture-token").Prepare(context.Background(), Request{Message: "Read", IDs: []string{"file"}})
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

func TestPreparationTransportErrorsFailClosed(t *testing.T) {
	for _, endpoint := range []string{":invalid", "http://127.0.0.1:1"} {
		_, err := NewClient(endpoint, "fixture").Prepare(context.Background(), Request{})
		if err == nil {
			t.Fatal("invalid transport accepted")
		}
	}
}

func TestAcceptedContentIsScopedHashedAndBounded(t *testing.T) {
	data := []byte("exact original bytes")
	sum := sha256.Sum256(data)
	digest := hex.EncodeToString(sum[:])
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fixture-token" {
			t.Error("missing internal authority")
		}
		var got map[string]any
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Fatal(err)
		}
		content, ok := got["content"].(map[string]any)
		if !ok || got["chat_id"] != "chat" || content["input_id"] != "input" || content["attachment_id"] != "file" {
			t.Fatal(got)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"input_id": "input", "attachment_id": "file", "original_name": "notes.txt", "mime_type": "text/plain", "revision": 1, "sha256": digest, "bytes": len(data), "data_base64": base64.StdEncoding.EncodeToString(data)}})
	}))
	defer server.Close()
	client := NewClient(server.URL, "fixture-token")
	content, err := client.Resolve(context.Background(), NativeFile{UserID: "user", WorkspaceID: "workspace", ChatID: "chat", InputID: "input", AttachmentID: "file", Name: "notes.txt", MIME: "text/plain", SHA256: digest, Revision: 1, Bytes: int64(len(data))})
	if err != nil || string(content) != string(data) {
		t.Fatal(string(content), err)
	}
	_, err = client.Resolve(context.Background(), NativeFile{UserID: "user", WorkspaceID: "workspace", ChatID: "chat", InputID: "input", AttachmentID: "file", SHA256: strings.Repeat("a", 64), Revision: 1, Bytes: int64(len(data))})
	var failure *Error
	if !errors.As(err, &failure) || failure.Code != "attachment_checksum_mismatch" {
		t.Fatal(err)
	}
	_, err = NewClient(server.URL, "").Resolve(context.Background(), NativeFile{})
	if !errors.As(err, &failure) || failure.Status != 503 {
		t.Fatal(err)
	}
}

func TestAcceptedContentFailsClosedOnInvalidResponses(t *testing.T) {
	data := []byte("exact")
	sum := sha256.Sum256(data)
	digest := hex.EncodeToString(sum[:])
	for _, tc := range []struct {
		name string
		body map[string]any
	}{
		{"invalid_base64", map[string]any{"data": map[string]any{"input_id": "input", "attachment_id": "file", "revision": 1, "sha256": digest, "bytes": 5, "data_base64": "%%%"}}},
		{"wrong_length", map[string]any{"data": map[string]any{"input_id": "input", "attachment_id": "file", "revision": 1, "sha256": digest, "bytes": 6, "data_base64": base64.StdEncoding.EncodeToString(data)}}},
		{"missing_identity", map[string]any{"data": map[string]any{"input_id": "other", "attachment_id": "file", "revision": 1, "sha256": digest, "bytes": 5, "data_base64": base64.StdEncoding.EncodeToString(data)}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_ = json.NewEncoder(w).Encode(tc.body)
			}))
			defer server.Close()
			_, err := NewClient(server.URL, "fixture-token").Content(context.Background(), ContentRequest{UserID: "user", WorkspaceID: "workspace", ChatID: "chat", InputID: "input", AttachmentID: "file", Revision: 1, SHA256: digest, Bytes: 5})
			if err == nil {
				t.Fatal("invalid content accepted")
			}
		})
	}
}

func TestNativeFilesFiltersLegacyManifests(t *testing.T) {
	manifest := []Manifest{{ID: "native", Mode: "native", MIME: "text/plain", Name: "a.txt", Revision: 2, SHA256: strings.Repeat("a", 64), Bytes: 3}, {ID: "legacy", Revision: 1, SHA256: strings.Repeat("b", 64), Bytes: 4}}
	files := NativeFiles("user", "workspace", "chat", "input", manifest)
	if len(files) != 1 || files[0].AttachmentID != "native" || files[0].ChatID != "chat" || files[0].InputID != "input" {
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
				_ = json.NewEncoder(w).Encode(map[string]any{"data": Prepared{NativeTasks: echoed, InputID: "input", TurnID: "turn", Message: "Read", Input: "Read", Accepted: true}})
			}))
			prepared, err := NewClient(server.URL, "fixture-token").Prepare(context.Background(), Request{NativeTasks: requested, Message: "Read", Key: "stable"})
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
