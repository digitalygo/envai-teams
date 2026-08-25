package trace

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

// fakeInserter records Insert calls and may fail them.
type fakeInserter struct {
	mu      sync.Mutex
	records []Record
	err     error
}

func (f *fakeInserter) Insert(_ context.Context, rec Record) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.records = append(f.records, rec)
	return nil
}

func (f *fakeInserter) Count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.records)
}

func rec(seq int64) Record {
	return Record{ChatID: "c", WorkspaceID: "w", Seq: seq, Type: "turn.started", Ts: time.Now(), Data: map[string]any{}}
}

// TestAsyncWriterFlushes verifies the background flusher persists queued
// records without any Close.
func TestAsyncWriterFlushes(t *testing.T) {
	t.Parallel()

	ins := &fakeInserter{}
	aw := NewAsyncWriter(ins, AsyncConfig{QueueSize: 64, FlushInterval: 5 * time.Millisecond, BatchSize: 16, WriteTimeout: time.Second})
	defer aw.Close()

	for i := 0; i < 5; i++ {
		aw.Trace(rec(int64(i + 1)))
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if ins.Count() == 5 {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	if got := ins.Count(); got != 5 {
		t.Fatalf("inserted = %d, want 5", got)
	}
	written, dropped, failed := aw.Counters()
	if written != 5 || dropped != 0 || failed != 0 {
		t.Errorf("counters = written %d dropped %d failed %d, want 5/0/0", written, dropped, failed)
	}
}

// TestAsyncWriterCloseFlushes verifies Close drains the remaining queue.
func TestAsyncWriterCloseFlushes(t *testing.T) {
	t.Parallel()

	ins := &fakeInserter{}
	// A huge flush interval keeps the flusher from draining before Close.
	aw := NewAsyncWriter(ins, AsyncConfig{QueueSize: 64, FlushInterval: time.Hour, BatchSize: 64, WriteTimeout: time.Second})

	for i := 0; i < 3; i++ {
		aw.Trace(rec(int64(i + 1)))
	}
	aw.Close()
	if got := ins.Count(); got != 3 {
		t.Fatalf("inserted after Close = %d, want 3", got)
	}
}

// TestAsyncWriterDropsOnOverflow verifies a full queue drops and counts the
// newest records without blocking.
func TestAsyncWriterDropsOnOverflow(t *testing.T) {
	t.Parallel()

	ins := &fakeInserter{}
	aw := NewAsyncWriter(ins, AsyncConfig{QueueSize: 2, FlushInterval: time.Hour, BatchSize: 64, WriteTimeout: time.Second})
	defer aw.Close()

	for i := 0; i < 5; i++ {
		aw.Trace(rec(int64(i + 1)))
	}
	written, dropped, failed := aw.Counters()
	if written != 0 || dropped != 3 || failed != 0 {
		t.Errorf("counters before drain = written %d dropped %d failed %d, want 0/3/0", written, dropped, failed)
	}
	aw.Close()
	written, dropped, failed = aw.Counters()
	if written != 2 || dropped != 3 || failed != 0 {
		t.Errorf("counters after Close = written %d dropped %d failed %d, want 2/3/0", written, dropped, failed)
	}
}

// TestAsyncWriterCountsFailures verifies failed inserts are dropped and
// counted, never retried into a loop.
func TestAsyncWriterCountsFailures(t *testing.T) {
	t.Parallel()

	ins := &fakeInserter{err: errors.New("db down")}
	aw := NewAsyncWriter(ins, AsyncConfig{QueueSize: 64, FlushInterval: 5 * time.Millisecond, BatchSize: 16, WriteTimeout: time.Second})

	for i := 0; i < 4; i++ {
		aw.Trace(rec(int64(i + 1)))
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		_, _, failed := aw.Counters()
		if failed == 4 {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	aw.Close()
	written, dropped, failed := aw.Counters()
	if written != 0 || dropped != 0 || failed != 4 {
		t.Errorf("counters = written %d dropped %d failed %d, want 0/0/4", written, dropped, failed)
	}
}
