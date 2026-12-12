package chat

import (
	"context"
	"errors"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
)

const (
	privacyPreflightStepAttachmentModes   = "attachment_modes"
	privacyPreflightStepDictionaryOpen    = "dictionary_open"
	privacyPreflightStepInitialReferences = "initial_references"
	privacyPreflightStepOCRResolve        = "ocr_resolve"
	privacyPreflightStepDirectTextResolve = "direct_text_resolve"
	privacyPreflightStepHistory           = "history"
	privacyPreflightStepDisplayText       = "display_text"
	privacyPreflightStepManifest          = "manifest"
	privacyPreflightStepOCRText           = "ocr_text"
	privacyPreflightStepDirectText        = "direct_text"
	privacyPreflightStepProtectedText     = "protected_text"
	privacyPreflightStepModelContext      = "model_context"
	privacyPreflightStepContextEncode     = "context_encode"
	privacyPreflightStepFinalization      = "finalization"
	privacyPreflightStepUnknown           = "unknown"
)

var privacyPreflightSteps = map[string]bool{
	privacyPreflightStepAttachmentModes:   true,
	privacyPreflightStepDictionaryOpen:    true,
	privacyPreflightStepInitialReferences: true,
	privacyPreflightStepOCRResolve:        true,
	privacyPreflightStepDirectTextResolve: true,
	privacyPreflightStepHistory:           true,
	privacyPreflightStepDisplayText:       true,
	privacyPreflightStepManifest:          true,
	privacyPreflightStepOCRText:           true,
	privacyPreflightStepDirectText:        true,
	privacyPreflightStepProtectedText:     true,
	privacyPreflightStepModelContext:      true,
	privacyPreflightStepContextEncode:     true,
	privacyPreflightStepFinalization:      true,
}

type privacyPreflightTracker struct {
	step string
}

func (t *privacyPreflightTracker) enter(step string) {
	if t == nil || !privacyPreflightSteps[step] {
		return
	}
	t.step = step
}

func (t *privacyPreflightTracker) current() string {
	if t == nil || !privacyPreflightSteps[t.step] {
		return privacyPreflightStepUnknown
	}
	return t.step
}

func safePrivacyPreflightStep(step string) string {
	if privacyPreflightSteps[step] {
		return step
	}
	return privacyPreflightStepUnknown
}

func privacyPreflightReason(err error, outcome string) string {
	if outcome == "succeeded" {
		return "none"
	}
	if outcome == "cancelled" || errors.Is(err, context.Canceled) {
		return "cancelled"
	}
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, pii.ErrPlaceholder):
		return "placeholder_conflict"
	case errors.Is(err, pii.ErrInvalidResponse), errors.Is(err, pii.ErrResponseTooLarge):
		return "invalid_response"
	case errors.Is(err, pii.ErrObserver):
		return "dictionary_observer"
	case errors.Is(err, pii.ErrClaim), errors.Is(err, pii.ErrInvalidClaim):
		return "dictionary_claim"
	case errors.Is(err, pii.ErrRevision), errors.Is(err, pii.ErrDictionaryConflict), errors.Is(err, pii.ErrForkConflict):
		return "dictionary_revision"
	case errors.Is(err, pii.ErrCorrupt), errors.Is(err, pii.ErrInvalidDictionary), errors.Is(err, pii.ErrInvalidKey), errors.Is(err, pii.ErrDictionaryLimit), errors.Is(err, pii.ErrExpired), errors.Is(err, pii.ErrNotFound):
		return "dictionary_invalid"
	case errors.Is(err, pii.ErrBusy):
		return "analyzer_busy"
	case errors.Is(err, pii.ErrRequestTooLarge):
		return "analyzer_request_too_large"
	case errors.Is(err, pii.ErrUnavailable), errors.Is(err, pii.ErrTransport), errors.Is(err, pii.ErrStatus), errors.Is(err, pii.ErrUnauthorized), errors.Is(err, pii.ErrPinnedTransportRequired):
		return "analyzer_unavailable"
	case errors.Is(err, pii.ErrUnsupportedJSON):
		return "unsupported_json"
	case errors.Is(err, pii.ErrInvalidText):
		return "invalid_text"
	case errors.Is(err, pii.ErrInvalidFile), errors.Is(err, pii.ErrFileTooLarge):
		return "invalid_file"
	case errors.Is(err, pii.ErrPrivacyBoundary):
		return "privacy_boundary"
	case errors.Is(err, pii.ErrInvalidScope):
		return "invalid_scope"
	case errors.Is(err, ErrPrivacyUnavailable):
		return "service_unavailable"
	case errors.Is(err, ErrPrivacyNativeAttachment):
		return "native_attachment"
	case errors.Is(err, ErrProtectedOCRUnavailable):
		return "protected_ocr_unavailable"
	case errors.Is(err, ErrProtectedOCRInvalid):
		return "protected_ocr_invalid"
	case errors.Is(err, ErrProtectedTextUnavailable):
		return "protected_text_unavailable"
	case errors.Is(err, ErrProtectedTextInvalid):
		return "protected_text_invalid"
	case errors.Is(err, ErrDirectTextUnavailable):
		return "direct_text_unavailable"
	case errors.Is(err, ErrDirectTextInvalid):
		return "direct_text_invalid"
	case errors.Is(err, ErrAttachmentContext):
		return "attachment_context"
	default:
		return "unknown"
	}
}
