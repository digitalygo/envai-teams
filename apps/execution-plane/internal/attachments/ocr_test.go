package attachments

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func ocrRequest() ContentRequest {
	return ContentRequest{ProjectID: "prj_test", APIKeyID: "key_test", WorkspaceID: "workspace", ChatID: "chat", InputID: "input", AttachmentID: "file", Revision: 3, SHA256: strings.Repeat("a", 64), Bytes: 2048, TurnID: "cmpl_1", ClaimToken: "claim_1", Fence: 2}
}

func ocrResponse(status string, mutate func(map[string]any)) map[string]any {
	data := map[string]any{
		"status":        status,
		"input_id":      "input",
		"attachment_id": "file",
		"revision":      3,
		"sha256":        strings.Repeat("a", 64),
		"bytes":         2048,
		"turn_id":       "cmpl_1",
	}
	if status == "ready" {
		data["text"] = "Contact Alice Smith at alice@example.test or 4155550123"
	}
	if mutate != nil {
		mutate(data)
	}
	return map[string]any{"data": data}
}

func ocrServer(t *testing.T, handler func(http.ResponseWriter, *http.Request)) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(handler))
	t.Cleanup(server.Close)
	return server
}

func TestOCRContentSendsPurposeAndAcceptedTurnClaim(t *testing.T) {
	var seen map[string]any
	server := ocrServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fixture-token" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		if err := json.NewDecoder(r.Body).Decode(&seen); err != nil {
			t.Error(err)
			return
		}
		_ = json.NewEncoder(w).Encode(ocrResponse("ready", nil))
	})
	client := NewClient(server.URL, "fixture-token")
	result, err := client.OCRContent(context.Background(), ocrRequest())
	if err != nil {
		t.Fatalf("ready resolve error = %v", err)
	}
	if result.Status != OCRStatusReady || result.Text == "" || result.TurnID != "cmpl_1" || result.Revision != 3 || result.Bytes != 2048 {
		t.Fatalf("result = %+v", result)
	}
	if seen["project_id"] != "prj_test" || seen["api_key_id"] != "key_test" || seen["workspace_id"] != "workspace" || seen["chat_id"] != "chat" {
		t.Fatalf("scope = %v", seen)
	}
	content, _ := seen["content"].(map[string]any)
	if content["purpose"] != PurposeOCRText || content["turn_id"] != "cmpl_1" || content["claim_token"] != "claim_1" || content["fence"] != float64(2) {
		t.Fatalf("content = %v", content)
	}
	if _, exists := content["data_base64"]; exists {
		t.Fatalf("binary payload requested: %v", content)
	}
}

func TestOCRContentAcceptsOnlyExactTypedStatuses(t *testing.T) {
	for _, tc := range []struct {
		name    string
		mutate  func(map[string]any)
		code    string
		wantErr bool
	}{
		{name: "pending", mutate: nil, wantErr: false},
		{name: "failed", mutate: nil, wantErr: false},
		{name: "unknown_status", mutate: func(data map[string]any) { data["status"] = "queued" }, code: "attachment_ocr_response_invalid", wantErr: true},
		{name: "missing_status", mutate: func(data map[string]any) { delete(data, "status") }, code: "attachment_ocr_response_invalid", wantErr: true},
		{name: "text_on_pending", mutate: func(data map[string]any) { data["status"] = "pending"; data["text"] = "leak" }, code: "attachment_ocr_response_invalid", wantErr: true},
		{name: "text_on_failed", mutate: func(data map[string]any) { data["status"] = "failed"; data["text"] = "leak" }, code: "attachment_ocr_response_invalid", wantErr: true},
		{name: "null_text_on_failed", mutate: func(data map[string]any) { data["status"] = "failed"; data["text"] = nil }, code: "attachment_ocr_response_invalid", wantErr: true},
		{name: "null_ready_text", mutate: func(data map[string]any) { data["text"] = nil }, code: "attachment_ocr_response_invalid", wantErr: true},
		{name: "null_bytes", mutate: func(data map[string]any) { data["bytes"] = nil }, code: "attachment_ocr_identity_mismatch", wantErr: true},
		{name: "ready_without_text", mutate: func(data map[string]any) { delete(data, "text") }, code: "attachment_ocr_response_invalid", wantErr: true},
		{name: "ready_blank_text", mutate: func(data map[string]any) { data["text"] = "   " }, code: "attachment_ocr_response_invalid", wantErr: true},
		{name: "ready_oversized_text", mutate: func(data map[string]any) { data["text"] = strings.Repeat("a", MaxOCRTextBytes+1) }, code: "attachment_ocr_response_invalid", wantErr: true},
		{name: "unknown_field", mutate: func(data map[string]any) { data["data_base64"] = "AAAA" }, code: "attachment_ocr_response_invalid", wantErr: true},
		{name: "wrong_input", mutate: func(data map[string]any) { data["input_id"] = "other" }, code: "attachment_ocr_identity_mismatch", wantErr: true},
		{name: "wrong_attachment", mutate: func(data map[string]any) { data["attachment_id"] = "other" }, code: "attachment_ocr_identity_mismatch", wantErr: true},
		{name: "wrong_revision", mutate: func(data map[string]any) { data["revision"] = 4 }, code: "attachment_ocr_identity_mismatch", wantErr: true},
		{name: "wrong_sha256", mutate: func(data map[string]any) { data["sha256"] = strings.Repeat("b", 64) }, code: "attachment_ocr_identity_mismatch", wantErr: true},
		{name: "wrong_bytes", mutate: func(data map[string]any) { data["bytes"] = 2049 }, code: "attachment_ocr_identity_mismatch", wantErr: true},
		{name: "wrong_turn", mutate: func(data map[string]any) { data["turn_id"] = "cmpl_2" }, code: "attachment_ocr_identity_mismatch", wantErr: true},
		{name: "missing_turn", mutate: func(data map[string]any) { delete(data, "turn_id") }, code: "attachment_ocr_identity_mismatch", wantErr: true},
		{name: "fractional_revision", mutate: func(data map[string]any) { data["revision"] = 3.5 }, code: "attachment_ocr_response_invalid", wantErr: true},
		{name: "string_bytes", mutate: func(data map[string]any) { data["bytes"] = "2048" }, code: "attachment_ocr_response_invalid", wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status := "ready"
			if tc.name == "pending" || tc.name == "failed" {
				status = tc.name
			}
			server := ocrServer(t, func(w http.ResponseWriter, r *http.Request) {
				_ = json.NewEncoder(w).Encode(ocrResponse(status, tc.mutate))
			})
			result, err := NewClient(server.URL, "fixture-token").OCRContent(context.Background(), ocrRequest())
			if !tc.wantErr {
				if err != nil {
					t.Fatalf("error = %v", err)
				}
				if result.Status != OCRStatus(status) {
					t.Fatalf("status = %v, want %v", result.Status, status)
				}
				return
			}
			var failure *Error
			if !errors.As(err, &failure) || failure.Code != tc.code {
				t.Fatalf("error = %v, want %s", err, tc.code)
			}
			if result.Text != "" {
				t.Fatalf("text leaked on rejected response: %q", result.Text)
			}
		})
	}
}

func TestOCRContentRejectsMissingDataAndNonOKResponses(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{name: "no_data", status: http.StatusOK, body: `{}`, code: "attachment_response_invalid"},
		{name: "null_data", status: http.StatusOK, body: `{"data":null}`, code: "attachment_response_invalid"},
		{name: "malformed", status: http.StatusOK, body: `{"data":`, code: "attachment_response_invalid"},
		{name: "server_error", status: http.StatusInternalServerError, body: `{"error":{"code":"boom"}}`, code: "boom"},
		{name: "redirect", status: http.StatusFound, body: `{"data":{}}`, code: "attachment_service_unavailable"},
		{name: "claim_rejected", status: http.StatusUnprocessableEntity, body: `{"error":{"code":"protected_ocr_claim_invalid"}}`, code: "protected_ocr_claim_invalid"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := ocrServer(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			})
			var failure *Error
			_, err := NewClient(server.URL, "fixture-token").OCRContent(context.Background(), ocrRequest())
			if !errors.As(err, &failure) || failure.Code != tc.code {
				t.Fatalf("error = %v, want %s", err, tc.code)
			}
		})
	}
}

func TestOCRContentRejectsAmbiguousOrMalformedWireData(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
		code string
	}{
		{name: "duplicate_data", body: `{"data":{},"data":{}}`, code: "attachment_response_invalid"},
		{name: "extra_top_level_value", body: `{"data":{}}{}`, code: "attachment_response_invalid"},
		{name: "data_array", body: `{"data":[]}`, code: "attachment_ocr_response_invalid"},
		{name: "duplicate_turn_id", body: `{"data":{"turn_id":"cmpl_1","turn_id":"cmpl_1"}}`, code: "attachment_ocr_response_invalid"},
		{name: "incorrect_field_case", body: `{"data":{"Turn_ID":"cmpl_1"}}`, code: "attachment_ocr_response_invalid"},
		{name: "invalid_utf8", body: "{\"data\":{\"text\":\"\xff\"}}", code: "attachment_response_invalid"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := ocrServer(t, func(w http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(w, tc.body)
			})
			result, err := NewClient(server.URL, "fixture-token").OCRContent(context.Background(), ocrRequest())
			var failure *Error
			if result != (OCRText{}) || !errors.As(err, &failure) || failure.Code != tc.code {
				t.Fatalf("result = %+v, error = %v, want %s", result, err, tc.code)
			}
		})
	}
}

func TestOCRContentValidatesRequestBeforeNetwork(t *testing.T) {
	var calls atomic.Int64
	server := ocrServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_ = json.NewEncoder(w).Encode(ocrResponse("ready", nil))
	})
	client := NewClient(server.URL, "fixture-token")
	for _, tc := range []struct {
		name   string
		mutate func(*ContentRequest)
		claim  bool
	}{
		{name: "missing_project", mutate: func(req *ContentRequest) { req.ProjectID = "" }},
		{name: "missing_key", mutate: func(req *ContentRequest) { req.APIKeyID = "" }},
		{name: "missing_workspace", mutate: func(req *ContentRequest) { req.WorkspaceID = "" }},
		{name: "missing_chat", mutate: func(req *ContentRequest) { req.ChatID = "" }},
		{name: "missing_input", mutate: func(req *ContentRequest) { req.InputID = "" }},
		{name: "missing_attachment", mutate: func(req *ContentRequest) { req.AttachmentID = "" }},
		{name: "missing_revision", mutate: func(req *ContentRequest) { req.Revision = 0 }},
		{name: "negative_bytes", mutate: func(req *ContentRequest) { req.Bytes = -1 }},
		{name: "zero_bytes", mutate: func(req *ContentRequest) { req.Bytes = 0 }},
		{name: "uppercase_sha256", mutate: func(req *ContentRequest) { req.SHA256 = strings.ToUpper(req.SHA256) }},
		{name: "oversized_source", mutate: func(req *ContentRequest) { req.Bytes = MaxOCRSourceBytes + 1 }},
		{name: "short_sha256", mutate: func(req *ContentRequest) { req.SHA256 = strings.Repeat("a", 63) }},
		{name: "non_hex_sha256", mutate: func(req *ContentRequest) { req.SHA256 = strings.Repeat("z", 64) }},
		{name: "missing_turn", mutate: func(req *ContentRequest) { req.TurnID = "" }, claim: true},
		{name: "long_turn", mutate: func(req *ContentRequest) { req.TurnID = strings.Repeat("t", 81) }, claim: true},
		{name: "missing_token", mutate: func(req *ContentRequest) { req.ClaimToken = "" }, claim: true},
		{name: "long_token", mutate: func(req *ContentRequest) { req.ClaimToken = strings.Repeat("c", 81) }, claim: true},
		{name: "missing_fence", mutate: func(req *ContentRequest) { req.Fence = 0 }, claim: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := ocrRequest()
			tc.mutate(&request)
			_, err := client.OCRContent(context.Background(), request)
			var failure *Error
			if tc.claim {
				if !errors.As(err, &failure) || failure.Code != "attachment_ocr_claim_invalid" || failure.Status != http.StatusUnprocessableEntity {
					t.Fatalf("error = %v, want typed claim rejection", err)
				}
				return
			}
			if !errors.Is(err, ErrAttributionMismatch) {
				t.Fatalf("error = %v, want attribution mismatch", err)
			}
		})
	}
	if calls.Load() != 0 {
		t.Fatalf("server calls = %d, want 0", calls.Load())
	}
	if _, err := NewClient(server.URL, "").OCRContent(context.Background(), ocrRequest()); err == nil {
		t.Fatal("missing service token accepted")
	}
}

func TestOCRContentNeverFollowsRedirects(t *testing.T) {
	var targetCalls atomic.Int64
	target := ocrServer(t, func(w http.ResponseWriter, r *http.Request) {
		targetCalls.Add(1)
		_ = json.NewEncoder(w).Encode(ocrResponse("ready", nil))
	})
	server := ocrServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", target.URL)
		w.WriteHeader(http.StatusTemporaryRedirect)
		_, _ = w.Write([]byte(`{"data":{}}`))
	})
	var failure *Error
	if _, err := NewClient(server.URL, "fixture-token").OCRContent(context.Background(), ocrRequest()); !errors.As(err, &failure) || failure.Code != "attachment_service_unavailable" {
		t.Fatalf("error = %v, want unavailable without redirect", err)
	}
	if targetCalls.Load() != 0 {
		t.Fatalf("redirect followed: %d calls", targetCalls.Load())
	}
}

func TestResolveOCRTextPollsBoundedUntilReady(t *testing.T) {
	var calls atomic.Int64
	server := ocrServer(t, func(w http.ResponseWriter, r *http.Request) {
		attempt := calls.Add(1)
		status := "pending"
		if attempt >= 3 {
			status = "ready"
		}
		_ = json.NewEncoder(w).Encode(ocrResponse(status, nil))
	})
	client := NewClient(server.URL, "fixture-token")
	result, err := client.ResolveOCRText(context.Background(), ocrRequest(), OCRPollPolicy{Interval: time.Millisecond, MaxAttempts: 5})
	if err != nil || result.Status != OCRStatusReady || result.Text == "" {
		t.Fatalf("result = %+v err = %v", result, err)
	}
	if calls.Load() != 3 {
		t.Fatalf("calls = %d, want 3", calls.Load())
	}
}

func TestResolveOCRTextStopsOnPendingTimeout(t *testing.T) {
	var calls atomic.Int64
	server := ocrServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_ = json.NewEncoder(w).Encode(ocrResponse("pending", nil))
	})
	var failure *Error
	_, err := NewClient(server.URL, "fixture-token").ResolveOCRText(context.Background(), ocrRequest(), OCRPollPolicy{Interval: time.Millisecond, MaxAttempts: 4})
	if !errors.As(err, &failure) || failure.Code != "attachment_ocr_pending_timeout" {
		t.Fatalf("error = %v, want pending timeout", err)
	}
	if calls.Load() != 4 {
		t.Fatalf("calls = %d, want bounded 4 attempts", calls.Load())
	}
}

func TestResolveOCRTextFailsClosedOnFailedStatusAndCancellation(t *testing.T) {
	server := ocrServer(t, func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(ocrResponse("failed", nil))
	})
	var failure *Error
	if _, err := NewClient(server.URL, "fixture-token").ResolveOCRText(context.Background(), ocrRequest(), OCRPollPolicy{Interval: time.Millisecond, MaxAttempts: 3}); !errors.As(err, &failure) || failure.Code != "attachment_ocr_failed" {
		t.Fatalf("error = %v, want failed status rejection", err)
	}

	pending := ocrServer(t, func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(ocrResponse("pending", nil))
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := NewClient(pending.URL, "fixture-token").ResolveOCRText(ctx, ocrRequest(), OCRPollPolicy{Interval: time.Second, MaxAttempts: 5}); !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context cancellation", err)
	}
}

func TestResolveOCRTextCancelsInflightPoll(t *testing.T) {
	started := make(chan struct{})
	canceled := make(chan struct{})
	server := ocrServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		close(started)
		<-r.Context().Done()
		close(canceled)
	})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := NewClient(server.URL, "fixture-token").ResolveOCRText(ctx, ocrRequest(), OCRPollPolicy{})
		done <- err
	}()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("poll did not start")
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context cancellation", err)
	}
	select {
	case <-canceled:
	case <-time.After(2 * time.Second):
		t.Fatal("HTTP request was not canceled")
	}
}

func TestOCRModeHelpersAndOperatorFlag(t *testing.T) {
	t.Setenv("CHAT_PROTECTED_OCR_ATTACHMENTS_ENABLED", "true")
	if !ProtectedOCREnabled() || !IsOCRTextMode(" OCR_Text ") {
		t.Fatal("flag or mode helper failed")
	}
	t.Setenv("CHAT_PROTECTED_OCR_ATTACHMENTS_ENABLED", "false")
	if ProtectedOCREnabled() {
		t.Fatal("flag false enabled")
	}
	t.Setenv("CHAT_PROTECTED_OCR_ATTACHMENTS_ENABLED", "")
	if ProtectedOCREnabled() {
		t.Fatal("flag empty enabled")
	}
	manifest := []Manifest{{ID: "ocr", Mode: "ocr_text", Revision: 1, SHA256: strings.Repeat("a", 64), Bytes: 1}, {ID: "native", Mode: "native", Revision: 1, SHA256: strings.Repeat("b", 64), Bytes: 1}}
	if !HasOCRText(manifest) || HasOCRText(nil) || HasOCRText(manifest[1:]) {
		t.Fatal("has OCR helper failed")
	}
	if files := NativeFiles("prj_test", "key", "workspace", "chat", "input", manifest); len(files) != 1 || files[0].AttachmentID != "native" {
		t.Fatalf("native files = %+v", files)
	}
}

func TestOCRModePolicyInPrepareIsFailClosed(t *testing.T) {
	digest := strings.Repeat("a", 64)
	server := ocrServer(t, func(w http.ResponseWriter, r *http.Request) {
		var request Request
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": Prepared{ProjectID: request.ProjectID, APIKeyID: "key_original", Anonymize: request.Anonymize, InputID: "input", TurnID: "turn", Message: request.Message, Input: request.Message, Manifest: []Manifest{{ID: "file", Name: "report.pdf", MIME: "application/pdf", Mode: "ocr_text", Revision: 1, SHA256: digest, Bytes: 10}}, Accepted: true}})
	})
	client := NewClient(server.URL, "fixture-token")
	base := Request{ProjectID: "prj_test", APIKeyID: "key_test", Message: "Read", IDs: []string{"file"}, Key: "stable"}

	t.Setenv("CHAT_PROTECTED_OCR_ATTACHMENTS_ENABLED", "true")
	t.Setenv("CHAT_ATTACHMENTS_ENABLED", "true")
	prepared, err := client.Prepare(context.Background(), withAnonymize(base, true))
	if err != nil || !HasOCRText(prepared.Manifest) {
		t.Fatalf("ocr with anonymize = %+v %v", prepared, err)
	}
	var failure *Error
	if _, err := client.Prepare(context.Background(), withAnonymize(base, false)); !errors.As(err, &failure) || failure.Code != "attachment_anonymization_unsupported" || failure.Status != http.StatusUnprocessableEntity {
		t.Fatalf("ocr without anonymize error = %v", err)
	}

	t.Setenv("CHAT_ATTACHMENTS_ENABLED", "false")
	if _, err := client.Prepare(context.Background(), withAnonymize(base, true)); !errors.As(err, &failure) || failure.Code != "attachment_ocr_unavailable" {
		t.Fatalf("ocr without regular attachments error = %v, want unavailable", err)
	}
	t.Setenv("CHAT_ATTACHMENTS_ENABLED", "true")
	t.Setenv("CHAT_PROTECTED_OCR_ATTACHMENTS_ENABLED", "false")
	if _, err := client.Prepare(context.Background(), withAnonymize(base, true)); !errors.As(err, &failure) || failure.Code != "attachment_ocr_unavailable" {
		t.Fatalf("ocr with flag off error = %v, want unavailable without fallback", err)
	}
}

func TestProtectedTextModeRejectedWhileOCRModeEnabled(t *testing.T) {
	digest := strings.Repeat("a", 64)
	server := ocrServer(t, func(w http.ResponseWriter, r *http.Request) {
		var request Request
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": Prepared{ProjectID: request.ProjectID, APIKeyID: "key_original", Anonymize: request.Anonymize, InputID: "input", TurnID: "turn", Message: request.Message, Input: request.Message, Manifest: []Manifest{{ID: "file", Name: "report.pdf", MIME: "application/pdf", Mode: "protected_text", Revision: 1, SHA256: digest, Bytes: 10}}, Accepted: true}})
	})
	t.Setenv("CHAT_PROTECTED_OCR_ATTACHMENTS_ENABLED", "true")
	var failure *Error
	_, err := NewClient(server.URL, "fixture-token").Prepare(context.Background(), Request{ProjectID: "prj_test", APIKeyID: "key_test", Message: "Read", IDs: []string{"file"}, Key: "stable", Anonymize: true})
	if !errors.As(err, &failure) || failure.Code != "attachment_protected_text_unavailable" {
		t.Fatalf("error = %v, want deprecated path closed while OCR enabled", err)
	}
}

func TestPrepareKeepsProjectedAttachmentsOnlyOutsideProtectedOCR(t *testing.T) {
	server := ocrServer(t, func(w http.ResponseWriter, r *http.Request) {
		var request Request
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			return
		}
		prepared := Prepared{ProjectID: request.ProjectID, APIKeyID: request.APIKeyID, Anonymize: request.Anonymize, InputID: "input", TurnID: "turn", Message: request.Message, Input: "Read projected text", Manifest: []Manifest{{ID: "file", Revision: 1, SHA256: strings.Repeat("a", 64), Bytes: 10}}}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": prepared})
	})
	client := NewClient(server.URL, "fixture-token")
	req := Request{ProjectID: "prj_test", APIKeyID: "key_test", Message: "Read", IDs: []string{"file"}, Key: "stable", Anonymize: true}
	t.Setenv("CHAT_PROTECTED_OCR_ATTACHMENTS_ENABLED", "")
	if _, err := client.Prepare(context.Background(), req); err != nil {
		t.Fatalf("legacy projection rejected while OCR is unset: %v", err)
	}
	t.Setenv("CHAT_PROTECTED_OCR_ATTACHMENTS_ENABLED", "true")
	var failure *Error
	if _, err := client.Prepare(context.Background(), req); !errors.As(err, &failure) || failure.Code != "attachment_ocr_unavailable" {
		t.Fatalf("protected projection error = %v, want no fallback", err)
	}
	req.Anonymize = false
	if _, err := client.Prepare(context.Background(), req); err != nil {
		t.Fatalf("unprotected projection rejected while OCR is enabled: %v", err)
	}
}

func TestBinaryContentRejectsOCRPurpose(t *testing.T) {
	var calls atomic.Int64
	server := ocrServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_ = json.NewEncoder(w).Encode(ocrResponse("ready", nil))
	})
	request := ocrRequest()
	request.Purpose = PurposeOCRText
	var failure *Error
	if _, err := NewClient(server.URL, "fixture-token").Content(context.Background(), request); !errors.As(err, &failure) || failure.Code != "attachment_purpose_invalid" {
		t.Fatalf("error = %v, want binary content to reject ocr purpose", err)
	}
	if calls.Load() != 0 {
		t.Fatalf("server calls = %d, want 0", calls.Load())
	}
}

func TestDefaultOCRPollPolicyIsBounded(t *testing.T) {
	t.Setenv("CHAT_PROTECTED_OCR_POLL_INTERVAL", "")
	t.Setenv("CHAT_PROTECTED_OCR_POLL_ATTEMPTS", "")
	policy := DefaultOCRPollPolicy()
	if policy.Interval != DefaultOCRPollInterval || policy.MaxAttempts != DefaultOCRPollAttempts {
		t.Fatalf("policy = %+v", policy)
	}
	t.Setenv("CHAT_PROTECTED_OCR_POLL_INTERVAL", "2s")
	t.Setenv("CHAT_PROTECTED_OCR_POLL_ATTEMPTS", "7")
	policy = DefaultOCRPollPolicy()
	if policy.Interval != 2*time.Second || policy.MaxAttempts != 7 {
		t.Fatalf("policy = %+v", policy)
	}
	t.Setenv("CHAT_PROTECTED_OCR_POLL_INTERVAL", "10m")
	t.Setenv("CHAT_PROTECTED_OCR_POLL_ATTEMPTS", "100000")
	policy = DefaultOCRPollPolicy()
	if policy.Interval != DefaultOCRPollInterval || policy.MaxAttempts != DefaultOCRPollAttempts {
		t.Fatalf("unbounded policy = %+v", policy)
	}
	if normalized := (OCRPollPolicy{}).normalized(); normalized.Interval != DefaultOCRPollInterval || normalized.MaxAttempts != DefaultOCRPollAttempts {
		t.Fatalf("normalized = %+v", normalized)
	}
}

func withAnonymize(request Request, anonymize bool) Request {
	request.Anonymize = anonymize
	return request
}
