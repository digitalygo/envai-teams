package chat

import (
	"errors"
	"strings"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
)

// ErrInvalidRestoreContext reports an orchestrator_context that does not
// follow the restore schema: the first entry must be kind "compacted" with
// non-blank content, every following entry kind "assistant" with non-blank
// content.
var ErrInvalidRestoreContext = errors.New("chat: invalid restore context")

// RestoreEntry is one element of a restore orchestrator_context: the first
// entry is kind "compacted" (becomes the system compact message), the
// following entries are kind "assistant" orchestrator messages. TurnID is
// correlation metadata of the entry and is not persisted.
type RestoreEntry struct {
	Kind       string
	TurnID     string
	Content    string
	Attachment bool
	Files      []attachments.NativeFile
	ToolCalls  []orchestrator.ToolCall
	ToolCallID string
}

// Restore replaces the in-memory conversation history with the client-held
// context: the compacted entry becomes a system message, the assistant
// entries become assistant messages, and the persisted context row is
// replaced (compact_at_seq null). With an active turn it answers
// ErrTurnInProgress; a malformed context answers ErrInvalidRestoreContext.
func (c *Chat) Restore(entries []RestoreEntry) error {
	msgs, err := mapRestoreEntries(entries)
	if err != nil {
		return err
	}
	c.mu.Lock()
	if c.invalidated {
		c.mu.Unlock()
		return ErrChatNotFound
	}
	if c.turnInProgress {
		c.mu.Unlock()
		return ErrTurnInProgress
	}
	c.history = cloneMessages(msgs)
	c.compactAtSeq = 0
	// The restored history size is unknown to the provider accounting, so
	// the compaction estimate falls back to the chars/4 history estimate.
	c.lastTurnPromptTokens = 0
	c.lastTurnHistoryLen = 0
	c.currentTurnID = ""
	c.lastActivity = time.Now()
	snap := c.snapshotContextLocked()
	c.mu.Unlock()
	c.persistContext(snap)
	return nil
}

// mapRestoreEntries validates the restore schema and maps the entries to
// orchestrator messages: [system(compact)] followed by the assistant
// messages.
func mapRestoreEntries(entries []RestoreEntry) ([]orchestrator.Message, error) {
	if len(entries) == 0 {
		return nil, ErrInvalidRestoreContext
	}
	first := entries[0]
	if first.Kind != "compacted" || strings.TrimSpace(first.Content) == "" {
		return nil, ErrInvalidRestoreContext
	}
	msgs := []orchestrator.Message{{Role: "system", Content: first.Content, Compact: true, Attachment: first.Attachment, Files: append([]attachments.NativeFile(nil), first.Files...), ToolCalls: append([]orchestrator.ToolCall(nil), first.ToolCalls...), ToolCallID: first.ToolCallID}}
	for _, e := range entries[1:] {
		if e.Kind != "assistant" || strings.TrimSpace(e.Content) == "" {
			return nil, ErrInvalidRestoreContext
		}
		msgs = append(msgs, orchestrator.Message{Role: "assistant", Content: e.Content, Attachment: e.Attachment, Files: append([]attachments.NativeFile(nil), e.Files...), ToolCalls: append([]orchestrator.ToolCall(nil), e.ToolCalls...), ToolCallID: e.ToolCallID})
	}
	return msgs, nil
}
