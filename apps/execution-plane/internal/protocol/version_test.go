package protocol

import (
	"encoding/json"
	"math"
	"net/http/httptest"
	"testing"
)

func TestSelectionIsExactAndAcknowledged(t *testing.T) {
	for _, tc := range []struct {
		headers []string
		version int
		valid   bool
	}{
		{nil, 2, true}, {[]string{"2"}, 2, true}, {[]string{"3"}, 3, true}, {[]string{""}, 0, false}, {[]string{" 3"}, 0, false}, {[]string{"03"}, 0, false}, {[]string{"3,2"}, 0, false}, {[]string{"3", "3"}, 0, false},
	} {
		request := httptest.NewRequest("GET", "/", nil)
		for _, v := range tc.headers {
			request.Header.Add(Header, v)
		}
		version, valid := Selected(request)
		if version != tc.version || valid != tc.valid {
			t.Fatal(tc, version, valid)
		}
	}
	response := httptest.NewRecorder()
	Acknowledge(response, 3)
	if response.Header().Get(Header) != "3" || response.Header().Get("Vary") != Header {
		t.Fatal(response.Header())
	}
}

func TestLegacyCostsRequireTruthyCompleteNumericAmounts(t *testing.T) {
	for _, amount := range []any{float64(0), float64(.125), float32(0), int(0), int64(0), json.Number("0")} {
		data := map[string]any{"cost": amount, "chat_cost": amount, "usage": map[string]any{"cost_usd": amount}, "chat_usage": map[string]any{"cost_usd": amount}}
		for _, event := range []string{"turn.completed", "turn.failed", "turn.cancelled", "agent.done", "agent.tool.complete", "agent.other"} {
			if !LegacyCosts(event, data) {
				t.Fatal(event, data)
			}
		}
	}
	for _, amount := range []any{nil, "0", json.Number("nope"), -1, math.NaN(), math.Inf(1)} {
		if finiteAmount(amount) {
			t.Fatal(amount)
		}
		if LegacyCosts("agent.done", map[string]any{"usage": map[string]any{"cost_usd": amount}}) {
			t.Fatal(amount)
		}
	}
	if LegacyCosts("turn.completed", map[string]any{}) || LegacyCosts("agent.done", map[string]any{"usage": "wrong"}) || LegacyCosts("other", map[string]any{"cost": nil}) || LegacyCosts("other", map[string]any{"usage": nil}) {
		t.Fatal("invalid legacy amount accepted")
	}
	if !LegacyCosts("ping", map[string]any{}) {
		t.Fatal("ping invalid")
	}
}
