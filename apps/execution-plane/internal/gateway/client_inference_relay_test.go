package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/chat"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/go-chi/chi/v5"
	"github.com/gorilla/websocket"
)

type blockingRelayProvider struct {
	mu        sync.Mutex
	calls     int
	entered   chan struct{}
	enteredOK sync.Once
	release   chan struct{}
	released  bool
}

func newBlockingRelayProvider() *blockingRelayProvider {
	return &blockingRelayProvider{entered: make(chan struct{}), release: make(chan struct{})}
}

func (p *blockingRelayProvider) Chat(ctx context.Context, model string, _ []orchestrator.Message, _ []orchestrator.Tool) (orchestrator.ProviderResponse, error) {
	return p.ChatStream(ctx, model, nil, nil, nil)
}

func (p *blockingRelayProvider) ChatStream(ctx context.Context, model string, _ []orchestrator.Message, _ []orchestrator.Tool, onDelta func(string) error) (orchestrator.ProviderResponse, error) {
	p.mu.Lock()
	p.calls++
	p.mu.Unlock()
	p.enteredOK.Do(func() { close(p.entered) })
	select {
	case <-ctx.Done():
		return orchestrator.ProviderResponse{}, ctx.Err()
	case <-p.release:
		if onDelta != nil {
			if err := onDelta("done"); err != nil {
				return orchestrator.ProviderResponse{}, err
			}
		}
		modelName := model
		return orchestrator.ProviderResponse{
			Message:          orchestrator.AssistantMessage{Role: "assistant", Content: "done"},
			PromptTokens:     1,
			CompletionTokens: 1,
			Model:            modelName,
		}, nil
	}
}

func (p *blockingRelayProvider) releaseOnce() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.released {
		close(p.release)
		p.released = true
	}
}

func (p *blockingRelayProvider) callCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.calls
}

func startBlockingRelayTurn(t *testing.T, mgr *chat.Manager, release chan struct{}) (*chat.Chat, string, *blockingRelayProvider) {
	return startBlockingRelayTurnForProject(t, mgr, release, "prj_test", "key_test")
}

func startBlockingRelayTurnForProject(t *testing.T, mgr *chat.Manager, release chan struct{}, projectID, keyID string) (*chat.Chat, string, *blockingRelayProvider) {
	t.Helper()
	c, err := mgr.GetOrCreate(context.Background(), projectID, "wsp_1", "cht_1")
	if err != nil {
		t.Fatal(err)
	}
	provider := newBlockingRelayProvider()
	provider.release = release
	ctx := auth.WithIdentity(context.Background(), auth.Identity{ProjectID: projectID, KeyID: keyID})
	turnID, err := c.StartTurnWithClientInference(ctx, "relay turn", "chatgpt_plan", "device/root-plan", provider)
	if err != nil {
		t.Fatalf("StartTurnWithClientInference() error: %v", err)
	}
	select {
	case <-provider.entered:
	case <-time.After(10 * time.Second):
		t.Fatal("relay provider was not entered")
	}
	if !c.TurnInProgress() || c.TurnID() != turnID {
		t.Fatalf("relay turn = %q active=%v, want %q active", c.TurnID(), c.TurnInProgress(), turnID)
	}
	return c, turnID, provider
}

func waitRelayTurnIdle(t *testing.T, c *chat.Chat, turnID string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if !c.TurnInProgress() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("relay turn %q still in progress after deadline", turnID)
}

func serveRelayHandler(t *testing.T, a *api, method, path string, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := v3TestRequest(method, path, strings.NewReader(body))
	if _, simulator := a.authDB.(simulatorTargetResolver); simulator {
		req = req.WithContext(auth.WithIdentity(req.Context(), auth.Identity{ProjectID: testSimulatorProjectID, KeyID: testSimulatorKeyID}))
	} else {
		req = req.WithContext(auth.WithIdentity(req.Context(), auth.Identity{ProjectID: "prj_test", KeyID: "key_test"}))
	}
	router := chi.NewRouter()
	switch path {
	case "/api/v1/atp/v3/chats/cht_1/steer":
		router.Post("/api/v1/atp/v3/chats/{chat_id}/steer", http.HandlerFunc(a.steerChat))
	case "/api/v1/atp/v3/chats/cht_1/tool-output":
		router.Post("/api/v1/atp/v3/chats/{chat_id}/tool-output", http.HandlerFunc(a.toolOutputChat))
	case "/api/v1/atp/v3/chats/cht_1/deliveries":
		router.Post("/api/v1/atp/v3/chats/{chat_id}/deliveries", http.HandlerFunc(a.deliverChat))
	case "/api/v1/atp/v3/chats/cht_1/cancel":
		router.Post("/api/v1/atp/v3/chats/{chat_id}/cancel", http.HandlerFunc(a.cancelChat))
	default:
		t.Fatalf("serveRelayHandler: unexpected path %s", path)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func assertRelayRefusal(t *testing.T, name string, rec *httptest.ResponseRecorder) {
	t.Helper()
	if rec.Code != http.StatusConflict {
		t.Fatalf("%s status = %d, want 409; body %s", name, rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"code":"client_inference_unavailable"`) {
		t.Fatalf("%s body = %s, want client_inference_unavailable", name, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), `"internal_error"`) {
		t.Fatalf("%s body = %s, want no generic 500", name, rec.Body.String())
	}
}

func TestRelayForbiddenIngressReturnsTypedConflict(t *testing.T) {
	t.Setenv(clientInferenceSimulationEnv, "true")
	a, mgr, bg, _ := newSelectionAPI(t, &selectionResolver{available: true}, &stubModelCatalog{})
	a.startClientInference = defaultClientInferenceStarter
	release := make(chan struct{})
	c, turnID, relay := startBlockingRelayTurn(t, mgr, release)
	t.Cleanup(func() {
		relay.releaseOnce()
		waitRelayTurnIdle(t, c, turnID)
	})
	if relay.callCount() != 1 {
		t.Fatalf("relay calls = %d, want 1", relay.callCount())
	}
	steer := serveRelayHandler(t, a, http.MethodPost, "/api/v1/atp/v3/chats/cht_1/steer", `{"text":"nudge"}`)
	assertRelayRefusal(t, "steer", steer)
	tool := serveRelayHandler(t, a, http.MethodPost, "/api/v1/atp/v3/chats/cht_1/tool-output", `{"call_id":"tc_1","output":"{\"ok\":true}"}`)
	assertRelayRefusal(t, "tool-output", tool)
	deliveryBody, _ := json.Marshal(map[string]any{
		"workspace_id":   "wsp_1",
		"event_id":       "evt_relay",
		"origin_turn_id": turnID,
		"task_id":        "task_relay",
		"status":         "completed",
		"output":         "full result",
	})
	delivery := serveRelayHandler(t, a, http.MethodPost, "/api/v1/atp/v3/chats/cht_1/deliveries", string(deliveryBody))
	assertRelayRefusal(t, "deliver", delivery)
	for _, e := range c.Replay(0) {
		if e.Type == orchestrator.EventTurnSteered {
			t.Fatal("turn.steered emitted during relay turn")
		}
	}
	if len(bg.models()) != 0 {
		t.Fatalf("background provider models = %v, want none (no fallback)", bg.models())
	}
	if relay.callCount() != 1 {
		t.Fatalf("relay calls after refusals = %d, want 1", relay.callCount())
	}
}

func TestWriteNativeErrorMapsClientInferenceUnavailable(t *testing.T) {
	rec := httptest.NewRecorder()
	writeNativeError(rec, fmt.Errorf("forbidden: %w", chat.ErrClientInferenceUnavailable))
	if rec.Code != http.StatusConflict {
		t.Fatalf("writeNativeError status = %d, want 409; body %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"code":"client_inference_unavailable"`) {
		t.Fatalf("writeNativeError body = %s, want client_inference_unavailable", rec.Body.String())
	}
}

func TestWriteCronRemoteErrorMapsClientInferenceUnavailable(t *testing.T) {
	rec := httptest.NewRecorder()
	writeCronRemoteError(rec, fmt.Errorf("forbidden: %w", chat.ErrClientInferenceUnavailable))
	if rec.Code != http.StatusConflict {
		t.Fatalf("writeCronRemoteError status = %d, want 409; body %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"code":"occurrence_not_deliverable"`) {
		t.Fatalf("writeCronRemoteError body = %s, want occurrence_not_deliverable", rec.Body.String())
	}
}

func TestClientInferenceMismatchedTurnIDRejectedBeforeFrames(t *testing.T) {
	t.Setenv(clientInferenceSimulationEnv, "true")
	a, mgr, _, _ := newSelectionAPI(t, &selectionResolver{available: true}, &stubModelCatalog{})
	release := make(chan struct{})
	c, _, relay := startBlockingRelayTurnForProject(t, mgr, release, testSimulatorProjectID, testSimulatorKeyID)
	t.Cleanup(func() {
		relay.releaseOnce()
		if !c.TurnInProgress() {
			return
		}
		waitRelayTurnIdle(t, c, c.TurnID())
	})
	starter := &clientInferenceFakeStarter{turnID: "cmpl_wrong_turn"}
	a.startClientInference = starter.start
	server := serveClientInference(t, a)
	conn := mustDialClientInference(t, server, "/api/v1/atp/v3/chats/cht_1/client-inference")
	writeClientInferenceFrame(t, conn, map[string]any{
		"type": "begin", "mode": "simulation", "message": "hi", "root_source": "project",
	})
	frame := readClientInferenceFrame(t, conn)
	if frame["type"] != "error" || frame["code"] != "session_unavailable" {
		t.Fatalf("frame = %v, want session_unavailable before accepted/infer", frame)
	}
	expectClientInferenceClosed(t, conn)
	if len(starter.recorded()) != 1 {
		t.Fatalf("starter calls = %d, want 1", len(starter.recorded()))
	}
}

func expectClientInferenceClosedAllowCancel(t *testing.T, conn *websocket.Conn, id string) {
	t.Helper()
	if err := conn.SetReadDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatal(err)
	}
	for {
		var frame map[string]any
		if err := conn.ReadJSON(&frame); err != nil {
			return
		}
		if frame["type"] == "cancel" && frame["id"] == id {
			continue
		}
		t.Fatalf("expected close after cancel for %s, got frame %v", id, frame)
	}
}

func TestClientInferenceParentContextCloseDetaches(t *testing.T) {
	t.Setenv(clientInferenceSimulationEnv, "true")
	starter := &clientInferenceFakeStarter{}
	errCh := make(chan error, 1)
	starter.run = func(ctx context.Context, provider orchestrator.StreamingProvider) {
		_, err := provider.ChatStream(ctx, "vendor/exact", []orchestrator.Message{{Role: "user", Content: "hi"}}, nil, nil)
		errCh <- err
	}
	a := newClientInferenceTestAPI(t, &stubModelCatalog{}, starter)
	var cancelMu sync.Mutex
	var cancelParent context.CancelFunc
	router := chi.NewRouter()
	setClientInferenceSimulatorEnv(t)
	a.authDB = simulatorTargetResolver{}
	control := &simulatorReauthControl{}
	router.Get("/api/v1/atp/v3/chats/{chat_id}/client-inference", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithCancel(r.Context())
		cancelMu.Lock()
		cancelParent = cancel
		cancelMu.Unlock()
		ctx, err := auth.WithInternalIdentity(ctx, auth.Identity{ProjectID: testSimulatorProjectID, KeyID: testSimulatorKeyID}, control.reauthorize)
		if err != nil {
			t.Errorf("WithInternalIdentity: %v", err)
			return
		}
		a.clientInferenceChat(w, r.WithContext(ctx))
	})
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	conn := mustDialClientInference(t, server, "/api/v1/atp/v3/chats/cht_1/client-inference")
	writeClientInferenceFrame(t, conn, map[string]any{
		"type": "begin", "mode": "simulation", "message": "hi", "root_source": "project",
	})
	accepted := readClientInferenceFrame(t, conn)
	if accepted["type"] != "accepted" || accepted["turn_id"] != "cmpl_sim_test" {
		t.Fatalf("accepted = %v, want exact turn receipt before infer", accepted)
	}
	inferFrame := readClientInferenceFrame(t, conn)
	if inferFrame["type"] != "infer" {
		t.Fatalf("frame = %v, want infer after exact receipt", inferFrame)
	}
	inferID, _ := inferFrame["id"].(string)
	cancelMu.Lock()
	if cancelParent == nil {
		cancelMu.Unlock()
		t.Fatal("parent cancel was not captured")
	}
	cancelParent()
	cancelMu.Unlock()
	select {
	case err := <-errCh:
		if err == nil {
			t.Fatal("stream returned nil error after parent cancel")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("stream did not return after parent cancel")
	}
	expectClientInferenceClosedAllowCancel(t, conn, inferID)
	calls := starter.recorded()
	if len(calls) != 1 {
		t.Fatalf("starter calls = %d, want 1", len(calls))
	}
	deadline := time.Now().Add(10 * time.Second)
	for calls[0].ctx.Err() == nil && time.Now().Before(deadline) {
		time.Sleep(2 * time.Millisecond)
	}
	if calls[0].ctx.Err() == nil {
		t.Fatal("turn context was not cancelled on parent close")
	}
}

func TestClientInferenceOrdinaryTerminalDetachesWithoutStop(t *testing.T) {
	t.Setenv(clientInferenceSimulationEnv, "true")
	a, mgr, bg, _ := newSelectionAPI(t, &selectionResolver{available: true}, &stubModelCatalog{})
	a.startClientInference = defaultClientInferenceStarter
	server := serveClientInference(t, a)
	conn := mustDialClientInference(t, server, "/api/v1/atp/v3/chats/cht_1/client-inference")
	writeClientInferenceFrame(t, conn, map[string]any{
		"type": "begin", "mode": "simulation", "message": "hello", "root_source": "chatgpt_plan", "root_model": "device/root-plan",
	})
	accepted := readClientInferenceFrame(t, conn)
	if accepted["type"] != "accepted" {
		t.Fatalf("accepted = %v, want accepted", accepted)
	}
	c, ok := mgr.Get("cht_1")
	if !ok {
		t.Fatal("chat not found")
	}
	acceptedTurnID, _ := accepted["turn_id"].(string)
	if acceptedTurnID == "" || acceptedTurnID != c.TurnID() {
		t.Fatalf("accepted turn_id = %q, chat turn id = %q, want exact match before infer", acceptedTurnID, c.TurnID())
	}
	infer := readClientInferenceFrame(t, conn)
	if infer["type"] != "infer" || infer["model"] != "device/root-plan" {
		t.Fatalf("infer = %v, want device/root-plan infer", infer)
	}
	id, _ := infer["id"].(string)
	if id == "" {
		t.Fatal("infer without id")
	}
	writeClientInferenceFrame(t, conn, map[string]any{
		"type": "result", "id": id, "text": "done", "tool_calls": []map[string]any{}, "input_tokens": 1, "output_tokens": 1,
	})
	waitRelayTurnIdle(t, c, acceptedTurnID)
	expectClientInferenceClosed(t, conn)
	if len(bg.models()) != 0 {
		t.Fatalf("background provider models = %v, want none on plan turn", bg.models())
	}
	found := false
	for _, e := range c.Replay(0) {
		if e.Type == orchestrator.EventTurnCompleted && e.TurnID != nil && *e.TurnID == acceptedTurnID {
			found = true
		}
	}
	if !found {
		t.Fatal("no completed terminal for accepted turn")
	}
}

func TestClientInferenceCancelDetachesAfterCancelledTerminal(t *testing.T) {
	t.Setenv(clientInferenceSimulationEnv, "true")
	a, mgr, bg, _ := newSelectionAPI(t, &selectionResolver{available: true}, &stubModelCatalog{})
	a.startClientInference = defaultClientInferenceStarter
	server := serveClientInference(t, a)
	conn := mustDialClientInference(t, server, "/api/v1/atp/v3/chats/cht_1/client-inference")
	writeClientInferenceFrame(t, conn, map[string]any{
		"type": "begin", "mode": "simulation", "message": "hello", "root_source": "chatgpt_plan", "root_model": "device/root-plan",
	})
	accepted := readClientInferenceFrame(t, conn)
	if accepted["type"] != "accepted" {
		t.Fatalf("accepted = %v, want accepted", accepted)
	}
	c, ok := mgr.Get("cht_1")
	if !ok {
		t.Fatal("chat not found")
	}
	acceptedTurnID, _ := accepted["turn_id"].(string)
	infer := readClientInferenceFrame(t, conn)
	if infer["type"] != "infer" {
		t.Fatalf("infer = %v, want infer", infer)
	}
	cancelID, _ := infer["id"].(string)
	cancel := serveRelayHandler(t, a, http.MethodPost, "/api/v1/atp/v3/chats/cht_1/cancel", "")
	if cancel.Code != http.StatusAccepted {
		t.Fatalf("cancel status = %d, want 202; body %s", cancel.Code, cancel.Body.String())
	}
	if acceptedTurnID == "" || c.TurnID() != acceptedTurnID {
		t.Fatalf("chat turn id = %q, accepted = %q, want exact match", c.TurnID(), acceptedTurnID)
	}
	waitRelayTurnIdle(t, c, acceptedTurnID)
	expectClientInferenceClosedAllowCancel(t, conn, cancelID)
	if len(bg.models()) != 0 {
		t.Fatalf("background provider models = %v, want none on plan turn", bg.models())
	}
	found := false
	for _, e := range c.Replay(0) {
		if e.Type == orchestrator.EventTurnCancelled && e.TurnID != nil && *e.TurnID == acceptedTurnID {
			found = true
		}
	}
	if !found {
		t.Fatal("no cancelled terminal for accepted turn")
	}
}

func TestClientInferenceOversizedBeginFrameClosesWithoutTurn(t *testing.T) {
	t.Setenv(clientInferenceSimulationEnv, "true")
	starter := &clientInferenceFakeStarter{}
	a := newClientInferenceTestAPI(t, &stubModelCatalog{}, starter)
	server := serveClientInference(t, a)
	conn := mustDialClientInference(t, server, "/api/v1/atp/v3/chats/cht_1/client-inference")
	huge := strings.Repeat("x", clientInferenceMaxFrameBytes+256)
	if err := conn.SetWriteDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := conn.WriteJSON(map[string]any{
		"type": "begin", "mode": "simulation", "message": huge, "root_source": "project",
	}); err != nil {
		_ = conn.Close()
	} else {
		expectClientInferenceClosed(t, conn)
	}
	if len(starter.recorded()) != 0 {
		t.Fatal("oversized begin started a turn")
	}
}

func TestExplicitProjectModelEndpointThroughRouter(t *testing.T) {
	a, mgr, bg, _ := newSelectionAPI(t, &selectionResolver{available: true}, &stubModelCatalog{})
	router := chi.NewRouter()
	router.Get("/api/v1/atp/v3/capabilities", http.HandlerFunc(a.capabilities))
	router.Post("/api/v1/atp/v3/chats/{chat_id}/messages-with-model", http.HandlerFunc(a.messagesWithModelChat))
	router.Post("/api/v1/atp/v3/chats/{chat_id}/messages", http.HandlerFunc(a.messagesChat))
	caps := httptest.NewRecorder()
	router.ServeHTTP(caps, v3TestRequest(http.MethodGet, "/api/v1/atp/v3/capabilities", nil))
	if caps.Code != http.StatusOK || !strings.Contains(caps.Body.String(), `"turn_model_override"`) {
		t.Fatalf("capabilities status = %d body %s, want turn_model_override", caps.Code, caps.Body.String())
	}
	call := func(path, body string) *httptest.ResponseRecorder {
		req := v3TestRequest(http.MethodPost, path, strings.NewReader(body))
		req = req.WithContext(auth.WithIdentity(req.Context(), auth.Identity{ProjectID: "prj_test", KeyID: "key_test"}))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}
	missing := call("/api/v1/atp/v3/chats/cht_1/messages-with-model", `{"message":"go"}`)
	if missing.Code != http.StatusUnprocessableEntity || !strings.Contains(missing.Body.String(), `"code":"invalid_model"`) {
		t.Fatalf("missing model status = %d body %s, want 422 invalid_model", missing.Code, missing.Body.String())
	}
	if len(bg.models()) != 0 {
		t.Fatalf("missing model called provider = %v", bg.models())
	}
	explicit := call("/api/v1/atp/v3/chats/cht_1/messages-with-model", `{"message":"go","model":"vendor/exact"}`)
	if explicit.Code != http.StatusAccepted {
		t.Fatalf("explicit model status = %d body %s, want 202", explicit.Code, explicit.Body.String())
	}
	waitForTerminalCount(t, mgr, 1)
	if models := bg.models(); len(models) != 1 || models[0] != "vendor/exact" {
		t.Fatalf("provider models = %v, want [vendor/exact]", models)
	}
	c, ok := mgr.Get("cht_1")
	if !ok || c.TurnID() == "" {
		t.Fatal("explicit turn id is empty")
	}
	if !strings.Contains(explicit.Body.String(), `"turn_id":"`+c.TurnID()+`"`) {
		t.Fatalf("explicit body = %s, want exact turn_id %q", explicit.Body.String(), c.TurnID())
	}
	var response struct {
		Features []string `json:"features"`
	}
	if err := json.Unmarshal(caps.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, f := range response.Features {
		if f == "turn_model_override" {
			found = true
		}
	}
	if !found {
		t.Fatal("v3 capabilities omit turn_model_override")
	}
}
