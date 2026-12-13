package chat

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
)

type directFakeResolver struct {
	mu    sync.Mutex
	calls int
	last  attachments.ContentRequest
	data  []byte
	err   error
}

func (f *directFakeResolver) DirectContent(_ context.Context, request attachments.ContentRequest) (attachments.Content, error) {
	f.mu.Lock()
	f.calls++
	f.last = request
	f.mu.Unlock()
	if f.err != nil {
		return attachments.Content{}, f.err
	}
	return attachments.Content{InputID: request.InputID, AttachmentID: request.AttachmentID, Name: "protected.txt", MIME: "text/plain", Mode: attachments.ModeDirectText, Revision: request.Revision, SHA256: request.SHA256, Bytes: request.Bytes, Data: f.data}, nil
}

func (f *directFakeResolver) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func directManifestEntry(id string, data []byte, mime string) attachments.Manifest {
	sum := sha256.Sum256(data)
	return attachments.Manifest{ID: id, Name: "alice secret notes.txt", MIME: mime, Mode: attachments.ModeDirectText, Revision: 1, SHA256: hex.EncodeToString(sum[:]), Bytes: int64(len(data)), Conversion: map[string]any{"status": "completed"}}
}

func newDirectSetup(t *testing.T, data []byte) (*ocrSetup, *directFakeResolver) {
	t.Helper()
	setup := newOCRSetup(t, "success")
	resolver := &directFakeResolver{data: data}
	setup.manager.cfg.DirectText = resolver
	return setup, resolver
}

func TestDirectTextOnlyTurnPseudonymizesWithoutOCR(t *testing.T) {
	t.Setenv("CHAT_PROTECTED_OCR_ATTACHMENTS_ENABLED", "false")
	t.Setenv("CHAT_ATTACHMENTS_DIRECT_TEXT_ENABLED", "true")
	data := append([]byte{0xEF, 0xBB, 0xBF}, []byte("Call Alice Smith\r\nmail alice@example.test or 4155550123\r")...)
	setup, resolver := newDirectSetup(t, data)
	prepared := ocrPrepared("input_direct", "cmpl_direct_ok")
	prepared.Manifest = []attachments.Manifest{directManifestEntry("direct1", data, "text/plain")}
	if err := setup.chat.StartAnonymizedTurn(testAuthContext(), prepared.Message, nil, &prepared); err != nil {
		t.Fatal(err)
	}
	waitForEventType(t, setup.chat, orchestrator.EventTurnStarted)
	waitForEventType(t, setup.chat, orchestrator.EventTurnCompleted)
	if resolver.callCount() != 1 {
		t.Fatalf("direct resolver calls = %d, want 1", resolver.callCount())
	}
	if setup.resolver.callCount() != 0 {
		t.Fatalf("ocr resolver calls = %d, want 0", setup.resolver.callCount())
	}
	if setup.fileAnalyzer.callCount() != 0 {
		t.Fatalf("file analyzer calls = %d, want 0", setup.fileAnalyzer.callCount())
	}
	joined := ""
	for _, message := range setup.provider.messages {
		joined += message.Content + "\n"
	}
	for _, token := range []string{"[FULLNAME_1]", "[EMAIL_1]", "[TELEPHONENUM_1]", "alice secret notes.txt"} {
		if !strings.Contains(joined, token) {
			t.Fatalf("provider context missing %q: %q", token, joined)
		}
	}
	for _, forbidden := range []string{"Alice Smith", "alice@example.test", "4155550123", "\r", "\ufeff"} {
		if strings.Contains(joined, forbidden) {
			t.Fatalf("provider context leaked %q: %q", forbidden, joined)
		}
	}
}

func TestDirectTextMixedWithOCRPreservesOrder(t *testing.T) {
	t.Setenv("CHAT_PROTECTED_OCR_ATTACHMENTS_ENABLED", "true")
	t.Setenv("CHAT_ATTACHMENTS_DIRECT_TEXT_ENABLED", "true")
	data := []byte("# notes for Alice Smith\ncall 4155550123")
	setup, resolver := newDirectSetup(t, data)
	prepared := ocrPrepared("input_direct_mixed", "cmpl_direct_mixed")
	direct := directManifestEntry("direct1", data, "text/markdown")
	ocr := ocrPrepared("input_direct_mixed", "cmpl_direct_mixed").Manifest[0]
	prepared.Manifest = []attachments.Manifest{direct, ocr}
	if err := setup.chat.StartAnonymizedTurn(testAuthContext(), prepared.Message, nil, &prepared); err != nil {
		t.Fatal(err)
	}
	waitForEventType(t, setup.chat, orchestrator.EventTurnStarted)
	waitForEventType(t, setup.chat, orchestrator.EventTurnCompleted)
	if resolver.callCount() != 1 || setup.resolver.callCount() != 1 {
		t.Fatalf("direct=%d ocr=%d, want 1/1", resolver.callCount(), setup.resolver.callCount())
	}
	if setup.resolver.lastRequest().AttachmentID != "file1" {
		t.Fatalf("ocr resolved attachment = %q, want only the pdf entry", setup.resolver.lastRequest().AttachmentID)
	}
	if setup.fileAnalyzer.callCount() != 0 {
		t.Fatalf("file analyzer calls = %d, want 0", setup.fileAnalyzer.callCount())
	}
	joined := ""
	for _, message := range setup.provider.messages {
		joined += message.Content + "\n"
	}
	directAt := strings.Index(joined, `id="direct1"`)
	ocrAt := strings.Index(joined, `id="file1"`)
	phone := strings.Index(joined, "[TELEPHONENUM_1]")
	if directAt < 0 || ocrAt < 0 || directAt > ocrAt || phone < 0 || phone > ocrAt {
		t.Fatalf("provider context order direct=%d ocr=%d phone=%d: %q", directAt, ocrAt, phone, joined)
	}
	for _, forbidden := range []string{"Alice Smith", "alice@example.test", "4155550123", "alice secret"} {
		if strings.Contains(strings.NewReplacer("report alice@example.test.pdf", "", "alice secret notes.txt", "").Replace(joined), forbidden) {
			t.Fatalf("provider context leaked %q: %q", forbidden, joined)
		}
	}
}

func TestDirectTextInvalidContentBlocksBeforeModel(t *testing.T) {
	t.Setenv("CHAT_PROTECTED_OCR_ATTACHMENTS_ENABLED", "false")
	t.Setenv("CHAT_ATTACHMENTS_DIRECT_TEXT_ENABLED", "true")
	data := []byte{'o', 'k', 0x00, 'x'}
	setup, _ := newDirectSetup(t, data)
	prepared := ocrPrepared("input_direct_bad", "cmpl_direct_bad")
	prepared.Manifest = []attachments.Manifest{directManifestEntry("direct1", data, "text/plain")}
	if err := setup.chat.StartAnonymizedTurn(testAuthContext(), prepared.Message, nil, &prepared); err != nil {
		t.Fatal(err)
	}
	terminal := waitForEventType(t, setup.chat, orchestrator.EventTurnFailed)
	if terminal.Payload["code"] != "pii_preflight_failed" {
		t.Fatalf("terminal code = %v, want pii_preflight_failed", terminal.Payload["code"])
	}
	if setup.provider.calls != 0 {
		t.Fatalf("provider calls = %d, want 0", setup.provider.calls)
	}
}

func TestDirectTextRequiresAnonymizeAndEnabledFlag(t *testing.T) {
	t.Setenv("CHAT_PROTECTED_OCR_ATTACHMENTS_ENABLED", "false")
	t.Setenv("CHAT_ATTACHMENTS_DIRECT_TEXT_ENABLED", "true")
	data := []byte("hello Alice Smith")
	setup, resolver := newDirectSetup(t, data)
	prepared := ocrPrepared("input_direct_plain", "cmpl_direct_plain")
	prepared.Manifest = []attachments.Manifest{directManifestEntry("direct1", data, "text/plain")}
	if err := setup.chat.StartPreparedTurn(testAuthContext(), prepared); !errors.Is(err, ErrDirectTextRequiresAnonymize) {
		t.Fatalf("error = %v, want direct requires anonymize", err)
	}
	if resolver.callCount() != 0 || setup.provider.calls != 0 {
		t.Fatalf("resolver=%d provider=%d, want 0/0", resolver.callCount(), setup.provider.calls)
	}

	t.Setenv("CHAT_ATTACHMENTS_DIRECT_TEXT_ENABLED", "false")
	setup2, resolver2 := newDirectSetup(t, data)
	prepared2 := ocrPrepared("input_direct_off", "cmpl_direct_off")
	prepared2.Manifest = []attachments.Manifest{directManifestEntry("direct1", data, "text/plain")}
	if err := setup2.chat.StartAnonymizedTurn(testAuthContext(), prepared2.Message, nil, &prepared2); !errors.Is(err, ErrDirectTextUnavailable) {
		t.Fatalf("error = %v, want direct unavailable", err)
	}
	if resolver2.callCount() != 0 || setup2.provider.calls != 0 {
		t.Fatalf("resolver=%d provider=%d, want 0/0", resolver2.callCount(), setup2.provider.calls)
	}
}

func TestDirectTextUnknownManifestModeFailsClosedDirectOnly(t *testing.T) {
	t.Setenv("CHAT_PROTECTED_OCR_ATTACHMENTS_ENABLED", "false")
	t.Setenv("CHAT_ATTACHMENTS_DIRECT_TEXT_ENABLED", "true")
	data := []byte("hello Alice Smith")
	setup, resolver := newDirectSetup(t, data)
	prepared := ocrPrepared("input_direct_unknown", "cmpl_direct_unknown")
	bogus := directManifestEntry("bogus1", data, "text/plain")
	bogus.Mode = "bogus"
	prepared.Manifest = []attachments.Manifest{directManifestEntry("direct1", data, "text/plain"), bogus}
	if err := setup.chat.StartAnonymizedTurn(testAuthContext(), prepared.Message, nil, &prepared); !errors.Is(err, ErrProtectedOCRInvalid) {
		t.Fatalf("error = %v, want protected manifest invalid", err)
	}
	if resolver.callCount() != 0 || setup.provider.calls != 0 {
		t.Fatalf("resolver=%d provider=%d, want 0/0", resolver.callCount(), setup.provider.calls)
	}
}

func TestDirectTextLegacyOmittedModeKept(t *testing.T) {
	t.Setenv("CHAT_PROTECTED_OCR_ATTACHMENTS_ENABLED", "false")
	t.Setenv("CHAT_ATTACHMENTS_DIRECT_TEXT_ENABLED", "true")
	data := []byte("hello Alice Smith")
	setup, resolver := newDirectSetup(t, data)
	prepared := ocrPrepared("input_direct_legacy", "cmpl_direct_legacy")
	legacy := directManifestEntry("legacy1", data, "text/plain")
	legacy.Mode = ""
	prepared.Manifest = []attachments.Manifest{directManifestEntry("direct1", data, "text/plain"), legacy}
	if err := setup.chat.StartAnonymizedTurn(testAuthContext(), prepared.Message, nil, &prepared); err != nil {
		t.Fatal(err)
	}
	waitForEventType(t, setup.chat, orchestrator.EventTurnCompleted)
	if resolver.callCount() != 1 {
		t.Fatalf("direct resolver calls = %d, want 1", resolver.callCount())
	}
	joined := ""
	for _, message := range setup.provider.messages {
		joined += message.Content + "\n"
	}
	if !strings.Contains(joined, "alice secret notes.txt") || strings.Contains(joined, "Alice Smith") {
		t.Fatalf("provider context = %q", joined)
	}
}

func TestDirectTextMixedWithProtectedTextPreservesOrder(t *testing.T) {
	t.Setenv("CHAT_PROTECTED_OCR_ATTACHMENTS_ENABLED", "false")
	t.Setenv("CHAT_PROTECTED_TEXT_ATTACHMENTS_ENABLED", "true")
	t.Setenv("CHAT_ATTACHMENTS_ENABLED", "true")
	t.Setenv("CHAT_ATTACHMENTS_DIRECT_TEXT_ENABLED", "true")
	data := []byte("notes for Alice Smith\ncall 4155550123")
	setup := newProtectedSetup(t, &chatPrivacyProvider{})
	resolver := &directFakeResolver{data: data}
	setup.manager.cfg.DirectText = resolver
	prepared := ocrPrepared("input_direct_protected", "cmpl_direct_protected")
	pdfData := []byte("%PDF-RAWPDFBYTES synthetic")
	pdfSum := sha256.Sum256(pdfData)
	protectedEntry := attachments.Manifest{ID: "pdf1", Name: "protected.pdf", MIME: "application/pdf", Mode: "protected_text", Revision: 1, SHA256: hex.EncodeToString(pdfSum[:]), Bytes: int64(len(pdfData)), Conversion: map[string]any{"status": "completed"}}
	prepared.Manifest = []attachments.Manifest{directManifestEntry("direct1", data, "text/markdown"), protectedEntry}
	if err := setup.chat.StartAnonymizedTurn(testAuthContext(), prepared.Message, nil, &prepared); err != nil {
		t.Fatal(err)
	}
	waitForEventType(t, setup.chat, orchestrator.EventTurnStarted)
	waitForEventType(t, setup.chat, orchestrator.EventTurnCompleted)
	if resolver.callCount() != 1 || setup.files.callCount() != 1 {
		t.Fatalf("direct=%d files=%d, want 1/1", resolver.callCount(), setup.files.callCount())
	}
	joined := ""
	for _, message := range setup.provider.messages {
		joined += message.Content + "\n"
	}
	directAt := strings.Index(joined, `id="direct1"`)
	protectedAt := strings.Index(joined, `id="pdf1"`)
	if directAt < 0 || protectedAt < 0 || directAt > protectedAt {
		t.Fatalf("order direct=%d protected=%d: %q", directAt, protectedAt, joined)
	}
	if strings.Contains(joined, "Alice Smith") || strings.Contains(joined, "%PDF") {
		t.Fatalf("provider context leaked raw content: %q", joined)
	}
}
