package wiki

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestRetryStateJSONPreservesFallbackFieldsAndInboxAdmissionMarkers(t *testing.T) {
	retryAfter := time.Date(2026, time.October, 25, 20, 0, 0, 0, time.UTC)
	state := RetryState{
		Fallback:      true,
		Failures:      3,
		RetryAfter:    retryAfter,
		InboxAdmitted: map[string]bool{"file-one": true},
	}
	encoded, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	var restored RetryState
	if err = json.Unmarshal(encoded, &restored); err != nil {
		t.Fatal(err)
	}
	if !restored.Fallback || restored.Failures != state.Failures || !restored.RetryAfter.Equal(retryAfter) || restored.InboxAdmitted["file-one"] != true || len(restored.InboxAdmitted) != 1 {
		t.Fatalf("retry metadata did not round trip: got=%+v want=%+v", restored, state)
	}
	var legacy RetryState
	if err = json.Unmarshal([]byte(`{"fallback":true,"failures":2,"retry_after":"2026-10-25T20:00:00Z"}`), &legacy); err != nil {
		t.Fatal(err)
	}
	if !legacy.Fallback || legacy.Failures != 2 || !legacy.RetryAfter.Equal(retryAfter) || len(legacy.InboxAdmitted) != 0 {
		t.Fatalf("legacy retry state did not load: %+v", legacy)
	}
}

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
	state := RetryState{
		Fallback:      true,
		Failures:      1,
		RetryAfter:    time.Now().UTC().Add(time.Second).Truncate(time.Microsecond),
		InboxAdmitted: map[string]bool{"inbox-file": true},
	}
	if err = q.SaveRetryState(ctx, op.Actor, state); err != nil {
		t.Fatal(err)
	}
	got, err := q.RetryState(ctx, op.Actor)
	if err != nil || !got.Fallback || got.Failures != state.Failures || !got.RetryAfter.Equal(state.RetryAfter) || got.InboxAdmitted["inbox-file"] != true || len(got.InboxAdmitted) != 1 {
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
