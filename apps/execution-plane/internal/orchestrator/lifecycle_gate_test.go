package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/completions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/sprites"
)

type turnResult struct {
	completion Completion
	err        error
}

func waitTurn(t *testing.T, done <-chan turnResult) turnResult {
	t.Helper()
	select {
	case res := <-done:
		return res
	case <-time.After(10 * time.Second):
		t.Fatal("ExecuteTurn never returned")
		return turnResult{}
	}
}

func activeTurnFor(t *testing.T, rt *Runtime, chatID string) *activeTurn {
	t.Helper()
	rt.mu.Lock()
	defer rt.mu.Unlock()
	at := rt.active[chatID]
	if at == nil {
		t.Fatalf("no active turn for chat %s", chatID)
	}
	return at
}

func gateEventIndex(events []Event, typ string) int {
	for i, e := range events {
		if e.Type == typ {
			return i
		}
	}
	return -1
}

func respondAfter(release <-chan struct{}) providerHandler {
	return func(_ context.Context, call providerCall) (ProviderResponse, error) {
		<-release
		return ProviderResponse{
			Message:          AssistantMessage{Role: "assistant", Content: "released"},
			PromptTokens:     1,
			CompletionTokens: 1,
			Model:            call.model,
		}, nil
	}
}

func respondUsageAfter(release <-chan struct{}, promptTokens, completionTokens int, costUSD float64) providerHandler {
	return func(_ context.Context, call providerCall) (ProviderResponse, error) {
		<-release
		return ProviderResponse{
			Message:          AssistantMessage{Role: "assistant", Content: "released"},
			PromptTokens:     promptTokens,
			CompletionTokens: completionTokens,
			CostUSD:          costUSD,
			Model:            call.model,
		}, nil
	}
}

type blockingResolver struct {
	team       TeamDefinition
	teamEnter  chan<- struct{}
	teamWait   <-chan struct{}
	modelEnter chan<- struct{}
	modelWait  <-chan struct{}
}

func (r *blockingResolver) ResolveTeam(context.Context, string, string, string) (TeamDefinition, error) {
	if r.teamEnter != nil {
		r.teamEnter <- struct{}{}
	}
	if r.teamWait != nil {
		<-r.teamWait
	}
	return r.team, nil
}

func (r *blockingResolver) ResolveOrchestratorModel(context.Context, string, AgentDefinition) (string, error) {
	if r.modelEnter != nil {
		r.modelEnter <- struct{}{}
	}
	if r.modelWait != nil {
		<-r.modelWait
	}
	return "model_late", nil
}

func (r *blockingResolver) ResolveMemberModel(context.Context, AgentDefinition, string) (string, error) {
	return "model_sub", nil
}

func (r *blockingResolver) ModelContextWindow(context.Context, string) (int, error) {
	return 128000, nil
}

type gatedClientToolsRegistry struct {
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func (r *gatedClientToolsRegistry) ForProject(context.Context, string) ([]clienttools.Definition, error) {
	r.once.Do(func() { close(r.entered) })
	<-r.release
	return nil, nil
}

type cancellingResolver struct {
	team   TeamDefinition
	cancel context.CancelFunc
}

func (r *cancellingResolver) ResolveTeam(context.Context, string, string, string) (TeamDefinition, error) {
	return r.team, nil
}

func (r *cancellingResolver) ResolveOrchestratorModel(context.Context, string, AgentDefinition) (string, error) {
	r.cancel()
	return "m", nil
}

func (r *cancellingResolver) ResolveMemberModel(context.Context, AgentDefinition, string) (string, error) {
	return "model_sub", nil
}

func (r *cancellingResolver) ModelContextWindow(context.Context, string) (int, error) {
	return 128000, nil
}

type countingWriter struct {
	mu      sync.Mutex
	writes  int
	records []completions.Record
	wrote   chan struct{}
	once    sync.Once
}

func (w *countingWriter) Write(_ context.Context, r completions.Record) error {
	w.mu.Lock()
	w.writes++
	w.records = append(w.records, r)
	signal := w.wrote
	w.mu.Unlock()
	if signal != nil {
		w.once.Do(func() { close(signal) })
	}
	return nil
}

func (w *countingWriter) Writes() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.writes
}

func (w *countingWriter) Last() *completions.Record {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.records) == 0 {
		return nil
	}
	r := w.records[len(w.records)-1]
	return &r
}

type staticSigner struct{}

func (staticSigner) Sign(context.Context, []byte) (string, string, error) {
	return "sig", "kid", nil
}

type gatedSessionExecutor struct {
	session *gatedSession
}

func (e *gatedSessionExecutor) Exec(context.Context, sprites.ExecRequest) (sprites.ExecResult, error) {
	return sprites.ExecResult{}, nil
}

func (e *gatedSessionExecutor) StartSession(context.Context) (CodeSession, error) {
	return e.session, nil
}

type gatedSession struct {
	mu        sync.Mutex
	closeOnce sync.Once
	entered   chan struct{}
	release   chan struct{}
	powered   int64
	closes    int
}

func (s *gatedSession) Exec(context.Context, sprites.ExecRequest) (sprites.ExecResult, error) {
	return sprites.ExecResult{}, nil
}

func (s *gatedSession) PoweredMS() int64 { return s.powered }

func (s *gatedSession) Close(context.Context) error {
	s.mu.Lock()
	s.closes++
	s.mu.Unlock()
	s.closeOnce.Do(func() { close(s.entered) })
	<-s.release
	return nil
}

func (s *gatedSession) Closes() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closes
}

func TestStartRootAdmissionSurvivesConcurrentFinalize(t *testing.T) {
	t.Parallel()

	startedEntered := make(chan struct{})
	startRelease := make(chan struct{})
	var once sync.Once
	buf := &EventBuffer{}
	sink := EventSinkFunc(func(ctx context.Context, e Event) error {
		if e.Type == EventAgentStarted {
			once.Do(func() { close(startedEntered) })
			<-startRelease
		}
		return buf.Emit(ctx, e)
	})
	parent := &Completion{ID: NewCompletionID(), InstanceID: NewInstanceID(), StartedAt: time.Now()}
	lc := newTurnLifecycle(context.Background(), sink, parent)
	ref := AgentRef{InstanceID: parent.InstanceID, Name: "orchestrator", Role: "orchestrator"}

	startDone := make(chan struct{})
	go func() {
		_, _ = lc.startRoot(ref, map[string]any{})
		close(startDone)
	}()
	<-startedEntered

	finalized := make(chan Completion, 1)
	go func() { finalized <- lc.finalize(completedOutcome(), "") }()
	close(startRelease)

	<-startDone
	frozen := <-finalized
	if frozen.Status != StatusSucceeded {
		t.Fatalf("frozen status = %q, want succeeded", frozen.Status)
	}
	events := buf.Events()
	if got := len(eventsOfType(events, EventAgentStarted)); got != 1 {
		t.Fatalf("agent.started count = %d, want 1", got)
	}
	if got := len(eventsOfType(events, EventAgentDone)); got != 1 {
		t.Fatalf("agent.done count = %d, want 1 (the root start admitted before finalize)", got)
	}
	if last := events[len(events)-1]; last.Type != EventTurnCompleted {
		t.Fatalf("last event = %q, want turn.completed", last.Type)
	}
}

func TestAdmissionRejectedAfterFinalize(t *testing.T) {
	t.Parallel()

	buf := &EventBuffer{}
	parent := &Completion{ID: NewCompletionID(), InstanceID: NewInstanceID(), StartedAt: time.Now()}
	lc := newTurnLifecycle(context.Background(), buf, parent)
	lc.finalize(completedOutcome(), "")
	before := len(buf.Events())

	ref := AgentRef{InstanceID: "inst_late", Name: "late", Role: "leaf"}
	if admitted, err := lc.startRoot(ref, map[string]any{}); admitted || err != nil {
		t.Fatalf("startRoot after finalize = (%v, %v), want refused", admitted, err)
	}
	child := &childTask{
		completion: &Completion{InstanceID: "inst_child", StartedAt: time.Now()},
		agent:      &AgentRef{InstanceID: "inst_child", Name: "child", Role: "leaf"},
	}
	if admitted, err := lc.startChild(child, map[string]any{}); admitted || err != nil {
		t.Fatalf("startChild after finalize = (%v, %v), want refused", admitted, err)
	}
	if got := len(buf.Events()); got != before {
		t.Errorf("events after refused admissions = %d, want %d", got, before)
	}
	if err := lc.event(EventAgentTextDelta, &ref, map[string]any{"delta": "late"}); err != nil {
		t.Fatalf("event() after finalize error = %v", err)
	}
	if got := len(buf.Events()); got != before {
		t.Errorf("events after closed-turn event = %d, want %d", got, before)
	}
}

func TestNormalEventsRejectedForClosedAgent(t *testing.T) {
	t.Parallel()

	buf := &EventBuffer{}
	parent := &Completion{ID: NewCompletionID(), InstanceID: NewInstanceID(), StartedAt: time.Now()}
	lc := newTurnLifecycle(context.Background(), buf, parent)
	child := &childTask{
		completion: &Completion{InstanceID: "inst_child", StartedAt: time.Now()},
		agent:      &AgentRef{InstanceID: "inst_child", Name: "child", Role: "leaf"},
	}
	if admitted, err := lc.startChild(child, map[string]any{}); err != nil || !admitted {
		t.Fatalf("startChild = (%v, %v), want admitted", admitted, err)
	}
	if !lc.finishChild(child, nil, "done") {
		t.Fatal("finishChild() = false, want the child closed")
	}
	before := len(buf.Events())
	if err := lc.event(EventAgentTextDelta, child.agent, map[string]any{"delta": "late"}); err != nil {
		t.Fatalf("event() for a closed agent error = %v", err)
	}
	if got := len(buf.Events()); got != before {
		t.Errorf("events for closed agent = %d, want %d", got, before)
	}
}

type toolRequestResult struct {
	output  string
	isError bool
	err     error
}

func TestBrokerResultEmissionPrecedesAgentDone(t *testing.T) {
	t.Parallel()

	callIDCh := make(chan string, 1)
	resultEntered := make(chan struct{})
	resultRelease := make(chan struct{})
	var once sync.Once
	buf := &EventBuffer{}
	sink := EventSinkFunc(func(ctx context.Context, e Event) error {
		switch e.Type {
		case EventAgentToolRequest:
			if id, ok := e.Payload["call_id"].(string); ok {
				select {
				case callIDCh <- id:
				default:
				}
			}
		case EventAgentToolResult:
			once.Do(func() { close(resultEntered) })
			<-resultRelease
		}
		return buf.Emit(ctx, e)
	})
	parent := &Completion{ID: NewCompletionID(), InstanceID: NewInstanceID(), StartedAt: time.Now()}
	lc := newTurnLifecycle(context.Background(), sink, parent)
	ref := AgentRef{InstanceID: parent.InstanceID, Name: "orchestrator", Role: "orchestrator"}
	if admitted, err := lc.startRoot(ref, map[string]any{}); err != nil || !admitted {
		t.Fatalf("startRoot = (%v, %v), want admitted", admitted, err)
	}
	broker := clienttools.NewBroker(staticSigner{}, parent.ID)
	emit := func(eventType string, payload map[string]any) error {
		return lc.event(eventType, &ref, payload)
	}

	reqDone := make(chan toolRequestResult, 1)
	go func() {
		out, isError, err := broker.Request(context.Background(), clienttools.Definition{Name: "send_email", Timeout: time.Hour}, json.RawMessage(`{}`), emit)
		reqDone <- toolRequestResult{output: out, isError: isError, err: err}
	}()
	callID := <-callIDCh

	resolved := make(chan error, 1)
	go func() { resolved <- broker.Resolve(callID, "out", false) }()
	<-resultEntered

	finalized := make(chan Completion, 1)
	go func() { finalized <- lc.finalize(completedOutcome(), "") }()
	close(resultRelease)

	req := waitToolRequest(t, reqDone)
	if req.err != nil {
		t.Fatalf("Request() error = %v", req.err)
	}
	if req.output != "out" || req.isError {
		t.Errorf("Request() = (%q, %v), want the client output", req.output, req.isError)
	}
	if err := <-resolved; err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	<-finalized

	events := buf.Events()
	resultIdx := gateEventIndex(events, EventAgentToolResult)
	doneIdx := gateEventIndex(events, EventAgentDone)
	if resultIdx < 0 || doneIdx < 0 {
		t.Fatalf("missing result/done events: %v", eventTypes(events))
	}
	if resultIdx > doneIdx {
		t.Errorf("agent.tool.result at %d, agent.done at %d: result must precede done", resultIdx, doneIdx)
	}
	if last := events[len(events)-1]; last.Type != EventTurnCompleted {
		t.Errorf("last event = %q, want turn.completed", last.Type)
	}
}

func waitToolRequest(t *testing.T, done <-chan toolRequestResult) toolRequestResult {
	t.Helper()
	select {
	case res := <-done:
		return res
	case <-time.After(10 * time.Second):
		t.Fatal("client tool request never returned")
		return toolRequestResult{}
	}
}

func eventTypes(events []Event) []string {
	out := make([]string, 0, len(events))
	for _, e := range events {
		out = append(out, e.Type)
	}
	return out
}

func TestLateTeamResolutionCannotMutateFrozenSnapshot(t *testing.T) {
	t.Parallel()

	entered := make(chan struct{})
	release := make(chan struct{})
	resolver := &blockingResolver{team: testTeam(nil), teamEnter: entered, teamWait: release}
	rt := newTestRuntime(resolver, newFakeProvider(nil, nil))
	buf := &EventBuffer{}
	done := make(chan turnResult, 1)
	go func() {
		c, err := rt.ExecuteTurn(context.Background(), testRequest("cht_late_team", testUser("x")), buf)
		done <- turnResult{completion: c, err: err}
	}()
	<-entered
	at := activeTurnFor(t, rt, "cht_late_team")
	at.lifecycle.finalize(cancelledOutcome(), "")
	close(release)

	res := waitTurn(t, done)
	if res.completion.TeamID != "" || res.completion.AgentID != "" || res.completion.Model != "" {
		t.Fatalf("frozen completion mutated by late team resolution: %+v", res.completion)
	}
	snap := at.lifecycle.resultSnapshot()
	if snap.TeamID != "" || snap.Model != "" {
		t.Fatalf("snapshot mutated by late team resolution: %+v", snap)
	}
	if got := len(eventsOfType(buf.Events(), EventTurnCancelled)); got != 1 {
		t.Errorf("turn.cancelled count = %d, want 1", got)
	}
}

func TestLateModelResolutionCannotMutateFrozenSnapshot(t *testing.T) {
	t.Parallel()

	entered := make(chan struct{})
	release := make(chan struct{})
	resolver := &blockingResolver{team: testTeam(nil), modelEnter: entered, modelWait: release}
	rt := newTestRuntime(resolver, newFakeProvider(nil, nil))
	buf := &EventBuffer{}
	done := make(chan turnResult, 1)
	go func() {
		c, err := rt.ExecuteTurn(context.Background(), testRequest("cht_late_model", testUser("x")), buf)
		done <- turnResult{completion: c, err: err}
	}()
	<-entered
	at := activeTurnFor(t, rt, "cht_late_model")
	at.lifecycle.finalize(cancelledOutcome(), "")
	close(release)

	res := waitTurn(t, done)
	if res.completion.TeamID != "team_test" {
		t.Fatalf("frozen TeamID = %q, want the accepted team_test", res.completion.TeamID)
	}
	if res.completion.Model != "" {
		t.Errorf("frozen Model = %q, want the late model rejected", res.completion.Model)
	}
}

func TestWatchdogFinalizationRejectsLateTeamResolution(t *testing.T) {
	t.Parallel()

	entered := make(chan struct{})
	release := make(chan struct{})
	resolver := &blockingResolver{team: testTeam(nil), teamEnter: entered, teamWait: release}
	rt := newTestRuntime(resolver, newFakeProvider(nil, nil))
	rt.finalizationGrace = 20 * time.Millisecond
	buf := &EventBuffer{}
	done := make(chan turnResult, 1)
	go func() {
		c, err := rt.ExecuteTurn(context.Background(), testRequest("cht_watchdog_team", testUser("x")), buf)
		done <- turnResult{completion: c, err: err}
	}()
	<-entered
	at := activeTurnFor(t, rt, "cht_watchdog_team")
	at.cancel()
	select {
	case <-at.lifecycle.done():
	case <-time.After(5 * time.Second):
		t.Fatal("watchdog never finalized the turn")
	}
	close(release)

	res := waitTurn(t, done)
	if res.completion.TeamID != "" || res.completion.AgentID != "" || res.completion.Model != "" {
		t.Fatalf("frozen completion mutated by late team resolution: %+v", res.completion)
	}
	snap := at.lifecycle.resultSnapshot()
	if snap.TeamID != "" {
		t.Fatalf("watchdog snapshot mutated by late team resolution: %+v", snap)
	}
	if got := len(eventsOfType(buf.Events(), EventTurnCancelled)); got != 1 {
		t.Errorf("turn.cancelled count = %d, want 1", got)
	}
}

func TestFinalizationWithSchedulerPublishedBeforeWatch(t *testing.T) {
	t.Parallel()

	t.Run("watchdog cancel during resolution", func(t *testing.T) {
		t.Parallel()

		turnCtx, cancel := context.WithCancel(context.Background())
		defer cancel()
		resolver := &cancellingResolver{team: testTeam(nil), cancel: cancel}
		rt := newTestRuntime(resolver, newFakeProvider(nil, nil))
		rt.finalizationGrace = 20 * time.Millisecond
		reg := &gatedClientToolsRegistry{entered: make(chan struct{}), release: make(chan struct{})}
		rt.SetClientToolsRegistry(reg)
		buf := &EventBuffer{}
		done := make(chan turnResult, 1)
		go func() {
			c, err := rt.ExecuteTurn(turnCtx, testRequest("cht_scheduler_cancel", testUser("x")), buf)
			done <- turnResult{completion: c, err: err}
		}()
		<-reg.entered

		at := activeTurnFor(t, rt, "cht_scheduler_cancel")
		select {
		case <-at.lifecycle.done():
		case <-time.After(5 * time.Second):
			t.Fatal("watchdog never finalized the turn")
		}
		close(reg.release)

		res := waitTurn(t, done)
		if res.err != nil {
			t.Fatalf("ExecuteTurn() error = %v, want nil", res.err)
		}
		if res.completion.Status != StatusCanceled || res.completion.FinishReason != FinishCanceled {
			t.Fatalf("completion = %q/%q, want canceled", res.completion.Status, res.completion.FinishReason)
		}
		if res.completion.TeamID != "team_test" || res.completion.Model != "m" {
			t.Fatalf("frozen metadata = team %q model %q, want the published team_test/m", res.completion.TeamID, res.completion.Model)
		}
		if got := len(eventsOfType(buf.Events(), EventAgentStarted)); got != 0 {
			t.Errorf("agent.started count = %d, want 0 (finalization before the root start)", got)
		}
		if got := len(eventsOfType(buf.Events(), EventTurnCancelled)); got != 1 {
			t.Errorf("turn.cancelled count = %d, want 1", got)
		}
		if got := len(eventsOfType(buf.Events(), EventTurnCompleted)); got != 0 {
			t.Errorf("turn.completed count = %d, want 0", got)
		}
	})

	t.Run("shutdown after metadata publication", func(t *testing.T) {
		t.Parallel()

		rt := newTestRuntime(&fakeResolver{team: testTeam(nil), defaults: map[string]string{RoleOrchestrator: "m"}}, newFakeProvider(nil, nil))
		rt.finalizationGrace = 20 * time.Millisecond
		reg := &gatedClientToolsRegistry{entered: make(chan struct{}), release: make(chan struct{})}
		rt.SetClientToolsRegistry(reg)
		buf := &EventBuffer{}
		done := make(chan turnResult, 1)
		go func() {
			c, err := rt.ExecuteTurn(context.Background(), testRequest("cht_scheduler_interrupt", testUser("x")), buf)
			done <- turnResult{completion: c, err: err}
		}()
		<-reg.entered

		at := activeTurnFor(t, rt, "cht_scheduler_interrupt")
		interrupted := make(chan bool, 1)
		go func() { interrupted <- rt.InterruptTurn("cht_scheduler_interrupt", at.turnID) }()
		select {
		case <-at.lifecycle.done():
		case <-time.After(5 * time.Second):
			t.Fatal("shutdown never finalized the turn")
		}
		if !<-interrupted {
			t.Error("InterruptTurn() = false, want the interrupt admitted")
		}
		close(reg.release)

		res := waitTurn(t, done)
		if res.err != nil {
			t.Fatalf("ExecuteTurn() error = %v, want nil", res.err)
		}
		if res.completion.Status != StatusFailed || res.completion.FinishReason != FinishError {
			t.Fatalf("completion = %q/%q, want failed/error", res.completion.Status, res.completion.FinishReason)
		}
		if res.completion.TeamID != "team_test" || res.completion.Model != "m" {
			t.Fatalf("frozen metadata = team %q model %q, want the published team_test/m", res.completion.TeamID, res.completion.Model)
		}
		events := buf.Events()
		last := events[len(events)-1]
		if last.Type != EventTurnFailed || last.Payload["code"] != "interrupted" {
			t.Fatalf("terminal = %q %+v, want turn.failed interrupted", last.Type, last.Payload)
		}
	})
}

func TestCancelBeforeProviderSuccessStaysCancelled(t *testing.T) {
	t.Parallel()

	release := make(chan struct{})
	provider := newFakeProvider([]providerHandler{respondAfter(release)}, nil)
	rt := newTestRuntime(&fakeResolver{team: testTeam(nil), defaults: map[string]string{RoleOrchestrator: "m"}}, provider)
	buf := &EventBuffer{}
	done := make(chan turnResult, 1)
	go func() {
		c, err := rt.ExecuteTurn(context.Background(), testRequest("cht_cancel_win", testUser("x")), buf)
		done <- turnResult{completion: c, err: err}
	}()
	waitForCalls(t, provider, 1)
	at := activeTurnFor(t, rt, "cht_cancel_win")
	at.cancel()
	close(release)

	res := waitTurn(t, done)
	if res.err != nil {
		t.Fatalf("ExecuteTurn() error = %v, want nil", res.err)
	}
	if res.completion.Status != StatusCanceled || res.completion.FinishReason != FinishCanceled {
		t.Fatalf("completion = %q/%q, want canceled", res.completion.Status, res.completion.FinishReason)
	}
	if got := len(eventsOfType(buf.Events(), EventTurnCancelled)); got != 1 {
		t.Errorf("turn.cancelled count = %d, want 1", got)
	}
	if got := len(eventsOfType(buf.Events(), EventTurnCompleted)); got != 0 {
		t.Errorf("turn.completed count = %d, want 0 after cancellation", got)
	}
}

func TestParentCancelThenProviderSuccessKeepsObservedUsage(t *testing.T) {
	t.Parallel()

	t.Run("within grace", func(t *testing.T) {
		t.Parallel()

		release := make(chan struct{})
		provider := newFakeProvider([]providerHandler{respondUsageAfter(release, 3, 4, 0.25)}, nil)
		rt := newTestRuntime(&fakeResolver{team: testTeam(nil), defaults: map[string]string{RoleOrchestrator: "m"}}, provider)
		buf := &EventBuffer{}
		done := make(chan turnResult, 1)
		go func() {
			c, err := rt.ExecuteTurn(context.Background(), testRequest("cht_parent_cancel_usage", testUser("x")), buf)
			done <- turnResult{completion: c, err: err}
		}()
		waitForCalls(t, provider, 1)
		at := activeTurnFor(t, rt, "cht_parent_cancel_usage")
		at.cancel()
		close(release)

		res := waitTurn(t, done)
		if res.err != nil {
			t.Fatalf("ExecuteTurn() error = %v, want nil", res.err)
		}
		if res.completion.Status != StatusCanceled || res.completion.FinishReason != FinishCanceled {
			t.Fatalf("completion = %q/%q, want canceled", res.completion.Status, res.completion.FinishReason)
		}
		if res.completion.Usage.PromptTokens != 3 || res.completion.Usage.CompletionTokens != 4 {
			t.Errorf("usage tokens = %d/%d, want the observed 3/4 counted once", res.completion.Usage.PromptTokens, res.completion.Usage.CompletionTokens)
		}
		if res.completion.Usage.CostUSD != 0.25 || res.completion.CostUSD != 0.25 {
			t.Errorf("cost = %v/%v, want the observed 0.25 counted once", res.completion.Usage.CostUSD, res.completion.CostUSD)
		}
		if got := len(eventsOfType(buf.Events(), EventTurnCancelled)); got != 1 {
			t.Errorf("turn.cancelled count = %d, want 1", got)
		}
		if got := len(eventsOfType(buf.Events(), EventTurnCompleted)); got != 0 {
			t.Errorf("turn.completed count = %d, want 0 after cancellation", got)
		}
		if got := len(eventsOfType(buf.Events(), EventAgentTextDone)); got != 0 {
			t.Errorf("agent.text.done count = %d, want 0 after cancellation", got)
		}
	})

	t.Run("after grace", func(t *testing.T) {
		t.Parallel()

		release := make(chan struct{})
		provider := newFakeProvider([]providerHandler{respondUsageAfter(release, 3, 4, 0.25)}, nil)
		rt := newTestRuntime(&fakeResolver{team: testTeam(nil), defaults: map[string]string{RoleOrchestrator: "m"}}, provider)
		rt.finalizationGrace = 20 * time.Millisecond
		buf := &EventBuffer{}
		done := make(chan turnResult, 1)
		go func() {
			c, err := rt.ExecuteTurn(context.Background(), testRequest("cht_parent_grace_usage", testUser("x")), buf)
			done <- turnResult{completion: c, err: err}
		}()
		waitForCalls(t, provider, 1)
		at := activeTurnFor(t, rt, "cht_parent_grace_usage")
		at.cancel()
		select {
		case <-at.lifecycle.done():
		case <-time.After(5 * time.Second):
			t.Fatal("watchdog never finalized the turn")
		}
		close(release)

		res := waitTurn(t, done)
		if res.err != nil {
			t.Fatalf("ExecuteTurn() error = %v, want nil", res.err)
		}
		if res.completion.Status != StatusCanceled {
			t.Fatalf("completion status = %q, want canceled", res.completion.Status)
		}
		if res.completion.Usage.PromptTokens != 0 || res.completion.Usage.CompletionTokens != 0 {
			t.Errorf("usage tokens = %d/%d, want the after-grace response not counted", res.completion.Usage.PromptTokens, res.completion.Usage.CompletionTokens)
		}
		if res.completion.Usage.CostUSD != 0 || res.completion.CostUSD != 0 {
			t.Errorf("cost = %v/%v, want the after-grace response not counted", res.completion.Usage.CostUSD, res.completion.CostUSD)
		}
	})
}

func TestChildCancelThenProviderSuccessKeepsObservedUsage(t *testing.T) {
	t.Parallel()

	t.Run("within grace", func(t *testing.T) {
		t.Parallel()

		team := testTeam(nil, member("researcher", nil))
		resolver := &fakeResolver{team: team, defaults: map[string]string{
			RoleOrchestrator: "orch-model",
			RoleSubagent:     "sub-model",
		}}
		childRelease := make(chan struct{})
		childHandler := func(_ context.Context, call providerCall) (ProviderResponse, error) {
			<-childRelease
			return ProviderResponse{
				Message:          AssistantMessage{Role: "assistant", Content: "late"},
				PromptTokens:     3,
				CompletionTokens: 4,
				CostUSD:          0.25,
				Model:            call.model,
			}, nil
		}
		provider := newFakeProvider(
			[]providerHandler{respondUsageCost("", 0, 0, 0, delegateCall("fg_1", "FG", "run", "researcher", "", false))},
			[]providerHandler{childHandler},
		)
		rt := newTestRuntime(resolver, provider)
		buf := &EventBuffer{}
		done := make(chan turnResult, 1)
		go func() {
			c, err := rt.ExecuteTurn(context.Background(), testRequest("cht_child_cancel_usage", testUser("x")), buf)
			done <- turnResult{completion: c, err: err}
		}()
		waitForCalls(t, provider, 2)
		at := activeTurnFor(t, rt, "cht_child_cancel_usage")
		at.cancel()
		close(childRelease)

		res := waitTurn(t, done)
		if res.err != nil {
			t.Fatalf("ExecuteTurn() error = %v, want nil", res.err)
		}
		if res.completion.Status != StatusCanceled || res.completion.FinishReason != FinishCanceled {
			t.Fatalf("completion = %q/%q, want canceled", res.completion.Status, res.completion.FinishReason)
		}
		if res.completion.Usage.PromptTokens != 3 || res.completion.Usage.CompletionTokens != 4 {
			t.Errorf("turn usage tokens = %d/%d, want the observed child 3/4 counted once", res.completion.Usage.PromptTokens, res.completion.Usage.CompletionTokens)
		}
		if res.completion.Usage.CostUSD != 0.25 || res.completion.CostUSD != 0.25 {
			t.Errorf("turn cost = %v/%v, want the observed child 0.25 counted once", res.completion.Usage.CostUSD, res.completion.CostUSD)
		}
		rootDone, ok := agentDoneFor(buf.Events(), res.completion.InstanceID)
		if !ok {
			t.Fatal("no root agent.done event")
		}
		rootUsage, _ := rootDone.Payload["usage"].(map[string]any)
		if rootUsage["input_tokens"] != 0 || rootUsage["output_tokens"] != 0 {
			t.Errorf("root agent.done usage = %+v, want the direct root usage only", rootUsage)
		}
		if got := len(eventsOfType(buf.Events(), EventTurnCancelled)); got != 1 {
			t.Errorf("turn.cancelled count = %d, want 1", got)
		}
		if got := len(eventsOfType(buf.Events(), EventTurnCompleted)); got != 0 {
			t.Errorf("turn.completed count = %d, want 0 after cancellation", got)
		}
		if got := len(eventsOfType(buf.Events(), EventAgentTextDone)); got != 0 {
			t.Errorf("agent.text.done count = %d, want 0 after cancellation", got)
		}
	})

	t.Run("after grace", func(t *testing.T) {
		t.Parallel()

		team := testTeam(nil, member("researcher", nil))
		resolver := &fakeResolver{team: team, defaults: map[string]string{
			RoleOrchestrator: "orch-model",
			RoleSubagent:     "sub-model",
		}}
		childRelease := make(chan struct{})
		childHandler := func(_ context.Context, call providerCall) (ProviderResponse, error) {
			<-childRelease
			return ProviderResponse{
				Message:          AssistantMessage{Role: "assistant", Content: "late"},
				PromptTokens:     3,
				CompletionTokens: 4,
				CostUSD:          0.25,
				Model:            call.model,
			}, nil
		}
		provider := newFakeProvider(
			[]providerHandler{respondUsageCost("", 0, 0, 0, delegateCall("fg_1", "FG", "run", "researcher", "", false))},
			[]providerHandler{childHandler},
		)
		rt := newTestRuntime(resolver, provider)
		rt.finalizationGrace = 20 * time.Millisecond
		buf := &EventBuffer{}
		done := make(chan turnResult, 1)
		go func() {
			c, err := rt.ExecuteTurn(context.Background(), testRequest("cht_child_grace_usage", testUser("x")), buf)
			done <- turnResult{completion: c, err: err}
		}()
		waitForCalls(t, provider, 2)
		at := activeTurnFor(t, rt, "cht_child_grace_usage")
		at.cancel()
		select {
		case <-at.lifecycle.done():
		case <-time.After(5 * time.Second):
			t.Fatal("watchdog never finalized the turn")
		}
		close(childRelease)

		res := waitTurn(t, done)
		if res.err != nil {
			t.Fatalf("ExecuteTurn() error = %v, want nil", res.err)
		}
		if res.completion.Status != StatusCanceled {
			t.Fatalf("completion status = %q, want canceled", res.completion.Status)
		}
		if res.completion.Usage.PromptTokens != 0 || res.completion.Usage.CompletionTokens != 0 || res.completion.Usage.CostUSD != 0 {
			t.Errorf("turn usage = %+v, want the after-grace child response not counted", res.completion.Usage)
		}
	})
}

func TestInterruptWinsOverProviderSuccess(t *testing.T) {
	t.Parallel()

	release := make(chan struct{})
	cancelled := make(chan struct{})
	handler := func(ctx context.Context, call providerCall) (ProviderResponse, error) {
		select {
		case <-ctx.Done():
			close(cancelled)
		case <-release:
		}
		<-release
		return ProviderResponse{
			Message:          AssistantMessage{Role: "assistant", Content: "released"},
			PromptTokens:     1,
			CompletionTokens: 1,
			Model:            call.model,
		}, nil
	}
	provider := newFakeProvider([]providerHandler{handler}, nil)
	rt := newTestRuntime(&fakeResolver{team: testTeam(nil), defaults: map[string]string{RoleOrchestrator: "m"}}, provider)
	buf := &EventBuffer{}
	done := make(chan turnResult, 1)
	go func() {
		c, err := rt.ExecuteTurn(context.Background(), testRequest("cht_interrupt_win", testUser("x")), buf)
		done <- turnResult{completion: c, err: err}
	}()
	waitForCalls(t, provider, 1)
	at := activeTurnFor(t, rt, "cht_interrupt_win")
	interrupted := make(chan bool, 1)
	go func() { interrupted <- rt.InterruptTurn("cht_interrupt_win", at.turnID) }()
	<-cancelled
	close(release)

	res := waitTurn(t, done)
	if !<-interrupted {
		t.Error("InterruptTurn() = false, want the interrupt admitted")
	}
	if res.completion.Status != StatusFailed || res.completion.FinishReason != FinishError {
		t.Fatalf("completion = %q/%q, want failed/error", res.completion.Status, res.completion.FinishReason)
	}
	events := buf.Events()
	last := events[len(events)-1]
	if last.Type != EventTurnFailed || last.Payload["code"] != "interrupted" {
		t.Fatalf("terminal = %q %+v, want turn.failed interrupted", last.Type, last.Payload)
	}
	if got := len(eventsOfType(events, EventTurnCompleted)); got != 0 {
		t.Errorf("turn.completed count = %d, want 0 after interrupt", got)
	}
}

func TestParentProviderFailureDuringBackgroundWaitKeepsProviderError(t *testing.T) {
	t.Parallel()

	team := testTeam(nil, member("researcher", nil))
	resolver := &fakeResolver{team: team, defaults: map[string]string{
		RoleOrchestrator: "orch-model",
		RoleSubagent:     "sub-model",
	}}
	childStarted := make(chan struct{}, 1)
	childRelease := make(chan struct{})
	childHandler := func(context.Context, providerCall) (ProviderResponse, error) {
		childStarted <- struct{}{}
		<-childRelease
		return ProviderResponse{
			Message:          AssistantMessage{Role: "assistant", Content: "late"},
			PromptTokens:     3,
			CompletionTokens: 4,
		}, nil
	}
	parentFailure := func(context.Context, providerCall) (ProviderResponse, error) {
		<-childStarted
		return ProviderResponse{}, errors.New("provider boom")
	}
	provider := newFakeProvider(
		[]providerHandler{
			respondUsage("", 10, 20, delegateCall("bg_1", "BG", "run", "researcher", "", true)),
			parentFailure,
		},
		[]providerHandler{childHandler},
	)
	rt := newTestRuntime(resolver, provider)
	rt.finalizationGrace = 20 * time.Millisecond
	buf := &EventBuffer{}
	done := make(chan turnResult, 1)
	go func() {
		c, err := rt.ExecuteTurn(context.Background(), testRequest("cht_bg_fail", testUser("x")), buf)
		done <- turnResult{completion: c, err: err}
	}()

	res := waitTurn(t, done)
	if res.err == nil {
		t.Fatal("ExecuteTurn() error = nil, want the provider error surfaced")
	}
	if res.completion.Status != StatusFailed || res.completion.FinishReason != FinishError {
		t.Fatalf("completion = %q/%q, want failed/error", res.completion.Status, res.completion.FinishReason)
	}
	events := buf.Events()
	last := events[len(events)-1]
	if last.Type != EventTurnFailed || last.Payload["code"] != "provider_error" {
		t.Fatalf("terminal = %q %+v, want turn.failed provider_error", last.Type, last.Payload)
	}
	frozen := res.completion

	close(childRelease)
	if got := len(eventsOfType(buf.Events(), EventTurnFailed)); got != 1 {
		t.Errorf("turn.failed count = %d, want 1 after the late child release", got)
	}
	if got := len(eventsOfType(buf.Events(), EventTurnCompleted)); got != 0 {
		t.Errorf("turn.completed count = %d, want 0", got)
	}
	if frozen.Usage.PromptTokens != 10 || frozen.Usage.CompletionTokens != 20 {
		t.Errorf("frozen usage = %+v, want the parent-only 10/20 (late child counters rejected)", frozen.Usage)
	}
}

func TestChildSettlementRejectsLateCounters(t *testing.T) {
	t.Parallel()

	child := &childTask{completion: &Completion{InstanceID: "inst_seal", StartedAt: time.Now()}}
	child.addProviderUsage(1, 2, 0.5)
	child.addSpriteUsage(10, 20)
	child.addToolCall()
	usage := child.settle("cancelled", FinishCanceled)
	if usage.PromptTokens != 1 || usage.CompletionTokens != 2 || usage.ToolCalls != 1 || usage.SpriteCPUMs != 10 || usage.SpriteRAMGBMs != 20 {
		t.Fatalf("settled usage = %+v, want the observed counters", usage)
	}

	child.addProviderUsage(100, 100, 9)
	child.addSpriteUsage(100, 100)
	child.addToolCall()
	if got := child.completion.Usage; got.PromptTokens != 1 || got.CompletionTokens != 2 || got.ToolCalls != 1 || got.SpriteCPUMs != 10 || got.SpriteRAMGBMs != 20 {
		t.Errorf("usage after late counters = %+v, want the frozen values", got)
	}
	if err := child.deliverUpdate("late"); !errors.Is(err, errChildSettled) {
		t.Errorf("deliverUpdate after settle error = %v, want errChildSettled", err)
	}
	if again := child.settle("failed", FinishError); again != usage {
		t.Errorf("second settle usage = %+v, want the frozen %+v", again, usage)
	}
	if child.completion.Status != "cancelled" || child.completion.FinishReason != FinishCanceled {
		t.Errorf("completion after second settle = %q/%q, want the first settlement", child.completion.Status, child.completion.FinishReason)
	}
}

func TestSpriteSessionCloseWithinGraceCountsUsage(t *testing.T) {
	t.Parallel()

	team := testTeam(nil, member("researcher", nil))
	resolver := &fakeResolver{team: team, defaults: map[string]string{
		RoleOrchestrator: "orch-model",
		RoleSubagent:     "sub-model",
	}}
	childRelease := make(chan struct{})
	childHandler := func(ctx context.Context, call providerCall) (ProviderResponse, error) {
		select {
		case <-ctx.Done():
			return ProviderResponse{}, ctx.Err()
		case <-childRelease:
			return ProviderResponse{Message: AssistantMessage{Role: "assistant", Content: "late"}}, nil
		}
	}
	provider := newFakeProvider(
		[]providerHandler{
			respondUsage("", 10, 20, delegateCall("fg_1", "FG", "run", "researcher", "", false)),
			respondUsage("Sintesi", 5, 5),
		},
		[]providerHandler{childHandler},
	)
	rt := newTestRuntime(resolver, provider)
	session := &gatedSession{entered: make(chan struct{}), release: make(chan struct{}), powered: 1234}
	rt.SetCodeExecutor(&gatedSessionExecutor{session: session})
	buf := &EventBuffer{}
	done := make(chan turnResult, 1)
	go func() {
		c, err := rt.ExecuteTurn(context.Background(), testRequest("cht_sprite", testUser("x")), buf)
		done <- turnResult{completion: c, err: err}
	}()
	waitForCalls(t, provider, 2)
	at := activeTurnFor(t, rt, "cht_sprite")
	interrupted := make(chan bool, 1)
	go func() { interrupted <- rt.InterruptTurn("cht_sprite", at.turnID) }()
	<-session.entered
	close(session.release)

	res := waitTurn(t, done)
	if !<-interrupted {
		t.Error("InterruptTurn() = false, want the interrupt admitted")
	}
	if session.Closes() != 1 {
		t.Errorf("session Close count = %d, want 1", session.Closes())
	}
	if res.completion.Status != StatusFailed {
		t.Fatalf("completion status = %q, want failed", res.completion.Status)
	}
	if res.completion.Usage.SpriteCPUMs != 1234 {
		t.Errorf("sprite cpu ms = %d, want 1234 (Close within grace counted)", res.completion.Usage.SpriteCPUMs)
	}
	if res.completion.Usage.SpriteRAMGBMs != 1234*512/1024 {
		t.Errorf("sprite ram gb-ms = %d, want %d", res.completion.Usage.SpriteRAMGBMs, 1234*512/1024)
	}
}

func TestFinalizeRevokesChildrenSealsAndBlocksQueue(t *testing.T) {
	t.Parallel()

	team := testTeam(nil, member("researcher", nil))
	resolver := &fakeResolver{team: team, defaults: map[string]string{
		RoleOrchestrator: "orch-model",
		RoleSubagent:     "sub-model",
	}}
	releaseWorkers := make(chan struct{})
	workerEntered := make(chan struct{}, maxRunningBackground)
	childHandler := func(_ context.Context, call providerCall) (ProviderResponse, error) {
		workerEntered <- struct{}{}
		<-releaseWorkers
		return ProviderResponse{
			Message:          AssistantMessage{Role: "assistant", Content: "late"},
			PromptTokens:     7,
			CompletionTokens: 9,
			Model:            call.model,
		}, nil
	}
	calls := make([]ToolCall, 0, maxRunningBackground+1)
	for i := 1; i <= maxRunningBackground+1; i++ {
		calls = append(calls, delegateCall(
			fmt.Sprintf("bg_%d", i),
			fmt.Sprintf("BG%d", i),
			fmt.Sprintf("Prompt %d", i),
			"researcher", "", true,
		))
	}
	childHandlers := make([]providerHandler, maxRunningBackground)
	for i := range childHandlers {
		childHandlers[i] = childHandler
	}
	provider := newFakeProvider(
		[]providerHandler{
			respondUsage("", 10, 20, calls...),
			respondUsage("Avviato", 10, 20),
		},
		childHandlers,
	)
	rt := newTestRuntime(resolver, provider)
	writer := &countingWriter{}
	rt.SetWriter(writer)
	buf := &EventBuffer{}
	done := make(chan turnResult, 1)
	go func() {
		c, err := rt.ExecuteTurn(context.Background(), testRequest("cht_finalize", testUser("x")), buf)
		done <- turnResult{completion: c, err: err}
	}()
	waitForCalls(t, provider, 2+maxRunningBackground)
	for i := 0; i < maxRunningBackground; i++ {
		<-workerEntered
	}

	parentCalls := provider.ParentCalls()
	if len(parentCalls) != 2 {
		t.Fatalf("parent call count = %d, want 2", len(parentCalls))
	}
	tools := toolMessages(parentCalls[1])
	if len(tools) != maxRunningBackground+1 {
		t.Fatalf("tool messages = %d, want %d running acks", len(tools), maxRunningBackground+1)
	}
	match := runningTaskIDRe.FindStringSubmatch(tools[maxRunningBackground].Content)
	if match == nil {
		t.Fatalf("no running ack for the queued child: %q", tools[maxRunningBackground].Content)
	}
	queuedID := match[1]
	queuedChild, ok := rt.lookupChild(queuedID)
	if !ok {
		t.Fatalf("queued child %s not registered before finalize", queuedID)
	}

	at := activeTurnFor(t, rt, "cht_finalize")
	at.lifecycle.finalize(cancelledOutcome(), "")
	at.cancel()

	if got := rt.ChildCount(); got != 0 {
		t.Errorf("registered children after finalize = %d, want 0 (revoked)", got)
	}
	if _, ok := rt.lookupChild(queuedID); ok {
		t.Errorf("queued child %s still registered after finalize", queuedID)
	}
	if err := queuedChild.deliverUpdate("late"); !errors.Is(err, errChildSettled) {
		t.Errorf("deliverUpdate after finalize error = %v, want errChildSettled", err)
	}
	frozen := at.lifecycle.resultSnapshot()
	if frozen.Status != StatusCanceled {
		t.Fatalf("frozen status = %q, want canceled", frozen.Status)
	}
	if writer.Writes() != 1 {
		t.Errorf("writes after finalize = %d, want 1", writer.Writes())
	}

	close(releaseWorkers)
	res := waitTurn(t, done)
	if res.err != nil {
		t.Fatalf("ExecuteTurn() error = %v, want nil", res.err)
	}
	if got := len(provider.ChildCalls()); got != maxRunningBackground {
		t.Errorf("child provider calls = %d, want %d (queued child never admitted)", got, maxRunningBackground)
	}
	after := at.lifecycle.resultSnapshot()
	if after.Usage.PromptTokens != frozen.Usage.PromptTokens ||
		after.Usage.CompletionTokens != frozen.Usage.CompletionTokens ||
		after.Usage.ToolCalls != frozen.Usage.ToolCalls ||
		after.Usage.SpriteCPUMs != frozen.Usage.SpriteCPUMs ||
		after.CostUSD != frozen.CostUSD {
		t.Errorf("snapshot mutated after late worker return: before %+v, after %+v", frozen.Usage, after.Usage)
	}
	if writer.Writes() != 1 {
		t.Errorf("writes after late worker return = %d, want 1 (frozen record)", writer.Writes())
	}
	if got := len(eventsOfType(buf.Events(), EventTurnCancelled)); got != 1 {
		t.Errorf("turn.cancelled count = %d, want 1", got)
	}
}

func TestInterruptWritesFrozenRecordOnce(t *testing.T) {
	t.Parallel()

	release := make(chan struct{})
	provider := newFakeProvider([]providerHandler{respondAfter(release)}, nil)
	rt := newTestRuntime(&fakeResolver{team: testTeam(nil), defaults: map[string]string{RoleOrchestrator: "m"}}, provider)
	rt.finalizationGrace = 20 * time.Millisecond
	writer := &countingWriter{wrote: make(chan struct{})}
	rt.SetWriter(writer)
	buf := &EventBuffer{}
	done := make(chan turnResult, 1)
	go func() {
		c, err := rt.ExecuteTurn(context.Background(), testRequest("cht_write_once", testUser("x")), buf)
		done <- turnResult{completion: c, err: err}
	}()
	waitForCalls(t, provider, 1)
	at := activeTurnFor(t, rt, "cht_write_once")
	go func() { _ = rt.InterruptTurn("cht_write_once", at.turnID) }()
	select {
	case <-writer.wrote:
	case <-time.After(10 * time.Second):
		t.Fatal("forced finalization never wrote the frozen record")
	}
	if writer.Writes() != 1 {
		t.Fatalf("writes after forced finalization = %d, want 1", writer.Writes())
	}
	frozen := at.lifecycle.resultSnapshot()
	if frozen.Status != StatusFailed {
		t.Fatalf("frozen status = %q, want failed interrupted", frozen.Status)
	}

	close(release)
	res := waitTurn(t, done)
	if res.completion.Status != StatusFailed || res.completion.FinishReason != FinishError {
		t.Fatalf("completion = %q/%q, want failed/error", res.completion.Status, res.completion.FinishReason)
	}
	if writer.Writes() != 1 {
		t.Errorf("writes after late provider return = %d, want 1", writer.Writes())
	}
	rec := writer.Last()
	if rec == nil {
		t.Fatal("no completion record written")
	}
	if rec.Status != StatusFailed || rec.FinishReason != FinishError {
		t.Errorf("record = %q/%q, want failed/error", rec.Status, rec.FinishReason)
	}
	if rec.Usage.PromptTokens != frozen.Usage.PromptTokens {
		t.Errorf("record prompt tokens = %d, want the frozen %d", rec.Usage.PromptTokens, frozen.Usage.PromptTokens)
	}
}
