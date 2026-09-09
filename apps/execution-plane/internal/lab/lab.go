// Package lab implements the isolated live subagent orchestration spike for the
// Envai AaaS execution plane. It runs a real HTTP API (under the /lab/v1 prefix,
// deliberately separate from the production /api/v1 gateway), a real on-disk
// SQLite store and real OpenRouter calls, demonstrating that an orchestrator can
// delegate foreground/background tasks to subagent goroutines in a single
// process. See docs/envai-aaas-subagent-lab.md.
package lab

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/config"
	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/metrics"
	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/msg"
	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/provider"
	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/store"
	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/task"
)

// activeTask is a live (non-terminal) task runtime plus its cancel func, held in
// the lab registry so task-level and session-level cancellation can reach it.
type activeTask struct {
	tr              *taskRuntime
	cancel          context.CancelFunc
	cancelRequested bool
}

// Lab is the top-level coordinator of the subagent lab: it owns the SQLite store,
// the metrics counters, the real OpenRouter client and its live pricing, the
// global provider-semaphore and hard budget, the bounded background worker pool
// and the registry of live sessions/tasks.
type Lab struct {
	cfg     config.Config
	store   *store.Store
	metrics *metrics.Metrics
	client  *provider.OpenRouterClient
	prices  *priceCache
	temp    float64
	budget  *budget
	sem     chan struct{}
	bg      *bgScheduler

	ctx    context.Context
	cancel context.CancelFunc

	mu       sync.Mutex
	active   map[string]*activeTask // task_id -> live task runtime
	sessions map[string]*session    // session_id -> live actor

	// wg tracks every live session actor and background scheduler goroutine so
	// Close can wait for them to stop before closing the store (no writes after
	// close, no leaked goroutines).
	wg sync.WaitGroup

	// closeMu guards `closing`. It is the SINGLE gate for tracked-goroutine
	// startup: every goroutine the Lab tracks (session actors, background worker
	// goroutines and promotions) claims its WaitGroup slot through startTracked,
	// which atomically rejects the Add once Close marks the lab closing, so
	// no WaitGroup.Add can ever race the Wait in Close. Close marks closing under
	// closeMu BEFORE it waits, making the admission check and the wait mutually
	// exclusive.
	closeMu sync.Mutex
	closing bool
}

// New constructs and boots a Lab from cfg. It validates the config and opens the
// SQLite store and builds the real OpenRouter client. It performs NO network I/O:
// live model pricing is resolved lazily (and only when a completion reports no
// usage cost) through a metadata request that is counted by the same provider
// semaphore, hard budget and metrics path as every other call. It returns an
// error for an invalid config or a store that cannot be opened.
func New(cfg config.Config) (*Lab, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if err := ensureDir(cfg.DatabasePath); err != nil {
		return nil, err
	}
	st, err := store.Open(cfg.DatabasePath)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	client := provider.NewOpenRouterClient(cfg.OpenRouterAPIKey, cfg.OpenRouterBaseURL)
	m := metrics.New()
	l := &Lab{
		cfg:      cfg,
		store:    st,
		metrics:  m,
		client:   client,
		temp:     cfg.Temperature,
		prices:   newPriceCache(cfg.OpenRouterModel),
		budget:   newBudget(cfg.LiveMaxRequests, cfg.LiveMaxCostUSD, m),
		sem:      make(chan struct{}, cfg.MaxProviderConcurrency),
		ctx:      ctx,
		cancel:   cancel,
		active:   make(map[string]*activeTask),
		sessions: make(map[string]*session),
	}
	l.bg = &bgScheduler{
		l:          l,
		maxRunning: cfg.MaxBackgroundTasks,
		maxQueued:  cfg.MaxQueuedBackgroundTasks,
		running:    make(map[string]*bgJob),
	}
	return l, nil
}

// Handler returns the lab's HTTP handler exposing the /lab/v1 API and /health.
func (l *Lab) Handler() http.Handler {
	return l.buildRouter()
}

// Store exposes the underlying SQLite store (for harness assertions).
func (l *Lab) Store() *store.Store { return l.store }

// Metrics exposes the lab's metrics counters.
func (l *Lab) Metrics() *metrics.Metrics { return l.metrics }

// cleanupTimeout bounds the persistence context used for terminal transitions,
// outcomes and audit writes so they always complete even when the triggering
// task/session context is already cancelled (a cancelled ctx would otherwise
// abort the write and strand a task in a non-terminal state).
const cleanupTimeout = 5 * time.Second

// closeShutdownTimeout bounds how long Close waits for every tracked goroutine
// to stop before it gives up. On timeout Close returns an error and leaves the
// store OPEN rather than closing it underneath goroutines that may still be
// writing to it.
const closeShutdownTimeout = 15 * time.Second

// cleanupCtx returns a short-lived, NOT-cancelled context used for terminal
// persistence. It is never derived from a task's or session's ctx, so a terminal
// transition/outcome/audit write cannot be aborted by the same cancellation that
// triggered it.
func (l *Lab) cleanupCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), cleanupTimeout)
}

// startTracked atomically claims a tracked-goroutine slot. It returns true and
// increments the WaitGroup when the lab is NOT closing, or false when Close is
// already underway (so the caller must reject/abandon the startup instead of racing
// the shutdown wait). Every tracked goroutine (session actor, background worker,
// background promotion) MUST obtain its WaitGroup slot through this method so no
// Add can ever occur after Close begins waiting.
func (l *Lab) startTracked() bool {
	l.closeMu.Lock()
	defer l.closeMu.Unlock()
	if l.closing {
		return false
	}
	l.wg.Add(1)
	return true
}

// beginClose marks the lab as closing atomically (idempotent). It MUST be called
// by Close before anything waits on the WaitGroup: once closing is true, every
// subsequent startTracked returns false, guaranteeing no Add-after-Wait race.
func (l *Lab) beginClose() bool {
	l.closeMu.Lock()
	defer l.closeMu.Unlock()
	if l.closing {
		return false
	}
	l.closing = true
	return true
}

// isClosing reports whether closing is underway (atomic). It lets admission paths
// (e.g. background queueing) reject new work once shutdown starts without needing
// to claim a tracked-goroutine slot.
func (l *Lab) isClosing() bool {
	l.closeMu.Lock()
	defer l.closeMu.Unlock()
	return l.closing
}

// Close performs a coordinated shutdown: it atomically marks the lab closing
// (rejecting any further tracked-goroutine admission), cancels every registered
// session and joins its exclusive lifecycle gate (so no user/synthetic enqueue
// can commit after the actor begins its post-cancel drain and strand the pending-
// synthetic gauge), cancels the root context (for any remaining/racing-in
// contexts), rejects new background work, drains and terminalizes queued jobs,
// cancels running jobs, then waits (bounded) for every tracked goroutine to stop
// before closing the SQLite store. The scheduler drain runs BEFORE the wait so no
// background goroutine is launched after shutdown begins and no WaitGroup Add
// races the Wait. Closing never races a live write: on timeout Close returns an
// error and keeps the store OPEN rather than closing underneath goroutines that
// may still be writing.
func (l *Lab) Close() error {
	// Mark closing FIRST and atomically: from this point every startTracked call
	// is rejected, so no WaitGroup.Add can race the Wait below.
	l.beginClose()

	// Snapshot the registered sessions WITHOUT holding l.mu across cancellation:
	// each session's doCancel cancels first and then joins that session's exclusive
	// lifecycle write lock, which must not be held while also holding the lab mutex
	// (an enqueue path
	// holds the session read lock and never acquires the lab mutex, so there can
	// be no cycle, but taking the read lock while another goroutine holds l.mu
	// would just add contention). The snapshot decouples registry access from
	// per-session cancellation.
	var sessions []*session
	l.mu.Lock()
	for _, s := range l.sessions {
		sessions = append(sessions, s)
	}
	l.mu.Unlock()

	// Cancel every registered session and join its exclusive lifecycle gate BEFORE
	// cancelling the root context: this linearizes every in-flight user/synthetic
	// enqueue against the cancellation. An enqueue that already committed under its
	// read lock is drained by the actor's drainUnconsumed on exit (releasing its
	// pending-synthetic gauge); an enqueue that observes the cancellation refuses
	// and never increments the gauge. No post-cancel enqueue can strand a
	// PendingEvents gauge. The actor loops also stop before the store is closed, so
	// no terminal write races Close's store close.
	for _, s := range sessions {
		s.doCancel()
	}

	// Cancel the root context for any remaining contexts not covered by a session
	// snapshot (e.g. a session whose tracked admission succeeded but whose registry
	// write raced the snapshot above): its actor exits on ctx.Done and drains. Then
	// reject new background work, terminalize queued jobs and cancel running jobs
	// BEFORE Wait so no goroutine starts after close begins.
	l.cancel()
	if l.bg != nil {
		l.bg.shutdown()
	}

	done := make(chan struct{})
	go func() {
		l.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(closeShutdownTimeout):
		// Bounded shutdown: never block Close indefinitely on a wedged goroutine,
		// and never close the store underneath one that may still be writing.
		return fmt.Errorf("lab: close timed out after %s waiting for tracked goroutines; store left open", closeShutdownTimeout)
	}

	// After every tracked goroutine has stopped, verify shutdown completeness: a
	// task retained nonterminal/unreconciled (a background reconciliation failure,
	// a retained queued-cancellation failure, or a foreground unreconciled task)
	// means finalization was never durably recorded and the store may still need
	// writes. Refuse to close it and surface the failure instead, so the store
	// stays usable for a subsequent reconciliation pass.
	if ids := l.unreconciledActive(); len(ids) > 0 {
		return fmt.Errorf("lab: shutdown incomplete: %d task(s) retained nonterminal/unreconciled (%s); store left open",
			len(ids), strings.Join(ids, ", "))
	}
	return l.store.Close()
}

// unreconciledActive returns the ids of tasks still retained in a NONTERMINAL
// state after all tracked goroutines have stopped. It probes the active-task
// registry and, where useful, the background scheduler running/queue maps: a
// retained nonterminal task (not durably reconciled to a terminal state) means
// shutdown is incomplete. Each id is reported once even when visible in multiple
// structures.
func (l *Lab) unreconciledActive() []string {
	seen := make(map[string]struct{})
	var ids []string
	add := func(id string) {
		if _, ok := seen[id]; ok {
			return
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	l.mu.Lock()
	for id, e := range l.active {
		if e.tr == nil || !e.tr.tk.Terminal() {
			add(id)
		}
	}
	l.mu.Unlock()
	if l.bg != nil {
		l.bg.mu.Lock()
		for id := range l.bg.running {
			add(id)
		}
		for _, q := range l.bg.queue {
			add(q.taskID)
		}
		l.bg.mu.Unlock()
	}
	sort.Strings(ids)
	return ids
}

// ensureDir creates the parent directory of an on-disk database path. It
// propagates ANY unexpected os.Stat error (e.g. permission denied) instead of
// silently reporting success, so a genuinely unusable directory surfaces at
// Lab.New rather than as a confusing later open failure.
func ensureDir(path string) error {
	if path == "" || path == ":memory:" {
		return nil
	}
	dir := filepath.Dir(path)
	if dir == "." || dir == "" {
		return nil
	}
	_, err := os.Stat(dir)
	switch {
	case err == nil:
		return nil
	case os.IsNotExist(err):
		if mkErr := os.MkdirAll(dir, 0o755); mkErr != nil {
			return fmt.Errorf("lab: mkdir %q: %w", dir, mkErr)
		}
		return nil
	default:
		return fmt.Errorf("lab: stat %q: %w", dir, err)
	}
}

// newTaskRuntime creates a queued child task object and registers it as active.
// The parent/session-root relation is persisted non-empty: every child task records
// the session id it is created under as its parent root (children are goroutines
// of the single session actor, not of a persisted parent task row).
func (l *Lab) newTaskRuntime(s *session, a delegateArgs, background bool) *taskRuntime {
	tk := &task.Task{
		ID:             newTaskID(),
		SessionID:      s.id,
		ParentTaskID:   s.id,
		SubagentType:   a.SubagentType,
		State:          task.StateQueued,
		Background:     background,
		Description:    a.Description,
		RequestedModel: l.cfg.OpenRouterModel,
		PID:            osPID,
		CreatedAt:      time.Now(),
	}
	tr := newTaskRuntime(l, s, tk)
	l.registerActive(tr.taskID(), tr, nil)
	return tr
}

func (l *Lab) registerActive(taskID string, tr *taskRuntime, cancel context.CancelFunc) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.active[taskID] = &activeTask{tr: tr, cancel: cancel}
}

func (l *Lab) setActiveCancel(taskID string, cancel context.CancelFunc) {
	l.mu.Lock()
	e, ok := l.active[taskID]
	if ok {
		e.cancel = cancel
	}
	requested := ok && e.cancelRequested
	tr := (*taskRuntime)(nil)
	if ok {
		tr = e.tr
	}
	l.mu.Unlock()

	// A cancellation can win the short interval before the task-specific cancel
	// function is installed. Preserve that request in the registry and apply it as
	// soon as the function becomes available instead of silently losing it.
	if !ok || requested {
		if tr != nil {
			tr.requestCancel()
		}
		cancel()
	}
}

// activeRuntime returns the live task runtime for a task id, or ok=false when it
// is not active.
func (l *Lab) activeRuntime(taskID string) (*taskRuntime, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	e, ok := l.active[taskID]
	if !ok || e.tr == nil {
		return nil, false
	}
	return e.tr, true
}

// cancelTask cancels a single active task (task-level cancellation). It is a
// no-op for unknown or already-terminal tasks.
func (l *Lab) cancelTask(taskID string) bool {
	l.mu.Lock()
	e, ok := l.active[taskID]
	cancel := context.CancelFunc(nil)
	tr := (*taskRuntime)(nil)
	if ok {
		e.cancelRequested = true
		cancel = e.cancel
		tr = e.tr
	}
	l.mu.Unlock()
	if tr != nil {
		// Stop accepting context updates at the cancellation linearization point;
		// otherwise an update can be acknowledged after the task context is already
		// cancelled but before the child records its terminal state.
		tr.requestCancel()
	}
	if cancel != nil {
		cancel()
	}
	return ok
}

// unregisterActive removes a task from the active registry (called on terminal
// transition).
func (l *Lab) unregisterActive(taskID string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.active, taskID)
}

// sanitizeError returns a diagnostic-safe rendering of an error with every
// occurrence of the lab's OpenRouter API key redacted, so no provider/lab error
// can ever leak the secret into a persisted event, an HTTP response or a tool
// result.
func (l *Lab) sanitizeError(err error) string {
	if err == nil {
		return ""
	}
	return l.redactKey(msg.SanitizeDiagnostic(err.Error()))
}

// redactKey redacts the configured OpenRouter API key from an arbitrary string.
func (l *Lab) redactKey(s string) string {
	return msg.Redact(s, l.cfg.OpenRouterAPIKey)
}
