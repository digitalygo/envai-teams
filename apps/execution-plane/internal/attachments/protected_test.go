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

func pdfTestDigest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func TestPrepareAcceptsProtectedTextOnlyWithAnonymize(t *testing.T) {
	data := []byte("%PDF-protected")
	digest := pdfTestDigest(data)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request Request
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": Prepared{ProjectID: request.ProjectID, APIKeyID: "key_original", Anonymize: request.Anonymize, InputID: "input", TurnID: "turn", Message: request.Message, Input: request.Message, Manifest: []Manifest{{ID: "file", Name: "report.pdf", MIME: "application/pdf", Mode: "protected_text", Revision: 1, SHA256: digest, Bytes: int64(len(data))}}, Accepted: true}})
	}))
	defer server.Close()
	client := NewClient(server.URL, "fixture-token")
	prepared, err := client.Prepare(context.Background(), Request{ProjectID: "prj_test", APIKeyID: "key_test", Message: "Read", IDs: []string{"file"}, Key: "stable", Anonymize: true})
	if err != nil || !HasProtectedText(prepared.Manifest) {
		t.Fatalf("protected with anonymize = %+v %v", prepared, err)
	}
	if _, err := client.Prepare(context.Background(), Request{ProjectID: "prj_test", APIKeyID: "key_test", Message: "Read", IDs: []string{"file"}, Key: "stable", Anonymize: false}); err == nil || err.Error() != "attachment_anonymization_unsupported" {
		t.Fatalf("protected without anonymize error = %v", err)
	}
}

func TestContentProtectedPurposeRequiresEchoedMode(t *testing.T) {
	data := []byte("%PDF-echo")
	digest := pdfTestDigest(data)
	for _, tc := range []struct {
		name      string
		mode      string
		wantError bool
	}{
		{name: "protected", mode: "protected_text", wantError: false},
		{name: "native", mode: "native", wantError: true},
		{name: "missing", mode: "", wantError: true},
		{name: "legacy", mode: "legacy", wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var got map[string]any
				if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
					t.Error(err)
					return
				}
				content, _ := got["content"].(map[string]any)
				if content["purpose"] != "protected_text" {
					t.Errorf("purpose = %v, want protected_text", content["purpose"])
				}
				if content["turn_id"] != "cmpl_1" || content["claim_token"] != "claim_1" || content["fence"] != float64(1) {
					t.Errorf("claim fields = %v, want bound turn claim", content)
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"input_id": "input", "attachment_id": "file", "original_name": "report.pdf", "mime_type": "application/pdf", "mode": tc.mode, "revision": 1, "sha256": digest, "bytes": len(data), "data_base64": base64.StdEncoding.EncodeToString(data)}})
			}))
			defer server.Close()
			client := NewClient(server.URL, "fixture-token")
			_, err := client.ProtectedContent(context.Background(), ContentRequest{ProjectID: "prj_test", APIKeyID: "key_test", WorkspaceID: "workspace", ChatID: "chat", InputID: "input", AttachmentID: "file", Revision: 1, SHA256: digest, Bytes: int64(len(data)), TurnID: "cmpl_1", ClaimToken: "claim_1", Fence: 1})
			if tc.wantError {
				if err == nil {
					t.Fatal("protected content without protected mode accepted")
				}
			} else if err != nil {
				t.Fatalf("protected content rejected: %v", err)
			}
		})
	}
}

func TestContentLegacyOmitsPurposeAndRejectsProtectedEcho(t *testing.T) {
	data := []byte("exact legacy bytes")
	digest := pdfTestDigest(data)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var got map[string]any
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Error(err)
			return
		}
		content, _ := got["content"].(map[string]any)
		if _, exists := content["purpose"]; exists {
			t.Errorf("legacy purpose leaked: %v", content["purpose"])
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"input_id": "input", "attachment_id": "file", "original_name": "notes.txt", "mime_type": "text/plain", "revision": 1, "sha256": digest, "bytes": len(data), "data_base64": base64.StdEncoding.EncodeToString(data)}})
	}))
	defer server.Close()
	client := NewClient(server.URL, "fixture-token")
	content, err := client.Content(context.Background(), ContentRequest{ProjectID: "prj_test", APIKeyID: "key_test", WorkspaceID: "workspace", ChatID: "chat", InputID: "input", AttachmentID: "file", Revision: 1, SHA256: digest, Bytes: int64(len(data))})
	if err != nil || string(content.Data) != string(data) {
		t.Fatalf("legacy content = %q %v", string(content.Data), err)
	}
	legacyServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"input_id": "input", "attachment_id": "file", "original_name": "report.pdf", "mime_type": "application/pdf", "mode": "protected_text", "revision": 1, "sha256": digest, "bytes": len(data), "data_base64": base64.StdEncoding.EncodeToString(data)}})
	}))
	defer legacyServer.Close()
	if _, err := NewClient(legacyServer.URL, "fixture-token").Content(context.Background(), ContentRequest{ProjectID: "prj_test", APIKeyID: "key_test", WorkspaceID: "workspace", ChatID: "chat", InputID: "input", AttachmentID: "file", Revision: 1, SHA256: digest, Bytes: int64(len(data))}); err == nil {
		t.Fatal("legacy request accepted protected echo")
	}
}

func TestContentRejectsInvalidPurposeBeforeNetwork(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
	}))
	defer server.Close()
	client := NewClient(server.URL, "fixture-token")
	_, err := client.Content(context.Background(), ContentRequest{ProjectID: "prj_test", APIKeyID: "key_test", WorkspaceID: "workspace", ChatID: "chat", InputID: "input", AttachmentID: "file", Revision: 1, SHA256: strings.Repeat("a", 64), Bytes: 1, Purpose: "other"})
	if err == nil || calls != 0 {
		t.Fatalf("invalid purpose error = %v calls = %d", err, calls)
	}
}

func TestNativeFilesExcludesProtectedText(t *testing.T) {
	manifest := []Manifest{{ID: "native", Mode: "native", Revision: 1, SHA256: strings.Repeat("a", 64), Bytes: 1}, {ID: "protected", Mode: "protected_text", Revision: 1, SHA256: strings.Repeat("b", 64), Bytes: 2}, {ID: "legacy", Revision: 1, SHA256: strings.Repeat("c", 64), Bytes: 3}}
	files := NativeFiles("prj_test", "key_original", "workspace", "chat", "input", manifest)
	if len(files) != 1 || files[0].AttachmentID != "native" {
		t.Fatalf("files = %+v", files)
	}
	if !HasProtectedText(manifest) || !IsProtectedTextMode(" Protected_Text ") {
		t.Fatal("protected mode helpers failed")
	}
	var failure *Error
	if _, err := NewClient("http://127.0.0.1:1", "fixture").ProtectedContent(context.Background(), ContentRequest{ProjectID: "prj_test", APIKeyID: "key_test", WorkspaceID: "workspace", ChatID: "chat", InputID: "input", AttachmentID: "file", Revision: 1, SHA256: strings.Repeat("a", 64), Bytes: 1, TurnID: "cmpl_1", ClaimToken: "claim_1", Fence: 1}); !errors.As(err, &failure) || failure.Code != "attachment_service_unavailable" {
		t.Fatalf("protected transport error = %v", err)
	}
}

func TestProtectedTextEnabledReadsOperatorFlag(t *testing.T) {
	t.Setenv("CHAT_PROTECTED_TEXT_ATTACHMENTS_ENABLED", "true")
	if !ProtectedTextEnabled() {
		t.Fatal("flag true not enabled")
	}
	t.Setenv("CHAT_PROTECTED_TEXT_ATTACHMENTS_ENABLED", "false")
	if ProtectedTextEnabled() {
		t.Fatal("flag false enabled")
	}
	t.Setenv("CHAT_PROTECTED_TEXT_ATTACHMENTS_ENABLED", "")
	if ProtectedTextEnabled() {
		t.Fatal("flag empty enabled")
	}
	if HasProtectedText(nil) || HasProtectedText([]Manifest{{ID: "a"}, {ID: "b", Mode: "native"}}) {
		t.Fatal("has protected false positive")
	}
}

func TestProtectedContentRequiresClaimBeforeNetwork(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
	}))
	defer server.Close()
	client := NewClient(server.URL, "fixture-token")
	base := ContentRequest{ProjectID: "prj_test", APIKeyID: "key_test", WorkspaceID: "workspace", ChatID: "chat", InputID: "input", AttachmentID: "file", Revision: 1, SHA256: strings.Repeat("a", 64), Bytes: 1, TurnID: "cmpl_1", ClaimToken: "claim_1", Fence: 1}
	cases := []struct {
		name   string
		mutate func(*ContentRequest)
	}{
		{name: "missing_turn", mutate: func(req *ContentRequest) { req.TurnID = "" }},
		{name: "missing_token", mutate: func(req *ContentRequest) { req.ClaimToken = "" }},
		{name: "missing_fence", mutate: func(req *ContentRequest) { req.Fence = 0 }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			request := base
			tc.mutate(&request)
			var failure *Error
			if _, err := client.ProtectedContent(context.Background(), request); !errors.As(err, &failure) || failure.Code != "attachment_protected_claim_invalid" || failure.Status != 422 {
				t.Fatalf("error = %v, want typed protected claim invalid", err)
			}
		})
	}
	if calls != 0 {
		t.Fatalf("server calls = %d, want 0", calls)
	}
}

func TestContentLegacyRejectsClaimFieldsBeforeNetwork(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
	}))
	defer server.Close()
	client := NewClient(server.URL, "fixture-token")
	var failure *Error
	_, err := client.Content(context.Background(), ContentRequest{ProjectID: "prj_test", APIKeyID: "key_test", WorkspaceID: "workspace", ChatID: "chat", InputID: "input", AttachmentID: "file", Revision: 1, SHA256: strings.Repeat("a", 64), Bytes: 1, TurnID: "cmpl_1", ClaimToken: "claim_1", Fence: 1})
	if !errors.As(err, &failure) || failure.Code != "attachment_purpose_invalid" || failure.Status != 422 {
		t.Fatalf("error = %v, want typed purpose invalid", err)
	}
	if calls != 0 {
		t.Fatalf("server calls = %d, want 0", calls)
	}
}

func TestClientUsesDirectTransportWithoutEnvironmentProxy(t *testing.T) {
	client := NewClient("http://control-plane", "fixture-token")
	transport, ok := client.HTTP.Transport.(*http.Transport)
	if !ok || transport == nil {
		t.Fatalf("transport = %T, want *http.Transport", client.HTTP.Transport)
	}
	if transport.Proxy != nil {
		t.Fatal("transport proxies environment, want direct")
	}
	if client.HTTP.CheckRedirect == nil {
		t.Fatal("redirect policy missing, want deny")
	}
}

func TestProtectedPreparePolicyErrorIsTyped(t *testing.T) {
	data := []byte("%PDF-typed")
	digest := pdfTestDigest(data)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request Request
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": Prepared{ProjectID: request.ProjectID, APIKeyID: "key_original", Anonymize: false, InputID: "input", TurnID: "turn", Message: request.Message, Input: request.Message, Manifest: []Manifest{{ID: "file", Name: "report.pdf", MIME: "application/pdf", Mode: "protected_text", Revision: 1, SHA256: digest, Bytes: int64(len(data))}}, Accepted: true}})
	}))
	defer server.Close()
	_, err := NewClient(server.URL, "fixture-token").Prepare(context.Background(), Request{ProjectID: "prj_test", APIKeyID: "key_test", Message: "Read", IDs: []string{"file"}, Key: "stable", Anonymize: false})
	var failure *Error
	if !errors.As(err, &failure) || failure.Status != 422 || failure.Code != "attachment_anonymization_unsupported" {
		t.Fatalf("error = %v, want typed 422 protected policy error", err)
	}
}
