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
	ErrChatNotFound    = errors.New("chat not found")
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

// ChatTarget is the chat resolution result: the workspace and team bound to
// one chat, both verified to belong to the requesting subject.
type ChatTarget struct {
	ChatID      string
	WorkspaceID string
	TeamID      string
}

// ResolveChatTarget verifies the chat exists and belongs to subject, and
// returns the workspace and team it is bound to. The join against workspaces
// fails closed: a missing chat, a chat owned by another user, or a chat whose
// workspace is not owned by the subject all answer ErrChatNotFound, so the
// handler can return 404 without leaking existence.
func (d *DB) ResolveChatTarget(ctx context.Context, chatID, subject string) (ChatTarget, error) {
	var t ChatTarget
	t.ChatID = chatID
	err := d.pool.QueryRow(ctx,
		`SELECT c.workspace_id, c.team_id FROM chats c JOIN workspaces w ON w.id = c.workspace_id AND w.user_id = c.user_id WHERE c.id = $1 AND c.user_id = $2 AND w.user_id = $2`,
		chatID, subject,
	).Scan(&t.WorkspaceID, &t.TeamID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ChatTarget{}, fmt.Errorf("%w: chat %s", ErrChatNotFound, chatID)
	}
	if err != nil {
		return ChatTarget{}, fmt.Errorf("%w: %v", ErrDatabase, err)
	}
	return t, nil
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
