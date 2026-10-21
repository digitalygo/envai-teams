package usage

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/testredis"
	"github.com/jackc/pgx/v5"
)

type outageDB struct {
	DB
	offline atomic.Bool
}

func (d *outageDB) Begin(ctx context.Context) (pgx.Tx, error) {
	if d.offline.Load() {
		return nil, errors.New("test database unavailable")
	}
	return d.DB.Begin(ctx)
}
func TestDurableObservationRecoversAfterDatabaseOutageAndRestart(t *testing.T) {
	pool, scope := usageDB(t)
	ctx := WithScope(context.Background(), scope)
	db := &outageDB{DB: pool}
	spool, err := NewSpool(testredis.Options(t), ID("test_"))
	if err != nil {
		t.Fatal(err)
	}
	r := NewDurableRecorder(db, spool)
	i, err := Prepare(ctx, r, "openrouter", "account", "model", "")
	if err != nil {
		t.Fatal(err)
	}
	if err = r.Renew(ctx); err != nil {
		t.Fatal(err)
	}
	amount := "0.123456789012"
	o := Observation{Status: "completed", Cost: &amount, Currency: "USD", FinishedAt: time.Now().UTC()}
	db.offline.Store(true)
	if err = Complete(ctx, r, i, o); err != nil {
		t.Fatal("durable observation should preserve functional success", err)
	}
	if _, err = Prepare(ctx, r, "openrouter", "account", "model", ""); !errors.Is(err, ErrUntracked) {
		t.Fatal(err)
	}
	entries, err := spool.Entries(ctx, "invocation")
	if err != nil || len(entries) != 2 {
		t.Fatal(entries, err)
	}
	db.offline.Store(false)
	fresh := NewDurableRecorder(db, spool)
	if err = fresh.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	if err = fresh.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	if err = fresh.CloseScope(ctx, scope); err != nil {
		t.Fatal(err)
	}
	summary, err := fresh.Summary(ctx, scope)
	if err != nil || summary.Status != "complete" || summary.Totals[0].Amount != amount {
		t.Fatal(summary, err)
	}
	var count int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM usage_cost_observations WHERE invocation_id=$1`, i.ID).Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
}
func TestDurableAbandonedCallStaysUnknownAndLateResultReconciles(t *testing.T) {
	pool, scope := usageDB(t)
	ctx := WithScope(context.Background(), scope)
	spool, err := NewSpool(testredis.Options(t), ID("test_"))
	if err != nil {
		t.Fatal(err)
	}
	r := NewDurableRecorder(pool, spool)
	i, err := Prepare(ctx, r, "openrouter", "account", "model", "")
	if err != nil {
		t.Fatal(err)
	}
	if err = r.CloseScope(ctx, scope); err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `UPDATE ai_invocations SET lease_expires_at=clock_timestamp()-interval '1 second' WHERE id=$1`, i.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err = r.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	summary, err := r.Summary(ctx, scope)
	if err != nil || summary.Status != "pending" || summary.Totals != nil || summary.ScopeStatus != "closed" || summary.PendingInvocationCount != 1 {
		t.Fatal(summary, err)
	}
	zero := "0.000000000000"
	if err = Complete(ctx, r, i, Observation{Status: "completed", Currency: "USD", Cost: &zero}); err != nil {
		t.Fatal(err)
	}
	summary, err = r.Summary(ctx, scope)
	if err != nil || summary.Status != "complete" || summary.Totals[0].Amount != zero {
		t.Fatal(summary, err)
	}
}
func TestOpenScopeAndRevisionAndOwnership(t *testing.T) {
	pool, scope := usageDB(t)
	r := &PGRecorder{DB: pool}
	ctx := WithScope(context.Background(), scope)
	if err := r.OpenScope(ctx, scope); err != nil {
		t.Fatal(err)
	}
	a, err := r.Summary(ctx, scope)
	if err != nil || a.Status != "pending" {
		t.Fatal(a, err)
	}
	if _, err = Prepare(ctx, r, "p", "a", "m", ""); err != nil {
		t.Fatal(err)
	}
	b, err := r.Summary(ctx, scope)
	if err != nil || b.Revision <= a.Revision {
		t.Fatal(b, err)
	}
	forged := scope
	forged.ChatID = "foreign"
	if _, err = r.Summary(ctx, forged); err == nil {
		t.Fatal("foreign chat summary")
	}
	if err = r.CloseScope(ctx, scope); err != nil {
		t.Fatal(err)
	}
	c, err := r.Summary(ctx, scope)
	if err != nil || c.Revision <= b.Revision {
		t.Fatal(c, err)
	}
	if err = r.CloseScope(ctx, scope); err != nil {
		t.Fatal(err)
	}
	d, err := r.Summary(ctx, scope)
	if err != nil || d.Revision != c.Revision {
		t.Fatal(d, err)
	}
	if err = r.OpenScope(ctx, scope); err == nil {
		t.Fatal("closed scope reopened")
	}
}

func TestInvocationLeaseCannotRenewAfterWaitingPastDatabaseExpiry(t *testing.T) {
	pool, scope := usageDB(t)
	ctx := WithScope(context.Background(), scope)
	spool, err := NewSpool(testredis.Options(t), ID("test_"))
	if err != nil {
		t.Fatal(err)
	}
	r := NewDurableRecorder(pool, spool)
	i, err := Prepare(ctx, r, "p", "a", "m", "")
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `UPDATE ai_invocations SET lease_expires_at=clock_timestamp()+interval '200 milliseconds' WHERE id=$1`, i.ID)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	_, err = tx.Exec(ctx, `SELECT id FROM ai_invocations WHERE id=$1 FOR UPDATE`, i.ID)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- r.Renew(ctx) }()
	_, err = tx.Exec(ctx, `SELECT pg_sleep(GREATEST(0,EXTRACT(EPOCH FROM lease_expires_at-clock_timestamp()))::double precision+0.05) FROM ai_invocations WHERE id=$1`, i.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err = <-done; !errors.Is(err, ErrUntracked) {
		t.Fatal(err)
	}
	if err = r.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	amount := "0.200000000000"
	if err = Complete(ctx, r, i, Observation{Status: "completed", Cost: &amount, Currency: "USD"}); err != nil {
		t.Fatal(err)
	}
}
func TestDurableRunReportsStorageFailureAndStops(t *testing.T) {
	pool, _ := usageDB(t)
	db := &outageDB{DB: pool}
	db.offline.Store(true)
	spool, err := NewSpool(testredis.Options(t), ID("test_"))
	if err != nil {
		t.Fatal(err)
	}
	r := NewDurableRecorder(db, spool)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	errs := make(chan error, 1)
	go func() {
		defer close(done)
		r.Run(ctx, func(err error) {
			select {
			case errs <- err:
			default:
			}
		})
	}()
	select {
	case <-errs:
	case <-time.After(3 * time.Second):
		t.Fatal("recovery error not reported")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("recovery did not stop")
	}
}

func TestDurableRecoveryQuarantinesMissingAndUnknownOriginTypes(t *testing.T) {
	pool, scope := usageDB(t)
	ctx := WithScope(context.Background(), scope)
	spool, err := NewSpool(testredis.Options(t), ID("test_"))
	if err != nil {
		t.Fatal(err)
	}
	r := NewDurableRecorder(pool, spool)
	missing, err := Prepare(ctx, r, "p", "a", "m", "")
	if err != nil {
		t.Fatal(err)
	}
	unknown, err := Prepare(ctx, r, "p", "a", "m", "")
	if err != nil {
		t.Fatal(err)
	}
	valid, err := Prepare(ctx, r, "p", "a", "m", "")
	if err != nil {
		t.Fatal(err)
	}
	zero := "0.000000000000"
	observation := Observation{Status: "completed", Cost: &zero, Currency: "USD", FinishedAt: time.Now().UTC()}
	missing.Scope.OriginType = ""
	unknown.Scope.OriginType = "unexpected"
	for _, item := range []struct {
		intent Intent
		obs    *Observation
	}{
		{intent: missing, obs: &observation},
		{intent: unknown, obs: &observation},
		{intent: valid, obs: &observation},
	} {
		if err = spool.Put(ctx, "invocation_"+item.intent.ID, observationEnvelope{Intent: item.intent, Observation: item.obs}); err != nil {
			t.Fatal(err)
		}
	}
	if err = r.Recover(ctx); err == nil {
		t.Fatal("invalid provenance was not reported")
	}
	for _, id := range []string{missing.ID, unknown.ID} {
		var count int
		if err = pool.QueryRow(ctx, `SELECT count(*) FROM usage_cost_observations WHERE invocation_id=$1`, id).Scan(&count); err != nil || count != 0 {
			t.Fatalf("invalid invocation %s observations = %d, error = %v, want none", id, count, err)
		}
		entry, entryErr := spool.Entry(ctx, "invocation_"+id)
		if entryErr != nil || entry != nil {
			t.Fatalf("invalid invocation %s spool entry = %s, error = %v, want quarantined", id, entry, entryErr)
		}
	}
	var validCount int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM usage_cost_observations WHERE invocation_id=$1`, valid.ID).Scan(&validCount); err != nil || validCount != 1 {
		t.Fatalf("valid invocation observations = %d, error = %v, want 1", validCount, err)
	}
}

func TestDurableCorruptAndConflictingRecordsDoNotBlockOtherObservations(t *testing.T) {
	pool, scope := usageDB(t)
	ctx := WithScope(context.Background(), scope)
	spool, err := NewSpool(testredis.Options(t), ID("test_"))
	if err != nil {
		t.Fatal(err)
	}
	r := NewDurableRecorder(pool, spool)
	a, err := Prepare(ctx, r, "p", "a", "m", "")
	if err != nil {
		t.Fatal(err)
	}
	b, err := Prepare(ctx, r, "p", "a", "m", "")
	if err != nil {
		t.Fatal(err)
	}
	zero := "0.000000000000"
	o := Observation{Status: "completed", Cost: &zero, Currency: "USD", FinishedAt: time.Now().UTC()}
	if err = r.PGRecorder.Finish(ctx, a, o); err != nil {
		t.Fatal(err)
	}
	different := o
	different.RequestID = "conflict"
	if err = spool.Put(ctx, "invocation_"+a.ID, observationEnvelope{a, &different}); err != nil {
		t.Fatal(err)
	}
	if err = spool.Put(ctx, "invocation_"+b.ID, observationEnvelope{b, &o}); err != nil {
		t.Fatal(err)
	}
	if err = spool.Put(ctx, "invocation_corrupt", []string{"unexpected"}); err != nil {
		t.Fatal(err)
	}
	if err = r.Recover(ctx); err == nil {
		t.Fatal("quarantine missing signal")
	}
	if err = r.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	var count int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM usage_cost_observations WHERE invocation_id=$1`, b.ID).Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
}
func TestDurableStorageFailureFallsBackToKnownDatabaseOnly(t *testing.T) {
	pool, scope := usageDB(t)
	ctx := WithScope(context.Background(), scope)
	spool, err := NewSpool(testredis.Options(t), ID("test_"))
	if err != nil {
		t.Fatal(err)
	}
	db := &outageDB{DB: pool}
	r := NewDurableRecorder(db, spool)
	a, err := Prepare(ctx, r, "p", "a", "m", "")
	if err != nil {
		t.Fatal(err)
	}
	spool.Close()
	if err = Complete(ctx, r, a, Observation{Status: "completed"}); err != nil {
		t.Fatal(err)
	}
	if _, err = Prepare(ctx, r, "p", "a", "m", ""); !errors.Is(err, ErrUntracked) {
		t.Fatal(err)
	}
	db.offline.Store(true)
	if err = Complete(ctx, r, a, Observation{Status: "completed"}); !errors.Is(err, ErrPending) {
		t.Fatal(err)
	}
}

func TestProvenUnsubmittedIntentDoesNotInventInvocationOrZeroObservation(t *testing.T) {
	pool, scope := usageDB(t)
	ctx := WithScope(context.Background(), scope)
	rec := &PGRecorder{DB: pool}
	intent, err := Prepare(ctx, rec, "p", "a", "m", "")
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `UPDATE ai_invocations SET status='cancelled',error_code='provider_not_submitted' WHERE id=$1`, intent.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err = rec.CloseScope(ctx, scope); err != nil {
		t.Fatal(err)
	}
	s, err := rec.Summary(ctx, scope)
	if err != nil || s.Status != "complete" || s.InvocationCount != 0 || s.Basis != "none" || len(s.Totals) != 0 {
		t.Fatal(s, err)
	}
	amount := "0.340000000000"
	if err = rec.Finish(ctx, intent, Observation{Status: "completed", Cost: &amount, Currency: "USD", FinishedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	s, err = rec.Summary(ctx, scope)
	if err != nil || s.InvocationCount != 1 || s.Totals[0].Amount != amount {
		t.Fatal(s, err)
	}
}

func TestCancelledInvocationWithoutUnsubmittedProofRemainsPending(t *testing.T) {
	pool, scope := usageDB(t)
	ctx := WithScope(context.Background(), scope)
	rec := &PGRecorder{DB: pool}
	i, err := Prepare(ctx, rec, "p", "a", "m", "")
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `UPDATE ai_invocations SET status='cancelled',error_code=NULL WHERE id=$1`, i.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err = rec.CloseScope(ctx, scope); err != nil {
		t.Fatal(err)
	}
	s, err := rec.Summary(ctx, scope)
	if err != nil || s.Status != "pending" || s.InvocationCount != 1 || s.PendingInvocationCount != 1 || s.Totals != nil {
		t.Fatal(s, err)
	}
}
