package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/go-chi/chi/v5"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type attachmentPrepareFunc func(context.Context, attachments.Request) (attachments.Prepared, error)

func (f attachmentPrepareFunc) Prepare(ctx context.Context, r attachments.Request) (attachments.Prepared, error) {
	return f(ctx, r)
}
func TestAttachmentMessagePreparationPrecedesAnyTurnAndReplaysDurableAcceptance(t *testing.T) {
	for _, scenario := range []string{"disabled", "key_missing", "pending", "unavailable", "accepted"} {
		t.Run(scenario, func(t *testing.T) {
			api, manager, _ := newToolAPI(t, time.Hour)
			called := 0
			if scenario != "disabled" {
				api.attachments = attachmentPrepareFunc(func(_ context.Context, r attachments.Request) (attachments.Prepared, error) {
					called++
					if r.ProjectID != "prj_test" || r.APIKeyID != "key_test" || r.ChatID != "cht_1" || r.Key != "stable" || len(r.IDs) != 1 {
						t.Fatal("untrusted scope", r)
					}
					switch scenario {
					case "pending":
						return attachments.Prepared{}, &attachments.Error{Status: 409, Code: "attachment_not_ready"}
					case "unavailable":
						return attachments.Prepared{}, errors.New("sensitive")
					}
					return attachments.Prepared{ProjectID: r.ProjectID, APIKeyID: r.APIKeyID, InputID: "input", TurnID: "cmpl_stable", Message: r.Message, Input: "full attachment", Manifest: []attachments.Manifest{{ID: "file"}}, Accepted: true}, nil
				})
			}
			request := v3TestRequest(http.MethodPost, "/api/v1/atp/v3/chats/cht_1/messages", strings.NewReader(`{"message":"read","attachment_ids":["file"]}`))
			request = request.WithContext(auth.WithIdentity(context.Background(), auth.Identity{ProjectID: "prj_test", KeyID: "key_test"}))
			if scenario != "key_missing" {
				request.Header.Set("Idempotency-Key", "stable")
			}
			router := chi.NewRouter()
			router.Post("/api/v1/atp/v3/chats/{chat_id}/messages", api.messagesChat)
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			expected := map[string]int{"disabled": 426, "key_missing": 422, "pending": 409, "unavailable": 503, "accepted": 202}[scenario]
			if response.Code != expected || strings.Contains(response.Body.String(), "sensitive") {
				t.Fatal(response.Code, response.Body.String())
			}
			if scenario == "accepted" {
				var body struct {
					TurnID string   `json:"turn_id"`
					IDs    []string `json:"attachment_ids"`
				}
				if json.Unmarshal(response.Body.Bytes(), &body) != nil || body.TurnID != "cmpl_stable" || len(body.IDs) != 1 {
					t.Fatal(response.Body.String())
				}
			}
			if scenario != "disabled" && scenario != "key_missing" && called != 1 {
				t.Fatal(called)
			}
			chat, ok := manager.Get("cht_1")
			if !ok || chat.TurnInProgress() {
				t.Fatal("preparation or replay launched a turn")
			}
		})
	}
}

func TestAttachmentCapabilityAndStartupConfigurationAreExplicit(t *testing.T) {
	t.Setenv("CHAT_ATTACHMENTS_ENABLED", "true")
	t.Setenv("WIKI_ENABLED", "true")
	response := httptest.NewRecorder()
	(&api{}).capabilities(response, v3TestRequest(http.MethodGet, "/api/v1/atp/v3/capabilities", nil))
	if response.Code != 200 || !strings.Contains(response.Body.String(), "chat_attachments") || !strings.Contains(response.Body.String(), "chat_attachment_originals") || !strings.Contains(response.Body.String(), "wiki_original_sources") {
		t.Fatal(response.Code, response.Body.String())
	}
	t.Setenv("WIKI_ENABLED", "false")
	t.Setenv("CHAT_ATTACHMENTS_CONTROL_URL", "")
	t.Setenv("CHAT_ATTACHMENTS_SERVICE_TOKEN", "")
	if _, _, err := NewRouter(context.Background()); err == nil {
		t.Fatal("unconfigured attachment service accepted")
	}
	t.Setenv("CHAT_ATTACHMENTS_CONTROL_URL", "http://control-plane")
	t.Setenv("CHAT_ATTACHMENTS_SERVICE_TOKEN", "synthetic-internal")
	_, manager, err := NewRouter(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	manager.Close()
}

func TestPreparedReplayIsIdempotentWhilePublicBusyMessageGetsConflict(t *testing.T) {
	api, manager, provider := newToolAPI(t, time.Hour)
	replayTurnID := orchestrator.NewCompletionID()
	otherTurnID := orchestrator.NewCompletionID()
	turnIDs := []string{replayTurnID, replayTurnID, otherTurnID}
	calls := 0
	api.messageInputs = attachmentPrepareFunc(func(_ context.Context, request attachments.Request) (attachments.Prepared, error) {
		turnID := turnIDs[calls]
		calls++
		return attachments.Prepared{ProjectID: request.ProjectID, APIKeyID: request.APIKeyID, TurnID: turnID, Message: request.Message, Input: request.Message}, nil
	})
	router := chi.NewRouter()
	router.Post("/api/v1/atp/v3/chats/{chat_id}/messages", api.messagesChat)
	serve := func(message string) *httptest.ResponseRecorder {
		request := v3TestRequest(http.MethodPost, "/api/v1/atp/v3/chats/cht_1/messages", strings.NewReader(`{"message":"`+message+`"}`))
		request = request.WithContext(auth.WithIdentity(context.Background(), auth.Identity{ProjectID: "prj_test", KeyID: "key_test"}))
		request.Header.Set("Idempotency-Key", "stable")
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		return response
	}
	first := serve("first")
	if first.Code != http.StatusAccepted || !strings.Contains(first.Body.String(), `"turn_id":"`+replayTurnID+`"`) {
		t.Fatalf("first prepared message = %d %s", first.Code, first.Body.String())
	}
	toolRequest := waitForGatewayEvent(t, manager, orchestrator.EventAgentToolRequest)
	callID, ok := toolRequest.Payload["call_id"].(string)
	if !ok || callID == "" {
		t.Fatalf("client tool request has no call_id: %+v", toolRequest.Payload)
	}
	replay := serve("replay")
	if replay.Code != http.StatusAccepted || !strings.Contains(replay.Body.String(), `"turn_id":"`+replayTurnID+`"`) {
		t.Fatalf("same prepared replay = %d %s", replay.Code, replay.Body.String())
	}
	busy := serve("other")
	if busy.Code != http.StatusConflict || !strings.Contains(busy.Body.String(), `"turn_in_progress"`) {
		t.Fatalf("different prepared message during active turn = %d %s", busy.Code, busy.Body.String())
	}
	if calls != 3 {
		t.Fatalf("preparation calls = %d, want 3", calls)
	}
	provider.mu.Lock()
	providerCalls := provider.calls
	provider.mu.Unlock()
	if providerCalls != 1 {
		t.Fatalf("provider calls before resolving the prepared turn = %d, want 1", providerCalls)
	}
	c, ok := manager.Get("cht_1")
	if !ok {
		t.Fatal("chat not resident")
	}
	if err := c.ResolveClientTool(callID, `{"sent":true}`, false, "key_test"); err != nil {
		t.Fatal(err)
	}
	provider.releaseOnce()
	waitForGatewayEvent(t, manager, orchestrator.EventTurnCompleted)
}

func TestTextMessageIdempotencyDoesNotRequireAttachmentFeature(t *testing.T) {
	api, manager, _ := newToolAPI(t, time.Hour)
	calls := 0
	api.messageInputs = attachmentPrepareFunc(func(_ context.Context, r attachments.Request) (attachments.Prepared, error) {
		calls++
		if len(r.IDs) != 0 || r.Key != "stable" || r.ProjectID != "prj_test" {
			t.Fatal(r)
		}
		return attachments.Prepared{ProjectID: r.ProjectID, APIKeyID: r.APIKeyID, InputID: "input", TurnID: "cmpl_stable", Message: r.Message, Input: r.Message, Accepted: true}, nil
	})
	router := chi.NewRouter()
	router.Post("/api/v1/atp/v3/chats/{chat_id}/messages", api.messagesChat)
	for i := 0; i < 2; i++ {
		request := v3TestRequest(http.MethodPost, "/api/v1/atp/v3/chats/cht_1/messages", strings.NewReader(`{"message":"text only"}`))
		request = request.WithContext(auth.WithIdentity(context.Background(), auth.Identity{ProjectID: "prj_test", KeyID: "key_test"}))
		request.Header.Set("Idempotency-Key", "stable")
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		if response.Code != 202 || !strings.Contains(response.Body.String(), `"turn_id":"cmpl_stable"`) {
			t.Fatal(response.Code, response.Body.String())
		}
	}
	if calls != 2 {
		t.Fatal(calls)
	}
	c, _ := manager.Get("cht_1")
	if c.TurnInProgress() {
		t.Fatal("replayed text started a turn")
	}
	api.messageInputs = nil
	request := v3TestRequest(http.MethodPost, "/api/v1/atp/v3/chats/cht_1/messages", strings.NewReader(`{"message":"text only"}`))
	request = request.WithContext(auth.WithIdentity(context.Background(), auth.Identity{ProjectID: "prj_test", KeyID: "key_test"}))
	request.Header.Set("Idempotency-Key", "stable")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != 503 || !strings.Contains(response.Body.String(), "message_idempotency_unavailable") {
		t.Fatal(response.Code, response.Body.String())
	}
}
