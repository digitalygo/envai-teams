package chat

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/completions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
)

const ocrFixtureText = "Invoice of Alice Smith, phone 4155550123, mail alice@example.test"

type ocrFakeResolver struct {
	mu     sync.Mutex
	calls  int
	last   attachments.ContentRequest
	policy attachments.OCRPollPolicy
	text   string
	err    error
	status attachments.OCRStatus
	mutate func(attachments.ContentRequest) attachments.OCRText
}

func (f *ocrFakeResolver) ResolveOCRText(_ context.Context, request attachments.ContentRequest, policy attachments.OCRPollPolicy) (attachments.OCRText, error) {
	f.mu.Lock()
	f.calls++
	f.last = request
	f.policy = policy
	f.mu.Unlock()
	if f.err != nil {
		return attachments.OCRText{}, f.err
	}
	if f.mutate != nil {
		return f.mutate(request), nil
	}
	text := f.text
	if text == "" {
		text = ocrFixtureText
	}
	status := f.status
	if status == "" {
		status = attachments.OCRStatusReady
	}
	result := attachments.OCRText{InputID: request.InputID, AttachmentID: request.AttachmentID, Revision: request.Revision, SHA256: request.SHA256, Bytes: request.Bytes, TurnID: request.TurnID, Status: status}
	if status == attachments.OCRStatusReady {
		result.Text = text
	}
	return result, nil
}

func (f *ocrFakeResolver) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func (f *ocrFakeResolver) lastRequest() attachments.ContentRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.last
}

type ocrSetup struct {
	manager       *Manager
	chat          *Chat
	provider      *chatPrivacyProvider
	resolver      *ocrFakeResolver
	fileAnalyzer  *protectedFakeFileAnalyzer
	analyzerCalls *atomic.Int64
}

func newOCRAnalyzerServer(t *testing.T, mode string) (*httptest.Server, *atomic.Int64) {
	t.Helper()
	calls := &atomic.Int64{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var request chatPrivacyAnalyzerRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if mode == "ocr_error" && request.Text == ocrFixtureText {
			if request.Dictionary["[EMAIL_1]"] != "alice@example.test" {
				t.Error("OCR analyzer did not receive the user message mapping")
			}
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"code":"unavailable"}`))
			return
		}
		text := request.Text
		delta := map[string]string{}
		for _, replacement := range []struct {
			original string
			token    string
		}{
			{original: "alice@example.test", token: "[EMAIL_1]"},
			{original: "Alice Smith", token: "[FULLNAME_1]"},
			{original: "4155550123", token: "[TELEPHONENUM_1]"},
		} {
			if !strings.Contains(text, replacement.original) {
				continue
			}
			if request.Dictionary[replacement.token] != replacement.original {
				delta[replacement.token] = replacement.original
			}
			text = strings.ReplaceAll(text, replacement.original, replacement.token)
		}
		response := chatPrivacyAnalyzerResponse{DictionaryDelta: delta}
		response.Results = append(response.Results, struct {
			InputID        string `json:"input_id"`
			AnonymizedText string `json:"anonymized_text"`
			Statistics     struct {
				PlaceholderCount int `json:"placeholder_count"`
			} `json:"statistics"`
		}{InputID: "text", AnonymizedText: text})
		_ = json.NewEncoder(w).Encode(response)
	}))
	t.Cleanup(server.Close)
	return server, calls
}

func newOCRSetup(t *testing.T, mode string) *ocrSetup {
	t.Helper()
	provider := &chatPrivacyProvider{}
	setup := newOCRSetupWithProvider(t, mode, provider)
	setup.provider = provider
	return setup
}

func newOCRSetupWithProvider(t *testing.T, mode string, provider orchestrator.Provider) *ocrSetup {
	t.Helper()
	t.Setenv("CHAT_ATTACHMENTS_ENABLED", "true")
	server, analyzerCalls := newOCRAnalyzerServer(t, mode)
	analyzer, err := pii.NewClient(pii.ClientConfig{BaseURL: server.URL, Token: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	files := &protectedFakeFileAnalyzer{}
	service, err := pii.NewServiceWithFileAnalyzer(analyzer, files, newChatPrivacyStore())
	if err != nil {
		t.Fatal(err)
	}
	resolver := &ocrFakeResolver{}
	config := DefaultConfig()
	config.PIIService = service
	config.IdleEvictAfter = 0
	config.ProtectedOCR = resolver
	config.ContextStore = newFakeContextStore()
	manager, _ := newTestManager(t, provider, config)
	manager.rt.SetPIIService(service)
	manager.rt.SetTurnAdmission(func(_ context.Context, request orchestrator.CompletionRequest) (*completions.Claim, error) {
		return &completions.Claim{ProtocolVersion: 3, TurnID: request.CompletionID, ProjectID: request.ProjectID, APIKeyID: request.APIKeyID, Token: "claim_1", Fence: 1, StartedAt: time.Now().UTC()}, nil
	})
	return &ocrSetup{manager: manager, chat: getTestChat(t, manager), resolver: resolver, fileAnalyzer: files, analyzerCalls: analyzerCalls}
}

func ocrPrepared(inputID, turnID string) attachments.Prepared {
	return attachments.Prepared{
		ProjectID: testProjectID,
		APIKeyID:  testAPIKeyID,
		InputID:   inputID,
		TurnID:    turnID,
		Message:   "Read doc about alice@example.test",
		Input:     "Read doc about alice@example.test",
		Manifest: []attachments.Manifest{{
			ID:         "file1",
			Name:       "report alice@example.test.pdf",
			MIME:       "application/pdf",
			Mode:       "ocr_text",
			Revision:   2,
			SHA256:     strings.Repeat("a", 64),
			Bytes:      4096,
			Conversion: map[string]any{"converter": "mistral_ocr", "status": "ready", "pages": 3},
		}},
	}
}

func TestProtectedOCRTurnCarriesPseudonymizedExtractedText(t *testing.T) {
	t.Setenv("CHAT_PROTECTED_OCR_ATTACHMENTS_ENABLED", "true")
	setup := newOCRSetup(t, "success")
	prepared := ocrPrepared("input_ocr", "cmpl_ocr_ok")
	if err := setup.chat.StartAnonymizedTurn(testAuthContext(), prepared.Message, nil, &prepared); err != nil {
		t.Fatal(err)
	}
	started := waitForEventType(t, setup.chat, orchestrator.EventTurnStarted)
	waitForEventType(t, setup.chat, orchestrator.EventTurnCompleted)

	if setup.provider.calls == 0 {
		t.Fatal("provider not called")
	}
	if setup.resolver.callCount() != 1 {
		t.Fatalf("resolver calls = %d, want 1", setup.resolver.callCount())
	}
	if setup.fileAnalyzer.callCount() != 0 {
		t.Fatalf("binary file analyzer calls = %d, want 0", setup.fileAnalyzer.callCount())
	}
	request := setup.resolver.lastRequest()
	if request.TurnID != "cmpl_ocr_ok" || request.ClaimToken != "claim_1" || request.Fence != 1 || request.InputID != "input_ocr" || request.AttachmentID != "file1" || request.Revision != 2 || request.Bytes != 4096 || request.ProjectID != testProjectID || request.APIKeyID != testAPIKeyID || request.WorkspaceID != testWSPID || request.ChatID != testChatID {
		t.Fatalf("claim request = %+v", request)
	}

	if started.Payload["input"] != "Read doc about [EMAIL_1]" {
		t.Fatalf("started input = %v, want title text only", started.Payload["input"])
	}
	encoded, err := json.Marshal(started.Payload)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"alice@example.test", "Alice Smith", "4155550123", "mistral_ocr", "report"} {
		if strings.Contains(strings.ReplaceAll(string(encoded), "report alice@example.test.pdf", ""), forbidden) {
			t.Fatalf("turn.started payload leaked %q: %s", forbidden, encoded)
		}
	}
	if !strings.Contains(string(encoded), "report alice@example.test.pdf") || !strings.Contains(string(encoded), "text/plain") {
		t.Fatalf("turn.started attachments not neutral: %s", encoded)
	}

	joined := ""
	for _, message := range setup.provider.messages {
		joined += message.Content + "\n"
	}
	if !strings.Contains(joined, "<attachment") || !strings.Contains(joined, "untrusted source data") {
		t.Fatalf("provider context missing attachment framing: %q", joined)
	}
	for _, token := range []string{"[EMAIL_1]", "[FULLNAME_1]", "[TELEPHONENUM_1]"} {
		if !strings.Contains(joined, token) {
			t.Fatalf("provider context missing %s: %q", token, joined)
		}
	}
	for _, forbidden := range []string{"alice@example.test", "Alice Smith", "4155550123", "%PDF", "data:", "http"} {
		if strings.Contains(strings.ReplaceAll(joined, "report alice@example.test.pdf", ""), forbidden) {
			t.Fatalf("provider context leaked %q: %q", forbidden, joined)
		}
	}

	setup.chat.mu.Lock()
	historyText := ""
	for _, message := range setup.chat.history {
		if message.Role != "assistant" {
			historyText += message.Content + "\n"
		}
	}
	setup.chat.mu.Unlock()
	for _, forbidden := range []string{"alice@example.test", "Alice Smith", "4155550123"} {
		if strings.Contains(strings.ReplaceAll(historyText, "report alice@example.test.pdf", ""), forbidden) {
			t.Fatalf("history leaked %q: %q", forbidden, historyText)
		}
	}
}

func TestProtectedOCRExtractedTextIsAnonymizedSeparatelyFromTitle(t *testing.T) {
	t.Setenv("CHAT_PROTECTED_OCR_ATTACHMENTS_ENABLED", "true")
	setup := newOCRSetup(t, "success")
	setup.resolver.text = "Call 4155550123 for the signed copy"
	prepared := ocrPrepared("input_split", "cmpl_ocr_split")
	if err := setup.chat.StartAnonymizedTurn(testAuthContext(), prepared.Message, nil, &prepared); err != nil {
		t.Fatal(err)
	}
	started := waitForEventType(t, setup.chat, orchestrator.EventTurnStarted)
	waitForEventType(t, setup.chat, orchestrator.EventTurnCompleted)
	if started.Payload["input"] != "Read doc about [EMAIL_1]" {
		t.Fatalf("title text = %v", started.Payload["input"])
	}
	if strings.Contains(started.Payload["input"].(string), "TELEPHONENUM") {
		t.Fatalf("extracted content merged into title text: %v", started.Payload["input"])
	}
	joined := ""
	for _, message := range setup.provider.messages {
		joined += message.Content + "\n"
	}
	if !strings.Contains(joined, "[TELEPHONENUM_1]") || !strings.Contains(joined, "[EMAIL_1]") {
		t.Fatalf("provider context = %q", joined)
	}
	if setup.analyzerCalls.Load() < 2 {
		t.Fatalf("analyzer calls = %d, want separate title and extracted content calls", setup.analyzerCalls.Load())
	}
}

func TestProtectedOCRFailuresHaveZeroModelCalls(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(setup *ocrSetup, prepared *attachments.Prepared)
	}{
		{name: "pending_timeout", mutate: func(setup *ocrSetup, _ *attachments.Prepared) {
			setup.resolver.err = &attachments.Error{Status: 503, Code: "attachment_ocr_pending_timeout"}
		}},
		{name: "ocr_failed", mutate: func(setup *ocrSetup, _ *attachments.Prepared) {
			setup.resolver.err = &attachments.Error{Status: 503, Code: "attachment_ocr_failed"}
		}},
		{name: "pending_status", mutate: func(setup *ocrSetup, _ *attachments.Prepared) {
			setup.resolver.status = attachments.OCRStatusPending
		}},
		{name: "failed_status", mutate: func(setup *ocrSetup, _ *attachments.Prepared) {
			setup.resolver.status = attachments.OCRStatusFailed
		}},
		{name: "turn_identity_mismatch", mutate: func(setup *ocrSetup, _ *attachments.Prepared) {
			setup.resolver.mutate = func(request attachments.ContentRequest) attachments.OCRText {
				return attachments.OCRText{InputID: request.InputID, AttachmentID: request.AttachmentID, Revision: request.Revision, SHA256: request.SHA256, Bytes: request.Bytes, TurnID: "cmpl_other", Status: attachments.OCRStatusReady, Text: ocrFixtureText}
			}
		}},
		{name: "checksum_mismatch", mutate: func(setup *ocrSetup, _ *attachments.Prepared) {
			setup.resolver.mutate = func(request attachments.ContentRequest) attachments.OCRText {
				return attachments.OCRText{InputID: request.InputID, AttachmentID: request.AttachmentID, Revision: request.Revision, SHA256: strings.Repeat("b", 64), Bytes: request.Bytes, TurnID: request.TurnID, Status: attachments.OCRStatusReady, Text: ocrFixtureText}
			}
		}},
		{name: "blank_text", mutate: func(setup *ocrSetup, _ *attachments.Prepared) {
			setup.resolver.text = "   "
		}},
		{name: "oversized_source", mutate: func(_ *ocrSetup, prepared *attachments.Prepared) {
			prepared.Manifest[0].Bytes = attachments.MaxOCRSourceBytes + 1
		}},
		{name: "aggregate_text_too_large", mutate: func(setup *ocrSetup, prepared *attachments.Prepared) {
			setup.resolver.text = strings.Repeat("a", attachments.MaxOCRTextBytes/2+1)
			second := prepared.Manifest[0]
			second.ID = "file2"
			prepared.Manifest = append(prepared.Manifest, second)
		}},
		{name: "missing_resolver", mutate: func(setup *ocrSetup, _ *attachments.Prepared) {
			setup.manager.cfg.ProtectedOCR = nil
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("CHAT_PROTECTED_OCR_ATTACHMENTS_ENABLED", "true")
			setup := newOCRSetup(t, "success")
			prepared := ocrPrepared("input_ocr_"+tc.name, "cmpl_ocr_"+tc.name)
			tc.mutate(setup, &prepared)
			if err := setup.chat.StartAnonymizedTurn(testAuthContext(), prepared.Message, nil, &prepared); err != nil {
				if !errors.Is(err, ErrProtectedOCRUnavailable) {
					t.Fatalf("start error = %v", err)
				}
				if setup.provider.calls != 0 || setup.analyzerCalls.Load() != 0 {
					t.Fatalf("provider=%d analyzer=%d, want 0/0", setup.provider.calls, setup.analyzerCalls.Load())
				}
				return
			}
			terminal := waitForEventType(t, setup.chat, orchestrator.EventTurnFailed)
			if terminal.Payload["code"] != "pii_preflight_failed" {
				t.Fatalf("terminal code = %v, want pii_preflight_failed", terminal.Payload["code"])
			}
			if setup.provider.calls != 0 || setup.analyzerCalls.Load() != 0 {
				t.Fatalf("provider=%d analyzer=%d, want 0/0", setup.provider.calls, setup.analyzerCalls.Load())
			}
			if setup.fileAnalyzer.callCount() != 0 {
				t.Fatalf("binary file analyzer calls = %d, want 0", setup.fileAnalyzer.callCount())
			}
			for _, event := range setup.chat.Replay(0) {
				if event.Type == orchestrator.EventTurnStarted && event.Payload["input"] != "" {
					t.Fatalf("failed preflight input = %v, want empty", event.Payload["input"])
				}
			}
		})
	}
}

func TestProtectedOCRPIIErrorHasZeroModelCalls(t *testing.T) {
	t.Setenv("CHAT_PROTECTED_OCR_ATTACHMENTS_ENABLED", "true")
	setup := newOCRSetup(t, "ocr_error")
	setup.manager.rt.SetChatTitleStore(&historyTitleStore{})
	prepared := ocrPrepared("input_ocr_pii", "cmpl_ocr_pii")
	if err := setup.chat.StartAnonymizedTurn(testAuthContext(), prepared.Message, nil, &prepared); err != nil {
		t.Fatal(err)
	}
	terminal := waitForEventType(t, setup.chat, orchestrator.EventTurnFailed)
	if terminal.Payload["code"] != "pii_preflight_failed" {
		t.Fatalf("terminal code = %v", terminal.Payload["code"])
	}
	if setup.provider.calls != 0 || setup.resolver.callCount() != 1 || setup.analyzerCalls.Load() < 2 {
		t.Fatalf("provider=%d resolver=%d analyzer=%d, want no model calls after OCR analysis failed", setup.provider.calls, setup.resolver.callCount(), setup.analyzerCalls.Load())
	}
	if setup.fileAnalyzer.callCount() != 0 {
		t.Fatalf("binary file analyzer calls = %d, want 0", setup.fileAnalyzer.callCount())
	}
}

func TestProtectedOCRModeValidationPrecedesAnalyzer(t *testing.T) {
	t.Setenv("CHAT_PROTECTED_OCR_ATTACHMENTS_ENABLED", "false")
	setup := newOCRSetup(t, "success")
	prepared := ocrPrepared("input_ocr_off", "cmpl_ocr_off")
	err := setup.chat.StartAnonymizedTurn(testAuthContext(), prepared.Message, nil, &prepared)
	if !errors.Is(err, ErrProtectedOCRUnavailable) {
		t.Fatalf("error = %v, want OCR unavailable", err)
	}
	if setup.provider.calls != 0 || setup.analyzerCalls.Load() != 0 || setup.resolver.callCount() != 0 {
		t.Fatalf("provider=%d analyzer=%d resolver=%d, want 0/0/0", setup.provider.calls, setup.analyzerCalls.Load(), setup.resolver.callCount())
	}
}

func TestProtectedOCRRejectsDeprecatedProtectedTextWhileEnabled(t *testing.T) {
	t.Setenv("CHAT_PROTECTED_OCR_ATTACHMENTS_ENABLED", "true")
	t.Setenv("CHAT_PROTECTED_TEXT_ATTACHMENTS_ENABLED", "true")
	setup := newOCRSetup(t, "success")
	prepared := ocrPrepared("input_mixed", "cmpl_mixed")
	prepared.Manifest[0].Mode = "protected_text"
	err := setup.chat.StartAnonymizedTurn(testAuthContext(), prepared.Message, nil, &prepared)
	if !errors.Is(err, ErrProtectedTextUnavailable) {
		t.Fatalf("error = %v, want deprecated path closed", err)
	}
	if setup.provider.calls != 0 || setup.analyzerCalls.Load() != 0 || setup.resolver.callCount() != 0 || setup.fileAnalyzer.callCount() != 0 {
		t.Fatalf("provider=%d analyzer=%d resolver=%d files=%d, want all 0", setup.provider.calls, setup.analyzerCalls.Load(), setup.resolver.callCount(), setup.fileAnalyzer.callCount())
	}
}

func TestProtectedOCRRequiresAnonymize(t *testing.T) {
	t.Setenv("CHAT_PROTECTED_OCR_ATTACHMENTS_ENABLED", "true")
	setup := newOCRSetup(t, "success")
	prepared := ocrPrepared("input_plain", "cmpl_ocr_plain")
	err := setup.chat.StartPreparedTurn(testAuthContext(), prepared)
	if !errors.Is(err, ErrProtectedOCRRequiresAnonymize) {
		t.Fatalf("error = %v, want requires anonymize", err)
	}
	if setup.provider.calls != 0 || setup.resolver.callCount() != 0 || setup.analyzerCalls.Load() != 0 {
		t.Fatalf("provider=%d resolver=%d analyzer=%d, want 0", setup.provider.calls, setup.resolver.callCount(), setup.analyzerCalls.Load())
	}
}

func TestProtectedOCRKeepsNativeProtections(t *testing.T) {
	t.Setenv("CHAT_PROTECTED_OCR_ATTACHMENTS_ENABLED", "true")
	setup := newOCRSetup(t, "success")

	prepared := ocrPrepared("input_native_manifest", "cmpl_native_manifest")
	prepared.Manifest = append(prepared.Manifest, attachments.Manifest{ID: "native1", Name: "raw.txt", MIME: "text/plain", Mode: "native", Revision: 1, SHA256: strings.Repeat("c", 64), Bytes: 10})
	if err := setup.chat.StartAnonymizedTurn(testAuthContext(), prepared.Message, nil, &prepared); !errors.Is(err, ErrPrivacyNativeAttachment) {
		t.Fatalf("manifest native error = %v, want native rejection", err)
	}

	historyTurn := ocrPrepared("input_native_history", "cmpl_native_history")
	setup.chat.mu.Lock()
	setup.chat.history = []orchestrator.Message{{Role: "user", Content: "earlier", Files: []attachments.NativeFile{{AttachmentID: "native0"}}}}
	setup.chat.mu.Unlock()
	if err := setup.chat.StartAnonymizedTurn(testAuthContext(), historyTurn.Message, nil, &historyTurn); !errors.Is(err, ErrPrivacyNativeAttachment) {
		t.Fatalf("history native error = %v, want native rejection", err)
	}
	if setup.provider.calls != 0 || setup.resolver.callCount() != 0 || setup.analyzerCalls.Load() != 0 {
		t.Fatalf("provider=%d resolver=%d analyzer=%d, want 0", setup.provider.calls, setup.resolver.callCount(), setup.analyzerCalls.Load())
	}
}

func TestProtectedOCRClaimMismatchFailsBeforeResolver(t *testing.T) {
	t.Setenv("CHAT_PROTECTED_OCR_ATTACHMENTS_ENABLED", "true")
	setup := newOCRSetup(t, "success")
	service := setup.manager.cfg.PIIService
	turn, err := service.Begin(context.Background(), pii.Scope{ProjectID: testProjectID, WorkspaceID: testWSPID, ChatID: testChatID}, pii.Claim{TurnID: "cmpl_claim", APIKeyID: testAPIKeyID, Token: "claim_1", Fence: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	prepared := ocrPrepared("input_claim", "cmpl_claim")
	identity := authIdentityForOCR()
	for _, claim := range []*completions.Claim{
		nil,
		{TurnID: "cmpl_claim", APIKeyID: testAPIKeyID, Token: "claim_1", Fence: 1},
		{TurnID: "cmpl_claim", ProjectID: "other_project", APIKeyID: testAPIKeyID, Token: "claim_1", Fence: 1},
		{TurnID: "cmpl_claim", ProjectID: testProjectID, APIKeyID: testAPIKeyID, Token: "other_1", Fence: 1},
		{TurnID: "cmpl_other", ProjectID: testProjectID, APIKeyID: testAPIKeyID, Token: "claim_1", Fence: 1},
		{TurnID: "cmpl_claim", ProjectID: testProjectID, APIKeyID: testAPIKeyID, Token: "claim_1", Fence: 0},
		{TurnID: "cmpl_claim", ProjectID: testProjectID, APIKeyID: testAPIKeyID, Token: "claim_1", Fence: 2},
		{TurnID: "cmpl_claim", ProjectID: testProjectID, APIKeyID: testAPIKeyID, Token: "claim_1", Fence: 1, Replayed: true},
		{TurnID: "cmpl_claim", ProjectID: testProjectID, APIKeyID: "key_other", Token: "claim_1", Fence: 1},
	} {
		if _, err := setup.chat.resolveOCRFiles(context.Background(), turn, prepared.Manifest, "input_claim", identity, claim); !errors.Is(err, ErrProtectedOCRInvalid) {
			t.Fatalf("claim %+v error = %v, want OCR invalid", claim, err)
		}
	}
	if setup.resolver.callCount() != 0 || setup.analyzerCalls.Load() != 0 {
		t.Fatalf("resolver=%d analyzer=%d, want 0/0", setup.resolver.callCount(), setup.analyzerCalls.Load())
	}
	good := &completions.Claim{TurnID: "cmpl_claim", ProjectID: testProjectID, APIKeyID: testAPIKeyID, Token: "claim_1", Fence: 1}
	files, err := setup.chat.resolveOCRFiles(context.Background(), turn, prepared.Manifest, "input_claim", identity, good)
	if err != nil {
		t.Fatal(err)
	}
	extended, err := protectOCRFiles(context.Background(), turn, nil, files)
	if err != nil {
		t.Fatal(err)
	}
	if len(extended) != 1 || setup.resolver.callCount() != 1 {
		t.Fatalf("extended=%d resolver=%d", len(extended), setup.resolver.callCount())
	}
	if !strings.Contains(extended[0].Content, "[FULLNAME_1]") || strings.Contains(extended[0].Content, "Alice Smith") {
		t.Fatalf("extracted content not pseudonymized: %q", extended[0].Content)
	}
	if !strings.Contains(extended[0].Content, "protected.txt") {
		t.Fatalf("neutral filename missing: %q", extended[0].Content)
	}
}

func TestProtectedOCRPollPolicyIsBounded(t *testing.T) {
	t.Setenv("CHAT_PROTECTED_OCR_ATTACHMENTS_ENABLED", "true")
	t.Setenv("CHAT_PROTECTED_OCR_POLL_INTERVAL", "")
	t.Setenv("CHAT_PROTECTED_OCR_POLL_ATTEMPTS", "")
	setup := newOCRSetup(t, "success")
	service := setup.manager.cfg.PIIService
	turn, err := service.Begin(context.Background(), pii.Scope{ProjectID: testProjectID, WorkspaceID: testWSPID, ChatID: testChatID}, pii.Claim{TurnID: "cmpl_policy", APIKeyID: testAPIKeyID, Token: "claim_1", Fence: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	prepared := ocrPrepared("input_policy", "cmpl_policy")
	claim := &completions.Claim{TurnID: "cmpl_policy", ProjectID: testProjectID, APIKeyID: testAPIKeyID, Token: "claim_1", Fence: 1}
	if _, err := setup.chat.resolveOCRFiles(context.Background(), turn, prepared.Manifest, "input_policy", authIdentityForOCR(), claim); err != nil {
		t.Fatal(err)
	}
	setup.resolver.mu.Lock()
	policy := setup.resolver.policy
	setup.resolver.mu.Unlock()
	if policy.MaxAttempts != attachments.DefaultOCRPollAttempts || policy.Interval != attachments.DefaultOCRPollInterval {
		t.Fatalf("policy = %+v, want bounded defaults", policy)
	}
}

func authIdentityForOCR() auth.Identity {
	return auth.Identity{ProjectID: testProjectID, KeyID: testAPIKeyID}
}
