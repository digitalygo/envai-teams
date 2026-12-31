package orchestrator

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
)

type childNumericFailureAnalyzer struct{ displayBoundaryAnalyzer }

func (a childNumericFailureAnalyzer) Analyze(ctx context.Context, text string, dictionary map[string]string) (string, map[string]string, error) {
	if text == "20" {
		return "", nil, errors.New("fixture PII failure")
	}
	return a.displayBoundaryAnalyzer.Analyze(ctx, text, dictionary)
}

// A none field is never analyzed, whereas required numeric and textual
// fields are projected exactly once. Failure of a required analyzer field
// rejects the entire proposal before the safe sibling can execute.
func TestProtectedChildNumericPolicy(t *testing.T) {
	const name = "list_company_counterparties"
	for _, tc := range []struct {
		name, args, expectedJSON string
		mode                     clienttools.PIIMode
		wantFailure              bool
	}{
		{"none_typed_integer", `{"limit":20}`, `{"limit":20}`, clienttools.PIINone, false},
		{"required_typed_integer", `{"limit":20}`, `{"limit":20}`, clienttools.PIIRequired, false},
		{"required_analyzer_failure", `{"limit":20}`, "", clienttools.PIIRequired, true},
		{"required_text_number", `{"limit":"20"}`, `{"limit":"20"}`, clienttools.PIIRequired, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var analyzer pii.Analyzer = displayBoundaryAnalyzer{}
			if tc.wantFailure {
				analyzer = childNumericFailureAnalyzer{}
			}
			turn := newProtocolTurn(t, analyzer, trustProjectA)
			ctx := pii.WithTurn(context.Background(), turn)
			researcher := member("researcher", nil)
			researcher.Agent.ExternalToolsEnabled = []ToolSpec{{Name: name}}
			team := testTeam(nil, researcher)
			provider := newFakeProvider([]providerHandler{
				respond("", delegateCall("delegate_qa", "Check documents", "Read only", "researcher", "", false)),
				respond("Safe continuation"),
			}, []providerHandler{
				respond("", clientToolCall("call_safe_sibling", name, `{}`), clientToolCall("call_candidate", name, tc.args)),
				respond("No matching counterparties"),
			})
			rt := newTestRuntime(&fakeResolver{team: team}, provider)
			if err := rt.SetApprovedBudgetMindProjectID(""); err != nil {
				t.Fatal(err)
			}
			def := clientToolDef(name, time.Second)
			def.Parameters = json.RawMessage(`{"type":"object","properties":{"limit":{"type":["integer","string"]}},"additionalProperties":false}`)
			def.PII = clienttools.PIIPolicy{Input: clienttools.PIIFields{"/limit": tc.mode}}
			rt.SetClientToolsRegistry(&fakeClientToolsRegistry{defs: []clienttools.Definition{def}})
			publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
			if err != nil {
				t.Fatal(err)
			}
			broker := clienttools.NewForegroundBroker(clienttools.NewSigner(pagingFixtureKey{private: privateKey}), "cht_1", "cmpl_1")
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
			observed := map[string]string{}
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
						if _, exists := observed[id]; exists {
							continue
						}
						if tc.wantFailure {
							t.Fatal("rejected batch dispatched")
						}
						if e.Payload["tool_name"] != name || !strings.HasPrefix(id, "tc_") || e.Payload["signature"] == nil {
							t.Fatal("wrong signed child tool or correlation")
						}
						raw, err := json.Marshal(e.Payload["args"])
						if err != nil {
							t.Fatal(err)
						}
						if string(raw) != "{}" && string(raw) != tc.expectedJSON {
							t.Fatalf("unexpected dispatched arguments: %s", raw)
						}
						canonical, err := clienttools.CanonicalizeJSON(raw)
						if err != nil {
							t.Fatal(err)
						}
						sign := e.Payload["signature"].(map[string]any)
						signature, err := base64.RawURLEncoding.DecodeString(sign["sig"].(string))
						if err != nil || sign["alg"] != "EdDSA" || sign["kid"] != "fixture" || !ed25519.Verify(publicKey, []byte(id+"\n"+name+"\n"+string(canonical)), signature) {
							t.Fatal("invalid child dispatch signature")
						}
						observed[id] = string(raw)
						if err := broker.Resolve(id, `{"status":"no_data"}`, false); err != nil {
							t.Fatal(err)
						}
					}
				case <-timer.C:
					t.Fatal("turn did not terminate")
				}
			}
			calls := provider.ChildCalls()
			if tc.wantFailure {
				if outcome.result.Status != StatusFailed || len(observed) != 0 || len(calls) != 1 || len(eventsOfType(events.Events(), EventAgentToolRequest)) != 0 {
					t.Fatalf("required analyzer failure did not fail atomically: status=%s dispatches=%d calls=%d err=%v", outcome.result.Status, len(observed), len(calls), outcome.err)
				}
				return
			}
			if outcome.err != nil || outcome.result.Status != StatusSucceeded || len(observed) != 2 || len(calls) != 2 {
				t.Fatalf("valid tool calls did not complete: status=%s dispatches=%d calls=%d err=%v", outcome.result.Status, len(observed), len(calls), outcome.err)
			}
			want := tc.expectedJSON
			if tc.mode == clienttools.PIIRequired {
				want = `{"limit":"[AMOUNT_1]"}`
			}
			projected, pairs := false, map[string]bool{}
			for _, m := range calls[1].messages {
				if strings.Contains(m.Content, numericToolReplanHint) {
					t.Fatal("valid policy call received obsolete replan hint")
				}
				for _, c := range m.ToolCalls {
					if !strings.HasPrefix(c.ID, "ctok_") || c.ID == "call_safe_sibling" || c.ID == "call_candidate" {
						t.Fatal("model history lost protected correlation")
					}
					pairs[c.ID] = false
					if c.Arguments == want {
						projected = true
					}
				}
				if m.Role == "tool" {
					if _, ok := pairs[m.ToolCallID]; !ok {
						t.Fatal("tool result lost correlation")
					}
					pairs[m.ToolCallID] = true
				}
			}
			if !projected || len(pairs) != 2 {
				t.Fatal("missing policy projection or pair")
			}
			for _, closed := range pairs {
				if !closed {
					t.Fatal("unclosed tool call in model history")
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
				respond("No data obtained"),
			}, []providerHandler{
				respond("", clientToolCall("unsafe_call", tc.tool, tc.args)),
				respond("Tool not authorized"),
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
			calls := provider.ChildCalls()
			if tc.name == "not_offered" {
				// An unauthorized but syntactically valid proposal returns an
				// ordinary forbidden-tool result, never a numeric recovery hint.
				if result.Status != StatusSucceeded || err != nil || len(calls) != 2 {
					t.Fatalf("unexpected forbidden continuation: status=%s calls=%d err=%v", result.Status, len(calls), err)
				}
				forbidden := false
				for _, m := range calls[1].messages {
					if strings.Contains(m.Content, numericToolReplanHint) {
						t.Fatal("unauthorized proposal triggered numeric replan")
					}
					forbidden = forbidden || m.Role == "tool" && strings.Contains(m.Content, "forbidden_tool")
				}
				if !forbidden {
					t.Fatal("unauthorized proposal not rejected")
				}
			} else if result.Status != StatusFailed || len(calls) != 1 {
				t.Fatalf("expected no replan and fail-closed invalid placeholder, status=%s calls=%d err=%v", result.Status, len(calls), err)
			}
			for _, e := range events.Events() {
				if e.Type == EventAgentToolRequest {
					t.Fatal("unsafe proposal dispatched")
				}
			}
		})
	}
}
