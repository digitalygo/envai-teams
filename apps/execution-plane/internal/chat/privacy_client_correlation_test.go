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
)

type historyCorrelationAnalyzer struct{}

func (historyCorrelationAnalyzer) Analyze(_ context.Context, text string, dictionary map[string]string) (string, map[string]string, error) {
	if strings.HasPrefix(text, "call_") || strings.HasPrefix(text, "ctok_") {
		return "rewritten_call_id", nil, nil
	}
	delta := map[string]string{}
	if strings.Contains(text, "alice@example.test") {
		text = strings.ReplaceAll(text, "alice@example.test", "[EMAIL_1]")
		if dictionary["[EMAIL_1]"] != "alice@example.test" {
			delta["[EMAIL_1]"] = "alice@example.test"
		}
	}
	return text, delta, nil
}

func TestProtectedClientHistorySurvivesDistinctTurnsAndHydration(t *testing.T) {
	privacyStore := newChatPrivacyStore()
	service, err := pii.NewService(historyCorrelationAnalyzer{}, privacyStore)
	if err != nil {
		t.Fatal(err)
	}
	contextStore := newFakeContextStore()
	makeManager := func(provider orchestrator.Provider) *Manager {
		def := sendEmailDef(time.Second)
		def.PII = clienttools.PIIPolicy{Input: clienttools.PIIFields{"/to": clienttools.PIIRequired}, Output: clienttools.PIIFields{"/contact": clienttools.PIIRequired}}
		manager := managerWithClientTools(t, provider, []clienttools.Definition{def})
		manager.cfg.ContextStore = contextStore
		manager.cfg.PIIService = service
		manager.rt.SetPIIService(service)
		manager.rt.SetTurnAdmission(func(_ context.Context, request orchestrator.CompletionRequest) (*completions.Claim, error) {
			return &completions.Claim{ProtocolVersion: 3, TurnID: request.CompletionID, ProjectID: request.ProjectID, APIKeyID: request.APIKeyID, Token: "claim_fixture", Fence: 1, StartedAt: time.Now().UTC()}, nil
		})
		t.Cleanup(manager.Close)
		return manager
	}
	first := &toolHistoryProvider{responses: []orchestrator.ProviderResponse{
		{Message: orchestrator.AssistantMessage{Role: "assistant", ToolCalls: []orchestrator.ToolCall{{ID: "call_one", Name: "send_email", Arguments: `{"to":"alice@example.test"}`}, {ID: "call_two", Name: "send_email", Arguments: `{"to":"alice@example.test"}`}}}},
		textResponse("first answer"), textResponse("second answer"),
	}}
	manager := makeManager(first)
	current := getTestChat(t, manager)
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
		t.Fatalf("missing %s after %d", typ, after)
		return orchestrator.Event{}
	}
	if err := current.StartAnonymizedTurn(testAuthContext(), "first question", nil, nil); err != nil {
		t.Fatal(err)
	}
	var seq uint64
	for i := 0; i < 2; i++ {
		event := waitNext(current, orchestrator.EventAgentToolRequest, seq)
		seq = uint64(event.Seq)
		if err := current.ResolveClientTool(event.Payload["call_id"].(string), `{"contact":"alice@example.test","status":"no_data"}`, false, testAPIKeyID); err != nil {
			t.Fatal(err)
		}
	}
	firstTerminal := waitNext(current, orchestrator.EventTurnCompleted, seq)
	waitForUpsertMessages(t, contextStore, testChatID, 5)
	assertHistory := func(messages []orchestrator.Message) []string {
		var ids, results []string
		for _, message := range messages {
			for _, call := range message.ToolCalls {
				if call.Name == "send_email" {
					if !strings.HasPrefix(call.ID, "ctok_") || strings.Contains(call.Arguments, "alice@example.test") {
						t.Fatal("unprotected call")
					}
					ids = append(ids, call.ID)
				}
			}
			if message.Role == "tool" {
				if strings.Contains(message.Content, "alice@example.test") || !strings.Contains(message.Content, "[EMAIL_1]") {
					t.Fatal("unprotected result")
				}
				results = append(results, message.ToolCallID)
			}
		}
		if len(ids) != 2 || len(results) != 2 || ids[0] == ids[1] || ids[0] != results[0] || ids[1] != results[1] {
			t.Fatal("lost assistant/result linkage")
		}
		return ids
	}
	firstIDs := assertHistory(first.request(1))
	if err := current.StartAnonymizedTurn(testAuthContext(), "second question", nil, nil); err != nil {
		t.Fatal(err)
	}
	secondTerminal := waitNext(current, orchestrator.EventTurnCompleted, uint64(firstTerminal.Seq))
	if secondTerminal.TurnID == nil || firstTerminal.TurnID == nil || *secondTerminal.TurnID == *firstTerminal.TurnID {
		t.Fatal("not distinct turns")
	}
	secondIDs := assertHistory(first.request(2))
	if firstIDs[0] != secondIDs[0] || firstIDs[1] != secondIDs[1] {
		t.Fatal("protected historical correlation changed")
	}
	waitForUpsertMessages(t, contextStore, testChatID, 7)
	manager.Close()
	third := &toolHistoryProvider{responses: []orchestrator.ProviderResponse{textResponse("third answer")}}
	hydrated := getTestChat(t, makeManager(third))
	if err := hydrated.StartAnonymizedTurn(testAuthContext(), "third question", nil, nil); err != nil {
		t.Fatal(err)
	}
	waitNext(hydrated, orchestrator.EventTurnCompleted, 0)
	thirdIDs := assertHistory(third.request(0))
	// This fixture intentionally hydrates legacy context without a receipt.
	// Only the certified client-owned context may retain the prior IDs cold.
	if secondIDs[0] == thirdIDs[0] || secondIDs[1] == thirdIDs[1] {
		t.Fatal("non-certified hydrated correlation reused")
	}
	for _, event := range hydrated.Replay(0) {
		if event.Type == orchestrator.EventAgentToolRequest {
			t.Fatal("historical tools replayed")
		}
	}
}
