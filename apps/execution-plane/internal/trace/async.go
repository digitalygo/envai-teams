package trace

import (
	"context"
	"log"
	"os"
	"strconv"
	"sync"
	"time"
)

// Defaults of the async trace writer: the bounded queue absorbs bursts while
// a slow database is caught up by the background flusher, so the event
// stream never blocks on persistence.
const (
	DefaultQueueSize     = 4096
	DefaultFlushInterval = 250 * time.Millisecond
	DefaultBatchSize     = 64
	DefaultWriteTimeout  = 5 * time.Second
)

// AsyncConfig tunes the bounded queue and the background flusher of
// AsyncWriter.
type AsyncConfig struct {
	// QueueSize bounds the pending records; a full queue drops the newest
	// record and counts it. Default 4096.
	QueueSize int
	// FlushInterval is the period at which the flusher drains the queue.
	// Default 250ms.
	FlushInterval time.Duration
	// BatchSize bounds the records drained per flush. Default 64.
	BatchSize int
	// WriteTimeout bounds one Insert call. Default 5s.
	WriteTimeout time.Duration
}

// DefaultAsyncConfig returns the production async writer defaults.
func DefaultAsyncConfig() AsyncConfig {
	return AsyncConfig{
		QueueSize:     DefaultQueueSize,
		FlushInterval: DefaultFlushInterval,
		BatchSize:     DefaultBatchSize,
		WriteTimeout:  DefaultWriteTimeout,
	}
}

// AsyncConfigFromEnv builds AsyncConfig from the environment, applying
// defaults: CHAT_TRACE_QUEUE, CHAT_TRACE_FLUSH_INTERVAL (Go duration),
// CHAT_TRACE_BATCH, CHAT_TRACE_WRITE_TIMEOUT.
func AsyncConfigFromEnv() AsyncConfig {
	cfg := DefaultAsyncConfig()
	if v := envInt("CHAT_TRACE_QUEUE"); v > 0 {
		cfg.QueueSize = v
	}
	if v := envDuration("CHAT_TRACE_FLUSH_INTERVAL"); v > 0 {
		cfg.FlushInterval = v
	}
	if v := envInt("CHAT_TRACE_BATCH"); v > 0 {
		cfg.BatchSize = v
	}
	if v := envDuration("CHAT_TRACE_WRITE_TIMEOUT"); v > 0 {
		cfg.WriteTimeout = v
	}
	return cfg
}

// AsyncWriter persists trace records best-effort behind a bounded queue: the
// caller enqueues without blocking, a background flusher drains the queue in
// batches, and a full queue or a failed write drops the record and counts
// it. Close flushes the remaining queue and stops the flusher.
type AsyncWriter struct {
	inserter Inserter
	cfg      AsyncConfig

	queue    chan Record
	done     chan struct{}
	finished chan struct{}
	stop     sync.Once

	mu      sync.Mutex
	written int64
	dropped int64
	failed  int64
}

// NewAsyncWriter starts the flusher goroutine and returns the writer.
func NewAsyncWriter(inserter Inserter, cfg AsyncConfig) *AsyncWriter {
	if cfg.QueueSize <= 0 {
		cfg.QueueSize = DefaultQueueSize
	}
	if cfg.FlushInterval <= 0 {
		cfg.FlushInterval = DefaultFlushInterval
	}
	if cfg.BatchSize <= 0 {
		cfg.BatchSize = DefaultBatchSize
	}
	if cfg.WriteTimeout <= 0 {
		cfg.WriteTimeout = DefaultWriteTimeout
	}
	aw := &AsyncWriter{
		inserter: inserter,
		cfg:      cfg,
		queue:    make(chan Record, cfg.QueueSize),
		done:     make(chan struct{}),
		finished: make(chan struct{}),
	}
	go aw.flushLoop()
	return aw
}

// Trace enqueues one sanitized record best-effort: it never blocks. On a
// full queue the record is dropped and counted.
func (aw *AsyncWriter) Trace(rec Record) {
	select {
	case aw.queue <- rec:
	default:
		aw.mu.Lock()
		aw.dropped++
		aw.mu.Unlock()
		log.Printf("trace: queue full, dropped event seq=%d chat=%s type=%s", rec.Seq, rec.ChatID, rec.Type)
	}
}

// Counters returns the total records written, dropped (queue full) and
// failed (insert error).
func (aw *AsyncWriter) Counters() (written, dropped, failed int64) {
	aw.mu.Lock()
	defer aw.mu.Unlock()
	return aw.written, aw.dropped, aw.failed
}

// Close flushes the remaining queue and stops the flusher. It is safe to
// call multiple times; after Close, Trace records are dropped and counted.
func (aw *AsyncWriter) Close() {
	aw.stop.Do(func() {
		close(aw.done)
		<-aw.finished
	})
}

func (aw *AsyncWriter) flushLoop() {
	ticker := time.NewTicker(aw.cfg.FlushInterval)
	defer ticker.Stop()
	defer close(aw.finished)
	for {
		select {
		case <-aw.done:
			aw.flushLoopDrain()
			return
		case <-ticker.C:
			aw.flushLoopDrain()
		}
	}
}

// flushLoopDrain persists up to BatchSize queued records and exits.
func (aw *AsyncWriter) flushLoopDrain() {
	for i := 0; i < aw.cfg.BatchSize; i++ {
		select {
		case rec := <-aw.queue:
			aw.insert(rec)
		default:
			return
		}
	}
}

func (aw *AsyncWriter) insert(rec Record) {
	ctx, cancel := context.WithTimeout(context.Background(), aw.cfg.WriteTimeout)
	defer cancel()
	if err := aw.inserter.Insert(ctx, rec); err != nil {
		aw.mu.Lock()
		aw.failed++
		aw.mu.Unlock()
		log.Printf("trace: write failed seq=%d chat=%s type=%s: %v", rec.Seq, rec.ChatID, rec.Type, err)
		return
	}
	aw.mu.Lock()
	aw.written++
	aw.mu.Unlock()
}

func envInt(key string) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return 0
}

func envDuration(key string) time.Duration {
	if v := os.Getenv(key); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			return d
		}
	}
	return 0
}
