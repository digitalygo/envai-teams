package chat

import (
	"context"
	"encoding/json"
	"log"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/chatcontext"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/trace"
)

// contextWriteTimeout bounds one chat_contexts upsert; a slow database never
// blocks the stream, the write is best-effort.
const contextWriteTimeout = 5 * time.Second

// EventTracer receives one sanitized event trace record, best-effort.
// Implementations (trace.AsyncWriter) must never block the chat: the record
// is dropped and counted when the persistence queue is full or the write
// fails.
type EventTracer interface {
	Trace(rec trace.Record)
	// Close flushes pending records and stops background work; it is called
	// once on gateway shutdown.
	Close()
}

// ContextStore persists and loads the orchestrator conversation context of a
// chat. Implementations (chatcontext.Store) write through pgbouncer with the
// limited Go role; the table is owned by the control plane.
type ContextStore interface {
	Load(ctx context.Context, projectID, workspaceID, chatID string) (chatcontext.Row, error)
	Upsert(ctx context.Context, projectID, workspaceID, chatID string, context []byte, compactAtSeq *int64) error
}

type contextToolCall struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type contextEntry struct {
	Role                  string                   `json:"role"`
	Content               string                   `json:"content"`
	Compact               bool                     `json:"compact,omitempty"`
	Attachment            bool                     `json:"attachment,omitempty"`
	Files                 []attachments.NativeFile `json:"files,omitempty"`
	ToolCalls             []contextToolCall        `json:"tool_calls,omitempty"`
	ToolCallID            string                   `json:"tool_call_id,omitempty"`
	PIIPreparedTail       int                      `json:"pii_prepared_tail,omitempty"`
	PIIPreparedToolResult bool                     `json:"pii_prepared_tool_result,omitempty"`
	ProtectedContext      *ProtectedContext        `json:"protected_context,omitempty"`
}

// encodeContext serializes the orchestrator history into the chat_contexts
// JSON array shape.
func encodeContext(history []orchestrator.Message) ([]byte, error) {
	entries := make([]contextEntry, 0, len(history))
	for _, m := range history {
		entry := contextEntry{Role: m.Role, Content: m.Content, Compact: m.Compact, Attachment: m.Attachment, ToolCallID: m.ToolCallID, Files: append([]attachments.NativeFile(nil), m.Files...), PIIPreparedTail: m.PIIPreparedTail, PIIPreparedToolResult: m.PIIPreparedToolResult}
		for _, call := range m.ToolCalls {
			entry.ToolCalls = append(entry.ToolCalls, contextToolCall{ID: call.ID, Name: call.Name, Arguments: call.Arguments})
		}
		entries = append(entries, entry)
	}
	return json.Marshal(entries)
}

// decodeContext parses a persisted chat_contexts context back into
// orchestrator messages, restoring the compact marker on the synthetic
// system message.
func decodeContext(raw []byte) ([]orchestrator.Message, error) {
	var entries []contextEntry
	if err := json.Unmarshal(raw, &entries); err != nil {
		return nil, err
	}
	msgs := make([]orchestrator.Message, 0, len(entries))
	for _, e := range entries {
		message := orchestrator.Message{Role: e.Role, Content: e.Content, Compact: e.Compact, Attachment: e.Attachment, ToolCallID: e.ToolCallID, Files: append([]attachments.NativeFile(nil), e.Files...), PIIPreparedTail: e.PIIPreparedTail, PIIPreparedToolResult: e.PIIPreparedToolResult}
		for _, call := range e.ToolCalls {
			message.ToolCalls = append(message.ToolCalls, orchestrator.ToolCall{ID: call.ID, Name: call.Name, Arguments: call.Arguments})
		}
		msgs = append(msgs, message)
	}
	return msgs, nil
}

// contextSnapshot is one immutable view of the chat context, captured under
// c.mu and persisted asynchronously. seq orders snapshots so the newest
// write always lands last.
type contextSnapshot struct {
	seq          int64
	chatID       string
	projectID    string
	workspaceID  string
	context      []byte
	compactAtSeq *int64
}

// snapshotContextLocked captures the current history as a persistence
// snapshot. Callers hold c.mu.
func (c *Chat) snapshotContextLocked() contextSnapshot {
	raw, err := encodeContext(c.history)
	if err == nil && c.protectedSnapshot != nil {
		var entries []contextEntry
		if err = json.Unmarshal(raw, &entries); err == nil && len(entries) > 0 {
			metadata := *c.protectedSnapshot
			metadata.Dictionary = nil
			entries[0].ProtectedContext = &metadata
			raw, err = json.Marshal(entries)
		}
	}
	if err != nil {
		log.Printf("chat: encode context %s: %v", c.chatID, err)
		return contextSnapshot{}
	}
	c.snapSeq++
	return contextSnapshot{
		seq:          c.snapSeq,
		chatID:       c.chatID,
		projectID:    c.projectID,
		workspaceID:  c.workspaceID,
		context:      raw,
		compactAtSeq: nullableSeq(c.compactAtSeq),
	}
}

// persistContext upserts the snapshot into chat_contexts best-effort: the
// write runs in a goroutine with a timeout so a slow database never blocks
// the stream, serialized per chat and ordered by snapshot seq so a stale
// snapshot never overwrites a newer one. Failures are logged and counted;
// the caller never fails because of persistence.
func (c *Chat) persistContext(snap contextSnapshot) {
	if snap.context == nil || c.manager == nil {
		return
	}
	store := c.manager.cfg.ContextStore
	if store == nil {
		return
	}
	go c.persistContextNow(snap)
}

func (c *Chat) persistContextNow(snap contextSnapshot) {
	if snap.context == nil || c.manager == nil || c.manager.cfg.ContextStore == nil {
		return
	}

	c.ctxWriteMu.Lock()
	defer c.ctxWriteMu.Unlock()
	// Skip when a newer snapshot already landed while we queued.
	c.mu.Lock()
	if c.invalidated || snap.seq <= c.lastContextWritten {
		c.mu.Unlock()
		return
	}
	c.mu.Unlock()
	ctx, cancel := context.WithTimeout(c.lifecycleCtx, contextWriteTimeout)
	defer cancel()
	if err := c.manager.cfg.ContextStore.Upsert(ctx, snap.projectID, snap.workspaceID, snap.chatID, snap.context, snap.compactAtSeq); err != nil {
		log.Printf("chat: persist context %s: %v", snap.chatID, err)
		return
	}
	c.mu.Lock()
	if !c.invalidated && snap.seq > c.lastContextWritten {
		c.lastContextWritten = snap.seq
	}
	c.mu.Unlock()
}

// traceRecord builds the sanitized trace record of one buffered event: the
// row id is the event's own evt_ id.
func (c *Chat) traceRecord(e orchestrator.Event) trace.Record {
	data := trace.Sanitize(e.Payload)
	if e.Type == orchestrator.EventChatTitleUpdated {
		delete(data, "title")
	}
	if e.Type == orchestrator.EventTurnAnonymizationFinished {
		delete(data, "status")
	}
	rec := trace.Record{
		ID:            e.ID,
		ProjectID:     e.ProjectID,
		APIKeyID:      e.APIKeyID,
		ActorAPIKeyID: e.ActorAPIKeyID,
		ChatID:        e.ChatID,
		WorkspaceID:   c.workspaceID,
		Seq:           e.Seq,
		TurnID:        e.TurnID,
		Type:          e.Type,
		Ts:            e.Timestamp,
		Data:          data,
	}
	if e.Agent != nil {
		if raw, err := json.Marshal(e.Agent); err == nil {
			rec.Agent = raw
		}
	}
	return rec
}

func nullableSeq(seq int64) *int64 {
	if seq <= 0 {
		return nil
	}
	v := seq
	return &v
}
