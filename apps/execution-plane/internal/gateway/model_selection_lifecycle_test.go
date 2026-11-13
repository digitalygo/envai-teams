package gateway

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/go-chi/chi/v5"
)

func TestApprovalRemainsUnavailableWithoutPaidWorkOrModelMutation(t *testing.T) {
	resolver := &selectionResolver{available: true}
	catalog := &stubModelCatalog{}
	a, manager, provider, checker := newSelectionAPI(t, resolver, catalog)
	request := v3TestRequest(http.MethodPost, "/api/v1/atp/v3/chats/cht_1/approval", strings.NewReader(`{"approval_id":"apr_1","approve":true,"model":"vendor/override"}`))
	request = request.WithContext(auth.WithIdentity(context.Background(), auth.Identity{ProjectID: "prj_test", KeyID: "key_test"}))
	router := chi.NewRouter()
	router.Post("/api/v1/atp/v3/chats/{chat_id}/approval", a.approvalChat)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), `"message":"not implemented"`) {
		t.Fatalf("approval response = %d %s", response.Code, response.Body.String())
	}
	if catalog.callCount() != 0 || checker.callCount() != 0 || len(provider.models()) != 0 {
		t.Fatalf("approval work: catalog=%d billing=%d provider=%v", catalog.callCount(), checker.callCount(), provider.models())
	}
	if c, ok := manager.Get("cht_1"); ok && (c.TurnInProgress() || c.TurnID() != "" || len(c.Replay(0)) != 0) {
		t.Fatalf("approval changed chat state: turn=%q active=%v events=%+v", c.TurnID(), c.TurnInProgress(), c.Replay(0))
	}
	accepted := selectionRequest(a, `{"message":"after approval"}`, "", "key_test")
	if accepted.Code != http.StatusAccepted {
		t.Fatalf("next message response = %d %s", accepted.Code, accepted.Body.String())
	}
	waitForTerminalCount(t, manager, 1)
	models := provider.models()
	if len(models) != 1 || models[0] != "configured/model" {
		t.Fatalf("provider models after approval = %v, want [configured/model]", models)
	}
	c, ok := manager.Get("cht_1")
	if !ok {
		t.Fatal("chat not resident after next message")
	}
	started := 0
	done := 0
	for _, event := range c.Replay(0) {
		switch event.Type {
		case orchestrator.EventAgentStarted:
			started++
			if event.Payload["model"] != "configured/model" {
				t.Fatalf("agent.started model = %v, want configured/model", event.Payload["model"])
			}
		case orchestrator.EventAgentDone:
			if event.Agent == nil || event.Agent.Role != "orchestrator" {
				continue
			}
			done++
			if event.Payload["requested_model"] != "configured/model" {
				t.Fatalf("root agent.done requested_model = %v, want configured/model", event.Payload["requested_model"])
			}
		}
	}
	if started != 1 || done != 1 {
		t.Fatalf("root events after approval: started=%d done=%d", started, done)
	}
}
