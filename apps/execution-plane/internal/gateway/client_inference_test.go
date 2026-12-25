package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/chat"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/protocol"
	"github.com/go-chi/chi/v5"
	"github.com/gorilla/websocket"
)

const (
	testSimulatorProjectID = "prj_01ARZ3NDEKTSV4RRFFQ69G5FAV"
	testSimulatorKeyID     = "key_01ARZ3NDEKTSV4RRFFQ69G5FAV"
)

type simulatorTargetResolver struct{}

func (simulatorTargetResolver) ResolveChatTarget(_ context.Context, chatID, projectID string) (auth.ChatTarget, error) {
	if chatID == "cht_1" && projectID == testSimulatorProjectID {
		return auth.ChatTarget{ChatID: "cht_1", ProjectID: testSimulatorProjectID, WorkspaceID: "wsp_1", TeamID: "team_1"}, nil
	}
	return auth.ChatTarget{}, auth.ErrChatNotFound
}

type simulatorReauthControl struct {
	mu    sync.Mutex
	err   error
	calls int
}

func (c *simulatorReauthControl) setErr(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.err = err
}

func (c *simulatorReauthControl) reauthorize(context.Context, string, string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls++
	return c.err
}

func (c *simulatorReauthControl) callCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.calls
}

func newLiveClientInferenceTestAPI(t *testing.T) (*api, *chat.Manager, *selectionProvider) {
	t.Helper()
	a, manager, provider, _ := newSelectionAPI(t, &selectionResolver{available: true}, &stubModelCatalog{})
	a.authDB = simulatorTargetResolver{}
	return a, manager, provider
}

func serveClientInference(t *testing.T, a *api) *httptest.Server {
	t.Helper()
	server, _ := serveClientInferenceWithControl(t, a)
	return server
}

func serveClientInferenceWithControl(t *testing.T, a *api) (*httptest.Server, *simulatorReauthControl) {
	t.Helper()
	t.Setenv("ENVAI_CLIENT_INFERENCE_RELAY_ENABLED", "true")
	control := &simulatorReauthControl{}
	router := chi.NewRouter()
	router.Get("/api/v1/atp/v3/chats/{chat_id}/client-inference-live", func(w http.ResponseWriter, r *http.Request) {
		ctx, err := auth.WithInternalIdentity(r.Context(), auth.Identity{ProjectID: testSimulatorProjectID, KeyID: testSimulatorKeyID}, control.reauthorize)
		if err != nil {
			t.Errorf("WithInternalIdentity: %v", err)
			return
		}
		a.clientInferenceLiveChat(w, r.WithContext(ctx))
	})
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	return server, control
}

func dialClientInference(t *testing.T, server *httptest.Server, path string, headers http.Header) (*websocket.Conn, *http.Response, error) {
	t.Helper()
	return dialClientInferenceRaw(t, server, path, headers)
}

func dialClientInferenceRaw(t *testing.T, server *httptest.Server, path string, headers http.Header) (*websocket.Conn, *http.Response, error) {
	t.Helper()
	if headers == nil {
		headers = http.Header{}
	}
	headers.Set(protocol.Header, "3")
	url := strings.Replace(server.URL, "http", "ws", 1) + path
	conn, resp, err := websocket.DefaultDialer.Dial(url, headers)
	return conn, resp, err
}

func mustDialClientInference(t *testing.T, server *httptest.Server, path string) *websocket.Conn {
	t.Helper()
	conn, _, err := dialClientInference(t, server, path, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func writeClientInferenceFrame(t *testing.T, conn *websocket.Conn, value any) {
	t.Helper()
	if err := conn.SetWriteDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := conn.WriteJSON(value); err != nil {
		t.Fatalf("write frame: %v", err)
	}
}

func readClientInferenceFrame(t *testing.T, conn *websocket.Conn) map[string]any {
	t.Helper()
	if err := conn.SetReadDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatal(err)
	}
	var frame map[string]any
	if err := conn.ReadJSON(&frame); err != nil {
		t.Fatalf("read frame: %v", err)
	}
	return frame
}

func expectClientInferenceClosed(t *testing.T, conn *websocket.Conn) {
	t.Helper()
	if err := conn.SetReadDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatal(err)
	}
	var frame map[string]any
	err := conn.ReadJSON(&frame)
	if err == nil {
		t.Fatalf("expected closed connection, got frame %v", frame)
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		t.Fatal("timed out waiting for connection close")
	}
}

func newWireClientInferenceBroker(t *testing.T) (*clientInferenceBroker, *websocket.Conn) {
	t.Helper()
	broker, client := newClientInferenceBrokerPair(t)
	parent, cancel := context.WithCancel(context.Background())
	served := make(chan struct{})
	go func() {
		defer close(served)
		broker.serve(parent, nil, "", false)
		_ = broker.conn.Close()
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-served:
		case <-time.After(10 * time.Second):
			t.Error("client inference broker did not stop")
		}
	})
	broker.openGate()
	return broker, client
}

func clientInferenceTerminalEvent(c *chat.Chat, turnID string) (orchestrator.Event, bool) {
	for _, event := range c.Replay(0) {
		if isClientInferenceTerminal(event, turnID) {
			return event, true
		}
	}
	return orchestrator.Event{}, false
}

func liveClientInferenceBeginFrame(message, model string, tools ...string) map[string]any {
	frame := map[string]any{
		"type":        "begin",
		"mode":        "live",
		"message":     message,
		"root_source": "chatgpt_plan",
		"root_model":  model,
		"turn_proof":  strings.Repeat("X", 43),
	}
	if len(tools) > 0 {
		frame["client_tools"] = tools
	}
	return frame
}

func clientInferenceCapabilities(t *testing.T, a *api, target, projectID string) CapabilitiesResponse {
	t.Helper()
	request := v3TestRequest(http.MethodGet, target, nil)
	request = request.WithContext(auth.WithIdentity(request.Context(), auth.Identity{ProjectID: projectID, KeyID: testSimulatorKeyID}))
	recorder := httptest.NewRecorder()
	a.capabilities(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("capabilities status = %d body %s", recorder.Code, recorder.Body.String())
	}
	var response CapabilitiesResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	return response
}

func hasSimulationFeature(response CapabilitiesResponse) bool {
	for _, feature := range response.Features {
		if feature == "smidja_client_inference_simulation" {
			return true
		}
	}
	return false
}

func TestRemovedClientInferenceSimulatorRouteAndCapabilityAbsentWithLegacyConfig(t *testing.T) {
	t.Setenv("ENVAI_CLIENT_INFERENCE_RELAY_ENABLED", "true")
	t.Setenv("SMIDJA_PLAN_SIMULATION_ENABLED", "true")
	t.Setenv("SMIDJA_PLAN_SIMULATION_PROJECT_ID", testSimulatorProjectID)
	t.Setenv("SMIDJA_PLAN_SIMULATION_DEVICE_SHA256", strings.Repeat("0", 64))
	handler, _, err := NewRouter(context.Background())
	if err != nil {
		t.Fatalf("NewRouter() error = %v", err)
	}
	request := httptest.NewRequest(http.MethodGet, "/api/v1/atp/v3/chats/cht_1/client-inference", nil)
	request.Header.Set(protocol.Header, "3")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("removed client-inference route status = %d, want 404", recorder.Code)
	}
	a, _, _ := newLiveClientInferenceTestAPI(t)
	v3 := clientInferenceCapabilities(t, a, "/api/v1/atp/v3/capabilities", testSimulatorProjectID)
	if hasSimulationFeature(v3) {
		t.Fatal("legacy simulator configuration advertised smidja_client_inference_simulation")
	}
	relay := false
	for _, feature := range v3.Features {
		if feature == "client_inference_relay" {
			relay = true
		}
	}
	if !relay {
		t.Fatal("v3 capabilities omit client_inference_relay")
	}
	legacy := clientInferenceCapabilities(t, a, "/api/v1/capabilities", testSimulatorProjectID)
	if hasSimulationFeature(legacy) {
		t.Fatal("legacy capabilities advertised smidja_client_inference_simulation")
	}
	for _, capabilities := range []CapabilitiesResponse{CapabilitiesFor(3), CapabilitiesFor(2), Capabilities()} {
		if hasSimulationFeature(capabilities) {
			t.Fatal("unscoped capabilities advertise smidja_client_inference_simulation")
		}
	}
}

func TestClientInferenceRejectsBrowserOrigin(t *testing.T) {
	a, _, _ := newLiveClientInferenceTestAPI(t)
	server := serveClientInference(t, a)
	headers := http.Header{}
	headers.Set("Origin", "https://browser.example")
	_, resp, err := dialClientInference(t, server, "/api/v1/atp/v3/chats/cht_1/client-inference-live", headers)
	if err == nil {
		t.Fatal("browser origin accepted websocket upgrade")
	}
	if resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("origin status = %v, want 403", resp.StatusCode)
	}
}

func TestClientInferenceRejectsURLBearer(t *testing.T) {
	a, _, _ := newLiveClientInferenceTestAPI(t)
	server := serveClientInference(t, a)
	_, resp, err := dialClientInference(t, server, "/api/v1/atp/v3/chats/cht_1/client-inference-live?access_token=envai_sk_x", nil)
	if err == nil {
		t.Fatal("url bearer accepted websocket upgrade")
	}
	if resp == nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("url bearer status = %v, want 401", resp.StatusCode)
	}
}

func TestClientInferenceForeignChatNotFoundBeforeUpgrade(t *testing.T) {
	a, manager, _ := newLiveClientInferenceTestAPI(t)
	server := serveClientInference(t, a)
	_, resp, err := dialClientInference(t, server, "/api/v1/atp/v3/chats/cht_2/client-inference-live", nil)
	if err == nil {
		t.Fatal("foreign chat accepted websocket upgrade")
	}
	if resp == nil || resp.StatusCode != http.StatusNotFound {
		t.Fatalf("foreign chat status = %v, want 404", resp.StatusCode)
	}
	if _, ok := manager.Get("cht_2"); ok {
		t.Fatal("foreign chat loaded a chat")
	}
}

func TestClientInferenceBeginValidation(t *testing.T) {
	for _, tc := range []struct {
		name  string
		frame any
	}{
		{name: "not begin", frame: map[string]any{"type": "message", "message": "hi"}},
		{name: "wrong mode", frame: map[string]any{"type": "begin", "mode": "simulation", "message": "hi", "root_source": "chatgpt_plan", "root_model": "vendor/exact", "turn_proof": strings.Repeat("X", 43)}},
		{name: "empty message", frame: map[string]any{"type": "begin", "mode": "live", "message": "  ", "root_source": "chatgpt_plan", "root_model": "vendor/exact", "turn_proof": strings.Repeat("X", 43)}},
		{name: "bad root source", frame: map[string]any{"type": "begin", "mode": "live", "message": "hi", "root_source": "project", "root_model": "vendor/exact", "turn_proof": strings.Repeat("X", 43)}},
		{name: "unknown field", frame: map[string]any{"type": "begin", "mode": "live", "message": "hi", "root_source": "chatgpt_plan", "root_model": "vendor/exact", "turn_proof": strings.Repeat("X", 43), "extra": true}},
		{name: "padded model", frame: map[string]any{"type": "begin", "mode": "live", "message": "hi", "root_source": "chatgpt_plan", "root_model": " vendor/exact ", "turn_proof": strings.Repeat("X", 43)}},
		{name: "missing model", frame: map[string]any{"type": "begin", "mode": "live", "message": "hi", "root_source": "chatgpt_plan", "turn_proof": strings.Repeat("X", 43)}},
		{name: "missing proof", frame: map[string]any{"type": "begin", "mode": "live", "message": "hi", "root_source": "chatgpt_plan", "root_model": "vendor/exact"}},
		{name: "short proof", frame: map[string]any{"type": "begin", "mode": "live", "message": "hi", "root_source": "chatgpt_plan", "root_model": "vendor/exact", "turn_proof": "short"}},
		{name: "duplicate tool", frame: map[string]any{"type": "begin", "mode": "live", "message": "hi", "root_source": "chatgpt_plan", "root_model": "vendor/exact", "turn_proof": strings.Repeat("X", 43), "client_tools": []string{"workspace_read", "workspace_read"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, manager, background := newLiveClientInferenceTestAPI(t)
			server := serveClientInference(t, a)
			conn := mustDialClientInference(t, server, "/api/v1/atp/v3/chats/cht_1/client-inference-live")
			writeClientInferenceFrame(t, conn, tc.frame)
			frame := readClientInferenceFrame(t, conn)
			if frame["type"] != "error" || frame["code"] != "invalid_request" {
				t.Fatalf("frame = %v, want invalid_request error", frame)
			}
			expectClientInferenceClosed(t, conn)
			if c, ok := manager.Get("cht_1"); ok && (c.TurnInProgress() || c.TurnID() != "") {
				t.Fatal("invalid begin started a turn")
			}
			if len(background.models()) != 0 {
				t.Fatalf("background provider models = %v, want none", background.models())
			}
		})
	}
}

func TestLiveClientInferenceModelNotCatalogValidated(t *testing.T) {
	resolver := &selectionResolver{available: true}
	catalog := &stubModelCatalog{err: orchestrator.ErrModelCatalogUnavailable}
	a, manager, background, _ := newSelectionAPI(t, resolver, catalog)
	a.authDB = simulatorTargetResolver{}
	server := serveClientInference(t, a)
	conn := mustDialClientInference(t, server, "/api/v1/atp/v3/chats/cht_1/client-inference-live")
	writeClientInferenceFrame(t, conn, liveClientInferenceBeginFrame("hi", "device/model"))
	accepted := readClientInferenceFrame(t, conn)
	if accepted["type"] != "accepted" || accepted["turn_id"] == "" {
		t.Fatalf("frame = %v, want accepted", accepted)
	}
	turnID, _ := accepted["turn_id"].(string)
	infer := readClientInferenceFrame(t, conn)
	if infer["type"] != "infer" || infer["model"] != "device/model" {
		t.Fatalf("infer = %v, want device/model", infer)
	}
	if catalog.callCount() != 0 {
		t.Fatal("live plan model was catalog validated")
	}
	writeClientInferenceFrame(t, conn, map[string]any{"type": "stop"})
	expectClientInferenceClosed(t, conn)
	if c, ok := manager.Get("cht_1"); ok {
		waitRelayTurnIdle(t, c, turnID)
	}
	if len(background.models()) != 0 {
		t.Fatalf("background provider models = %v, want none", background.models())
	}
}

func TestClientInferenceProviderRoundTrip(t *testing.T) {
	broker, client := newWireClientInferenceBroker(t)
	provider := &clientInferenceProvider{broker: broker, reauthorize: func(context.Context) error { return nil }}
	type streamResult struct {
		response orchestrator.ProviderResponse
		err      error
		deltas   []string
	}
	resultCh := make(chan streamResult, 1)
	tools := []orchestrator.Tool{{
		Name:        "lookup",
		Description: "Look up",
		Parameters:  map[string]any{"type": "object", "properties": map[string]any{"q": map[string]any{"type": "string"}}, "required": []string{"q"}},
	}}
	go func() {
		var deltas []string
		response, err := provider.ChatStream(context.Background(), "vendor/exact", []orchestrator.Message{
			{Role: "system", Content: "be brief"},
			{Role: "user", Content: "hi"},
			{Role: "assistant", ToolCalls: []orchestrator.ToolCall{{ID: "call_0", Name: "lookup", Arguments: `{"q":"a"}`}}},
			{Role: "tool", Content: "prior result", ToolCallID: "call_0"},
		}, tools, func(delta string) error {
			deltas = append(deltas, delta)
			return nil
		})
		resultCh <- streamResult{response: response, err: err, deltas: deltas}
	}()
	infer := readClientInferenceFrame(t, client)
	if infer["type"] != "infer" {
		t.Fatalf("infer frame = %v, want infer", infer)
	}
	id, _ := infer["id"].(string)
	if id == "" {
		t.Fatal("infer without id")
	}
	if infer["model"] != "vendor/exact" {
		t.Fatalf("infer model = %v", infer["model"])
	}
	rawInfer, _ := json.Marshal(infer)
	if strings.Contains(string(rawInfer), "\"files\"") || strings.Contains(string(rawInfer), "cost") {
		t.Fatalf("infer leaks files or cost: %s", rawInfer)
	}
	messages, _ := infer["messages"].([]any)
	if len(messages) != 4 {
		t.Fatalf("infer messages = %v", infer["messages"])
	}
	assistant, _ := messages[2].(map[string]any)
	toolCalls, _ := assistant["tool_calls"].([]any)
	if len(toolCalls) != 1 {
		t.Fatalf("infer assistant tool calls = %v", assistant)
	}
	toolMessage, _ := messages[3].(map[string]any)
	if toolMessage["tool_call_id"] != "call_0" {
		t.Fatalf("infer tool message = %v", toolMessage)
	}
	inferTools, _ := infer["tools"].([]any)
	if len(inferTools) != 1 {
		t.Fatalf("infer tools = %v", infer["tools"])
	}
	writeClientInferenceFrame(t, client, map[string]any{"type": "delta", "id": id, "delta": "Hello "})
	writeClientInferenceFrame(t, client, map[string]any{"type": "delta", "id": id, "delta": "world"})
	writeClientInferenceFrame(t, client, map[string]any{
		"type": "result", "id": id, "text": "Hello world",
		"tool_calls":   []map[string]any{{"id": "call_1", "name": "lookup", "arguments": `{"q":"x"}`}},
		"input_tokens": 10, "output_tokens": 5,
	})
	var outcome streamResult
	select {
	case outcome = <-resultCh:
	case <-time.After(10 * time.Second):
		t.Fatal("provider stream did not return")
	}
	if outcome.err != nil {
		t.Fatalf("stream error: %v", outcome.err)
	}
	if outcome.response.Message.Content != "Hello world" || outcome.response.PromptTokens != 10 || outcome.response.CompletionTokens != 5 {
		t.Fatalf("response = %+v", outcome.response)
	}
	if outcome.response.CostUSD != 0 || outcome.response.CostPresent {
		t.Fatalf("response carries cost metadata: %+v", outcome.response)
	}
	if outcome.response.InputTokensObserved == nil || *outcome.response.InputTokensObserved != 10 || outcome.response.OutputTokensObserved == nil || *outcome.response.OutputTokensObserved != 5 {
		t.Fatalf("observed tokens missing: %+v", outcome.response)
	}
	if len(outcome.response.Message.ToolCalls) != 1 || outcome.response.Message.ToolCalls[0].Name != "lookup" {
		t.Fatalf("response tool calls = %+v", outcome.response.Message.ToolCalls)
	}
	if len(outcome.deltas) != 2 || outcome.deltas[0] != "Hello " || outcome.deltas[1] != "world" {
		t.Fatalf("deltas = %v", outcome.deltas)
	}
	writeClientInferenceFrame(t, client, map[string]any{"type": "stop"})
	expectClientInferenceClosed(t, client)
}

func TestClientInferenceClientErrorCodes(t *testing.T) {
	for _, tc := range []struct {
		name     string
		client   string
		wantCode string
	}{
		{name: "plan exhausted passthrough", client: "plan_exhausted", wantCode: "plan_exhausted"},
		{name: "unknown code rejected", client: "weird", wantCode: "invalid_request"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			broker, client := newWireClientInferenceBroker(t)
			provider := &clientInferenceProvider{broker: broker, reauthorize: func(context.Context) error { return nil }}
			errCh := make(chan error, 1)
			go func() {
				_, err := provider.ChatStream(context.Background(), "vendor/exact", []orchestrator.Message{{Role: "user", Content: "hi"}}, nil, nil)
				errCh <- err
			}()
			infer := readClientInferenceFrame(t, client)
			id, _ := infer["id"].(string)
			writeClientInferenceFrame(t, client, map[string]any{"type": "error", "id": id, "code": tc.client})
			var streamErr error
			select {
			case streamErr = <-errCh:
			case <-time.After(10 * time.Second):
				t.Fatal("provider stream did not return after client error")
			}
			var providerErr *clientInferenceProviderError
			if !errors.As(streamErr, &providerErr) || providerErr.Code != tc.wantCode {
				t.Fatalf("stream error = %v, want code %s", streamErr, tc.wantCode)
			}
			writeClientInferenceFrame(t, client, map[string]any{"type": "stop"})
			expectClientInferenceClosed(t, client)
		})
	}
}

func TestClientInferenceDuplicateTerminalDropped(t *testing.T) {
	broker, client := newWireClientInferenceBroker(t)
	provider := &clientInferenceProvider{broker: broker, reauthorize: func(context.Context) error { return nil }}
	type outcome struct {
		response orchestrator.ProviderResponse
		err      error
	}
	resultCh := make(chan outcome, 1)
	go func() {
		response, err := provider.ChatStream(context.Background(), "vendor/exact", []orchestrator.Message{{Role: "user", Content: "hi"}}, nil, nil)
		resultCh <- outcome{response: response, err: err}
	}()
	infer := readClientInferenceFrame(t, client)
	id, _ := infer["id"].(string)
	result := map[string]any{"type": "result", "id": id, "text": "done", "tool_calls": []map[string]any{}, "input_tokens": 1, "output_tokens": 1}
	writeClientInferenceFrame(t, client, result)
	writeClientInferenceFrame(t, client, result)
	writeClientInferenceFrame(t, client, map[string]any{"type": "delta", "id": id, "delta": "late"})
	select {
	case got := <-resultCh:
		if got.err != nil || got.response.Message.Content != "done" {
			t.Fatalf("stream outcome = %+v, %v", got.response, got.err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("provider stream did not return")
	}
	writeClientInferenceFrame(t, client, map[string]any{"type": "stop"})
	expectClientInferenceClosed(t, client)
}

func TestClientInferenceToolCallValidation(t *testing.T) {
	tools := []orchestrator.Tool{{
		Name:        "lookup",
		Description: "Look up",
		Parameters:  map[string]any{"type": "object", "properties": map[string]any{"q": map[string]any{"type": "string"}}, "required": []string{"q"}},
	}}
	for _, tc := range []struct {
		name string
		call clientInferenceToolCall
	}{
		{name: "unknown tool", call: clientInferenceToolCall{ID: "call_1", Name: "other", Arguments: `{"q":"x"}`}},
		{name: "schema violation", call: clientInferenceToolCall{ID: "call_1", Name: "lookup", Arguments: `{}`}},
		{name: "arguments not json", call: clientInferenceToolCall{ID: "call_1", Name: "lookup", Arguments: "x"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			broker, client := newWireClientInferenceBroker(t)
			provider := &clientInferenceProvider{broker: broker, reauthorize: func(context.Context) error { return nil }}
			errCh := make(chan error, 1)
			go func() {
				_, err := provider.ChatStream(context.Background(), "vendor/exact", []orchestrator.Message{{Role: "user", Content: "hi"}}, tools, nil)
				errCh <- err
			}()
			infer := readClientInferenceFrame(t, client)
			id, _ := infer["id"].(string)
			writeClientInferenceFrame(t, client, map[string]any{
				"type": "result", "id": id, "text": "",
				"tool_calls":   []map[string]any{{"id": tc.call.ID, "name": tc.call.Name, "arguments": tc.call.Arguments}},
				"input_tokens": 1, "output_tokens": 1,
			})
			var streamErr error
			select {
			case streamErr = <-errCh:
			case <-time.After(10 * time.Second):
				t.Fatal("provider stream did not return")
			}
			var providerErr *clientInferenceProviderError
			if !errors.As(streamErr, &providerErr) || providerErr.Code != "malformed_response" {
				t.Fatalf("stream error = %v, want malformed_response", streamErr)
			}
			writeClientInferenceFrame(t, client, map[string]any{"type": "stop"})
			expectClientInferenceClosed(t, client)
		})
	}
}

func TestClientInferenceIncompleteResult(t *testing.T) {
	broker, client := newWireClientInferenceBroker(t)
	provider := &clientInferenceProvider{broker: broker, reauthorize: func(context.Context) error { return nil }}
	errCh := make(chan error, 1)
	go func() {
		_, err := provider.ChatStream(context.Background(), "vendor/exact", []orchestrator.Message{{Role: "user", Content: "hi"}}, nil, nil)
		errCh <- err
	}()
	infer := readClientInferenceFrame(t, client)
	id, _ := infer["id"].(string)
	writeClientInferenceFrame(t, client, map[string]any{
		"type": "result", "id": id, "text": "", "tool_calls": []map[string]any{},
		"input_tokens": 1, "output_tokens": 1,
	})
	var streamErr error
	select {
	case streamErr = <-errCh:
	case <-time.After(10 * time.Second):
		t.Fatal("provider stream did not return")
	}
	var providerErr *clientInferenceProviderError
	if !errors.As(streamErr, &providerErr) || providerErr.Code != "incomplete_response" {
		t.Fatalf("stream error = %v, want incomplete_response", streamErr)
	}
	writeClientInferenceFrame(t, client, map[string]any{"type": "stop"})
	expectClientInferenceClosed(t, client)
}

func TestClientInferenceCancelFrameOnContextCancel(t *testing.T) {
	broker, client := newClientInferenceBrokerPair(t)
	broker.openGate()
	provider := &clientInferenceProvider{broker: broker, reauthorize: func(context.Context) error { return nil }}
	callCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	errCh := make(chan error, 1)
	go func() {
		_, err := provider.ChatStream(callCtx, "vendor/exact", []orchestrator.Message{{Role: "user", Content: "hi"}}, nil, nil)
		errCh <- err
	}()
	infer := readClientInferenceFrame(t, client)
	id, _ := infer["id"].(string)
	cancel()
	cancelFrame := readClientInferenceFrame(t, client)
	if cancelFrame["type"] != "cancel" || cancelFrame["id"] != id {
		t.Fatalf("frame = %v, want cancel for %s", cancelFrame, id)
	}
	select {
	case err := <-errCh:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("stream error = %v, want context.Canceled", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("provider stream did not return after cancel")
	}
}

func TestClientInferenceDisconnectCancelsTurnContext(t *testing.T) {
	a, manager, background := newLiveClientInferenceTestAPI(t)
	server := serveClientInference(t, a)
	conn := mustDialClientInference(t, server, "/api/v1/atp/v3/chats/cht_1/client-inference-live")
	writeClientInferenceFrame(t, conn, liveClientInferenceBeginFrame("hi", "vendor/exact"))
	accepted := readClientInferenceFrame(t, conn)
	turnID, _ := accepted["turn_id"].(string)
	if accepted["type"] != "accepted" || turnID == "" {
		t.Fatalf("frame = %v, want accepted", accepted)
	}
	if frame := readClientInferenceFrame(t, conn); frame["type"] != "infer" {
		t.Fatalf("frame = %v, want infer", frame)
	}
	_ = conn.UnderlyingConn().Close()
	c, ok := manager.Get("cht_1")
	if !ok {
		t.Fatal("chat not found")
	}
	waitRelayTurnIdle(t, c, turnID)
	if len(background.models()) != 0 {
		t.Fatalf("background provider models = %v, want none", background.models())
	}
	terminal, ok := clientInferenceTerminalEvent(c, turnID)
	if !ok {
		t.Fatal("no terminal event after disconnect")
	}
	if terminal.Type != orchestrator.EventTurnCancelled && terminal.Type != orchestrator.EventTurnFailed {
		t.Fatalf("terminal event = %q, want cancelled or failed for accepted turn %s", terminal.Type, turnID)
	}
}

func TestClientInferenceSecondBeginRejected(t *testing.T) {
	a, _, _ := newLiveClientInferenceTestAPI(t)
	server := serveClientInference(t, a)
	conn := mustDialClientInference(t, server, "/api/v1/atp/v3/chats/cht_1/client-inference-live")
	begin := liveClientInferenceBeginFrame("hi", "vendor/exact")
	writeClientInferenceFrame(t, conn, begin)
	if frame := readClientInferenceFrame(t, conn); frame["type"] != "accepted" {
		t.Fatalf("frame = %v, want accepted", frame)
	}
	if frame := readClientInferenceFrame(t, conn); frame["type"] != "infer" {
		t.Fatalf("frame = %v, want infer", frame)
	}
	writeClientInferenceFrame(t, conn, begin)
	frame := readClientInferenceFrame(t, conn)
	if frame["type"] != "error" || frame["code"] != "invalid_request" {
		t.Fatalf("frame = %v, want invalid_request error", frame)
	}
	expectClientInferenceClosed(t, conn)
}

func TestClientInferencePingKeepalive(t *testing.T) {
	a, _, _ := newLiveClientInferenceTestAPI(t)
	a.clientInferencePingInterval = 20 * time.Millisecond
	server := serveClientInference(t, a)
	conn := mustDialClientInference(t, server, "/api/v1/atp/v3/chats/cht_1/client-inference-live")
	pings := make(chan struct{}, 4)
	conn.SetPingHandler(func(message string) error {
		pings <- struct{}{}
		return conn.WriteControl(websocket.PongMessage, []byte(message), time.Now().Add(10*time.Second))
	})
	writeClientInferenceFrame(t, conn, liveClientInferenceBeginFrame("hi", "vendor/exact"))
	if frame := readClientInferenceFrame(t, conn); frame["type"] != "accepted" {
		t.Fatalf("frame = %v, want accepted", frame)
	}
	if frame := readClientInferenceFrame(t, conn); frame["type"] != "infer" {
		t.Fatalf("frame = %v, want infer", frame)
	}
	closed := make(chan struct{})
	go func() {
		defer close(closed)
		for {
			var frame map[string]any
			if err := conn.ReadJSON(&frame); err != nil {
				return
			}
		}
	}()
	select {
	case <-pings:
		writeClientInferenceFrame(t, conn, map[string]any{"type": "stop"})
		select {
		case <-closed:
		case <-time.After(10 * time.Second):
			t.Fatal("connection did not close after stop")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no ping received from server")
	}
}

func messagesWithModelRequest(a *api, path, body string, header string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	if header != "" {
		request.Header.Set(protocol.Header, header)
	}
	request = request.WithContext(auth.WithIdentity(context.Background(), auth.Identity{ProjectID: "prj_test", KeyID: "key_test"}))
	router := chi.NewRouter()
	router.Post("/api/v1/atp/v3/chats/{chat_id}/messages-with-model", a.messagesWithModelChat)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	return response
}

func TestMessagesWithModelRequiresExplicitModel(t *testing.T) {
	catalog := &stubModelCatalog{}
	a, manager, provider, _ := newSelectionAPI(t, &selectionResolver{available: true}, catalog)

	response := messagesWithModelRequest(a, "/api/v1/atp/v3/chats/cht_1/messages-with-model", `{"message":"go"}`, "3")
	if response.Code != http.StatusUnprocessableEntity || !strings.Contains(response.Body.String(), `"code":"invalid_model"`) {
		t.Fatalf("omitted model response = %d %s", response.Code, response.Body.String())
	}
	response = messagesWithModelRequest(a, "/api/v1/atp/v3/chats/cht_1/messages-with-model", `{"message":"go","model":null}`, "3")
	if response.Code != http.StatusUnprocessableEntity || !strings.Contains(response.Body.String(), `"code":"invalid_model"`) {
		t.Fatalf("null model response = %d %s", response.Code, response.Body.String())
	}
	if len(provider.models()) != 0 {
		t.Fatalf("rejected requests called provider = %v", provider.models())
	}

	response = messagesWithModelRequest(a, "/api/v1/atp/v3/chats/cht_1/messages-with-model", `{"message":"go","model":"vendor/exact"}`, "3")
	if response.Code != http.StatusAccepted {
		t.Fatalf("explicit model response = %d %s", response.Code, response.Body.String())
	}
	waitForTerminalCount(t, manager, 1)
	if models := provider.models(); len(models) != 1 || models[0] != "vendor/exact" {
		t.Fatalf("provider models = %v", models)
	}
}

func TestMessagesWithModelRejectsOlderContractVersion(t *testing.T) {
	a, _, _, _ := newSelectionAPI(t, &selectionResolver{available: true}, &stubModelCatalog{})
	for _, header := range []string{"", "2"} {
		response := messagesWithModelRequest(a, "/api/v1/atp/v3/chats/cht_1/messages-with-model", `{"message":"go","model":"vendor/exact"}`, header)
		if response.Code != http.StatusUpgradeRequired || !strings.Contains(response.Body.String(), `"code":"contract_upgrade_required"`) {
			t.Fatalf("header %q response = %d %s", header, response.Code, response.Body.String())
		}
		if response.Header().Get(protocol.RequiredHeader) != "3" {
			t.Fatalf("header %q missing required contract version: %v", header, response.Header())
		}
	}
}

func TestMessagesWithoutModelUnchanged(t *testing.T) {
	a, manager, provider, _ := newSelectionAPI(t, &selectionResolver{available: true}, &stubModelCatalog{})
	response := selectionRequest(a, `{"message":"go"}`, "", "key_test")
	if response.Code != http.StatusAccepted {
		t.Fatalf("legacy messages response = %d %s", response.Code, response.Body.String())
	}
	waitForTerminalCount(t, manager, 1)
	if models := provider.models(); len(models) != 1 || models[0] != "configured/model" {
		t.Fatalf("provider models = %v", models)
	}
}

func TestClientInferenceReservesTerminalFrame(t *testing.T) {
	for _, overflow := range []bool{false, true} {
		name := "terminal_at_limit"
		if overflow {
			name = "too_many_deltas"
		}
		t.Run(name, func(t *testing.T) {
			broker, client := newWireClientInferenceBroker(t)
			provider := &clientInferenceProvider{broker: broker, reauthorize: func(context.Context) error { return nil }}
			type outcome struct {
				text string
				err  error
			}
			results := make(chan outcome, 1)
			go func() {
				response, err := provider.ChatStream(context.Background(), "vendor/exact", []orchestrator.Message{{Role: "user", Content: "hi"}}, nil, nil)
				results <- outcome{text: response.Message.Content, err: err}
			}()
			infer := readClientInferenceFrame(t, client)
			id, ok := infer["id"].(string)
			if infer["type"] != "infer" || !ok || id == "" {
				t.Fatalf("expected infer frame, got %v", infer)
			}
			for i := 0; i < clientInferenceMaxFrames-1; i++ {
				writeClientInferenceFrame(t, client, map[string]any{"type": "delta", "id": id, "delta": "x"})
			}
			answer := strings.Repeat("x", clientInferenceMaxFrames-1)
			if overflow {
				writeClientInferenceFrame(t, client, map[string]any{"type": "delta", "id": id, "delta": "x"})
			} else {
				writeClientInferenceFrame(t, client, map[string]any{
					"type": "result", "id": id, "text": answer, "tool_calls": []map[string]any{},
					"input_tokens": 1, "output_tokens": 1,
				})
			}
			select {
			case result := <-results:
				if overflow {
					if result.err == nil || result.err.Error() != "client inference: malformed_response" {
						t.Fatalf("expected bounded-frame rejection, got %v", result.err)
					}
				} else if result.err != nil || result.text != answer {
					t.Fatalf("terminal at limit: got %d bytes, err %v", len(result.text), result.err)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("provider stream did not complete")
			}
			writeClientInferenceFrame(t, client, map[string]any{"type": "stop"})
			expectClientInferenceClosed(t, client)
		})
	}
}
