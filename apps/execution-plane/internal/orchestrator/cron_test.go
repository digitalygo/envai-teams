package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/completions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/cron"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
)

const (
	cronTestProjectID   = "prj_01J5ABCDEFGHJKMNPQRSTVWXYZ"
	cronTestAPIKeyID    = "key_01J5ABCDEFGHJKMNPQRSTVWXYZ"
	cronTestClaimToken  = "claim_01J5ABCDEFGHJKMNPQRSTVWXYZ"
	cronTestWorkspaceID = "wsp_01J5ABCDEFGHJKMNPQRSTVWXYZ"
	cronTestChatID      = "cht_01J5ABCDEFGHJKMNPQRSTVWXYZ"
	cronTestTeamID      = "team_01J5ABCDEFGHJKMNPQRSTVWXYZ"
	cronTestAgentID     = "agt_01J5ABCDEFGHJKMNPQRSTVWXYZ"
)

type recordingCronCaller struct {
	requests []cron.ToolRequest
	err      error
}

func (caller *recordingCronCaller) CallTool(_ context.Context, request cron.ToolRequest) (json.RawMessage, error) {
	caller.requests = append(caller.requests, request)
	if caller.err != nil {
		return nil, caller.err
	}
	return json.RawMessage(`{"cron_id":"cron_01J5ABCDEFGHJKMNPQRSTVWXYZ"}`), nil
}

type cronToolRegistry struct {
	definitions []clienttools.Definition
}

func (registry cronToolRegistry) ForProject(context.Context, string) ([]clienttools.Definition, error) {
	return registry.definitions, nil
}

func TestCronToolArgumentsAreStrict(t *testing.T) {
	valid := []string{
		`{"action":"list"}`,
		`{"action":"cancel","cron_id":"cron_01J5ABCDEFGHJKMNPQRSTVWXYZ"}`,
		`{"action":"create","prompt":"wake me","interval_minutes":15,"until":"2030-01-01T10:00:00Z"}`,
		`{"action":"create","prompt":"wake me","interval_minutes":1.0,"until":"2030-01-01T10:00:00Z"}`,
		`{"action":"create","prompt":"wake me","daily_at":"08:30","timezone":"Europe/Rome","repeat_count":3,"target_mode":"new_chat","start_at":"2030-01-01T10:00:00+01:00"}`,
		`{"action":"create","prompt":"wake me","interval_minutes":15,"repeat_count":3,"until":"2030-01-01T10:00:00Z","target_mode":"same_chat"}`,
	}
	for _, raw := range valid {
		if _, err := parseCronArguments(raw); err != nil {
			t.Errorf("parseCronArguments(%s) error = %v", raw, err)
		}
	}
	invalid := []string{
		`{`,
		`{"action":"list"} {}`,
		`{"action":"list"`,
		`{"action": [ }`,
		`null`,
		`[]`,
		`{"action":"unknown"}`,
		`{"action":"list","action":"create"}`,
		`{"action":"list","prompt":"extra"}`,
		`{"action":"cancel","cron_id":"cron_01J5ABCDEFGHJKMNPQRSTVWXYZ","until":"2030-01-01T10:00:00Z"}`,
		`{"action":"cancel","cron_id":"bad"}`,
		`{"action":"create","prompt":"wake me","interval_minutes":1}`,
		`{"action":"create","prompt":"wake me","interval_minutes":1,"daily_at":"08:30","timezone":"UTC","repeat_count":1}`,
		`{"action":"create","prompt":"wake me","daily_at":"08:30","repeat_count":1}`,
		`{"action":"create","prompt":"wake me","daily_at":"8:30","timezone":"UTC","repeat_count":1}`,
		`{"action":"create","prompt":"wake me","daily_at":"08:30","timezone":"Local","repeat_count":1}`,
		`{"action":"create","prompt":"wake me","interval_minutes":0,"until":"2030-01-01T10:00:00Z"}`,
		`{"action":"create","prompt":"wake me","interval_minutes":1,"timezone":"UTC","repeat_count":1}`,
		`{"action":"create","prompt":"wake me","interval_minutes":1,"until":"2030-01-01"}`,
		`{"action":"create","prompt":"   ","interval_minutes":1,"repeat_count":1}`,
		`{"action":"create","prompt":"wake me","target_mode":"fork","interval_minutes":1,"repeat_count":1}`,
		`{"action":"create","prompt":"wake me","interval_minutes":1,"repeat_count":1,"extra":true}`,
		`{"action":"create","prompt":"wake me","interval_minutes":1.5,"repeat_count":1}`,
		`{"action":"create","prompt":"wake me","interval_minutes":1,"repeat_count":null,"until":null}`,
	}
	for _, raw := range invalid {
		if _, err := parseCronArguments(raw); err == nil {
			t.Errorf("parseCronArguments(%s) succeeded, want error", raw)
		}
	}
	if _, err := parseCronArguments(`{"action":"create","prompt":"` + strings.Repeat("x", 16001) + `","interval_minutes":1,"repeat_count":1}`); err == nil {
		t.Fatal("oversized prompt accepted")
	}
	if _, err := parseCronArguments(`{"action":"create","prompt":"` + strings.Repeat("x", 16000) + `","interval_minutes":1,"repeat_count":1}`); err != nil {
		t.Fatalf("max length prompt rejected: %v", err)
	}
	if _, err := parseCronArguments(string([]byte{'{', '"', 0xff, '"', ':', '1', '}'})); err == nil {
		t.Fatal("invalid UTF-8 arguments accepted")
	}
}

func TestOptionalPositiveIntValidatesTypesAndBounds(t *testing.T) {
	tooLarge := strconv.FormatUint(uint64(^uint(0)>>1)+1, 10)
	for _, test := range []struct {
		name      string
		args      map[string]any
		want      int
		wantFound bool
		wantError bool
	}{
		{name: "missing", args: map[string]any{}},
		{name: "null", args: map[string]any{"count": nil}},
		{name: "int", args: map[string]any{"count": 3}, want: 3, wantFound: true},
		{name: "json integer", args: map[string]any{"count": json.Number("3")}, want: 3, wantFound: true},
		{name: "json decimal integer", args: map[string]any{"count": json.Number("3.0")}, want: 3, wantFound: true},
		{name: "zero int", args: map[string]any{"count": 0}, wantError: true},
		{name: "fraction", args: map[string]any{"count": json.Number("1.5")}, wantError: true},
		{name: "signed overflow", args: map[string]any{"count": json.Number(tooLarge)}, wantError: true},
		{name: "float overflow", args: map[string]any{"count": json.Number("1e999")}, wantError: true},
		{name: "unsupported type", args: map[string]any{"count": float64(1)}, wantError: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, found, err := optionalPositiveInt(test.args, "count")
			if (err != nil) != test.wantError || got != test.want || found != test.wantFound {
				t.Fatalf("optionalPositiveInt() = %d, %v, %v, want %d, %v, error=%v", got, found, err, test.want, test.wantFound, test.wantError)
			}
		})
	}
}

func TestCronToolIntegerBoundaryPreservesToolFrames(t *testing.T) {
	maxInt := int64(^uint(0) >> 1)
	maxIntText := strconv.FormatInt(maxInt, 10)
	overflowText := strconv.FormatUint(uint64(maxInt)+1, 10)
	for _, test := range []struct {
		name           string
		count          string
		wantServiceHit bool
	}{
		{name: "positive exact limit", count: maxIntText, wantServiceHit: true},
		{name: "signed overflow", count: overflowText},
	} {
		t.Run(test.name, func(t *testing.T) {
			team := cronTestTeam()
			team.Orchestrator.ToolsEnabled = []ToolSpec{{Name: cronToolName}}
			arguments := `{"action":"create","prompt":"wake me","interval_minutes":` + test.count + `,"until":"2030-01-01T10:00:00Z"}`
			provider := newFakeProvider([]providerHandler{
				respondUsage("", 1, 1, ToolCall{ID: "provider-call", Name: cronToolName, Arguments: arguments}),
				respondUsage("done", 1, 1),
			}, nil)
			runtime := newTestRuntime(&fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "model"}}, provider)
			caller := &recordingCronCaller{}
			runtime.SetCronToolCaller(caller)
			buffer := &EventBuffer{}
			if _, err := runtime.ExecuteTurn(context.Background(), cronTestRequest(testUser("start")), buffer); err != nil {
				t.Fatalf("ExecuteTurn() error = %v", err)
			}
			if (len(caller.requests) == 1) != test.wantServiceHit {
				t.Fatalf("service requests = %d, want hit %v", len(caller.requests), test.wantServiceHit)
			}
			starts := eventsOfType(buffer.Events(), EventAgentToolStart)
			completes := eventsOfType(buffer.Events(), EventAgentToolComplete)
			if len(starts) != 1 || len(completes) != 1 || starts[0].Payload["call_id"] != completes[0].Payload["call_id"] || starts[0].Payload["kind"] != ToolKindServer {
				t.Fatalf("cron control frames changed: starts=%+v completes=%+v", starts, completes)
			}
			gotError, ok := completes[0].Payload["is_error"].(bool)
			if !ok || gotError != !test.wantServiceHit {
				t.Fatalf("completion is_error = %v, want %v", completes[0].Payload["is_error"], !test.wantServiceHit)
			}
			if test.wantServiceHit {
				var args map[string]json.RawMessage
				if err := json.Unmarshal(caller.requests[0].Args, &args); err != nil {
					t.Fatalf("decode service args: %v", err)
				}
				if string(args["interval_minutes"]) != maxIntText {
					t.Fatalf("service interval_minutes = %s, want exact %s", args["interval_minutes"], maxIntText)
				}
				startArgs, ok := starts[0].Payload["args"].(map[string]any)
				if !ok || startArgs["interval_minutes"] == nil {
					t.Fatalf("start frame args = %v, want the unchanged tool arguments", starts[0].Payload["args"])
				}
			} else if result, ok := completes[0].Payload["result"].(string); !ok || !strings.Contains(result, "invalid_args") {
				t.Fatalf("overflow result = %v, want invalid_args", completes[0].Payload["result"])
			}
		})
	}
}

func TestRootCronToolIsEnabledOnlyByToolAndPermission(t *testing.T) {
	for _, test := range []struct {
		name      string
		tools     []ToolSpec
		perms     PermissionSet
		visible   bool
		wantError string
	}{
		{name: "enabled by tools", tools: []ToolSpec{{Name: cronToolName}}, visible: true},
		{name: "missing server tool", perms: PermissionSet{cronToolName: true}, wantError: "permission_denied"},
		{name: "explicit deny", tools: []ToolSpec{{Name: cronToolName}}, perms: PermissionSet{cronToolName: false}, wantError: "permission_denied"},
	} {
		t.Run(test.name, func(t *testing.T) {
			team := cronTestTeam()
			team.Orchestrator.ToolsEnabled = test.tools
			team.Orchestrator.Permissions = test.perms
			provider := newFakeProvider([]providerHandler{
				respondUsage("", 1, 1, ToolCall{ID: "provider-call", Name: cronToolName, Arguments: `{"action":"list"}`}),
				respondUsage("done", 1, 1),
			}, nil)
			runtime := newTestRuntime(&fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "model"}}, provider)
			caller := &recordingCronCaller{}
			runtime.SetCronToolCaller(caller)
			buffer := &EventBuffer{}
			if _, err := runtime.ExecuteTurn(context.Background(), cronTestRequest(testUser("start")), buffer); err != nil {
				t.Fatalf("ExecuteTurn() error = %v", err)
			}
			call := provider.ParentCalls()[0]
			visible := false
			for _, tool := range call.tools {
				if tool.Name == cronToolName {
					visible = tool.Kind == ToolKindServer
				}
			}
			if visible != test.visible {
				t.Errorf("cron visible = %v, want %v", visible, test.visible)
			}
			if test.visible && len(caller.requests) != 1 {
				t.Fatalf("cron calls = %d, want 1", len(caller.requests))
			}
			if !test.visible {
				if len(caller.requests) != 0 {
					t.Fatalf("disabled cron call reached service: %+v", caller.requests)
				}
				if !containsToolError(provider.ParentCalls()[1].messages, test.wantError) {
					t.Errorf("forged cron tool did not return %q", test.wantError)
				}
			}
		})
	}
}

func TestCronToolUsesServerContextAndEmitsUsageEvents(t *testing.T) {
	team := cronTestTeam()
	team.Orchestrator.ToolsEnabled = []ToolSpec{{Name: cronToolName}}
	provider := newFakeProvider([]providerHandler{
		respondUsage("", 2, 3, ToolCall{ID: "provider-call", Name: cronToolName, Arguments: `{"action":"create","prompt":"wake me","interval_minutes":15,"until":"2030-01-01T10:00:00Z"}`}),
		respondUsage("done", 2, 1),
	}, nil)
	runtime := newTestRuntime(&fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "model"}}, provider)
	caller := &recordingCronCaller{}
	runtime.SetCronToolCaller(caller)
	buffer := &EventBuffer{}
	if _, err := runtime.ExecuteTurn(context.Background(), cronTestRequest(testUser("start")), buffer); err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if len(caller.requests) != 1 {
		t.Fatalf("CallTool requests = %d, want 1", len(caller.requests))
	}
	request := caller.requests[0]
	if request.ProjectID != cronTestProjectID || request.APIKeyID != cronTestAPIKeyID || request.ClaimToken != cronTestClaimToken || request.Fence != 7 || request.WorkspaceID != cronTestWorkspaceID || request.OriginChatID != cronTestChatID || request.AgentID != cronTestAgentID || !ValidCompletionID(request.TurnID) || !cron.ValidID(request.CallID, "tc") {
		t.Errorf("tool route context = %+v", request)
	}
	if request.CallID == "provider-call" {
		t.Error("server call id reused the provider call id")
	}
	var args map[string]any
	if err := json.Unmarshal(request.Args, &args); err != nil || args["action"] != "create" {
		t.Errorf("serialized args = %s", request.Args)
	}
	starts := eventsOfType(buffer.Events(), EventAgentToolStart)
	completes := eventsOfType(buffer.Events(), EventAgentToolComplete)
	if len(starts) != 1 || len(completes) != 1 {
		t.Fatalf("native tool events start=%d complete=%d", len(starts), len(completes))
	}
	if starts[0].Payload["call_id"] != completes[0].Payload["call_id"] || starts[0].Payload["kind"] != ToolKindServer || completes[0].Payload["is_error"] != false {
		t.Errorf("native tool events mismatch: start=%+v complete=%+v", starts[0].Payload, completes[0].Payload)
	}
	usage, ok := completes[0].Payload["usage"].(map[string]any)
	if !ok || usage["duration_ms"] == nil {
		t.Errorf("complete usage = %v", completes[0].Payload["usage"])
	}
}

func TestCronToolRejectsMissingClaimProvenance(t *testing.T) {
	team := cronTestTeam()
	team.Orchestrator.ToolsEnabled = []ToolSpec{{Name: cronToolName}}
	provider := newFakeProvider([]providerHandler{
		respondUsage("", 1, 1, ToolCall{ID: "provider-call", Name: cronToolName, Arguments: `{"action":"list"}`}),
		respondUsage("done", 1, 1),
	}, nil)
	runtime := newTestRuntime(&fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "model"}}, provider)
	caller := &recordingCronCaller{}
	runtime.SetCronToolCaller(caller)
	request := cronTestRequest(testUser("start"))
	request.Claim = nil
	buffer := &EventBuffer{}
	if _, err := runtime.ExecuteTurn(context.Background(), request, buffer); err != nil {
		t.Fatal(err)
	}
	if len(caller.requests) != 0 {
		t.Fatalf("cron request without a running claim reached the control plane: %+v", caller.requests)
	}
	completed := eventsOfType(buffer.Events(), EventAgentToolComplete)
	if len(completed) != 1 || completed[0].Payload["is_error"] != true || !strings.Contains(completed[0].Payload["result"].(string), "permission_denied") {
		t.Fatalf("missing claim result = %+v", completed)
	}
}

func TestCronToolRejectsInvalidArgumentsWithoutServiceCall(t *testing.T) {
	team := cronTestTeam()
	team.Orchestrator.ToolsEnabled = []ToolSpec{{Name: cronToolName}}
	provider := newFakeProvider([]providerHandler{
		respondUsage("", 1, 1, ToolCall{ID: "provider-call", Name: cronToolName, Arguments: `{"action":"list","extra":true}`}),
		respondUsage("done", 1, 1),
	}, nil)
	runtime := newTestRuntime(&fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "model"}}, provider)
	caller := &recordingCronCaller{}
	runtime.SetCronToolCaller(caller)
	buffer := &EventBuffer{}
	if _, err := runtime.ExecuteTurn(context.Background(), cronTestRequest(testUser("start")), buffer); err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if len(caller.requests) != 0 {
		t.Fatalf("invalid arguments reached service: %+v", caller.requests)
	}
	complete := eventsOfType(buffer.Events(), EventAgentToolComplete)
	if len(complete) != 1 || complete[0].Payload["is_error"] != true || !strings.Contains(complete[0].Payload["result"].(string), "invalid_args") {
		t.Fatalf("invalid argument result = %+v", complete)
	}
}

func TestCronToolIsInheritedBySubagentsOnlyThroughBothCaps(t *testing.T) {
	for _, test := range []struct {
		name           string
		rootEnabled    bool
		childEnabled   bool
		childDenied    bool
		wantChildTool  bool
		wantServiceHit bool
	}{
		{name: "both enabled", rootEnabled: true, childEnabled: true, wantChildTool: true, wantServiceHit: true},
		{name: "parent disabled", childEnabled: true},
		{name: "child disabled", rootEnabled: true},
		{name: "child explicit deny", rootEnabled: true, childEnabled: true, childDenied: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			team := cronTestTeam()
			if test.rootEnabled {
				team.Orchestrator.ToolsEnabled = []ToolSpec{{Name: cronToolName}}
			}
			child := AgentDefinition{ID: "agt_01J5ABCDEFGHJKMNPQRSTVWXYZ", Name: "scheduler", Mode: ModeSubagent}
			if test.childEnabled {
				child.ToolsEnabled = []ToolSpec{{Name: cronToolName}}
			}
			if test.childDenied {
				child.Permissions = PermissionSet{cronToolName: false}
			}
			team.Members = []Member{{Agent: child, Role: "leaf"}}
			provider := newFakeProvider(
				[]providerHandler{
					respondUsage("", 1, 1, ToolCall{ID: "delegate-call", Name: "delegate_task", Arguments: `{"description":"Schedule","prompt":"do it","subagent_type":"scheduler"}`}),
					respondUsage("done", 1, 1),
				},
				[]providerHandler{
					respondUsage("", 1, 1, ToolCall{ID: "provider-cron", Name: cronToolName, Arguments: `{"action":"list"}`}),
					respondUsage("child done", 1, 1),
				},
			)
			runtime := newTestRuntime(&fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "model", RoleSubagent: "model"}}, provider)
			caller := &recordingCronCaller{}
			runtime.SetCronToolCaller(caller)
			if _, err := runtime.ExecuteTurn(context.Background(), cronTestRequest(testUser("start")), &EventBuffer{}); err != nil {
				t.Fatalf("ExecuteTurn() error = %v", err)
			}
			childCalls := provider.ChildCalls()
			visible := false
			for _, tool := range childCalls[0].tools {
				if tool.Name == cronToolName && tool.Kind == ToolKindServer {
					visible = true
				}
			}
			if visible != test.wantChildTool {
				t.Errorf("child cron visible = %v, want %v", visible, test.wantChildTool)
			}
			if (len(caller.requests) == 1) != test.wantServiceHit {
				t.Errorf("service requests = %d, want hit %v", len(caller.requests), test.wantServiceHit)
			}
			if test.wantServiceHit {
				request := caller.requests[0]
				if request.AgentID != child.ID || request.ProjectID != cronTestProjectID || request.APIKeyID != cronTestAPIKeyID || request.ClaimToken != cronTestClaimToken || request.Fence != 7 || request.WorkspaceID != cronTestWorkspaceID || request.OriginChatID != cronTestChatID || !cron.ValidID(request.TurnID, "cmpl") || !cron.ValidID(request.CallID, "tc") {
					t.Errorf("child cron route context = %+v", request)
				}
			}
			if !test.wantServiceHit && !containsToolError(provider.ChildCalls()[1].messages, "permission_denied") {
				t.Error("forged child cron call did not return permission_denied")
			}
		})
	}
}

func TestLegacyClientCronCollisionIsFiltered(t *testing.T) {
	registered := []clienttools.Definition{{Name: cronToolName, Description: "legacy", Parameters: json.RawMessage(`{"type":"object"}`)}}
	definitions, warnings := resolveClientTools([]ToolSpec{{Name: cronToolName}}, registered)
	if len(definitions) != 0 || len(warnings) != 0 {
		t.Fatalf("cron client collision = definitions %+v warnings %+v", definitions, warnings)
	}
	team := cronTestTeam()
	team.Orchestrator.ExternalToolsEnabled = []ToolSpec{{Name: cronToolName}}
	provider := newFakeProvider([]providerHandler{
		respondUsage("", 1, 1, ToolCall{ID: "provider-call", Name: cronToolName, Arguments: `{"action":"list"}`}),
		respondUsage("done", 1, 1),
	}, nil)
	runtime := newTestRuntime(&fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "model"}}, provider)
	runtime.SetClientToolsRegistry(cronToolRegistry{definitions: registered})
	caller := &recordingCronCaller{}
	runtime.SetCronToolCaller(caller)
	buffer := &EventBuffer{}
	if _, err := runtime.ExecuteTurn(context.Background(), cronTestRequest(testUser("start")), buffer); err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	for _, tool := range provider.ParentCalls()[0].tools {
		if tool.Name == cronToolName && tool.Kind == ToolKindClient {
			t.Fatal("legacy cron was exposed as a client tool")
		}
	}
	if len(caller.requests) != 0 || len(eventsOfType(buffer.Events(), EventAgentToolRequest)) != 0 {
		t.Fatal("legacy cron collision reached a client or server registry")
	}
	if !containsToolError(provider.ParentCalls()[1].messages, "permission_denied") {
		t.Fatal("forged cron collision did not fail with permission_denied")
	}
}

func TestLegacyCronCollisionIsFilteredFromSubagentDispatch(t *testing.T) {
	team := cronTestTeam()
	child := AgentDefinition{
		ID: "agt_01J5ABCDEFGHJKMNPQRSTVWXYZ", Name: "scheduler", Mode: ModeSubagent,
		ExternalToolsEnabled: []ToolSpec{{Name: cronToolName}},
	}
	team.Members = []Member{{Agent: child, Role: "leaf"}}
	provider := newFakeProvider(
		[]providerHandler{
			respondUsage("", 1, 1, ToolCall{ID: "delegate-call", Name: "delegate_task", Arguments: `{"description":"Schedule","prompt":"do it","subagent_type":"scheduler"}`}),
			respondUsage("done", 1, 1),
		},
		[]providerHandler{
			respondUsage("", 1, 1, ToolCall{ID: "child-cron", Name: cronToolName, Arguments: `{"action":"list"}`}),
			respondUsage("child done", 1, 1),
		},
	)
	runtime := newTestRuntime(&fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "model", RoleSubagent: "model"}}, provider)
	runtime.SetClientToolsRegistry(cronToolRegistry{definitions: []clienttools.Definition{{Name: cronToolName}}})
	caller := &recordingCronCaller{}
	runtime.SetCronToolCaller(caller)
	buffer := &EventBuffer{}
	if _, err := runtime.ExecuteTurn(context.Background(), cronTestRequest(testUser("start")), buffer); err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	for _, tool := range provider.ChildCalls()[0].tools {
		if tool.Name == cronToolName {
			t.Fatalf("legacy cron collision visible as kind %q", tool.Kind)
		}
	}
	if len(caller.requests) != 0 || len(eventsOfType(buffer.Events(), EventAgentToolRequest)) != 0 || !containsToolError(provider.ChildCalls()[1].messages, "permission_denied") {
		t.Fatal("legacy child cron collision reached a client or server handler")
	}
}

func TestRuntimeRejectsResolvedTeamMismatch(t *testing.T) {
	team := cronTestTeam()
	team.ID = "team_01J5ZYXWVUTSRQPNMKJHGFEDCB"
	provider := newFakeProvider(nil, nil)
	runtime := newTestRuntime(&fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "model"}}, provider)
	request := cronTestRequest(testUser("start"))
	request.TeamID = cronTestTeam().ID
	buffer := &EventBuffer{}
	if _, err := runtime.ExecuteTurn(context.Background(), request, buffer); err == nil {
		t.Fatal("ExecuteTurn succeeded with a mismatched persisted team")
	}
	failed := eventsOfType(buffer.Events(), EventTurnFailed)
	if len(failed) != 1 || failed[0].Payload["code"] != "team_mismatch" {
		t.Fatalf("failure event = %+v", failed)
	}
}

func cronTestTeam() TeamDefinition {
	return TeamDefinition{
		ID:           cronTestTeamID,
		Orchestrator: AgentDefinition{ID: cronTestAgentID, Name: "orchestrator", Mode: ModePrimary},
	}
}

func cronTestRequest(message Message) CompletionRequest {
	return CompletionRequest{
		ProjectID: cronTestProjectID, APIKeyID: cronTestAPIKeyID, WorkspaceID: cronTestWorkspaceID, ChatID: cronTestChatID,
		TeamID: cronTestTeamID, CompletionID: "cmpl_01J5ABCDEFGHJKMNPQRSTVWXYZ", Claim: &completions.Claim{Token: cronTestClaimToken, Fence: 7}, Messages: []Message{message},
	}
}

func containsToolError(messages []Message, code string) bool {
	for _, message := range messages {
		if message.Role == "tool" && strings.Contains(message.Content, code) {
			return true
		}
	}
	return false
}

func TestRootPermissionHelpersDoNotGrantCronFromPermissionsAlone(t *testing.T) {
	agent := AgentDefinition{Permissions: PermissionSet{cronToolName: true}}
	if rootPermissions(agent)[cronToolName] {
		t.Fatal("root cron permission granted without tools_enabled")
	}
	agent.ToolsEnabled = []ToolSpec{{Name: cronToolName}}
	if !rootPermissions(agent)[cronToolName] {
		t.Fatal("root cron permission not granted when enabled")
	}
	agent.Permissions[cronToolName] = false
	if rootPermissions(agent)[cronToolName] {
		t.Fatal("root cron permission ignored explicit deny")
	}
	child := childPermissions(AgentDefinition{ToolsEnabled: []ToolSpec{{Name: cronToolName}}})
	if !child[cronToolName] {
		t.Fatal("child cron permission not granted for enabled tool")
	}
	derived := subagent.DeriveSubagentPermission(subagent.PermissionSet{cronToolName: true}, subagent.PermissionSet(child))
	if !derived.Allowed(cronToolName) {
		t.Fatal("derived child permission stripped cron")
	}
	denied := childPermissions(AgentDefinition{ToolsEnabled: []ToolSpec{{Name: cronToolName}}, Permissions: PermissionSet{cronToolName: false}})
	if denied[cronToolName] {
		t.Fatal("child cron permission ignored explicit deny")
	}
}

type failingCronEventSink struct {
	failType string
	events   []Event
}

func (sink *failingCronEventSink) Emit(_ context.Context, event Event) error {
	if event.Type == sink.failType {
		return errors.New("stream write failed")
	}
	sink.events = append(sink.events, event)
	return nil
}

func TestCronToolStreamFailuresAreReturnedAsToolErrors(t *testing.T) {
	for _, failType := range []string{EventAgentToolStart, EventAgentToolComplete} {
		t.Run(failType, func(t *testing.T) {
			team := cronTestTeam()
			team.Orchestrator.ToolsEnabled = []ToolSpec{{Name: cronToolName}}
			provider := newFakeProvider([]providerHandler{
				respondUsage("", 1, 1, ToolCall{ID: "provider-call", Name: cronToolName, Arguments: `{"action":"list"}`}),
				respondUsage("done", 1, 1),
			}, nil)
			runtime := newTestRuntime(&fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "model"}}, provider)
			runtime.SetCronToolCaller(&recordingCronCaller{})
			sink := &failingCronEventSink{failType: failType}
			if _, err := runtime.ExecuteTurn(context.Background(), cronTestRequest(testUser("start")), sink); err != nil {
				t.Fatalf("ExecuteTurn() error = %v", err)
			}
			if containsToolError(provider.ParentCalls()[1].messages, "stream_error") {
				return
			}
			t.Fatalf("stream failure did not produce a structured tool error: %+v", sink.events)
		})
	}
}

func TestCronToolConfigurationAndRemoteErrorsAreSanitized(t *testing.T) {
	for _, test := range []struct {
		name       string
		caller     *recordingCronCaller
		configured bool
		wantCode   string
	}{
		{name: "missing service", configured: false, wantCode: "configuration_error"},
		{name: "remote status", caller: &recordingCronCaller{err: &cron.Error{Status: 409, Code: "scope_denied"}}, configured: true, wantCode: "scope_denied"},
	} {
		t.Run(test.name, func(t *testing.T) {
			team := cronTestTeam()
			team.Orchestrator.ToolsEnabled = []ToolSpec{{Name: cronToolName}}
			provider := newFakeProvider([]providerHandler{
				respondUsage("", 1, 1, ToolCall{ID: "provider-call", Name: cronToolName, Arguments: `{"action":"list"}`}),
				respondUsage("done", 1, 1),
			}, nil)
			runtime := newTestRuntime(&fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "model"}}, provider)
			if test.configured {
				runtime.SetCronToolCaller(test.caller)
			}
			buffer := &EventBuffer{}
			if _, err := runtime.ExecuteTurn(context.Background(), cronTestRequest(testUser("start")), buffer); err != nil {
				t.Fatalf("ExecuteTurn() error = %v", err)
			}
			complete := eventsOfType(buffer.Events(), EventAgentToolComplete)
			if len(complete) != 1 || !strings.Contains(complete[0].Payload["result"].(string), test.wantCode) {
				t.Fatalf("tool result = %+v, want %s", complete, test.wantCode)
			}
		})
	}
}

func TestCronToolCallerErrorsAreSanitized(t *testing.T) {
	team := cronTestTeam()
	team.Orchestrator.ToolsEnabled = []ToolSpec{{Name: cronToolName}}
	provider := newFakeProvider([]providerHandler{
		respondUsage("", 1, 1, ToolCall{ID: "provider-call", Name: cronToolName, Arguments: `{"action":"list"}`}),
		respondUsage("done", 1, 1),
	}, nil)
	runtime := newTestRuntime(&fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "model"}}, provider)
	caller := &recordingCronCaller{err: errors.New("secret lease body must not escape")}
	runtime.SetCronToolCaller(caller)
	buffer := &EventBuffer{}
	if _, err := runtime.ExecuteTurn(context.Background(), cronTestRequest(testUser("start")), buffer); err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	completed := eventsOfType(buffer.Events(), EventAgentToolComplete)
	if len(completed) != 1 || strings.Contains(completed[0].Payload["result"].(string), "secret lease") || !strings.Contains(completed[0].Payload["result"].(string), "cron_service_error") {
		t.Fatalf("tool error result leaked data or omitted code: %+v", completed)
	}
}

func TestCronCallIDsAreDistinctAcrossParentAndChild(t *testing.T) {
	team := cronTestTeam()
	team.Orchestrator.ToolsEnabled = []ToolSpec{{Name: cronToolName}}
	child := AgentDefinition{
		ID: "agt_01J5ABCDEFGHJKMNPQRSTVWXYZ", Name: "scheduler", Mode: ModeSubagent,
		ToolsEnabled: []ToolSpec{{Name: cronToolName}},
	}
	team.Members = []Member{{Agent: child, Role: "leaf"}}
	provider := newFakeProvider(
		[]providerHandler{
			respondUsage("", 1, 1, ToolCall{ID: "delegate-call", Name: "delegate_task", Arguments: `{"description":"Schedule","prompt":"do it","subagent_type":"scheduler"}`}),
			respondUsage("", 1, 1, ToolCall{ID: "parent-cron", Name: cronToolName, Arguments: `{"action":"list"}`}),
			respondUsage("done", 1, 1),
		},
		[]providerHandler{
			respondUsage("", 1, 1, ToolCall{ID: "child-cron", Name: cronToolName, Arguments: `{"action":"list"}`}),
			respondUsage("child done", 1, 1),
		},
	)
	runtime := newTestRuntime(&fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "model", RoleSubagent: "model"}}, provider)
	caller := &recordingCronCaller{}
	runtime.SetCronToolCaller(caller)
	if _, err := runtime.ExecuteTurn(context.Background(), cronTestRequest(testUser("start")), &EventBuffer{}); err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if len(caller.requests) != 2 {
		t.Fatalf("cron requests = %d, want parent and child calls", len(caller.requests))
	}
	if caller.requests[0].CallID == caller.requests[1].CallID || caller.requests[0].CallID == "parent-cron" || caller.requests[1].CallID == "child-cron" {
		t.Fatalf("cron call ids were not server generated and unique: %q / %q", caller.requests[0].CallID, caller.requests[1].CallID)
	}
}
