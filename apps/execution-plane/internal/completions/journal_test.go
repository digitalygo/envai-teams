package completions

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/testredis"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type journalDB struct {
	usage.DB
	offline atomic.Bool
}

func (d *journalDB) Begin(ctx context.Context) (pgx.Tx, error) {
	if d.offline.Load() {
		return nil, errors.New("test offline")
	}
	return d.DB.Begin(ctx)
}
func journalFixture(t *testing.T) (*pgxpool.Pool, *Journal, Record) {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL required")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	r := Record{ID: usage.ID("cmpl_"), UserID: usage.ID("usr_"), WorkspaceID: usage.ID("wsp_"), ChatID: usage.ID("cht_"), TeamID: usage.ID("team_"), StartedAt: time.Now().UTC(), Status: StatusRunning, CostUnknown: true}
	agent := usage.ID("agt_")
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO users(id,name,email,password)VALUES($1,'test',$2,'not-a-login')`, []any{r.UserID, r.UserID + "@example.test"}},
		{`INSERT INTO workspaces(id,user_id,name)VALUES($1,$2,'test')`, []any{r.WorkspaceID, r.UserID}},
		{`INSERT INTO agent_definitions(id,user_id,name,system_prompt,mode)VALUES($1,$2,'test','test','orchestrator')`, []any{agent, r.UserID}},
		{`INSERT INTO teams(id,user_id,name,orchestrator_id)VALUES($1,$2,'test',$3)`, []any{r.TeamID, r.UserID, agent}},
		{`INSERT INTO chats(id,workspace_id,user_id,team_id)VALUES($1,$2,$3,$4)`, []any{r.ChatID, r.WorkspaceID, r.UserID, r.TeamID}},
	} {
		if _, err = pool.Exec(ctx, q.sql, q.args...); err != nil {
			t.Fatal(err)
		}
	}
	spool, err := usage.NewSpool(testredis.Options(t), usage.ID("test_"))
	if err != nil {
		t.Fatal(err)
	}
	return pool, &Journal{DB: pool, Spool: spool}, r
}
func terminalFixture(r Record, c Claim) Terminal {
	now := time.Now().UTC()
	duration := now.Sub(r.StartedAt).Milliseconds()
	r.Status = StatusSucceeded
	r.FinishReason = FinishStop
	r.FinishedAt = &now
	r.DurationMs = &duration
	return Terminal{Claim: c, Record: r, EventType: "turn.completed", Payload: json.RawMessage(`{"cost":null,"turn_id":"` + r.ID + `","usage":{"billing":{"status":"inactive"}}}`)}
}
func TestJournalAtomicAcceptanceTerminalAndCrossUser(t *testing.T) {
	pool, j, r := journalFixture(t)
	ctx := context.Background()
	claim, err := j.Accept(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	if err = j.Renew(ctx, claim); err != nil {
		t.Fatal(err)
	}
	another := r
	another.ID = usage.ID("cmpl_")
	if _, err = j.Accept(ctx, another); err == nil {
		t.Fatal("parallel turn accepted")
	}
	foreign := r
	foreign.UserID = usage.ID("usr_")
	foreign.ID = usage.ID("cmpl_")
	if _, err = j.Accept(ctx, foreign); !errors.Is(err, ErrTurnClaim) {
		t.Fatal(err)
	}
	terminal := terminalFixture(r, claim)
	if err = j.Finish(ctx, terminal); err != nil {
		t.Fatal(err)
	}
	if err = j.Finish(ctx, terminal); err != nil {
		t.Fatal(err)
	}
	var status, completion string
	var payload []byte
	if err = pool.QueryRow(ctx, `SELECT status,terminal_payload FROM execution_turn_journal WHERE turn_id=$1`, r.ID).Scan(&status, &payload); err != nil || status != "completed" {
		t.Fatal(status, err)
	}
	if err = pool.QueryRow(ctx, `SELECT status FROM completions WHERE id=$1`, r.ID).Scan(&completion); err != nil || completion != StatusSucceeded {
		t.Fatal(completion, err)
	}
	terminal.Payload = json.RawMessage(`{"tampered":true}`)
	if err = j.Finish(ctx, terminal); !errors.Is(err, ErrTurnClaim) {
		t.Fatal("terminal mutation", err)
	}
	if err = j.Renew(ctx, claim); !errors.Is(err, ErrTurnClaim) {
		t.Fatal(err)
	}
	if _, err = j.Accept(ctx, another); err != nil {
		t.Fatal(err)
	}
}
func TestJournalKnownTerminalRecoversAfterDatabaseOutage(t *testing.T) {
	pool, j, r := journalFixture(t)
	ctx := context.Background()
	db := &journalDB{DB: pool}
	j.DB = db
	claim, err := j.Accept(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	terminal := terminalFixture(r, claim)
	db.offline.Store(true)
	if err = j.Finish(ctx, terminal); !errors.Is(err, ErrTurnPending) {
		t.Fatal(err)
	}
	if err = j.Recover(ctx); err == nil {
		t.Fatal("outage hidden")
	}
	db.offline.Store(false)
	_, err = pool.Exec(ctx, `UPDATE execution_turn_journal SET lease_expires_at=clock_timestamp()-interval '1 second' WHERE turn_id=$1`, r.ID)
	if err != nil {
		t.Fatal(err)
	}
	restarted := &Journal{DB: pool, Spool: j.Spool}
	if err = restarted.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	if err = restarted.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	var status string
	if err = pool.QueryRow(ctx, `SELECT status FROM execution_turn_journal WHERE turn_id=$1`, r.ID).Scan(&status); err != nil || status != "completed" {
		t.Fatal(status, err)
	}
	entries, err := j.Spool.Entries(ctx, "turn")
	if err != nil || len(entries) != 0 {
		t.Fatal(entries, err)
	}
}
func TestJournalAbandonedTurnDoesNotRerunAndRejectsStaleOwner(t *testing.T) {
	pool, j, r := journalFixture(t)
	ctx := context.Background()
	claim, err := j.Accept(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `UPDATE execution_turn_journal SET lease_expires_at=clock_timestamp()-interval '1 second' WHERE turn_id=$1`, r.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err = j.Renew(ctx, claim); !errors.Is(err, ErrTurnClaim) {
		t.Fatal(err)
	}
	if err = j.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	var status, code string
	var fence int64
	if err = pool.QueryRow(ctx, `SELECT status,error_code,fence FROM execution_turn_journal WHERE turn_id=$1`, r.ID).Scan(&status, &code, &fence); err != nil || status != "failed" || code != "owner_lease_expired" || fence != 2 {
		t.Fatal(status, code, fence, err)
	}
	if err = j.Finish(ctx, terminalFixture(r, claim)); !errors.Is(err, ErrTurnClaim) {
		t.Fatal(err)
	}
	if err = j.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	var unknown bool
	if err = pool.QueryRow(ctx, `SELECT cost_usd IS NULL FROM completions WHERE id=$1`, r.ID).Scan(&unknown); err != nil || !unknown {
		t.Fatal(unknown, err)
	}
}
func TestJournalLeaseExpiryCheckedAfterWaitingForRowLock(t *testing.T) {
	pool, j, r := journalFixture(t)
	ctx := context.Background()
	claim, err := j.Accept(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `UPDATE execution_turn_journal SET lease_expires_at=clock_timestamp()+interval '200 milliseconds' WHERE turn_id=$1`, r.ID)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err = tx.Exec(ctx, `SELECT turn_id FROM execution_turn_journal WHERE turn_id=$1 FOR UPDATE`, r.ID); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- j.Renew(ctx, claim) }()
	if _, err = tx.Exec(ctx, `SELECT pg_sleep(GREATEST(0,EXTRACT(EPOCH FROM lease_expires_at-clock_timestamp()))::double precision+0.05) FROM execution_turn_journal WHERE turn_id=$1`, r.ID); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err = <-done; !errors.Is(err, ErrTurnClaim) {
		t.Fatal(err)
	}
}
func TestJournalRejectsProviderCallAfterTurnLeaseExpires(t *testing.T) {
	pool, j, r := journalFixture(t)
	ctx := context.Background()
	claim, err := j.Accept(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	rec := &usage.PGRecorder{DB: pool}
	scope := usage.Scope{UserID: r.UserID, WorkspaceID: r.WorkspaceID, ChatID: r.ChatID, OriginType: "turn", OriginID: r.ID, Purpose: "title", ClaimToken: claim.Token, ClaimFence: claim.Fence}
	ctx = usage.WithScope(ctx, scope)
	if _, err = usage.Prepare(ctx, rec, "openrouter", "account", "model", ""); err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `UPDATE execution_turn_journal SET lease_expires_at=clock_timestamp()-interval '1 second' WHERE turn_id=$1`, r.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = usage.Prepare(ctx, rec, "openrouter", "account", "model", ""); !errors.Is(err, usage.ErrUntracked) {
		t.Fatal(err)
	}
}

func TestJournalStorageAndDatabaseFailuresFailClosedAndKnownTerminalSurvives(t *testing.T) {
	pool, j, r := journalFixture(t)
	ctx := context.Background()
	db := &journalDB{DB: pool}
	j.DB = db
	db.offline.Store(true)
	if _, err := j.Accept(ctx, r); err == nil {
		t.Fatal("offline acceptance")
	}
	if err := j.Renew(ctx, Claim{TurnID: r.ID}); err == nil {
		t.Fatal("offline renewal")
	}
	db.offline.Store(false)
	claim, err := j.Accept(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = j.TerminalSnapshot(ctx, r.ID, r.UserID, r.WorkspaceID, r.ChatID, r.TeamID); err == nil {
		t.Fatal("running snapshot")
	}
	terminal := terminalFixture(r, claim)
	if err = j.Spool.Put(ctx, "turn_corrupt", []string{"invalid"}); err != nil {
		t.Fatal(err)
	}
	if err = j.Finish(ctx, terminal); err != nil {
		t.Fatal(err)
	}
	if err = j.Recover(ctx); err == nil {
		t.Fatal("corrupt journal did not report")
	}
	if err = j.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err = j.TerminalSnapshot(ctx, r.ID, "foreign", r.WorkspaceID, r.ChatID, r.TeamID); err == nil {
		t.Fatal("foreign snapshot accepted")
	}
	if _, err = j.TerminalSnapshot(ctx, r.ID, r.UserID, r.WorkspaceID, r.ChatID, r.TeamID); err != nil {
		t.Fatal(err)
	}
	db.offline.Store(true)
	if _, err = j.TerminalSnapshot(ctx, r.ID, r.UserID, r.WorkspaceID, r.ChatID, r.TeamID); err == nil {
		t.Fatal("offline snapshot")
	}
	db.offline.Store(false)
	j.Spool, err = usage.NewSpool(testredis.Options(t), usage.ID("test_"))
	if err != nil {
		t.Fatal(err)
	}
	next := r
	next.ID = usage.ID("cmpl_")
	nextClaim, err := j.Accept(ctx, next)
	if err != nil {
		t.Fatal(err)
	}
	nextTerminal := terminalFixture(next, nextClaim)
	j.Spool.Close()
	if err = j.Finish(ctx, nextTerminal); err != nil {
		t.Fatal("database durable terminal should survive spool failure", err)
	}
	if _, err = j.Accept(ctx, Record{ID: usage.ID("cmpl_")}); err == nil {
		t.Fatal("unavailable spool acceptance")
	}
}

func TestSeparateNodeSpoolsKeepOneCanonicalTerminalAndReconcileLateCost(t *testing.T) {
	pool, a, r := journalFixture(t)
	ctx := context.Background()
	dbA := &journalDB{DB: pool}
	a.DB = dbA
	spoolB, err := usage.NewSpool(testredis.Options(t), usage.ID("test_"))
	if err != nil {
		t.Fatal(err)
	}
	defer spoolB.Close()
	b := &Journal{DB: pool, Spool: spoolB}
	claim, err := a.Accept(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	scope := usage.Scope{UserID: r.UserID, WorkspaceID: r.WorkspaceID, ChatID: r.ChatID, OriginType: "turn", OriginID: r.ID, Purpose: "orchestrator", ClaimToken: claim.Token, ClaimFence: claim.Fence}
	recorder := usage.NewDurableRecorder(dbA, a.Spool)
	intent, err := usage.Prepare(usage.WithScope(ctx, scope), recorder, "openrouter", "fixture", "model", "")
	if err != nil {
		t.Fatal(err)
	}
	dbA.offline.Store(true)
	amount := "0.120000000000"
	if err = usage.Complete(ctx, recorder, intent, usage.Observation{Status: "completed", Cost: &amount, Currency: "USD"}); err != nil {
		t.Fatal(err)
	}
	if err = a.Finish(ctx, terminalFixture(r, claim)); !errors.Is(err, ErrTurnPending) {
		t.Fatal("node-local evidence must not authorize emitted terminal", err)
	}
	_, err = pool.Exec(ctx, `UPDATE execution_turn_journal SET lease_expires_at=clock_timestamp()-interval '1 second' WHERE turn_id=$1`, r.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err = b.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	before, err := b.TerminalSnapshot(ctx, r.ID, r.UserID, r.WorkspaceID, r.ChatID, r.TeamID)
	if err != nil {
		t.Fatal(err)
	}
	var status string
	if err = pool.QueryRow(ctx, `SELECT status FROM execution_turn_journal WHERE turn_id=$1`, r.ID).Scan(&status); err != nil || status != "failed" {
		t.Fatal(status, err)
	}
	dbA.offline.Store(false)
	if err = a.Recover(ctx); !errors.Is(err, ErrTurnClaim) {
		t.Fatal("stale local success must lose", err)
	}
	if err = recorder.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	after, err := a.TerminalSnapshot(ctx, r.ID, r.UserID, r.WorkspaceID, r.ChatID, r.TeamID)
	if err != nil || string(before) != string(after) {
		t.Fatal("canonical snapshot changed", err)
	}
	summary, err := recorder.Summary(ctx, scope)
	if err != nil || summary.Status != "complete" || summary.Totals[0].Amount != amount {
		t.Fatal(summary, err)
	}
}
func TestSeparateNodeTerminalRecoveryRaceIsCanonical(t *testing.T) {
	pool, a, r := journalFixture(t)
	ctx := context.Background()
	spoolB, err := usage.NewSpool(testredis.Options(t), usage.ID("test_"))
	if err != nil {
		t.Fatal(err)
	}
	defer spoolB.Close()
	b := &Journal{DB: pool, Spool: spoolB}
	claim, err := a.Accept(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	if err = a.Spool.Put(ctx, "turn_"+r.ID, terminalFixture(r, claim)); err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `UPDATE execution_turn_journal SET lease_expires_at=clock_timestamp()-interval '1 second' WHERE turn_id=$1`, r.ID)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 2)
	go func() { done <- a.Recover(ctx) }()
	go func() { done <- b.Recover(ctx) }()
	for n := 0; n < 2; n++ {
		err = <-done
		if err != nil && !errors.Is(err, ErrTurnClaim) {
			t.Fatal(err)
		}
	}
	first, err := a.TerminalSnapshot(ctx, r.ID, r.UserID, r.WorkspaceID, r.ChatID, r.TeamID)
	if err != nil {
		t.Fatal(err)
	}
	second, err := b.TerminalSnapshot(ctx, r.ID, r.UserID, r.WorkspaceID, r.ChatID, r.TeamID)
	if err != nil || string(first) != string(second) {
		t.Fatal("replicas disagree", err)
	}
	if err = a.Recover(ctx); err != nil && !errors.Is(err, ErrTurnClaim) {
		t.Fatal(err)
	}
	last, err := b.TerminalSnapshot(ctx, r.ID, r.UserID, r.WorkspaceID, r.ChatID, r.TeamID)
	if err != nil || string(first) != string(last) {
		t.Fatal("terminal changed after replay", err)
	}
}
