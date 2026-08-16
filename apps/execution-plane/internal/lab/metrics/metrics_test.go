package metrics

import (
	"math"
	"testing"
)

// metrics_test pins the metrics.Snapshot contract: it verifies the implemented
// snapshot and accumulator. The live suite reads this snapshot to enforce
// budgets, concurrency limits and the provider-parallelism assertions, so every
// field below is load-bearing.

func TestZeroSnapshot(t *testing.T) {
	var s Snapshot
	if s.ProviderCallsTotal != 0 {
		t.Errorf("ProviderCallsTotal zero = %d", s.ProviderCallsTotal)
	}
	if s.MaxObservedProviderConcurrency != 0 {
		t.Errorf("MaxObservedProviderConcurrency zero = %d", s.MaxObservedProviderConcurrency)
	}
	if s.GoroutinesCurrent != 0 {
		t.Errorf("GoroutinesCurrent zero = %d", s.GoroutinesCurrent)
	}
	if s.BackgroundQueueDepth != 0 {
		t.Errorf("BackgroundQueueDepth zero = %d", s.BackgroundQueueDepth)
	}
}

// TestTotalCostPreservesMicroCosts verifies the cost accumulator: real provider
// micro-costs (e.g. $0.000412) must round-trip through the atomic counter instead
// of being truncated to zero (a cents×100 integer scale loses all values below
// $0.01).
func TestTotalCostPreservesMicroCosts(t *testing.T) {
	m := New()
	m.AddCost(0.000412)
	m.AddCost(0.0001)
	m.AddCost(0.0000075)
	got := m.Snapshot().TotalCostUSD
	// 0.000412 + 0.0001 + 0.0000075 = 0.0005195 (nanodollar scale keeps all of it)
	want := 0.0005195
	d := got - want
	if d < -1e-12 || d > 1e-12 {
		t.Errorf("TotalCostUSD = %.10f, want %.10f (micro-costs must not be truncated)", got, want)
	}
}

func TestAddCostSingleSubCentNotZeroed(t *testing.T) {
	m := New()
	m.AddCost(0.0001)
	if got := m.Snapshot().TotalCostUSD; got != 0.0001 {
		t.Errorf("TotalCostUSD after AddCost(0.0001) = %v, want 0.0001 (the old cents scale zeroed it)", got)
	}
}

// TestAddCostIgnoresInvalid pins the invalid-value guards on AddCost: non-finite
// (NaN, ±Inf) and negative amounts must be ignored so a bad price can never
// corrupt, underflow or decrease the accumulated cost.
func TestAddCostIgnoresInvalid(t *testing.T) {
	m := New()
	m.AddCost(math.NaN())
	m.AddCost(math.Inf(1))
	m.AddCost(math.Inf(-1))
	m.AddCost(-0.01)
	m.AddCost(-0.0005)
	if got := m.Snapshot().TotalCostUSD; got != 0 {
		t.Errorf("TotalCostUSD after invalid AddCosts = %v, want 0 (invalid values must be ignored)", got)
	}
	// Valid values still accumulate after invalid ones are rejected.
	m.AddCost(0.0001)
	if got := m.Snapshot().TotalCostUSD; got != 0.0001 {
		t.Errorf("TotalCostUSD after valid AddCost = %v, want 0.0001", got)
	}
}

// TestGaugesNeverBelowZero runs the gauge decrements well beyond their matching
// increments and asserts no gauge can ever surface a negative value.
func TestGaugesNeverBelowZero(t *testing.T) {
	m := New()
	// Redundant close/decrement calls far past any increment must clamp at zero.
	for i := 0; i < 5; i++ {
		m.SessionClosed()
		m.EndCall()
		m.TaskRunning()
		m.TaskCompleted()
		m.TaskFailed()
		m.TaskCancelled()
		m.TaskQueuedCancelled()
		m.PendingEventsSet(-1)
		m.BackgroundQueueSet(-1)
	}
	s := m.Snapshot()
	if s.SessionsActive < 0 || s.TasksQueued < 0 || s.TasksRunning < 0 ||
		s.ProviderCallsInFlight < 0 || s.PendingSessionEvents < 0 || s.BackgroundQueueDepth < 0 {
		t.Errorf("a gauge went negative: %+v", s)
	}
}

// TestTaskQueuedCancelled pins that cancelling a task that is only queued (never
// runs) decrements queued and increments cancelled, without touching the running
// gauge — the correct accounting for a queued-task cancellation.
func TestTaskQueuedCancelled(t *testing.T) {
	m := New()
	m.TaskQueued()
	m.TaskQueued()
	m.TaskQueuedCancelled()
	s := m.Snapshot()
	if s.TasksQueued != 1 {
		t.Errorf("TasksQueued = %d, want 1 (queued decremented on queued cancellation)", s.TasksQueued)
	}
	if s.TasksCancelled != 1 {
		t.Errorf("TasksCancelled = %d, want 1", s.TasksCancelled)
	}
	if s.TasksRunning != 0 {
		t.Errorf("TasksRunning = %d, want 0 (queued cancellation must not touch running)", s.TasksRunning)
	}
}

// TestTaskRunningMovesQueuedToRunning pins the queued->running gauge handoff
// never leaks or goes negative.
func TestTaskRunningMovesQueuedToRunning(t *testing.T) {
	m := New()
	m.TaskQueued()
	m.TaskQueued()
	m.TaskRunning()
	m.TaskRunning()
	s := m.Snapshot()
	if s.TasksQueued != 0 || s.TasksRunning != 2 {
		t.Errorf("queued/running after handoff = %d/%d, want 0/2", s.TasksQueued, s.TasksRunning)
	}
}

func TestEstimateCostUSDMicro(t *testing.T) {
	m := New()
	m.AddCost(0.000054)
	m.AddCost(0.000054)
	if got := m.Snapshot().TotalCostUSD; got < 0.0001079 || got > 0.0001081 {
		t.Errorf("TotalCostUSD = %.8f, want ~0.000108", got)
	}
}

// TestPersistenceDegradationCounters pins that the best-effort persistence
// degradation counters (event_persistence_failures and
// resource_sample_persistence_failures) increment monotonically and surface in
// the Snapshot/JSON, so a store that silently discards events or resource samples
// remains observable via /metrics and live/load assertions can fail on nonzero.
func TestPersistenceDegradationCounters(t *testing.T) {
	m := New()
	if s := m.Snapshot(); s.EventPersistenceFailures != 0 || s.ResourceSamplePersistenceFailures != 0 {
		t.Fatalf("zero counters not zero: %+v", s)
	}
	m.EventPersistenceFailure()
	m.EventPersistenceFailure()
	m.ResourceSamplePersistenceFailure()
	s := m.Snapshot()
	if s.EventPersistenceFailures != 2 {
		t.Errorf("EventPersistenceFailures = %d, want 2", s.EventPersistenceFailures)
	}
	if s.ResourceSamplePersistenceFailures != 1 {
		t.Errorf("ResourceSamplePersistenceFailures = %d, want 1", s.ResourceSamplePersistenceFailures)
	}
}

func TestSnapshotFieldNamesPresent(t *testing.T) {
	// Compile-time-ish pin: construct every field the live harness reads.
	s := Snapshot{
		SessionsActive:                 1,
		TasksQueued:                    1,
		TasksRunning:                   2,
		TasksCompleted:                 3,
		TasksFailed:                    0,
		TasksCancelled:                 0,
		ProviderCallsInFlight:          1,
		ProviderCallsTotal:             4,
		ProviderCallsFailed:            0,
		MaxObservedProviderConcurrency: 2,
		GoroutinesCurrent:              12,
		PendingSessionEvents:           1,
		BackgroundQueueDepth:           1,
		RequestsAttempted:              5,
		TotalCostUSD:                   0.05,
	}
	if s.ProviderCallsTotal != 4 {
		t.Errorf("ProviderCallsTotal = %d", s.ProviderCallsTotal)
	}
	if s.MaxObservedProviderConcurrency != 2 {
		t.Errorf("MaxObservedProviderConcurrency = %d", s.MaxObservedProviderConcurrency)
	}
}
