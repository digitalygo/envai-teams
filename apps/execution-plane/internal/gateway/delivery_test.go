package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/chat"
	"github.com/go-chi/chi/v5"
)

func nativeRequest(a *api, method, path, body, userID string) *httptest.ResponseRecorder {
	router := chi.NewRouter()
	router.Post("/api/v1/atp/v3/chats/{chat_id}/deliveries", a.deliverChat)
	router.Post("/api/v1/atp/v3/chats/{chat_id}/delegations", a.delegateChat)
	router.Get("/api/v1/atp/v3/chats/{chat_id}/tasks/{task_id}", a.taskChat)
	router.Post("/api/v1/atp/v3/chats/{chat_id}/tasks/{task_id}/cancel", a.cancelTaskChat)
	req := v3TestRequest(method, path, strings.NewReader(body))
	if userID != "" {
		req = req.WithContext(auth.WithIdentity(context.Background(), auth.Identity{UserID: userID}))
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func TestNativeDeliveryRejectsMalformedAndForeignRequests(t *testing.T) {
	a, _, _ := newToolAPI(t, time.Hour)
	for _, tc := range []struct {
		name, path, body, user string
		status                 int
	}{
		{"missing identity", "deliveries", `{}`, "", 401},
		{"malformed", "deliveries", `{`, "usr_1", 400},
		{"unknown field", "deliveries", `{"unexpected":1}`, "usr_1", 400},
		{"trailing object", "deliveries", `{} {}`, "usr_1", 400},
		{"workspace omitted", "deliveries", `{}`, "usr_1", 422},
		{"workspace mismatch", "deliveries", `{"workspace_id":"wsp_foreign"}`, "usr_1", 422},
		{"invalid delivery", "deliveries", `{"workspace_id":"wsp_1"}`, "usr_1", 422},
		{"delegation malformed", "delegations", `{`, "usr_1", 400},
		{"delegation workspace", "delegations", `{}`, "usr_1", 422},
		{"foreign destination", "delegations", `{"workspace_id":"wsp_1","target_chat_id":"cht_foreign"}`, "usr_1", 404},
		{"cancel malformed", "tasks/unknown/cancel", `{`, "usr_1", 400},
		{"cancel unknown", "tasks/unknown/cancel", `{"subtree":true}`, "usr_1", 404},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := nativeRequest(a, "POST", "/api/v1/atp/v3/chats/cht_1/"+tc.path, tc.body, tc.user)
			if rec.Code != tc.status {
				t.Fatalf("status %d, expected %d: %s", rec.Code, tc.status, rec.Body.String())
			}
		})
	}
	for _, path := range []string{"cht_foreign/tasks/unknown", "cht_1/tasks/unknown"} {
		rec := nativeRequest(a, "GET", "/api/v1/atp/v3/chats/"+path, "", "usr_1")
		if rec.Code != 404 {
			t.Fatalf("unknown task status = %d: %s", rec.Code, rec.Body.String())
		}
	}
}

func TestNativeDeliveryQueuesOnceAndRejectsConflictingRetry(t *testing.T) {
	a, mgr, _ := newToolAPI(t, time.Hour)
	openToolTurn(t, a, mgr)
	c, _ := mgr.Get("cht_1")
	defer func() { _ = c.CancelTurn() }()
	payload := map[string]any{"workspace_id": "wsp_1", "event_id": "evt_workflow", "origin_turn_id": c.TurnID(), "task_id": "task_workflow", "status": "blocked", "output": "full result\n\"quoted\""}
	encoded, _ := json.Marshal(payload)
	path := "/api/v1/atp/v3/chats/cht_1/deliveries"
	for i := 0; i < 2; i++ {
		rec := nativeRequest(a, "POST", path, string(encoded), "usr_1")
		if rec.Code != 202 {
			t.Fatalf("delivery status = %d: %s", rec.Code, rec.Body.String())
		}
		var receipt chat.DeliveryReceipt
		if err := json.Unmarshal(rec.Body.Bytes(), &receipt); err != nil {
			t.Fatal(err)
		}
		if receipt.EventID != "evt_workflow" || receipt.Status != "queued" || receipt.Duplicate != (i == 1) {
			t.Fatalf("receipt = %+v", receipt)
		}
	}
	payload["output"] = "changed"
	encoded, _ = json.Marshal(payload)
	rec := nativeRequest(a, "POST", path, string(encoded), "usr_1")
	if rec.Code != 409 || !strings.Contains(rec.Body.String(), "delivery_conflict") {
		t.Fatalf("conflict = %d %s", rec.Code, rec.Body.String())
	}
}

func TestNativeErrorMapping(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
	}{
		{chat.ErrInvalidDelivery, 422}, {chat.ErrInvalidDelegation, 422}, {chat.ErrInvalidMessage, 422},
		{chat.ErrDeliveryConflict, 409}, {chat.ErrDeliveryFull, 429}, {chat.ErrTurnInProgress, 409},
		{chat.ErrDraining, 503}, {chat.ErrChatNotFound, 404}, {chat.ErrWorkspaceMismatch, 404}, {errors.New("unexpected"), 500},
	} {
		rec := httptest.NewRecorder()
		writeNativeError(rec, tc.err)
		if rec.Code != tc.status {
			t.Fatalf("%v: status %d, want %d", tc.err, rec.Code, tc.status)
		}
	}
}

type nativeTargets struct{}

func (nativeTargets) ResolveChatTarget(_ context.Context, chatID, userID string) (auth.ChatTarget, error) {
	if userID != "usr_1" || (chatID != "cht_1" && chatID != "cht_2" && chatID != "cht_other_workspace") {
		return auth.ChatTarget{}, auth.ErrChatNotFound
	}
	workspaceID := "wsp_1"
	if chatID == "cht_other_workspace" {
		workspaceID = "wsp_foreign"
	}
	return auth.ChatTarget{ChatID: chatID, WorkspaceID: workspaceID, TeamID: "team_" + chatID}, nil
}

func TestNativeDelegationStatusCancelAndDeduplication(t *testing.T) {
	a, mgr, _ := newToolAPI(t, time.Hour)
	a.authDB = nativeTargets{}
	openToolTurn(t, a, mgr)
	origin, _ := mgr.Get("cht_1")
	defer func() { _ = origin.CancelTurn() }()
	payload := map[string]any{"workspace_id": "wsp_1", "event_id": "delegation_1", "origin_turn_id": origin.TurnID(), "target_chat_id": "cht_2", "prompt": "Run the specialist task"}
	body, _ := json.Marshal(payload)
	path := "/api/v1/atp/v3/chats/cht_1/delegations"
	rec := nativeRequest(a, "POST", path, string(body), "usr_1")
	if rec.Code != 202 {
		t.Fatalf("delegation = %d %s", rec.Code, rec.Body.String())
	}
	var receipt chat.DelegationReceipt
	if err := json.Unmarshal(rec.Body.Bytes(), &receipt); err != nil {
		t.Fatal(err)
	}
	if receipt.TaskID == "" || receipt.TargetChatID != "cht_2" || receipt.TurnID == "" {
		t.Fatalf("receipt = %+v", receipt)
	}
	defer origin.CancelTask(receipt.TaskID, true)
	duplicate := nativeRequest(a, "POST", path, string(body), "usr_1")
	if duplicate.Code != 202 || duplicate.Body.String() != rec.Body.String() {
		t.Fatalf("duplicate = %d %s", duplicate.Code, duplicate.Body.String())
	}
	taskPath := "/api/v1/atp/v3/chats/cht_1/tasks/" + receipt.TaskID
	status := nativeRequest(a, "GET", taskPath, "", "usr_1")
	if status.Code != 200 || !strings.Contains(status.Body.String(), `"status":"running"`) {
		t.Fatalf("task = %d %s", status.Code, status.Body.String())
	}
	foreign := nativeRequest(a, "GET", taskPath, "", "usr_other")
	if foreign.Code != 404 {
		t.Fatalf("foreign status = %d", foreign.Code)
	}
	payload["event_id"] = "delegation_2"
	body, _ = json.Marshal(payload)
	busy := nativeRequest(a, "POST", path, string(body), "usr_1")
	if busy.Code != 409 || !strings.Contains(busy.Body.String(), "turn_in_progress") {
		t.Fatalf("busy = %d %s", busy.Code, busy.Body.String())
	}
	payload["target_chat_id"] = "cht_other_workspace"
	body, _ = json.Marshal(payload)
	wrongWorkspace := nativeRequest(a, "POST", path, string(body), "usr_1")
	if wrongWorkspace.Code != 404 {
		t.Fatalf("wrong workspace = %d %s", wrongWorkspace.Code, wrongWorkspace.Body.String())
	}
	cancel := nativeRequest(a, "POST", taskPath+"/cancel", `{"subtree":true}`, "usr_1")
	if cancel.Code != 202 {
		t.Fatalf("cancel = %d %s", cancel.Code, cancel.Body.String())
	}
	status = nativeRequest(a, "GET", taskPath, "", "usr_1")
	if status.Code != 200 || !strings.Contains(status.Body.String(), `"status":"cancelled"`) {
		t.Fatalf("cancelled task = %d %s", status.Code, status.Body.String())
	}
}

func TestNativeCapabilitiesOnlyAdvertisedForV3(t *testing.T) {
	for _, version := range []int{2, 3} {
		caps := CapabilitiesFor(version)
		for _, feature := range []string{"detached_background", "native_deliveries", "cross_team_delegation", "phase_classification"} {
			found := false
			for _, actual := range caps.Features {
				found = found || actual == feature
			}
			if found != (version == 3) {
				t.Fatalf("v%d feature %s = %v", version, feature, found)
			}
		}
	}
}
