package usage

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func usageDB(t *testing.T) (*pgxpool.Pool, Scope) {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL required for PostgreSQL ledger integration")
	}
	pool, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	scope := Scope{ProjectID: ID("prj_"), APIKeyID: ID("key_"), WorkspaceID: ID("wsp_"), OriginType: "turn", OriginID: ID("cmpl_"), ChatID: ID("cht_"), Purpose: "title"}
	companyID, signingKeyID, agentID, teamID := ID("com_"), ID("sig_"), ID("agt_"), ID("team_")
	for _, query := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO companies(id,name,created_at,updated_at)VALUES($1,'fixture',clock_timestamp(),clock_timestamp())`, []any{companyID}},
		{`INSERT INTO projects(id,company_id,name,created_at,updated_at)VALUES($1,$2,'fixture',clock_timestamp(),clock_timestamp())`, []any{scope.ProjectID, companyID}},
		{`INSERT INTO api_keys(id,project_id,name,token_hash,kid,created_at,updated_at)VALUES($1,$2,'fixture',repeat('a',64),$3,clock_timestamp(),clock_timestamp())`, []any{scope.APIKeyID, scope.ProjectID, signingKeyID}},
		{`INSERT INTO workspaces(id,project_id,name)VALUES($1,$2,'fixture')`, []any{scope.WorkspaceID, scope.ProjectID}},
		{`INSERT INTO agent_definitions(id,project_id,name,system_prompt,mode,created_at,updated_at)VALUES($1,$2,'fixture','fixture','orchestrator',clock_timestamp(),clock_timestamp())`, []any{agentID, scope.ProjectID}},
		{`INSERT INTO teams(id,project_id,name,orchestrator_id,created_at,updated_at)VALUES($1,$2,'fixture',$3,clock_timestamp(),clock_timestamp())`, []any{teamID, scope.ProjectID, agentID}},
		{`INSERT INTO chats(id,workspace_id,project_id,team_id,created_at,updated_at)VALUES($1,$2,$3,$4,clock_timestamp(),clock_timestamp())`, []any{scope.ChatID, scope.WorkspaceID, scope.ProjectID, teamID}},
	} {
		if _, err = pool.Exec(context.Background(), query.sql, query.args...); err != nil {
			t.Fatal(err)
		}
	}
	return pool, scope
}

func TestPGUsageDeduplicationScopeClosureAndPrecision(t *testing.T) {
	pool, scope := usageDB(t)
	ctx := WithScope(context.Background(), scope)
	recorder := &PGRecorder{DB: pool}
	intent, err := Prepare(ctx, recorder, "openrouter", "fixture", "model", "logical")
	if err != nil {
		t.Fatal(err)
	}
	if err = recorder.Begin(ctx, intent); err != nil {
		t.Fatal("intent replay", err)
	}
	if err = recorder.CloseScope(ctx, scope); err != nil {
		t.Fatal(err)
	}
	open, err := recorder.Summary(ctx, scope)
	if err != nil || open.ScopeStatus != "open" || open.Status != "pending" || open.InvocationCount != 1 || open.PendingInvocationCount != 1 {
		t.Fatalf("%+v %v", open, err)
	}
	if _, err = Prepare(ctx, recorder, "openrouter", "fixture", "model", ""); !errors.Is(err, ErrUntracked) {
		t.Fatalf("new call admitted after close requested: %v", err)
	}
	amount := "0.000000001230"
	observation := Observation{Status: "completed", RequestID: "provider-request", Model: "resolved-model", Cost: &amount, Currency: "USD", FinishedAt: time.Now().UTC()}
	var wait sync.WaitGroup
	errs := make(chan error, 12)
	for n := 0; n < 12; n++ {
		wait.Add(1)
		go func() { defer wait.Done(); errs <- recorder.Finish(ctx, intent, observation) }()
	}
	wait.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	result, err := recorder.Summary(ctx, scope)
	if err != nil || result.Status != "complete" || result.ScopeStatus != "closed" || result.InvocationCount != 1 || result.PendingInvocationCount != 0 || len(result.Totals) != 1 || result.Totals[0].Amount != amount {
		t.Fatalf("%+v %v", result, err)
	}
	var count int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM usage_cost_observations WHERE invocation_id=$1`, intent.ID).Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
	other := observation
	different := "1.000000000000"
	other.Cost = &different
	if err = recorder.Finish(ctx, intent, other); err == nil {
		t.Fatal("conflicting observation accepted")
	}
	forged := intent
	forged.Scope.ProjectID = "other"
	if err = recorder.Begin(ctx, forged); !errors.Is(err, ErrUntracked) {
		t.Fatal(err)
	}
}

func TestPGUsageMissingZeroAndReportedSupersedesCalculated(t *testing.T) {
	pool, scope := usageDB(t)
	ctx := WithScope(context.Background(), scope)
	recorder := &PGRecorder{DB: pool}
	first, err := Prepare(ctx, recorder, "openrouter", "fixture", "model", "")
	if err != nil {
		t.Fatal(err)
	}
	second, err := Prepare(ctx, recorder, "openrouter", "fixture", "model", "")
	if err != nil {
		t.Fatal(err)
	}
	zero := "0.000000000000"
	if err = Complete(ctx, recorder, first, Observation{Status: "failed", Cost: &zero, Currency: "USD"}); err != nil {
		t.Fatal(err)
	}
	if err = Complete(ctx, recorder, second, Observation{Status: "outcome_unknown"}); err != nil {
		t.Fatal(err)
	}
	if err = recorder.CloseScope(ctx, scope); err != nil {
		t.Fatal(err)
	}
	result, err := recorder.Summary(ctx, scope)
	if err != nil || result.Status != "pending" || result.ScopeStatus != "closed" || result.Totals != nil || result.PendingInvocationCount != 1 || len(result.PricedSubtotals) != 1 || result.PricedSubtotals[0].Amount != zero {
		t.Fatalf("%+v %v", result, err)
	}
	for _, entry := range []struct{ key, provenance, currency, amount string }{{"calculated", "tariff_calculated", "USD", "1.120000000000"}, {"reported", "provider_reported", "USD", "0.230000000000"}} {
		_, err = pool.Exec(ctx, `INSERT INTO usage_cost_observations(id,invocation_id,observation_key,payload_hash,provenance,currency,amount,units,formula,observed_at) VALUES($1,$2,$3,'fixture',$4,$5,$6,'{}','{}',clock_timestamp())`, ID("ucob_"), second.ID, entry.key, entry.provenance, entry.currency, entry.amount)
		if err != nil {
			t.Fatal(err)
		}
	}
	result, err = recorder.Summary(ctx, scope)
	if err != nil || result.Status != "complete" || result.Totals[0].Amount != "0.230000000000" || result.Basis != "reported" {
		t.Fatalf("%+v %v", result, err)
	}
}

func TestPGUsageOwnershipBindingAndEmptyScope(t *testing.T) {
	pool, scope := usageDB(t)
	recorder := &PGRecorder{DB: pool}
	ctx := context.Background()
	empty, err := recorder.Summary(ctx, scope)
	if err == nil || empty.Status != "pending" || empty.InvocationCount != 0 || empty.Totals != nil || empty.Basis != "none" {
		t.Fatal(empty, err)
	}
	intent, err := Prepare(WithScope(ctx, scope), recorder, "openrouter", "fixture", "model", "")
	if err != nil {
		t.Fatal(err)
	}
	forged := scope
	forged.ChatID = "another_chat"
	if _, err = Prepare(WithScope(ctx, forged), recorder, "openrouter", "fixture", "model", ""); !errors.Is(err, ErrUntracked) {
		t.Fatal(err)
	}
	forged = scope
	forged.ProjectID = "other_owner"
	if _, err = Prepare(WithScope(ctx, forged), recorder, "openrouter", "fixture", "model", ""); !errors.Is(err, ErrUntracked) {
		t.Fatal(err)
	}
	if err = recorder.Finish(ctx, intent, Observation{Status: "illegal"}); err == nil {
		t.Fatal("illegal status")
	}
}

func TestPGUsageNoCallCompletionKeepsProofWithoutCostObservation(t *testing.T) {
	pool, scope := usageDB(t)
	ctx := WithScope(context.Background(), scope)
	recorder := &PGRecorder{DB: pool}
	intent, err := Prepare(ctx, recorder, "sprites", "fixture", "sprite_session", "")
	if err != nil {
		t.Fatal(err)
	}
	observation := NoCallObservation()
	for n := 0; n < 3; n++ {
		if err = recorder.Finish(ctx, intent, observation); err != nil {
			t.Fatal(err)
		}
	}
	var status, errorCode string
	var providerRequestID *string
	if err = pool.QueryRow(ctx, `SELECT status,error_code,provider_request_id FROM ai_invocations WHERE id=$1`, intent.ID).Scan(&status, &errorCode, &providerRequestID); err != nil {
		t.Fatal(err)
	}
	if status != "cancelled" || errorCode != "provider_not_submitted" || providerRequestID != nil {
		t.Fatalf("invocation = %s/%s/%v, want the persisted PHP release proof", status, errorCode, providerRequestID)
	}
	var observations int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM usage_cost_observations WHERE invocation_id=$1`, intent.ID).Scan(&observations); err != nil || observations != 0 {
		t.Fatal(observations, err)
	}
	if err = recorder.Finish(ctx, intent, Observation{Status: "completed", Cost: pointerToString("0.003000000000"), Currency: "USD"}); err != nil {
		t.Fatal(err)
	}
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM usage_cost_observations WHERE invocation_id=$1`, intent.ID).Scan(&observations); err != nil || observations != 1 {
		t.Fatal(observations, err)
	}
	if err = recorder.Finish(ctx, intent, observation); !errors.Is(err, ErrNoCallConflict) {
		t.Fatalf("late no-call after an observed call = %v, want ErrNoCallConflict", err)
	}
	freeIntent, err := Prepare(ctx, recorder, "sprites", "fixture", "sprite_session", "")
	if err != nil {
		t.Fatal(err)
	}
	if err = recorder.Finish(ctx, freeIntent, NoCallObservation()); err != nil {
		t.Fatal(err)
	}
	if err = recorder.CloseScope(ctx, scope); err != nil {
		t.Fatal(err)
	}
	result, err := recorder.Summary(ctx, scope)
	if err != nil || result.Status != "complete" || result.ScopeStatus != "closed" || result.InvocationCount != 1 || result.Totals == nil || len(result.Totals) != 1 || result.Totals[0].Amount != "0.003000000000" || result.PendingInvocationCount != 0 {
		t.Fatalf("intermediate summary did not price exactly the observed call and exclude the no-call proof: %+v %v", result, err)
	}
	if _, err = Prepare(ctx, recorder, "sprites", "fixture", "sprite_session", ""); !errors.Is(err, ErrUntracked) {
		t.Fatalf("prepare after a closed scope = %v, want ErrUntracked", err)
	}
	if err = recorder.CloseScope(ctx, scope); err != nil {
		t.Fatal(err)
	}
	result, err = recorder.Summary(ctx, scope)
	if err != nil || result.Status != "complete" || result.Totals == nil || len(result.Totals) != 1 || result.Totals[0].Amount != "0.003000000000" || result.PendingInvocationCount != 0 {
		t.Fatalf("summary counted the no-call invocation as a priced or pending entry: %+v %v", result, err)
	}
}

func TestPGUsageBillingDenialDoesNotAffectProviderCosts(t *testing.T) {
	pool, scope := usageDB(t)
	ctx := WithScope(context.Background(), scope)
	recorder := &PGRecorder{DB: pool}

	denied, err := Prepare(ctx, recorder, "sprites", "fixture", "sprite_session", "")
	if err != nil {
		t.Fatal(err)
	}
	priced, err := Prepare(ctx, recorder, "openrouter", "fixture", "model", "")
	if err != nil {
		t.Fatal(err)
	}
	if err = recorder.CloseScope(ctx, scope); err != nil {
		t.Fatal(err)
	}
	observation := Observation{Status: "failed", ErrorCode: ErrorCodeBillingDenied, BillingDeniedBeforeSubmission: true, FinishedAt: time.Now().UTC()}
	for range 2 {
		if err = recorder.Finish(ctx, denied, observation); err != nil {
			t.Fatal(err)
		}
	}
	var status, code string
	var marked bool
	var count int
	if err = pool.QueryRow(ctx, `SELECT status,error_code,(metadata->'billing_denied_before_submission')::boolean,(SELECT count(*) FROM usage_cost_observations WHERE invocation_id=$1) FROM ai_invocations WHERE id=$1`, denied.ID).Scan(&status, &code, &marked, &count); err != nil || status != "failed" || code != ErrorCodeBillingDenied || !marked || count != 0 {
		t.Fatalf("durable failed audit status=%s code=%s marker=%t cost_rows=%d error=%v", status, code, marked, count, err)
	}

	amount := "0.001230000000"
	if err = Complete(ctx, recorder, priced, Observation{Status: "completed", RequestID: "req-provider", Cost: &amount, Currency: "USD"}); err != nil {
		t.Fatal(err)
	}
	result, err := recorder.Summary(ctx, scope)
	if err != nil || result.Status != "complete" || result.ScopeStatus != "closed" || result.InvocationCount != 1 || result.PendingInvocationCount != 0 || len(result.Totals) != 1 || result.Totals[0].Amount != amount {
		t.Fatalf("billing refusal affected provider cost summary: %+v error=%v", result, err)
	}
}

func pointerToString(value string) *string {
	return &value
}
