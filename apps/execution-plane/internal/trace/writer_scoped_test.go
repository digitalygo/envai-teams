package trace

import (
	"testing"
)

func TestSanitizeScopedClientToolRequest(t *testing.T) {
	t.Parallel()
	request := map[string]any{
		"call_id":   "tc_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		"tool_name": "send_email",
		"kind":      "client",
		"args":      map[string]any{"to": "synthetic@example.test", "body": "secret body"},
		"signature": map[string]any{
			"alg": "EdDSA",
			"kid": "sig_01ARZ3NDEKTSV4RRFFQ69G5FAV",
			"sig": "legacy-synthetic-sig",
			"scoped": map[string]any{
				"version": 1,
				"kid":     "sig_01ARZ3NDEKTSV4RRFFQ69G5FBV",
				"sig":     "scoped-synthetic-sig",
			},
		},
	}
	requestCopy := cloneForSanitizeTest(request)
	got := Sanitize(request)
	if !payloadsEqual(request, requestCopy) {
		t.Error("Sanitize() mutated its input payload")
	}
	if got["args"] != nil {
		t.Errorf("Sanitize() kept args: %v", got["args"])
	}
	sig, ok := got["signature"].(map[string]any)
	if !ok {
		t.Fatalf("Sanitize() dropped the signature block: %v", got)
	}
	if sig["alg"] != "EdDSA" || sig["kid"] != "sig_01ARZ3NDEKTSV4RRFFQ69G5FAV" {
		t.Errorf("legacy signature = %v, want alg and kid kept", sig)
	}
	if sig["sig"] != nil {
		t.Errorf("Sanitize() kept legacy sig: %v", sig["sig"])
	}
	scoped, ok := sig["scoped"].(map[string]any)
	if !ok {
		t.Fatalf("Sanitize() dropped scoped block: %v", sig)
	}
	if scoped["version"] != 1 || scoped["kid"] != "sig_01ARZ3NDEKTSV4RRFFQ69G5FBV" {
		t.Errorf("scoped = %v, want version and kid kept", scoped)
	}
	if scoped["sig"] != nil {
		t.Errorf("Sanitize() kept scoped sig: %v", scoped["sig"])
	}
	assertNoKeys(t, got, []string{"args"})
}
