package wiki

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

var ErrLeaseLost = errors.New("wiki: operation claim expired or superseded")

type QueueDB interface {
	Begin(context.Context) (pgx.Tx, error)
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

type Operation struct {
	Actor           Actor
	Kind            string
	Attempt         int
	InboxBatchSize  int
	OutboxBatchSize int
	Phases          map[string]PhaseResult
	Exhausted       bool
}

type PhaseResult struct {
	Status     string    `json:"status"`
	SnapshotAt time.Time `json:"snapshot_at"`
	Selected   int       `json:"selected"`
	Succeeded  int       `json:"succeeded"`
	Withdrawn  int       `json:"withdrawn"`
	Failed     int       `json:"failed"`
}

type AssignedFile struct {
	ID                   string `json:"file_id"`
	Path                 string `json:"assigned_path"`
	Revision             int64  `json:"source_revision"`
	SourceChecksum       string `json:"source_checksum,omitempty"`
	Ordinal              int64  `json:"ordinal"`
	Batch                int    `json:"batch_index"`
	Status               string `json:"status"`
	CategoryID           string `json:"category_id,omitempty"`
	ClassificationStatus string `json:"classification_status,omitempty"`
	SummaryDescription   string `json:"summary_description,omitempty"`
}

type Queue struct {
	DB        QueueDB
	Lease     time.Duration
	MaxClaims int
}

func (q *Queue) leaseSeconds() int {
	seconds := int(q.Lease.Seconds())
	if seconds <= 0 {
		return 90
	}
	return seconds
}

func (q *Queue) Claim(ctx context.Context) (*Operation, error) {
	tx, err := q.DB.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var workspace string
	err = tx.QueryRow(ctx, `SELECT s.workspace_id FROM wiki_workspace_state s WHERE EXISTS (SELECT 1 FROM wiki_operations o WHERE o.id=(SELECT first.id FROM wiki_operations first WHERE first.workspace_id=s.workspace_id AND first.status IN ('queued','running') ORDER BY first.queue_sequence LIMIT 1) AND (o.status='queued' OR o.lease_expires_at<=clock_timestamp()) AND (o.next_retry_at IS NULL OR o.next_retry_at<=clock_timestamp())) ORDER BY s.workspace_id FOR UPDATE OF s SKIP LOCKED LIMIT 1`).Scan(&workspace)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var op Operation
	var status string
	var lease, nextRetry *time.Time
	var phases []byte
	var now time.Time
	err = tx.QueryRow(ctx, `SELECT id,user_id,workspace_id,kind,status,claim_token,fence,lease_expires_at,attempt_count,next_retry_at,inbox_batch_size,outbox_batch_size,phase_results,clock_timestamp() FROM wiki_operations WHERE workspace_id=$1 AND status IN ('queued','running') ORDER BY queue_sequence LIMIT 1 FOR UPDATE`, workspace).Scan(&op.Actor.OperationID, &op.Actor.UserID, &op.Actor.WorkspaceID, &op.Kind, &status, new(*string), &op.Actor.Fence, &lease, &op.Attempt, &nextRetry, &op.InboxBatchSize, &op.OutboxBatchSize, &phases, &now)
	if err != nil {
		return nil, err
	}
	if err = tx.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&now); err != nil {
		return nil, err
	}
	if (status == "running" && lease != nil && lease.After(now)) || (nextRetry != nil && nextRetry.After(now)) {
		return nil, nil
	}
	if err = json.Unmarshal(phases, &op.Phases); err != nil {
		return nil, err
	}
	if op.Phases == nil {
		op.Phases = map[string]PhaseResult{}
	}
	maxClaims := q.MaxClaims
	if maxClaims <= 0 {
		maxClaims = 3
	}
	op.Exhausted = op.Attempt >= maxClaims
	op.Actor.ClaimToken = usage.ID("claim_")
	op.Actor.Fence++
	if !op.Exhausted {
		op.Attempt++
	}
	_, err = tx.Exec(ctx, `UPDATE wiki_operations SET status='running',claim_token=$2,fence=$3,lease_expires_at=clock_timestamp()+make_interval(secs=>$4),attempt_count=$5,started_at=COALESCE(started_at,clock_timestamp()),updated_at=clock_timestamp() WHERE id=$1`, op.Actor.OperationID, op.Actor.ClaimToken, op.Actor.Fence, q.leaseSeconds(), op.Attempt)
	if err != nil {
		return nil, err
	}
	_, err = tx.Exec(ctx, `UPDATE wiki_workspace_state SET active_operation_id=$2,updated_at=clock_timestamp() WHERE workspace_id=$1`, workspace, op.Actor.OperationID)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &op, nil
}

func (q *Queue) Heartbeat(ctx context.Context, actor Actor) error {
	tx, err := q.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err = lockClaim(ctx, tx, actor); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE wiki_operations SET lease_expires_at=clock_timestamp()+make_interval(secs=>$2),updated_at=clock_timestamp() WHERE id=$1`, actor.OperationID, q.leaseSeconds())
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func lockClaim(ctx context.Context, tx pgx.Tx, actor Actor) error {
	var expires time.Time
	err := tx.QueryRow(ctx, `SELECT lease_expires_at FROM wiki_operations WHERE id=$1 AND user_id=$2 AND workspace_id=$3 AND claim_token=$4 AND fence=$5 AND status='running' FOR UPDATE`, actor.OperationID, actor.UserID, actor.WorkspaceID, actor.ClaimToken, actor.Fence).Scan(&expires)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrLeaseLost
	}
	if err != nil {
		return err
	}
	var current time.Time
	if err = tx.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&current); err != nil {
		return err
	}
	if !expires.After(current) {
		return ErrLeaseLost
	}
	return nil
}

func (q *Queue) Snapshot(ctx context.Context, op *Operation, phase string) ([]AssignedFile, error) {
	if phase != "inbox" && phase != "outbox" {
		return nil, errors.New("wiki: invalid phase")
	}
	actor := op.Actor
	actor.Phase = phase
	tx, err := q.DB.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err = lockClaim(ctx, tx, actor); err != nil {
		return nil, err
	}
	var phases []byte
	if err = tx.QueryRow(ctx, `SELECT phase_results FROM wiki_operations WHERE id=$1`, actor.OperationID).Scan(&phases); err != nil {
		return nil, err
	}
	if err = json.Unmarshal(phases, &op.Phases); err != nil {
		return nil, err
	}
	if _, exists := op.Phases[phase]; !exists {
		rows, err := tx.Query(ctx, `SELECT id,regexp_replace(canonical_raw_path,'^raw/',$3||'/'),source_revision FROM wiki_sources WHERE workspace_id=$1 AND user_id=$2 AND lifecycle=$3 AND ($3='outbox' OR conversion_status='completed') ORDER BY created_at,id`, actor.WorkspaceID, actor.UserID, phase)
		if err != nil {
			return nil, err
		}
		var sources []AssignedFile
		for rows.Next() {
			var file AssignedFile
			if err = rows.Scan(&file.ID, &file.Path, &file.Revision); err != nil {
				rows.Close()
				return nil, err
			}
			sources = append(sources, file)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
		size := op.OutboxBatchSize
		if phase == "outbox" && size <= 0 {
			return nil, errors.New("wiki: invalid batch size")
		}
		for ordinal, file := range sources {
			batch := 0
			if phase == "outbox" {
				batch = ordinal / size
			}
			_, err = tx.Exec(ctx, `INSERT INTO wiki_operation_files (id,operation_id,workspace_id,file_id,phase,ordinal,batch_index,assigned_path,source_revision,status,created_at,updated_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,'pending',clock_timestamp(),clock_timestamp())`, usage.ID("wof_"), actor.OperationID, actor.WorkspaceID, file.ID, phase, ordinal+1, batch, file.Path, file.Revision)
			if err != nil {
				return nil, err
			}
		}
		result := PhaseResult{Status: "running", Selected: len(sources)}
		if err = tx.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&result.SnapshotAt); err != nil {
			return nil, err
		}
		if len(sources) == 0 {
			result.Status = "skipped_empty"
		}
		op.Phases[phase] = result
	}
	encoded, _ := json.Marshal(op.Phases)
	_, err = tx.Exec(ctx, `UPDATE wiki_operations SET phase=$2,phase_results=$3,updated_at=clock_timestamp() WHERE id=$1`, actor.OperationID, phase, encoded)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	op.Actor.Phase = phase
	return q.Files(ctx, actor)
}

func (q *Queue) Files(ctx context.Context, actor Actor) ([]AssignedFile, error) {
	rows, err := q.DB.Query(ctx, `SELECT f.file_id,f.assigned_path,f.source_revision,f.ordinal,f.batch_index,f.status,COALESCE(f.category_id,''),COALESCE(f.classification_status,'') FROM wiki_operation_files f JOIN wiki_operations o ON o.id=f.operation_id WHERE f.operation_id=$1 AND f.phase=$2 AND o.claim_token=$3 AND o.fence=$4 AND o.lease_expires_at>clock_timestamp() AND o.status='running' ORDER BY f.ordinal`, actor.OperationID, actor.Phase, actor.ClaimToken, actor.Fence)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []AssignedFile{}
	for rows.Next() {
		var file AssignedFile
		if err = rows.Scan(&file.ID, &file.Path, &file.Revision, &file.Ordinal, &file.Batch, &file.Status, &file.CategoryID, &file.ClassificationStatus); err != nil {
			return nil, err
		}
		result = append(result, file)
	}
	return result, rows.Err()
}

func (q *Queue) SetFileStatus(ctx context.Context, actor Actor, fileID, status, code string) error {
	tx, err := q.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err = lockClaim(ctx, tx, actor); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `UPDATE wiki_operation_files SET status=$4,error_code=NULLIF($5,''),updated_at=clock_timestamp() WHERE operation_id=$1 AND phase=$2 AND file_id=$3 AND status NOT IN ('succeeded','withdrawn')`, actor.OperationID, actor.Phase, fileID, status, code)
	if err != nil {
		return err
	}
	_ = tag
	return tx.Commit(ctx)
}

func (q *Queue) SetFileReportedProblem(ctx context.Context, actor Actor, fileID, message string) error {
	problem, err := NewReportedProblem(message)
	if err != nil {
		return err
	}
	if actor.Phase != "inbox" || actor.FileID != fileID {
		return errReportedProblemNotApplicable
	}
	tx, err := q.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err = lockClaim(ctx, tx, actor); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `UPDATE wiki_operation_files f SET status='failed',error_code=$4,error_message=$5,updated_at=clock_timestamp() WHERE f.operation_id=$1 AND f.workspace_id=$2 AND f.phase='inbox' AND f.file_id=$3 AND f.status IN ('pending','running','deferred') AND f.classification_status='new_category' AND NOT EXISTS (SELECT 1 FROM wiki_category_entries e WHERE e.workspace_id=f.workspace_id AND e.target_id=f.file_id AND e.type='raw')`, actor.OperationID, actor.WorkspaceID, fileID, ReportedProblemCode, problem.Message)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return errReportedProblemNotApplicable
	}
	return tx.Commit(ctx)
}

func (q *Queue) SaveClassifications(ctx context.Context, actor Actor, results []Classification) error {
	tx, err := q.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err = lockClaim(ctx, tx, actor); err != nil {
		return err
	}
	for _, result := range results {
		status := "assigned"
		if result.NewCategory {
			status = "new_category"
		}
		_, err = tx.Exec(ctx, `INSERT INTO wiki_classifications (id,operation_id,file_id,category_id,is_new_category,catalog_revision,invocation_id,attempt,status,created_at,updated_at) VALUES ($1,$2::text,$3::text,NULLIF($4,''),$5,$6,NULLIF($7,''),(SELECT COALESCE(MAX(attempt),0)+1 FROM wiki_classifications WHERE operation_id=$2::text AND file_id=$3::text),$8,clock_timestamp(),clock_timestamp())`, usage.ID("wcl_"), actor.OperationID, result.FileID, result.CategoryID, result.NewCategory, result.CatalogRevision, result.InvocationID, status)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE wiki_operation_files SET category_id=NULLIF($4,''),classification_status=$5,updated_at=clock_timestamp() WHERE operation_id=$1 AND phase=$2 AND file_id=$3 AND status IN ('pending','running','deferred')`, actor.OperationID, actor.Phase, result.FileID, result.CategoryID, status)
		if err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (q *Queue) FinishPhase(ctx context.Context, op *Operation, phase string) error {
	tx, err := q.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err = lockClaim(ctx, tx, op.Actor); err != nil {
		return err
	}
	result := op.Phases[phase]
	err = tx.QueryRow(ctx, `SELECT count(*),count(*) FILTER (WHERE status='succeeded'),count(*) FILTER (WHERE status='withdrawn'),count(*) FILTER (WHERE status NOT IN ('succeeded','withdrawn')) FROM wiki_operation_files WHERE operation_id=$1 AND phase=$2`, op.Actor.OperationID, phase).Scan(&result.Selected, &result.Succeeded, &result.Withdrawn, &result.Failed)
	if err != nil {
		return err
	}
	result.Status = "completed"
	if result.Failed > 0 {
		result.Status = "failed"
	}
	if result.Selected == 0 {
		result.Status = "skipped_empty"
	}
	op.Phases[phase] = result
	data, _ := json.Marshal(op.Phases)
	_, err = tx.Exec(ctx, `UPDATE wiki_operations SET phase_results=$2,updated_at=clock_timestamp() WHERE id=$1`, op.Actor.OperationID, data)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (q *Queue) MarkClassifying(ctx context.Context, actor Actor, documents []ClassificationDocument) error {
	tx, err := q.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err = lockClaim(ctx, tx, actor); err != nil {
		return err
	}
	for _, document := range documents {
		_, err = tx.Exec(ctx, `UPDATE wiki_operation_files SET classification_status='submitting',updated_at=clock_timestamp() WHERE operation_id=$1 AND phase=$2 AND file_id=$3 AND status IN ('pending','running','deferred')`, actor.OperationID, actor.Phase, document.FileID)
		if err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (q *Queue) CleaningConfirmed(ctx context.Context, actor Actor, fileID string) (bool, error) {
	var confirmed bool
	err := q.DB.QueryRow(ctx, `SELECT cleaning_confirmed_at IS NOT NULL FROM wiki_operation_files WHERE operation_id=$1 AND phase='outbox' AND file_id=$2`, actor.OperationID, fileID).Scan(&confirmed)
	return confirmed, err
}
