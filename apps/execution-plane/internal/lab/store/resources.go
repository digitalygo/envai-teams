package store

import (
	"context"
)

// RecordResourceSample persists a point-in-time resource measurement.
func (s *Store) RecordResourceSample(ctx context.Context, sessionID, taskID string, rs ResourceSample) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO resource_samples(session_id, task_id, at, goroutines, heap_alloc, total_alloc, rss, rss_hwm, cpu_user, cpu_system)
		 VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		sessionID, taskID, rs.At.UnixNano(), rs.Goroutines, rs.HeapAlloc, rs.TotalAlloc, rs.RSS, rs.RSSHighWater, rs.CPUUser, rs.CPUSystem)
	return err
}

// ResourceSamples returns a session's resource samples in insertion order.
func (s *Store) ResourceSamples(ctx context.Context, sessionID string) ([]ResourceSample, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.db.QueryContext(ctx,
		`SELECT at, session_id, task_id, goroutines, heap_alloc, total_alloc, rss, rss_hwm, cpu_user, cpu_system
		 FROM resource_samples WHERE session_id = ? ORDER BY id`, sessionID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []ResourceSample
	for rows.Next() {
		var rs ResourceSample
		var at int64
		if err := rows.Scan(&at, &rs.SessionID, &rs.TaskID, &rs.Goroutines, &rs.HeapAlloc, &rs.TotalAlloc, &rs.RSS, &rs.RSSHighWater, &rs.CPUUser, &rs.CPUSystem); err != nil {
			return nil, err
		}
		rs.At = fromNano(at)
		out = append(out, rs)
	}
	return out, rows.Err()
}
