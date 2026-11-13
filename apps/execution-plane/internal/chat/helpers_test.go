package chat

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
)

const (
	testProjectID = "prj_01ARZ3NDEKTSV4RRFFQ69G5FAV"
	testAPIKeyID  = "key_01ARZ3NDEKTSV4RRFFQ69G5FAV"
	testWSPID     = "wsp_1"
	testChatID    = "cht_1"
	testTeamID    = "team_test"
	testModel     = "model_test"
)

// fakeProvider is a scripted orchestrator.Provider for chat tests: it either
// returns the canned response immediately or blocks until released or ctx
// cancelled (for the cancellation test).
type fakeProvider struct {
	mu       sync.Mutex
	calls    int
	messages [][]orchestrator.Message
	resp     orchestrator.ProviderResponse
	err      error
	block    bool
	called   chan struct{}
	release  chan struct{}
}

func testAuthContext() context.Context {
	return testAuthContextForKey(testAPIKeyID)
}

func testAuthContextForKey(keyID string) context.Context {
	return auth.WithIdentity(context.Background(), auth.Identity{ProjectID: testProjectID, KeyID: keyID})
}

func newOKProvider() *fakeProvider {
	return &fakeProvider{
		resp: orchestrator.ProviderResponse{
			Message:          orchestrator.AssistantMessage{Role: "assistant", Content: "ok"},
			PromptTokens:     5,
			CostPresent:      true,
			CompletionTokens: 3,
			Model:            testModel,
		},
		called:  make(chan struct{}, 1),
		release: make(chan struct{}),
	}
}

func newBlockingProvider() *fakeProvider {
	p := newOKProvider()
	p.block = true
	return p
}

func (f *fakeProvider) Chat(ctx context.Context, model string, messages []orchestrator.Message, tools []orchestrator.Tool) (orchestrator.ProviderResponse, error) {
	f.mu.Lock()
	f.calls++
	f.messages = append(f.messages, cloneMessages(messages))
	f.mu.Unlock()
	select {
	case f.called <- struct{}{}:
	default:
	}
	if f.block {
		select {
		case <-ctx.Done():
			return orchestrator.ProviderResponse{}, ctx.Err()
		case <-f.release:
			return f.resp, f.err
		}
	}
	return f.resp, f.err
}

func (f *fakeProvider) CallCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func (f *fakeProvider) RecordedMessages() [][]orchestrator.Message {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([][]orchestrator.Message, len(f.messages))
	for i, messages := range f.messages {
		out[i] = cloneMessages(messages)
	}
	return out
}

// waitForCall blocks until at least n provider calls happened or the test
// times out.
func waitForCall(t *testing.T, p *fakeProvider, n int) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if p.CallCount() >= n {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("provider call count = %d, want >= %d", p.CallCount(), n)
}

// fakeResolver is a scripted orchestrator.TeamResolver for chat tests.
type fakeResolver struct {
	team          orchestrator.TeamDefinition
	model         string
	teamErr       error
	contextWindow int
}

func (r *fakeResolver) ResolveTeam(context.Context, string, string, string) (orchestrator.TeamDefinition, error) {
	return r.team, r.teamErr
}

func (r *fakeResolver) ResolveOrchestratorModel(context.Context, string, orchestrator.AgentDefinition) (string, error) {
	return r.model, nil
}

func (r *fakeResolver) ResolveMemberModel(context.Context, orchestrator.AgentDefinition, string) (string, error) {
	return r.model, nil
}

func (r *fakeResolver) ModelContextWindow(context.Context, string) (int, error) {
	if r.contextWindow > 0 {
		return r.contextWindow, nil
	}
	return 128000, nil
}

func (r *fakeResolver) ModelInputModalities(context.Context, string) ([]string, error) {
	return []string{"text", "file", "image", "audio", "video"}, nil
}

func testTeam() orchestrator.TeamDefinition {
	return orchestrator.TeamDefinition{
		ID:   testTeamID,
		Name: "Test team",
		Orchestrator: orchestrator.AgentDefinition{
			ID:   "agt_o",
			Name: "orchestrator",
			Mode: orchestrator.ModePrimary,
		},
	}
}

// newTestManager wires a Manager on a fake resolver and the given provider.
func newTestManager(t *testing.T, p orchestrator.Provider, cfg Config) (*Manager, *fakeResolver) {
	t.Helper()
	resolver := &fakeResolver{team: testTeam(), model: testModel}
	rt := orchestrator.NewRuntime(resolver, p, subagent.Config{SubagentDepth: 1})
	mgr := NewManager(rt, resolver, cfg)
	return mgr, resolver
}

// getTestChat resolves and creates the canonical test chat once.
func getTestChat(t *testing.T, mgr *Manager) *Chat {
	t.Helper()
	c, err := mgr.GetOrCreate(context.Background(), testProjectID, testWSPID, testChatID)
	if err != nil {
		t.Fatalf("GetOrCreate() error = %v", err)
	}
	return c
}

// waitForEventType polls Replay until an event of typ appears.
func waitForEventType(t *testing.T, c *Chat, typ string) orchestrator.Event {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		for _, e := range c.Replay(0) {
			if e.Type == typ {
				return e
			}
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("event %q never appeared in the chat buffer", typ)
	return orchestrator.Event{}
}

func (c *Chat) appendTestEvent(e orchestrator.Event) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.appendEventLocked(e, c.currentTurnID)
}

// messagesEqual compares two orchestrator messages field by field
// (Message now carries slices, so == is unavailable).
func messagesEqual(a, b orchestrator.Message) bool {
	if a.Role != b.Role || a.Content != b.Content || a.Compact != b.Compact || a.Attachment != b.Attachment || a.ToolCallID != b.ToolCallID {
		return false
	}
	if len(a.ToolCalls) != len(b.ToolCalls) || len(a.Files) != len(b.Files) {
		return false
	}
	for i := range a.ToolCalls {
		if a.ToolCalls[i] != b.ToolCalls[i] {
			return false
		}
	}
	for i := range a.Files {
		if a.Files[i] != b.Files[i] {
			return false
		}
	}
	return true
}
