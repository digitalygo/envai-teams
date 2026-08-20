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

const (
	StatusRunning   = "running"
	StatusSucceeded = "succeeded"
	StatusFailed    = "failed"
	StatusCanceled  = "canceled"
)

const (
	FinishStop     = "stop"
	FinishError    = "error"
	FinishCanceled = "canceled"
)

const (
	maxParentIterations  = 20
	maxChildIterations   = 20
	maxContextMessages   = 48
	maxContextBytes      = 256 << 10
	maxRunningBackground = 8
	maxQueuedBackground  = 32
	maxChildUpdateBuffer = 16
)

const (
	// maxDedupToolResults is the number of recent occurrences kept per distinct
	// tool-result content by dedupToolHistory (older duplicates are dropped).
	maxDedupToolResults = 2
	// minErrorPurgeFollow is the number of later messages required before an
	// error tool result is purged by purgeOldToolErrors.
	minErrorPurgeFollow = 4
)

const (
	maxForegroundDelegationsPerTurn = 16
	maxForegroundConcurrency        = 16
)

var (
	errRunCancelled     = fmt.Errorf("orchestrator: run cancelled: %w", context.Canceled)
	errChildCancelled   = fmt.Errorf("orchestrator: child cancelled: %w", context.Canceled)
	errMaxIterations    = errors.New("orchestrator: max parent iterations reached")
	errUpdateBufferFull = errors.New("orchestrator: child context update buffer full")
	errToolLoop         = errors.New("orchestrator: tool loop detected")
)

// CompletionRequest is one production run of the orchestration runtime: the
// completion stream for one chat. RequestedModel is the orchestrator model
// override ("" = none); Messages are the request messages in order.
// InstanceID is the optional orchestrator instance id of the run; when empty
// the runtime generates one. Filesystem is the per-run workspace-scoped fake
// filesystem adapter; when nil the runtime falls back to the adapter
// installed with SetFilesystem.
type CompletionRequest struct {
	UserID         string
	WorkspaceID    string
	ChatID         string
	RequestedModel string
	InstanceID     string
	Filesystem     fakesystem.Filesystem
	Messages       []Message
}

// Completion is one execution record: the orchestrator completion with
// aggregated usage of the whole run (orchestrator + all children).
type Completion struct {
	ID                 string
	InstanceID         string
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
	Status         string
	FinishReason   string
	Usage          Usage
	// CostUSD is the total completion cost in USD, computed in finish() from
	// the aggregated LLM and Sprite usage.
	CostUSD    float64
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

// Runtime is the production orchestration runtime: it resolves the team bound to the chat,
// runs the orchestrator loop with foreground/background delegations in goroutines and closes
// the stream with a terminal event. Safe for concurrent Run on different chats.
type Runtime struct {
	resolver     TeamResolver
	provider     Provider
	cfg          subagent.Config
	primaryTools []string

	mu       sync.Mutex
	fs       fakesystem.Filesystem
	codeExec CodeExecutor
	active   map[string]*activeRun
	children map[string]*childRun
	nextID   uint64
	writer   completions.Writer
}

type activeRun struct {
	id     uint64
	cancel context.CancelFunc
	fg     chan struct{}
}

// NewRuntime returns a Runtime driving resolver and provider under cfg;
// primaryTools names the orchestrator-primary tools always denied to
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

// SetFilesystem installs the workspace-scoped fake filesystem adapter used by
// runtime agents to access workspace state (wiki, skills, MEMORY.md); passing
// nil clears the adapter.
func (rt *Runtime) SetFilesystem(fs fakesystem.Filesystem) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.fs = fs
}

func (rt *Runtime) Filesystem() fakesystem.Filesystem {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.fs
}

// SetCodeExecutor installs the sandbox executor used by the execute tool of
// runtime agents; passing nil clears it.
func (rt *Runtime) SetCodeExecutor(ce CodeExecutor) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.codeExec = ce
}

func (rt *Runtime) CodeExecutor() CodeExecutor {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.codeExec
}

// SetWriter installs the optional completions writer used by finish() to
// persist the terminal record best-effort: errors are ignored so a
// persistence failure never fails the stream. Passing nil disables it.
func (rt *Runtime) SetWriter(w completions.Writer) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.writer = w
}

// Run executes one completion for req, streaming native events into sink, and returns the
// parent Completion with aggregated usage. Cancellation is not a failure: a cancelled run
// returns StatusCanceled with a nil error; invalid input errors before any event is emitted.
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
	if req.Filesystem != nil {
		st.fs = req.Filesystem
	} else {
		st.fs = rt.Filesystem()
	}
	return rt.run(st)
}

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

func (rt *Runtime) allocateRunID() uint64 {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.nextID++
	return rt.nextID
}

func (rt *Runtime) run(st *runState) (Completion, error) {
	team, err := rt.resolver.ResolveTeam(st.ctx, st.req.UserID, st.req.WorkspaceID, st.req.ChatID)
	if err != nil {
		_ = st.emit(EventRunFailed, nil, map[string]any{
			"code":    "team_resolution_failed",
			"message": err.Error(),
		})
		return Completion{}, err
	}
	st.team = team

	model, err := rt.resolver.ResolveOrchestratorModel(st.ctx, st.req.RequestedModel, team.Orchestrator)
	if err != nil {
		_ = st.emit(EventRunFailed, nil, map[string]any{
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
		InstanceID:  st.req.InstanceID,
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
	if st.parent.InstanceID == "" {
		st.parent.InstanceID = NewInstanceID()
	}
	st.parentInstanceID = st.parent.InstanceID
	st.turnID = NewTurnID()

	// The session layer emits run.started; the orchestrator opens the stream
	// with the first turn and its own agent.started envelope.
	if err := st.emit(EventRunTurnStarted, nil, map[string]any{
		"turn_id": st.turnID,
		"input":   lastUserMessage(st),
	}); err != nil {
		return rt.finish(st, err)
	}
	if err := st.emit(EventAgentStarted, orchestratorRef(team, st.parentInstanceID), map[string]any{
		"name":      team.Orchestrator.Name,
		"role":      "orchestrator",
		"model":     model,
		"parent_id": nil,
	}); err != nil {
		return rt.finish(st, err)
	}

	for {
		if err := rt.runParentTurn(st); err != nil {
			return rt.finish(st, err)
		}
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

func (rt *Runtime) finish(st *runState, runErr error) (Completion, error) {
	p := st.parent
	if p == nil {
		return Completion{}, runErr
	}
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
		switch {
		case errors.Is(runErr, errMaxIterations):
			code = "max_iterations"
		case errors.Is(runErr, errToolLoop):
			code = "tool_loop"
		}
		_ = st.emit(EventRunFailed, nil, map[string]any{
			"code":    code,
			"message": sanitizeError(runErr),
		})
	}
	st.usageMu.Lock()
	out := *p
	st.usageMu.Unlock()
	out.CostUSD = completions.DefaultPricing().Cost(completions.Usage{
		PromptTokens:     out.Usage.PromptTokens,
		CompletionTokens: out.Usage.CompletionTokens,
		ToolCalls:        out.Usage.ToolCalls,
		SpriteCPUMs:      out.Usage.SpriteCPUMs,
		SpriteRAMGBMs:    out.Usage.SpriteRAMGBMs,
		CostUSD:          out.Usage.CostUSD,
	})
	finishReason := out.FinishReason
	if out.Status == StatusCanceled {
		_ = st.emit(EventRunTurnCancelled, nil, map[string]any{
			"turn_id": st.turnID,
			"reason":  "user_cancelled",
			"usage":   usageMap(&out, out.Usage),
		})
	} else {
		_ = st.emit(EventRunTurnCompleted, nil, turnCompletedPayload(st, &out, finishReason, out.Usage))
	}
	rt.writeCompletion(st, &out)
	if runErr != nil && !errors.Is(runErr, context.Canceled) {
		return out, runErr
	}
	return out, nil
}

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

// turnCompletedPayload builds the run.turn.completed data payload for the
// terminal parent turn: the turn id, the aggregated usage and cost, and the
// finish reason.
func turnCompletedPayload(st *runState, p *Completion, finish string, usage Usage) map[string]any {
	return map[string]any{
		"turn_id":       st.turnID,
		"usage":         usageMap(p, usage),
		"cost":          p.CostUSD,
		"finish_reason": finish,
	}
}

// usageMap builds the ATP usage object of one completion: token counts, the
// cost in USD, the wall-clock duration and the Sprite CPU time and RAM, plus
// the tool call count.
func usageMap(p *Completion, usage Usage) map[string]any {
	return map[string]any{
		"input_tokens":     usage.PromptTokens,
		"output_tokens":    usage.CompletionTokens,
		"cost_usd":         p.CostUSD,
		"duration_ms":      durationMs(p.StartedAt, p.FinishedAt),
		"sprite_ms":        usage.SpriteCPUMs,
		"sprite_ram_gb_ms": usage.SpriteRAMGBMs,
		"tool_calls":       usage.ToolCalls,
	}
}

// durationMs returns the wall-clock duration between started and finished in
// milliseconds, or 0 when either timestamp is zero or the interval is not
// positive.
func durationMs(started, finished time.Time) int64 {
	if started.IsZero() || finished.IsZero() || !finished.After(started) {
		return 0
	}
	return finished.Sub(started).Milliseconds()
}

// lastUserMessage returns the content of the last role=user message of the
// request, or "" when none exists.
func lastUserMessage(st *runState) string {
	for i := len(st.req.Messages) - 1; i >= 0; i-- {
		if st.req.Messages[i].Role == "user" {
			return st.req.Messages[i].Content
		}
	}
	return ""
}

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

func orchestratorRef(team TeamDefinition, instanceID string) *AgentRef {
	return &AgentRef{InstanceID: instanceID, Name: team.Orchestrator.Name, Role: "orchestrator", ParentID: ""}
}

func sanitizeError(err error) string {
	if err == nil {
		return ""
	}
	return boundedErrorText(err.Error())
}
