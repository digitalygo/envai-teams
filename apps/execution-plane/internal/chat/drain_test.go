package chat

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
)

func TestManagerDrainRejectsNewTurns(t *testing.T) {
	t.Parallel()

	mgr, _ := newTestManager(t, newOKProvider(), DefaultConfig())
	c := getTestChat(t, mgr)
	mgr.BeginDrain()
	if err := c.StartTurn(context.Background(), "Ciao"); !errors.Is(err, ErrDraining) {
		t.Fatalf("StartTurn() error = %v, want ErrDraining", err)
	}
	if c.TurnInProgress() {
		t.Error("draining manager still accepted a turn")
	}
	if evs := c.Replay(0); len(evs) != 0 {
		t.Errorf("buffered events = %d, want 0", len(evs))
	}
	c.mu.Lock()
	historyLen := len(c.history)
	c.mu.Unlock()
	if historyLen != 0 {
		t.Errorf("history length = %d, want 0", historyLen)
	}
}

func TestCloseStreamsClosesSubscribers(t *testing.T) {
	t.Parallel()

	mgr, _ := newTestManager(t, newOKProvider(), DefaultConfig())
	c := getTestChat(t, mgr)
	ch, cancel := c.Subscribe()
	defer cancel()
	mgr.CloseStreams()
	select {
	case _, ok := <-ch:
		if ok {
			t.Error("subscriber channel delivered a value after CloseStreams")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("subscriber channel not closed by CloseStreams")
	}
}

func TestInterruptFallbackAndClosedTurnOwnership(t *testing.T) {
	t.Parallel()

	mgr, _ := newTestManager(t, newOKProvider(), DefaultConfig())
	c := getTestChat(t, mgr)

	turnID := orchestrator.NewCompletionID()
	c.mu.Lock()
	c.turnInProgress = true
	c.terminalDone = false
	c.currentTurnID = turnID
	c.turnStart = time.Now()
	c.mu.Unlock()

	c.interruptActiveTurn()
	events := c.Replay(0)
	if len(events) != 2 {
		t.Fatalf("events = %d, want turn.started + terminal", len(events))
	}
	if events[0].Type != orchestrator.EventTurnStarted {
		t.Fatalf("first event = %q, want turn.started", events[0].Type)
	}
	if events[1].Type != orchestrator.EventTurnFailed || events[1].Payload["code"] != "interrupted" {
		t.Fatalf("terminal = %+v, want turn.failed interrupted", events[1].Payload)
	}
	if c.TurnInProgress() {
		t.Error("turn still in progress after interrupt fallback")
	}

	if err := c.appendEventForTurn(orchestrator.NewEvent(orchestrator.EventTurnStarted, nil, map[string]any{"turn_id": turnID, "input": "late"}), turnID); err != nil {
		t.Fatalf("late appendEventForTurn() error = %v", err)
	}
	if err := c.appendEventForTurn(orchestrator.NewEvent(orchestrator.EventAgentStarted, &orchestrator.AgentRef{InstanceID: "inst_late", Name: "late", Role: "leaf"}, map[string]any{"name": "late", "role": "leaf"}), turnID); err != nil {
		t.Fatalf("late appendEventForTurn() error = %v", err)
	}
	if err := c.appendEventForTurn(orchestrator.NewEvent(orchestrator.EventTurnCompleted, nil, map[string]any{"turn_id": turnID}), turnID); err != nil {
		t.Fatalf("late appendEventForTurn() error = %v", err)
	}
	if got := len(c.Replay(0)); got != 2 {
		t.Errorf("events after late runtime resume = %d, want 2 (no late agents)", got)
	}

	next := orchestrator.NewCompletionID()
	c.mu.Lock()
	c.turnInProgress = true
	c.terminalDone = false
	c.turnStarted = false
	c.currentTurnID = next
	c.turnStart = time.Now().Add(-time.Second)
	c.mu.Unlock()

	c.closeTurnWithoutRuntimeTerminal(next, "internal_error", "boom")
	events = c.Replay(0)
	last := events[len(events)-1]
	if last.Type != orchestrator.EventTurnFailed || last.Payload["code"] != "internal_error" {
		t.Fatalf("fallback terminal = %+v, want turn.failed internal_error", last.Payload)
	}
	before := len(c.Replay(0))
	c.closeTurnWithoutRuntimeTerminal(next, "internal_error", "boom")
	c.interruptActiveTurn()
	if got := len(c.Replay(0)); got != before {
		t.Errorf("closed-turn fallbacks emitted %d extra events", got-before)
	}

	if err := c.appendEventForTurn(orchestrator.NewEvent(orchestrator.EventAgentTextDelta, nil, map[string]any{"delta": "x"}), orchestrator.NewCompletionID()); err != nil {
		t.Fatalf("stale appendEventForTurn() error = %v", err)
	}
	if got := len(c.Replay(0)); got != before {
		t.Errorf("stale appendEventForTurn buffered an event")
	}
	c.applyCompacted(orchestrator.NewEvent(orchestrator.EventAgentContextCompacted, nil, map[string]any{"new_context": "c"}), orchestrator.NewCompletionID())
	if got := len(c.Replay(0)); got != before {
		t.Errorf("stale applyCompacted buffered an event")
	}
	c.mu.Lock()
	historyLen := len(c.history)
	c.mu.Unlock()
	if historyLen != 0 {
		t.Errorf("stale compacted mutated history: len = %d", historyLen)
	}
}
