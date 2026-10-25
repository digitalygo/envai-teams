package usage

import (
	"context"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/testredis"
)

func TestDurableRedisDataLossLeavesUnknownPending(t *testing.T) {
	pool, scope := usageDB(t)
	ctx := WithScope(context.Background(), scope)
	dbA := &outageDB{DB: pool}
	spoolA, err := NewSpool(testredis.Options(t), ID("test_"))
	if err != nil {
		t.Fatal(err)
	}
	a := NewDurableRecorder(dbA, spoolA)
	intent, err := Prepare(ctx, a, "openrouter", "fixture", "model", "")
	if err != nil {
		t.Fatal(err)
	}
	dbA.offline.Store(true)
	cost := "0.123456789012"
	if err = Complete(ctx, a, intent, Observation{Status: "completed", Cost: &cost, Currency: "USD", FinishedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	if err = spoolA.client.Del(ctx, spoolA.keys("invocation")...).Err(); err != nil {
		t.Fatal(err)
	}
	spoolA.Close()
	spoolB, err := NewSpool(testredis.Options(t), ID("test_"))
	if err != nil {
		t.Fatal(err)
	}
	defer spoolB.Close()
	b := NewDurableRecorder(pool, spoolB)
	if _, err = pool.Exec(ctx, `UPDATE ai_invocations SET lease_expires_at=clock_timestamp()-interval '1 second' WHERE id=$1`, intent.ID); err != nil {
		t.Fatal(err)
	}
	if err = b.CloseScope(ctx, scope); err != nil {
		t.Fatal(err)
	}
	if err = b.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	s, err := b.Summary(ctx, scope)
	if err != nil || s.Status != "pending" || s.ScopeStatus != "closed" || s.PendingInvocationCount != 1 || s.Totals != nil || len(s.PricedSubtotals) != 0 {
		t.Fatalf("lost evidence fabricated: %+v %v", s, err)
	}
	var count int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM ai_invocations WHERE origin_type=$1 AND origin_id=$2`, scope.OriginType, scope.OriginID).Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
}
