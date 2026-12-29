package gateway

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/chat"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
)

type outputGatewayResolver struct{ *reasoningGatewayResolver }

func (*outputGatewayResolver) ValidateMaxOutputTokens(_ context.Context, model string, cap int) error {
	if model == "vendor/model" && cap > 0 && cap <= 4096 {
		return nil
	}
	return orchestrator.ErrMaxOutputTokensUnsupported
}
func newOutputSelectionAPI(t *testing.T) (*api, *chat.Manager, *reasoningGatewayProvider, *countingAdmissionChecker) {
	t.Helper()
	team := gwTeam()
	team.Orchestrator.Model = "configured/model"
	resolver := &outputGatewayResolver{&reasoningGatewayResolver{&selectionResolver{gwFakeResolver: gwFakeResolver{team: team, model: "configured/model"}}}}
	provider := &reasoningGatewayProvider{}
	rt := orchestrator.NewRuntime(resolver, orchestrator.NewOpenRouterModelRouter(provider), subagent.Config{SubagentDepth: 1})
	checker := &countingAdmissionChecker{}
	manager := chat.NewManager(rt, resolver, chat.Config{Billing: checker})
	t.Cleanup(manager.Close)
	return &api{mgr: manager, authDB: gwTargetResolver{}, modelCatalog: &stubModelCatalog{}}, manager, provider, checker
}
func TestATPOutputCapUnsupportedCannotPrepareNewInput(t *testing.T) {
	a, manager, provider, checker := newOutputSelectionAPI(t)
	calls := 0
	a.messageInputs = attachmentPrepareFunc(func(_ context.Context, request attachments.Request) (attachments.Prepared, error) {
		calls++
		if !request.ReplayOnly || request.MaxOutputTokens != 5000 {
			t.Fatal("invalid cap reached mutable preparation or was discarded")
		}
		return attachments.Prepared{}, &attachments.Error{Status: http.StatusNotFound, Code: "reasoning_replay_not_accepted"}
	})
	response := exactReasoningRequest(a, `{"message":"go","model":"vendor/model","max_output_tokens":5000}`, "fresh")
	if response.Code != 422 || !strings.Contains(response.Body.String(), "unsupported_max_output_tokens") {
		t.Fatalf("%d: %s", response.Code, response.Body.String())
	}
	if calls != 1 || checker.callCount() != 0 || len(provider.observed()) != 0 {
		t.Fatal("invalid cap performed paid work")
	}
	if c, ok := manager.Get("cht_1"); ok && (c.TurnInProgress() || len(c.Replay(0)) != 0) {
		t.Fatal("invalid cap admitted a turn")
	}
}
func TestATPOutputCapAckPreparedAndLegacyOmission(t *testing.T) {
	a, manager, provider, checker := newOutputSelectionAPI(t)
	echo := 512
	accepted := false
	calls := 0
	a.messageInputs = attachmentPrepareFunc(func(_ context.Context, request attachments.Request) (attachments.Prepared, error) {
		calls++
		return attachments.Prepared{ProjectID: request.ProjectID, APIKeyID: request.APIKeyID, Model: *request.Model, MaxOutputTokens: echo, TurnID: "cmpl_output", Message: request.Message, Input: request.Message, Accepted: accepted}, nil
	})
	body := `{"message":"go","model":"vendor/model","max_output_tokens":512}`
	response := exactReasoningRequest(a, body, "stable")
	if response.Code != 202 || !strings.Contains(response.Body.String(), `"max_output_tokens":512`) {
		t.Fatalf("%d: %s", response.Code, response.Body.String())
	}
	waitForTerminalCount(t, manager, 1)
	accepted = true
	a.modelCatalog = &stubModelCatalog{err: orchestrator.ErrModelCatalogUnavailable}
	response = exactReasoningRequest(a, body, "stable")
	if response.Code != 202 || !strings.Contains(response.Body.String(), `"max_output_tokens":512`) {
		t.Fatalf("replay %d: %s", response.Code, response.Body.String())
	}
	response = exactReasoningRequest(a, `{"message":"go","model":"vendor/model","max_output_tokens":256}`, "stable")
	if response.Code != 409 {
		t.Fatalf("changed cap %d: %s", response.Code, response.Body.String())
	}
	response = exactReasoningRequest(a, `{"message":"go","model":"vendor/model"}`, "stable")
	if response.Code != 409 {
		t.Fatalf("omitted cap %d: %s", response.Code, response.Body.String())
	}
	if calls != 4 || checker.callCount() != 1 || len(provider.observed()) != 1 {
		t.Fatal("replay performed paid work")
	}
	a.modelCatalog = &stubModelCatalog{}
	response = exactReasoningRequest(a, `{"message":"go","model":"vendor/model"}`, "")
	if response.Code != 202 || strings.Contains(response.Body.String(), "max_output_tokens") {
		t.Fatalf("legacy %d: %s", response.Code, response.Body.String())
	}
	waitForTerminalCount(t, manager, 2)
}
