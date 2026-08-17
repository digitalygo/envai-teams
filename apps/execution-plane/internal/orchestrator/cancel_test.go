package orchestrator

import (
	"context"
	"errors"
	"testing"
	"time"
)

// TestRunCancelForeground cancels the run while a foreground child is blocked
// on a provider call: the child context is cancelled (the provider sees
// ctx.Done), Run returns a Completion with StatusCanceled and NO error, and
// the stream closes with completion.done finish_reason "canceled".
func TestRunCancelForeground(t *testing.T) {
	t.Parallel()

	team := testTeam(nil, member("researcher", nil))
	resolver := &fakeResolver{team: team, defaults: map[string]string{
		RoleOrchestrator: "orch-model",
		RoleSubagent:     "sub-model",
	}}
	childSawCancel := make(chan struct{})
	never := make(chan struct{})
	childHandler := func(ctx context.Context, call providerCall) (ProviderResponse, error) {
		select {
		case <-ctx.Done():
			close(childSawCancel)
			return ProviderResponse{}, ctx.Err()
		case <-never:
			return ProviderResponse{}, errors.New("child unexpectedly released")
		}
	}
	provider := newFakeProvider(
		[]providerHandler{
			respondUsage("", 10, 20, delegateCall("call_1", "Cerca", "Fai", "researcher", "", false)),
		},
		[]providerHandler{childHandler},
	)
	rt := newTestRuntime(resolver, provider)
	buf := &EventBuffer{}

	type runResult struct {
		completion Completion
		err        error
	}
	done := make(chan runResult, 1)
	go func() {
		c, err := rt.Run(context.Background(), testRequest("cht_1", testUser("Vai")), buf)
		done <- runResult{c, err}
	}()

	waitForCalls(t, provider, 2) // parent tool turn + child blocked call
	if !rt.CancelChat(context.Background(), "cht_1") {
		t.Fatal("CancelChat() = false, want true for a live run")
	}

	select {
	case res := <-done:
		if res.err != nil {
			t.Fatalf("Run() error = %v, want nil (cancellation is not a failure)", res.err)
		}
		if res.completion.Status != StatusCanceled {
			t.Errorf("completion.Status = %q, want canceled", res.completion.Status)
		}
		if res.completion.FinishReason != FinishCanceled {
			t.Errorf("completion.FinishReason = %q, want canceled", res.completion.FinishReason)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Run() did not return after cancellation")
	}

	// The child must observe ctx.Done before Run returns; the bound only
	// guards against a regression.
	select {
	case <-childSawCancel:
	case <-time.After(10 * time.Second):
		t.Fatal("child provider did not observe ctx.Done before Run returned")
	}

	events := buf.Events()
	last := events[len(events)-1]
	if last.Type != EventCompletionDone {
		t.Fatalf("last event = %q, want completion.done", last.Type)
	}
	if last.Payload["finish_reason"] != FinishCanceled {
		t.Errorf("completion.done finish_reason = %v, want canceled", last.Payload["finish_reason"])
	}
	if got := len(eventsOfType(events, EventOrchestratorDone)); got != 0 {
		t.Errorf("orchestrator.done emitted on a cancelled run: %d", got)
	}
}

// TestRunCancelBackground cancels the run while a background child is blocked:
// no synthetic notification is injected after cancellation (the parent call
// count stays unchanged) and Run returns a canceled completion.
func TestRunCancelBackground(t *testing.T) {
	t.Parallel()

	team := testTeam(nil, member("researcher", nil))
	resolver := &fakeResolver{team: team, defaults: map[string]string{
		RoleOrchestrator: "orch-model",
		RoleSubagent:     "sub-model",
	}}
	childSawCancel := make(chan struct{})
	never := make(chan struct{})
	childHandler := func(ctx context.Context, call providerCall) (ProviderResponse, error) {
		select {
		case <-ctx.Done():
			close(childSawCancel)
			return ProviderResponse{}, ctx.Err()
		case <-never:
			return ProviderResponse{}, errors.New("child unexpectedly released")
		}
	}
	provider := newFakeProvider(
		[]providerHandler{
			respondUsage("", 10, 20, delegateCall("call_1", "BG", "Fai", "researcher", "", true)),
			respondUsage("Avviato, attendo.", 10, 20),
		},
		[]providerHandler{childHandler},
	)
	rt := newTestRuntime(resolver, provider)
	buf := &EventBuffer{}

	type runResult struct {
		completion Completion
		err        error
	}
	done := make(chan runResult, 1)
	go func() {
		c, err := rt.Run(context.Background(), testRequest("cht_1", testUser("Vai")), buf)
		done <- runResult{c, err}
	}()

	// Two parent calls: tool turn and end-of-turn final; the parent now waits
	// for the background outcome.
	waitForCalls(t, provider, 2)
	if !rt.CancelChat(context.Background(), "cht_1") {
		t.Fatal("CancelChat() = false, want true for a live run")
	}

	select {
	case res := <-done:
		if res.err != nil {
			t.Fatalf("Run() error = %v, want nil", res.err)
		}
		if res.completion.Status != StatusCanceled {
			t.Errorf("completion.Status = %q, want canceled", res.completion.Status)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Run() did not return after cancellation")
	}

	// The child must observe ctx.Done before Run returns (finish waits for
	// the background child goroutines); the bound only guards against a
	// regression.
	select {
	case <-childSawCancel:
	case <-time.After(10 * time.Second):
		t.Fatal("background child provider did not observe ctx.Done before Run returned")
	}

	// No synthetic inject after cancellation: the parent never re-ran.
	if got := len(provider.ParentCalls()); got != 2 {
		t.Errorf("parent call count = %d, want 2 (no synthetic re-run after cancel)", got)
	}

	// The terminal event closes the stream: completion.done is the LAST
	// event and no agent.done lands after it (finish waits for the child
	// goroutines before emitting the terminal event).
	events := buf.Events()
	lastDone, lastAgentDone := -1, -1
	for i, e := range events {
		switch e.Type {
		case EventCompletionDone:
			lastDone = i
		case EventAgentDone:
			lastAgentDone = i
		}
	}
	if lastDone < 0 {
		t.Fatalf("no completion.done event in %d buffered events", len(events))
	}
	if lastDone != len(events)-1 {
		t.Errorf("completion.done at index %d, want %d (must be the last event)", lastDone, len(events)-1)
	}
	if lastAgentDone >= lastDone {
		t.Errorf("agent.done at index %d lands at/after completion.done at index %d", lastAgentDone, lastDone)
	}
	last := events[lastDone]
	if last.Payload["finish_reason"] != FinishCanceled {
		t.Errorf("completion.done finish_reason = %v, want canceled", last.Payload["finish_reason"])
	}
}
