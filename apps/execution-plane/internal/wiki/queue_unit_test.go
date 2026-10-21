package wiki

import (
	"context"
	"regexp"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/pashagolub/pgxmock/v4"
)

func newQueueMock(t *testing.T) (pgxmock.PgxPoolIface, *Queue) {
	t.Helper()
	db, err := pgxmock.NewPool()
	if err != nil {
		t.Fatal(err)
	}
	return db, &Queue{DB: db, Lease: 90 * time.Second, MaxClaims: 3}
}

func expectQueueQuery(db pgxmock.PgxPoolIface, query string) *pgxmock.ExpectedQuery {
	return db.ExpectQuery(regexp.QuoteMeta(query))
}

func TestQueueClaimReconstructsProjectKeyAttribution(t *testing.T) {
	t.Parallel()
	db, queue := newQueueMock(t)
	now := time.Now().UTC()
	db.ExpectBegin()
	expectQueueQuery(db, claimableWorkspaceQuery).
		WillReturnRows(pgxmock.NewRows([]string{"workspace_id"}).AddRow("wsp_test"))
	expectQueueQuery(db, queuedOperationQuery).
		WithArgs("wsp_test").
		WillReturnRows(pgxmock.NewRows([]string{"id", "project_id", "api_key_id", "workspace_id", "kind", "status", "claim_token", "fence", "lease_expires_at", "attempt_count", "next_retry_at", "inbox_batch_size", "outbox_batch_size", "phase_results", "now"}).AddRow("wop_test", "prj_test", "key_original", "wsp_test", "inbox", "queued", nil, int64(0), nil, 0, nil, 8, 4, []byte(`{}`), now))
	expectQueueQuery(db, `SELECT clock_timestamp()`).
		WillReturnRows(pgxmock.NewRows([]string{"now"}).AddRow(now))
	db.ExpectExec(regexp.QuoteMeta(`UPDATE wiki_operations SET status='running',claim_token=$2,fence=$3,lease_expires_at=clock_timestamp()+make_interval(secs=>$4),attempt_count=$5,started_at=COALESCE(started_at,clock_timestamp()),updated_at=clock_timestamp() WHERE id=$1 AND project_id=$6 AND api_key_id=$7 AND workspace_id=$8`)).
		WithArgs("wop_test", pgxmock.AnyArg(), int64(1), 90, 1, "prj_test", "key_original", "wsp_test").
		WillReturnResult(pgconn.NewCommandTag("UPDATE 1"))
	db.ExpectExec(regexp.QuoteMeta(`UPDATE wiki_workspace_state SET active_operation_id=$2,updated_at=clock_timestamp() WHERE workspace_id=$1`)).
		WithArgs("wsp_test", "wop_test").
		WillReturnResult(pgconn.NewCommandTag("UPDATE 1"))
	db.ExpectCommit()

	operation, err := queue.Claim(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if operation == nil || operation.Actor.ProjectID != "prj_test" || operation.Actor.APIKeyID != "key_original" || operation.Actor.WorkspaceID != "wsp_test" {
		t.Fatalf("claimed operation attribution = %+v", operation)
	}
	if err := db.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestQueueHeartbeatAndSnapshotAreProjectKeyScoped(t *testing.T) {
	t.Parallel()
	db, queue := newQueueMock(t)
	ctx := context.Background()
	expires := time.Now().Add(time.Minute).UTC()
	now := time.Now().UTC()
	actor := Actor{OperationID: "wop_test", ProjectID: "prj_test", APIKeyID: "key_original", WorkspaceID: "wsp_test", ClaimToken: "claim_test", Fence: 3}

	db.ExpectBegin()
	expectQueueQuery(db, lockClaimQuery).
		WithArgs(actor.OperationID, actor.ProjectID, actor.APIKeyID, actor.WorkspaceID, actor.ClaimToken, actor.Fence).
		WillReturnRows(pgxmock.NewRows([]string{"lease_expires_at"}).AddRow(expires))
	expectQueueQuery(db, `SELECT clock_timestamp()`).
		WillReturnRows(pgxmock.NewRows([]string{"now"}).AddRow(now))
	db.ExpectExec(regexp.QuoteMeta(`UPDATE wiki_operations SET lease_expires_at=clock_timestamp()+make_interval(secs=>$2),updated_at=clock_timestamp() WHERE id=$1 AND project_id=$3 AND api_key_id=$4 AND workspace_id=$5`)).
		WithArgs(actor.OperationID, 90, actor.ProjectID, actor.APIKeyID, actor.WorkspaceID).
		WillReturnResult(pgconn.NewCommandTag("UPDATE 1"))
	db.ExpectCommit()
	if err := queue.Heartbeat(ctx, actor); err != nil {
		t.Fatal(err)
	}

	actor.Phase = "inbox"
	operation := &Operation{Actor: actor, Kind: "inbox", InboxBatchSize: 8, Phases: map[string]PhaseResult{}}
	db.ExpectBegin()
	expectQueueQuery(db, lockClaimQuery).
		WithArgs(actor.OperationID, actor.ProjectID, actor.APIKeyID, actor.WorkspaceID, actor.ClaimToken, actor.Fence).
		WillReturnRows(pgxmock.NewRows([]string{"lease_expires_at"}).AddRow(expires))
	expectQueueQuery(db, `SELECT clock_timestamp()`).
		WillReturnRows(pgxmock.NewRows([]string{"now"}).AddRow(now))
	expectQueueQuery(db, `SELECT phase_results FROM wiki_operations WHERE id=$1 AND project_id=$2 AND api_key_id=$3 AND workspace_id=$4`).
		WithArgs(actor.OperationID, actor.ProjectID, actor.APIKeyID, actor.WorkspaceID).
		WillReturnRows(pgxmock.NewRows([]string{"phase_results"}).AddRow([]byte(`{}`)))
	expectQueueQuery(db, `SELECT s.id,regexp_replace(s.canonical_raw_path,'^raw/',$3||'/'),s.source_revision FROM wiki_sources s JOIN workspaces w ON w.id=s.workspace_id AND w.project_id=s.project_id JOIN projects p ON p.id=s.project_id JOIN companies co ON co.id=p.company_id WHERE s.workspace_id=$1 AND s.project_id=$2 AND s.lifecycle=$3 AND ($3='outbox' OR s.conversion_status='completed') AND w.deleted_at IS NULL AND p.deleted_at IS NULL AND co.deleted_at IS NULL ORDER BY s.created_at,s.id`).
		WithArgs(actor.WorkspaceID, actor.ProjectID, "inbox").
		WillReturnRows(pgxmock.NewRows([]string{"id", "assigned_path", "source_revision"}).AddRow("wsrc_test", "inbox/source.md", int64(2)))
	db.ExpectExec(regexp.QuoteMeta(`INSERT INTO wiki_operation_files (id,operation_id,workspace_id,file_id,phase,ordinal,batch_index,assigned_path,source_revision,status,created_at,updated_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,'pending',clock_timestamp(),clock_timestamp())`)).
		WithArgs(pgxmock.AnyArg(), actor.OperationID, actor.WorkspaceID, "wsrc_test", "inbox", 1, 0, "inbox/source.md", int64(2)).
		WillReturnResult(pgconn.NewCommandTag("INSERT 0 1"))
	expectQueueQuery(db, `SELECT clock_timestamp()`).
		WillReturnRows(pgxmock.NewRows([]string{"now"}).AddRow(now))
	db.ExpectExec(regexp.QuoteMeta(`UPDATE wiki_operations SET phase=$2,phase_results=$3,updated_at=clock_timestamp() WHERE id=$1 AND project_id=$4 AND api_key_id=$5 AND workspace_id=$6`)).
		WithArgs(actor.OperationID, "inbox", pgxmock.AnyArg(), actor.ProjectID, actor.APIKeyID, actor.WorkspaceID).
		WillReturnResult(pgconn.NewCommandTag("UPDATE 1"))
	db.ExpectCommit()
	db.ExpectQuery(regexp.QuoteMeta(assignedFilesQuery)).
		WithArgs(actor.OperationID, actor.Phase, actor.ProjectID, actor.APIKeyID, actor.WorkspaceID, actor.ClaimToken, actor.Fence).
		WillReturnRows(pgxmock.NewRows([]string{"file_id", "assigned_path", "source_revision", "ordinal", "batch_index", "status", "category_id", "classification_status"}).AddRow("wsrc_test", "inbox/source.md", int64(2), int64(1), 0, "pending", "", ""))

	files, err := queue.Snapshot(ctx, operation, "inbox")
	if err != nil || len(files) != 1 || files[0].ID != "wsrc_test" {
		t.Fatalf("Snapshot() = %+v, %v", files, err)
	}
	if err := db.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
