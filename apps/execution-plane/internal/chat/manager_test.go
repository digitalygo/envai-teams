package chat

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/chatcontext"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
)

type fakeParentLiveness struct {
	mu      sync.Mutex
	active  map[string]bool
	err     error
	missing bool
	checks  int
}

func newFakeParentLiveness() *fakeParentLiveness {
	return &fakeParentLiveness{active: map[string]bool{}}
}

func (f *fakeParentLiveness) CheckChatParents(_ context.Context, targets []auth.ChatTarget) (map[string]bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.checks++
	if f.err != nil {
		return nil, f.err
	}
	if f.missing {
		return map[string]bool{}, nil
	}
	active := make(map[string]bool, len(targets))
	for _, target := range targets {
		value, exists := f.active[target.ChatID]
		active[target.ChatID] = !exists || value
	}
	return active, nil
}

func (f *fakeParentLiveness) setActive(chatID string, active bool) {
	f.mu.Lock()
	f.active[chatID] = active
	f.mu.Unlock()
}

func (f *fakeParentLiveness) setError(err error) {
	f.mu.Lock()
	f.err = err
	f.mu.Unlock()
}

func (f *fakeParentLiveness) setMissing(missing bool) {
	f.mu.Lock()
	f.missing = missing
	f.mu.Unlock()
}

func (f *fakeParentLiveness) checkCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.checks
}

type cutAfterInitialLiveness struct {
	mu     sync.Mutex
	checks int
}

func (l *cutAfterInitialLiveness) CheckChatParents(_ context.Context, targets []auth.ChatTarget) (map[string]bool, error) {
	active := make(map[string]bool, len(targets))
	if len(targets) == 0 {
		return active, nil
	}
	l.mu.Lock()
	l.checks++
	live := l.checks == 1
	l.mu.Unlock()
	for _, target := range targets {
		active[target.ChatID] = live
	}
	return active, nil
}

func newObservedManager(t *testing.T, provider orchestrator.Provider, cfg Config, liveness *fakeParentLiveness, interval time.Duration) *Manager {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	cfg.ParentLiveness = liveness
	cfg.LifecycleContext = ctx
	cfg.ParentCheckInterval = interval
	resolver := &fakeResolver{team: testTeam(), model: testModel}
	manager := NewManager(orchestrator.NewRuntime(resolver, provider, subagent.Config{SubagentDepth: 1}), resolver, cfg)
	t.Cleanup(func() {
		manager.Close()
		cancel()
	})
	return manager
}

func TestGetOrCreateFailsClosedOnParentLivenessErrors(t *testing.T) {
	for _, test := range []struct {
		name  string
		setup func(*fakeParentLiveness)
	}{
		{name: "database error", setup: func(liveness *fakeParentLiveness) { liveness.setError(errors.New("database unavailable")) }},
		{name: "incomplete status", setup: func(liveness *fakeParentLiveness) { liveness.setMissing(true) }},
	} {
		t.Run(test.name, func(t *testing.T) {
			liveness := newFakeParentLiveness()
			test.setup(liveness)
			manager := newObservedManager(t, newOKProvider(), Config{}, liveness, 10*time.Millisecond)
			if conversation, err := manager.GetOrCreate(context.Background(), testProjectID, testWSPID, testChatID); err == nil || conversation != nil {
				t.Fatalf("GetOrCreate() = %v, %v, want fail-closed error", conversation, err)
			}
			if _, cached := manager.Get(testChatID); cached {
				t.Fatal("chat was cached after a failed parent liveness check")
			}
		})
	}
}

func TestGetOrCreateRejectsParentCutBeforeCachingHydratedContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	liveness := &cutAfterInitialLiveness{}
	resolver := &fakeResolver{team: testTeam(), model: testModel}
	store := newFakeContextStore()
	store.rows[contextScopeKey(testProjectID, testWSPID, testChatID)] = chatcontext.Row{Found: true, Context: []byte(`[{"role":"user","content":"private history"}]`)}
	manager := NewManager(orchestrator.NewRuntime(resolver, newOKProvider(), subagent.Config{SubagentDepth: 1}), resolver, Config{ContextStore: store, ParentLiveness: liveness, LifecycleContext: ctx})
	t.Cleanup(func() {
		manager.Close()
		cancel()
	})
	conversation, err := manager.GetOrCreate(context.Background(), testProjectID, testWSPID, testChatID)
	if conversation != nil || !errors.Is(err, ErrChatNotFound) {
		t.Fatalf("GetOrCreate() = %v, %v, want parent cut", conversation, err)
	}
	if _, cached := manager.Get(testChatID); cached {
		t.Fatal("chat was cached after the final parent check failed")
	}
}

func TestParentObserverStopsOnManagerClose(t *testing.T) {
	liveness := newFakeParentLiveness()
	manager := newObservedManager(t, newOKProvider(), Config{}, liveness, 10*time.Millisecond)
	getTestChat(t, manager)
	deadline := time.Now().Add(time.Second)
	for liveness.checkCount() < 4 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if liveness.checkCount() < 4 {
		t.Fatal("parent observer did not poll cached chats")
	}
	manager.Close()
	checksAfterClose := liveness.checkCount()
	time.Sleep(40 * time.Millisecond)
	if got := liveness.checkCount(); got != checksAfterClose {
		t.Fatalf("parent observer checks after Close() = %d, want %d", got, checksAfterClose)
	}
}

// TestGetOrCreateCreatesOnce verifies the manager keys chats by chat_id and
// GetOrCreate returns the same instance on repeated calls (single creation).
func TestGetOrCreateCreatesOnce(t *testing.T) {
	t.Parallel()

	mgr, _ := newTestManager(t, newOKProvider(), DefaultConfig())
	c1 := getTestChat(t, mgr)
	c2 := getTestChat(t, mgr)

	if c1 != c2 {
		t.Fatal("GetOrCreate() returned distinct instances for the same chat")
	}
	if got, ok := mgr.Get(testChatID); !ok || got != c1 {
		t.Errorf("Get(%q) = (%v, %v), want the created chat", testChatID, got, ok)
	}
	if _, ok := mgr.Get("cht_nonexistent"); ok {
		t.Error("Get(nonexistent) ok = true, want false")
	}
}

// TestGetOrCreateIdentity verifies the chat identity: user, workspace, chat
// and team bound at creation, and the orchestrator model resolved afresh.
func TestGetOrCreateIdentity(t *testing.T) {
	t.Parallel()

	mgr, _ := newTestManager(t, newOKProvider(), DefaultConfig())
	c := getTestChat(t, mgr)

	if c.ChatID() != testChatID || c.ProjectID() != testProjectID || c.WorkspaceID() != testWSPID || c.TeamID() != testTeamID {
		t.Errorf("chat identity mismatch: chat=%s user=%s wsp=%s team=%s",
			c.ChatID(), c.ProjectID(), c.WorkspaceID(), c.TeamID())
	}
	// The chat resolves the orchestrator model at creation.
	if c.model != testModel {
		t.Errorf("chat model = %q, want %q", c.model, testModel)
	}
	// A new chat has no events and no history until the first turn.
	if evs := c.Replay(0); len(evs) != 0 {
		t.Fatalf("new chat Replay(0) length = %d, want 0 (no run.started in the chat model)", len(evs))
	}
	c.mu.Lock()
	historyLen := len(c.history)
	c.mu.Unlock()
	if historyLen != 0 {
		t.Errorf("new chat history length = %d, want 0", historyLen)
	}
}

// TestGetOrCreateMissingChatFailsClosed verifies a chat whose team cannot be
// resolved (missing or foreign) surfaces ErrChatNotFound through the
// resolver and never registers a Chat.
func TestGetOrCreateMissingChatFailsClosed(t *testing.T) {
	t.Parallel()

	mgr, resolver := newTestManager(t, newOKProvider(), DefaultConfig())
	resolver.teamErr = orchestrator.ErrChatNotFound

	c, err := mgr.GetOrCreate(context.Background(), testProjectID, testWSPID, "cht_ghost")
	if c != nil {
		t.Errorf("GetOrCreate() chat = %+v, want nil", c)
	}
	if !errors.Is(err, ErrChatNotFound) && !errors.Is(err, orchestrator.ErrChatNotFound) {
		t.Errorf("GetOrCreate() error = %v, want ErrChatNotFound", err)
	}
	if _, ok := mgr.Get("cht_ghost"); ok {
		t.Error("failed GetOrCreate registered a chat")
	}
}

// TestGetOrCreateConcurrentSingleFlight hammers GetOrCreate for the same
// chat from many goroutines: exactly the same instance is handed out and no
// creation is lost.
func TestGetOrCreateConcurrentSingleFlight(t *testing.T) {
	t.Parallel()

	mgr, _ := newTestManager(t, newOKProvider(), DefaultConfig())

	const n = 32
	chats := make([]*Chat, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			chats[i], errs[i] = mgr.GetOrCreate(context.Background(), testProjectID, testWSPID, testChatID)
		}(i)
	}
	wg.Wait()

	for i := 1; i < n; i++ {
		if errs[i] != nil {
			t.Fatalf("GetOrCreate[%d] error = %v", i, errs[i])
		}
		if chats[i] != chats[0] {
			t.Errorf("GetOrCreate[%d] returned a different instance", i)
		}
	}
}

// waitForNthTerminal polls until the nth terminal event (completed, cancelled
// or failed) is buffered and returns it, in emission order.
func waitForNthTerminal(t *testing.T, c *Chat, n int) orchestrator.Event {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		count := 0
		for _, e := range c.Replay(0) {
			if e.Type == orchestrator.EventTurnCompleted || e.Type == orchestrator.EventTurnCancelled || e.Type == orchestrator.EventTurnFailed {
				count++
				if count == n {
					return e
				}
			}
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("terminal event #%d never appeared in the chat buffer", n)
	return orchestrator.Event{}
}

// TestSequentialTurnsShareHistory verifies the core turn model: two
// sequential turns of the same chat share the conversation history (the
// second turn's provider call carries the first turn's exchange) and the
// event sequence numbers stay monotonic and continuous across both turns.
func TestSequentialTurnsShareHistory(t *testing.T) {
	t.Parallel()

	mgr, _ := newTestManager(t, newOKProvider(), DefaultConfig())
	c := getTestChat(t, mgr)

	if err := c.StartTurn(testAuthContext(), "Prima domanda"); err != nil {
		t.Fatalf("StartTurn(1) error = %v", err)
	}
	waitForEventType(t, c, orchestrator.EventTurnCompleted)
	waitState(t, c, false)

	if err := c.StartTurn(testAuthContext(), "Seconda domanda"); err != nil {
		t.Fatalf("StartTurn(2) error = %v", err)
	}
	done2 := waitForNthTerminal(t, c, 2)

	// Monotonic, continuous sequence across turns: no run.started prefix, so
	// the first event of the chat is the first turn.started.
	evs := c.Replay(0)
	for i := 1; i < len(evs); i++ {
		if evs[i].Seq <= evs[i-1].Seq {
			t.Fatalf("seq not monotonic: %d after %d", evs[i].Seq, evs[i-1].Seq)
		}
	}
	if evs[0].Type != orchestrator.EventTurnStarted {
		t.Errorf("first buffered event = %q, want turn.started (no run.started)", evs[0].Type)
	}
	if len(evs) != 12 {
		t.Errorf("buffered event count = %d, want 12", len(evs))
	}
	if done2.Seq != 12 {
		t.Errorf("second terminal seq = %d, want 12", done2.Seq)
	}

	// The second turn's request must include the whole history: system
	// prompt + both user messages + the first assistant answer.
	c.mu.Lock()
	historyLen := len(c.history)
	c.mu.Unlock()
	if historyLen != 4 {
		t.Fatalf("history length = %d, want 4 (user, assistant, user, assistant)", historyLen)
	}
	if c.history[0].Role != "user" || c.history[0].Content != "Prima domanda" {
		t.Errorf("history[0] = %+v, want user 'Prima domanda'", c.history[0])
	}
	if c.history[1].Role != "assistant" || c.history[1].Content != "ok" {
		t.Errorf("history[1] = %+v, want assistant 'ok'", c.history[1])
	}
	if c.history[2].Role != "user" || c.history[2].Content != "Seconda domanda" {
		t.Errorf("history[2] = %+v, want user 'Seconda domanda'", c.history[2])
	}
	if c.history[3].Role != "assistant" || c.history[3].Content != "ok" {
		t.Errorf("history[3] = %+v, want assistant 'ok'", c.history[3])
	}

	// Turn ids differ per turn and are cmpl_ shaped; the envelope turn_id of
	// the second terminal matches the second turn.
	done1 := waitForNthTerminal(t, c, 1)
	if done1.TurnID == nil || done2.TurnID == nil || *done1.TurnID == *done2.TurnID {
		t.Fatalf("terminal turn ids = %v and %v, want distinct cmpl_ ids", done1.TurnID, done2.TurnID)
	}
	if !strings.HasPrefix(*done2.TurnID, "cmpl_") {
		t.Errorf("turn_id = %q, want cmpl_ prefix (the orchestrator completion id)", *done2.TurnID)
	}
	// No generated execution id exists anywhere: no run_ or turn_ prefix ids.
	if got := c.TurnID(); got != *done2.TurnID {
		t.Errorf("TurnID() = %q, want the last turn id %q", got, *done2.TurnID)
	}
}

// TestStartTurnRejectsConcurrentTurn verifies a message arriving while a
// turn is active is rejected with ErrTurnInProgress (409 contract) and the
// active turn completes unaffected.
func TestStartTurnRejectsConcurrentTurn(t *testing.T) {
	t.Parallel()

	provider := newBlockingProvider()
	mgr, _ := newTestManager(t, provider, DefaultConfig())
	c := getTestChat(t, mgr)

	if err := c.StartTurn(testAuthContext(), "Vai"); err != nil {
		t.Fatalf("first StartTurn() error = %v", err)
	}
	waitForCall(t, provider, 1)

	if err := c.StartTurn(testAuthContext(), "Di nuovo"); !errors.Is(err, ErrTurnInProgress) {
		t.Errorf("second StartTurn() error = %v, want ErrTurnInProgress", err)
	}

	// Release the provider: the active turn completes, exactly one terminal.
	close(provider.release)
	waitForEventType(t, c, orchestrator.EventTurnCompleted)
	waitState(t, c, false)
	terminalCount := 0
	for _, e := range c.Replay(0) {
		if e.Type == orchestrator.EventTurnCompleted || e.Type == orchestrator.EventTurnCancelled || e.Type == orchestrator.EventTurnFailed {
			terminalCount++
		}
	}
	if terminalCount != 1 {
		t.Errorf("terminal event count = %d, want exactly 1", terminalCount)
	}
}

// TestStartTurnRejectsBlankMessage verifies blank messages answer
// ErrInvalidMessage.
func TestStartTurnRejectsBlankMessage(t *testing.T) {
	t.Parallel()

	mgr, _ := newTestManager(t, newOKProvider(), DefaultConfig())
	c := getTestChat(t, mgr)

	if err := c.StartTurn(testAuthContext(), "   "); !errors.Is(err, ErrInvalidMessage) {
		t.Errorf("StartTurn(blank) error = %v, want ErrInvalidMessage", err)
	}
	// The rejected message never entered the history.
	c.mu.Lock()
	historyLen := len(c.history)
	c.mu.Unlock()
	if historyLen != 0 {
		t.Errorf("history length after blank message = %d, want 0", historyLen)
	}
}

// waitState polls the turn-in-progress flag until it equals want.
func waitState(t *testing.T, c *Chat, want bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if c.TurnInProgress() == want {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("TurnInProgress() stayed %v, want %v", !want, want)
}

// TestTurnIDPersistence verifies TurnID stays readable after the turn ends
// so the gateway can answer 202 {"turn_id": ...} race-free.
func TestTurnIDPersistence(t *testing.T) {
	t.Parallel()

	mgr, _ := newTestManager(t, newOKProvider(), DefaultConfig())
	c := getTestChat(t, mgr)

	if err := c.StartTurn(testAuthContext(), "Ciao"); err != nil {
		t.Fatalf("StartTurn() error = %v", err)
	}
	done := waitForEventType(t, c, orchestrator.EventTurnCompleted)
	waitState(t, c, false)

	if got := c.TurnID(); got == "" || got != *done.TurnID {
		t.Errorf("TurnID() = %q after completion, want %q (last turn id preserved)", got, *done.TurnID)
	}
}
