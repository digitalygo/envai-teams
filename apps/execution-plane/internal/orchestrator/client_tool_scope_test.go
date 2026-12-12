package orchestrator

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
)

func TestProtectEventLeavesScopedSignatureUntouched(t *testing.T) {
	t.Parallel()
	payload := map[string]any{
		"call_id":   "tc_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		"tool_name": "send_email",
		"kind":      "client",
		"args":      map[string]any{"to": "[EMAIL_1]", "count": float64(42)},
		"signature": map[string]any{
			"alg": "EdDSA",
			"kid": "sig_test",
			"sig": "legacy-synthetic",
			"scoped": map[string]any{
				"version": 1,
				"kid":     "sig_test",
				"sig":     "scoped-synthetic",
			},
		},
	}
	event := NewEvent(EventAgentToolRequest, nil, payload)
	before, err := json.Marshal(event.Payload)
	if err != nil {
		t.Fatal(err)
	}
	service, turn := newPrivacyRuntimeTurn(t, privacyNumericAnalyzer{}, "cht_1", "cmpl_1")
	_ = service
	turnID := "cmpl_1"
	event.TurnID = &turnID
	protected, err := ProtectEvent(pii.WithTurn(context.Background(), turn), turn, event)
	if err != nil {
		t.Fatal(err)
	}
	after, err := json.Marshal(protected.Payload)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatalf("ProtectEvent changed signature or args: before %s after %s", before, after)
	}
	scoped := protected.Payload["signature"].(map[string]any)["scoped"].(map[string]any)
	if scoped["version"] != 1 || scoped["kid"] != "sig_test" || scoped["sig"] != "scoped-synthetic" {
		t.Fatalf("scoped after protect = %v", scoped)
	}
	_ = clienttools.ScopedSignatureVersion
}
