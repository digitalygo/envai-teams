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

const testProjectID = "prj_01ARZ3NDEKTSV4RRFFQ69G5FAV"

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
	return func(_ context.Context, projectID string) ([]Definition, error) {
		calls.Add(1)
		return []Definition{{Name: projectID}}, nil
	}
}

func mustForProject(t *testing.T, reg Registry, projectID string) {
	t.Helper()
	if _, err := reg.ForProject(context.Background(), projectID); err != nil {
		t.Fatalf("ForProject(%q): %v", projectID, err)
	}
}

func TestDBRegistryLoadsAndCaches(t *testing.T) {
	t.Parallel()

	now, _ := fixedClock(time.Unix(1000, 0))
	var calls atomic.Int32
	reg := NewRegistry(nil, WithClock(now), WithLoader(countLoader(&calls)))

	first, err := reg.ForProject(context.Background(), testProjectID)
	if err != nil {
		t.Fatalf("ForProject() error = %v", err)
	}
	if calls.Load() != 1 {
		t.Errorf("loads = %d, want 1", calls.Load())
	}
	if len(first) != 1 || first[0].Name != testProjectID {
		t.Errorf("first = %+v", first)
	}

	// Second call within the TTL must hit the cache.
	second, err := reg.ForProject(context.Background(), testProjectID)
	if err != nil {
		t.Fatalf("ForProject() error = %v", err)
	}
	if calls.Load() != 1 {
		t.Errorf("loads = %d after cache hit, want 1", calls.Load())
	}
	if len(second) != 1 || second[0].Name != testProjectID {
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

			if _, err := reg.ForProject(context.Background(), testProjectID); err != nil {
				t.Fatalf("first ForProject() error = %v", err)
			}
			advance(tt.advance)
			if _, err := reg.ForProject(context.Background(), testProjectID); err != nil {
				t.Fatalf("second ForProject() error = %v", err)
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
		if _, err := reg.ForProject(context.Background(), testProjectID); err != nil {
			t.Fatalf("ForProject() error = %v", err)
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
	loader := func(_ context.Context, projectID string) ([]Definition, error) {
		calls.Add(1)
		<-release
		return []Definition{{Name: projectID}}, nil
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
			defs, err := reg.ForProject(context.Background(), testProjectID)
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
		if len(r.defs) != 1 || r.defs[0].Name != testProjectID {
			t.Errorf("caller %d defs = %+v", i, r.defs)
		}
	}
}

func TestDBRegistryProjectIsolation(t *testing.T) {
	t.Parallel()

	now, _ := fixedClock(time.Unix(1000, 0))
	var calls atomic.Int32
	reg := NewRegistry(nil, WithClock(now), WithLoader(countLoader(&calls)))

	projects := []string{
		testProjectID,
		"prj_other",
		"prj_third",
	}
	for _, project := range projects {
		defs, err := reg.ForProject(context.Background(), project)
		if err != nil {
			t.Fatalf("ForProject(%q) error = %v", project, err)
		}
		if len(defs) != 1 || defs[0].Name != project {
			t.Errorf("%s: defs = %+v, want tool named %q", project, defs, project)
		}
	}
	// A second round within the TTL must all hit the cache.
	for _, project := range projects {
		if _, err := reg.ForProject(context.Background(), project); err != nil {
			t.Fatalf("second ForProject(%q) error = %v", project, err)
		}
	}
	if calls.Load() != int32(len(projects)) {
		t.Errorf("loads = %d, want %d (one per project)", calls.Load(), len(projects))
	}
}

func TestDBRegistryErrorFailClosed(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32
	loader := func(_ context.Context, projectID string) ([]Definition, error) {
		if calls.Add(1) == 1 {
			return nil, errors.New("db down")
		}
		return []Definition{{Name: projectID}}, nil
	}
	reg := NewRegistry(nil, WithLoader(loader))

	_, err := reg.ForProject(context.Background(), testProjectID)
	if err == nil {
		t.Fatal("ForProject() error = nil, want propagated db error (fail-closed)")
	}

	defs, err := reg.ForProject(context.Background(), testProjectID)
	if err != nil {
		t.Fatalf("second ForProject() error = %v, want success after transient failure", err)
	}
	if len(defs) != 1 || defs[0].Name != testProjectID {
		t.Errorf("defs = %+v", defs)
	}
}

func TestDBRegistryContextCancelDoesNotPoison(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32
	release := make(chan struct{})
	loader := func(_ context.Context, projectID string) ([]Definition, error) {
		calls.Add(1)
		<-release
		return []Definition{{Name: projectID}}, nil
	}
	reg := NewRegistry(nil, WithLoader(loader))

	ctxA, cancelA := context.WithCancel(context.Background())
	cancelA()
	if _, err := reg.ForProject(ctxA, testProjectID); !errors.Is(err, context.Canceled) {
		t.Fatalf("ForProject(cancelled ctx) error = %v, want context.Canceled", err)
	}

	done := make(chan struct{})
	var defs []Definition
	var loadErr error
	go func() {
		defer close(done)
		defs, loadErr = reg.ForProject(context.Background(), testProjectID)
	}()
	deadline := time.Now().Add(5 * time.Second)
	for calls.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	close(release)
	<-done

	if loadErr != nil {
		t.Fatalf("ForProject() after cancel error = %v, want success", loadErr)
	}
	if len(defs) != 1 || defs[0].Name != testProjectID {
		t.Errorf("defs = %+v", defs)
	}
	if got := calls.Load(); got != 2 {
		t.Errorf("loads = %d, want 2 (one cancelled flight, one live load)", got)
	}
	if _, err := reg.ForProject(context.Background(), testProjectID); err != nil {
		t.Fatalf("cached ForProject() error = %v", err)
	}
	if got := calls.Load(); got != 2 {
		t.Errorf("loads = %d after cache hit, want 2 (no reload)", got)
	}
}

var toolCols = []string{"name", "description", "parameters", "timeout_seconds", "pii"}

func TestDBRegistryQuery(t *testing.T) {
	t.Parallel()

	mock, err := pgxmock.NewPool()
	if err != nil {
		t.Fatalf("pgxmock.NewPool() error = %v", err)
	}
	now, _ := fixedClock(time.Unix(1000, 0))
	reg := NewRegistry(mock, WithClock(now))

	mock.ExpectQuery(regexp.QuoteMeta(projectToolsSQL)).
		WithArgs(testProjectID).
		WillReturnRows(pgxmock.NewRows(toolCols).
			AddRow("send_email", "Send an email", `{"type":"object","required":["to"]}`, 120, `{"input":{"/to":"required"}}`).
			AddRow("lookup_order", nil, `{}`, 30, `{}`))

	defs, err := reg.ForProject(context.Background(), testProjectID)
	if err != nil {
		t.Fatalf("ForProject() error = %v", err)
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
	if _, err := reg.ForProject(context.Background(), testProjectID); err != nil {
		t.Fatalf("second ForProject() error = %v", err)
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

	mock.ExpectQuery(regexp.QuoteMeta(projectToolsSQL)).
		WithArgs(testProjectID).
		WillReturnError(errors.New("db down"))

	_, err = reg.ForProject(context.Background(), testProjectID)
	if err == nil {
		t.Fatal("ForProject() error = nil, want propagated db error")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unexpected db queries: %v", err)
	}
}

func cacheState(r *dbRegistry, projects ...cacheKey) (present map[cacheKey]bool, size int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	present = make(map[cacheKey]bool, len(projects))
	for _, k := range projects {
		_, present[k] = r.entries[k]
	}
	return present, len(r.entries)
}

func projectKey(projectID string) cacheKey {
	return cacheKey{projectID: projectID}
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
	mustForProject(t, reg, "prj_a")
	advance(time.Second)
	mustForProject(t, reg, "prj_b")
	advance(time.Second)
	mustForProject(t, reg, "prj_a")
	advance(time.Second)
	mustForProject(t, reg, "prj_c")

	present, size := cacheState(reg, projectKey("prj_a"), projectKey("prj_b"), projectKey("prj_c"))
	if size != 2 || !present[projectKey("prj_a")] || !present[projectKey("prj_c")] || present[projectKey("prj_b")] {
		t.Errorf("cache after eviction: size=%d a=%v b=%v c=%v, want a and c cached, b evicted", size, present[projectKey("prj_a")], present[projectKey("prj_b")], present[projectKey("prj_c")])
	}

	// The survivors keep hitting the cache; the evicted entry reloads from
	// the source on its next access.
	before := calls.Load()
	mustForProject(t, reg, "prj_a")
	mustForProject(t, reg, "prj_c")
	mustForProject(t, reg, "prj_b")
	if got := calls.Load(); got != before+1 {
		t.Errorf("loads = %d, want %d (only the evicted project reloads)", got, before+1)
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

	mustForProject(t, reg, "prj_a")
	mustForProject(t, reg, "prj_b")
	advance(61 * time.Second)

	// Inserting c sweeps the two expired entries first, so no eviction is
	// needed and the cache holds only c.
	mustForProject(t, reg, "prj_c")

	present, size := cacheState(reg, projectKey("prj_a"), projectKey("prj_b"), projectKey("prj_c"))
	if size != 1 || !present[projectKey("prj_c")] || present[projectKey("prj_a")] || present[projectKey("prj_b")] {
		t.Errorf("cache after sweep: size=%d a=%v b=%v c=%v, want only c", size, present[projectKey("prj_a")], present[projectKey("prj_b")], present[projectKey("prj_c")])
	}

	// The swept entries reload from the source on the next access; the fresh
	// one keeps hitting the cache.
	before := calls.Load()
	mustForProject(t, reg, "prj_a")
	mustForProject(t, reg, "prj_c")
	if got := calls.Load(); got != before+1 {
		t.Errorf("loads = %d, want %d (only the swept project reloads)", got, before+1)
	}
}

// TestDBRegistryHitRefreshesLRU verifies a cache hit refreshes the LRU
func TestDBRegistryHitRefreshesLRU(t *testing.T) {
	t.Parallel()

	now, advance := fixedClock(time.Unix(1000, 0))
	var calls atomic.Int32
	reg := NewRegistry(nil, WithClock(now), WithLoader(countLoader(&calls)), WithMaxEntries(2)).(*dbRegistry)

	mustForProject(t, reg, "prj_a")
	mustForProject(t, reg, "prj_b")
	for i := 0; i < 5; i++ {
		advance(time.Second)
		mustForProject(t, reg, "prj_b")
		advance(time.Second)
		mustForProject(t, reg, fmt.Sprintf("prj_new_%d", i))
	}

	present, size := cacheState(reg, projectKey("prj_a"), projectKey("prj_b"))
	if size != 2 || !present[projectKey("prj_b")] {
		t.Errorf("cache: size=%d b=%v, want b retained by the recent hits", size, present[projectKey("prj_b")])
	}
	if present[projectKey("prj_a")] {
		t.Error("prj_a still cached, want it evicted as the least recently used")
	}
}
