package orchestrator

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
)

// A result can extend the dictionary after earlier lexical client arguments
// were accepted unchanged. Actual live fields are deliberately not inferred
// from the diagnostic: this models the same post-result request boundary.
func TestClosedNumericHistoryAfterSignedChartDictionaryExpansion(t *testing.T) {
	for _, number := range []string{"2", "1"} {
		t.Run(number, func(t *testing.T) { testClosedNumericHistoryAfterSignedChartDictionaryExpansion(t, number) })
	}
}

func testClosedNumericHistoryAfterSignedChartDictionaryExpansion(t *testing.T, expandedRaw string) {
	const firstQuestion = "first synthetic statements query year 2026"
	const secondQuestion = "chart for synthetic Alfa and Beta, 20"
	chartResult := `{"status":"ok","note":"new address number ` + expandedRaw + `"}`
	analyzer := pagingAnalyzerFunc(func(ctx context.Context, text string, dictionary map[string]string) (string, map[string]string, error) {
		switch text {
		case firstQuestion:
			return "first synthetic statements query year [BUILDINGNUM_1]", map[string]string{"[BUILDINGNUM_1]": "2026"}, nil
		case secondQuestion:
			return "chart for synthetic [FULLNAME_1] and [FULLNAME_2], [AGE_1]", map[string]string{"[FULLNAME_1]": "Alfa", "[FULLNAME_2]": "Beta", "[AGE_1]": "20"}, nil
		case chartResult:
			if dictionary["[BUILDINGNUM_2]"] == expandedRaw {
				return `{"status":"ok","note":"new address number [BUILDINGNUM_2]"}`, nil, nil
			}
			return `{"status":"ok","note":"new address number [BUILDINGNUM_2]"}`, map[string]string{"[BUILDINGNUM_2]": expandedRaw}, nil
		case expandedRaw:
			if dictionary["[BUILDINGNUM_2]"] == expandedRaw {
				return "[BUILDINGNUM_2]", nil, nil
			}
		}
		return text, nil, nil
	})
	service, err := pii.NewService(analyzer, newPrivacyTestStore())
	if err != nil {
		t.Fatal(err)
	}
	tools := expandedNumericFixtureTools(t)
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
	type signedResult struct {
		args, result string
		isError      bool
	}
	run := func(turn *pii.Turn, history []Message, handlers []providerHandler, wants map[string]signedResult) ([]Message, []providerCall, error) {
		t.Helper()
		provider := newFakeProvider(handlers, nil)
		rt := newTestRuntime(&fakeResolver{team: team}, provider)
		rt.SetClientToolsRegistry(&fakeClientToolsRegistry{defs: defs})
		signer := &numericHistorySigner{real: clienttools.NewSigner(pagingFixtureKey{private: sk})}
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
		seen := map[string]bool{}
		deadline := time.After(5 * time.Second)
		tick := time.NewTicker(time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case completed := <-done:
				if len(seen) != len(wants) {
					t.Fatalf("signed calls %d/%d before terminal %v", len(seen), len(wants), completed.err)
				}
				if completed.err == nil && completed.completion.Status != StatusSucceeded {
					t.Fatal("wrong completion status")
				}
				return persisted, provider.ParentCalls(), completed.err
			case <-deadline:
				t.Fatal("turn timeout")
			case <-tick.C:
				for _, event := range events.Events() {
					if event.Type != EventAgentToolRequest {
						continue
					}
					id := event.Payload["call_id"].(string)
					if seen[id] {
						continue
					}
					name := event.Payload["tool_name"].(string)
					want, ok := wants[name]
					if !ok {
						t.Fatal("unexpected signed call")
					}
					raw, _ := json.Marshal(event.Payload["args"])
					if string(raw) != want.args {
						t.Fatalf("signed %s mismatch: %s", name, raw)
					}
					signature := event.Payload["signature"].(map[string]any)
					signer.verify(t, pk, signature, name)
					signer.verify(t, pk, signature["scoped"].(map[string]any), name)
					if err := broker.Resolve(id, want.result, want.isError); err != nil {
						t.Fatal(err)
					}
					seen[id] = true
				}
			}
		}
	}
	first := historyPagingTurn(t, service, "cmpl_first")
	messages, err := historyPagingPreflight(first, []Message{testUser(firstQuestion)}, tools...)
	if err != nil {
		t.Fatal(err)
	}
	firstCalls := []ToolCall{clientToolCall("call_1", "list_contracts", `{"limit":"2","offset":"1"}`), clientToolCall("call_2", "list_company_documents", `{"limit":"2","offset":"1"}`), clientToolCall("call_3", "check_company_financial_statements", `{"fiscal_year":"[BUILDINGNUM_1]","limit":"1"}`)}
	firstWants := map[string]signedResult{}
	for _, call := range firstCalls {
		firstWants[call.Name] = signedResult{call.Arguments, `{"status":"ok"}`, false}
	}
	firstWants["check_company_financial_statements"] = signedResult{firstCalls[2].Arguments, `{"status":"error","code":"invalid_arguments"}`, true}
	persisted, _, err := run(first, messages, []providerHandler{respondUsage("", 10, 20, firstCalls...), respond("first answer")}, firstWants)
	if err != nil {
		t.Fatal("first failed", err)
	}
	var fiscalClosed bool
	for _, message := range persisted {
		for _, call := range message.ToolCalls {
			if call.Name == "check_company_financial_statements" {
				fiscalClosed = call.historicalNumeric && !call.protectedLexicalNumeric && call.clientCorrelation.valid(first, call.ID)
			}
		}
	}
	if !fiscalClosed {
		t.Fatal("actual signed error response did not close the exact fiscal pair")
	}
	second := historyPagingTurn(t, service, "cmpl_second")
	history, err := historyPagingPreflight(second, append(historyPagingRoundTrip(t, persisted), testUser(secondQuestion)), tools...)
	if err != nil {
		t.Fatal("preflight failed", err)
	}
	graph := `{"version":"1","type":"bar","title":"Comparison","labels":["[FULLNAME_1]","[FULLNAME_2]"],"datasets":[{"label":"Comparison","values":["10","[AGE_1]"]}]}`
	current := []ToolCall{clientToolCall("call_4", "list_contracts", `{"limit":"1","offset":"0"}`), clientToolCall("call_5", "list_company_documents", `{"limit":"1","offset":"0"}`), clientToolCall("call_6", "render_chart", graph)}
	wants := map[string]signedResult{"list_contracts": {current[0].Arguments, `{"status":"ok"}`, false}, "list_company_documents": {current[1].Arguments, `{"status":"ok"}`, false}, "render_chart": {`{"datasets":[{"label":"Comparison","values":["10","[AGE_1]"]}],"labels":["[FULLNAME_1]","[FULLNAME_2]"],"title":"Comparison","type":"bar","version":"1"}`, chartResult, false}}
	_, calls, err := run(second, history, []providerHandler{respondUsage("", 10, 20, current[0]), respondUsage("", 10, 20, current[1]), respondUsage("", 10, 20, current[2]), respond("final answer")}, wants)
	if err != nil {
		t.Fatalf("all three current signed tools succeeded but continuation rejected: %v", err)
	}
	if len(calls) != 4 {
		t.Fatal("missing final safe inference")
	}
	var found bool
	for _, message := range calls[3].messages {
		for _, call := range message.ToolCalls {
			if strings.Contains(call.Arguments, `"[BUILDINGNUM_2]"`) {
				found = true
			}
			if (call.Name == "list_contracts" || call.Name == "list_company_documents" || call.Name == "render_chart" || call.Name == "check_company_financial_statements") && (strings.Contains(call.Arguments, `"limit":"`+expandedRaw+`"`) || strings.Contains(call.Arguments, `"offset":"`+expandedRaw+`"`) || strings.Contains(call.Arguments, `"version":"`+expandedRaw+`"`)) {
				t.Fatal("newly protected historical raw number leaked")
			}
		}
	}
	if !found {
		t.Fatal("authoritative expanded token omitted from completed evidence")
	}
}

func TestClosedNumericMarkRequiresActualCurrentScopeAndCanonicalValue(t *testing.T) {
	ctx := context.Background()
	tools := expandedNumericFixtureTools(t)
	analyzer := pagingAnalyzerFunc(func(ctx context.Context, text string, dictionary map[string]string) (string, map[string]string, error) {
		if text == "2" {
			if dictionary["[BUILDINGNUM_1]"] == "2" {
				return "[BUILDINGNUM_1]", nil, nil
			}
			return "[BUILDINGNUM_1]", map[string]string{"[BUILDINGNUM_1]": "2"}, nil
		}
		return text, nil, nil
	})
	turn := newProtocolTurn(t, analyzer, trustProjectA)
	proposal, _, err := validateAssistantMessageForDisplayDetailed(ctx, turn, nil, tools, AssistantMessage{ToolCalls: []ToolCall{{ID: "call_fixture", Name: "list_contracts", Arguments: `{"limit":2}`}}})
	if err != nil {
		t.Fatal(err)
	}
	c := proposal.ToolCalls[0]
	original := c.ID
	foreign := newProtocolTurn(t, analyzer, trustProjectB)
	for _, test := range []struct {
		name     string
		turn     *pii.Turn
		resolved bool
		mutate   func(*ToolCall)
	}{
		{"pending", turn, false, nil}, {"foreign", foreign, true, nil}, {"wrong correlation", turn, true, func(c *ToolCall) { c.ID = "ctok_ZYXWVUTSRQPONMLKJIHGFE" }}, {"wrong tool", turn, true, func(c *ToolCall) { c.Name = "list_company_documents" }}, {"unknown profile", turn, true, func(c *ToolCall) { c.numericSchema = noNumericSchema }}, {"malformed shape", turn, true, func(c *ToolCall) { c.Arguments = `{"limit":2,"extra":2}` }},
	} {
		t.Run(test.name, func(t *testing.T) {
			candidate := c
			if test.mutate != nil {
				test.mutate(&candidate)
			}
			closeSignedNumericCall(test.turn, &candidate, test.resolved)
			if candidate.historicalNumeric {
				t.Fatal("unproved current pair marked closed")
			}
		})
	}
	if got, err := prepareToolDispatch(ctx, turn, []ToolCall{c}); got != nil || err == nil {
		t.Fatal("live category widened")
	}
	closeSignedNumericCall(turn, &c, true)
	if !c.historicalNumeric || c.protectedLexicalNumeric || c.ID != original {
		t.Fatal("closed exact correlation not retained")
	}
	m, err := ProtectMessage(ctx, turn, Message{Role: "assistant", ToolCalls: []ToolCall{c}})
	if err != nil || m.ToolCalls[0].Arguments != `{"limit":"[BUILDINGNUM_1]"}` {
		t.Fatal("closed exact token not protected", err)
	}
	if got, err := prepareToolDispatch(ctx, turn, m.ToolCalls); got != nil || err == nil {
		t.Fatal("closed history dispatched")
	}
	if _, err := ProtectMessage(ctx, foreign, m); err == nil {
		t.Fatal("foreign dictionary token accepted")
	}
}

type expiredNumericHistoryStore struct {
	*privacyTestStore
	expiredBegin bool
}

func (s expiredNumericHistoryStore) Begin(ctx context.Context, scope pii.Scope, claim pii.Claim, seed map[string]string) (pii.Snapshot, error) {
	if s.expiredBegin {
		return pii.Snapshot{}, pii.ErrExpired
	}
	return s.privacyTestStore.Begin(ctx, scope, claim, seed)
}
func (s expiredNumericHistoryStore) Save(context.Context, pii.Scope, pii.Claim, pii.Snapshot, map[string]string, map[string]string) (pii.Snapshot, error) {
	return pii.Snapshot{}, pii.ErrExpired
}

func TestClosedNumericHistoryCannotUseExpiredDictionary(t *testing.T) {
	ctx := context.Background()
	analyzer := pagingAnalyzerFunc(func(ctx context.Context, text string, dictionary map[string]string) (string, map[string]string, error) {
		if text == "2" {
			return "[BUILDINGNUM_1]", map[string]string{"[BUILDINGNUM_1]": "2"}, nil
		}
		return text, nil, nil
	})
	scope := pii.Scope{ProjectID: trustProjectA, WorkspaceID: "wsp_1", ChatID: "cht_1"}
	claim := pii.Claim{TurnID: "cmpl_1", APIKeyID: "key_1", Token: "claim_fixture", Fence: 1}
	for _, expiredBegin := range []bool{true, false} {
		service, err := pii.NewService(analyzer, expiredNumericHistoryStore{privacyTestStore: newPrivacyTestStore(), expiredBegin: expiredBegin})
		if err != nil {
			t.Fatal(err)
		}
		turn, err := service.Begin(ctx, scope, claim, nil)
		if expiredBegin {
			if turn != nil || !errors.Is(err, pii.ErrExpired) {
				t.Fatal("expired dictionary admitted", err)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if got, err := historyPagingPreflight(turn, closedPagingHistory("list_contracts", `{"limit":2}`), expandedNumericFixtureTools(t)...); got != nil || !errors.Is(err, pii.ErrExpired) {
			t.Fatal("unpersisted expired dictionary mapping reached history", err)
		}
	}
}
