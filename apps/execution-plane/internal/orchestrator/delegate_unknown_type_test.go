package orchestrator

import (
	"context"
	"testing"
)

// TestDelegateUnknownType covers a delegate_task with an unknown subagent
// type: the exact failed wrapper with the empty task id is returned, NO child
// provider call happens, and the parent continues.
func TestDelegateUnknownType(t *testing.T) {
	t.Parallel()

	team := testTeam(nil, member("researcher", nil))
	resolver := &fakeResolver{team: team, defaults: map[string]string{
		RoleOrchestrator: "orch-model",
		RoleSubagent:     "sub-model",
	}}
	provider := newFakeProvider(
		[]providerHandler{
			respondUsage("", 10, 20, delegateCall("call_1", "Ghost", "Vai", "ghost", "", false)),
			respondUsage("Ho notato che il tipo non esiste.", 10, 20),
		},
		nil,
	)
	rt := newTestRuntime(resolver, provider)
	buf := &EventBuffer{}

	completion, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("Vai")), buf)
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if completion.Status != StatusSucceeded {
		t.Fatalf("completion.Status = %q, want succeeded", completion.Status)
	}

	// No child was created: no child provider call and no child events (only
	// the orchestrator's own agent.started).
	if got := len(provider.ChildCalls()); got != 0 {
		t.Errorf("child call count = %d, want 0", got)
	}
	events := buf.Events()
	if got := len(eventsOfType(events, EventAgentStarted)); got != 1 {
		t.Errorf("agent.started count = %d, want 1 (only the orchestrator)", got)
	}

	parentCalls := provider.ParentCalls()
	if len(parentCalls) != 2 {
		t.Fatalf("parent call count = %d, want 2", len(parentCalls))
	}
	tools := toolMessages(parentCalls[1])
	if len(tools) != 1 {
		t.Fatalf("parent tool messages = %+v, want 1", tools)
	}
	want := "<task id=\"\" state=\"failed\">\n" +
		"<task_error>unknown agent type: ghost is not a valid agent type</task_error>\n" +
		"</task>"
	if tools[0].Content != want {
		t.Errorf("unknown agent tool result mismatch:\ngot:\n%s\nwant:\n%s", tools[0].Content, want)
	}

	// The parent continued and finalized normally.
	if got := len(eventsOfType(events, EventAgentTextDone)); got != 1 {
		t.Errorf("agent.text.done count = %d, want 1", got)
	}
	if last := events[len(events)-1]; last.Type != EventTurnCompleted {
		t.Errorf("last event = %q, want turn.completed", last.Type)
	}
}

// TestDelegateUnknownTypeBackground covers the background variant: a
// structured unknown_agent error, no child created.
func TestDelegateUnknownTypeBackground(t *testing.T) {
	t.Parallel()

	team := testTeam(nil, member("researcher", nil))
	resolver := &fakeResolver{team: team, defaults: map[string]string{
		RoleOrchestrator: "orch-model",
		RoleSubagent:     "sub-model",
	}}
	provider := newFakeProvider(
		[]providerHandler{
			respondUsage("", 10, 20, delegateCall("call_1", "Ghost", "Vai", "ghost", "", true)),
			respondUsage("Ok.", 10, 20),
		},
		nil,
	)
	rt := newTestRuntime(resolver, provider)
	buf := &EventBuffer{}

	if _, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("Vai")), buf); err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if got := len(provider.ChildCalls()); got != 0 {
		t.Errorf("child call count = %d, want 0", got)
	}
	parentCalls := provider.ParentCalls()
	if len(parentCalls) != 2 {
		t.Fatalf("parent call count = %d, want 2", len(parentCalls))
	}
	tools := toolMessages(parentCalls[1])
	if len(tools) != 1 {
		t.Fatalf("parent tool messages = %+v, want 1", tools)
	}
	want := `{"error":"unknown_agent","message":"unknown agent type: ghost"}`
	if tools[0].Content != want {
		t.Errorf("background unknown agent result = %q, want %q", tools[0].Content, want)
	}
}
