package gateway

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestCapabilitiesContract verifies the advertised protocol surface: version
// 2, turn/agent families, the actual emitted event set (no run.* events,
// no client-tool/artifact/escalation leftovers) and the feature list.
func TestCapabilitiesContract(t *testing.T) {
	a := &api{}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/capabilities", nil)
	a.capabilities(rec, req)

	var body struct {
		ProtocolVersion int      `json:"protocol_version"`
		Families        []string `json:"families"`
		EventTypes      []string `json:"event_types"`
		Features        []string `json:"features"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode capabilities: %v", err)
	}
	if body.ProtocolVersion != 2 {
		t.Errorf("protocol_version = %d, want 2", body.ProtocolVersion)
	}

	wantFamilies := map[string]bool{"turn": true, "agent": true}
	if len(body.Families) != len(wantFamilies) {
		t.Errorf("families = %v, want [turn agent]", body.Families)
	}
	for _, f := range body.Families {
		if !wantFamilies[f] {
			t.Errorf("unexpected family %q", f)
		}
	}

	wantEvents := []string{
		"ping",
		"turn.started",
		"turn.completed",
		"turn.cancelled",
		"turn.failed",
		"turn.steered",
		"agent.started",
		"agent.plan",
		"agent.text.delta",
		"agent.text.done",
		"agent.reasoning.delta",
		"agent.reasoning.done",
		"agent.delegated",
		"agent.tool.start",
		"agent.tool.delta",
		"agent.tool.complete",
		"agent.done",
		"agent.failed",
		"approval.request",
		"approval.response",
		"approval.expire",
	}
	gotEvents := make(map[string]bool, len(body.EventTypes))
	for _, e := range body.EventTypes {
		gotEvents[e] = true
	}
	for _, want := range wantEvents {
		if !gotEvents[want] {
			t.Errorf("event_types missing %q", want)
		}
	}
	if len(body.EventTypes) != len(wantEvents) {
		t.Errorf("event_types = %v, want exactly %v", body.EventTypes, wantEvents)
	}
	for _, e := range body.EventTypes {
		if len(e) >= 4 && e[:4] == "run." {
			t.Errorf("event_types contains removed run.* event %q", e)
		}
	}

	got := make(map[string]bool, len(body.Features))
	for _, f := range body.Features {
		got[f] = true
	}
	for _, want := range []string{"replay", "fork", "steer", "ping", "background_delegation"} {
		if !got[want] {
			t.Errorf("features missing %q", want)
		}
	}
	if got["restore"] {
		t.Error("features still advertise restore")
	}
	if got["approval"] {
		t.Error("features still advertise approval (stub only)")
	}
	if got["client_tools"] {
		t.Error("features still advertise client_tools")
	}
}
