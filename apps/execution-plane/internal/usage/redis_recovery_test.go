package usage

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/jackc/pgx/v5"
	"github.com/redis/go-redis/v9"
)

func TestDurableSharedRedisConcurrentReplayAfterPGRecovery(t *testing.T) {
	pool, scope := usageDB(t)
	ctx := WithScope(context.Background(), scope)
	spool := spoolFixture(t)
	peer, err := NewSpool(spool.client.Options(), spool.prefix)
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	db := &outageDB{DB: pool}
	a := NewDurableRecorder(db, spool)
	b := NewDurableRecorder(pool, peer)
	intent, err := Prepare(ctx, a, "openrouter", "synthetic", "model", "")
	if err != nil {
		t.Fatal(err)
	}
	db.offline.Store(true)
	amount := "0.123456789012"
	if err = Complete(ctx, a, intent, Observation{Status: "completed", Cost: &amount, Currency: "USD"}); err != nil {
		t.Fatal(err)
	}
	if _, err = Prepare(ctx, a, "openrouter", "synthetic", "model", ""); !errors.Is(err, ErrUntracked) {
		t.Fatal("PG outage admitted paid call", err)
	}
	db.offline.Store(false)
	errs := make(chan error, 12)
	for n := 0; n < 12; n++ {
		go func(n int) {
			if n%2 == 0 {
				errs <- a.Recover(ctx)
			} else {
				errs <- b.Recover(ctx)
			}
		}(n)
	}
	for n := 0; n < 12; n++ {
		if err = <-errs; err != nil {
			t.Fatal(err)
		}
	}
	if err = b.CloseScope(ctx, scope); err != nil {
		t.Fatal(err)
	}
	summary, err := b.Summary(ctx, scope)
	if err != nil || summary.Status != "complete" || summary.Totals[0].Amount != amount || summary.InvocationCount != 1 {
		t.Fatal(summary, err)
	}
	var count int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM usage_cost_observations WHERE invocation_id=$1`, intent.ID).Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
}

type spoolCommitGateDB struct {
	DB
	enabled   atomic.Bool
	committed chan struct{}
	release   chan struct{}
}
type spoolCommitGateTx struct {
	pgx.Tx
	db *spoolCommitGateDB
}

func (d *spoolCommitGateDB) Begin(ctx context.Context) (pgx.Tx, error) {
	tx, err := d.DB.Begin(ctx)
	if err != nil {
		return nil, err
	}
	return &spoolCommitGateTx{Tx: tx, db: d}, nil
}
func (tx *spoolCommitGateTx) Commit(ctx context.Context) error {
	err := tx.Tx.Commit(ctx)
	if err == nil && tx.db.enabled.Swap(false) {
		close(tx.db.committed)
		select {
		case <-tx.db.release:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return err
}

func TestDurableDirectCleanupCannotDeleteNewObservation(t *testing.T) {
	pool, scope := usageDB(t)
	ctx := WithScope(context.Background(), scope)
	spool := spoolFixture(t)
	db := &spoolCommitGateDB{DB: pool, committed: make(chan struct{}), release: make(chan struct{})}
	r := NewDurableRecorder(db, spool)
	intent, err := Prepare(ctx, r, "p", "a", "m", "")
	if err != nil {
		t.Fatal(err)
	}
	amount := "0.100000000000"
	observed := Observation{Status: "completed", Cost: &amount, Currency: "USD", FinishedAt: time.Now().UTC()}
	db.enabled.Store(true)
	done := make(chan error, 1)
	go func() { done <- r.Finish(ctx, intent, observed) }()
	select {
	case <-db.committed:
	case <-time.After(5 * time.Second):
		t.Fatal("commit not reached")
	}
	newer := observed
	newer.RequestID = "conflicting-later-write"
	envelope := observationEnvelope{intent, &newer}
	if err = spool.Put(ctx, "invocation_"+intent.ID, envelope); err != nil {
		t.Fatal(err)
	}
	close(db.release)
	if err = <-done; err != nil {
		t.Fatal(err)
	}
	raw, err := spool.Entry(ctx, "invocation_"+intent.ID)
	expected, _ := json.Marshal(envelope)
	if err != nil || string(raw) != string(expected) {
		t.Fatal("direct cleanup deleted newer evidence", string(raw), err)
	}
	if err = r.Recover(ctx); !errors.Is(err, ErrObservationConflict) {
		t.Fatal(err)
	}
	if backlog, err := spool.Backlog(ctx); err != nil || backlog.Quarantined != 1 {
		t.Fatal(backlog, err)
	}
}

func TestDurableMalformedIdentityAndJSONAreQuarantined(t *testing.T) {
	pool, scope := usageDB(t)
	ctx := WithScope(context.Background(), scope)
	spool := spoolFixture(t)
	r := NewDurableRecorder(pool, spool)
	intent, err := Prepare(ctx, r, "p", "a", "m", "")
	if err != nil {
		t.Fatal(err)
	}
	for key, value := range map[string]any{"invocation_empty": map[string]any{}, "invocation_wrong": observationEnvelope{Intent: intent}} {
		if err = spool.Put(ctx, key, value); err != nil {
			t.Fatal(err)
		}
	}
	if err = spool.Put(ctx, "invocation_broken", struct{}{}); err != nil {
		t.Fatal(err)
	}
	if err = spool.client.HSet(ctx, spool.keys("invocation")[0], "invocation_broken", `{"torn"`).Err(); err != nil {
		t.Fatal(err)
	}
	if err = r.Recover(ctx); err == nil {
		t.Fatal("malformed records not signaled")
	}
	if b, err := spool.Backlog(ctx); err != nil || b.Quarantined != 3 || b.Invocations != 1 {
		t.Fatal(b, err)
	}
	if err = r.Recover(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestRedisLossLeavesKnownPGObservationAndUnknownPendingIntent(t *testing.T) {
	pool, scope := usageDB(t)
	ctx := WithScope(context.Background(), scope)
	spool := spoolFixture(t)
	db := &outageDB{DB: pool}
	r := NewDurableRecorder(db, spool)
	known, err := Prepare(ctx, r, "p", "a", "m", "")
	if err != nil {
		t.Fatal(err)
	}
	amount := "0.200000000000"
	if err = Complete(ctx, r, known, Observation{Status: "completed", Cost: &amount, Currency: "USD"}); err != nil {
		t.Fatal(err)
	}
	lost, err := Prepare(ctx, r, "p", "a", "m", "")
	if err != nil {
		t.Fatal(err)
	}
	db.offline.Store(true)
	if err = Complete(ctx, r, lost, Observation{Status: "completed", Cost: &amount, Currency: "USD"}); err != nil {
		t.Fatal(err)
	}
	if err = spool.client.Del(ctx, spool.keys("invocation")...).Err(); err != nil {
		t.Fatal(err)
	}
	db.offline.Store(false)
	if _, err = pool.Exec(ctx, `UPDATE ai_invocations SET lease_expires_at=clock_timestamp()-interval '1 second' WHERE id=$1`, lost.ID); err != nil {
		t.Fatal(err)
	}
	if err = r.CloseScope(ctx, scope); err != nil {
		t.Fatal(err)
	}
	if err = r.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	summary, err := r.Summary(ctx, scope)
	if err != nil || summary.Status != "pending" || summary.PendingInvocationCount != 1 || summary.Totals != nil || len(summary.PricedSubtotals) != 1 || summary.PricedSubtotals[0].Amount != amount {
		t.Fatal(summary, err)
	}
	var observations int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM usage_cost_observations WHERE invocation_id IN ($1,$2)`, known.ID, lost.ID).Scan(&observations); err != nil || observations != 1 {
		t.Fatal(observations, err)
	}
}

func TestRedisNetworkOutageWithHealthyPGFailsAdmissionAndSavesReturningCall(t *testing.T) {
	pool, scope := usageDB(t)
	ctx := WithScope(context.Background(), scope)
	server := miniredis.RunT(t)
	spool, err := NewSpool(&redis.Options{Addr: server.Addr()}, ID("network_"))
	if err != nil {
		t.Fatal(err)
	}
	defer spool.Close()
	r := NewDurableRecorder(pool, spool)
	intent, err := Prepare(ctx, r, "p", "a", "m", "")
	if err != nil {
		t.Fatal(err)
	}
	server.Close()
	amount := "0.300000000000"
	if err = Complete(ctx, r, intent, Observation{Status: "completed", Cost: &amount, Currency: "USD"}); err != nil {
		t.Fatal("returning observation lost with healthy PG", err)
	}
	if _, err = Prepare(ctx, r, "p", "a", "m", ""); !errors.Is(err, ErrUntracked) {
		t.Fatal("Redis outage admitted new call", err)
	}
	if err = r.CloseScope(ctx, scope); err != nil {
		t.Fatal(err)
	}
	summary, err := r.Summary(ctx, scope)
	if err != nil || summary.InvocationCount != 1 || summary.Status != "complete" || summary.Totals[0].Amount != amount {
		t.Fatal(summary, err)
	}
}
