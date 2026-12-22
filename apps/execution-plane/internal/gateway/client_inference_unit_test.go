package gateway

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/billing"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/chat"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/gorilla/websocket"
)

func TestClientInferenceProviderErrorString(t *testing.T) {
	err := &clientInferenceProviderError{Code: "plan_exhausted"}
	if !strings.Contains(err.Error(), "plan_exhausted") {
		t.Fatalf("error = %q", err.Error())
	}
}

func TestClientInferenceAdmissionCode(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{name: "billing denied", err: &chat.BillingDenied{Denial: &billing.DenialError{Code: "insufficient_credit"}}, want: "plan_exhausted"},
		{name: "client inference unavailable", err: chat.ErrClientInferenceUnavailable, want: "invalid_request"},
		{name: "unknown model", err: orchestrator.ErrUnknownModel, want: "model_unavailable"},
		{name: "model unavailable", err: orchestrator.ErrModelUnavailable, want: "model_unavailable"},
		{name: "model incompatible", err: orchestrator.ErrModelIncompatible, want: "model_unavailable"},
		{name: "catalog unavailable", err: orchestrator.ErrModelCatalogUnavailable, want: "model_unavailable"},
		{name: "invalid message", err: chat.ErrInvalidMessage, want: "invalid_request"},
		{name: "turn in progress", err: chat.ErrTurnInProgress, want: "session_unavailable"},
		{name: "cancelled", err: context.Canceled, want: "cancelled"},
		{name: "generic", err: errors.New("boom"), want: "session_unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := clientInferenceAdmissionCode(tc.err); got != tc.want {
				t.Fatalf("code = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestDecodeClientInferenceClientFrame(t *testing.T) {
	if frame, ok := decodeClientInferenceClientFrame([]byte(`{"type":"delta","id":"inf_1","delta":"x"}`)); !ok || frame.Delta != "x" {
		t.Fatalf("valid frame = %+v, %v", frame, ok)
	}
	for _, raw := range []string{
		`{nope`,
		`{"type":"delta","id":"inf_1","delta":"x"} {"type":"stop"}`,
		`{"type":"delta","id":"inf_1","delta":"x","extra":true}`,
	} {
		if _, ok := decodeClientInferenceClientFrame([]byte(raw)); ok {
			t.Fatalf("frame %s decoded", raw)
		}
	}
}

func TestValidateClientInferenceResultEdges(t *testing.T) {
	tools := []orchestrator.Tool{{Name: "lookup", Parameters: map[string]any{"type": "object"}}}
	input := 1
	output := 1
	negative := -1
	for _, tc := range []struct {
		name  string
		frame clientInferenceClientFrame
		want  string
	}{
		{name: "missing tokens", frame: clientInferenceClientFrame{Text: "x"}, want: "malformed_response"},
		{name: "negative tokens", frame: clientInferenceClientFrame{Text: "x", InputTokens: &negative, OutputTokens: &output}, want: "malformed_response"},
		{name: "empty call id", frame: clientInferenceClientFrame{ToolCalls: []clientInferenceToolCall{{Name: "lookup", Arguments: `{}`}}, InputTokens: &input, OutputTokens: &output}, want: "malformed_response"},
		{name: "duplicate call id", frame: clientInferenceClientFrame{ToolCalls: []clientInferenceToolCall{{ID: "call_1", Name: "lookup", Arguments: `{}`}, {ID: "call_1", Name: "lookup", Arguments: `{}`}}, InputTokens: &input, OutputTokens: &output}, want: "malformed_response"},
		{name: "valid", frame: clientInferenceClientFrame{Text: "x", InputTokens: &input, OutputTokens: &output}, want: ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, code := validateClientInferenceResult(tools, tc.frame)
			if code != tc.want {
				t.Fatalf("code = %q, want %q", code, tc.want)
			}
		})
	}
}

func TestValidateClientInferenceArgumentsErrors(t *testing.T) {
	if err := validateClientInferenceArguments(map[string]any{"type": "object", "properties": map[string]any{"q": map[string]any{"type": "string"}}, "required": []string{"q"}}, map[string]any{"q": "x"}); err != nil {
		t.Fatalf("valid arguments: %v", err)
	}
	if err := validateClientInferenceArguments(map[string]any{"type": 123}, map[string]any{}); err == nil {
		t.Fatal("invalid schema type accepted")
	}
	if err := validateClientInferenceArguments(map[string]any{"$ref": "#/missing"}, map[string]any{}); err == nil {
		t.Fatal("broken ref accepted")
	}
}

func TestBuildClientInferenceInferNilParameters(t *testing.T) {
	infer := buildClientInferenceInfer("inf_1", "model", nil, []orchestrator.Tool{{Name: "lookup"}})
	if len(infer.Tools) != 1 || infer.Tools[0].Parameters == nil {
		t.Fatalf("infer = %+v", infer)
	}
	if len(infer.Messages) != 0 {
		t.Fatalf("infer messages = %+v", infer.Messages)
	}
}

func TestClientInferenceWriteFrameMarshalError(t *testing.T) {
	broker := &clientInferenceBroker{}
	if err := broker.writeFrame(func() {}); err == nil {
		t.Fatal("unmarshalable frame accepted")
	}
}

func newClientInferenceBrokerPair(t *testing.T) (*clientInferenceBroker, *websocket.Conn) {
	t.Helper()
	connCh := make(chan *websocket.Conn, 1)
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		connCh <- conn
	}))
	t.Cleanup(server.Close)
	url := strings.Replace(server.URL, "http", "ws", 1)
	client, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	select {
	case conn := <-connCh:
		t.Cleanup(func() { _ = conn.Close() })
		return newClientInferenceBroker(conn), client
	case <-time.After(10 * time.Second):
		t.Fatal("server connection not ready")
		return nil, nil
	}
}

func TestClientInferenceBrokerGating(t *testing.T) {
	broker, _ := newClientInferenceBrokerPair(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := broker.writeGated(ctx, map[string]any{"type": "infer"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("gated write with cancelled context = %v", err)
	}
	broker.openGate()
	broker.close()
	if err := broker.writeGated(context.Background(), map[string]any{"type": "infer"}); !errors.Is(err, errClientInferenceUnavailable) {
		t.Fatalf("gated write after close = %v", err)
	}
}

func TestClientInferenceBrokerRegistrationCap(t *testing.T) {
	broker, _ := newClientInferenceBrokerPair(t)
	var first *clientInferenceCall
	for i := 0; i < clientInferenceMaxConcurrency; i++ {
		call, err := broker.register(context.Background(), "model", nil)
		if err != nil {
			t.Fatalf("register %d: %v", i, err)
		}
		if first == nil {
			first = call
		}
	}
	if _, err := broker.register(context.Background(), "model", nil); err == nil {
		t.Fatal("registration beyond cap accepted")
	} else {
		var providerErr *clientInferenceProviderError
		if !errors.As(err, &providerErr) || providerErr.Code != "client_unavailable" {
			t.Fatalf("cap error = %v", err)
		}
	}
	broker.complete(first, &clientInferenceTerminal{text: "done", inputTokens: 1, outputTokens: 1})
	if _, err := broker.register(context.Background(), "model", nil); err != nil {
		t.Fatalf("register after complete: %v", err)
	}
	broker.complete(first, &clientInferenceTerminal{text: "duplicate", inputTokens: 1, outputTokens: 1})
	if got := broker.lookup(first.id); got != nil {
		t.Fatal("completed call still pending")
	}
}

func TestClientInferenceBrokerRoute(t *testing.T) {
	broker, client := newClientInferenceBrokerPair(t)
	_ = client
	if !broker.route(clientInferenceClientFrame{Type: "stop"}) {
		t.Fatal("stop did not close route")
	}
	if !broker.route(clientInferenceClientFrame{Type: "begin"}) {
		t.Fatal("second begin did not close route")
	}
	if !broker.route(clientInferenceClientFrame{Type: "delta"}) {
		t.Fatal("delta without id did not close route")
	}
	if broker.route(clientInferenceClientFrame{Type: "result", ID: "inf_unknown", Text: "x"}) {
		t.Fatal("unknown result id closed route")
	}
	call, err := broker.register(context.Background(), "model", nil)
	if err != nil {
		t.Fatal(err)
	}
	if broker.route(clientInferenceClientFrame{Type: "weird", ID: call.id}) {
		t.Fatal("unknown type with id closed route")
	}
	select {
	case event := <-call.events:
		if event.terminal == nil || event.terminal.code != "invalid_request" {
			t.Fatalf("event = %+v", event)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("unknown type did not terminate call")
	}
	if !broker.route(clientInferenceClientFrame{Type: "weird"}) {
		t.Fatal("unknown type without id did not close route")
	}
}

func TestClientInferenceChatDelegatesToStream(t *testing.T) {
	t.Setenv(clientInferenceSimulationEnv, "true")
	starter := &clientInferenceFakeStarter{}
	type chatResult struct {
		response orchestrator.ProviderResponse
		err      error
	}
	resultCh := make(chan chatResult, 1)
	starter.run = func(ctx context.Context, provider orchestrator.StreamingProvider) {
		response, err := provider.Chat(ctx, "vendor/exact", []orchestrator.Message{{Role: "user", Content: "hi"}}, nil)
		resultCh <- chatResult{response: response, err: err}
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
	writeClientInferenceFrame(t, conn, map[string]any{"type": "result", "id": id, "text": "via chat", "tool_calls": []map[string]any{}, "input_tokens": 2, "output_tokens": 3})
	select {
	case outcome := <-resultCh:
		if outcome.err != nil || outcome.response.Message.Content != "via chat" {
			t.Fatalf("chat outcome = %+v, %v", outcome.response, outcome.err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Chat did not return")
	}
	writeClientInferenceFrame(t, conn, map[string]any{"type": "stop"})
	expectClientInferenceClosed(t, conn)
}

func TestClientInferenceOnDeltaErrorAborts(t *testing.T) {
	t.Setenv(clientInferenceSimulationEnv, "true")
	starter := &clientInferenceFakeStarter{}
	errCh := make(chan error, 1)
	sentinel := errors.New("onDelta boom")
	starter.run = func(ctx context.Context, provider orchestrator.StreamingProvider) {
		_, err := provider.ChatStream(ctx, "vendor/exact", []orchestrator.Message{{Role: "user", Content: "hi"}}, nil, func(string) error {
			return sentinel
		})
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
	writeClientInferenceFrame(t, conn, map[string]any{"type": "delta", "id": id, "delta": "x"})
	select {
	case err := <-errCh:
		if !errors.Is(err, sentinel) {
			t.Fatalf("stream error = %v, want sentinel", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("stream did not return after onDelta error")
	}
	writeClientInferenceFrame(t, conn, map[string]any{"type": "stop"})
	expectClientInferenceClosed(t, conn)
}

func TestClientInferenceNilStarterReturns503(t *testing.T) {
	t.Setenv(clientInferenceSimulationEnv, "true")
	a := newClientInferenceTestAPI(t, &stubModelCatalog{}, &clientInferenceFakeStarter{})
	a.startClientInference = nil
	server := serveClientInference(t, a)
	_, resp, err := dialClientInference(t, server, "/api/v1/atp/v3/chats/cht_1/client-inference", nil)
	if err == nil {
		t.Fatal("nil starter accepted websocket upgrade")
	}
	if resp == nil || resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("nil starter status = %v, want 503", resp.StatusCode)
	}
}

func TestClientInferenceStarterErrorFrames(t *testing.T) {
	t.Setenv(clientInferenceSimulationEnv, "true")
	for _, tc := range []struct {
		name string
		err  error
		code string
	}{
		{name: "turn in progress", err: chat.ErrTurnInProgress, code: "session_unavailable"},
		{name: "invalid message", err: chat.ErrInvalidMessage, code: "invalid_request"},
		{name: "unknown model", err: orchestrator.ErrUnknownModel, code: "model_unavailable"},
		{name: "client inference unavailable", err: chat.ErrClientInferenceUnavailable, code: "invalid_request"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			starter := &clientInferenceFakeStarter{err: tc.err}
			a := newClientInferenceTestAPI(t, &stubModelCatalog{}, starter)
			server := serveClientInference(t, a)
			conn := mustDialClientInference(t, server, "/api/v1/atp/v3/chats/cht_1/client-inference")
			writeClientInferenceFrame(t, conn, map[string]any{"type": "begin", "mode": "simulation", "message": "hi", "root_source": "project"})
			frame := readClientInferenceFrame(t, conn)
			if frame["type"] != "error" || frame["code"] != tc.code {
				t.Fatalf("frame = %v, want %s error", frame, tc.code)
			}
			expectClientInferenceClosed(t, conn)
		})
	}
}

func TestClientInferenceDisconnectBeforeBegin(t *testing.T) {
	t.Setenv(clientInferenceSimulationEnv, "true")
	a := newClientInferenceTestAPI(t, &stubModelCatalog{}, &clientInferenceFakeStarter{})
	server := serveClientInference(t, a)
	conn := mustDialClientInference(t, server, "/api/v1/atp/v3/chats/cht_1/client-inference")
	_ = conn.UnderlyingConn().Close()
	second := mustDialClientInference(t, server, "/api/v1/atp/v3/chats/cht_1/client-inference")
	writeClientInferenceFrame(t, second, map[string]any{"type": "begin", "mode": "simulation", "message": "hi", "root_source": "project"})
	if frame := readClientInferenceFrame(t, second); frame["type"] != "accepted" {
		t.Fatalf("frame = %v, want accepted", frame)
	}
	writeClientInferenceFrame(t, second, map[string]any{"type": "stop"})
	expectClientInferenceClosed(t, second)
}

func TestClientInferenceInvalidJSONFrame(t *testing.T) {
	t.Setenv(clientInferenceSimulationEnv, "true")
	a := newClientInferenceTestAPI(t, &stubModelCatalog{}, &clientInferenceFakeStarter{})
	server := serveClientInference(t, a)
	conn := mustDialClientInference(t, server, "/api/v1/atp/v3/chats/cht_1/client-inference")
	writeClientInferenceFrame(t, conn, map[string]any{"type": "begin", "mode": "simulation", "message": "hi", "root_source": "project"})
	if frame := readClientInferenceFrame(t, conn); frame["type"] != "accepted" {
		t.Fatalf("frame = %v, want accepted", frame)
	}
	if err := conn.SetWriteDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := conn.WriteMessage(websocket.TextMessage, []byte("{nope")); err != nil {
		t.Fatalf("write invalid json: %v", err)
	}
	frame := readClientInferenceFrame(t, conn)
	if frame["type"] != "error" || frame["code"] != "invalid_request" {
		t.Fatalf("frame = %v, want invalid_request error", frame)
	}
	expectClientInferenceClosed(t, conn)
}

func TestClientInferenceBinaryFrame(t *testing.T) {
	t.Setenv(clientInferenceSimulationEnv, "true")
	a := newClientInferenceTestAPI(t, &stubModelCatalog{}, &clientInferenceFakeStarter{})
	server := serveClientInference(t, a)
	conn := mustDialClientInference(t, server, "/api/v1/atp/v3/chats/cht_1/client-inference")
	writeClientInferenceFrame(t, conn, map[string]any{"type": "begin", "mode": "simulation", "message": "hi", "root_source": "project"})
	if frame := readClientInferenceFrame(t, conn); frame["type"] != "accepted" {
		t.Fatalf("frame = %v, want accepted", frame)
	}
	if err := conn.SetWriteDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := conn.WriteMessage(websocket.BinaryMessage, []byte("x")); err != nil {
		t.Fatalf("write binary: %v", err)
	}
	frame := readClientInferenceFrame(t, conn)
	if frame["type"] != "error" || frame["code"] != "invalid_request" {
		t.Fatalf("frame = %v, want invalid_request error", frame)
	}
	expectClientInferenceClosed(t, conn)
}
