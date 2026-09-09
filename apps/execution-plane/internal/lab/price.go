package lab

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/provider"
)

// priceCache is a thread-safe cache of the live model pricing resolved from the
// provider /models metadata. Pricing is resolved lazily — never during New — and
// only when a completion reports no usage cost. A successful fetch is cached for
// the lifetime of the Lab; a failed/refused fetch is not cached so a later call
// may retry, but the metadata request is always subject to the provider semaphore
// and the hard budget, so an unconstrained provider can never be hammered.
type priceCache struct {
	mu    sync.Mutex
	model string
	price provider.ModelPrice
	ok    bool
	// fetch is non-nil while a metadata fetch is in flight (single-flight), so
	// concurrent callers wait on that exact fetch instance instead of duplicating
	// the request. Each fetch owns independent result state.
	fetch *priceFetch
}

// priceFetch is a single single-flight metadata fetch. It owns independent result
// state: its done channel and immutable-on-close auditErr belong to exactly that
// fetch, so a waiter can never read another fetch's outcome and a later fetch can
// never overwrite an earlier waiter's result.
type priceFetch struct {
	done     chan struct{}
	auditErr error // immutable once done is closed; written before the close
}

func newPriceCache(model string) *priceCache {
	return &priceCache{model: model}
}

// cached returns the cached pricing if available.
func (c *priceCache) cached() (provider.ModelPrice, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.price, c.ok
}

// cachedPrice returns either the cached pricing or a zero value when not cached.
func (l *Lab) cachedPrice() provider.ModelPrice {
	p, _ := l.prices.cached()
	return p
}

// pricesCached reports whether the model pricing is already cached.
func (l *Lab) pricesCached() bool {
	_, ok := l.prices.cached()
	return ok
}

// beginFetch atomically claims or joins the single-flight fetch. It returns
// (owner, fetch): owner=true when the caller must perform the fetch, owner=false
// when the caller should wait (or read the cache). Both roles receive the exact
// priceFetch instance, so the result each observes is that fetch's own independent
// state; each fetch owns its result and a later fetch never overwrites an earlier
// one. When a price is already cached, fetch is nil and nothing needs waiting for.
func (c *priceCache) beginFetch() (bool, *priceFetch) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ok {
		return false, nil
	}
	if c.fetch != nil {
		return false, c.fetch
	}
	f := &priceFetch{done: make(chan struct{})}
	c.fetch = f
	return true, f
}

// finishFetch records the result on the owned fetch and releases its waiters. It
// is called by the fetch owner with the exact instance beginFetch returned. The
// auditErr is recorded on that object before its done channel closes, so every
// waiter that observes the close reads the SAME immutable result the owner
// computed. A successful fetch caches the price; a failed one leaves it uncached
// so it may be retried. A non-nil auditErr (the metadata audit row could not be
// persisted) is retained on the object for its waiters. For an already-completed
// fetch (stale owner) the call is a no-op: an object's result is immutable after
// close, and its channel is never closed twice.
func (c *priceCache) finishFetch(f *priceFetch, price provider.ModelPrice, ok bool, auditErr error) {
	c.mu.Lock()
	if f != c.fetch {
		// Stale owner / already-completed fetch: the object result is immutable
		// after its done channel closes, so never record or close it again.
		c.mu.Unlock()
		return
	}
	if ok {
		c.price = price
		c.ok = true
	}
	f.auditErr = auditErr
	c.fetch = nil
	c.mu.Unlock()
	close(f.done)
}

// wait waits on the given exact fetch instance. It is context-aware and bounded:
// a waiter returns its context error immediately when its own context is
// cancelled, so a caller whose request is aborted never blocks on a fetch whose
// completion it no longer needs. When that fetch finishes it returns that fetch's
// OWN audit-persistence error (nil when it has no audit problem), so a waiter
// surfaces the SAME terminal outcome as the initiator rather than degrading to
// unknown. A nil fetch means the price is already cached and nothing waits for.
func (c *priceCache) wait(ctx context.Context, f *priceFetch) error {
	if f == nil {
		return nil
	}
	select {
	case <-f.done:
		return f.auditErr
	case <-ctx.Done():
		return ctx.Err()
	}
}

// price resolves the model pricing for a call, fetching it lazily via a metadata
// request when not cached. The metadata request is issued through doMetadata, so
// it is counted by the same semaphore/budget/metrics as every other provider
// call. It returns (price, ok, auditErr): ok=true with a live price when resolved;
// ok=false with a nil auditErr when the metadata request/budget/model failure
// leaves the completion cost unknown (existing unknown-cost behavior); and a
// non-nil auditErr wrapped in errAuditPersistence when the METADATA AUDIT row
// itself could not be persisted — a terminal, permanent failure that the caller
// must propagate rather than silently degrade to unknown.
func (l *Lab) price(ctx context.Context, sessionID, taskID string) (provider.ModelPrice, bool, error) {
	if p, ok := l.prices.cached(); ok {
		return p, true, nil
	}
	owner, f := l.prices.beginFetch()
	if !owner {
		// Another goroutine is fetching; wait on that exact fetch (bounded by this
		// caller's own context) and surface the SAME outcome the initiator computed.
		// If that fetch failed its metadata audit persist, every waiter on it must
		// observe the terminal audit error too — never silently degrade to unknown.
		// A cancelled/bounded caller returns without a price rather than blocking on
		// a fetch it no longer needs. A nil f means the cache already contains a
		// price; wait returns immediately.
		if err := l.prices.wait(ctx, f); err != nil {
			if errors.Is(err, errAuditPersistence) {
				// This same fetch's metadata audit could not be persisted: propagate.
				return provider.ModelPrice{}, false, err
			}
			// Caller context ended while waiting: return without a price.
			return provider.ModelPrice{}, false, nil
		}
		p, ok := l.prices.cached()
		return p, ok, nil
	}
	p, ok, aerr := l.fetchAndCachePrice(ctx, sessionID, taskID)
	l.prices.finishFetch(f, p, ok, aerr)
	return p, ok, aerr
}

// fetchAndCachePrice issues one real models-metadata request (counted by the
// semaphore/budget/metrics path in doMetadata) and returns the pricing for the
// configured model. It returns ok=false with a nil auditErr when the budget
// refuses the request, the request fails, or the model is absent from metadata.
// A non-nil auditErr (wrapped errAuditPersistence) means the metadata audit row
// could not be persisted and is propagated to the caller.
func (l *Lab) fetchAndCachePrice(ctx context.Context, sessionID, taskID string) (provider.ModelPrice, bool, error) {
	var res provider.ModelPrice
	err := l.doMetadata(ctx, sessionID, taskID, func(pctx context.Context) error {
		p, e := l.client.ResolveModelPrice(pctx, l.cfg.OpenRouterModel)
		if e != nil {
			return e
		}
		res = p
		return nil
	})
	if err != nil {
		if errors.Is(err, errAuditPersistence) {
			return provider.ModelPrice{}, false, err
		}
		// Ordinary metadata request/budget/model failure: cost stays unknown.
		return provider.ModelPrice{}, false, nil
	}
	return res, true, nil
}

// doMetadata runs a single models-metadata request body under the same provider
// semaphore, hard budget and metrics accounting as any chat call. It persists a
// models-metadata provider call (counted against the budget and surfaced in
// metrics) and emits the provider_started/provider_finished events. fn performs
// the actual HTTP request and parses its result. The returned error is sanitized;
// when ok=false is returned by the caller the cost of the completion that
// triggered this metadata is recorded as unknown.
func (l *Lab) doMetadata(ctx context.Context, sessionID, taskID string, fn func(context.Context) error) error {
	// The metadata request is itself a real provider call: it competes for the
	// same semaphore and budget as a chat so metadata can never hide requests.
	select {
	case l.sem <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	release := func() { <-l.sem }

	if err := l.budget.reserve(); err != nil {
		release()
		// Budget does not permit the metadata request: the triggering completion
		// must be reported as cost unknown, not failed.
		return err
	}

	start := time.Now()
	l.metrics.BeginCall()
	l.emitProviderEvent(sessionID, taskID, "task.provider_started", start, start, nil)

	// Bound the metadata HTTP request by the ProviderTimeout, independent of any
	// caller deadline, so a hung /models endpoint can never wedge a waiter.
	pcCtx, cancel := context.WithTimeout(ctx, l.cfg.ProviderTimeout)
	err := fn(pcCtx)
	cancel()
	finish := time.Now()

	if err != nil {
		l.metrics.EndCall()
		l.metrics.CallFailed()
		// persistCall records through a bounded cleanup context, so a metadata
		// request whose caller ctx is cancelled still records its provider call.
		perr := l.persistCall(sessionID, taskID, l.cfg.OpenRouterModel, "", provider.Usage{},
			0, provider.CostSourceUnknown, "models metadata error: "+l.sanitizeError(err), start, finish)
		l.emitProviderEvent(sessionID, taskID, "task.provider_finished", start, finish, err)
		release()
		if perr != nil {
			// The metadata request failed AND its audit row could not be persisted:
			// a terminal, permanent audit failure, propagated (never unknown).
			return fmt.Errorf("%w: metadata audit: %v", errAuditPersistence, perr)
		}
		return err
	}

	// Persist the successful metadata call via a bounded cleanup context so it is
	// never dropped by the same cancellation that bounds the caller ctx. The audit
	// row must be durable before success is reported; on failure the metadata
	// attempt is marked failed honestly and a terminal permanent error is returned
	// so lazy price resolution propagates it instead of degrading to unknown.
	perr := l.persistCall(sessionID, taskID, l.cfg.OpenRouterModel, l.cfg.OpenRouterModel, provider.Usage{},
		0, provider.CostSourceUnknown, "models metadata", start, finish)
	l.metrics.EndCall()
	if perr != nil {
		l.metrics.CallFailed()
	}
	// Never emit a success-shaped finished event when persistence failed: the
	// finished event carries the audit error so the timeline honestly reflects the
	// metadata attempt that could not be durably recorded.
	l.emitProviderEvent(sessionID, taskID, "task.provider_finished", start, finish, perr)
	release()
	if perr != nil {
		return fmt.Errorf("%w: metadata audit: %v", errAuditPersistence, perr)
	}
	return nil
}
