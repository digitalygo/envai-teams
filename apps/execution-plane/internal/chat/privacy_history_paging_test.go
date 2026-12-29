package chat

import (
	"context"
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
						t.Fatal("wrong historical paging arguments or correlation")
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
	secondID := assertHistory(first.request(2), `{"limit":"[AMOUNT_1]"}`)
	if firstID == secondID {
		t.Fatal("persisted old correlation reused")
	}
	waitForUpsertMessages(t, contextStore, testChatID, 6)
	manager.Close()
	third := &toolHistoryProvider{responses: []orchestrator.ProviderResponse{textResponse("third answer")}}
	hydrated := getTestChat(t, makeManager(third))
	if err := hydrated.StartAnonymizedTurn(testAuthContext(), "third question", nil, nil); err != nil {
		t.Fatal(err)
	}
	waitNext(hydrated, orchestrator.EventTurnCompleted, 0)
	thirdID := assertHistory(third.request(0), `{"limit":"[AMOUNT_1]"}`)
	if secondID == thirdID {
		t.Fatal("hydrated old correlation reused")
	}
	for _, event := range hydrated.Replay(0) {
		if event.Type == orchestrator.EventAgentToolRequest {
			t.Fatal("historical request replayed")
		}
	}
}
