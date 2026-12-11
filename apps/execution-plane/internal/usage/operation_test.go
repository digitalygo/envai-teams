package usage

import (
	"context"
	"encoding/json"
	"testing"
)

func TestWithOperationOverridesPurposeKeepsScope(t *testing.T) {
	base := WithScope(context.Background(), Scope{ProjectID: "prj_01ARZ3NDEKTSV4RRFFQ69G5FAV", APIKeyID: "key_01ARZ3NDEKTSV4RRFFQ69G5FAV", WorkspaceID: "wsp_01ARZ3NDEKTSV4RRFFQ69G5FAV", ChatID: "cht_01ARZ3NDEKTSV4RRFFQ69G5FAV", OriginType: "turn", OriginID: "cmpl_01ARZ3NDEKTSV4RRFFQ69G5FAV", Purpose: "orchestrator", ClaimToken: "claim_01"})
	operation := WithOperation(base, "exa_search")
	scope, ok := FromContext(operation)
	if !ok || scope.Purpose != "exa_search" {
		t.Fatalf("operation scope = %+v, ok=%v", scope, ok)
	}
	if scope.OriginType != "turn" || scope.OriginID != "cmpl_01ARZ3NDEKTSV4RRFFQ69G5FAV" || scope.ClaimToken != "claim_01" {
		t.Fatalf("operation scope lost the turn proof: %+v", scope)
	}
	if baseScope, changed := FromContext(base); !changed || baseScope.Purpose != "orchestrator" {
		t.Fatalf("base scope mutated: %+v", baseScope)
	}
	unscoped := WithOperation(context.Background(), "sprite_exec")
	if _, ok := FromContext(unscoped); ok {
		t.Fatal("operation scope created without a base scope")
	}
}

func TestObservationUnitsRoundTrip(t *testing.T) {
	observed := Observation{Status: "completed", Units: map[string]any{"sprite_ms": 42, "sprite_ram_gb_ms": 21}}
	payload, err := json.Marshal(observed)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var decoded Observation
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if decoded.Units["sprite_ms"] != float64(42) {
		t.Fatalf("units = %v", decoded.Units)
	}
	plain, err := json.Marshal(Observation{Status: "completed"})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if string(plain) == "" || json.Valid(plain) != true {
		t.Fatal("plain observation invalid")
	}
}
