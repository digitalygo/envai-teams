package orchestrator

import (
	"context"
	"errors"
	"testing"
)

// TestTaskNotActive covers the task_not_active structured error: a task_id
// that is not an active runnable task (unknown id, malformed shape, or a
// terminal child) yields the exact structured error and never creates a new
// child.
func TestTaskNotActive(t *testing.T) {
	t.Parallel()

	want := `{"error":"task_not_active","message":"task_id is not an active runnable task"}`

	t.Run("unknown task id", func(t *testing.T) {
		t.Parallel()
		team := testTeam(nil, member("researcher", nil))
		resolver := &fakeResolver{team: team, defaults: map[string]string{
			RoleOrchestrator: "orch-model",
			RoleSubagent:     "sub-model",
		}}
		provider := newFakeProvider(
			[]providerHandler{
				respondUsage("", 10, 20, delegateCall("call_1", "Riprendi", "Altro", "researcher", "cmpl_nonexistent", false)),
				respondUsage("Ok.", 10, 20),
			},
			nil,
		)
		rt := newTestRuntime(resolver, provider)
		buf := &EventBuffer{}

		if _, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("Vai")), buf); err != nil {
			t.Fatalf("ExecuteTurn() error = %v", err)
		}
		assertToolResult(t, provider, want)
		if got := len(provider.ChildCalls()); got != 0 {
			t.Errorf("child call count = %d, want 0", got)
		}
	})

	t.Run("malformed task id shape", func(t *testing.T) {
		t.Parallel()
		team := testTeam(nil, member("researcher", nil))
		resolver := &fakeResolver{team: team, defaults: map[string]string{
			RoleOrchestrator: "orch-model",
			RoleSubagent:     "sub-model",
		}}
		provider := newFakeProvider(
			[]providerHandler{
				respondUsage("", 10, 20, delegateCall("call_1", "Riprendi", "Altro", "researcher", "not-a-completion-id", false)),
				respondUsage("Ok.", 10, 20),
			},
			nil,
		)
		rt := newTestRuntime(resolver, provider)
		buf := &EventBuffer{}

		if _, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("Vai")), buf); err != nil {
			t.Fatalf("ExecuteTurn() error = %v", err)
		}
		assertToolResult(t, provider, want)
		if got := len(provider.ChildCalls()); got != 0 {
			t.Errorf("child call count = %d, want 0", got)
		}
	})

	t.Run("terminal task id", func(t *testing.T) {
		t.Parallel()
		team := testTeam(nil, member("researcher", nil))
		resolver := &fakeResolver{team: team, defaults: map[string]string{
			RoleOrchestrator: "orch-model",
			RoleSubagent:     "sub-model",
		}}
		// After the foreground child completed, re-delegating with its id is
		// task_not_active (the child is terminal and unregistered).
		resumeTurn := func(ctx context.Context, call providerCall) (ProviderResponse, error) {
			id := taskIDFromMessages(call.messages, completedTaskIDRe)
			if id == "" {
				return ProviderResponse{}, errors.New("no completed task id in parent history")
			}
			tc := delegateCall("call_2", "Riprendi", "Altro", "researcher", id, false)
			return ProviderResponse{
				Message:          AssistantMessage{Role: "assistant", Content: "", ToolCalls: []ToolCall{tc}},
				PromptTokens:     10,
				CompletionTokens: 20,
			}, nil
		}
		provider := newFakeProvider(
			[]providerHandler{
				respondUsage("", 10, 20, delegateCall("call_1", "Primo", "Fai", "researcher", "", false)),
				resumeTurn,
				respondUsage("Ok.", 10, 20),
			},
			[]providerHandler{
				respondUsage("Risultato", 5, 5),
			},
		)
		rt := newTestRuntime(resolver, provider)
		buf := &EventBuffer{}

		if _, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("Vai")), buf); err != nil {
			t.Fatalf("ExecuteTurn() error = %v", err)
		}
		parentCalls := provider.ParentCalls()
		if len(parentCalls) != 3 {
			t.Fatalf("parent call count = %d, want 3", len(parentCalls))
		}
		tools := toolMessages(parentCalls[2])
		if len(tools) != 2 {
			t.Fatalf("parent tool messages = %+v, want [completed result, task_not_active]", tools)
		}
		if tools[1].Content != want {
			t.Errorf("terminal task_id result = %q, want %q", tools[1].Content, want)
		}
		// Exactly one child ran: the update never spawned a second one (the
		// orchestrator emits its own agent.started too).
		if started := eventsOfType(buf.Events(), EventAgentStarted); len(started) != 2 {
			t.Errorf("agent.started count = %d, want 2 (orchestrator + child)", len(started))
		}
	})
}

// assertToolResult checks that the second parent call carried exactly one
// tool message with the wanted content.
func assertToolResult(t *testing.T, provider *fakeProvider, want string) {
	t.Helper()
	parentCalls := provider.ParentCalls()
	if len(parentCalls) != 2 {
		t.Fatalf("parent call count = %d, want 2", len(parentCalls))
	}
	tools := toolMessages(parentCalls[1])
	if len(tools) != 1 {
		t.Fatalf("parent tool messages = %+v, want 1", tools)
	}
	if tools[0].Content != want {
		t.Errorf("tool result = %q, want %q", tools[0].Content, want)
	}
}
