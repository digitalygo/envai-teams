package lab

// Deterministic, OFFLINE tests for the single-flight price-cache synchronization
// (concurrent waiters must observe the SAME per-fetch audit outcome as the
// initiator, never a silent degrade to unknown) and for the metadata-success-path
// finished event honesty (a persistence failure emits the finished event carrying
// the audit error, never a success-shaped nil). All provider traffic is a local
// httptest server, so nothing is paid and nothing leaves the machine.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/provider"

	_ "modernc.org/sqlite"
)

// TestPriceAuditPropagatesToWaiter pins that when a single metadata fetch's audit
// row cannot be persisted, BOTH the initiator and the waiter sharing that one
// single-flight fetch observe the same terminal errAuditPersistence — the waiter
// never silently degrades to unknown. Exactly one caller claims the in-flight
// fetch (held open by the gated handler); the other is guaranteed to wait on that
// same fetch and must surface its per-fetch audit outcome.
func TestPriceAuditPropagatesToWaiter(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-release // hold the single fetch in flight so exactly one is shared
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(modelsBody))
	}))
	defer srv.Close()

	l := auditLab(t, srv, nil) // store closed: the metadata audit row cannot persist

	ctx := context.Background()
	initRes := make(chan error, 1)
	waiterRes := make(chan error, 1)
	go func() {
		_, _, err := l.price(ctx, "ses", "task")
		initRes <- err
	}()
	go func() {
		_, _, err := l.price(ctx, "ses", "task")
		waiterRes <- err
	}()
	// Release the held fetch: whichever caller claimed it finishes with an audit
	// failure, and the other — a guaranteed waiter on that same fetch — must read
	// the SAME per-fetch audit outcome.
	close(release)

	if err := <-initRes; !errors.Is(err, errAuditPersistence) {
		t.Errorf("initiator price error = %v, want errAuditPersistence", err)
	}
	if err := <-waiterRes; !errors.Is(err, errAuditPersistence) {
		t.Errorf("waiter price error = %v, want errAuditPersistence (must not degrade to unknown)", err)
	}
	// The audit failure must not be cached: a later call may still retry.
	if l.pricesCached() {
		t.Error("audit-failed fetch cached a price (must stay retryable)")
	}
}

// TestPriceAuditAllConcurrentCallersSeeSameError stresses the single-flight with
// several concurrent callers: every one of them — whatever role the scheduler
// assigns — must observe errAuditPersistence. Even callers that arrive after the
// first fetch completes and claim a fresh fetch re-run the audit failure (the
// store stays closed), so NO caller can ever record a silent unknown.
func TestPriceAuditAllConcurrentCallersSeeSameError(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-release
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(modelsBody))
	}))
	defer srv.Close()

	l := auditLab(t, srv, nil)

	const workers = 6
	results := make([]error, workers)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			_, _, err := l.price(context.Background(), "ses", "task")
			results[i] = err
		}(i)
	}
	close(start)
	close(release)
	wg.Wait()

	for i := range results {
		if !errors.Is(results[i], errAuditPersistence) {
			t.Errorf("price caller %d error = %v, want errAuditPersistence (no silent unknown)", i, results[i])
		}
	}
	if l.pricesCached() {
		t.Error("audit-failed fetch cached a price")
	}
}

// TestPriceCacheFetchAuditStatePerFetch pins the per-fetch audit-state lifecycle
// directly (no network): each fetch owns independent result state, an audit-failed
// fetch stays uncached (retryable later), and only a successful fetch primes the
// cache for the lifetime of the Lab. It is fully deterministic with zero
// concurrency.
func TestPriceCacheFetchAuditStatePerFetch(t *testing.T) {
	c := newPriceCache("test/model")
	auditErr := fmt.Errorf("%w: metadata audit: probe", errAuditPersistence)

	// First fetch: audit failure. Not cached, but a later call can claim a new fetch.
	owner, f := c.beginFetch()
	if !owner {
		t.Fatal("expected to claim the first fetch")
	}
	c.finishFetch(f, provider.ModelPrice{}, false, auditErr)
	// A waiter on this exact fetch reads its own immutable audit error.
	if err := c.wait(context.Background(), f); !errors.Is(err, auditErr) {
		t.Errorf("waiter on first fetch = %v, want auditErr", err)
	}
	if p, ok := c.cached(); ok {
		t.Errorf("audit-failed fetch cached a price: %+v", p)
	}

	// A new fetch owns independent result state and stays retryable.
	owner, f2 := c.beginFetch()
	if !owner {
		t.Fatal("expected to claim the next fetch (audit failure must be retryable)")
	}
	c.finishFetch(f2, provider.ModelPrice{}, false, auditErr)
	if p, ok := c.cached(); ok {
		t.Errorf("second audit-failed fetch cached a price: %+v", p)
	}

	// A successful fetch DOES prime the cache for the lifetime of the Lab.
	owner, f3 := c.beginFetch()
	if !owner {
		t.Fatal("expected to claim a successful fetch")
	}
	c.finishFetch(f3, provider.ModelPrice{PromptUSD: 1}, true, nil)
	if p, ok := c.cached(); !ok || p.PromptUSD != 1 {
		t.Errorf("cached after successful fetch = ok=%v price=%+v, want primed", ok, p)
	}
}

// TestPriceAuditResultSurvivesLaterFetch pins the current fetch-result-isolation
// contract: each fetch owns independent result state, so closing one fetch never
// touches another's outcome. Fetch A finishes with an audit error; before waiter
// A reads the result, fetch B begins and finishes with a nil ordinary outcome;
// waiter A — holding its exact A object — still observes A's own
// errAuditPersistence, never another fetch's nil. Fully deterministic: no
// goroutines, exact objects held directly.
func TestPriceAuditResultSurvivesLaterFetch(t *testing.T) {
	c := newPriceCache("test/model")
	auditErr := fmt.Errorf("%w: metadata audit: probe", errAuditPersistence)

	// Fetch A completes with an audit failure, but its waiter has not read it yet.
	ownerA, fA := c.beginFetch()
	if !ownerA {
		t.Fatal("expected to claim fetch A")
	}
	c.finishFetch(fA, provider.ModelPrice{}, false, auditErr)

	// Before waiter A reads, fetch B begins and finishes with a nil ordinary
	// failure (not cached, still retryable). It must not touch A's result.
	ownerB, fB := c.beginFetch()
	if !ownerB {
		t.Fatal("expected to claim fetch B after A completed")
	}
	c.finishFetch(fB, provider.ModelPrice{}, false, nil)

	// Waiter A, holding its exact A object, still reads A's own audit error.
	if err := c.wait(context.Background(), fA); !errors.Is(err, auditErr) {
		t.Errorf("waiter A = %v, want errAuditPersistence (later fetch overwrote A's result)", err)
	}
	// Fetch B's result is its own: no audit error.
	if err := c.wait(context.Background(), fB); err != nil {
		t.Errorf("waiter B = %v, want nil (each fetch owns independent result state)", err)
	}
	// Neither an audit failure nor a nil frees the cache: still retryable.
	if _, ok := c.cached(); ok {
		t.Error("failed fetches cached a price")
	}
}

// dropAuditTable selectively breaks ONLY the provider_calls audit table on an
// on-disk store (via a second connection), so RecordProviderCallWindow fails while
// the events/timeline append still works — enabling a selective audit-persistence
// failure test.
func dropAuditTable(t *testing.T, dbPath string) {
	t.Helper()
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open audit db: %v", err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.Exec("DROP TABLE provider_calls"); err != nil {
		t.Fatalf("drop provider_calls: %v", err)
	}
}

// TestMetadataAuditFailureEmittedFinishedEventWithError verifies the current
// contract: on the metadata SUCCESS path, when the metadata audit row cannot be
// persisted, the task.provider_finished event must carry the audit error — never
// a success-shaped nil. It uses a SELECTIVE failure: only the provider_calls table
// is dropped, so persistCall fails while the timeline event append still succeeds
// and can be read back.
func TestMetadataAuditFailureEmittedFinishedEventWithError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(modelsBody))
	}))
	defer srv.Close()

	l, dbPath := onDiskLab(t)
	l.client = provider.NewOpenRouterClient("sk-audit-test", srv.URL+"/chat/completions")
	if err := l.store.CreateSession(context.Background(), "ses_md"); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	dropAuditTable(t, dbPath)

	err := l.doMetadata(context.Background(), "ses_md", "task_md", func(pctx context.Context) error {
		_, e := l.client.ResolveModelPrice(pctx, l.cfg.OpenRouterModel)
		return e
	})
	if !errors.Is(err, errAuditPersistence) {
		t.Fatalf("doMetadata with provider_calls dropped = %v, want errAuditPersistence", err)
	}

	evs, err := l.store.Events(context.Background(), "ses_md", 0)
	if err != nil {
		t.Fatalf("Events: %v", err)
	}
	found := false
	var finishedPayload string
	for i := range evs {
		if evs[i].Type == "task.provider_finished" {
			found = true
			finishedPayload = evs[i].Payload
		}
	}
	if !found {
		t.Fatal("no task.provider_finished event persisted")
	}
	if !strings.Contains(finishedPayload, `"error":`) {
		t.Errorf("provider_finished event lacks the audit error payload: %q", finishedPayload)
	}
}
