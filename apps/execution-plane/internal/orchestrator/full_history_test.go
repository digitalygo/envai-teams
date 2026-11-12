package orchestrator

import (
	"context"
	"errors"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
)

const (
	fullHistoryLegacyMessageCap = 48
	fullHistoryLegacyByteCap    = 256 << 10
)

type inputCapturingStreamingProvider struct {
	mu sync.Mutex
	*fakeProvider
	streamCalls []providerCall
}

func (p *inputCapturingStreamingProvider) ChatStream(ctx context.Context, model string, messages []Message, tools []Tool, onDelta func(delta string) error) (ProviderResponse, error) {
	p.mu.Lock()
	p.streamCalls = append(p.streamCalls, providerCall{
		model:    model,
		messages: cloneMessages(messages),
		tools:    append([]Tool(nil), tools...),
		ctxDone:  ctx.Err() != nil,
	})
	p.mu.Unlock()
	response, err := p.fakeProvider.Chat(ctx, model, messages, tools)
	if err == nil && onDelta != nil && response.Message.Content != "" {
		if deltaErr := onDelta(response.Message.Content); deltaErr != nil {
			return ProviderResponse{}, deltaErr
		}
	}
	return response, err
}

func (p *inputCapturingStreamingProvider) StreamCalls() []providerCall {
	p.mu.Lock()
	defer p.mu.Unlock()
	calls := append([]providerCall(nil), p.streamCalls...)
	for i := range calls {
		calls[i].messages = cloneMessages(calls[i].messages)
		calls[i].tools = append([]Tool(nil), calls[i].tools...)
	}
	return calls
}

func fullHistoryMessages(count, size int) []Message {
	history := []Message{
		{Role: "system", Content: "previous summary", Compact: true},
		{Role: "assistant", ToolCalls: []ToolCall{
			{ID: "call-a", Name: "read", Arguments: `{"path":"/a"}`},
			{ID: "call-b", Name: "read", Arguments: `{"path":"/b"}`},
		}},
		{Role: "tool", ToolCallID: "call-a", Content: "result a"},
		{Role: "tool", ToolCallID: "call-b", Content: "result b"},
	}
	for i := 0; i < count; i++ {
		history = append(history, Message{Role: "user", Content: strconv.Itoa(i) + ":" + strings.Repeat("x", size)})
	}
	return history
}

func assertExactProviderHistory(t *testing.T, messages []Message, want []Message) {
	t.Helper()
	if len(messages) != len(want)+1 || messages[0].Role != "system" || !reflect.DeepEqual(messages[1:], want) {
		t.Fatalf("provider input = %d messages, want the system prompt plus the exact %d-message history", len(messages), len(want))
	}
}

func assertFullHistoryMarkers(t *testing.T, messages []Message) {
	t.Helper()
	if len(messages) < 5 {
		t.Fatalf("provider input = %d messages, want at least 5", len(messages))
	}
	if !messages[1].Compact || messages[1].Content != "previous summary" {
		t.Fatalf("provider input lost the compact marker: %+v", messages[1])
	}
	if len(messages[2].ToolCalls) != 2 || messages[2].ToolCalls[0].ID != "call-a" || messages[2].ToolCalls[1].ID != "call-b" {
		t.Fatalf("provider input lost the ordered tool call ids: %+v", messages[2].ToolCalls)
	}
	if messages[3].ToolCallID != "call-a" || messages[4].ToolCallID != "call-b" {
		t.Fatalf("provider input lost the ordered tool result ids: %+v %+v", messages[3], messages[4])
	}
}

func assertCompactionAttempts(t *testing.T, events *EventBuffer, provider *fakeProvider, wantAttempts, wantCompleted int) {
	t.Helper()
	recorded := events.Events()
	attempts := len(eventsOfType(recorded, EventAgentContextCompacting))
	completed := len(eventsOfType(recorded, EventAgentContextCompacted))
	calls := len(provider.ChildCalls())
	if attempts != wantAttempts || completed != wantCompleted || calls != wantAttempts {
		t.Fatalf("compaction attempts=%d completed=%d provider calls=%d, want attempts=%d completed=%d provider calls=%d", attempts, completed, calls, wantAttempts, wantCompleted, wantAttempts)
	}
}

func TestParentRequestPreservesFullHistory(t *testing.T) {
	for _, tc := range []struct {
		name          string
		count         int
		size          int
		window        int
		summary       providerHandler
		aboveCount    bool
		aboveBytes    bool
		wantAttempts  int
		wantCompleted int
	}{
		{"count above old cap", 60, 1, 1000000, respond("unused"), true, false, 0, 0},
		{"bytes above old cap", 2, 270000, 1000000, respond("unused"), false, true, 0, 0},
		{"compaction disabled", 60, 5000, 0, respond("unused"), true, true, 0, 0},
		{"failed compaction", 60, 5000, 100, respondErr(errors.New("failed")), true, true, 1, 0},
		{"empty compaction", 60, 5000, 100, respond(""), true, true, 1, 0},
	} {
		for _, streaming := range []bool{false, true} {
			transport := "non-streaming"
			if streaming {
				transport = "streaming"
			}
			t.Run(tc.name+"/"+transport, func(t *testing.T) {
				history := fullHistoryMessages(tc.count, tc.size)
				if tc.aboveCount && len(history) <= fullHistoryLegacyMessageCap {
					t.Fatalf("history count = %d, want above %d", len(history), fullHistoryLegacyMessageCap)
				}
				if tc.aboveBytes && estimateBytes(history) <= fullHistoryLegacyByteCap {
					t.Fatalf("history bytes = %d, want above %d", estimateBytes(history), fullHistoryLegacyByteCap)
				}
				rt, provider, events := newCompactRuntime(t, tc.window, .5, tc.summary)
				var capture *inputCapturingStreamingProvider
				if streaming {
					capture = &inputCapturingStreamingProvider{fakeProvider: provider}
					rt.provider = capture
				}
				if _, err := rt.ExecuteTurn(testCtx(t), testRequest("full-history", history...), events); err != nil {
					t.Fatal(err)
				}
				var messages []Message
				if streaming {
					streamCalls := capture.StreamCalls()
					if len(streamCalls) != 1 || !isParentTools(streamCalls[0].tools) {
						t.Fatalf("streaming parent calls = %d, want one captured orchestrator call", len(streamCalls))
					}
					messages = streamCalls[0].messages
				} else {
					calls := provider.ParentCalls()
					if len(calls) != 1 {
						t.Fatalf("non-streaming parent calls = %d, want one", len(calls))
					}
					messages = calls[0].messages
				}
				if parentCalls := provider.ParentCalls(); len(parentCalls) != 1 {
					t.Fatalf("provider parent calls = %d, want one", len(parentCalls))
				}
				assertExactProviderHistory(t, messages, history)
				assertFullHistoryMarkers(t, messages)
				assertCompactionAttempts(t, events, provider, tc.wantAttempts, tc.wantCompleted)
			})
		}
	}
}

func TestSuccessfulCompactionPreservesLongTail(t *testing.T) {
	tail := []Message{
		{Role: "user", Content: "current"},
		{Role: "assistant", ToolCalls: []ToolCall{
			{ID: "tail-a", Name: "read", Arguments: `{"path":"/a"}`},
			{ID: "tail-b", Name: "read", Arguments: `{"path":"/b"}`},
		}},
		{Role: "tool", ToolCallID: "tail-a", Content: "result a"},
		{Role: "tool", ToolCallID: "tail-b", Content: "result b"},
	}
	for i := 0; i < 60; i++ {
		tail = append(tail, Message{Role: "assistant", Content: "tail " + strconv.Itoa(i)})
	}
	history := append([]Message{{Role: "user", Content: strings.Repeat("old", 100)}}, tail...)
	rt, provider, events := newCompactRuntime(t, 100, .5, respond("summary"))
	if _, err := rt.ExecuteTurn(testCtx(t), testRequest("long-tail", history...), events); err != nil {
		t.Fatal(err)
	}
	want := append([]Message{{Role: "system", Content: "summary", Compact: true}}, tail...)
	calls := provider.ParentCalls()
	if len(calls) != 1 {
		t.Fatalf("provider parent calls = %d, want one", len(calls))
	}
	assertExactProviderHistory(t, calls[0].messages, want)
	if !calls[0].messages[1].Compact || calls[0].messages[1].Content != "summary" {
		t.Fatalf("compacted provider input lost its summary marker: %+v", calls[0].messages[1])
	}
	if len(calls[0].messages[3].ToolCalls) != 2 || calls[0].messages[3].ToolCalls[0].ID != "tail-a" || calls[0].messages[3].ToolCalls[1].ID != "tail-b" {
		t.Fatalf("compacted provider input lost the ordered tool call ids: %+v", calls[0].messages[3].ToolCalls)
	}
	if calls[0].messages[4].ToolCallID != "tail-a" || calls[0].messages[5].ToolCallID != "tail-b" {
		t.Fatalf("compacted provider input lost the ordered tool result ids: %+v %+v", calls[0].messages[4], calls[0].messages[5])
	}
	assertCompactionAttempts(t, events, provider, 1, 1)
}

func TestParentRequestClonesNestedHistory(t *testing.T) {
	history := []Message{{Role: "system", Content: "previous summary", Compact: true, ToolCalls: []ToolCall{{ID: "original"}}, Files: []attachments.NativeFile{{Name: "original"}}}}
	got := (&Runtime{}).buildParentMessages(&turnState{history: history})
	got[1].Compact = false
	got[1].ToolCalls[0].ID = "changed"
	got[1].Files[0].Name = "changed"
	if !history[0].Compact || history[0].ToolCalls[0].ID != "original" || history[0].Files[0].Name != "original" {
		t.Fatal("provider input aliases working history")
	}
}

func TestLargeAttachmentContextUsesModelBudget(t *testing.T) {
	team := testTeam(nil, member("reader", nil))
	team.Members[0].Agent.Model = "small"
	resolver := &attachmentResolver{fakeResolver: &fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "parent"}}, windows: map[string]int{"parent": 500000, "small": 400000}}
	rt := newTestRuntime(resolver, nil)
	rt.SetCompaction(CompactionConfig{ContextWindowTokens: 500000, Threshold: .8})
	history := []Message{{Role: "user", Content: strings.Repeat("x", 270000), Attachment: true}}
	original := history[0]
	if err := rt.ValidateAttachmentContext(context.Background(), "u", "w", "c", "", history); err != nil {
		t.Fatal(err)
	}
	resolver.windows["small"] = 280000
	if err := rt.ValidateAttachmentContext(context.Background(), "u", "w", "c", "", history); err == nil || !reflect.DeepEqual(history[0], original) {
		t.Fatal("member budget was not enforced without mutation", err)
	}
}
