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
	scope := Scope{UserID: ID("usr_"), WorkspaceID: ID("wsp_"), OriginType: "turn", OriginID: ID("cmpl_"), ChatID: ID("cht_"), Purpose: "title"}
	_, err = pool.Exec(context.Background(), `INSERT INTO users (id,name,email,password) VALUES($1,'fixture',$2,'fixture-not-a-login');INSERT INTO workspaces(id,user_id,name) VALUES($3,$1,'fixture')`, scope.UserID, scope.UserID+"@example.test", scope.WorkspaceID)
	if err != nil {
		_, err = pool.Exec(context.Background(), `INSERT INTO users(id,name,email,password) VALUES($1,'fixture',$2,'fixture-not-a-login') ON CONFLICT DO NOTHING`, scope.UserID, scope.UserID+"@example.test")
		if err != nil {
			t.Fatal(err)
		}
		_, err = pool.Exec(context.Background(), `INSERT INTO workspaces(id,user_id,name) VALUES($1,$2,'fixture')`, scope.WorkspaceID, scope.UserID)
		if err != nil {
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
	forged.Scope.UserID = "other"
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
	forged.UserID = "other_owner"
	if _, err = Prepare(WithScope(ctx, forged), recorder, "openrouter", "fixture", "model", ""); !errors.Is(err, ErrUntracked) {
		t.Fatal(err)
	}
	if err = recorder.Finish(ctx, intent, Observation{Status: "illegal"}); err == nil {
		t.Fatal("illegal status")
	}
}
