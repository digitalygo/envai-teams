package chat

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/completions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
)

type protectedFakeFileAnalyzer struct {
	mu    sync.Mutex
	calls int
	err   error
	text  string
}

func (f *protectedFakeFileAnalyzer) IsPinned() bool {
	return true
}

func (f *protectedFakeFileAnalyzer) AnalyzeFiles(_ context.Context, files []pii.FileInput, text string, dictionary map[string]string) (pii.FileResult, error) {
	f.mu.Lock()
	f.calls++
	f.mu.Unlock()
	if len(files) == 0 {
		return pii.FileResult{}, pii.ErrInvalidResponse
	}
	for _, file := range files {
		if len(file.Data) == 0 || len(file.Data) > pii.MaxFileBytes {
			return pii.FileResult{}, pii.ErrInvalidResponse
		}
	}
	if text != "" {
		return pii.FileResult{}, pii.ErrInvalidResponse
	}
	if f.err != nil {
		return pii.FileResult{}, f.err
	}
	output := f.text
	if output == "" {
		output = "Contact [TELEPHONENUM_1] for details"
	}
	delta := map[string]string{}
	if _, ok := dictionary["[TELEPHONENUM_1]"]; !ok {
		delta["[TELEPHONENUM_1]"] = "4155550123"
	}
	if strings.Contains(output, "[TELEPHONENUM_1]") && len(delta) == 0 {
		if _, ok := dictionary["[TELEPHONENUM_1]"]; !ok {
			return pii.FileResult{}, pii.ErrInvalidResponse
		}
	}
	out := make([]string, len(files))
	for i := range out {
		out[i] = output
		if len(files) > 1 {
			out[i] = output + " " + string(rune('1'+i))
		}
	}
	return pii.FileResult{Files: out, Delta: delta}, nil
}

func (f *protectedFakeFileAnalyzer) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

type protectedFakeResolver struct {
	mu      sync.Mutex
	calls   int
	data    []byte
	mode    string
	err     error
	lastReq attachments.ContentRequest
}

func (f *protectedFakeResolver) ProtectedContent(_ context.Context, req attachments.ContentRequest) (attachments.Content, error) {
	f.mu.Lock()
	f.calls++
	f.lastReq = req
	f.mu.Unlock()
	if f.err != nil {
		return attachments.Content{}, f.err
	}
	data := append([]byte(nil), f.data...)
	sum := sha256.Sum256(data)
	return attachments.Content{InputID: req.InputID, AttachmentID: req.AttachmentID, Name: "report.pdf", MIME: "application/pdf", Mode: f.mode, Revision: req.Revision, SHA256: hex.EncodeToString(sum[:]), Bytes: int64(len(data)), Data: data}, nil
}

func (f *protectedFakeResolver) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

type protectedSetup struct {
	manager      *Manager
	chat         *Chat
	provider     *chatPrivacyProvider
	store        *chatPrivacyStore
	files        *protectedFakeFileAnalyzer
	resolver     *protectedFakeResolver
	resolverCore *fakeResolver
}

func newProtectedSetup(t *testing.T, provider orchestrator.Provider) *protectedSetup {
	t.Helper()
	server := chatPrivacyServer(t, "success", nil)
	t.Cleanup(server.Close)
	pinnedBase := "http://pii" + strings.TrimPrefix(server.URL, "http://127.0.0.1")
	analyzer, err := pii.NewClient(pii.ClientConfig{BaseURL: pinnedBase, Token: "fixture", PinnedIP: "127.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	store := newChatPrivacyStore()
	files := &protectedFakeFileAnalyzer{}
	service, err := pii.NewServiceWithFileAnalyzer(analyzer, files, store)
	if err != nil {
		t.Fatal(err)
	}
	resolver := &protectedFakeResolver{data: []byte("%PDF-RAWPDFBYTES synthetic"), mode: "protected_text"}
	config := DefaultConfig()
	config.PIIService = service
	config.IdleEvictAfter = 0
	config.ProtectedText = resolver
	manager, core := newTestManager(t, provider, config)
	manager.rt.SetPIIService(service)
	manager.rt.SetTurnAdmission(func(_ context.Context, request orchestrator.CompletionRequest) (*completions.Claim, error) {
		return &completions.Claim{ProtocolVersion: 3, TurnID: request.CompletionID, ProjectID: request.ProjectID, APIKeyID: request.APIKeyID, Token: "claim_1", Fence: 1, StartedAt: time.Now().UTC()}, nil
	})
	currentChat := getTestChat(t, manager)
	capture, _ := provider.(*chatPrivacyProvider)
	return &protectedSetup{manager: manager, chat: currentChat, provider: capture, store: store, files: files, resolver: resolver, resolverCore: core}
}

func protectedPrepared(t *testing.T, resolver *protectedFakeResolver, inputID string, turnID string) attachments.Prepared {
	t.Helper()
	data := resolver.data
	sum := sha256.Sum256(data)
	digest := hex.EncodeToString(sum[:])
	return attachments.Prepared{
		ProjectID: testProjectID,
		APIKeyID:  testAPIKeyID,
		InputID:   inputID,
		TurnID:    turnID,
		Message:   "Read doc about alice@example.test",
		Input:     "Read doc about alice@example.test",
		Manifest: []attachments.Manifest{{
			ID:       "file1",
			Name:     "report alice@example.test.pdf",
			MIME:     "application/pdf",
			Mode:     "protected_text",
			Revision: 1,
			SHA256:   digest,
			Bytes:    int64(len(data)),
		}},
	}
}

func TestProtectedTextTurnCarriesPseudonymizedFileText(t *testing.T) {
	t.Setenv("CHAT_PROTECTED_TEXT_ATTACHMENTS_ENABLED", "true")
	setup := newProtectedSetup(t, &chatPrivacyProvider{})
	prepared := protectedPrepared(t, setup.resolver, "input_protected", "cmpl_protected_ok")
	if err := setup.chat.StartAnonymizedTurn(testAuthContext(), prepared.Message, nil, &prepared); err != nil {
		t.Fatal(err)
	}
	started := waitForEventType(t, setup.chat, orchestrator.EventTurnStarted)
	waitForEventType(t, setup.chat, orchestrator.EventTurnCompleted)
	if started.Payload["input"] != "Read doc about [EMAIL_1]" {
		t.Fatalf("started input = %v, want question only", started.Payload["input"])
	}
	if setup.provider.calls == 0 {
		t.Fatal("provider not called")
	}
	if setup.resolver.callCount() != 1 || setup.files.callCount() != 1 {
		t.Fatalf("resolver=%d files=%d, want 1/1", setup.resolver.callCount(), setup.files.callCount())
	}
	setup.resolver.mu.Lock()
	lastReq := setup.resolver.lastReq
	setup.resolver.mu.Unlock()
	if lastReq.TurnID != "cmpl_protected_ok" || lastReq.ClaimToken != "claim_1" || lastReq.Fence != 1 || lastReq.InputID != "input_protected" {
		t.Fatalf("claim request = %+v, want trust-bound turn claim", lastReq)
	}
	joined := ""
	for _, message := range setup.provider.messages {
		joined += message.Content + "\n"
	}
	if !strings.Contains(joined, "<attachment") || !strings.Contains(joined, "[TELEPHONENUM_1]") {
		t.Fatalf("provider context missing pseudonymized file text: %q", joined)
	}
	for _, forbidden := range []string{"alice@example.test", "4155550123", "RAWPDFBYTES", "http", "data:"} {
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
	for _, forbidden := range []string{"alice@example.test", "4155550123", "RAWPDFBYTES"} {
		if strings.Contains(strings.ReplaceAll(historyText, "report alice@example.test.pdf", ""), forbidden) {
			t.Fatalf("history leaked %q: %q", forbidden, historyText)
		}
	}
	if !strings.Contains(historyText, "[EMAIL_1]") {
		t.Fatalf("history missing sanitized question: %q", historyText)
	}
}

func TestProtectedTextCapabilityOffRejectsBeforeProvider(t *testing.T) {
	t.Setenv("CHAT_PROTECTED_TEXT_ATTACHMENTS_ENABLED", "false")
	setup := newProtectedSetup(t, &chatPrivacyProvider{})
	prepared := protectedPrepared(t, setup.resolver, "input_off", "cmpl_protected_off")
	err := setup.chat.StartAnonymizedTurn(testAuthContext(), prepared.Message, nil, &prepared)
	if !errors.Is(err, ErrProtectedTextUnavailable) {
		t.Fatalf("error = %v, want protected unavailable", err)
	}
	if setup.provider.calls != 0 || setup.resolver.callCount() != 0 || setup.files.callCount() != 0 {
		t.Fatalf("calls provider=%d resolver=%d files=%d, want 0", setup.provider.calls, setup.resolver.callCount(), setup.files.callCount())
	}
}

func TestProtectedTextRequiresAnonymize(t *testing.T) {
	t.Setenv("CHAT_PROTECTED_TEXT_ATTACHMENTS_ENABLED", "true")
	setup := newProtectedSetup(t, &chatPrivacyProvider{})
	prepared := protectedPrepared(t, setup.resolver, "input_plain", "cmpl_protected_plain")
	err := setup.chat.StartPreparedTurn(testAuthContext(), prepared)
	if !errors.Is(err, ErrProtectedTextRequiresAnonymize) {
		t.Fatalf("error = %v, want requires anonymize", err)
	}
	if setup.provider.calls != 0 {
		t.Fatalf("provider calls = %d", setup.provider.calls)
	}
}

func TestProtectedTextFailuresHaveZeroProvider(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(setup *protectedSetup, prepared *attachments.Prepared)
	}{
		{name: "mode_mismatch", mutate: func(setup *protectedSetup, prepared *attachments.Prepared) { setup.resolver.mode = "native" }},
		{name: "hash_mismatch", mutate: func(setup *protectedSetup, prepared *attachments.Prepared) {
			prepared.Manifest[0].SHA256 = strings.Repeat("f", 64)
		}},
		{name: "analyzer_error", mutate: func(setup *protectedSetup, prepared *attachments.Prepared) { setup.files.err = pii.ErrUnavailable }},
		{name: "non_pdf_mime", mutate: func(setup *protectedSetup, prepared *attachments.Prepared) { prepared.Manifest[0].MIME = "text/plain" }},
		{name: "missing_resolver", mutate: func(setup *protectedSetup, prepared *attachments.Prepared) { setup.manager.cfg.ProtectedText = nil }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("CHAT_PROTECTED_TEXT_ATTACHMENTS_ENABLED", "true")
			setup := newProtectedSetup(t, &chatPrivacyProvider{})
			prepared := protectedPrepared(t, setup.resolver, "input_fail_"+tc.name, "cmpl_fail_"+tc.name)
			tc.mutate(setup, &prepared)
			if err := setup.chat.StartAnonymizedTurn(testAuthContext(), prepared.Message, nil, &prepared); err != nil {
				if !errors.Is(err, ErrProtectedTextUnavailable) {
					t.Fatalf("start error = %v", err)
				}
				if setup.provider.calls != 0 {
					t.Fatalf("provider calls = %d", setup.provider.calls)
				}
				return
			}
			terminal := waitForEventType(t, setup.chat, orchestrator.EventTurnFailed)
			if terminal.Payload["code"] != "pii_preflight_failed" {
				t.Fatalf("terminal code = %v, want pii_preflight_failed", terminal.Payload["code"])
			}
			if setup.provider.calls != 0 {
				t.Fatalf("provider calls = %d, want 0", setup.provider.calls)
			}
			for _, event := range setup.chat.Replay(0) {
				if event.Type == orchestrator.EventTurnStarted && event.Payload["input"] != "" {
					t.Fatalf("failed preflight input = %v, want empty", event.Payload["input"])
				}
			}
		})
	}
}

func TestProtectedTextNativeGuardUnchanged(t *testing.T) {
	t.Setenv("CHAT_PROTECTED_TEXT_ATTACHMENTS_ENABLED", "true")
	setup := newProtectedSetup(t, &chatPrivacyProvider{})
	prepared := protectedPrepared(t, setup.resolver, "input_native_mix", "cmpl_native_mix")
	prepared.Manifest = append(prepared.Manifest, attachments.Manifest{ID: "native1", Name: "raw.txt", MIME: "text/plain", Mode: "native", Revision: 1, SHA256: strings.Repeat("a", 64), Bytes: 10})
	err := setup.chat.StartAnonymizedTurn(testAuthContext(), prepared.Message, nil, &prepared)
	if !errors.Is(err, ErrPrivacyNativeAttachment) {
		t.Fatalf("error = %v, want native rejection", err)
	}
	if setup.provider.calls != 0 {
		t.Fatalf("provider calls = %d", setup.provider.calls)
	}
}

func TestProtectedTextContextBoundFailsBeforeProvider(t *testing.T) {
	t.Setenv("CHAT_PROTECTED_TEXT_ATTACHMENTS_ENABLED", "true")
	setup := newProtectedSetup(t, &chatPrivacyProvider{})
	setup.resolverCore.contextWindow = 19000
	setup.files.text = strings.Repeat("a ", 3000)
	prepared := protectedPrepared(t, setup.resolver, "input_bound", "cmpl_bound")
	if err := setup.chat.StartAnonymizedTurn(testAuthContext(), prepared.Message, nil, &prepared); err != nil {
		t.Fatal(err)
	}
	terminal := waitForEventType(t, setup.chat, orchestrator.EventTurnFailed)
	if terminal.Payload["code"] != "pii_preflight_failed" {
		t.Fatalf("terminal code = %v", terminal.Payload["code"])
	}
	if setup.provider.calls != 0 {
		t.Fatalf("provider calls = %d", setup.provider.calls)
	}
}

func TestProtectedTextReplayIsIdempotent(t *testing.T) {
	t.Setenv("CHAT_PROTECTED_TEXT_ATTACHMENTS_ENABLED", "true")
	provider := newBlockingProvider()
	setup := newProtectedSetup(t, provider)
	prepared := protectedPrepared(t, setup.resolver, "input_replay", "cmpl_replay")
	if err := setup.chat.StartAnonymizedTurn(testAuthContext(), prepared.Message, nil, &prepared); err != nil {
		t.Fatal(err)
	}
	waitForCall(t, provider, 1)
	if err := setup.chat.StartAnonymizedTurn(testAuthContext(), prepared.Message, nil, &prepared); err != nil {
		t.Fatal(err)
	}
	if setup.files.callCount() != 1 || setup.resolver.callCount() != 1 || provider.CallCount() != 1 {
		t.Fatalf("files=%d resolver=%d provider=%d, want 1/1/1", setup.files.callCount(), setup.resolver.callCount(), provider.CallCount())
	}
	close(provider.release)
	waitForNthTerminal(t, setup.chat, 1)
	waitState(t, setup.chat, false)
}

func TestProtectProtectedFilesRejectsClaimMismatchBeforeResolver(t *testing.T) {
	t.Setenv("CHAT_PROTECTED_TEXT_ATTACHMENTS_ENABLED", "true")
	setup := newProtectedSetup(t, &chatPrivacyProvider{})
	service := setup.manager.cfg.PIIService
	turn, err := service.Begin(context.Background(), pii.Scope{ProjectID: testProjectID, WorkspaceID: testWSPID, ChatID: testChatID}, pii.Claim{TurnID: "cmpl_claim", APIKeyID: testAPIKeyID, Token: "claim_1", Fence: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	prepared := protectedPrepared(t, setup.resolver, "input_claim", "cmpl_claim")
	identity := auth.Identity{ProjectID: testProjectID, KeyID: testAPIKeyID}
	badClaims := []*completions.Claim{
		nil,
		{TurnID: "cmpl_claim", ProjectID: testProjectID, APIKeyID: testAPIKeyID, Token: "other_1", Fence: 1},
		{TurnID: "cmpl_other", ProjectID: testProjectID, APIKeyID: testAPIKeyID, Token: "claim_1", Fence: 1},
		{TurnID: "cmpl_claim", ProjectID: testProjectID, APIKeyID: testAPIKeyID, Token: "claim_1", Fence: 0},
		{TurnID: "cmpl_claim", ProjectID: testProjectID, APIKeyID: testAPIKeyID, Token: "claim_1", Fence: 2},
		{TurnID: "cmpl_claim", ProjectID: testProjectID, APIKeyID: testAPIKeyID, Token: "claim_1", Fence: 1, Replayed: true},
	}
	for _, claim := range badClaims {
		if _, err := setup.chat.protectProtectedFiles(context.Background(), turn, nil, prepared.Manifest, "input_claim", identity, claim); !errors.Is(err, ErrProtectedTextInvalid) {
			t.Fatalf("claim %+v error = %v, want protected invalid", claim, err)
		}
	}
	if setup.resolver.callCount() != 0 || setup.files.callCount() != 0 {
		t.Fatalf("resolver=%d files=%d, want 0/0", setup.resolver.callCount(), setup.files.callCount())
	}
	good := &completions.Claim{TurnID: "cmpl_claim", ProjectID: testProjectID, APIKeyID: testAPIKeyID, Token: "claim_1", Fence: 1}
	extended, err := setup.chat.protectProtectedFiles(context.Background(), turn, nil, prepared.Manifest, "input_claim", identity, good)
	if err != nil {
		t.Fatal(err)
	}
	if len(extended) != 1 || setup.resolver.callCount() != 1 || setup.files.callCount() != 1 {
		t.Fatalf("extended=%d resolver=%d files=%d", len(extended), setup.resolver.callCount(), setup.files.callCount())
	}
	setup.resolver.mu.Lock()
	lastReq := setup.resolver.lastReq
	setup.resolver.mu.Unlock()
	if lastReq.TurnID != "cmpl_claim" || lastReq.ClaimToken != "claim_1" || lastReq.Fence != 1 {
		t.Fatalf("claim request = %+v", lastReq)
	}
}

func TestProtectedFilesAttachToSameLogicalMessage(t *testing.T) {
	t.Setenv("CHAT_PROTECTED_TEXT_ATTACHMENTS_ENABLED", "true")
	setup := newProtectedSetup(t, &chatPrivacyProvider{})
	service := setup.manager.cfg.PIIService
	turn, err := service.Begin(context.Background(), pii.Scope{ProjectID: testProjectID, WorkspaceID: testWSPID, ChatID: testChatID}, pii.Claim{TurnID: "cmpl_single", APIKeyID: testAPIKeyID, Token: "claim_1", Fence: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	first := protectedPrepared(t, setup.resolver, "input_single", "cmpl_single")
	secondData := append([]byte(nil), setup.resolver.data...)
	secondSum := sha256.Sum256(secondData)
	second := attachments.Prepared{ProjectID: testProjectID, APIKeyID: testAPIKeyID, InputID: "input_single", TurnID: "cmpl_single", Manifest: []attachments.Manifest{{ID: "file2", Name: "report.pdf", MIME: "application/pdf", Mode: "protected_text", Revision: 1, SHA256: hex.EncodeToString(secondSum[:]), Bytes: int64(len(secondData))}}}
	manifest := append(append([]attachments.Manifest(nil), first.Manifest...), second.Manifest...)
	identity := auth.Identity{ProjectID: testProjectID, KeyID: testAPIKeyID}
	history := []orchestrator.Message{{Role: "user", Content: "Read doc about [EMAIL_1]", Attachment: true}}
	claim := &completions.Claim{TurnID: "cmpl_single", ProjectID: testProjectID, APIKeyID: testAPIKeyID, Token: "claim_1", Fence: 1}
	extended, err := setup.chat.protectProtectedFiles(context.Background(), turn, history, manifest, "input_single", identity, claim)
	if err != nil {
		t.Fatal(err)
	}
	if len(extended) != 1 {
		t.Fatalf("extended messages = %d, want 1", len(extended))
	}
	if !strings.Contains(extended[0].Content, "Read doc about [EMAIL_1]") {
		t.Fatalf("question missing from logical message: %q", extended[0].Content)
	}
	if strings.Count(extended[0].Content, "<attachment") != 2 {
		t.Fatalf("attachment blocks = %d, want 2: %q", strings.Count(extended[0].Content, "<attachment"), extended[0].Content)
	}
	if !strings.Contains(extended[0].Content, "untrusted source data") {
		t.Fatalf("untrusted-data framing missing: %q", extended[0].Content)
	}
	if strings.Contains(strings.ReplaceAll(extended[0].Content, "report alice@example.test.pdf", ""), "alice@example.test") || strings.Contains(extended[0].Content, "4155550123") {
		t.Fatalf("logical message leaked originals: %q", extended[0].Content)
	}
}
