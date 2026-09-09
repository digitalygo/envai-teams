package lab

import (
	"errors"
	"fmt"
	"sync"

	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/metrics"
)

// ErrBudgetExceeded is returned when a provider call would exceed the lab's hard
// budget cap. It is reported as a failed provider call and never retried.
var ErrBudgetExceeded = errors.New("lab: provider budget cap exceeded")

// budget enforces the hard request and cost caps of a Lab. The request cap is
// enforced with an atomic reservation: every real HTTP attempt (chat or models
// metadata) reserves exactly one slot under a mutex AFTER it acquires the
// provider semaphore and BEFORE it issues the request, so concurrent callers can
// never overshoot the configured LiveMaxRequests no matter how they interleave.
// The accumulated cost is read from the Metrics counters (the single source of
// truth), which only grows once a call completes; a call is refused when the
// accumulated cost is already at LiveMaxCostUSD.
type budget struct {
	maxRequests int
	maxCostUSD  float64
	m           *metrics.Metrics

	mu       sync.Mutex
	reserved int
}

func newBudget(maxRequests int, maxCostUSD float64, m *metrics.Metrics) *budget {
	return &budget{maxRequests: maxRequests, maxCostUSD: maxCostUSD, m: m}
}

// reserve atomically reserves exactly one real HTTP attempt (request) slot. It is
// the single gatekeeper of the request cap: exactly LiveMaxRequests requests are
// ever issued, and any caller that cannot reserve fails with ErrBudgetExceeded.
// Both caps are REQUIRED positive hard limits (config.Validate rejects <= 0), so
// there is no unbounded/-1 path. reserve must be called after the provider
// semaphore is acquired and before the request is issued, and is paired
// one-to-one with a real HTTP attempt. The accumulated cost (actual + estimated,
// the single source of truth in Metrics) is read at call time and a call is
// refused when it is already at LiveMaxCostUSD.
func (b *budget) reserve() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.reserved >= b.maxRequests {
		return fmt.Errorf("%w: requests=%d/%d", ErrBudgetExceeded, b.reserved, b.maxRequests)
	}
	if b.m.Snapshot().TotalCostUSD >= b.maxCostUSD {
		return fmt.Errorf("%w: cost=$%.5f/$%.5f", ErrBudgetExceeded, b.m.Snapshot().TotalCostUSD, b.maxCostUSD)
	}
	b.reserved++
	return nil
}
