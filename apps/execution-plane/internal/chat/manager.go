// Package chat implements the chat-scoped execution manager of the execution
// plane: one Chat per chat_id with a replayable event buffer, subscriber
// fan-out, SSE streaming and the turn lifecycle. The chat is the only
// execution entity: it owns the conversation history and hosts many turns;
// there is no separate run or session lifecycle. It imports orchestrator,
// fakesystem and trace.
package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/fakesystem"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/vfsguard"
)

// Sentinel errors returned by the chat package. The gateway maps them to
// HTTP status codes; wrap them with %w for context.
var (
	// ErrChatNotFound reports a chat_id with no resolvable chat (missing or
	// foreign to the caller).
	ErrChatNotFound = errors.New("chat: not found")
	// ErrTurnInProgress reports a message while a turn is still running.
	ErrTurnInProgress = errors.New("chat: turn already in progress")
	// ErrNoTurnInProgress reports a Cancel or Steer with no turn running.
	ErrNoTurnInProgress = errors.New("chat: no turn in progress")
	// ErrInvalidMessage reports an empty or blank user message.
	ErrInvalidMessage = errors.New("chat: invalid message")
	// ErrInvalidForkDestination reports a fork whose destination chat is
	// missing, already carries history, is already fork-initialized or holds
	// an active turn.
	ErrInvalidForkDestination = errors.New("chat: invalid fork destination")
	// ErrWorkspaceMismatch reports a fork whose destination chat belongs to a
	// different workspace than the source chat.
	ErrWorkspaceMismatch = errors.New("chat: workspace mismatch")
	// ErrClientToolNotFound reports a tool-output for a call_id with no
	// matching pending client tool call of the active turn (unknown id or
	// no active turn): the gateway answers 404.
	ErrClientToolNotFound = errors.New("chat: client tool call not found")
	// ErrClientToolAlreadyResolved reports a duplicate tool-output for an
	// already resolved call: the gateway answers 409 tool_already_resolved.
	ErrClientToolAlreadyResolved = errors.New("chat: client tool call already resolved")
	// ErrClientToolTimedOut reports a tool-output arriving after the
	// caller-side deadline: the gateway answers 409 tool_timed_out.
	ErrClientToolTimedOut             = errors.New("chat: client tool call timed out")
	ErrDraining                       = errors.New("chat: gateway draining")
	ErrInvalidDeliverySource          = errors.New("chat: invalid synthetic delivery source")
	ErrProtectedTextUnavailable       = errors.New("chat: protected text attachments unavailable")
	ErrProtectedTextRequiresAnonymize = errors.New("chat: protected text requires anonymize")
	ErrProtectedTextInvalid           = errors.New("chat: protected text invalid")
	ErrProtectedOCRUnavailable        = errors.New("chat: protected OCR attachments unavailable")
	ErrProtectedOCRRequiresAnonymize  = errors.New("chat: protected OCR requires anonymize")
	ErrProtectedOCRInvalid            = errors.New("chat: protected OCR invalid")
	ErrDirectTextUnavailable          = errors.New("chat: direct text attachments unavailable")
	ErrDirectTextRequiresAnonymize    = errors.New("chat: direct text requires anonymize")
	ErrDirectTextInvalid              = errors.New("chat: direct text invalid")
	ErrCronAlreadyAdmitted            = errors.New("chat: cron occurrence already admitted")
	ErrClientInferenceUnavailable     = orchestrator.ErrClientInferenceUnavailable
)

type ProtectedTextResolver interface {
	ProtectedContent(context.Context, attachments.ContentRequest) (attachments.Content, error)
}

type ProtectedOCRResolver interface {
	ResolveOCRText(context.Context, attachments.ContentRequest, attachments.OCRPollPolicy) (attachments.OCRText, error)
}

type DirectTextResolver interface {
	DirectContent(context.Context, attachments.ContentRequest) (attachments.Content, error)
}

// Config tunes the chat manager. The zero value is normalized by NewManager
// to DefaultConfig.
type Config struct {
	OnClose func()
	// MaxBufferedEvents bounds the per-chat replay buffer; the oldest events
	// are dropped when the bound is exceeded. Default 10000.
	MaxBufferedEvents int
	// HeartbeatInterval is the SSE ping period of Chat.Stream. Default 15s.
	HeartbeatInterval time.Duration
	// FSCfg carries the fake filesystem connector settings used to build the
	// per-workspace adapter of every chat; defaults to
	// fakesystem.ConfigFromEnv.
	FSCfg fakesystem.Config
	// Trace persists the sanitized event trace best-effort; nil disables
	// tracing.
	Trace EventTracer
	// ContextStore persists and hydrates the orchestrator conversation
	// context; nil disables context persistence and hydration.
	ContextStore ContextStore
	// IdleEvictAfter evicts chats with no buffered non-ping activity for
	// this long; <= 0 disables eviction. Default 24h (CHAT_IDLE_EVICT).
	IdleEvictAfter time.Duration
	// RequestSigner signs the canonical payload of every client tool
	// request of the chat (DRC client tools §signature). Optional: without
	// it, client tool calls fail closed with a structured error at request
	// time.
	RequestSigner       clienttools.RequestSigner
	PIIService          *pii.Service
	ProtectedText       ProtectedTextResolver
	ProtectedOCR        ProtectedOCRResolver
	DirectText          DirectTextResolver
	ContentGuard        vfsguard.Locker
	ParentLiveness      auth.ChatParentChecker
	LifecycleContext    context.Context
	ParentCheckInterval time.Duration
	Billing             AdmissionChecker
}

// DefaultIdleEvictAfter is the idle eviction window: a chat whose last
// buffered non-ping event is older than this is dropped from the manager map
// (its persisted rows remain, the next access hydrates it again).
const DefaultIdleEvictAfter = 24 * time.Hour

const maxParentCheckInterval = 4 * time.Second
const parentCheckTimeout = time.Second

// DefaultConfig returns the production chat defaults.
func DefaultConfig() Config {
	return Config{
		MaxBufferedEvents: 10000,
		HeartbeatInterval: 15 * time.Second,
		FSCfg:             fakesystem.ConfigFromEnv(),
		IdleEvictAfter:    envIdleEvict(),
	}
}

// envIdleEvict reads CHAT_IDLE_EVICT as a Go duration, defaulting to 24h.
func envIdleEvict() time.Duration {
	if v := os.Getenv("CHAT_IDLE_EVICT"); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			return d
		}
	}
	return DefaultIdleEvictAfter
}

func normalizeConfig(cfg Config) Config {
	if cfg.MaxBufferedEvents <= 0 {
		cfg.MaxBufferedEvents = 10000
	}
	if cfg.HeartbeatInterval <= 0 {
		cfg.HeartbeatInterval = 15 * time.Second
	}
	if cfg.IdleEvictAfter <= 0 {
		cfg.IdleEvictAfter = 0 // explicitly disabled
	}
	if cfg.ParentCheckInterval <= 0 || cfg.ParentCheckInterval > maxParentCheckInterval {
		cfg.ParentCheckInterval = maxParentCheckInterval
	}
	return cfg
}

// Manager owns the live chats of one gateway process. It is thread-safe;
// chats are created on first use (GetOrCreate), hydrated from the persisted
// conversation context when one exists, and evicted after an idle window
// (see Config.IdleEvictAfter): eviction frees memory only, the persisted
// event trace and context rows remain and the next access hydrates the chat
// again.
type Manager struct {
	rt       *orchestrator.Runtime
	resolver orchestrator.TeamResolver
	cfg      Config
	trace    EventTracer
	draining atomic.Bool
	ctx      context.Context
	cancel   context.CancelFunc
	workers  sync.WaitGroup
	close    sync.Once

	mu                 sync.Mutex
	chats              map[string]*Chat
	flight             map[string]*sync.Mutex
	flightRefs         map[string]int
	invalidatedFlights map[string]struct{}
}

// NewManager returns a Manager driving rt on teams resolved by resolver,
// under cfg (normalized to DefaultConfig where zero).
func NewManager(rt *orchestrator.Runtime, resolver orchestrator.TeamResolver, cfg Config) *Manager {
	cfg = normalizeConfig(cfg)
	parent := cfg.LifecycleContext
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	manager := &Manager{
		rt:                 rt,
		resolver:           resolver,
		cfg:                cfg,
		trace:              cfg.Trace,
		ctx:                ctx,
		cancel:             cancel,
		chats:              make(map[string]*Chat),
		flight:             make(map[string]*sync.Mutex),
		flightRefs:         make(map[string]int),
		invalidatedFlights: make(map[string]struct{}),
	}
	if cfg.ParentLiveness != nil {
		manager.workers.Add(1)
		go manager.observeChatParents()
	}
	return manager
}

// Close stops the manager's background resources: the event trace writer is
// flushed and closed. Idle chats are left in the map (the process is
// shutting down).
func (m *Manager) Close() {
	m.close.Do(func() {
		m.draining.Store(true)
		m.cancel()
		m.workers.Wait()
		if m.cfg.OnClose != nil {
			m.cfg.OnClose()
		}
		if m.trace != nil {
			m.trace.Close()
		}
	})
}

func (m *Manager) BeginDrain() {
	m.draining.Store(true)
}

func (m *Manager) isDraining() bool {
	return m.draining.Load()
}

func (m *Manager) CloseStreams() {
	m.mu.Lock()
	chats := make([]*Chat, 0, len(m.chats))
	for _, c := range m.chats {
		chats = append(chats, c)
	}
	m.mu.Unlock()
	for _, c := range chats {
		c.closeSubscribers()
	}
}

func (m *Manager) ContentGuard() vfsguard.Locker {
	return m.cfg.ContentGuard
}

// Get returns the live chat for chatID, if any.
func (m *Manager) Get(chatID string) (*Chat, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.chats[chatID]
	return c, ok
}

// GetOrCreate resolves the team bound to the chat, resolves the orchestrator
// model and returns the chat for chatID, creating it once. Concurrent calls
// for the same chat are single-flighted: exactly one resolves the team and
// builds the Chat, the others return the same instance. A chat whose team is
// not resolvable (missing or foreign) answers ErrChatNotFound via the
// resolver. The workspace filesystem layout is provisioned best-effort.
type chatLoadOptions struct {
	strictHydration     bool
	skipModelResolution bool
}

func (m *Manager) GetOrCreate(ctx context.Context, projectID, workspaceID, chatID string) (*Chat, error) {
	return m.getOrCreate(ctx, projectID, workspaceID, chatID, chatLoadOptions{})
}

func (m *Manager) GetOrCreateForCron(ctx context.Context, projectID, workspaceID, chatID string) (*Chat, error) {
	return m.getOrCreate(ctx, projectID, workspaceID, chatID, chatLoadOptions{strictHydration: true})
}

func (m *Manager) GetOrCreateForMessageAdmission(ctx context.Context, projectID, workspaceID, chatID string) (*Chat, error) {
	return m.getOrCreate(ctx, projectID, workspaceID, chatID, chatLoadOptions{skipModelResolution: true})
}

func (m *Manager) GetOrCreateForEventStream(ctx context.Context, projectID, workspaceID, chatID string) (*Chat, error) {
	return m.getOrCreate(ctx, projectID, workspaceID, chatID, chatLoadOptions{skipModelResolution: true})
}

func (m *Manager) getOrCreate(ctx context.Context, projectID, workspaceID, chatID string, options chatLoadOptions) (*Chat, error) {
	if options.strictHydration && m.cfg.ContextStore == nil {
		return nil, errors.New("chat: cron hydration failed: chat context store is not configured")
	}
	m.mu.Lock()
	if c, ok := m.chats[chatID]; ok {
		m.mu.Unlock()
		if c.projectID != projectID {
			return nil, ErrChatNotFound
		}
		if c.workspaceID != workspaceID {
			return nil, ErrWorkspaceMismatch
		}
		if options.strictHydration {
			c.mu.Lock()
			hydrationErr := c.hydrationErr
			c.mu.Unlock()
			if hydrationErr != nil {
				return nil, fmt.Errorf("chat: cron hydration failed: %w", hydrationErr)
			}
		}
		return c, nil
	}
	lock, ok := m.flight[chatID]
	if !ok {
		lock = &sync.Mutex{}
		m.flight[chatID] = lock
	}
	m.flightRefs[chatID]++
	m.mu.Unlock()

	lock.Lock()
	defer func() {
		lock.Unlock()
		m.mu.Lock()
		m.flightRefs[chatID]--
		if m.flightRefs[chatID] == 0 {
			delete(m.flightRefs, chatID)
			delete(m.invalidatedFlights, chatID)
			delete(m.flight, chatID)
		}
		m.mu.Unlock()
	}()

	m.mu.Lock()
	if _, invalidated := m.invalidatedFlights[chatID]; invalidated {
		m.mu.Unlock()
		return nil, ErrChatNotFound
	}
	if c, ok := m.chats[chatID]; ok {
		m.mu.Unlock()
		if c.projectID != projectID {
			return nil, ErrChatNotFound
		}
		if c.workspaceID != workspaceID {
			return nil, ErrWorkspaceMismatch
		}
		if options.strictHydration {
			c.mu.Lock()
			hydrationErr := c.hydrationErr
			c.mu.Unlock()
			if hydrationErr != nil {
				return nil, fmt.Errorf("chat: cron hydration failed: %w", hydrationErr)
			}
		}
		return c, nil
	}
	m.mu.Unlock()

	if m.cfg.ParentLiveness != nil {
		active, err := m.checkChatParent(ctx, projectID, workspaceID, chatID)
		if err != nil {
			return nil, err
		}
		if !active {
			return nil, ErrChatNotFound
		}
	}
	team, err := m.resolver.ResolveTeam(ctx, projectID, workspaceID, chatID)
	if err != nil {
		return nil, fmt.Errorf("chat: resolve team: %w", err)
	}
	model := ""
	if !options.skipModelResolution {
		model, err = m.resolver.ResolveOrchestratorModel(ctx, "", team.Orchestrator)
		if err != nil {
			return nil, fmt.Errorf("chat: resolve orchestrator model: %w", err)
		}
	}

	fs := m.newWorkspaceFS(projectID, workspaceID)
	if err := fs.EnsureWorkspace(ctx); err != nil {
		_ = err
	}

	var initialHistory []orchestrator.Message
	var certified *ProtectedContext
	var compactAtSeq int64
	var hydrationErr error
	if m.cfg.ContextStore == nil {
		if options.strictHydration {
			hydrationErr = errors.New("chat context store is not configured")
		}
	} else {
		row, loadErr := m.cfg.ContextStore.Load(ctx, projectID, workspaceID, chatID)
		if loadErr != nil {
			hydrationErr = loadErr
			log.Printf("chat: hydrate %s: %v", chatID, loadErr)
		} else if row.Found {
			msgs, decodeErr := decodeContext(row.Context)
			if decodeErr != nil {
				hydrationErr = decodeErr
				log.Printf("chat: hydrate %s: decode context: %v", chatID, decodeErr)
			} else {
				initialHistory = msgs
				var entries []contextEntry
				if json.Unmarshal(row.Context, &entries) == nil && len(entries) > 0 {
					certified = entries[0].ProtectedContext
				}
			}
			if row.CompactAtSeq != nil {
				compactAtSeq = *row.CompactAtSeq
			}
		}
	}
	if options.strictHydration && hydrationErr != nil {
		return nil, fmt.Errorf("chat: cron hydration failed: %w", hydrationErr)
	}
	c := newChat(m, m.cfg, projectID, workspaceID, chatID, team.ID, model, fs, initialHistory, compactAtSeq)
	c.hydrationErr = hydrationErr
	if certified != nil {
		c.protectedSnapshot = certified
		c.protectedDurable = true
		c.lastCertifiedTurn = certified.TurnID
		if certified.SourceSeq >= 1 && certified.SourceSeq <= MaxProtectedContextSequence {
			c.nextSeq = certified.SourceSeq + 1
		}
	}
	if m.cfg.ParentLiveness != nil {
		active, err := m.checkChatParent(ctx, projectID, workspaceID, chatID)
		if err != nil {
			c.cancelLifecycle()
			return nil, err
		}
		if !active {
			c.cancelLifecycle()
			return nil, ErrChatNotFound
		}
	}

	m.mu.Lock()
	if _, invalidated := m.invalidatedFlights[chatID]; invalidated {
		m.mu.Unlock()
		c.cancelLifecycle()
		return nil, ErrChatNotFound
	}
	if existing, ok := m.chats[chatID]; ok {
		m.mu.Unlock()
		c.cancelLifecycle()
		return existing, nil
	}
	m.chats[chatID] = c
	m.mu.Unlock()
	return c, nil
}

func (m *Manager) resolveDefaultRootModel(ctx context.Context, projectID, workspaceID, chatID string) (string, error) {
	team, err := m.resolver.ResolveTeam(ctx, projectID, workspaceID, chatID)
	if err != nil {
		return "", fmt.Errorf("chat: resolve team: %w", err)
	}
	model, err := m.resolver.ResolveOrchestratorModel(ctx, "", team.Orchestrator)
	if err != nil {
		return "", fmt.Errorf("%w: %v", orchestrator.ErrModelCatalogUnavailable, err)
	}
	return model, nil
}

func (m *Manager) checkChatParent(ctx context.Context, projectID, workspaceID, chatID string) (bool, error) {
	checkCtx, cancel := context.WithTimeout(ctx, parentCheckTimeout)
	defer cancel()
	status, err := m.cfg.ParentLiveness.CheckChatParents(checkCtx, []auth.ChatTarget{{ChatID: chatID, ProjectID: projectID, WorkspaceID: workspaceID}})
	if err != nil {
		return false, err
	}
	active, ok := status[chatID]
	if !ok {
		return false, fmt.Errorf("%w: incomplete parent liveness result", auth.ErrDatabase)
	}
	return active, nil
}

func (m *Manager) observeChatParents() {
	defer m.workers.Done()
	ticker := time.NewTicker(m.cfg.ParentCheckInterval)
	defer ticker.Stop()
	m.checkCachedChatParents()
	for {
		select {
		case <-m.ctx.Done():
			return
		case <-ticker.C:
			m.checkCachedChatParents()
		}
	}
}

func (m *Manager) checkCachedChatParents() {
	m.mu.Lock()
	chats := make([]*Chat, 0, len(m.chats))
	targets := make([]auth.ChatTarget, 0, len(m.chats))
	for _, c := range m.chats {
		chats = append(chats, c)
		targets = append(targets, auth.ChatTarget{ChatID: c.chatID, ProjectID: c.projectID, WorkspaceID: c.workspaceID})
	}
	m.mu.Unlock()
	if len(targets) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(m.ctx, parentCheckTimeout)
	status, err := m.cfg.ParentLiveness.CheckChatParents(ctx, targets)
	cancel()
	if err != nil {
		for _, c := range chats {
			c.cancelActiveTurn()
		}
		return
	}
	for _, c := range chats {
		active, ok := status[c.chatID]
		if !ok {
			for _, cached := range chats {
				cached.cancelActiveTurn()
			}
			return
		}
		if !active {
			m.invalidateParent(c)
		}
	}
}

func (m *Manager) invalidateParent(c *Chat) {
	m.mu.Lock()
	if m.chats[c.chatID] != c {
		m.mu.Unlock()
		return
	}
	if m.flightRefs[c.chatID] > 0 {
		m.invalidatedFlights[c.chatID] = struct{}{}
	}
	delete(m.chats, c.chatID)
	c.mu.Lock()
	c.invalidated = true
	c.events = nil
	c.history = nil
	c.lastActivity = time.Time{}
	if c.idleTimer != nil {
		c.idleTimer.Stop()
	}
	subscribers := c.subscribers
	c.subscribers = make(map[chan orchestrator.Event]struct{})
	turnCancel := c.turnCancel
	c.turnInProgress = false
	c.terminalDone = true
	c.turnCancel = nil
	c.turnStart = time.Time{}
	c.currentTurnAPIKeyID = ""
	c.controlActorAPIKeyID = ""
	c.pendingControlActorAPIKeyID = ""
	broker := c.resetBrokerLocked()
	c.mu.Unlock()
	m.mu.Unlock()

	c.cancelLifecycle()
	cancelBroker(broker)
	if turnCancel != nil {
		turnCancel()
	}
	for subscriber := range subscribers {
		close(subscriber)
	}
}

func (c *Chat) cancelActiveTurn() {
	c.deliveryMu.Lock()
	c.mu.Lock()
	cancel := c.turnCancel
	ids := []string{}
	for id, task := range c.tasks {
		if task.Status == "running" {
			ids = append(ids, id)
		}
	}
	for _, id := range c.deliveryQueue {
		c.deliveries[id].receipt.Status = "failed"
		c.deliveries[id].receipt.Error = "chat parent verification unavailable"
	}
	c.deliveryQueue = nil
	c.mu.Unlock()
	c.deliveryMu.Unlock()
	if cancel != nil {
		cancel()
	}
	for _, id := range ids {
		c.CancelTask(id, true)
	}
}

func (m *Manager) Fork(ctx context.Context, projectID, workspaceID, sourceChatID, destinationChatID string) error {
	src, err := m.GetOrCreate(ctx, projectID, workspaceID, sourceChatID)
	if err != nil {
		return err
	}
	dst, err := m.GetOrCreate(ctx, projectID, workspaceID, destinationChatID)
	if err != nil {
		return err
	}
	if src == dst {
		return fmt.Errorf("%w: destination chat %s is the source chat", ErrInvalidForkDestination, destinationChatID)
	}

	// Lock source and destination in lexical chat_id order so two
	// concurrent forks touching the same pair never deadlock.
	if sourceChatID < destinationChatID {
		src.mu.Lock()
		defer src.mu.Unlock()
		dst.mu.Lock()
		defer dst.mu.Unlock()
	} else {
		dst.mu.Lock()
		defer dst.mu.Unlock()
		src.mu.Lock()
		defer src.mu.Unlock()
	}

	if err := src.guardLegacyContextMutation(ctx); err != nil {
		return ErrInvalidForkDestination
	}
	if err := dst.guardLegacyContextMutation(ctx); err != nil {
		return ErrInvalidForkDestination
	}
	if src.invalidated || dst.invalidated {
		return ErrChatNotFound
	}
	if dst.forkInitialized {
		return fmt.Errorf("%w: destination chat %s already initialized by a fork", ErrInvalidForkDestination, destinationChatID)
	}
	if len(dst.history) != 0 {
		return fmt.Errorf("%w: destination chat %s already has history", ErrInvalidForkDestination, destinationChatID)
	}
	if dst.turnInProgress {
		return fmt.Errorf("%w: destination chat %s has an active turn", ErrInvalidForkDestination, destinationChatID)
	}
	if src.turnInProgress {
		// The handler pre-checks this for a prompt 409; the atomic check here
		// closes the race where a message lands between the pre-check and the
		// lock, so a fork never runs while the source turn is active.
		return ErrTurnInProgress
	}
	if dst.projectID != projectID || dst.workspaceID != workspaceID {
		return fmt.Errorf("%w: destination chat %s belongs to another project or workspace", ErrWorkspaceMismatch, destinationChatID)
	}
	if m.cfg.PIIService != nil {
		_, forkErr := m.cfg.PIIService.Fork(ctx,
			pii.Scope{ProjectID: projectID, WorkspaceID: workspaceID, ChatID: sourceChatID},
			pii.Scope{ProjectID: projectID, WorkspaceID: workspaceID, ChatID: destinationChatID},
		)
		if forkErr != nil && !errors.Is(forkErr, pii.ErrNotFound) {
			if errors.Is(forkErr, pii.ErrForkConflict) || errors.Is(forkErr, pii.ErrCorrupt) || errors.Is(forkErr, pii.ErrExpired) {
				return fmt.Errorf("%w: privacy dictionary fork failed", ErrInvalidForkDestination)
			}
			return fmt.Errorf("chat: privacy dictionary fork failed")
		}
		if errors.Is(forkErr, pii.ErrNotFound) {
			_, destinationErr := m.cfg.PIIService.Recover(ctx, pii.Scope{ProjectID: projectID, WorkspaceID: workspaceID, ChatID: destinationChatID}, "")
			if destinationErr == nil || !errors.Is(destinationErr, pii.ErrNotFound) {
				return fmt.Errorf("%w: privacy dictionary destination is not fresh", ErrInvalidForkDestination)
			}
			for _, message := range src.history {
				if err := pii.ValidatePlaceholderReferences(message.Content, nil); err != nil {
					return fmt.Errorf("%w: privacy dictionary unavailable", ErrInvalidForkDestination)
				}
			}
		}
	} else {
		for _, message := range src.history {
			if err := pii.ValidatePlaceholderReferences(message.Content, nil); err != nil {
				return fmt.Errorf("%w: privacy dictionary unavailable", ErrInvalidForkDestination)
			}
		}
	}

	dst.history = cloneMessages(src.history)
	dst.compactAtSeq = src.compactAtSeq
	dst.forkInitialized = true
	dst.lastActivity = time.Now()
	// The destination inherits the source conversation: persist its context
	// row best-effort (the snapshot is immutable; the async write never
	// blocks and never takes the chat lock) so a later hydration of the
	// destination replays the copied history even if the gateway state is
	// cleared.
	dst.persistContext(dst.snapshotContextLocked())
	return nil
}

// cloneMessages deep-copies a message slice.
func cloneMessages(msgs []orchestrator.Message) []orchestrator.Message {
	cloned := append([]orchestrator.Message(nil), msgs...)
	for i := range cloned {
		cloned[i].ToolCalls = append([]orchestrator.ToolCall(nil), msgs[i].ToolCalls...)
		cloned[i].Files = append([]attachments.NativeFile(nil), msgs[i].Files...)
	}
	return cloned
}

// newWorkspaceFS returns the workspace-scoped fake filesystem adapter of one
// chat: the fake filesystem api Remote when FSCfg.APIURL is configured,
// otherwise an empty in-memory adapter. Every chat gets its own instance
// scoped to its workspace id, so cross-workspace state is isolated.
func (m *Manager) newWorkspaceFS(projectID, workspaceID string) fakesystem.Filesystem {
	var fs fakesystem.Filesystem
	if m.cfg.FSCfg.APIURL != "" {
		fs = fakesystem.NewRemote(workspaceID, m.cfg.FSCfg)
	} else {
		fs = fakesystem.NewMemory(workspaceID)
	}
	if m.cfg.ContentGuard == nil {
		return fs
	}
	return vfsguard.NewFilesystem(fs, m.cfg.ContentGuard, projectID, workspaceID)
}

func (m *Manager) InterruptActiveTurns() {
	m.mu.Lock()
	chats := make([]*Chat, 0, len(m.chats))
	for _, c := range m.chats {
		chats = append(chats, c)
	}
	m.mu.Unlock()
	var wg sync.WaitGroup
	for _, c := range chats {
		wg.Add(1)
		go func(c *Chat) {
			defer wg.Done()
			c.interruptActiveTurn()
			c.interruptDetachedTasks()
		}(c)
	}
	wg.Wait()
}

// evictIdle runs when a chat's idle timer expires: the chat is removed from
// the manager map and its subscriber channels are closed, freeing memory
// only (the persisted event trace and context rows remain). Eviction is
// postponed while a turn is active or when a buffered non-ping event
// arrived since the timer was armed: the timer is re-armed and the window
// restarts. Ping heartbeats never touch lastActivity, so they never postpone
// eviction. Lock order manager.mu -> chat.mu; no code path takes the locks
// in the opposite order.
func (m *Manager) evictIdle(c *Chat) {
	m.mu.Lock()
	if m.chats[c.chatID] != c {
		// Already evicted or replaced by a fresh hydrated chat.
		m.mu.Unlock()
		return
	}
	c.mu.Lock()
	if c.turnInProgress || c.hasPendingWorkLocked() || time.Since(c.lastActivity) < m.cfg.IdleEvictAfter {
		// Busy or active since the timer armed: postpone and re-arm.
		if c.idleTimer != nil {
			c.idleTimer.Reset(m.cfg.IdleEvictAfter)
		}
		c.mu.Unlock()
		m.mu.Unlock()
		return
	}
	delete(m.chats, c.chatID)
	subs := c.subscribers
	c.subscribers = make(map[chan orchestrator.Event]struct{})
	c.mu.Unlock()
	m.mu.Unlock()
	c.cancelLifecycle()
	for ch := range subs {
		close(ch)
	}
	log.Printf("chat: evicted idle chat %s", c.chatID)
}
