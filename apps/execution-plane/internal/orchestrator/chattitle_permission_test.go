package orchestrator

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
)

func TestChatTitlePermissionBooleanAndRole(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		json string
		mode string
		want bool
	}{
		{"omitted", `{}`, ModePrimary, true},
		{"enabled", `{"set_chat_title":true}`, ModePrimary, true},
		{"disabled", `{"set_chat_title":false}`, ModePrimary, false},
		{"legacy null", `{"set_chat_title":null}`, ModePrimary, true},
		{"legacy string", `{"set_chat_title":"false"}`, ModePrimary, true},
		{"legacy zero", `{"set_chat_title":0}`, ModePrimary, true},
		{"child", `{"set_chat_title":true}`, ModeSubagent, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := chatTitleEnabled(AgentDefinition{Mode: tc.mode, Permissions: parsePermissions([]byte(tc.json))}); got != tc.want {
				t.Fatalf("title permission = %v, want %v", got, tc.want)
			}
		})
	}
	for _, members := range [][]string{nil, {"researcher"}} {
		def := AgentDefinition{Mode: ModePrimary, Permissions: PermissionSet{setChatTitleToolName: false}}
		prompt := OrchestratorPrompt(def, members)
		if strings.Contains(prompt, setChatTitleToolName) || strings.Contains(prompt, "first-turn title is automatic") {
			t.Fatalf("disabled title guidance in built-in prompt: %q", prompt)
		}
		if len(members) == 0 && strings.Contains(prompt, "Tool:\n") {
			t.Fatalf("disabled no-child prompt retains empty tool heading: %q", prompt)
		}
		if len(members) > 0 && !strings.Contains(prompt, "delegate_task") {
			t.Fatal("title opt-out removed unrelated delegation guidance")
		}
		def.SystemPrompt = "Unmodified custom prompt"
		if got := OrchestratorPrompt(def, members); got != def.SystemPrompt {
			t.Fatalf("custom prompt changed: %q", got)
		}
	}
}

func TestExecuteTurnTitlePermissionDisablesGenerationAndHallucinatedRename(t *testing.T) {
	t.Parallel()
	for _, title := range []string{"", "pi-session-id"} {
		t.Run(title+"-title", func(t *testing.T) {
			store := &fakeTitleStore{title: title, getErr: errors.New("must not read title"), setErr: errors.New("must not write title")}
			team := testTeam(PermissionSet{setChatTitleToolName: false})
			team.Orchestrator.ExternalToolsEnabled = []ToolSpec{{Name: setChatTitleToolName}, {Name: "send_email"}}
			resolver := &fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "orch-model"}}
			provider := newFakeProvider([]providerHandler{
				respondUsage("", 10, 20, setTitleCall("call_title", "Unauthorized rename")),
				respondUsage("Fatto", 7, 8),
			}, nil)
			provider.titleHandlers = []providerHandler{respondUsage("Must not run", 1, 1)}
			rt := NewRuntime(resolver, provider, subagent.Config{SubagentDepth: 1})
			rt.SetChatTitleStore(store)
			rt.SetClientToolsRegistry(&fakeClientToolsRegistry{defs: []clienttools.Definition{
				clientToolDef(setChatTitleToolName, time.Minute), clientToolDef("send_email", time.Minute),
			}})
			buf := &EventBuffer{}
			completion, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("Rinomina")), buf)
			if err != nil || completion.Status != StatusSucceeded {
				t.Fatalf("turn completion=%+v err=%v", completion, err)
			}
			if store.getCount() != 0 || len(store.setCalls()) != 0 || store.current() != title || len(provider.TitleCalls()) != 0 {
				t.Fatal("disabled title still read, generated, or mutated")
			}
			if completion.Usage.PromptTokens != 17 || completion.Usage.CompletionTokens != 28 || completion.Usage.ToolCalls != 0 {
				t.Fatalf("usage includes disabled title work: %+v", completion.Usage)
			}
			for _, typ := range []string{EventChatTitleUpdated, EventAgentToolStart, EventAgentToolComplete, EventAgentToolRequest} {
				if n := len(eventsOfType(buf.Events(), typ)); n != 0 {
					t.Fatalf("disabled title emitted %s: %d", typ, n)
				}
			}
			calls := provider.ParentCalls()
			if len(calls) != 2 {
				t.Fatalf("parent calls %d, want ordinary inference and follow-up only", len(calls))
			}
			for _, call := range calls {
				if slices.Contains(toolNames(call.tools), setChatTitleToolName) || !slices.Contains(toolNames(call.tools), "send_email") {
					t.Fatalf("wrong model tool list: %v", toolNames(call.tools))
				}
				if strings.Contains(firstSystem(call), setChatTitleToolName) {
					t.Fatal("disabled built-in title guidance still present")
				}
			}
			results := toolMessages(calls[1])
			if len(results) != 1 || results[0].ToolCallID != "call_title" || !strings.Contains(results[0].Content, "permission_denied") {
				t.Fatalf("hallucinated tool result = %+v, want structured permission denial", results)
			}
			content, isErr := rt.runSetChatTitle(&turnState{team: team}, map[string]any{"title": "Direct attempt"})
			if !isErr || !strings.Contains(content, "permission_denied") || len(store.setCalls()) != 0 {
				t.Fatalf("direct title dispatch bypass = %s/%v", content, isErr)
			}
		})
	}
}

func TestClientInferenceTitlePermissionDisablesDeterministicFallback(t *testing.T) {
	t.Parallel()
	for _, enabled := range []bool{false, true} {
		team := planRootTeam()
		team.Orchestrator.Permissions[setChatTitleToolName] = enabled
		store := &fakeTitleStore{}
		project := newFakeProvider(nil, nil)
		device := newPlanStreamProvider([]providerHandler{respondUsage("device answer", 10, 5)}, nil)
		rt := newClientInferenceRuntime(team, project)
		rt.SetChatTitleStore(store)
		req := testRequest("cht_plan_title_permission", testUser("fallback title"))
		req.ClientInference = &ClientInference{Source: ClientInferenceSourcePlan, Model: "device/root-plan", Provider: device}
		buf := &EventBuffer{}
		completion, err := rt.ExecuteTurn(context.Background(), req, buf)
		if err != nil || completion.Status != StatusSucceeded || project.CallCount() != 0 || device.CallCount() != 1 {
			t.Fatalf("enabled=%v completion=%+v err=%v project=%d device=%d", enabled, completion, err, project.CallCount(), device.CallCount())
		}
		if got := slices.Contains(toolNames(device.Calls()[0].tools), setChatTitleToolName); got != enabled {
			t.Fatalf("enabled=%v exposed=%v", enabled, got)
		}
		if enabled {
			if store.current() != "fallback title" || len(store.setCalls()) != 1 || len(eventsOfType(buf.Events(), EventChatTitleUpdated)) != 1 {
				t.Fatal("explicit true did not retain relay deterministic title")
			}
		} else if store.current() != "" || store.getCount() != 0 || len(store.setCalls()) != 0 || len(eventsOfType(buf.Events(), EventChatTitleUpdated)) != 0 {
			t.Fatal("explicit false generated relay title")
		}
	}
}
