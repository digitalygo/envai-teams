package chat

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/completions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
)

const displayNameFixture = "Alice Smith"
const displayNamePlaceholder = "[FULLNAME_1]"
const displayNameChunks = 1024

type repeatedDisplayNameAnalyzer struct {
	childReturned  *atomic.Bool
	timeoutOnce    atomic.Bool
	nameCalls      atomic.Int64
	postChildCalls atomic.Int64
}

func (a *repeatedDisplayNameAnalyzer) Analyze(ctx context.Context, text string, dictionary map[string]string) (string, map[string]string, error) {
	if err := ctx.Err(); err != nil {
		return "", nil, err
	}
	if text == displayNameFixture {
		a.nameCalls.Add(1)
		if a.childReturned.Load() {
			a.postChildCalls.Add(1)
			if a.timeoutOnce.CompareAndSwap(true, false) {
				return "", nil, fmt.Errorf("%w: %w", pii.ErrTransport, context.DeadlineExceeded)
			}
		}
	}
	delta := map[string]string{}
	if strings.Contains(text, displayNameFixture) {
		if dictionary[displayNamePlaceholder] != displayNameFixture {
			delta[displayNamePlaceholder] = displayNameFixture
		}
		text = strings.ReplaceAll(text, displayNameFixture, displayNamePlaceholder)
	}
	return text, delta, nil
}

type repeatedDisplayNameProvider struct {
	calls         atomic.Int64
	childReturned atomic.Bool
}

func (p *repeatedDisplayNameProvider) Chat(ctx context.Context, model string, messages []orchestrator.Message, tools []orchestrator.Tool) (orchestrator.ProviderResponse, error) {
	return p.ChatStream(ctx, model, messages, tools, nil)
}

func (p *repeatedDisplayNameProvider) ChatStream(_ context.Context, _ string, _ []orchestrator.Message, _ []orchestrator.Tool, onDelta func(string) error) (orchestrator.ProviderResponse, error) {
	switch p.calls.Add(1) {
	case 1:
		return toolCallResponse("call_delegation", "delegate_task", `{"description":"Find a synthetic fact","prompt":"Return the synthetic fact","subagent_type":"Alice Smith"}`), nil
	case 2:
		const chunk = "synthetic fact. "
		for range displayNameChunks {
			if onDelta != nil {
				if err := onDelta(chunk); err != nil {
					return orchestrator.ProviderResponse{}, err
				}
			}
		}
		p.childReturned.Store(true)
		return textResponse(strings.Repeat(chunk, displayNameChunks)), nil
	case 3:
		return textResponse("parent finished"), nil
	default:
		return orchestrator.ProviderResponse{}, errors.New("unexpected provider invocation")
	}
}

// Exercise the real Runtime -> privacyStreamingProvider -> Chat EventSink ->
// ProtectEvent -> PII path, not only the isolated display buffer. A name already
// analyzed for the child start must not require a separate analyzer call for
// each fragment of the same provider response. Simulate a transient analyzer
// timeout after the provider has completed: it must not discard the child text
// solely because an unchanged display-name projection was redundantly analyzed.
func TestProtectedForegroundDisplayNameDoesNotReanalyzeEachFragment(t *testing.T) {
	for _, timeout := range []bool{false, true} {
		t.Run(fmt.Sprintf("timeout_after_provider=%t", timeout), func(t *testing.T) {
			provider := &repeatedDisplayNameProvider{}
			analyzer := &repeatedDisplayNameAnalyzer{childReturned: &provider.childReturned}
			analyzer.timeoutOnce.Store(timeout)
			service, err := pii.NewService(analyzer, newChatPrivacyStore())
			if err != nil {
				t.Fatal(err)
			}
			cfg := DefaultConfig()
			cfg.PIIService = service
			cfg.IdleEvictAfter = 0
			manager, resolver := newTestManager(t, provider, cfg)
			resolver.team.Orchestrator.Permissions = orchestrator.PermissionSet{"set_chat_title": false}
			resolver.team.Members = []orchestrator.Member{{Agent: orchestrator.AgentDefinition{ID: "agt_researcher", Name: displayNameFixture, Mode: orchestrator.ModeSubagent}, Role: "leaf"}}
			manager.rt.SetPIIService(service)
			manager.rt.SetTurnAdmission(func(_ context.Context, request orchestrator.CompletionRequest) (*completions.Claim, error) {
				return &completions.Claim{ProtocolVersion: 3, TurnID: request.CompletionID, ProjectID: request.ProjectID, APIKeyID: request.APIKeyID, Token: "claim_1", Fence: 1, StartedAt: time.Now().UTC()}, nil
			})
			currentChat := getTestChat(t, manager)
			if err := currentChat.StartAnonymizedTurn(testAuthContext(), "Find a synthetic fact", nil, nil); err != nil {
				t.Fatal(err)
			}
			terminal := waitForTerminalAfter(t, currentChat, 0)
			deltas := 0
			status := ""
			var combined strings.Builder
			for _, event := range currentChat.Replay(0) {
				if event.Agent == nil {
					continue
				}
				if event.Agent.Name == displayNameFixture {
					t.Fatal("raw agent display name emitted")
				}
				if event.Agent.Name != displayNamePlaceholder {
					continue
				}
				switch event.Type {
				case orchestrator.EventAgentTextDelta:
					deltas++
					combined.WriteString(event.Payload["delta"].(string))
				case orchestrator.EventAgentDone:
					status, _ = event.Payload["status"].(string)
				}
			}
			t.Logf("child provider returned=%v calls=%d name analyses=%d post-provider name analyses=%d child deltas=%d status=%q", provider.childReturned.Load(), provider.calls.Load(), analyzer.nameCalls.Load(), analyzer.postChildCalls.Load(), deltas, status)
			expectedCalls, expectedTerminal := int64(3), orchestrator.EventTurnCompleted
			// The parent history is already protected; a hypothetical redundant
			// post-child display-name lookup must not consume the timeout.
			if analyzer.postChildCalls.Load() != 0 {
				t.Fatal("protected display name reanalyzed after child provider returned")
			}
			if terminal.Type != expectedTerminal || provider.calls.Load() != expectedCalls || !provider.childReturned.Load() || status != "completed" || deltas != displayNameChunks || combined.String() != strings.Repeat("synthetic fact. ", displayNameChunks) {
				t.Fatalf("unexpected child delivery: status=%q deltas=%d calls=%d", status, deltas, provider.calls.Load())
			}
			if analyzer.nameCalls.Load() > 8 || analyzer.postChildCalls.Load() > 1 {
				t.Fatalf("unbounded duplicate agency name analysis: %d post-provider=%d", analyzer.nameCalls.Load(), analyzer.postChildCalls.Load())
			}
		})
	}
}

func TestProtectedEventNameCachePreservesDistinctAgentIdentity(t *testing.T) {
	ctx := context.Background()
	analyzer := &repeatedDisplayNameAnalyzer{childReturned: &atomic.Bool{}}
	service, err := pii.NewService(analyzer, newChatPrivacyStore())
	if err != nil {
		t.Fatal(err)
	}
	turn, err := service.Begin(ctx, pii.Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}, pii.Claim{TurnID: "cmpl_1", APIKeyID: "key_1", Token: "claim_1", Fence: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"agent_a", "agent_b"} {
		event := orchestrator.NewEvent(orchestrator.EventAgentStarted, &orchestrator.AgentRef{InstanceID: id, Name: displayNameFixture, Role: "leaf", ParentID: "parent"}, nil)
		protected, err := orchestrator.ProtectEvent(ctx, turn, event)
		if err != nil || protected.Agent == nil || protected.Agent.InstanceID != id || protected.Agent.ParentID != "parent" || protected.Agent.Name != displayNamePlaceholder || event.Agent.Name != displayNameFixture {
			t.Fatalf("identity/projection changed: %v", err)
		}
	}
	if analyzer.nameCalls.Load() != 1 {
		t.Fatalf("same display text reanalyzed %d times", analyzer.nameCalls.Load())
	}
}
