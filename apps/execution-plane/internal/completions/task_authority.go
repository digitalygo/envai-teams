package completions

import (
	"context"
	"errors"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"github.com/jackc/pgx/v5"
)

func (j *Journal) RevokeTaskAuthority(ctx context.Context, claim Claim) error {
	if claim.ExecutionKind != "task" {
		return ErrTurnClaim
	}
	tx, err := j.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var workspace, chat string
	if err = tx.QueryRow(ctx, `SELECT workspace_id,chat_id FROM execution_turn_journal WHERE turn_id=$1 AND claim_token=$2 AND fence=$3 AND project_id=$4 AND api_key_id=$5 AND execution_kind='task' AND status='running' FOR UPDATE`, claim.TurnID, claim.Token, claim.Fence, claim.ProjectID, claim.APIKeyID).Scan(&workspace, &chat); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrTurnClaim
		}
		return err
	}
	tag, err := tx.Exec(ctx, `UPDATE ai_usage_scopes SET revision=revision+CASE WHEN close_requested_at IS NULL THEN 1 ELSE 0 END,close_requested_at=COALESCE(close_requested_at,clock_timestamp()),status=CASE WHEN EXISTS(SELECT 1 FROM ai_invocations i WHERE i.origin_type='turn' AND i.origin_id=$1 AND i.status IN ('prepared','submitting','running')) THEN 'open' ELSE 'closed' END,updated_at=clock_timestamp() WHERE origin_type='turn' AND origin_id=$1 AND project_id=$2 AND api_key_id=$3 AND workspace_id=$4 AND chat_id=$5`, claim.TurnID, claim.ProjectID, claim.APIKeyID, workspace, chat)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return usage.ErrUntracked
	}
	return tx.Commit(ctx)
}
