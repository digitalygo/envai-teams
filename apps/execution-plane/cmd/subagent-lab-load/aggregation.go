package main

// Report aggregation for the subagent-lab-load driver. This file owns the pure
// folding of persisted provider calls into loadreport.Metrics (costs, tokens,
// latency, provider/cost-source sets, busy/overlap windows) plus the metrics
// snapshot deltas used to compute scope (per-batch and whole-run) totals.

import (
	"context"
	"fmt"
	"strings"

	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab"
	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/loadreport"
	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/metrics"
	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/provider"
	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/store"
)

// aggregateMetrics computes the Metrics for a batch's session ids from the store
// and from the metrics snapshot delta between a batch's before/after boundaries.
// The provider-concurrency peak is derived from the PERSISTED real request-window
// overlap of this scope's provider calls; it does not carry cumulative metrics
// from other batches. Providers and cost sources are deduplicated. Unknown-cost
// calls are counted explicitly so the budget/proof accounting is honest.
func aggregateMetrics(ctx context.Context, l *lab.Lab, sessionIDs []string, deltaBefore, deltaAfter metrics.Snapshot) (loadreport.Metrics, error) {
	m := loadreport.Metrics{}
	m.RequestsAttempted = deltaAfter.ProviderCallsTotal - deltaBefore.ProviderCallsTotal
	m.RequestsFailed = deltaAfter.ProviderCallsFailed - deltaBefore.ProviderCallsFailed
	suc := m.RequestsAttempted - m.RequestsFailed
	if suc < 0 {
		suc = 0
	}
	m.RequestsSucceeded = suc
	m.TasksCompleted = deltaAfter.TasksCompleted - deltaBefore.TasksCompleted
	m.TasksCancelled = deltaAfter.TasksCancelled - deltaBefore.TasksCancelled
	// Persistence-degradation counters are monotonic metric counters, so the scope
	// delta is exactly this scope's own loss (never carried from other batches).
	// A nonzero value means timeline events or resource samples were silently
	// dropped by the store, which invalidates the evidence for this scope.
	m.EventPersistenceFailures = deltaAfter.EventPersistenceFailures - deltaBefore.EventPersistenceFailures
	m.ResourceSamplePersistenceFailures = deltaAfter.ResourceSamplePersistenceFailures - deltaBefore.ResourceSamplePersistenceFailures

	var lat []float64
	var windows []loadreport.Interval
	persistedCount := 0
	for _, sid := range sessionIDs {
		calls, err := l.Store().ProviderCalls(ctx, sid)
		if err != nil {
			return m, fmt.Errorf("provider calls for %s: %w", sid, err)
		}
		for _, c := range calls {
			persistedCount++
			applyProviderCall(&m, c, &windows, &lat)
		}
	}
	m.ProviderConcurrencyPeak = loadreport.OverlapPeak(windows)
	m.Providers = loadreport.SortStrings(loadreport.UniqueStrings(m.Providers))
	m.CostSource = loadreport.SortStrings(loadreport.UniqueStrings(m.CostSource))
	if len(lat) > 0 {
		if v := loadreport.Percentile(append([]float64(nil), lat...), 50); !nan(v) {
			m.LatencyP50 = &v
		}
		if v := loadreport.Percentile(append([]float64(nil), lat...), 95); !nan(v) {
			m.LatencyP95 = &v
		}
	}
	// Metrics-reported provider-call attempts must equal the persisted provider-call
	// rows for this scope. A mismatch means a call is attempted but
	// never recorded (or an extra row fully appears without a metric), so the
	// aggregation cannot be trusted and drift cannot hide. This is surfaced for
	// every scope (each batch and the whole-run totals), never only at cleanup.
	if m.RequestsAttempted != persistedCount {
		return m, fmt.Errorf(
			"provider-call accounting drift: metrics reported %d attempted provider calls but the store persisted %d call rows for this scope; aggregation cannot be trusted",
			m.RequestsAttempted, persistedCount)
	}
	return m, nil
}

// isMetadataNote reports whether a persisted provider-call note identifies a
// non-completion /models metadata request (as opposed to a chat completion).
// Successful metadata calls record the exact note "models metadata"; failed
// metadata calls record "models metadata error: ...".
func isMetadataNote(note string) bool {
	return note == "models metadata" || strings.HasPrefix(note, "models metadata error:")
}

// isFailedNote reports whether a persisted provider-call note denotes a FAILED
// call. The lab records failed attempts with CostSourceUnknown and a note
// prefixed "error:" (e.g. "error: provider: request: context canceled"), distinct
// from a successful-but-unpriced completion whose note is empty.
func isFailedNote(note string) bool {
	return strings.HasPrefix(note, "error:")
}

// applyProviderCall folds a single persisted provider call into the running
// aggregation m. It returns 1 (the persisted row contributes to the scope's
// persisted count). Non-completion /models metadata GETs are counted separately
// under MetadataCalls/MetadataFailed and are NEVER treated as billed completions:
// they carry no tokens, no real cost, and are never an unknown-cost completion
// (so a metadata call can never invalidate the cost proof). A genuine chat
// completion whose cost is unknown still increments UnknownCostCalls and fails
// the cost proof centrally. Metadata windows still contribute to the provider
// busy/overlap window but not to completion latency.
func applyProviderCall(m *loadreport.Metrics, c store.ProviderCall, windows *[]loadreport.Interval, lat *[]float64) int {
	if isMetadataNote(c.Note) {
		m.MetadataCalls++
		if strings.HasPrefix(c.Note, "models metadata error:") {
			m.MetadataFailed++
		}
		*windows = append(*windows, loadreport.Interval{Start: c.StartedAt, End: c.FinishedAt})
		return 1
	}
	// A FAILED provider call (persisted with CostSourceUnknown and a note prefixed
	// "error:") is already accounted in requests_failed and carries no billable
	// cost to prove. Its busy window still contributes to the provider overlap
	// peak, but it adds no tokens, no providers/cost-sources, and is never an
	// unknown-cost completion. Only successful-but-unpriced completions may fail
	// the cost proof.
	if isFailedNote(c.Note) {
		*windows = append(*windows, loadreport.Interval{Start: c.StartedAt, End: c.FinishedAt})
		return 1
	}
	if c.Model != "" {
		m.Providers = append(m.Providers, c.Model)
	}
	if c.CostSource != "" {
		m.CostSource = append(m.CostSource, string(c.CostSource))
	}
	m.PromptTokens += int64(c.Usage.PromptTokens)
	m.CompletionTokens += int64(c.Usage.CompletionTokens)
	m.ReasoningTokens += int64(c.Usage.ReasoningTokens)
	m.TotalTokens += int64(c.Usage.TotalTokens)
	switch c.CostSource {
	case provider.CostSourceActual:
		m.ActualCostUSD += c.CostUSD
	case provider.CostSourceEstimated:
		m.EstimatedCostUSD += c.CostUSD
	case provider.CostSourceUnknown:
		// A genuine chat completion whose cost remains unknown still counts as an
		// unknown-cost call (and fails the cost proof centrally); only metadata
		// calls are exempt via the isMetadataNote branch above.
		m.UnknownCostUSD += c.CostUSD
		m.UnknownCostCalls++
	}
	d := c.FinishedAt.Sub(c.StartedAt)
	if d > 0 {
		*lat = append(*lat, float64(d.Milliseconds()))
	}
	*windows = append(*windows, loadreport.Interval{Start: c.StartedAt, End: c.FinishedAt})
	return 1
}

func nan(f float64) bool { return f != f }
