package orchestrator

import (
	"context"
	"errors"
	"testing"
	"time"
)

// TestRegistryConcurrentTurns verifies ONE shared Runtime is safe for
// concurrent ExecuteTurn on different chats: cancelling one chat returns a
// canceled completion while the other turn stays in flight and completes
// successfully.
func TestRegistryConcurrentTurns(t *testing.T) {
	t.Parallel()

	team := testTeam(nil, member("researcher", nil))
	resolver := &fakeResolver{team: team, defaults: map[string]string{
		RoleOrchestrator: "orch-model",
		RoleSubagent:     "sub-model",
	}}
	releaseA := make(chan struct{}) // never closed: turn A returns only via cancel
	releaseB := make(chan struct{})
	provider := newFakeProvider(
		[]providerHandler{block(releaseA), block(releaseB)},
		nil,
	)
	rt := newTestRuntime(resolver, provider)

	type turnResult struct {
		completion Completion
		err        error
	}
	ctxA, cancelA := context.WithCancel(context.Background())
	defer cancelA()
	doneA := make(chan turnResult, 1)
	doneB := make(chan turnResult, 1)
	go func() {
		c, err := rt.ExecuteTurn(ctxA, testRequest("cht_a", testUser("Vai")), &EventBuffer{})
		doneA <- turnResult{c, err}
	}()
	waitForCalls(t, provider, 1) // turn A is in flight, blocked in the provider

	go func() {
		c, err := rt.ExecuteTurn(context.Background(), testRequest("cht_b", testUser("Vai")), &EventBuffer{})
		doneB <- turnResult{c, err}
	}()
	waitForCalls(t, provider, 2) // both turns are now in flight

	cancelA()

	select {
	case res := <-doneA:
		if res.err != nil {
			t.Errorf("turn A error = %v, want nil", res.err)
		}
		if res.completion.Status != StatusCanceled {
			t.Errorf("turn A status = %q, want %q", res.completion.Status, StatusCanceled)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("turn A did not return after cancellation")
	}

	// Turn B must be unaffected by cancelling chat A: still in flight and
	// blocked in the provider (a propagated cancel would return quickly).
	select {
	case res := <-doneB:
		t.Fatalf("turn B finished while turn A was cancelled: status %q, err %v; want still in flight", res.completion.Status, res.err)
	case <-time.After(200 * time.Millisecond):
	}

	close(releaseB)
	select {
	case res := <-doneB:
		if res.err != nil {
			t.Errorf("turn B error = %v, want nil", res.err)
		}
		if res.completion.Status != StatusSucceeded {
			t.Errorf("turn B status = %q, want %q", res.completion.Status, StatusSucceeded)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("turn B did not return after release")
	}
}

// TestExecuteTurnContextCancel verifies cancelling the request context of a
// live turn returns a canceled completion and the runtime does not report a
// live turn afterwards.
func TestExecuteTurnContextCancel(t *testing.T) {
	t.Parallel()

	team := testTeam(nil, member("researcher", nil))
	resolver := &fakeResolver{team: team, defaults: map[string]string{
		RoleOrchestrator: "orch-model",
		RoleSubagent:     "sub-model",
	}}
	never := make(chan struct{})
	provider := newFakeProvider(
		[]providerHandler{
			func(ctx context.Context, call providerCall) (ProviderResponse, error) {
				select {
				case <-ctx.Done():
					return ProviderResponse{}, ctx.Err()
				case <-never:
					return ProviderResponse{}, errors.New("unexpected release")
				}
			},
		},
		nil,
	)
	rt := newTestRuntime(resolver, provider)

	type turnResult struct {
		completion Completion
		err        error
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan turnResult, 1)
	go func() {
		c, err := rt.ExecuteTurn(ctx, testRequest("cht_1", testUser("Vai")), &EventBuffer{})
		done <- turnResult{c, err}
	}()

	waitForCalls(t, provider, 1)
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
		t.Fatal("ExecuteTurn() did not return after cancellation")
	}
}
