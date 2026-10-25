package wiki

import (
	"context"
	"encoding/json"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

type RetryState struct {
	Fallback      bool            `json:"fallback"`
	Failures      int             `json:"failures"`
	RetryAfter    time.Time       `json:"retry_after"`
	InboxAdmitted map[string]bool `json:"inbox_admitted,omitempty"`
}

func (q *Queue) RetryState(ctx context.Context, actor Actor) (RetryState, error) {
	var raw []byte
	var state RetryState
	err := q.DB.QueryRow(ctx, `SELECT retry_state FROM wiki_operations WHERE id=$1 AND claim_token=$2 AND fence=$3 AND status='running'`, actor.OperationID, actor.ClaimToken, actor.Fence).Scan(&raw)
	if err == nil {
		err = json.Unmarshal(raw, &state)
	}
	return state, err
}

func (q *Queue) SaveRetryState(ctx context.Context, actor Actor, state RetryState) error {
	raw, err := json.Marshal(state)
	if err != nil {
		return err
	}
	tx, err := q.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err = lockClaim(ctx, tx, actor); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE wiki_operations SET retry_state=$2,updated_at=clock_timestamp() WHERE id=$1`, actor.OperationID, raw); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (q *Queue) StartFileAttempt(ctx context.Context, actor Actor, file AssignedFile, model string, duration time.Duration) (Actor, error) {
	tx, err := q.DB.Begin(ctx)
	if err != nil {
		return Actor{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err = lockClaim(ctx, tx, actor); err != nil {
		return Actor{}, err
	}
	var fence int64
	if err = tx.QueryRow(ctx, `SELECT attempt_fence FROM wiki_operation_files WHERE operation_id=$1 AND file_id=$2 AND phase=$3 FOR UPDATE`, actor.OperationID, file.ID, actor.Phase).Scan(&fence); err != nil {
		return Actor{}, err
	}
	if _, err = tx.Exec(ctx, `UPDATE wiki_file_attempts SET status='superseded',updated_at=clock_timestamp() WHERE operation_id=$1 AND file_id=$2 AND phase=$3 AND status='running'`, actor.OperationID, file.ID, actor.Phase); err != nil {
		return Actor{}, err
	}
	actor.FileID = file.ID
	actor.AttemptID = usage.ID("wfat_")
	actor.AttemptFence = fence + 1
	seconds := max(1, int(duration.Seconds()))
	if _, err = tx.Exec(ctx, `INSERT INTO wiki_file_attempts(id,operation_id,file_id,phase,model,fence,status,lease_expires_at,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,'running',clock_timestamp()+make_interval(secs=>$7),clock_timestamp(),clock_timestamp())`, actor.AttemptID, actor.OperationID, file.ID, actor.Phase, model, actor.AttemptFence, seconds); err != nil {
		return Actor{}, err
	}
	if _, err = tx.Exec(ctx, `UPDATE wiki_operation_files SET active_attempt_id=$4,attempt_fence=$5,updated_at=clock_timestamp() WHERE operation_id=$1 AND file_id=$2 AND phase=$3`, actor.OperationID, file.ID, actor.Phase, actor.AttemptID, actor.AttemptFence); err != nil {
		return Actor{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Actor{}, err
	}
	return actor, nil
}

func (q *Queue) FinishFileAttempt(ctx context.Context, actor Actor, code string) error {
	status := "completed"
	if code != "" {
		status = "failed"
	}
	tx, err := q.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err = lockClaim(ctx, tx, actor); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE wiki_file_attempts SET status=$2,error_code=NULLIF($3,''),updated_at=clock_timestamp() WHERE id=$1 AND status='running' AND fence=$4`, actor.AttemptID, status, code, actor.AttemptFence); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE wiki_operation_files SET active_attempt_id=NULL,updated_at=clock_timestamp() WHERE operation_id=$1 AND file_id=$2 AND phase=$3 AND active_attempt_id=$4`, actor.OperationID, actor.FileID, actor.Phase, actor.AttemptID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
