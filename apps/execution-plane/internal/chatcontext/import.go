package chatcontext

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

var ErrImportConflict = errors.New("chatcontext: context import conflict")
var ErrImportUnavailable = errors.New("chatcontext: context import unavailable")

// ImportState holds only an immutable fresh-chat import receipt and its
// context while pending. The context is stored in the existing chat_contexts
// row, never in the journal, Redis spool, or event trace.
type ImportState struct {
	Digest          string
	APIKeyID        string
	Pending         bool
	SummaryConsumed bool
	Context         []byte
}

type importDB interface {
	Begin(context.Context) (pgx.Tx, error)
}

const importStateQuery = liveChatCTE + `SELECT COALESCE(cc.client_import_digest,''), COALESCE(cc.client_import_api_key_id,''),
	(cc.client_import_digest IS NOT NULL AND cc.client_import_consumed_at IS NULL),
	CASE WHEN cc.client_import_digest IS NOT NULL AND cc.client_import_consumed_at IS NULL THEN cc.context ELSE NULL END,
(cc.client_summary_consumed_at IS NOT NULL),
(cc.chat_id IS NOT NULL AND (cc.project_id IS DISTINCT FROM c.project_id OR cc.workspace_id IS DISTINCT FROM c.workspace_id))
FROM live_chat c
LEFT JOIN chat_contexts cc ON cc.chat_id=c.id`

func (s *Store) ReadImport(ctx context.Context, projectID, workspaceID, chatID string) (ImportState, error) {
	var state ImportState
	var conflict bool
	if err := s.db.QueryRow(ctx, importStateQuery, projectID, workspaceID, chatID).Scan(&state.Digest, &state.APIKeyID, &state.Pending, &state.Context, &state.SummaryConsumed, &conflict); err != nil || conflict {
		return ImportState{}, ErrImportUnavailable
	}
	if state.Digest == "" {
		state.Context = nil
		if state.APIKeyID != "" || state.Pending {
			return ImportState{}, ErrImportUnavailable
		}
	}
	return state, nil
}

const lockImportChat = `SELECT c.id FROM chats c
JOIN workspaces w ON w.id=c.workspace_id AND w.project_id=c.project_id
JOIN projects p ON p.id=c.project_id
JOIN companies co ON co.id=p.company_id
WHERE c.id=$1 AND c.project_id=$2 AND c.workspace_id=$3 AND c.team_id=$4
AND c.deleted_at IS NULL AND w.deleted_at IS NULL AND p.deleted_at IS NULL AND co.deleted_at IS NULL
FOR UPDATE OF c`

const importKeyActive = `SELECT k.id FROM api_keys k JOIN projects p ON p.id=k.project_id
JOIN companies co ON co.id=p.company_id
WHERE k.id=$1 AND k.project_id=$2 AND k.revoked_at IS NULL
AND (k.expires_at IS NULL OR k.expires_at>clock_timestamp()) AND p.deleted_at IS NULL AND co.deleted_at IS NULL`

const existingImport = `SELECT COALESCE(client_import_digest,''), COALESCE(client_import_api_key_id,''),
(client_import_digest IS NOT NULL AND client_import_consumed_at IS NULL)
FROM chat_contexts WHERE chat_id=$1 AND project_id=$2 AND workspace_id=$3`

const importHasActivity = `SELECT EXISTS(SELECT 1 FROM execution_turn_journal WHERE chat_id=$1 AND project_id=$2 AND workspace_id=$3)
OR EXISTS(SELECT 1 FROM completions WHERE chat_id=$1 AND project_id=$2 AND workspace_id=$3)
OR EXISTS(SELECT 1 FROM chat_message_inputs WHERE chat_id=$1 AND project_id=$2 AND workspace_id=$3)`

const insertImport = `INSERT INTO chat_contexts(project_id,workspace_id,chat_id,context,compact_at_seq,updated_at,client_import_digest,client_import_api_key_id)
VALUES($1,$2,$3,$4,NULL,clock_timestamp(),$5,$6)
ON CONFLICT(chat_id) DO NOTHING RETURNING chat_id`

// ImportFresh serializes with admission on the chats row. Only a genuinely
// empty and unused chat can receive an import. An exact same-key, unconsumed
// receipt may replay without writes; no other context can be replaced.
func (s *Store) ImportFresh(ctx context.Context, projectID, workspaceID, chatID, teamID, apiKeyID, digest string, raw []byte) error {
	db, ok := s.db.(importDB)
	if !ok {
		return ErrImportUnavailable
	}
	tx, err := db.Begin(ctx)
	if err != nil {
		return ErrImportUnavailable
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var locked, active string
	if err := tx.QueryRow(ctx, lockImportChat, chatID, projectID, workspaceID, teamID).Scan(&locked); err != nil {
		return ErrImportUnavailable
	}
	if err := tx.QueryRow(ctx, importKeyActive, apiKeyID, projectID).Scan(&active); err != nil {
		return ErrImportUnavailable
	}
	var existingDigest, existingKey string
	var pending bool
	err = tx.QueryRow(ctx, existingImport, chatID, projectID, workspaceID).Scan(&existingDigest, &existingKey, &pending)
	if err == nil {
		if pending && existingDigest == digest && existingKey == apiKeyID {
			// Read-only exact replay: no durable mutation or new authority.
			return nil
		}
		return ErrImportConflict
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return ErrImportUnavailable
	}
	var used bool
	if err := tx.QueryRow(ctx, importHasActivity, chatID, projectID, workspaceID).Scan(&used); err != nil {
		return ErrImportUnavailable
	}
	if used {
		return ErrImportConflict
	}
	var inserted string
	if err := tx.QueryRow(ctx, insertImport, projectID, workspaceID, chatID, raw, digest, apiKeyID).Scan(&inserted); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrImportConflict
		}
		return ErrImportUnavailable
	}
	if err := tx.Commit(ctx); err != nil {
		return ErrImportUnavailable
	}
	return nil
}

// SummaryFresh is a preflight only. Its result is checked under the chats lock
// again by the journal, which has exclusive ownership of admission.
func (s *Store) SummaryFresh(ctx context.Context, projectID, workspaceID, chatID string) (bool, error) {
	var fresh bool
	err := s.db.QueryRow(ctx, liveChatCTE+`SELECT NOT EXISTS(SELECT 1 FROM chat_contexts WHERE chat_id=c.id)
 AND NOT EXISTS(SELECT 1 FROM execution_turn_journal WHERE chat_id=c.id AND project_id=c.project_id AND workspace_id=c.workspace_id)
 AND NOT EXISTS(SELECT 1 FROM completions WHERE chat_id=c.id AND project_id=c.project_id AND workspace_id=c.workspace_id) FROM live_chat c`, projectID, workspaceID, chatID).Scan(&fresh)
	return fresh, err
}
