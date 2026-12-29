package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/fakesystem"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
)

type rootNumericRefusalAnalyzer struct{}

func (rootNumericRefusalAnalyzer) Analyze(ctx context.Context, text string, dictionary map[string]string) (string, map[string]string, error) {
	if text == "23" {
		return "", nil, errors.New("synthetic analyzer outage")
	}
	return displayBoundaryAnalyzer{}.Analyze(ctx, text, dictionary)
}

// Mimics a provider that streams text before returning its final tool proposal.
type rootRefusalStreamingProvider struct{ *fakeProvider }

func (p rootRefusalStreamingProvider) ChatStream(ctx context.Context, model string, messages []Message, tools []Tool, onDelta func(string) error) (ProviderResponse, error) {
	result, err := p.Chat(ctx, model, messages, tools)
	if err != nil {
		return result, err
	}
	if onDelta != nil && result.Message.Content != "" {
		if err := onDelta(result.Message.Content); err != nil {
			return result, err
		}
	}
	return result, nil
}

func TestRootRepeatedNumericRefusalAfterVerifiedClientResult(t *testing.T) {
	const firstTool = "list_contracts"
	const secondTool = "qa_authorized_search"
	for _, tc := range []struct {
		name, second, args string
		final              providerHandler
		succeeds           bool
		expectSummary      bool
	}{
		{"final_summary", secondTool, `{"year":21,"query":"synthetic"}`, respondUsage("The verified evidence can be summarized.", 7, 3), true, true},
		{"final_tool_attempt", secondTool, `{"year":21,"query":"synthetic"}`, respond("Never display extra tool answer", clientToolCall("forbidden_final_id", firstTool, `{"limit":22,"title":"unsafe final"}`)), true, false},
		{"empty_final", secondTool, `{"year":21,"query":"synthetic"}`, respond(""), true, false},
		{"unknown_second", "unknown_tool_inventory", `{"year":21,"query":"synthetic"}`, nil, false, false},
		{"denied_second", "qa_unoffered_search", `{"year":21,"query":"synthetic"}`, nil, false, false},
		{"true_analyzer_outage", secondTool, `{"year":23,"query":"synthetic"}`, nil, false, false},
		{"long_digit_second", secondTool, `{"year":123456789,"query":"synthetic"}`, nil, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			turn := newProtocolTurn(t, rootNumericRefusalAnalyzer{}, trustProjectA)
			ctx := pii.WithTurn(context.Background(), turn)
			team := testTeam(nil, member("researcher", nil))
			team.Orchestrator.ExternalToolsEnabled = []ToolSpec{{Name: firstTool}, {Name: secondTool}}
			handlers := []providerHandler{
				respond("", clientToolCall("rejected_first_id", firstTool, `{"limit":20,"title":"synthetic"}`)),
				respond("", clientToolCall("verified_call_id", firstTool, `{"title":"synthetic"}`)),
				respond("", clientToolCall("refused_safe_sibling_id", firstTool, `{}`), clientToolCall("rejected_second_id", tc.second, tc.args)),
			}
			inbox := NewDeliveryInbox(2)
			if tc.final != nil {
				handlers = append(handlers, func(ctx context.Context, call providerCall) (ProviderResponse, error) {
					if err := inbox.Admit(ctx, SyntheticInput{Content: "additional user input"}, nil, nil); !errors.Is(err, ErrDeliveryInboxClosed) {
						t.Fatal("final-only delivery must be sealed before inference")
					}
					return tc.final(ctx, call)
				})
			}
			provider := newFakeProvider(handlers, nil)
			var runtimeProvider Provider = provider
			if tc.succeeds {
				runtimeProvider = rootRefusalStreamingProvider{provider}
			}
			rt := newTestRuntime(&fakeResolver{team: team}, runtimeProvider)
			if err := rt.SetApprovedBudgetMindProjectID(""); err != nil {
				t.Fatal(err)
			}
			first := clientToolDef(firstTool, time.Second)
			first.Parameters = json.RawMessage(`{"type":"object","properties":{"limit":{"type":"integer"},"title":{"type":"string"}},"additionalProperties":false}`)
			second := clientToolDef(secondTool, time.Second)
			second.Parameters = json.RawMessage(`{"type":"object","properties":{"year":{"type":"integer"},"query":{"type":"string"}},"additionalProperties":false}`)
			denied := clientToolDef("qa_unoffered_search", time.Second)
			denied.Parameters = second.Parameters
			rt.SetClientToolsRegistry(&fakeClientToolsRegistry{defs: []clienttools.Definition{first, second, denied}})
			broker := clienttools.NewForegroundBroker(&privacySigningCapture{}, "cht_1", "cmpl_1")
			req := testRequest("cht_1", testUser("Use the requested constraints"))
			req.ProjectID, req.CompletionID, req.Anonymize, req.PrivacyTurn, req.ClientTools = trustProjectA, "cmpl_1", true, turn, broker
			req.Filesystem = fakesystem.NewMemory("wsp_1")
			req.DeliveryInbox = inbox
			var persisted []Message
			req.HistoryAppend = func(msgs []Message) { persisted = append(persisted, cloneMessages(msgs)...) }
			var events EventBuffer
			var result Completion
			var execErr error
			done := make(chan struct{})
			go func() { defer close(done); result, execErr = rt.ExecuteTurn(ctx, req, &events) }()
			request := waitForEvent(t, &events, EventAgentToolRequest)
			args, _ := request.Payload["args"].(map[string]any)
			if len(args) != 1 || args["title"] != "synthetic" {
				t.Fatal("only corrected title may dispatch")
			}
			if err := broker.Resolve(request.Payload["call_id"].(string), `{"status":"ok","description":"verified evidence"}`, false); err != nil {
				t.Fatal(err)
			}
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("turn did not terminate")
			}
			if len(eventsOfType(events.Events(), EventAgentToolRequest)) != 1 {
				t.Fatal("refused batch or extra tool was dispatched")
			}
			calls := provider.ParentCalls()
			if tc.succeeds {
				if result.Status != StatusSucceeded || execErr != nil || len(calls) != 4 {
					t.Fatalf("expected one bounded final refusal response, status=%s calls=%d err=%v", result.Status, len(calls), execErr)
				}
				last := calls[3]
				if len(last.tools) != 0 {
					t.Fatal("final refusal inference has tools")
				}
				if !strings.Contains(mustJSONRootRefusal(t, last.messages), "verified evidence") {
					t.Fatal("verified evidence missing from final context")
				}
				textDone, ok := lastEventOfType(events.Events(), EventAgentTextDone)
				if !ok {
					t.Fatal("missing final response")
				}
				final, _ := textDone.Payload["text"].(string)
				if !strings.Contains(strings.ToLower(final), "numeric argument") || !strings.Contains(strings.ToLower(final), "could not") {
					t.Fatal("missing deterministic limitation")
				}
				if tc.expectSummary && (result.Usage.PromptTokens < 7 || result.Usage.CompletionTokens < 3) {
					t.Fatal("bounded final inference usage not accounted")
				}
				if strings.Contains(final, "The verified evidence can be summarized.") != tc.expectSummary {
					t.Fatal("safe final response handling mismatch")
				}
				if strings.Contains(final, "Never display extra tool answer") {
					t.Fatal("unexpected tool response exposed")
				}
			} else if result.Status != StatusFailed || len(calls) != 3 {
				t.Fatalf("ineligible privacy failure must remain terminal: status=%s calls=%d", result.Status, len(calls))
			}
			for _, c := range calls {
				assertNoRejectedRootProposal(t, mustJSONRootRefusal(t, c.messages))
			}
			assertNoRejectedRootProposal(t, mustJSONRootRefusal(t, persisted))
			for _, ev := range events.Events() {
				// Dictionary deltas intentionally carry the protected per-chat mapping to the authorized client.
				if ev.Type == EventTurnDictionaryDelta {
					continue
				}
				assertNoRejectedRootProposal(t, mustJSONRootRefusal(t, ev))
			}
		})
	}
}

func mustJSONRootRefusal(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
func assertNoRejectedRootProposal(t *testing.T, encoded string) {
	t.Helper()
	for _, forbidden := range []string{"rejected_first_id", "rejected_second_id", "refused_safe_sibling_id", "forbidden_final_id", `\"limit\":20`, `\"year\":21`, `\"limit\":22`, "Never display extra tool answer", "unsafe final"} {
		if strings.Contains(encoded, forbidden) {
			t.Fatal("rejected provider proposal escaped protected boundary")
		}
	}
}
