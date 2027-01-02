package orchestrator

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
)

func genericClientTurnTeam() TeamDefinition {
	team := testTeam(PermissionSet{})
	team.Orchestrator.Config = map[string]any{ClientTurnContextConfigKey: true}
	for _, name := range []string{"read", "list", "stat", "write", "write_skills", "delete_file", "execute", "calculator", "websearch", "webfetch", "unit_converter", "generate_image", "register_artifact", "cron", "set_chat_title"} {
		team.Orchestrator.Permissions[name] = false
	}
	return team
}

func TestClientTurnContextStrictWireAndProfile(t *testing.T) {
	raw := []byte(`{"system_prompt":"hello","tools":[{"name":"client_one","description":"hi","parameters":{"type":"object"},"timeout_seconds":600}]}`)
	value, err := DecodeClientTurnContext(raw)
	if err != nil || len(value.Digest()) != 64 {
		t.Fatalf("valid context rejected: %v", err)
	}
	equivalent, err := DecodeClientTurnContext([]byte(`{"tools":[{"timeout_seconds":600,"parameters":{"type":"object"},"description":"hi","name":"client_one"}],"system_prompt":"hello"}`))
	if err != nil || equivalent.Digest() != value.Digest() {
		t.Fatal("digest is not canonical")
	}
	for _, invalid := range []string{
		`null`, `{}`, `{"system_prompt":"x","tools":null}`, `{"system_prompt":"x","system_prompt":"y","tools":[]}`,
		`{"System_Prompt":"x","tools":[]}`, `{"system_prompt":"x","tools":[],"extra":false}`,
		`{"system_prompt":"x","tools":[{"name":"set_chat_title","description":"x","parameters":{"type":"object"}}]}`,
		`{"system_prompt":"x","tools":[{"name":"x","description":"x","parameters":{"type":"object","type":"object"}}]}`,
		`{"system_prompt":"x","tools":[{"name":"x","description":"x","parameters":{"type":"string"}}]}`,
		`{"system_prompt":"x","tools":[{"name":"x","description":"x","parameters":{"type":"object"},"timeout_seconds":0}]}`,
		`{"system_prompt":"x","tools":[{"name":"x","description":"x","parameters":{"type":"object"}},{"name":"x","description":"x","parameters":{"type":"object"}}]}`,
	} {
		if _, err := DecodeClientTurnContext([]byte(invalid)); err == nil {
			t.Errorf("accepted invalid context %s", invalid)
		}
	}
	team := genericClientTurnTeam()
	if ValidateClientTurnContext(team, value) != nil || ValidateClientTurnContext(team, nil) == nil || ValidateClientTurnContext(testTeam(nil), value) == nil || ValidateClientTurnContext(testTeam(nil), nil) != nil {
		t.Fatal("profile policy mismatch")
	}
	for _, mutation := range []func(*TeamDefinition){
		func(team *TeamDefinition) { team.Orchestrator.SystemPrompt = "stored" },
		func(team *TeamDefinition) { team.Orchestrator.Config["extra"] = true },
		func(team *TeamDefinition) { team.Orchestrator.Model = "m" },
		func(team *TeamDefinition) { team.Orchestrator.Permissions["read"] = true },
		func(team *TeamDefinition) { delete(team.Orchestrator.Permissions, "read") },
		func(team *TeamDefinition) { team.Orchestrator.ExternalToolsEnabled = []ToolSpec{{Name: "client"}} },
		func(team *TeamDefinition) { team.Members = []Member{member("child", nil)} },
	} {
		other := genericClientTurnTeam()
		mutation(&other)
		if ValidateClientTurnContext(other, value) == nil {
			t.Fatal("unsafe profile accepted")
		}
	}
	defs := value.definitions()
	if len(defs) != 1 || defs[0].Name != "client_one" || defs[0].Timeout != 600*time.Second || string(defs[0].Parameters) != `{"type":"object"}` {
		t.Fatalf("bad definitions: %+v", defs)
	}
}

func TestClientTurnContextEightConcurrentChats(t *testing.T) {
	team := genericClientTurnTeam()
	resolver := &fakeResolver{team: team}
	provider := managedProviderFunc(func(ctx context.Context, model string, messages []Message, tools []Tool) (ProviderResponse, error) {
		if len(messages) < 2 || model != "vendor/model" || len(tools) != 1 || messages[0].Role != "system" {
			return ProviderResponse{}, fmt.Errorf("unexpected provider envelope")
		}
		id := strings.TrimPrefix(messages[0].Content, "prompt_")
		if tools[0].Name != "tool_"+id || tools[0].Kind != ToolKindClient || tools[0].Description != "desc_"+id || messages[1].Content != " \trequest_"+id+" \n" {
			return ProviderResponse{}, fmt.Errorf("cross-chat envelope contamination")
		}
		if len(messages) == 2 {
			return ProviderResponse{Message: AssistantMessage{Role: "assistant", ToolCalls: []ToolCall{{ID: "provider_same_id", Name: tools[0].Name, Arguments: `{}`}}}}, nil
		}
		last := messages[len(messages)-1]
		if last.Role != "tool" || last.ToolCallID != "provider_same_id" || last.Content != "result_"+id {
			return ProviderResponse{}, fmt.Errorf("cross-chat result contamination")
		}
		return ProviderResponse{Message: AssistantMessage{Role: "assistant", Content: "done_" + id}}, nil
	})
	rt := newTestRuntime(resolver, provider)
	type fixture struct {
		buf    *EventBuffer
		broker *clienttools.Broker
		done   chan error
	}
	fx := make([]fixture, 8)
	for i := range fx {
		id := fmt.Sprint(i)
		raw := fmt.Sprintf(`{"system_prompt":"prompt_%s","tools":[{"name":"tool_%s","description":"desc_%s","parameters":{"type":"object"},"timeout_seconds":600}]}`, id, id, id)
		value, err := DecodeClientTurnContext([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		broker := clienttools.NewForegroundBroker(&fakeClientSigner{sig: "signature", kid: "key"}, "cht_"+id, "cmpl_"+id)
		buf := &EventBuffer{}
		fx[i] = fixture{buf: buf, broker: broker, done: make(chan error, 1)}
		req := testRequest("cht_"+id, testUser(" \trequest_"+id+" \n"))
		req.TeamID = team.ID
		req.CompletionID = "cmpl_" + id
		req.ExactModel = true
		req.RequestedModel = "vendor/model"
		req.ClientTools = broker
		req.ClientTurnContext = value
		go func(req CompletionRequest, f fixture) {
			completion, err := rt.ExecuteTurn(context.Background(), req, f.buf)
			if err == nil && completion.Status != StatusSucceeded {
				err = fmt.Errorf("status: %s", completion.Status)
			}
			f.done <- err
		}(req, fx[i])
	}
	ids := make([]string, 8)
	for i, f := range fx {
		event := waitForEvent(t, f.buf, EventAgentToolRequest)
		if event.Payload["tool_name"] != fmt.Sprintf("tool_%d", i) {
			t.Fatal("wrong signed tool")
		}
		ids[i], _ = event.Payload["call_id"].(string)
		if ids[i] == "" || event.Payload["signature"] == nil {
			t.Fatal("missing bound signature")
		}
	}
	for i, f := range fx {
		if err := f.broker.Resolve(ids[(i+1)%8], "wrong", false); err == nil {
			t.Fatal("wrong-chat output accepted")
		}
		if err := f.broker.Resolve(ids[i], fmt.Sprintf("result_%d", i), false); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range fx {
		select {
		case err := <-f.done:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("turn never completed")
		}
		serialized, _ := json.Marshal(f.buf.Events())
		if strings.Contains(string(serialized), "prompt_") {
			t.Fatal("system prompt leaked into events")
		}
	}
}
