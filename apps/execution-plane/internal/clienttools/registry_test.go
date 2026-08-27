package clienttools

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v4"
)

const testUserID = "usr_01ARZ3NDEKTSV4RRFFQ69G5FAV"

// fixedClock returns a mutable fake time source and a setter.
func fixedClock(t0 time.Time) (now func() time.Time, advance func(d time.Duration)) {
	var mu sync.Mutex
	current := t0
	now = func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return current
	}
	advance = func(d time.Duration) {
		mu.Lock()
		defer mu.Unlock()
		current = current.Add(d)
	}
	return now, advance
}

func countLoader(calls *atomic.Int32) loadFunc {
	return func(_ context.Context, userID string) ([]Definition, error) {
		calls.Add(1)
		return []Definition{{Name: userID}}, nil
	}
}

func TestDBRegistryLoadsAndCaches(t *testing.T) {
	t.Parallel()

	now, _ := fixedClock(time.Unix(1000, 0))
	var calls atomic.Int32
	reg := NewRegistry(nil, WithClock(now), WithLoader(countLoader(&calls)))

	first, err := reg.ForUser(context.Background(), testUserID)
	if err != nil {
		t.Fatalf("ForUser() error = %v", err)
	}
	if calls.Load() != 1 {
		t.Errorf("loads = %d, want 1", calls.Load())
	}
	if len(first) != 1 || first[0].Name != testUserID {
		t.Errorf("first = %+v", first)
	}

	// Second call within the TTL must hit the cache.
	second, err := reg.ForUser(context.Background(), testUserID)
	if err != nil {
		t.Fatalf("ForUser() error = %v", err)
	}
	if calls.Load() != 1 {
		t.Errorf("loads = %d after cache hit, want 1", calls.Load())
	}
	if len(second) != 1 || second[0].Name != testUserID {
		t.Errorf("second = %+v", second)
	}
}

func TestDBRegistryTTL(t *testing.T) {
	t.Parallel()

	t0 := time.Unix(1000, 0)
	tests := []struct {
		name      string
		advance   time.Duration
		wantLoads int32
	}{
		{"within ttl", 30 * time.Second, 1},
		{"at ttl boundary", 60 * time.Second, 2},
		{"past ttl", 61 * time.Second, 2},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			now, advance := fixedClock(t0)
			var calls atomic.Int32
			reg := NewRegistry(nil, WithClock(now), WithLoader(countLoader(&calls)))

			if _, err := reg.ForUser(context.Background(), testUserID); err != nil {
				t.Fatalf("first ForUser() error = %v", err)
			}
			advance(tt.advance)
			if _, err := reg.ForUser(context.Background(), testUserID); err != nil {
				t.Fatalf("second ForUser() error = %v", err)
			}
			if got := calls.Load(); got != tt.wantLoads {
				t.Errorf("loads = %d after advancing %v, want %d", got, tt.advance, tt.wantLoads)
			}
		})
	}
}

func TestDBRegistryTTLDisabled(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32
	reg := NewRegistry(nil, WithCacheTTL(0), WithLoader(countLoader(&calls)))

	for i := 0; i < 3; i++ {
		if _, err := reg.ForUser(context.Background(), testUserID); err != nil {
			t.Fatalf("ForUser() error = %v", err)
		}
	}
	if calls.Load() != 3 {
		t.Errorf("loads = %d, want 3 (caching disabled)", calls.Load())
	}
}

func TestDBRegistrySingleFlight(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32
	release := make(chan struct{})
	loader := func(_ context.Context, userID string) ([]Definition, error) {
		calls.Add(1)
		<-release
		return []Definition{{Name: userID}}, nil
	}
	reg := NewRegistry(nil, WithLoader(loader))

	type result struct {
		defs []Definition
		err  error
	}
	results := make([]result, 2)
	var wg sync.WaitGroup
	for i := range results {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			defs, err := reg.ForUser(context.Background(), testUserID)
			results[i] = result{defs: defs, err: err}
		}(i)
	}
	// Give both goroutines time to reach the single-flight gate before the
	// loader returns; the assertion holds either way, this only makes the
	// coalescing observable.
	time.Sleep(50 * time.Millisecond)
	close(release)
	wg.Wait()

	if calls.Load() != 1 {
		t.Errorf("loads = %d, want 1 for two concurrent callers", calls.Load())
	}
	for i, r := range results {
		if r.err != nil {
			t.Errorf("caller %d error = %v", i, r.err)
		}
		if len(r.defs) != 1 || r.defs[0].Name != testUserID {
			t.Errorf("caller %d defs = %+v", i, r.defs)
		}
	}
}

func TestDBRegistryUserIsolation(t *testing.T) {
	t.Parallel()

	now, _ := fixedClock(time.Unix(1000, 0))
	var calls atomic.Int32
	reg := NewRegistry(nil, WithClock(now), WithLoader(countLoader(&calls)))

	users := []string{
		testUserID,
		"usr_other",
		"usr_third",
	}
	for _, user := range users {
		defs, err := reg.ForUser(context.Background(), user)
		if err != nil {
			t.Fatalf("ForUser(%q) error = %v", user, err)
		}
		if len(defs) != 1 || defs[0].Name != user {
			t.Errorf("%s: defs = %+v, want tool named %q", user, defs, user)
		}
	}
	// A second round within the TTL must all hit the cache.
	for _, user := range users {
		if _, err := reg.ForUser(context.Background(), user); err != nil {
			t.Fatalf("second ForUser(%q) error = %v", user, err)
		}
	}
	if calls.Load() != int32(len(users)) {
		t.Errorf("loads = %d, want %d (one per user)", calls.Load(), len(users))
	}
}

func TestDBRegistryErrorFailClosed(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32
	loader := func(_ context.Context, userID string) ([]Definition, error) {
		if calls.Add(1) == 1 {
			return nil, errors.New("db down")
		}
		return []Definition{{Name: userID}}, nil
	}
	reg := NewRegistry(nil, WithLoader(loader))

	_, err := reg.ForUser(context.Background(), testUserID)
	if err == nil {
		t.Fatal("ForUser() error = nil, want propagated db error (fail-closed)")
	}

	defs, err := reg.ForUser(context.Background(), testUserID)
	if err != nil {
		t.Fatalf("second ForUser() error = %v, want success after transient failure", err)
	}
	if len(defs) != 1 || defs[0].Name != testUserID {
		t.Errorf("defs = %+v", defs)
	}
}

func TestDBRegistryContextCancelDoesNotPoison(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32
	release := make(chan struct{})
	loader := func(_ context.Context, userID string) ([]Definition, error) {
		calls.Add(1)
		<-release
		return []Definition{{Name: userID}}, nil
	}
	reg := NewRegistry(nil, WithLoader(loader))

	ctxA, cancelA := context.WithCancel(context.Background())
	cancelA()
	if _, err := reg.ForUser(ctxA, testUserID); !errors.Is(err, context.Canceled) {
		t.Fatalf("ForUser(cancelled ctx) error = %v, want context.Canceled", err)
	}

	done := make(chan struct{})
	var defs []Definition
	var loadErr error
	go func() {
		defer close(done)
		defs, loadErr = reg.ForUser(context.Background(), testUserID)
	}()
	deadline := time.Now().Add(5 * time.Second)
	for calls.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	close(release)
	<-done

	if loadErr != nil {
		t.Fatalf("ForUser() after cancel error = %v, want success", loadErr)
	}
	if len(defs) != 1 || defs[0].Name != testUserID {
		t.Errorf("defs = %+v", defs)
	}
	if got := calls.Load(); got != 2 {
		t.Errorf("loads = %d, want 2 (one cancelled flight, one live load)", got)
	}
	if _, err := reg.ForUser(context.Background(), testUserID); err != nil {
		t.Fatalf("cached ForUser() error = %v", err)
	}
	if got := calls.Load(); got != 2 {
		t.Errorf("loads = %d after cache hit, want 2 (no reload)", got)
	}
}

var toolCols = []string{"name", "description", "parameters", "timeout_seconds"}

func TestDBRegistryQuery(t *testing.T) {
	t.Parallel()

	mock, err := pgxmock.NewPool()
	if err != nil {
		t.Fatalf("pgxmock.NewPool() error = %v", err)
	}
	now, _ := fixedClock(time.Unix(1000, 0))
	reg := NewRegistry(mock, WithClock(now))

	mock.ExpectQuery(regexp.QuoteMeta(userToolsSQL)).
		WithArgs(testUserID).
		WillReturnRows(pgxmock.NewRows(toolCols).
			AddRow("send_email", "Send an email", `{"type":"object","required":["to"]}`, 120).
			AddRow("lookup_order", nil, `{}`, 30))

	defs, err := reg.ForUser(context.Background(), testUserID)
	if err != nil {
		t.Fatalf("ForUser() error = %v", err)
	}
	if len(defs) != 2 {
		t.Fatalf("defs = %d, want 2", len(defs))
	}
	if defs[0].Name != "send_email" || defs[0].Description != "Send an email" {
		t.Errorf("defs[0] = %+v", defs[0])
	}
	if string(defs[0].Parameters) != `{"type":"object","required":["to"]}` {
		t.Errorf("defs[0].Parameters = %s", defs[0].Parameters)
	}
	if defs[0].Timeout != 120*time.Second {
		t.Errorf("defs[0].Timeout = %v, want 120s", defs[0].Timeout)
	}
	if defs[1].Name != "lookup_order" || defs[1].Description != "" || defs[1].Timeout != 30*time.Second {
		t.Errorf("defs[1] = %+v", defs[1])
	}

	// Second call serves from cache: no additional query expected.
	if _, err := reg.ForUser(context.Background(), testUserID); err != nil {
		t.Fatalf("second ForUser() error = %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unexpected db queries: %v", err)
	}
}

func TestDBRegistryQueryError(t *testing.T) {
	t.Parallel()

	mock, err := pgxmock.NewPool()
	if err != nil {
		t.Fatalf("pgxmock.NewPool() error = %v", err)
	}
	reg := NewRegistry(mock)

	mock.ExpectQuery(regexp.QuoteMeta(userToolsSQL)).
		WithArgs(testUserID).
		WillReturnError(errors.New("db down"))

	_, err = reg.ForUser(context.Background(), testUserID)
	if err == nil {
		t.Fatal("ForUser() error = nil, want propagated db error")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unexpected db queries: %v", err)
	}
}

func cacheState(r *dbRegistry, users ...cacheKey) (present map[cacheKey]bool, size int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	present = make(map[cacheKey]bool, len(users))
	for _, k := range users {
		_, present[k] = r.entries[k]
	}
	return present, len(r.entries)
}

func userKey(userID string) cacheKey {
	return cacheKey{userID: userID}
}

// TestDBRegistryMaxEntriesEvictsLRU verifies the cardinality cap: inserting
// past MaxEntries evicts the least recently used entry (last-access is
// refreshed on hits), and the evicted entry reloads from the source while
// the survivors keep hitting the cache.
func TestDBRegistryMaxEntriesEvictsLRU(t *testing.T) {
	t.Parallel()

	now, advance := fixedClock(time.Unix(1000, 0))
	var calls atomic.Int32
	reg := NewRegistry(nil, WithClock(now), WithLoader(countLoader(&calls)), WithMaxEntries(2)).(*dbRegistry)

	// Fill a and b, refresh a (its last-access moves forward), then insert c:
	// the eviction must drop b (least recently used), not a. Timestamps are
	// advanced between steps so the LRU ordering is never ambiguous.
	reg.ForUser(context.Background(), "usr_a")
	advance(time.Second)
	reg.ForUser(context.Background(), "usr_b")
	advance(time.Second)
	reg.ForUser(context.Background(), "usr_a")
	advance(time.Second)
	reg.ForUser(context.Background(), "usr_c")

	present, size := cacheState(reg, userKey("usr_a"), userKey("usr_b"), userKey("usr_c"))
	if size != 2 || !present[userKey("usr_a")] || !present[userKey("usr_c")] || present[userKey("usr_b")] {
		t.Errorf("cache after eviction: size=%d a=%v b=%v c=%v, want a and c cached, b evicted", size, present[userKey("usr_a")], present[userKey("usr_b")], present[userKey("usr_c")])
	}

	// The survivors keep hitting the cache; the evicted entry reloads from
	// the source on its next access.
	before := calls.Load()
	reg.ForUser(context.Background(), "usr_a")
	reg.ForUser(context.Background(), "usr_c")
	reg.ForUser(context.Background(), "usr_b")
	if got := calls.Load(); got != before+1 {
		t.Errorf("loads = %d, want %d (only the evicted user reloads)", got, before+1)
	}
}

// TestDBRegistryMaxEntriesSweepsExpired verifies the insert-time sweep: when
// all entries are TTL-expired, inserting a new one removes them before any
// eviction is needed, and the swept entries reload on their next access.
func TestDBRegistryMaxEntriesSweepsExpired(t *testing.T) {
	t.Parallel()

	now, advance := fixedClock(time.Unix(1000, 0))
	var calls atomic.Int32
	reg := NewRegistry(nil, WithClock(now), WithLoader(countLoader(&calls)), WithCacheTTL(60*time.Second), WithMaxEntries(2)).(*dbRegistry)

	reg.ForUser(context.Background(), "usr_a")
	reg.ForUser(context.Background(), "usr_b")
	advance(61 * time.Second)

	// Inserting c sweeps the two expired entries first, so no eviction is
	// needed and the cache holds only c.
	reg.ForUser(context.Background(), "usr_c")

	present, size := cacheState(reg, userKey("usr_a"), userKey("usr_b"), userKey("usr_c"))
	if size != 1 || !present[userKey("usr_c")] || present[userKey("usr_a")] || present[userKey("usr_b")] {
		t.Errorf("cache after sweep: size=%d a=%v b=%v c=%v, want only c", size, present[userKey("usr_a")], present[userKey("usr_b")], present[userKey("usr_c")])
	}

	// The swept entries reload from the source on the next access; the fresh
	// one keeps hitting the cache.
	before := calls.Load()
	reg.ForUser(context.Background(), "usr_a")
	reg.ForUser(context.Background(), "usr_c")
	if got := calls.Load(); got != before+1 {
		t.Errorf("loads = %d, want %d (only the swept user reloads)", got, before+1)
	}
}

// TestDBRegistryHitRefreshesLRU verifies a cache hit refreshes the LRU
func TestDBRegistryHitRefreshesLRU(t *testing.T) {
	t.Parallel()

	now, advance := fixedClock(time.Unix(1000, 0))
	var calls atomic.Int32
	reg := NewRegistry(nil, WithClock(now), WithLoader(countLoader(&calls)), WithMaxEntries(2)).(*dbRegistry)

	reg.ForUser(context.Background(), "usr_a")
	reg.ForUser(context.Background(), "usr_b")
	for i := 0; i < 5; i++ {
		advance(time.Second)
		reg.ForUser(context.Background(), "usr_b")
		advance(time.Second)
		reg.ForUser(context.Background(), fmt.Sprintf("usr_new_%d", i))
	}

	present, size := cacheState(reg, userKey("usr_a"), userKey("usr_b"))
	if size != 2 || !present[userKey("usr_b")] {
		t.Errorf("cache: size=%d b=%v, want b retained by the recent hits", size, present[userKey("usr_b")])
	}
	if present[userKey("usr_a")] {
		t.Error("usr_a still cached, want it evicted as the least recently used")
	}
}
