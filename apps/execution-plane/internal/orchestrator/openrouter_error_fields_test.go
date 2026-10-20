package orchestrator

import (
	"strings"
	"testing"
)

func TestSafeProviderErrorFieldsRejectsUnparseableBodies(t *testing.T) {
	t.Parallel()
	for _, body := range []string{"not json at all", `{"other":{"code":429}}`, ""} {
		if fields := safeProviderErrorFields(body); fields.Code != "" || fields.RequestID != "" {
			t.Errorf("safeProviderErrorFields(%q) = %+v, want zero fields", body, fields)
		}
	}
	if fields := parseSafeProviderError([]byte("nope")); fields.Code != "" || fields.RequestID != "" {
		t.Errorf("parseSafeProviderError = %+v, want zero fields", fields)
	}
}

func TestSafeProviderErrorFieldsReadsTopLevelErrorObject(t *testing.T) {
	t.Parallel()
	fields := safeProviderErrorFields(`{"code":"provider_overloaded","request_id":"req_abc123"}`)
	if fields.Code != "provider_overloaded" || fields.RequestID != "req_abc123" {
		t.Errorf("fields = %+v, want code and request id from the bare error object", fields)
	}
}

func TestStableProviderCodeRejectsUnsafeValues(t *testing.T) {
	t.Parallel()
	for _, raw := range []any{1.5, 99.0, 600.0, true, nil, []any{"x"}, "9starts-with-digit", "has space", strings.Repeat("a", 65)} {
		if code := stableProviderCode(raw); code != "" {
			t.Errorf("stableProviderCode(%v) = %q, want empty", raw, code)
		}
	}
	if code := stableProviderCode("insufficient_credits"); code != "insufficient_credits" {
		t.Errorf("stableProviderCode = %q", code)
	}
}
