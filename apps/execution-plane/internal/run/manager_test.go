package run

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-api/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-api/apps/execution-plane/internal/subagent"
)

const (
	testUserID = "user_1"
	testWSPID  = "wsp_1"
	testChatID = "cht_1"
	testTeamID = "team_test"
	testModel  = "model_test"
)

// fakeProvider is a scripted orchestrator.Provider for session tests: it
// either returns the canned response immediately or blocks until released or
// ctx cancelled (for the cancellation test).
type fakeProvider struct {
	mu      sync.Mutex
	calls   int
	resp    orchestrator.ProviderResponse
	err     error
	block   bool
	called  chan struct{}
	release chan struct{}
}

func newOKProvider() *fakeProvider {
	return &fakeProvider{
		resp: orchestrator.ProviderResponse{
			Message:          orchestrator.AssistantMessage{Role: "assistant", Content: "ok"},
			PromptTokens:     5,
			CompletionTokens: 3,
			Model:            testModel,
		},
		called:  make(chan struct{}, 1),
		release: make(chan struct{}),
	}
}

func newBlockingProvider() *fakeProvider {
	p := newOKProvider()
	p.block = true
	return p
}

func (f *fakeProvider) Chat(ctx context.Context, model string, messages []orchestrator.Message, tools []orchestrator.Tool) (orchestrator.ProviderResponse, error) {
	f.mu.Lock()
	f.calls++
	f.mu.Unlock()
	select {
	case f.called <- struct{}{}:
	default:
	}
	if f.block {
		select {
		case <-ctx.Done():
			return orchestrator.ProviderResponse{}, ctx.Err()
		case <-f.release:
			return f.resp, f.err
		}
	}
	return f.resp, f.err
}

func (f *fakeProvider) CallCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

// waitForCall blocks until at least n provider calls happened or the test
// times out.
func waitForCall(t *testing.T, p *fakeProvider, n int) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if p.CallCount() >= n {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("provider call count = %d, want >= %d", p.CallCount(), n)
}

// fakeResolver is a scripted orchestrator.TeamResolver for session tests.
type fakeResolver struct {
	team    orchestrator.TeamDefinition
	model   string
	teamErr error
}

func (r *fakeResolver) ResolveTeam(context.Context, string, string, string) (orchestrator.TeamDefinition, error) {
	return r.team, r.teamErr
}

func (r *fakeResolver) ResolveOrchestratorModel(context.Context, string, orchestrator.AgentDefinition) (string, error) {
	return r.model, nil
}

func (r *fakeResolver) ResolveMemberModel(context.Context, orchestrator.AgentDefinition, string) (string, error) {
	return r.model, nil
}

func testTeam() orchestrator.TeamDefinition {
	return orchestrator.TeamDefinition{
		ID:   testTeamID,
		Name: "Test team",
		Orchestrator: orchestrator.AgentDefinition{
			ID:   "agt_o",
			Name: "orchestrator",
			Mode: orchestrator.ModePrimary,
		},
	}
}

// newTestManager wires a Manager on a fake resolver and the given provider.
func newTestManager(t *testing.T, p orchestrator.Provider, cfg Config) (*Manager, *fakeResolver) {
	t.Helper()
	resolver := &fakeResolver{team: testTeam(), model: testModel}
	rt := orchestrator.NewRuntime(resolver, p, subagent.Config{SubagentDepth: 1})
	mgr := NewManager(rt, resolver, cfg)
	t.Cleanup(func() {
		for _, s := range mgr.List(testWSPID, testChatID) {
			_ = s.Close()
		}
	})
	return mgr, resolver
}

func openTestRun(t *testing.T, mgr *Manager) *Session {
	t.Helper()
	sess, err := mgr.Open(context.Background(), testUserID, testWSPID, testChatID, testTeamID)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	return sess
}

// waitForEventType polls Replay until an event of typ appears.
func waitForEventType(t *testing.T, s *Session, typ string) orchestrator.Event {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		for _, e := range s.Replay(0) {
			if e.Type == typ {
				return e
			}
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("event %q never appeared in the session buffer", typ)
	return orchestrator.Event{}
}

func TestOpenEmitsRunStarted(t *testing.T) {
	t.Parallel()

	mgr, _ := newTestManager(t, newOKProvider(), DefaultConfig())
	sess := openTestRun(t, mgr)

	if got := sess.State(); got != stateActive {
		t.Errorf("State() = %q, want active", got)
	}
	if !strings.HasPrefix(sess.RunID(), "run_") {
		t.Errorf("RunID() = %q, want run_ prefix", sess.RunID())
	}
	if sess.UserID() != testUserID || sess.WorkspaceID() != testWSPID || sess.ChatID() != testChatID || sess.TeamID() != testTeamID {
		t.Errorf("session identity mismatch: %+v", sess.Status())
	}

	evs := sess.Replay(0)
	if len(evs) != 1 {
		t.Fatalf("Replay(0) length = %d, want 1 (only run.started before any input)", len(evs))
	}
	e := evs[0]
	if e.Type != orchestrator.EventRunStarted {
		t.Errorf("first event type = %q, want run.started", e.Type)
	}
	if e.Seq != 1 {
		t.Errorf("first event seq = %d, want 1", e.Seq)
	}
	if e.V != 1 {
		t.Errorf("first event v = %d, want 1", e.V)
	}
	if e.RunID != sess.RunID() {
		t.Errorf("event run_id = %q, want %q", e.RunID, sess.RunID())
	}
	if e.Agent != nil {
		t.Errorf("run.started agent = %+v, want nil", e.Agent)
	}
	if want := map[string]string{"workspace_id": testWSPID, "team_id": testTeamID, "model": testModel}; !payloadHas(e.Payload, want) {
		t.Errorf("run.started payload = %+v, want %+v", e.Payload, want)
	}

	st := sess.Status()
	if st.State != stateActive || st.LastSeq != 1 {
		t.Errorf("Status() = %+v, want state active and last_seq 1", st)
	}
}

func payloadHas(payload map[string]any, want map[string]string) bool {
	for k, v := range want {
		if payload[k] != v {
			return false
		}
	}
	return true
}

func TestOpenRejectsTeamMismatch(t *testing.T) {
	t.Parallel()

	mgr, resolver := newTestManager(t, newOKProvider(), DefaultConfig())
	resolver.team = testTeam()
	resolver.team.ID = "team_other"

	sess, err := mgr.Open(context.Background(), testUserID, testWSPID, testChatID, testTeamID)
	if sess != nil {
		t.Errorf("Open() session = %+v, want nil on team mismatch", sess)
	}
	if !errors.Is(err, ErrTeamMismatch) {
		t.Errorf("Open() error = %v, want ErrTeamMismatch", err)
	}
}

func TestOpenRejectsMissingChat(t *testing.T) {
	t.Parallel()

	mgr, resolver := newTestManager(t, newOKProvider(), DefaultConfig())
	resolver.teamErr = orchestrator.ErrChatNotFound

	sess, err := mgr.Open(context.Background(), testUserID, testWSPID, testChatID, testTeamID)
	if sess != nil {
		t.Errorf("Open() session = %+v, want nil", sess)
	}
	if !errors.Is(err, orchestrator.ErrChatNotFound) {
		t.Errorf("Open() error = %v, want ErrChatNotFound", err)
	}
}

func TestManagerGetListDelete(t *testing.T) {
	t.Parallel()

	mgr, _ := newTestManager(t, newOKProvider(), DefaultConfig())

	sessA := openTestRun(t, mgr)
	time.Sleep(2 * time.Millisecond) // ensure distinct createdAt
	sessB := openTestRun(t, mgr)

	if got, ok := mgr.Get(sessA.RunID()); !ok || got != sessA {
		t.Errorf("Get(%q) = (%v, %v), want session A", sessA.RunID(), got, ok)
	}
	if _, ok := mgr.Get("run_nonexistent"); ok {
		t.Errorf("Get(nonexistent) ok = true, want false")
	}

	list := mgr.List(testWSPID, testChatID)
	if len(list) != 2 {
		t.Fatalf("List() length = %d, want 2", len(list))
	}
	if list[0] != sessB || list[1] != sessA {
		t.Errorf("List() order = [%s, %s], want newest first [B, A]", list[0].RunID(), list[1].RunID())
	}

	if err := sessA.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	if _, ok := mgr.Get(sessA.RunID()); ok {
		t.Errorf("Get after Close ok = true, want false")
	}

	list = mgr.List(testWSPID, testChatID)
	if len(list) != 1 || list[0] != sessB {
		t.Errorf("List after Close = %d sessions, want only B", len(list))
	}

	if !mgr.Delete(sessB.RunID()) {
		t.Errorf("Delete(%q) = false, want true", sessB.RunID())
	}
	if mgr.Delete(sessB.RunID()) {
		t.Errorf("second Delete(%q) = true, want false", sessB.RunID())
	}
	if _, ok := mgr.Get(sessB.RunID()); ok {
		t.Errorf("Get after Delete ok = true, want false")
	}
}
