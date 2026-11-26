package chat

import (
	"context"
	"encoding/json"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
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

type barrierCompactionProvider struct {
	mu                 sync.Mutex
	parentCalls        [][]orchestrator.Message
	compactionCalls    [][]orchestrator.Message
	compactionEntered  chan int
	compactionReleases []chan struct{}
	releaseOnce        []sync.Once
}

func newBarrierCompactionProvider() *barrierCompactionProvider {
	return &barrierCompactionProvider{
		compactionEntered: make(chan int, 2),
		compactionReleases: []chan struct{}{
			make(chan struct{}),
			make(chan struct{}),
		},
		releaseOnce: make([]sync.Once, 2),
	}
}

func (p *barrierCompactionProvider) Chat(ctx context.Context, model string, messages []orchestrator.Message, tools []orchestrator.Tool) (orchestrator.ProviderResponse, error) {
	p.mu.Lock()
	callMessages := append([]orchestrator.Message(nil), messages...)
	if len(tools) == 0 {
		call := len(p.compactionCalls)
		p.compactionCalls = append(p.compactionCalls, callMessages)
		release := p.compactionReleases[call]
		p.mu.Unlock()
		p.compactionEntered <- call + 1
		select {
		case <-release:
		case <-ctx.Done():
			return orchestrator.ProviderResponse{}, ctx.Err()
		}
		return orchestrator.ProviderResponse{
			Message:          orchestrator.AssistantMessage{Role: "assistant", Content: "COMPACTED-" + strconv.Itoa(call+1)},
			PromptTokens:     2,
			CompletionTokens: 1,
			Model:            model,
		}, nil
	}
	call := len(p.parentCalls)
	p.parentCalls = append(p.parentCalls, callMessages)
	p.mu.Unlock()
	content := "first response"
	if call == 0 {
		content = "seed answer"
	} else if call > 1 {
		content = "final answer"
	}
	return orchestrator.ProviderResponse{
		Message:          orchestrator.AssistantMessage{Role: "assistant", Content: content},
		PromptTokens:     25,
		CompletionTokens: 3,
		Model:            model,
	}, nil
}

func (p *barrierCompactionProvider) releaseCompaction(call int) {
	p.releaseOnce[call-1].Do(func() { close(p.compactionReleases[call-1]) })
}

func (p *barrierCompactionProvider) releaseAll() {
	for i := range p.compactionReleases {
		p.releaseCompaction(i + 1)
	}
}

func (p *barrierCompactionProvider) parentMessages(call int) []orchestrator.Message {
	p.mu.Lock()
	defer p.mu.Unlock()
	if call < 0 || call >= len(p.parentCalls) {
		return nil
	}
	return append([]orchestrator.Message(nil), p.parentCalls[call]...)
}

func (p *barrierCompactionProvider) compactionMessages(call int) []orchestrator.Message {
	p.mu.Lock()
	defer p.mu.Unlock()
	if call < 0 || call >= len(p.compactionCalls) {
		return nil
	}
	return append([]orchestrator.Message(nil), p.compactionCalls[call]...)
}

func waitForCompactionCall(t *testing.T, provider *barrierCompactionProvider, want int) {
	t.Helper()
	select {
	case got := <-provider.compactionEntered:
		if got != want {
			t.Fatalf("compaction call = %d, want %d", got, want)
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("compaction call %d did not start", want)
	}
}

func TestRuntimeContextSyncPreservesPendingInputsAndRichCompactionTail(t *testing.T) {
	store := newFakeContextStore()
	manager, _ := newPersistTestManager(t, store, nil)
	live := getTestChat(t, manager)
	pending := orchestrator.Message{Role: "user", Content: "pending wakeup"}
	turnID := orchestrator.NewCompletionID()
	staleTurnID := orchestrator.NewCompletionID()
	inbox := orchestrator.NewDeliveryInbox(2)
	initialHistory := []orchestrator.Message{{Role: "user", Content: "current turn input"}}
	live.mu.Lock()
	live.turnInProgress = true
	live.currentTurnID = turnID
	live.deliveryInbox = inbox
	live.turnDeliveryMessages = []orchestrator.Message{pending}
	live.history = cloneMessages(initialHistory)
	live.mu.Unlock()
	contextMessages := []orchestrator.Message{
		{Role: "system", Content: "compact summary", Compact: true},
		{Role: "user", Content: "attached input", Attachment: true, Files: []attachments.NativeFile{{AttachmentID: "file_1", Name: "source.txt"}}},
		{Role: "assistant", ToolCalls: []orchestrator.ToolCall{{ID: "call_1", Name: "read", Arguments: `{"path":"/source.txt"}`}}},
		{Role: "tool", Content: "source result", ToolCallID: "call_1"},
	}
	live.syncRuntimeContext(staleTurnID, []orchestrator.Message{{Role: "assistant", Content: "stale runtime context"}})
	live.mu.Lock()
	staleHistory := cloneMessages(live.history)
	stalePending := cloneMessages(live.turnDeliveryMessages)
	staleSynced := live.runtimeContextSynced
	staleSnapshotSeq := live.snapSeq
	staleInbox := live.deliveryInbox
	live.mu.Unlock()
	if !reflect.DeepEqual(staleHistory, initialHistory) || !reflect.DeepEqual(stalePending, []orchestrator.Message{pending}) || staleSynced || staleSnapshotSeq != 0 || staleInbox != inbox {
		t.Fatalf("stale runtime callback changed current turn state: history=%+v pending=%+v synced=%v snapshot=%d inbox=%p", staleHistory, stalePending, staleSynced, staleSnapshotSeq, staleInbox)
	}
	if _, ok := store.upsertFor(live.chatID); ok {
		t.Fatal("stale runtime callback persisted context")
	}
	live.syncRuntimeContext(turnID, contextMessages)
	contextMessages[1].Files[0].Name = "mutated.txt"
	contextMessages[2].ToolCalls[0].Name = "mutated"
	live.mu.Lock()
	history := cloneMessages(live.history)
	currentSynced := live.runtimeContextSynced
	live.mu.Unlock()
	if len(history) != 5 || history[1].Files[0].Name != "source.txt" || history[2].ToolCalls[0].Name != "read" || history[3].ToolCallID != "call_1" || history[4].Content != "pending wakeup" || !currentSynced {
		t.Fatalf("runtime context sync lost rich tail, pending input, or sync state: %+v", history)
	}
	persisted := waitForUpsert(t, store, live.chatID)
	persistedHistory, err := decodeContext(persisted.context)
	if err != nil || !reflect.DeepEqual(persistedHistory, history) {
		t.Fatalf("runtime context sync persisted %+v with error %v, want %+v", persistedHistory, err, history)
	}
}

func TestCompactionFallsBackToLatestUserWithoutTurnTracking(t *testing.T) {
	manager, _ := newTestManager(t, newOKProvider(), DefaultConfig())
	live := getTestChat(t, manager)
	turnID := orchestrator.NewCompletionID()
	live.mu.Lock()
	live.turnInProgress = true
	live.currentTurnID = turnID
	live.history = []orchestrator.Message{
		{Role: "user", Content: "summarized prompt"},
		{Role: "assistant", Content: "summarized answer"},
		{Role: "user", Content: "latest prompt"},
	}
	live.mu.Unlock()

	live.applyCompacted(orchestrator.NewEvent(orchestrator.EventAgentContextCompacted, nil, map[string]any{"new_context": "summary"}), turnID)

	live.mu.Lock()
	history := cloneMessages(live.history)
	live.mu.Unlock()
	want := []orchestrator.Message{
		{Role: "system", Content: "summary", Compact: true},
		{Role: "user", Content: "latest prompt"},
	}
	if !reflect.DeepEqual(history, want) {
		t.Fatalf("history without turn tracking = %+v, want %+v", history, want)
	}
}

func TestCompactionPreservesPendingSyntheticInputsAcrossRepeatedCompaction(t *testing.T) {
	provider := newBarrierCompactionProvider()
	defer provider.releaseAll()
	resolver := &fakeResolver{team: testTeam(), model: testModel, contextWindow: 40}
	runtime := orchestrator.NewRuntime(resolver, provider, subagent.Config{SubagentDepth: 1})
	runtime.SetCompaction(orchestrator.CompactionConfig{ContextWindowTokens: 40, Threshold: 0.5})
	store := newFakeContextStore()
	manager := NewManager(runtime, resolver, Config{ContextStore: store})
	live := getTestChat(t, manager)

	oldPrefix := "old prefix question that will be summarized"
	turnOn(t, live, oldPrefix)
	turnAfter := lastBufferedSeq(live)
	marker := "CRON_EVENT_MARKER_NOT_CONTEXT"
	startEvent := orchestrator.NewEvent(orchestrator.EventAgentArtifact, nil, map[string]any{"marker": marker})
	turnID, injected, err := live.DeliverSynthetic(testAuthContext(), "scheduled cron prompt", DeliveryOptions{Event: &startEvent, Source: "cron"})
	if err != nil || injected || turnID == "" {
		t.Fatalf("DeliverSynthetic(new turn) = %q, %v, %v", turnID, injected, err)
	}
	waitForCompactionCall(t, provider, 1)

	uniquePrompt := strings.Repeat("cron alpha accepted while compaction is paused ", 3)
	identicalPrompt := strings.Repeat("same cron payload accepted while compaction is paused ", 3)
	acceptedPrompts := []string{uniquePrompt, identicalPrompt, identicalPrompt}
	for _, prompt := range acceptedPrompts {
		gotTurnID, gotInjected, deliverErr := live.DeliverSynthetic(context.Background(), prompt, DeliveryOptions{Source: "cron"})
		if deliverErr != nil || !gotInjected || gotTurnID != turnID {
			t.Fatalf("DeliverSynthetic(%q) = %q, %v, %v", prompt, gotTurnID, gotInjected, deliverErr)
		}
	}

	provider.releaseCompaction(1)
	waitForCompactionCall(t, provider, 2)
	var firstCompaction orchestrator.Event
	for _, event := range live.Replay(0) {
		if event.Type == orchestrator.EventAgentContextCompacted {
			firstCompaction = event
			break
		}
	}
	if firstCompaction.Seq == 0 {
		t.Fatal("first compaction event was not buffered")
	}
	firstSummaryCall := provider.compactionMessages(0)
	if len(firstSummaryCall) != 2 || !strings.Contains(firstSummaryCall[1].Content, oldPrefix) {
		t.Fatalf("first compaction did not summarize the old prefix: %+v", firstSummaryCall)
	}

	wantFirstHistory := []orchestrator.Message{
		{Role: "system", Content: "COMPACTED-1", Compact: true},
		{Role: "user", Content: "scheduled cron prompt"},
		{Role: "assistant", Content: "first response"},
		{Role: "user", Content: uniquePrompt},
		{Role: "user", Content: identicalPrompt},
		{Role: "user", Content: identicalPrompt},
	}
	live.mu.Lock()
	gotFirstHistory := cloneMessages(live.history)
	live.mu.Unlock()
	if !reflect.DeepEqual(gotFirstHistory, wantFirstHistory) {
		t.Fatalf("history after first compaction = %+v, want %+v", gotFirstHistory, wantFirstHistory)
	}
	if !reflect.DeepEqual(gotFirstHistory[2:3], []orchestrator.Message{{Role: "assistant", Content: "first response"}}) {
		t.Fatalf("compacted history lost the orchestrator response before pending cron inputs: %+v", gotFirstHistory)
	}
	firstUpsert := waitForUpsertMatching(t, store, testChatID, func(upsert contextUpsert) bool {
		if upsert.compactAtSeq == nil || *upsert.compactAtSeq != firstCompaction.Seq {
			return false
		}
		messages, decodeErr := decodeContext(upsert.context)
		return decodeErr == nil && reflect.DeepEqual(messages, wantFirstHistory)
	})
	var persistedEntries []map[string]json.RawMessage
	if err := json.Unmarshal(firstUpsert.context, &persistedEntries); err != nil {
		t.Fatalf("decode persisted context shape: %v", err)
	}
	if len(persistedEntries) != len(wantFirstHistory) {
		t.Fatalf("persisted entries = %d, want %d", len(persistedEntries), len(wantFirstHistory))
	}
	for i, entry := range persistedEntries {
		wantFields := 2
		if i == 0 {
			wantFields = 3
		}
		if len(entry) != wantFields {
			t.Errorf("persisted entry %d fields = %v, want %d fields", i, entry, wantFields)
		}
		if _, exists := entry["source"]; exists {
			t.Errorf("persisted entry %d leaked the turn source: %v", i, entry)
		}
	}
	if strings.Contains(string(firstUpsert.context), marker) {
		t.Fatal("initial cron event marker leaked into persisted context")
	}
	started := false
	for _, event := range live.Replay(0) {
		if event.Type == orchestrator.EventTurnStarted && event.TurnID != nil && *event.TurnID == turnID {
			started = true
			if event.Payload["source"] != "cron" || event.Payload["input"] != "scheduled cron prompt" {
				t.Errorf("cron turn.started payload = %+v", event.Payload)
			}
		}
	}
	if !started {
		t.Fatal("cron turn.started event was not buffered")
	}
	newTurnParent := provider.parentMessages(1)
	if len(newTurnParent) != 3 || newTurnParent[2].Role != "user" || newTurnParent[2].Content != "scheduled cron prompt" || containsProviderText(newTurnParent, marker) {
		t.Fatalf("cron source or event marker leaked into provider context: %+v", newTurnParent)
	}

	provider.releaseCompaction(2)
	waitForTerminalAfter(t, live, turnAfter)
	compactions := 0
	for _, event := range live.Replay(0) {
		if event.TurnID != nil && *event.TurnID == turnID && event.Type == orchestrator.EventAgentContextCompacted {
			compactions++
		}
	}
	if compactions != 2 {
		t.Fatalf("compaction events for turn = %d, want 2", compactions)
	}
	secondSummaryCall := provider.compactionMessages(1)
	if len(secondSummaryCall) != 2 {
		t.Fatalf("second compaction provider messages = %+v, want system and rendered conversation", secondSummaryCall)
	}
	rendered := secondSummaryCall[1].Content
	if strings.Count(rendered, uniquePrompt) != 1 || strings.Count(rendered, identicalPrompt) != 1 {
		t.Fatalf("second compaction summarized pending prompts with counts %d/%d", strings.Count(rendered, uniquePrompt), strings.Count(rendered, identicalPrompt))
	}
	finalParentMessages := provider.parentMessages(2)
	if len(finalParentMessages) != 3 || finalParentMessages[1].Role != "system" || !finalParentMessages[1].Compact || finalParentMessages[1].Content != "COMPACTED-2" || finalParentMessages[2].Role != "user" || finalParentMessages[2].Content != identicalPrompt {
		t.Fatalf("parent context after second compaction = %+v", finalParentMessages)
	}
	if containsProviderText(finalParentMessages, uniquePrompt) || strings.Count(providerText(finalParentMessages), identicalPrompt) != 1 {
		t.Fatalf("final provider context did not compact consumed inputs: %+v", finalParentMessages)
	}
	providerMessages := [][]orchestrator.Message{
		provider.compactionMessages(0),
		provider.compactionMessages(1),
		provider.parentMessages(0),
		provider.parentMessages(1),
		finalParentMessages,
	}
	for i, messages := range providerMessages {
		if containsProviderText(messages, marker) {
			t.Fatalf("initial cron event marker leaked into provider call %d", i)
		}
	}
	live.mu.Lock()
	finalHistory := cloneMessages(live.history)
	live.mu.Unlock()
	wantFinalHistory := []orchestrator.Message{
		{Role: "system", Content: "COMPACTED-2", Compact: true},
		{Role: "user", Content: identicalPrompt},
		{Role: "assistant", Content: "final answer"},
	}
	if !reflect.DeepEqual(finalHistory, wantFinalHistory) {
		t.Fatalf("history after repeated compaction = %+v, want %+v", finalHistory, wantFinalHistory)
	}
	var secondCompactionSeq int64
	for _, event := range live.Replay(0) {
		if event.TurnID != nil && *event.TurnID == turnID && event.Type == orchestrator.EventAgentContextCompacted {
			secondCompactionSeq = event.Seq
		}
	}
	finalUpsert := waitForUpsertMatching(t, store, testChatID, func(upsert contextUpsert) bool {
		if upsert.compactAtSeq == nil || *upsert.compactAtSeq != secondCompactionSeq {
			return false
		}
		messages, decodeErr := decodeContext(upsert.context)
		return decodeErr == nil && reflect.DeepEqual(messages, wantFinalHistory)
	})
	if strings.Contains(string(finalUpsert.context), marker) {
		t.Fatal("initial cron event marker leaked into final persisted context")
	}
}

func containsProviderText(messages []orchestrator.Message, text string) bool {
	return strings.Contains(providerText(messages), text)
}

func providerText(messages []orchestrator.Message) string {
	var text strings.Builder
	for _, message := range messages {
		text.WriteString(message.Content)
	}
	return text.String()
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
	resolver := &fakeResolver{team: testTeam(), model: testModel, contextWindow: 40}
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
