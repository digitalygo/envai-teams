package completions

import (
	"context"
	"errors"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"testing"
)

func TestReviewKnownTerminalBeyondSpoolBatch(t *testing.T) {
	pool, j, r := journalFixture(t)
	ctx := context.Background()
	for n := 0; n < 101; n++ {
		rec := r
		rec.ID = usage.ID("cmpl_")
		rec.ChatID = usage.ID("cht_")
		if _, err := pool.Exec(ctx, `INSERT INTO chats(id,workspace_id,project_id,team_id)VALUES($1,$2,$3,$4)`, rec.ChatID, rec.WorkspaceID, rec.ProjectID, rec.TeamID); err != nil {
			t.Fatal(err)
		}
		claim, err := j.Accept(ctx, rec)
		if err != nil {
			t.Fatal(err)
		}
		if err = j.Spool.Put(ctx, "turn_"+rec.ID, terminalFixture(rec, claim)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `UPDATE execution_turn_journal SET lease_expires_at=clock_timestamp()-interval '1 second' WHERE project_id=$1`, r.ProjectID); err != nil {
		t.Fatal(err)
	}
	if err := j.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	var completed, failed int
	if err := pool.QueryRow(ctx, `SELECT count(*) FILTER(WHERE status='completed'),count(*) FILTER(WHERE status='failed') FROM execution_turn_journal WHERE project_id=$1`, r.ProjectID).Scan(&completed, &failed); err != nil {
		t.Fatal(err)
	}
	if failed != 0 {
		t.Fatalf("known durable terminals discarded: completed=%d failed=%d", completed, failed)
	}
}

func TestReviewProviderBeginChecksLeaseAfterScopeLock(t *testing.T) {
	pool, j, r := journalFixture(t)
	ctx := context.Background()
	claim, err := j.Accept(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `UPDATE execution_turn_journal SET lease_expires_at=clock_timestamp()+interval '2 seconds' WHERE turn_id=$1`, r.ID); err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err = tx.Exec(ctx, `SELECT id FROM ai_usage_scopes WHERE origin_id=$1 FOR UPDATE`, r.ID); err != nil {
		t.Fatal(err)
	}
	scope := usage.Scope{ProjectID: r.ProjectID, APIKeyID: r.APIKeyID, WorkspaceID: r.WorkspaceID, ChatID: r.ChatID, OriginType: "turn", OriginID: r.ID, Purpose: "title", ClaimToken: claim.Token, ClaimFence: claim.Fence}
	done := make(chan error, 1)
	go func() {
		_, err := usage.Prepare(usage.WithScope(ctx, scope), &usage.PGRecorder{DB: pool}, "openrouter", "account", "model", "")
		done <- err
	}()
	if _, err = tx.Exec(ctx, `SELECT pg_sleep(GREATEST(0,EXTRACT(EPOCH FROM lease_expires_at-clock_timestamp()))::double precision+0.05) FROM execution_turn_journal WHERE turn_id=$1`, r.ID); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err = <-done; !errors.Is(err, usage.ErrUntracked) {
		t.Fatalf("provider begin allowed expired turn after waiting for scope lock: %v", err)
	}
}

func TestReviewTerminalChecksLeaseAfterCompletionLock(t *testing.T) {
	pool, j, r := journalFixture(t)
	ctx := context.Background()
	claim, err := j.Accept(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `UPDATE execution_turn_journal SET lease_expires_at=clock_timestamp()+interval '2 seconds' WHERE turn_id=$1`, r.ID); err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err = tx.Exec(ctx, `SELECT id FROM completions WHERE id=$1 FOR UPDATE`, r.ID); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- j.persist(ctx, terminalFixture(r, claim), false) }()
	if _, err = tx.Exec(ctx, `SELECT pg_sleep(GREATEST(0,EXTRACT(EPOCH FROM lease_expires_at-clock_timestamp()))::double precision+0.05) FROM execution_turn_journal WHERE turn_id=$1`, r.ID); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err = <-done; !errors.Is(err, ErrTurnClaim) {
		t.Fatalf("stale terminal accepted after waiting for completion lock: %v", err)
	}
}
