// Package chat implements the chat-scoped execution manager of the execution
// plane: one Chat per chat_id with a replayable event buffer, subscriber
// fan-out, SSE streaming and the turn lifecycle. The chat is the only
// execution entity: it owns the conversation history and hosts many turns;
// there is no separate run or session lifecycle. It imports orchestrator and
// fakesystem only.
package chat

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/digitalygo/envai-api/apps/execution-plane/internal/fakesystem"
	"github.com/digitalygo/envai-api/apps/execution-plane/internal/orchestrator"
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
)

// Config tunes the chat manager. The zero value is normalized by NewManager
// to DefaultConfig.
type Config struct {
	// MaxBufferedEvents bounds the per-chat replay buffer; the oldest events
	// are dropped when the bound is exceeded. Default 10000.
	MaxBufferedEvents int
	// HeartbeatInterval is the SSE ping period of Chat.Stream. Default 15s.
	HeartbeatInterval time.Duration
	// FSCfg carries the fake filesystem connector settings used to build the
	// per-workspace adapter of every chat; defaults to
	// fakesystem.ConfigFromEnv.
	FSCfg fakesystem.Config
}

// DefaultConfig returns the production chat defaults.
func DefaultConfig() Config {
	return Config{
		MaxBufferedEvents: 10000,
		HeartbeatInterval: 15 * time.Second,
		FSCfg:             fakesystem.ConfigFromEnv(),
	}
}

func normalizeConfig(cfg Config) Config {
	if cfg.MaxBufferedEvents <= 0 {
		cfg.MaxBufferedEvents = 10000
	}
	if cfg.HeartbeatInterval <= 0 {
		cfg.HeartbeatInterval = 15 * time.Second
	}
	return cfg
}

// Manager owns the live chats of one gateway process. It is thread-safe;
// chats are created on first use (GetOrCreate) and never deleted: the chat
// event stream and its history are the conversation state, so a chat stays
// resolvable for replay as long as the process lives. There is no TTL.
type Manager struct {
	rt       *orchestrator.Runtime
	resolver orchestrator.TeamResolver
	cfg      Config

	mu     sync.Mutex
	chats  map[string]*Chat
	flight map[string]*sync.Mutex // per-chat creation lock, single-flight
}

// NewManager returns a Manager driving rt on teams resolved by resolver,
// under cfg (normalized to DefaultConfig where zero).
func NewManager(rt *orchestrator.Runtime, resolver orchestrator.TeamResolver, cfg Config) *Manager {
	return &Manager{
		rt:       rt,
		resolver: resolver,
		cfg:      normalizeConfig(cfg),
		chats:    make(map[string]*Chat),
		flight:   make(map[string]*sync.Mutex),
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
	m.mu.Lock()
	if c, ok := m.chats[chatID]; ok {
		m.mu.Unlock()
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
	c := newChat(m, m.cfg, userID, workspaceID, chatID, team.ID, model, fs)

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
	dst.forkInitialized = true
	return nil
}

// cloneMessages deep-copies a message slice.
func cloneMessages(msgs []orchestrator.Message) []orchestrator.Message {
	return append([]orchestrator.Message(nil), msgs...)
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

// InterruptActiveTurns marks every active turn of every live chat as
// interrupted: each chat emits its single terminal turn.failed with code
// "interrupted" and clears the active turn state. It is called on graceful
// gateway shutdown, before HTTP acceptance stops, so the stream reports the
// interruption and no turn is left running half-way.
func (m *Manager) InterruptActiveTurns() {
	m.mu.Lock()
	chats := make([]*Chat, 0, len(m.chats))
	for _, c := range m.chats {
		chats = append(chats, c)
	}
	m.mu.Unlock()
	for _, c := range chats {
		c.interruptActiveTurn()
	}
}
