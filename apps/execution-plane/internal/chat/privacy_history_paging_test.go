package chat

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/completions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
)

type pagingHistoryChatAnalyzer struct{}

func (pagingHistoryChatAnalyzer) Analyze(_ context.Context, text string, dictionary map[string]string) (string, map[string]string, error) {
	switch text {
	case "Review the private amount 2":
		if dictionary["[AMOUNT_1]"] == "2" {
			return "Review the private amount [AMOUNT_1]", nil, nil
		}
		return "Review the private amount [AMOUNT_1]", map[string]string{"[AMOUNT_1]": "2"}, nil
	case "2":
		if dictionary["[AMOUNT_1]"] == "2" {
			return "[AMOUNT_1]", nil, nil
		}
	}
	return text, nil, nil
}

func TestPagingHistorySurvivesActualPreflightAndHydration(t *testing.T) {
	service, err := pii.NewService(pagingHistoryChatAnalyzer{}, newChatPrivacyStore())
	if err != nil {
		t.Fatal(err)
	}
	contextStore := newFakeContextStore()
	name := "list_company_counterparties"
	makeManager := func(provider orchestrator.Provider) *Manager {
		team := testTeam()
		team.Orchestrator.ExternalToolsEnabled = []orchestrator.ToolSpec{{Name: name}}
		resolver := &fakeResolver{team: team, model: testModel}
		rt := orchestrator.NewRuntime(resolver, provider, subagent.Config{SubagentDepth: 1})
		rt.SetClientToolsRegistry(&chatFakeRegistry{defs: []clienttools.Definition{{Name: name, Description: "List counterparties", Parameters: []byte(`{"type":"object","additionalProperties":false,"properties":{"query":{"type":"string"},"limit":{"type":"integer","minimum":1,"maximum":50},"offset":{"type":"integer","minimum":0,"maximum":999999}}}`), Timeout: time.Second}}})
		manager := NewManager(rt, resolver, Config{RequestSigner: chatTestSigner{}, ContextStore: contextStore, PIIService: service})
		rt.SetPIIService(service)
		rt.SetTurnAdmission(func(_ context.Context, request orchestrator.CompletionRequest) (*completions.Claim, error) {
			return &completions.Claim{ProtocolVersion: 3, TurnID: request.CompletionID, ProjectID: request.ProjectID, APIKeyID: request.APIKeyID, Token: "claim_fixture", Fence: 1, StartedAt: time.Now().UTC()}, nil
		})
		t.Cleanup(manager.Close)
		return manager
	}
	waitNext := func(c *Chat, typ string, after uint64) orchestrator.Event {
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			for _, event := range c.Replay(0) {
				if uint64(event.Seq) <= after {
					continue
				}
				if event.Type == orchestrator.EventTurnFailed {
					t.Fatalf("protected turn failed: %v", event.Payload["code"])
				}
				if event.Type == typ {
					return event
				}
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatalf("missing %s", typ)
		return orchestrator.Event{}
	}
	first := &toolHistoryProvider{responses: []orchestrator.ProviderResponse{toolCallResponse("call_one", name, `{"limit":2}`), textResponse("first answer"), textResponse("second answer")}}
	manager := makeManager(first)
	current := getTestChat(t, manager)
	if err := current.StartAnonymizedTurn(testAuthContext(), "first question", nil, nil); err != nil {
		t.Fatal(err)
	}
	request := waitNext(current, orchestrator.EventAgentToolRequest, 0)
	if err := current.ResolveClientTool(request.Payload["call_id"].(string), `{"status":"ok"}`, false, testAPIKeyID); err != nil {
		t.Fatal(err)
	}
	firstTerminal := waitNext(current, orchestrator.EventTurnCompleted, uint64(request.Seq))
	waitForUpsertMessages(t, contextStore, testChatID, 4)
	assertHistory := func(messages []orchestrator.Message, want string) string {
		var callID, resultID string
		for _, message := range messages {
			for _, call := range message.ToolCalls {
				if call.Name == name {
					if call.Arguments != want || !strings.HasPrefix(call.ID, "ctok_") {
						t.Fatalf("wrong historical paging arguments or correlation: %s", call.Arguments)
					}
					callID = call.ID
				}
			}
			if message.Role == "tool" {
				resultID = message.ToolCallID
			}
		}
		if callID == "" || callID != resultID {
			t.Fatal("historical pair not correlated")
		}
		return callID
	}
	firstID := assertHistory(first.request(1), `{"limit":2}`)
	if err := current.StartAnonymizedTurn(testAuthContext(), "Review the private amount 2", nil, nil); err != nil {
		t.Fatal(err)
	}
	secondTerminal := waitNext(current, orchestrator.EventTurnCompleted, uint64(firstTerminal.Seq))
	if secondTerminal.TurnID == nil || firstTerminal.TurnID == nil || *secondTerminal.TurnID == *firstTerminal.TurnID {
		t.Fatal("expected distinct turns")
	}
	secondID := assertHistory(first.request(2), `{"limit":2}`)
	if firstID != secondID {
		t.Fatal("persisted protected correlation changed")
	}
	waitForUpsertMessages(t, contextStore, testChatID, 6)
	manager.Close()
	third := &toolHistoryProvider{responses: []orchestrator.ProviderResponse{textResponse("third answer")}}
	hydrated := getTestChat(t, makeManager(third))
	if err := hydrated.StartAnonymizedTurn(testAuthContext(), "third question", nil, nil); err != nil {
		t.Fatal(err)
	}
	waitNext(hydrated, orchestrator.EventTurnCompleted, 0)
	thirdID := assertHistory(third.request(0), `{"limit":2}`)
	// Legacy context without a receipt requires a fresh correlation; the
	// retained tool's none field must nevertheless stay a typed integer.
	if secondID == thirdID {
		t.Fatal("non-certified hydrated correlation reused")
	}
	for _, event := range hydrated.Replay(0) {
		if event.Type == orchestrator.EventAgentToolRequest {
			t.Fatal("historical request replayed")
		}
	}
}

type mixedHistoryChatAnalyzer struct{}

func (mixedHistoryChatAnalyzer) Analyze(_ context.Context, text string, dictionary map[string]string) (string, map[string]string, error) {
	switch text {
	case "Fiscal year 2026 first list mix":
		if dictionary["[BUILDINGNUM_1]"] == "2026" {
			return "Fiscal year [BUILDINGNUM_1] first list mix", nil, nil
		}
		return "Fiscal year [BUILDINGNUM_1] first list mix", map[string]string{"[BUILDINGNUM_1]": "2026"}, nil
	case "Fiscal year 2026 limit 1 chart Alfa 10 Beta 20":
		additions := map[string]string{}
		for token, value := range map[string]string{"[AMOUNT_1]": "1", "[AMOUNT_2]": "10", "[AMOUNT_3]": "20"} {
			if dictionary[token] != value {
				additions[token] = value
			}
		}
		return "Fiscal year [BUILDINGNUM_1] limit [AMOUNT_1] chart Alfa [AMOUNT_2] Beta [AMOUNT_3]", additions, nil
	}
	for token, value := range dictionary {
		if text == value {
			return token, nil, nil
		}
	}
	return text, nil, nil
}

func TestMixedNumericHistoryActualChatRegistryAndHydration(t *testing.T) {
	service, err := pii.NewService(mixedHistoryChatAnalyzer{}, newChatPrivacyStore())
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("../orchestrator/testdata/budgetmind_history_numeric_schemas.json")
	if err != nil {
		t.Fatal(err)
	}
	var schemas map[string]json.RawMessage
	if err = json.Unmarshal(raw, &schemas); err != nil {
		t.Fatal(err)
	}
	names := []string{"list_contracts", "list_company_counterparties", "list_company_documents", "check_company_financial_statements", "render_chart", "get_company_document"}
	defs := []clienttools.Definition{}
	for _, name := range names {
		def := clienttools.Definition{Name: name, Description: name, Parameters: schemas[name], Timeout: time.Second}
		if name == "render_chart" {
			def.PII = clienttools.PIIPolicy{Input: clienttools.PIIFields{"/datasets/*/values/*": clienttools.PIIRequired}}
		}
		defs = append(defs, def)
	}
	contextStore := newFakeContextStore()
	makeManager := func(provider orchestrator.Provider) *Manager {
		team := testTeam()
		team.Orchestrator.ExternalToolsEnabled = nil
		for _, name := range names {
			team.Orchestrator.ExternalToolsEnabled = append(team.Orchestrator.ExternalToolsEnabled, orchestrator.ToolSpec{Name: name})
		}
		resolver := &fakeResolver{team: team, model: testModel}
		rt := orchestrator.NewRuntime(resolver, provider, subagent.Config{SubagentDepth: 1})
		rt.SetClientToolsRegistry(&chatFakeRegistry{defs: defs})
		manager := NewManager(rt, resolver, Config{RequestSigner: chatTestSigner{}, ContextStore: contextStore, PIIService: service})
		rt.SetPIIService(service)
		rt.SetTurnAdmission(func(_ context.Context, request orchestrator.CompletionRequest) (*completions.Claim, error) {
			return &completions.Claim{ProtocolVersion: 3, TurnID: request.CompletionID, ProjectID: request.ProjectID, APIKeyID: request.APIKeyID, Token: "claim_fixture", Fence: 1, StartedAt: time.Now().UTC()}, nil
		})
		t.Cleanup(manager.Close)
		return manager
	}
	run := func(chat *Chat, input string, after uint64, expected map[string]string) uint64 {
		t.Helper()
		if err := chat.StartAnonymizedTurn(testAuthContext(), input, nil, nil); err != nil {
			t.Fatal(err)
		}
		seen := map[string]bool{}
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			for _, event := range chat.Replay(0) {
				if uint64(event.Seq) <= after {
					continue
				}
				after = uint64(event.Seq)
				switch event.Type {
				case orchestrator.EventTurnFailed:
					t.Fatalf("mixed protected turn failed: %v", event.Payload["code"])
				case orchestrator.EventAgentToolRequest:
					name := event.Payload["tool_name"].(string)
					want, ok := expected[name]
					if !ok || seen[name] {
						t.Fatal("historical execution or unexpected request")
					}
					got, _ := json.Marshal(event.Payload["args"])
					if string(got) != want {
						t.Fatalf("unexpected current signed args %s: got %s want %s", name, got, want)
					}
					seen[name] = true
					if err := chat.ResolveClientTool(event.Payload["call_id"].(string), `{"status":"ok"}`, false, testAPIKeyID); err != nil {
						t.Fatal(err)
					}
				case orchestrator.EventTurnCompleted:
					if len(seen) != len(expected) {
						t.Fatal("current tool requests missing")
					}
					return after
				}
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatal("mixed turn timed out")
		return 0
	}
	batch := func(calls ...orchestrator.ToolCall) orchestrator.ProviderResponse {
		return orchestrator.ProviderResponse{Message: orchestrator.AssistantMessage{Role: "assistant", ToolCalls: calls}, PromptTokens: 5, CompletionTokens: 3, Model: testModel}
	}
	call := func(id, name, args string) orchestrator.ToolCall {
		return orchestrator.ToolCall{ID: id, Name: name, Arguments: args}
	}
	firstCalls := []orchestrator.ToolCall{call("call_1", names[0], `{"limit":2,"offset":1}`), call("call_2", names[1], `{"limit":2}`), call("call_3", names[2], `{"limit":2,"offset":1}`), call("call_4", names[3], `{"fiscal_year":"[BUILDINGNUM_1]","limit":1}`)}
	firstExpected := map[string]string{}
	for _, c := range firstCalls {
		firstExpected[c.Name] = c.Arguments
	}
	chartArgs := `{"version":"1","type":"bar","title":"Comparison","labels":["Alfa","Beta"],"datasets":[{"label":"Comparison","values":["10","20"]}]}`
	firstProvider := &toolHistoryProvider{responses: []orchestrator.ProviderResponse{batch(firstCalls...), textResponse("first answer"), batch(call("call_5", names[3], `{"fiscal_year":"[BUILDINGNUM_1]","limit":"1"}`), call("call_6", names[4], chartArgs)), textResponse("second answer")}}
	manager := makeManager(firstProvider)
	current := getTestChat(t, manager)
	seq := run(current, "Fiscal year 2026 first list mix", 0, firstExpected)
	waitForUpsertMessages(t, contextStore, testChatID, 7)
	run(current, "Fiscal year 2026 limit 1 chart Alfa 10 Beta 20", seq, map[string]string{names[3]: `{"fiscal_year":"[BUILDINGNUM_1]","limit":"1"}`, names[4]: `{"datasets":[{"label":"Comparison","values":["10","20"]}],"labels":["Alfa","Beta"],"title":"Comparison","type":"bar","version":"1"}`})
	waitForUpsertMessages(t, contextStore, testChatID, 12)
	assertHistory := func(messages []orchestrator.Message, expected string) {
		t.Helper()
		found := false
		for _, message := range messages {
			for _, c := range message.ToolCalls {
				if c.Name == names[3] && c.Arguments == expected {
					found = true
				}
				if c.Name == names[3] && strings.Contains(c.Arguments, "[AMOUNT_1]") {
					t.Fatal("a none pagination field was analyzed as an amount")
				}
			}
		}
		if !found {
			t.Fatal("fiscal evidence missing")
		}
	}
	assertHistory(firstProvider.request(2), `{"fiscal_year":"[BUILDINGNUM_1]","limit":1}`)
	// The same chart call is signed with resolved authorized local values,
	// but its model-facing projection masks only the required values.
	chartFound := false
	for _, message := range firstProvider.request(3) {
		for _, call := range message.ToolCalls {
			if call.Name == "render_chart" {
				chartFound = true
				if !strings.Contains(call.Arguments, `"values":["[AMOUNT_2]","[AMOUNT_3]"]`) || !strings.Contains(call.Arguments, `"version":"1"`) {
					t.Fatalf("mixed chart field projection changed: %s", call.Arguments)
				}
			}
		}
	}
	if !chartFound {
		t.Fatal("protected chart missing from model continuation")
	}
	manager.Close()
	document := `{"document_id":"doc_01000000000000000000000000"}`
	continued := &toolHistoryProvider{responses: []orchestrator.ProviderResponse{batch(call("call_7", names[5], document)), textResponse("third answer"), batch(call("call_8", names[0], `{"limit":"2","offset":"1"}`)), textResponse("fourth answer")}}
	hydrated := getTestChat(t, makeManager(continued))
	seq = run(hydrated, "Read PDF", 0, map[string]string{names[5]: document})
	run(hydrated, "Repeat list", seq, map[string]string{names[0]: `{"limit":"2","offset":"1"}`})
	assertHistory(continued.request(0), `{"fiscal_year":"[BUILDINGNUM_1]","limit":"1"}`)
}
