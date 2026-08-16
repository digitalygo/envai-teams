package auth

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/pashagolub/pgxmock/v4"
	"github.com/redis/go-redis/v9"
)

type stubSIsMember struct {
	calls int
	val   bool
	err   error
}

func (s *stubSIsMember) SIsMember(_ context.Context, _ string, _ any) *redis.BoolCmd {
	s.calls++
	return redis.NewBoolResult(s.val, s.err)
}

func newRevocationFixture(t *testing.T, stub *stubSIsMember) (*RevocationChecker, pgxmock.PgxPoolIface) {
	t.Helper()
	db, err := pgxmock.NewPool()
	if err != nil {
		t.Fatalf("pgxmock.NewPool() error = %v", err)
	}
	checker := NewRevocationChecker(stub, "envai-auth:denied-jti", time.Hour, DefaultDenyCacheMaxEntries, &DB{pool: db})
	return checker, db
}

func TestRevokedRedisHit(t *testing.T) {
	t.Parallel()

	stub := &stubSIsMember{val: true}
	checker, db := newRevocationFixture(t, stub)

	revoked, err := checker.Revoked(context.Background(), testKeyID())
	if err != nil {
		t.Fatalf("Revoked() error = %v", err)
	}
	if !revoked {
		t.Error("Revoked() = false, want true (redis denylist hit)")
	}
	if stub.calls != 1 {
		t.Errorf("SIsMember calls = %d, want 1", stub.calls)
	}
	if err := db.ExpectationsWereMet(); err != nil {
		t.Errorf("unexpected db queries: %v", err)
	}
}

func TestRevokedPositiveResultCached(t *testing.T) {
	t.Parallel()

	stub := &stubSIsMember{val: true}
	checker, db := newRevocationFixture(t, stub)

	ctx := context.Background()
	for i := 0; i < 2; i++ {
		revoked, err := checker.Revoked(ctx, testKeyID())
		if err != nil {
			t.Fatalf("Revoked() error = %v", err)
		}
		if !revoked {
			t.Fatal("Revoked() = false, want true")
		}
	}
	if stub.calls != 1 {
		t.Errorf("SIsMember calls = %d, want 1 (positive verdict cached)", stub.calls)
	}
	if err := db.ExpectationsWereMet(); err != nil {
		t.Errorf("unexpected db queries: %v", err)
	}
}

func TestRevokedNegativeNotCachedImmediateRevocation(t *testing.T) {
	t.Parallel()

	stub := &stubSIsMember{val: false}
	checker, db := newRevocationFixture(t, stub)
	expectQuery(db, revokeQuery).WithArgs(testKeyID()).
		WillReturnRows(pgxmock.NewRows([]string{"revoked"}).AddRow(false))

	ctx := context.Background()

	revoked, err := checker.Revoked(ctx, testKeyID())
	if err != nil {
		t.Fatalf("first Revoked() error = %v", err)
	}
	if revoked {
		t.Fatal("first Revoked() = true, want false")
	}

	// The jti lands on the denylist right after the negative verdict: the
	// immediately following call must see it, with no TTL window.
	stub.val = true

	revoked, err = checker.Revoked(ctx, testKeyID())
	if err != nil {
		t.Fatalf("second Revoked() error = %v", err)
	}
	if !revoked {
		t.Error("Revoked() = false, want true immediately after denylist add")
	}
	if stub.calls != 2 {
		t.Errorf("SIsMember calls = %d, want 2 (negative verdict not cached)", stub.calls)
	}
	if err := db.ExpectationsWereMet(); err != nil {
		t.Errorf("unexpected db queries: %v", err)
	}
}

func TestRevokedPositiveCacheExpiresAfterTTL(t *testing.T) {
	t.Parallel()

	stub := &stubSIsMember{val: true}
	db, err := pgxmock.NewPool()
	if err != nil {
		t.Fatalf("pgxmock.NewPool() error = %v", err)
	}
	clock := newFakeClock(time.Unix(1000, 0))
	checker := newRevocationCheckerWithClock(stub, "envai-auth:denied-jti", 30*time.Second, DefaultDenyCacheMaxEntries, &DB{pool: db}, clock.Now)
	expectQuery(db, revokeQuery).WithArgs(testKeyID()).
		WillReturnRows(pgxmock.NewRows([]string{"revoked"}).AddRow(false))

	ctx := context.Background()
	for i := 0; i < 2; i++ {
		revoked, err := checker.Revoked(ctx, testKeyID())
		if err != nil || !revoked {
			t.Fatalf("Revoked() = %v, %v, want true", revoked, err)
		}
	}
	if stub.calls != 1 {
		t.Errorf("SIsMember calls = %d, want 1 within TTL", stub.calls)
	}

	stub.val = false
	clock.Advance(30 * time.Second) // exactly the expiry instant: swept

	revoked, err := checker.Revoked(ctx, testKeyID())
	if err != nil {
		t.Fatalf("post-TTL Revoked() error = %v", err)
	}
	if revoked {
		t.Error("Revoked() = true, want false after positive cache expiry")
	}
	if stub.calls != 2 {
		t.Errorf("SIsMember calls = %d, want 2 (cache expired)", stub.calls)
	}
	if err := db.ExpectationsWereMet(); err != nil {
		t.Errorf("unexpected db queries: %v", err)
	}
}

func TestRevokedRedisMissFallsBackToDB(t *testing.T) {
	t.Parallel()

	stub := &stubSIsMember{val: false}
	checker, db := newRevocationFixture(t, stub)
	expectQuery(db, revokeQuery).WithArgs(testKeyID()).
		WillReturnRows(pgxmock.NewRows([]string{"revoked"}).AddRow(true))

	revoked, err := checker.Revoked(context.Background(), testKeyID())
	if err != nil {
		t.Fatalf("Revoked() error = %v", err)
	}
	if !revoked {
		t.Error("Revoked() = false, want true (db row revoked)")
	}
	if err := db.ExpectationsWereMet(); err != nil {
		t.Errorf("unexpected db queries: %v", err)
	}
}

func TestRevokedRedisErrorFallsBackToDB(t *testing.T) {
	t.Parallel()

	stub := &stubSIsMember{err: errors.New("redis down")}
	checker, db := newRevocationFixture(t, stub)
	expectQuery(db, revokeQuery).WithArgs(testKeyID()).
		WillReturnRows(pgxmock.NewRows([]string{"revoked"}).AddRow(false))

	revoked, err := checker.Revoked(context.Background(), testKeyID())
	if err != nil {
		t.Fatalf("Revoked() error = %v", err)
	}
	if revoked {
		t.Error("Revoked() = true, want false (db row active)")
	}
	if err := db.ExpectationsWereMet(); err != nil {
		t.Errorf("unexpected db queries: %v", err)
	}
}

func TestRevokedUnknownKeyFallsBackRevoked(t *testing.T) {
	t.Parallel()

	stub := &stubSIsMember{err: errors.New("redis down")}
	checker, db := newRevocationFixture(t, stub)
	expectQuery(db, revokeQuery).WithArgs(testKeyID()).
		WillReturnError(pgx.ErrNoRows)

	revoked, err := checker.Revoked(context.Background(), testKeyID())
	if err != nil {
		t.Fatalf("Revoked() error = %v", err)
	}
	if !revoked {
		t.Error("Revoked() = false, want true (missing row fails closed)")
	}
}

func TestRevokedDBErrorPropagates(t *testing.T) {
	t.Parallel()

	stub := &stubSIsMember{err: errors.New("redis down")}
	checker, db := newRevocationFixture(t, stub)
	expectQuery(db, revokeQuery).WithArgs(testKeyID()).
		WillReturnError(errors.New("connection refused"))

	if _, err := checker.Revoked(context.Background(), testKeyID()); err == nil {
		t.Fatal("Revoked() error = nil, want propagated db error")
	}
}

func TestTTLCacheCapacityBound(t *testing.T) {
	t.Parallel()

	cache := newTTLCache(time.Hour, 3)

	for _, k := range []string{"jti_1", "jti_2", "jti_3", "jti_4", "jti_5"} {
		cache.Set(k)
	}

	if len(cache.data) > 3 {
		t.Errorf("cache size = %d, want <= 3 (capacity bound)", len(cache.data))
	}
	if cache.Get("jti_1") || cache.Get("jti_2") {
		t.Error("evicted entries still present")
	}
	for _, k := range []string{"jti_3", "jti_4", "jti_5"} {
		if !cache.Get(k) {
			t.Errorf("retained entry %s evicted", k)
		}
	}
}

func TestTTLCacheSweepsExpiredOnSetWhenFull(t *testing.T) {
	t.Parallel()

	clock := newFakeClock(time.Unix(1000, 0))
	cache := newTTLCache(30*time.Second, 2)
	cache.now = clock.Now

	cache.Set("jti_1") // expires at t+30s
	clock.Advance(60 * time.Second)

	cache.Set("jti_2")
	cache.Set("jti_3")

	if len(cache.data) > 2 {
		t.Errorf("cache size = %d, want <= 2 after sweep + eviction", len(cache.data))
	}
	if cache.Get("jti_1") {
		t.Error("expired entry jti_1 not swept")
	}
	for _, k := range []string{"jti_2", "jti_3"} {
		if !cache.Get(k) {
			t.Errorf("retained entry %s lost after sweep", k)
		}
	}
}

func TestTTLCacheFIFOEviction(t *testing.T) {
	t.Parallel()

	cache := newTTLCache(time.Hour, 1)

	cache.Set("jti_1")
	cache.Set("jti_2")

	if cache.Get("jti_1") {
		t.Error("oldest inserted entry jti_1 not evicted")
	}
	if !cache.Get("jti_2") {
		t.Error("newest entry jti_2 evicted, want FIFO eviction")
	}
}

func TestTTLCacheRefreshKeepsEntry(t *testing.T) {
	t.Parallel()

	cache := newTTLCache(time.Hour, 1)

	cache.Set("jti_1")
	cache.Set("jti_1")
	cache.Set("jti_2")

	if cache.Get("jti_1") {
		t.Error("jti_1 survived FIFO eviction, want oldest inserted evicted")
	}
	if !cache.Get("jti_2") {
		t.Error("jti_2 missing after eviction")
	}
}

// fakeClock is a mutable, mutex-guarded clock for deterministic expiry tests.
type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func newFakeClock(at time.Time) *fakeClock {
	return &fakeClock{now: at}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func TestTTLCacheGetSweepsUnrelatedExpired(t *testing.T) {
	t.Parallel()

	clock := newFakeClock(time.Unix(1000, 0))
	cache := newTTLCache(30*time.Second, 10)
	cache.now = clock.Now

	cache.Set("jti_1") // expires at t+30s
	clock.Advance(10 * time.Second)
	cache.Set("jti_2")              // expires at t+40s
	clock.Advance(40 * time.Second) // jti_1 and jti_2 now expired

	cache.Set("jti_3") // live

	if len(cache.data) != 1 {
		t.Fatalf("cache size = %d, want 1 after live insert", len(cache.data))
	}
	if !cache.Get("jti_3") {
		t.Error("live entry jti_3 missing")
	}
	if len(cache.data) != 1 {
		t.Errorf("cache size after Get = %d, want 1 (unrelated expired swept)", len(cache.data))
	}
	if cache.Get("jti_1") || cache.Get("jti_2") {
		t.Error("expired entries still present")
	}
}

func TestTTLCacheSetRefreshSweepsUnrelatedExpired(t *testing.T) {
	t.Parallel()

	clock := newFakeClock(time.Unix(1000, 0))
	cache := newTTLCache(30*time.Second, 10)
	cache.now = clock.Now

	cache.Set("jti_1") // expires at t+30s
	clock.Advance(50 * time.Second)
	cache.Set("jti_2") // live from t+50s

	// Refreshing the existing live entry must still sweep jti_1.
	cache.Set("jti_2")

	if len(cache.data) != 1 {
		t.Errorf("cache size after refresh = %d, want 1 (expired jti_1 swept)", len(cache.data))
	}
	if cache.Get("jti_1") {
		t.Error("expired entry jti_1 still present")
	}
	if !cache.Get("jti_2") {
		t.Error("refreshed entry jti_2 missing")
	}
}

func TestTTLCacheExpiryBoundaryInclusive(t *testing.T) {
	t.Parallel()

	fakeNow := time.Unix(1000, 0)
	cache := newTTLCache(10*time.Second, 10)
	cache.now = func() time.Time { return fakeNow }

	cache.Set("jti_1") // expires exactly at fakeNow+10s

	fakeNow = time.Unix(1009, 0)
	if !cache.Get("jti_1") {
		t.Error("entry before expiry instant was swept")
	}

	fakeNow = time.Unix(1010, 0) // exactly the expiry instant
	if cache.Get("jti_1") {
		t.Error("entry at the exact expiry instant still live, want expired (inclusive boundary)")
	}
	if len(cache.data) != 0 {
		t.Errorf("cache size = %d, want 0 (entry at expiry swept)", len(cache.data))
	}
}
