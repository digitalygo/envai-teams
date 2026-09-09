package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/vfs"
)

// liveFile ensures the session exists before a file operation. It is called with
// the store mutex held.
func (s *Store) liveFile(ctx context.Context, sessionID, path string) (string, error) {
	canon, err := vfs.Canonicalize(path)
	if err != nil {
		return "", err
	}
	var n int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM sessions WHERE id = ? AND deleted_at IS NULL`, sessionID).Scan(&n); err != nil {
		return "", err
	}
	if n == 0 {
		return "", fmt.Errorf("%w: session %q", ErrNotFound, sessionID)
	}
	return canon, nil
}

// CreateFile creates a new virtual file. It fails if the file already exists.
func (s *Store) CreateFile(ctx context.Context, sessionID, path string, content []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	canon, err := s.liveFile(ctx, sessionID, path)
	if err != nil {
		return err
	}
	now := nowNano()
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO virtual_files(session_id, path, content, content_hash, size, version, created_at, updated_at)
		 VALUES(?, ?, ?, ?, ?, 1, ?, ?)`,
		sessionID, canon, content, hashOf(content), len(content), now, now)
	if err != nil {
		if isConstraint(err) {
			return ErrFileExists
		}
		return err
	}
	return nil
}

// ReadFile returns the content of a virtual file.
func (s *Store) ReadFile(ctx context.Context, sessionID, path string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	canon, err := s.liveFile(ctx, sessionID, path)
	if err != nil {
		return nil, err
	}
	var content []byte
	err = s.db.QueryRowContext(ctx,
		`SELECT content FROM virtual_files WHERE session_id = ? AND path = ?`,
		sessionID, canon).Scan(&content)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrFileNotFound
	}
	if err != nil {
		return nil, err
	}
	return content, nil
}

// UpdateFile replaces the content of an existing virtual file.
func (s *Store) UpdateFile(ctx context.Context, sessionID, path string, content []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	canon, err := s.liveFile(ctx, sessionID, path)
	if err != nil {
		return err
	}
	now := nowNano()
	res, err := s.db.ExecContext(ctx,
		`UPDATE virtual_files
		 SET content = ?, content_hash = ?, size = ?, version = version + 1, updated_at = ?
		 WHERE session_id = ? AND path = ?`,
		content, hashOf(content), len(content), now, sessionID, canon)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrFileNotFound
	}
	return nil
}

// DeleteFile removes a virtual file. It fails if the file does not exist.
func (s *Store) DeleteFile(ctx context.Context, sessionID, path string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	canon, err := s.liveFile(ctx, sessionID, path)
	if err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx,
		`DELETE FROM virtual_files WHERE session_id = ? AND path = ?`, sessionID, canon)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrFileNotFound
	}
	return nil
}

// FileExists reports whether a virtual file exists for the session.
func (s *Store) FileExists(ctx context.Context, sessionID, path string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	canon, err := s.liveFile(ctx, sessionID, path)
	if err != nil {
		return false, err
	}
	var n int
	err = s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM virtual_files WHERE session_id = ? AND path = ?`,
		sessionID, canon).Scan(&n)
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// ListFiles returns the virtual files for a session sorted by path.
func (s *Store) ListFiles(ctx context.Context, sessionID string) ([]File, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.db.QueryContext(ctx,
		`SELECT path, size, content_hash, version, created_at, updated_at
		 FROM virtual_files WHERE session_id = ? ORDER BY path`, sessionID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var files []File
	for rows.Next() {
		var f File
		var created, updated int64
		if err := rows.Scan(&f.Path, &f.Size, &f.ContentHash, &f.Version, &created, &updated); err != nil {
			return nil, err
		}
		f.SessionID = sessionID
		f.CreatedAt = fromNano(created)
		f.UpdatedAt = fromNano(updated)
		files = append(files, f)
	}
	return files, rows.Err()
}
