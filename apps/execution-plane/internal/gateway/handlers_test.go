package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/chat"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
	"github.com/go-chi/chi/v5"
)

type mutableTargetResolver struct {
	mu        sync.Mutex
	available bool
	err       error
}

func (r *mutableTargetResolver) ResolveChatTarget(_ context.Context, chatID, projectID string) (auth.ChatTarget, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.err != nil {
		return auth.ChatTarget{}, r.err
	}
	if !r.available || chatID != "cht_1" || projectID != "prj_test" {
		return auth.ChatTarget{}, auth.ErrChatNotFound
	}
	return auth.ChatTarget{ChatID: chatID, ProjectID: projectID, WorkspaceID: "wsp_1", TeamID: "team_1"}, nil
}

func TestCachedChatRechecksProjectAndDeletionBeforeUse(t *testing.T) {
	a, manager, _ := newToolAPI(t, time.Hour)
	resolver := &mutableTargetResolver{available: true}
	a.authDB = resolver
	if _, err := manager.GetOrCreate(context.Background(), "prj_test", "wsp_1", "cht_1"); err != nil {
		t.Fatal(err)
	}
	router := chi.NewRouter()
	router.Get("/api/v1/chats/{chat_id}", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := a.chatByRequest(w, r); ok {
			w.WriteHeader(http.StatusOK)
		}
	})
	serve := func(projectID string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/chats/cht_1", nil)
		req = req.WithContext(auth.WithIdentity(req.Context(), auth.Identity{ProjectID: projectID, KeyID: "key_test"}))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}
	if rec := serve("prj_test"); rec.Code != http.StatusOK {
		t.Fatalf("cached authorized project status = %d", rec.Code)
	}
	if rec := serve("prj_other"); rec.Code != http.StatusNotFound {
		t.Fatalf("foreign project using cached chat status = %d", rec.Code)
	}
	resolver.mu.Lock()
	resolver.available = false
	resolver.mu.Unlock()
	if rec := serve("prj_test"); rec.Code != http.StatusNotFound {
		t.Fatalf("deleted chat using cached state status = %d", rec.Code)
	}
}

type unavailableParentChecker struct{}

func (unavailableParentChecker) CheckChatParents(context.Context, []auth.ChatTarget) (map[string]bool, error) {
	return nil, auth.ErrDatabase
}

func TestChatByRequestFailsClosedOnCacheParentCheckError(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	resolver := &gwFakeResolver{team: gwTeam(), model: "model_test"}
	manager := chat.NewManager(orchestrator.NewRuntime(resolver, &gwProvider{}, subagent.Config{SubagentDepth: 1}), resolver, chat.Config{ParentLiveness: unavailableParentChecker{}, LifecycleContext: ctx})
	t.Cleanup(manager.Close)
	api := &api{mgr: manager, authDB: gwTargetResolver{}}
	router := chi.NewRouter()
	router.Get("/api/v1/chats/{chat_id}", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := api.chatByRequest(w, r); ok {
			w.WriteHeader(http.StatusOK)
		}
	})
	request := httptest.NewRequest(http.MethodGet, "/api/v1/chats/cht_1", nil)
	request = request.WithContext(auth.WithIdentity(request.Context(), auth.Identity{ProjectID: "prj_test", KeyID: "key_test"}))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("cache parent database error status = %d, want %d", response.Code, http.StatusServiceUnavailable)
	}
	if _, cached := manager.Get("cht_1"); cached {
		t.Fatal("chat was cached after the cache parent check error")
	}
}

func TestChatByRequestFailsClosedOnParentDatabaseError(t *testing.T) {
	api, manager, _ := newToolAPI(t, time.Hour)
	api.authDB = &mutableTargetResolver{err: auth.ErrDatabase}
	router := chi.NewRouter()
	router.Get("/api/v1/chats/{chat_id}", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := api.chatByRequest(w, r); ok {
			w.WriteHeader(http.StatusOK)
		}
	})
	request := httptest.NewRequest(http.MethodGet, "/api/v1/chats/cht_1", nil)
	request = request.WithContext(auth.WithIdentity(request.Context(), auth.Identity{ProjectID: "prj_test", KeyID: "key_test"}))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("parent database error status = %d, want %d", response.Code, http.StatusServiceUnavailable)
	}
	if _, cached := manager.Get("cht_1"); cached {
		t.Fatal("chat was cached after the parent database error")
	}
}

func TestForkChatKeepsCallerProjectScope(t *testing.T) {
	api, manager := newRestoreAPI(t, newGWContextStore())
	request := v3TestRequest(http.MethodPost, "/api/v1/atp/v3/chats/cht_1/fork", strings.NewReader(`{"destination_chat_id":"cht_2"}`))
	request = request.WithContext(auth.WithIdentity(request.Context(), auth.Identity{ProjectID: "prj_test", KeyID: "key_test"}))
	router := chi.NewRouter()
	router.Post("/api/v1/atp/v3/chats/{chat_id}/fork", http.HandlerFunc(api.forkChat))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("fork status = %d, body %s", response.Code, response.Body.String())
	}
	destination, ok := manager.Get("cht_2")
	if !ok || destination.ProjectID() != "prj_test" || destination.WorkspaceID() != "wsp_1" {
		t.Fatalf("destination project/workspace = %v", destination)
	}
}

func TestCapabilitiesContract(t *testing.T) {
	a := &api{}
	rec := httptest.NewRecorder()
	req := v3TestRequest(http.MethodGet, "/api/v1/capabilities", nil)
	a.capabilities(rec, req)

	var body struct {
		ProtocolVersion int      `json:"protocol_version"`
		Families        []string `json:"families"`
		EventTypes      []string `json:"event_types"`
		ToolKinds       []string `json:"tool_kinds"`
		Features        []string `json:"features"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode capabilities: %v", err)
	}
	if body.ProtocolVersion != 2 {
		t.Errorf("protocol_version = %d, want 2", body.ProtocolVersion)
	}

	if len(body.Families) != 3 || body.Families[0] != "turn" || body.Families[1] != "agent" || body.Families[2] != "chat" {
		t.Errorf("families = %v, want [turn agent chat]", body.Families)
	}

	wantEvents := []string{
		"ping",
		"turn.started",
		"chat.title.updated",
		"chat.cron.wakeup",
		"billing.limit_reached",
		"billing.credit_exhausted",
		"turn.completed",
		"turn.cancelled",
		"turn.failed",
		"turn.steered",
		"agent.started",
		"agent.text.delta",
		"agent.text.done",
		"agent.delegated",
		"agent.tool.start",
		"agent.tool.complete",
		"agent.tool.request",
		"agent.tool.result",
		"agent.context.compacting",
		"agent.context.compacted",
		"agent.done",
	}
	if len(body.EventTypes) != len(wantEvents) {
		t.Fatalf("event_types = %v, want exactly %v", body.EventTypes, wantEvents)
	}
	for i, want := range wantEvents {
		if body.EventTypes[i] != want {
			t.Errorf("event_types[%d] = %q, want %q", i, body.EventTypes[i], want)
		}
	}

	wantKinds := []string{"server", "client", "knowledge", "code"}
	if len(body.ToolKinds) != len(wantKinds) {
		t.Errorf("tool_kinds = %v, want %v", body.ToolKinds, wantKinds)
	}

	wantFeatures := []string{"replay", "fork", "restore", "ping", "background_delegation", "client_tools", "chat_title", "cron"}
	if len(body.Features) != len(wantFeatures) {
		t.Fatalf("features = %v, want exactly %v", body.Features, wantFeatures)
	}
	for i, want := range wantFeatures {
		if body.Features[i] != want {
			t.Errorf("features[%d] = %q, want %q", i, body.Features[i], want)
		}
	}
	for _, f := range body.Features {
		if f == "steer" {
			t.Error("features still advertise steer (recording-only endpoint)")
		}
		if f == "approval" {
			t.Error("features still advertise approval (unavailable)")
		}
	}
}

func TestCapabilitiesMatchesEmittedEventTypes(t *testing.T) {
	caps := Capabilities()
	if len(caps.EventTypes) != 21 {
		t.Fatalf("emitted event type count = %d, want 21", len(caps.EventTypes))
	}
	seen := make(map[string]bool, len(caps.EventTypes))
	for _, e := range caps.EventTypes {
		if seen[e] {
			t.Errorf("duplicate advertised event type %q", e)
		}
		seen[e] = true
	}
}

func TestSteerChatTargetValidation(t *testing.T) {
	t.Parallel()

	a, mgr, _ := newToolAPI(t, time.Hour)
	openToolTurn(t, a, mgr)

	serveSteer := func(body string) *httptest.ResponseRecorder {
		req := v3TestRequest(http.MethodPost, "/api/v1/atp/v3/chats/cht_1/steer", strings.NewReader(body))
		req = req.WithContext(auth.WithIdentity(context.Background(), auth.Identity{ProjectID: "prj_test", KeyID: "key_test"}))
		r := chi.NewRouter()
		r.Post("/api/v1/atp/v3/chats/{chat_id}/steer", http.HandlerFunc(a.steerChat))
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec
	}

	for _, body := range []string{
		`{"text":"guida","target_agent_id":"not-an-agent"}`,
		`{"text":"guida","target_agent_id":"ag_short"}`,
		`{"text":"guida","target_agent_id":""}`,
	} {
		rec := serveSteer(body)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("malformed target status = %d, want 422; body %s", rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), `"validation_error"`) {
			t.Errorf("malformed target body = %s, want validation_error", rec.Body.String())
		}
	}
	if c, ok := mgr.Get("cht_1"); ok {
		for _, e := range c.Replay(0) {
			if e.Type == orchestrator.EventTurnSteered {
				t.Fatal("a malformed steer recorded a turn.steered event")
			}
		}
	}

	if rec := serveSteer(`{"text":"guida"}`); rec.Code != http.StatusAccepted {
		t.Fatalf("absent target status = %d, want 202; body %s", rec.Code, rec.Body.String())
	}
	if rec := serveSteer(`{"text":"guida","target_agent_id":null}`); rec.Code != http.StatusAccepted {
		t.Fatalf("null target status = %d, want 202; body %s", rec.Code, rec.Body.String())
	}
	if rec := serveSteer(`{"text":"guida","target_agent_id":"` + orchestrator.NewInstanceID() + `"}`); rec.Code != http.StatusAccepted {
		t.Fatalf("valid target status = %d, want 202; body %s", rec.Code, rec.Body.String())
	}
	steered := eventsOfTypeFromChat(t, mgr, orchestrator.EventTurnSteered)
	if len(steered) != 3 {
		t.Fatalf("turn.steered count = %d, want 3 (absent, null and targeted)", len(steered))
	}
	if _, ok := steered[0].Payload["target_agent_id"]; ok {
		t.Errorf("absent-target steer payload = %v, want no target_agent_id", steered[0].Payload)
	}
	if _, ok := steered[1].Payload["target_agent_id"]; ok {
		t.Errorf("null-target steer payload = %v, want no target_agent_id", steered[1].Payload)
	}
	if _, ok := steered[2].Payload["target_agent_id"]; !ok {
		t.Errorf("targeted steer payload = %v, want target_agent_id", steered[2].Payload)
	}
}

func eventsOfTypeFromChat(t *testing.T, mgr *chat.Manager, typ string) []orchestrator.Event {
	t.Helper()
	c, ok := mgr.Get("cht_1")
	if !ok {
		t.Fatal("chat cht_1 not resident")
	}
	out := make([]orchestrator.Event, 0)
	for _, e := range c.Replay(0) {
		if e.Type == typ {
			out = append(out, e)
		}
	}
	return out
}

func TestMessagesChatDraining(t *testing.T) {
	t.Parallel()

	a, mgr, _ := newToolAPI(t, time.Hour)
	mgr.BeginDrain()

	req := v3TestRequest(http.MethodPost, "/api/v1/atp/v3/chats/cht_1/messages", strings.NewReader(`{"message":"x"}`))
	req = req.WithContext(auth.WithIdentity(context.Background(), auth.Identity{ProjectID: "prj_test", KeyID: "key_test"}))
	r := chi.NewRouter()
	r.Post("/api/v1/atp/v3/chats/{chat_id}/messages", http.HandlerFunc(a.messagesChat))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503; body %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"server_error"`) {
		t.Errorf("body = %s, want server_error type", rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"gateway_draining"`) {
		t.Errorf("body = %s, want gateway_draining code", rec.Body.String())
	}
	c, ok := mgr.Get("cht_1")
	if !ok {
		t.Fatal("chat cht_1 not resident after the draining request")
	}
	if c.TurnInProgress() {
		t.Error("draining gateway started a turn")
	}
	if got := len(eventsOfTypeFromChat(t, mgr, orchestrator.EventTurnStarted)); got != 0 {
		t.Errorf("turn.started count = %d, want 0", got)
	}
}

// gwToolRegistry is a stub clienttools.Registry for gateway tests: it serves
// the configured definitions without any database.
type gwToolRegistry struct {
	defs []clienttools.Definition
}

func (r *gwToolRegistry) ForProject(context.Context, string) ([]clienttools.Definition, error) {
	return r.defs, nil
}

// gwTestSigner is a stub clienttools.RequestSigner for gateway tests.
type gwTestSigner struct{}

func (gwTestSigner) Sign(context.Context, []byte) (string, string, error) { return "sig", "kid", nil }

// gwHoldToolProvider serves one provider response then blocks on release for
// every later call, keeping the turn alive while tests inspect the broker.
type gwHoldToolProvider struct {
	mu       sync.Mutex
	calls    int
	first    orchestrator.ProviderResponse
	second   orchestrator.ProviderResponse
	release  chan struct{}
	released bool
}

func (p *gwHoldToolProvider) Chat(ctx context.Context, _ string, _ []orchestrator.Message, _ []orchestrator.Tool) (orchestrator.ProviderResponse, error) {
	p.mu.Lock()
	first := p.calls == 0
	p.calls++
	p.mu.Unlock()
	if first {
		return p.first, nil
	}
	select {
	case <-p.release:
		return p.second, nil
	case <-ctx.Done():
		return orchestrator.ProviderResponse{}, ctx.Err()
	}
}

// releaseOnce unblocks the provider's second call; idempotent so test
// cleanup and the test body can both release safely.
func (p *gwHoldToolProvider) releaseOnce() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.released {
		close(p.release)
		p.released = true
	}
}

// newToolAPI wires an api over a real chat.Manager whose runtime resolves
// the send_email client tool with the given timeout. The provider serves one
// tool call and then holds the turn until released, so tests can resolve the
// pending call while the turn stays alive.
func newToolAPI(t *testing.T, timeout time.Duration) (*api, *chat.Manager, *gwHoldToolProvider) {
	t.Helper()
	team := gwTeam()
	team.Orchestrator.ExternalToolsEnabled = []orchestrator.ToolSpec{{Name: "send_email"}}
	resolver := &gwFakeResolver{team: team, model: "model_test"}
	provider := &gwHoldToolProvider{
		first: orchestrator.ProviderResponse{
			Message: orchestrator.AssistantMessage{
				Role:      "assistant",
				ToolCalls: []orchestrator.ToolCall{{ID: "call_1", Name: "send_email", Arguments: `{}`}},
			},
			PromptTokens:     5,
			CompletionTokens: 3,
			Model:            "model_test",
		},
		second: orchestrator.ProviderResponse{
			Message:          orchestrator.AssistantMessage{Role: "assistant", Content: "ok"},
			PromptTokens:     5,
			CompletionTokens: 3,
			Model:            "model_test",
		},
		release: make(chan struct{}),
	}
	rt := orchestrator.NewRuntime(resolver, provider, subagent.Config{SubagentDepth: 1})
	rt.SetClientToolsRegistry(&gwToolRegistry{defs: []clienttools.Definition{{
		Name:        "send_email",
		Description: "Send an email",
		Parameters:  json.RawMessage(`{"type":"object","properties":{"to":{"type":"string"}}}`),
		Timeout:     timeout,
	}}})
	mgr := chat.NewManager(rt, resolver, chat.Config{RequestSigner: gwTestSigner{}})
	t.Cleanup(provider.releaseOnce)
	return &api{mgr: mgr, authDB: gwTargetResolver{}}, mgr, provider
}

// waitForGatewayEvent polls the chat replay buffer until an event of the
// given type appears and returns it.
func waitForGatewayEvent(t *testing.T, mgr *chat.Manager, typ string) orchestrator.Event {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if c, ok := mgr.Get("cht_1"); ok {
			for _, e := range c.Replay(0) {
				if e.Type == typ {
					return e
				}
			}
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("no %s event buffered", typ)
	return orchestrator.Event{}
}

// openToolTurn opens a turn on cht_1 via the messages endpoint and returns
// the call_id of the pending send_email client tool call, once the
// agent.tool.request event is buffered.
func openToolTurn(t *testing.T, a *api, mgr *chat.Manager) string {
	t.Helper()
	msgReq := v3TestRequest(http.MethodPost, "/api/v1/atp/v3/chats/cht_1/messages", strings.NewReader(`{"message":"send the email"}`))
	msgReq = msgReq.WithContext(auth.WithIdentity(context.Background(), auth.Identity{ProjectID: "prj_test", KeyID: "key_test"}))
	msgRec := httptest.NewRecorder()
	msgRouter := chi.NewRouter()
	msgRouter.Post("/api/v1/atp/v3/chats/{chat_id}/messages", http.HandlerFunc(a.messagesChat))
	msgRouter.ServeHTTP(msgRec, msgReq)
	if msgRec.Code != http.StatusAccepted {
		t.Fatalf("messages status = %d, want 202; body %s", msgRec.Code, msgRec.Body.String())
	}
	e := waitForGatewayEvent(t, mgr, orchestrator.EventAgentToolRequest)
	callID, _ := e.Payload["call_id"].(string)
	if callID == "" {
		t.Fatal("agent.tool.request without call_id")
	}
	return callID
}

// toolOutputRequest builds an authenticated tool-output POST for chatID with
// the given raw body.
func toolOutputRequest(t *testing.T, chatID, body string) *http.Request {
	t.Helper()
	req := v3TestRequest(http.MethodPost, "/api/v1/atp/v3/chats/"+chatID+"/tool-output", strings.NewReader(body))
	req = req.WithContext(auth.WithIdentity(context.Background(), auth.Identity{ProjectID: "prj_test", KeyID: "key_test"}))
	return req
}

// serveToolOutput routes the request through a chi router so the chat_id
// path parameter is resolved, exactly like the production route.
func serveToolOutput(t *testing.T, a *api, req *http.Request) *httptest.ResponseRecorder {
	t.Helper()
	r := chi.NewRouter()
	r.Post("/api/v1/atp/v3/chats/{chat_id}/tool-output", http.HandlerFunc(a.toolOutputChat))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

// TestToolOutputChatOK verifies a valid resolution answers 204 No Content
// with an empty body, the branch resumes and the output is echoed on
// agent.tool.result.
func TestToolOutputChatOK(t *testing.T) {
	t.Parallel()

	a, mgr, provider := newToolAPI(t, time.Hour)
	callID := openToolTurn(t, a, mgr)

	rec := serveToolOutput(t, a, toolOutputRequest(t, "cht_1", `{"call_id":"`+callID+`","output":"{\"sent\":true}"}`))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204; body %s", rec.Code, rec.Body.String())
	}
	if rec.Body.Len() != 0 {
		t.Errorf("204 body = %q, want empty", rec.Body.String())
	}

	// The pending call resolves: agent.tool.result echoes the output and the
	// branch resumes (the provider releases the second call to text).
	res := waitForGatewayEvent(t, mgr, orchestrator.EventAgentToolResult)
	if call, _ := res.Payload["call_id"].(string); call != callID {
		t.Errorf("agent.tool.result call_id = %v, want %s", res.Payload["call_id"], callID)
	}
	if out, _ := res.Payload["output"].(string); out != `{"sent":true}` {
		t.Errorf("agent.tool.result output = %v, want {\"sent\":true}", res.Payload["output"])
	}
	provider.releaseOnce()
	waitForGatewayEvent(t, mgr, orchestrator.EventTurnCompleted)
}

// TestToolOutputChatMalformedBody verifies empty and malformed bodies answer
// 400 invalid_request, including type mismatches on the strict fields.
func TestToolOutputChatMalformedBody(t *testing.T) {
	t.Parallel()

	a, mgr, _ := newToolAPI(t, time.Hour)
	openToolTurn(t, a, mgr)

	for _, body := range []string{`{not json`, ``, `{"call_id":42,"output":"x"}`, `{"call_id":"tc_1","output":true}`} {
		rec := serveToolOutput(t, a, toolOutputRequest(t, "cht_1", body))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("body %q: status = %d, want 400; body %s", body, rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), `"invalid_request"`) {
			t.Errorf("body %q: body = %s, want invalid_request", body, rec.Body.String())
		}
	}
}

// TestToolOutputChatValidation verifies missing or blank required fields
// answer 422 validation_error, aligned with the steerChat style.
func TestToolOutputChatValidation(t *testing.T) {
	t.Parallel()

	a, mgr, _ := newToolAPI(t, time.Hour)
	openToolTurn(t, a, mgr)

	cases := []struct {
		name string
		body string
		want string
	}{
		{"missing call_id", `{"output":"x"}`, "call_id is required"},
		{"blank call_id", `{"call_id":"","output":"x"}`, "call_id is required"},
		{"missing output", `{"call_id":"tc_1"}`, "output is required"},
		{"blank output", `{"call_id":"tc_1","output":""}`, "output is required"},
		{"call_id too long", `{"call_id":"` + strings.Repeat("a", 65) + `","output":"x"}`, "call_id too long"},
		{"output too large", `{"call_id":"tc_1","output":"` + strings.Repeat("x", 131073) + `"}`, "output too large"},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			rec := serveToolOutput(t, a, toolOutputRequest(t, "cht_1", tt.body))
			if rec.Code != http.StatusUnprocessableEntity {
				t.Fatalf("status = %d, want 422; body %s", rec.Code, rec.Body.String())
			}
			if !strings.Contains(rec.Body.String(), `"validation_error"`) || !strings.Contains(rec.Body.String(), tt.want) {
				t.Errorf("body = %s, want validation_error %s", rec.Body.String(), tt.want)
			}
		})
	}
}

// TestToolOutputChatFieldBoundaries verifies the documented maxima are
// accepted by validation and fall through to the resolution path (404 for an
// unknown call_id): a 64-character call_id and a 128 KiB output.
func TestToolOutputChatFieldBoundaries(t *testing.T) {
	t.Parallel()

	a, mgr, _ := newToolAPI(t, time.Hour)
	openToolTurn(t, a, mgr)

	// call_id at the 64-character maximum.
	rec := serveToolOutput(t, a, toolOutputRequest(t, "cht_1", `{"call_id":"`+strings.Repeat("c", 64)+`","output":"x"}`))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("64-char call_id status = %d, want 404 (accepted by validation, unknown call); body %s", rec.Code, rec.Body.String())
	}

	// output at the 128 KiB byte maximum.
	body := `{"call_id":"tc_unknown","output":"` + strings.Repeat("x", 131072) + `"}`
	rec = serveToolOutput(t, a, toolOutputRequest(t, "cht_1", body))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("128 KiB output status = %d, want 404 (accepted by validation, unknown call); body %s", rec.Code, rec.Body.String())
	}
}

// TestToolOutputChatUnknownCallID verifies a call_id the broker never saw
// answers 404 not_found without leaking existence.
func TestToolOutputChatUnknownCallID(t *testing.T) {
	t.Parallel()

	a, mgr, _ := newToolAPI(t, time.Hour)
	openToolTurn(t, a, mgr)

	rec := serveToolOutput(t, a, toolOutputRequest(t, "cht_1", `{"call_id":"tc_unknown","output":"x"}`))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404; body %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"not_found"`) || !strings.Contains(rec.Body.String(), "tool call not found") {
		t.Errorf("body = %s, want not_found tool call not found", rec.Body.String())
	}
}

// TestToolOutputChatForeignChat verifies a tool-output for a chat the caller
// does not own answers 404 fail closed (chatByRequest), before any body
// validation.
func TestToolOutputChatForeignChat(t *testing.T) {
	t.Parallel()

	a, _, _ := newToolAPI(t, time.Hour)
	rec := serveToolOutput(t, a, toolOutputRequest(t, "cht_ghost", `{"call_id":"tc_1","output":"x"}`))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404; body %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"not_found"`) {
		t.Errorf("body = %s, want not_found", rec.Body.String())
	}
}

// TestToolOutputChatAlreadyResolved verifies the duplicate tool-output for a
// still-pending call answers 409 conflict tool_already_resolved while the
// turn is alive.
func TestToolOutputChatAlreadyResolved(t *testing.T) {
	t.Parallel()

	a, mgr, _ := newToolAPI(t, time.Hour)
	callID := openToolTurn(t, a, mgr)

	body := `{"call_id":"` + callID + `","output":"{\"sent\":true}"}`
	if rec := serveToolOutput(t, a, toolOutputRequest(t, "cht_1", body)); rec.Code != http.StatusNoContent {
		t.Fatalf("first resolve status = %d, want 204; body %s", rec.Code, rec.Body.String())
	}
	rec := serveToolOutput(t, a, toolOutputRequest(t, "cht_1", body))
	if rec.Code != http.StatusConflict {
		t.Fatalf("duplicate status = %d, want 409; body %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"tool_already_resolved"`) {
		t.Errorf("body = %s, want tool_already_resolved code", rec.Body.String())
	}
}

// TestToolOutputChatTimedOut verifies a tool-output arriving after the
// caller-side deadline answers 409 conflict tool_timed_out, while the turn
// is still alive.
func TestToolOutputChatTimedOut(t *testing.T) {
	t.Parallel()

	a, mgr, provider := newToolAPI(t, 40*time.Millisecond)
	callID := openToolTurn(t, a, mgr)

	// The broker auto-resolves with the timeout result while the turn stays
	// alive (the provider holds the second call).
	res := waitForGatewayEvent(t, mgr, orchestrator.EventAgentToolResult)
	if res.Payload["is_error"] != true {
		t.Errorf("timeout result is_error = %v, want true", res.Payload["is_error"])
	}

	rec := serveToolOutput(t, a, toolOutputRequest(t, "cht_1", `{"call_id":"`+callID+`","output":"late"}`))
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409; body %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"tool_timed_out"`) {
		t.Errorf("body = %s, want tool_timed_out code", rec.Body.String())
	}

	provider.releaseOnce()
	waitForGatewayEvent(t, mgr, orchestrator.EventTurnCompleted)
}
