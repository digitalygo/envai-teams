package chat

import (
	"context"
	"reflect"
	"sync"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
)

// compactionProvider responds to the parent loop (delegate tool offered)
// with ok/25 prompt tokens, and to the compaction call (no tools) with the
// compact text, recording every call for assertions.
type compactionProvider struct {
	mu       sync.Mutex
	calls    int
	messages [][]orchestrator.Message
}

func newCompactionProvider() *compactionProvider {
	return &compactionProvider{}
}

func (p *compactionProvider) Chat(_ context.Context, model string, messages []orchestrator.Message, tools []orchestrator.Tool) (orchestrator.ProviderResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls++
	p.messages = append(p.messages, append([]orchestrator.Message(nil), messages...))
	if len(tools) == 0 {
		// The summarization call: no tools.
		return orchestrator.ProviderResponse{
			Message:          orchestrator.AssistantMessage{Role: "assistant", Content: "COMPACTED"},
			PromptTokens:     2,
			CompletionTokens: 1,
			Model:            model,
		}, nil
	}
	return orchestrator.ProviderResponse{
		Message:          orchestrator.AssistantMessage{Role: "assistant", Content: "ok"},
		PromptTokens:     25,
		CompletionTokens: 3,
		Model:            model,
	}, nil
}

func (p *compactionProvider) Messages(call int) []orchestrator.Message {
	p.mu.Lock()
	defer p.mu.Unlock()
	if call < 0 || call >= len(p.messages) {
		return nil
	}
	return p.messages[call]
}

// TestChatCompactionEmitsEventsAndPersists drives a full compaction through
// the chat layer: on the turn boundary whose estimated tokens cross the
// configured threshold, agent.context.compacting and agent.context.compacted
// appear in the stream, the in-memory history becomes [system(compact)] +
// post-compact messages, and the persisted context row is replaced with the
// compacted context and the compaction seq.
func TestChatCompactionEmitsEventsAndPersists(t *testing.T) {
	t.Parallel()

	p := newCompactionProvider()
	resolver := &fakeResolver{team: testTeam(), model: testModel}
	rt := orchestrator.NewRuntime(resolver, p, subagent.Config{SubagentDepth: 1})
	// Window 40, threshold 0.5 -> trigger at 20 estimated tokens.
	rt.SetCompaction(orchestrator.CompactionConfig{ContextWindowTokens: 40, Threshold: 0.5})
	store := newFakeContextStore()
	mgr := NewManager(rt, resolver, Config{ContextStore: store})
	c := getTestChat(t, mgr)

	// Turn 1 seeds the history and the prompt-token hint (25 from the
	// provider) for the next turn's estimate.
	turnOn(t, c, "first question")

	// Turn 2: estimate = hint 25 + chars/4 of the new user message
	// ("continue" -> 4) = 29 >= 20: compaction fires before the parent call.
	turnOn(t, c, "continue")

	ev := waitForEventType(t, c, orchestrator.EventAgentContextCompacting)
	if ev.Payload["reason"] != "tokens" {
		t.Errorf("compacting reason = %v, want tokens", ev.Payload["reason"])
	}
	if ev.Payload["context_tokens"] != 29 {
		t.Errorf("compacting context_tokens = %v, want 29", ev.Payload["context_tokens"])
	}
	done := waitForEventType(t, c, orchestrator.EventAgentContextCompacted)
	if done.Payload["new_context"] != "COMPACTED" {
		t.Errorf("compacted new_context = %v, want COMPACTED", done.Payload["new_context"])
	}

	// The parent call of turn 2 was built from [system(compact), continue].
	parentMsgs := p.Messages(2)
	if len(parentMsgs) != 3 {
		t.Fatalf("turn 2 parent messages = %d, want 3 (system prompt, compact, continue)", len(parentMsgs))
	}
	if parentMsgs[1].Role != "system" || !parentMsgs[1].Compact || parentMsgs[1].Content != "COMPACTED" {
		t.Errorf("turn 2 parent messages[1] = %+v, want the compact system message", parentMsgs[1])
	}
	if parentMsgs[2].Role != "user" || parentMsgs[2].Content != "continue" {
		t.Errorf("turn 2 parent messages[2] = %+v, want the post-compact user message", parentMsgs[2])
	}

	// The in-memory history was rewritten and the compaction seq recorded;
	// the terminal commit appended the assistant reply after the compact.
	c.mu.Lock()
	hist := cloneMessages(c.history)
	compactAtSeq := c.compactAtSeq
	c.mu.Unlock()
	if len(hist) != 3 {
		t.Fatalf("history after compaction = %d messages, want 3", len(hist))
	}
	if hist[0].Role != "system" || !hist[0].Compact || hist[0].Content != "COMPACTED" {
		t.Errorf("history[0] = %+v, want the compacted system message", hist[0])
	}
	if hist[1].Role != "user" || hist[1].Content != "continue" {
		t.Errorf("history[1] = %+v, want the kept user message", hist[1])
	}
	if hist[2].Role != "assistant" || hist[2].Content != "ok" {
		t.Errorf("history[2] = %+v, want the committed assistant reply", hist[2])
	}
	if compactAtSeq == 0 || compactAtSeq != done.Seq {
		t.Errorf("compactAtSeq = %d, want the compacted event seq %d", compactAtSeq, done.Seq)
	}

	u := waitForUpsertMatching(t, store, testChatID, func(u contextUpsert) bool {
		return committedCompactionUpsert(u, done.Seq, 3)
	})
	if u.compactAtSeq == nil || *u.compactAtSeq != done.Seq {
		t.Errorf("persisted compactAtSeq = %v, want %d", u.compactAtSeq, done.Seq)
	}
	msgs, err := decodeContext(u.context)
	if err != nil {
		t.Fatalf("decodeContext() error = %v", err)
	}
	if len(msgs) != 3 {
		t.Fatalf("persisted context = %d messages, want 3", len(msgs))
	}
	if msgs[0].Role != "system" || !msgs[0].Compact || msgs[0].Content != "COMPACTED" {
		t.Errorf("persisted[0] = %+v, want the compacted system message", msgs[0])
	}
	if msgs[1].Role != "user" || msgs[1].Content != "continue" {
		t.Errorf("persisted[1] = %+v, want the kept user message", msgs[1])
	}
	if msgs[2].Role != "assistant" || msgs[2].Content != "ok" {
		t.Errorf("persisted[2] = %+v, want the committed assistant reply", msgs[2])
	}
}

func mustEncodeContext(t *testing.T, msgs []orchestrator.Message) []byte {
	t.Helper()
	raw, err := encodeContext(msgs)
	if err != nil {
		t.Fatalf("encodeContext() error = %v", err)
	}
	return raw
}

func TestCommittedCompactionUpsert(t *testing.T) {
	t.Parallel()

	marker := int64(17)
	other := marker + 1
	preCompact := contextUpsert{context: mustEncodeContext(t, []orchestrator.Message{
		{Role: "user", Content: "first question"},
		{Role: "assistant", Content: "ok"},
		{Role: "user", Content: "continue"},
	})}
	committed := []orchestrator.Message{
		{Role: "system", Content: "COMPACTED", Compact: true},
		{Role: "user", Content: "continue"},
		{Role: "assistant", Content: "ok"},
	}
	intermediate := contextUpsert{context: mustEncodeContext(t, committed[:2]), compactAtSeq: &marker}
	final := contextUpsert{context: mustEncodeContext(t, committed), compactAtSeq: &marker}

	cases := []struct {
		name string
		u    contextUpsert
		want bool
	}{
		{"pre-compaction 3 messages nil marker", preCompact, false},
		{"intermediate compaction 2 messages expected marker", intermediate, false},
		{"final compaction 3 messages expected marker", final, true},
		{"compaction with another marker seq", contextUpsert{context: final.context, compactAtSeq: &other}, false},
		{"undecodable context", contextUpsert{context: []byte("{"), compactAtSeq: &marker}, false},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := committedCompactionUpsert(tt.u, marker, 3); got != tt.want {
				t.Errorf("committedCompactionUpsert(%s) = %v, want %v", tt.name, got, tt.want)
			}
		})
	}
}

type channelContextStore struct {
	states  chan contextUpsert
	missing int
}

func (s *channelContextStore) upsertFor(string) (contextUpsert, bool) {
	if s.missing > 0 {
		s.missing--
		return contextUpsert{}, false
	}
	select {
	case u := <-s.states:
		return u, true
	default:
		return contextUpsert{}, false
	}
}

func TestWaitForUpsertMatchingSkipsCompactionIntermediates(t *testing.T) {
	t.Parallel()

	marker := int64(23)
	preCompact := contextUpsert{chatID: testChatID, context: mustEncodeContext(t, []orchestrator.Message{
		{Role: "user", Content: "first question"},
		{Role: "assistant", Content: "ok"},
		{Role: "user", Content: "continue"},
	})}
	intermediate := contextUpsert{chatID: testChatID, context: mustEncodeContext(t, []orchestrator.Message{
		{Role: "system", Content: "COMPACTED", Compact: true},
		{Role: "user", Content: "continue"},
	}), compactAtSeq: &marker}
	final := contextUpsert{chatID: testChatID, context: mustEncodeContext(t, []orchestrator.Message{
		{Role: "system", Content: "COMPACTED", Compact: true},
		{Role: "user", Content: "continue"},
		{Role: "assistant", Content: "ok"},
	}), compactAtSeq: &marker}

	store := &channelContextStore{states: make(chan contextUpsert, 3), missing: 2}
	store.states <- preCompact
	store.states <- intermediate
	store.states <- final

	got := waitForUpsertMatching(t, store, testChatID, func(u contextUpsert) bool {
		return committedCompactionUpsert(u, marker, 3)
	})
	if !reflect.DeepEqual(got, final) {
		t.Fatalf("waitForUpsertMatching() = %+v, want the final committed compaction %+v", got, final)
	}
	if len(store.states) != 0 {
		t.Errorf("waitForUpsertMatching() left %d scripted states unread, want the pre-compaction and intermediate snapshots consumed before the final", len(store.states))
	}
	if _, ok := store.upsertFor(testChatID); ok {
		t.Error("channelContextStore served a row after the script was exhausted")
	}
}
