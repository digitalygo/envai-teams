package orchestrator

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type failingSink struct{ err error }

func (s failingSink) Emit(context.Context, Event) error { return s.err }

func TestEmitWithoutLifecycleUsesSink(t *testing.T) {
	t.Parallel()

	buf := &EventBuffer{}
	st := &turnState{sink: buf, ctx: context.Background()}
	if err := st.emit(EventPing, nil, map[string]any{}); err != nil {
		t.Fatalf("emit() error = %v", err)
	}
	if got := len(buf.Events()); got != 1 {
		t.Fatalf("buffered events = %d, want 1", got)
	}
}

func TestExecuteParentToolsRejectsWhenTurnInactive(t *testing.T) {
	t.Parallel()

	rt := newTestRuntime(&fakeResolver{team: testTeam(nil)}, newFakeProvider(nil, nil))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	st := &turnState{rt: rt, ctx: ctx, req: testRequest("cht_1"), team: testTeam(nil), sink: &EventBuffer{}}
	parent := &Completion{ID: NewCompletionID(), InstanceID: NewInstanceID()}
	st.lifecycle = newTurnLifecycle(ctx, st.sink, parent)

	results, err := rt.executeParentTools(st, []ToolCall{delegateCall("call_1", "title", "prompt", "researcher", "", false)})
	if err != nil {
		t.Fatalf("executeParentTools() error = %v", err)
	}
	if len(results) != 1 || !results[0].isError || !strings.Contains(results[0].content, "task_rejected") {
		t.Fatalf("results = %+v, want one task_rejected error", results)
	}
	if got := len(rt.children); got != 0 {
		t.Errorf("registered children = %d, want 0", got)
	}
}

func TestInterruptTurnWithoutActiveTurn(t *testing.T) {
	t.Parallel()

	rt := newTestRuntime(&fakeResolver{team: testTeam(nil)}, newFakeProvider(nil, nil))
	if rt.InterruptTurn("cht_missing", NewCompletionID()) {
		t.Error("InterruptTurn() = true for a chat with no active turn")
	}
}

func TestFinishReturnsFrozenResultAfterLifecycleClosed(t *testing.T) {
	t.Parallel()

	rt := newTestRuntime(&fakeResolver{team: testTeam(nil)}, newFakeProvider(nil, nil))
	buf := &EventBuffer{}
	st := &turnState{rt: rt, ctx: context.Background(), req: testRequest("cht_1", testUser("x")), sink: buf}
	parent := &Completion{ID: NewCompletionID(), InstanceID: NewInstanceID(), StartedAt: time.Now()}
	st.lifecycle = newTurnLifecycle(st.ctx, buf, parent)
	parent.StartedAt = time.Now()
	st.lifecycle.finalize(completedOutcome(), "")
	frozen := st.lifecycle.resultSnapshot()

	out, err := rt.finish(st, context.Canceled)
	if err != nil {
		t.Fatalf("finish() after close error = %v, want nil for a cancelled late error", err)
	}
	if out.Status != frozen.Status || out.ID != frozen.ID {
		t.Errorf("finish() = %+v, want the frozen %+v", out, frozen)
	}
	if got := len(eventsOfType(buf.Events(), EventTurnCompleted)); got != 1 {
		t.Errorf("turn.completed count = %d, want exactly 1", got)
	}
	if _, err := rt.finish(st, errors.New("late provider error")); err == nil {
		t.Error("finish() with a late provider error = nil, want the error surfaced")
	}
}

func TestTurnStartedEmitFailureFailsTheTurn(t *testing.T) {
	t.Parallel()

	rt := newTestRuntime(&fakeResolver{team: testTeam(nil)}, newFakeProvider(nil, nil))
	_, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("x")), failingSink{err: errors.New("sink down")})
	if err == nil {
		t.Fatal("ExecuteTurn() error = nil, want the sink failure")
	}
	if !strings.Contains(err.Error(), "sink down") {
		t.Errorf("ExecuteTurn() error = %v, want the sink error", err)
	}
}

type emptyProvider struct{}

func (emptyProvider) Chat(context.Context, string, []Message, []Tool) (ProviderResponse, error) {
	return ProviderResponse{Message: AssistantMessage{Role: "assistant"}}, nil
}

func TestTurnFailsAfterMaxParentIterations(t *testing.T) {
	t.Parallel()

	rt := newTestRuntime(&fakeResolver{team: testTeam(nil)}, emptyProvider{})
	buf := &EventBuffer{}

	completion, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("x")), buf)
	if !errors.Is(err, errMaxIterations) {
		t.Fatalf("ExecuteTurn() error = %v, want errMaxIterations", err)
	}
	if completion.Status != StatusFailed {
		t.Errorf("completion.Status = %q, want failed", completion.Status)
	}
	events := buf.Events()
	last := events[len(events)-1]
	if last.Type != EventTurnFailed || last.Payload["code"] != "max_iterations" {
		t.Fatalf("terminal = %+v, want turn.failed max_iterations", last.Payload)
	}
}

func TestBackgroundRejectionOnCancelledTurnClosesAgent(t *testing.T) {
	t.Parallel()

	team := testTeam(nil, member("researcher", nil))
	rt := newTestRuntime(&fakeResolver{team: team}, newFakeProvider(nil, nil))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	buf := &EventBuffer{}
	parent := &Completion{ID: NewCompletionID(), InstanceID: NewInstanceID(), StartedAt: time.Now()}
	st := &turnState{
		rt:               rt,
		ctx:              ctx,
		req:              testRequest("cht_1"),
		team:             team,
		sink:             buf,
		model:            "model_test",
		parent:           parent,
		turnID:           parent.ID,
		parentInstanceID: parent.InstanceID,
	}
	st.lifecycle = newTurnLifecycle(ctx, buf, parent)
	st.bg = newBGScheduler(st, maxRunningBackground, maxQueuedBackground)

	result := rt.startBackgroundDelegate(st, delegateArgs{Description: "d", Prompt: "p", SubagentType: "researcher", Background: true})
	if !result.isError || !strings.Contains(result.content, "task_rejected") {
		t.Fatalf("result = %+v, want task_rejected", result)
	}
	dones := eventsOfType(buf.Events(), EventAgentDone)
	if len(dones) != 1 {
		t.Fatalf("agent.done count = %d, want exactly 1", len(dones))
	}
	if dones[0].Payload["status"] != "cancelled" || dones[0].Payload["summary"] != "task cancelled" {
		t.Errorf("agent.done payload = %+v, want cancelled task cancelled", dones[0].Payload)
	}
}
