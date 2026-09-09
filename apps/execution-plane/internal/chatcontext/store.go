// Package chatcontext persists and loads the orchestrator conversation
// context of one chat (DRC-envai-aaas-chat-execution-model.md, "Conversation
// context"): one chat_contexts row per chat holding the compacted context
// plus the messages emitted after the compact point, JSON-encoded. The row
// is the hydration source when the gateway reloads a chat after an idle
// eviction, a container change or a RAM clear.
//
// Store is the pgx implementation used by the gateway through pgbouncer with
// the limited Go role. It never migrates: the table is owned by the control
// plane, and the gateway only SELECTs and upserts its own rows.
//
// Monorepo: github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/chatcontext
package chatcontext

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// DBTX is the pgx surface used by Store. It is satisfied by *pgxpool.Pool
// and by pgxmock in tests.
type DBTX interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// Row is one loaded chat_contexts row. Found is false when the chat has no
// persisted context (a fresh chat).
type Row struct {
	Found        bool
	Context      []byte
	CompactAtSeq *int64
}

// Store loads and upserts chat_contexts rows.
type Store struct {
	db DBTX
}

// NewStore returns a Store using db; pass a pool connected through pgbouncer
// with the limited Go role.
func NewStore(db DBTX) *Store {
	return &Store{db: db}
}

const (
	loadContext   = `SELECT context, compact_at_seq FROM chat_contexts WHERE chat_id = $1`
	upsertContext = `INSERT INTO chat_contexts (chat_id, workspace_id, context, compact_at_seq, updated_at)
VALUES ($1, $2, $3, $4, now())
ON CONFLICT (chat_id) DO UPDATE SET
	context = EXCLUDED.context,
	compact_at_seq = EXCLUDED.compact_at_seq,
	updated_at = now()`
)

// Load returns the persisted context row of chatID. A missing row is not an
// error: Row.Found is false and the caller treats the chat as fresh.
func (s *Store) Load(ctx context.Context, chatID string) (Row, error) {
	var raw []byte
	var compactAtSeq sql.NullInt64
	err := s.db.QueryRow(ctx, loadContext, chatID).Scan(&raw, &compactAtSeq)
	if errors.Is(err, pgx.ErrNoRows) {
		return Row{}, nil
	}
	if err != nil {
		return Row{}, fmt.Errorf("chatcontext: load %s: %w", chatID, err)
	}
	var seq *int64
	if compactAtSeq.Valid {
		v := compactAtSeq.Int64
		seq = &v
	}
	return Row{Found: true, Context: raw, CompactAtSeq: seq}, nil
}

// Upsert replaces the persisted context of chatID with the encoded context
// and the compaction marker; compactAtSeq is nil when the context was never
// compacted (or was replaced by a restore).
func (s *Store) Upsert(ctx context.Context, chatID, workspaceID string, context []byte, compactAtSeq *int64) error {
	_, err := s.db.Exec(ctx, upsertContext, chatID, workspaceID, context, compactAtSeq)
	if err != nil {
		return fmt.Errorf("chatcontext: upsert %s: %w", chatID, err)
	}
	return nil
}
