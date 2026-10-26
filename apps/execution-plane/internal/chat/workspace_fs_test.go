package chat

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/fakesystem"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
)

// scriptedProvider serves orchestrator calls (offered the delegate_task
// tool) and subagent child calls (knowledge tools) from separate FIFO queues
// of canned responses, so a child goroutine never races the parent turn for a
// scripted response.
type scriptedProvider struct {
	mu     sync.Mutex
	parent []orchestrator.ProviderResponse
	child  []orchestrator.ProviderResponse
}

func (p *scriptedProvider) Chat(_ context.Context, _ string, _ []orchestrator.Message, tools []orchestrator.Tool) (orchestrator.ProviderResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	isParent := false
	for _, t := range tools {
		if t.Name == "delegate_task" {
			isParent = true
			break
		}
	}
	queue := &p.child
	if isParent {
		queue = &p.parent
	}
	if len(*queue) == 0 {
		return orchestrator.ProviderResponse{}, errors.New("scripted provider: no scripted response")
	}
	resp := (*queue)[0]
	*queue = (*queue)[1:]
	return resp, nil
}

// TestManagerGetOrCreateCreatesWorkspaceFS verifies that GetOrCreate creates
// one workspace-scoped fake filesystem adapter per chat and that chats of
// different workspaces never share the same instance.
func TestManagerGetOrCreateCreatesWorkspaceFS(t *testing.T) {
	t.Parallel()

	cfg := DefaultConfig()
	cfg.FSCfg = fakesystem.Config{} // empty APIURL: in-memory adapter
	mgr, _ := newTestManager(t, newOKProvider(), cfg)

	cA, err := mgr.GetOrCreate(context.Background(), testProjectID, "ws_alpha", "cht_alpha")
	if err != nil {
		t.Fatalf("GetOrCreate(ws_alpha) error = %v", err)
	}
	fsA, ok := cA.fs.(*fakesystem.Memory)
	if !ok {
		t.Fatalf("chat fs = %T, want *fakesystem.Memory", cA.fs)
	}
	if fsA.WorkspaceID() != "ws_alpha" {
		t.Errorf("chat fs WorkspaceID() = %q, want ws_alpha", fsA.WorkspaceID())
	}

	cB, err := mgr.GetOrCreate(context.Background(), testProjectID, "ws_beta", "cht_beta")
	if err != nil {
		t.Fatalf("GetOrCreate(ws_beta) error = %v", err)
	}
	fsB, ok := cB.fs.(*fakesystem.Memory)
	if !ok {
		t.Fatalf("chat fs = %T, want *fakesystem.Memory", cB.fs)
	}
	if fsB.WorkspaceID() != "ws_beta" {
		t.Errorf("chat fs WorkspaceID() = %q, want ws_beta", fsB.WorkspaceID())
	}
	if fsA == fsB {
		t.Error("two workspaces share the same fake filesystem instance")
	}
}

// TestNewWorkspaceFSSelectsAdapter verifies newWorkspaceFS picks the Remote
// adapter when an api url is configured and the in-memory adapter otherwise,
// always scoped to the workspace id.
func TestNewWorkspaceFSSelectsAdapter(t *testing.T) {
	t.Parallel()

	memMgr := &Manager{cfg: Config{FSCfg: fakesystem.Config{}}}
	if got, ok := memMgr.newWorkspaceFS(testProjectID, "ws_mem").(*fakesystem.Memory); !ok {
		t.Errorf("empty APIURL: got %T, want *fakesystem.Memory", got)
	} else if got.WorkspaceID() != "ws_mem" {
		t.Errorf("in-memory adapter WorkspaceID() = %q, want ws_mem", got.WorkspaceID())
	}

	remMgr := &Manager{cfg: Config{FSCfg: fakesystem.Config{APIURL: "http://vfs.invalid", HTTPTimeout: time.Second}}}
	got, ok := remMgr.newWorkspaceFS(testProjectID, "ws_rem").(*fakesystem.Remote)
	if !ok {
		t.Fatalf("configured APIURL: got %T, want *fakesystem.Remote", got)
	}
	if got.WorkspaceID() != "ws_rem" {
		t.Errorf("remote adapter WorkspaceID() = %q, want ws_rem", got.WorkspaceID())
	}
}

// TestChatStartTurnPassesWorkspaceFS drives a full turn through Chat.StartTurn
// where the subagent reads /MEMORY.md with the read tool. The runtime has no
// adapter installed, so the read can only succeed if StartTurn hands the
// chat-scoped fake filesystem to the CompletionRequest: the tool result must
// contain the file seeded on the chat adapter.
func TestChatStartTurnPassesWorkspaceFS(t *testing.T) {
	t.Parallel()

	const wsID = "ws_turnchat"
	team := orchestrator.TeamDefinition{
		ID:   testTeamID,
		Name: "Test team",
		Orchestrator: orchestrator.AgentDefinition{
			ID:          "agt_o",
			Name:        "orchestrator",
			Mode:        orchestrator.ModePrimary,
			Permissions: orchestrator.PermissionSet{"read": true},
		},
		Members: []orchestrator.Member{{
			Agent: orchestrator.AgentDefinition{
				ID:          "agt_researcher",
				Name:        "researcher",
				Mode:        orchestrator.ModeSubagent,
				Permissions: orchestrator.PermissionSet{"read": true},
			},
			Position: 0,
			Role:     "leaf",
		}},
	}
	provider := &scriptedProvider{
		parent: []orchestrator.ProviderResponse{
			{Message: orchestrator.AssistantMessage{Role: "assistant", ToolCalls: []orchestrator.ToolCall{{
				ID: "call_1", Name: "delegate_task",
				Arguments: `{"description":"Leggi la memoria","prompt":"Leggi la memoria","subagent_type":"researcher"}`,
			}}}},
			{Message: orchestrator.AssistantMessage{Role: "assistant", Content: "Fatto."}},
		},
		child: []orchestrator.ProviderResponse{
			{Message: orchestrator.AssistantMessage{Role: "assistant", ToolCalls: []orchestrator.ToolCall{{
				ID: "tc_1", Name: "read", Arguments: `{"path":"/MEMORY.md"}`,
			}}}},
			{Message: orchestrator.AssistantMessage{Role: "assistant", Content: "Ho letto la memoria."}},
		},
	}

	cfg := DefaultConfig()
	cfg.FSCfg = fakesystem.Config{} // empty APIURL: in-memory adapter
	mgr, resolver := newTestManager(t, provider, cfg)
	if mgr.rt.Filesystem() != nil {
		t.Fatal("test runtime must have no adapter installed, so only the request wiring can serve the read")
	}
	resolver.team = team

	c, err := mgr.GetOrCreate(context.Background(), testProjectID, wsID, testChatID)
	if err != nil {
		t.Fatalf("GetOrCreate() error = %v", err)
	}
	mem, ok := c.fs.(*fakesystem.Memory)
	if !ok {
		t.Fatalf("chat fs = %T, want *fakesystem.Memory", c.fs)
	}
	if err := mem.Preseed(map[string][]byte{"/MEMORY.md": []byte("ws2e-seeded-memory")}); err != nil {
		t.Fatalf("preseed: %v", err)
	}

	if err := c.StartTurn(testAuthContext(), "Vai"); err != nil {
		t.Fatalf("StartTurn() error = %v", err)
	}
	waitForEventType(t, c, orchestrator.EventTurnCompleted)

	completes := 0
	for _, e := range c.Replay(0) {
		if e.Type != orchestrator.EventAgentToolComplete {
			continue
		}
		completes++
		if e.Payload["is_error"] != false {
			t.Errorf("agent.tool.complete is_error = %v, want false", e.Payload["is_error"])
		}
		if result, _ := e.Payload["result"].(string); !strings.Contains(result, "ws2e-seeded-memory") {
			t.Errorf("agent.tool.complete result = %q, want it to contain the workspace fs content", result)
		}
	}
	if completes != 1 {
		t.Fatalf("agent.tool.complete count = %d, want 1", completes)
	}
}
