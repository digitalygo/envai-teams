package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/digitalygo/envai-api/apps/execution-plane/internal/clienttools"
	"github.com/digitalygo/envai-api/apps/execution-plane/internal/completions"
	"github.com/digitalygo/envai-api/apps/execution-plane/internal/fakesystem"
	"github.com/digitalygo/envai-api/apps/execution-plane/internal/imagegen"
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
	errTurnCancelled    = fmt.Errorf("orchestrator: turn cancelled: %w", context.Canceled)
	errChildCancelled   = fmt.Errorf("orchestrator: child cancelled: %w", context.Canceled)
	errMaxIterations    = errors.New("orchestrator: max parent iterations reached")
	errUpdateBufferFull = errors.New("orchestrator: child context update buffer full")
	errToolLoop         = errors.New("orchestrator: tool loop detected")
)

// CompletionRequest is one production turn of the orchestration runtime: the
// completion stream for one chat. CompletionID is the orchestrator completion
// id (cmpl_<ulid>) the caller generated; it becomes the parent Completion.ID
// and the turn_id of every turn event. TeamID is the expected team id bound
// to the chat; when non-empty the resolved team must match it. RequestedModel
// is the orchestrator model override ("" = none); Messages are the request
// messages in order. InstanceID is the optional orchestrator instance id of
// the turn; when empty the runtime generates one. Filesystem is the
// workspace-scoped fake filesystem adapter of the chat; when nil the runtime
// falls back to the adapter installed with SetFilesystem.
type CompletionRequest struct {
	UserID         string
	WorkspaceID    string
	ChatID         string
	TeamID         string
	CompletionID   string
	RequestedModel string
	InstanceID     string
	Filesystem     fakesystem.Filesystem
	// BearerToken is the caller's raw api key, used only by server-side tools
	// calling the control plane on the user's behalf. It is never persisted in
	// chat history, events, or completions.
	BearerToken string
	Messages    []Message
	// PromptTokensHint is the provider-reported prompt tokens of the last
	// parent completion of the previous turn (0 for a fresh chat): the
	// baseline of the compaction token estimate before this turn calls the
	// provider. It approximates the previous prompt size with the turn's
	// aggregated prompt tokens.
	PromptTokensHint int
	// HintHistoryLen is the number of history messages covered by
	// PromptTokensHint (the history length at the previous terminal): the
	// estimate counts only the messages appended after them.
	HintHistoryLen int
	// ClientTools is the per-turn broker of pending client tool calls: it is
	// created by the chat at StartTurn (DRC client tools §timeout and
	// §idempotency) and handed to the runtime so the parent and every
	// subagent share one pending map for the turn. Nil disables client tool
	// execution (the tools are still offered when the registry resolves
	// them, but the call answers a structured "not configured" error).
	ClientTools *clienttools.Broker
}

// Completion is one execution record: the orchestrator completion with
// aggregated usage of the whole turn (orchestrator + all children).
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
	// of the turn (foreground and background), deduplicated, for the
	// completions.models_subagents column.
	SubagentModels []string
	Status         string
	FinishReason   string
	Usage          Usage
	// CostUSD is the total turn cost in USD, computed in finish() from the
	// aggregated LLM and Sprite usage.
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

// Runtime is the production orchestration runtime: it resolves the team bound
// to the chat, runs the orchestrator loop with foreground/background
// delegations in goroutines and closes the stream with exactly one terminal
// event. Safe for concurrent ExecuteTurn on different chats.
type Runtime struct {
	resolver     TeamResolver
	provider     Provider
	cfg          subagent.Config
	primaryTools []string
	compaction   CompactionConfig

	mu        sync.Mutex
	fs        fakesystem.Filesystem
	imageGen  *imagegen.Service
	codeExec  CodeExecutor
	active    map[string]*activeTurn
	children  map[string]*childTask
	writer    completions.Writer
	clientReg clienttools.Registry
}

type activeTurn struct {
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
		compaction:   CompactionConfigFromEnv(),
		active:       make(map[string]*activeTurn),
		children:     make(map[string]*childTask),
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

// SetImageGenerator installs the image-generation service used by server-side
// image tools; passing nil disables it.
func (rt *Runtime) SetImageGenerator(gen *imagegen.Service) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.imageGen = gen
}

func (rt *Runtime) imageGenerator() *imagegen.Service {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.imageGen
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

// SetClientToolsRegistry installs the user-scoped client tool registry
// used by ExecuteTurn to load the client tools of the calling user once per
// turn (DRC client tools §runtime resolution). Passing nil disables client
// tools. The db Registry is preferred because it caches per user with the
// directive-mandated 60s TTL, avoiding a control-plane round-trip on every
// turn.
func (rt *Runtime) SetClientToolsRegistry(reg clienttools.Registry) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.clientReg = reg
}

func (rt *Runtime) clientToolsRegistry() clienttools.Registry {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.clientReg
}

// loadClientTools returns the client tools registered by a user, or nil
// when no registry is installed. The registry contract is fail-closed: a
// load error is propagated, never masked.
func (rt *Runtime) loadClientTools(ctx context.Context, userID string) ([]clienttools.Definition, error) {
	reg := rt.clientToolsRegistry()
	if reg == nil {
		return nil, nil
	}
	defs, err := reg.ForUser(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("orchestrator: load client tools for user %s: %w", userID, err)
	}
	return defs, nil
}

// ExecuteTurn executes one completion turn for req, streaming native events
// into sink, and returns the parent Completion with aggregated usage.
// Cancellation is not a failure: a cancelled turn returns StatusCanceled with
// a nil error; invalid input errors before any event is emitted. The parent
// Completion (and the turn_id of every terminal event) is req.CompletionID
// when set, otherwise a fresh cmpl_ id generated by the runtime.
func (rt *Runtime) ExecuteTurn(ctx context.Context, req CompletionRequest, sink EventSink) (Completion, error) {
	if err := rt.validateTurn(req, sink); err != nil {
		return Completion{}, err
	}
	turnCtx, cancel := context.WithCancel(ctx)
	at := &activeTurn{
		cancel: cancel,
		fg:     make(chan struct{}, maxForegroundConcurrency),
	}
	rt.mu.Lock()
	rt.active[req.ChatID] = at
	rt.mu.Unlock()
	defer func() {
		cancel()
		rt.mu.Lock()
		if cur, ok := rt.active[req.ChatID]; ok && cur == at {
			delete(rt.active, req.ChatID)
		}
		rt.mu.Unlock()
	}()

	st := &turnState{
		rt:          rt,
		ctx:         turnCtx,
		req:         req,
		sink:        sink,
		inject:      make(chan string, maxRunningBackground+maxQueuedBackground),
		clientTools: req.ClientTools,
	}
	if req.Filesystem != nil {
		st.fs = req.Filesystem
	} else {
		st.fs = rt.Filesystem()
	}
	return rt.executeTurn(st)
}

func (rt *Runtime) validateTurn(req CompletionRequest, sink EventSink) error {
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

func (rt *Runtime) executeTurn(st *turnState) (Completion, error) {
	// The parent Completion is initialized before team/model resolution so
	// the turn_id (req.CompletionID) exists even when resolution fails and
	// finish() must emit a terminal turn.failed.
	st.parent = &Completion{
		ID:          st.req.CompletionID,
		InstanceID:  st.req.InstanceID,
		WorkspaceID: st.req.WorkspaceID,
		ChatID:      st.req.ChatID,
		TeamID:      st.req.TeamID,
		Status:      StatusRunning,
		StartedAt:   time.Now().UTC(),
	}
	if st.parent.ID == "" {
		st.parent.ID = NewCompletionID()
	}
	if st.parent.InstanceID == "" {
		st.parent.InstanceID = NewInstanceID()
	}
	st.parentInstanceID = st.parent.InstanceID
	st.turnID = st.parent.ID

	team, err := rt.resolver.ResolveTeam(st.ctx, st.req.UserID, st.req.WorkspaceID, st.req.ChatID)
	if err != nil {
		st.parent.Status = StatusFailed
		st.parent.FinishReason = FinishError
		_ = st.emit(EventTurnFailed, nil, map[string]any{
			"turn_id": st.turnID,
			"code":    "team_resolution_failed",
			"message": sanitizeError(err),
			"usage":   usageMap(st.parent, st.parent.Usage),
			"cost":    st.parent.CostUSD,
		})
		return Completion{}, err
	}
	st.team = team
	st.parent.TeamID = team.ID
	st.parent.AgentID = team.Orchestrator.ID
	st.parent.AgentName = team.Orchestrator.Name
	st.parent.AgentRole = team.Orchestrator.Mode

	model, err := rt.resolver.ResolveOrchestratorModel(st.ctx, st.req.RequestedModel, team.Orchestrator)
	if err != nil {
		st.parent.Status = StatusFailed
		st.parent.FinishReason = FinishError
		_ = st.emit(EventTurnFailed, nil, map[string]any{
			"turn_id": st.turnID,
			"code":    "model_resolution_failed",
			"message": sanitizeError(err),
			"usage":   usageMap(st.parent, st.parent.Usage),
			"cost":    st.parent.CostUSD,
		})
		return Completion{}, err
	}
	st.model = model
	st.parent.Model = model
	st.perms = team.Orchestrator.Permissions
	st.history = append([]Message(nil), st.req.Messages...)
	// The compaction estimate starts from the previous turn's provider-
	// reported prompt tokens; the first provider call of this turn replaces
	// both fields with exact values.
	st.lastPromptTokens = st.req.PromptTokensHint
	st.lastHistoryLen = st.req.HintHistoryLen
	st.bg = newBGScheduler(st, maxRunningBackground, maxQueuedBackground)

	// Client tools: the user registry is loaded ONCE per turn (the db
	// Registry caches per user with the directive-mandated 60s TTL) and the
	// orchestrator's visible set is the intersection of its
	// external_tools_enabled names with the registry, in the authorized
	// order (DRC client tools §runtime resolution and §permission model). A
	// registry failure is fail-closed: the turn fails with a dedicated code.
	if err := rt.loadTurnClientTools(st); err != nil {
		st.parent.Status = StatusFailed
		st.parent.FinishReason = FinishError
		_ = st.emit(EventTurnFailed, nil, map[string]any{
			"turn_id": st.turnID,
			"code":    "client_tools_resolution_failed",
			"message": sanitizeError(err),
			"usage":   usageMap(st.parent, st.parent.Usage),
			"cost":    st.parent.CostUSD,
		})
		return Completion{}, err
	}

	// The chat layer emits the first turn.started; the orchestrator opens
	// the stream with its own agent.started envelope.
	if err := st.emit(EventTurnStarted, nil, map[string]any{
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
		if err := rt.executeParentLoop(st); err != nil {
			return rt.finish(st, err)
		}
		if st.bg.expected() == 0 {
			break
		}
		select {
		case <-st.ctx.Done():
			return rt.finish(st, errTurnCancelled)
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

// finish terminates the turn with EXACTLY ONE terminal event: turn.completed
// on success, turn.cancelled on user cancellation, turn.failed on any other
// error (with the failure code and the partial usage/cost). No other event
// type closes a turn. The completion record is written best-effort.
func (rt *Runtime) finish(st *turnState, turnErr error) (Completion, error) {
	p := st.parent
	if p == nil {
		return Completion{}, turnErr
	}
	if st.bg != nil {
		st.bg.drainQueue()
		st.bg.wait()
	}
	p.FinishedAt = time.Now().UTC()
	switch {
	case turnErr == nil:
		p.Status = StatusSucceeded
		p.FinishReason = FinishStop
	case errors.Is(turnErr, context.Canceled):
		p.Status = StatusCanceled
		p.FinishReason = FinishCanceled
	default:
		p.Status = StatusFailed
		p.FinishReason = FinishError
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
	switch {
	case out.Status == StatusCanceled:
		_ = st.emit(EventTurnCancelled, nil, map[string]any{
			"turn_id": st.turnID,
			"reason":  "user_cancelled",
			"usage":   usageMap(&out, out.Usage),
			"cost":    out.CostUSD,
		})
	case out.Status == StatusFailed:
		code := "provider_error"
		switch {
		case errors.Is(turnErr, errMaxIterations):
			code = "max_iterations"
		case errors.Is(turnErr, errToolLoop):
			code = "tool_loop"
		}
		_ = st.emit(EventTurnFailed, nil, map[string]any{
			"turn_id": st.turnID,
			"code":    code,
			"message": sanitizeError(turnErr),
			"usage":   usageMap(&out, out.Usage),
			"cost":    out.CostUSD,
		})
	default:
		_ = st.emit(EventTurnCompleted, nil, turnCompletedPayload(st, &out, finishReason, out.Usage))
	}
	rt.writeCompletion(st, &out)
	if turnErr != nil && !errors.Is(turnErr, context.Canceled) {
		return out, turnErr
	}
	return out, nil
}

// loadTurnClientTools loads the user client tool registry once per turn and
// resolves the orchestrator's visible client tools from its
// external_tools_enabled names.
func (rt *Runtime) loadTurnClientTools(st *turnState) error {
	defs, err := rt.loadClientTools(st.ctx, st.req.UserID)
	if err != nil {
		return err
	}
	st.clientDefs = defs
	if len(defs) == 0 {
		return nil
	}
	parentTools, warnings := resolveClientTools(st.team.Orchestrator.ExternalToolsEnabled, defs)
	st.parentClientTools = parentTools
	logClientToolWarnings(st.team.Orchestrator.Name, warnings)
	st.parentClientToolByName = make(map[string]clienttools.Definition, len(st.parentClientTools))
	for _, def := range st.parentClientTools {
		st.parentClientToolByName[def.Name] = def
	}
	return nil
}

func (rt *Runtime) writeCompletion(st *turnState, c *Completion) {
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

// turnCompletedPayload builds the turn.completed data payload for the
// terminal parent turn: the turn id, the aggregated usage and cost, and the
// finish reason.
func turnCompletedPayload(st *turnState, p *Completion, finish string, usage Usage) map[string]any {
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
func lastUserMessage(st *turnState) string {
	for i := len(st.req.Messages) - 1; i >= 0; i-- {
		if st.req.Messages[i].Role == "user" {
			return st.req.Messages[i].Content
		}
	}
	return ""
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
