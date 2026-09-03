package store

import (
	"context"
	"time"
)

// AppendEvent appends an event to a session's timeline and returns its ID.
func (s *Store) AppendEvent(ctx context.Context, e Event) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	at := e.CreatedAt
	if at.IsZero() {
		at = time.Now()
	}
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO events(session_id, type, task_id, payload, created_at) VALUES(?, ?, ?, ?, ?)`,
		e.SessionID, e.Type, e.TaskID, e.Payload, at.UnixNano())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// Events returns a session's events with ID greater than after, in order.
func (s *Store) Events(ctx context.Context, sessionID string, after int64) ([]Event, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, session_id, type, task_id, payload, created_at FROM events
		 WHERE session_id = ? AND id > ? ORDER BY id`, sessionID, after)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []Event
	for rows.Next() {
		var e Event
		var at int64
		if err := rows.Scan(&e.ID, &e.SessionID, &e.Type, &e.TaskID, &e.Payload, &at); err != nil {
			return nil, err
		}
		e.CreatedAt = fromNano(at)
		out = append(out, e)
	}
	return out, rows.Err()
}
