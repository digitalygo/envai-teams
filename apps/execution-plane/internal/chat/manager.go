// Package chat implements the chat-scoped execution manager of the execution
// plane: one Chat per chat_id with a replayable event buffer, subscriber
// fan-out, SSE streaming and the turn lifecycle. The chat is the only
// execution entity: it owns the conversation history and hosts many turns;
// there is no separate run or session lifecycle. It imports orchestrator,
// fakesystem and trace.
package chat

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/fakesystem"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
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
	ErrClientToolTimedOut    = errors.New("chat: client tool call timed out")
	ErrDraining              = errors.New("chat: gateway draining")
	ErrInvalidDeliverySource = errors.New("chat: invalid synthetic delivery source")
	ErrCronAlreadyAdmitted   = errors.New("chat: cron occurrence already admitted")
)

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
	RequestSigner clienttools.RequestSigner
}

// DefaultIdleEvictAfter is the idle eviction window: a chat whose last
// buffered non-ping event is older than this is dropped from the manager map
// (its persisted rows remain, the next access hydrates it again).
const DefaultIdleEvictAfter = 24 * time.Hour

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

	mu     sync.Mutex
	chats  map[string]*Chat
	flight map[string]*sync.Mutex // per-chat creation lock, single-flight
}

// NewManager returns a Manager driving rt on teams resolved by resolver,
// under cfg (normalized to DefaultConfig where zero).
func NewManager(rt *orchestrator.Runtime, resolver orchestrator.TeamResolver, cfg Config) *Manager {
	cfg = normalizeConfig(cfg)
	return &Manager{
		rt:       rt,
		resolver: resolver,
		cfg:      cfg,
		trace:    cfg.Trace,
		chats:    make(map[string]*Chat),
		flight:   make(map[string]*sync.Mutex),
	}
}

// Close stops the manager's background resources: the event trace writer is
// flushed and closed. Idle chats are left in the map (the process is
// shutting down).
func (m *Manager) Close() {
	m.draining.Store(true)
	if m.cfg.OnClose != nil {
		m.cfg.OnClose()
	}
	if m.trace != nil {
		m.trace.Close()
	}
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
func (m *Manager) GetOrCreate(ctx context.Context, userID, workspaceID, chatID string) (*Chat, error) {
	return m.getOrCreate(ctx, userID, workspaceID, chatID, false)
}

func (m *Manager) GetOrCreateForCron(ctx context.Context, userID, workspaceID, chatID string) (*Chat, error) {
	return m.getOrCreate(ctx, userID, workspaceID, chatID, true)
}

func (m *Manager) getOrCreate(ctx context.Context, userID, workspaceID, chatID string, strictHydration bool) (*Chat, error) {
	m.mu.Lock()
	if c, ok := m.chats[chatID]; ok {
		m.mu.Unlock()
		if c.userID != userID {
			return nil, ErrChatNotFound
		}
		if c.workspaceID != workspaceID {
			return nil, ErrWorkspaceMismatch
		}
		if strictHydration {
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
	m.mu.Unlock()

	lock.Lock()
	defer lock.Unlock()

	// Double-check under the creation lock: a concurrent creator may have
	// finished while we waited.
	m.mu.Lock()
	if c, ok := m.chats[chatID]; ok {
		m.mu.Unlock()
		if c.userID != userID {
			return nil, ErrChatNotFound
		}
		if c.workspaceID != workspaceID {
			return nil, ErrWorkspaceMismatch
		}
		if strictHydration {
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

	team, err := m.resolver.ResolveTeam(ctx, userID, workspaceID, chatID)
	if err != nil {
		return nil, fmt.Errorf("chat: resolve team: %w", err)
	}
	model, err := m.resolver.ResolveOrchestratorModel(ctx, "", team.Orchestrator)
	if err != nil {
		return nil, fmt.Errorf("chat: resolve orchestrator model: %w", err)
	}

	fs := m.newWorkspaceFS(workspaceID)
	// Provision the canonical workspace layout (root, /wiki, /skills) on
	// the fake filesystem adapter. The vfs api never creates workspace
	// roots implicitly, so without this a fresh workspace fails list /,
	// wiki_ls, skill_list and read /MEMORY.md with ENOENT. Best effort
	// only: the vfs may be down at creation time and every Write lazily
	// mkdir -p's its parents, so a provisioning error never fails chat
	// creation.
	if err := fs.EnsureWorkspace(ctx); err != nil {
		_ = err
	}

	// Hydrate the orchestrator from the persisted conversation context: a
	// chat_contexts row becomes the initial history of the new in-memory
	// Chat, so the next turn sends the persisted context to the model. A
	// missing row is a fresh chat; a load or decode failure degrades to a
	// fresh chat (logged) and never fails creation.
	var initialHistory []orchestrator.Message
	var compactAtSeq int64
	var hydrationErr error
	if m.cfg.ContextStore == nil {
		hydrationErr = errors.New("chat context store is not configured")
	} else {
		row, loadErr := m.cfg.ContextStore.Load(ctx, chatID)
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
			}
			if row.CompactAtSeq != nil {
				compactAtSeq = *row.CompactAtSeq
			}
		}
	}
	if strictHydration && hydrationErr != nil {
		return nil, fmt.Errorf("chat: cron hydration failed: %w", hydrationErr)
	}
	c := newChat(m, m.cfg, userID, workspaceID, chatID, team.ID, model, fs, initialHistory, compactAtSeq)
	c.hydrationErr = hydrationErr

	m.mu.Lock()
	if existing, ok := m.chats[chatID]; ok {
		m.mu.Unlock()
		return existing, nil
	}
	m.chats[chatID] = c
	m.mu.Unlock()
	return c, nil
}

// Fork copies the conversation history of the source chat into the
// destination chat. Both chats must already exist (GetOrCreate resolves them
// against the control plane, so a missing or foreign destination fails
// closed with ErrChatNotFound), belong to the same workspace and user, and
// the destination must have no history, no active turn and not already be
// fork-initialized; any violation returns ErrInvalidForkDestination (or
// ErrWorkspaceMismatch for a cross-workspace destination). Only the
// []orchestrator.Message history is copied, deep-copied, and the destination
// is marked fork-initialized: events, sequence numbers, subscribers, usage
// totals, filesystem adapters and agent ids are never copied. After a
// successful fork the two chats evolve independently.
func (m *Manager) Fork(ctx context.Context, userID, workspaceID, sourceChatID, destinationChatID string) error {
	src, err := m.GetOrCreate(ctx, userID, workspaceID, sourceChatID)
	if err != nil {
		return err
	}
	dst, err := m.GetOrCreate(ctx, userID, workspaceID, destinationChatID)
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
	if dst.userID != userID || dst.workspaceID != workspaceID {
		return fmt.Errorf("%w: destination chat %s belongs to another user or workspace", ErrWorkspaceMismatch, destinationChatID)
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
func (m *Manager) newWorkspaceFS(workspaceID string) fakesystem.Filesystem {
	if m.cfg.FSCfg.APIURL != "" {
		return fakesystem.NewRemote(workspaceID, m.cfg.FSCfg)
	}
	return fakesystem.NewMemory(workspaceID)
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
	if c.turnInProgress || time.Since(c.lastActivity) < m.cfg.IdleEvictAfter {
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
	for ch := range subs {
		close(ch)
	}
	log.Printf("chat: evicted idle chat %s", c.chatID)
}
