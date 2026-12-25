package gateway

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
)

func TestMapClientInferenceAuthError(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		code string
	}{
		{name: "database", err: fmt.Errorf("%w: secret detail", auth.ErrDatabase), code: "auth_unavailable"},
		{name: "revoked", err: auth.ErrKeyRevoked, code: "key_revoked"},
		{name: "expired", err: auth.ErrKeyExpired, code: "key_revoked"},
		{name: "token expired", err: auth.ErrTokenExpired, code: "key_revoked"},
		{name: "chat not found", err: auth.ErrChatNotFound, code: "key_revoked"},
		{name: "invalid claims", err: auth.ErrInvalidClaims, code: "key_revoked"},
		{name: "unknown", err: errors.New("secret detail"), code: "auth_unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := mapClientInferenceAuthError(tc.err)
			var authErr *clientInferenceAuthError
			if !errors.As(err, &authErr) || authErr.Code != tc.code {
				t.Fatalf("mapped error = %v, want code %s", err, tc.code)
			}
			if strings.Contains(err.Error(), "secret detail") {
				t.Fatalf("mapped error leaks detail: %v", err)
			}
		})
	}
	if err := mapClientInferenceAuthError(context.Canceled); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled mapped = %v, want context.Canceled", err)
	}
}

func TestClientInferenceAggregateByteBudgetBeforeForwarding(t *testing.T) {
	broker, client := newWireClientInferenceBroker(t)
	provider := &clientInferenceProvider{broker: broker, reauthorize: func(context.Context) error { return nil }}
	errCh := make(chan error, 1)
	forwarded := make(chan int, 1)
	go func() {
		total := 0
		_, err := provider.ChatStream(context.Background(), "vendor/exact", []orchestrator.Message{{Role: "user", Content: "hi"}}, nil, func(delta string) error {
			total += len(delta)
			return nil
		})
		forwarded <- total
		errCh <- err
	}()
	infer := readClientInferenceFrame(t, client)
	id, _ := infer["id"].(string)
	first := strings.Repeat("a", clientInferenceMaxAggregateBytes/2+1024)
	second := strings.Repeat("b", clientInferenceMaxAggregateBytes/2+1024)
	writeClientInferenceFrame(t, client, map[string]any{"type": "delta", "id": id, "delta": first})
	writeClientInferenceFrame(t, client, map[string]any{"type": "delta", "id": id, "delta": second})
	select {
	case err := <-errCh:
		var providerErr *clientInferenceProviderError
		if !errors.As(err, &providerErr) || providerErr.Code != "malformed_response" {
			t.Fatalf("stream error = %v, want malformed_response", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("provider stream did not return after aggregate overflow")
	}
	select {
	case total := <-forwarded:
		if total != len(first) {
			t.Fatalf("forwarded bytes = %d, want only first delta %d before termination", total, len(first))
		}
	default:
		t.Fatal("forwarded total not reported")
	}
	writeClientInferenceFrame(t, client, map[string]any{"type": "stop"})
	expectClientInferenceClosed(t, client)
}

func TestClientInferenceFrameBudgetBeforeForwarding(t *testing.T) {
	broker, _ := newClientInferenceBrokerPair(t)
	call, err := broker.register(context.Background(), "model", nil)
	if err != nil {
		t.Fatal(err)
	}
	receivedCh := make(chan int, 1)
	terminalCh := make(chan *clientInferenceTerminal, 1)
	go func() {
		received := 0
		for {
			event := <-call.events
			if event.terminal != nil {
				receivedCh <- received
				terminalCh <- event.terminal
				return
			}
			received++
		}
	}()
	for i := 0; i < clientInferenceMaxDeltaFrames; i++ {
		if broker.route(clientInferenceClientFrame{Type: "delta", ID: call.id, Delta: "x"}) {
			t.Fatal("delta closed route before budget")
		}
	}
	if broker.route(clientInferenceClientFrame{Type: "delta", ID: call.id, Delta: "x"}) {
		t.Fatal("over-budget delta closed route")
	}
	select {
	case terminal := <-terminalCh:
		if terminal.code != "malformed_response" {
			t.Fatalf("over-budget terminal code = %q, want malformed_response", terminal.code)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("over-budget delta was not terminated")
	}
	select {
	case received := <-receivedCh:
		if received != clientInferenceMaxDeltaFrames {
			t.Fatalf("forwarded delta events = %d, want %d before termination", received, clientInferenceMaxDeltaFrames)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("drain goroutine did not report")
	}
	if got := broker.lookup(call.id); got != nil {
		t.Fatal("over-budget call still pending")
	}
}

func TestClientInferenceCallTimeoutUsesCallContext(t *testing.T) {
	broker, client := newClientInferenceBrokerPair(t)
	broker.openGate()
	provider := &clientInferenceProvider{broker: broker, reauthorize: func(context.Context) error { return nil }, callTimeout: 50 * time.Millisecond}
	errCh := make(chan error, 1)
	go func() {
		_, err := provider.ChatStream(context.Background(), "vendor/exact", []orchestrator.Message{{Role: "user", Content: "hi"}}, nil, nil)
		errCh <- err
	}()
	infer := readClientInferenceFrame(t, client)
	if infer["type"] != "infer" {
		t.Fatalf("frame = %v, want infer", infer)
	}
	id, _ := infer["id"].(string)
	select {
	case err := <-errCh:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("stream error = %v, want context.DeadlineExceeded from callCtx", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("provider stream did not terminate at callCtx deadline")
	}
	cancelFrame := readClientInferenceFrame(t, client)
	if cancelFrame["type"] != "cancel" || cancelFrame["id"] != id {
		t.Fatalf("frame = %v, want cancel for %s on timeout", cancelFrame, id)
	}
}

func TestClientInferenceReauthorizationRemovalMidTurn(t *testing.T) {
	a, manager, background := newLiveClientInferenceTestAPI(t)
	server, control := serveClientInferenceWithControl(t, a)
	conn := mustDialClientInference(t, server, "/api/v1/atp/v3/chats/cht_1/client-inference-live")
	writeClientInferenceFrame(t, conn, liveClientInferenceBeginFrame("hi", "vendor/exact"))
	accepted := readClientInferenceFrame(t, conn)
	turnID, _ := accepted["turn_id"].(string)
	if accepted["type"] != "accepted" || turnID == "" {
		t.Fatalf("frame = %v, want accepted", accepted)
	}
	infer := readClientInferenceFrame(t, conn)
	inferID, _ := infer["id"].(string)
	if infer["type"] != "infer" || inferID == "" {
		t.Fatalf("frame = %v, want infer", infer)
	}
	callsAtFirstInfer := control.callCount()
	control.setErr(auth.ErrKeyRevoked)
	writeClientInferenceFrame(t, conn, map[string]any{
		"type": "result", "id": inferID,
		"tool_calls":   []map[string]any{{"id": "call_1", "name": "set_chat_title", "arguments": `{"title":"Renamed"}`}},
		"input_tokens": 1, "output_tokens": 1,
	})
	expectClientInferenceClosed(t, conn)
	c, ok := manager.Get("cht_1")
	if !ok {
		t.Fatal("chat not found")
	}
	waitRelayTurnIdle(t, c, turnID)
	terminal, ok := clientInferenceTerminalEvent(c, turnID)
	if !ok {
		t.Fatal("no terminal event after reauthorization removal")
	}
	if terminal.Type != orchestrator.EventTurnFailed && terminal.Type != orchestrator.EventTurnCancelled {
		t.Fatalf("terminal event = %q, want cancelled or failed for accepted turn %s", terminal.Type, turnID)
	}
	if terminal.Type == orchestrator.EventTurnFailed {
		if terminal.Payload["code"] != "provider_error" {
			t.Fatalf("terminal code = %v, want provider_error", terminal.Payload["code"])
		}
		if terminal.Payload["message"] != "client inference: key_revoked" {
			t.Fatalf("terminal message = %v, want key_revoked", terminal.Payload["message"])
		}
	}
	if control.callCount() <= callsAtFirstInfer {
		t.Fatalf("reauthorization calls = %d, want a check after first infer at %d", control.callCount(), callsAtFirstInfer)
	}
	if len(background.models()) != 0 {
		t.Fatalf("background provider models = %v, want none", background.models())
	}
}

func TestClientInferenceTargetLivenessRemovalMidTurn(t *testing.T) {
	a, manager, background := newLiveClientInferenceTestAPI(t)
	target := auth.ChatTarget{ChatID: "cht_1", ProjectID: testSimulatorProjectID, WorkspaceID: "wsp_1", TeamID: "team_1"}
	resolver := &simulatorMutableTargetResolver{target: target}
	a.authDB = resolver
	server, _ := serveClientInferenceWithControl(t, a)
	conn := mustDialClientInference(t, server, "/api/v1/atp/v3/chats/cht_1/client-inference-live")
	writeClientInferenceFrame(t, conn, liveClientInferenceBeginFrame("hi", "vendor/exact"))
	accepted := readClientInferenceFrame(t, conn)
	turnID, _ := accepted["turn_id"].(string)
	if accepted["type"] != "accepted" || turnID == "" {
		t.Fatalf("frame = %v, want accepted", accepted)
	}
	infer := readClientInferenceFrame(t, conn)
	inferID, _ := infer["id"].(string)
	if infer["type"] != "infer" || inferID == "" {
		t.Fatalf("frame = %v, want infer", infer)
	}
	callsAtFirstInfer := resolver.callCount()
	resolver.set(auth.ChatTarget{}, fmt.Errorf("%w: detail", auth.ErrDatabase))
	writeClientInferenceFrame(t, conn, map[string]any{
		"type": "result", "id": inferID,
		"tool_calls":   []map[string]any{{"id": "call_1", "name": "set_chat_title", "arguments": `{"title":"Renamed"}`}},
		"input_tokens": 1, "output_tokens": 1,
	})
	expectClientInferenceClosed(t, conn)
	c, ok := manager.Get("cht_1")
	if !ok {
		t.Fatal("chat not found")
	}
	waitRelayTurnIdle(t, c, turnID)
	terminal, ok := clientInferenceTerminalEvent(c, turnID)
	if !ok {
		t.Fatal("no terminal event after target liveness removal")
	}
	if terminal.Type != orchestrator.EventTurnFailed && terminal.Type != orchestrator.EventTurnCancelled {
		t.Fatalf("terminal event = %q, want cancelled or failed for accepted turn %s", terminal.Type, turnID)
	}
	if terminal.Type == orchestrator.EventTurnFailed {
		if terminal.Payload["code"] != "provider_error" {
			t.Fatalf("terminal code = %v, want provider_error", terminal.Payload["code"])
		}
		if terminal.Payload["message"] != "client inference: auth_unavailable" {
			t.Fatalf("terminal message = %v, want auth_unavailable", terminal.Payload["message"])
		}
		if strings.Contains(fmt.Sprint(terminal.Payload["message"]), "detail") {
			t.Fatalf("terminal error leaks database detail: %v", terminal.Payload["message"])
		}
	}
	if resolver.callCount() <= callsAtFirstInfer {
		t.Fatalf("target resolution calls = %d, want a check after first infer at %d", resolver.callCount(), callsAtFirstInfer)
	}
	if len(background.models()) != 0 {
		t.Fatalf("background provider models = %v, want none", background.models())
	}
}

func TestClientInferenceProviderNilReauthorizeFailsClosed(t *testing.T) {
	broker, client := newClientInferenceBrokerPair(t)
	broker.openGate()
	provider := &clientInferenceProvider{broker: broker}
	_, err := provider.ChatStream(context.Background(), "vendor/exact", []orchestrator.Message{{Role: "user", Content: "hi"}}, nil, nil)
	var authErr *clientInferenceAuthError
	if !errors.As(err, &authErr) || authErr.Code != "auth_unavailable" {
		t.Fatalf("nil reauthorize error = %v, want auth_unavailable", err)
	}
	expectClientInferenceClosed(t, client)
}

func TestClientInferenceProviderAggregateDefenseInDepth(t *testing.T) {
	broker, client := newClientInferenceBrokerPair(t)
	broker.openGate()
	provider := &clientInferenceProvider{broker: broker, reauthorize: func(context.Context) error { return nil }}
	errCh := make(chan error, 1)
	forwarded := make(chan int, 1)
	go func() {
		total := 0
		_, err := provider.ChatStream(context.Background(), "vendor/exact", []orchestrator.Message{{Role: "user", Content: "hi"}}, nil, func(delta string) error { total += len(delta); return nil })
		forwarded <- total
		errCh <- err
	}()
	infer := readClientInferenceFrame(t, client)
	id, _ := infer["id"].(string)
	call := broker.lookup(id)
	if call == nil {
		t.Fatal("call not pending")
	}
	first := strings.Repeat("a", clientInferenceMaxAggregateBytes/2+1024)
	call.events <- clientInferenceCallEvent{delta: first}
	call.events <- clientInferenceCallEvent{delta: strings.Repeat("b", clientInferenceMaxAggregateBytes/2+1024)}
	select {
	case err := <-errCh:
		var providerErr *clientInferenceProviderError
		if !errors.As(err, &providerErr) || providerErr.Code != "malformed_response" {
			t.Fatalf("aggregate defense error = %v, want malformed_response", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("provider did not reject aggregate overflow")
	}
	if total := <-forwarded; total != len(first) {
		t.Fatalf("forwarded = %d, want %d", total, len(first))
	}
}

func TestClientInferenceProviderTerminalTextDefense(t *testing.T) {
	broker, client := newClientInferenceBrokerPair(t)
	broker.openGate()
	provider := &clientInferenceProvider{broker: broker, reauthorize: func(context.Context) error { return nil }}
	errCh := make(chan error, 1)
	go func() {
		_, err := provider.ChatStream(context.Background(), "vendor/exact", []orchestrator.Message{{Role: "user", Content: "hi"}}, nil, nil)
		errCh <- err
	}()
	infer := readClientInferenceFrame(t, client)
	id, _ := infer["id"].(string)
	call := broker.lookup(id)
	if call == nil {
		t.Fatal("call not pending")
	}
	call.events <- clientInferenceCallEvent{terminal: &clientInferenceTerminal{text: strings.Repeat("x", clientInferenceMaxAggregateBytes+1), inputTokens: 1, outputTokens: 1}}
	select {
	case err := <-errCh:
		var providerErr *clientInferenceProviderError
		if !errors.As(err, &providerErr) || providerErr.Code != "malformed_response" {
			t.Fatalf("terminal text error = %v, want malformed_response", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("provider did not reject oversized terminal text")
	}
}

func TestClientInferenceProviderFrameCountDefense(t *testing.T) {
	broker, client := newClientInferenceBrokerPair(t)
	broker.openGate()
	provider := &clientInferenceProvider{broker: broker, reauthorize: func(context.Context) error { return nil }}
	errCh := make(chan error, 1)
	go func() {
		_, err := provider.ChatStream(context.Background(), "vendor/exact", []orchestrator.Message{{Role: "user", Content: "hi"}}, nil, nil)
		errCh <- err
	}()
	infer := readClientInferenceFrame(t, client)
	id, _ := infer["id"].(string)
	call := broker.lookup(id)
	if call == nil {
		t.Fatal("call not pending")
	}
	for i := 0; i <= clientInferenceMaxFrames; i++ {
		call.events <- clientInferenceCallEvent{delta: "x"}
	}
	select {
	case err := <-errCh:
		var providerErr *clientInferenceProviderError
		if !errors.As(err, &providerErr) || providerErr.Code != "malformed_response" {
			t.Fatalf("frame count error = %v, want malformed_response", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("provider did not reject frame overflow")
	}
}

func TestClientInferenceBrokerResultAndErrorFrameBudgets(t *testing.T) {
	broker, _ := newClientInferenceBrokerPair(t)
	input := 1
	output := 1
	call, err := broker.register(context.Background(), "model", nil)
	if err != nil {
		t.Fatal(err)
	}
	call.frameCount = clientInferenceMaxFrames
	if broker.route(clientInferenceClientFrame{Type: "result", ID: call.id, Text: "x", InputTokens: &input, OutputTokens: &output}) {
		t.Fatal("over-budget result closed route")
	}
	select {
	case event := <-call.events:
		if event.terminal == nil || event.terminal.code != "malformed_response" {
			t.Fatalf("result budget event = %+v", event)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("over-budget result not terminated")
	}
	call2, err := broker.register(context.Background(), "model", nil)
	if err != nil {
		t.Fatal(err)
	}
	call2.frameCount = clientInferenceMaxFrames
	if broker.route(clientInferenceClientFrame{Type: "error", ID: call2.id, Code: "client_unavailable"}) {
		t.Fatal("over-budget error closed route")
	}
	select {
	case event := <-call2.events:
		if event.terminal == nil || event.terminal.code != "malformed_response" {
			t.Fatalf("error budget event = %+v", event)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("over-budget error not terminated")
	}
	call3, err := broker.register(context.Background(), "model", nil)
	if err != nil {
		t.Fatal(err)
	}
	if broker.route(clientInferenceClientFrame{Type: "result", ID: call3.id, Text: strings.Repeat("x", clientInferenceMaxAggregateBytes+1), InputTokens: &input, OutputTokens: &output}) {
		t.Fatal("oversized result closed route")
	}
	select {
	case event := <-call3.events:
		if event.terminal == nil || event.terminal.code != "malformed_response" {
			t.Fatalf("oversized result event = %+v", event)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("oversized result not terminated")
	}
}

func TestClientInferenceMixedAggregateTerminalBudgetBeforeForwarding(t *testing.T) {
	broker, client := newWireClientInferenceBroker(t)
	provider := &clientInferenceProvider{broker: broker, reauthorize: func(context.Context) error { return nil }}
	errCh := make(chan error, 1)
	forwarded := make(chan int, 1)
	go func() {
		total := 0
		_, err := provider.ChatStream(context.Background(), "vendor/exact", []orchestrator.Message{{Role: "user", Content: "hi"}}, nil, func(delta string) error {
			total += len(delta)
			return nil
		})
		forwarded <- total
		errCh <- err
	}()
	infer := readClientInferenceFrame(t, client)
	id, _ := infer["id"].(string)
	delta := strings.Repeat("a", clientInferenceMaxAggregateBytes/2+1024)
	terminal := strings.Repeat("b", clientInferenceMaxAggregateBytes/2+1024)
	writeClientInferenceFrame(t, client, map[string]any{"type": "delta", "id": id, "delta": delta})
	writeClientInferenceFrame(t, client, map[string]any{
		"type": "result", "id": id, "text": terminal, "tool_calls": []map[string]any{},
		"input_tokens": 1, "output_tokens": 1,
	})
	select {
	case err := <-errCh:
		var providerErr *clientInferenceProviderError
		if !errors.As(err, &providerErr) || providerErr.Code != "malformed_response" {
			t.Fatalf("stream error = %v, want malformed_response", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("provider stream did not return after mixed overflow")
	}
	select {
	case total := <-forwarded:
		if total != len(delta) {
			t.Fatalf("forwarded bytes = %d, want only delta %d without terminal output", total, len(delta))
		}
	default:
		t.Fatal("forwarded total not reported")
	}
	writeClientInferenceFrame(t, client, map[string]any{"type": "stop"})
	expectClientInferenceClosed(t, client)
}

func TestClientInferenceProviderMixedAggregateTerminalDefense(t *testing.T) {
	broker, client := newClientInferenceBrokerPair(t)
	broker.openGate()
	provider := &clientInferenceProvider{broker: broker, reauthorize: func(context.Context) error { return nil }}
	errCh := make(chan error, 1)
	forwarded := make(chan int, 1)
	go func() {
		total := 0
		_, err := provider.ChatStream(context.Background(), "vendor/exact", []orchestrator.Message{{Role: "user", Content: "hi"}}, nil, func(delta string) error { total += len(delta); return nil })
		forwarded <- total
		errCh <- err
	}()
	infer := readClientInferenceFrame(t, client)
	id, _ := infer["id"].(string)
	call := broker.lookup(id)
	if call == nil {
		t.Fatal("call not pending")
	}
	delta := strings.Repeat("a", clientInferenceMaxAggregateBytes/2)
	terminal := strings.Repeat("b", clientInferenceMaxAggregateBytes/2)
	call.events <- clientInferenceCallEvent{delta: delta}
	call.events <- clientInferenceCallEvent{terminal: &clientInferenceTerminal{text: terminal, toolCalls: []orchestrator.ToolCall{{ID: "call_1", Name: "lookup", Arguments: strings.Repeat("c", 64)}}, inputTokens: 1, outputTokens: 1}}
	select {
	case err := <-errCh:
		var providerErr *clientInferenceProviderError
		if !errors.As(err, &providerErr) || providerErr.Code != "malformed_response" {
			t.Fatalf("mixed terminal error = %v, want malformed_response", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("provider did not reject mixed aggregate and terminal overflow")
	}
	if total := <-forwarded; total != len(delta) {
		t.Fatalf("forwarded = %d, want only delta %d without terminal output", total, len(delta))
	}
}

func TestClientInferenceBrokerMixedAggregateTerminalBudget(t *testing.T) {
	broker, _ := newClientInferenceBrokerPair(t)
	input := 1
	output := 1
	call, err := broker.register(context.Background(), "model", nil)
	if err != nil {
		t.Fatal(err)
	}
	delta := strings.Repeat("a", clientInferenceMaxAggregateBytes/2+1024)
	terminal := strings.Repeat("b", clientInferenceMaxAggregateBytes/2+1024)
	if broker.route(clientInferenceClientFrame{Type: "delta", ID: call.id, Delta: delta}) {
		t.Fatal("mixed delta closed route")
	}
	if broker.route(clientInferenceClientFrame{Type: "result", ID: call.id, Text: terminal, InputTokens: &input, OutputTokens: &output}) {
		t.Fatal("mixed result closed route")
	}
	select {
	case event := <-call.events:
		if event.delta != delta {
			t.Fatalf("delta event length = %d, want %d", len(event.delta), len(delta))
		}
	case <-time.After(10 * time.Second):
		t.Fatal("delta was not forwarded before mixed overflow")
	}
	select {
	case event := <-call.events:
		if event.terminal == nil || event.terminal.code != "malformed_response" {
			t.Fatalf("mixed result event = %+v, want malformed_response terminal", event)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("mixed result was not terminated")
	}
	select {
	case event := <-call.events:
		t.Fatalf("unexpected further output: %+v", event)
	default:
	}
	if got := broker.lookup(call.id); got != nil {
		t.Fatal("mixed-overflow call still pending")
	}
	toolsCall, err := broker.register(context.Background(), "model", []orchestrator.Tool{{Name: "lookup", Parameters: map[string]any{"type": "object"}}})
	if err != nil {
		t.Fatal(err)
	}
	toolDelta := strings.Repeat("a", clientInferenceMaxAggregateBytes/2)
	toolText := strings.Repeat("b", clientInferenceMaxAggregateBytes/2)
	arguments := `{"q":"` + strings.Repeat("c", clientInferenceMaxAggregateBytes/2) + `"}`
	if broker.route(clientInferenceClientFrame{Type: "delta", ID: toolsCall.id, Delta: toolDelta}) {
		t.Fatal("tool delta closed route")
	}
	if broker.route(clientInferenceClientFrame{Type: "result", ID: toolsCall.id, Text: toolText, ToolCalls: []clientInferenceToolCall{{ID: "call_1", Name: "lookup", Arguments: arguments}}, InputTokens: &input, OutputTokens: &output}) {
		t.Fatal("tool-mixed result closed route")
	}
	select {
	case event := <-toolsCall.events:
		if event.delta != toolDelta {
			t.Fatalf("tool delta event length = %d, want %d", len(event.delta), len(toolDelta))
		}
	case <-time.After(10 * time.Second):
		t.Fatal("tool delta was not forwarded before mixed overflow")
	}
	select {
	case event := <-toolsCall.events:
		if event.terminal == nil || event.terminal.code != "malformed_response" {
			t.Fatalf("tool-mixed result event = %+v, want malformed_response terminal", event)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("tool-mixed result was not terminated")
	}
	select {
	case event := <-toolsCall.events:
		t.Fatalf("unexpected further output: %+v", event)
	default:
	}
}

type simulatorMutableTargetResolver struct {
	mu     sync.Mutex
	target auth.ChatTarget
	err    error
	calls  int
}

func (r *simulatorMutableTargetResolver) ResolveChatTarget(context.Context, string, string) (auth.ChatTarget, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls++
	return r.target, r.err
}

func (r *simulatorMutableTargetResolver) set(target auth.ChatTarget, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.target = target
	r.err = err
}

func (r *simulatorMutableTargetResolver) callCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.calls
}

func TestClientInferenceReauthorizeClosure(t *testing.T) {
	target := auth.ChatTarget{ChatID: "cht_1", ProjectID: testSimulatorProjectID, WorkspaceID: "wsp_1", TeamID: "team_1"}
	identity := auth.Identity{ProjectID: testSimulatorProjectID, KeyID: testSimulatorKeyID}
	control := &simulatorReauthControl{}
	ctx, err := auth.WithInternalIdentity(context.Background(), identity, control.reauthorize)
	if err != nil {
		t.Fatal(err)
	}
	resolver := &simulatorMutableTargetResolver{target: target}
	a := &api{authDB: resolver}
	reauthorize := a.clientInferenceReauthorize(identity, target)
	if err := reauthorize(ctx); err != nil {
		t.Fatalf("reauthorize live target: %v", err)
	}
	control.setErr(auth.ErrKeyRevoked)
	if err := reauthorize(ctx); !errors.Is(err, auth.ErrKeyRevoked) {
		t.Fatalf("reauthorize revoked = %v, want ErrKeyRevoked", err)
	}
	control.setErr(nil)
	otherCtx, err := auth.WithInternalIdentity(context.Background(), auth.Identity{ProjectID: testSimulatorProjectID, KeyID: "key_01ARZ3NDEKTSV4RRFFQ69G5FAW"}, control.reauthorize)
	if err != nil {
		t.Fatal(err)
	}
	if err := reauthorize(otherCtx); !errors.Is(err, auth.ErrInvalidClaims) {
		t.Fatalf("reauthorize switched identity = %v, want ErrInvalidClaims", err)
	}
	if err := reauthorize(context.Background()); !errors.Is(err, auth.ErrInvalidClaims) {
		t.Fatalf("reauthorize without callback = %v, want ErrInvalidClaims", err)
	}
	resolver.set(auth.ChatTarget{}, fmt.Errorf("%w: x", auth.ErrDatabase))
	if err := reauthorize(ctx); !errors.Is(err, auth.ErrDatabase) {
		t.Fatalf("reauthorize database = %v, want ErrDatabase", err)
	}
	resolver.set(auth.ChatTarget{ChatID: "cht_1", ProjectID: testSimulatorProjectID, WorkspaceID: "wsp_other", TeamID: "team_1"}, nil)
	if err := reauthorize(ctx); !errors.Is(err, auth.ErrChatNotFound) {
		t.Fatalf("reauthorize changed target = %v, want ErrChatNotFound", err)
	}
	a.authDB = nil
	if err := reauthorize(ctx); !errors.Is(err, auth.ErrDatabase) {
		t.Fatalf("reauthorize nil resolver = %v, want ErrDatabase", err)
	}
}
