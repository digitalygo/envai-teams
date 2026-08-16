// Package task defines the thread-safe state machine for lab tasks and the
// context-update records attached to a running task.
package task

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

// State is the lifecycle state of a lab task.
type State string

// The task state machine states.
const (
	StateQueued    State = "queued"
	StateRunning   State = "running"
	StateCompleted State = "completed"
	StateFailed    State = "failed"
	StateCancelled State = "cancelled"
)

// ErrInvalidTransition is returned when a transition between states is not
// allowed by the task state machine.
var ErrInvalidTransition = errors.New("task: invalid state transition")

// ContextUpdate records an additional context update delivered to a running task,
// keyed by task_id. It is persisted by the store for audit/replay of a task.
type ContextUpdate struct {
	ID        string
	TaskID    string
	Content   string
	CreatedAt time.Time
}

// Task is a lab task. Its states transitions and timestamps are guarded by mu so
// the same task can be observed and transitioned from concurrent goroutines.
type Task struct {
	mu sync.Mutex

	ID             string
	SessionID      string
	ParentTaskID   string
	SubagentType   string
	State          State
	Background     bool
	Description    string
	RequestedModel string
	Model          string
	// PID is the OS process ID in which the task runs. Parent and children are
	// goroutines of the single lab process, so all tasks must report the same PID
	// — proving no OS subprocess is ever forked.
	PID int

	CreatedAt  time.Time
	StartedAt  *time.Time
	FinishedAt *time.Time

	Result string
	Error  string

	// ContextUpdates collects updates delivered while the task is active.
	ContextUpdates []ContextUpdate
}

var allowedTransitions = map[State][]State{
	StateQueued:  {StateRunning, StateCompleted, StateFailed, StateCancelled},
	StateRunning: {StateCompleted, StateFailed, StateCancelled},
}

// Terminal reports whether the task is in a terminal state.
func (t *Task) Terminal() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.State.Terminal()
}

// Transition moves the task to the given state if allowed. Transitioning a
// terminal task into its own terminal state is an idempotent no-op so that
// concurrent completion races converge deterministically on the terminal state.
func (t *Task) Transition(to State) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.State == to && t.State.Terminal() {
		return nil
	}
	if !validTransition(t.State, to) {
		return ErrInvalidTransition
	}

	now := time.Now()
	t.State = to
	if to == StateRunning && t.StartedAt == nil {
		t.StartedAt = &now
	}
	if to.Terminal() {
		t.FinishedAt = &now
	}
	return nil
}

// PrepareContextUpdate constructs a context update for the task WITHOUT mutating
// the task's in-memory history. The caller persists the returned record first and
// only commits it with CommitContextUpdate after a durable save, so no in-memory
// history entry is ever created for an update whose save failed.
func (t *Task) PrepareContextUpdate(content string) ContextUpdate {
	t.mu.Lock()
	defer t.mu.Unlock()
	return ContextUpdate{
		ID:        fmt.Sprintf("cu_%d_%d", time.Now().UnixNano(), len(t.ContextUpdates)),
		TaskID:    t.ID,
		Content:   content,
		CreatedAt: time.Now(),
	}
}

// CommitContextUpdate appends a prepared context update to the task's
// in-memory history. It is only called after the update persists durably.
func (t *Task) CommitContextUpdate(cu ContextUpdate) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.ContextUpdates = append(t.ContextUpdates, cu)
}

// AppendContextUpdate constructs a context update and commits it to the task's
// in-memory history in one step. It is the convenience API equivalent of
// PrepareContextUpdate followed by CommitContextUpdate. Persistence-aware callers
// (the lab runtime) use Prepare/Commit so a failed durable save leaves no
// in-memory history entry behind.
func (t *Task) AppendContextUpdate(content string) ContextUpdate {
	cu := t.PrepareContextUpdate(content)
	t.CommitContextUpdate(cu)
	return cu
}

func validTransition(from, to State) bool {
	if to.Terminal() && from == to {
		return true
	}
	for _, s := range allowedTransitions[from] {
		if s == to {
			return true
		}
	}
	return false
}

// Terminal reports whether the state is a terminal one.
func (s State) Terminal() bool {
	switch s {
	case StateCompleted, StateFailed, StateCancelled:
		return true
	}
	return false
}
