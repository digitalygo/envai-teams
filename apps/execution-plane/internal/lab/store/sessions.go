package store

import (
	"context"
	"database/sql"
	"errors"
)

// CreateSession inserts a new active session with default metadata.
func (s *Store) CreateSession(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO sessions(id, created_at) VALUES(?, ?)`,
		id, nowNano())
	return err
}

// CreateSessionWithMeta creates a session carrying workspace/chat identity.
func (s *Store) CreateSessionWithMeta(ctx context.Context, id, workspaceID, chatID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO sessions(id, workspace_id, chat_id, created_at) VALUES(?, ?, ?, ?)`,
		id, workspaceID, chatID, nowNano())
	return err
}

// SetSessionMetadata updates the workspace/chat identity of a session.
func (s *Store) SetSessionMetadata(ctx context.Context, id, workspaceID, chatID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	res, err := s.db.ExecContext(ctx,
		`UPDATE sessions SET workspace_id = ?, chat_id = ?, updated_at = ? WHERE id = ? AND deleted_at IS NULL`,
		workspaceID, chatID, nowNano(), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// UpdateSessionStatus records a session lifecycle status transition.
func (s *Store) UpdateSessionStatus(ctx context.Context, id, status string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	res, err := s.db.ExecContext(ctx,
		`UPDATE sessions SET status = ?, updated_at = ? WHERE id = ? AND deleted_at IS NULL`,
		status, nowNano(), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// SessionMeta returns the persisted metadata for an active session.
func (s *Store) SessionMeta(ctx context.Context, id string) (SessionMeta, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var m SessionMeta
	var created int64
	var updated sql.NullInt64
	err := s.db.QueryRowContext(ctx,
		`SELECT id, workspace_id, chat_id, status, created_at, updated_at
		 FROM sessions WHERE id = ? AND deleted_at IS NULL`, id).
		Scan(&m.ID, &m.WorkspaceID, &m.ChatID, &m.Status, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return SessionMeta{}, ErrNotFound
	}
	if err != nil {
		return SessionMeta{}, err
	}
	m.CreatedAt = fromNano(created)
	if updated.Valid {
		u := fromNano(updated.Int64)
		m.UpdatedAt = &u
	}
	return m, nil
}

// SessionExists reports whether the session exists and is not deleted.
func (s *Store) SessionExists(ctx context.Context, id string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var n int
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM sessions WHERE id = ? AND deleted_at IS NULL`, id).Scan(&n)
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// DeleteSession deletes the session's virtual files and marks the session
// deleted. Task audit and event history are retained for diagnostics.
func (s *Store) DeleteSession(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM virtual_files WHERE session_id = ?`, id); err != nil {
		_ = tx.Rollback()
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE sessions SET deleted_at = ? WHERE id = ?`, nowNano(), id); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

// ActiveSessions returns the IDs of non-deleted sessions.
func (s *Store) ActiveSessions(ctx context.Context) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.db.QueryContext(ctx,
		`SELECT id FROM sessions WHERE deleted_at IS NULL ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
