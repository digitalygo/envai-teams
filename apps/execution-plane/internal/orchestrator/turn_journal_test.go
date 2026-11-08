package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/completions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/testredis"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"github.com/jackc/pgx/v5/pgxpool"
)

func journalRuntimeFixture(t *testing.T) (*pgxpool.Pool, *Runtime, CompletionRequest) {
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
	req := CompletionRequest{ProjectID: usage.ID("prj_"), APIKeyID: usage.ID("key_"), WorkspaceID: usage.ID("wsp_"), ChatID: usage.ID("cht_"), TeamID: usage.ID("team_"), CompletionID: usage.ID("cmpl_"), Messages: []Message{testUser("private prompt must never enter usage metadata")}}
	companyID, signingKeyID := usage.ID("com_"), usage.ID("sig_")
	agent := usage.ID("agt_")
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO companies(id,name,created_at,updated_at)VALUES($1,'fixture',clock_timestamp(),clock_timestamp())`, []any{companyID}},
		{`INSERT INTO projects(id,company_id,name,created_at,updated_at)VALUES($1,$2,'fixture',clock_timestamp(),clock_timestamp())`, []any{req.ProjectID, companyID}},
		{`INSERT INTO api_keys(id,project_id,name,token_hash,kid,created_at,updated_at)VALUES($1,$2,'fixture',repeat('a',64),$3,clock_timestamp(),clock_timestamp())`, []any{req.APIKeyID, req.ProjectID, signingKeyID}},
		{`INSERT INTO workspaces(id,project_id,name)VALUES($1,$2,'test')`, []any{req.WorkspaceID, req.ProjectID}},
		{`INSERT INTO agent_definitions(id,project_id,name,system_prompt,mode)VALUES($1,$2,'test','private system content','orchestrator')`, []any{agent, req.ProjectID}},
		{`INSERT INTO teams(id,project_id,name,orchestrator_id)VALUES($1,$2,'test',$3)`, []any{req.TeamID, req.ProjectID, agent}},
		{`INSERT INTO chats(id,workspace_id,project_id,team_id)VALUES($1,$2,$3,$4)`, []any{req.ChatID, req.WorkspaceID, req.ProjectID, req.TeamID}},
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
	rec := usage.NewDurableRecorder(pool, spool)
	team := testTeam(nil)
	team.ID = req.TeamID
	team.Orchestrator.ID = agent
	provider := newFakeProvider([]providerHandler{func(ctx context.Context, _ providerCall) (ProviderResponse, error) {
		i, err := usage.Prepare(ctx, rec, "openrouter", "fixture", "fixture/model", "")
		if err != nil {
			return ProviderResponse{}, err
		}
		amount := "0.020000000000"
		err = usage.Complete(ctx, rec, i, usage.Observation{Status: "completed", Cost: &amount, Currency: "USD"})
		return ProviderResponse{Message: AssistantMessage{Role: "assistant", Content: "private generated response"}, CostUSD: 0.02}, err
	}}, nil)
	rt := newTestRuntime(&fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "fixture/model"}}, provider)
	rt.SetUsageReporter(rec)
	rt.SetJournal(&completions.Journal{DB: pool, Spool: spool})
	return pool, rt, req
}
func TestRuntimeDurableTerminalIdentityAndMetadataOnly(t *testing.T) {
	pool, rt, req := journalRuntimeFixture(t)
	ctx := context.Background()
	buf := &EventBuffer{}
	done, err := rt.ExecuteTurn(ctx, req, buf)
	if err != nil || done.Status != StatusSucceeded || done.CostUnknown || done.CostUSD != 0.02 {
		t.Fatal(done, err)
	}
	terminal := eventsOfType(buf.Events(), EventTurnCompleted)
	if len(terminal) != 1 {
		t.Fatal(terminal)
	}
	var raw []byte
	var status string
	if err = pool.QueryRow(ctx, `SELECT terminal_payload,status FROM execution_turn_journal WHERE turn_id=$1`, done.ID).Scan(&raw, &status); err != nil || status != "completed" {
		t.Fatal(status, err)
	}
	var snapshot map[string]any
	if err = json.Unmarshal(raw, &snapshot); err != nil {
		t.Fatal(err)
	}
	if snapshot["event_id"] != terminal[0].ID || snapshot["event_type"] != EventTurnCompleted {
		t.Fatal(snapshot)
	}
	if strings.Contains(string(raw), "private") {
		t.Fatal("content leaked into journal", string(raw))
	}
	var metadata []byte
	if err = pool.QueryRow(ctx, `SELECT completion_payload FROM execution_turn_journal WHERE turn_id=$1`, done.ID).Scan(&metadata); err != nil || strings.Contains(string(metadata), "private") {
		t.Fatal(string(metadata), err)
	}
	if err = rt.journal.Recover(ctx); err != nil {
		t.Fatal(err)
	}
}
func TestRuntimeAcceptFailsClosedAndRejectsMismatchedClaim(t *testing.T) {
	_, rt, req := journalRuntimeFixture(t)
	ctx := context.Background()
	foreign := req
	foreign.ProjectID = "prj_foreign"
	if _, err := rt.ExecuteTurn(ctx, foreign, &EventBuffer{}); !errors.Is(err, completions.ErrTurnClaim) {
		t.Fatal(err)
	}
	claim, err := rt.AcceptTurn(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	req.Claim = claim
	req.CompletionID = usage.ID("cmpl_")
	if _, err = rt.ExecuteTurn(ctx, req, &EventBuffer{}); !errors.Is(err, completions.ErrTurnClaim) {
		t.Fatal(err)
	}
}
func TestRuntimeRenewsAndCancelsOnLostJournalLease(t *testing.T) {
	pool, rt, req := journalRuntimeFixture(t)
	ctx := context.Background()
	rt.journalInterval = 5 * time.Millisecond
	rt.finalizationGrace = 10 * time.Millisecond
	called := make(chan struct{})
	rt.provider = newFakeProvider([]providerHandler{func(ctx context.Context, _ providerCall) (ProviderResponse, error) {
		close(called)
		<-ctx.Done()
		return ProviderResponse{}, ctx.Err()
	}}, nil)
	done := make(chan struct{})
	go func() { defer close(done); _, _ = rt.ExecuteTurn(ctx, req, &EventBuffer{}) }()
	<-called
	time.Sleep(25 * time.Millisecond)
	_, err := pool.Exec(ctx, `UPDATE execution_turn_journal SET lease_expires_at=clock_timestamp()-interval '1 second' WHERE turn_id=$1`, req.CompletionID)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("lost claim did not stop turn")
	}
}
