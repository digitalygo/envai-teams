package chat

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/protocol"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/trace"
)

func TestSelectedModelInterruptedAndHydrated(t *testing.T) {
	store := newFakeContextStore()
	tracer := &lifecycleTraceRecorder{fakeTracer: &fakeTracer{}}
	provider := &pinnedModelProvider{fakeProvider: newBlockingProvider()}
	var release sync.Once
	releaseProvider := func() { release.Do(func() { close(provider.release) }) }
	t.Cleanup(releaseProvider)
	resolver := &fakeResolver{team: testTeam(), model: testModel}
	newManager := func() *Manager {
		runtime := orchestrator.NewRuntime(resolver, provider, subagent.Config{SubagentDepth: 1})
		return NewManager(runtime, resolver, Config{ContextStore: store, Trace: tracer})
	}
	first := newManager()
	t.Cleanup(first.Close)
	c := getTestChat(t, first)
	if err := c.StartTurnWithModelSelection(testAuthContext(), "interrupted input", false, true, "vendor/pinned"); err != nil {
		t.Fatal(err)
	}
	interruptedTurnID := c.TurnID()
	waitForCall(t, provider.fakeProvider, 1)
	waitForUpsertMessages(t, store, testChatID, 1)
	first.BeginDrain()
	first.InterruptActiveTurns()
	terminal := waitForNthTerminal(t, c, 1)
	if terminal.Type != orchestrator.EventTurnFailed || terminal.Payload["code"] != "interrupted" || terminal.TurnID == nil || *terminal.TurnID != interruptedTurnID {
		t.Fatalf("terminal = %+v", terminal)
	}
	assertLifecycleRootModel(t, c, interruptedTurnID, "vendor/pinned", "")
	first.InterruptActiveTurns()
	count := 0
	for _, event := range c.Replay(0) {
		if lifecycleTerminalType(event.Type) {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("terminal count = %d", count)
	}
	if terminals := tracer.terminalRecords(); len(terminals) != 1 {
		t.Fatalf("persisted terminal count = %d: %+v", len(terminals), terminals)
	}
	interrupted := tracer.interruptedTerminals()
	if len(interrupted) != 1 {
		t.Fatalf("persisted interrupted terminals = %d: %+v", len(interrupted), interrupted)
	}
	persisted := interrupted[0]
	if persisted.ID != terminal.ID || persisted.Seq != terminal.Seq || persisted.ChatID != testChatID || persisted.TurnID == nil || *persisted.TurnID != interruptedTurnID || persisted.Data["code"] != "interrupted" {
		t.Fatalf("persisted terminal = %+v, emitted terminal = %+v", persisted, terminal)
	}
	first.Close()
	second := newManager()
	t.Cleanup(second.Close)
	reloaded := getTestChat(t, second)
	reloaded.mu.Lock()
	history := cloneMessages(reloaded.history)
	reloaded.mu.Unlock()
	if len(history) == 0 || history[0].Content != "interrupted input" {
		t.Fatalf("hydrated history = %+v", history)
	}
	if events := reloaded.Replay(0); len(events) != 0 {
		t.Fatalf("new manager replay = %+v", events)
	}
	if models := provider.recordedModels(); !slices.Equal(models, []string{"vendor/pinned"}) {
		t.Fatalf("hydration or replay called provider: %v", models)
	}
	releaseProvider()
	if err := reloaded.StartTurnWithModelSelection(testAuthContext(), "new input", false, true, ""); err != nil {
		t.Fatal(err)
	}
	nextTurnID := reloaded.TurnID()
	nextTerminal := waitForNthTerminal(t, reloaded, 1)
	if nextTerminal.Type != orchestrator.EventTurnCompleted || nextTerminal.TurnID == nil || *nextTerminal.TurnID != nextTurnID {
		t.Fatalf("next terminal = %+v", nextTerminal)
	}
	if models := provider.recordedModels(); !slices.Equal(models, []string{"vendor/pinned", testModel}) {
		t.Fatalf("provider models = %v", models)
	}
	assertLifecycleRootModel(t, reloaded, nextTurnID, testModel, "")
	if terminals := tracer.interruptedTerminals(); len(terminals) != 1 {
		t.Fatalf("interrupted terminal count after new turn = %d: %+v", len(terminals), terminals)
	}
}

func TestSelectedModelReconnectAndClientToolResume(t *testing.T) {
	base := &holdProvider{first: toolCallResponse("call_1", "send_email", `{}`), second: textResponse("ok"), release: make(chan struct{})}
	provider := &lifecycleModelProvider{provider: base}
	var release sync.Once
	releaseProvider := func() { release.Do(func() { close(base.release) }) }
	t.Cleanup(releaseProvider)
	manager := managerWithClientTools(t, provider, []clienttools.Definition{sendEmailDef(time.Hour)})
	t.Cleanup(manager.Close)
	c := getTestChat(t, manager)
	if err := c.StartTurnWithModelSelection(testAuthContext(), "send email", false, true, "vendor/pinned"); err != nil {
		t.Fatal(err)
	}
	turnID := c.TurnID()
	request := waitForEventType(t, c, orchestrator.EventAgentToolRequest)
	started := waitForEventType(t, c, orchestrator.EventAgentStarted)
	if started.Payload["model"] != "vendor/pinned" || started.TurnID == nil || *started.TurnID != turnID {
		t.Fatalf("agent.started = %+v", started)
	}
	cursor := request.Seq - 1
	first, firstDone := startLifecycleStream(c, cursor)
	t.Cleanup(first.cancel)
	waitLifecycleStream(t, first, `"type":"agent.tool.request"`)
	first.cancel()
	select {
	case <-firstDone:
	case <-time.After(5 * time.Second):
		t.Fatal("first stream did not detach")
	}
	second, secondDone := startLifecycleStream(c, cursor)
	t.Cleanup(second.cancel)
	waitLifecycleStream(t, second, `"type":"agent.tool.request"`)
	if got := provider.recorded(); !slices.Equal(got, []string{"vendor/pinned"}) {
		t.Fatalf("reconnect called provider: %v", got)
	}
	if err := c.ResolveClientTool(request.Payload["call_id"].(string), `{"sent":true}`, false, "key_actor"); err != nil {
		t.Fatal(err)
	}
	releaseProvider()
	waitLifecycleStream(t, second, `"type":"turn.completed"`)
	waitLifecycleStream(t, second, `"requested_model":"vendor/pinned"`)
	if got := strings.Count(second.Snapshot(), `"requested_model":"vendor/pinned"`); got != 1 {
		t.Fatalf("stream root agent.done requested_model count = %d: %s", got, second.Snapshot())
	}
	second.cancel()
	select {
	case <-secondDone:
	case <-time.After(5 * time.Second):
		t.Fatal("second stream did not detach")
	}
	terminal := waitForNthTerminal(t, c, 1)
	if terminal.Type != orchestrator.EventTurnCompleted || terminal.TurnID == nil || *terminal.TurnID != turnID {
		t.Fatalf("terminal = %+v", terminal)
	}
	if got := provider.recorded(); !slices.Equal(got, []string{"vendor/pinned", "vendor/pinned"}) {
		t.Fatalf("resumed provider models = %v", got)
	}
	assertLifecycleRootModel(t, c, turnID, "vendor/pinned", "vendor/pinned")
	if err := c.StartTurnWithModelSelection(testAuthContext(), "next", false, true, ""); err != nil {
		t.Fatal(err)
	}
	nextTurnID := c.TurnID()
	nextTerminal := waitForNthTerminal(t, c, 2)
	if nextTerminal.Type != orchestrator.EventTurnCompleted || nextTerminal.TurnID == nil || *nextTerminal.TurnID != nextTurnID {
		t.Fatalf("next terminal = %+v", nextTerminal)
	}
	if got := provider.recorded(); !slices.Equal(got, []string{"vendor/pinned", "vendor/pinned", testModel}) {
		t.Fatalf("provider models = %v", got)
	}
	assertLifecycleRootModel(t, c, nextTurnID, testModel, testModel)
}

type lifecycleTraceRecorder struct {
	*fakeTracer
}

func (r *lifecycleTraceRecorder) terminalRecords() []trace.Record {
	records := make([]trace.Record, 0)
	for _, rec := range r.all() {
		if lifecycleTerminalType(rec.Type) {
			records = append(records, rec)
		}
	}
	return records
}

func (r *lifecycleTraceRecorder) interruptedTerminals() []trace.Record {
	records := make([]trace.Record, 0)
	for _, rec := range r.terminalRecords() {
		if rec.Type == orchestrator.EventTurnFailed && rec.Data["code"] == "interrupted" {
			records = append(records, rec)
		}
	}
	return records
}

func lifecycleTerminalType(typ string) bool {
	return typ == orchestrator.EventTurnCompleted || typ == orchestrator.EventTurnCancelled || typ == orchestrator.EventTurnFailed
}

func assertLifecycleRootModel(t *testing.T, c *Chat, turnID, wantRequested, wantReported string) {
	t.Helper()
	started := 0
	done := 0
	for _, event := range c.Replay(0) {
		if event.TurnID == nil || *event.TurnID != turnID {
			continue
		}
		switch event.Type {
		case orchestrator.EventAgentStarted:
			started++
			if event.Payload["model"] != wantRequested {
				t.Fatalf("agent.started model = %v, want %s", event.Payload["model"], wantRequested)
			}
		case orchestrator.EventAgentDone:
			if event.Agent == nil || event.Agent.Role != "orchestrator" {
				continue
			}
			done++
			if event.Payload["requested_model"] != wantRequested {
				t.Fatalf("root agent.done requested_model = %v, want %s", event.Payload["requested_model"], wantRequested)
			}
			if wantReported != "" && event.Payload["model"] != wantReported {
				t.Fatalf("root agent.done model = %v, want %s", event.Payload["model"], wantReported)
			}
		}
	}
	if started != 1 || done != 1 {
		t.Fatalf("root events for turn %s: started=%d done=%d", turnID, started, done)
	}
}

type lifecycleModelProvider struct {
	provider *holdProvider
	mu       sync.Mutex
	models   []string
}

func (p *lifecycleModelProvider) Chat(ctx context.Context, model string, messages []orchestrator.Message, tools []orchestrator.Tool) (orchestrator.ProviderResponse, error) {
	p.mu.Lock()
	p.models = append(p.models, model)
	p.mu.Unlock()
	response, err := p.provider.Chat(ctx, model, messages, tools)
	response.Model = model
	return response, err
}

func (p *lifecycleModelProvider) recorded() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.models...)
}

func startLifecycleStream(c *Chat, after int64) (*streamRecorder, <-chan struct{}) {
	recorder := newStreamRecorder()
	request := httptest.NewRequest(http.MethodGet, "/events", nil).WithContext(recorder.ctx)
	request.Header.Set(protocol.Header, "3")
	request.Header.Set(protocol.ExtensionsHeader, protocol.NativeTasksExtension)
	done := make(chan struct{})
	go func() {
		defer close(done)
		c.Stream(recorder, request, after)
	}()
	return recorder, done
}

func waitLifecycleStream(t *testing.T, recorder *streamRecorder, expected string) {
	t.Helper()
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	for {
		if strings.Contains(recorder.Snapshot(), expected) {
			return
		}
		select {
		case <-deadline.C:
			t.Fatalf("stream missing %s: %s", expected, recorder.Snapshot())
		case <-ticker.C:
		}
	}
}
