package store

import (
	"context"
	"time"
)

// AppendMessage persists a session message.
func (s *Store) AppendMessage(ctx context.Context, sessionID string, m Message) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	at := m.CreatedAt
	if at.IsZero() {
		at = time.Now()
	}
	syn := 0
	if m.Synthetic {
		syn = 1
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO messages(session_id, role, content, synthetic, call_index, created_at)
		 VALUES(?, ?, ?, ?, ?, ?)`,
		sessionID, m.Role, m.Content, syn, m.CallIndex, at.UnixNano())
	return err
}

// ListMessages returns a session's messages in insertion order.
func (s *Store) ListMessages(ctx context.Context, sessionID string) ([]Message, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, session_id, role, content, synthetic, call_index, created_at
		 FROM messages WHERE session_id = ? ORDER BY id`, sessionID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []Message
	for rows.Next() {
		var m Message
		var syn int
		var at int64
		if err := rows.Scan(&m.ID, &m.SessionID, &m.Role, &m.Content, &syn, &m.CallIndex, &at); err != nil {
			return nil, err
		}
		m.Synthetic = syn != 0
		m.CreatedAt = fromNano(at)
		out = append(out, m)
	}
	return out, rows.Err()
}
