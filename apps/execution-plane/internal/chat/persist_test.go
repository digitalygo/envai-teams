package chat

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/chatcontext"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/trace"
)

// contextUpsert records one chat_contexts write for assertions.
type contextUpsert struct {
	chatID       string
	workspaceID  string
	context      []byte
	compactAtSeq *int64
}

// fakeContextStore is an in-memory chatcontext.Store for chat tests: Load
// returns a preloaded row (or an optional error), Upsert records the write.
type fakeContextStore struct {
	mu      sync.Mutex
	rows    map[string]chatcontext.Row
	upserts []contextUpsert
	loadErr error
}

func newFakeContextStore() *fakeContextStore {
	return &fakeContextStore{rows: make(map[string]chatcontext.Row)}
}

func (f *fakeContextStore) Load(_ context.Context, chatID string) (chatcontext.Row, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.loadErr != nil {
		return chatcontext.Row{}, f.loadErr
	}
	return f.rows[chatID], nil
}

func (f *fakeContextStore) Upsert(_ context.Context, chatID, workspaceID string, context []byte, compactAtSeq *int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.upserts = append(f.upserts, contextUpsert{chatID: chatID, workspaceID: workspaceID, context: append([]byte(nil), context...), compactAtSeq: compactAtSeq})
	row := chatcontext.Row{Found: true, Context: append([]byte(nil), context...), CompactAtSeq: compactAtSeq}
	f.rows[chatID] = row
	return nil
}

// upsertFor returns the most recent recorded upsert for chatID (the context
// row is written incrementally as the history grows, so the last write is
// the committed state).
func (f *fakeContextStore) upsertFor(chatID string) (contextUpsert, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := len(f.upserts) - 1; i >= 0; i-- {
		if f.upserts[i].chatID == chatID {
			return f.upserts[i], true
		}
	}
	return contextUpsert{}, false
}

// waitForUpsert polls until an upsert for chatID is recorded.
func waitForUpsert(t *testing.T, store *fakeContextStore, chatID string) contextUpsert {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if u, ok := store.upsertFor(chatID); ok {
			return u
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("no context upsert recorded for chat %s", chatID)
	return contextUpsert{}
}

// waitForUpsertMessages polls until an upsert for chatID carries at least n
// decoded messages (the context row is written incrementally as the history
// grows).
func waitForUpsertMessages(t *testing.T, store *fakeContextStore, chatID string, n int) contextUpsert {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if u, ok := store.upsertFor(chatID); ok {
			msgs, err := decodeContext(u.context)
			if err == nil && len(msgs) >= n {
				return u
			}
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("no context upsert with >= %d messages recorded for chat %s", n, chatID)
	return contextUpsert{}
}

type contextUpsertReader interface {
	upsertFor(chatID string) (contextUpsert, bool)
}

func committedCompactionUpsert(u contextUpsert, markerSeq int64, messages int) bool {
	if u.compactAtSeq == nil || *u.compactAtSeq != markerSeq {
		return false
	}
	msgs, err := decodeContext(u.context)
	return err == nil && len(msgs) == messages
}

func waitForUpsertMatching(t *testing.T, store contextUpsertReader, chatID string, match func(contextUpsert) bool) contextUpsert {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if u, ok := store.upsertFor(chatID); ok && match(u) {
			return u
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("no matching context upsert recorded for chat %s", chatID)
	return contextUpsert{}
}

// fakeTracer is an in-memory EventTracer for chat tests.
type fakeTracer struct {
	mu      sync.Mutex
	records []trace.Record
}

func (f *fakeTracer) Trace(rec trace.Record) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.records = append(f.records, rec)
}

func (f *fakeTracer) Close() {}

func (f *fakeTracer) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.records)
}

func (f *fakeTracer) all() []trace.Record {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]trace.Record(nil), f.records...)
}

// waitForTraces polls until at least n trace records are recorded.
func waitForTraces(t *testing.T, tr *fakeTracer, n int) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if tr.count() >= n {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("trace records = %d, want >= %d", tr.count(), n)
}

// newPersistTestManager wires a Manager with the given context store and
// tracer over a recProvider, returning the manager and provider.
func newPersistTestManager(t *testing.T, store ContextStore, tr EventTracer) (*Manager, *recProvider) {
	t.Helper()
	p := newRecProvider()
	resolver := &fakeResolver{team: testTeam(), model: testModel}
	rt := orchestrator.NewRuntime(resolver, p, subagent.Config{SubagentDepth: 1})
	cfg := Config{ContextStore: store, Trace: tr}
	mgr := NewManager(rt, resolver, cfg)
	return mgr, p
}

func TestContextSerdePreservesFilesAndToolCallBindings(t *testing.T) {
	messages := []orchestrator.Message{
		{
			Role:      "assistant",
			ToolCalls: []orchestrator.ToolCall{{ID: "call_1", Name: "read", Arguments: `{"path":"/file"}`}},
			Files:     []attachments.NativeFile{{AttachmentID: "file_1", Name: "source.txt", Revision: 2}},
		},
		{Role: "tool", Content: "read result", ToolCallID: "call_1"},
	}
	raw, err := encodeContext(messages)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := decodeContext(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(decoded) != 2 || len(decoded[0].ToolCalls) != 1 || decoded[0].ToolCalls[0].ID != "call_1" || decoded[0].Files[0].AttachmentID != "file_1" || decoded[1].ToolCallID != "call_1" {
		t.Fatalf("decoded context lost rich message fields: %+v", decoded)
	}
	cloned := cloneMessages(decoded)
	cloned[0].ToolCalls[0].Name = "changed"
	cloned[0].Files[0].Name = "changed.txt"
	if decoded[0].ToolCalls[0].Name != "read" || decoded[0].Files[0].Name != "source.txt" {
		t.Fatalf("clone shares rich message data: %+v", decoded[0])
	}
}

// assertNoKeys walks the value tree and fails when any excluded key exists.
func assertNoKeys(t *testing.T, v any, excluded []string) {
	t.Helper()
	switch x := v.(type) {
	case map[string]any:
		for k, val := range x {
			for _, e := range excluded {
				if k == e {
					t.Errorf("excluded key %q survived sanitization", k)
				}
			}
			assertNoKeys(t, val, excluded)
		}
	case []any:
		for _, val := range x {
			assertNoKeys(t, val, excluded)
		}
	}
}

func containsBytes(b []byte, sub string) bool {
	return strings.Contains(string(b), sub)
}

// TestHydrationFromPersistedContext verifies GetOrCreate loads a persisted
// chat_contexts row into the initial history (compact marker included) and
// the next turn sends the persisted context to the model.
func TestHydrationFromPersistedContext(t *testing.T) {
	t.Parallel()

	store := newFakeContextStore()
	seq := int64(7)
	store.rows["cht_1"] = chatcontext.Row{
		Found:        true,
		Context:      []byte(`[{"role":"system","compact":true,"content":"dense summary"},{"role":"user","content":"hi"}]`),
		CompactAtSeq: &seq,
	}
	mgr, p := newPersistTestManager(t, store, nil)
	c := getTestChat(t, mgr)

	c.mu.Lock()
	hist := cloneMessages(c.history)
	compactAtSeq := c.compactAtSeq
	c.mu.Unlock()
	if len(hist) != 2 {
		t.Fatalf("hydrated history length = %d, want 2", len(hist))
	}
	if hist[0].Role != "system" || !hist[0].Compact || hist[0].Content != "dense summary" {
		t.Errorf("history[0] = %+v, want the compacted system message", hist[0])
	}
	if hist[1].Role != "user" || hist[1].Content != "hi" {
		t.Errorf("history[1] = %+v, want the persisted user message", hist[1])
	}
	if compactAtSeq != 7 {
		t.Errorf("compactAtSeq = %d, want 7", compactAtSeq)
	}

	// The next turn sends the persisted context to the model.
	if err := c.StartTurn(context.Background(), "second"); err != nil {
		t.Fatalf("StartTurn() error = %v", err)
	}
	waitForEventType(t, c, orchestrator.EventTurnCompleted)
	msgs := p.Messages(0)
	if len(msgs) != 4 {
		t.Fatalf("parent messages = %d, want 4 (system prompt, compact, hi, second)", len(msgs))
	}
	if msgs[1].Content != "dense summary" || msgs[1].Role != "system" || !msgs[1].Compact {
		t.Errorf("parent messages[1] = %+v, want the hydrated compact system message", msgs[1])
	}
	if msgs[2].Content != "hi" || msgs[3].Content != "second" {
		t.Errorf("parent messages tail = %q, %q, want hi, second", msgs[2].Content, msgs[3].Content)
	}
}

// TestHydrationMissingRowIsFresh verifies a chat without a persisted context
// is a fresh chat (current behavior).
func TestHydrationMissingRowIsFresh(t *testing.T) {
	t.Parallel()

	mgr, _ := newPersistTestManager(t, newFakeContextStore(), nil)
	c := getTestChat(t, mgr)
	c.mu.Lock()
	histLen := len(c.history)
	compactAtSeq := c.compactAtSeq
	c.mu.Unlock()
	if histLen != 0 {
		t.Errorf("fresh chat history length = %d, want 0", histLen)
	}
	if compactAtSeq != 0 {
		t.Errorf("fresh chat compactAtSeq = %d, want 0", compactAtSeq)
	}
}

// TestHydrationLoadErrorDegradesToFresh verifies a context load failure
// never fails chat creation: the chat starts fresh (logged).
func TestHydrationLoadErrorDegradesToFresh(t *testing.T) {
	t.Parallel()

	store := newFakeContextStore()
	store.loadErr = errors.New("db down")
	mgr, _ := newPersistTestManager(t, store, nil)
	c := getTestChat(t, mgr)
	c.mu.Lock()
	histLen := len(c.history)
	c.mu.Unlock()
	if histLen != 0 {
		t.Errorf("history length after load error = %d, want 0 (fresh)", histLen)
	}
}

// TestContextPersistedOnHistoryGrowth verifies the context row is upserted
// after the user message append and after the terminal commit, with the
// final history and a nil compaction marker.
func TestContextPersistedOnHistoryGrowth(t *testing.T) {
	t.Parallel()

	store := newFakeContextStore()
	mgr, _ := newPersistTestManager(t, store, nil)
	c := getTestChat(t, mgr)

	turnOn(t, c, "first")

	// The StartTurn write carries only the user message; the terminal write
	// carries the committed history (user + assistant).
	u := waitForUpsertMessages(t, store, testChatID, 2)
	if u.compactAtSeq != nil {
		t.Errorf("compactAtSeq = %v, want nil (no compaction yet)", u.compactAtSeq)
	}
	msgs, err := decodeContext(u.context)
	if err != nil {
		t.Fatalf("decodeContext() error = %v", err)
	}
	if len(msgs) != 2 {
		t.Fatalf("persisted context length = %d, want 2 (user + assistant)", len(msgs))
	}
	if msgs[0].Role != "user" || msgs[0].Content != "first" {
		t.Errorf("persisted[0] = %+v, want the user message", msgs[0])
	}
	if msgs[1].Role != "assistant" || msgs[1].Content != "ok" {
		t.Errorf("persisted[1] = %+v, want the assistant reply", msgs[1])
	}
}

// TestForkPersistsDestinationContext verifies Fork also persists the
// destination context row: the copied history, with the compaction marker.
func TestForkPersistsDestinationContext(t *testing.T) {
	t.Parallel()

	store := newFakeContextStore()
	mgr, _ := newPersistTestManager(t, store, nil)
	src := getTestChat(t, mgr)
	turnOn(t, src, "one")
	turnOn(t, src, "two")

	if err := mgr.Fork(context.Background(), testUserID, testWSPID, testChatID, "cht_fork"); err != nil {
		t.Fatalf("Fork() error = %v", err)
	}

	u := waitForUpsert(t, store, "cht_fork")
	dstMsgs, err := decodeContext(u.context)
	if err != nil {
		t.Fatalf("decodeContext() error = %v", err)
	}
	src.mu.Lock()
	srcHist := cloneMessages(src.history)
	src.mu.Unlock()
	if len(dstMsgs) != len(srcHist) {
		t.Fatalf("fork persisted context length = %d, want %d", len(dstMsgs), len(srcHist))
	}
	for i := range srcHist {
		if !messagesEqual(dstMsgs[i], srcHist[i]) {
			t.Errorf("fork persisted[%d] = %+v, want %+v", i, dstMsgs[i], srcHist[i])
		}
	}
	if u.compactAtSeq != nil {
		t.Errorf("fork compactAtSeq = %v, want nil", u.compactAtSeq)
	}
}

// TestEventsAreTracedSanitized verifies every buffered event is traced with
// a sanitized payload: no content key survives, the envelope fields are
// filled, and the wire-only ping is never traced.
func TestEventsAreTracedSanitized(t *testing.T) {
	t.Parallel()

	tr := &fakeTracer{}
	mgr, _ := newPersistTestManager(t, nil, tr)
	c := getTestChat(t, mgr)

	turnOn(t, c, "trace me")
	waitForTraces(t, tr, 5)

	records := tr.all()
	if len(records) < 5 {
		t.Fatalf("trace records = %d, want >= 5", len(records))
	}
	excluded := []string{"text", "delta", "input", "output", "result", "arguments", "args", "plan", "summary", "new_context", "content"}
	seenTypes := make(map[string]bool)
	for _, rec := range records {
		if rec.ChatID != testChatID || rec.Seq <= 0 {
			t.Errorf("trace record envelope = chat %q seq %d, want chat %q seq > 0", rec.ChatID, rec.Seq, testChatID)
		}
		if rec.Type == orchestrator.EventPing {
			t.Error("wire-only ping was traced")
		}
		seenTypes[rec.Type] = true
		assertNoKeys(t, rec.Data, excluded)
	}
	for _, want := range []string{orchestrator.EventTurnStarted, orchestrator.EventAgentStarted, orchestrator.EventAgentTextDelta, orchestrator.EventAgentTextDone, orchestrator.EventTurnCompleted} {
		if !seenTypes[want] {
			t.Errorf("trace records missing event type %q", want)
		}
	}
}

func TestTraceStripsChatTitleButKeepsDelegatedTitle(t *testing.T) {
	t.Parallel()

	tr := &fakeTracer{}
	mgr, _ := newPersistTestManager(t, nil, tr)
	c := getTestChat(t, mgr)

	c.appendTestEvent(orchestrator.NewEvent(orchestrator.EventChatTitleUpdated, nil, map[string]any{"title": "Titolo segreto"}))
	c.appendTestEvent(orchestrator.NewEvent(orchestrator.EventAgentDelegated, &orchestrator.AgentRef{InstanceID: "ag_test", Name: "orchestrator", Role: "orchestrator"}, map[string]any{"title": "Task title", "mode": "foreground"}))

	records := tr.all()
	if len(records) != 2 {
		t.Fatalf("trace records = %d, want 2", len(records))
	}
	if records[0].Type != orchestrator.EventChatTitleUpdated {
		t.Fatalf("records[0].Type = %q, want chat.title.updated", records[0].Type)
	}
	if _, ok := records[0].Data["title"]; ok {
		t.Errorf("chat.title.updated trace data = %v, want the title stripped", records[0].Data)
	}
	if records[1].Type != orchestrator.EventAgentDelegated {
		t.Fatalf("records[1].Type = %q, want agent.delegated", records[1].Type)
	}
	if got := records[1].Data["title"]; got != "Task title" {
		t.Errorf("agent.delegated trace title = %v, want Task title preserved", got)
	}
}

// TestEncodeDecodeRoundTrip verifies the context JSON shape round-trips,
// preserving the compaction marker.
func TestEncodeDecodeRoundTrip(t *testing.T) {
	t.Parallel()

	history := []orchestrator.Message{
		{Role: "system", Content: "dense summary", Compact: true},
		{Role: "user", Content: "hi"},
		{Role: "assistant", Content: "ok"},
		{Role: "tool", Content: "result text"},
	}
	raw, err := encodeContext(history)
	if err != nil {
		t.Fatalf("encodeContext() error = %v", err)
	}
	// The compact marker is exposed in the persisted JSON shape.
	for _, want := range []string{`"role":"system"`, `"compact":true`, `"content":"dense summary"`} {
		if !containsBytes(raw, want) {
			t.Errorf("encoded context %s missing %s", raw, want)
		}
	}
	got, err := decodeContext(raw)
	if err != nil {
		t.Fatalf("decodeContext() error = %v", err)
	}
	if len(got) != len(history) {
		t.Fatalf("round-trip length = %d, want %d", len(got), len(history))
	}
	for i := range history {
		if !messagesEqual(got[i], history[i]) {
			t.Errorf("round-trip[%d] = %+v, want %+v", i, got[i], history[i])
		}
	}
}
