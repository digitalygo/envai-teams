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

const historyPagingTurnTwoText = "Review the private amount 2"

func historyPagingAnalyzer(_ context.Context, text string, dictionary map[string]string) (string, map[string]string, error) {
	if text == historyPagingTurnTwoText {
		if dictionary["[AMOUNT_1]"] == "2" {
			return "Review the private amount [AMOUNT_1]", nil, nil
		}
		return "Review the private amount [AMOUNT_1]", map[string]string{"[AMOUNT_1]": "2"}, nil
	}
	if text == "2" {
		if dictionary["[AMOUNT_1]"] == "2" {
			return "[AMOUNT_1]", nil, nil
		}
		return text, nil, nil
	}
	return displayBoundaryAnalyzer{}.Analyze(context.Background(), text, dictionary)
}

func historyPagingTurn(t *testing.T, service *pii.Service, id string) *pii.Turn {
	t.Helper()
	turn, err := service.Begin(context.Background(), pii.Scope{ProjectID: trustProjectA, WorkspaceID: "wsp_1", ChatID: "cht_1"}, pii.Claim{TurnID: id, APIKeyID: "key_1", Token: "claim_" + id, Fence: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return turn
}

func historyPagingCounterpartyTool() Tool {
	return Tool{Name: "list_company_counterparties", Kind: ToolKindClient, Parameters: map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{"query": map[string]any{"type": "string"}, "limit": map[string]any{"type": "integer", "minimum": 1, "maximum": 50}, "offset": map[string]any{"type": "integer", "minimum": 0, "maximum": 999999}}}}
}

func historyPagingPreflight(turn *pii.Turn, history []Message, registered ...Tool) ([]Message, error) {
	if len(registered) == 0 {
		registered = []Tool{historyPagingCounterpartyTool(), testLexicalPagingTool(), testLexicalDocumentsTool()}
	}
	ctx := pii.WithTurn(context.Background(), turn)
	rekeyed, err := RekeyProtectedHistoryCorrelations(turn, history, registered...)
	if err != nil {
		return nil, err
	}
	for i, message := range rekeyed {
		rekeyed[i], err = ProtectMessage(ctx, turn, message)
		if err != nil {
			return nil, err
		}
	}
	return rekeyed, nil
}

// The context codec serializes only public tool-call fields (the three strings)
// and message content, removing all per-turn provenance. JSON round trips here
// deliberately exercise that exact loss before the next privacy claim.
func historyPagingRoundTrip(t *testing.T, messages []Message) []Message {
	t.Helper()
	bytes, err := json.Marshal(messages)
	if err != nil {
		t.Fatal(err)
	}
	var result []Message
	if err = json.Unmarshal(bytes, &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func TestHistoricalPagingSignedTurns(t *testing.T) {
	service, err := pii.NewService(pagingAnalyzerFunc(historyPagingAnalyzer), newPrivacyTestStore())
	if err != nil {
		t.Fatal(err)
	}
	tools := []Tool{historyPagingCounterpartyTool(), testLexicalPagingTool()}
	team := testTeam(nil, member("researcher", nil))
	defs := []clienttools.Definition{}
	for _, tool := range tools {
		team.Orchestrator.ExternalToolsEnabled = append(team.Orchestrator.ExternalToolsEnabled, ToolSpec{Name: tool.Name})
		def := clientToolDef(tool.Name, time.Second)
		def.Parameters, err = json.Marshal(tool.Parameters)
		if err != nil {
			t.Fatal(err)
		}
		defs = append(defs, def)
	}
	pk, sk, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	run := func(turn *pii.Turn, history []Message, proposal ToolCall, expectedToken bool) ([]Message, []providerCall, bool) {
		t.Helper()
		provider := newFakeProvider([]providerHandler{respondUsage("", 10, 20, proposal), respond("verified result")}, nil)
		rt := newTestRuntime(&fakeResolver{team: team}, provider)
		rt.SetClientToolsRegistry(&fakeClientToolsRegistry{defs: defs})
		signer := &pagingFixtureSigner{real: clienttools.NewSigner(pagingFixtureKey{private: sk})}
		broker := clienttools.NewForegroundBroker(signer, "cht_1", turn.Claim().TurnID)
		req := testRequest("cht_1", history...)
		req.ProjectID = trustProjectA
		req.CompletionID, req.Anonymize, req.PrivacyTurn, req.ClientTools = turn.Claim().TurnID, true, turn, broker
		persisted := cloneMessages(history)
		req.HistoryAppend = func(msgs []Message) { persisted = append(persisted, cloneMessages(msgs)...) }
		var events EventBuffer
		type result struct {
			completion Completion
			err        error
		}
		done := make(chan result, 1)
		go func() { c, e := rt.ExecuteTurn(context.Background(), req, &events); done <- result{c, e} }()
		var request Event
		deadline := time.After(5 * time.Second)
		tick := time.NewTicker(time.Millisecond)
		defer tick.Stop()
		for request.Type == "" {
			select {
			case completed := <-done:
				t.Errorf("turn ended before signed request: status=%s failure=%v", completed.completion.Status, completed.err)
				return persisted, provider.ParentCalls(), false
			case <-deadline:
				t.Fatal("signed request missing")
			case <-tick.C:
				for _, event := range events.Events() {
					if event.Type == EventAgentToolRequest {
						request = event
						break
					}
				}
			}
		}
		args := request.Payload["args"].(map[string]any)
		raw, _ := json.Marshal(args["limit"])
		if expectedToken {
			if string(raw) != `"[AMOUNT_1]"` || turn.Dictionary()["[AMOUNT_1]"] != "2" {
				t.Fatal("wrong signed token")
			}
		} else if string(raw) != "2" {
			t.Fatal("first signed integer changed")
		}
		signature := request.Payload["signature"].(map[string]any)
		scoped := signature["scoped"].(map[string]any)
		if len(signer.payloads) != 2 {
			t.Fatal("expected dual signed preimages")
		}
		for i, proof := range []map[string]any{signature, scoped} {
			sig, e := base64.RawURLEncoding.DecodeString(proof["sig"].(string))
			if e != nil || !ed25519.Verify(pk, []byte(signer.payloads[i]), sig) {
				t.Fatal("bad signature")
			}
			if !strings.Contains(signer.payloads[i], `"limit":`+string(raw)) {
				t.Fatal("signed payload mismatch")
			}
		}
		if err := broker.Resolve(request.Payload["call_id"].(string), `{"status":"ok"}`, false); err != nil {
			t.Fatal(err)
		}
		select {
		case completed := <-done:
			if completed.err != nil || completed.completion.Status != StatusSucceeded {
				t.Errorf("turn failed status=%s failure=%v", completed.completion.Status, completed.err)
				return persisted, provider.ParentCalls(), false
			}
		case <-deadline:
			t.Fatal("turn timeout")
		}
		if events := eventsOfType(events.Events(), EventAgentToolRequest); len(events) != 1 {
			t.Fatal("historical tool was re-executed")
		}
		return persisted, provider.ParentCalls(), true
	}
	first := historyPagingTurn(t, service, "cmpl_1")
	history, _, ok := run(first, []Message{testUser("list counterparties")}, clientToolCall("call_fixture", tools[0].Name, `{"limit":2}`), false)
	if !ok {
		t.Fatal("first fixture turn must complete")
	}
	history = historyPagingRoundTrip(t, history)
	old := cloneMessages(history)
	second := historyPagingTurn(t, service, "cmpl_2")
	preflight, err := historyPagingPreflight(second, append(cloneMessages(history), testUser(historyPagingTurnTwoText)))
	if err != nil {
		t.Fatal("second preflight must succeed", err)
	}
	if second.Dictionary()["[AMOUNT_1]"] != "2" {
		t.Fatal("new user input did not extend dictionary")
	}
	if preflight[1].ToolCalls[0].Arguments != `{"limit":2}` {
		t.Fatal("first preflight did not preserve the historical number before new dictionary")
	}
	secondPersisted, calls, ok := run(second, preflight, clientToolCall("call_fixture_2", tools[1].Name, `{"limit":"2"}`), true)
	if ok {
		if len(calls) != 2 {
			t.Fatal("wrong provider count")
		}
		found := false
		for _, m := range calls[0].messages {
			for _, call := range m.ToolCalls {
				if call.Name == tools[0].Name {
					found = true
					if call.Arguments != `{"limit":"[AMOUNT_1]"}` {
						t.Fatal("old typed value leaked")
					}
				}
			}
		}
		if !found {
			t.Fatal("prior evidence not retained")
		}
	}
	// Independently exercise a third admission from the same raw persisted
	// first-turn history, as if the second turn aborted after dictionary update.
	third := historyPagingTurn(t, service, "cmpl_3")
	thirdHistory, err := historyPagingPreflight(third, append(cloneMessages(history), testUser("Review the private amount [AMOUNT_1]"), testUser("read PDF")))
	if err != nil {
		t.Errorf("third preflight after persisted dictionary expansion failed: %v", err)
	} else {
		found := false
		for _, m := range thirdHistory {
			for _, call := range m.ToolCalls {
				if call.Name == tools[0].Name {
					found = true
					if call.Arguments != `{"limit":"[AMOUNT_1]"}` {
						t.Fatal("third preflight leaked old integer")
					}
				}
			}
		}
		if !found {
			t.Fatal("third preflight dropped prior call")
		}
		run(third, thirdHistory, clientToolCall("call_fixture_3", tools[1].Name, `{"limit":"2"}`), true)
	}
	if ok {
		// The actual completed second turn also remains usable, independently
		// from the failed-turn recovery fixture above.
		fourth := historyPagingTurn(t, service, "cmpl_4")
		continued, err := historyPagingPreflight(fourth, append(historyPagingRoundTrip(t, secondPersisted), testUser("next page")))
		if err != nil {
			t.Fatal("successful second-turn history was not reusable", err)
		}
		run(fourth, continued, clientToolCall("call_fixture_4", tools[1].Name, `{"limit":"2"}`), true)
	}
	if old[1].ToolCalls[0].Arguments != `{"limit":2}` || history[1].ToolCalls[0].Arguments != `{"limit":2}` {
		t.Fatal("historical source mutated")
	}
}

func closedPagingHistory(name, args string) []Message {
	const id = "ctok_ABCDEFGHIJKLMNOPQRSTUV"
	return []Message{{Role: "assistant", ToolCalls: []ToolCall{{ID: id, Name: name, Arguments: args}}}, {Role: "tool", ToolCallID: id, Content: "authorized result"}}
}

func TestHistoricalPagingOnlyClosedBoundedKnownFields(t *testing.T) {
	for _, test := range []struct {
		name, args string
		ok         bool
	}{
		{"list_company_counterparties", `{"limit":2,"query":"Din Din"}`, true},
		{"list_contracts", `{"limit":2,"offset":"0","title":"Din Din","include_archived":false}`, true},
		{"list_company_documents", `{"offset":2,"query":"Din Din","internal":false}`, true},
		{"list_company_counterparties", `{"limit":2,"query":2}`, false},
		{"list_company_counterparties", `{"limit":2,"nested":{"limit":2}}`, false},
		{"list_company_counterparties", `{"limit":51,"offset":2}`, false},
		{"list_company_counterparties", `{"limit":2,"offset":1000000}`, false},
		{"list_company_counterparties", `{"limit":2,"offset":"01"}`, false},
		{"list_company_counterparties", `{"limit":2,"offset":true}`, false},
		{"list_company_counterparties", `{"limit":2,"offset":"[AMOUNT_999]"}`, false},
		{"list_company_documents", `{"offset":2,"internal":"false"}`, false},
		{"list_company_documents", `{"offset":2,"query":null}`, false},
		{"list_contracts", `{"limit":2,"title":2}`, false},
		{"untrusted_list", `{"limit":2}`, false},
		{"check_company_financial_statements", `{"limit":2}`, false},
	} {
		t.Run(test.name+test.args, func(t *testing.T) {
			turn := newProtocolTurn(t, displayBoundaryAnalyzer{}, trustProjectA)
			history := closedPagingHistory(test.name, test.args)
			protected, err := historyPagingPreflight(turn, history)
			if !test.ok {
				if protected != nil || !errors.Is(err, pii.ErrUnsupportedJSON) {
					t.Fatalf("unproved history should not escape: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			call := protected[0].ToolCalls[0]
			if !call.historicalNumeric || call.protectedPaging || !call.clientCorrelation.valid(turn, call.ID) || protected[1].ToolCallID != call.ID {
				t.Fatal("wrong historical provenance")
			}
			if strings.Contains(call.Arguments, `"limit":2`) || strings.Contains(call.Arguments, `"offset":2`) || strings.Contains(call.Arguments, "Din Din") {
				t.Fatal("raw historical field exposed")
			}
			if history[0].ToolCalls[0].Arguments != test.args {
				t.Fatal("source history mutated")
			}
			for _, scope := range []*pii.Turn{turn, nil} {
				if out, e := prepareToolDispatch(context.Background(), scope, []ToolCall{call}); out != nil || !errors.Is(e, ErrPrivacyBoundary) {
					t.Fatal("historical invocation permitted", e)
				}
				if out, e := protectExternalToolCall(context.Background(), scope, call); out.ID != "" || !errors.Is(e, ErrPrivacyBoundary) {
					t.Fatal("direct historical tool egress permitted", e)
				}
			}
		})
	}
}

func TestHistoricalPagingRequiresMatchedCurrentScopeAndRealMapping(t *testing.T) {
	name := "list_company_counterparties"
	args := `{"limit":2}`
	current := newProtocolTurn(t, displayBoundaryAnalyzer{}, trustProjectA)
	ctx := pii.WithTurn(context.Background(), current)
	for _, mutate := range []func([]Message) []Message{
		func(history []Message) []Message { return history[:1] },
		func(history []Message) []Message {
			history[1].ToolCallID = "ctok_abcdefghijklmnopqrstuv"
			return history
		},
		func(history []Message) []Message {
			history[0].ToolCalls[0].ID = "ordinary_id"
			history[1].ToolCallID = "ordinary_id"
			return history
		},
	} {
		if result, err := historyPagingPreflight(current, mutate(closedPagingHistory(name, args))); result != nil || !errors.Is(err, pii.ErrUnsupportedJSON) {
			t.Fatal("missing proof accepted", err)
		}
	}
	rekeyed, err := RekeyProtectedHistoryCorrelations(current, closedPagingHistory(name, args), historyPagingCounterpartyTool())
	if err != nil {
		t.Fatal(err)
	}
	foreign := newProtocolTurnForTurn(t, displayBoundaryAnalyzer{}, trustProjectB, "cmpl_other")
	if _, err = ProtectMessage(pii.WithTurn(context.Background(), foreign), foreign, rekeyed[0]); !errors.Is(err, pii.ErrUnsupportedJSON) {
		t.Fatal("foreign mark accepted", err)
	}
	live, _, err := validateAssistantMessageForDisplayDetailed(ctx, current, nil, []Tool{historyPagingCounterpartyTool()}, AssistantMessage{ToolCalls: []ToolCall{{ID: "call_fixture", Name: name, Arguments: args}}})
	if err != nil {
		t.Fatal(err)
	}
	if out, e := prepareToolDispatch(ctx, current, live.ToolCalls); out != nil || !errors.Is(e, ErrPrivacyBoundary) {
		t.Fatal("live integer-only tool bypass", e)
	}
	for _, test := range []struct {
		name, output string
		delta        map[string]string
		err          error
	}{
		{name: "exact different category", output: "[AGE_1]", delta: map[string]string{"[AGE_1]": "2"}},
		{name: "unknown category", output: "[UNKNOWN_1]", delta: map[string]string{"[UNKNOWN_1]": "2"}},
		{name: "compound token", output: "[AGE_1] [AGE_1]", delta: map[string]string{"[AGE_1]": "2"}},
		{name: "wrong mapping", output: "[AMOUNT_1]", delta: map[string]string{"[AMOUNT_1]": "3"}},
		{name: "rewritten literal", output: "3"},
		{name: "analyzer failure", err: errors.New("fixture analyzer unavailable")},
	} {
		t.Run(test.name, func(t *testing.T) {
			analyzer := pagingAnalyzerFunc(func(ctx context.Context, text string, dictionary map[string]string) (string, map[string]string, error) {
				if text == "2" {
					return test.output, test.delta, test.err
				}
				return displayBoundaryAnalyzer{}.Analyze(ctx, text, dictionary)
			})
			turn := newProtocolTurn(t, analyzer, trustProjectA)
			out, err := historyPagingPreflight(turn, closedPagingHistory(name, args))
			if test.name == "exact different category" {
				if err != nil || !strings.Contains(out[0].ToolCalls[0].Arguments, test.output) {
					t.Fatal("exact closed historical token rejected", err)
				}
				if got, err := prepareToolDispatch(ctx, turn, out[0].ToolCalls); got != nil || !errors.Is(err, ErrPrivacyBoundary) {
					t.Fatal("historical token re-executed", err)
				}
			} else if out != nil || err == nil {
				t.Fatal("unverified analyzer rewrite accepted")
			}
		})
	}
}
