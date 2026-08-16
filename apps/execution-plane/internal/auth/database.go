package auth

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Authorization errors, stable across the middleware boundary.
var (
	ErrKeyNotFound     = errors.New("api key not found")
	ErrKeyRevoked      = errors.New("api key revoked")
	ErrKeyUserMismatch = errors.New("api key owner mismatch")
	ErrWorkspaceDenied = errors.New("workspace denied")
	ErrChatDenied      = errors.New("chat denied")
	ErrDatabase        = errors.New("database error")
)

// QueryRower is the pgx surface used by DB. It is satisfied by *pgxpool.Pool
// and by pgxmock in tests.
type QueryRower interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// DB authorizes api keys, workspaces and chats against Postgres.
type DB struct {
	pool QueryRower
}

// NewDB creates a lazy pgx pool for the given DSN. No connection is opened
// until the first query, so an unreachable database does not prevent startup.
func NewDB(ctx context.Context, dsn string) (*DB, error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, fmt.Errorf("database pool: %w", err)
	}
	return &DB{pool: pool}, nil
}

// NewDBWithPool returns a DB driving the given pool. Callers that already
// own a pgx pool connected through pgbouncer (for example the orchestrator
// integration suite) reuse it instead of creating a pool from a DSN via
// NewDB. The pool is used as given and is never closed by the DB.
func NewDBWithPool(pool *pgxpool.Pool) *DB {
	return &DB{pool: pool}
}

// AuthorizeKey verifies the api key row exists, is not revoked and belongs to
// subject. Typed errors distinguish not found, revoked and owner mismatch.
func (d *DB) AuthorizeKey(ctx context.Context, jti, subject string) error {
	var userID string
	var revoked bool
	err := d.pool.QueryRow(ctx,
		`SELECT user_id, revoked_at IS NOT NULL FROM api_keys WHERE id = $1`, jti,
	).Scan(&userID, &revoked)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrKeyNotFound
	}
	if err != nil {
		return fmt.Errorf("%w: %v", ErrDatabase, err)
	}
	if revoked {
		return ErrKeyRevoked
	}
	if userID != subject {
		return ErrKeyUserMismatch
	}
	return nil
}

// AuthorizeWorkspace verifies the workspace exists and belongs to subject.
func (d *DB) AuthorizeWorkspace(ctx context.Context, workspaceID, subject string) error {
	var one int
	err := d.pool.QueryRow(ctx,
		`SELECT 1 FROM workspaces WHERE id = $1 AND user_id = $2`, workspaceID, subject,
	).Scan(&one)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrWorkspaceDenied
	}
	if err != nil {
		return fmt.Errorf("%w: %v", ErrDatabase, err)
	}
	return nil
}

// AuthorizeChat verifies the chat exists and belongs to the given workspace.
func (d *DB) AuthorizeChat(ctx context.Context, chatID, workspaceID string) error {
	var one int
	err := d.pool.QueryRow(ctx,
		`SELECT 1 FROM chats WHERE id = $1 AND workspace_id = $2`, chatID, workspaceID,
	).Scan(&one)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrChatDenied
	}
	if err != nil {
		return fmt.Errorf("%w: %v", ErrDatabase, err)
	}
	return nil
}

// revoked reports whether the api key row for jti is revoked. A missing row
// counts as revoked (fail closed).
func (d *DB) revoked(ctx context.Context, jti string) (bool, error) {
	var revoked bool
	err := d.pool.QueryRow(ctx,
		`SELECT revoked_at IS NOT NULL FROM api_keys WHERE id = $1`, jti,
	).Scan(&revoked)
	if errors.Is(err, pgx.ErrNoRows) {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("%w: %v", ErrDatabase, err)
	}
	return revoked, nil
}
