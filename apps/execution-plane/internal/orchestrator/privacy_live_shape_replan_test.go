package orchestrator

import (
	"context"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
)

func TestGenericFieldPolicyWildcardShapes(t *testing.T) {
	turn := newTrustTurn(t, trustProjectA)
	tool := Tool{Name: "lookup_rows", Kind: ToolKindClient,
		Parameters: map[string]any{"type": "object", "properties": map[string]any{"rows": map[string]any{"type": "array", "items": map[string]any{"type": "object", "properties": map[string]any{"id": map[string]any{"type": "integer"}, "name": map[string]any{"type": "string"}}}}}},
		PII:        clienttools.PIIPolicy{Input: clienttools.PIIFields{"/rows/*/name": clienttools.PIIRequired}}}
	msg, _, err := validateAssistantMessageForDisplayDetailed(context.Background(), turn, nil, []Tool{tool}, AssistantMessage{ToolCalls: []ToolCall{{ID: "call_fixture", Name: tool.Name, Arguments: `{"rows":[{"id":123456789,"name":"Din Din"},{"id":17,"name":"Din Din"}]}`}}})
	if err != nil {
		t.Fatal(err)
	}
	if msg.ToolCalls[0].Arguments != `{"rows":[{"id":123456789,"name":"[ORG_1]"},{"id":17,"name":"[ORG_1]"}]}` {
		t.Fatal("wildcard changed nonselected fields")
	}
}
