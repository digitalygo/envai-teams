package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/chat"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/protocol"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
	"github.com/go-chi/chi/v5"
	"github.com/gorilla/websocket"
)

type ldGatewayProvider struct {
	mu              sync.Mutex
	calls           int
	models          []string
	histories       [][]orchestrator.Message
	delegateTo      string
	delegatePrompt  string
	delegateGate    chan struct{}
	delegateEntered chan struct{}
	enteredOnce     sync.Once
	gateOnce        sync.Once
	blockFinal      chan struct{}
	finalEntered    chan struct{}
	finalOnce       sync.Once
}

func (p *ldGatewayProvider) Chat(ctx context.Context, model string, messages []orchestrator.Message, tools []orchestrator.Tool) (orchestrator.ProviderResponse, error) {
	p.mu.Lock()
	p.calls++
	p.models = append(p.models, model)
	copied := make([]orchestrator.Message, len(messages))
	copy(copied, messages)
	p.histories = append(p.histories, copied)
	p.mu.Unlock()

	lastIsTool := len(copied) > 0 && copied[len(copied)-1].Role == "tool"
	hasDelegateTool := false
	for _, tool := range tools {
		if tool.Name == "delegate_task" {
			hasDelegateTool = true
		}
	}
	if lastIsTool {
		if p.finalEntered != nil {
			p.finalOnce.Do(func() { close(p.finalEntered) })
		}
		if p.blockFinal != nil {
			select {
			case <-ctx.Done():
				return orchestrator.ProviderResponse{}, ctx.Err()
			case <-p.blockFinal:
			}
		}
		return orchestrator.ProviderResponse{Message: orchestrator.AssistantMessage{Role: "assistant", Content: "root final"}, PromptTokens: 5, CompletionTokens: 3, Model: model}, nil
	}
	if hasDelegateTool {
		if p.delegateEntered != nil {
			p.enteredOnce.Do(func() { close(p.delegateEntered) })
		}
		if p.delegateGate != nil {
			done := make(chan struct{})
			p.gateOnce.Do(func() { close(done) })
			_ = done
			select {
			case <-ctx.Done():
				return orchestrator.ProviderResponse{}, ctx.Err()
			case <-p.delegateGate:
			}
		}
		args, _ := json.Marshal(map[string]any{"description": "delegate", "prompt": p.delegatePrompt, "subagent_type": p.delegateTo})
		return orchestrator.ProviderResponse{
			Message:          orchestrator.AssistantMessage{Role: "assistant", ToolCalls: []orchestrator.ToolCall{{ID: "call_ld_gw", Name: "delegate_task", Arguments: string(args)}}},
			PromptTokens:     5,
			CompletionTokens: 3,
			Model:            model,
		}, nil
	}
	return orchestrator.ProviderResponse{Message: orchestrator.AssistantMessage{Role: "assistant", Content: "project child result"}, PromptTokens: 5, CompletionTokens: 3, Model: model}, nil
}

func (p *ldGatewayProvider) CallCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.calls
}

func (p *ldGatewayProvider) Models() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.models...)
}

func (p *ldGatewayProvider) Histories() [][]orchestrator.Message {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([][]orchestrator.Message, len(p.histories))
	for i, history := range p.histories {
		copied := make([]orchestrator.Message, len(history))
		copy(copied, history)
		out[i] = copied
	}
	return out
}

func ldGatewayTeam() orchestrator.TeamDefinition {
	team := gwTeam()
	team.Members = []orchestrator.Member{
		{Agent: orchestrator.AgentDefinition{ID: "agt_researcher", Name: "researcher", Mode: orchestrator.ModeSubagent}, Role: "leaf"},
		{Agent: orchestrator.AgentDefinition{ID: "agt_localist", Name: "localist", Mode: orchestrator.ModeSubagent, Config: map[string]any{orchestrator.PlanModelConfigKey: "gpt-local"}}, Role: "leaf"},
		{Agent: orchestrator.AgentDefinition{ID: "agt_broken", Name: "broken", Mode: orchestrator.ModeSubagent, Config: map[string]any{orchestrator.PlanModelConfigKey: 42}}, Role: "leaf"},
	}
	return team
}

func newLocalDelegationAPI(t *testing.T, provider orchestrator.Provider) (*api, *chat.Manager, *simulatorReauthControl) {
	t.Helper()
	return newLocalDelegationAPIForTeam(t, provider, ldGatewayTeam())
}

func newLocalDelegationAPIForTeam(t *testing.T, provider orchestrator.Provider, team orchestrator.TeamDefinition) (*api, *chat.Manager, *simulatorReauthControl) {
	t.Helper()
	resolver := &gwFakeResolver{team: team, model: "model_test"}
	rt := orchestrator.NewRuntime(resolver, provider, subagent.Config{SubagentDepth: 1})
	mgr := chat.NewManager(rt, resolver, chat.Config{})
	t.Cleanup(mgr.Close)
	a := &api{mgr: mgr, authDB: ldTargetResolver{}, modelCatalog: &stubModelCatalog{}, startLocalDelegation: defaultLocalDelegationStarter}
	return a, mgr, &simulatorReauthControl{}
}

type ldTargetResolver struct{}

func (ldTargetResolver) ResolveChatTarget(_ context.Context, chatID, projectID string) (auth.ChatTarget, error) {
	if chatID == "cht_1" && projectID == testSimulatorProjectID {
		return auth.ChatTarget{ChatID: "cht_1", ProjectID: testSimulatorProjectID, WorkspaceID: "wsp_1", TeamID: "team_1"}, nil
	}
	return auth.ChatTarget{}, auth.ErrChatNotFound
}

func serveLocalDelegation(t *testing.T, a *api, control *simulatorReauthControl) *httptest.Server {
	t.Helper()
	router := chi.NewRouter()
	router.Get("/api/v1/atp/v3/chats/{chat_id}/local-delegations", func(w http.ResponseWriter, r *http.Request) {
		ctx, err := auth.WithInternalIdentity(r.Context(), auth.Identity{ProjectID: testSimulatorProjectID, KeyID: testSimulatorKeyID}, control.reauthorize)
		if err != nil {
			t.Errorf("WithInternalIdentity: %v", err)
			return
		}
		a.localDelegationChat(w, r.WithContext(ctx))
	})
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	return server
}

func dialLocalDelegation(t *testing.T, server *httptest.Server, path string, headers http.Header) (*websocket.Conn, *http.Response, error) {
	t.Helper()
	if headers == nil {
		headers = http.Header{}
	}
	if headers.Get(protocol.Header) == "" {
		headers.Set(protocol.Header, "3")
	}
	if len(headers[http.CanonicalHeaderKey(protocol.ExtensionsHeader)]) == 0 && !strings.Contains(path, "native=off") {
		headers.Set(protocol.ExtensionsHeader, protocol.NativeTasksExtension)
	}
	url := strings.Replace(server.URL, "http", "ws", 1) + path
	return websocket.DefaultDialer.Dial(url, headers)
}

func mustDialLocalDelegation(t *testing.T, server *httptest.Server) *websocket.Conn {
	t.Helper()
	conn, resp, err := dialLocalDelegation(t, server, "/api/v1/atp/v3/chats/cht_1/local-delegations", nil)
	if err != nil {
		status := 0
		if resp != nil {
			status = resp.StatusCode
		}
		t.Fatalf("dial local delegation: %v (status %d)", err, status)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func ldWriteFrame(t *testing.T, conn *websocket.Conn, value any) {
	t.Helper()
	if err := conn.SetWriteDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := conn.WriteJSON(value); err != nil {
		t.Fatalf("write frame: %v", err)
	}
}

func ldReadFrame(t *testing.T, conn *websocket.Conn) map[string]any {
	t.Helper()
	if err := conn.SetReadDeadline(time.Now().Add(30 * time.Second)); err != nil {
		t.Fatal(err)
	}
	var frame map[string]any
	if err := conn.ReadJSON(&frame); err != nil {
		t.Fatalf("read frame: %v", err)
	}
	return frame
}

func ldBeginFrame() map[string]any {
	return map[string]any{
		"type":    "begin",
		"message": "please delegate locally",
		"model":   "exact/root",
		"members": []map[string]any{{"agent": "localist", "model": "gpt-local"}},
	}
}

func ldWaitForTurnCompleted(t *testing.T, mgr *chat.Manager) orchestrator.Event {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		if c, ok := mgr.Get("cht_1"); ok {
			for _, e := range c.Replay(0) {
				if e.Type == orchestrator.EventTurnCompleted {
					return e
				}
			}
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatal("no turn.completed event buffered within 30s")
	return orchestrator.Event{}
}

func ldProviderTexts(provider *ldGatewayProvider) string {
	var builder strings.Builder
	for _, history := range provider.Histories() {
		for _, message := range history {
			builder.WriteString(message.Content)
			builder.WriteString("\n")
		}
	}
	return builder.String()
}

func TestLocalDelegationGatewayMatchedFlow(t *testing.T) {
	t.Parallel()
	provider := &ldGatewayProvider{delegateTo: "localist", delegatePrompt: "do the local work"}
	a, mgr, control := newLocalDelegationAPI(t, provider)
	server := serveLocalDelegation(t, a, control)
	conn := mustDialLocalDelegation(t, server)

	ldWriteFrame(t, conn, ldBeginFrame())
	accepted := ldReadFrame(t, conn)
	if accepted["type"] != "accepted" || accepted["turn_id"] == "" {
		t.Fatalf("accepted = %v, want type accepted with turn_id before any assignment", accepted)
	}
	assign := ldReadFrame(t, conn)
	if assign["type"] != "assign" || assign["agent"] != "localist" || assign["model"] != "gpt-local" || assign["task"] != "do the local work" || assign["id"] == "" {
		t.Fatalf("assign = %v, want exact localist/gpt-local/task with opaque id", assign)
	}
	if len(assign) != 5 {
		t.Fatalf("assign frame = %v, want exactly type/id/agent/model/task (no history or provider prompt)", assign)
	}
	ldWriteFrame(t, conn, map[string]any{"type": "done", "id": assign["id"], "status": "completed"})

	ldWaitForTurnCompleted(t, mgr)
	if got := provider.CallCount(); got != 2 {
		t.Fatalf("provider calls = %d, want 2 root calls and no project child call", got)
	}
	for _, model := range provider.Models() {
		if model != "exact/root" {
			t.Fatalf("provider model = %q, want exact/root; the local model must never reach the project provider", model)
		}
	}
	if !strings.Contains(ldProviderTexts(provider), orchestrator.LocalDelegationCompletedReceipt) {
		t.Fatal("root did not receive the completed receipt")
	}
	c, ok := mgr.Get("cht_1")
	if !ok {
		t.Fatal("chat not found")
	}
	for _, e := range c.Replay(0) {
		raw, _ := json.Marshal(e.Payload)
		if strings.Contains(string(raw), "local-secret") {
			t.Fatalf("event %s leaked local content", e.Type)
		}
	}
}

func TestLocalDelegationGatewayBeginValidation(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		begin map[string]any
	}{
		{"wrong member model", map[string]any{"type": "begin", "message": "hi", "members": []map[string]any{{"agent": "localist", "model": "other"}}}},
		{"project member listed", map[string]any{"type": "begin", "message": "hi", "members": []map[string]any{{"agent": "researcher", "model": "gpt-local"}}}},
		{"unknown agent", map[string]any{"type": "begin", "message": "hi", "members": []map[string]any{{"agent": "outsider", "model": "gpt-local"}}}},
		{"malformed member config", map[string]any{"type": "begin", "message": "hi", "members": []map[string]any{{"agent": "broken", "model": "gpt-local"}}}},
		{"duplicate member", map[string]any{"type": "begin", "message": "hi", "members": []map[string]any{{"agent": "localist", "model": "gpt-local"}, {"agent": "localist", "model": "gpt-local"}}}},
		{"no members", map[string]any{"type": "begin", "message": "hi", "members": []map[string]any{}}},
		{"secret field", map[string]any{"type": "begin", "message": "hi", "token": "sk-secret", "members": []map[string]any{{"agent": "localist", "model": "gpt-local"}}}},
		{"shell field", map[string]any{"type": "begin", "message": "hi", "shell": "rm -rf", "members": []map[string]any{{"agent": "localist", "model": "gpt-local"}}}},
		{"blank message", map[string]any{"type": "begin", "message": " ", "members": []map[string]any{{"agent": "localist", "model": "gpt-local"}}}},
		{"null root model", map[string]any{"type": "begin", "message": "hi", "model": nil, "members": []map[string]any{{"agent": "localist", "model": "gpt-local"}}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			provider := &ldGatewayProvider{delegateTo: "localist", delegatePrompt: "work"}
			a, mgr, control := newLocalDelegationAPI(t, provider)
			server := serveLocalDelegation(t, a, control)
			conn := mustDialLocalDelegation(t, server)
			ldWriteFrame(t, conn, tc.begin)
			frame := ldReadFrame(t, conn)
			if frame["type"] != "error" || frame["code"] != "invalid_request" {
				t.Fatalf("frame = %v, want invalid_request error", frame)
			}
			if got := provider.CallCount(); got != 0 {
				t.Fatalf("provider calls = %d, want 0 (no turn started)", got)
			}
			if c, ok := mgr.Get("cht_1"); ok && c.TurnInProgress() {
				t.Fatal("a turn is in progress after a rejected begin")
			}
		})
	}
}

func TestLocalDelegationGatewayUnknownRootModel(t *testing.T) {
	t.Parallel()
	provider := &ldGatewayProvider{delegateTo: "localist", delegatePrompt: "work"}
	a, mgr, control := newLocalDelegationAPI(t, provider)
	a.modelCatalog = &stubModelCatalog{results: map[string]error{"bad/model": orchestrator.ErrUnknownModel}}
	server := serveLocalDelegation(t, a, control)
	conn := mustDialLocalDelegation(t, server)
	begin := ldBeginFrame()
	begin["model"] = "bad/model"
	ldWriteFrame(t, conn, begin)
	frame := ldReadFrame(t, conn)
	if frame["type"] != "error" || frame["code"] != "model_unavailable" {
		t.Fatalf("frame = %v, want model_unavailable", frame)
	}
	if got := provider.CallCount(); got != 0 {
		t.Fatalf("provider calls = %d, want 0", got)
	}
	_ = mgr
}

func TestLocalDelegationGatewayDisconnectWakesPendingAndBlocksReconnect(t *testing.T) {
	t.Parallel()
	finalEntered := make(chan struct{})
	finalRelease := make(chan struct{})
	provider := &ldGatewayProvider{delegateTo: "localist", delegatePrompt: "do the local work", blockFinal: finalRelease, finalEntered: finalEntered}
	a, mgr, control := newLocalDelegationAPI(t, provider)
	server := serveLocalDelegation(t, a, control)
	conn := mustDialLocalDelegation(t, server)

	ldWriteFrame(t, conn, ldBeginFrame())
	if frame := ldReadFrame(t, conn); frame["type"] != "accepted" {
		t.Fatalf("accepted = %v", frame)
	}
	assign := ldReadFrame(t, conn)
	if assign["type"] != "assign" {
		t.Fatalf("assign = %v", assign)
	}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-finalEntered:
	case <-time.After(10 * time.Second):
		t.Fatal("root final call was not entered after disconnect; pending assignment was not woken")
	}
	if !strings.Contains(ldProviderTexts(provider), orchestrator.LocalDelegationFailedReceipt) {
		t.Fatal("root did not receive the failed receipt after disconnect")
	}

	second := mustDialLocalDelegation(t, server)
	ldWriteFrame(t, second, ldBeginFrame())
	frame := ldReadFrame(t, second)
	if frame["type"] != "error" || frame["code"] != "turn_in_progress" {
		t.Fatalf("reconnect frame = %v, want turn_in_progress (no replay/reconnect authorization)", frame)
	}
	_ = second.Close()
	close(finalRelease)
	ldWaitForTurnCompleted(t, mgr)
	c, ok := mgr.Get("cht_1")
	if !ok {
		t.Fatal("chat not found")
	}
	for _, e := range c.Replay(0) {
		if e.Type == orchestrator.EventTurnCancelled {
			t.Fatal("disconnect cancelled the project turn")
		}
	}
	if got := provider.CallCount(); got != 2 {
		t.Fatalf("provider calls = %d, want 2 root calls", got)
	}
}

func TestLocalDelegationGatewayRevokedBeforeAssignNoDisclosure(t *testing.T) {
	t.Parallel()
	gate := make(chan struct{})
	entered := make(chan struct{})
	provider := &ldGatewayProvider{delegateTo: "localist", delegatePrompt: "secret local task", delegateGate: gate, delegateEntered: entered}
	a, mgr, control := newLocalDelegationAPI(t, provider)
	server := serveLocalDelegation(t, a, control)
	conn := mustDialLocalDelegation(t, server)

	ldWriteFrame(t, conn, ldBeginFrame())
	if frame := ldReadFrame(t, conn); frame["type"] != "accepted" {
		t.Fatalf("accepted = %v", frame)
	}
	select {
	case <-entered:
	case <-time.After(30 * time.Second):
		t.Fatal("root delegate call was not entered")
	}
	control.setErr(auth.ErrKeyRevoked)
	close(gate)
	ldWaitForTurnCompleted(t, mgr)
	if got := provider.CallCount(); got != 2 {
		t.Fatalf("provider calls = %d, want 2 root calls (failed receipt, then final)", got)
	}
	texts := ldProviderTexts(provider)
	if !strings.Contains(texts, orchestrator.LocalDelegationFailedReceipt) && !strings.Contains(texts, "authorization_revoked") {
		t.Fatal("root did not receive a failed receipt after revocation")
	}
	if strings.Contains(texts, orchestrator.LocalDelegationCompletedReceipt) {
		t.Fatal("revoked turn received a completed receipt")
	}
	if control.callCount() == 0 {
		t.Fatal("reauthorization was never consulted")
	}
	if err := conn.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	var extra map[string]any
	if err := conn.ReadJSON(&extra); err == nil && extra["type"] == "assign" {
		t.Fatalf("revoked socket received an assignment: %v", extra)
	}
}

func TestLocalDelegationGatewayRevokedOnAck(t *testing.T) {
	t.Parallel()
	provider := &ldGatewayProvider{delegateTo: "localist", delegatePrompt: "do the local work"}
	a, mgr, control := newLocalDelegationAPI(t, provider)
	server := serveLocalDelegation(t, a, control)
	conn := mustDialLocalDelegation(t, server)

	ldWriteFrame(t, conn, ldBeginFrame())
	if frame := ldReadFrame(t, conn); frame["type"] != "accepted" {
		t.Fatalf("accepted = %v", frame)
	}
	assign := ldReadFrame(t, conn)
	if assign["type"] != "assign" {
		t.Fatalf("assign = %v", assign)
	}
	control.setErr(auth.ErrKeyRevoked)
	ldWriteFrame(t, conn, map[string]any{"type": "done", "id": assign["id"], "status": "completed"})

	ldWaitForTurnCompleted(t, mgr)
	texts := ldProviderTexts(provider)
	if strings.Contains(texts, orchestrator.LocalDelegationCompletedReceipt) {
		t.Fatal("revoked ack was accepted as completed")
	}
	if !strings.Contains(texts, orchestrator.LocalDelegationFailedReceipt) {
		t.Fatal("root did not receive the failed receipt after revoked ack")
	}
	if got := provider.CallCount(); got != 2 {
		t.Fatalf("provider calls = %d, want 2", got)
	}
}

func TestLocalDelegationGatewayCapabilityAndHandshakeGates(t *testing.T) {
	t.Parallel()
	provider := &ldGatewayProvider{delegateTo: "localist", delegatePrompt: "work"}
	a, _, control := newLocalDelegationAPI(t, provider)
	server := serveLocalDelegation(t, a, control)

	cases := []struct {
		name    string
		path    string
		headers http.Header
		want    int
	}{
		{"native missing", "/api/v1/atp/v3/chats/cht_1/local-delegations?native=off", http.Header{protocol.Header: {"3"}}, http.StatusUnprocessableEntity},
		{"version 2", "/api/v1/atp/v3/chats/cht_1/local-delegations", http.Header{protocol.Header: {"2"}, protocol.ExtensionsHeader: {protocol.NativeTasksExtension}}, http.StatusUpgradeRequired},
		{"origin", "/api/v1/atp/v3/chats/cht_1/local-delegations", http.Header{protocol.Header: {"3"}, protocol.ExtensionsHeader: {protocol.NativeTasksExtension}, "Origin": {"https://example.com"}}, http.StatusForbidden},
		{"url credential", "/api/v1/atp/v3/chats/cht_1/local-delegations?token=abc", http.Header{protocol.Header: {"3"}, protocol.ExtensionsHeader: {protocol.NativeTasksExtension}}, http.StatusUnauthorized},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			conn, resp, err := dialLocalDelegation(t, server, tc.path, tc.headers)
			if conn != nil {
				_ = conn.Close()
			}
			if err == nil {
				t.Fatalf("dial succeeded, want HTTP %d", tc.want)
			}
			if resp == nil || resp.StatusCode != tc.want {
				status := 0
				if resp != nil {
					status = resp.StatusCode
				}
				t.Fatalf("status = %d, want %d (err %v)", status, tc.want, err)
			}
		})
	}

	for _, tc := range []struct {
		name    string
		version int
		native  bool
		want    bool
	}{
		{"v3 native", 3, true, true},
		{"v3 without native", 3, false, false},
		{"v2 native header", 2, true, false},
	} {
		t.Run("capability "+tc.name, func(t *testing.T) {
			req := v3TestRequest(http.MethodGet, "/api/v1/atp/v3/capabilities", nil)
			if tc.version == 2 {
				req = v3TestRequest(http.MethodGet, "/api/v1/capabilities", nil)
			}
			req.Header.Set(protocol.Header, map[int]string{2: "2", 3: "3"}[tc.version])
			if tc.native {
				req.Header.Set(protocol.ExtensionsHeader, protocol.NativeTasksExtension)
			}
			rec := httptest.NewRecorder()
			a.capabilities(rec, req)
			var body struct {
				Features []string `json:"features"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("decode capabilities: %v", err)
			}
			got := false
			for _, feature := range body.Features {
				if feature == "local_first_delegations" {
					got = true
				}
			}
			if got != tc.want {
				t.Fatalf("local_first_delegations present = %v, want %v; features=%v", got, tc.want, body.Features)
			}
		})
	}
}

func TestLocalDelegationGatewayNilStarter(t *testing.T) {
	t.Parallel()
	provider := &ldGatewayProvider{delegateTo: "localist", delegatePrompt: "work"}
	a, _, control := newLocalDelegationAPI(t, provider)
	a.startLocalDelegation = nil
	server := serveLocalDelegation(t, a, control)
	conn, resp, err := dialLocalDelegation(t, server, "/api/v1/atp/v3/chats/cht_1/local-delegations", nil)
	if conn != nil {
		_ = conn.Close()
	}
	if err == nil || resp == nil || resp.StatusCode != http.StatusServiceUnavailable {
		status := 0
		if resp != nil {
			status = resp.StatusCode
		}
		t.Fatalf("dial status = %d err=%v, want 503", status, err)
	}
}

func newLocalDelegationBrokerPair(t *testing.T, reauthorize func(context.Context) error) (*localDelegationBroker, *websocket.Conn) {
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
		broker := newLocalDelegationBroker(conn, map[string]string{"localist": "gpt-local"}, reauthorize, context.Background())
		return broker, client
	case <-time.After(10 * time.Second):
		t.Fatal("server connection not ready")
		return nil, nil
	}
}

func TestLocalDelegationBrokerRouteDoneDuplicateAndMismatch(t *testing.T) {
	t.Parallel()
	broker, _ := newLocalDelegationBrokerPair(t, nil)
	authErr := errors.New("revoked")
	_ = authErr
	broker.reauthorize = func(context.Context) error { return nil }
	broker.openGate()
	done := make(chan orchestrator.LocalDelegationResult, 1)
	go func() {
		result, err := broker.Assign(context.Background(), orchestrator.LocalDelegationAssignment{Agent: "localist", Model: "gpt-local", Task: "work"})
		if err != nil {
			done <- orchestrator.LocalDelegationResult{Status: "error:" + err.Error()}
			return
		}
		done <- result
	}()
	deadline := time.Now().Add(10 * time.Second)
	var id string
	for time.Now().Before(deadline) {
		broker.mu.Lock()
		for pendingID := range broker.pending {
			id = pendingID
		}
		broker.mu.Unlock()
		if id != "" {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if id == "" {
		t.Fatal("assignment was not registered")
	}
	if broker.routeDone(localDelegationDoneFrame{Type: "done", ID: "ld_unknown", Status: "completed"}) {
		t.Fatal("unknown assignment id was accepted")
	}
	if !broker.routeDone(localDelegationDoneFrame{Type: "done", ID: id, Status: "completed"}) {
		t.Fatal("first done was rejected")
	}
	select {
	case result := <-done:
		if result.Status != "completed" {
			t.Fatalf("assign result = %+v, want completed", result)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Assign() never returned")
	}
	if broker.routeDone(localDelegationDoneFrame{Type: "done", ID: id, Status: "completed"}) {
		t.Fatal("duplicate done was accepted (at most one execution per assignment id)")
	}
	if _, ok := decodeLocalDelegationDone([]byte(`{"type":"done","id":"` + id + `","status":"completed","text":"leaked"}`)); ok {
		t.Fatal("done frame with a text field was accepted")
	}
	if _, ok := decodeLocalDelegationDone([]byte(`{"type":"result","id":"` + id + `"}`)); !ok {
		t.Fatal("strict decode of a framed payload failed unexpectedly")
	}
}

func TestLocalDelegationBrokerAssignValidationAndDisconnect(t *testing.T) {
	t.Parallel()
	broker, _ := newLocalDelegationBrokerPair(t, nil)
	broker.openGate()
	if _, err := broker.Assign(context.Background(), orchestrator.LocalDelegationAssignment{Agent: "localist", Model: "wrong", Task: "work"}); !errors.Is(err, errLocalDelegationInvalid) {
		t.Fatalf("model mismatch Assign() error = %v, want invalid", err)
	}
	if _, err := broker.Assign(context.Background(), orchestrator.LocalDelegationAssignment{Agent: "localist", Model: "gpt-local", Task: strings.Repeat("x", orchestrator.MaxLocalDelegationTaskBytes+1)}); !errors.Is(err, errLocalDelegationInvalid) {
		t.Fatalf("oversized Assign() error = %v, want invalid", err)
	}
	broker.close()
	if _, err := broker.Assign(context.Background(), orchestrator.LocalDelegationAssignment{Agent: "localist", Model: "gpt-local", Task: "work"}); !errors.Is(err, errLocalDelegationUnavailable) {
		t.Fatalf("closed Assign() error = %v, want unavailable", err)
	}

	revokedBroker, _ := newLocalDelegationBrokerPair(t, func(context.Context) error { return auth.ErrKeyRevoked })
	revokedBroker.openGate()
	if _, err := revokedBroker.Assign(context.Background(), orchestrator.LocalDelegationAssignment{Agent: "localist", Model: "gpt-local", Task: "work"}); !errors.Is(err, auth.ErrKeyRevoked) {
		t.Fatalf("revoked Assign() error = %v, want ErrKeyRevoked before disclosure", err)
	}
	revokedBroker.mu.Lock()
	pending := len(revokedBroker.pending)
	revokedBroker.mu.Unlock()
	if pending != 0 {
		t.Fatalf("revoked broker pending = %d, want 0 registrations", pending)
	}
}

func TestLocalDelegationBrokerConcurrencyCap(t *testing.T) {
	t.Parallel()
	broker, _ := newLocalDelegationBrokerPair(t, func(context.Context) error { return nil })
	var wg sync.WaitGroup
	for i := 0; i < localDelegationMaxConcurrency; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = broker.Assign(context.Background(), orchestrator.LocalDelegationAssignment{Agent: "localist", Model: "gpt-local", Task: "work"})
		}()
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		broker.mu.Lock()
		pending := len(broker.pending)
		broker.mu.Unlock()
		if pending == localDelegationMaxConcurrency {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("pending = %d, want %d", pending, localDelegationMaxConcurrency)
		}
		time.Sleep(time.Millisecond)
	}
	if _, err := broker.Assign(context.Background(), orchestrator.LocalDelegationAssignment{Agent: "localist", Model: "gpt-local", Task: "work"}); !errors.Is(err, errLocalDelegationUnavailable) {
		t.Fatalf("over-capacity Assign() error = %v, want unavailable", err)
	}
	broker.close()
	wg.Wait()
}

func TestLocalDelegationAdmissionCodeMapping(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"billing denied", &chat.BillingDenied{Denial: nil}, "billing_denied"},
		{"turn in progress", chat.ErrTurnInProgress, "turn_in_progress"},
		{"validation", chat.ErrLocalDelegationUnavailable, "invalid_request"},
		{"invalid message", chat.ErrInvalidMessage, "invalid_request"},
		{"unknown model", orchestrator.ErrUnknownModel, "model_unavailable"},
		{"strict model", orchestrator.ErrStrictModelUnavailable, "model_unavailable"},
		{"billing unavailable", chat.ErrBillingUnavailable, "billing_unavailable"},
		{"key revoked", auth.ErrKeyRevoked, "unauthorized"},
		{"invalid claims", auth.ErrInvalidClaims, "unauthorized"},
		{"database", auth.ErrDatabase, "session_unavailable"},
		{"cancelled", context.Canceled, "cancelled"},
		{"other", errors.New("boom"), "session_unavailable"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := localDelegationAdmissionCode(tc.err); got != tc.want {
				t.Fatalf("localDelegationAdmissionCode(%v) = %q, want %q", tc.err, got, tc.want)
			}
		})
	}
}

func TestLocalDelegationBrokerWriteGatedBranches(t *testing.T) {
	t.Parallel()
	broker, _ := newLocalDelegationBrokerPair(t, func(context.Context) error { return nil })
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := broker.writeGated(ctx, map[string]any{"type": "assign"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("gated write with cancelled context = %v, want context.Canceled", err)
	}
	broker.openGate()
	broker.close()
	if err := broker.writeGated(context.Background(), map[string]any{"type": "assign"}); !errors.Is(err, errLocalDelegationUnavailable) {
		t.Fatalf("gated write after close = %v, want unavailable", err)
	}
	if err := broker.writeFrame(func() {}); err == nil {
		t.Fatal("unmarshalable frame accepted")
	}
}

func TestLocalDelegationBrokerPingLoopTicks(t *testing.T) {
	t.Parallel()
	broker, client := newLocalDelegationBrokerPair(t, func(context.Context) error { return nil })
	broker.pingInterval = 5 * time.Millisecond
	done := make(chan struct{})
	go func() {
		broker.pingLoop()
		close(done)
	}()
	time.Sleep(40 * time.Millisecond)
	if err := client.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("pingLoop did not exit after the peer closed")
	}
	broker.close()
}

func TestLocalDelegationBrokerWatchDetachBranches(t *testing.T) {
	t.Parallel()
	t.Run("parent cancelled", func(t *testing.T) {
		broker, client := newLocalDelegationBrokerPair(t, nil)
		parent, cancel := context.WithCancel(context.Background())
		cancel()
		broker.watchDetach(parent, make(chan orchestrator.Event), "turn_watch")
		if err := client.SetReadDeadline(time.Now().Add(10 * time.Second)); err != nil {
			t.Fatal(err)
		}
		var frame map[string]any
		if err := client.ReadJSON(&frame); err == nil {
			t.Fatalf("read frame = %v, want closed connection", frame)
		}
	})
	t.Run("events closed", func(t *testing.T) {
		broker, client := newLocalDelegationBrokerPair(t, nil)
		events := make(chan orchestrator.Event)
		go broker.watchDetach(context.Background(), events, "turn_watch")
		close(events)
		if err := client.SetReadDeadline(time.Now().Add(10 * time.Second)); err != nil {
			t.Fatal(err)
		}
		var frame map[string]any
		if err := client.ReadJSON(&frame); err == nil {
			t.Fatalf("read frame = %v, want closed connection", frame)
		}
	})
	t.Run("broker done", func(t *testing.T) {
		broker, _ := newLocalDelegationBrokerPair(t, nil)
		broker.close()
		returned := make(chan struct{})
		go func() {
			broker.watchDetach(context.Background(), make(chan orchestrator.Event), "turn_watch")
			close(returned)
		}()
		select {
		case <-returned:
		case <-time.After(10 * time.Second):
			t.Fatal("watchDetach did not return after broker close")
		}
	})
}

func TestLocalDelegationReauthorizeBranches(t *testing.T) {
	t.Parallel()
	a := &api{authDB: ldTargetResolver{}}
	identity := auth.Identity{ProjectID: testSimulatorProjectID, KeyID: testSimulatorKeyID}
	target := auth.ChatTarget{ChatID: "cht_1", ProjectID: testSimulatorProjectID, WorkspaceID: "wsp_1", TeamID: "team_1"}
	reauthorize := a.localDelegationReauthorize(identity, target)

	if err := reauthorize(context.Background()); !errors.Is(err, auth.ErrInvalidClaims) {
		t.Fatalf("no reauthorization context error = %v, want ErrInvalidClaims", err)
	}
	mismatchCtx := auth.WithIdentity(context.Background(), auth.Identity{ProjectID: testSimulatorProjectID, KeyID: "key_other"})
	if err := reauthorize(mismatchCtx); !errors.Is(err, auth.ErrInvalidClaims) {
		t.Fatalf("identity mismatch error = %v, want ErrInvalidClaims", err)
	}
	nilDB := (&api{}).localDelegationReauthorize(identity, target)
	withReauth, err := auth.WithInternalIdentity(context.Background(), identity, func(context.Context, string, string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if err := nilDB(withReauth); !errors.Is(err, auth.ErrDatabase) {
		t.Fatalf("nil authDB error = %v, want ErrDatabase", err)
	}
	changedTarget := target
	changedTarget.WorkspaceID = "wsp_elsewhere"
	changed := a.localDelegationReauthorize(identity, changedTarget)
	if err := changed(withReauth); !errors.Is(err, auth.ErrChatNotFound) {
		t.Fatalf("changed target error = %v, want ErrChatNotFound", err)
	}
	if err := reauthorize(withReauth); err != nil {
		t.Fatalf("valid reauthorization error = %v, want nil", err)
	}
	revokedCtx, err := auth.WithInternalIdentity(context.Background(), identity, func(context.Context, string, string) error {
		return auth.ErrKeyRevoked
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := reauthorize(revokedCtx); !errors.Is(err, auth.ErrKeyRevoked) {
		t.Fatalf("revoked reauthorization error = %v, want ErrKeyRevoked", err)
	}
}

func TestLocalDelegationBrokerServeRejectsNonDoneFrames(t *testing.T) {
	t.Parallel()
	t.Run("binary frame", func(t *testing.T) {
		broker, client := newLocalDelegationBrokerPair(t, func(context.Context) error { return nil })
		go broker.serve(context.Background(), make(chan orchestrator.Event), "turn_serve")
		if err := client.SetWriteDeadline(time.Now().Add(10 * time.Second)); err != nil {
			t.Fatal(err)
		}
		if err := client.WriteMessage(websocket.BinaryMessage, []byte{1, 2, 3}); err != nil {
			t.Fatal(err)
		}
		frame := ldReadFrame(t, client)
		if frame["type"] != "error" || frame["code"] != "invalid_request" {
			t.Fatalf("frame = %v, want invalid_request", frame)
		}
	})
	t.Run("streamed tokens frame", func(t *testing.T) {
		broker, client := newLocalDelegationBrokerPair(t, func(context.Context) error { return nil })
		go broker.serve(context.Background(), make(chan orchestrator.Event), "turn_serve")
		ldWriteFrame(t, client, map[string]any{"type": "delta", "id": "ld_x", "delta": "token"})
		frame := ldReadFrame(t, client)
		if frame["type"] != "error" || frame["code"] != "invalid_request" {
			t.Fatalf("frame = %v, want invalid_request for streamed tokens", frame)
		}
	})
	t.Run("result report frame", func(t *testing.T) {
		broker, client := newLocalDelegationBrokerPair(t, func(context.Context) error { return nil })
		go broker.serve(context.Background(), make(chan orchestrator.Event), "turn_serve")
		if err := client.SetWriteDeadline(time.Now().Add(10 * time.Second)); err != nil {
			t.Fatal(err)
		}
		if err := client.WriteMessage(websocket.TextMessage, []byte(`{"type":"done","id":"ld_x","status":"completed","text":"full report"}`)); err != nil {
			t.Fatal(err)
		}
		frame := ldReadFrame(t, client)
		if frame["type"] != "error" || frame["code"] != "invalid_request" {
			t.Fatalf("frame = %v, want invalid_request for a report-bearing done", frame)
		}
	})
}

func TestLocalDelegationGatewayForeignSteerConflict(t *testing.T) {
	t.Parallel()
	finalEntered := make(chan struct{})
	finalRelease := make(chan struct{})
	provider := &ldGatewayProvider{delegateTo: "localist", delegatePrompt: "do the local work", blockFinal: finalRelease, finalEntered: finalEntered}
	a, mgr, control := newLocalDelegationAPI(t, provider)
	server := serveLocalDelegation(t, a, control)
	conn := mustDialLocalDelegation(t, server)
	ldWriteFrame(t, conn, ldBeginFrame())
	if frame := ldReadFrame(t, conn); frame["type"] != "accepted" {
		t.Fatalf("accepted = %v", frame)
	}
	assign := ldReadFrame(t, conn)
	ldWriteFrame(t, conn, map[string]any{"type": "done", "id": assign["id"], "status": "completed"})
	select {
	case <-finalEntered:
	case <-time.After(10 * time.Second):
		t.Fatal("root final call was not entered")
	}
	req := v3TestRequest(http.MethodPost, "/api/v1/atp/v3/chats/cht_1/steer", strings.NewReader(`{"text":"foreign nudge"}`))
	req = req.WithContext(auth.WithIdentity(req.Context(), auth.Identity{ProjectID: testSimulatorProjectID, KeyID: "key_01ARZ3NDEKTSV4RRFFQ69G5FBV"}))
	rec := httptest.NewRecorder()
	router := chi.NewRouter()
	router.Post("/api/v1/atp/v3/chats/{chat_id}/steer", http.HandlerFunc(a.steerChat))
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "local_delegation_unavailable") {
		t.Fatalf("foreign steer status = %d body %s, want 409 local_delegation_unavailable", rec.Code, rec.Body.String())
	}
	close(finalRelease)
	ldWaitForTurnCompleted(t, mgr)
}

func TestWriteCronRemoteErrorMapsLocalDelegationUnavailable(t *testing.T) {
	t.Parallel()
	rec := httptest.NewRecorder()
	writeCronRemoteError(rec, errors.New("wrapped: "+chat.ErrLocalDelegationUnavailable.Error()))
	_ = rec
	wrapped := httptest.NewRecorder()
	err := errors.Join(errors.New("cron"), chat.ErrLocalDelegationUnavailable)
	writeCronRemoteError(wrapped, err)
	if wrapped.Code != http.StatusConflict {
		t.Fatalf("status = %d body %s, want 409", wrapped.Code, wrapped.Body.String())
	}
	if !strings.Contains(wrapped.Body.String(), "occurrence_not_deliverable") {
		t.Fatalf("body = %s, want occurrence_not_deliverable", wrapped.Body.String())
	}
}

func ldPlanRootGatewayTeam() orchestrator.TeamDefinition {
	team := ldGatewayTeam()
	team.Orchestrator.Config = map[string]any{orchestrator.PlanModelConfigKey: "gpt-plan-root"}
	return team
}

func TestLocalDelegationGatewayPlanRootExplicitModelSupersedes(t *testing.T) {
	t.Parallel()
	provider := &ldGatewayProvider{delegateTo: "localist", delegatePrompt: "do the local work"}
	a, mgr, control := newLocalDelegationAPIForTeam(t, provider, ldPlanRootGatewayTeam())
	server := serveLocalDelegation(t, a, control)
	conn := mustDialLocalDelegation(t, server)
	ldWriteFrame(t, conn, ldBeginFrame())
	accepted := ldReadFrame(t, conn)
	if accepted["type"] != "accepted" {
		t.Fatalf("accepted = %v, want accepted for a plan root with an explicit project model", accepted)
	}
	assign := ldReadFrame(t, conn)
	if assign["type"] != "assign" || assign["id"] == "" {
		t.Fatalf("assign = %v, want assign", assign)
	}
	ldWriteFrame(t, conn, map[string]any{"type": "done", "id": assign["id"], "status": "completed"})
	ldWaitForTurnCompleted(t, mgr)
	if got := provider.CallCount(); got != 2 {
		t.Fatalf("provider calls = %d, want 2 project root calls", got)
	}
	for _, model := range provider.Models() {
		if model != "exact/root" {
			t.Fatalf("provider model = %q, want exact/root superseding the plan root", model)
		}
	}
}

func TestLocalDelegationGatewayPlanRootOmittedModelFailsClearly(t *testing.T) {
	t.Parallel()
	provider := &ldGatewayProvider{delegateTo: "localist", delegatePrompt: "work"}
	a, _, control := newLocalDelegationAPIForTeam(t, provider, ldPlanRootGatewayTeam())
	server := serveLocalDelegation(t, a, control)
	conn := mustDialLocalDelegation(t, server)
	begin := ldBeginFrame()
	delete(begin, "model")
	ldWriteFrame(t, conn, begin)
	frame := ldReadFrame(t, conn)
	if frame["type"] != "error" || frame["code"] != "model_unavailable" {
		t.Fatalf("frame = %v, want model_unavailable without a configured project model", frame)
	}
	if got := provider.CallCount(); got != 0 {
		t.Fatalf("provider calls = %d, want 0", got)
	}
}

func TestLocalDelegationDecodeRejectsAmbiguity(t *testing.T) {
	t.Parallel()
	validBegin := []byte(`{"type":"begin","message":"hi","model":"exact/root","turn_proof":"initiating-client-turn-proof-0123456789","members":[{"agent":"localist","model":"gpt-local"}]}`)
	if _, _, _, _, proof, _, ok := decodeLocalDelegationBegin(validBegin); !ok || proof == "" {
		t.Fatalf("valid begin rejected proof=%q ok=%v", proof, ok)
	}
	invalid := []struct {
		name string
		raw  []byte
	}{
		{"duplicate type", []byte(`{"type":"begin","type":"begin","message":"hi","members":[{"agent":"localist","model":"gpt-local"}]}`)},
		{"case variant duplicate type", []byte(`{"Type":"begin","type":"begin","message":"hi","members":[{"agent":"localist","model":"gpt-local"}]}`)},
		{"duplicate member key", []byte(`{"type":"begin","message":"hi","members":[{"agent":"localist","agent":"localist","model":"gpt-local"}]}`)},
		{"duplicate member", []byte(`{"type":"begin","message":"hi","members":[{"agent":"localist","model":"gpt-local"},{"agent":"localist","model":"gpt-local"}]}`)},
		{"short turn proof", []byte(`{"type":"begin","message":"hi","turn_proof":"short","members":[{"agent":"localist","model":"gpt-local"}]}`)},
		{"proof with padding", []byte(`{"type":"begin","message":"hi","turn_proof":"initiating-client-turn-proof-0123456789==","members":[{"agent":"localist","model":"gpt-local"}]}`)},
	}
	for _, tc := range invalid {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, _, _, _, _, ok := decodeLocalDelegationBegin(tc.raw); ok {
				t.Fatalf("ambiguous begin %s accepted", tc.raw)
			}
		})
	}
	if _, ok := decodeLocalDelegationDone([]byte(`{"type":"done","id":"ld_1","id":"ld_1","status":"completed"}`)); ok {
		t.Fatal("done frame with duplicate id accepted")
	}
	if _, ok := decodeLocalDelegationDone([]byte(`{"type":"done","id":"ld_1","status":"completed"}`)); !ok {
		t.Fatal("valid done frame rejected")
	}
}

type ldAssignOutcome struct {
	result orchestrator.LocalDelegationResult
	err    error
}

func ldStartAssign(t *testing.T, broker *localDelegationBroker) (string, chan ldAssignOutcome) {
	t.Helper()
	outcome := make(chan ldAssignOutcome, 1)
	go func() {
		result, err := broker.Assign(context.Background(), orchestrator.LocalDelegationAssignment{Agent: "localist", Model: "gpt-local", Task: "work"})
		outcome <- ldAssignOutcome{result: result, err: err}
	}()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		broker.mu.Lock()
		if len(broker.pending) == 1 {
			for id := range broker.pending {
				broker.mu.Unlock()
				return id, outcome
			}
		}
		broker.mu.Unlock()
		time.Sleep(time.Millisecond)
	}
	t.Fatal("assignment was not registered")
	return "", outcome
}

func ldAwaitOutcome(t *testing.T, outcome chan ldAssignOutcome) ldAssignOutcome {
	t.Helper()
	select {
	case got := <-outcome:
		return got
	case <-time.After(10 * time.Second):
		t.Fatal("Assign() never returned")
		return ldAssignOutcome{}
	}
}

func TestLocalDelegationBrokerDeterministicModel(t *testing.T) {
	t.Parallel()
	t.Run("assign done duplicate then disconnect fails next assign", func(t *testing.T) {
		broker, _ := newLocalDelegationBrokerPair(t, func(context.Context) error { return nil })
		broker.openGate()
		id, outcome := ldStartAssign(t, broker)
		if broker.routeDone(localDelegationDoneFrame{Type: "done", ID: "ld_unknown", Status: "completed"}) {
			t.Fatal("unknown done accepted")
		}
		broker.mu.Lock()
		pending := len(broker.pending)
		broker.mu.Unlock()
		if pending != 1 {
			t.Fatalf("pending after unknown done = %d, want 1 retained", pending)
		}
		if !broker.routeDone(localDelegationDoneFrame{Type: "done", ID: id, Status: "completed"}) {
			t.Fatal("first done rejected")
		}
		if got := ldAwaitOutcome(t, outcome); got.err != nil || got.result.Status != "completed" {
			t.Fatalf("assign outcome = %+v, want completed", got)
		}
		if broker.routeDone(localDelegationDoneFrame{Type: "done", ID: id, Status: "completed"}) {
			t.Fatal("duplicate done accepted")
		}
		_, secondOutcome := ldStartAssign(t, broker)
		broker.close()
		if got := ldAwaitOutcome(t, secondOutcome); !errors.Is(got.err, errLocalDelegationUnavailable) {
			t.Fatalf("assign after disconnect error = %v, want unavailable with no replay", got.err)
		}
		if _, err := broker.Assign(context.Background(), orchestrator.LocalDelegationAssignment{Agent: "localist", Model: "gpt-local", Task: "work"}); !errors.Is(err, errLocalDelegationUnavailable) {
			t.Fatalf("new assign after disconnect error = %v, want unavailable", err)
		}
	})
	t.Run("revocation before assign registers nothing", func(t *testing.T) {
		broker, _ := newLocalDelegationBrokerPair(t, func(context.Context) error { return auth.ErrKeyRevoked })
		broker.openGate()
		if _, err := broker.Assign(context.Background(), orchestrator.LocalDelegationAssignment{Agent: "localist", Model: "gpt-local", Task: "work"}); !errors.Is(err, auth.ErrKeyRevoked) {
			t.Fatalf("revoked Assign() error = %v, want ErrKeyRevoked", err)
		}
		broker.mu.Lock()
		pending := len(broker.pending)
		broker.mu.Unlock()
		if pending != 0 {
			t.Fatalf("pending = %d, want 0", pending)
		}
	})
	t.Run("revocation on ack rejects done and disconnect fails assign", func(t *testing.T) {
		var revoked atomic.Bool
		broker, _ := newLocalDelegationBrokerPair(t, func(context.Context) error {
			if revoked.Load() {
				return auth.ErrKeyRevoked
			}
			return nil
		})
		broker.openGate()
		id, outcome := ldStartAssign(t, broker)
		revoked.Store(true)
		if broker.routeDone(localDelegationDoneFrame{Type: "done", ID: id, Status: "completed"}) {
			t.Fatal("done accepted after revocation")
		}
		broker.close()
		if got := ldAwaitOutcome(t, outcome); !errors.Is(got.err, errLocalDelegationUnavailable) {
			t.Fatalf("assign outcome error = %v, want unavailable", got.err)
		}
	})
	t.Run("disconnect before done rejects ack", func(t *testing.T) {
		broker, _ := newLocalDelegationBrokerPair(t, func(context.Context) error { return nil })
		broker.openGate()
		id, outcome := ldStartAssign(t, broker)
		broker.close()
		if got := ldAwaitOutcome(t, outcome); !errors.Is(got.err, errLocalDelegationUnavailable) {
			t.Fatalf("assign outcome error = %v, want unavailable", got.err)
		}
		if broker.routeDone(localDelegationDoneFrame{Type: "done", ID: id, Status: "completed"}) {
			t.Fatal("done accepted after disconnect")
		}
	})
}

func ldPostToolOutput(t *testing.T, a *api, proof string) *httptest.ResponseRecorder {
	t.Helper()
	req := v3TestRequest(http.MethodPost, "/api/v1/atp/v3/chats/cht_1/tool-output", strings.NewReader(`{"call_id":"tc_bogus","output":"x"}`))
	req = req.WithContext(auth.WithIdentity(req.Context(), auth.Identity{ProjectID: testSimulatorProjectID, KeyID: testSimulatorKeyID}))
	if proof != "" {
		req.Header.Set(localDelegationTurnProofHeader, proof)
	}
	rec := httptest.NewRecorder()
	router := chi.NewRouter()
	router.Post("/api/v1/atp/v3/chats/{chat_id}/tool-output", http.HandlerFunc(a.toolOutputChat))
	router.ServeHTTP(rec, req)
	return rec
}

func TestLocalDelegationGatewayToolOutputRequiresBoundTurnProof(t *testing.T) {
	t.Parallel()
	proof := "initiating-client-turn-proof-0123456789"
	boundProvider := &ldGatewayProvider{delegateTo: "localist", delegatePrompt: "do the local work"}
	boundAPI, boundMgr, boundControl := newLocalDelegationAPI(t, boundProvider)
	boundServer := serveLocalDelegation(t, boundAPI, boundControl)
	boundConn := mustDialLocalDelegation(t, boundServer)
	begin := ldBeginFrame()
	begin["turn_proof"] = proof
	ldWriteFrame(t, boundConn, begin)
	if frame := ldReadFrame(t, boundConn); frame["type"] != "accepted" {
		t.Fatalf("accepted = %v", frame)
	}
	assign := ldReadFrame(t, boundConn)
	if rec := ldPostToolOutput(t, boundAPI, ""); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "local_delegation_unavailable") {
		t.Fatalf("tool output without proof status = %d body %s, want 409 local_delegation_unavailable", rec.Code, rec.Body.String())
	}
	if rec := ldPostToolOutput(t, boundAPI, "wrong-proof-value-0123456789abcdef"); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "local_delegation_unavailable") {
		t.Fatalf("tool output with wrong proof status = %d body %s, want 409 local_delegation_unavailable", rec.Code, rec.Body.String())
	}
	if rec := ldPostToolOutput(t, boundAPI, proof); rec.Code != http.StatusNotFound {
		t.Fatalf("tool output with bound proof status = %d body %s, want 404 for the unknown bogus call", rec.Code, rec.Body.String())
	}
	ldWriteFrame(t, boundConn, map[string]any{"type": "done", "id": assign["id"], "status": "completed"})
	ldWaitForTurnCompleted(t, boundMgr)

	unboundProvider := &ldGatewayProvider{delegateTo: "localist", delegatePrompt: "do the local work"}
	unboundAPI, unboundMgr, unboundControl := newLocalDelegationAPI(t, unboundProvider)
	unboundServer := serveLocalDelegation(t, unboundAPI, unboundControl)
	unboundConn := mustDialLocalDelegation(t, unboundServer)
	ldWriteFrame(t, unboundConn, ldBeginFrame())
	if frame := ldReadFrame(t, unboundConn); frame["type"] != "accepted" {
		t.Fatalf("accepted = %v", frame)
	}
	unboundAssign := ldReadFrame(t, unboundConn)
	if rec := ldPostToolOutput(t, unboundAPI, proof); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "local_delegation_unavailable") {
		t.Fatalf("tool output on unbound turn status = %d body %s, want 409 local_delegation_unavailable", rec.Code, rec.Body.String())
	}
	ldWriteFrame(t, unboundConn, map[string]any{"type": "done", "id": unboundAssign["id"], "status": "completed"})
	ldWaitForTurnCompleted(t, unboundMgr)
}

func TestLocalDelegationGatewayDisconnectClearsTurnProofWithoutLosingSSE(t *testing.T) {
	t.Parallel()
	proof := "initiating-client-turn-proof-0123456789"
	finalEntered := make(chan struct{})
	finalRelease := make(chan struct{})
	provider := &ldGatewayProvider{delegateTo: "localist", delegatePrompt: "do the local work", blockFinal: finalRelease, finalEntered: finalEntered}
	a, mgr, control := newLocalDelegationAPI(t, provider)
	server := serveLocalDelegation(t, a, control)
	conn := mustDialLocalDelegation(t, server)
	begin := ldBeginFrame()
	begin["turn_proof"] = proof
	ldWriteFrame(t, conn, begin)
	if frame := ldReadFrame(t, conn); frame["type"] != "accepted" {
		t.Fatalf("accepted = %v", frame)
	}
	assign := ldReadFrame(t, conn)
	ldWriteFrame(t, conn, map[string]any{"type": "done", "id": assign["id"], "status": "completed"})
	select {
	case <-finalEntered:
	case <-time.After(10 * time.Second):
		t.Fatal("root final call was not entered")
	}
	if rec := ldPostToolOutput(t, a, proof); rec.Code != http.StatusNotFound {
		t.Fatalf("pre-disconnect bound proof status = %d body %s, want 404", rec.Code, rec.Body.String())
	}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	cleared := false
	for time.Now().Before(deadline) {
		rec := ldPostToolOutput(t, a, proof)
		if rec.Code == http.StatusConflict && strings.Contains(rec.Body.String(), "local_delegation_unavailable") {
			cleared = true
			break
		}
		if rec.Code != http.StatusNotFound {
			t.Fatalf("tool output while clearing proof status = %d body %s, want 404 then 409", rec.Code, rec.Body.String())
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !cleared {
		t.Fatal("turn proof was not cleared after the socket closed")
	}
	close(finalRelease)
	ldWaitForTurnCompleted(t, mgr)
	c, ok := mgr.Get("cht_1")
	if !ok {
		t.Fatal("chat not found")
	}
	hasStarted := false
	for _, e := range c.Replay(0) {
		if e.Type == orchestrator.EventTurnStarted {
			hasStarted = true
		}
		if e.Type == orchestrator.EventTurnCancelled {
			t.Fatal("disconnect cancelled the project turn")
		}
	}
	if !hasStarted {
		t.Fatal("ordinary SSE replay data was lost after disconnect")
	}
}

func TestLocalDelegationBrokerReauthorizesAfterWriterAcquisition(t *testing.T) {
	t.Parallel()
	var reauthCalls atomic.Int32
	var revoked atomic.Bool
	entered := make(chan struct{})
	var enteredOnce sync.Once
	reauthorize := func(context.Context) error {
		if reauthCalls.Add(1) == 1 {
			enteredOnce.Do(func() { close(entered) })
			return nil
		}
		if revoked.Load() {
			return auth.ErrKeyRevoked
		}
		return nil
	}
	broker, client := newLocalDelegationBrokerPair(t, reauthorize)
	broker.openGate()
	broker.writer <- struct{}{}
	outcome := make(chan error, 1)
	go func() {
		_, err := broker.Assign(context.Background(), orchestrator.LocalDelegationAssignment{Agent: "localist", Model: "gpt-local", Task: "secret task"})
		outcome <- err
	}()
	select {
	case <-entered:
	case <-time.After(10 * time.Second):
		t.Fatal("early reauthorization was never consulted")
	}
	revoked.Store(true)
	<-broker.writer
	select {
	case err := <-outcome:
		if !errors.Is(err, auth.ErrKeyRevoked) {
			t.Fatalf("Assign() error = %v, want ErrKeyRevoked after writer acquisition", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Assign() never returned")
	}
	broker.mu.Lock()
	pending := len(broker.pending)
	broker.mu.Unlock()
	if pending != 0 {
		t.Fatalf("pending after revoked disclosure = %d, want 0", pending)
	}
	if err := client.SetReadDeadline(time.Now().Add(500 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	var frame map[string]any
	if err := client.ReadJSON(&frame); err == nil {
		t.Fatalf("revoked socket received an assignment frame: %v", frame)
	}
}

func TestLocalDelegationBrokerAssignContextCancelledWhileWaitingForWriter(t *testing.T) {
	t.Parallel()
	broker, client := newLocalDelegationBrokerPair(t, func(context.Context) error { return nil })
	broker.openGate()
	broker.writer <- struct{}{}
	ctx, cancel := context.WithCancel(context.Background())
	outcome := make(chan error, 1)
	go func() {
		_, err := broker.Assign(ctx, orchestrator.LocalDelegationAssignment{Agent: "localist", Model: "gpt-local", Task: "secret task"})
		outcome <- err
	}()
	deadline := time.Now().Add(10 * time.Second)
	for {
		broker.mu.Lock()
		pending := len(broker.pending)
		broker.mu.Unlock()
		if pending == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("assignment was not registered")
		}
		time.Sleep(time.Millisecond)
	}
	cancel()
	select {
	case err := <-outcome:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Assign() error = %v, want context.Canceled while waiting for the writer", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Assign() never returned after cancellation")
	}
	<-broker.writer
	broker.mu.Lock()
	pending := len(broker.pending)
	broker.mu.Unlock()
	if pending != 0 {
		t.Fatalf("pending after cancelled disclosure = %d, want 0", pending)
	}
	if err := client.SetReadDeadline(time.Now().Add(500 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	var frame map[string]any
	if err := client.ReadJSON(&frame); err == nil {
		t.Fatalf("cancelled socket received an assignment frame: %v", frame)
	}
}

func TestLocalDelegationGatewayFinalResultOptIn(t *testing.T) {
	const answer = "RISPOSTA_FINALE: abbiamo terminato."
	cases := []struct {
		name      string
		optIn     bool
		wantError string
		editFrame func(frame map[string]any)
	}{
		{name: "returns result to requesting model", optIn: true},
		{name: "receipt-only rejects content", wantError: "invalid_assignment"},
		{name: "opted-in success cannot omit result", optIn: true, wantError: "invalid_assignment", editFrame: func(f map[string]any) { delete(f, "result") }},
		{name: "failed result cannot carry content", optIn: true, wantError: "invalid_assignment", editFrame: func(f map[string]any) { f["status"] = "failed" }},
		{name: "result bounded by UTF-8 bytes", optIn: true, wantError: "invalid_assignment", editFrame: func(f map[string]any) { f["result"] = strings.Repeat("è", 30001) }},
		{name: "result scoped to assignment", optIn: true, wantError: "invalid_assignment", editFrame: func(f map[string]any) { f["id"] = "ld_unrelated" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			provider := &ldGatewayProvider{delegateTo: "localist", delegatePrompt: "translate"}
			a, mgr, control := newLocalDelegationAPI(t, provider)
			server := serveLocalDelegation(t, a, control)
			conn := mustDialLocalDelegation(t, server)
			begin := ldBeginFrame()
			if tc.optIn {
				begin["share_final_result"] = true
				begin["turn_proof"] = strings.Repeat("f", 43)
			}
			ldWriteFrame(t, conn, begin)
			if f := ldReadFrame(t, conn); f["type"] != "accepted" {
				t.Fatalf("want accepted, got %v", f)
			}
			assign := ldReadFrame(t, conn)
			frame := map[string]any{"type": "done", "id": assign["id"], "status": "completed", "result": answer}
			if tc.editFrame != nil {
				tc.editFrame(frame)
			}
			ldWriteFrame(t, conn, frame)
			if tc.wantError != "" {
				if f := ldReadFrame(t, conn); f["type"] != "error" || f["code"] != tc.wantError {
					t.Fatalf("want %s, got %v", tc.wantError, f)
				}
			}
			ldWaitForTurnCompleted(t, mgr)
			if got := strings.Contains(ldProviderTexts(provider), answer); got != (tc.wantError == "") {
				t.Fatalf("requesting provider saw final result = %v, error code = %q", got, tc.wantError)
			}
			c, ok := mgr.Get("cht_1")
			if !ok {
				t.Fatal("chat not found")
			}
			for _, e := range c.Replay(0) {
				raw, _ := json.Marshal(e.Payload)
				if strings.Contains(string(raw), "RISPOSTA_FINALE") {
					t.Fatalf("event %s exposed final result outside tool context", e.Type)
				}
			}
		})
	}
}

func TestLocalDelegationGatewayFinalResultRequiresProof(t *testing.T) {
	provider := &ldGatewayProvider{delegateTo: "localist", delegatePrompt: "translate"}
	a, _, control := newLocalDelegationAPI(t, provider)
	conn := mustDialLocalDelegation(t, serveLocalDelegation(t, a, control))
	begin := ldBeginFrame()
	begin["share_final_result"] = true
	ldWriteFrame(t, conn, begin)
	if f := ldReadFrame(t, conn); f["type"] != "error" || f["code"] != "invalid_request" {
		t.Fatalf("want invalid_request before admission without a turn proof, got %v", f)
	}
	if got := provider.CallCount(); got != 0 {
		t.Fatalf("started inference without a turn proof (%d calls)", got)
	}
}
