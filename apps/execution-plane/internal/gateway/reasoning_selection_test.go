package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/chat"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"github.com/go-chi/chi/v5"
)

type reasoningGatewayResolver struct{ *selectionResolver }

func (r *reasoningGatewayResolver) ValidateReasoningEffort(_ context.Context, model, effort string) error {
	if model == "vendor/model" && (effort == "none" || effort == "high" || effort == "default") {
		return nil
	}
	return orchestrator.ErrReasoningEffortUnsupported
}

type reasoningGatewayProvider struct {
	mu      sync.Mutex
	efforts []string
}

func (p *reasoningGatewayProvider) Chat(ctx context.Context, model string, _ []orchestrator.Message, _ []orchestrator.Tool) (orchestrator.ProviderResponse, error) {
	p.mu.Lock()
	p.efforts = append(p.efforts, usage.ReasoningEffortFromContext(ctx))
	p.mu.Unlock()
	return orchestrator.ProviderResponse{Model: model, Message: orchestrator.AssistantMessage{Role: "assistant", Content: "ok"}}, nil
}
func (p *reasoningGatewayProvider) observed() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.efforts...)
}
func newReasoningSelectionAPI(t *testing.T) (*api, *chat.Manager, *reasoningGatewayProvider, *countingAdmissionChecker) {
	t.Helper()
	team := gwTeam()
	team.Orchestrator.Model = "configured/model"
	team.Orchestrator.Config = map[string]any{"reasoning_effort": "low"}
	resolver := &reasoningGatewayResolver{&selectionResolver{gwFakeResolver: gwFakeResolver{team: team, model: "configured/model"}}}
	provider := &reasoningGatewayProvider{}
	rt := orchestrator.NewRuntime(resolver, orchestrator.NewOpenRouterModelRouter(provider), subagent.Config{SubagentDepth: 1})
	checker := &countingAdmissionChecker{}
	manager := chat.NewManager(rt, resolver, chat.Config{Billing: checker})
	t.Cleanup(manager.Close)
	return &api{mgr: manager, authDB: gwTargetResolver{}, modelCatalog: &stubModelCatalog{}}, manager, provider, checker
}
func exactReasoningRequest(a *api, body, key string, extensions ...string) *httptest.ResponseRecorder {
	request := v3TestRequest(http.MethodPost, "/api/v1/atp/v3/chats/cht_1/messages-with-model", strings.NewReader(body))
	request = request.WithContext(auth.WithIdentity(context.Background(), auth.Identity{ProjectID: "prj_test", KeyID: "key_test"}))
	if len(extensions) > 0 {
		request.Header.Set("X-Envai-Extensions", strings.Join(extensions, ","))
	}
	if key != "" {
		request.Header.Set("Idempotency-Key", key)
	}
	router := chi.NewRouter()
	router.Post("/api/v1/atp/v3/chats/{chat_id}/messages-with-model", a.messagesWithModelChat)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	return response
}
func TestATPReasoningEffortOverridesAndLegacyOmission(t *testing.T) {
	a, manager, provider, checker := newReasoningSelectionAPI(t)
	for _, effort := range []string{"medium", "off"} {
		body, _ := json.Marshal(map[string]string{"message": "go", "model": "vendor/model", "reasoning_effort": effort})
		r := exactReasoningRequest(a, string(body), "")
		code := "unsupported_reasoning_effort"
		if effort == "off" {
			code = "invalid_reasoning_effort"
		}
		if r.Code != 422 || !strings.Contains(r.Body.String(), code) {
			t.Fatalf("unsupported %s: %d %s", effort, r.Code, r.Body.String())
		}
	}
	if checker.callCount() != 0 || len(provider.observed()) != 0 {
		t.Fatal("unsupported effort admitted paid work")
	}
	for i, effort := range []string{"high", "none", "default", ""} {
		input := map[string]string{"message": "go", "model": "vendor/model"}
		if effort != "" {
			input["reasoning_effort"] = effort
		}
		body, _ := json.Marshal(input)
		r := exactReasoningRequest(a, string(body), "")
		if r.Code != 202 {
			t.Fatalf("effort %q response %d %s", effort, r.Code, r.Body.String())
		}
		var ack map[string]any
		if err := json.Unmarshal(r.Body.Bytes(), &ack); err != nil {
			t.Fatal(err)
		}
		value, ok := ack["reasoning_effort"]
		if (effort != "" && value != effort) || (effort == "" && ok) {
			t.Fatalf("wrong echo %+v", ack)
		}
		waitForTerminalCount(t, manager, i+1)
	}
	if got := provider.observed(); !reflect.DeepEqual(got, []string{"high", "none", "default", "low"}) {
		t.Fatalf("effort sequence=%v", got)
	}
}
func TestATPReasoningPreparedReplayMatchesPolicyBeforeFreshChecks(t *testing.T) {
	a, manager, provider, checker := newReasoningSelectionAPI(t)
	accepted := false
	echo := "high"
	calls := 0
	a.messageInputs = attachmentPrepareFunc(func(_ context.Context, request attachments.Request) (attachments.Prepared, error) {
		calls++
		return attachments.Prepared{ProjectID: request.ProjectID, APIKeyID: request.APIKeyID, Model: *request.Model, ReasoningEffort: echo, TurnID: "cmpl_reasoning", Message: request.Message, Input: request.Message, Accepted: accepted}, nil
	})
	body := `{"message":"go","model":"vendor/model","reasoning_effort":"high"}`
	r := exactReasoningRequest(a, body, "stable")
	if r.Code != 202 {
		t.Fatalf("first %d %s", r.Code, r.Body.String())
	}
	waitForTerminalCount(t, manager, 1)
	accepted = true
	a.modelCatalog = &stubModelCatalog{err: orchestrator.ErrModelCatalogUnavailable}
	r = exactReasoningRequest(a, body, "stable")
	if r.Code != 202 || !strings.Contains(r.Body.String(), `"reasoning_effort":"high"`) {
		t.Fatalf("replay %d %s", r.Code, r.Body.String())
	}
	r = exactReasoningRequest(a, `{"message":"go","model":"vendor/model","reasoning_effort":"none"}`, "stable")
	if r.Code != 409 || !strings.Contains(r.Body.String(), "idempotency_conflict") {
		t.Fatalf("changed %d %s", r.Code, r.Body.String())
	}
	r = exactReasoningRequest(a, `{"message":"go","model":"vendor/model"}`, "stable")
	if r.Code != 409 {
		t.Fatalf("omitted %d %s", r.Code, r.Body.String())
	}
	if calls != 4 || checker.callCount() != 1 || !reflect.DeepEqual(provider.observed(), []string{"high"}) {
		t.Fatalf("replay caused work: calls=%d billing=%d provider=%v", calls, checker.callCount(), provider.observed())
	}
}

func TestATPUnsupportedReasoningPolicyCannotPrepareNewInput(t *testing.T) {
	a, manager, provider, checker := newReasoningSelectionAPI(t)
	var calls []attachments.Request
	a.messageInputs = attachmentPrepareFunc(func(_ context.Context, request attachments.Request) (attachments.Prepared, error) {
		calls = append(calls, request)
		if !request.ReplayOnly {
			t.Fatal("invalid reasoning reached mutable preparation")
		}
		return attachments.Prepared{}, &attachments.Error{Status: http.StatusNotFound, Code: "reasoning_replay_not_accepted"}
	})
	body := `{"message":"go","model":"vendor/model","reasoning_effort":"medium"}`
	response := exactReasoningRequest(a, body, "fresh")
	if response.Code != 422 || !strings.Contains(response.Body.String(), "unsupported_reasoning_effort") {
		t.Fatalf("response %d %s", response.Code, response.Body.String())
	}
	if len(calls) != 1 || !calls[0].ReplayOnly || checker.callCount() != 0 || len(provider.observed()) != 0 {
		t.Fatalf("invalid policy performed work: requests=%d billing=%d provider=%v", len(calls), checker.callCount(), provider.observed())
	}
	if c, ok := manager.Get("cht_1"); ok && (c.TurnInProgress() || len(c.Replay(0)) != 0) {
		t.Fatal("invalid reasoning admitted a turn")
	}
}

func TestATPReasoningReplayOnlyRequiresAcceptedAndExactPolicy(t *testing.T) {
	a, manager, provider, checker := newReasoningSelectionAPI(t)
	a.modelCatalog = &stubModelCatalog{err: orchestrator.ErrModelCatalogUnavailable}
	accepted := true
	echo := "high"
	var calls []attachments.Request
	a.messageInputs = attachmentPrepareFunc(func(_ context.Context, request attachments.Request) (attachments.Prepared, error) {
		calls = append(calls, request)
		if !request.ReplayOnly {
			t.Fatal("unavailable catalogue reached mutable preparation")
		}
		return attachments.Prepared{ProjectID: request.ProjectID, APIKeyID: request.APIKeyID, Model: *request.Model, ReasoningEffort: echo, TurnID: "cmpl_existing", Message: request.Message, Input: request.Message, Accepted: accepted}, nil
	})
	body := `{"message":"go","model":"vendor/model","reasoning_effort":"high"}`
	response := exactReasoningRequest(a, body, "prior")
	if response.Code != 202 || !strings.Contains(response.Body.String(), "cmpl_existing") {
		t.Fatalf("accepted replay %d %s", response.Code, response.Body.String())
	}
	echo = "none"
	response = exactReasoningRequest(a, body, "prior")
	if response.Code != 409 || !strings.Contains(response.Body.String(), "idempotency_conflict") {
		t.Fatalf("changed replay %d %s", response.Code, response.Body.String())
	}
	echo = "high"
	accepted = false
	response = exactReasoningRequest(a, body, "prior")
	if response.Code != 503 || !strings.Contains(response.Body.String(), "attachment_preparation_failed") {
		t.Fatalf("unaccepted replay %d %s", response.Code, response.Body.String())
	}
	if len(calls) != 3 || checker.callCount() != 0 || len(provider.observed()) != 0 {
		t.Fatal("replay-only path admitted paid work")
	}
	if c, ok := manager.Get("cht_1"); ok && (c.TurnInProgress() || len(c.Replay(0)) != 0) {
		t.Fatal("replay-only path admitted a turn")
	}
}
