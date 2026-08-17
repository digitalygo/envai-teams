package orchestrator

import (
	"context"
	"errors"
	"testing"
	"time"
)

// TestRegistryConcurrentRuns verifies ONE shared Runtime is safe for
// concurrent Run on different chats: cancelling one chat returns a canceled
// completion while the other run stays in flight and completes successfully.
func TestRegistryConcurrentRuns(t *testing.T) {
	t.Parallel()

	team := testTeam(nil, member("researcher", nil))
	resolver := &fakeResolver{team: team, defaults: map[string]string{
		RoleOrchestrator: "orch-model",
		RoleSubagent:     "sub-model",
	}}
	releaseA := make(chan struct{}) // never closed: run A returns only via cancel
	releaseB := make(chan struct{})
	provider := newFakeProvider(
		[]providerHandler{block(releaseA), block(releaseB)},
		nil,
	)
	rt := newTestRuntime(resolver, provider)

	type runResult struct {
		completion Completion
		err        error
	}
	doneA := make(chan runResult, 1)
	doneB := make(chan runResult, 1)
	go func() {
		c, err := rt.Run(context.Background(), testRequest("cht_a", testUser("Vai")), &EventBuffer{})
		doneA <- runResult{c, err}
	}()
	waitForCalls(t, provider, 1) // run A is in flight, blocked in the provider

	go func() {
		c, err := rt.Run(context.Background(), testRequest("cht_b", testUser("Vai")), &EventBuffer{})
		doneB <- runResult{c, err}
	}()
	waitForCalls(t, provider, 2) // both runs are now in flight

	if !rt.CancelChat(context.Background(), "cht_a") {
		t.Fatal("CancelChat(chat A) = false, want true for a live run")
	}

	select {
	case res := <-doneA:
		if res.err != nil {
			t.Errorf("run A error = %v, want nil", res.err)
		}
		if res.completion.Status != StatusCanceled {
			t.Errorf("run A status = %q, want %q", res.completion.Status, StatusCanceled)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("run A did not return after CancelChat")
	}

	// Run B must be unaffected by cancelling chat A: still in flight and
	// blocked in the provider (a propagated cancel would return quickly).
	select {
	case res := <-doneB:
		t.Fatalf("run B finished while run A was cancelled: status %q, err %v; want still in flight", res.completion.Status, res.err)
	case <-time.After(200 * time.Millisecond):
	}

	close(releaseB)
	select {
	case res := <-doneB:
		if res.err != nil {
			t.Errorf("run B error = %v, want nil", res.err)
		}
		if res.completion.Status != StatusSucceeded {
			t.Errorf("run B status = %q, want %q", res.completion.Status, StatusSucceeded)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("run B did not return after release")
	}

	if rt.CancelChat(context.Background(), "cht_ghost") {
		t.Error("CancelChat(unknown chat) = true, want false")
	}
}

// TestCancelChatUnknown verifies CancelChat reports false for chats with no
// live run.
func TestCancelChatUnknown(t *testing.T) {
	t.Parallel()

	rt := newTestRuntime(&fakeResolver{}, newFakeProvider(nil, nil))
	if rt.CancelChat(context.Background(), "cht_ghost") {
		t.Error("CancelChat(unknown chat) = true, want false")
	}
}

// TestCancelChatLiveRun verifies CancelChat cancels a live run: Run returns a
// canceled completion, and the run is unregistered so a second CancelChat
// returns false.
func TestCancelChatLiveRun(t *testing.T) {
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

	type runResult struct {
		completion Completion
		err        error
	}
	done := make(chan runResult, 1)
	go func() {
		c, err := rt.Run(context.Background(), testRequest("cht_1", testUser("Vai")), &EventBuffer{})
		done <- runResult{c, err}
	}()

	waitForCalls(t, provider, 1)
	if !rt.CancelChat(context.Background(), "cht_1") {
		t.Fatal("CancelChat(live chat) = false, want true")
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
		t.Fatal("Run() did not return after CancelChat")
	}

	if rt.CancelChat(context.Background(), "cht_1") {
		t.Error("CancelChat after run exit = true, want false (run unregistered)")
	}
}
