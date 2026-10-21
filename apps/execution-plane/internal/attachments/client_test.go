package attachments

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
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
