package orchestrator

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// TestBackgroundContextUpdate covers the same-task_id update path: while the
// background child is running, the parent delegates again with the same
// task_id and receives "Background task updated"; the update is delivered
// into the child's history as a ContextUpdateData role=user message and
// exactly ONE child is created (the update never spawns a second child).
//
// The child's first provider call blocks on a release channel to hold the
// child active while the update lands. Depending on goroutine scheduling the
// update either arrives before the child's first call (the call already
// carries it and the child returns on it: 1 child call) or while the call is
// blocked (the spec-mandated "append and continue" re-runs the child with
// the update: 2 child calls). Both are valid; the test asserts the invariants
// that hold in both: one child, the update in the child's final history, the
// exact update ack, and the post-update result in the synthetic.
func TestBackgroundContextUpdate(t *testing.T) {
	t.Parallel()

	team := testTeam(nil, member("researcher", nil))
	resolver := &fakeResolver{team: team, defaults: map[string]string{
		RoleOrchestrator: "orch-model",
		RoleSubagent:     "sub-model",
	}}
	release := make(chan struct{})
	const finalOutput = "Risultato dopo l'aggiornamento."
	wantUpdate := ContextUpdateData("Nuovo contesto")

	// The second parent turn re-delegates with the SAME task_id, extracted at
	// runtime from the turnning-ack tool message of the previous turn.
	updateTurn := func(ctx context.Context, call providerCall) (ProviderResponse, error) {
		id := taskIDFromMessages(call.messages, runningTaskIDRe)
		if id == "" {
			return ProviderResponse{}, errors.New("no running task id in parent history")
		}
		tc := delegateCall("call_2", "Aggiorna", "Nuovo contesto", "researcher", id, false)
		return ProviderResponse{
			Message:          AssistantMessage{Role: "assistant", Content: "", ToolCalls: []ToolCall{tc}},
			PromptTokens:     10,
			CompletionTokens: 20,
		}, nil
	}

	// First child handler: if the update already reached the child before its
	// first call, the call carries it and returns immediately; otherwise the
	// call blocks until the update has been delivered and the test releases
	// it (the update is then consumed by the post-call drain).
	firstChildCall := func(ctx context.Context, call providerCall) (ProviderResponse, error) {
		for _, m := range call.messages {
			if m.Role == "user" && strings.Contains(m.Content, wantUpdate) {
				return ProviderResponse{
					Message:          AssistantMessage{Role: "assistant", Content: finalOutput},
					PromptTokens:     1,
					CompletionTokens: 1,
				}, nil
			}
		}
		return block(release)(ctx, call)
	}

	provider := newFakeProvider(
		[]providerHandler{
			respondUsage("", 10, 20, delegateCall("call_1", "BG task", "Prompt BG", "researcher", "", true)),
			updateTurn,
			respondUsage("Fine turno, aspetto.", 10, 20),
			respondUsage("Ecco il risultato aggiornato.", 10, 20),
		},
		[]providerHandler{
			firstChildCall,
			respondUsage(finalOutput, 1, 1),
		},
	)
	rt := newTestRuntime(resolver, provider)
	buf := &EventBuffer{}

	type runResult struct {
		completion Completion
		err        error
	}
	done := make(chan runResult, 1)
	go func() {
		c, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("Vai")), buf)
		done <- runResult{c, err}
	}()

	// Wait until the parent's update turn is done (three parent calls are
	// recorded: tool turn, update turn, end-of-turn final), then release the
	// child.
	waitForCalls(t, provider, 3)
	close(release)

	res := <-done
	if res.err != nil {
		t.Fatalf("ExecuteTurn() error = %v", res.err)
	}
	if res.completion.Status != StatusSucceeded {
		t.Fatalf("completion.Status = %q, want succeeded", res.completion.Status)
	}

	events := buf.Events()
	delegates := eventsOfType(events, EventAgentDelegated)
	if len(delegates) != 1 {
		t.Fatalf("agent.delegated count = %d, want exactly 1 (no second child)", len(delegates))
	}
	parentCalls := provider.ParentCalls()
	if len(parentCalls) != 4 {
		t.Fatalf("parent call count = %d, want 4", len(parentCalls))
	}
	childID := taskIDFromMessages(parentCalls[2].messages, runningTaskIDRe)
	if !ValidCompletionID(childID) {
		t.Fatalf("running task id = %q, want cmpl_ id", childID)
	}
	if started := eventsOfType(events, EventAgentStarted); len(started) != 2 {
		t.Fatalf("agent.started count = %d, want exactly 2 (orchestrator + child)", len(started))
	}
	if doneEvents := eventsOfType(events, EventAgentDone); len(doneEvents) != 1 {
		t.Fatalf("agent.done count = %d, want exactly 1", len(doneEvents))
	}

	// The update acknowledgment is the exact "Background task updated" text
	// as the second parent tool message.
	tools := toolMessages(parentCalls[2])
	if len(tools) != 2 {
		t.Fatalf("parent tool messages = %+v, want [running ack, updated ack]", tools)
	}
	if tools[1].Content != BackgroundTaskUpdated() {
		t.Errorf("update ack = %q, want %q", tools[1].Content, BackgroundTaskUpdated())
	}

	// The child received the update: the LAST child call history carries the
	// ContextUpdateData wrapper as a role=user message (either the first call
	// when the update arrived early, or the re-run when it arrived while the
	// first call was blocked).
	childCalls := provider.ChildCalls()
	if len(childCalls) < 1 || len(childCalls) > 2 {
		t.Fatalf("child call count = %d, want 1 or 2 (single child, update may need a re-run)", len(childCalls))
	}
	found := false
	for _, u := range userMessages(childCalls[len(childCalls)-1]) {
		if u.Content == wantUpdate {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("child history missing context update;\nusers:\n%+v\nwant:\n%s", userMessages(childCalls[len(childCalls)-1]), wantUpdate)
	}

	// The final synthetic carried the child's post-update output.
	wantInjected := BackgroundCompleted(childID, "BG task", finalOutput) + "\n\n" + BackgroundProcessDirective
	found = false
	for _, u := range userMessages(parentCalls[3]) {
		if u.Content == wantInjected {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("synthetic injection missing;\nusers:\n%+v", userMessages(parentCalls[3]))
	}
}
