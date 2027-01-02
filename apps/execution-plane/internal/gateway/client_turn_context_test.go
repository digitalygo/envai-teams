package gateway

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/chat"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/completions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
)

func TestATPClientTurnContextAdmission(t *testing.T) {
	team := gwTeam()
	team.Orchestrator.Permissions = orchestrator.PermissionSet{}
	team.Orchestrator.Config = map[string]any{orchestrator.ClientTurnContextConfigKey: true}
	team.Orchestrator.Model = ""
	team.Orchestrator.SystemPrompt = ""
	for _, name := range []string{"read", "list", "stat", "write", "write_skills", "delete_file", "execute", "calculator", "websearch", "webfetch", "unit_converter", "generate_image", "register_artifact", "cron", "set_chat_title"} {
		team.Orchestrator.Permissions[name] = false
	}
	resolver := &gwFakeResolver{team: team, model: "vendor/model"}
	provider := &reasoningGatewayProvider{}
	rt := orchestrator.NewRuntime(resolver, provider, subagent.Config{SubagentDepth: 1})
	rt.SetJournal(&completions.Journal{})
	checker := &countingAdmissionChecker{}
	mgr := chat.NewManager(rt, resolver, chat.Config{ContextStore: &importFixtureStore{gwContextStore: newGWContextStore()}, Billing: checker})
	t.Cleanup(mgr.Close)
	a := &api{mgr: mgr, authDB: gwTargetResolver{}, modelCatalog: &stubModelCatalog{}, clientToolSignerConfigured: true}
	raw := `{"system_prompt":"client prompt","tools":[]}`
	v, err := orchestrator.DecodeClientTurnContext([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	prepares := 0
	a.messageInputs = attachmentPrepareFunc(func(_ context.Context, r attachments.Request) (attachments.Prepared, error) {
		prepares++
		if r.NativeTasks {
			t.Fatal("native-tasks-v1 negotiation must not enable execution mode for client-only profile")
		}
		if r.Message != "  go \n" {
			t.Fatalf("client-owned message changed: %q", r.Message)
		}
		return attachments.Prepared{Model: "vendor/model", ClientTurnContextDigest: r.ClientTurnContextDigest, TurnID: "cmpl_accepted", Accepted: true}, nil
	})
	body := `{"message":"  go \n","model":"vendor/model","client_turn_context":` + raw + `}`
	for _, bad := range []string{strings.Replace(body, "  go ", "   ", 1), `{"message":"go","model":"vendor/model"}`, strings.Replace(body, "client prompt", "changed", 1) + `x`, strings.Replace(body, "\"tools\":[]", "\"tools\":null", 1), strings.Replace(body, "\"message\":\"  go \\n\"", "\"message\":\"  go \\n\",\"anonymize\":true", 1)} {
		rec := exactReasoningRequest(a, bad, "key")
		if rec.Code < 400 {
			t.Fatalf("invalid admitted %d: %s", rec.Code, rec.Body.String())
		}
	}
	if rec := exactReasoningRequest(a, body, ""); rec.Code != 422 {
		t.Fatalf("missing key %d %s", rec.Code, rec.Body.String())
	}
	a.clientToolSignerConfigured = false
	if rec := exactReasoningRequest(a, body, "key"); rec.Code != 422 {
		t.Fatalf("missing signer %d %s", rec.Code, rec.Body.String())
	}
	a.clientToolSignerConfigured = true
	if prepares != 0 || checker.callCount() != 0 {
		t.Fatal("invalid context reached durable preparation")
	}
	rec := exactReasoningRequest(a, body, "key", "native-tasks-v1")
	if rec.Header().Get("X-Envai-Extensions") != "native-tasks-v1" {
		t.Fatal("Pi negotiated extension was not acknowledged")
	}
	var ack map[string]any
	if rec.Code != 202 || json.Unmarshal(rec.Body.Bytes(), &ack) != nil || ack["client_turn_context_digest"] != v.Digest() || prepares != 1 || checker.callCount() != 0 {
		t.Fatalf("wrong replay %d %s prepares=%d", rec.Code, rec.Body.String(), prepares)
	}
}
