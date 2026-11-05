package gateway

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/chat"
)

func TestIndependentJobHTTPAdmissionAndToolLifecycle(t *testing.T) {
	a, m, provider := newToolAPI(t, time.Hour)
	path := "/api/v1/atp/v3/chats/cht_1/jobs"
	body := `{"workspace_id":"wsp_1","request_id":"automatic","prompt":"perform work"}`
	rec := nativeRequest(a, "POST", path, body, "usr_1")
	if rec.Code != 202 {
		t.Fatalf("admission=%d %s", rec.Code, rec.Body.String())
	}
	var receipt chat.JobReceipt
	if err := json.Unmarshal(rec.Body.Bytes(), &receipt); err != nil {
		t.Fatal(err)
	}
	c, _ := m.Get("cht_1")
	defer c.CancelTask(receipt.TaskID, true)
	duplicate := nativeRequest(a, "POST", path, body, "usr_1")
	if duplicate.Code != 202 || duplicate.Body.String() != rec.Body.String() {
		t.Fatalf("duplicate=%d %s", duplicate.Code, duplicate.Body.String())
	}
	statusPath := "/api/v1/atp/v3/chats/cht_1/tasks/" + receipt.TaskID
	if status := nativeRequest(a, "GET", statusPath, "", "usr_1"); status.Code != 200 {
		t.Fatalf("status=%s", status.Body.String())
	}
	if foreign := nativeRequest(a, "GET", statusPath, "", "usr_other"); foreign.Code != 404 {
		t.Fatalf("foreign=%d", foreign.Code)
	}
	event := waitForGatewayEvent(t, m, "agent.tool.request")
	callID, _ := event.Payload["call_id"].(string)
	result := serveToolOutput(t, a, toolOutputRequest(t, "cht_1", `{"call_id":"`+callID+`","output":"full tool result"}`))
	if result.Code != 204 {
		t.Fatalf("tool output=%d %s", result.Code, result.Body.String())
	}
	provider.releaseOnce()
	waitForGatewayEvent(t, m, "task.completed")
	task, _ := c.Task(receipt.TaskID)
	if task.Output != "ok" || task.ResultTurnID != receipt.TurnID {
		t.Fatalf("final job=%+v", task)
	}
	if cancel := nativeRequest(a, "POST", statusPath+"/cancel", `{"subtree":true}`, "usr_1"); cancel.Code != 202 {
		t.Fatalf("cancel=%d %s", cancel.Code, cancel.Body.String())
	}
}

func TestIndependentJobHTTPValidation(t *testing.T) {
	a, _, _ := newToolAPI(t, time.Hour)
	for _, tc := range []struct {
		body, user string
		code       int
	}{
		{`{}`, "", 401}, {`{`, "usr_1", 400}, {`{"extra":1}`, "usr_1", 400},
		{`{}`, "usr_1", 422}, {`{"workspace_id":"foreign"}`, "usr_1", 422},
		{`{"workspace_id":"wsp_1"}`, "usr_1", 422},
		{`{"workspace_id":"wsp_1","request_id":"id","prompt":"work","strict_model":"true"}`, "usr_1", 400},
	} {
		rec := nativeRequest(a, "POST", "/api/v1/atp/v3/chats/cht_1/jobs", tc.body, tc.user)
		if rec.Code != tc.code {
			t.Fatalf("%s: got=%d want=%d %s", tc.body, rec.Code, tc.code, rec.Body.String())
		}
	}
}
