package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

// ChildCount returns the number of children currently registered on the
// Runtime. It is a test accessor (see background_drain_test.go) used to
// assert that a run never leaves children behind after it completes;
// production code never needs it.
func (rt *Runtime) ChildCount() int {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return len(rt.children)
}

// TestBackgroundDrainQueuedOnCancel admits 9 background delegates in one turn
// (8 fill the running slots, the 9th stays QUEUED), then cancels the run: Run
// returns canceled, the queued child is unregistered and its context
// cancelled, no synthetic outcome is injected for it and it never made a
// provider call.
func TestBackgroundDrainQueuedOnCancel(t *testing.T) {
	t.Parallel()

	team := testTeam(nil, member("researcher", nil))
	resolver := &fakeResolver{team: team, defaults: map[string]string{
		RoleOrchestrator: "orch-model",
		RoleSubagent:     "sub-model",
	}}
	never := make(chan struct{})
	childHandler := func(ctx context.Context, call providerCall) (ProviderResponse, error) {
		select {
		case <-ctx.Done():
			return ProviderResponse{}, ctx.Err()
		case <-never:
			return ProviderResponse{}, errors.New("unexpected release")
		}
	}
	calls := make([]ToolCall, 0, 9)
	for i := 1; i <= 9; i++ {
		calls = append(calls, delegateCall(
			fmt.Sprintf("bg_%d", i),
			fmt.Sprintf("BG%d", i),
			fmt.Sprintf("Prompt %d", i),
			"researcher", "", true,
		))
	}
	childHandlers := make([]providerHandler, maxRunningBackground)
	for i := range childHandlers {
		childHandlers[i] = childHandler
	}
	provider := newFakeProvider(
		[]providerHandler{
			respondUsage("", 10, 20, calls...),
			respondUsage("Avviato, attendo.", 10, 20),
		},
		childHandlers,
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

	// 2 parent calls + 8 running children blocked in the provider: the 9th
	// child is admitted to the queue, registered, and never started.
	waitForCalls(t, provider, 2+maxRunningBackground)
	if got := len(provider.ChildCalls()); got != maxRunningBackground {
		t.Fatalf("child call count = %d, want %d (queued child must not start)", got, maxRunningBackground)
	}

	// The running acks arrive in call order: the LAST ack of the second
	// parent call is the queued child's id.
	parentCalls := provider.ParentCalls()
	if len(parentCalls) != 2 {
		t.Fatalf("parent call count = %d, want 2", len(parentCalls))
	}
	tools := toolMessages(parentCalls[1])
	if len(tools) != 9 {
		t.Fatalf("parent tool messages = %d, want 9 running acks", len(tools))
	}
	match := runningTaskIDRe.FindStringSubmatch(tools[8].Content)
	if match == nil {
		t.Fatalf("no running ack in the 9th tool message: %q", tools[8].Content)
	}
	queuedID := match[1]
	queuedChild, ok := rt.lookupChild(queuedID)
	if !ok {
		t.Fatalf("queued child %s not registered before cancel", queuedID)
	}
	if got := rt.ChildCount(); got != 9 {
		t.Fatalf("ChildCount() before cancel = %d, want 9", got)
	}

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
	case <-time.After(10 * time.Second):
		t.Fatal("Run() did not return after cancellation")
	}

	// The queued child is unregistered and its cancel was invoked.
	if _, ok := rt.lookupChild(queuedID); ok {
		t.Errorf("queued child %s still registered after Run returned", queuedID)
	}
	if queuedChild.ctx.Err() == nil {
		t.Error("queued child context is not cancelled after Run returned")
	}
	if got := rt.ChildCount(); got != 0 {
		t.Errorf("ChildCount() = %d after Run, want 0 (no leaked children)", got)
	}

	// No provider call ever happened for the queued child, and no synthetic
	// inject re-ran the parent (parent call count stays 2).
	if got := len(provider.ChildCalls()); got != maxRunningBackground {
		t.Errorf("child call count after cancel = %d, want %d", got, maxRunningBackground)
	}
	if got := len(provider.ParentCalls()); got != 2 {
		t.Errorf("parent call count after cancel = %d, want 2 (no synthetic re-run)", got)
	}
}

// TestBackgroundDrainRepeatedCycles runs the queued-child cancel cycle 3
// times sequentially on the SAME Runtime and asserts ChildCount() returns to
// 0 after every Run completes, proving the registry does not grow across
// repeated authenticated cancel cycles.
func TestBackgroundDrainRepeatedCycles(t *testing.T) {
	t.Parallel()

	team := testTeam(nil, member("researcher", nil))
	resolver := &fakeResolver{team: team, defaults: map[string]string{
		RoleOrchestrator: "orch-model",
		RoleSubagent:     "sub-model",
	}}
	never := make(chan struct{})
	childHandler := func(ctx context.Context, call providerCall) (ProviderResponse, error) {
		select {
		case <-ctx.Done():
			return ProviderResponse{}, ctx.Err()
		case <-never:
			return ProviderResponse{}, errors.New("unexpected release")
		}
	}
	parentHandlers := make([]providerHandler, 0, 6)
	childHandlers := make([]providerHandler, 0, 3*maxRunningBackground)
	for cycle := 1; cycle <= 3; cycle++ {
		calls := make([]ToolCall, 0, 9)
		for i := 1; i <= 9; i++ {
			calls = append(calls, delegateCall(
				fmt.Sprintf("cyc_%d_bg_%d", cycle, i),
				fmt.Sprintf("BG%d", i),
				fmt.Sprintf("Prompt %d", i),
				"researcher", "", true,
			))
		}
		parentHandlers = append(parentHandlers,
			respondUsage("", 10, 20, calls...),
			respondUsage("Avviato, attendo.", 10, 20),
		)
		for i := 0; i < maxRunningBackground; i++ {
			childHandlers = append(childHandlers, childHandler)
		}
	}
	provider := newFakeProvider(parentHandlers, childHandlers)
	rt := newTestRuntime(resolver, provider)

	for cycle := 1; cycle <= 3; cycle++ {
		chatID := fmt.Sprintf("cht_cyc_%d", cycle)
		type runResult struct {
			completion Completion
			err        error
		}
		done := make(chan runResult, 1)
		go func() {
			c, err := rt.Run(context.Background(), testRequest(chatID, testUser("Vai")), &EventBuffer{})
			done <- runResult{c, err}
		}()

		waitForCalls(t, provider, (2+maxRunningBackground)*cycle)
		if !rt.CancelChat(context.Background(), chatID) {
			t.Fatalf("cycle %d: CancelChat() = false, want true for a live run", cycle)
		}
		select {
		case res := <-done:
			if res.err != nil {
				t.Fatalf("cycle %d: Run() error = %v, want nil", cycle, res.err)
			}
			if res.completion.Status != StatusCanceled {
				t.Errorf("cycle %d: completion.Status = %q, want canceled", cycle, res.completion.Status)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("cycle %d: Run() did not return after cancellation", cycle)
		}

		if got := rt.ChildCount(); got != 0 {
			t.Fatalf("cycle %d: ChildCount() = %d after Run, want 0 (registry leaked)", cycle, got)
		}
	}
}
