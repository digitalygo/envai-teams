package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/digitalygo/envai-api/apps/execution-plane/internal/completions"
	"github.com/digitalygo/envai-api/apps/execution-plane/internal/fakesystem"
	"github.com/digitalygo/envai-api/apps/execution-plane/internal/subagent"
)

// Completion status values of a Completion.
const (
	StatusRunning   = "running"
	StatusSucceeded = "succeeded"
	StatusFailed    = "failed"
	StatusCanceled  = "canceled"
)

// Completion finish reasons reported in completion.done.
const (
	FinishStop     = "stop"
	FinishError    = "error"
	FinishCanceled = "canceled"
)

// Loop and queue bounds of the production runtime (M5). They mirror the lab
// spike constants (maxParentIterations, maxChildIterations, maxContextMessages)
// and the DRC background capacity policy (docs/envai-aaas-orchestrazione.md
// §5): at most maxRunningBackground child goroutines run concurrently and at
// most maxQueuedBackground wait in a FIFO queue behind them.
const (
	maxParentIterations  = 20
	maxChildIterations   = 20
	maxContextMessages   = 48
	maxContextBytes      = 256 << 10 // soft cap on the serialized parent history
	maxRunningBackground = 8
	maxQueuedBackground  = 32
	maxChildUpdateBuffer = 16
)

// Foreground delegation bounds (M5). They mirror the lab's
// MaxDelegationsPerTurn and guard against amplification DoS: a
// tenant-controlled prompt can induce many delegate_task calls in one turn,
// and every accepted foreground child may issue up to maxChildIterations
// provider requests, so an unbounded fan-out would multiply one prompt into
// an unbounded number of provider calls.
const (
	// maxForegroundDelegationsPerTurn caps how many NEW foreground
	// delegate_task calls one parent turn accepts. Background delegations and
	// task_id context updates are NOT counted against it: they have their own
	// capacity bounds (maxRunningBackground running + maxQueuedBackground
	// queued) and create no foreground child. Calls beyond the cap are
	// rejected with the structured task_rejected tool error and no child is
	// created.
	maxForegroundDelegationsPerTurn = 16
	// maxForegroundConcurrency bounds how many foreground children of one run
	// are in flight at the same time. It is the second half of the foreground
	// amplification DoS defense: the per-turn cap alone still lets a long run
	// accumulate children across turns, and each child may issue up to
	// maxChildIterations provider requests. Every foreground child acquires
	// one slot of the run's buffered semaphore BEFORE it is created and
	// releases it when it finishes; an exhausted gate rejects the call with
	// the same structured task_rejected error without creating the child.
	// Background children never consume foreground slots: they have their own
	// separate capacity (8 running + 32 queued).
	maxForegroundConcurrency = 16
)

// Run-level sentinel errors. Both wrap context.Canceled so errors.Is matches
// context.Canceled as well as the sentinel itself.
var (
	// errRunCancelled is returned by the parent loop when the run context is
	// cancelled; Run maps it to a canceled completion (not a failure).
	errRunCancelled = fmt.Errorf("orchestrator: run cancelled: %w", context.Canceled)
	// errChildCancelled is returned by a child loop when its context is
	// cancelled, so delegation callers can distinguish cancellation from a
	// failed child (no false completed).
	errChildCancelled = fmt.Errorf("orchestrator: child cancelled: %w", context.Canceled)
	// errMaxIterations is returned when the parent loop exceeded
	// maxParentIterations total turns for the whole completion.
	errMaxIterations = errors.New("orchestrator: max parent iterations reached")
	// errUpdateBufferFull is returned by childRun.deliverUpdate when the
	// bounded context-update FIFO is full.
	errUpdateBufferFull = errors.New("orchestrator: child context update buffer full")
)

// CompletionRequest is one production run of the orchestration runtime: the
// completion stream for one chat. RequestedModel is the orchestrator model
// override from the client body ("" = none); Messages are the request
// messages (system/user) in order.
type CompletionRequest struct {
	UserID         string
	WorkspaceID    string
	ChatID         string
	RequestedModel string
	Messages       []Message
}

// Completion is one execution record: the orchestrator completion with
// aggregated usage of the whole run (orchestrator + all children).
type Completion struct {
	ID                 string
	WorkspaceID        string
	ChatID             string
	TeamID             string
	ParentCompletionID string
	AgentID            string
	AgentName          string
	AgentRole          string
	Model              string
	// SubagentModels collects the effective model of every finished subagent
	// of the run (foreground and background), deduplicated, for the
	// completions.models_subagents column.
	SubagentModels []string
	Status         string // StatusRunning, StatusSucceeded, StatusFailed, StatusCanceled
	FinishReason   string // FinishStop, FinishError, FinishCanceled
	Usage          Usage
	// CostCents is the completion cost in euro cents, computed in finish()
	// via completions pricing from the aggregated usage (LLM tokens at the
	// orchestrator model rate + Sprite runtime at the Fly.io rates).
	CostCents  int64
	StartedAt  time.Time
	FinishedAt time.Time
}

// TeamResolver resolves the runtime team and the effective models for the
// orchestrator and its members. *Store satisfies TeamResolver.
type TeamResolver interface {
	ResolveTeam(ctx context.Context, userID, workspaceID, chatID string) (TeamDefinition, error)
	ResolveOrchestratorModel(ctx context.Context, requested string, def AgentDefinition) (string, error)
	ResolveMemberModel(ctx context.Context, member AgentDefinition, parentEffective string) (string, error)
}

// Runtime is the production orchestration runtime (M5): it resolves the team
// bound to the chat, runs the orchestrator loop with the single delegate_task
// tool, executes foreground/background delegations in goroutines and closes
// the stream with a terminal completion event. It is safe for concurrent Run
// on different chats.
type Runtime struct {
	resolver     TeamResolver
	provider     Provider
	cfg          subagent.Config
	primaryTools []string

	mu sync.Mutex
	// fs is the workspace-scoped fake filesystem adapter installed via
	// SetFilesystem (M5: one adapter per workspace at stream init). It is
	// guarded by mu and carried into the runState of each Run.
	fs       fakesystem.Filesystem
	active   map[string]*activeRun // chatID -> live run (one live run per chat for M5)
	children map[string]*childRun  // childID -> live child (ids are globally unique)
	nextID   uint64
	// writer is the optional completions writer installed via SetWriter;
	// finish() persists the terminal record best-effort when non-nil.
	writer completions.Writer
}

// activeRun is one registered live run: its identity token and cancel func.
type activeRun struct {
	id     uint64
	cancel context.CancelFunc
	// fg is the run's foreground concurrency gate: a buffered semaphore of
	// capacity maxForegroundConcurrency guarding how many foreground children
	// of this run are in flight at once (amplification DoS bound).
	fg chan struct{}
}

// NewRuntime returns a Runtime driving resolver and provider under cfg.
// primaryTools names the orchestrator-primary tools that are always denied to
// subagents in the permission derivation.
func NewRuntime(resolver TeamResolver, provider Provider, cfg subagent.Config, primaryTools ...string) *Runtime {
	return &Runtime{
		resolver:     resolver,
		provider:     provider,
		cfg:          cfg,
		primaryTools: append([]string(nil), primaryTools...),
		active:       make(map[string]*activeRun),
		children:     make(map[string]*childRun),
	}
}

// SetFilesystem installs the workspace-scoped fake filesystem adapter that
// runtime agents use to access workspace state (wiki, skills, MEMORY.md).
// The gateway initializes ONE adapter per workspace at stream init (M5); the
// adapter is carried by the run state, and its tools (read/list/stat of
// wiki/skills/MEMORY.md) are attached in milestone M7. Passing nil clears
// the adapter.
func (rt *Runtime) SetFilesystem(fs fakesystem.Filesystem) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.fs = fs
}

// Filesystem returns the installed workspace-scoped fake filesystem adapter,
// or nil when none was set.
func (rt *Runtime) Filesystem() fakesystem.Filesystem {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.fs
}

// SetWriter installs the optional completions writer used by finish() to
// persist the terminal record best-effort (errors are ignored so a
// persistence failure never fails the run stream). Passing nil disables
// persistence. The gateway installs it when the run routes exist; the M8
// gateway stays a stub and never wires it.
func (rt *Runtime) SetWriter(w completions.Writer) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.writer = w
}

// Run executes one completion for req, streaming native events into sink. It
// returns the parent Completion with aggregated usage. Cancellation is not a
// failure: a cancelled run returns a Completion with StatusCanceled and a nil
// error. Invalid input (empty ids, nil sink, invalid cfg) returns an error
// BEFORE any event is emitted.
func (rt *Runtime) Run(ctx context.Context, req CompletionRequest, sink EventSink) (Completion, error) {
	if err := rt.validateRun(req, sink); err != nil {
		return Completion{}, err
	}
	runCtx, cancel := context.WithCancel(ctx)
	ar := &activeRun{
		id:     rt.allocateRunID(),
		cancel: cancel,
		fg:     make(chan struct{}, maxForegroundConcurrency),
	}
	rt.mu.Lock()
	rt.active[req.ChatID] = ar
	rt.mu.Unlock()
	defer func() {
		cancel()
		rt.mu.Lock()
		if cur, ok := rt.active[req.ChatID]; ok && cur.id == ar.id {
			delete(rt.active, req.ChatID)
		}
		rt.mu.Unlock()
	}()

	st := &runState{
		rt:     rt,
		ctx:    runCtx,
		req:    req,
		sink:   sink,
		inject: make(chan string, maxRunningBackground+maxQueuedBackground),
	}
	st.fs = rt.Filesystem()
	return rt.run(st)
}

// validateRun checks the request shape and configuration before any event is
// emitted.
func (rt *Runtime) validateRun(req CompletionRequest, sink EventSink) error {
	switch {
	case req.UserID == "":
		return errors.New("orchestrator: user_id is required")
	case req.WorkspaceID == "":
		return errors.New("orchestrator: workspace_id is required")
	case req.ChatID == "":
		return errors.New("orchestrator: chat_id is required")
	case sink == nil:
		return errors.New("orchestrator: event sink is required")
	}
	return rt.cfg.Validate()
}

// allocateRunID returns a fresh identity token for a registered run.
func (rt *Runtime) allocateRunID() uint64 {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.nextID++
	return rt.nextID
}

// run resolves the team, starts the parent completion and drives the parent
// loop until a final message with no background work remains, then closes the
// stream with the terminal event.
func (rt *Runtime) run(st *runState) (Completion, error) {
	team, err := rt.resolver.ResolveTeam(st.ctx, st.req.UserID, st.req.WorkspaceID, st.req.ChatID)
	if err != nil {
		_ = st.emit(EventCompletionError, "", "", nil, map[string]any{
			"code":    "team_resolution_failed",
			"message": err.Error(),
		})
		return Completion{}, err
	}
	st.team = team

	model, err := rt.resolver.ResolveOrchestratorModel(st.ctx, st.req.RequestedModel, team.Orchestrator)
	if err != nil {
		// Fatal before the completion exists: report the error and close the
		// stream with a terminal event so it never hangs.
		_ = st.emit(EventCompletionError, "", "", nil, map[string]any{
			"code":    "model_resolution_failed",
			"message": err.Error(),
		})
		return Completion{}, err
	}
	st.model = model
	st.perms = team.Orchestrator.Permissions
	st.history = append([]Message(nil), st.req.Messages...)
	st.bg = newBGScheduler(st, maxRunningBackground, maxQueuedBackground)

	st.parent = &Completion{
		ID:          NewCompletionID(),
		WorkspaceID: st.req.WorkspaceID,
		ChatID:      st.req.ChatID,
		TeamID:      team.ID,
		AgentID:     team.Orchestrator.ID,
		AgentName:   team.Orchestrator.Name,
		AgentRole:   team.Orchestrator.Mode,
		Model:       model,
		Status:      StatusRunning,
		StartedAt:   time.Now().UTC(),
	}
	if err := st.emit(EventCompletionStarted, st.parent.ID, "", orchestratorRef(team), map[string]any{
		"model":   model,
		"team_id": team.ID,
		"chat_id": st.req.ChatID,
	}); err != nil {
		return rt.finish(st, err)
	}

	for {
		if err := rt.runParentTurn(st); err != nil {
			return rt.finish(st, err)
		}
		// A turn that ended with a final message while background children
		// still run waits for each outcome, injects the synthetic
		// notification as a role=user message and re-runs the parent loop
		// until no background work remains.
		if st.bg.expected() == 0 {
			break
		}
		select {
		case <-st.ctx.Done():
			return rt.finish(st, errRunCancelled)
		case w := <-st.inject:
			st.bg.consume()
			st.history = append(st.history, Message{
				Role:    "user",
				Content: w + "\n\n" + BackgroundProcessDirective,
			})
		}
	}
	return rt.finish(st, nil)
}

// finish closes the run: success, cancellation or fatal error, always with a
// terminal event (the stream never closes without completion.done). It first
// waits for every admitted background child goroutine to exit (bounded by
// bgShutdownWait), so the run never closes the stream while a child can still
// emit events, and the usage snapshot below is final unless the wait timed
// out. The returned Completion is a copy of the parent taken under the usage
// lock.
func (rt *Runtime) finish(st *runState, runErr error) (Completion, error) {
	p := st.parent
	if p == nil {
		return Completion{}, runErr
	}
	// Drain queued (never-started) background children FIRST, then wait for
	// the started ones to exit: a cancelled run must not leave queued
	// children behind in the Runtime registry (they retain run state, sink
	// and filesystem), and their contexts must be cancelled so nothing can
	// later promote them into a stream that is closing. Started children are
	// untouched here; they observe ctx cancellation and the wait below
	// returns once their goroutines exit. On wait timeout the terminal event
	// is still emitted (best effort) so the stream never hangs.
	if st.bg != nil {
		st.bg.drainQueue()
		st.bg.wait()
	}
	p.FinishedAt = time.Now().UTC()
	switch {
	case runErr == nil:
		p.Status = StatusSucceeded
		p.FinishReason = FinishStop
	case errors.Is(runErr, context.Canceled):
		p.Status = StatusCanceled
		p.FinishReason = FinishCanceled
	default:
		p.Status = StatusFailed
		p.FinishReason = FinishError
		code := "provider_error"
		if errors.Is(runErr, errMaxIterations) {
			code = "max_iterations"
		}
		_ = st.emit(EventCompletionError, p.ID, "", nil, map[string]any{
			"code":    code,
			"message": sanitizeError(runErr),
		})
	}
	st.usageMu.Lock()
	out := *p
	st.usageMu.Unlock()
	// M8 pricing: the aggregated usage is priced at the orchestrator model
	// rate (the runtime does not split tokens per model); the subagent
	// models feed only the persisted models_subagents column.
	out.CostCents = completions.DefaultPricing().Cost(completions.Usage{
		PromptTokens:     out.Usage.PromptTokens,
		CompletionTokens: out.Usage.CompletionTokens,
		SpriteCPUMs:      out.Usage.SpriteCPUMs,
		SpriteRAMGBMs:    out.Usage.SpriteRAMGBMs,
	}, out.Model, out.SubagentModels)
	finishReason := out.FinishReason
	_ = st.emit(EventCompletionDone, p.ID, "", nil, donePayload(&out, finishReason, out.Usage))
	rt.writeCompletion(st, &out)
	if runErr != nil && !errors.Is(runErr, context.Canceled) {
		return out, runErr
	}
	return out, nil
}

// writeCompletion persists the terminal completion record best-effort: it
// installs a 5s timeout on the run context and IGNORES the error, so a
// persistence failure (db down, timeout) never fails the run stream. It is a
// no-op when no writer was installed via SetWriter.
func (rt *Runtime) writeCompletion(st *runState, c *Completion) {
	rt.mu.Lock()
	w := rt.writer
	rt.mu.Unlock()
	if w == nil {
		return
	}
	ctx, cancel := context.WithTimeout(st.ctx, 5*time.Second)
	defer cancel()
	_ = w.Write(ctx, RecordFromCompletion(*c, st.req.UserID))
}

// donePayload builds the completion.done payload: aggregated usage, cost and
// finish reason. Cost comes from the priced copy of the parent, not the
// zero-cost running record.
func donePayload(p *Completion, finish string, usage Usage) map[string]any {
	return map[string]any{
		"usage": map[string]any{
			"prompt_tokens":     usage.PromptTokens,
			"completion_tokens": usage.CompletionTokens,
			"sprite_cpu_ms":     usage.SpriteCPUMs,
			"sprite_ram_gb_ms":  usage.SpriteRAMGBMs,
		},
		"cost_cents":    p.CostCents,
		"finish_reason": finish,
	}
}

// CancelChat cancels the live run for chatID, propagating to every child of
// that run, and reports whether a live run was found. The ctx parameter is
// accepted for future signal-based cancellation policies.
func (rt *Runtime) CancelChat(_ context.Context, chatID string) bool {
	rt.mu.Lock()
	ar, ok := rt.active[chatID]
	rt.mu.Unlock()
	if !ok {
		return false
	}
	ar.cancel()
	return true
}

// orchestratorRef is the agent reference of the orchestrator events.
func orchestratorRef(team TeamDefinition) *AgentRef {
	return &AgentRef{ID: team.Orchestrator.ID, Name: team.Orchestrator.Name, Role: team.Orchestrator.Mode}
}

// sanitizeError renders an error for events and delimited tool results: valid
// UTF-8, bounded and trimmed so a provider error can never inject control
// sequences or unbounded text into a wrapper.
func sanitizeError(err error) string {
	if err == nil {
		return ""
	}
	return boundedErrorText(err.Error())
}
