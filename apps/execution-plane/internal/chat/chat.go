package chat

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/billing"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/fakesystem"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

// subscriberBuffer is the capacity of every subscriber channel; a slow
// subscriber is dropped by the non-blocking fan-out instead of blocking the
// chat.
const subscriberBuffer = 256

// Chat is one Agent Team Protocol chat: the replayable event buffer, the
// subscriber fan-out, the SSE stream and the turn lifecycle. Sequence numbers
// are monotonic per chat and continuous across turns, so replay with
// ?after=<seq> returns the full chat tail regardless of how many turns have
// passed. All methods are safe for concurrent use.
type Chat struct {
	jobs                 map[string]*delegatedJob
	jobAdmissions        map[string]jobAdmission
	turnJobs             map[string]*delegatedJob
	deliveryMu           sync.Mutex
	deliveries           map[string]*deliveryRecord
	deliveryQueue        []string
	deliveryRunning      bool
	tasks                map[string]*taskRecord
	delegations          map[string]delegationRecord
	knownTurns           map[string]bool
	strictTurns          map[string]bool
	turnModels           map[string]string
	turnReasoningEfforts map[string]string
	turnMaxOutputTokens  map[string]int
	nativeTurns          map[string]bool
	chatCostUnknown      bool
	manager              *Manager
	cfg                  Config
	lifecycleCtx         context.Context
	cancelLifecycle      context.CancelFunc
	invalidated          bool
	chatID               string
	projectID            string
	workspaceID          string
	teamID               string
	model                string
	// fs is the workspace-scoped fake filesystem adapter of this chat,
	// created by Manager.GetOrCreate and handed to every CompletionRequest.
	fs fakesystem.Filesystem

	mu sync.Mutex
	// nextSeq starts at 1 and is monotonic per chat across turns.
	nextSeq                             int64
	events                              []orchestrator.Event
	subscribers                         map[chan orchestrator.Event]struct{}
	history                             []orchestrator.Message
	currentTurnID                       string
	currentContextSummary               bool
	currentContextDigest                string
	turnStart                           time.Time
	turnCancel                          context.CancelFunc
	turnCtx                             context.Context
	turnDone                            chan struct{}
	deliveryInbox                       *orchestrator.DeliveryInbox
	pendingDeliveryEvents               []orchestrator.Event
	turnInProgress                      bool
	privacyEnabled                      bool
	protectedSnapshot                   *ProtectedContextSnapshot
	lastCertifiedTurn                   string
	protectedDurable                    bool
	privacyTurn                         *pii.Turn
	privacyDelta                        map[string]string
	privacyRevision                     int64
	privacyInitialDeltaEmitted          bool
	privacyAnonymizationStartedEmitted  bool
	privacyAnonymizationOutcome         string
	privacyAnonymizationOutcomeCaptured bool
	privacyAnonymizationFinishedEmitted bool
	// terminalDone guards exactly-one-terminal-event per turn: the runtime
	// emits one terminal event and any duplicate (for example the runtime
	// turn.cancelled racing a shutdown turn.failed) is dropped.
	terminalDone         bool
	turnStarted          bool
	turnInput            string
	turnSource           string
	turnDeliveryMessages []orchestrator.Message
	runtimeContextSynced bool
	hydrationErr         error
	// Cumulative turn usage/cost over the chat lifetime: the conversation
	// totals injected into every terminal event as chat_usage/chat_cost.
	chatInputTokens             int
	chatOutputTokens            int
	chatToolCalls               int
	chatSpriteMS                int64
	chatSpriteRAMGBMs           int64
	chatDurationMS              int64
	chatCostUSD                 float64
	forkInitialized             bool
	currentTurnAPIKeyID         string
	controlActorAPIKeyID        string
	pendingControlActorAPIKeyID string
	controlMu                   sync.Mutex
	turnHasLiveRelay            bool
	turnClientInferenceTools    bool
	turnLocalDelegation         bool
	turnLocalOperation          bool
	turnProofHash               [sha256.Size]byte
	turnProofBound              bool
	turnClientInferenceSource   string
	billingNotices              map[string]struct{}

	// compactAtSeq is the seq of the last compaction event (0 = none): the
	// value persisted into chat_contexts.compact_at_seq.
	compactAtSeq int64
	// lastTurnPromptTokens is the provider-reported prompt tokens of the
	// last completed turn (usage.input_tokens of its terminal event), the
	// compaction estimate baseline for the next turn; lastTurnHistoryLen is
	// the history length it covers.
	lastTurnPromptTokens int
	lastTurnHistoryLen   int

	// Context persistence: snapshots are ordered by snapSeq so the newest
	// write always lands last, and serialized per chat by ctxWriteMu.
	snapSeq            int64
	lastContextWritten int64
	ctxWriteMu         sync.Mutex

	// Idle eviction: lastActivity is touched by every buffered non-ping
	// event and by mutations (turn start, restore, fork); the timer fires
	// after the manager's idle window and evicts the chat unless a turn is
	// active or activity resumed.
	lastActivity time.Time
	idleTimer    *time.Timer

	// signer signs client tool request canonical payloads (manager config);
	// broker is the pending map of the ACTIVE turn, created at StartTurn
	// and reset at the terminal events.
	signer clienttools.RequestSigner
	broker *clienttools.Broker
}

// newChat builds a live chat: no events are buffered until the first turn
// starts, so the first event of a new chat is the first turn.started.
// initialHistory is the hydrated conversation context (empty for a fresh
// chat) and compactAtSeq its compaction marker.
func newChat(m *Manager, cfg Config, projectID, workspaceID, chatID, teamID, model string, fs fakesystem.Filesystem, initialHistory []orchestrator.Message, compactAtSeq int64) *Chat {
	lifecycleCtx, cancelLifecycle := context.WithCancel(m.ctx)
	c := &Chat{
		manager:         m,
		cfg:             cfg,
		lifecycleCtx:    lifecycleCtx,
		cancelLifecycle: cancelLifecycle,
		chatID:          chatID,
		projectID:       projectID,
		workspaceID:     workspaceID,
		teamID:          teamID,
		model:           model,
		fs:              fs,
		nextSeq:         1,
		events:          make([]orchestrator.Event, 0, 64),
		subscribers:     make(map[chan orchestrator.Event]struct{}),
		history:         cloneMessages(initialHistory),
		compactAtSeq:    compactAtSeq,
		lastActivity:    time.Now(),
		signer:          cfg.RequestSigner,
	}
	if m.cfg.IdleEvictAfter > 0 {
		c.idleTimer = time.AfterFunc(m.cfg.IdleEvictAfter, func() { m.evictIdle(c) })
	}
	return c
}

// ChatID returns the chat id.
func (c *Chat) ChatID() string { return c.chatID }

func (c *Chat) ProjectID() string { return c.projectID }

// WorkspaceID returns the workspace the chat belongs to.
func (c *Chat) WorkspaceID() string { return c.workspaceID }

// TeamID returns the team bound to the chat.
func (c *Chat) TeamID() string { return c.teamID }

// TurnID returns the id of the active turn, or of the most recently started
// turn when the chat is idle. The id is the orchestrator completion id
// (cmpl_<ulid>); it stays set until the next turn starts, so handlers can
// answer 202 {"turn_id": ...} race-free for the turn they just started,
// cancelled or steered.
func (c *Chat) TurnID() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.currentTurnID
}

// TurnInProgress reports whether a turn is currently running.
func (c *Chat) TurnInProgress() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.turnInProgress
}

// StartTurn starts a turn with message as the user input and returns
// immediately: the user message is appended to the chat history BEFORE the
// orchestrator launches, and the turn runs in a goroutine streaming into the
// chat buffer. The turn id is a fresh orchestrator completion id
// (cmpl_<ulid>) that becomes the envelope turn_id of every event of the
// turn. A message arriving while a turn is active is rejected with
// ErrTurnInProgress; a blank message is rejected with ErrInvalidMessage.
func (c *Chat) StartTurn(ctx context.Context, message string) error {
	return c.startUserTurn(ctx, message, nil)
}

func (c *Chat) StartPreparedTurn(ctx context.Context, input attachments.Prepared) error {
	input = clonePrepared(input)
	return c.startUserTurn(ctx, input.Input, &input)
}

func (c *Chat) StartTurnWithClientInference(ctx context.Context, message, rootSource, rootModel string, provider orchestrator.StreamingProvider) (string, error) {
	if strings.TrimSpace(message) == "" {
		return "", ErrInvalidMessage
	}
	var options turnOptions
	switch rootSource {
	case orchestrator.ClientInferenceSourcePlan:
		if strings.TrimSpace(rootModel) == "" {
			return "", fmt.Errorf("%w: plan root model is required", ErrClientInferenceUnavailable)
		}
		if provider == nil || isNilProvider(provider) {
			return "", fmt.Errorf("%w: no live client inference channel", ErrClientInferenceUnavailable)
		}
		options.clientInference = &orchestrator.ClientInference{Source: rootSource, Model: rootModel, Provider: provider}
		options.requestedModel = rootModel
	case orchestrator.ClientInferenceSourceProject:
		if rootModel != "" {
			options.requestedModel = rootModel
		} else {
			options.strictModel = true
		}
		options.clientInference = &orchestrator.ClientInference{Source: rootSource, Model: rootModel, Provider: provider}
	default:
		return "", fmt.Errorf("%w: unsupported root source %q", ErrClientInferenceUnavailable, rootSource)
	}
	options.connectionCtx = ctx
	if err := c.startUserTurnOptions(ctx, message, nil, options); err != nil {
		return "", err
	}
	return c.TurnID(), nil
}

func isPlanBinding(binding *orchestrator.ClientInference) bool {
	return binding != nil && binding.Source == orchestrator.ClientInferenceSourcePlan
}

func hasLiveRelayBinding(binding *orchestrator.ClientInference) bool {
	return binding != nil && binding.Provider != nil && !isNilProvider(binding.Provider)
}

func isNilProvider(provider orchestrator.StreamingProvider) bool {
	if provider == nil {
		return true
	}
	value := reflect.ValueOf(provider)
	switch value.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return value.IsNil()
	default:
		return false
	}
}

func (c *Chat) StartAnonymizedTurn(ctx context.Context, message string, dictionary map[string]string, prepared *attachments.Prepared) error {
	return c.StartAnonymizedTurnWithModelSelection(ctx, message, dictionary, prepared, false, true, "")
}

func (c *Chat) StartAnonymizedTurnWithModelSelection(ctx context.Context, message string, dictionary map[string]string, prepared *attachments.Prepared, strictModel, nativeTasks bool, model string) error {
	return c.StartAnonymizedTurnWithModelAndReasoningSelection(ctx, message, dictionary, prepared, strictModel, nativeTasks, model, "")
}

func (c *Chat) StartAnonymizedTurnWithModelAndReasoningSelection(ctx context.Context, message string, dictionary map[string]string, prepared *attachments.Prepared, strictModel, nativeTasks bool, model, effort string) error {
	return c.StartAnonymizedTurnWithModelReasoningAndOutputSelection(ctx, message, dictionary, prepared, strictModel, nativeTasks, model, effort, 0)
}

func (c *Chat) StartAnonymizedTurnWithModelReasoningAndOutputSelection(ctx context.Context, message string, dictionary map[string]string, prepared *attachments.Prepared, strictModel, nativeTasks bool, model, effort string, maxOutputTokens int) error {
	if prepared != nil {
		copyPrepared := clonePrepared(*prepared)
		prepared = &copyPrepared
		if !attachments.HasOCRText(copyPrepared.Manifest) && strings.TrimSpace(copyPrepared.Input) != "" {
			message = copyPrepared.Input
		}
	}
	return c.startAnonymizedWithContext(ctx, message, dictionary, prepared, strictModel, nativeTasks, model, effort, maxOutputTokens, nil, false)
}

func (c *Chat) StartAnonymizedTurnWithProtectedContext(ctx context.Context, message string, dictionary map[string]string, prepared *attachments.Prepared, strictModel, nativeTasks bool, model, effort string, maxOutputTokens int, protected *ProtectedContext, resumeAfter ...int64) error {
	return c.startAnonymizedWithContext(ctx, message, dictionary, prepared, strictModel, nativeTasks, model, effort, maxOutputTokens, protected, true, resumeAfter...)
}
func (c *Chat) startAnonymizedWithContext(ctx context.Context, message string, dictionary map[string]string, prepared *attachments.Prepared, strictModel, nativeTasks bool, model, effort string, maxOutputTokens int, protected *ProtectedContext, clientOwned bool, resumeAfter ...int64) error {
	if prepared != nil {
		copyPrepared := clonePrepared(*prepared)
		prepared = &copyPrepared
		if !attachments.HasOCRText(copyPrepared.Manifest) && strings.TrimSpace(copyPrepared.Input) != "" {
			message = copyPrepared.Input
		}
	}
	cursor := int64(0)
	if len(resumeAfter) > 0 {
		cursor = resumeAfter[0]
	}
	if cursor < 0 || cursor > MaxResumeAfterSequence || protected != nil && cursor != 0 && cursor < protected.SourceSeq {
		return ErrProtectedContext
	}
	return c.startUserTurnOptions(ctx, message, prepared, turnOptions{
		protectedContext:   protected,
		clientOwnedContext: clientOwned,
		resumeAfterSeq:     cursor,
		strictModel:        strictModel,
		legacyBackground:   !nativeTasks,
		requestedModel:     model,
		reasoningEffort:    effort,
		maxOutputTokens:    maxOutputTokens,
		anonymize:          true,
		dictionary:         cloneStringMap(dictionary),
	})
}

var ErrAttachmentContext = errors.New("complete attachment context does not fit")

func (c *Chat) startUserTurn(ctx context.Context, message string, prepared *attachments.Prepared) error {
	return c.startUserTurnOptions(ctx, message, prepared, turnOptions{})
}
func (c *Chat) startUserTurnOptions(ctx context.Context, message string, prepared *attachments.Prepared, options turnOptions) error {
	if strings.TrimSpace(message) == "" {
		return ErrInvalidMessage
	}
	if value := orchestrator.ClientTurnContextFromContext(ctx); value != nil {
		if prepared == nil || prepared.ClientTurnContextDigest != value.Digest() || options.requestedModel == "" || options.anonymize || len(prepared.Manifest) != 0 {
			return orchestrator.ErrClientTurnContext
		}
		if err := c.ValidateClientTurnContext(ctx, value); err != nil {
			return err
		}
	}
	options.prepared = prepared
	if prepared != nil {
		options.contextDigest = prepared.ContextDigest
		options.contextSummary = prepared.ContextSummary
	}
	if !c.deliveryMu.TryLock() {
		c.mu.Lock()
		busy := c.turnInProgress
		samePreparedTurn := busy && prepared != nil && c.currentTurnID == prepared.TurnID
		c.mu.Unlock()
		if samePreparedTurn {
			return c.startAcceptedTurn(ctx, message, options)
		}
		if busy {
			return ErrTurnInProgress
		}
		c.deliveryMu.Lock()
	}
	defer c.deliveryMu.Unlock()
	return c.startAcceptedTurn(ctx, message, options)
}

type turnStartOptions = turnOptions

func (c *Chat) startAcceptedTurn(ctx context.Context, message string, options turnStartOptions) error {
	if strings.TrimSpace(message) == "" {
		return ErrInvalidMessage
	}
	if options.anonymize && c.manager.cfg.PIIService == nil {
		return ErrPrivacyUnavailable
	}
	if options.localDelegation != nil && options.clientInference != nil {
		return fmt.Errorf("%w: local delegation cannot share a turn with client inference", ErrLocalDelegationUnavailable)
	}
	if options.clientInference != nil {
		switch options.clientInference.Source {
		case orchestrator.ClientInferenceSourcePlan:
			if strings.TrimSpace(options.clientInference.Model) == "" {
				return fmt.Errorf("%w: plan root model is required", ErrClientInferenceUnavailable)
			}
			if options.clientInference.Provider == nil || isNilProvider(options.clientInference.Provider) {
				return fmt.Errorf("%w: no live client inference channel", ErrClientInferenceUnavailable)
			}
			if options.prepared != nil && len(options.prepared.Manifest) > 0 {
				return fmt.Errorf("%w: native file attachments are not supported on the plan route", ErrClientInferenceUnavailable)
			}
		case orchestrator.ClientInferenceSourceProject:
		default:
			return fmt.Errorf("%w: unsupported client inference source", ErrClientInferenceUnavailable)
		}
	}
	if options.prepared != nil && (options.prepared.Model != options.requestedModel || options.prepared.ReasoningEffort != options.reasoningEffort || options.prepared.MaxOutputTokens != options.maxOutputTokens) && !isPlanBinding(options.clientInference) {
		return ErrModelPolicyConflict
	}

	if options.source != "" && options.source != "cron" {
		return ErrInvalidDeliverySource
	}
	c.mu.Lock()
	if options.job != nil && options.job.terminal {
		c.mu.Unlock()
		return context.Canceled
	}
	if c.invalidated {
		c.mu.Unlock()
		return ErrChatNotFound
	}
	if c.turnInProgress {
		if options.prepared != nil && c.currentTurnID == options.prepared.TurnID {
			if c.privacyEnabled != options.anonymize {
				c.mu.Unlock()
				return ErrExecutionPolicyConflict
			}
			if c.nativeTurns[c.currentTurnID] == options.legacyBackground {
				c.mu.Unlock()
				return ErrExecutionPolicyConflict
			}
			if c.strictTurns[c.currentTurnID] != options.strictModel {
				c.mu.Unlock()
				return ErrModelPolicyConflict
			}
			if c.currentContextSummary != options.contextSummary || c.currentContextDigest != options.contextDigest || c.turnModels[c.currentTurnID] != options.requestedModel || c.turnModels[c.currentTurnID] != options.prepared.Model || c.turnReasoningEfforts[c.currentTurnID] != options.reasoningEffort || c.turnReasoningEfforts[c.currentTurnID] != options.prepared.ReasoningEffort || c.turnMaxOutputTokens[c.currentTurnID] != options.maxOutputTokens || c.turnMaxOutputTokens[c.currentTurnID] != options.prepared.MaxOutputTokens {
				c.mu.Unlock()
				return ErrModelPolicyConflict
			}
			c.mu.Unlock()
			return nil
		}
		c.mu.Unlock()
		return ErrTurnInProgress
	}
	if options.contextDigest != "" && (options.prepared == nil || options.requestedModel == "") {
		c.mu.Unlock()
		return ErrContextImportConflict
	}
	if options.contextSummary && (options.prepared == nil || options.requestedModel == "" || options.anonymize || len(options.prepared.Manifest) > 0 || options.contextDigest != "" || options.localDelegation != nil || options.localOperation != nil || options.clientInference != nil || options.source != "" || options.job != nil) {
		c.mu.Unlock()
		return ErrContextImportPolicy
	}
	identityForImport, _ := auth.IdentityFromContext(ctx)
	if err := c.reloadImportedContextLocked(ctx, options.contextDigest, identityForImport.KeyID, options.anonymize,
		(options.prepared != nil && len(options.prepared.Manifest) > 0) || options.localDelegation != nil || options.localOperation != nil || options.clientInference != nil || options.source != "" || options.job != nil); err != nil {
		c.mu.Unlock()
		return err
	}
	if !options.admitted && c.manager.isDraining() {
		c.mu.Unlock()
		return ErrDraining
	}
	if !options.admitted {
		if err := ctx.Err(); err != nil {
			c.mu.Unlock()
			return err
		}
	}
	model := c.model
	exactModel := options.requestedModel != ""
	switch {
	case options.localOperation != nil:
		model = ""
	case isPlanBinding(options.clientInference):
		model = options.clientInference.Model
	case exactModel:
		model = options.requestedModel
	case options.strictModel:
		strictModel, err := c.manager.rt.ValidateStrictOrchestratorModel(ctx, c.projectID, c.workspaceID, c.chatID, "")
		if err != nil {
			c.mu.Unlock()
			return fmt.Errorf("%w: %v", orchestrator.ErrStrictModelUnavailable, err)
		}
		model = strictModel
	case model == "":
		defaultModel, err := c.manager.resolveDefaultRootModel(ctx, c.projectID, c.workspaceID, c.chatID)
		if err != nil {
			c.mu.Unlock()
			return err
		}
		model = defaultModel
	}
	if options.reasoningEffort != "" {
		if !exactModel || options.clientInference != nil || options.localOperation != nil || options.localDelegation != nil {
			c.mu.Unlock()
			return orchestrator.ErrReasoningEffortUnsupported
		}
		if err := c.manager.rt.ValidateRootReasoningEffort(ctx, model, options.reasoningEffort); err != nil {
			c.mu.Unlock()
			return err
		}
	}
	if options.maxOutputTokens != 0 {
		if !exactModel || options.clientInference != nil || options.localOperation != nil || options.localDelegation != nil {
			c.mu.Unlock()
			return orchestrator.ErrMaxOutputTokensUnsupported
		}
		if err := c.manager.rt.ValidateRootMaxOutputTokens(ctx, model, options.maxOutputTokens); err != nil {
			c.mu.Unlock()
			return err
		}
	}
	turnID := options.turnID
	if turnID == "" {
		turnID = orchestrator.NewCompletionID()
	}
	inputID := ""
	if options.prepared != nil {
		turnID = options.prepared.TurnID
		inputID = options.prepared.InputID
	}
	if turnID == "" {
		turnID = orchestrator.NewCompletionID()
	}
	files := []attachments.NativeFile(nil)
	if options.prepared != nil {
		files = attachments.NativeFiles(options.prepared.ProjectID, options.prepared.APIKeyID, c.workspaceID, c.chatID, options.prepared.InputID, options.prepared.Manifest)
	}
	role := options.role
	if role == "" {
		role = "user"
	}
	previousHistory := c.history
	if options.clientOwnedContext {
		resume := options.resumeAfterSeq
		if options.protectedContext != nil && options.protectedContext.SourceSeq > resume {
			resume = options.protectedContext.SourceSeq
		}
		if resume >= MaxProtectedContextSequence-1000000 || c.nextSeq >= MaxProtectedContextSequence-1000000 {
			c.mu.Unlock()
			return ErrProtectedContext
		}

		expected := ""
		if options.protectedContext != nil {
			expected = options.protectedContext.TurnID
		}
		if err := c.manager.cfg.PIIService.CheckContextFreshness(ctx, c.privacyScope(), expected); err != nil {
			c.mu.Unlock()
			return ErrProtectedContext
		}
		if options.protectedContext == nil {
			if c.lastCertifiedTurn != "" {
				c.mu.Unlock()
				return ErrProtectedContext
			}
			previousHistory = nil
		}
	}
	if options.protectedContext != nil {
		if !options.anonymize || options.prepared == nil {
			c.mu.Unlock()
			return ErrProtectedContext
		}
		verified, restored, verifyErr := c.VerifyProtectedContext(ctx, options.protectedContext, options.dictionary)
		if verifyErr != nil {
			c.mu.Unlock()
			return verifyErr
		}
		if c.lastCertifiedTurn != "" && c.lastCertifiedTurn != options.protectedContext.TurnID {
			c.mu.Unlock()
			return ErrProtectedContext
		}
		ctx = verified
		previousHistory = restored
	}
	history := append(cloneMessages(previousHistory), orchestrator.Message{Role: role, Content: message, Attachment: options.prepared != nil && len(options.prepared.Manifest) > 0, Files: files})
	if options.prepared != nil {
		if attachments.HasOCRText(options.prepared.Manifest) && !options.anonymize {
			c.mu.Unlock()
			return ErrProtectedOCRRequiresAnonymize
		}
		if attachments.HasDirectText(options.prepared.Manifest) && !options.anonymize {
			c.mu.Unlock()
			return ErrDirectTextRequiresAnonymize
		}
		if attachments.HasProtectedText(options.prepared.Manifest) && !options.anonymize {
			c.mu.Unlock()
			return ErrProtectedTextRequiresAnonymize
		}
		if !attachments.ManifestModesValid(options.prepared.Manifest) {
			c.mu.Unlock()
			return ErrProtectedOCRInvalid
		}
		if options.anonymize {
			if err := c.validateProtectedAttachmentModes(options.prepared.Manifest); err != nil {
				c.mu.Unlock()
				return err
			}
		}
	}
	if options.anonymize {
		if len(files) > 0 {
			c.mu.Unlock()
			return ErrPrivacyNativeAttachment
		}
		for _, entry := range c.history {
			if len(entry.Files) > 0 {
				c.mu.Unlock()
				return ErrPrivacyNativeAttachment
			}
		}
	}
	strict := false
	for _, entry := range history {
		strict = strict || entry.Attachment || len(entry.Files) > 0
	}
	if isPlanBinding(options.clientInference) && strict {
		c.mu.Unlock()
		return fmt.Errorf("%w: native file attachments are not supported on the plan route", ErrClientInferenceUnavailable)
	}
	identity, ok := auth.IdentityFromContext(ctx)
	if !ok || identity.ProjectID != c.projectID || identity.KeyID == "" {
		c.mu.Unlock()
		return auth.ErrInvalidClaims
	}
	if auth.HasReauthorization(ctx) {
		if err := auth.Reauthorize(ctx); err != nil {
			c.mu.Unlock()
			return err
		}
	}
	if options.prepared != nil {
		if options.prepared.ProjectID != c.projectID || options.prepared.APIKeyID == "" {
			c.mu.Unlock()
			return attachments.ErrAttributionMismatch
		}
		if auth.HasKeyReauthorization(ctx) {
			if err := auth.ReauthorizeKey(ctx, options.prepared.ProjectID, options.prepared.APIKeyID); err != nil {
				c.mu.Unlock()
				return err
			}
		}
		identity.ProjectID = options.prepared.ProjectID
		identity.KeyID = options.prepared.APIKeyID
	}
	if strict && exactModel && !isPlanBinding(options.clientInference) {
		if err := c.manager.rt.ValidateSelectedModelAttachmentContext(ctx, c.projectID, c.workspaceID, c.chatID, model, history); err != nil {
			c.mu.Unlock()
			if errors.Is(err, orchestrator.ErrModelIncompatible) || errors.Is(err, orchestrator.ErrModelCatalogUnavailable) {
				return err
			}
			return fmt.Errorf("%w: %v", ErrAttachmentContext, err)
		}
	}
	if c.manager.cfg.Billing != nil && !isPlanBinding(options.clientInference) && !options.skipBillingAdmission {
		if err := c.manager.cfg.Billing.AdmissionCheck(ctx, c.projectID, identity.KeyID, c.workspaceID, c.chatID); err != nil {
			var denial *billing.DenialError
			if errors.As(err, &denial) {
				c.appendBillingNoticeLocked(denial.Notice)
				c.mu.Unlock()
				return &BillingDenied{Denial: denial}
			}
			c.mu.Unlock()
			return fmt.Errorf("%w: %v", ErrBillingUnavailable, err)
		}
	}
	if strict && !exactModel && !isPlanBinding(options.clientInference) && options.localOperation == nil {
		if err := c.manager.rt.ValidateAttachmentContext(ctx, c.projectID, c.workspaceID, c.chatID, model, history); err != nil {
			c.mu.Unlock()
			return fmt.Errorf("%w: %v", ErrAttachmentContext, err)
		}
	}
	executionCtx, err := executionAuthority(ctx, c.lifecycleCtx, identity)
	if err != nil {
		c.mu.Unlock()
		return err
	}
	snapshot, err := encodeContext(history)
	if err != nil {
		c.mu.Unlock()
		return err
	}
	if options.admission != nil {
		admissionCtx := withDeliveryAdmission(ctx, DeliveryAdmission{ProjectID: c.projectID, ExecutionAPIKeyID: identity.KeyID})
		if err := options.admission(admissionCtx, turnID, DeliveryModeNewTurn, options.initialEvent); err != nil {
			c.mu.Unlock()
			return err
		}
	}
	claim, err := c.manager.rt.AcceptTurn(ctx, orchestrator.CompletionRequest{ProtocolVersion: 3, ProjectID: c.projectID, APIKeyID: identity.KeyID, WorkspaceID: c.workspaceID, ChatID: c.chatID, TeamID: c.teamID, CompletionID: turnID, InputID: inputID, ContextSnapshot: snapshot, Anonymize: options.anonymize, RequestedModel: options.requestedModel, ExactModel: options.requestedModel != "", ReasoningEffort: options.reasoningEffort, MaxOutputTokens: options.maxOutputTokens, ContextDigest: options.contextDigest, ContextSummary: options.contextSummary})
	if err != nil {
		c.mu.Unlock()
		return err
	}
	if claim != nil && claim.Replayed {
		c.mu.Unlock()
		return nil
	}
	if options.anonymize {
		resume := options.resumeAfterSeq
		if options.protectedContext != nil && options.protectedContext.SourceSeq > resume {
			resume = options.protectedContext.SourceSeq
		}
		if resume >= c.nextSeq {
			c.nextSeq = resume + 1
			c.events = nil
		}
	}
	c.turnInProgress = true
	c.terminalDone = false
	c.turnStarted = false
	c.currentTurnID = turnID
	c.currentContextDigest = options.contextDigest
	c.currentContextSummary = options.contextSummary
	if c.knownTurns == nil {
		c.knownTurns = make(map[string]bool)
	}
	c.knownTurns[turnID] = true
	if c.strictTurns == nil {
		c.strictTurns = make(map[string]bool)
	}
	c.strictTurns[turnID] = options.strictModel
	if c.turnModels == nil {
		c.turnModels = make(map[string]string)
	}
	c.turnModels[turnID] = options.requestedModel
	if options.reasoningEffort != "" {
		if c.turnReasoningEfforts == nil {
			c.turnReasoningEfforts = make(map[string]string)
		}
		c.turnReasoningEfforts[turnID] = options.reasoningEffort
	}
	if options.maxOutputTokens != 0 {
		if c.turnMaxOutputTokens == nil {
			c.turnMaxOutputTokens = make(map[string]int)
		}
		c.turnMaxOutputTokens[turnID] = options.maxOutputTokens
	}
	if c.nativeTurns == nil {
		c.nativeTurns = make(map[string]bool)
	}
	c.nativeTurns[turnID] = !options.legacyBackground
	if options.job != nil {
		if c.turnJobs == nil {
			c.turnJobs = make(map[string]*delegatedJob)
		}
		c.turnJobs[turnID] = options.job
		options.job.running = true
		options.job.queued = false
		options.job.turnID = turnID
	}

	displayInput := message
	if options.prepared != nil && !attachments.HasOCRText(options.prepared.Manifest) && options.prepared.Message != "" {
		displayInput = options.prepared.Message
	}
	var manifest []attachments.Manifest
	if options.prepared != nil {
		manifest = cloneManifests(options.prepared.Manifest)
	}
	c.currentTurnAPIKeyID = identity.KeyID
	c.turnHasLiveRelay = hasLiveRelayBinding(options.clientInference)
	c.turnClientInferenceTools = c.turnHasLiveRelay && options.clientInference.IsProductionRelay()
	c.turnLocalDelegation = options.localDelegation != nil
	c.turnLocalOperation = options.localOperation != nil
	c.turnProofBound = false
	c.turnProofHash = [sha256.Size]byte{}
	if options.localDelegation != nil && options.localDelegation.TurnProofBound {
		c.turnProofHash = options.localDelegation.TurnProofHash
		c.turnProofBound = true
	}
	if (options.localOperation != nil || c.turnClientInferenceTools) && options.turnProofBound {
		c.turnProofHash = options.turnProofHash
		c.turnProofBound = true
	}
	if options.clientInference != nil {
		c.turnClientInferenceSource = options.clientInference.Source
	} else {
		c.turnClientInferenceSource = ""
	}
	c.controlActorAPIKeyID = ""
	c.pendingControlActorAPIKeyID = ""
	c.turnSource = options.source
	c.turnStart = time.Now()
	turnInstanceID := orchestrator.NewInstanceID()
	c.broker = clienttools.NewForegroundBroker(c.signer, c.chatID, turnID)
	c.lastActivity = time.Now()
	turnCtx, turnCancel := context.WithCancel(executionCtx)
	c.turnCtx = turnCtx
	c.turnCancel = turnCancel
	var stopConnectionWatch func() bool
	if options.connectionCtx != nil {
		stopConnectionWatch = context.AfterFunc(options.connectionCtx, turnCancel)
	}
	c.turnDone = make(chan struct{})
	c.deliveryInbox = orchestrator.NewDeliveryInbox(orchestrator.DefaultDeliveryInboxCapacity)
	c.turnDeliveryMessages = nil
	c.runtimeContextSynced = false
	c.pendingDeliveryEvents = nil
	if options.initialEvent != nil && !isReservedDeliveryEvent(options.initialEvent.Type) {
		c.pendingDeliveryEvents = append(c.pendingDeliveryEvents, normalizeDeliveryEvent(*options.initialEvent, turnID))
	}
	var snap contextSnapshot
	if options.anonymize {
		c.turnInput = ""
		c.privacyEnabled = true
		c.privacyTurn = nil
		c.privacyDelta = map[string]string{}
		c.privacyRevision = 0
		c.privacyInitialDeltaEmitted = false
		c.privacyAnonymizationStartedEmitted = false
		c.privacyAnonymizationOutcome = ""
		c.privacyAnonymizationOutcomeCaptured = false
		c.privacyAnonymizationFinishedEmitted = false
	} else {
		c.turnInput = displayInput
		c.history = history
		c.privacyEnabled = false
		c.privacyTurn = nil
		c.privacyDelta = nil
		c.privacyRevision = 0
		c.privacyInitialDeltaEmitted = false
		c.privacyAnonymizationStartedEmitted = false
		c.privacyAnonymizationOutcome = ""
		c.privacyAnonymizationOutcomeCaptured = false
		c.privacyAnonymizationFinishedEmitted = false
		snap = c.snapshotContextLocked()
	}
	req := orchestrator.CompletionRequest{
		ProtocolVersion:   3,
		PrepareTerminal:   c.prepareTerminal,
		Claim:             claim,
		ProjectID:         c.projectID,
		APIKeyID:          identity.KeyID,
		WorkspaceID:       c.workspaceID,
		ChatID:            c.chatID,
		TeamID:            c.teamID,
		TurnSource:        options.source,
		CompletionID:      turnID,
		InstanceID:        turnInstanceID,
		RequestedModel:    model,
		ReasoningEffort:   options.reasoningEffort,
		ContextDigest:     options.contextDigest,
		ContextSummary:    options.contextSummary,
		ToolPIIFields:     orchestrator.ToolPIIFieldsFromContext(ctx),
		ClientTurnContext: orchestrator.ClientTurnContextFromContext(ctx),
		MaxOutputTokens:   options.maxOutputTokens,
		ExactModel:        exactModel,
		StrictModel:       options.strictModel,
		Filesystem:        c.fs,
		Messages:          cloneMessages(c.history),
		HistoryAppend: func(messages []orchestrator.Message) {
			c.appendRuntimeHistory(turnID, messages)
		},
		PromptTokensHint: c.lastTurnPromptTokens,
		HintHistoryLen:   c.lastTurnHistoryLen,
		ClientTools:      c.broker,
		DeliveryInbox:    c.deliveryInbox,
		InputID:          inputID,
		ClientInference:  options.clientInference,
		LocalOperation:   options.localOperation,
		LocalDelegation:  options.localDelegation,
		Anonymize:        options.anonymize,
		ContextChanged: func(messages []orchestrator.Message) {
			c.syncRuntimeContext(turnID, messages)
		},
	}
	if !options.legacyBackground {
		req.DetachedTasks = &orchestrator.DetachedHooks{Start: c.startDetached}
	}
	if options.prepared != nil {
		req.DisplayInput = displayInput
		req.Attachments = manifest
	}
	if options.anonymize {
		req.Messages = nil
		req.DisplayInput = ""
		req.Attachments = nil
		req.PrepareTurn = func(prepCtx context.Context, prepReq *orchestrator.CompletionRequest) error {
			if options.protectedContext != nil {
				verified, _, verifyErr := c.VerifyProtectedContext(prepCtx, options.protectedContext, options.dictionary)
				if verifyErr != nil {
					return verifyErr
				}
				prepCtx = verified
			}
			if !c.preparePrivacyTurn(prepCtx, prepReq, history, displayInput, manifest, options.dictionary, identity, claim, strict, exactModel, model, options.providerDelivery) {
				return pii.ErrClaim
			}
			return nil
		}
	}
	c.mu.Unlock()
	if !options.anonymize {
		c.persistContext(snap)
	}

	go func() {
		var finalText string
		var historyFinalText string
		var terminalType string
		sink := orchestrator.EventSinkFunc(func(_ context.Context, e orchestrator.Event) error {
			var appendErr error
			switch e.Type {
			case orchestrator.EventTurnCompleted:
				terminalType = e.Type
				c.appendTerminalTurn(e, historyFinalText, true, turnID)
			case orchestrator.EventTurnCancelled, orchestrator.EventTurnFailed:
				terminalType = e.Type
				c.appendTerminalEvent(e, turnID)
			case orchestrator.EventAgentContextCompacted:
				protected, err := c.protectPrivacyEvent(e, turnID)
				if err != nil {
					return err
				}
				e = protected
				c.applyCompacted(e, turnID)
			default:
				protected, err := c.protectPrivacyEvent(e, turnID)
				if err != nil {
					return err
				}
				e = protected
				if e.Type == orchestrator.EventAgentTextDone && e.Agent != nil && e.Agent.InstanceID == turnInstanceID {
					if text, _ := e.Payload["text"].(string); text != "" {
						historyFinalText = text
						if options.anonymize {
							c.mu.Lock()
							privacyTurn := c.privacyTurn
							c.mu.Unlock()
							if privacyTurn == nil {
								return pii.ErrClaim
							}
							// Runtime provider events are already validated, and other
							// event paths have passed through protectPrivacyEvent above.
							// Do not analyze response text again for persisted history.
							if err := orchestrator.ValidateProviderText(privacyTurn, text); err != nil {
								return err
							}
						}
					}
				}
				appendErr = c.appendEventForTurn(e, turnID)
			}
			if e.Type == orchestrator.EventAgentTextDone && e.Agent != nil && e.Agent.InstanceID == turnInstanceID {
				if text, _ := e.Payload["text"].(string); text != "" {
					finalText = text
				}
			}
			return appendErr
		})
		_, _ = c.manager.rt.ExecuteTurn(turnCtx, req, sink)

		if c.manager.rt.HasJournal() {
			if recovered := c.recoverTerminal(req, historyFinalText); recovered != "" {
				terminalType = recovered
			}
		} else {
			c.closeTurnWithoutRuntimeTerminal(turnID, "internal_error", "turn ended without a terminal event")
		}
		turnCancel()
		if stopConnectionWatch != nil {
			stopConnectionWatch()
		}
		if options.finish != nil {
			options.finish(turnID, finalText, terminalType)
		}
		c.scheduleDeliveries()
	}()

	return nil
}

func (c *Chat) appendRuntimeHistory(turnID string, messages []orchestrator.Message) {
	c.mu.Lock()
	if c.invalidated || turnID != c.currentTurnID || !c.turnInProgress || c.terminalDone {
		c.mu.Unlock()
		return
	}
	c.history = append(c.history, cloneMessages(messages)...)
	snapshot := c.snapshotContextLocked()
	c.mu.Unlock()
	c.persistContext(snapshot)
}

func (c *Chat) appendTerminalTurn(e orchestrator.Event, historyText string, completed bool, turnID string) {
	c.mu.Lock()
	if c.invalidated || !c.terminalForLocked(e, turnID) {
		c.mu.Unlock()
		return
	}
	c.ensureTurnStartedLocked(turnID)
	c.terminalDone = true
	if completed && historyText != "" {
		c.history = append(c.history, orchestrator.Message{Role: "assistant", Content: historyText})
		if c.privacyEnabled {
			orchestrator.MarkProtectedHistory(c.history[len(c.history)-1:])
		}
	}
	if completed && e.Type == orchestrator.EventTurnCompleted && !c.persistProtectedTerminalLocked(turnID) {
		c.mu.Unlock()
		return
	}
	c.accumulateLocked(e)
	wireEvent := cloneEvent(e)
	c.addPrivacyTerminalLocked(&wireEvent)
	c.appendEventLocked(wireEvent, turnID)
	c.endTurnLocked()
	broker := c.resetBrokerLocked()
	c.lastActivity = time.Now()
	// The completed turn's prompt tokens seed the compaction estimate of the
	// next turn (approximation: the turn's aggregated prompt tokens).
	if usage, ok := e.Payload["usage"].(map[string]any); ok {
		c.lastTurnPromptTokens = usageInt(usage, "input_tokens")
		c.lastTurnHistoryLen = len(c.history)
	}
	// The terminal commit grew the history: persist the conversation
	// context best-effort.
	snap := c.snapshotContextLocked()
	c.mu.Unlock()
	cancelBroker(broker)
	c.persistContext(snap)
}

// appendTerminalEvent buffers a terminal event without committing history:
// used for turn.cancelled, turn.failed and the shutdown interruption event.
func (c *Chat) appendTerminalEvent(e orchestrator.Event, turnID string) {
	c.mu.Lock()
	if c.invalidated || !c.terminalForLocked(e, turnID) {
		c.mu.Unlock()
		return
	}
	c.ensureTurnStartedLocked(turnID)
	c.terminalDone = true
	c.accumulateLocked(e)
	wireEvent := cloneEvent(e)
	c.addPrivacyTerminalLocked(&wireEvent)
	c.appendEventLocked(wireEvent, turnID)
	c.endTurnLocked()
	broker := c.resetBrokerLocked()
	c.lastActivity = time.Now()
	c.mu.Unlock()
	cancelBroker(broker)
}

func (c *Chat) ensureTurnStartedLocked(turnID string) {
	if !c.turnStarted {
		payload := map[string]any{
			"turn_id": turnID,
			"input":   c.turnInput,
		}
		if c.turnSource != "" {
			payload["source"] = c.turnSource
		}
		c.appendEventLocked(orchestrator.NewEvent(orchestrator.EventTurnStarted, nil, payload), turnID)
	}
	c.appendInitialPrivacyDeltaLocked(turnID)
	c.appendAnonymizationFinishedLocked(turnID)
	c.flushPendingDeliveryEventsLocked(turnID)
}

func (c *Chat) appendAnonymizationFinishedLocked(turnID string) {
	if !c.privacyEnabled || !c.privacyAnonymizationOutcomeCaptured || c.privacyAnonymizationFinishedEmitted {
		return
	}
	if c.invalidated || c.currentTurnID != turnID || !c.turnInProgress || c.terminalDone {
		return
	}
	if !c.privacyInitialDeltaEmitted {
		return
	}
	status := c.privacyAnonymizationOutcome
	if status != "succeeded" && status != "failed" && status != "cancelled" {
		return
	}
	c.privacyAnonymizationFinishedEmitted = true
	c.appendEventLocked(orchestrator.NewEvent(orchestrator.EventTurnAnonymizationFinished, nil, map[string]any{
		"turn_id": turnID,
		"status":  status,
	}), turnID)
}

func (c *Chat) appendInitialPrivacyDeltaLocked(turnID string) {
	if !c.privacyEnabled || c.privacyInitialDeltaEmitted {
		return
	}
	delta := cloneStringMap(c.privacyDelta)
	revision := c.privacyRevision
	if c.privacyTurn != nil {
		snapshot := c.privacyTurn.Snapshot()
		delta = snapshot.Delta
		revision = snapshot.Revision
	}
	c.appendEventLocked(orchestrator.NewEvent(orchestrator.EventTurnDictionaryDelta, nil, map[string]any{
		"turn_id":             turnID,
		"dictionary_delta":    delta,
		"dictionary_revision": revision,
	}), turnID)
	c.privacyInitialDeltaEmitted = true
}

func (c *Chat) endTurnLocked() {
	c.turnInProgress = false
	c.turnCancel = nil
	c.turnCtx = nil
	c.turnStart = time.Time{}
	c.turnInput = ""
	c.turnSource = ""
	c.currentTurnAPIKeyID = ""
	c.turnHasLiveRelay = false
	c.turnClientInferenceTools = false
	c.turnLocalDelegation = false
	c.turnLocalOperation = false
	c.clearTaskProofsLocked(c.currentTurnID)
	c.turnProofHash = [sha256.Size]byte{}
	c.turnProofBound = false
	c.turnClientInferenceSource = ""
	c.controlActorAPIKeyID = ""
	c.pendingControlActorAPIKeyID = ""
	c.turnDeliveryMessages = nil
	c.runtimeContextSynced = false
	c.deliveryInbox = nil
	c.pendingDeliveryEvents = nil
	c.resetPrivacyLocked()
	if c.turnDone != nil {
		close(c.turnDone)
		c.turnDone = nil
	}
}

func (c *Chat) terminalForLocked(e orchestrator.Event, turnID string) bool {
	if turnID != c.currentTurnID || !c.turnInProgress || c.terminalDone {
		return false
	}
	payloadTurnID, _ := e.Payload["turn_id"].(string)
	return payloadTurnID == "" || payloadTurnID == c.currentTurnID
}

func (c *Chat) closeTurnWithoutRuntimeTerminal(turnID, code, message string) {
	if c.manager.rt != nil && c.manager.rt.HasJournal() {
		return
	}
	c.mu.Lock()
	if turnID != c.currentTurnID || !c.turnInProgress || c.terminalDone {
		c.mu.Unlock()
		return
	}
	inbox := c.deliveryInbox
	c.mu.Unlock()
	inbox.Close()

	c.mu.Lock()
	if turnID != c.currentTurnID || !c.turnInProgress || c.terminalDone {
		c.mu.Unlock()
		return
	}
	if c.privacyEnabled && !c.privacyAnonymizationOutcomeCaptured && !c.privacyAnonymizationFinishedEmitted {
		outcome := "failed"
		if c.turnCtx != nil && errors.Is(c.turnCtx.Err(), context.Canceled) {
			outcome = "cancelled"
		}
		c.privacyAnonymizationOutcome = outcome
		c.privacyAnonymizationOutcomeCaptured = true
	}
	c.ensureTurnStartedLocked(turnID)
	c.terminalDone = true
	e := orchestrator.NewEvent(orchestrator.EventTurnFailed, nil, map[string]any{
		"turn_id": turnID,
		"code":    code,
		"message": message,
		"usage":   c.fallbackUsageLocked(),
		"cost":    nil,
	})
	c.accumulateLocked(e)
	wireEvent := cloneEvent(e)
	c.addPrivacyTerminalLocked(&wireEvent)
	c.appendEventLocked(wireEvent, turnID)
	c.endTurnLocked()
	broker := c.resetBrokerLocked()
	c.lastActivity = time.Now()
	c.mu.Unlock()
	cancelBroker(broker)
}

func (c *Chat) fallbackUsageLocked() map[string]any {
	var elapsed int64
	if !c.turnStart.IsZero() {
		if d := time.Since(c.turnStart).Milliseconds(); d > 0 {
			elapsed = d
		}
	}
	result := orchestrator.UsageObject(orchestrator.Usage{}, 0, elapsed)
	result["cost_usd"] = nil
	result["billing"] = map[string]string{"status": "inactive"}
	result["usage_cost"] = usage.Summary{Status: "pending", Basis: "none", ScopeStatus: "open", AsOf: time.Now().UTC(), PricedSubtotals: []usage.Money{}}
	return result
}

func (c *Chat) interruptActiveTurn() {
	c.mu.Lock()
	if !c.turnInProgress || c.terminalDone {
		c.mu.Unlock()
		return
	}
	turnID := c.currentTurnID
	cancel := c.turnCancel
	c.mu.Unlock()

	if c.manager.rt != nil && c.manager.rt.InterruptTurn(c.chatID, turnID) {
		if cancel != nil {
			cancel()
		}
		return
	}

	c.closeTurnWithoutRuntimeTerminal(turnID, "interrupted", "turn interrupted by gateway shutdown")
	if cancel != nil {
		cancel()
	}
}

// accumulateLocked adds the turn usage/cost carried by a terminal event to
// the chat totals and injects chat_usage/chat_cost into the event payload.
func (c *Chat) accumulateLocked(e orchestrator.Event) {
	usage, _ := e.Payload["usage"].(map[string]any)
	c.chatInputTokens += usageInt(usage, "input_tokens")
	c.chatOutputTokens += usageInt(usage, "output_tokens")
	c.chatToolCalls += usageInt(usage, "tool_calls")
	c.chatSpriteMS += usageInt64(usage, "sprite_ms")
	c.chatSpriteRAMGBMs += usageInt64(usage, "sprite_ram_gb_ms")
	c.chatDurationMS += usageInt64(usage, "duration_ms")
	if cost, ok := e.Payload["cost"].(float64); ok {
		c.chatCostUSD += cost
	} else {
		c.chatCostUnknown = true
	}
	c.injectChatTotalsLocked(e)
}

// injectChatTotalsLocked writes the cumulative chat usage/cost into the
// terminal event payload. Callers hold c.mu.
func (c *Chat) injectChatTotalsLocked(e orchestrator.Event) {
	e.Payload["chat_usage"] = orchestrator.UsageObject(orchestrator.Usage{
		PromptTokens:     c.chatInputTokens,
		CompletionTokens: c.chatOutputTokens,
		ToolCalls:        c.chatToolCalls,
		SpriteCPUMs:      c.chatSpriteMS,
		SpriteRAMGBMs:    c.chatSpriteRAMGBMs,
	}, c.chatCostUSD, c.chatDurationMS)
	e.Payload["chat_cost"] = c.chatCostUSD
	if c.chatCostUnknown {
		e.Payload["chat_cost"] = nil
		e.Payload["chat_usage"].(map[string]any)["cost_usd"] = nil
	}
}

// usageInt reads an int-valued usage field tolerating int, int64 and float64
// representations (in-process and JSON-round-tripped payloads).
func usageInt(usage map[string]any, key string) int {
	switch v := usage[key].(type) {
	case int:
		return v
	case int64:
		return int(v)
	case float64:
		return int(v)
	}
	return 0
}

// usageInt64 reads an int64-valued usage field tolerating int, int64 and
// float64 representations.
func usageInt64(usage map[string]any, key string) int64 {
	switch v := usage[key].(type) {
	case int64:
		return v
	case int:
		return int64(v)
	case float64:
		return int64(v)
	}
	return 0
}

// CancelTurn cancels the in-flight turn: the orchestrator context is
// cancelled and the runtime emits turn.cancelled as its terminal event (see
// internal/orchestrator/runtime.go finish). Without an active turn it
// answers ErrNoTurnInProgress.
func (c *Chat) CancelTurn(actorAPIKeyID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.turnInProgress {
		return ErrNoTurnInProgress
	}
	if actorAPIKeyID != c.currentTurnAPIKeyID {
		c.controlActorAPIKeyID = actorAPIKeyID
	}
	if c.turnCancel != nil {
		c.turnCancel()
	}
	return nil
}

// ResolveClientTool resolves a pending client tool call of the active turn
// with the client output (POST /api/v1/chats/{chat_id}/tool-output). It is
// thread-safe and delegates to the per-turn broker, mapping its idempotency
// sentinels to the gateway-facing errors: unknown call_id (or no active
// turn) -> ErrClientToolNotFound (404), duplicate ->
// ErrClientToolAlreadyResolved (409 tool_already_resolved), after the
// deadline -> ErrClientToolTimedOut (409 tool_timed_out). The chat lock is
// released before the broker is called because the broker emits the
// agent.tool.result event into the chat buffer: holding c.mu across the
// broker call would deadlock with that emission.
func (c *Chat) ResolveClientTool(callID, output string, isError bool, actorAPIKeyID string) error {
	return c.resolveClientTool(callID, output, isError, actorAPIKeyID, "", nil)
}

func (c *Chat) ResolveClientToolWithTurnProof(callID, output string, isError bool, actorAPIKeyID, turnProof string) error {
	return c.resolveClientTool(callID, output, isError, actorAPIKeyID, turnProof, nil)
}

func (c *Chat) ResolveClientToolWithPII(callID, output string, isError bool, actorAPIKeyID, turnProof string, fields []string) error {
	return c.resolveClientTool(callID, output, isError, actorAPIKeyID, turnProof, fields)
}

func turnProofAuthorized(required, bound bool, storedHash [sha256.Size]byte, candidate string) bool {
	if !required {
		return true
	}
	if candidate == "" || !bound {
		return false
	}
	candidateHash := sha256.Sum256([]byte(candidate))
	return subtle.ConstantTimeCompare(candidateHash[:], storedHash[:]) == 1
}

func (c *Chat) resolveClientTool(callID, output string, isError bool, actorAPIKeyID, turnProof string, fields []string) error {
	c.controlMu.Lock()
	defer c.controlMu.Unlock()
	c.mu.Lock()
	type candidate struct {
		broker *clienttools.Broker
		task   *taskRecord
	}
	candidates := []candidate{{broker: c.broker}}
	for _, task := range c.tasks {
		if task.broker != nil {
			candidates = append(candidates, candidate{broker: task.broker, task: task})
		}
	}
	relayActive := c.turnHasLiveRelay && !c.turnClientInferenceTools && c.turnInProgress && !c.terminalDone
	turn := c.privacyTurn
	privacyEnabled := c.privacyEnabled
	c.mu.Unlock()
	if relayActive {
		return fmt.Errorf("%w: %w: call_id %s", ErrClientInferenceUnavailable, ErrClientToolNotFound, callID)
	}
	var protect func(context.Context, string) (string, error)
	var validate func(string) error
	if privacyEnabled {
		if turn == nil {
			return pii.ErrClaim
		}
		protect = func(ctx context.Context, value string) (string, error) { return protectText(ctx, turn, value) }
		validate = func(value string) error { return pii.ValidatePlaceholderReferences(value, turn.Dictionary()) }
	}

	err := error(clienttools.ErrNotFound)
	proofDenied := false
	for _, candidate := range candidates {
		if candidate.broker == nil {
			continue
		}
		c.mu.Lock()
		if candidate.task == nil && c.turnClientInferenceTools && c.currentTurnAPIKeyID != actorAPIKeyID {
			proofDenied = true
			c.mu.Unlock()
			continue
		}
		authorized, ownerGone := c.clientToolCallAuthorizedLocked(candidate.task, candidate.broker, turnProof)
		if ownerGone {
			c.mu.Unlock()
			continue
		}
		if !authorized {
			proofDenied = true
			c.mu.Unlock()
			continue
		}
		if candidate.task == nil {
			c.pendingControlActorAPIKeyID = actorAPIKeyID
		} else {
			candidate.task.pendingActorAPIKeyID = actorAPIKeyID
		}
		c.mu.Unlock()
		err = candidate.broker.ResolveWithPII(callID, output, isError, fields, protect, validate)
		c.mu.Lock()
		if candidate.task == nil {
			c.pendingControlActorAPIKeyID = ""
		} else {
			candidate.task.pendingActorAPIKeyID = ""
		}
		c.mu.Unlock()
		if !errors.Is(err, clienttools.ErrNotFound) {
			break
		}
	}
	if proofDenied && errors.Is(err, clienttools.ErrNotFound) {
		return fmt.Errorf("%w: client tool output requires the initiating client's turn proof", ErrLocalDelegationUnavailable)
	}

	switch {
	case errors.Is(err, clienttools.ErrNotFound):
		return fmt.Errorf("%w: call_id %s", ErrClientToolNotFound, callID)
	case errors.Is(err, clienttools.ErrAlreadyResolved):
		return fmt.Errorf("%w: call_id %s", ErrClientToolAlreadyResolved, callID)
	case errors.Is(err, clienttools.ErrTimedOut):
		return fmt.Errorf("%w: call_id %s", ErrClientToolTimedOut, callID)
	default:
		return err
	}
}

func (c *Chat) clientToolCallAuthorizedLocked(task *taskRecord, broker *clienttools.Broker, turnProof string) (bool, bool) {
	if task == nil {
		if broker != c.broker || !c.turnInProgress || c.terminalDone {
			return false, true
		}
		required := c.turnLocalDelegation || c.turnLocalOperation || c.turnClientInferenceTools
		return turnProofAuthorized(required, c.turnProofBound, c.turnProofHash, turnProof), false
	}
	if task.settled || task.Status != "running" {
		return false, true
	}
	return turnProofAuthorized(task.turnProofRequired, task.turnProofBound, task.turnProofHash, turnProof), false
}

func (c *Chat) resetBrokerLocked() *clienttools.Broker {
	b := c.broker
	c.broker = nil
	if b != nil {
		b.CancelTurn()
	}
	return b
}

// cancelBroker drops the pending calls of an ended turn without emitting
// anything; blocked waiters exit via their cancelled turn context.
func cancelBroker(b *clienttools.Broker) {
	if b != nil {
		b.CancelTurn()
	}
}

// SteerTurn emits turn.steered with the steer text for the active turn;
// target_agent_id is included only when non-empty. Steering applies to the
// active turn only and never mutates the chat history; without an active
// turn it answers ErrNoTurnInProgress. Actual mid-turn delivery to the LLM
// is out of scope for this slice: the event is echoed so clients can trace
// steering.
func (c *Chat) SteerTurn(text, targetAgentID, actorAPIKeyID string) error {
	c.mu.Lock()
	if !c.turnInProgress || c.terminalDone {
		c.mu.Unlock()
		return ErrNoTurnInProgress
	}
	if c.currentContextSummary {
		c.mu.Unlock()
		return ErrContextImportConflict
	}
	if c.turnHasLiveRelay {
		c.mu.Unlock()
		return fmt.Errorf("%w: steering is not allowed on a bound client inference turn", ErrClientInferenceUnavailable)
	}
	if c.turnLocalDelegation {
		c.mu.Unlock()
		return fmt.Errorf("%w: steering is not allowed on a local delegation turn", ErrLocalDelegationUnavailable)
	}
	payload := map[string]any{
		"turn_id": c.currentTurnID,
		"text":    text,
	}
	if targetAgentID != "" {
		payload["target_agent_id"] = targetAgentID
	}
	e := orchestrator.NewEvent(orchestrator.EventTurnSteered, nil, payload)
	if actorAPIKeyID != c.currentTurnAPIKeyID {
		e.ActorAPIKeyID = actorAPIKeyID
	}
	c.appendEventLocked(e, c.currentTurnID)
	c.lastActivity = time.Now()
	c.mu.Unlock()
	return nil
}

// Replay returns deep copies of the buffered events with Seq greater than
// after, in emission order.
func (c *Chat) Replay(after int64) []orchestrator.Event {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]orchestrator.Event, 0, len(c.events))
	for _, e := range c.events {
		if e.Seq > after {
			out = append(out, cloneEvent(e))
		}
	}
	return out
}

// Subscribe registers a buffered subscriber channel for live events and
// returns it with a cancel func that deregisters and closes the channel.
func (c *Chat) Subscribe() (<-chan orchestrator.Event, func()) {
	ch := make(chan orchestrator.Event, subscriberBuffer)
	c.mu.Lock()
	if c.invalidated {
		close(ch)
		c.mu.Unlock()
		return ch, func() {}
	}
	c.subscribers[ch] = struct{}{}
	c.mu.Unlock()

	var once sync.Once
	cancel := func() {
		once.Do(func() {
			c.mu.Lock()
			if _, ok := c.subscribers[ch]; ok {
				delete(c.subscribers, ch)
				close(ch)
			}
			c.mu.Unlock()
		})
	}
	return ch, cancel
}

func (c *Chat) closeSubscribers() {
	c.mu.Lock()
	subs := c.subscribers
	c.subscribers = make(map[chan orchestrator.Event]struct{})
	c.mu.Unlock()
	for ch := range subs {
		close(ch)
	}
}

func (c *Chat) appendEventForTurn(e orchestrator.Event, turnID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if turnID != c.currentTurnID || !c.turnInProgress || c.terminalDone {
		return nil
	}
	if (e.Type == orchestrator.EventTurnDictionaryDelta || e.Type == orchestrator.EventTurnAnonymizationFinished || e.Type == orchestrator.EventTurnAnonymizationStarted) && c.privacyEnabled {
		return nil
	}
	c.appendEventLocked(e, turnID)
	if e.Type == orchestrator.EventTurnStarted {
		c.appendInitialPrivacyDeltaLocked(turnID)
		c.appendAnonymizationFinishedLocked(turnID)
		c.flushPendingDeliveryEventsLocked(turnID)
	}
	return nil
}

func (c *Chat) flushPendingDeliveryEventsLocked(turnID string) {
	pending := c.pendingDeliveryEvents
	c.pendingDeliveryEvents = nil
	for _, e := range pending {
		if e.Type != orchestrator.EventTurnStarted {
			c.appendEventLocked(e, turnID)
		}
	}
}

func (c *Chat) appendEventLocked(e orchestrator.Event, turnID string) int64 {
	if c.invalidated {
		return 0
	}
	e.Seq = c.nextSeq
	c.nextSeq++
	e.ChatID = c.chatID
	e.ProjectID = c.projectID
	if strings.HasPrefix(e.Type, "task.") {
		taskID, _ := e.Payload["task_id"].(string)
		if task := c.tasks[taskID]; task != nil && task.executionCtx != nil {
			identity, _ := auth.IdentityFromContext(task.executionCtx)
			e.APIKeyID = identity.KeyID
			if e.Type == "task.event" && e.Payload["event_type"] == orchestrator.EventAgentToolResult {
				e.ActorAPIKeyID = task.pendingActorAPIKeyID
				task.pendingActorAPIKeyID = ""
			} else if e.Type != "task.started" && e.Type != "task.event" {
				e.ActorAPIKeyID = task.actorAPIKeyID
			}
		}
	}
	if e.APIKeyID == "" {
		e.APIKeyID = c.currentTurnAPIKeyID
	}
	if e.ActorAPIKeyID == "" {
		switch {
		case e.Type == orchestrator.EventAgentToolResult && c.pendingControlActorAPIKeyID != "":
			e.ActorAPIKeyID = c.pendingControlActorAPIKeyID
			c.pendingControlActorAPIKeyID = ""
		case e.Type == orchestrator.EventTurnCompleted || e.Type == orchestrator.EventTurnCancelled || e.Type == orchestrator.EventTurnFailed:
			e.ActorAPIKeyID = c.controlActorAPIKeyID
		}
	}
	if e.ActorAPIKeyID == e.APIKeyID {
		e.ActorAPIKeyID = ""
	}
	if turnID != "" {
		id := turnID
		e.TurnID = &id
	}
	if e.Type == orchestrator.EventTurnStarted && turnID == c.currentTurnID {
		c.turnStarted = true
	}
	if len(c.events) >= c.cfg.MaxBufferedEvents {
		// Drop the oldest event, in place, keeping the buffer bounded.
		c.events = append(c.events[:0], c.events[1:]...)
	}
	c.events = append(c.events, e)
	for ch := range c.subscribers {
		select {
		case ch <- cloneEvent(e):
		default:
		}
	}
	// Every buffered event is activity: reset the idle eviction window. The
	// wire-only ping never reaches this path, so heartbeats never postpone
	// eviction.
	c.lastActivity = time.Now()
	// Trace every buffered event, metadata only, best-effort: the async
	// writer drops and counts on overflow or failure, never blocking the
	// stream.
	if tr := c.manager.trace; tr != nil {
		tr.Trace(c.traceRecord(e))
	}
	return e.Seq
}

func (c *Chat) applyCompacted(e orchestrator.Event, turnID string) {
	compact, _ := e.Payload["new_context"].(string)
	c.mu.Lock()
	if c.invalidated || turnID != c.currentTurnID || !c.turnInProgress || c.terminalDone {
		c.mu.Unlock()
		return
	}
	seq := c.appendEventLocked(e, turnID)
	if strings.TrimSpace(compact) == "" {
		c.mu.Unlock()
		return
	}
	if !c.runtimeContextSynced {
		idx := lastUserMessageIndexLocked(c.history)
		newHistory := []orchestrator.Message{{Role: "system", Content: compact, Compact: true}}
		if c.privacyEnabled {
			orchestrator.MarkProtectedHistory(newHistory)
		}
		if idx > 0 && idx < len(c.history) {
			newHistory = append(newHistory, cloneMessages(c.history[idx:])...)
		}
		if idx > 0 {
			c.history = newHistory
		}
	}
	c.compactAtSeq = seq
	c.lastActivity = time.Now()
	snap := c.snapshotContextLocked()
	c.mu.Unlock()
	c.persistContext(snap)
}

func (c *Chat) syncRuntimeContext(turnID string, messages []orchestrator.Message) {
	c.mu.Lock()
	if turnID != c.currentTurnID || !c.turnInProgress || c.terminalDone {
		c.mu.Unlock()
		return
	}
	history := cloneMessages(messages)
	if c.deliveryInbox != nil {
		drained := c.deliveryInbox.DrainedInputCount()
		if drained > uint64(len(c.turnDeliveryMessages)) {
			drained = uint64(len(c.turnDeliveryMessages))
		}
		history = append(history, cloneMessages(c.turnDeliveryMessages[int(drained):])...)
	}
	c.history = history
	c.runtimeContextSynced = true
	c.lastActivity = time.Now()
	snap := c.snapshotContextLocked()
	c.mu.Unlock()
	c.persistContext(snap)
}

// lastUserMessageIndexLocked returns the index of the last role=user message
// of the history, or -1. Callers hold c.mu.
func lastUserMessageIndexLocked(h []orchestrator.Message) int {
	for i := len(h) - 1; i >= 0; i-- {
		if h[i].Role == "user" {
			return i
		}
	}
	return -1
}

// heartbeatPing returns a wire-only ping envelope with the chat id filled and
// a null turn_id, without assigning a seq, buffering the event or fanning it
// out to subscribers. Chat.Stream writes the returned event directly to the
// requesting connection so pings never enter the replay buffer nor evict
// buffered events.
func (c *Chat) heartbeatPing() orchestrator.Event {
	e := orchestrator.NewEvent(orchestrator.EventPing, nil, map[string]any{})
	e.ChatID = c.chatID
	return e
}

func clonePrepared(input attachments.Prepared) attachments.Prepared {
	input.Manifest = cloneManifests(input.Manifest)
	return input
}

func cloneManifests(manifests []attachments.Manifest) []attachments.Manifest {
	cloned := append([]attachments.Manifest(nil), manifests...)
	for i := range cloned {
		cloned[i].Conversion = clonePayload(manifests[i].Conversion)
	}
	return cloned
}

// cloneEvent deep-copies an event so replay and fan-out consumers never
// mutate the shared buffer entries.
func cloneEvent(e orchestrator.Event) orchestrator.Event {
	if e.Agent != nil {
		a := *e.Agent
		e.Agent = &a
	}
	if e.TurnID != nil {
		v := *e.TurnID
		e.TurnID = &v
	}
	e.Payload = clonePayload(e.Payload)
	return e
}

func clonePayload(p map[string]any) map[string]any {
	if p == nil {
		return nil
	}
	out := make(map[string]any, len(p))
	for k, v := range p {
		out[k] = cloneValue(v)
	}
	return out
}

func cloneValue(v any) any {
	switch t := v.(type) {
	case map[string]any:
		return clonePayload(t)
	case map[string]string:
		return maps.Clone(t)
	case []any:
		out := make([]any, len(t))
		for i, e := range t {
			out[i] = cloneValue(e)
		}
		return out
	default:
		return v
	}
}

func (c *Chat) ValidateToolPIIFields(ctx context.Context, fields map[string]clienttools.PIISelection) error {
	return c.manager.rt.ValidateToolPIIFields(ctx, c.projectID, c.workspaceID, c.chatID, fields)
}
