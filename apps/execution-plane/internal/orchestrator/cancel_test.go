package orchestrator

import (
	"context"
	"errors"
	"testing"
	"time"
)

// TestRunCancelForeground cancels the turn while a foreground child is blocked
// on a provider call: the child context is cancelled (the provider sees
// ctx.Done), ExecuteTurn returns a Completion with StatusCanceled and NO error, and
// the stream closes with turn.cancelled reason "user_cancelled".
func TestExecuteTurnCancelForeground(t *testing.T) {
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
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan runResult, 1)
	go func() {
		c, err := rt.ExecuteTurn(ctx, testRequest("cht_1", testUser("Vai")), buf)
		done <- runResult{c, err}
	}()

	waitForCalls(t, provider, 2) // parent tool turn + child blocked call
	cancel()

	select {
	case res := <-done:
		if res.err != nil {
			t.Fatalf("ExecuteTurn() error = %v, want nil (cancellation is not a failure)", res.err)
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

	// The child must observe ctx.Done before ExecuteTurn returns; the bound only
	// guards against a regression.
	select {
	case <-childSawCancel:
	case <-time.After(10 * time.Second):
		t.Fatal("child provider did not observe ctx.Done before ExecuteTurn returned")
	}

	events := buf.Events()
	last := events[len(events)-1]
	if last.Type != EventTurnCancelled {
		t.Fatalf("last event = %q, want turn.cancelled", last.Type)
	}
	if last.Payload["reason"] != "user_cancelled" {
		t.Errorf("turn.cancelled reason = %v, want user_cancelled", last.Payload["reason"])
	}
	if got := len(eventsOfType(events, EventAgentTextDone)); got != 0 {
		t.Errorf("agent.text.done emitted on a cancelled turn: %d", got)
	}
}

// TestRunCancelBackground cancels the turn while a background child is blocked:
// no synthetic notification is injected after cancellation (the parent call
// count stays unchanged) and ExecuteTurn returns a canceled completion.
func TestExecuteTurnCancelBackground(t *testing.T) {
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
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan runResult, 1)
	go func() {
		c, err := rt.ExecuteTurn(ctx, testRequest("cht_1", testUser("Vai")), buf)
		done <- runResult{c, err}
	}()

	// Two parent calls plus the background child call: the tool turn, the
	// child's first provider call (which blocks in childHandler) and the
	// parent's end-of-turn final. Waiting for all three guarantees the child
	// is already blocked before the cancellation lands.
	waitForCalls(t, provider, 3)
	cancel()

	select {
	case res := <-done:
		if res.err != nil {
			t.Fatalf("ExecuteTurn() error = %v, want nil", res.err)
		}
		if res.completion.Status != StatusCanceled {
			t.Errorf("completion.Status = %q, want canceled", res.completion.Status)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Run() did not return after cancellation")
	}

	// The child must observe ctx.Done before ExecuteTurn returns (finish waits for
	// the background child goroutines); the bound only guards against a
	// regression.
	select {
	case <-childSawCancel:
	case <-time.After(10 * time.Second):
		t.Fatal("background child provider did not observe ctx.Done before ExecuteTurn returned")
	}

	// No synthetic inject after cancellation: the parent never re-ran.
	if got := len(provider.ParentCalls()); got != 2 {
		t.Errorf("parent call count = %d, want 2 (no synthetic re-run after cancel)", got)
	}

	// The terminal event closes the stream: turn.cancelled is the LAST
	// event and no agent.done lands after it (finish waits for the child
	// goroutines before emitting the terminal event).
	events := buf.Events()
	lastDone, lastAgentDone := -1, -1
	for i, e := range events {
		switch e.Type {
		case EventTurnCancelled:
			lastDone = i
		case EventAgentDone:
			lastAgentDone = i
		}
	}
	if lastDone < 0 {
		t.Fatalf("no turn.cancelled event in %d buffered events", len(events))
	}
	if lastDone != len(events)-1 {
		t.Errorf("turn.cancelled at index %d, want %d (must be the last event)", lastDone, len(events)-1)
	}
	if lastAgentDone >= lastDone {
		t.Errorf("agent.done at index %d lands at/after turn.cancelled at index %d", lastAgentDone, lastDone)
	}
	last := events[lastDone]
	if last.Payload["reason"] != "user_cancelled" {
		t.Errorf("turn.cancelled reason = %v, want user_cancelled", last.Payload["reason"])
	}
}
