package gateway

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/go-chi/chi/v5"
)

func TestFreshEventStreamDoesNotResolveUnavailableDefaultModel(t *testing.T) {
	resolver := &selectionResolver{modelErr: errors.New("default orchestrator model unavailable")}
	catalog := &stubModelCatalog{results: map[string]error{"vendor/exact": nil}}
	a, manager, provider, checker := newSelectionAPI(t, resolver, catalog)
	resolver.team.Orchestrator.Model = ""
	router := chi.NewRouter()
	router.Get("/api/v1/atp/v3/chats/{chat_id}/events", a.eventsChat)
	router.Post("/api/v1/atp/v3/chats/{chat_id}/messages-with-model", a.messagesWithModelChat)
	router.Post("/api/v1/atp/v3/chats/{chat_id}/messages", a.messagesChat)
	for _, tc := range []struct {
		path    string
		project string
		status  int
	}{
		{"/api/v1/atp/v3/chats/cht_1/events", "", http.StatusUnauthorized},
		{"/api/v1/atp/v3/chats/cht_1/events", "prj_other", http.StatusNotFound},
		{"/api/v1/atp/v3/chats/cht_unknown/events", "prj_test", http.StatusNotFound},
		{"/api/v1/atp/v3/chats/cht_1/events?after=-1", "prj_test", http.StatusBadRequest},
	} {
		req := v3TestRequest(http.MethodGet, tc.path, nil)
		if tc.project != "" {
			req = req.WithContext(auth.WithIdentity(context.Background(), auth.Identity{ProjectID: tc.project, KeyID: "key_test"}))
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != tc.status {
			t.Fatalf("rejected event request status = %d, want %d", rec.Code, tc.status)
		}
	}
	if _, ok := manager.Get("cht_1"); ok {
		t.Fatal("rejected stream request initialized the chat")
	}
	resolver.teamErr = errors.New("team storage unavailable")
	failed := httptest.NewRecorder()
	failedReq := v3TestRequest(http.MethodGet, "/api/v1/atp/v3/chats/cht_1/events", nil).WithContext(auth.WithIdentity(context.Background(), auth.Identity{ProjectID: "prj_test", KeyID: "key_test"}))
	router.ServeHTTP(failed, failedReq)
	if failed.Code != http.StatusInternalServerError {
		t.Fatalf("genuine chat load failure status = %d, want 500", failed.Code)
	}
	resolver.teamErr = nil
	ctx, cancel := context.WithTimeout(auth.WithIdentity(context.Background(), auth.Identity{ProjectID: "prj_test", KeyID: "key_test"}), 100*time.Millisecond)
	defer cancel()
	request := v3TestRequest(http.MethodGet, "/api/v1/atp/v3/chats/cht_1/events", nil).WithContext(ctx)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK || response.Header().Get("Content-Type") != "text/event-stream" || !strings.Contains(response.Body.String(), `"type":"ping"`) || !strings.Contains(response.Body.String(), `"seq":0`) {
		t.Fatalf("fresh event readiness with unavailable default = %d %s", response.Code, response.Body.String())
	}
	if resolved, _ := resolver.counts(); resolved != 0 || catalog.callCount() != 0 || len(provider.models()) != 0 || checker.callCount() != 0 {
		t.Fatalf("readiness performed model/catalog/provider/billing operations: %d/%d/%v/%d", resolved, catalog.callCount(), provider.models(), checker.callCount())
	}
	if c, ok := manager.Get("cht_1"); !ok || c.TurnInProgress() || len(c.Replay(0)) != 0 {
		t.Fatal("readiness admitted a turn or recorded a ping in history")
	}
	defaultMessage := v3TestRequest(http.MethodPost, "/api/v1/atp/v3/chats/cht_1/messages", strings.NewReader(`{"message":"go"}`)).WithContext(auth.WithIdentity(context.Background(), auth.Identity{ProjectID: "prj_test", KeyID: "key_test"}))
	defaultRec := httptest.NewRecorder()
	router.ServeHTTP(defaultRec, defaultMessage)
	if defaultRec.Code != http.StatusServiceUnavailable || !strings.Contains(defaultRec.Body.String(), `"code":"model_catalog_unavailable"`) || len(provider.models()) != 0 || checker.callCount() != 0 {
		t.Fatalf("default admission after readiness = %d %s", defaultRec.Code, defaultRec.Body.String())
	}
	message := v3TestRequest(http.MethodPost, "/api/v1/atp/v3/chats/cht_1/messages-with-model", strings.NewReader(`{"message":"go","model":"vendor/exact","strict_model":true}`)).WithContext(auth.WithIdentity(context.Background(), auth.Identity{ProjectID: "prj_test", KeyID: "key_test"}))
	accepted := httptest.NewRecorder()
	router.ServeHTTP(accepted, message)
	if accepted.Code != http.StatusAccepted {
		t.Fatalf("exact model admission after readiness = %d %s", accepted.Code, accepted.Body.String())
	}
	waitForTerminalCount(t, manager, 1)
	if resolved, _ := resolver.counts(); resolved != 1 || catalog.callCount() != 1 || checker.callCount() == 0 {
		t.Fatalf("exact admission changed model resolution or billing: %d/%d/%d", resolved, catalog.callCount(), checker.callCount())
	}
	if models := provider.models(); len(models) != 1 || models[0] != "vendor/exact" {
		t.Fatalf("provider models = %v, want exact selection once", models)
	}
	c, _ := manager.Get("cht_1")
	events := c.Replay(0)
	if len(events) == 0 || events[0].Type != orchestrator.EventTurnStarted || events[len(events)-1].Type != orchestrator.EventTurnCompleted {
		t.Fatal("exact turn lifecycle not preserved")
	}
}
