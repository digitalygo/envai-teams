package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/billing"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/chat"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
	"github.com/go-chi/chi/v5"
)

func nativeRequest(a *api, method, path, body, projectID string) *httptest.ResponseRecorder {
	return nativeRequestWithKey(a, method, path, body, projectID, "key_test")
}

func nativeRequestWithKey(a *api, method, path, body, projectID, keyID string) *httptest.ResponseRecorder {
	router := chi.NewRouter()
	router.Post("/api/v1/atp/v3/chats/{chat_id}/deliveries", a.deliverChat)
	router.Post("/api/v1/atp/v3/chats/{chat_id}/jobs", a.startJob)
	router.Post("/api/v1/atp/v3/chats/{chat_id}/delegations", a.delegateChat)
	router.Get("/api/v1/atp/v3/chats/{chat_id}/tasks/{task_id}", a.taskChat)
	router.Post("/api/v1/atp/v3/chats/{chat_id}/tasks/{task_id}/cancel", a.cancelTaskChat)
	req := v3TestRequest(method, path, strings.NewReader(body))
	if projectID != "" {
		req = req.WithContext(auth.WithIdentity(context.Background(), auth.Identity{ProjectID: projectID, KeyID: keyID}))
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
		{"malformed", "deliveries", `{`, "prj_test", 400},
		{"unknown field", "deliveries", `{"unexpected":1}`, "prj_test", 400},
		{"trailing object", "deliveries", `{} {}`, "prj_test", 400},
		{"workspace omitted", "deliveries", `{}`, "prj_test", 422},
		{"workspace mismatch", "deliveries", `{"workspace_id":"wsp_foreign"}`, "prj_test", 422},
		{"invalid delivery", "deliveries", `{"workspace_id":"wsp_1"}`, "prj_test", 422},
		{"delegation malformed", "delegations", `{`, "prj_test", 400},
		{"delegation notification type", "delegations", `{"notify_origin":"false"}`, "prj_test", 400},
		{"delegation workspace", "delegations", `{}`, "prj_test", 422},
		{"foreign destination", "delegations", `{"workspace_id":"wsp_1","target_chat_id":"cht_foreign"}`, "prj_test", 404},
		{"cancel malformed", "tasks/unknown/cancel", `{`, "prj_test", 400},
		{"cancel unknown", "tasks/unknown/cancel", `{"subtree":true}`, "prj_test", 404},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := nativeRequest(a, "POST", "/api/v1/atp/v3/chats/cht_1/"+tc.path, tc.body, tc.user)
			if rec.Code != tc.status {
				t.Fatalf("status %d, expected %d: %s", rec.Code, tc.status, rec.Body.String())
			}
		})
	}
	for _, path := range []string{"cht_foreign/tasks/unknown", "cht_1/tasks/unknown"} {
		rec := nativeRequest(a, "GET", "/api/v1/atp/v3/chats/"+path, "", "prj_test")
		if rec.Code != 404 {
			t.Fatalf("unknown task status = %d: %s", rec.Code, rec.Body.String())
		}
	}
}

func TestNativeDeliveryQueuesOnceAndRejectsConflictingRetry(t *testing.T) {
	a, mgr, _ := newToolAPI(t, time.Hour)
	openToolTurn(t, a, mgr)
	c, _ := mgr.Get("cht_1")
	defer func() { _ = c.CancelTurn("key_test") }()
	payload := map[string]any{"workspace_id": "wsp_1", "event_id": "evt_workflow", "origin_turn_id": c.TurnID(), "task_id": "task_workflow", "status": "blocked", "output": "full result\n\"quoted\""}
	encoded, _ := json.Marshal(payload)
	path := "/api/v1/atp/v3/chats/cht_1/deliveries"
	for i := 0; i < 2; i++ {
		rec := nativeRequest(a, "POST", path, string(encoded), "prj_test")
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
	rec := nativeRequest(a, "POST", path, string(encoded), "prj_test")
	if rec.Code != 409 || !strings.Contains(rec.Body.String(), "delivery_conflict") {
		t.Fatalf("conflict = %d %s", rec.Code, rec.Body.String())
	}
}

func TestNativeErrorMapping(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
	}{
		{&chat.BillingDenied{Denial: &billing.DenialError{Code: "billing_project_limit_reached"}}, 402},
		{chat.ErrBillingUnavailable, 503}, {auth.ErrDatabase, 503}, {auth.ErrKeyRevoked, 401},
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

func (nativeTargets) ResolveChatTarget(_ context.Context, chatID, projectID string) (auth.ChatTarget, error) {
	if projectID != "prj_test" || (chatID != "cht_1" && chatID != "cht_2" && chatID != "cht_other_workspace") {
		return auth.ChatTarget{}, auth.ErrChatNotFound
	}
	workspaceID := "wsp_1"
	if chatID == "cht_other_workspace" {
		workspaceID = "wsp_foreign"
	}
	return auth.ChatTarget{ChatID: chatID, ProjectID: projectID, WorkspaceID: workspaceID, TeamID: "team_" + chatID}, nil
}

func TestNativeDelegationStatusCancelAndDeduplication(t *testing.T) {
	a, mgr, _ := newToolAPI(t, time.Hour)
	a.authDB = nativeTargets{}
	openToolTurn(t, a, mgr)
	origin, _ := mgr.Get("cht_1")
	defer func() { _ = origin.CancelTurn("key_test") }()
	payload := map[string]any{"workspace_id": "wsp_1", "event_id": "delegation_1", "origin_turn_id": origin.TurnID(), "target_chat_id": "cht_2", "prompt": "Run the specialist task"}
	body, _ := json.Marshal(payload)
	path := "/api/v1/atp/v3/chats/cht_1/delegations"
	rec := nativeRequest(a, "POST", path, string(body), "prj_test")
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
	duplicate := nativeRequest(a, "POST", path, string(body), "prj_test")
	if duplicate.Code != 202 || duplicate.Body.String() != rec.Body.String() {
		t.Fatalf("duplicate = %d %s", duplicate.Code, duplicate.Body.String())
	}
	payload["notify_origin"] = true
	body, _ = json.Marshal(payload)
	explicitDefault := nativeRequest(a, "POST", path, string(body), "prj_test")
	if explicitDefault.Code != 202 || explicitDefault.Body.String() != rec.Body.String() {
		t.Fatalf("explicit default duplicate = %d %s", explicitDefault.Code, explicitDefault.Body.String())
	}
	taskPath := "/api/v1/atp/v3/chats/cht_1/tasks/" + receipt.TaskID
	status := nativeRequest(a, "GET", taskPath, "", "prj_test")
	if status.Code != 200 || !strings.Contains(status.Body.String(), `"status":"running"`) {
		t.Fatalf("task = %d %s", status.Code, status.Body.String())
	}
	foreign := nativeRequest(a, "GET", taskPath, "", "usr_other")
	if foreign.Code != 404 {
		t.Fatalf("foreign status = %d", foreign.Code)
	}
	payload["event_id"] = "delegation_2"
	body, _ = json.Marshal(payload)
	busy := nativeRequest(a, "POST", path, string(body), "prj_test")
	if busy.Code != 409 || !strings.Contains(busy.Body.String(), "turn_in_progress") {
		t.Fatalf("busy = %d %s", busy.Code, busy.Body.String())
	}
	payload["target_chat_id"] = "cht_other_workspace"
	body, _ = json.Marshal(payload)
	wrongWorkspace := nativeRequest(a, "POST", path, string(body), "prj_test")
	if wrongWorkspace.Code != 404 {
		t.Fatalf("wrong workspace = %d %s", wrongWorkspace.Code, wrongWorkspace.Body.String())
	}
	cancel := nativeRequest(a, "POST", taskPath+"/cancel", `{"subtree":true}`, "prj_test")
	if cancel.Code != 202 {
		t.Fatalf("cancel = %d %s", cancel.Code, cancel.Body.String())
	}
	status = nativeRequest(a, "GET", taskPath, "", "prj_test")
	if status.Code != 200 || !strings.Contains(status.Body.String(), `"status":"cancelled"`) {
		t.Fatalf("cancelled task = %d %s", status.Code, status.Body.String())
	}
}

type gatewayNotificationProvider struct {
	count atomic.Int32
	calls chan struct{}
}

func (p *gatewayNotificationProvider) Chat(_ context.Context, model string, _ []orchestrator.Message, _ []orchestrator.Tool) (orchestrator.ProviderResponse, error) {
	call := p.count.Add(1)
	p.calls <- struct{}{}
	output := "origin acknowledged"
	if call == 2 {
		output = "complete task output\n\"preserved\""
	}
	return orchestrator.ProviderResponse{Message: orchestrator.AssistantMessage{Role: "assistant", Content: output}, Model: model}, nil
}

func TestNativeDelegationWithoutNotificationKeepsResultWithoutWakingOrigin(t *testing.T) {
	resolver := &gwFakeResolver{team: gwTeam(), model: "model_test"}
	provider := &gatewayNotificationProvider{calls: make(chan struct{}, 8)}
	runtime := orchestrator.NewRuntime(resolver, provider, subagent.Config{SubagentDepth: 1})
	manager := chat.NewManager(runtime, resolver, chat.Config{})
	a := &api{mgr: manager, authDB: nativeTargets{}}
	origin, err := manager.GetOrCreate(context.Background(), "prj_test", "wsp_1", "cht_1")
	if err != nil {
		t.Fatal(err)
	}
	if err := origin.StartTurn(auth.WithIdentity(context.Background(), auth.Identity{ProjectID: "prj_test", KeyID: "key_test"}), "start workflow"); err != nil {
		t.Fatal(err)
	}
	waitForGatewayEvent(t, manager, orchestrator.EventTurnCompleted)
	originTurnID := origin.TurnID()
	payload := map[string]any{"workspace_id": "wsp_1", "event_id": "silent_delegation", "origin_turn_id": originTurnID, "target_chat_id": "cht_2", "prompt": "Run phase", "notify_origin": false}
	body, _ := json.Marshal(payload)
	path := "/api/v1/atp/v3/chats/cht_1/delegations"
	accepted := nativeRequest(a, "POST", path, string(body), "prj_test")
	if accepted.Code != 202 {
		t.Fatalf("delegation = %d %s", accepted.Code, accepted.Body.String())
	}
	var receipt chat.DelegationReceipt
	if err := json.Unmarshal(accepted.Body.Bytes(), &receipt); err != nil {
		t.Fatal(err)
	}
	event := waitForGatewayEvent(t, manager, "task.completed")
	if event.Payload["task_id"] != receipt.TaskID || event.Payload["output"] != "complete task output\n\"preserved\"" || event.Payload["result_turn_id"] != receipt.TurnID {
		t.Fatalf("completion = %+v", event.Payload)
	}
	status := nativeRequest(a, "GET", "/api/v1/atp/v3/chats/cht_1/tasks/"+receipt.TaskID, "", "prj_test")
	var task chat.TaskSnapshot
	if err := json.Unmarshal(status.Body.Bytes(), &task); err != nil {
		t.Fatal(err)
	}
	if status.Code != 200 || task.Status != "completed" || task.Output != "complete task output\n\"preserved\"" || task.ResultTurnID != receipt.TurnID {
		t.Fatalf("task result = %d %+v", status.Code, task)
	}
	duplicate := nativeRequest(a, "POST", path, string(body), "prj_test")
	if duplicate.Code != 202 || duplicate.Body.String() != accepted.Body.String() {
		t.Fatalf("duplicate = %d %s", duplicate.Code, duplicate.Body.String())
	}
	payload["notify_origin"] = true
	body, _ = json.Marshal(payload)
	conflict := nativeRequest(a, "POST", path, string(body), "prj_test")
	if conflict.Code != 409 {
		t.Fatalf("changed notification = %d %s", conflict.Code, conflict.Body.String())
	}
	for i := 0; i < 2; i++ {
		select {
		case <-provider.calls:
		case <-time.After(time.Second):
			t.Fatal("expected initial origin and target calls")
		}
	}
	select {
	case <-provider.calls:
		t.Fatal("notify_origin=false made another model call")
	case <-time.After(100 * time.Millisecond):
	}
	if origin.TurnID() != originTurnID || origin.TurnInProgress() {
		t.Fatal("origin was woken after silent delegation")
	}
	for _, e := range origin.Replay(0) {
		if strings.HasPrefix(e.Type, "chat.delivery.") {
			t.Fatalf("silent delegation created delivery: %+v", e)
		}
	}
}

func TestNativeCapabilitiesOnlyAdvertisedForV3(t *testing.T) {
	for _, version := range []int{2, 3} {
		caps := CapabilitiesWithExtensions(version, true)
		for _, feature := range []string{"detached_background", "native_deliveries", "cross_team_delegation", "phase_classification", "delegated_job_lifecycle", "delegation_notify_origin", "strict_model"} {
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

type foreignProjectNativeTarget struct{}

func (foreignProjectNativeTarget) ResolveChatTarget(_ context.Context, chatID, projectID string) (auth.ChatTarget, error) {
	if chatID == "cht_1" {
		return auth.ChatTarget{ChatID: chatID, ProjectID: projectID, WorkspaceID: "wsp_1", TeamID: "team_1"}, nil
	}
	return auth.ChatTarget{ChatID: chatID, ProjectID: "prj_foreign", WorkspaceID: "wsp_1", TeamID: "team_2"}, nil
}

func TestNativeDelegationRejectsForeignProjectEvenWhenWorkspaceMatches(t *testing.T) {
	a, mgr, _ := newToolAPI(t, time.Hour)
	a.authDB = foreignProjectNativeTarget{}
	rec := nativeRequest(a, "POST", "/api/v1/atp/v3/chats/cht_1/delegations", `{"workspace_id":"wsp_1","target_chat_id":"cht_2","event_id":"e","origin_turn_id":"turn","prompt":"work"}`, "prj_test")
	if rec.Code != 404 {
		t.Fatalf("foreign target: %d %s", rec.Code, rec.Body.String())
	}
	if _, found := mgr.Get("cht_2"); found {
		t.Fatal("foreign target admitted")
	}
}
