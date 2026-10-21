package chat

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
)

// chatTestSigner is a stub clienttools.RequestSigner for chat tests.
type chatTestSigner struct{}

func (chatTestSigner) Sign(context.Context, []byte) (string, string, error) { return "sig", "kid", nil }

// chatFakeRegistry is a stub clienttools.Registry for chat tests.
type chatFakeRegistry struct {
	defs []clienttools.Definition
}

func (r *chatFakeRegistry) ForProject(context.Context, string) ([]clienttools.Definition, error) {
	return r.defs, nil
}

// toolCallResponse builds a provider response carrying one tool call.
func toolCallResponse(id, name, args string) orchestrator.ProviderResponse {
	return orchestrator.ProviderResponse{
		Message: orchestrator.AssistantMessage{
			Role:      "assistant",
			ToolCalls: []orchestrator.ToolCall{{ID: id, Name: name, Arguments: args}},
		},
		PromptTokens:     5,
		CompletionTokens: 3,
		Model:            testModel,
	}
}

// textResponse builds a provider response with final text.
func textResponse(text string) orchestrator.ProviderResponse {
	return orchestrator.ProviderResponse{
		Message:          orchestrator.AssistantMessage{Role: "assistant", Content: text},
		PromptTokens:     5,
		CompletionTokens: 3,
		Model:            testModel,
	}
}

// managerWithClientTools wires a Manager whose runtime sees the given client
// tools and whose chat broker signs with the stub signer.
func managerWithClientTools(t *testing.T, p orchestrator.Provider, defs []clienttools.Definition) *Manager {
	t.Helper()
	team := testTeam()
	team.Orchestrator.ExternalToolsEnabled = []orchestrator.ToolSpec{{Name: "send_email"}}
	resolver := &fakeResolver{team: team, model: testModel}
	rt := orchestrator.NewRuntime(resolver, p, subagent.Config{SubagentDepth: 1})
	rt.SetClientToolsRegistry(&chatFakeRegistry{defs: defs})
	mgr := NewManager(rt, resolver, Config{RequestSigner: chatTestSigner{}})
	return mgr
}

func sendEmailDef(timeout time.Duration) clienttools.Definition {
	return clienttools.Definition{
		Name:        "send_email",
		Description: "Send an email",
		Parameters:  json.RawMessage(`{"type":"object","properties":{"to":{"type":"string"}}}`),
		Timeout:     timeout,
	}
}

// TestChatResolveClientTool covers the chat-level tool-output flow: the
// pending call is resolved through the chat (idempotency sentinels mapped to
// the gateway errors) and the broker is reset at the terminal, so a resolve
// after the turn ends answers not found.
func TestChatResolveClientTool(t *testing.T) {
	provider := &holdProvider{
		first:   toolCallResponse("call_1", "send_email", `{"to":"a@b.c"}`),
		second:  textResponse("ok"),
		release: make(chan struct{}),
	}
	var releaseOnce sync.Once
	releaseProvider := func() {
		releaseOnce.Do(func() { close(provider.release) })
	}
	t.Cleanup(releaseProvider)
	mgr := managerWithClientTools(t, provider, []clienttools.Definition{sendEmailDef(time.Hour)})
	c := getTestChat(t, mgr)

	if err := c.StartTurn(testAuthContext(), "invia una email"); err != nil {
		t.Fatalf("StartTurn() error = %v", err)
	}
	req := waitForEventType(t, c, orchestrator.EventAgentToolRequest)
	callID, _ := req.Payload["call_id"].(string)
	if !strings.HasPrefix(callID, "tc_") {
		t.Fatalf("request call_id = %q, want tc_ prefix", callID)
	}

	// Unknown call_id maps to the 404 sentinel.
	if err := c.ResolveClientTool("tc_unknown", "o", false, "key_actor"); !errors.Is(err, ErrClientToolNotFound) {
		t.Errorf("ResolveClientTool(unknown) error = %v, want ErrClientToolNotFound", err)
	}
	// First resolve succeeds and resumes the branch.
	if err := c.ResolveClientTool(callID, `{"sent":true}`, false, "key_actor"); err != nil {
		t.Fatalf("ResolveClientTool() error = %v", err)
	}
	result := waitForEventType(t, c, orchestrator.EventAgentToolResult)
	if result.ActorAPIKeyID != "key_actor" || result.APIKeyID != testAPIKeyID {
		t.Errorf("tool result turn/actor keys = %q/%q, want %q/key_actor", result.APIKeyID, result.ActorAPIKeyID, testAPIKeyID)
	}
	// Duplicate maps to the 409 tool_already_resolved sentinel.
	if err := c.ResolveClientTool(callID, "again", false, "key_actor"); !errors.Is(err, ErrClientToolAlreadyResolved) {
		t.Errorf("ResolveClientTool(duplicate) error = %v, want ErrClientToolAlreadyResolved", err)
	}

	releaseProvider()
	waitForEventType(t, c, orchestrator.EventTurnCompleted)
	// After the terminal the broker is reset: the same call_id answers 404.
	if err := c.ResolveClientTool(callID, "late", false, "key_actor"); !errors.Is(err, ErrClientToolNotFound) {
		t.Errorf("ResolveClientTool(after terminal) error = %v, want ErrClientToolNotFound", err)
	}
}

// holdProvider serves the first Chat response and then blocks on release for
// the second, keeping the turn alive while the test inspects the broker.
type holdProvider struct {
	mu      sync.Mutex
	calls   int
	first   orchestrator.ProviderResponse
	second  orchestrator.ProviderResponse
	release chan struct{}
}

func (p *holdProvider) Chat(ctx context.Context, _ string, _ []orchestrator.Message, _ []orchestrator.Tool) (orchestrator.ProviderResponse, error) {
	p.mu.Lock()
	first := p.calls == 0
	p.calls++
	p.mu.Unlock()
	if first {
		return p.first, nil
	}
	select {
	case <-p.release:
		return p.second, nil
	case <-ctx.Done():
		return orchestrator.ProviderResponse{}, ctx.Err()
	}
}

// TestChatClientToolTimeout covers the caller-side deadline at chat level:
// the broker auto-resolves with the tool_timeout result and the entry
// becomes a timed-out tombstone answering ErrClientToolTimedOut while the
// turn is still alive.
func TestChatClientToolTimeout(t *testing.T) {
	provider := &holdProvider{
		first:   toolCallResponse("call_1", "send_email", `{}`),
		second:  textResponse("ok"),
		release: make(chan struct{}),
	}
	mgr := managerWithClientTools(t, provider, []clienttools.Definition{sendEmailDef(40 * time.Millisecond)})
	c := getTestChat(t, mgr)

	if err := c.StartTurn(testAuthContext(), "invia"); err != nil {
		t.Fatalf("StartTurn() error = %v", err)
	}
	req := waitForEventType(t, c, orchestrator.EventAgentToolRequest)
	callID, _ := req.Payload["call_id"].(string)

	// The timeout result arrives without any tool-output while the turn is
	// still alive (the parent is blocked on the second provider call).
	res := waitForEventType(t, c, orchestrator.EventAgentToolResult)
	if res.Payload["is_error"] != true {
		t.Errorf("timeout result is_error = %v, want true", res.Payload["is_error"])
	}
	if out, _ := res.Payload["output"].(string); !strings.Contains(out, "tool_timeout") {
		t.Errorf("timeout result output = %v, want tool_timeout payload", res.Payload["output"])
	}
	// The tombstone maps to the 409 tool_timed_out sentinel.
	if err := c.ResolveClientTool(callID, "late", false, "key_actor"); !errors.Is(err, ErrClientToolTimedOut) {
		t.Errorf("ResolveClientTool(after timeout) error = %v, want ErrClientToolTimedOut", err)
	}

	close(provider.release)
	waitForEventType(t, c, orchestrator.EventTurnCompleted)
	// After the terminal the broker is reset: the call_id answers 404.
	if err := c.ResolveClientTool(callID, "late", false, "key_actor"); !errors.Is(err, ErrClientToolNotFound) {
		t.Errorf("ResolveClientTool(after terminal) error = %v, want ErrClientToolNotFound", err)
	}
}
