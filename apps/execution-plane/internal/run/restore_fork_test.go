package run

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-api/apps/execution-plane/internal/orchestrator"
)

// recProvider is a scripted provider for restore/fork tests: it records the
// messages of every Chat call and can block calls after a threshold.
type recProvider struct {
	mu         sync.Mutex
	calls      int
	blockAfter int // block once calls > blockAfter (0 = never)
	release    chan struct{}
	resp       orchestrator.ProviderResponse
	messages   [][]orchestrator.Message
}

func newRecProvider() *recProvider {
	return &recProvider{
		resp: orchestrator.ProviderResponse{
			Message:          orchestrator.AssistantMessage{Role: "assistant", Content: "ok"},
			PromptTokens:     5,
			CompletionTokens: 3,
			Model:            testModel,
		},
		release: make(chan struct{}),
	}
}

func (p *recProvider) Chat(ctx context.Context, model string, messages []orchestrator.Message, tools []orchestrator.Tool) (orchestrator.ProviderResponse, error) {
	p.mu.Lock()
	p.calls++
	n := p.calls
	p.messages = append(p.messages, append([]orchestrator.Message(nil), messages...))
	block := p.blockAfter > 0 && n > p.blockAfter
	p.mu.Unlock()
	if block {
		select {
		case <-ctx.Done():
			return orchestrator.ProviderResponse{}, ctx.Err()
		case <-p.release:
		}
	}
	return p.resp, nil
}

func (p *recProvider) CallCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.calls
}

func (p *recProvider) Messages(call int) []orchestrator.Message {
	p.mu.Lock()
	defer p.mu.Unlock()
	if call < 0 || call >= len(p.messages) {
		return nil
	}
	return p.messages[call]
}

func waitCalls(t *testing.T, p *recProvider, n int) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if p.CallCount() >= n {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("provider calls = %d, want >= %d", p.CallCount(), n)
}

func firstEventOfType(t *testing.T, s *Session, typ string) orchestrator.Event {
	t.Helper()
	for _, e := range s.Replay(0) {
		if e.Type == typ {
			return e
		}
	}
	t.Fatalf("event %q not found", typ)
	return orchestrator.Event{}
}

func TestRestoreSeedsCompactedOrchestratorHistory(t *testing.T) {
	t.Parallel()
	p := newRecProvider()
	mgr, _ := newTestManager(t, p, DefaultConfig())

	items := []OrchestratorContextItem{
		{Kind: "compacted", Content: "compact summary"},
		{Kind: "assistant", TurnID: "turn_01", Content: "first answer"},
	}
	sess, err := mgr.Restore(context.Background(), testUserID, testWSPID, testChatID, testTeamID, items)
	if err != nil {
		t.Fatalf("Restore() error = %v", err)
	}
	if err := sess.Input(context.Background(), "new question"); err != nil {
		t.Fatalf("Input() error = %v", err)
	}
	waitForEventType(t, sess, orchestrator.EventRunTurnCompleted)

	msgs := p.Messages(0)
	if len(msgs) < 4 {
		t.Fatalf("Messages(0) length = %d, want >= 4", len(msgs))
	}
	if msgs[0].Role != "system" {
		t.Errorf("Messages(0)[0].Role = %q, want system (orchestrator prompt)", msgs[0].Role)
	}
	if msgs[1].Role != "system" || msgs[1].Content != "compact summary" {
		t.Errorf("Messages(0)[1] = %+v, want system 'compact summary'", msgs[1])
	}
	if msgs[2].Role != "assistant" || msgs[2].Content != "first answer" {
		t.Errorf("Messages(0)[2] = %+v, want assistant 'first answer'", msgs[2])
	}
	last := msgs[len(msgs)-1]
	if last.Role != "user" || last.Content != "new question" {
		t.Errorf("Messages(0) last = %+v, want user 'new question'", last)
	}
	for i, m := range msgs[1 : len(msgs)-1] {
		if m.Role == "user" {
			t.Errorf("Messages(0)[%d] Role = user, want no synthetic user in seeded context", i+1)
		}
	}
}

func TestRestoreRunStartedHasNoForkLineage(t *testing.T) {
	t.Parallel()
	mgr, _ := newTestManager(t, newRecProvider(), DefaultConfig())
	items := []OrchestratorContextItem{{Kind: "compacted", Content: "ctx"}}
	sess, err := mgr.Restore(context.Background(), testUserID, testWSPID, testChatID, testTeamID, items)
	if err != nil {
		t.Fatalf("Restore() error = %v", err)
	}
	evs := sess.Replay(0)
	if len(evs) == 0 {
		t.Fatal("no events after restore")
	}
	e := evs[0]
	if e.Type != orchestrator.EventRunStarted || e.Seq != 1 {
		t.Fatalf("first event = %+v, want run.started seq 1", e)
	}
	if _, ok := e.Payload["forked_from"]; ok {
		t.Errorf("run.started payload has forked_from = %v, want absent", e.Payload["forked_from"])
	}
}

func TestRestoreRejectsInvalidContext(t *testing.T) {
	t.Parallel()
	mgr, _ := newTestManager(t, newRecProvider(), DefaultConfig())
	tests := []struct {
		name  string
		items []OrchestratorContextItem
	}{
		{"empty", nil},
		{"assistant first", []OrchestratorContextItem{{Kind: "assistant", TurnID: "turn_1", Content: "x"}}},
		{"blank compacted", []OrchestratorContextItem{{Kind: "compacted", Content: "  "}}},
		{"user kind", []OrchestratorContextItem{{Kind: "compacted", Content: "c"}, {Kind: "user", Content: "x"}}},
		{"missing turn_id", []OrchestratorContextItem{{Kind: "compacted", Content: "c"}, {Kind: "assistant", Content: "x"}}},
		{"blank assistant content", []OrchestratorContextItem{{Kind: "compacted", Content: "c"}, {Kind: "assistant", TurnID: "turn_1", Content: " "}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sess, err := mgr.Restore(context.Background(), testUserID, testWSPID, testChatID, testTeamID, tt.items)
			if sess != nil {
				t.Errorf("Restore() session = %+v, want nil", sess)
			}
			if !errors.Is(err, ErrInvalidContext) {
				t.Errorf("Restore() error = %v, want ErrInvalidContext", err)
			}
		})
	}
}

func TestForkRunIDDefaultsToLastCompletedTurn(t *testing.T) {
	t.Parallel()
	p := newRecProvider()
	p.blockAfter = 1
	mgr, _ := newTestManager(t, p, DefaultConfig())
	src := openTestRun(t, mgr)

	if err := src.Input(context.Background(), "turn one"); err != nil {
		t.Fatalf("Input(turn one) error = %v", err)
	}
	waitForEventType(t, src, orchestrator.EventRunTurnCompleted)

	if err := src.Input(context.Background(), "turn two"); err != nil {
		t.Fatalf("Input(turn two) error = %v", err)
	}
	waitCalls(t, p, 2)

	res, err := mgr.Fork(context.Background(), testUserID, testWSPID, testChatID, ForkSource{Type: "run_id", RunID: src.RunID()})
	if err != nil {
		t.Fatalf("Fork() error = %v", err)
	}
	if res.ForkedFrom == nil || *res.ForkedFrom != src.RunID() {
		t.Errorf("ForkedFrom = %v, want %q", res.ForkedFrom, src.RunID())
	}
	h := res.Session.history
	if len(h) != 2 {
		t.Fatalf("fork history length = %d, want 2", len(h))
	}
	if h[0].Role != "user" || h[0].Content != "turn one" {
		t.Errorf("history[0] = %+v, want user 'turn one'", h[0])
	}
	if h[1].Role != "assistant" || h[1].Content != "ok" {
		t.Errorf("history[1] = %+v, want assistant 'ok'", h[1])
	}
}

func TestForkRunIDAtEvent(t *testing.T) {
	t.Parallel()
	mgr, _ := newTestManager(t, newRecProvider(), DefaultConfig())
	src := openTestRun(t, mgr)

	if err := src.Input(context.Background(), "turn one"); err != nil {
		t.Fatalf("Input() error = %v", err)
	}
	waitForEventType(t, src, orchestrator.EventRunTurnCompleted)

	cases := []struct {
		name    string
		typ     string
		wantLen int
	}{
		{"run.started", orchestrator.EventRunStarted, 0},
		{"run.turn.started", orchestrator.EventRunTurnStarted, 1},
		{"agent.text.delta", orchestrator.EventAgentTextDelta, 1},
		{"run.turn.completed", orchestrator.EventRunTurnCompleted, 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ev := firstEventOfType(t, src, tc.typ)
			res, err := mgr.Fork(context.Background(), testUserID, testWSPID, testChatID, ForkSource{Type: "run_id", RunID: src.RunID(), EventID: ev.ID})
			if err != nil {
				t.Fatalf("Fork(%s) error = %v", tc.name, err)
			}
			h := res.Session.history
			if len(h) != tc.wantLen {
				t.Fatalf("Fork(%s) history length = %d, want %d", tc.name, len(h), tc.wantLen)
			}
			if tc.wantLen >= 1 && h[0].Role != "user" {
				t.Errorf("Fork(%s) history[0].Role = %q, want user", tc.name, h[0].Role)
			}
			if tc.wantLen >= 2 && h[1].Role != "assistant" {
				t.Errorf("Fork(%s) history[1].Role = %q, want assistant", tc.name, h[1].Role)
			}
		})
	}
}

func TestForkRunIDFromDeadSessionFails(t *testing.T) {
	t.Parallel()
	mgr, _ := newTestManager(t, newRecProvider(), DefaultConfig())
	src := openTestRun(t, mgr)
	if err := src.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	_, err := mgr.Fork(context.Background(), testUserID, testWSPID, testChatID, ForkSource{Type: "run_id", RunID: src.RunID()})
	if !errors.Is(err, ErrForkSourceUnavailable) {
		t.Errorf("Fork() error = %v, want ErrForkSourceUnavailable", err)
	}
}

func TestForkRejectsUnknownOrForeignEvent(t *testing.T) {
	t.Parallel()
	mgr, _ := newTestManager(t, newRecProvider(), DefaultConfig())
	srcA := openTestRun(t, mgr)
	srcB := openTestRun(t, mgr)

	_, err := mgr.Fork(context.Background(), testUserID, testWSPID, testChatID, ForkSource{Type: "run_id", RunID: srcA.RunID(), EventID: "evt_nonexistent"})
	if !errors.Is(err, ErrEventNotFound) {
		t.Errorf("Fork(unknown event) error = %v, want ErrEventNotFound", err)
	}
	foreign := firstEventOfType(t, srcB, orchestrator.EventRunStarted)
	_, err = mgr.Fork(context.Background(), testUserID, testWSPID, testChatID, ForkSource{Type: "run_id", RunID: srcA.RunID(), EventID: foreign.ID})
	if !errors.Is(err, ErrEventNotFound) {
		t.Errorf("Fork(foreign event) error = %v, want ErrEventNotFound", err)
	}
}

func TestForkContextMarksDivergence(t *testing.T) {
	t.Parallel()
	mgr, _ := newTestManager(t, newRecProvider(), DefaultConfig())
	res, err := mgr.Fork(context.Background(), testUserID, testWSPID, testChatID, ForkSource{Type: "context", OrchestratorContext: []OrchestratorContextItem{{Kind: "compacted", Content: "ctx"}}})
	if err != nil {
		t.Fatalf("Fork(context) error = %v", err)
	}
	if res.ForkedFrom != nil {
		t.Errorf("ForkedFrom = %v, want nil", res.ForkedFrom)
	}
	evs := res.Session.Replay(0)
	if len(evs) == 0 {
		t.Fatal("no events after context fork")
	}
	e := evs[0]
	if e.Type != orchestrator.EventRunStarted {
		t.Fatalf("first event = %+v, want run.started", e)
	}
	if v, ok := e.Payload["forked_from"]; !ok || v != nil {
		t.Errorf("run.started payload forked_from = %v (present=%v), want nil", v, ok)
	}
	if len(res.Session.history) != 1 || res.Session.history[0].Role != "system" || res.Session.history[0].Content != "ctx" {
		t.Errorf("fork history = %+v, want [system ctx]", res.Session.history)
	}
}

func TestForkRejectsForeignOwnedSource(t *testing.T) {
	t.Parallel()
	mgr, _ := newTestManager(t, newRecProvider(), DefaultConfig())
	src := openTestRun(t, mgr)
	_, err := mgr.Fork(context.Background(), "user_other", testWSPID, testChatID, ForkSource{Type: "run_id", RunID: src.RunID()})
	if !errors.Is(err, ErrRunNotFound) {
		t.Errorf("Fork() error = %v, want ErrRunNotFound", err)
	}
}

func TestForkRejectsCrossWorkspaceSource(t *testing.T) {
	t.Parallel()
	mgr, _ := newTestManager(t, newRecProvider(), DefaultConfig())
	src := openTestRun(t, mgr)
	_, err := mgr.Fork(context.Background(), testUserID, "wsp_other", testChatID, ForkSource{Type: "run_id", RunID: src.RunID()})
	if !errors.Is(err, ErrWorkspaceMismatch) {
		t.Errorf("Fork() error = %v, want ErrWorkspaceMismatch", err)
	}
}
