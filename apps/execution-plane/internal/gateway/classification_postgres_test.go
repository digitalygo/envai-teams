package gateway

import (
	"context"
	"os"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/decisions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"github.com/jackc/pgx/v5/pgxpool"
)

type classificationPGTarget struct{ workspaceID string }

func (f classificationPGTarget) ResolveChatTarget(context.Context, string, string) (auth.ChatTarget, error) {
	return auth.ChatTarget{WorkspaceID: f.workspaceID}, nil
}

type classificationPGProvider struct {
	recorder *usage.PGRecorder
	calls    int
}

func (p *classificationPGProvider) Decide(ctx context.Context, request decisions.Request) (decisions.Response, error) {
	intent, err := usage.Prepare(ctx, p.recorder, "fixture", "fixture", decisions.Model, request.LogicalID)
	if err != nil {
		return decisions.Response{}, err
	}
	p.calls++
	zero := "0.000000000000"
	if err = usage.Complete(ctx, p.recorder, intent, usage.Observation{Status: "completed", Model: decisions.Model, Cost: &zero, Currency: "USD"}); err != nil {
		return decisions.Response{}, err
	}
	return decisions.Response{Model: decisions.Model, InvocationID: intent.ID, Answers: map[string]decisions.Answer{"blocked": {Type: "choice", Choice: "NOT BLOCKED", Probabilities: map[string]float64{"BLOCKED": 0, "NOT BLOCKED": 1}}}}, nil
}
func TestPGPhaseClassificationSchemaAdmissionAndDeduplication(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL required for migrated PostgreSQL schema")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	userID, workspaceID := usage.ID("usr_"), usage.ID("wsp_")
	if _, err = pool.Exec(ctx, `INSERT INTO users(id,name,email,password) VALUES($1,'fixture',$2,'fixture-not-a-login')`, userID, userID+"@example.test"); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `INSERT INTO workspaces(id,user_id,name) VALUES($1,$2,'fixture')`, workspaceID, userID); err != nil {
		t.Fatal(err)
	}
	recorder := &usage.PGRecorder{DB: pool}
	provider := &classificationPGProvider{recorder: recorder}
	api := &api{authDB: classificationPGTarget{workspaceID}, classifier: &phaseClassifier{db: pool, reporter: recorder, provider: provider}}
	response := serveClassification(api, classificationBody, userID)
	if response.Code != 200 {
		t.Fatal(response.Code, response.Body.String())
	}
	if repeated := serveClassification(api, classificationBody, userID); repeated.Code != 409 {
		t.Fatal(repeated.Code, repeated.Body.String())
	}
	if provider.calls != 1 {
		t.Fatal(provider.calls)
	}
	var scopeID, invocationID string
	var count int
	if err = pool.QueryRow(ctx, `SELECT origin_id FROM ai_usage_scopes WHERE user_id=$1 AND origin_type='classification'`, userID).Scan(&scopeID); err != nil {
		t.Fatal(err)
	}
	if err = pool.QueryRow(ctx, `SELECT origin_id FROM ai_invocations WHERE user_id=$1 AND origin_type='classification'`, userID).Scan(&invocationID); err != nil {
		t.Fatal(err)
	}
	if scopeID != invocationID || len(scopeID) != 40 {
		t.Fatal(scopeID, invocationID)
	}
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM ai_invocations WHERE user_id=$1`, userID).Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
}
