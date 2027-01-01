package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
)

func TestProtectedMixedBatchRejectsInvalidDelegationBeforeClientWrite(t *testing.T) {
	for _, tc := range []struct {
		name, prompt  string
		valid, repair bool
	}{
		{"invalid delegation", "Inspect [ORG]", false, false},
		{"valid delegation", "Inspect [ORG_1]", true, false},
		{"repaired delegation", "Inspect [ORG]", true, true},
		{"unknown indexed delegation", "Inspect [ORG_999]", false, false},
		{"repaired unknown indexed delegation", "Inspect [ORG_999]", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			analyzer := &protocolRewritingAnalyzer{}
			turn := newProtocolTurn(t, analyzer, trustProjectA)
			team := testTeam(nil, member("researcher", nil))
			const tool = "create_counterparty_from_document"
			team.Orchestrator.ExternalToolsEnabled = []ToolSpec{{Name: tool}}
			resolver := &fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "orch-model", RoleSubagent: "sub-model"}}
			proposal := func(prompt string) providerHandler {
				return respondUsage("", 10, 20, clientToolCall("call_write", tool, `{"business_name":"[ORG_1]"}`), delegateCall("call_delegate", "Review", prompt, "researcher", "", false))
			}
			handlers := []providerHandler{proposal(tc.prompt)}
			if tc.repair {
				handlers = append(handlers, func(ctx context.Context, call providerCall) (ProviderResponse, error) {
					found := false
					for _, msg := range call.messages {
						if strings.Contains(msg.Content, "previous proposed delegation contained an invalid protected reference") {
							found = true
						}
						if strings.Contains(msg.Content, tc.prompt) {
							t.Error("rejected proposal returned to provider")
						}
					}
					if !found {
						t.Error("missing fixed replan hint")
					}
					return proposal("Inspect [ORG_1]")(ctx, call)
				})
			} else if !tc.valid {
				handlers = append(handlers, proposal(tc.prompt))
			}
			handlers = append(handlers, respondUsage("done", 10, 20))
			provider := newFakeProvider(handlers, []providerHandler{respondUsage("Reviewed", 10, 20)})
			rt := newTestRuntime(resolver, provider)
			def := clientToolDef(tool, time.Second*2)
			def.Parameters = json.RawMessage(`{"type":"object","properties":{"business_name":{"type":"string"}},"required":["business_name"],"additionalProperties":false}`)
			def.PII = clienttools.PIIPolicy{Input: clienttools.PIIFields{"/business_name": clienttools.PIIRequired}}
			rt.SetClientToolsRegistry(&fakeClientToolsRegistry{defs: []clienttools.Definition{def}})
			signer := &protocolSigningCapture{}
			broker := clienttools.NewForegroundBroker(signer, "cht_1", "cmpl_1")
			req := testRequest("cht_1", testUser("hello"))
			req.CompletionID = "cmpl_1"
			req.Anonymize = true
			req.PrivacyTurn = turn
			req.ClientTools = broker
			buf := &EventBuffer{}
			ctx, cancel := context.WithTimeout(pii.WithTurn(context.Background(), turn), 5*time.Second)
			defer cancel()
			done := make(chan struct{})
			var completion Completion
			var runErr error
			go func() { defer close(done); completion, runErr = rt.ExecuteTurn(ctx, req, buf) }()
			calls := map[string]bool{}
			writes := 0
			ticker := time.NewTicker(2 * time.Millisecond)
			defer ticker.Stop()
			process := func() {
				for _, event := range buf.Events() {
					if event.Type != EventAgentToolRequest {
						continue
					}
					id, _ := event.Payload["call_id"].(string)
					if calls[id] {
						continue
					}
					calls[id] = true
					writes++
					if err := broker.Resolve(id, `{"created":true}`, false); err != nil {
						t.Errorf("synthetic broker resolution failed: %v", err)
					}
				}
			}
			for {
				select {
				case <-ticker.C:
					process()
				case <-done:
					process()
					wantCalls := 2
					if tc.repair {
						wantCalls = 3
					}
					if len(provider.ParentCalls()) != wantCalls {
						t.Errorf("parent calls=%d want=%d", len(provider.ParentCalls()), wantCalls)
					}
					if tc.valid {
						if runErr != nil || completion.Status != StatusSucceeded || writes != 1 || !strings.Contains(signer.joined(), "Din Din") {
							t.Fatalf("positive control: status=%s error=%v writes=%d", completion.Status, runErr, writes)
						}
					} else {
						if completion.Status != StatusFailed || writes != 0 || signer.joined() != "" {
							t.Fatalf("invalid delegation: status=%s error=%v writes=%d", completion.Status, runErr, writes)
						}
					}
					return
				case <-ctx.Done():
					t.Fatal("mixed batch did not terminate")
				}
			}
		})
	}
}

func TestUnknownReferenceInUnofferedDelegationIsNotReplanEligible(t *testing.T) {
	turn := newProtocolTurn(t, &protocolRewritingAnalyzer{}, trustProjectA)
	_, _, err := validateAssistantMessageForDisplayDetailed(context.Background(), turn, nil, nil, AssistantMessage{
		ToolCalls: []ToolCall{delegateCall("call_delegate", "Review", "Inspect [ORG_999]", "researcher", "", false)},
	})
	var replan *rejectedDelegateReference
	if !errors.Is(err, pii.ErrPlaceholder) || errors.As(err, &replan) {
		t.Fatalf("unoffered delegate did not fail closed: %v", err)
	}
}
