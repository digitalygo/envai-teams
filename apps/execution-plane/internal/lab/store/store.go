// Package store implements the lab's local SQLite persistence layer. It is a
// pure-Go (no CGO) regional store on modernc.org/sqlite, strictly separated from
// the production Postgres path. It persists sessions, messages, events, tasks,
// task context updates, virtual files, provider calls and resource samples.
//
// Agents never touch the host filesystem: virtual files live exclusively in the
// virtual_files table, scoped to a session, with canonical paths and atomic
// mutations. Deleting a session removes its virtual files but retains task audit
// and event history for diagnostics; SessionExists then reports false.
package store

import (
	"database/sql"
	"fmt"
	"sync"

	_ "modernc.org/sqlite"
)

// Store is a thread-safe SQLite-backed store. A single OS connection is used so
// :memory: semantics are stable and mutations are naturally serialized.
type Store struct {
	mu *sync.Mutex
	db *sql.DB
}

// Open opens (or creates) the SQLite database at path and initializes the lab
// schema. Pass ":memory:" for an ephemeral in-memory database. Busy-timeout,
// foreign-key enforcement and — for on-disk databases only — WAL mode are
// configured; :memory: databases stay in their default journal mode.
func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("store: open %q: %w", path, err)
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`PRAGMA busy_timeout=5000`); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("store: pragma busy_timeout: %w", err)
	}
	if _, err := db.Exec(`PRAGMA foreign_keys=ON`); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("store: pragma foreign_keys: %w", err)
	}
	// WAL is only appropriate for on-disk databases; :memory: must stay in-memory.
	if path != ":memory:" {
		if _, err := db.Exec(`PRAGMA journal_mode=WAL`); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("store: pragma journal_mode: %w", err)
		}
	}
	if _, err := db.Exec(schema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("store: init schema: %w", err)
	}
	return &Store{mu: &sync.Mutex{}, db: db}, nil
}

// Close closes the underlying database.
func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}
