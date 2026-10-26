package completions

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/protocol"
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
	r := Record{ID: usage.ID("cmpl_"), ProjectID: usage.ID("prj_"), APIKeyID: usage.ID("key_"), WorkspaceID: usage.ID("wsp_"), ChatID: usage.ID("cht_"), TeamID: usage.ID("team_"), StartedAt: time.Now().UTC(), Status: StatusRunning, CostUnknown: true}
	company := usage.ID("com_")
	keySigningID := usage.ID("sig_")
	agent := usage.ID("agt_")
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO companies(id,name,created_at,updated_at)VALUES($1,'fixture',clock_timestamp(),clock_timestamp())`, []any{company}},
		{`INSERT INTO projects(id,company_id,name,created_at,updated_at)VALUES($1,$2,'fixture',clock_timestamp(),clock_timestamp())`, []any{r.ProjectID, company}},
		{`INSERT INTO api_keys(id,project_id,name,token_hash,kid,created_at,updated_at)VALUES($1,$2,'fixture',repeat('a',64),$3,clock_timestamp(),clock_timestamp())`, []any{r.APIKeyID, r.ProjectID, keySigningID}},
		{`INSERT INTO workspaces(id,project_id,name)VALUES($1,$2,'test')`, []any{r.WorkspaceID, r.ProjectID}},
		{`INSERT INTO agent_definitions(id,project_id,name,system_prompt,mode)VALUES($1,$2,'test','test','orchestrator')`, []any{agent, r.ProjectID}},
		{`INSERT INTO teams(id,project_id,name,orchestrator_id)VALUES($1,$2,'test',$3)`, []any{r.TeamID, r.ProjectID, agent}},
		{`INSERT INTO chats(id,workspace_id,project_id,team_id)VALUES($1,$2,$3,$4)`, []any{r.ChatID, r.WorkspaceID, r.ProjectID, r.TeamID}},
	} {
		if _, err = pool.Exec(ctx, q.sql, q.args...); err != nil {
			t.Fatal(err)
		}
	}
	spool, err := usage.NewSpool(testredis.Options(t), usage.ID("test_"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(spool.Close)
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
func TestJournalAtomicAcceptanceTerminalAndCrossProject(t *testing.T) {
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
	foreign.ProjectID = usage.ID("prj_")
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
	scope := usage.Scope{ProjectID: r.ProjectID, APIKeyID: r.APIKeyID, WorkspaceID: r.WorkspaceID, ChatID: r.ChatID, OriginType: "turn", OriginID: r.ID, Purpose: "title", ClaimToken: claim.Token, ClaimFence: claim.Fence}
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
	if _, err = j.TerminalSnapshot(ctx, r.ID, r.ProjectID, r.APIKeyID, r.WorkspaceID, r.ChatID, r.TeamID); err == nil {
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
	if _, err = j.TerminalSnapshot(ctx, r.ID, "foreign", r.APIKeyID, r.WorkspaceID, r.ChatID, r.TeamID); err == nil {
		t.Fatal("foreign snapshot accepted")
	}
	if _, err = j.TerminalSnapshot(ctx, r.ID, r.ProjectID, r.APIKeyID, r.WorkspaceID, r.ChatID, r.TeamID); err != nil {
		t.Fatal(err)
	}
	db.offline.Store(true)
	if _, err = j.TerminalSnapshot(ctx, r.ID, r.ProjectID, r.APIKeyID, r.WorkspaceID, r.ChatID, r.TeamID); err == nil {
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
	scope := usage.Scope{ProjectID: r.ProjectID, APIKeyID: r.APIKeyID, WorkspaceID: r.WorkspaceID, ChatID: r.ChatID, OriginType: "turn", OriginID: r.ID, Purpose: "orchestrator", ClaimToken: claim.Token, ClaimFence: claim.Fence}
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
	before, err := b.TerminalSnapshot(ctx, r.ID, r.ProjectID, r.APIKeyID, r.WorkspaceID, r.ChatID, r.TeamID)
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
	after, err := a.TerminalSnapshot(ctx, r.ID, r.ProjectID, r.APIKeyID, r.WorkspaceID, r.ChatID, r.TeamID)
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
	first, err := a.TerminalSnapshot(ctx, r.ID, r.ProjectID, r.APIKeyID, r.WorkspaceID, r.ChatID, r.TeamID)
	if err != nil {
		t.Fatal(err)
	}
	second, err := b.TerminalSnapshot(ctx, r.ID, r.ProjectID, r.APIKeyID, r.WorkspaceID, r.ChatID, r.TeamID)
	if err != nil || string(first) != string(second) {
		t.Fatal("replicas disagree", err)
	}
	if err = a.Recover(ctx); err != nil && !errors.Is(err, ErrTurnClaim) {
		t.Fatal(err)
	}
	last, err := b.TerminalSnapshot(ctx, r.ID, r.ProjectID, r.APIKeyID, r.WorkspaceID, r.ChatID, r.TeamID)
	if err != nil || string(first) != string(last) {
		t.Fatal("terminal changed after replay", err)
	}
}

func TestPGJournalRecoverSkipsLegacyAndForeignRecords(t *testing.T) {
	pool, j, r := journalFixture(t)
	ctx := context.Background()
	defer func() {
		for _, query := range []string{
			`DELETE FROM execution_turn_journal WHERE project_id=$1`,
			`DELETE FROM ai_usage_scopes WHERE project_id=$1`,
			`DELETE FROM completions WHERE project_id=$1`,
			`DELETE FROM chats WHERE project_id=$1`,
		} {
			if _, err := pool.Exec(ctx, query, r.ProjectID); err != nil {
				t.Errorf("journal sweep: %v", err)
			}
		}
	}()
	if _, err := j.Accept(ctx, r); err != nil {
		t.Fatal(err)
	}
	legacy := r
	legacy.ID = usage.ID("cmpl_")
	legacy.ChatID = usage.ID("cht_")
	if _, err := pool.Exec(ctx, `INSERT INTO chats(id,workspace_id,project_id,team_id)VALUES($1,$2,$3,$4)`, legacy.ChatID, legacy.WorkspaceID, legacy.ProjectID, legacy.TeamID); err != nil {
		t.Fatal(err)
	}
	legacyPayload := `{"ID":"` + legacy.ID + `","WorkspaceID":"` + legacy.WorkspaceID + `","ChatID":"` + legacy.ChatID + `","TeamID":"` + legacy.TeamID + `","StartedAt":"2026-01-01T00:00:00Z","Status":"running","CostUnknown":true}`
	foreign := r
	foreign.ID = usage.ID("cmpl_")
	foreign.ChatID = usage.ID("cht_")
	if _, err := pool.Exec(ctx, `INSERT INTO chats(id,workspace_id,project_id,team_id)VALUES($1,$2,$3,$4)`, foreign.ChatID, foreign.WorkspaceID, foreign.ProjectID, foreign.TeamID); err != nil {
		t.Fatal(err)
	}
	foreignPayload := mustJSON(Record{ID: foreign.ID, ProjectID: usage.ID("prj_"), APIKeyID: usage.ID("key_"), WorkspaceID: foreign.WorkspaceID, ChatID: foreign.ChatID, TeamID: foreign.TeamID, StartedAt: time.Now().UTC(), Status: StatusRunning, CostUnknown: true})
	foreignKey := r
	foreignKey.ID = usage.ID("cmpl_")
	foreignKey.ChatID = usage.ID("cht_")
	if _, err := pool.Exec(ctx, `INSERT INTO chats(id,workspace_id,project_id,team_id)VALUES($1,$2,$3,$4)`, foreignKey.ChatID, foreignKey.WorkspaceID, foreignKey.ProjectID, foreignKey.TeamID); err != nil {
		t.Fatal(err)
	}
	foreignKeyPayload := mustJSON(Record{ID: foreignKey.ID, ProjectID: foreignKey.ProjectID, APIKeyID: usage.ID("key_"), WorkspaceID: foreignKey.WorkspaceID, ChatID: foreignKey.ChatID, TeamID: foreignKey.TeamID, StartedAt: time.Now().UTC(), Status: StatusRunning, CostUnknown: true})
	admittedLegacy := r
	admittedLegacy.ID = usage.ID("cmpl_")
	admittedLegacy.ChatID = usage.ID("cht_")
	if _, err := pool.Exec(ctx, `INSERT INTO chats(id,workspace_id,project_id,team_id)VALUES($1,$2,$3,$4)`, admittedLegacy.ChatID, admittedLegacy.WorkspaceID, admittedLegacy.ProjectID, admittedLegacy.TeamID); err != nil {
		t.Fatal(err)
	}
	if _, err := j.Accept(ctx, admittedLegacy); err != nil {
		t.Fatal(err)
	}
	var err error
	admittedLegacyPayload := mustJSON(Record{ID: admittedLegacy.ID, ProjectID: admittedLegacy.ProjectID, APIKeyID: admittedLegacy.APIKeyID, WorkspaceID: admittedLegacy.WorkspaceID, ChatID: admittedLegacy.ChatID, TeamID: admittedLegacy.TeamID, StartedAt: time.Now().UTC(), Status: StatusRunning, CostUnknown: true})
	if _, err = pool.Exec(ctx, `UPDATE execution_turn_journal SET completion_payload=$2 WHERE turn_id=$1`, admittedLegacy.ID, admittedLegacyPayload); err != nil {
		t.Fatal(err)
	}
	for _, row := range []struct {
		id      string
		chatID  string
		payload []byte
	}{
		{legacy.ID, legacy.ChatID, []byte(legacyPayload)},
		{foreign.ID, foreign.ChatID, foreignPayload},
		{foreignKey.ID, foreignKey.ChatID, foreignKeyPayload},
	} {
		if _, err = pool.Exec(ctx, `INSERT INTO execution_turn_journal(turn_id,chat_id,project_id,api_key_id,workspace_id,team_id,claim_token,fence,lease_expires_at,status,started_at,completion_payload,created_at,updated_at)VALUES($1,$2,$3,$4,$5,$6,'claim_fixture',4,clock_timestamp()-interval '1 second','running',clock_timestamp(),$7,clock_timestamp(),clock_timestamp())`, row.id, row.chatID, r.ProjectID, r.APIKeyID, r.WorkspaceID, r.TeamID, row.payload); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = pool.Exec(ctx, `UPDATE execution_turn_journal SET lease_expires_at=clock_timestamp()-interval '1 second' WHERE project_id=$1`, r.ProjectID); err != nil {
		t.Fatal(err)
	}
	err = j.Recover(ctx)
	if err == nil || !strings.Contains(err.Error(), legacy.ID) || !strings.Contains(err.Error(), "provenance") || !strings.Contains(err.Error(), foreignKey.ID) {
		t.Fatalf("observable provenance error missing: %v", err)
	}
	var recovered string
	if err = pool.QueryRow(ctx, `SELECT error_code FROM execution_turn_journal WHERE turn_id=$1`, r.ID).Scan(&recovered); err != nil || recovered != "owner_lease_expired" {
		t.Fatalf("valid turn not recovered: %s %v", recovered, err)
	}
	var admittedKey string
	if err = pool.QueryRow(ctx, `SELECT api_key_id FROM completions WHERE id=$1`, admittedLegacy.ID).Scan(&admittedKey); err != nil || admittedKey != r.APIKeyID {
		t.Fatalf("admitted legacy turn did not recover with the admission key: %s %v", admittedKey, err)
	}
	var admittedStatus string
	if err = pool.QueryRow(ctx, `SELECT error_code FROM execution_turn_journal WHERE turn_id=$1`, admittedLegacy.ID).Scan(&admittedStatus); err != nil || admittedStatus != "owner_lease_expired" {
		t.Fatalf("admitted legacy turn not recovered: %s %v", admittedStatus, err)
	}
	var admittedTerminal []byte
	if err = pool.QueryRow(ctx, `SELECT terminal_payload FROM execution_turn_journal WHERE turn_id=$1`, admittedLegacy.ID).Scan(&admittedTerminal); err != nil {
		t.Fatal(err)
	}
	var recoveredProtocol struct {
		AcceptedProtocolVersion int `json:"accepted_protocol_version"`
	}
	if err = json.Unmarshal(admittedTerminal, &recoveredProtocol); err != nil || recoveredProtocol.AcceptedProtocolVersion != protocol.Legacy {
		t.Fatalf("legacy protocol version was not preserved during recovery: %d %v", recoveredProtocol.AcceptedProtocolVersion, err)
	}
	var stale int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM execution_turn_journal WHERE turn_id IN ($1,$2,$3) AND status='running' AND error_code IS NULL`, legacy.ID, foreign.ID, foreignKey.ID).Scan(&stale); err != nil || stale != 3 {
		t.Fatalf("invalid records were mutated: %d %v", stale, err)
	}
	var costUnknown bool
	if err = pool.QueryRow(ctx, `SELECT cost_usd IS NULL FROM completions WHERE id=$1`, r.ID).Scan(&costUnknown); err != nil || !costUnknown {
		t.Fatalf("recovered paid metadata changed: %v", err)
	}
}

func TestPGJournalRecoverSkipsMissingAPIKeyRecordAndRecoversValidTurn(t *testing.T) {
	pool, j, r := journalFixture(t)
	ctx := context.Background()
	defer func() {
		for _, query := range []string{
			`DELETE FROM execution_turn_journal WHERE project_id=$1`,
			`DELETE FROM ai_usage_scopes WHERE project_id=$1`,
			`DELETE FROM completions WHERE project_id=$1`,
			`DELETE FROM chats WHERE project_id=$1`,
		} {
			if _, err := pool.Exec(ctx, query, r.ProjectID); err != nil {
				t.Errorf("journal sweep: %v", err)
			}
		}
	}()
	if _, err := j.Accept(ctx, r); err != nil {
		t.Fatal(err)
	}
	missingKey := r
	missingKey.ID = usage.ID("cmpl_")
	missingKey.ChatID = usage.ID("cht_")
	if _, err := pool.Exec(ctx, `INSERT INTO chats(id,workspace_id,project_id,team_id)VALUES($1,$2,$3,$4)`, missingKey.ChatID, missingKey.WorkspaceID, missingKey.ProjectID, missingKey.TeamID); err != nil {
		t.Fatal(err)
	}
	missingKeyPayload := mustJSON(Record{ID: missingKey.ID, ProjectID: missingKey.ProjectID, WorkspaceID: missingKey.WorkspaceID, ChatID: missingKey.ChatID, TeamID: missingKey.TeamID, StartedAt: missingKey.StartedAt, Status: StatusRunning, CostUnknown: true})
	if _, err := pool.Exec(ctx, `INSERT INTO execution_turn_journal(turn_id,chat_id,project_id,api_key_id,workspace_id,team_id,claim_token,fence,lease_expires_at,status,started_at,completion_payload,created_at,updated_at)VALUES($1,$2,$3,$4,$5,$6,'claim_missing_key',4,clock_timestamp()-interval '1 second','running',clock_timestamp(),$7,clock_timestamp(),clock_timestamp())`, missingKey.ID, missingKey.ChatID, missingKey.ProjectID, missingKey.APIKeyID, missingKey.WorkspaceID, missingKey.TeamID, missingKeyPayload); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE execution_turn_journal SET lease_expires_at=clock_timestamp()-interval '1 second' WHERE project_id=$1`, r.ProjectID); err != nil {
		t.Fatal(err)
	}
	if err := j.Recover(ctx); err == nil || !strings.Contains(err.Error(), missingKey.ID) || !strings.Contains(err.Error(), "provenance") {
		t.Fatalf("missing api key provenance was not reported: %v", err)
	}
	var recovered string
	if err := pool.QueryRow(ctx, `SELECT error_code FROM execution_turn_journal WHERE turn_id=$1`, r.ID).Scan(&recovered); err != nil || recovered != "owner_lease_expired" {
		t.Fatalf("valid turn was not recovered: %s %v", recovered, err)
	}
	var status string
	var errorCodeNull bool
	var payloadUnchanged bool
	if err := pool.QueryRow(ctx, `SELECT status,error_code IS NULL,completion_payload=$2::jsonb FROM execution_turn_journal WHERE turn_id=$1`, missingKey.ID, missingKeyPayload).Scan(&status, &errorCodeNull, &payloadUnchanged); err != nil || status != "running" || !errorCodeNull || !payloadUnchanged {
		t.Fatalf("missing-key journal row changed during recovery: status=%s error_code_null=%t payload_unchanged=%t err=%v", status, errorCodeNull, payloadUnchanged, err)
	}
	var costUnknown bool
	if err := pool.QueryRow(ctx, `SELECT cost_usd IS NULL FROM completions WHERE id=$1`, r.ID).Scan(&costUnknown); err != nil || !costUnknown {
		t.Fatalf("recovered paid metadata changed: %v", err)
	}
}
