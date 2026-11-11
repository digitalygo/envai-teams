package gateway

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/chat"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
	"github.com/go-chi/chi/v5"
)

type gatewayStrictResolver struct {
	gwFakeResolver
	available bool
}

func (r *gatewayStrictResolver) ModelAvailable(_ context.Context, model string) (bool, error) {
	return r.available && model == "configured/model", nil
}

func newStrictAPI(t *testing.T, available bool) (*api, *chat.Manager, *gatewayNotificationProvider) {
	t.Helper()
	team := gwTeam()
	team.Orchestrator.Model = "configured/model"
	resolver := &gatewayStrictResolver{gwFakeResolver: gwFakeResolver{team: team, model: "legacy/fallback"}, available: available}
	provider := &gatewayNotificationProvider{calls: make(chan struct{}, 8)}
	runtime := orchestrator.NewRuntime(resolver, provider, subagent.Config{SubagentDepth: 1})
	manager := chat.NewManager(runtime, resolver, chat.Config{})
	return &api{mgr: manager, authDB: nativeTargets{}}, manager, provider
}

func strictMessage(a *api, body, idempotencyKey string) *httptest.ResponseRecorder {
	router := chi.NewRouter()
	router.Post("/api/v1/atp/v3/chats/{chat_id}/messages", a.messagesChat)
	req := v3TestRequest("POST", "/api/v1/atp/v3/chats/cht_1/messages", strings.NewReader(body))
	req = req.WithContext(auth.WithIdentity(context.Background(), auth.Identity{ProjectID: "prj_test", KeyID: "key_test"}))
	if idempotencyKey != "" {
		req.Header.Set("Idempotency-Key", idempotencyKey)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func TestStrictMessagesRejectUnavailableModelBeforeInference(t *testing.T) {
	for _, prepared := range []bool{false, true} {
		a, manager, provider := newStrictAPI(t, false)
		key := ""
		if prepared {
			key = "stable"
			a.messageInputs = attachmentPrepareFunc(func(_ context.Context, r attachments.Request) (attachments.Prepared, error) {
				return attachments.Prepared{ProjectID: "prj_test", APIKeyID: "key_test", StrictModel: r.StrictModel, InputID: "input", TurnID: "cmpl_prepared", Message: r.Message, Input: r.Message}, nil
			})
		}
		rec := strictMessage(a, `{"message":"must stay configured","strict_model":true}`, key)
		if rec.Code != 422 || !strings.Contains(rec.Body.String(), "strict_model_unavailable") {
			t.Fatalf("prepared=%v response=%d %s", prepared, rec.Code, rec.Body.String())
		}
		c, _ := manager.Get("cht_1")
		if provider.count.Load() != 0 || c.TurnInProgress() || len(c.Replay(0)) != 0 {
			t.Fatal("strict rejection began inference or a turn")
		}
	}
}

func TestStrictModelOptInAndObservableSelection(t *testing.T) {
	for _, strict := range []bool{false, true} {
		a, manager, _ := newStrictAPI(t, strict)
		body, _ := json.Marshal(map[string]any{"message": "run", "strict_model": strict})
		rec := strictMessage(a, string(body), "")
		if rec.Code != 202 {
			t.Fatalf("strict=%v response=%d %s", strict, rec.Code, rec.Body.String())
		}
		waitForGatewayEvent(t, manager, orchestrator.EventTurnCompleted)
		started := waitForGatewayEvent(t, manager, orchestrator.EventAgentStarted)
		want := "legacy/fallback"
		if strict {
			want = "configured/model"
		}
		if started.Payload["model"] != want {
			t.Fatalf("strict=%v selected model=%v, want %s", strict, started.Payload["model"], want)
		}
		done := waitForGatewayEvent(t, manager, orchestrator.EventAgentDone)
		if done.Payload["requested_model"] != want || done.Payload["model"] != want {
			t.Fatalf("model provenance = %+v", done.Payload)
		}
	}
}

func TestStrictDelegationRejectsUnavailableTargetBeforeInference(t *testing.T) {
	a, manager, provider := newStrictAPI(t, false)
	origin, err := manager.GetOrCreate(context.Background(), "prj_test", "wsp_1", "cht_1")
	if err != nil {
		t.Fatal(err)
	}
	if err := origin.StartTurn(auth.WithIdentity(context.Background(), auth.Identity{ProjectID: "prj_test", KeyID: "key_test"}), "origin"); err != nil {
		t.Fatal(err)
	}
	waitForGatewayEvent(t, manager, orchestrator.EventTurnCompleted)
	body, _ := json.Marshal(map[string]any{"workspace_id": "wsp_1", "event_id": "strict_job", "origin_turn_id": origin.TurnID(), "target_chat_id": "cht_2", "prompt": "exact model", "strict_model": true, "notify_origin": false})
	rec := nativeRequest(a, "POST", "/api/v1/atp/v3/chats/cht_1/delegations", string(body), "prj_test")
	if rec.Code != 422 || !strings.Contains(rec.Body.String(), "strict_model_unavailable") {
		t.Fatalf("delegation=%d %s", rec.Code, rec.Body.String())
	}
	if provider.count.Load() != 1 {
		t.Fatal("rejected target called provider")
	}
	target, _ := manager.Get("cht_2")
	if target.TurnInProgress() || len(target.Replay(0)) != 0 {
		t.Fatal("rejected target created turn events")
	}
}

func TestStrictModelReplaysMatchingAcceptedMessagePolicy(t *testing.T) {
	a, _, provider := newStrictAPI(t, false)
	a.messageInputs = attachmentPrepareFunc(func(_ context.Context, r attachments.Request) (attachments.Prepared, error) {
		return attachments.Prepared{ProjectID: "prj_test", APIKeyID: "key_test", StrictModel: r.StrictModel, InputID: "input", TurnID: "cmpl_previous", Message: r.Message, Input: r.Message, Accepted: true}, nil
	})
	rec := strictMessage(a, `{"message":"already admitted","strict_model":true}`, "stable")
	if rec.Code != 202 || !strings.Contains(rec.Body.String(), "cmpl_previous") || provider.count.Load() != 0 {
		t.Fatalf("replay=%d %s calls=%d", rec.Code, rec.Body.String(), provider.count.Load())
	}
}

func TestStrictModelRejectsPreparedReplayWithChangedPolicy(t *testing.T) {
	a, _, provider := newStrictAPI(t, false)
	a.messageInputs = attachmentPrepareFunc(func(_ context.Context, r attachments.Request) (attachments.Prepared, error) {
		if !r.StrictModel {
			t.Error("strict policy was not passed to preparation")
		}
		return attachments.Prepared{InputID: "input", TurnID: "cmpl_previous", Message: r.Message, Input: r.Message, Accepted: true}, nil
	})
	rec := strictMessage(a, `{"message":"already admitted","strict_model":true}`, "stable")
	if rec.Code != 409 || !strings.Contains(rec.Body.String(), "idempotency_conflict") || provider.count.Load() != 0 {
		t.Fatalf("changed replay=%d %s calls=%d", rec.Code, rec.Body.String(), provider.count.Load())
	}
}

func TestStrictModelRejectsMalformedBoolean(t *testing.T) {
	a, _, _ := newToolAPI(t, time.Hour)
	if rec := strictMessage(a, `{"message":"run","strict_model":"yes"}`, ""); rec.Code != 400 {
		t.Fatalf("malformed strict flag=%d %s", rec.Code, rec.Body.String())
	}
	if rec := nativeRequest(a, "POST", "/api/v1/atp/v3/chats/cht_1/delegations", `{"strict_model":"yes"}`, "prj_test"); rec.Code != 400 {
		t.Fatalf("malformed delegation strict flag=%d %s", rec.Code, rec.Body.String())
	}
}
