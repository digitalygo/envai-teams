// Package metrics provides atomic counters for the lab and a bounded, race-free
// Snapshot used by the live suite to enforce budgets, concurrency limits and the
// provider-parallelism assertions.
package metrics

import (
	"math"
	"runtime"
	"sync/atomic"
)

// costScale is the fixed-point scale used for the atomic cost counter. Real
// OpenRouter micro-costs are on the order of $0.0001–$0.01; a cents (×100)
// integer scale would truncate those micro-costs to zero. The nanodollar (×1e9)
// scale preserves micro-costs while staying safely within int64 range.
const costScale = int64(1e9)

// Snapshot is a point-in-time view of lab metrics. The zero value is meaningful
// (all counters zero) and is consumed by the live harness for budgeting and
// assertions.
type Snapshot struct {
	SessionsActive                 int     `json:"sessions_active"`
	TasksQueued                    int     `json:"tasks_queued"`
	TasksRunning                   int     `json:"tasks_running"`
	TasksCompleted                 int     `json:"tasks_completed"`
	TasksFailed                    int     `json:"tasks_failed"`
	TasksCancelled                 int     `json:"tasks_cancelled"`
	ProviderCallsInFlight          int     `json:"provider_calls_in_flight"`
	ProviderCallsTotal             int     `json:"provider_calls_total"`
	ProviderCallsFailed            int     `json:"provider_calls_failed"`
	MaxObservedProviderConcurrency int     `json:"max_observed_provider_concurrency"`
	GoroutinesCurrent              int     `json:"goroutines_current"`
	PendingSessionEvents           int     `json:"pending_session_events"`
	BackgroundQueueDepth           int     `json:"background_queue_depth"`
	RequestsAttempted              int     `json:"requests_attempted"`
	TotalCostUSD                   float64 `json:"total_cost_usd"`
	// EventPersistenceFailures counts best-effort timeline events (task.*,
	// background_*, provider_* and task.rejected) that the store could not append.
	EventPersistenceFailures int `json:"event_persistence_failures"`
	// ResourceSamplePersistenceFailures counts best-effort resource samples the
	// store could not record. Both counters let a degradation surface via /metrics
	// and let live/load assertions fail on a nonzero value.
	ResourceSamplePersistenceFailures int `json:"resource_sample_persistence_failures"`
}

// Metrics records counters atomically so it is safe for concurrent use by the
// parent and child goroutines of many sessions.
type Metrics struct {
	sessionsActive                    atomic.Int64
	tasksQueued                       atomic.Int64
	tasksRunning                      atomic.Int64
	tasksCompleted                    atomic.Int64
	tasksFailed                       atomic.Int64
	tasksCancelled                    atomic.Int64
	callsInFlight                     atomic.Int64
	callsTotal                        atomic.Int64
	callsFailed                       atomic.Int64
	maxConcurrency                    atomic.Int64
	pendingEvents                     atomic.Int64
	bgQueueDepth                      atomic.Int64
	requestsAttempted                 atomic.Int64
	totalCost                         atomic.Int64 // nanodollars fixed-point to keep it atomic
	eventPersistenceFailures          atomic.Int64
	resourceSamplePersistenceFailures atomic.Int64
}

// New returns an initialized Metrics.
func New() *Metrics { return &Metrics{} }

// Snapshot returns a consistent-enough point-in-time view. GoroutinesCurrent is
// sampled from the runtime at call time.
func (m *Metrics) Snapshot() Snapshot {
	return Snapshot{
		SessionsActive:                    int(m.sessionsActive.Load()),
		TasksQueued:                       int(m.tasksQueued.Load()),
		TasksRunning:                      int(m.tasksRunning.Load()),
		TasksCompleted:                    int(m.tasksCompleted.Load()),
		TasksFailed:                       int(m.tasksFailed.Load()),
		TasksCancelled:                    int(m.tasksCancelled.Load()),
		ProviderCallsInFlight:             int(m.callsInFlight.Load()),
		ProviderCallsTotal:                int(m.callsTotal.Load()),
		ProviderCallsFailed:               int(m.callsFailed.Load()),
		MaxObservedProviderConcurrency:    int(m.maxConcurrency.Load()),
		GoroutinesCurrent:                 runtime.NumGoroutine(),
		PendingSessionEvents:              int(m.pendingEvents.Load()),
		BackgroundQueueDepth:              int(m.bgQueueDepth.Load()),
		RequestsAttempted:                 int(m.requestsAttempted.Load()),
		TotalCostUSD:                      float64(m.totalCost.Load()) / float64(costScale),
		EventPersistenceFailures:          int(m.eventPersistenceFailures.Load()),
		ResourceSamplePersistenceFailures: int(m.resourceSamplePersistenceFailures.Load()),
	}
}

// SessionActive increments the active session count.
func (m *Metrics) SessionActive() { m.sessionsActive.Add(1) }

// SessionClosed decrements the active session count, never below zero.
func (m *Metrics) SessionClosed() { decNonNegative(&m.sessionsActive) }

// BeginCall is called when a provider call starts; it tracks in-flight count and
// the observed peak concurrency.
func (m *Metrics) BeginCall() {
	in := m.callsInFlight.Add(1)
	m.callsTotal.Add(1)
	for {
		cur := m.maxConcurrency.Load()
		if in <= cur {
			break
		}
		if m.maxConcurrency.CompareAndSwap(cur, in) {
			break
		}
	}
}

// EndCall is called when a provider call finishes; the in-flight gauge never
// drops below zero.
func (m *Metrics) EndCall() { decNonNegative(&m.callsInFlight) }

// CallFailed records a failed provider call.
func (m *Metrics) CallFailed() { m.callsFailed.Add(1) }

// AddCost accumulates reported/estimated cost in USD (fixed-point nanodollars),
// preserving real micro-costs in full (not rounded to whole cents). Non-finite
// (NaN, ±Inf) and negative amounts are ignored so a bad/negative price can never
// corrupt or decrement the accumulated cost.
func (m *Metrics) AddCost(usd float64) {
	if math.IsNaN(usd) || math.IsInf(usd, 0) || usd < 0 {
		return
	}
	m.totalCost.Add(int64(math.Round(usd * float64(costScale))))
}

// TaskQueued, TaskRunning and the terminal counters adjust task gauges. Each
// decrement never drives a gauge below zero.
func (m *Metrics) TaskQueued() { m.tasksQueued.Add(1) }
func (m *Metrics) TaskRunning() {
	decNonNegative(&m.tasksQueued)
	m.tasksRunning.Add(1)
}
func (m *Metrics) TaskCompleted() {
	decNonNegative(&m.tasksRunning)
	m.tasksCompleted.Add(1)
}
func (m *Metrics) TaskFailed() {
	decNonNegative(&m.tasksRunning)
	m.tasksFailed.Add(1)
}
func (m *Metrics) TaskCancelled() {
	decNonNegative(&m.tasksRunning)
	m.tasksCancelled.Add(1)
}

// TaskQueuedCancelled accounts for a task that remains queued (never starts running) when cancellation occurs.
func (m *Metrics) TaskQueuedCancelled() {
	decNonNegative(&m.tasksQueued)
	m.tasksCancelled.Add(1)
}

// PendingEventsSet adjusts the number of synthetic background events pending,
// clamped at zero so the gauge never goes negative.
func (m *Metrics) PendingEventsSet(delta int) { addClamped(&m.pendingEvents, int64(delta)) }

// BackgroundQueueSet adjusts the background task queue depth, clamped at zero so
// the gauge never goes negative.
func (m *Metrics) BackgroundQueueSet(delta int) { addClamped(&m.bgQueueDepth, int64(delta)) }

// RequestsAttempted counts outer lab HTTP/session requests attempted.
func (m *Metrics) RequestAttempted() { m.requestsAttempted.Add(1) }

// EventPersistenceFailure records one best-effort timeline event the store could
// not append. It is a monotonic degradation counter, never a gauge.
func (m *Metrics) EventPersistenceFailure() { m.eventPersistenceFailures.Add(1) }

// ResourceSamplePersistenceFailure records one best-effort resource sample the
// store could not record. It is a monotonic degradation counter, never a gauge.
func (m *Metrics) ResourceSamplePersistenceFailure() { m.resourceSamplePersistenceFailures.Add(1) }

// decNonNegative decrements an atomic counter by one only when it is positive, so
// gauges never drop below zero even on redundant/erroneous close calls.
func decNonNegative(a *atomic.Int64) {
	for {
		cur := a.Load()
		if cur <= 0 {
			return
		}
		if a.CompareAndSwap(cur, cur-1) {
			return
		}
	}
}

// addClamped adds a signed delta to an atomic gauge, clamping the result at zero
// so a gauge never becomes negative.
func addClamped(a *atomic.Int64, delta int64) {
	for {
		cur := a.Load()
		next := cur + delta
		if next < 0 {
			next = 0
		}
		if a.CompareAndSwap(cur, next) {
			return
		}
	}
}
