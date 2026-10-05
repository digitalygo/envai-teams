package orchestrator

import (
	"context"
	"errors"
	"strings"
	"testing"
)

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

	releaseAfterUpdate := func(ctx context.Context, call providerCall) (ProviderResponse, error) {
		close(release)
		return respondUsage("Fine turno, aspetto.", 10, 20)(ctx, call)
	}

	provider := newFakeProvider(
		[]providerHandler{
			respondUsage("", 10, 20, delegateCall("call_1", "BG task", "Prompt BG", "researcher", "", true)),
			updateTurn,
			releaseAfterUpdate,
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
	if doneEvents := eventsOfType(events, EventAgentDone); len(doneEvents) != 2 {
		t.Fatalf("agent.done count = %d, want exactly 2 (child + root)", len(doneEvents))
	}

	tools := toolMessages(parentCalls[2])
	if len(tools) != 2 {
		t.Fatalf("parent tool messages = %+v, want [running ack, updated ack]", tools)
	}
	if tools[1].Content != BackgroundTaskUpdated() {
		t.Errorf("update ack = %q, want %q", tools[1].Content, BackgroundTaskUpdated())
	}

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
