package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/completions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/cron"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/fakesystem"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/protocol"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/wiki"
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
	errChildSettled     = errors.New("orchestrator: child already settled")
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
type TurnAdmissionFunc func(context.Context, CompletionRequest) (*completions.Claim, error)

type CompletionRequest struct {
	DetachedTasks         *DetachedHooks
	ProtocolVersion       int
	InputID               string
	ContextSnapshot       []byte
	DisplayInput          string
	displayInputProtected bool // set only after protected preflight
	Attachments           []attachments.Manifest
	PrepareTerminal       func(Event) Event
	Claim                 *completions.Claim
	ProjectID             string
	APIKeyID              string
	WorkspaceID           string
	ChatID                string
	TeamID                string
	TurnSource            string
	CompletionID          string
	RequestedModel        string
	ReasoningEffort       string
	ContextSummary        bool
	ContextDigest         string
	MaxOutputTokens       int
	ExactModel            bool
	StrictModel           bool
	InstanceID            string
	Filesystem            fakesystem.Filesystem
	Messages              []Message
	HistoryAppend         func([]Message)
	ContextChanged        func([]Message)
	// PromptTokensHint is the provider-reported prompt tokens of the last
	// parent completion of the previous turn (0 for a fresh chat): the
	// baseline of the compaction token estimate before this turn calls the
	// provider. It approximates the previous prompt size with the turn's
	// aggregated prompt tokens.
	PromptTokensHint int
	// HintHistoryLen is the number of history messages covered by
	// PromptTokensHint (the history length at the previous terminal): the
	// estimate counts only the messages appended after them.
	HintHistoryLen     int
	Anonymize          bool
	PrivacyTurn        *pii.Turn
	ToolPIIFields      map[string]clienttools.PIISelection
	ClientTurnContext  *ClientTurnContext
	PreflightError     error
	DictionaryRevision int64
	PrepareTurn        func(context.Context, *CompletionRequest) error
	// ClientTools is the per-turn broker of pending client tool calls: it is
	// created by the chat at StartTurn (DRC client tools §timeout and
	// §idempotency) and handed to the runtime so the parent and every
	// subagent share one pending map for the turn. Nil disables client tool
	// execution (the tools are still offered when the registry resolves
	// them, but the call answers a structured "not configured" error).
	ClientTools     *clienttools.Broker
	DeliveryInbox   *DeliveryInbox
	ClientInference *ClientInference
	LocalOperation  *LocalOperation
	LocalDelegation *LocalDelegation
}

// Completion is one execution record: the orchestrator completion with
// aggregated usage of the whole turn (orchestrator + all children).
type Completion struct {
	ProtocolVersion    int
	ID                 string
	InstanceID         string
	ProjectID          string
	APIKeyID           string
	WorkspaceID        string
	ChatID             string
	TeamID             string
	ParentCompletionID string
	AgentID            string
	AgentName          string
	AgentRole          string
	Model              string
	ReportedModel      string
	ReasoningEffort    string
	MaxOutputTokens    int
	ContextSummary     bool
	// SubagentModels collects the effective model of every finished subagent
	// of the turn (foreground and background), deduplicated, for the
	// completions.models_subagents column.
	SubagentModels     []string
	Status             string
	FinishReason       string
	Anonymize          bool
	DictionaryRevision int64
	Usage              Usage
	// CostUSD is the total turn cost in USD, computed in finish() from the
	// aggregated LLM and Sprite usage.
	UsageCost   *usage.Summary
	CostUnknown bool
	CostUSD     float64
	StartedAt   time.Time
	FinishedAt  time.Time
}

// TeamResolver resolves the runtime team and the effective models for the
// orchestrator and its members. *Store satisfies TeamResolver.
type TeamResolver interface {
	ResolveTeam(ctx context.Context, projectID, workspaceID, chatID string) (TeamDefinition, error)
	ResolveOrchestratorModel(ctx context.Context, requested string, def AgentDefinition) (string, error)
	ResolveMemberModel(ctx context.Context, member AgentDefinition, parentEffective string) (string, error)
}

// Runtime is the production orchestration runtime: it resolves the team bound
// to the chat, runs the orchestrator loop with foreground/background
// delegations in goroutines and closes the stream with exactly one terminal
// event. Safe for concurrent ExecuteTurn on different chats.
type Runtime struct {
	images          ImageGenerator
	journalInterval time.Duration
	journal         *completions.Journal
	turnAdmission   TurnAdmissionFunc
	taskJournal     detachedJournal
	usageReporter   usage.Reporter
	wiki            *wiki.Service
	resolver        TeamResolver
	provider        Provider
	piiService      *pii.Service
	cfg             subagent.Config
	primaryTools    []string
	compaction      CompactionConfig

	mu              sync.Mutex
	fs              fakesystem.Filesystem
	codeExec        CodeExecutor
	active          map[string]*activeTurn
	children        map[string]*childTask
	detachedSlots   map[string]chan struct{}
	writer          completions.Writer
	clientReg       clienttools.Registry
	cronCaller      cron.ToolCaller
	meter           *metering
	billingNotifier BillingNotifier

	chatTitleStore ChatTitleStore
	titleTimeout   time.Duration

	approvedBudgetMindProjectID string

	finalizationGrace time.Duration
}

type activeTurn struct {
	cancel    context.CancelFunc
	fg        chan struct{}
	turnID    string
	lifecycle *turnLifecycle
}

func (st *turnState) reauthorizeAdmission() error {
	if !auth.HasKeyReauthorization(st.ctx) {
		return nil
	}
	return auth.ReauthorizeKey(st.ctx, st.req.ProjectID, st.req.APIKeyID)
}

// NewRuntime returns a Runtime driving resolver and provider under cfg;
// primaryTools names the orchestrator-primary tools always denied to
// subagents in the permission derivation.
func NewRuntime(resolver TeamResolver, provider Provider, cfg subagent.Config, primaryTools ...string) *Runtime {
	tools := append([]string(nil), primaryTools...)
	if !slices.Contains(tools, setChatTitleToolName) {
		tools = append(tools, setChatTitleToolName)
	}
	return &Runtime{
		resolver:     resolver,
		provider:     provider,
		cfg:          cfg,
		primaryTools: tools,
		compaction:   CompactionConfigFromEnv(),
		titleTimeout: defaultChatTitleTimeout,
		active:       make(map[string]*activeTurn),
		children:     make(map[string]*childTask),
	}
}

func (rt *Runtime) approvedBudgetMindProject() string {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.approvedBudgetMindProjectID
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

func (rt *Runtime) SetCronToolCaller(caller cron.ToolCaller) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.cronCaller = caller
}

func (rt *Runtime) cronToolCaller() cron.ToolCaller {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.cronCaller
}

func (rt *Runtime) loadClientTools(ctx context.Context, projectID string) ([]clienttools.Definition, error) {
	reg := rt.clientToolsRegistry()
	if reg == nil {
		return nil, nil
	}
	defs, err := reg.ForProject(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("orchestrator: load client tools for project %s: %w", projectID, err)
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
	if req.ProtocolVersion == 0 {
		req.ProtocolVersion = protocol.Current
	}
	if err := rt.validateTurn(req, sink); err != nil {
		return Completion{}, err
	}
	parent := &Completion{
		ProtocolVersion:    req.ProtocolVersion,
		ID:                 req.CompletionID,
		Anonymize:          req.Anonymize,
		ReasoningEffort:    req.ReasoningEffort,
		MaxOutputTokens:    req.MaxOutputTokens,
		ContextSummary:     req.ContextSummary,
		DictionaryRevision: req.DictionaryRevision,
		InstanceID:         req.InstanceID,
		ProjectID:          req.ProjectID,
		APIKeyID:           req.APIKeyID,
		WorkspaceID:        req.WorkspaceID,
		ChatID:             req.ChatID,
		TeamID:             req.TeamID,
		Status:             StatusRunning,
		StartedAt:          time.Now().UTC(),
	}
	if parent.ID == "" {
		parent.ID = NewCompletionID()
	}
	if parent.InstanceID == "" {
		parent.InstanceID = NewInstanceID()
	}
	if err := rt.prepareJournal(ctx, &req, parent); err != nil {
		return Completion{}, err
	}
	scope := usage.Scope{ProjectID: req.ProjectID, APIKeyID: req.APIKeyID, WorkspaceID: req.WorkspaceID, ChatID: req.ChatID, OriginType: "turn", OriginID: parent.ID, Purpose: "orchestrator"}
	if req.Claim != nil {
		scope.ClaimToken = req.Claim.Token
		scope.ClaimFence = req.Claim.Fence
	}
	if req.PrivacyTurn != nil {
		ctx = pii.WithTurn(ctx, req.PrivacyTurn)
	}
	ctx = WithToolPIIFields(ctx, req.ToolPIIFields)
	ctx = usage.WithScope(ctx, scope)
	turnCtx, cancel := context.WithCancel(ctx)
	st := &turnState{
		rt:               rt,
		ctx:              turnCtx,
		req:              req,
		sink:             sink,
		parent:           parent,
		turnID:           parent.ID,
		parentInstanceID: parent.InstanceID,
		inject:           make(chan backgroundNotification, maxRunningBackground+maxQueuedBackground),
		clientTools:      req.ClientTools,
		deliveryInbox:    req.DeliveryInbox,
		provider:         rt.provider,
	}
	if req.PrivacyTurn != nil {
		st.provider = wrapPrivacyProvider(rt.provider, req.PrivacyTurn)
	}
	st.lifecycle = newTurnLifecycle(turnCtx, sink, parent)
	st.lifecycle.setPrivacyState(req.PrivacyTurn, req.DictionaryRevision)
	st.lifecycle.deliveryInbox = req.DeliveryInbox
	st.ctx = usage.WithCostObserver(st.ctx, &st.lifecycle.costs)
	st.lifecycle.prepareTerminal = req.PrepareTerminal
	if rt.usageReporter != nil {
		st.lifecycle.beforeTerminal = func(completion *Completion) {
			recordCtx, recordCancel := context.WithTimeout(context.WithoutCancel(turnCtx), 5*time.Second)
			defer recordCancel()
			_ = rt.usageReporter.CloseScope(recordCtx, scope)
			summary, err := rt.usageReporter.Summary(recordCtx, scope)
			if err != nil {
				completion.CostUnknown = true
				return
			}
			completion.UsageCost = &summary
			completion.CostUnknown = summary.Status != "complete"
			if !completion.CostUnknown {
				completion.CostUSD = 0
				for _, total := range summary.Totals {
					if total.Currency != "USD" {
						completion.CostUnknown = true
						break
					}
					amount, parseErr := strconv.ParseFloat(total.Amount, 64)
					if parseErr != nil {
						completion.CostUnknown = true
						break
					}
					completion.CostUSD += amount
				}
			}
		}
	}
	beforeTerminal := st.lifecycle.beforeTerminal
	st.lifecycle.beforeTerminal = func(completion *Completion) {
		if beforeTerminal != nil {
			beforeTerminal(completion)
		}
		completion.Anonymize = req.Anonymize
	}
	if rt.finalizationGrace > 0 {
		st.lifecycle.grace = rt.finalizationGrace
	}
	st.bg = newBGScheduler(st, maxRunningBackground, maxQueuedBackground)
	st.lifecycle.onFinalized = func(frozen Completion) {
		if st.bg != nil {
			st.bg.drainQueue()
		}
		rt.revokeTurnChildren(st)
		rt.writeCompletion(st, &frozen)
	}
	st.cancel = cancel
	defer cancel()
	rt.journalLifecycle(st, req.Claim)
	if st.req.PrepareTurn != nil {
		prepare := st.req.PrepareTurn
		st.req.PrepareTurn = nil
		if err := prepare(st.ctx, &st.req); err != nil && st.req.PreflightError == nil {
			st.req.PreflightError = err
		}
		st.lifecycle.setPrivacyState(st.req.PrivacyTurn, st.req.DictionaryRevision)
		if st.req.PrivacyTurn != nil {
			st.ctx = pii.WithTurn(st.ctx, st.req.PrivacyTurn)
			st.provider = wrapPrivacyProvider(rt.provider, st.req.PrivacyTurn)
		}
	}
	at := &activeTurn{
		cancel:    cancel,
		fg:        make(chan struct{}, maxForegroundConcurrency),
		turnID:    parent.ID,
		lifecycle: st.lifecycle,
	}
	rt.mu.Lock()
	rt.active[req.ChatID] = at
	rt.mu.Unlock()
	defer func() {
		rt.mu.Lock()
		if cur, ok := rt.active[req.ChatID]; ok && cur == at {
			delete(rt.active, req.ChatID)
		}
		rt.mu.Unlock()
	}()
	st.lifecycle.watch()

	if req.Filesystem != nil {
		st.fs = req.Filesystem
	} else {
		st.fs = rt.Filesystem()
	}
	if service := rt.wikiService(); service != nil && st.fs != nil {
		st.fs = &wiki.Filesystem{Legacy: st.fs, Service: service, Actor: st.wikiActor()}
	} else if st.fs != nil {
		st.fs = fakesystem.NewLegacyIsolation(st.fs)
	}
	return rt.executeTurn(st)
}

func (rt *Runtime) InterruptTurn(chatID, turnID string) bool {
	rt.mu.Lock()
	at, ok := rt.active[chatID]
	rt.mu.Unlock()
	if !ok || at.turnID != turnID || at.lifecycle == nil {
		return false
	}
	select {
	case <-at.lifecycle.done():
		return true
	default:
	}
	at.lifecycle.requestInterrupt(interruptedOutcome())
	at.cancel()
	select {
	case <-at.lifecycle.done():
		return true
	case <-time.After(at.lifecycle.grace + time.Second):
		return at.lifecycle.isClosed()
	}
}

func (rt *Runtime) validateTurn(req CompletionRequest, sink EventSink) error {
	if req.MaxOutputTokens < 0 || (req.MaxOutputTokens > 0 && (!req.ExactModel || req.RequestedModel == "")) {
		return ErrInvalidMaxOutputTokens
	}
	if req.ReasoningEffort != "" {
		if _, err := usage.WithReasoningEffort(context.Background(), req.ReasoningEffort); err != nil {
			return err
		}
		if !req.ExactModel || req.RequestedModel == "" {
			return usage.ErrInvalidReasoningEffort
		}
	}
	switch {
	case req.ProtocolVersion != protocol.Current:
		return protocol.ErrUpgradeRequired
	case req.ProjectID == "":
		return errors.New("orchestrator: project_id is required")
	case req.APIKeyID == "":
		return errors.New("orchestrator: api_key_id is required")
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
	payload := map[string]any{"turn_id": st.turnID, "input": turnDisplayInput(st)}
	if st.req.ReasoningEffort != "" {
		payload["reasoning_effort"] = st.req.ReasoningEffort
	}
	if st.req.MaxOutputTokens > 0 {
		payload["max_output_tokens"] = st.req.MaxOutputTokens
	}
	if len(st.req.Attachments) > 0 {
		payload["attachments"] = st.req.Attachments
	}
	if st.req.TurnSource == "cron" {
		payload["source"] = "cron"
	}
	if err := st.emit(EventTurnStarted, nil, payload); err != nil {
		return rt.finish(st, err)
	}
	if st.req.Anonymize {
		delta := map[string]string{}
		revision := st.req.DictionaryRevision
		if st.req.PrivacyTurn != nil {
			snapshot := st.req.PrivacyTurn.Snapshot()
			delta = snapshot.Delta
			revision = snapshot.Revision
		}
		if err := st.emit(EventTurnDictionaryDelta, nil, map[string]any{
			"turn_id":             st.turnID,
			"dictionary_delta":    delta,
			"dictionary_revision": revision,
		}); err != nil {
			return rt.finish(st, err)
		}
	}
	if st.ctx.Err() != nil {
		return rt.finish(st, errTurnCancelled)
	}
	if st.req.PreflightError != nil {
		return rt.finish(st, &codedError{code: "pii_preflight_failed", err: errors.New("privacy preflight failed")})
	}

	team, err := rt.resolver.ResolveTeam(st.ctx, st.req.ProjectID, st.req.WorkspaceID, st.req.ChatID)
	if err != nil {
		return rt.finish(st, &codedError{code: "team_resolution_failed", err: err})
	}
	st.team = team
	if err := ValidateClientTurnContext(team, st.req.ClientTurnContext); err != nil || st.req.ClientTurnContext != nil && (!st.req.ExactModel || st.req.Anonymize || len(st.req.Attachments) > 0 || st.req.ClientInference != nil || st.req.LocalOperation != nil || st.req.LocalDelegation != nil || st.clientTools == nil || hasAttachmentContext(st.req.Messages)) {
		return rt.finish(st, &codedError{code: "invalid_client_turn_context", err: ErrClientTurnContext})
	}
	if st.req.ContextSummary && (!st.req.ExactModel || st.req.LocalOperation != nil || st.req.LocalDelegation != nil || st.req.ClientInference != nil || st.req.Anonymize || len(st.req.Attachments) > 0) {
		return rt.finish(st, &codedError{code: "context_import_policy", err: errors.New("invalid client summary policy")})
	}
	if st.req.ContextDigest != "" && (!SupportsClientContextImport(team) || st.req.Anonymize || len(st.req.Attachments) > 0) {
		return rt.finish(st, &codedError{code: "context_import_policy", err: errors.New("client context import policy unavailable")})
	}
	if st.req.TeamID != "" && team.ID != st.req.TeamID {
		return rt.finish(st, &codedError{code: "team_mismatch", err: errors.New("resolved team does not match the chat team")})
	}
	st.ctx = WithProviderIdentity(st.ctx, ProviderIdentity{AgentName: team.Orchestrator.Name, InstanceID: st.parentInstanceID, TaskPrompt: latestUserPrompt(st.req.Messages)})
	if !st.lifecycle.updateParent(func(c *Completion) {
		c.TeamID = team.ID
		c.AgentID = team.Orchestrator.ID
		c.AgentName = team.Orchestrator.Name
		c.AgentRole = team.Orchestrator.Mode
	}) {
		return rt.finish(st, errTurnCancelled)
	}
	if st.req.LocalOperation != nil {
		return rt.executeLocalOperationTurn(st, team)
	}
	if st.req.LocalDelegation != nil {
		if st.req.ClientInference != nil {
			return rt.finish(st, &codedError{code: "local_delegation_unavailable", err: fmt.Errorf("%w: local delegation cannot share a turn with client inference", ErrLocalDelegationUnavailable)})
		}
		if err := st.req.LocalDelegation.Validate(); err != nil {
			return rt.finish(st, &codedError{code: "local_delegation_unavailable", err: err})
		}
	}

	if err := validateClientInference(st.req.ClientInference); err != nil {
		return rt.finish(st, &codedError{code: "client_inference_unavailable", err: err})
	}
	if st.req.ClientInference == nil {
		if _, present, _ := planModelSignal(team.Orchestrator); present {
			superseded := st.req.LocalDelegation != nil && (st.req.ExactModel || st.req.StrictModel)
			if !superseded {
				return rt.finish(st, &codedError{code: "client_inference_unavailable", err: fmt.Errorf("%w: orchestrator requires a live client inference channel", ErrClientInferenceUnavailable)})
			}
		}
	}
	if st.isPlanTurn() && hasAttachmentContext(st.req.Messages) {
		return rt.finish(st, &codedError{code: "client_inference_unavailable", err: fmt.Errorf("%w: native file attachments are not supported on the plan route", ErrClientInferenceUnavailable)})
	}
	if len(st.req.Attachments) > 0 && st.isPlanTurn() {
		return rt.finish(st, &codedError{code: "client_inference_unavailable", err: fmt.Errorf("%w: native file attachments are not supported on the plan route", ErrClientInferenceUnavailable)})
	}
	if st.hasLiveRelay() && !st.isPlanTurn() && hasPlanDescendant(team) && (hasAttachmentContext(st.req.Messages) || len(st.req.Attachments) > 0) {
		return rt.finish(st, &codedError{code: "client_inference_unavailable", err: fmt.Errorf("%w: native file attachments are not supported on the plan route", ErrClientInferenceUnavailable)})
	}
	model, err := rt.resolveRootModel(st, team.Orchestrator)
	if err != nil {
		return rt.finish(st, &codedError{code: "model_resolution_failed", err: err})
	}
	if st.req.ReasoningEffort != "" {
		if !st.req.ExactModel || st.req.ClientInference != nil || st.req.LocalOperation != nil || st.req.LocalDelegation != nil {
			return rt.finish(st, &codedError{code: "unsupported_reasoning_effort", err: ErrReasoningEffortUnsupported})
		}
		if err := rt.ValidateRootReasoningEffort(st.ctx, model, st.req.ReasoningEffort); err != nil {
			return rt.finish(st, &codedError{code: "unsupported_reasoning_effort", err: err})
		}
	}
	if st.req.MaxOutputTokens != 0 {
		if !st.req.ExactModel || st.req.ClientInference != nil || st.req.LocalOperation != nil || st.req.LocalDelegation != nil {
			return rt.finish(st, &codedError{code: "unsupported_max_output_tokens", err: ErrMaxOutputTokensUnsupported})
		}
		if err := rt.ValidateRootMaxOutputTokens(st.ctx, model, st.req.MaxOutputTokens); err != nil {
			return rt.finish(st, &codedError{code: "unsupported_max_output_tokens", err: err})
		}
	}
	st.model = model
	st.compaction = rt.compactionConfig().forChat(team.ChatCompactionThreshold)
	if st.req.ContextSummary {
		if err := rt.ValidateContextSummary(st.ctx, team, model, st.req.Messages, st.req.MaxOutputTokens, st.req.ClientTurnContext); err != nil || !st.req.ExactModel || st.req.Anonymize || len(st.req.Attachments) > 0 {
			return rt.finish(st, &codedError{code: "context_import_policy", err: errors.New("invalid client summary policy")})
		}
	}
	if st.isPlanTurn() || st.req.ContextSummary || st.req.ClientTurnContext != nil {
		st.compaction = CompactionConfig{}
	} else if st.compaction.Enabled() {
		window, err := rt.attachmentWindow(st.ctx, model)
		if err != nil {
			return rt.finish(st, &codedError{code: "model_context_window_unavailable", err: err})
		}
		st.compaction.ContextWindowTokens = window
	}
	if !st.lifecycle.updateParent(func(c *Completion) { c.Model = model }) {
		return rt.finish(st, errTurnCancelled)
	}
	st.perms = rootPermissions(team.Orchestrator)
	if st.req.ClientTurnContext == nil {
		st.addWikiLookup()
	}
	st.history = cloneMessages(st.req.Messages)
	// The compaction estimate starts from the previous turn's provider-
	// reported prompt tokens; the first provider call of this turn replaces
	// both fields with exact values.
	st.lastPromptTokens = st.req.PromptTokensHint
	st.lastHistoryLen = st.req.HintHistoryLen

	if err := st.reauthorizeAdmission(); err != nil {
		return rt.finish(st, &codedError{code: "authorization_revoked", err: err})
	}
	if st.req.ClientTurnContext == nil {
		if err := rt.loadProjectSkills(st); err != nil {
			return rt.finish(st, &codedError{code: "project_skills_resolution_failed", err: err})
		}
	}
	if err := rt.loadTurnClientTools(st); err != nil {
		return rt.finish(st, &codedError{code: "client_tools_resolution_failed", err: err})
	}

	rootRef := orchestratorRef(team, st.parentInstanceID)
	rootPayload := map[string]any{
		"name":      team.Orchestrator.Name,
		"role":      "orchestrator",
		"model":     model,
		"parent_id": nil,
	}
	if st.req.ReasoningEffort != "" {
		rootPayload["reasoning_effort"] = st.req.ReasoningEffort
	}
	if st.req.MaxOutputTokens > 0 {
		rootPayload["max_output_tokens"] = st.req.MaxOutputTokens
	}
	admitted, err := st.lifecycle.startRoot(*rootRef, rootPayload)
	if err != nil {
		return rt.finish(st, err)
	}
	if !admitted {
		return rt.finish(st, errTurnCancelled)
	}

	if err := rt.ensureChatTitle(st); err != nil {
		return rt.finish(st, err)
	}

	for {
		if err := rt.executeParentLoop(st); err != nil {
			return rt.finish(st, err)
		}
		if st.bg.expected() > 0 {
			if err := rt.waitForTurnInput(st); err != nil {
				return rt.finish(st, err)
			}
			continue
		}
		if st.deliveryInbox != nil {
			inputs, sealed := st.deliveryInbox.SealIfEmpty()
			if len(inputs) > 0 {
				if err := st.appendDeliveryInputs(inputs); err != nil {
					return rt.finish(st, err)
				}
				st.finalText = ""
				continue
			}
			if !sealed {
				continue
			}
		}
		if st.ctx.Err() != nil {
			return rt.finish(st, errTurnCancelled)
		}
		if st.finalText != "" {
			if err := st.emitDisplayTextWithProducer(st.foregroundDisplayProducerContext(), EventAgentTextDone, orchestratorRef(st.team, st.parentInstanceID), map[string]any{"text": st.finalText}); err != nil {
				return rt.finish(st, err)
			}
		}
		return rt.finish(st, nil)
	}
}

func (rt *Runtime) waitForTurnInput(st *turnState) error {
	for st.bg.expected() > 0 {
		select {
		case <-st.ctx.Done():
			return errTurnCancelled
		case notification := <-st.inject:
			st.bg.consume()
			w := notification.content
			if turn := st.req.PrivacyTurn; turn != nil {
				var err error
				if notification.providerOutput {
					err = ValidateProviderText(turn, w)
				} else {
					w, err = protectText(st.ctx, turn, w)
				}
				if err != nil {
					st.failPrivacy()
					return PrivacyBoundaryError(err)
				}
			}
			st.appendHistory(Message{
				Role:             "user",
				Content:          w + "\n\n" + BackgroundProcessDirective,
				providerText:     st.req.PrivacyTurn != nil,
				protectedHistory: st.req.PrivacyTurn != nil,
			})
			st.syncHistory()
			return nil
		case <-st.deliveryInbox.Wake():
			n, err := st.drainDeliveryInputs()
			if err != nil {
				return err
			}
			if n > 0 {
				return nil
			}
		}
	}
	return nil
}

func (rt *Runtime) finish(st *turnState, turnErr error) (Completion, error) {
	if turnErr != nil {
		st.deliveryInbox.Close()
	}
	if st.lifecycle.isClosed() {
		select {
		case <-st.lifecycle.done():
		case <-time.After(st.lifecycle.grace):
		}
		return st.lifecycle.resultSnapshot(), normalizedTurnError(turnErr)
	}
	out := outcomeForTurnError(turnErr)
	if turnErr != nil {
		st.lifecycle.latchIntent(out)
	}
	if st.bg != nil {
		if turnErr != nil {
			st.cancel()
		}
		st.bg.drainQueue()
		st.bg.wait()
	}
	result := st.lifecycle.finalize(out, st.finalText)
	return result, normalizedTurnError(turnErr)
}

func (rt *Runtime) revokeTurnChildren(st *turnState) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	for id, child := range rt.children {
		if child.st == st {
			delete(rt.children, id)
		}
	}
}

func normalizedTurnError(turnErr error) error {
	if turnErr != nil && !errors.Is(turnErr, context.Canceled) {
		return turnErr
	}
	return nil
}

func outcomeForTurnError(turnErr error) turnOutcome {
	switch {
	case turnErr == nil:
		return completedOutcome()
	case errors.Is(turnErr, context.Canceled):
		return cancelledOutcome()
	default:
		out := turnOutcome{
			status:  StatusFailed,
			reason:  FinishError,
			code:    "provider_error",
			message: sanitizeError(turnErr),
		}
		var coded *codedError
		var attachmentFailure *attachments.Error
		switch {
		case errors.Is(turnErr, ErrPrivacyBoundary):
			out.code = "pii_protection_failed"
			out.message = "privacy protection failed"
		case errors.As(turnErr, &coded):
			out.code = coded.code
		case errors.As(turnErr, &attachmentFailure):
			out.code = attachmentFailure.Code
		case errors.Is(turnErr, errMaxIterations):
			out.code = "max_iterations"
		case errors.Is(turnErr, errToolLoop):
			out.code = "tool_loop"
		}
		return out
	}
}

// loadTurnClientTools loads the user client tool registry once per turn and
// resolves the orchestrator's visible client tools from its
// external_tools_enabled names.
func (rt *Runtime) loadTurnClientTools(st *turnState) error {
	if st.req.ClientTurnContext != nil {
		st.parentClientTools = st.req.ClientTurnContext.definitions()
		st.clientDefs = st.parentClientTools
		st.parentClientToolByName = make(map[string]clienttools.Definition, len(st.parentClientTools))
		for _, def := range st.parentClientTools {
			st.parentClientToolByName[def.Name] = def
		}
		return nil
	}
	defs, err := rt.loadClientTools(st.ctx, st.req.ProjectID)
	if err != nil {
		return err
	}
	if err := validateToolPIISelections(defs, st.req.ToolPIIFields); err != nil {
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
	if w == nil || rt.journal != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(st.lifecycle.ctx), 5*time.Second)
	defer cancel()
	_ = w.Write(ctx, RecordFromCompletion(*c))
}

// usageMap builds the ATP usage object of one completion: token counts, the
// cost in USD, the wall-clock duration and the Sprite CPU time and RAM, plus
// the tool call count.
func usageMap(p *Completion, usage Usage) map[string]any {
	result := usagePayload(usage, p.CostUSD, p.StartedAt, p.FinishedAt)
	result["billing"] = map[string]any{"status": "inactive"}
	if p.UsageCost != nil {
		result["usage_cost"] = p.UsageCost
	}
	if p.CostUnknown {
		result["cost_usd"] = nil
	}
	return result
}

func usagePayload(usage Usage, costUSD float64, started, finished time.Time) map[string]any {
	return UsageObject(usage, costUSD, durationMs(started, finished))
}

func UsageObject(usage Usage, costUSD float64, durationMS int64) map[string]any {
	return map[string]any{
		"input_tokens":     usage.PromptTokens,
		"output_tokens":    usage.CompletionTokens,
		"cost_usd":         costUSD,
		"duration_ms":      durationMS,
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

func (rt *Runtime) SetUsageReporter(reporter usage.Reporter) { rt.usageReporter = reporter }

func (rt *Runtime) SetTurnAdmission(admission TurnAdmissionFunc) {
	rt.mu.Lock()
	rt.turnAdmission = admission
	rt.mu.Unlock()
}

func (rt *Runtime) SetPIIService(service *pii.Service) {
	rt.mu.Lock()
	rt.piiService = service
	rt.mu.Unlock()
}

func (rt *Runtime) SetJournalInterval(interval time.Duration) {
	rt.journalInterval = interval
}

func (rt *Runtime) SetFinalizationGrace(grace time.Duration) {
	rt.finalizationGrace = grace
}
func legacyCost(completion *Completion) any {
	if completion.CostUnknown {
		return nil
	}
	return completion.CostUSD
}

func turnDisplayInput(st *turnState) string {
	if st.req.DisplayInput != "" {
		return st.req.DisplayInput
	}
	return lastUserMessage(st)
}

func (rt *Runtime) ValidateAttachmentContext(ctx context.Context, projectID, workspace, chat, model string, history []Message) error {
	return rt.validateAttachmentContext(ctx, projectID, workspace, chat, model, history, false)
}

func (rt *Runtime) ValidateSelectedModelAttachmentContext(ctx context.Context, projectID, workspace, chat, model string, history []Message) error {
	return rt.validateAttachmentContext(ctx, projectID, workspace, chat, model, history, true)
}

func (rt *Runtime) validateAttachmentContext(ctx context.Context, projectID, workspace, chat, model string, history []Message, exact bool) error {
	team, err := rt.resolver.ResolveTeam(ctx, projectID, workspace, chat)
	if err != nil {
		return err
	}
	if !rt.compactionConfig().forChat(team.ChatCompactionThreshold).Enabled() {
		return errors.New("context budget is not configured")
	}
	resolved := model
	if !exact {
		resolved, err = rt.resolver.ResolveOrchestratorModel(ctx, model, team.Orchestrator)
		if err != nil {
			return err
		}
	}
	window, err := rt.attachmentWindow(ctx, resolved)
	if err != nil {
		if exact {
			return fmt.Errorf("%w: %v", ErrModelCatalogUnavailable, err)
		}
		return err
	}
	if err := validateNativeFiles(ctx, rt.resolver, resolved, history); err != nil {
		var coded *codedError
		if exact && errors.As(err, &coded) {
			switch coded.code {
			case "attachment_model_unsupported":
				return fmt.Errorf("%w: %v", ErrModelIncompatible, err)
			case "attachment_capability_unavailable":
				return fmt.Errorf("%w: %v", ErrModelCatalogUnavailable, err)
			}
		}
		return err
	}
	for _, member := range team.Subagents() {
		childModel, err := rt.resolver.ResolveMemberModel(ctx, member.Agent, resolved)
		if err != nil {
			return err
		}
		if err := validateNativeFiles(ctx, rt.resolver, childModel, history); err != nil {
			return err
		}
		childWindow, err := rt.attachmentWindow(ctx, childModel)
		if err != nil {
			return err
		}
		window = min(window, childWindow)
	}
	size := estimateTextTokens(OrchestratorPrompt(team.Orchestrator, invocableDescriptions(team))) + estimateMessageTokens(history)
	if size+attachmentAdmissionReserveTokens > window {
		return errors.New("complete input exceeds conservative context budget")
	}
	return nil
}
