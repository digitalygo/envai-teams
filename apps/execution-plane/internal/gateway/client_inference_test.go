package gateway

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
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

type clientInferenceStarterCall struct {
	message    string
	rootSource string
	rootModel  string
	ctx        context.Context
}

type clientInferenceFakeStarter struct {
	mu     sync.Mutex
	calls  []clientInferenceStarterCall
	turnID string
	err    error
	run    func(ctx context.Context, provider orchestrator.StreamingProvider)
}

func (f *clientInferenceFakeStarter) start(ctx context.Context, _ *chat.Chat, message, rootSource, rootModel string, provider orchestrator.StreamingProvider) (string, error) {
	f.mu.Lock()
	f.calls = append(f.calls, clientInferenceStarterCall{message: message, rootSource: rootSource, rootModel: rootModel, ctx: ctx})
	err := f.err
	turnID := f.turnID
	run := f.run
	f.mu.Unlock()
	if err != nil {
		return "", err
	}
	if turnID == "" {
		turnID = "cmpl_sim_test"
	}
	if run != nil {
		go run(ctx, provider)
	}
	return turnID, nil
}

func (f *clientInferenceFakeStarter) recorded() []clientInferenceStarterCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]clientInferenceStarterCall(nil), f.calls...)
}

const (
	testSimulatorProjectID = "prj_01ARZ3NDEKTSV4RRFFQ69G5FAV"
	testSimulatorKeyID     = "key_01ARZ3NDEKTSV4RRFFQ69G5FAV"
)

var testSimulatorDevice = base64.RawURLEncoding.EncodeToString([]byte{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23, 24, 25, 26, 27, 28, 29, 30, 31})

func testSimulatorDeviceDigest() string {
	digest := sha256.Sum256([]byte(testSimulatorDevice))
	return hex.EncodeToString(digest[:])
}

func setClientInferenceSimulatorEnv(t *testing.T) {
	t.Helper()
	t.Setenv(clientInferenceSimulationProjectEnv, testSimulatorProjectID)
	t.Setenv(clientInferenceSimulationDeviceSHA256Env, testSimulatorDeviceDigest())
}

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

func newClientInferenceTestAPI(t *testing.T, catalog *stubModelCatalog, starter *clientInferenceFakeStarter) *api {
	t.Helper()
	setClientInferenceSimulatorEnv(t)
	a, _, _, _ := newSelectionAPI(t, &selectionResolver{available: true}, catalog)
	a.startClientInference = starter.start
	a.authDB = simulatorTargetResolver{}
	return a
}

func serveClientInference(t *testing.T, a *api) *httptest.Server {
	t.Helper()
	server, _ := serveClientInferenceWithControl(t, a)
	return server
}

func serveClientInferenceWithControl(t *testing.T, a *api) (*httptest.Server, *simulatorReauthControl) {
	t.Helper()
	setClientInferenceSimulatorEnv(t)
	a.authDB = simulatorTargetResolver{}
	control := &simulatorReauthControl{}
	router := chi.NewRouter()
	router.Get("/api/v1/atp/v3/chats/{chat_id}/client-inference", func(w http.ResponseWriter, r *http.Request) {
		ctx, err := auth.WithInternalIdentity(r.Context(), auth.Identity{ProjectID: testSimulatorProjectID, KeyID: testSimulatorKeyID}, control.reauthorize)
		if err != nil {
			t.Errorf("WithInternalIdentity: %v", err)
			return
		}
		a.clientInferenceChat(w, r.WithContext(ctx))
	})
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	return server, control
}

func dialClientInference(t *testing.T, server *httptest.Server, path string, headers http.Header) (*websocket.Conn, *http.Response, error) {
	t.Helper()
	if headers == nil {
		headers = http.Header{}
	}
	if len(headers[http.CanonicalHeaderKey(clientInferenceSimulatorDeviceHeader)]) == 0 {
		headers.Set(clientInferenceSimulatorDeviceHeader, testSimulatorDevice)
	}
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
	if err := conn.ReadJSON(&frame); err == nil {
		t.Fatalf("expected closed connection, got frame %v", frame)
	}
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

func TestClientInferenceDisabledReturns404AndNoCapability(t *testing.T) {
	t.Setenv(clientInferenceSimulationEnv, "")
	starter := &clientInferenceFakeStarter{}
	a := newClientInferenceTestAPI(t, &stubModelCatalog{}, starter)
	server := serveClientInference(t, a)
	_, resp, err := dialClientInference(t, server, "/api/v1/atp/v3/chats/cht_1/client-inference", nil)
	if err == nil {
		t.Fatal("disabled client inference accepted websocket upgrade")
	}
	if resp == nil || resp.StatusCode != http.StatusNotFound {
		t.Fatalf("disabled status = %v, want 404", resp.StatusCode)
	}
	if len(starter.recorded()) != 0 {
		t.Fatal("disabled client inference started a turn")
	}
	if hasSimulationFeature(clientInferenceCapabilities(t, a, "/api/v1/atp/v3/capabilities", testSimulatorProjectID)) {
		t.Fatal("disabled client inference advertised smidja_client_inference_simulation")
	}
	for _, capabilities := range []CapabilitiesResponse{CapabilitiesFor(3), CapabilitiesFor(2), Capabilities()} {
		if hasSimulationFeature(capabilities) {
			t.Fatal("unscoped capabilities advertise smidja_client_inference_simulation")
		}
	}
}

func TestClientInferenceCapabilityOnlyWhenEnabled(t *testing.T) {
	t.Setenv(clientInferenceSimulationEnv, "true")
	setClientInferenceSimulatorEnv(t)
	a, _, _, _ := newSelectionAPI(t, &selectionResolver{available: true}, &stubModelCatalog{})
	if !hasSimulationFeature(clientInferenceCapabilities(t, a, "/api/v1/atp/v3/capabilities", testSimulatorProjectID)) {
		t.Fatal("configured v3 capabilities omit smidja_client_inference_simulation for simulator project")
	}
	if hasSimulationFeature(clientInferenceCapabilities(t, a, "/api/v1/atp/v3/capabilities", "prj_test")) {
		t.Fatal("v3 capabilities advertise simulation to non-simulator project")
	}
	if hasSimulationFeature(clientInferenceCapabilities(t, a, "/api/v1/capabilities", testSimulatorProjectID)) {
		t.Fatal("legacy capabilities advertise smidja_client_inference_simulation")
	}
	for _, capabilities := range []CapabilitiesResponse{CapabilitiesFor(2), Capabilities()} {
		if hasSimulationFeature(capabilities) {
			t.Fatal("legacy capabilities advertise smidja_client_inference_simulation")
		}
	}
}

func TestClientInferenceRejectsBrowserOrigin(t *testing.T) {
	t.Setenv(clientInferenceSimulationEnv, "true")
	a := newClientInferenceTestAPI(t, &stubModelCatalog{}, &clientInferenceFakeStarter{})
	server := serveClientInference(t, a)
	headers := http.Header{}
	headers.Set("Origin", "https://browser.example")
	_, resp, err := dialClientInference(t, server, "/api/v1/atp/v3/chats/cht_1/client-inference", headers)
	if err == nil {
		t.Fatal("browser origin accepted websocket upgrade")
	}
	if resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("origin status = %v, want 403", resp.StatusCode)
	}
}

func TestClientInferenceRejectsURLBearer(t *testing.T) {
	t.Setenv(clientInferenceSimulationEnv, "true")
	a := newClientInferenceTestAPI(t, &stubModelCatalog{}, &clientInferenceFakeStarter{})
	server := serveClientInference(t, a)
	_, resp, err := dialClientInference(t, server, "/api/v1/atp/v3/chats/cht_1/client-inference?access_token=envai_sk_x", nil)
	if err == nil {
		t.Fatal("url bearer accepted websocket upgrade")
	}
	if resp == nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("url bearer status = %v, want 401", resp.StatusCode)
	}
}

func TestClientInferenceForeignChatNotFoundBeforeUpgrade(t *testing.T) {
	t.Setenv(clientInferenceSimulationEnv, "true")
	starter := &clientInferenceFakeStarter{}
	a := newClientInferenceTestAPI(t, &stubModelCatalog{}, starter)
	server := serveClientInference(t, a)
	_, resp, err := dialClientInference(t, server, "/api/v1/atp/v3/chats/cht_2/client-inference", nil)
	if err == nil {
		t.Fatal("foreign chat accepted websocket upgrade")
	}
	if resp == nil || resp.StatusCode != http.StatusNotFound {
		t.Fatalf("foreign chat status = %v, want 404", resp.StatusCode)
	}
	if len(starter.recorded()) != 0 {
		t.Fatal("foreign chat started a turn")
	}
}

func TestClientInferenceBeginValidation(t *testing.T) {
	t.Setenv(clientInferenceSimulationEnv, "true")
	for _, tc := range []struct {
		name  string
		frame any
	}{
		{name: "not begin", frame: map[string]any{"type": "message", "message": "hi"}},
		{name: "wrong mode", frame: map[string]any{"type": "begin", "mode": "live", "message": "hi", "root_source": "project"}},
		{name: "empty message", frame: map[string]any{"type": "begin", "mode": "simulation", "message": "  ", "root_source": "project"}},
		{name: "bad root source", frame: map[string]any{"type": "begin", "mode": "simulation", "message": "hi", "root_source": "device"}},
		{name: "unknown field", frame: map[string]any{"type": "begin", "mode": "simulation", "message": "hi", "root_source": "project", "extra": true}},
		{name: "padded model", frame: map[string]any{"type": "begin", "mode": "simulation", "message": "hi", "root_source": "project", "root_model": " vendor/exact "}},
		{name: "null model", frame: map[string]any{"type": "begin", "mode": "simulation", "message": "hi", "root_source": "project", "root_model": nil}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			starter := &clientInferenceFakeStarter{}
			a := newClientInferenceTestAPI(t, &stubModelCatalog{}, starter)
			server := serveClientInference(t, a)
			conn := mustDialClientInference(t, server, "/api/v1/atp/v3/chats/cht_1/client-inference")
			writeClientInferenceFrame(t, conn, tc.frame)
			frame := readClientInferenceFrame(t, conn)
			if frame["type"] != "error" || frame["code"] != "invalid_request" {
				t.Fatalf("frame = %v, want invalid_request error", frame)
			}
			expectClientInferenceClosed(t, conn)
			if len(starter.recorded()) != 0 {
				t.Fatal("invalid begin started a turn")
			}
		})
	}
}

func TestClientInferenceModelValidationForProject(t *testing.T) {
	t.Setenv(clientInferenceSimulationEnv, "true")
	catalog := &stubModelCatalog{results: map[string]error{"vendor/exact": orchestrator.ErrUnknownModel}}
	starter := &clientInferenceFakeStarter{}
	a := newClientInferenceTestAPI(t, catalog, starter)
	server := serveClientInference(t, a)
	conn := mustDialClientInference(t, server, "/api/v1/atp/v3/chats/cht_1/client-inference")
	writeClientInferenceFrame(t, conn, map[string]any{"type": "begin", "mode": "simulation", "message": "hi", "root_source": "project", "root_model": "vendor/exact"})
	frame := readClientInferenceFrame(t, conn)
	if frame["type"] != "error" || frame["code"] != "model_unavailable" {
		t.Fatalf("frame = %v, want model_unavailable error", frame)
	}
	expectClientInferenceClosed(t, conn)
	if len(starter.recorded()) != 0 {
		t.Fatal("invalid project model started a turn")
	}
}

func TestClientInferenceChatGPTPlanModelNotCatalogValidated(t *testing.T) {
	t.Setenv(clientInferenceSimulationEnv, "true")
	catalog := &stubModelCatalog{err: orchestrator.ErrModelCatalogUnavailable}
	starter := &clientInferenceFakeStarter{}
	a := newClientInferenceTestAPI(t, catalog, starter)
	server := serveClientInference(t, a)
	conn := mustDialClientInference(t, server, "/api/v1/atp/v3/chats/cht_1/client-inference")
	writeClientInferenceFrame(t, conn, map[string]any{"type": "begin", "mode": "simulation", "message": "hi", "root_source": "chatgpt_plan", "root_model": "device/model"})
	frame := readClientInferenceFrame(t, conn)
	if frame["type"] != "accepted" || frame["turn_id"] != "cmpl_sim_test" {
		t.Fatalf("frame = %v, want accepted", frame)
	}
	if catalog.callCount() != 0 {
		t.Fatal("chatgpt_plan model was catalog validated")
	}
	calls := starter.recorded()
	if len(calls) != 1 || calls[0].rootSource != "chatgpt_plan" || calls[0].rootModel != "device/model" || calls[0].message != "hi" {
		t.Fatalf("starter calls = %+v", calls)
	}
	writeClientInferenceFrame(t, conn, map[string]any{"type": "stop"})
	expectClientInferenceClosed(t, conn)
}

func TestClientInferenceRoundTrip(t *testing.T) {
	t.Setenv(clientInferenceSimulationEnv, "true")
	starter := &clientInferenceFakeStarter{}
	type streamResult struct {
		response orchestrator.ProviderResponse
		err      error
		deltas   []string
	}
	resultCh := make(chan streamResult, 1)
	starter.run = func(ctx context.Context, provider orchestrator.StreamingProvider) {
		var deltas []string
		response, err := provider.ChatStream(ctx, "vendor/exact", []orchestrator.Message{
			{Role: "system", Content: "be brief"},
			{Role: "user", Content: "hi"},
			{Role: "assistant", ToolCalls: []orchestrator.ToolCall{{ID: "call_0", Name: "lookup", Arguments: `{"q":"a"}`}}},
			{Role: "tool", Content: "prior result", ToolCallID: "call_0"},
		}, []orchestrator.Tool{{
			Name:        "lookup",
			Description: "Look up",
			Parameters:  map[string]any{"type": "object", "properties": map[string]any{"q": map[string]any{"type": "string"}}, "required": []string{"q"}},
		}}, func(delta string) error {
			deltas = append(deltas, delta)
			return nil
		})
		resultCh <- streamResult{response: response, err: err, deltas: deltas}
	}
	a := newClientInferenceTestAPI(t, &stubModelCatalog{}, starter)
	server := serveClientInference(t, a)
	conn := mustDialClientInference(t, server, "/api/v1/atp/v3/chats/cht_1/client-inference")
	writeClientInferenceFrame(t, conn, map[string]any{"type": "begin", "mode": "simulation", "message": "hello device", "root_source": "project", "root_model": "vendor/exact"})
	accepted := readClientInferenceFrame(t, conn)
	if accepted["type"] != "accepted" || accepted["turn_id"] != "cmpl_sim_test" {
		t.Fatalf("first frame = %v, want accepted before infer", accepted)
	}
	infer := readClientInferenceFrame(t, conn)
	if infer["type"] != "infer" {
		t.Fatalf("second frame = %v, want infer", infer)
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
	tools, _ := infer["tools"].([]any)
	if len(tools) != 1 {
		t.Fatalf("infer tools = %v", infer["tools"])
	}
	writeClientInferenceFrame(t, conn, map[string]any{"type": "delta", "id": id, "delta": "Hello "})
	writeClientInferenceFrame(t, conn, map[string]any{"type": "delta", "id": id, "delta": "world"})
	writeClientInferenceFrame(t, conn, map[string]any{"type": "result", "id": id, "text": "Hello world", "tool_calls": []map[string]any{{"id": "call_1", "name": "lookup", "arguments": `{"q":"x"}`}}, "input_tokens": 10, "output_tokens": 5})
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
	calls := starter.recorded()
	if len(calls) != 1 || calls[0].message != "hello device" || calls[0].rootSource != "project" || calls[0].rootModel != "vendor/exact" {
		t.Fatalf("starter calls = %+v", calls)
	}
	if identity, ok := auth.IdentityFromContext(calls[0].ctx); !ok || identity.ProjectID != testSimulatorProjectID {
		t.Fatal("starter context missing initiating identity")
	}
	writeClientInferenceFrame(t, conn, map[string]any{"type": "stop"})
	expectClientInferenceClosed(t, conn)
}

func TestClientInferenceClientErrorCodes(t *testing.T) {
	t.Setenv(clientInferenceSimulationEnv, "true")
	for _, tc := range []struct {
		name     string
		client   string
		wantCode string
	}{
		{name: "plan exhausted passthrough", client: "plan_exhausted", wantCode: "plan_exhausted"},
		{name: "unknown code rejected", client: "weird", wantCode: "invalid_request"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			starter := &clientInferenceFakeStarter{}
			errCh := make(chan error, 1)
			starter.run = func(ctx context.Context, provider orchestrator.StreamingProvider) {
				_, err := provider.ChatStream(ctx, "vendor/exact", []orchestrator.Message{{Role: "user", Content: "hi"}}, nil, nil)
				errCh <- err
			}
			a := newClientInferenceTestAPI(t, &stubModelCatalog{}, starter)
			server := serveClientInference(t, a)
			conn := mustDialClientInference(t, server, "/api/v1/atp/v3/chats/cht_1/client-inference")
			writeClientInferenceFrame(t, conn, map[string]any{"type": "begin", "mode": "simulation", "message": "hi", "root_source": "project"})
			if frame := readClientInferenceFrame(t, conn); frame["type"] != "accepted" {
				t.Fatalf("frame = %v, want accepted", frame)
			}
			infer := readClientInferenceFrame(t, conn)
			id, _ := infer["id"].(string)
			writeClientInferenceFrame(t, conn, map[string]any{"type": "error", "id": id, "code": tc.client})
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
			writeClientInferenceFrame(t, conn, map[string]any{"type": "stop"})
			expectClientInferenceClosed(t, conn)
		})
	}
}

func TestClientInferenceDuplicateTerminalDropped(t *testing.T) {
	t.Setenv(clientInferenceSimulationEnv, "true")
	starter := &clientInferenceFakeStarter{}
	errCh := make(chan error, 1)
	starter.run = func(ctx context.Context, provider orchestrator.StreamingProvider) {
		response, err := provider.ChatStream(ctx, "vendor/exact", []orchestrator.Message{{Role: "user", Content: "hi"}}, nil, nil)
		_ = response
		errCh <- err
	}
	a := newClientInferenceTestAPI(t, &stubModelCatalog{}, starter)
	server := serveClientInference(t, a)
	conn := mustDialClientInference(t, server, "/api/v1/atp/v3/chats/cht_1/client-inference")
	writeClientInferenceFrame(t, conn, map[string]any{"type": "begin", "mode": "simulation", "message": "hi", "root_source": "project"})
	if frame := readClientInferenceFrame(t, conn); frame["type"] != "accepted" {
		t.Fatalf("frame = %v, want accepted", frame)
	}
	infer := readClientInferenceFrame(t, conn)
	id, _ := infer["id"].(string)
	result := map[string]any{"type": "result", "id": id, "text": "done", "tool_calls": []map[string]any{}, "input_tokens": 1, "output_tokens": 1}
	writeClientInferenceFrame(t, conn, result)
	writeClientInferenceFrame(t, conn, result)
	writeClientInferenceFrame(t, conn, map[string]any{"type": "delta", "id": id, "delta": "late"})
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("stream error: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("provider stream did not return")
	}
	writeClientInferenceFrame(t, conn, map[string]any{"type": "stop"})
	expectClientInferenceClosed(t, conn)
}

func TestClientInferenceToolCallValidation(t *testing.T) {
	t.Setenv(clientInferenceSimulationEnv, "true")
	tools := []orchestrator.Tool{{
		Name:        "lookup",
		Description: "Look up",
		Parameters:  map[string]any{"type": "object", "properties": map[string]any{"q": map[string]any{"type": "string"}}, "required": []string{"q"}},
	}}
	for _, tc := range []struct {
		name string
		call map[string]any
	}{
		{name: "unknown tool", call: map[string]any{"id": "call_1", "name": "other", "arguments": `{"q":"x"}`}},
		{name: "schema violation", call: map[string]any{"id": "call_1", "name": "lookup", "arguments": `{}`}},
		{name: "arguments not json", call: map[string]any{"id": "call_1", "name": "lookup", "arguments": "x"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			starter := &clientInferenceFakeStarter{}
			errCh := make(chan error, 1)
			starter.run = func(ctx context.Context, provider orchestrator.StreamingProvider) {
				_, err := provider.ChatStream(ctx, "vendor/exact", []orchestrator.Message{{Role: "user", Content: "hi"}}, tools, nil)
				errCh <- err
			}
			a := newClientInferenceTestAPI(t, &stubModelCatalog{}, starter)
			server := serveClientInference(t, a)
			conn := mustDialClientInference(t, server, "/api/v1/atp/v3/chats/cht_1/client-inference")
			writeClientInferenceFrame(t, conn, map[string]any{"type": "begin", "mode": "simulation", "message": "hi", "root_source": "project"})
			if frame := readClientInferenceFrame(t, conn); frame["type"] != "accepted" {
				t.Fatalf("frame = %v, want accepted", frame)
			}
			infer := readClientInferenceFrame(t, conn)
			id, _ := infer["id"].(string)
			writeClientInferenceFrame(t, conn, map[string]any{"type": "result", "id": id, "text": "", "tool_calls": []map[string]any{tc.call}, "input_tokens": 1, "output_tokens": 1})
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
			writeClientInferenceFrame(t, conn, map[string]any{"type": "stop"})
			expectClientInferenceClosed(t, conn)
		})
	}
}

func TestClientInferenceIncompleteResult(t *testing.T) {
	t.Setenv(clientInferenceSimulationEnv, "true")
	starter := &clientInferenceFakeStarter{}
	errCh := make(chan error, 1)
	starter.run = func(ctx context.Context, provider orchestrator.StreamingProvider) {
		_, err := provider.ChatStream(ctx, "vendor/exact", []orchestrator.Message{{Role: "user", Content: "hi"}}, nil, nil)
		errCh <- err
	}
	a := newClientInferenceTestAPI(t, &stubModelCatalog{}, starter)
	server := serveClientInference(t, a)
	conn := mustDialClientInference(t, server, "/api/v1/atp/v3/chats/cht_1/client-inference")
	writeClientInferenceFrame(t, conn, map[string]any{"type": "begin", "mode": "simulation", "message": "hi", "root_source": "project"})
	if frame := readClientInferenceFrame(t, conn); frame["type"] != "accepted" {
		t.Fatalf("frame = %v, want accepted", frame)
	}
	infer := readClientInferenceFrame(t, conn)
	id, _ := infer["id"].(string)
	writeClientInferenceFrame(t, conn, map[string]any{"type": "result", "id": id, "text": "", "tool_calls": []map[string]any{}, "input_tokens": 1, "output_tokens": 1})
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
	writeClientInferenceFrame(t, conn, map[string]any{"type": "stop"})
	expectClientInferenceClosed(t, conn)
}

func TestClientInferenceCancelFrameOnContextCancel(t *testing.T) {
	t.Setenv(clientInferenceSimulationEnv, "true")
	starter := &clientInferenceFakeStarter{}
	cancelCh := make(chan context.CancelFunc, 1)
	errCh := make(chan error, 1)
	starter.run = func(ctx context.Context, provider orchestrator.StreamingProvider) {
		callCtx, cancel := context.WithCancel(ctx)
		cancelCh <- cancel
		_, err := provider.ChatStream(callCtx, "vendor/exact", []orchestrator.Message{{Role: "user", Content: "hi"}}, nil, nil)
		errCh <- err
	}
	a := newClientInferenceTestAPI(t, &stubModelCatalog{}, starter)
	server := serveClientInference(t, a)
	conn := mustDialClientInference(t, server, "/api/v1/atp/v3/chats/cht_1/client-inference")
	writeClientInferenceFrame(t, conn, map[string]any{"type": "begin", "mode": "simulation", "message": "hi", "root_source": "project"})
	if frame := readClientInferenceFrame(t, conn); frame["type"] != "accepted" {
		t.Fatalf("frame = %v, want accepted", frame)
	}
	infer := readClientInferenceFrame(t, conn)
	id, _ := infer["id"].(string)
	cancel := <-cancelCh
	cancel()
	cancelFrame := readClientInferenceFrame(t, conn)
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
	writeClientInferenceFrame(t, conn, map[string]any{"type": "stop"})
	expectClientInferenceClosed(t, conn)
}

func TestClientInferenceDisconnectCancelsTurnContext(t *testing.T) {
	t.Setenv(clientInferenceSimulationEnv, "true")
	starter := &clientInferenceFakeStarter{}
	errCh := make(chan error, 1)
	starter.run = func(ctx context.Context, provider orchestrator.StreamingProvider) {
		_, err := provider.ChatStream(ctx, "vendor/exact", []orchestrator.Message{{Role: "user", Content: "hi"}}, nil, nil)
		errCh <- err
	}
	a := newClientInferenceTestAPI(t, &stubModelCatalog{}, starter)
	server := serveClientInference(t, a)
	conn := mustDialClientInference(t, server, "/api/v1/atp/v3/chats/cht_1/client-inference")
	writeClientInferenceFrame(t, conn, map[string]any{"type": "begin", "mode": "simulation", "message": "hi", "root_source": "project"})
	if frame := readClientInferenceFrame(t, conn); frame["type"] != "accepted" {
		t.Fatalf("frame = %v, want accepted", frame)
	}
	if frame := readClientInferenceFrame(t, conn); frame["type"] != "infer" {
		t.Fatalf("frame = %v, want infer", frame)
	}
	_ = conn.UnderlyingConn().Close()
	select {
	case err := <-errCh:
		if !errors.Is(err, context.Canceled) {
			var providerErr *clientInferenceProviderError
			if !errors.As(err, &providerErr) || providerErr.Code != "client_unavailable" {
				t.Fatalf("stream error = %v, want context.Canceled or client_unavailable", err)
			}
		}
	case <-time.After(10 * time.Second):
		t.Fatal("provider stream did not return after disconnect")
	}
	calls := starter.recorded()
	if len(calls) != 1 {
		t.Fatalf("starter calls = %+v", calls)
	}
	deadline := time.Now().Add(10 * time.Second)
	for calls[0].ctx.Err() == nil && time.Now().Before(deadline) {
		time.Sleep(2 * time.Millisecond)
	}
	if calls[0].ctx.Err() == nil {
		t.Fatal("turn context was not cancelled on disconnect")
	}
}

func TestClientInferenceSecondBeginRejected(t *testing.T) {
	t.Setenv(clientInferenceSimulationEnv, "true")
	a := newClientInferenceTestAPI(t, &stubModelCatalog{}, &clientInferenceFakeStarter{})
	server := serveClientInference(t, a)
	conn := mustDialClientInference(t, server, "/api/v1/atp/v3/chats/cht_1/client-inference")
	begin := map[string]any{"type": "begin", "mode": "simulation", "message": "hi", "root_source": "project"}
	writeClientInferenceFrame(t, conn, begin)
	if frame := readClientInferenceFrame(t, conn); frame["type"] != "accepted" {
		t.Fatalf("frame = %v, want accepted", frame)
	}
	writeClientInferenceFrame(t, conn, begin)
	frame := readClientInferenceFrame(t, conn)
	if frame["type"] != "error" || frame["code"] != "invalid_request" {
		t.Fatalf("frame = %v, want invalid_request error", frame)
	}
	expectClientInferenceClosed(t, conn)
}

func TestClientInferencePingKeepalive(t *testing.T) {
	t.Setenv(clientInferenceSimulationEnv, "true")
	a := newClientInferenceTestAPI(t, &stubModelCatalog{}, &clientInferenceFakeStarter{})
	a.clientInferencePingInterval = 20 * time.Millisecond
	server := serveClientInference(t, a)
	conn := mustDialClientInference(t, server, "/api/v1/atp/v3/chats/cht_1/client-inference")
	pings := make(chan struct{}, 4)
	conn.SetPingHandler(func(message string) error {
		pings <- struct{}{}
		return conn.WriteControl(websocket.PongMessage, []byte(message), time.Now().Add(10*time.Second))
	})
	writeClientInferenceFrame(t, conn, map[string]any{"type": "begin", "mode": "simulation", "message": "hi", "root_source": "project"})
	if frame := readClientInferenceFrame(t, conn); frame["type"] != "accepted" {
		t.Fatalf("frame = %v, want accepted", frame)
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

func TestDefaultClientInferenceStarterStartsTurnThroughRealChat(t *testing.T) {
	_, manager, provider, _ := newSelectionAPI(t, &selectionResolver{available: true}, &stubModelCatalog{})
	c, err := manager.GetOrCreate(context.Background(), "prj_test", "wsp_1", "cht_1")
	if err != nil {
		t.Fatal(err)
	}
	ctx := auth.WithIdentity(context.Background(), auth.Identity{ProjectID: "prj_test", KeyID: "key_test"})
	turnID, err := defaultClientInferenceStarter(ctx, c, "hi", "project", "vendor/exact", &clientInferenceProvider{broker: newClientInferenceBroker(nil), reauthorize: func(context.Context) error { return nil }})
	if err != nil {
		t.Fatalf("default starter error: %v", err)
	}
	if turnID == "" || turnID != c.TurnID() {
		t.Fatalf("turn id = %q, chat turn id = %q", turnID, c.TurnID())
	}
	waitForTerminalCount(t, manager, 1)
	if models := provider.models(); len(models) != 1 || models[0] != "vendor/exact" {
		t.Fatalf("provider models = %v", models)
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
			t.Setenv(clientInferenceSimulationEnv, "true")
			type outcome struct {
				text string
				err  error
			}
			results := make(chan outcome, 1)
			starter := &clientInferenceFakeStarter{run: func(ctx context.Context, provider orchestrator.StreamingProvider) {
				response, err := provider.ChatStream(ctx, "vendor/exact", []orchestrator.Message{{Role: "user", Content: "hi"}}, nil, nil)
				results <- outcome{text: response.Message.Content, err: err}
			}}
			a := newClientInferenceTestAPI(t, &stubModelCatalog{}, starter)
			server := serveClientInference(t, a)
			conn := mustDialClientInference(t, server, "/api/v1/atp/v3/chats/cht_1/client-inference")
			writeClientInferenceFrame(t, conn, map[string]any{"type": "begin", "mode": "simulation", "message": "hi", "root_source": "project", "root_model": "vendor/exact"})
			if accepted := readClientInferenceFrame(t, conn); accepted["type"] != "accepted" {
				t.Fatalf("expected accepted, got %v", accepted)
			}
			infer := readClientInferenceFrame(t, conn)
			id, ok := infer["id"].(string)
			if infer["type"] != "infer" || !ok || id == "" {
				t.Fatalf("expected infer frame, got %v", infer)
			}
			for i := 0; i < clientInferenceMaxFrames-1; i++ {
				writeClientInferenceFrame(t, conn, map[string]any{"type": "delta", "id": id, "delta": "x"})
			}
			answer := strings.Repeat("x", clientInferenceMaxFrames-1)
			if overflow {
				writeClientInferenceFrame(t, conn, map[string]any{"type": "delta", "id": id, "delta": "x"})
			} else {
				writeClientInferenceFrame(t, conn, map[string]any{"type": "result", "id": id, "text": answer, "input_tokens": 1, "output_tokens": 1})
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
		})
	}
}
