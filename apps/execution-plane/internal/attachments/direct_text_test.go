package attachments

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestValidateDirectText(t *testing.T) {
	cases := []struct {
		name    string
		data    []byte
		want    string
		wantErr bool
	}{
		{name: "plain", data: []byte("hello world"), want: "hello world"},
		{name: "bom_crlf_cr", data: append([]byte{0xEF, 0xBB, 0xBF}, []byte("a\r\nb\rc\n")...), want: "a\nb\nc\n"},
		{name: "unicode_100k", data: []byte(strings.Repeat("é", 100000)), want: strings.Repeat("é", 100000)},
		{name: "empty", data: []byte{}, wantErr: true},
		{name: "only_whitespace", data: []byte(" \t\r\n"), wantErr: true},
		{name: "only_bom", data: []byte{0xEF, 0xBB, 0xBF}, wantErr: true},
		{name: "nul", data: []byte{'a', 0, 'b'}, wantErr: true},
		{name: "invalid_utf8", data: []byte{'a', 0xFF, 'b'}, wantErr: true},
		{name: "control", data: []byte{'a', 0x07, 'b'}, wantErr: true},
		{name: "too_many_chars", data: []byte(strings.Repeat("a", 100001)), wantErr: true},
		{name: "too_many_raw_bytes", data: []byte(strings.Repeat("a", MaxDirectTextRawBytes+1)), wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ValidateDirectText(tc.data)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("ValidateDirectText(%q) = %q, want error", tc.data, got)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("ValidateDirectText = %q, %v; want %q", got, err, tc.want)
			}
		})
	}
}

func TestDirectTextManifestHelpers(t *testing.T) {
	manifest := []Manifest{{Mode: "ocr_text"}, {Mode: " Direct_Text "}}
	if !HasDirectText(manifest) || !AllOCROrDirectText(manifest) {
		t.Fatal("mixed direct and ocr manifest not recognized")
	}
	if AllOCROrDirectText([]Manifest{{Mode: "native"}}) {
		t.Fatal("native manifest must not satisfy ocr-or-direct")
	}
}

func directPrepareServer(t *testing.T, mode string, supported *bool) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request Request
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
		}
		if supported != nil && request.DirectTextSupported != *supported {
			t.Errorf("direct_text_supported = %v, want %v", request.DirectTextSupported, *supported)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": Prepared{
			ProjectID: request.ProjectID, APIKeyID: request.APIKeyID, Anonymize: request.Anonymize,
			InputID: "input", TurnID: "turn", Message: request.Message, Input: "Read",
			Manifest: []Manifest{{ID: "file", Name: "protected.txt", MIME: "text/plain", Mode: mode, Revision: 1, SHA256: strings.Repeat("a", 64), Bytes: 5}},
		}})
	}))
}

func TestPrepareDirectTextNegotiation(t *testing.T) {
	t.Setenv("CHAT_ATTACHMENTS_ENABLED", "true")
	base := Request{ProjectID: "prj_test", APIKeyID: "key_test", WorkspaceID: "ws", ChatID: "chat", Message: "Read", IDs: []string{"file"}, Key: "k", Anonymize: true}

	t.Run("enabled_with_hint", func(t *testing.T) {
		t.Setenv("CHAT_ATTACHMENTS_DIRECT_TEXT_ENABLED", "true")
		hint := true
		server := directPrepareServer(t, ModeDirectText, &hint)
		defer server.Close()
		request := base
		request.DirectTextSupported = true
		if _, err := NewClient(server.URL, "tok").Prepare(context.Background(), request); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("enabled_without_hint_fails_closed", func(t *testing.T) {
		t.Setenv("CHAT_ATTACHMENTS_DIRECT_TEXT_ENABLED", "true")
		hint := false
		server := directPrepareServer(t, ModeDirectText, &hint)
		defer server.Close()
		if _, err := NewClient(server.URL, "tok").Prepare(context.Background(), base); err == nil || err.Error() != "attachment_direct_text_unavailable" {
			t.Fatalf("err = %v, want attachment_direct_text_unavailable", err)
		}
	})
	t.Run("disabled_flag_fails_closed", func(t *testing.T) {
		t.Setenv("CHAT_ATTACHMENTS_DIRECT_TEXT_ENABLED", "false")
		server := directPrepareServer(t, ModeDirectText, nil)
		defer server.Close()
		request := base
		request.DirectTextSupported = true
		if _, err := NewClient(server.URL, "tok").Prepare(context.Background(), request); err == nil || err.Error() != "attachment_direct_text_unavailable" {
			t.Fatalf("err = %v, want attachment_direct_text_unavailable", err)
		}
	})
	t.Run("direct_requires_anonymize", func(t *testing.T) {
		t.Setenv("CHAT_ATTACHMENTS_DIRECT_TEXT_ENABLED", "true")
		server := directPrepareServer(t, ModeDirectText, nil)
		defer server.Close()
		request := base
		request.Anonymize = false
		if _, err := NewClient(server.URL, "tok").Prepare(context.Background(), request); err == nil || err.Error() != "attachment_anonymization_unsupported" {
			t.Fatalf("err = %v, want attachment_anonymization_unsupported", err)
		}
	})
}

func TestDirectTextPrepareRejectsUnknownManifestModes(t *testing.T) {
	t.Setenv("CHAT_ATTACHMENTS_ENABLED", "true")
	t.Setenv("CHAT_ATTACHMENTS_DIRECT_TEXT_ENABLED", "true")
	t.Setenv("CHAT_PROTECTED_OCR_ATTACHMENTS_ENABLED", "false")
	base := Request{ProjectID: "prj_test", APIKeyID: "key_test", WorkspaceID: "ws", ChatID: "chat", Message: "Read", IDs: []string{"file"}, Key: "k", Anonymize: true, DirectTextSupported: true}
	for _, mode := range []string{"bogus", " Direct_Text ", "OCR_TEXT", "protected-text"} {
		server := directPrepareServer(t, mode, nil)
		_, err := NewClient(server.URL, "tok").Prepare(context.Background(), base)
		server.Close()
		if err == nil || err.Error() != "attachment_manifest_invalid" {
			t.Fatalf("mode %q err = %v, want attachment_manifest_invalid", mode, err)
		}
	}
	server := directPrepareServer(t, "", nil)
	defer server.Close()
	if _, err := NewClient(server.URL, "tok").Prepare(context.Background(), base); err != nil {
		t.Fatalf("omitted legacy mode err = %v, want success", err)
	}
}

func TestPrepareUnknownManifestModeProtectedOCRPrecedence(t *testing.T) {
	t.Setenv("CHAT_ATTACHMENTS_ENABLED", "true")
	t.Setenv("CHAT_PROTECTED_OCR_ATTACHMENTS_ENABLED", "true")
	for _, tc := range []struct {
		mode      string
		anonymize bool
		wantCode  string
	}{
		{mode: "projected", anonymize: true, wantCode: "attachment_ocr_unavailable"},
		{mode: "bogus", anonymize: true, wantCode: "attachment_ocr_unavailable"},
		{mode: "OCR_TEXT", anonymize: true, wantCode: "attachment_ocr_unavailable"},
		{mode: "projected", wantCode: "attachment_manifest_invalid"},
	} {
		server := directPrepareServer(t, tc.mode, nil)
		request := Request{ProjectID: "prj_test", APIKeyID: "key_test", Message: "Read", IDs: []string{"file"}, Key: "stable", Anonymize: tc.anonymize}
		_, err := NewClient(server.URL, "fixture-token").Prepare(context.Background(), request)
		server.Close()
		var failure *Error
		if !errors.As(err, &failure) || failure.Status != http.StatusServiceUnavailable || failure.Code != tc.wantCode {
			t.Errorf("mode %q with anonymize=%t: error=%+v, want 503 %s", tc.mode, tc.anonymize, failure, tc.wantCode)
		}
	}
}

func TestDirectTextNativeContentResponseModeShape(t *testing.T) {
	raw := []byte("hello")
	sum := sha256.Sum256(raw)
	digest := hex.EncodeToString(sum[:])
	for _, mode := range []string{"native", "bogus", "ocr_text", "protected_text", "direct_text", " Native "} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{
				"input_id": "input", "attachment_id": "file", "original_name": "notes.txt", "mime_type": "text/plain",
				"mode": mode, "revision": 1, "sha256": digest, "bytes": len(raw),
				"data_base64": base64.StdEncoding.EncodeToString(raw),
			}})
		}))
		_, err := NewClient(server.URL, "tok").Content(context.Background(), ContentRequest{ProjectID: "prj_test", APIKeyID: "key_test", WorkspaceID: "ws", ChatID: "chat", InputID: "input", AttachmentID: "file", Revision: 1, SHA256: digest, Bytes: int64(len(raw))})
		server.Close()
		if err == nil || err.Error() != "attachment_response_invalid" {
			t.Fatalf("native mode %q err = %v, want attachment_response_invalid", mode, err)
		}
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{
			"input_id": "input", "attachment_id": "file", "original_name": "notes.txt", "mime_type": "text/plain",
			"revision": 1, "sha256": digest, "bytes": len(raw),
			"data_base64": base64.StdEncoding.EncodeToString(raw),
		}})
	}))
	defer server.Close()
	if _, err := NewClient(server.URL, "tok").Content(context.Background(), ContentRequest{ProjectID: "prj_test", APIKeyID: "key_test", WorkspaceID: "ws", ChatID: "chat", InputID: "input", AttachmentID: "file", Revision: 1, SHA256: digest, Bytes: int64(len(raw))}); err != nil {
		t.Fatalf("omitted native mode err = %v, want success", err)
	}
}

func TestDirectContentPurposeBinding(t *testing.T) {
	t.Setenv("CHAT_ATTACHMENTS_ENABLED", "true")
	raw := append([]byte{0xEF, 0xBB, 0xBF}, []byte("hello\r\nworld")...)
	sum := sha256.Sum256(raw)
	digest := hex.EncodeToString(sum[:])
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			Content struct {
				Purpose string `json:"purpose"`
			} `json:"content"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
		}
		if payload.Content.Purpose != PurposeDirectText {
			t.Errorf("purpose = %q, want direct_text", payload.Content.Purpose)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{
			"input_id": "input", "attachment_id": "file", "original_name": "protected.txt", "mime_type": "text/plain",
			"mode": ModeDirectText, "revision": 1, "sha256": digest, "bytes": len(raw),
			"data_base64": base64.StdEncoding.EncodeToString(raw),
		}})
	}))
	defer server.Close()
	request := ContentRequest{ProjectID: "prj_test", APIKeyID: "key_test", WorkspaceID: "ws", ChatID: "chat", InputID: "input", AttachmentID: "file", Revision: 1, SHA256: digest, Bytes: int64(len(raw)), TurnID: "turn", ClaimToken: "claim", Fence: 1}
	content, err := NewClient(server.URL, "tok").DirectContent(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	text, err := ValidateDirectText(content.Data)
	if err != nil || text != "hello\nworld" {
		t.Fatalf("text = %q, %v", text, err)
	}
	if _, err := NewClient(server.URL, "tok").DirectContent(context.Background(), ContentRequest{ProjectID: "prj_test", APIKeyID: "key_test", WorkspaceID: "ws", ChatID: "chat", InputID: "input", AttachmentID: "file", Revision: 1, SHA256: digest, Bytes: int64(len(raw))}); err == nil {
		t.Fatal("missing claim binding must fail")
	}
}

func rawModePrepareServer(t *testing.T, modeFragment string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, `{"data":{"project_id":"prj_test","api_key_id":"key_test","anonymize":true,"input_id":"input","turn_id":"turn","message":"Read","prepared_input":"Read","accepted":true,"manifest":[{"attachment_id":"file","original_name":"protected.txt","mime_type":"text/plain",%s"revision":1,"sha256":"%s","bytes":5,"conversion":{"status":"completed"}}]}}`, modeFragment, strings.Repeat("a", 64))
	}))
}

func TestPrepareExplicitEmptyAndNullManifestModeRejected(t *testing.T) {
	t.Setenv("CHAT_ATTACHMENTS_ENABLED", "true")
	t.Setenv("CHAT_PROTECTED_OCR_ATTACHMENTS_ENABLED", "false")
	t.Setenv("CHAT_ATTACHMENTS_DIRECT_TEXT_ENABLED", "true")
	base := Request{ProjectID: "prj_test", APIKeyID: "key_test", Message: "Read", IDs: []string{"file"}, Key: "k", Anonymize: true, DirectTextSupported: true}
	for _, tc := range []struct {
		name         string
		modeFragment string
		wantCode     string
	}{
		{name: "omitted_legacy", modeFragment: "", wantCode: ""},
		{name: "explicit_empty", modeFragment: `"mode":"",`, wantCode: "attachment_manifest_invalid"},
		{name: "explicit_null", modeFragment: `"mode":null,`, wantCode: "attachment_manifest_invalid"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := rawModePrepareServer(t, tc.modeFragment)
			defer server.Close()
			_, err := NewClient(server.URL, "tok").Prepare(context.Background(), base)
			if tc.wantCode == "" {
				if err != nil {
					t.Fatalf("omitted legacy mode err = %v, want success", err)
				}
				return
			}
			var failure *Error
			if !errors.As(err, &failure) || failure.Code != tc.wantCode {
				t.Fatalf("err = %v, want %s", err, tc.wantCode)
			}
		})
	}
}

func TestPrepareExplicitEmptyAndNullManifestModeKeepsOCRPrecedence(t *testing.T) {
	t.Setenv("CHAT_ATTACHMENTS_ENABLED", "true")
	t.Setenv("CHAT_PROTECTED_OCR_ATTACHMENTS_ENABLED", "true")
	base := Request{ProjectID: "prj_test", APIKeyID: "key_test", Message: "Read", IDs: []string{"file"}, Key: "k", Anonymize: true}
	for _, modeFragment := range []string{`"mode":"",`, `"mode":null,`} {
		server := rawModePrepareServer(t, modeFragment)
		_, err := NewClient(server.URL, "tok").Prepare(context.Background(), base)
		server.Close()
		var failure *Error
		if !errors.As(err, &failure) || failure.Status != http.StatusServiceUnavailable || failure.Code != "attachment_ocr_unavailable" {
			t.Fatalf("mode fragment %q err = %+v, want 503 attachment_ocr_unavailable", modeFragment, err)
		}
	}
}

func rawModeContentServer(t *testing.T, modeFragment string, digest string, encoded string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, `{"data":{"input_id":"input","attachment_id":"file","original_name":"notes.txt","mime_type":"text/plain",%s"revision":1,"sha256":"%s","bytes":5,"data_base64":"%s"}}`, modeFragment, digest, encoded)
	}))
}

func TestContentModePresenceIsExact(t *testing.T) {
	raw := []byte("hello")
	sum := sha256.Sum256(raw)
	digest := hex.EncodeToString(sum[:])
	encoded := base64.StdEncoding.EncodeToString(raw)
	nativeRequest := ContentRequest{ProjectID: "prj_test", APIKeyID: "key_test", WorkspaceID: "ws", ChatID: "chat", InputID: "input", AttachmentID: "file", Revision: 1, SHA256: digest, Bytes: int64(len(raw))}
	for _, tc := range []struct {
		name         string
		modeFragment string
		wantError    bool
	}{
		{name: "omitted", modeFragment: "", wantError: false},
		{name: "explicit_empty", modeFragment: `"mode":"",`, wantError: true},
		{name: "explicit_null", modeFragment: `"mode":null,`, wantError: true},
		{name: "explicit_native", modeFragment: `"mode":"native",`, wantError: true},
	} {
		t.Run("native_"+tc.name, func(t *testing.T) {
			server := rawModeContentServer(t, tc.modeFragment, digest, encoded)
			defer server.Close()
			_, err := NewClient(server.URL, "tok").Content(context.Background(), nativeRequest)
			if tc.wantError && (err == nil || err.Error() != "attachment_response_invalid") {
				t.Fatalf("err = %v, want attachment_response_invalid", err)
			}
			if !tc.wantError && err != nil {
				t.Fatalf("err = %v, want success", err)
			}
		})
	}
	protectedRequest := nativeRequest
	protectedRequest.TurnID = "turn"
	protectedRequest.ClaimToken = "claim"
	protectedRequest.Fence = 1
	for _, tc := range []struct {
		name         string
		modeFragment string
		wantError    bool
		useDirect    bool
	}{
		{name: "protected_trimmed", modeFragment: `"mode":" protected_text ",`, wantError: true},
		{name: "protected_case", modeFragment: `"mode":"Protected_Text",`, wantError: true},
		{name: "protected_exact", modeFragment: `"mode":"protected_text",`, wantError: false},
		{name: "direct_case", modeFragment: `"mode":"DIRECT_TEXT",`, wantError: true, useDirect: true},
		{name: "direct_null", modeFragment: `"mode":null,`, wantError: true, useDirect: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := rawModeContentServer(t, tc.modeFragment, digest, encoded)
			defer server.Close()
			var err error
			if tc.useDirect {
				_, err = NewClient(server.URL, "tok").DirectContent(context.Background(), protectedRequest)
			} else {
				_, err = NewClient(server.URL, "tok").ProtectedContent(context.Background(), protectedRequest)
			}
			if tc.wantError && (err == nil || err.Error() != "attachment_response_invalid") {
				t.Fatalf("err = %v, want attachment_response_invalid", err)
			}
			if !tc.wantError && err != nil {
				t.Fatalf("err = %v, want success", err)
			}
		})
	}
}
