package gateway

import (
	"context"
	"github.com/go-chi/chi/v5"
	"net/http/httptest"
	"os"
	"strings"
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
	projectID, workspaceID := usage.ID("prj_"), usage.ID("wsp_")
	companyID := usage.ID("com_")
	keyID, chatID, agentID, teamID := usage.ID("key_"), usage.ID("cht_"), usage.ID("agt_"), usage.ID("team_")
	for _, query := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO companies(id,name,created_at,updated_at) VALUES($1,'fixture',clock_timestamp(),clock_timestamp())`, []any{companyID}},
		{`INSERT INTO projects(id,company_id,name,created_at,updated_at) VALUES($1,$2,'fixture',clock_timestamp(),clock_timestamp())`, []any{projectID, companyID}},
		{`INSERT INTO workspaces(id,project_id,name) VALUES($1,$2,'fixture')`, []any{workspaceID, projectID}},
		{`INSERT INTO api_keys(id,project_id,name,token_hash,kid,created_at,updated_at) VALUES($1,$2,'fixture',repeat('a',64),$3,clock_timestamp(),clock_timestamp())`, []any{keyID, projectID, usage.ID("sig_")}},
		{`INSERT INTO agent_definitions(id,project_id,name,system_prompt,mode,created_at,updated_at) VALUES($1,$2,'fixture','fixture','orchestrator',clock_timestamp(),clock_timestamp())`, []any{agentID, projectID}},
		{`INSERT INTO teams(id,project_id,name,orchestrator_id,created_at,updated_at) VALUES($1,$2,'fixture',$3,clock_timestamp(),clock_timestamp())`, []any{teamID, projectID, agentID}},
		{`INSERT INTO chats(id,workspace_id,project_id,team_id,created_at,updated_at) VALUES($1,$2,$3,$4,clock_timestamp(),clock_timestamp())`, []any{chatID, workspaceID, projectID, teamID}},
	} {
		if _, err = pool.Exec(ctx, query.sql, query.args...); err != nil {
			t.Fatal(err)
		}
	}
	recorder := &usage.PGRecorder{DB: pool}
	provider := &classificationPGProvider{recorder: recorder}
	api := &api{authDB: classificationPGTarget{workspaceID}, classifier: &phaseClassifier{db: pool, reporter: recorder, provider: provider}}
	serve := func() *httptest.ResponseRecorder {
		router := chi.NewRouter()
		router.Post("/api/v1/atp/v3/chats/{chat_id}/classify-phase", api.classifyPhase)
		req := v3TestRequest("POST", "/api/v1/atp/v3/chats/"+chatID+"/classify-phase", strings.NewReader(classificationBody))
		req = req.WithContext(auth.WithIdentity(req.Context(), auth.Identity{ProjectID: projectID, KeyID: keyID}))
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		return response
	}
	response := serve()
	if response.Code != 200 {
		t.Fatal(response.Code, response.Body.String())
	}
	if repeated := serve(); repeated.Code != 409 {
		t.Fatal(repeated.Code, repeated.Body.String())
	}
	if provider.calls != 1 {
		t.Fatal(provider.calls)
	}
	var scopeID, invocationID, storedKey string
	var count int
	if err = pool.QueryRow(ctx, `SELECT origin_id,api_key_id FROM ai_usage_scopes WHERE project_id=$1 AND origin_type='classification'`, projectID).Scan(&scopeID, &storedKey); err != nil {
		t.Fatal(err)
	}
	if err = pool.QueryRow(ctx, `SELECT origin_id FROM ai_invocations WHERE project_id=$1 AND origin_type='classification'`, projectID).Scan(&invocationID); err != nil {
		t.Fatal(err)
	}
	if scopeID != invocationID || len(scopeID) != 40 || storedKey != keyID {
		t.Fatal(scopeID, invocationID)
	}
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM ai_invocations WHERE project_id=$1`, projectID).Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
}
