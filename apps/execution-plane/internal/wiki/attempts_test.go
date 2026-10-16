package wiki

import (
	"context"
	"errors"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"github.com/jackc/pgx/v5/pgxpool"
	"testing"
	"time"
)

func TestPGFileAttemptFencesSupersededProviderInvocationAndRetainsLogicalRequest(t *testing.T) {
	q, user, workspace := queueFixture(t)
	seedOperation(t, q, user, workspace, "inbox", 1)
	seedSource(t, q, user, workspace, "inbox")
	op := claimOperation(t, q)
	ctx := context.Background()
	files, err := q.Snapshot(ctx, op, "inbox")
	if err != nil {
		t.Fatal(err)
	}
	first, err := q.StartFileAttempt(ctx, op.Actor, files[0], "primary", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	second, err := q.StartFileAttempt(ctx, op.Actor, files[0], "fallback", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if first.AttemptID == second.AttemptID || second.AttemptFence != first.AttemptFence+1 || first.Scope("agent").LogicalRequestID != second.Scope("agent").LogicalRequestID {
		t.Fatal(first, second)
	}
	pool := q.DB.(*pgxpool.Pool)
	var status string
	if err = pool.QueryRow(ctx, `SELECT status FROM wiki_file_attempts WHERE id=$1`, first.AttemptID).Scan(&status); err != nil || status != "superseded" {
		t.Fatal(status, err)
	}
	recorder := &usage.PGRecorder{DB: pool}
	if _, err = usage.Prepare(usage.WithScope(ctx, first.Scope("agent")), recorder, "openrouter", "synthetic", "primary", ""); !errors.Is(err, usage.ErrUntracked) {
		t.Fatal("superseded actor started paid invocation", err)
	}
	if _, err = usage.Prepare(usage.WithScope(ctx, second.Scope("agent")), recorder, "openrouter", "synthetic", "fallback", ""); err != nil {
		t.Fatal(err)
	}
	if err = q.FinishFileAttempt(ctx, first, "late_error"); err != nil {
		t.Fatal(err)
	}
	var active string
	if err = pool.QueryRow(ctx, `SELECT active_attempt_id FROM wiki_operation_files WHERE operation_id=$1 AND file_id=$2`, op.Actor.OperationID, files[0].ID).Scan(&active); err != nil || active != second.AttemptID {
		t.Fatal(active, err)
	}
	state := RetryState{Fallback: true, Failures: 1, RetryAfter: time.Now().UTC().Add(time.Second).Truncate(time.Microsecond)}
	if err = q.SaveRetryState(ctx, op.Actor, state); err != nil {
		t.Fatal(err)
	}
	got, err := q.RetryState(ctx, op.Actor)
	if err != nil || got != state {
		t.Fatal(got, state, err)
	}
	if err = q.FinishFileAttempt(ctx, second, ""); err != nil {
		t.Fatal(err)
	}
	if _, err = usage.Prepare(usage.WithScope(ctx, second.Scope("agent")), recorder, "openrouter", "synthetic", "fallback", ""); !errors.Is(err, usage.ErrUntracked) {
		t.Fatal("finished actor started paid invocation", err)
	}
}

func TestPGExpiredOperationCannotStartOrSaveFileAttempt(t *testing.T) {
	q, user, workspace := queueFixture(t)
	seedOperation(t, q, user, workspace, "inbox", 1)
	seedSource(t, q, user, workspace, "inbox")
	op := claimOperation(t, q)
	files, err := q.Snapshot(context.Background(), op, "inbox")
	if err != nil {
		t.Fatal(err)
	}
	actor, err := q.StartFileAttempt(context.Background(), op.Actor, files[0], "primary", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, q.DB.(*pgxpool.Pool), `UPDATE wiki_operations SET lease_expires_at=clock_timestamp()-interval '1 second' WHERE id=$1`, op.Actor.OperationID)
	if _, err = q.StartFileAttempt(context.Background(), op.Actor, files[0], "fallback", time.Minute); !errors.Is(err, ErrLeaseLost) {
		t.Fatal(err)
	}
	if err = q.SaveRetryState(context.Background(), op.Actor, RetryState{Fallback: true}); !errors.Is(err, ErrLeaseLost) {
		t.Fatal(err)
	}
	if err = q.FinishFileAttempt(context.Background(), actor, "late"); !errors.Is(err, ErrLeaseLost) {
		t.Fatal(err)
	}
}
