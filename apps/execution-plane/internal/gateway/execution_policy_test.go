package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/chat"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/protocol"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
	"github.com/go-chi/chi/v5"
)

type executionPolicyProvider struct {
	mu           sync.Mutex
	parentCalls  int
	childCalls   int
	background   bool
	childStarted chan struct{}
	release      chan struct{}
}

func (p *executionPolicyProvider) Chat(ctx context.Context, model string, _ []orchestrator.Message, tools []orchestrator.Tool) (orchestrator.ProviderResponse, error) {
	parent := false
	for _, tool := range tools {
		if tool.Name == "set_chat_title" {
			parent = true
		}
	}
	p.mu.Lock()
	if parent {
		p.parentCalls++
		n := p.parentCalls
		p.mu.Unlock()
		if n == 1 {
			return orchestrator.ProviderResponse{Model: model, Message: orchestrator.AssistantMessage{Role: "assistant", ToolCalls: []orchestrator.ToolCall{{ID: "delegate", Name: "delegate_task", Arguments: fmt.Sprintf(`{"description":"child work","prompt":"work","subagent_type":"researcher","background":%t}`, p.background)}}}}, nil
		}
		return orchestrator.ProviderResponse{Model: model, Message: orchestrator.AssistantMessage{Role: "assistant", Content: "parent ready"}}, nil
	}
	p.childCalls++
	n := p.childCalls
	p.mu.Unlock()
	if n == 1 {
		close(p.childStarted)
		select {
		case <-p.release:
		case <-ctx.Done():
			return orchestrator.ProviderResponse{}, ctx.Err()
		}
		return orchestrator.ProviderResponse{Model: model, Message: orchestrator.AssistantMessage{Role: "assistant", ToolCalls: []orchestrator.ToolCall{{ID: "child_tool", Name: "send_email", Arguments: `{}`}}}}, nil
	}
	return orchestrator.ProviderResponse{Model: model, Message: orchestrator.AssistantMessage{Role: "assistant", Content: "full child output"}}, nil
}

func executionMessage(a *api, native bool, key string) *httptest.ResponseRecorder {
	request := v3TestRequest(http.MethodPost, "/api/v1/atp/v3/chats/cht_1/messages", strings.NewReader(`{"message":"work"}`))
	request = request.WithContext(auth.WithIdentity(context.Background(), auth.Identity{ProjectID: "prj_test", KeyID: "key_test"}))
	if native {
		request.Header.Set(protocol.ExtensionsHeader, protocol.NativeTasksExtension)
	}
	if key != "" {
		request.Header.Set("Idempotency-Key", key)
	}
	router := chi.NewRouter()
	router.Post("/api/v1/atp/v3/chats/{chat_id}/messages", a.messagesChat)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	return response
}

func waitExecutionPolicy(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("execution policy condition did not complete")
}

func TestMessageNativeTasksOptInPreservesLegacyForegroundAndBackground(t *testing.T) {
	for _, native := range []bool{false, true} {
		for _, background := range []bool{false, true} {
			t.Run(fmt.Sprintf("native=%t/background=%t", native, background), func(t *testing.T) {
				p := &executionPolicyProvider{background: background, childStarted: make(chan struct{}), release: make(chan struct{})}
				team := gwTeam()
				team.Members = []orchestrator.Member{{Agent: orchestrator.AgentDefinition{ID: "researcher", Name: "researcher", Mode: orchestrator.ModeSubagent, ExternalToolsEnabled: []orchestrator.ToolSpec{{Name: "send_email"}}}, Role: "leaf"}}
				resolver := &gwFakeResolver{team: team, model: "model_test"}
				runtime := orchestrator.NewRuntime(resolver, p, subagent.Config{SubagentDepth: 1})
				runtime.SetClientToolsRegistry(&gwToolRegistry{defs: []clienttools.Definition{{Name: "send_email", Description: "test tool", Parameters: json.RawMessage(`{"type":"object"}`), Timeout: time.Minute}}})
				manager := chat.NewManager(runtime, resolver, chat.Config{RequestSigner: gwTestSigner{}})
				defer func() { manager.BeginDrain(); manager.InterruptActiveTurns() }()
				a := &api{mgr: manager, authDB: gwTargetResolver{}}
				response := executionMessage(a, native, "")
				if response.Code != 202 {
					t.Fatalf("message=%d %s", response.Code, response.Body.String())
				}
				if (response.Header().Get(protocol.ExtensionsHeader) == protocol.NativeTasksExtension) != native {
					t.Fatalf("extension acknowledgement=%v", response.Header())
				}
				select {
				case <-p.childStarted:
				case <-time.After(5 * time.Second):
					t.Fatal("child did not start")
				}
				c, _ := manager.Get("cht_1")
				origin := c.TurnID()
				detached := native && background
				if detached {
					waitForGatewayEvent(t, manager, orchestrator.EventTurnCompleted)
					if next := executionMessage(a, native, ""); next.Code != 202 {
						t.Fatalf("new request blocked by detached child: %d %s", next.Code, next.Body.String())
					}
				} else {
					if !c.TurnInProgress() {
						t.Fatal("legacy or foreground parent ended before child")
					}
					if next := executionMessage(a, native, ""); next.Code != 409 {
						t.Fatalf("active foreground accepted new request: %d", next.Code)
					}
				}
				close(p.release)
				var toolRequest orchestrator.Event
				waitExecutionPolicy(t, func() bool {
					for _, event := range c.Replay(0) {
						if detached && event.Type == "task.event" && event.Payload["event_type"] == orchestrator.EventAgentToolRequest {
							toolRequest = event
							return true
						}
						if !detached && event.Type == orchestrator.EventAgentToolRequest {
							toolRequest = event
							return true
						}
					}
					return false
				})
				payload := toolRequest.Payload
				if detached {
					payload, _ = payload["event_payload"].(map[string]any)
					if toolRequest.TurnID != nil {
						t.Fatal("detached request bound to old turn")
					}
				} else {
					if toolRequest.TurnID == nil || *toolRequest.TurnID != origin {
						t.Fatalf("legacy tool request lost original turn: %+v", toolRequest)
					}
				}
				callID, _ := payload["call_id"].(string)
				body, _ := json.Marshal(map[string]any{"call_id": callID, "output": "tool output", "is_error": false})
				result := serveToolOutput(t, a, toolOutputRequest(t, "cht_1", string(body)))
				if result.Code != http.StatusNoContent {
					t.Fatalf("tool output=%d %s", result.Code, result.Body.String())
				}
				if detached {
					waitForGatewayEvent(t, manager, "task.completed")
				}
				waitExecutionPolicy(t, func() bool { return !c.TurnInProgress() })
				if !detached {
					for _, event := range c.Replay(0) {
						if strings.HasPrefix(event.Type, "task.") || strings.HasPrefix(event.Type, "chat.delivery.") {
							t.Fatalf("native event escaped legacy execution: %+v", event)
						}
					}
				}
			})
		}
	}
}

func TestMessageNativeTasksPreparedReplayRequiresSameExecutionPolicy(t *testing.T) {
	for _, storedNative := range []bool{false, true} {
		for _, requestedNative := range []bool{false, true} {
			t.Run(fmt.Sprintf("stored=%t/requested=%t", storedNative, requestedNative), func(t *testing.T) {
				a, manager, _ := newToolAPI(t, time.Hour)
				a.messageInputs = attachmentPrepareFunc(func(_ context.Context, request attachments.Request) (attachments.Prepared, error) {
					if request.NativeTasks != requestedNative {
						t.Fatalf("mode not passed to preparation: %+v", request)
					}
					return attachments.Prepared{ProjectID: "prj_test", APIKeyID: "key_test", NativeTasks: storedNative, InputID: "prepared", TurnID: "cmpl_prepared", Accepted: true}, nil
				})
				response := executionMessage(a, requestedNative, "stable")
				expected := 202
				if storedNative != requestedNative {
					expected = 409
				}
				if response.Code != expected {
					t.Fatalf("prepared replay=%d %s", response.Code, response.Body.String())
				}
				if expected == 409 && !strings.Contains(response.Body.String(), "idempotency_conflict") {
					t.Fatal(response.Body.String())
				}
				c, _ := manager.Get("cht_1")
				if c.TurnInProgress() {
					t.Fatal("prepared replay started new inference")
				}
			})
		}
	}
}
