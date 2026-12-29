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
package chatcontext

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

var errChatUnavailable = errors.New("chatcontext: chat unavailable")

// DBTX is the pgx surface used by Store. It is satisfied by *pgxpool.Pool
// and by pgxmock in tests.
type DBTX interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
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

const liveChatCTE = `WITH live_chat AS MATERIALIZED (
	SELECT c.id, c.project_id, c.workspace_id
	FROM chats c
	JOIN workspaces w ON w.id = c.workspace_id AND w.project_id = c.project_id
	JOIN projects p ON p.id = c.project_id
	JOIN companies co ON co.id = p.company_id
	WHERE c.project_id = $1
	  AND c.workspace_id = $2
	  AND c.id = $3
	  AND c.deleted_at IS NULL
	  AND w.deleted_at IS NULL
	  AND p.deleted_at IS NULL
	  AND co.deleted_at IS NULL
	FOR SHARE OF c
)
`

const (
	loadContext = liveChatCTE + `SELECT cc.context, cc.compact_at_seq, cc.chat_id IS NOT NULL,
	(cc.chat_id IS NOT NULL AND (cc.project_id IS DISTINCT FROM c.project_id OR cc.workspace_id IS DISTINCT FROM c.workspace_id))
FROM live_chat c
LEFT JOIN chat_contexts cc ON cc.chat_id = c.id`
	upsertContext = liveChatCTE + `, upserted AS (
	INSERT INTO chat_contexts (project_id, workspace_id, chat_id, context, compact_at_seq, updated_at)
	SELECT project_id, workspace_id, id, $4, $5, now()
	FROM live_chat
	ON CONFLICT (chat_id) DO UPDATE SET
		context = EXCLUDED.context,
		compact_at_seq = EXCLUDED.compact_at_seq,
		updated_at = now()
	WHERE chat_contexts.project_id = EXCLUDED.project_id AND chat_contexts.workspace_id = EXCLUDED.workspace_id
	  AND (chat_contexts.client_import_digest IS NULL OR chat_contexts.client_import_consumed_at IS NOT NULL)
	RETURNING chat_id
)
SELECT EXISTS (SELECT 1 FROM upserted)`
)

// Load returns the persisted context row of chatID. A missing row is not an
// error: Row.Found is false and the caller treats the chat as fresh.
func (s *Store) Load(ctx context.Context, projectID, workspaceID, chatID string) (Row, error) {
	var raw []byte
	var compactAtSeq sql.NullInt64
	var hasContext, scopeConflict bool
	err := s.db.QueryRow(ctx, loadContext, projectID, workspaceID, chatID).Scan(&raw, &compactAtSeq, &hasContext, &scopeConflict)
	if errors.Is(err, pgx.ErrNoRows) {
		return Row{}, errChatUnavailable
	}
	if err != nil {
		return Row{}, fmt.Errorf("chatcontext: load %s: %w", chatID, err)
	}
	if scopeConflict {
		return Row{}, errChatUnavailable
	}
	if !hasContext {
		return Row{}, nil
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
func (s *Store) Upsert(ctx context.Context, projectID, workspaceID, chatID string, context []byte, compactAtSeq *int64) error {
	var wrote bool
	err := s.db.QueryRow(ctx, upsertContext, projectID, workspaceID, chatID, context, compactAtSeq).Scan(&wrote)
	if err != nil {
		return fmt.Errorf("chatcontext: upsert %s: %w", chatID, err)
	}
	if !wrote {
		return errChatUnavailable
	}
	return nil
}
