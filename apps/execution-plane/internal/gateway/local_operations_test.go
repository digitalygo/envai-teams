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
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/billing"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/chat"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
	"github.com/go-chi/chi/v5"
)

type localCountingProvider struct {
	mu       sync.Mutex
	calls    int
	models   []string
	messages [][]orchestrator.Message
}

func (p *localCountingProvider) Chat(_ context.Context, model string, messages []orchestrator.Message, _ []orchestrator.Tool) (orchestrator.ProviderResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls++
	p.models = append(p.models, model)
	copied := make([]orchestrator.Message, len(messages))
	copy(copied, messages)
	p.messages = append(p.messages, copied)
	return orchestrator.ProviderResponse{
		Message:          orchestrator.AssistantMessage{Role: "assistant", Content: "ok"},
		PromptTokens:     5,
		CompletionTokens: 3,
		Model:            model,
	}, nil
}

func (p *localCountingProvider) CallCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.calls
}

func localOperationTeam() orchestrator.TeamDefinition {
	team := gwTeam()
	team.Orchestrator.Permissions = orchestrator.PermissionSet{"calculator": true}
	team.Members = []orchestrator.Member{
		{
			Agent: orchestrator.AgentDefinition{ID: "agt_researcher", Name: "researcher", Mode: orchestrator.ModeSubagent, Model: "model_test", Permissions: orchestrator.PermissionSet{"calculator": true, "list": true}},
			Role:  "leaf",
		},
		{
			Agent: orchestrator.AgentDefinition{
				ID:     "agt_localist",
				Name:   "localist",
				Mode:   orchestrator.ModeSubagent,
				Config: map[string]any{orchestrator.PlanModelConfigKey: "gpt-local"},
			},
			Role: "leaf",
		},
		{
			Agent: orchestrator.AgentDefinition{
				ID:     "agt_broken",
				Name:   "broken",
				Mode:   orchestrator.ModeSubagent,
				Config: map[string]any{orchestrator.PlanModelConfigKey: 42},
			},
			Role: "leaf",
		},
	}
	return team
}

func buildLocalOperationAPI(t *testing.T, provider orchestrator.Provider, resolver orchestrator.TeamResolver) (*api, *chat.Manager) {
	t.Helper()
	rt := orchestrator.NewRuntime(resolver, provider, subagent.Config{SubagentDepth: 1})
	mgr := chat.NewManager(rt, resolver, chat.Config{})
	t.Cleanup(mgr.Close)
	return &api{mgr: mgr, authDB: gwTargetResolver{}}, mgr
}

func newLocalOperationAPI(t *testing.T) (*api, *chat.Manager, *localCountingProvider) {
	t.Helper()
	provider := &localCountingProvider{}
	resolver := &gwFakeResolver{team: localOperationTeam(), model: "model_test"}
	a, mgr := buildLocalOperationAPI(t, provider, resolver)
	return a, mgr, provider
}

type localDenyAdmission struct{}

func (localDenyAdmission) AdmissionCheck(context.Context, string, string, string, string) error {
	return &billing.DenialError{
		Code:   "billing_wallet_insufficient",
		Notice: billing.Notice{ID: "evt_local_deny", Type: "billing.credit_exhausted", Reason: "credit_exhausted", Scope: "company", Currency: "EUR"},
	}
}

type localBlockingProvider struct {
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func (p *localBlockingProvider) Chat(ctx context.Context, model string, _ []orchestrator.Message, _ []orchestrator.Tool) (orchestrator.ProviderResponse, error) {
	p.once.Do(func() { close(p.entered) })
	select {
	case <-ctx.Done():
		return orchestrator.ProviderResponse{}, ctx.Err()
	case <-p.release:
	}
	return orchestrator.ProviderResponse{
		Message:          orchestrator.AssistantMessage{Role: "assistant", Content: "ok"},
		PromptTokens:     5,
		CompletionTokens: 3,
		Model:            model,
	}, nil
}

const localOperationTestProof = "initiating-client-turn-proof-0123456789"

func localOperationRequest(body string, native bool) *http.Request {
	req := v3TestRequest(http.MethodPost, "/api/v1/atp/v3/chats/cht_1/local-operations", strings.NewReader(body))
	if native {
		req.Header.Set("X-Envai-Extensions", "native-tasks-v1")
	}
	req.Header.Set(localDelegationTurnProofHeader, localOperationTestProof)
	return req.WithContext(auth.WithIdentity(context.Background(), auth.Identity{ProjectID: "prj_test", KeyID: "key_test"}))
}

func serveLocalOperation(t *testing.T, a *api, req *http.Request) *httptest.ResponseRecorder {
	t.Helper()
	r := chi.NewRouter()
	r.Post("/api/v1/atp/v3/chats/{chat_id}/local-operations", http.HandlerFunc(a.localOperationsChat))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

func TestLocalOperationsCalculatorTurnWithoutProvider(t *testing.T) {
	t.Parallel()
	a, mgr, provider := newLocalOperationAPI(t)
	rec := serveLocalOperation(t, a, localOperationRequest(`{"tool":"calculator","arguments":{"expression":"2 + 3 * 4"}}`, true))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202; body %s", rec.Code, rec.Body.String())
	}
	var accepted struct {
		Status string `json:"status"`
		TurnID string `json:"turn_id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &accepted); err != nil {
		t.Fatalf("decode accepted: %v", err)
	}
	if accepted.Status != "accepted" || accepted.TurnID == "" {
		t.Fatalf("accepted body = %+v, want accepted with turn_id", accepted)
	}
	done := waitForGatewayEvent(t, mgr, orchestrator.EventAgentTextDone)
	if text, _ := done.Payload["text"].(string); text != "14" {
		t.Fatalf("agent.text.done text = %q, want 14", text)
	}
	waitForGatewayEvent(t, mgr, orchestrator.EventTurnCompleted)
	if got := provider.CallCount(); got != 0 {
		t.Fatalf("provider calls = %d, want 0", got)
	}
}

func TestLocalOperationsClientAssignmentDescriptor(t *testing.T) {
	t.Parallel()
	a, mgr, provider := newLocalOperationAPI(t)
	rec := serveLocalOperation(t, a, localOperationRequest(`{"tool":"delegate_task","arguments":{"description":"Run locally","prompt":"Do the local work","subagent_type":"localist"},"expected_source":"client","expected_model":"gpt-local"}`, true))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body %s", rec.Code, rec.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode descriptor: %v", err)
	}
	if len(body) != 3 || body["status"] != "client_assignment" || body["agent"] != "localist" || body["model"] != "gpt-local" {
		t.Fatalf("descriptor = %v, want exactly status/agent/model for localist/gpt-local", body)
	}
	if got := provider.CallCount(); got != 0 {
		t.Fatalf("provider calls = %d, want 0", got)
	}
	if _, ok := mgr.Get("cht_1"); ok {
		t.Fatal("descriptor path must not create a chat turn")
	}
}

func TestLocalOperationsProjectDelegateRunsOnlyChild(t *testing.T) {
	t.Parallel()
	a, mgr, provider := newLocalOperationAPI(t)
	rec := serveLocalOperation(t, a, localOperationRequest(`{"tool":"delegate_task","arguments":{"description":"Lookup","prompt":"Find alpha now","subagent_type":"researcher"},"expected_source":"project","expected_model":"model_test"}`, true))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202; body %s", rec.Code, rec.Body.String())
	}
	waitForGatewayEvent(t, mgr, orchestrator.EventTurnCompleted)
	if got := provider.CallCount(); got != 1 {
		t.Fatalf("provider calls = %d, want exactly one child call and no root call", got)
	}
	provider.mu.Lock()
	defer provider.mu.Unlock()
	if len(provider.models) != 1 || provider.models[0] != "model_test" {
		t.Fatalf("provider models = %v, want [model_test]", provider.models)
	}
	foundPrompt := false
	for _, message := range provider.messages[0] {
		if message.Role == "user" && message.Content == "Find alpha now" {
			foundPrompt = true
		}
	}
	if !foundPrompt {
		t.Fatalf("child messages = %+v, want exact delegated prompt", provider.messages[0])
	}
}

func TestLocalOperationsRejectWithoutSideEffects(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		body   string
		native bool
		status int
	}{
		{"missing native extension", `{"tool":"calculator","arguments":{"expression":"1+1"}}`, false, http.StatusUnprocessableEntity},
		{"raw command", `{"tool":"execute","arguments":{"code":"x","language":"go"}}`, true, http.StatusUnprocessableEntity},
		{"retired Wiki list", `{"tool":"wiki_ls","arguments":{}}`, true, http.StatusUnprocessableEntity},
		{"retired Wiki read", `{"tool":"wiki_read","arguments":{"page":"a"}}`, true, http.StatusUnprocessableEntity},
		{"retired Wiki write", `{"tool":"wiki_write","arguments":{"page":"a","content":"b"}}`, true, http.StatusUnprocessableEntity},
		{"url fetch", `{"tool":"exa_contents","arguments":{"urls":["https://example.com"]}}`, true, http.StatusUnprocessableEntity},
		{"background delegate", `{"tool":"delegate_task","arguments":{"prompt":"p","subagent_type":"researcher","background":true}}`, true, http.StatusUnprocessableEntity},
		{"unknown member", `{"tool":"delegate_task","arguments":{"prompt":"p","subagent_type":"outsider"},"expected_source":"project","expected_model":"model_test"}`, true, http.StatusUnprocessableEntity},
		{"delegate missing expected fields", `{"tool":"delegate_task","arguments":{"prompt":"p","subagent_type":"researcher"}}`, true, http.StatusUnprocessableEntity},
		{"delegate missing expected model", `{"tool":"delegate_task","arguments":{"prompt":"p","subagent_type":"researcher"},"expected_source":"project"}`, true, http.StatusUnprocessableEntity},
		{"delegate wrong source for project member", `{"tool":"delegate_task","arguments":{"prompt":"p","subagent_type":"researcher"},"expected_source":"client","expected_model":"gpt-local"}`, true, http.StatusConflict},
		{"delegate wrong model for project member", `{"tool":"delegate_task","arguments":{"prompt":"p","subagent_type":"researcher"},"expected_source":"project","expected_model":"other-model"}`, true, http.StatusConflict},
		{"delegate project expectation for client member", `{"tool":"delegate_task","arguments":{"prompt":"p","subagent_type":"localist"},"expected_source":"project","expected_model":"model_test"}`, true, http.StatusConflict},
		{"delegate wrong client model", `{"tool":"delegate_task","arguments":{"prompt":"p","subagent_type":"localist"},"expected_source":"client","expected_model":"other-local"}`, true, http.StatusConflict},
		{"delegate member mismatch", `{"tool":"delegate_task","arguments":{"prompt":"p","subagent_type":"researcher"},"expected_source":"project","expected_model":"model_test","member":"localist"}`, true, http.StatusUnprocessableEntity},
		{"calculator with expected fields", `{"tool":"calculator","arguments":{"expression":"1+1"},"expected_source":"project","expected_model":"model_test"}`, true, http.StatusUnprocessableEntity},
		{"calculator unknown member", `{"tool":"calculator","arguments":{"expression":"1+1"},"member":"outsider"}`, true, http.StatusUnprocessableEntity},
		{"duplicate expected source", `{"tool":"delegate_task","arguments":{"prompt":"p","subagent_type":"researcher"},"expected_source":"project","expected_source":"client","expected_model":"model_test"}`, true, http.StatusBadRequest},
		{"arguments not object", `{"tool":"calculator","arguments":[1]}`, true, http.StatusUnprocessableEntity},
		{"malformed json", `{"tool":`, true, http.StatusBadRequest},
		{"unknown top level field", `{"tool":"calculator","arguments":{"expression":"1+1"},"extra":true}`, true, http.StatusBadRequest},
		{"trailing json value", `{"tool":"calculator","arguments":{"expression":"1+1"}} {}`, true, http.StatusBadRequest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a, mgr, provider := newLocalOperationAPI(t)
			rec := serveLocalOperation(t, a, localOperationRequest(tc.body, tc.native))
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d; body %s", rec.Code, tc.status, rec.Body.String())
			}
			if got := provider.CallCount(); got != 0 {
				t.Fatalf("provider calls = %d, want 0", got)
			}
			if _, ok := mgr.Get("cht_1"); ok {
				t.Fatal("rejected local operation must not create a chat turn")
			}
		})
	}
}

func TestLocalFirstOperationsCapability(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		native bool
		want   bool
	}{
		{"native v3 advertises", true, true},
		{"plain v3 does not advertise", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rec := httptest.NewRecorder()
			req := v3TestRequest(http.MethodGet, "/api/v1/atp/v3/capabilities", nil)
			if tc.native {
				req.Header.Set("X-Envai-Extensions", "native-tasks-v1")
			}
			(&api{}).capabilities(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d; body %s", rec.Code, rec.Body.String())
			}
			var body struct {
				Features []string `json:"features"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("decode capabilities: %v", err)
			}
			found := false
			for _, feature := range body.Features {
				if feature == "local_first_operations" {
					found = true
				}
			}
			if found != tc.want {
				t.Fatalf("local_first_operations present = %v, want %v; features %v", found, tc.want, body.Features)
			}
		})
	}
}

func TestLocalOperationsDelegateBillingDenial(t *testing.T) {
	t.Parallel()
	provider := &localCountingProvider{}
	resolver := &gwFakeResolver{team: localOperationTeam(), model: "model_test"}
	rt := orchestrator.NewRuntime(resolver, provider, subagent.Config{SubagentDepth: 1})
	mgr := chat.NewManager(rt, resolver, chat.Config{Billing: localDenyAdmission{}})
	t.Cleanup(mgr.Close)
	a := &api{mgr: mgr, authDB: gwTargetResolver{}}
	rec := serveLocalOperation(t, a, localOperationRequest(`{"tool":"delegate_task","arguments":{"prompt":"Find alpha","subagent_type":"researcher"},"expected_source":"project","expected_model":"model_test"}`, true))
	if rec.Code != http.StatusPaymentRequired {
		t.Fatalf("status = %d, want 402; body %s", rec.Code, rec.Body.String())
	}
	if got := provider.CallCount(); got != 0 {
		t.Fatalf("provider calls = %d, want 0", got)
	}
}

func TestLocalOperationsBrokenClientConfig(t *testing.T) {
	t.Parallel()
	a, _, provider := newLocalOperationAPI(t)
	rec := serveLocalOperation(t, a, localOperationRequest(`{"tool":"delegate_task","arguments":{"prompt":"p","subagent_type":"broken"},"expected_source":"client","expected_model":"gpt-local"}`, true))
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "client_inference_unavailable") {
		t.Fatalf("status = %d, want 422 client_inference_unavailable; body %s", rec.Code, rec.Body.String())
	}
	if got := provider.CallCount(); got != 0 {
		t.Fatalf("provider calls = %d, want 0", got)
	}
}

func TestLocalOperationsDelegateWithoutManager(t *testing.T) {
	t.Parallel()
	a := &api{authDB: gwTargetResolver{}}
	rec := serveLocalOperation(t, a, localOperationRequest(`{"tool":"delegate_task","arguments":{"prompt":"p","subagent_type":"researcher"},"expected_source":"project","expected_model":"model_test"}`, true))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503; body %s", rec.Code, rec.Body.String())
	}
}

func TestLocalOperationsTurnInProgress(t *testing.T) {
	t.Parallel()
	provider := &localBlockingProvider{entered: make(chan struct{}), release: make(chan struct{})}
	resolver := &gwFakeResolver{team: localOperationTeam(), model: "model_test"}
	a, mgr := buildLocalOperationAPI(t, provider, resolver)

	rec := serveLocalOperation(t, a, localOperationRequest(`{"tool":"delegate_task","arguments":{"prompt":"Find alpha","subagent_type":"researcher"},"expected_source":"project","expected_model":"model_test"}`, true))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("first status = %d, want 202; body %s", rec.Code, rec.Body.String())
	}
	select {
	case <-provider.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("child provider was never entered")
	}
	rec = serveLocalOperation(t, a, localOperationRequest(`{"tool":"calculator","arguments":{"expression":"1+1"}}`, true))
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "turn_in_progress") {
		t.Fatalf("second status = %d, want 409 turn_in_progress; body %s", rec.Code, rec.Body.String())
	}
	close(provider.release)
	waitForGatewayEvent(t, mgr, orchestrator.EventTurnCompleted)
}

func TestLocalOperationsOversizedBody(t *testing.T) {
	t.Parallel()
	a, _, provider := newLocalOperationAPI(t)
	body := `{"tool":"calculator","arguments":{"expression":"` + strings.Repeat("1", 90000) + `"}}`
	rec := serveLocalOperation(t, a, localOperationRequest(body, true))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body %s", rec.Code, rec.Body.String())
	}
	if got := provider.CallCount(); got != 0 {
		t.Fatalf("provider calls = %d, want 0", got)
	}
}

type flipLocalResolver struct {
	mu      sync.Mutex
	calls   int
	project orchestrator.TeamDefinition
	client  orchestrator.TeamDefinition
}

func (r *flipLocalResolver) ResolveTeam(context.Context, string, string, string) (orchestrator.TeamDefinition, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls++
	if r.calls <= 1 {
		return r.project, nil
	}
	return r.client, nil
}

func (r *flipLocalResolver) ResolveOrchestratorModel(context.Context, string, orchestrator.AgentDefinition) (string, error) {
	return "model_test", nil
}

func (r *flipLocalResolver) ResolveMemberModel(context.Context, orchestrator.AgentDefinition, string) (string, error) {
	return "model_test", nil
}

func TestLocalOperationsNoFallbackAfterConfigFlip(t *testing.T) {
	t.Parallel()
	project := localOperationTeam()
	client := localOperationTeam()
	client.Members[0].Agent.Config = map[string]any{orchestrator.PlanModelConfigKey: "gpt-local"}
	resolver := &flipLocalResolver{project: project, client: client}
	provider := &localCountingProvider{}
	a, _ := buildLocalOperationAPI(t, provider, resolver)

	rec := serveLocalOperation(t, a, localOperationRequest(`{"tool":"delegate_task","arguments":{"prompt":"Find alpha","subagent_type":"researcher"},"expected_source":"project","expected_model":"model_test"}`, true))
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "local_operation_conflict") {
		t.Fatalf("status = %d, want 409 local_operation_conflict after config flip; body %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "client_assignment") {
		t.Fatalf("config flip must not fall back to a client descriptor; body %s", rec.Body.String())
	}
	if got := provider.CallCount(); got != 0 {
		t.Fatalf("provider calls = %d, want 0", got)
	}
	rec = serveLocalOperation(t, a, localOperationRequest(`{"tool":"delegate_task","arguments":{"prompt":"Find alpha","subagent_type":"researcher"},"expected_source":"client","expected_model":"gpt-local"}`, true))
	if rec.Code != http.StatusOK {
		t.Fatalf("corrected status = %d, want 200 descriptor; body %s", rec.Code, rec.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode descriptor: %v", err)
	}
	if body["status"] != "client_assignment" || body["agent"] != "researcher" || body["model"] != "gpt-local" {
		t.Fatalf("descriptor = %v, want researcher/gpt-local client assignment", body)
	}
	if got := provider.CallCount(); got != 0 {
		t.Fatalf("provider calls = %d, want 0 after corrected descriptor", got)
	}
}

func TestLocalOperationsDelegateMismatchRecoveryByCorrectedRequest(t *testing.T) {
	t.Parallel()
	a, mgr, provider := newLocalOperationAPI(t)
	rec := serveLocalOperation(t, a, localOperationRequest(`{"tool":"delegate_task","arguments":{"prompt":"Find alpha","subagent_type":"researcher"},"expected_source":"project","expected_model":"wrong-model"}`, true))
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409; body %s", rec.Code, rec.Body.String())
	}
	if got := provider.CallCount(); got != 0 {
		t.Fatalf("provider calls = %d, want 0 after mismatch", got)
	}
	if _, ok := mgr.Get("cht_1"); ok {
		t.Fatal("mismatched delegate must not create a chat turn")
	}
	rec = serveLocalOperation(t, a, localOperationRequest(`{"tool":"delegate_task","arguments":{"prompt":"Find alpha","subagent_type":"researcher"},"expected_source":"project","expected_model":"model_test","member":"researcher"}`, true))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("corrected status = %d, want 202; body %s", rec.Code, rec.Body.String())
	}
	waitForGatewayEvent(t, mgr, orchestrator.EventTurnCompleted)
	if got := provider.CallCount(); got != 1 {
		t.Fatalf("provider calls = %d, want exactly one call from the corrected request only", got)
	}
}

func TestLocalOperationsRequireTurnProofHeader(t *testing.T) {
	t.Parallel()
	body := `{"tool":"delegate_task","arguments":{"prompt":"Find alpha","subagent_type":"researcher"},"expected_source":"project","expected_model":"model_test"}`
	cases := []struct {
		name   string
		mutate func(req *http.Request)
	}{
		{"missing", func(req *http.Request) { req.Header.Del(localDelegationTurnProofHeader) }},
		{"short", func(req *http.Request) { req.Header.Set(localDelegationTurnProofHeader, "short") }},
		{"duplicate", func(req *http.Request) {
			req.Header[http.CanonicalHeaderKey(localDelegationTurnProofHeader)] = []string{localOperationTestProof, localOperationTestProof}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a, mgr, provider := newLocalOperationAPI(t)
			req := localOperationRequest(body, true)
			tc.mutate(req)
			rec := serveLocalOperation(t, a, req)
			if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), "invalid_turn_proof") {
				t.Fatalf("status = %d, want 401 invalid_turn_proof; body %s", rec.Code, rec.Body.String())
			}
			if got := provider.CallCount(); got != 0 {
				t.Fatalf("provider calls = %d, want 0 without a valid turn proof", got)
			}
			if _, ok := mgr.Get("cht_1"); ok {
				t.Fatal("request without a valid turn proof must not create a chat turn")
			}
		})
	}
}
