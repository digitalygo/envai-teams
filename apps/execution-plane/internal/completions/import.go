package completions

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"

	"github.com/jackc/pgx/v5"
)

const pendingContextImport = `SELECT COALESCE(client_import_digest,''), COALESCE(client_import_api_key_id,''),
(client_import_digest IS NOT NULL AND client_import_consumed_at IS NULL),
CASE WHEN client_import_digest IS NOT NULL AND client_import_consumed_at IS NULL THEN context ELSE NULL END, client_summary_consumed_at IS NOT NULL
FROM chat_contexts WHERE chat_id=$1 AND project_id=$2 AND workspace_id=$3`

const priorImportTurn = `SELECT EXISTS(SELECT 1 FROM execution_turn_journal WHERE chat_id=$1 AND project_id=$2 AND workspace_id=$3)`
const consumeContextImport = `UPDATE chat_contexts SET client_import_consumed_at=clock_timestamp()
WHERE chat_id=$1 AND project_id=$2 AND workspace_id=$3 AND client_import_digest=$4
AND client_import_api_key_id=$5 AND client_import_consumed_at IS NULL`

// validateContextImportAdmission runs after the transaction takes the chats-row
// lock shared with ImportFresh. The seed must match the admitted turn's durable
// context prefix byte-for-value, never a stale in-memory or other branch.
func validateContextImportAdmission(ctx context.Context, tx pgx.Tx, r Record, inputID string, snapshot []byte, kind string, skipContext bool) error {
	var digest, key string
	var pending, summaryUsed bool
	var seed []byte
	err := tx.QueryRow(ctx, pendingContextImport, r.ChatID, r.ProjectID, r.WorkspaceID).Scan(&digest, &key, &pending, &seed, &summaryUsed)
	if r.ContextSummary {
		if !errors.Is(err, pgx.ErrNoRows) || r.Anonymize || r.ContextDigest != "" || kind != "turn" || inputID == "" || skipContext {
			return ErrContextImportConflict
		}
		var history []map[string]any
		if json.Unmarshal(snapshot, &history) != nil || len(history) != 1 || history[0]["role"] != "user" || history[0]["attachment"] != nil || history[0]["files"] != nil || history[0]["tool_calls"] != nil || history[0]["tool_call_id"] != nil {
			return ErrContextImportConflict
		}
		var used bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM execution_turn_journal WHERE chat_id=$1 AND project_id=$2 AND workspace_id=$3) OR EXISTS(SELECT 1 FROM completions WHERE chat_id=$1 AND project_id=$2 AND workspace_id=$3)`, r.ChatID, r.ProjectID, r.WorkspaceID).Scan(&used); err != nil {
			return ErrTurnClaim
		}
		if used {
			return ErrContextImportConflict
		}
		return nil
	}
	if summaryUsed {
		return ErrContextImportConflict
	}
	if errors.Is(err, pgx.ErrNoRows) {
		if r.ContextDigest != "" {
			return ErrContextImportConflict
		}
		return nil
	}
	if err != nil {
		return ErrTurnClaim
	}
	if digest != "" && (r.Anonymize || kind != "turn") {
		return ErrContextImportConflict
	}
	if !pending {
		if r.ContextDigest != "" {
			return ErrContextImportConflict
		}
		return nil
	}
	if digest == "" || digest != r.ContextDigest || key != r.APIKeyID || inputID == "" || skipContext {
		return ErrContextImportConflict
	}
	var actual, imported []any
	if json.Unmarshal(snapshot, &actual) != nil || json.Unmarshal(seed, &imported) != nil ||
		len(imported) == 0 || len(actual) != len(imported)+1 || !reflect.DeepEqual(actual[:len(imported)], imported) {
		return ErrContextImportConflict
	}
	last, ok := actual[len(actual)-1].(map[string]any)
	if !ok || last["role"] != "user" || last["attachment"] != nil || last["files"] != nil {
		return ErrContextImportConflict
	}
	var used bool
	if err := tx.QueryRow(ctx, priorImportTurn, r.ChatID, r.ProjectID, r.WorkspaceID).Scan(&used); err != nil {
		return ErrTurnClaim
	}
	if used {
		return ErrContextImportConflict
	}
	tag, err := tx.Exec(ctx, consumeContextImport, r.ChatID, r.ProjectID, r.WorkspaceID, digest, key)
	if err != nil || tag.RowsAffected() != 1 {
		return ErrContextImportConflict
	}
	return nil
}
