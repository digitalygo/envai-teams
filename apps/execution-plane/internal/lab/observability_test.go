package lab

// Observability tests for best-effort persistence degradation. AppendEvent and
// recordSample are deliberately best-effort: an event or resource sample loss is
// never treated as a task/session failure (no transaction atomicity is claimed),
// but every store failure MUST surface as a monotonic degradation counter in the
// metrics Snapshot so it stays visible via /metrics and live/load assertions can
// fail on nonzero. These tests are OFFLINE: no provider, no network.

import (
	"context"
	"testing"
)

// TestAppendEventPersistenceFailureCounterClosed pins that appendEvent, when the
// store is closed (every append fails), still returns without panicking and
// increments event_persistence_failures once per failed append.
func TestAppendEventPersistenceFailureCounterClosed(t *testing.T) {
	l, _ := onDiskLab(t)
	if err := l.store.Close(); err != nil {
		t.Fatalf("store.Close: %v", err)
	}
	l.appendEvent("ses", "t1", "task.queued", "{}")
	l.appendEvent("ses", "t2", "task.started", "{}")
	if got := l.metrics.Snapshot().EventPersistenceFailures; got != 2 {
		t.Errorf("EventPersistenceFailures after 2 failed appends = %d, want 2", got)
	}
}

// TestAppendEventPersistenceFailureCounterSelective pins the same counter when the
// store stays open but a selective events-INSERT failure rejects every append
// (best-effort: the call returns without propagating, and the counter records the
// degradation).
func TestAppendEventPersistenceFailureCounterSelective(t *testing.T) {
	l, dbPath := onDiskLab(t)
	// Second connection installs the trigger against the same on-disk file.
	installEventsFailureTrigger(t, dbPath)

	l.appendEvent("ses", "t1", "task.queued", "{}")
	if got := l.metrics.Snapshot().EventPersistenceFailures; got != 1 {
		t.Errorf("EventPersistenceFailures after selective append failure = %d, want 1", got)
	}
}

// TestRecordSamplePersistenceFailureCounterClosed pins that recordSample, on a
// closed store, returns its error AND increments resource_sample_persistence_failures
// so silent resource-history degradation is observable.
func TestRecordSamplePersistenceFailureCounterClosed(t *testing.T) {
	l, _ := onDiskLab(t)
	if err := l.store.Close(); err != nil {
		t.Fatalf("store.Close: %v", err)
	}
	err := l.recordSample(context.Background(), "ses", "t1")
	if err == nil {
		t.Fatal("recordSample with closed store = nil, want an error")
	}
	if got := l.metrics.Snapshot().ResourceSamplePersistenceFailures; got != 1 {
		t.Errorf("ResourceSamplePersistenceFailures after failed sample = %d, want 1", got)
	}
}

// TestRecordSamplePersistenceFailureCounterSelective pins the counter when a
// selective resource_samples-INSERT failure rejects the write while the store
// stays open: recordSample returns the error and the counter increments.
func TestRecordSamplePersistenceFailureCounterSelective(t *testing.T) {
	l, dbPath := onDiskLab(t)
	installResourceSampleFailureTrigger(t, dbPath)

	err := l.recordSample(context.Background(), "ses", "t1")
	if err == nil {
		t.Fatal("recordSample with failing resource_samples INSERT = nil, want an error")
	}
	if got := l.metrics.Snapshot().ResourceSamplePersistenceFailures; got != 1 {
		t.Errorf("ResourceSamplePersistenceFailures after selective sample failure = %d, want 1", got)
	}
}
