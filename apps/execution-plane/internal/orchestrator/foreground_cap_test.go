package orchestrator

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"
)

// TestForegroundPerTurnCap scripts ONE parent turn emitting 20 foreground
// delegate_task calls with the per-turn cap at 16: exactly 16 children are
// created and executed, the remaining 4 tool results are the exact structured
// task_rejected error, results still map in ORIGINAL call order, and the
// parent continues and finalizes.
func TestForegroundPerTurnCap(t *testing.T) {
	t.Parallel()

	team := testTeam(nil, member("researcher", nil))
	resolver := &fakeResolver{team: team, defaults: map[string]string{
		RoleOrchestrator: "orch-model",
		RoleSubagent:     "sub-model",
	}}
	// The child handler branches on the delegated prompt so the outcome of
	// every accepted child is deterministic regardless of goroutine order.
	childHandler := func(ctx context.Context, call providerCall) (ProviderResponse, error) {
		users := userMessages(call)
		last := users[len(users)-1].Content
		return ProviderResponse{
			Message:          AssistantMessage{Role: "assistant", Content: "Output for " + last},
			PromptTokens:     1,
			CompletionTokens: 1,
		}, nil
	}
	calls := make([]ToolCall, 0, 20)
	for i := 0; i < 20; i++ {
		calls = append(calls, delegateCall(
			fmt.Sprintf("call_%d", i),
			fmt.Sprintf("Task %d", i),
			fmt.Sprintf("Prompt %d", i),
			"researcher", "", false,
		))
	}
	childHandlers := make([]providerHandler, 16)
	for i := range childHandlers {
		childHandlers[i] = childHandler
	}
	provider := newFakeProvider(
		[]providerHandler{
			respondUsage("", 10, 20, calls...),
			respondUsage("Sintesi finale.", 10, 20),
		},
		childHandlers,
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

	// Exactly 16 children executed: 16 child provider calls, 16 delegate
	// events, no children left registered.
	if got := len(provider.ChildCalls()); got != maxForegroundDelegationsPerTurn {
		t.Fatalf("child call count = %d, want %d", got, maxForegroundDelegationsPerTurn)
	}
	if got := len(eventsOfType(buf.Events(), EventAgentDelegated)); got != maxForegroundDelegationsPerTurn {
		t.Errorf("agent.delegated count = %d, want %d", got, maxForegroundDelegationsPerTurn)
	}
	if got := rt.ChildCount(); got != 0 {
		t.Errorf("ChildCount() = %d after ExecuteTurn, want 0", got)
	}

	// Map each accepted delegate event to its task id via the description,
	// then check the 20 tool results in ORIGINAL call order. The delegate
	// events carry only the child instance id; the completion ids live in the
	// tool wrappers, which preserve original call order.
	events := buf.Events()
	idByDescription := map[string]string{}
	parentCalls := provider.ParentCalls()
	if len(parentCalls) != 2 {
		t.Fatalf("parent call count = %d, want 2 (the parent continues after the rejected calls)", len(parentCalls))
	}
	tools := toolMessages(parentCalls[1])
	if len(tools) != 20 {
		t.Fatalf("parent tool messages = %d, want 20 (16 executed + 4 rejected)", len(tools))
	}
	for i := 0; i < maxForegroundDelegationsPerTurn; i++ {
		idByDescription[fmt.Sprintf("Task %d", i)] = taskIDFromMessages([]Message{tools[i]}, completedTaskIDRe)
	}
	for i := 0; i < 20; i++ {
		if i < maxForegroundDelegationsPerTurn {
			id := idByDescription[fmt.Sprintf("Task %d", i)]
			if id == "" {
				t.Fatalf("no delegate event for Task %d", i)
			}
			want := "<task id=\"" + id + "\" state=\"completed\">\n" +
				"<task_result>Output for Prompt " + fmt.Sprintf("%d", i) + "</task_result>\n" +
				"</task>"
			if tools[i].Content != want {
				t.Errorf("tool result %d mismatch:\ngot:\n%s\nwant:\n%s", i, tools[i].Content, want)
			}
			continue
		}
		want := ForegroundLimitError()
		if tools[i].Content != want {
			t.Errorf("rejected tool result %d mismatch:\ngot:\n%s\nwant:\n%s", i, tools[i].Content, want)
		}
	}

	// The parent still continued and closed with success.
	if last := events[len(events)-1]; last.Type != EventTurnCompleted {
		t.Errorf("last event = %q, want turn.completed", last.Type)
	}
	if eventsOfType(events, EventAgentTextDone) == nil {
		t.Error("agent.text.done not emitted")
	}
}

// TestForegroundConcurrencyCap scripts 3 turns each emitting 16 foreground
// delegates whose child provider calls block on a shared channel: at most
// maxForegroundConcurrency child provider calls are EVER concurrently in
// flight (counted with an atomic in the child handler), and after release all
// 48 children complete and the turn finalizes.
func TestForegroundConcurrencyCap(t *testing.T) {
	t.Parallel()

	team := testTeam(nil, member("researcher", nil))
	resolver := &fakeResolver{team: team, defaults: map[string]string{
		RoleOrchestrator: "orch-model",
		RoleSubagent:     "sub-model",
	}}
	release := make(chan struct{})
	var inflight atomic.Int32
	var peak atomic.Int32
	childHandler := func(ctx context.Context, call providerCall) (ProviderResponse, error) {
		cur := inflight.Add(1)
		for {
			p := peak.Load()
			if cur <= p || peak.CompareAndSwap(p, cur) {
				break
			}
		}
		defer inflight.Add(-1)
		select {
		case <-release:
			return ProviderResponse{
				Message:          AssistantMessage{Role: "assistant", Content: "done"},
				PromptTokens:     1,
				CompletionTokens: 1,
			}, nil
		case <-ctx.Done():
			return ProviderResponse{}, ctx.Err()
		}
	}
	parentHandlers := make([]providerHandler, 0, 4)
	for turn := 0; turn < 3; turn++ {
		calls := make([]ToolCall, 16)
		for i := range calls {
			calls[i] = delegateCall(
				fmt.Sprintf("turn_%d_call_%d", turn, i),
				fmt.Sprintf("Task %d-%d", turn, i),
				fmt.Sprintf("Prompt %d-%d", turn, i),
				"researcher", "", false,
			)
		}
		parentHandlers = append(parentHandlers, respondUsage("", 10, 20, calls...))
	}
	parentHandlers = append(parentHandlers, respondUsage("Fatto.", 10, 20))
	childHandlers := make([]providerHandler, 0, 48)
	for i := 0; i < 48; i++ {
		childHandlers = append(childHandlers, childHandler)
	}
	provider := newFakeProvider(parentHandlers, childHandlers)
	rt := newTestRuntime(resolver, provider)

	type runResult struct {
		completion Completion
		err        error
	}
	done := make(chan runResult, 1)
	go func() {
		c, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("Vai")), &EventBuffer{})
		done <- runResult{c, err}
	}()

	// Wait until the first turn's 16 children are ALL blocked in the
	// provider, then hold a short window asserting the concurrency bound
	// holds while they stay blocked.
	deadline := time.Now().Add(10 * time.Second)
	for inflight.Load() != maxForegroundConcurrency {
		if time.Now().After(deadline) {
			t.Fatalf("inflight = %d, want %d blocked children", inflight.Load(), maxForegroundConcurrency)
		}
		time.Sleep(2 * time.Millisecond)
	}
	end := time.Now().Add(200 * time.Millisecond)
	for time.Now().Before(end) {
		if cur := inflight.Load(); cur > maxForegroundConcurrency {
			t.Fatalf("inflight = %d, want <= %d", cur, maxForegroundConcurrency)
		}
		time.Sleep(2 * time.Millisecond)
	}

	close(release)
	select {
	case res := <-done:
		if res.err != nil {
			t.Fatalf("ExecuteTurn() error = %v", res.err)
		}
		if res.completion.Status != StatusSucceeded {
			t.Errorf("completion.Status = %q, want succeeded", res.completion.Status)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Run() did not return after release")
	}

	// Every child of every turn completed, and the peak concurrency never
	// exceeded the bound.
	if got := len(provider.ChildCalls()); got != 48 {
		t.Fatalf("child call count = %d, want 48", got)
	}
	if got := peak.Load(); got > maxForegroundConcurrency {
		t.Errorf("peak concurrent child provider calls = %d, want <= %d", got, maxForegroundConcurrency)
	}
	if got := rt.ChildCount(); got != 0 {
		t.Errorf("ChildCount() = %d after ExecuteTurn, want 0", got)
	}
}
