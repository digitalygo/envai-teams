package orchestrator

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/sprites"
)

// sessionCapableExecutor is a CodeExecutor that also implements
// SessionCodeExecutor: StartSession hands out scripted fakeCodeSession
// values (reporting the given powered-on ms) and records every session
// opened; Exec records calls on the shared executor, which is the fallback
// path when StartSession errors.
type sessionCapableExecutor struct {
	mu         sync.Mutex
	shared     *fakeCodeExecutor
	startErr   error
	poweredMS  int64
	sessions   []*fakeCodeSession
	startCalls int
	orderLog   *billingOrderLog
	startCtxs  []context.Context
	closeErr   error
	closeHangs bool
}

func newSessionCapableExecutor(res sprites.ExecResult, poweredMS int64) *sessionCapableExecutor {
	return &sessionCapableExecutor{shared: &fakeCodeExecutor{res: res}, poweredMS: poweredMS}
}

func (e *sessionCapableExecutor) Exec(ctx context.Context, req sprites.ExecRequest) (sprites.ExecResult, error) {
	return e.shared.Exec(ctx, req)
}

func (e *sessionCapableExecutor) StartSession(ctx context.Context) (CodeSession, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.startCalls++
	e.startCtxs = append(e.startCtxs, ctx)
	if e.orderLog != nil {
		e.orderLog.add("start")
	}
	if e.startErr != nil {
		return nil, e.startErr
	}
	s := &fakeCodeSession{res: e.shared.res, poweredMS: e.poweredMS, closeErr: e.closeErr, closeHangs: e.closeHangs}
	e.sessions = append(e.sessions, s)
	return s, nil
}

func (e *sessionCapableExecutor) StartCtxs() []context.Context {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]context.Context(nil), e.startCtxs...)
}

func (e *sessionCapableExecutor) StartCalls() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.startCalls
}

func (e *sessionCapableExecutor) setStartErr(err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.startErr = err
}

// SharedReqs returns the ExecRequests recorded on the shared executor.
func (e *sessionCapableExecutor) SharedReqs() []sprites.ExecRequest {
	return e.shared.Reqs()
}

// Sessions returns the sessions handed out so far.
func (e *sessionCapableExecutor) Sessions() []*fakeCodeSession {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]*fakeCodeSession(nil), e.sessions...)
}

// fakeCodeSession is a scripted CodeSession recording every ExecRequest and
// the Close invocations, reporting a fixed powered-on ms for billing.
type fakeCodeSession struct {
	mu            sync.Mutex
	res           sprites.ExecResult
	poweredMS     int64
	execs         []sprites.ExecRequest
	closed        int
	closeErr      error
	closeHangs    bool
	execDeadlines []time.Time
}

func (s *fakeCodeSession) Exec(ctx context.Context, req sprites.ExecRequest) (sprites.ExecResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	deadline, _ := ctx.Deadline()
	s.execDeadlines = append(s.execDeadlines, deadline)
	s.execs = append(s.execs, req)
	return s.res, nil
}

func (s *fakeCodeSession) ExecDeadlines() []time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]time.Time(nil), s.execDeadlines...)
}

func (s *fakeCodeSession) PoweredMS() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.poweredMS
}

func (s *fakeCodeSession) Close(ctx context.Context) error {
	s.mu.Lock()
	s.closed++
	closeErr := s.closeErr
	hangs := s.closeHangs
	s.mu.Unlock()
	if hangs {
		<-ctx.Done()
		return ctx.Err()
	}
	if closeErr != nil {
		return closeErr
	}
	return nil
}

func (s *fakeCodeSession) Execs() []sprites.ExecRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]sprites.ExecRequest(nil), s.execs...)
}

func (s *fakeCodeSession) CloseCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}

// TestChildUsesSessionCodeExecutor verifies the child loop resolves a
// session-scoped code executor once at start: both execute tool calls of
// the child run on the same session, the shared executor is never used, and
// Close is invoked exactly once when the child finishes. Billing aggregates
// the session's powered-on wall time (PoweredMS and its RAM counterpart),
// not the per-exec durations reported by the executor, which stay only in
// the agent.tool.complete payload.
func TestChildUsesSessionCodeExecutor(t *testing.T) {
	t.Parallel()

	team := testTeam(PermissionSet{"execute": true}, member("researcher", PermissionSet{"execute": true}))
	resolver := &fakeResolver{team: team, defaults: map[string]string{
		RoleOrchestrator: "orch-model",
		RoleSubagent:     "sub-model",
	}}
	provider := newFakeProvider(
		[]providerHandler{
			respondUsage("", 10, 20, delegateCall("call_1", "Esegui", "Esegui X", "researcher", "", false)),
			respondUsage("Sintesi", 50, 60),
		},
		[]providerHandler{
			respondUsage("", 30, 40, ToolCall{ID: "exec_1", Name: "execute", Arguments: `{"code":"print(1)","language":"python"}`}),
			respondUsage("", 5, 7, ToolCall{ID: "exec_2", Name: "execute", Arguments: `{"code":"print(2)","language":"python"}`}),
			respondUsage("Risultato", 1, 1),
		},
	)
	rt := newTestRuntime(resolver, provider)
	// Per-exec metrics (7/3) differ from the session powered-on ms (5000) so
	// the assertions distinguish the billing source.
	const poweredMS = int64(5000)
	ce := newSessionCapableExecutor(sprites.ExecResult{Stdout: "ok", CPUMs: 7, RAMGBMs: 3}, poweredMS)
	rt.SetCodeExecutor(ce)
	buf := &EventBuffer{}

	completion, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("Ciao")), buf)
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if completion.Status != StatusSucceeded {
		t.Fatalf("completion.Status = %q, want succeeded", completion.Status)
	}

	sessions := ce.Sessions()
	if len(sessions) != 1 {
		t.Fatalf("sessions opened = %d, want 1", len(sessions))
	}
	sess := sessions[0]
	if execs := sess.Execs(); len(execs) != 2 {
		t.Errorf("session exec count = %d, want 2", len(execs))
	}
	if got := ce.SharedReqs(); len(got) != 0 {
		t.Errorf("shared executor execs = %d, want 0 (the session must own the calls)", len(got))
	}
	if n := sess.CloseCount(); n != 1 {
		t.Errorf("session Close calls = %d, want 1", n)
	}

	// Billing comes from the powered-on wall time, exactly once, and the
	// per-exec durations are not summed into the completion usage.
	if completion.Usage.SpriteCPUMs != poweredMS {
		t.Errorf("aggregated sprite cpu ms = %d, want %d (session PoweredMS)", completion.Usage.SpriteCPUMs, poweredMS)
	}
	if want := poweredMS * 512 / 1024; completion.Usage.SpriteRAMGBMs != want {
		t.Errorf("aggregated sprite ram gb-ms = %d, want %d", completion.Usage.SpriteRAMGBMs, want)
	}

	// The agent.tool.complete payload keeps the per-exec metrics unchanged.
	completes := eventsOfType(buf.Events(), EventAgentToolComplete)
	if len(completes) != 2 {
		t.Fatalf("agent.tool.complete count = %d, want 2", len(completes))
	}
	for _, ev := range completes {
		u, ok := ev.Payload["usage"].(map[string]any)
		if !ok {
			t.Fatalf("agent.tool.complete usage = %v, want object", ev.Payload["usage"])
		}
		if u["sprite_ms"] != int64(7) || u["sprite_ram_gb_ms"] != int64(3) {
			t.Errorf("agent.tool.complete usage = %v, want per-exec sprite_ms 7 sprite_ram_gb_ms 3", u)
		}
	}
}

// TestChildFallsBackWhenStartSessionFails verifies the resilience fallback:
// when StartSession errors, the child loop uses the shared executor for the
// execute tool, never opens a session, and keeps the per-exec Sprite
// accumulation for billing.
func TestChildFallsBackWhenStartSessionFails(t *testing.T) {
	t.Parallel()

	team := testTeam(PermissionSet{"execute": true}, member("researcher", PermissionSet{"execute": true}))
	resolver := &fakeResolver{team: team, defaults: map[string]string{
		RoleOrchestrator: "orch-model",
		RoleSubagent:     "sub-model",
	}}
	provider := newFakeProvider(
		[]providerHandler{
			respondUsage("", 10, 20, delegateCall("call_1", "Esegui", "Esegui X", "researcher", "", false)),
			respondUsage("Sintesi", 50, 60),
		},
		[]providerHandler{
			respondUsage("", 30, 40, ToolCall{ID: "exec_1", Name: "execute", Arguments: `{"code":"print(1)","language":"python"}`}),
			respondUsage("Risultato", 5, 7),
		},
	)
	rt := newTestRuntime(resolver, provider)
	ce := newSessionCapableExecutor(sprites.ExecResult{Stdout: "ok", CPUMs: 7, RAMGBMs: 3}, 0)
	ce.setStartErr(errors.New("boom"))
	rt.SetCodeExecutor(ce)
	buf := &EventBuffer{}

	completion, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("Ciao")), buf)
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if completion.Status != StatusSucceeded {
		t.Fatalf("completion.Status = %q, want succeeded", completion.Status)
	}

	if sessions := ce.Sessions(); len(sessions) != 0 {
		t.Errorf("sessions opened = %d, want 0", len(sessions))
	}
	if got := ce.SharedReqs(); len(got) != 1 {
		t.Errorf("shared executor execs = %d, want 1 (fallback path)", len(got))
	}
	// Fallback keeps the per-exec accumulation from the one-shot executor.
	if completion.Usage.SpriteCPUMs != 7 {
		t.Errorf("aggregated sprite cpu ms = %d, want 7 (per-exec accumulation)", completion.Usage.SpriteCPUMs)
	}
	if completion.Usage.SpriteRAMGBMs != 3 {
		t.Errorf("aggregated sprite ram gb-ms = %d, want 3", completion.Usage.SpriteRAMGBMs)
	}
}
