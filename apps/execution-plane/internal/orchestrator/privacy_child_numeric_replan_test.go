package orchestrator

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
)

func TestProtectedChildNumericReplan(t *testing.T) {
	const name = "list_company_counterparties"
	for _, retryWithNumber := range []bool{false, true} {
		caseName := "safe_replan"
		if retryWithNumber {
			caseName = "second_rejection_fails_closed"
		}
		t.Run(caseName, func(t *testing.T) {
			turn := newProtocolTurn(t, displayBoundaryAnalyzer{}, trustProjectA)
			ctx := pii.WithTurn(context.Background(), turn)
			researcher := member("researcher", nil)
			researcher.Agent.ExternalToolsEnabled = []ToolSpec{{Name: name}}
			team := testTeam(nil, researcher)
			goodArgs := `{}`
			if retryWithNumber {
				goodArgs = `{"limit":20}`
			}
			provider := newFakeProvider([]providerHandler{
				respond("", delegateCall("delegate_qa", "Check documents", "Read only", "researcher", "", false)),
				respond("Safe continuation"),
			}, []providerHandler{
				respond("", clientToolCall("call_safe_sibling", name, `{}`), clientToolCall("call_bad", name, `{"limit":20}`)),
				respond("", clientToolCall("call_replan", name, goodArgs)),
				respond("No matching counterparties"),
			})
			rt := newTestRuntime(&fakeResolver{team: team}, provider)
			if err := rt.SetApprovedBudgetMindProjectID(""); err != nil {
				t.Fatal(err)
			}
			def := clientToolDef(name, time.Second)
			def.Parameters = json.RawMessage(`{"type":"object","properties":{"limit":{"type":"integer"}},"additionalProperties":false}`)
			rt.SetClientToolsRegistry(&fakeClientToolsRegistry{defs: []clienttools.Definition{def}})
			broker := clienttools.NewForegroundBroker(&privacySigningCapture{}, "cht_1", "cmpl_1")
			req := testRequest("cht_1", testUser("Consult the document in read only"))
			req.ProjectID, req.CompletionID, req.Anonymize, req.PrivacyTurn, req.ClientTools = trustProjectA, "cmpl_1", true, turn, broker
			var events EventBuffer
			type completed struct {
				result Completion
				err    error
			}
			done := make(chan completed, 1)
			go func() { result, err := rt.ExecuteTurn(ctx, req, &events); done <- completed{result, err} }()
			timer := time.NewTimer(5 * time.Second)
			defer timer.Stop()
			ticker := time.NewTicker(5 * time.Millisecond)
			defer ticker.Stop()
			var outcome completed
			var dispatched int
			observed := map[string]bool{}
			waiting := true
			for waiting {
				select {
				case outcome = <-done:
					waiting = false
				case <-ticker.C:
					for _, e := range events.Events() {
						if e.Type != EventAgentToolRequest {
							continue
						}
						id := e.Payload["call_id"].(string)
						if observed[id] {
							continue
						}
						observed[id] = true
						dispatched++
						if retryWithNumber {
							t.Fatal("rejected numeric proposal was executed")
						}
						if e.Payload["tool_name"] != name {
							t.Fatal("wrong dispatched tool")
						}
						args, _ := e.Payload["args"].(map[string]any)
						if len(args) != 0 {
							t.Fatalf("unexpected dispatched arguments: %v", args)
						}
						if err := broker.Resolve(id, `{"status":"no_data"}`, false); err != nil {
							t.Fatal(err)
						}
					}
				case <-timer.C:
					t.Fatal("turn did not terminate")
				}
			}
			calls := provider.ChildCalls()
			if retryWithNumber {
				if outcome.result.Status != StatusFailed || dispatched != 0 || len(calls) != 2 {
					t.Fatalf("second rejection should fail closed: status=%s dispatches=%d child_calls=%d err=%v", outcome.result.Status, dispatched, len(calls), outcome.err)
				}
			} else {
				if outcome.err != nil || outcome.result.Status != StatusSucceeded || dispatched != 1 || len(calls) != 3 {
					t.Fatalf("replan did not complete: status=%s dispatches=%d child_calls=%d err=%v", outcome.result.Status, dispatched, len(calls), outcome.err)
				}
			}
			if len(calls) < 2 {
				t.Fatal("no replan inference")
			}
			hint := false
			for _, m := range calls[1].messages {
				hint = hint || strings.Contains(m.Content, numericToolReplanHint)
				if len(m.ToolCalls) != 0 || m.Role == "tool" || strings.Contains(m.Content, `"limit":20`) {
					t.Fatal("rejected proposal entered replan history")
				}
			}
			if !hint {
				t.Fatal("no trusted replan hint")
			}
			if !retryWithNumber {
				for _, m := range calls[2].messages {
					if strings.Contains(m.Content, numericToolReplanHint) {
						t.Fatal("replan hint persisted after successful recovery")
					}
				}
			}
		})
	}
}

func TestProtectedChildDoesNotReplanUnauthorizedOrNonNumericFailure(t *testing.T) {
	for _, tc := range []struct{ name, tool, args string }{
		{"not_offered", "unauthorized_tool", `{"limit":20}`},
		{"invalid_placeholder", "list_company_counterparties", `{"query":"[EMAIL_999]"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			turn := newProtocolTurn(t, displayBoundaryAnalyzer{}, trustProjectA)
			ctx := pii.WithTurn(context.Background(), turn)
			researcher := member("researcher", nil)
			researcher.Agent.ExternalToolsEnabled = []ToolSpec{{Name: "list_company_counterparties"}}
			provider := newFakeProvider([]providerHandler{
				respond("", delegateCall("delegate_qa", "Check documents", "Read only", "researcher", "", false)),
			}, []providerHandler{
				respond("", clientToolCall("unsafe_call", tc.tool, tc.args)),
			})
			rt := newTestRuntime(&fakeResolver{team: testTeam(nil, researcher)}, provider)
			if err := rt.SetApprovedBudgetMindProjectID(""); err != nil {
				t.Fatal(err)
			}
			def := clientToolDef("list_company_counterparties", time.Second)
			def.Parameters = json.RawMessage(`{"type":"object","properties":{"limit":{"type":"integer"},"query":{"type":"string"}}}`)
			rt.SetClientToolsRegistry(&fakeClientToolsRegistry{defs: []clienttools.Definition{def}})
			broker := clienttools.NewForegroundBroker(&privacySigningCapture{}, "cht_1", "cmpl_1")
			req := testRequest("cht_1", testUser("Consult the document in read only"))
			req.ProjectID, req.CompletionID, req.Anonymize, req.PrivacyTurn, req.ClientTools = trustProjectA, "cmpl_1", true, turn, broker
			var events EventBuffer
			result, err := rt.ExecuteTurn(ctx, req, &events)
			if result.Status != StatusFailed || len(provider.ChildCalls()) != 1 {
				t.Fatalf("expected no replan and failure, status=%s calls=%d err=%v", result.Status, len(provider.ChildCalls()), err)
			}
			for _, e := range events.Events() {
				if e.Type == EventAgentToolRequest {
					t.Fatal("unsafe proposal dispatched")
				}
			}
		})
	}
}
