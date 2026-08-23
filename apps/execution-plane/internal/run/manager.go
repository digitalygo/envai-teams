package run

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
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
	// ErrInvalidContext reports a malformed orchestrator_context passed to
	// Restore (or the context source shape of Fork).
	ErrInvalidContext = errors.New("run: invalid orchestrator context")
	// ErrInvalidForkSource reports a Fork with an unknown or underspecified
	// source shape, or an invalid context source.
	ErrInvalidForkSource = errors.New("run: invalid fork source")
	// ErrForkSourceUnavailable reports a run-id fork whose source session is
	// absent or already terminal (closed or expired).
	ErrForkSourceUnavailable = errors.New("run: fork source unavailable")
	// ErrEventNotFound reports a run-id fork whose event_id is absent from the
	// source session's retained event buffer.
	ErrEventNotFound = errors.New("run: event not found")
	// ErrWorkspaceMismatch reports a run-id fork whose source session belongs
	// to a different workspace than the requested destination.
	ErrWorkspaceMismatch = errors.New("run: workspace mismatch")
)

// OrchestratorContextItem is one orchestrator_context entry of a restore or
// context fork request: the first element is kind "compacted" (the compacted
// context), later elements are kind "assistant" (orchestrator assistant
// messages). TurnID is client metadata; it is validated for presence but never
// carried into the seeded history.
type OrchestratorContextItem struct {
	Kind    string `json:"kind"`
	TurnID  string `json:"turn_id"`
	Content string `json:"content"`
}

// ForkSource is the source of a fork request. Type "run_id" snapshots a live
// run (EventID optional); Type "context" reconstructs from
// OrchestratorContext. Exactly one of RunID or OrchestratorContext is
// populated for the corresponding type.
type ForkSource struct {
	Type                string                    `json:"type"`
	RunID               string                    `json:"run_id"`
	EventID             string                    `json:"event_id"`
	OrchestratorContext []OrchestratorContextItem `json:"orchestrator_context"`
}

// ForkResult carries the branched session plus its lineage. ForkedFrom is nil
// for a context fork (divergent, run.started emits forked_from: null) and
// points at the source run id for a run-id fork.
type ForkResult struct {
	Session    *Session
	ForkedFrom *string
}

// validationError is the typed error returned for a malformed restore context
// or fork source. It wraps the matching sentinel (so errors.Is matches the run
// package contract from the gateway) and carries the fixed HTTP-facing message
// the handlers return verbatim.
type validationError struct {
	message  string
	sentinel error
}

func (e *validationError) Error() string { return e.message }

func (e *validationError) Unwrap() error { return e.sentinel }

// ValidationMessage returns the fixed message carried by a validation
// failure, unwrapping through any %w wrapping so handlers can return it
// without re-spelling the copy. When the error is not a validation failure it
// reports not-ok.
func ValidationMessage(err error) (string, bool) {
	for {
		if ve, ok := err.(*validationError); ok {
			return ve.message, true
		}
		next := errors.Unwrap(err)
		if next == nil || next == err {
			return "", false
		}
		err = next
	}
}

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
	return m.openSession(ctx, userID, workspaceID, chatID, teamID, true, nil, false, nil)
}

// Restore reconstructs a run session from client-held orchestrator context.
// It validates the destination chat team against teamID (like Open) and seeds
// the mapped context as the initial history; subagents are not restored.
func (m *Manager) Restore(ctx context.Context, userID, workspaceID, chatID, teamID string, items []OrchestratorContextItem) (*Session, error) {
	msgs, err := mapOrchestratorContext(items)
	if err != nil {
		return nil, err
	}
	return m.openSession(ctx, userID, workspaceID, chatID, teamID, true, msgs, false, nil)
}

// Fork branches a session from a live run (source.Type "run_id", with
// optional EventID) or from client-held context (source.Type "context"). A
// run-id fork requires a live source and snapshots its history; a context fork
// behaves like Restore but marks the new run divergent (forked_from null).
func (m *Manager) Fork(ctx context.Context, userID, workspaceID, chatID string, source ForkSource) (ForkResult, error) {
	switch source.Type {
	case "run_id":
		return m.forkFromRun(ctx, userID, workspaceID, chatID, source)
	case "context":
		msgs, err := mapOrchestratorContext(source.OrchestratorContext)
		if err != nil {
			return ForkResult{}, m.validation(ErrInvalidForkSource, "invalid fork source")
		}
		sess, err := m.openSession(ctx, userID, workspaceID, chatID, "", false, msgs, true, nil)
		if err != nil {
			return ForkResult{}, err
		}
		return ForkResult{Session: sess, ForkedFrom: nil}, nil
	default:
		return ForkResult{}, m.validation(ErrInvalidForkSource, "invalid fork source")
	}
}

// forkFromRun branches from a live source session. With no event_id it
// snapshots up to the last completed turn; with event_id it snapshots the
// history prefix current at that event.
func (m *Manager) forkFromRun(ctx context.Context, userID, workspaceID, chatID string, source ForkSource) (ForkResult, error) {
	if source.RunID == "" {
		return ForkResult{}, m.validation(ErrInvalidForkSource, "invalid fork source")
	}
	src, ok := m.Get(source.RunID)
	if !ok {
		return ForkResult{}, fmt.Errorf("%w: run %s", ErrForkSourceUnavailable, source.RunID)
	}

	src.mu.Lock()

	if src.state == stateClosed || src.state == stateExpired {
		src.mu.Unlock()
		return ForkResult{}, fmt.Errorf("%w: run %s is terminal", ErrForkSourceUnavailable, source.RunID)
	}
	if src.userID != userID {
		src.mu.Unlock()
		return ForkResult{}, fmt.Errorf("%w: source run %s", ErrRunNotFound, source.RunID)
	}
	if src.workspaceID != workspaceID {
		src.mu.Unlock()
		return ForkResult{}, fmt.Errorf("%w: source run %s belongs to workspace %s", ErrWorkspaceMismatch, source.RunID, src.workspaceID)
	}

	var history []orchestrator.Message
	if source.EventID == "" {
		history = src.snapshotLastCompletedLocked()
	} else {
		seq := src.findEventSeqLocked(source.EventID)
		if seq < 0 {
			src.mu.Unlock()
			return ForkResult{}, m.validation(ErrEventNotFound, "event not found")
		}
		history = src.historyPrefixForEventLocked(seq)
	}
	sourceTeamID := src.TeamID()
	src.mu.Unlock()

	newSess, err := m.openSession(ctx, userID, workspaceID, chatID, sourceTeamID, true, history, true, &source.RunID)
	if err != nil {
		return ForkResult{}, err
	}
	return ForkResult{Session: newSess, ForkedFrom: &source.RunID}, nil
}

// openSession is the shared session constructor behind Open, Restore and Fork.
// It resolves the destination chat team (enforcing teamID equality when
// enforceTeam), resolves the orchestrator model afresh for the destination
// chat, generates a fresh run_id and orchestrator instance id, seeds
// initialHistory, registers the session and emits run.started. No source
// events, subscribers, instance ids, turn/cancel state or filesystem adapter
// are ever copied.
func (m *Manager) openSession(ctx context.Context, userID, workspaceID, chatID, teamID string, enforceTeam bool, initialHistory []orchestrator.Message, includeForkedFrom bool, forkedFrom *string) (*Session, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	team, err := m.resolver.ResolveTeam(ctx, userID, workspaceID, chatID)
	if err != nil {
		return nil, fmt.Errorf("run: resolve team: %w", err)
	}
	if enforceTeam && team.ID != teamID {
		return nil, fmt.Errorf("%w: chat bound to %s, requested %s", ErrTeamMismatch, team.ID, teamID)
	}
	model, err := m.resolver.ResolveOrchestratorModel(ctx, "", team.Orchestrator)
	if err != nil {
		return nil, fmt.Errorf("run: resolve orchestrator model: %w", err)
	}

	runID := newRunID()
	instanceID := orchestrator.NewInstanceID()
	fs := m.newWorkspaceFS(workspaceID)
	// Provision the canonical workspace layout (root, /wiki, /skills) on
	// the fake filesystem adapter. The vfs api never creates workspace
	// roots implicitly, so without this a fresh workspace fails list /,
	// wiki_ls, skill_list and read /MEMORY.md with ENOENT. Best effort
	// only: the vfs may be down at open time and every Write lazily
	// mkdir -p's its parents, so a provisioning error never fails
	// session open.
	if err := fs.EnsureWorkspace(ctx); err != nil {
		_ = err
	}
	s := newSession(m, m.cfg, runID, userID, workspaceID, chatID, team.ID, model, instanceID, fs, initialHistory)

	m.mu.Lock()
	m.sessions[runID] = s
	m.mu.Unlock()

	payload := map[string]any{
		"workspace_id": workspaceID,
		"team_id":      team.ID,
		"model":        model,
	}
	if includeForkedFrom {
		if forkedFrom != nil {
			payload["forked_from"] = *forkedFrom
		} else {
			payload["forked_from"] = nil
		}
	}
	s.appendEvent(orchestrator.NewEvent(orchestrator.EventRunStarted, nil, payload))
	return s, nil
}

// validation wraps sentinel in a typed validationError carrying the fixed
// HTTP-facing message that the gateway returns verbatim for this failure.
func (m *Manager) validation(sentinel error, message string) error {
	return &validationError{message: message, sentinel: sentinel}
}

// mapOrchestratorContext validates and converts client-held orchestrator
// context into the initial history messages of a restored or forked session.
// The first element must be kind "compacted" with non-blank content and maps
// to a system message; every later element must be kind "assistant" with
// non-blank turn_id and content and maps to an assistant message. turn_id is
// client metadata and is not carried into the resulting message. No user
// message is synthesized. Any deviation returns ErrInvalidContext.
func mapOrchestratorContext(items []OrchestratorContextItem) ([]orchestrator.Message, error) {
	invalid := func() ([]orchestrator.Message, error) {
		return nil, &validationError{message: "invalid orchestrator context", sentinel: ErrInvalidContext}
	}
	if len(items) == 0 {
		return invalid()
	}
	first := items[0]
	if first.Kind != "compacted" || strings.TrimSpace(first.Content) == "" {
		return invalid()
	}
	msgs := make([]orchestrator.Message, 0, len(items))
	msgs = append(msgs, orchestrator.Message{Role: "system", Content: first.Content})
	for _, it := range items[1:] {
		if it.Kind != "assistant" || strings.TrimSpace(it.TurnID) == "" || strings.TrimSpace(it.Content) == "" {
			return invalid()
		}
		msgs = append(msgs, orchestrator.Message{Role: "assistant", Content: it.Content})
	}
	return msgs, nil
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
