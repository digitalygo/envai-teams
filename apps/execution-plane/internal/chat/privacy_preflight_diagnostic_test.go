package chat

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/completions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
)

func capturePreflightDiagnosticLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buffer bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&buffer)
	t.Cleanup(func() { log.SetOutput(previous) })
	return &buffer
}

func newPreflightDiagnosticChat(t *testing.T, baseURL string) *Chat {
	t.Helper()
	analyzer, err := pii.NewClient(pii.ClientConfig{BaseURL: baseURL, Token: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	service, err := pii.NewService(analyzer, newChatPrivacyStore())
	if err != nil {
		t.Fatal(err)
	}
	return &Chat{manager: &Manager{cfg: Config{PIIService: service}}}
}

func assertPreflightDiagnostic(t *testing.T, buffer *bytes.Buffer, forbidden []string, wants ...string) {
	t.Helper()
	output := buffer.String()
	if strings.Count(strings.TrimSpace(output), "\n") != 0 {
		t.Fatalf("preflight diagnostic = %q, want exactly one line", output)
	}
	for _, want := range wants {
		if !strings.Contains(output, want) {
			t.Fatalf("preflight diagnostic = %q, want containing %q", output, want)
		}
	}
	for _, value := range forbidden {
		if value != "" && strings.Contains(output, value) {
			t.Fatalf("preflight diagnostic = %q, must not contain %q", output, value)
		}
	}
}

func TestLogPrivacyPreflightDiagnostic(t *testing.T) {
	buffer := capturePreflightDiagnosticLog(t)
	chat := newPreflightDiagnosticChat(t, "http://pii:5005")
	canonicalTurn := "cmpl_01ARZ3NDEKTSV4RRFFQ69G5FAV"

	buffer.Reset()
	chat.logPrivacyPreflightDiagnostic(time.Now(), context.Background(), &orchestrator.CompletionRequest{CompletionID: canonicalTurn}, true, privacyPreflightStepFinalization)
	assertPreflightDiagnostic(t, buffer, nil, "pii_preflight stage=initial outcome=succeeded duration_ms=", "turn_correlation="+canonicalTurn, "route_tag=local", "http_status=0", "step=finalization", "reason=none")

	buffer.Reset()
	chat.logPrivacyPreflightDiagnostic(time.Now(), context.Background(), &orchestrator.CompletionRequest{CompletionID: canonicalTurn, PreflightError: fmt.Errorf("SECRET_PREFLIGHT_DETAIL: %w", &pii.HTTPError{Status: 413, Code: "payload_too_large"})}, true, privacyPreflightStepFinalization)
	assertPreflightDiagnostic(t, buffer, []string{"SECRET_PREFLIGHT_DETAIL", "payload_too_large"}, "outcome=failed", "http_status=413", "route_tag=local", "reason=analyzer_request_too_large")

	buffer.Reset()
	chat.logPrivacyPreflightDiagnostic(time.Now(), context.Background(), &orchestrator.CompletionRequest{CompletionID: canonicalTurn, PreflightError: &pii.HTTPError{Status: 9999}}, true, privacyPreflightStepFinalization)
	assertPreflightDiagnostic(t, buffer, nil, "outcome=failed", "http_status=0", "reason=analyzer_unavailable")

	buffer.Reset()
	cancelledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	chat.logPrivacyPreflightDiagnostic(time.Now(), cancelledCtx, &orchestrator.CompletionRequest{CompletionID: canonicalTurn, PreflightError: context.Canceled}, true, privacyPreflightStepFinalization)
	assertPreflightDiagnostic(t, buffer, nil, "outcome=cancelled")

	buffer.Reset()
	chat.logPrivacyPreflightDiagnostic(time.Now(), context.Background(), &orchestrator.CompletionRequest{CompletionID: "cmpl_SECRET_TURN_ID", PreflightError: fmt.Errorf("SECRET_PREFLIGHT_DETAIL: %w", pii.ErrBusy)}, true, privacyPreflightStepFinalization)
	assertPreflightDiagnostic(t, buffer, []string{"cmpl_SECRET_TURN_ID", "SECRET_PREFLIGHT_DETAIL"}, "outcome=failed", "turn_correlation=unavailable")

	buffer.Reset()
	chat.logPrivacyPreflightDiagnostic(time.Now(), context.Background(), &orchestrator.CompletionRequest{CompletionID: canonicalTurn}, false, privacyPreflightStepFinalization)
	assertPreflightDiagnostic(t, buffer, nil, "outcome=failed")

	verdaChat := newPreflightDiagnosticChat(t, "https://containers.datacrunch.io/envai-pii-test")
	buffer.Reset()
	verdaChat.logPrivacyPreflightDiagnostic(time.Now(), context.Background(), &orchestrator.CompletionRequest{CompletionID: canonicalTurn}, true, privacyPreflightStepFinalization)
	assertPreflightDiagnostic(t, buffer, []string{"containers.datacrunch.io", "envai-pii-test"}, "route_tag=verda")

	otherChat := &Chat{}
	buffer.Reset()
	otherChat.logPrivacyPreflightDiagnostic(time.Now(), context.Background(), &orchestrator.CompletionRequest{CompletionID: canonicalTurn}, true, privacyPreflightStepFinalization)
	assertPreflightDiagnostic(t, buffer, nil, "route_tag=other")

	buffer.Reset()
	chat.logPrivacyPreflightDiagnostic(time.Now().Add(time.Hour), context.Background(), &orchestrator.CompletionRequest{CompletionID: canonicalTurn}, true, privacyPreflightStepFinalization)
	assertPreflightDiagnostic(t, buffer, nil, "outcome=succeeded", "duration_ms=0")

	buffer.Reset()
	var nilChat *Chat
	nilChat.logPrivacyPreflightDiagnostic(time.Now(), context.Background(), &orchestrator.CompletionRequest{CompletionID: canonicalTurn}, true, privacyPreflightStepFinalization)
	chat.logPrivacyPreflightDiagnostic(time.Now(), context.Background(), nil, true, privacyPreflightStepFinalization)
	if buffer.String() != "" {
		t.Fatalf("nil diagnostic output = %q, want empty", buffer.String())
	}
}

func TestPrivacyPreflightReasonClassification(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want string
	}{
		{name: "invalid response validation", err: fmt.Errorf("SECRET_TOKEN https://internal.example/x: %w", pii.ErrInvalidResponse), want: "invalid_response"},
		{name: "response too large", err: fmt.Errorf("SECRET: %w", pii.ErrResponseTooLarge), want: "invalid_response"},
		{name: "placeholder", err: pii.ErrPlaceholder, want: "placeholder_conflict"},
		{name: "invalid response wrapping placeholder", err: fmt.Errorf("SECRET_TOKEN: %w: %w", pii.ErrInvalidResponse, pii.ErrPlaceholder), want: "placeholder_conflict"},
		{name: "placeholder wrapping invalid response", err: fmt.Errorf("SECRET_TOKEN: %w: %w", pii.ErrPlaceholder, pii.ErrInvalidResponse), want: "placeholder_conflict"},
		{name: "observer after write", err: fmt.Errorf("SECRET: %w", pii.ErrObserver), want: "dictionary_observer"},
		{name: "claim", err: pii.ErrClaim, want: "dictionary_claim"},
		{name: "invalid claim", err: pii.ErrInvalidClaim, want: "dictionary_claim"},
		{name: "revision persist", err: fmt.Errorf("SECRET: %w", pii.ErrRevision), want: "dictionary_revision"},
		{name: "corrupt dictionary", err: pii.ErrCorrupt, want: "dictionary_invalid"},
		{name: "invalid dictionary", err: pii.ErrInvalidDictionary, want: "dictionary_invalid"},
		{name: "invalid dictionary key", err: pii.ErrInvalidKey, want: "dictionary_invalid"},
		{name: "dictionary limit", err: pii.ErrDictionaryLimit, want: "dictionary_invalid"},
		{name: "expired dictionary state", err: pii.ErrExpired, want: "dictionary_invalid"},
		{name: "missing dictionary state", err: pii.ErrNotFound, want: "dictionary_invalid"},
		{name: "busy", err: pii.ErrBusy, want: "analyzer_busy"},
		{name: "timeout", err: context.DeadlineExceeded, want: "timeout"},
		{name: "cancelled", err: context.Canceled, want: "cancelled"},
		{name: "unsupported json", err: pii.ErrUnsupportedJSON, want: "unsupported_json"},
		{name: "invalid text", err: pii.ErrInvalidText, want: "invalid_text"},
		{name: "request too large", err: &pii.HTTPError{Status: 413}, want: "analyzer_request_too_large"},
		{name: "http fallback", err: &pii.HTTPError{Status: 418, Code: "SECRET_CODE"}, want: "analyzer_unavailable"},
		{name: "service unavailable", err: ErrPrivacyUnavailable, want: "service_unavailable"},
		{name: "native attachment", err: ErrPrivacyNativeAttachment, want: "native_attachment"},
		{name: "attachment context", err: fmt.Errorf("%w: SECRET", ErrAttachmentContext), want: "attachment_context"},
		{name: "protected ocr invalid", err: ErrProtectedOCRInvalid, want: "protected_ocr_invalid"},
		{name: "protected text unavailable", err: ErrProtectedTextUnavailable, want: "protected_text_unavailable"},
		{name: "invalid file", err: pii.ErrInvalidFile, want: "invalid_file"},
		{name: "privacy boundary", err: pii.ErrPrivacyBoundary, want: "privacy_boundary"},
		{name: "invalid scope", err: pii.ErrInvalidScope, want: "invalid_scope"},
		{name: "protected ocr unavailable", err: ErrProtectedOCRUnavailable, want: "protected_ocr_unavailable"},
		{name: "protected text invalid", err: ErrProtectedTextInvalid, want: "protected_text_invalid"},
		{name: "malicious unknown", err: fmt.Errorf("SECRET_PREFLIGHT_DETAIL dictionary_invalid invalid_response https://internal.example"), want: "unknown"},
		{name: "nil failed", err: nil, want: "unknown"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			outcome := "failed"
			if tc.want == "cancelled" {
				outcome = "cancelled"
			}
			got := privacyPreflightReason(tc.err, outcome)
			if got != tc.want {
				t.Fatalf("privacyPreflightReason(%v) = %q, want %q", tc.err, got, tc.want)
			}
			if strings.Contains(got, "SECRET") {
				t.Fatalf("privacyPreflightReason leaked %q", got)
			}
		})
	}
	if got := privacyPreflightReason(pii.ErrInvalidResponse, "succeeded"); got != "none" {
		t.Fatalf("succeeded reason = %q, want none", got)
	}
	if got := safePrivacyPreflightStep("SECRET arbitrary https://internal.example"); got != "unknown" {
		t.Fatalf("safePrivacyPreflightStep(untrusted) = %q, want unknown", got)
	}
	var nilTracker *privacyPreflightTracker
	nilTracker.enter(privacyPreflightStepHistory)
	if got := nilTracker.current(); got != "unknown" {
		t.Fatalf("nil tracker current = %q, want unknown", got)
	}
	tracker := &privacyPreflightTracker{}
	tracker.enter("SECRET_STEP https://internal.example")
	if got := tracker.current(); got != "unknown" {
		t.Fatalf("tracker current after untrusted enter = %q, want unknown", got)
	}
	tracker.enter(privacyPreflightStepOCRText)
	if got := tracker.current(); got != privacyPreflightStepOCRText {
		t.Fatalf("tracker current = %q, want ocr_text", got)
	}
}

func TestPreparePrivacyTurnPreflightDiagnosticSteps(t *testing.T) {
	buffer := capturePreflightDiagnosticLog(t)
	chat := newPreflightDiagnosticChat(t, "http://pii:5005")
	canonicalTurn := "cmpl_01ARZ3NDEKTSV4RRFFQ69G5FAV"

	buffer.Reset()
	req := &orchestrator.CompletionRequest{CompletionID: canonicalTurn}
	if chat.preparePrivacyTurn(context.Background(), req, nil, "", []attachments.Manifest{{ID: "att-1", Mode: "native"}}, nil, auth.Identity{}, nil, false, false, "") {
		t.Fatal("preparePrivacyTurn(native) = true, want false")
	}
	assertPreflightDiagnostic(t, buffer, []string{"att-1"}, "outcome=failed", "step=attachment_modes", "reason=native_attachment", "route_tag=local")

	buffer.Reset()
	req = &orchestrator.CompletionRequest{CompletionID: canonicalTurn}
	if chat.preparePrivacyTurn(context.Background(), req, nil, "", nil, nil, auth.Identity{}, nil, false, false, "") {
		t.Fatal("preparePrivacyTurn(nil claim) = true, want false")
	}
	assertPreflightDiagnostic(t, buffer, nil, "outcome=failed", "step=dictionary_open", "reason=dictionary_claim", "route_tag=local")

	buffer.Reset()
	chat.logPrivacyPreflightDiagnostic(time.Now(), context.Background(), &orchestrator.CompletionRequest{CompletionID: canonicalTurn, PreflightError: fmt.Errorf("SECRET_PREFLIGHT_DETAIL: %w", pii.ErrInvalidResponse)}, false, "SECRET_STEP")
	assertPreflightDiagnostic(t, buffer, []string{"SECRET_PREFLIGHT_DETAIL", "SECRET_STEP"}, "outcome=failed", "step=unknown", "reason=invalid_response")
}

func TestPrivacyPreflightOCRTextPlaceholderDiagnostic(t *testing.T) {
	t.Setenv("CHAT_PROTECTED_OCR_ATTACHMENTS_ENABLED", "true")
	t.Setenv("CHAT_PROTECTED_TEXT_ATTACHMENTS_ENABLED", "true")
	buffer := capturePreflightDiagnosticLog(t)
	setup := newOCRSetup(t, "success")
	setup.resolver.text = "Invoice contact [EMAIL_99] for details"
	prepared := ocrPrepared("input_ocr_placeholder", "cmpl_ocr_placeholder")
	canonicalTurn := "cmpl_01ARZ3NDEKTSV4RRFFQ69G5FAV"
	req := &orchestrator.CompletionRequest{CompletionID: canonicalTurn, InputID: prepared.InputID}
	identity := auth.Identity{ProjectID: testProjectID, KeyID: testAPIKeyID}
	claim := &completions.Claim{ProtocolVersion: 3, TurnID: canonicalTurn, ProjectID: testProjectID, APIKeyID: testAPIKeyID, Token: "claim_1", Fence: 1, StartedAt: time.Now().UTC()}
	dictionary := map[string]string{"[EMAIL_1]": "alice@example.test"}
	if setup.chat.preparePrivacyTurn(context.Background(), req, nil, prepared.Message, prepared.Manifest, dictionary, identity, claim, false, false, "") {
		t.Fatal("preparePrivacyTurn(ocr unknown placeholder) = true, want false")
	}
	if !errors.Is(req.PreflightError, pii.ErrPlaceholder) || !errors.Is(req.PreflightError, pii.ErrInvalidResponse) {
		t.Fatalf("preflight error = %v, want wrapped ErrInvalidResponse and ErrPlaceholder", req.PreflightError)
	}
	assertPreflightDiagnostic(t, buffer, []string{"[EMAIL_99]", "Invoice contact"}, "outcome=failed", "step=ocr_text", "reason=placeholder_conflict")
}
