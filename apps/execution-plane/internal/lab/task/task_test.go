package task

import (
	"errors"
	"sync"
	"testing"
	"time"
)

// task_test pins the task state machine contract and verifies the implemented
// state transitions.

func TestValidTransitions(t *testing.T) {
	cases := []struct {
		name string
		seq  []State
	}{
		{"foreground success", []State{StateQueued, StateRunning, StateCompleted}},
		{"background success", []State{StateQueued, StateRunning, StateCompleted}},
		{"direct complete", []State{StateQueued, StateCompleted}},
		{"early failed", []State{StateQueued, StateFailed}},
		{"early cancelled", []State{StateQueued, StateCancelled}},
		{"failed in run", []State{StateQueued, StateRunning, StateFailed}},
		{"cancelled in run", []State{StateQueued, StateRunning, StateCancelled}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tk := &Task{State: StateQueued}
			for _, to := range c.seq[1:] {
				if err := tk.Transition(to); err != nil {
					t.Fatalf("Transition(%s) error: %v", to, err)
				}
			}
			if got := tk.State; got != c.seq[len(c.seq)-1] {
				t.Fatalf("State = %s, want %s", got, c.seq[len(c.seq)-1])
			}
		})
	}
}

func TestInvalidTransitions(t *testing.T) {
	cases := []struct {
		from State
		to   State
	}{
		{StateCompleted, StateRunning},
		{StateCompleted, StateQueued},
		{StateFailed, StateCompleted},
		{StateFailed, StateRunning},
		{StateCancelled, StateRunning},
		{StateCancelled, StateCompleted},
		{StateRunning, StateQueued},
	}
	for _, c := range cases {
		tk := &Task{State: c.from}
		if err := tk.Transition(c.to); !errors.Is(err, ErrInvalidTransition) {
			t.Errorf("Transition(from=%s, to=%s) = %v, want ErrInvalidTransition", c.from, c.to, err)
		}
	}
}

func TestIdempotentTerminalTransition(t *testing.T) {
	// Transitioning a terminal task into its own terminal state is a no-op (allowed).
	for _, s := range []State{StateCompleted, StateFailed, StateCancelled} {
		tk := &Task{State: s}
		if err := tk.Transition(s); err != nil {
			t.Errorf("Transition(%s->%s) = %v, want nil (idempotent)", s, s, err)
		}
	}
}

func TestTerminal(t *testing.T) {
	cases := map[State]bool{
		StateQueued:    false,
		StateRunning:   false,
		StateCompleted: true,
		StateFailed:    true,
		StateCancelled: true,
	}
	for s, want := range cases {
		if got := (&Task{State: s}).Terminal(); got != want {
			t.Errorf("State %s Terminal() = %v, want %v", s, got, want)
		}
	}
}

func TestAppendContextUpdate(t *testing.T) {
	tk := &Task{ID: "task_1"}
	tk.AppendContextUpdate("first")
	tk.AppendContextUpdate("second")
	if len(tk.ContextUpdates) != 2 {
		t.Fatalf("ContextUpdates len = %d, want 2", len(tk.ContextUpdates))
	}
	if tk.ContextUpdates[0].Content != "first" || tk.ContextUpdates[1].Content != "second" {
		t.Fatalf("ContextUpdates = %+v", tk.ContextUpdates)
	}
	if tk.ContextUpdates[0].TaskID != "task_1" {
		t.Errorf("ContextUpdates[0].TaskID = %q", tk.ContextUpdates[0].TaskID)
	}
}

// TestConcurrentTransitionSingleWinner verifies only one concurrent transition wins:
// the task must never end up with a non-terminal state after concurrent completion.
func TestConcurrentTransitionSingleWinner(t *testing.T) {
	tk := &Task{State: StateRunning}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = tk.Transition(StateCompleted)
		}()
	}
	wg.Wait()
	if tk.State != StateCompleted {
		t.Fatalf("State = %s, want %s", tk.State, StateCompleted)
	}
	// After completed, a new transition to running must fail.
	if err := tk.Transition(StateRunning); !errors.Is(err, ErrInvalidTransition) {
		t.Errorf("Transition after terminal = %v, want ErrInvalidTransition", err)
	}
}

func TestTaskTimestampsSet(t *testing.T) {
	tk := &Task{ID: "task_ts", State: StateQueued, CreatedAt: time.Now()}
	if err := tk.Transition(StateRunning); err != nil {
		t.Fatal(err)
	}
	if tk.StartedAt == nil {
		t.Error("StartedAt not set on running")
	}
	if err := tk.Transition(StateCompleted); err != nil {
		t.Fatal(err)
	}
	if tk.FinishedAt == nil {
		t.Error("FinishedAt not set on completed")
	}
}
