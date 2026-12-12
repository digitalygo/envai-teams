package chat

import (
	"errors"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
)

func validRestoreEntries() []RestoreEntry {
	return []RestoreEntry{
		{Kind: "compacted", Content: "dense summary"},
		{Kind: "assistant", TurnID: "cmpl_1", Content: "first answer"},
		{Kind: "assistant", Content: "second answer"},
	}
}

// TestRestoreReplacesHistory verifies a valid restore replaces the in-memory
// history with [system(compact)] + assistant messages, clears the turn id,
// resets the compaction marker and persists the context row (compact_at_seq
// null), without buffering any event.
func TestRestoreReplacesHistory(t *testing.T) {
	t.Parallel()

	store := newFakeContextStore()
	mgr, p := newPersistTestManager(t, store, nil)
	c := getTestChat(t, mgr)

	if err := c.Restore(validRestoreEntries()); err != nil {
		t.Fatalf("Restore() error = %v", err)
	}

	c.mu.Lock()
	hist := cloneMessages(c.history)
	compactAtSeq := c.compactAtSeq
	turnID := c.currentTurnID
	c.mu.Unlock()
	if len(hist) != 3 {
		t.Fatalf("restored history length = %d, want 3", len(hist))
	}
	if hist[0].Role != "system" || !hist[0].Compact || hist[0].Content != "dense summary" {
		t.Errorf("history[0] = %+v, want the compacted system message", hist[0])
	}
	for i, want := range []string{"first answer", "second answer"} {
		if hist[i+1].Role != "assistant" || hist[i+1].Content != want {
			t.Errorf("history[%d] = %+v, want assistant %q", i+1, hist[i+1], want)
		}
	}
	if compactAtSeq != 0 {
		t.Errorf("compactAtSeq = %d, want 0 (restore resets it)", compactAtSeq)
	}
	if turnID != "" {
		t.Errorf("currentTurnID = %q, want cleared", turnID)
	}
	if evs := c.Replay(0); len(evs) != 0 {
		t.Errorf("restore buffered %d events, want 0", len(evs))
	}

	// The context row is persisted with a null compaction marker.
	u := waitForUpsert(t, store, testChatID)
	if u.compactAtSeq != nil {
		t.Errorf("persisted compactAtSeq = %v, want nil", u.compactAtSeq)
	}
	msgs, err := decodeContext(u.context)
	if err != nil {
		t.Fatalf("decodeContext() error = %v", err)
	}
	if len(msgs) != 3 || msgs[0].Role != "system" || !msgs[0].Compact {
		t.Errorf("persisted context = %+v, want the restored history with the compact marker", msgs)
	}

	// The next turn sends the restored context to the model.
	if err := c.StartTurn(testAuthContext(), "continue"); err != nil {
		t.Fatalf("StartTurn() error = %v", err)
	}
	waitForEventType(t, c, orchestrator.EventTurnCompleted)
	msgs2 := p.Messages(0)
	if len(msgs2) != 5 {
		t.Fatalf("parent messages = %d, want 5 (system prompt, compact, 2 assistants, continue)", len(msgs2))
	}
	if msgs2[1].Content != "dense summary" || msgs2[2].Content != "first answer" || msgs2[3].Content != "second answer" {
		t.Errorf("parent restored history mismatch: %+v", msgs2[1:4])
	}
}

// TestRestoreValidation verifies the restore schema: the first entry must be
// kind compacted with non-blank content and every following entry kind
// assistant with non-blank content.
func TestRestoreValidation(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		entries []RestoreEntry
	}{
		{"empty list", nil},
		{"first kind not compacted", []RestoreEntry{{Kind: "assistant", Content: "x"}}},
		{"first content blank", []RestoreEntry{{Kind: "compacted", Content: "   "}}},
		{"first content empty", []RestoreEntry{{Kind: "compacted"}}},
		{"later kind not assistant", []RestoreEntry{{Kind: "compacted", Content: "s"}, {Kind: "user", Content: "x"}}},
		{"later kind compacted", []RestoreEntry{{Kind: "compacted", Content: "s"}, {Kind: "compacted", Content: "s2"}}},
		{"later content blank", []RestoreEntry{{Kind: "compacted", Content: "s"}, {Kind: "assistant", Content: "  "}}},
		{"later content missing", []RestoreEntry{{Kind: "compacted", Content: "s"}, {Kind: "assistant"}}},
		{"unknown tool-call placeholder", []RestoreEntry{{Kind: "compacted", Content: "s"}, {Kind: "assistant", Content: "answer", ToolCalls: []orchestrator.ToolCall{{ID: "read_1", Name: "read", Arguments: `{"path":"[EMAIL_1]"}`}}}}},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			mgr, _ := newPersistTestManager(t, newFakeContextStore(), nil)
			c := getTestChat(t, mgr)
			if err := c.Restore(tt.entries); !errors.Is(err, ErrInvalidRestoreContext) {
				t.Errorf("Restore(%s) error = %v, want ErrInvalidRestoreContext", tt.name, err)
			}
			c.mu.Lock()
			histLen := len(c.history)
			c.mu.Unlock()
			if histLen != 0 {
				t.Errorf("history after failed restore = %d, want unchanged (0)", histLen)
			}
		})
	}

	t.Run("valid", func(t *testing.T) {
		mgr, _ := newPersistTestManager(t, newFakeContextStore(), nil)
		c := getTestChat(t, mgr)
		if err := c.Restore(validRestoreEntries()); err != nil {
			t.Errorf("Restore(valid) error = %v, want nil", err)
		}
	})
}

// TestRestoreRejectsActiveTurn verifies a restore during an active turn
// answers ErrTurnInProgress and leaves the history untouched.
func TestRestoreRejectsActiveTurn(t *testing.T) {
	t.Parallel()

	provider := newBlockingProvider()
	mgr, _ := newTestManager(t, provider, DefaultConfig())
	c := getTestChat(t, mgr)
	if err := c.StartTurn(testAuthContext(), "running"); err != nil {
		t.Fatalf("StartTurn() error = %v", err)
	}
	waitForCall(t, provider, 1)
	t.Cleanup(func() { close(provider.release) })

	if err := c.Restore(validRestoreEntries()); !errors.Is(err, ErrTurnInProgress) {
		t.Errorf("Restore() during turn error = %v, want ErrTurnInProgress", err)
	}
	c.mu.Lock()
	histLen := len(c.history)
	c.mu.Unlock()
	if histLen != 1 {
		t.Errorf("history length during active turn = %d, want 1 (the running user message)", histLen)
	}
}

// TestMapRestoreEntries verifies the pure mapping function: compacted first,
// assistants after, everything preserved.
func TestRestoreDeepCopiesRichMessageFields(t *testing.T) {
	entries := []RestoreEntry{
		{Kind: "compacted", Content: "summary"},
		{
			Kind:       "assistant",
			Content:    "answer",
			Files:      []attachments.NativeFile{{AttachmentID: "file_1", Name: "source.txt"}},
			ToolCalls:  []orchestrator.ToolCall{{ID: "call_1", Name: "read", Arguments: `{}`}},
			ToolCallID: "call_1",
		},
	}
	mapped, err := mapRestoreEntries(entries)
	if err != nil {
		t.Fatal(err)
	}
	manager, _ := newPersistTestManager(t, newFakeContextStore(), nil)
	c := getTestChat(t, manager)
	if err = c.Restore(entries); err != nil {
		t.Fatal(err)
	}
	entries[1].Files[0].Name = "mutated.txt"
	entries[1].ToolCalls[0].Name = "mutated"
	c.mu.Lock()
	history := cloneMessages(c.history)
	c.mu.Unlock()
	if history[1].Files[0].Name != "source.txt" || history[1].ToolCalls[0].Name != "read" || history[1].ToolCallID != "call_1" || mapped[1].Files[0].Name != "source.txt" {
		t.Fatalf("restore changed rich message fields: %+v", history[1])
	}
}

func TestMapRestoreEntries(t *testing.T) {
	t.Parallel()

	msgs, err := mapRestoreEntries(validRestoreEntries())
	if err != nil {
		t.Fatalf("mapRestoreEntries() error = %v", err)
	}
	if len(msgs) != 3 {
		t.Fatalf("mapped messages = %d, want 3", len(msgs))
	}
	if msgs[0].Role != "system" || !msgs[0].Compact || msgs[0].Content != "dense summary" {
		t.Errorf("mapped[0] = %+v, want the compacted system message", msgs[0])
	}
	if msgs[1].Role != "assistant" || msgs[2].Role != "assistant" {
		t.Errorf("mapped roles = %s/%s, want assistant/assistant", msgs[1].Role, msgs[2].Role)
	}
}
