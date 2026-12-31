package orchestrator

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
)

func genericFieldTool() Tool {
	return Tool{Name: "lookup_records", Kind: ToolKindClient,
		Parameters: map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{
			"limit":  map[string]any{"type": "integer", "minimum": 1, "maximum": 100},
			"offset": map[string]any{"type": "integer", "minimum": 0},
			"id":     map[string]any{"type": "string"},
			"query":  map[string]any{"type": "string"},
			"note":   map[string]any{"type": "string"},
		}},
		PII: clienttools.PIIPolicy{Input: clienttools.PIIFields{"/query": clienttools.PIIRequired, "/note": clienttools.PIIOptional, "/id": clienttools.PIINone}, Output: clienttools.PIIFields{"/name": clienttools.PIIRequired, "/notes": clienttools.PIIOptional}}}
}

func TestGenericNumericAndIdentifierPolicy(t *testing.T) {
	turn := newTrustTurn(t, trustProjectA)
	tool := genericFieldTool()
	for _, tc := range []struct {
		name       string
		selectNote bool
		expected   string
	}{
		{"default", false, "Din Din"}, {"opt-in", true, "[ORG_1]"}, {"next-turn-default", false, "Din Din"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			if tc.selectNote {
				ctx = WithToolPIIFields(ctx, map[string]clienttools.PIISelection{tool.Name: {Input: []string{"/note"}}})
			}
			raw := ToolCall{ID: "call_numeric", Name: tool.Name, Arguments: `{"limit":17,"offset":123456789,"id":"Din Din","query":"Din Din","note":"Din Din"}`}
			result, _, err := validateAssistantMessageForDisplayDetailed(ctx, turn, nil, []Tool{tool}, AssistantMessage{ToolCalls: []ToolCall{raw}})
			if err != nil {
				t.Fatal(err)
			}
			var args map[string]any
			if err := json.Unmarshal([]byte(result.ToolCalls[0].Arguments), &args); err != nil {
				t.Fatal(err)
			}
			if args["limit"] != float64(17) || args["offset"] != float64(123456789) || args["id"] != "Din Din" || args["query"] != "[ORG_1]" || args["note"] != tc.expected {
				t.Fatal("incorrect field projection")
			}
			local, err := prepareToolDispatch(ctx, turn, result.ToolCalls)
			if err != nil || len(local) != 1 {
				t.Fatal(err)
			}
			if strings.Contains(local[0].Arguments, "[ORG_1]") || !strings.Contains(local[0].Arguments, `"limit":17`) {
				t.Fatal("local arguments not resolved")
			}
			if raw.ID != "call_numeric" || strings.Contains(raw.Arguments, "[ORG_1]") {
				t.Fatal("mutated original proposal")
			}
		})
	}
}

func TestGenericPolicySchemaAndSelectionFailures(t *testing.T) {
	tool := genericFieldTool()
	for _, tc := range []struct {
		name, args string
		fields     []string
	}{
		{"wrong type", `{"limit":"17"}`, nil}, {"outside schema", `{"limit":101}`, nil}, {"negative", `{"offset":-1}`, nil},
		{"extra property", `{"unexpected":17}`, nil}, {"duplicate keys", `{"query":"one","query":"two"}`, nil},
		{"unknown placeholder", `{"query":"[ORG_999]"}`, nil}, {"opt-in required", `{"query":"Din Din"}`, []string{"/query"}},
		{"opt-in none", `{"id":"Din Din"}`, []string{"/id"}}, {"opt-in undeclared", `{"limit":17}`, []string{"/limit"}},
		{"duplicate selection", `{"note":"Din Din"}`, []string{"/note", "/note"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			turn := newTrustTurn(t, trustProjectA)
			ctx := WithToolPIIFields(context.Background(), map[string]clienttools.PIISelection{tool.Name: {Input: tc.fields}})
			msg, _, err := validateAssistantMessageForDisplayDetailed(ctx, turn, nil, []Tool{tool}, AssistantMessage{ToolCalls: []ToolCall{{ID: "call_fixture", Name: tool.Name, Arguments: tc.args}}})
			if err == nil || len(msg.ToolCalls) != 0 {
				t.Fatal("invalid field or schema accepted")
			}
		})
	}
}

func TestGenericPolicyLiveBindingScopeAndDigest(t *testing.T) {
	ctx := context.Background()
	turn := newTrustTurn(t, trustProjectA)
	tool := genericFieldTool()
	msg, _, err := validateAssistantMessageForDisplayDetailed(ctx, turn, nil, []Tool{tool}, AssistantMessage{ToolCalls: []ToolCall{{ID: "call_fixture", Name: tool.Name, Arguments: `{"query":"Din Din","limit":17}`}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		scope  *pii.Turn
		modify func(*ToolCall)
	}{
		{"wrong project", newTrustTurn(t, trustProjectB), nil},
		{"wrong correlation", turn, func(c *ToolCall) { c.ID = "other" }},
		{"wrong tool", turn, func(c *ToolCall) { c.Name = "other" }},
		{"tampered arguments", turn, func(c *ToolCall) { c.Arguments = `{"query":"[ORG_1]","limit":18}` }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			candidate := msg.ToolCalls[0]
			if tc.modify != nil {
				tc.modify(&candidate)
			}
			if got, err := prepareToolDispatch(ctx, tc.scope, []ToolCall{candidate}); got != nil || err == nil {
				t.Fatal("invalid binding escaped")
			}
		})
	}
}
