package orchestrator

import (
	"context"
	"errors"
	"testing"
)

// TestDelegateParallel covers one turn with two foreground delegates: both
// children run in parallel (all-settled — one fails, the other succeeds) and
// the tool results come back in the ORIGINAL tool-call order.
func TestDelegateParallel(t *testing.T) {
	t.Parallel()

	team := testTeam(nil, member("researcher", nil), member("coder", nil))
	resolver := &fakeResolver{team: team, defaults: map[string]string{
		RoleOrchestrator: "orch-model",
		RoleSubagent:     "sub-model",
	}}
	// The child handler branches on the delegated prompt so the outcome is
	// deterministic regardless of which child goroutine pops the handler
	// first.
	childHandler := func(ctx context.Context, call providerCall) (ProviderResponse, error) {
		users := userMessages(call)
		last := users[len(users)-1].Content
		switch last {
		case "Prompt A":
			return ProviderResponse{
				Message:          AssistantMessage{Role: "assistant", Content: "Alpha output"},
				PromptTokens:     5,
				CompletionTokens: 7,
			}, nil
		case "Prompt B":
			return ProviderResponse{}, errors.New("boom")
		default:
			return ProviderResponse{}, errors.New("unexpected child prompt: " + last)
		}
	}
	provider := newFakeProvider(
		[]providerHandler{
			respondUsage("", 10, 20,
				delegateCall("call_1", "Task A", "Prompt A", "researcher", "", false),
				delegateCall("call_2", "Task B", "Prompt B", "coder", "", false),
			),
			respondUsage("Done", 10, 20),
		},
		[]providerHandler{childHandler, childHandler},
	)
	rt := newTestRuntime(resolver, provider)
	buf := &EventBuffer{}

	completion, err := rt.Run(context.Background(), testRequest("cht_1", testUser("Vai")), buf)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if completion.Status != StatusSucceeded {
		t.Fatalf("completion.Status = %q, want succeeded", completion.Status)
	}

	// Both children ran (all-settled: the failing child never aborts the
	// sibling).
	if got := len(provider.ChildCalls()); got != 2 {
		t.Fatalf("child call count = %d, want 2", got)
	}

	// Map each delegate event to its task id via the description, then check
	// the tool results in ORIGINAL call order.
	events := buf.Events()
	idByDescription := map[string]string{}
	for _, e := range eventsOfType(events, EventOrchestratorDelegate) {
		inputs := e.Payload["inputs"].(map[string]any)
		idByDescription[inputs["description"].(string)] = e.Payload["task"].(string)
	}
	idA := idByDescription["Task A"]
	idB := idByDescription["Task B"]
	if idA == "" || idB == "" {
		t.Fatalf("delegate events missing task ids: %v", idByDescription)
	}

	parentCalls := provider.ParentCalls()
	if len(parentCalls) != 2 {
		t.Fatalf("parent call count = %d, want 2", len(parentCalls))
	}
	tools := toolMessages(parentCalls[1])
	if len(tools) != 2 {
		t.Fatalf("parent tool messages = %+v, want 2", tools)
	}
	wantFirst := "<task id=\"" + idA + "\" state=\"completed\">\n" +
		"<task_result>Alpha output</task_result>\n" +
		"</task>"
	if tools[0].Content != wantFirst {
		t.Errorf("tool result 0 mismatch:\ngot:\n%s\nwant:\n%s", tools[0].Content, wantFirst)
	}
	wantSecond := "<task id=\"" + idB + "\" state=\"failed\">\n" +
		"<task_error>boom</task_error>\n" +
		"</task>"
	if tools[1].Content != wantSecond {
		t.Errorf("tool result 1 mismatch:\ngot:\n%s\nwant:\n%s", tools[1].Content, wantSecond)
	}

	// The parent still finalized (all-settled) and closed with success.
	if last := events[len(events)-1]; last.Type != EventCompletionDone {
		t.Errorf("last event = %q, want completion.done", last.Type)
	}
	if eventsOfType(events, EventOrchestratorDone) == nil {
		t.Error("orchestrator.done not emitted")
	}
}
