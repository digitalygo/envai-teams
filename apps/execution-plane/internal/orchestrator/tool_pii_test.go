package orchestrator

import (
	"context"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
	"strings"
	"testing"
)

func TestToolPIIPolicyProviderProjection(t *testing.T) {
	analyzer := &protocolRewritingAnalyzer{}
	service, err := pii.NewService(analyzer, newPrivacyTestStore())
	if err != nil {
		t.Fatal(err)
	}
	turn, err := service.Begin(context.Background(), pii.Scope{ProjectID: trustProjectA, WorkspaceID: "wsp_1", ChatID: "cht_1"}, pii.Claim{TurnID: "cmpl_1", APIKeyID: "key_1", Token: "claim_1", Fence: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	tool := Tool{Name: "lookup", Kind: ToolKindClient, PII: clienttools.PIIPolicy{Input: clienttools.PIIFields{"/name": clienttools.PIIRequired, "/other": clienttools.PIIOptional}}}
	call := ToolCall{ID: "call_1", Name: "lookup", Arguments: `{"name":"Din Din","other":"Din Din","limit":20}`}
	msg, _, err := validateAssistantMessageForDisplayDetailed(context.Background(), turn, nil, []Tool{tool}, AssistantMessage{ToolCalls: []ToolCall{call}})
	if err != nil {
		t.Fatal(err)
	}
	args := msg.ToolCalls[0].Arguments
	if !strings.Contains(args, `"limit":20`) || !strings.Contains(args, `"other":"Din Din"`) || !strings.Contains(args, `"name":"[ORG_1]"`) {
		t.Fatalf("args=%s", args)
	}
	ctx := WithToolPIIFields(context.Background(), map[string]clienttools.PIISelection{"lookup": {Input: []string{"/other"}}})
	msg, _, err = validateAssistantMessageForDisplayDetailed(ctx, turn, nil, []Tool{tool}, AssistantMessage{ToolCalls: []ToolCall{call}})
	if err != nil || strings.Contains(msg.ToolCalls[0].Arguments, "Din Din") {
		t.Fatalf("optional not protected: %v %v", msg, err)
	}
}
