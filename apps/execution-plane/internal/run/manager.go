package run

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/digitalygo/envai-api/apps/execution-plane/internal/fakesystem"
	"github.com/digitalygo/envai-api/apps/execution-plane/internal/orchestrator"
)

// Sentinel errors returned by the run package. The gateway maps them to HTTP
// status codes; wrap them with %w for context.
var (
	// ErrRunNotFound reports a run_id with no live session.
	ErrRunNotFound = errors.New("run: not found")
	// ErrTurnInProgress reports an Input while a turn is still running.
	ErrTurnInProgress = errors.New("run: turn already in progress")
	// ErrNoTurnInProgress reports a Cancel with no turn running.
	ErrNoTurnInProgress = errors.New("run: no turn in progress")
	// ErrTeamMismatch reports an Open whose team_id does not match the team
	// bound to the chat.
	ErrTeamMismatch = errors.New("run: team mismatch")
	// ErrInvalidMessage reports an empty or blank user message.
	ErrInvalidMessage = errors.New("run: invalid message")
)

// Config tunes the run session manager. The zero value is normalized by
// NewManager to DefaultConfig.
type Config struct {
	// TTL is how long a session survives without activity (messages or
	// streamed events) before it expires. Default 30m.
	TTL time.Duration
	// MaxBufferedEvents bounds the per-session replay buffer; the oldest
	// events are dropped when the bound is exceeded. Default 10000.
	MaxBufferedEvents int
	// HeartbeatInterval is the SSE ping period of Session.Stream. Default
	// 15s.
	HeartbeatInterval time.Duration
	// FSCfg carries the fake filesystem connector settings used to build
	// the per-workspace adapter of every session; defaults to
	// fakesystem.ConfigFromEnv.
	FSCfg fakesystem.Config
}

// DefaultConfig returns the production run session defaults.
func DefaultConfig() Config {
	return Config{
		TTL:               30 * time.Minute,
		MaxBufferedEvents: 10000,
		HeartbeatInterval: 15 * time.Second,
		FSCfg:             fakesystem.ConfigFromEnv(),
	}
}

func normalizeConfig(cfg Config) Config {
	if cfg.TTL <= 0 {
		cfg.TTL = 30 * time.Minute
	}
	if cfg.MaxBufferedEvents <= 0 {
		cfg.MaxBufferedEvents = 10000
	}
	if cfg.HeartbeatInterval <= 0 {
		cfg.HeartbeatInterval = 15 * time.Second
	}
	return cfg
}

// Manager owns the live run sessions of one gateway process. It is
// thread-safe; sessions are registered on Open and removed on Close, TTL
// expiry and Delete.
type Manager struct {
	rt       *orchestrator.Runtime
	resolver orchestrator.TeamResolver
	cfg      Config

	mu       sync.Mutex
	sessions map[string]*Session
}

// NewManager returns a Manager driving rt on teams resolved by resolver,
// under cfg (normalized to DefaultConfig where zero).
func NewManager(rt *orchestrator.Runtime, resolver orchestrator.TeamResolver, cfg Config) *Manager {
	return &Manager{
		rt:       rt,
		resolver: resolver,
		cfg:      normalizeConfig(cfg),
		sessions: make(map[string]*Session),
	}
}

// Open resolves the team bound to the chat, verifies it matches teamID,
// resolves the orchestrator model and starts a run session emitting
// run.started as the first buffered event.
func (m *Manager) Open(ctx context.Context, userID, workspaceID, chatID, teamID string) (*Session, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	team, err := m.resolver.ResolveTeam(ctx, userID, workspaceID, chatID)
	if err != nil {
		return nil, fmt.Errorf("run: resolve team: %w", err)
	}
	if team.ID != teamID {
		return nil, fmt.Errorf("%w: chat bound to %s, requested %s", ErrTeamMismatch, team.ID, teamID)
	}
	model, err := m.resolver.ResolveOrchestratorModel(ctx, "", team.Orchestrator)
	if err != nil {
		return nil, fmt.Errorf("run: resolve orchestrator model: %w", err)
	}

	runID := newRunID()
	instanceID := orchestrator.NewInstanceID()
	s := newSession(m, m.cfg, runID, userID, workspaceID, chatID, team.ID, model, instanceID, m.newWorkspaceFS(workspaceID))

	m.mu.Lock()
	m.sessions[runID] = s
	m.mu.Unlock()

	s.appendEvent(orchestrator.NewEvent(orchestrator.EventRunStarted, nil, map[string]any{
		"workspace_id": workspaceID,
		"team_id":      team.ID,
		"model":        model,
	}))
	return s, nil
}

// newWorkspaceFS returns the workspace-scoped fake filesystem adapter of one
// session: the fake filesystem api Remote when FSCfg.APIURL is configured,
// otherwise an empty in-memory adapter. Every session gets its own instance
// scoped to its workspace id, so cross-workspace state is isolated.
func (m *Manager) newWorkspaceFS(workspaceID string) fakesystem.Filesystem {
	if m.cfg.FSCfg.APIURL != "" {
		return fakesystem.NewRemote(workspaceID, m.cfg.FSCfg)
	}
	return fakesystem.NewMemory(workspaceID)
}

// Get returns the live session for runID, if any.
func (m *Manager) Get(runID string) (*Session, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[runID]
	return s, ok
}

// Delete removes the session for runID from the manager, reporting whether
// it was present. The session object itself stays readable for replay.
func (m *Manager) Delete(runID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.sessions[runID]; !ok {
		return false
	}
	delete(m.sessions, runID)
	return true
}

// List returns the live sessions of one workspace/chat (non-terminal state)
// ordered by creation time, newest first.
func (m *Manager) List(workspaceID, chatID string) []*Session {
	m.mu.Lock()
	sessions := make([]*Session, 0, len(m.sessions))
	for _, s := range m.sessions {
		if s.workspaceID == workspaceID && s.chatID == chatID {
			sessions = append(sessions, s)
		}
	}
	m.mu.Unlock()

	alive := sessions[:0]
	for _, s := range sessions {
		state := s.State()
		if state != stateClosed && state != stateExpired {
			alive = append(alive, s)
		}
	}
	sort.Slice(alive, func(i, j int) bool {
		return alive[i].createdAt.After(alive[j].createdAt)
	})
	return alive
}
