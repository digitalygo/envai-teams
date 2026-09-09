package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/task"
)

// CreateTask persists a new task.
func (s *Store) CreateTask(ctx context.Context, tk *task.Task) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	bg := 0
	if tk.Background {
		bg = 1
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO tasks(id, session_id, parent_task_id, subagent_type, state, background, description,
		                 requested_model, model, pid, created_at, started_at, finished_at, result, error)
		 VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		tk.ID, tk.SessionID, tk.ParentTaskID, tk.SubagentType, string(tk.State), bg, tk.Description,
		tk.RequestedModel, tk.Model, tk.PID, nowNano(), nanoPtr(tk.StartedAt), nanoPtr(tk.FinishedAt),
		tk.Result, tk.Error)
	return err
}

// UpdateTaskState validates and applies a state transition, persisting the new
// state and timestamps. It is a true compare-and-set on `from`: the UPDATE only
// matches rows whose current state equals `from`, and a different current state
// returns ErrStateMismatch so a stale writer can never overwrite the current persisted state.
// It returns task.ErrInvalidTransition for illegal moves that still pass CAS.
func (s *Store) UpdateTaskState(ctx context.Context, taskID string, from, to task.State) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	var current string
	var created int64
	var started, finished *int64
	err := s.db.QueryRowContext(ctx,
		`SELECT state, created_at, started_at, finished_at FROM tasks WHERE id = ?`, taskID).
		Scan(&current, &created, &started, &finished)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	// Compare-and-set: the supplied `from` must equal the persisted current state.
	if task.State(current) != from {
		return ErrStateMismatch
	}
	mem := &task.Task{ID: taskID, State: from, CreatedAt: fromNano(created)}
	if started != nil {
		ts := fromNano(*started)
		mem.StartedAt = &ts
	}
	if finished != nil {
		ts := fromNano(*finished)
		mem.FinishedAt = &ts
	}
	if err := mem.Transition(to); err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx,
		`UPDATE tasks SET state = ?, started_at = ?, finished_at = ? WHERE id = ? AND state = ?`,
		string(mem.State), nanoPtr(mem.StartedAt), nanoPtr(mem.FinishedAt), taskID, string(from))
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrStateMismatch
	}
	return nil
}

// GetTask returns a task by ID.
func (s *Store) GetTask(ctx context.Context, taskID string) (*task.Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var t task.Task
	var state, subagentType string
	var bg int
	var created int64
	var started, finished sql.NullInt64
	err := s.db.QueryRowContext(ctx,
		`SELECT id, session_id, parent_task_id, subagent_type, state, background, description,
		        requested_model, model, pid, created_at, started_at, finished_at, result, error
		 FROM tasks WHERE id = ?`, taskID).
		Scan(&t.ID, &t.SessionID, &t.ParentTaskID, &subagentType, &state, &bg, &t.Description,
			&t.RequestedModel, &t.Model, &t.PID, &created, &started, &finished, &t.Result, &t.Error)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	t.SubagentType = subagentType
	t.State = task.State(state)
	t.Background = bg != 0
	t.CreatedAt = fromNano(created)
	if started.Valid {
		ts := fromNano(started.Int64)
		t.StartedAt = &ts
	}
	if finished.Valid {
		ts := fromNano(finished.Int64)
		t.FinishedAt = &ts
	}
	return &t, nil
}

// SaveContextUpdate persists a context update for a task.
func (s *Store) SaveContextUpdate(ctx context.Context, cu task.ContextUpdate) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	at := cu.CreatedAt
	if at.IsZero() {
		at = time.Now()
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO task_context_updates(update_id, task_id, content, created_at) VALUES(?, ?, ?, ?)`,
		cu.ID, cu.TaskID, cu.Content, at.UnixNano())
	return err
}

// ListContextUpdates returns a task's context updates in insertion order.
func (s *Store) ListContextUpdates(ctx context.Context, taskID string) ([]task.ContextUpdate, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.db.QueryContext(ctx,
		`SELECT update_id, task_id, content, created_at FROM task_context_updates
		 WHERE task_id = ? ORDER BY id`, taskID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []task.ContextUpdate
	for rows.Next() {
		var cu task.ContextUpdate
		var at int64
		if err := rows.Scan(&cu.ID, &cu.TaskID, &cu.Content, &at); err != nil {
			return nil, err
		}
		cu.CreatedAt = fromNano(at)
		out = append(out, cu)
	}
	return out, rows.Err()
}

// TasksBySession returns the task IDs persisted for a session in creation order.
// Parent and child tasks are goroutines of the single lab process; every task
// recorded for a session is a delegated child, so the returned list is the set
// of delegated task ids surfaced by the session view.
func (s *Store) TasksBySession(ctx context.Context, sessionID string) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.db.QueryContext(ctx,
		`SELECT id FROM tasks WHERE session_id = ? ORDER BY created_at, id`, sessionID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// UpdateTaskOutcome writes the task's result/error text regardless of the task's
// current state — the UPDATE has no state filter, so it deliberately does NOT
// enforce a terminal state. It is invoked by the caller (persistResult, used by
// toCompleted/toFailed) BEFORE the terminal compare-and-set transition, and the
// caller claims the task as terminal only after BOTH this outcome write AND the
// state CAS have durably succeeded, so a failed outcome write aborts the
// transition before any terminal state is reported. The stored result/error is
// what the task view sanitizes into its final-output preview.
func (s *Store) UpdateTaskOutcome(ctx context.Context, taskID, result, errText string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	res, err := s.db.ExecContext(ctx,
		`UPDATE tasks SET result = ?, error = ? WHERE id = ?`,
		result, errText, taskID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
