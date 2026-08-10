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
	// PID is the OS process ID in which the task ran. Parent and children are
	// goroutines of the single lab process, so all tasks must report the same PID
	// — proving no OS subprocess is ever forked.
	PID int

	CreatedAt  time.Time
	StartedAt  *time.Time
	FinishedAt *time.Time

	Result string
	Error  string

	// ContextUpdates collects updates delivered while the task was active.
	ContextUpdates []ContextUpdate
}

var allowedTransitions = map[State][]State{
	StateQueued:  {StateRunning, StateCompleted, StateFailed, StateCancelled},
	StateRunning: {StateCompleted, StateFailed, StateCancelled},
}

// Terminal reports whether the task has reached a terminal state.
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

// AppendContextUpdate appends a context update to the task and returns it with
// a generated ID and timestamp.
func (t *Task) AppendContextUpdate(content string) ContextUpdate {
	t.mu.Lock()
	defer t.mu.Unlock()
	cu := ContextUpdate{
		ID:        fmt.Sprintf("cu_%d_%d", time.Now().UnixNano(), len(t.ContextUpdates)),
		TaskID:    t.ID,
		Content:   content,
		CreatedAt: time.Now(),
	}
	t.ContextUpdates = append(t.ContextUpdates, cu)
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
