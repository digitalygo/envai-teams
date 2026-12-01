package atp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/chat"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/fakesystem"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/gateway"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/imagegen"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/sprites"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
)

const (
	scenarioProjectID   = "prj_01J5ABCDEFGHJKMNPQRSTVWXYZ"
	scenarioAPIKeyID    = "key_01J5ABCDEFGHJKMNPQRSTVWXYZ"
	scenarioWorkspaceID = "wsp_1"
	scenarioChatID      = "cht_01J5ABCDEFGHJKMNPQRSTVWXYZ"
	scenarioModel       = "model_test"
)

type providerCall struct {
	model    string
	messages []orchestrator.Message
	tools    []orchestrator.Tool
}

type providerHandler func(call providerCall) (orchestrator.ProviderResponse, error)

type testProvider struct {
	mu     sync.Mutex
	parent providerHandler
	child  providerHandler
	calls  []providerCall
}

func hasTool(tools []orchestrator.Tool, name string) bool {
	for _, tool := range tools {
		if tool.Name == name {
			return true
		}
	}
	return false
}

func (p *testProvider) nextHandler(tools []orchestrator.Tool) providerHandler {
	if hasTool(tools, "delegate_task") {
		return p.parent
	}
	return p.child
}

func (p *testProvider) Chat(_ context.Context, model string, messages []orchestrator.Message, tools []orchestrator.Tool) (orchestrator.ProviderResponse, error) {
	call := providerCall{
		model:    model,
		messages: append([]orchestrator.Message(nil), messages...),
		tools:    append([]orchestrator.Tool(nil), tools...),
	}
	p.mu.Lock()
	p.calls = append(p.calls, call)
	h := p.nextHandler(call.tools)
	p.mu.Unlock()
	if h == nil {
		return orchestrator.ProviderResponse{}, errors.New("test provider: unscripted call")
	}
	return h(call)
}

type streamingTestProvider struct {
	*testProvider
}

func (p *streamingTestProvider) ChatStream(ctx context.Context, model string, messages []orchestrator.Message, tools []orchestrator.Tool, onDelta func(string) error) (orchestrator.ProviderResponse, error) {
	res, err := p.Chat(ctx, model, messages, tools)
	if err != nil {
		return res, err
	}
	content := res.Message.Content
	if content != "" {
		mid := len(content) / 2
		if mid > 0 {
			if err := onDelta(content[:mid]); err != nil {
				return orchestrator.ProviderResponse{}, err
			}
		}
		if err := onDelta(content[mid:]); err != nil {
			return orchestrator.ProviderResponse{}, err
		}
	}
	return res, nil
}

type testResolver struct {
	team          orchestrator.TeamDefinition
	model         string
	teamErr       error
	modelErr      error
	contextWindow int
}

func (r *testResolver) ResolveTeam(context.Context, string, string, string) (orchestrator.TeamDefinition, error) {
	return r.team, r.teamErr
}

func (r *testResolver) ResolveOrchestratorModel(context.Context, string, orchestrator.AgentDefinition) (string, error) {
	if r.modelErr != nil {
		return "", r.modelErr
	}
	return r.model, nil
}

func (r *testResolver) ResolveMemberModel(context.Context, orchestrator.AgentDefinition, string) (string, error) {
	return r.model, nil
}

func (r *testResolver) ModelContextWindow(context.Context, string) (int, error) {
	if r.contextWindow > 0 {
		return r.contextWindow, nil
	}
	return 128000, nil
}

type testRegistry struct {
	defs []clienttools.Definition
}

func (r *testRegistry) ForProject(context.Context, string) ([]clienttools.Definition, error) {
	return r.defs, nil
}

type testSigner struct{}

func (testSigner) Sign(context.Context, []byte) (string, string, error) { return "sig", "kid", nil }

type scenarioTitleStore struct {
	mu    sync.Mutex
	title string
}

func (s *scenarioTitleStore) GetChatTitle(context.Context, string, string, string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.title, nil
}

func (s *scenarioTitleStore) SetChatTitle(_ context.Context, _, _, _, title string, initialOnly bool) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if initialOnly && strings.TrimSpace(s.title) != "" {
		return false, nil
	}
	if s.title == title {
		return false, nil
	}
	s.title = title
	return true, nil
}

func scenarioTeam() orchestrator.TeamDefinition {
	return orchestrator.TeamDefinition{
		ID:   "team_test",
		Name: "Scenario team",
		Orchestrator: orchestrator.AgentDefinition{
			ID:                   "agt_orchestrator",
			Name:                 "orchestrator",
			Mode:                 orchestrator.ModePrimary,
			Permissions:          orchestrator.PermissionSet{"read": true, "calculator": true, "execute": true},
			ExternalToolsEnabled: []orchestrator.ToolSpec{{Name: "send_email"}, {Name: "slow_tool"}},
		},
		Members: []orchestrator.Member{{
			Agent: orchestrator.AgentDefinition{
				ID:          "agt_researcher",
				Name:        "researcher",
				Mode:        orchestrator.ModeSubagent,
				Permissions: orchestrator.PermissionSet{"read": true, "calculator": true, "execute": true},
			},
			Role: "leaf",
		}},
	}
}

type harness struct {
	mgr      *chat.Manager
	chat     *chat.Chat
	resolver *testResolver
}

func newHarness(t *testing.T, provider orchestrator.Provider, configure func(*orchestrator.Runtime)) *harness {
	return newHarnessWithFSConfig(t, provider, fakesystem.Config{}, configure)
}

func newHarnessWithFSConfig(t *testing.T, provider orchestrator.Provider, fsCfg fakesystem.Config, configure func(*orchestrator.Runtime)) *harness {
	t.Helper()
	resolver := &testResolver{team: scenarioTeam(), model: scenarioModel}
	rt := orchestrator.NewRuntime(resolver, provider, subagent.Config{SubagentDepth: 1})
	rt.SetClientToolsRegistry(&testRegistry{defs: []clienttools.Definition{
		{
			Name:        "send_email",
			Description: "Send an email",
			Parameters:  json.RawMessage(`{"type":"object","properties":{"to":{"type":"string"}}}`),
			Timeout:     30 * time.Second,
		},
		{
			Name:        "slow_tool",
			Description: "Times out when unresolved",
			Parameters:  json.RawMessage(`{"type":"object"}`),
			Timeout:     20 * time.Millisecond,
		},
	}})
	mem := fakesystem.NewMemory(scenarioWorkspaceID)
	if err := mem.Preseed(map[string][]byte{"/MEMORY.md": []byte("memory content")}); err != nil {
		t.Fatalf("preseed memory: %v", err)
	}
	rt.SetFilesystem(mem)
	if configure != nil {
		configure(rt)
	}
	mgr := chat.NewManager(rt, resolver, chat.Config{
		HeartbeatInterval: 5 * time.Millisecond,
		RequestSigner:     testSigner{},
		FSCfg:             fsCfg,
	})
	t.Cleanup(mgr.Close)
	c, err := mgr.GetOrCreate(context.Background(), scenarioProjectID, scenarioWorkspaceID, scenarioChatID)
	if err != nil {
		t.Fatalf("GetOrCreate() error = %v", err)
	}
	return &harness{mgr: mgr, chat: c, resolver: resolver}
}

func scenarioAuthContext(t *testing.T) context.Context {
	t.Helper()
	ctx, err := auth.WithInternalIdentity(context.Background(), auth.Identity{ProjectID: scenarioProjectID, KeyID: scenarioAPIKeyID}, func(_ context.Context, projectID, keyID string) error {
		if projectID != scenarioProjectID || keyID != scenarioAPIKeyID {
			return auth.ErrInvalidClaims
		}
		return nil
	})
	if err != nil {
		t.Fatalf("create trusted scenario identity: %v", err)
	}
	return ctx
}

func (h *harness) start(t *testing.T, message string) {
	t.Helper()
	if err := h.chat.StartTurn(scenarioAuthContext(t), message); err != nil {
		t.Fatalf("StartTurn(%q) error = %v", message, err)
	}
}

func waitTerminal(t *testing.T, c *chat.Chat, n int) orchestrator.Event {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		count := 0
		for _, e := range c.Replay(0) {
			switch e.Type {
			case orchestrator.EventTurnCompleted, orchestrator.EventTurnCancelled, orchestrator.EventTurnFailed:
				count++
				if count == n {
					return e
				}
			}
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("terminal event #%d never appeared", n)
	return orchestrator.Event{}
}

func waitForType(t *testing.T, c *chat.Chat, typ string) orchestrator.Event {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		for _, e := range c.Replay(0) {
			if e.Type == typ {
				return e
			}
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("event %q never appeared", typ)
	return orchestrator.Event{}
}

func validateEvents(t *testing.T, evs []orchestrator.Event) {
	t.Helper()
	sch := atpSchema(t)
	for _, e := range evs {
		raw, err := json.Marshal(e)
		if err != nil {
			t.Fatalf("marshal event: %v", err)
		}
		var v any
		if err := json.Unmarshal(raw, &v); err != nil {
			t.Fatalf("unmarshal event: %v", err)
		}
		if err := sch.Validate(v); err != nil {
			t.Errorf("event %s does not validate against events.json: %v\n%s", e.Type, err, raw)
		}
	}
}

func respondText(text string) providerHandler {
	return func(providerCall) (orchestrator.ProviderResponse, error) {
		return orchestrator.ProviderResponse{
			Message:          orchestrator.AssistantMessage{Role: "assistant", Content: text},
			PromptTokens:     10,
			CostPresent:      true,
			CompletionTokens: 20,
		}, nil
	}
}

func respondToolCalls(calls ...orchestrator.ToolCall) providerHandler {
	return func(providerCall) (orchestrator.ProviderResponse, error) {
		return orchestrator.ProviderResponse{
			Message:      orchestrator.AssistantMessage{Role: "assistant", ToolCalls: calls},
			PromptTokens: 10,
			CostPresent:  true,
		}, nil
	}
}

func delegateToolCall(id, description, prompt, agentType string, background bool) orchestrator.ToolCall {
	args := map[string]any{"description": description, "prompt": prompt, "subagent_type": agentType}
	if background {
		args["background"] = true
	}
	b, _ := json.Marshal(args)
	return orchestrator.ToolCall{ID: id, Name: "delegate_task", Arguments: string(b)}
}

func lastUserContent(call providerCall) string {
	for i := len(call.messages) - 1; i >= 0; i-- {
		if call.messages[i].Role == "user" {
			return call.messages[i].Content
		}
	}
	return ""
}

func TestScenarioUnionMatchesCapabilities(t *testing.T) {
	t.Parallel()

	var toolsIssued sync.Once
	cancelStarted := make(chan struct{})
	cancelRelease := make(chan struct{})

	childHandler := func(call providerCall) (orchestrator.ProviderResponse, error) {
		if len(call.tools) == 0 {
			return respondText("compact summary")(call)
		}
		toolMessages := 0
		for _, m := range call.messages {
			if m.Role == "tool" {
				toolMessages++
			}
		}
		switch toolMessages {
		case 0:
			return respondToolCalls(orchestrator.ToolCall{ID: "write_1", Name: "write", Arguments: `{"path":"/artifact/scenario.md","content":"scenario"}`})(call)
		case 1:
			return respondToolCalls(orchestrator.ToolCall{ID: "read_1", Name: "read", Arguments: `{"path":"/MEMORY.md"}`})(call)
		default:
			return respondText("child result")(call)
		}
	}

	parentHandler := func(call providerCall) (orchestrator.ProviderResponse, error) {
		message := lastUserContent(call)
		switch {
		case strings.Contains(message, "CANCEL"):
			close(cancelStarted)
			select {
			case <-cancelRelease:
				return orchestrator.ProviderResponse{}, context.Canceled
			case <-time.After(10 * time.Second):
				return orchestrator.ProviderResponse{}, errors.New("cancel release timed out")
			}
		case strings.Contains(message, "FAIL"):
			return orchestrator.ProviderResponse{}, errors.New("provider down")
		}
		var first bool
		toolsIssued.Do(func() {
			first = true
		})
		if !first {
			return respondText("final answer")(call)
		}
		return respondToolCalls(
			delegateToolCall("call_fg", "Read memory", "read memory", "researcher", false),
			delegateToolCall("call_bg", "Count tasks", "count tasks", "researcher", true),
			orchestrator.ToolCall{ID: "call_client", Name: "send_email", Arguments: `{"to":"a@b.c"}`},
			orchestrator.ToolCall{ID: "call_artifact", Name: "generate_image", Arguments: `{"model":"test/image","prompt":"report image"}`},
		)(call)
	}

	files := map[string]string{"/workspaces/" + scenarioWorkspaceID + "/MEMORY.md": "memory content"}
	var filesMu sync.Mutex
	ffsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		filesMu.Lock()
		defer filesMu.Unlock()
		var body map[string]any
		if r.Body != nil {
			_ = json.NewDecoder(r.Body).Decode(&body)
		}
		target, _ := body["path"].(string)
		w.Header().Set("Content-Type", "application/json")
		switch path.Base(r.URL.Path) {
		case "mkdir":
			_ = json.NewEncoder(w).Encode(map[string]any{"response": "", "truncated": false})
		case "write_file":
			content, _ := body["content_text"].(string)
			files[target] = content
			_ = json.NewEncoder(w).Encode(map[string]any{
				"response":  "",
				"truncated": false,
				"mutation":  map[string]any{"kind": "created", "path": target, "file_id": strings.Repeat("a", 64)},
			})
		case "read_file":
			if content, ok := files[target]; ok {
				_ = json.NewEncoder(w).Encode(map[string]any{"response": content})
			} else {
				_ = json.NewEncoder(w).Encode(map[string]any{"response": "read_file: " + target + ": No such file or directory"})
			}
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer ffsSrv.Close()

	provider := &testProvider{parent: parentHandler, child: childHandler}
	fsCfg := fakesystem.Config{APIURL: ffsSrv.URL, HTTPTimeout: 5 * time.Second}
	h := newHarnessWithFSConfig(t, &streamingTestProvider{provider}, fsCfg, func(rt *orchestrator.Runtime) {
		rt.SetCompaction(orchestrator.CompactionConfig{ContextWindowTokens: 60, Threshold: 0.5})
		rt.SetChatTitleStore(&scenarioTitleStore{})
		rt.SetImageGenerator(scenarioImageGenerator{})
	})

	h.resolver.team.Orchestrator.ToolsEnabled = []orchestrator.ToolSpec{{Name: "generate_image"}}
	h.resolver.team.Orchestrator.Permissions["write"] = true
	for i := range h.resolver.team.Members {
		h.resolver.team.Members[i].Agent.Permissions["write"] = true
	}
	h.resolver.contextWindow = 60
	h.start(t, "Prima richiesta")
	wakeup := orchestrator.NewEvent(orchestrator.EventChatCronWakeup, nil, map[string]any{
		"cron_id":       "cron_01J5ABCDEFGHJKMNPQRSTVWXYZ",
		"occurrence_id": "occ_01J5ABCDEFGHJKMNPQRSTVWXYZ",
		"scheduled_at":  time.Now().UTC().Format(time.RFC3339Nano),
		"delivered_at":  time.Now().UTC().Format(time.RFC3339Nano),
		"prompt":        "scheduled prompt",
		"target_mode":   "same_chat",
	})
	if _, injected, err := h.chat.DeliverSynthetic(context.Background(), "scheduled prompt", chat.DeliveryOptions{
		Event: &wakeup,
		Admission: func(_ context.Context, _ string, mode chat.DeliveryMode, event *orchestrator.Event) error {
			if mode != chat.DeliveryModeInjected {
				t.Errorf("delivery mode = %q, want injected", mode)
			}
			event.Payload["dispatch_mode"] = "turn_injected"
			return nil
		},
	}); err != nil || !injected {
		t.Fatalf("DeliverSynthetic() = injected %v, error %v", injected, err)
	}
	request := waitForType(t, h.chat, orchestrator.EventAgentToolRequest)
	if err := h.chat.SteerTurn("vai avanti", "", "key_actor"); err != nil {
		t.Fatalf("SteerTurn() error = %v", err)
	}
	callID, _ := request.Payload["call_id"].(string)
	if callID == "" {
		t.Fatal("agent.tool.request without call_id")
	}
	if err := h.chat.ResolveClientTool(callID, `{"sent":true}`, false, "key_actor"); err != nil {
		t.Fatalf("ResolveClientTool() error = %v", err)
	}
	waitTerminal(t, h.chat, 1)
	waitForType(t, h.chat, "task.completed")
	waitForType(t, h.chat, "chat.delivery.delivered")
	waitTerminal(t, h.chat, 2)

	h.start(t, "CANCEL please")
	<-cancelStarted
	if err := h.chat.CancelTurn("key_actor"); err != nil {
		t.Fatalf("CancelTurn() error = %v", err)
	}
	close(cancelRelease)
	waitTerminal(t, h.chat, 3)

	h.start(t, "FAIL please")
	waitTerminal(t, h.chat, 4)

	h.start(t, strings.Repeat("compaction payload ", 40))
	waitTerminal(t, h.chat, 5)

	events := append(h.chat.Replay(0), nativeFailureAndCancellationEvents(t)...)
	validateEvents(t, events)

	emitted := make(map[string]bool)
	for _, e := range events {
		emitted[e.Type] = true
	}
	emitted[orchestrator.EventPing] = true
	emitted[orchestrator.EventBillingLimitReached] = true
	emitted[orchestrator.EventBillingCreditExhausted] = true

	advertised := make(map[string]bool)
	for _, typ := range gateway.CapabilitiesWithExtensions(3, true).EventTypes {
		advertised[typ] = true
	}
	for typ := range emitted {
		if !advertised[typ] {
			t.Errorf("scenario emitted %q which capabilities does not advertise", typ)
		}
	}
	for typ := range advertised {
		if !emitted[typ] {
			t.Errorf("capabilities advertises %q which the scenario never emitted", typ)
		}
	}
	if len(emitted) != 30 {
		t.Errorf("scenario union size = %d, want 30", len(emitted))
	}
}

func TestSSEFramesAreRealSerializedEvents(t *testing.T) {
	t.Parallel()

	provider := &testProvider{parent: respondText("ciao"), child: respondText("child")}
	h := newHarness(t, &streamingTestProvider{provider}, nil)
	h.start(t, "Ciao")
	firstTerminal := waitTerminal(t, h.chat, 1)
	wakeup := orchestrator.NewEvent(orchestrator.EventChatCronWakeup, nil, map[string]any{
		"cron_id":       "cron_01J5ABCDEFGHJKMNPQRSTVWXYZ",
		"occurrence_id": "occ_01J5ABCDEFGHJKMNPQRSTVWXYZ",
		"scheduled_at":  time.Now().UTC().Format(time.RFC3339Nano),
		"delivered_at":  time.Now().UTC().Format(time.RFC3339Nano),
		"prompt":        "scheduled prompt",
		"target_mode":   "same_chat",
	})
	if _, injected, err := h.chat.DeliverSynthetic(scenarioAuthContext(t), "scheduled prompt", chat.DeliveryOptions{
		Event:  &wakeup,
		Source: "cron",
		Admission: func(_ context.Context, _ string, mode chat.DeliveryMode, event *orchestrator.Event) error {
			if mode != chat.DeliveryModeNewTurn {
				return errors.New("idle cron wakeup did not start a turn")
			}
			event.Payload["dispatch_mode"] = "turn_started"
			return nil
		},
	}); err != nil || injected {
		t.Fatalf("DeliverSynthetic() = injected %v, error %v", injected, err)
	}
	waitTerminal(t, h.chat, 2)
	after := firstTerminal.Seq

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.chat.Stream(w, r, after)
	}))
	defer server.Close()

	resp, err := http.Get(server.URL)
	if err != nil {
		t.Fatalf("GET stream: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("content-type = %q, want text/event-stream", ct)
	}

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 256<<10), 256<<10)
	var frames []orchestrator.Event
	deadline := time.After(10 * time.Second)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for scanner.Scan() {
			line := scanner.Text()
			if !strings.HasPrefix(line, "data: ") {
				continue
			}
			var e orchestrator.Event
			if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &e); err != nil {
				t.Errorf("SSE frame is not a valid event: %v", err)
				return
			}
			frames = append(frames, e)
			switch e.Type {
			case orchestrator.EventTurnCompleted, orchestrator.EventTurnCancelled, orchestrator.EventTurnFailed:
				return
			}
		}
	}()

	select {
	case <-done:
	case <-deadline:
		t.Fatal("SSE terminal frame never arrived")
	}
	if len(frames) < 6 {
		t.Fatalf("SSE frame count = %d, want the full turn replay", len(frames))
	}
	validateEvents(t, frames)
	last := frames[len(frames)-1]
	if last.Seq != after+int64(len(frames)) {
		t.Errorf("last SSE seq = %d, want %d", last.Seq, after+int64(len(frames)))
	}
	if last.TurnID == nil || !strings.HasPrefix(*last.TurnID, "cmpl_") {
		t.Errorf("last SSE turn_id = %v, want a cmpl_ id", last.TurnID)
	}
}

func TestChatTitleUpdatedOrderAndEnvelope(t *testing.T) {
	t.Parallel()

	store := &scenarioTitleStore{}
	provider := &testProvider{parent: respondText("risposta"), child: respondText("Titolo automatico")}
	h := newHarness(t, provider, func(rt *orchestrator.Runtime) {
		rt.SetChatTitleStore(store)
	})
	h.start(t, "Come posso ordinare la mia libreria?")
	terminal := waitTerminal(t, h.chat, 1)

	events := h.chat.Replay(0)
	validateEvents(t, events)

	titleIndex, startedIndex, firstDeltaIndex := -1, -1, -1
	var titleEvent orchestrator.Event
	for i, e := range events {
		switch e.Type {
		case orchestrator.EventChatTitleUpdated:
			if titleIndex >= 0 {
				t.Fatal("chat.title.updated emitted more than once")
			}
			titleEvent = e
			titleIndex = i
		case orchestrator.EventAgentStarted:
			if startedIndex < 0 {
				startedIndex = i
			}
		case orchestrator.EventAgentTextDelta:
			if firstDeltaIndex < 0 {
				firstDeltaIndex = i
			}
		}
	}
	if titleIndex < 0 {
		t.Fatal("chat.title.updated never emitted")
	}
	if startedIndex < 0 || titleIndex < startedIndex {
		t.Errorf("agent.started index = %d, title index = %d, want agent.started before chat.title.updated", startedIndex, titleIndex)
	}
	if firstDeltaIndex >= 0 && firstDeltaIndex < titleIndex {
		t.Errorf("first agent.text.delta index = %d, title index = %d, want chat.title.updated before the first delta", firstDeltaIndex, titleIndex)
	}
	if titleEvent.Agent != nil {
		t.Errorf("chat.title.updated agent = %+v, want null", titleEvent.Agent)
	}
	if titleEvent.TurnID == nil || terminal.Payload["turn_id"] != *titleEvent.TurnID {
		t.Errorf("chat.title.updated turn_id = %v, want the terminal turn id %v", titleEvent.TurnID, terminal.Payload["turn_id"])
	}
	if len(titleEvent.Payload) != 1 || titleEvent.Payload["title"] != "Titolo automatico" {
		t.Errorf("chat.title.updated data = %+v, want exactly {title: Titolo automatico}", titleEvent.Payload)
	}
	if got := terminalCount(events); got != 1 {
		t.Errorf("terminal count = %d, want 1", got)
	}
}

func TestStreamingAndSequentialTurnsStaySchemaValid(t *testing.T) {
	t.Parallel()

	provider := &testProvider{parent: respondText("risposta"), child: respondText("child")}
	h := newHarness(t, &streamingTestProvider{provider}, nil)
	h.start(t, "Prima")
	waitTerminal(t, h.chat, 1)
	h.start(t, "Seconda")
	waitTerminal(t, h.chat, 2)

	events := h.chat.Replay(0)
	validateEvents(t, events)
	for i := 1; i < len(events); i++ {
		if events[i].Seq <= events[i-1].Seq {
			t.Fatalf("seq not monotonic: %d after %d", events[i].Seq, events[i-1].Seq)
		}
		if events[i].TurnID == nil {
			t.Fatalf("event %s at %d has null turn_id", events[i].Type, events[i].Seq)
		}
	}
	if events[0].Type != orchestrator.EventTurnStarted {
		t.Errorf("first event = %q, want turn.started", events[0].Type)
	}
}

func TestNonStreamingProviderStaysSchemaValid(t *testing.T) {
	t.Parallel()

	provider := &testProvider{parent: respondText("non streaming"), child: respondText("child")}
	h := newHarness(t, provider, nil)
	h.start(t, "Ciao")
	waitTerminal(t, h.chat, 1)
	validateEvents(t, h.chat.Replay(0))
	if got := len(eventsOfType(h.chat.Replay(0), orchestrator.EventAgentTextDone)); got != 1 {
		t.Errorf("agent.text.done count = %d, want 1", got)
	}
}

func eventsOfType(evs []orchestrator.Event, typ string) []orchestrator.Event {
	out := make([]orchestrator.Event, 0)
	for _, e := range evs {
		if e.Type == typ {
			out = append(out, e)
		}
	}
	return out
}

type countingExecutor struct {
	mu    sync.Mutex
	calls int
}

func (e *countingExecutor) Exec(_ context.Context, _ sprites.ExecRequest) (sprites.ExecResult, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.calls++
	if e.calls == 2 {
		return sprites.ExecResult{}, errors.New("executor down")
	}
	return sprites.ExecResult{Stdout: "ok", ExitCode: 0, CPUMs: 7, RAMGBMs: 3}, nil
}

func TestToolKindScenariosStaySchemaValid(t *testing.T) {
	t.Parallel()

	var parentCalls, childCalls int
	parent := func(call providerCall) (orchestrator.ProviderResponse, error) {
		parentCalls++
		switch parentCalls {
		case 1:
			return respondToolCalls(delegateToolCall("delegate_1", "Tools", "run tools", "researcher", false))(call)
		case 3:
			return respondToolCalls(
				orchestrator.ToolCall{ID: "client_err", Name: "send_email", Arguments: `{"to":"a@b.c"}`},
				orchestrator.ToolCall{ID: "client_timeout", Name: "slow_tool", Arguments: `{}`},
			)(call)
		default:
			return respondText("fine")(call)
		}
	}
	child := func(call providerCall) (orchestrator.ProviderResponse, error) {
		childCalls++
		switch childCalls {
		case 1:
			return respondToolCalls(orchestrator.ToolCall{ID: "read_err", Name: "read", Arguments: `{"path":"/missing"}`})(call)
		case 2:
			return respondToolCalls(orchestrator.ToolCall{ID: "calc_err", Name: "calculator", Arguments: `{"expression":"1//"}`})(call)
		case 3:
			return respondToolCalls(orchestrator.ToolCall{ID: "exec_ok", Name: "execute", Arguments: `{"code":"print(1)","language":"python"}`})(call)
		case 4:
			return respondToolCalls(orchestrator.ToolCall{ID: "exec_err", Name: "execute", Arguments: `{"code":"print(2)","language":"python"}`})(call)
		default:
			return respondText("tools done")(call)
		}
	}
	provider := &testProvider{parent: parent, child: child}
	executor := &countingExecutor{}
	h := newHarness(t, provider, func(rt *orchestrator.Runtime) {
		rt.SetCodeExecutor(executor)
	})

	h.start(t, "tools")
	waitTerminal(t, h.chat, 1)

	h.start(t, "clients")
	if err := h.chat.ResolveClientTool(clientRequestIDAt(t, h.chat, 0), `{"sent":false}`, true, "key_actor"); err != nil {
		t.Fatalf("ResolveClientTool() error = %v", err)
	}
	waitTerminal(t, h.chat, 2)

	events := h.chat.Replay(0)
	validateEvents(t, events)

	kinds := map[string]int{}
	for _, e := range eventsOfType(events, orchestrator.EventAgentToolStart) {
		kind, _ := e.Payload["kind"].(string)
		kinds[kind]++
	}
	if kinds[orchestrator.ToolKindKnowledge] != 1 || kinds[orchestrator.ToolKindServer] != 1 || kinds[orchestrator.ToolKindCode] != 2 {
		t.Errorf("tool kinds = %v, want 1 knowledge, 1 server, 2 code", kinds)
	}
	errs := 0
	for _, e := range eventsOfType(events, orchestrator.EventAgentToolComplete) {
		if isErr, _ := e.Payload["is_error"].(bool); isErr {
			errs++
		}
	}
	if errs != 3 {
		t.Errorf("tool errors = %d, want 3 (read, calculator, execute)", errs)
	}
	completes := eventsOfType(events, orchestrator.EventAgentToolComplete)
	if len(completes) != 4 {
		t.Fatalf("agent.tool.complete count = %d, want 4", len(completes))
	}
	results := eventsOfType(events, orchestrator.EventAgentToolResult)
	if len(results) != 2 {
		t.Fatalf("agent.tool.result count = %d, want 2", len(results))
	}
	for _, r := range results {
		if err, _ := r.Payload["is_error"].(bool); !err {
			t.Errorf("agent.tool.result is_error = %v, want true", r.Payload["is_error"])
		}
	}
	if out, _ := results[1].Payload["output"].(string); !strings.Contains(out, "tool_timeout") {
		t.Errorf("timeout result output = %q, want tool_timeout", out)
	}
	requests := eventsOfType(events, orchestrator.EventAgentToolRequest)
	if len(requests) != 2 {
		t.Fatalf("agent.tool.request count = %d, want 2", len(requests))
	}
}

func clientRequestIDAt(t *testing.T, c *chat.Chat, index int) string {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		var requests []orchestrator.Event
		for _, e := range c.Replay(0) {
			if e.Type == orchestrator.EventAgentToolRequest {
				requests = append(requests, e)
			}
		}
		if len(requests) > index {
			id, _ := requests[index].Payload["call_id"].(string)
			if id != "" {
				return id
			}
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("agent.tool.request #%d never appeared", index)
	return ""
}

func waitEventCount(t *testing.T, c *chat.Chat, eventType string, count int) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if len(eventsOfType(c.Replay(0), eventType)) >= count {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("expected%d %s events", count, eventType)
}

func nativeFailureAndCancellationEvents(t *testing.T) []orchestrator.Event {
	t.Helper()
	var events []orchestrator.Event
	for _, cancelTask := range []bool{false, true} {
		release := make(chan struct{})
		var once sync.Once
		provider := &testProvider{parent: func(call providerCall) (orchestrator.ProviderResponse, error) {
			first := false
			once.Do(func() { first = true })
			if first {
				return respondToolCalls(delegateToolCall("bg", "work", "work", "researcher", true))(call)
			}
			return respondText("final")(call)
		}, child: func(providerCall) (orchestrator.ProviderResponse, error) {
			if cancelTask {
				<-release
			}
			return orchestrator.ProviderResponse{}, errors.New("child failure")
		}}
		h := newHarness(t, provider, nil)
		h.start(t, "start")
		started := waitForType(t, h.chat, "task.started")
		if cancelTask {
			taskID, _ := started.Payload["task_id"].(string)
			if !h.chat.CancelTask(taskID, false) {
				t.Fatal("native task not found for cancellation")
			}
			close(release)
			waitForType(t, h.chat, "task.cancelled")
			waitTerminal(t, h.chat, 1)
		} else {
			close(release)
			waitForType(t, h.chat, "task.failed")
			waitTerminal(t, h.chat, 2)
		}
		events = append(events, h.chat.Replay(0)...)
	}
	return events
}

type scenarioImageGenerator struct{}

func (scenarioImageGenerator) Generate(context.Context, string, imagegen.Request) (imagegen.Result, error) {
	return imagegen.Result{GenerationID: "igr_01J5ABCDEFGHJKMNPQRSTVWXYZ", ExpiresAt: time.Now().Add(time.Hour), Artifacts: []imagegen.Artifact{{ID: "art_01J5ABCDEFGHJKMNPQRSTVWXYZ", Name: "image.png", MediaType: "image/png", Size: 10}}}, nil
}
