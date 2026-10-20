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
	Load(ctx context.Context, chatID string) (chatcontext.Row, error)
	Upsert(ctx context.Context, chatID, workspaceID string, context []byte, compactAtSeq *int64) error
}

// contextEntry is one persisted orchestrator message: role/content plus the
// compaction marker carried by the synthetic system message of a compacted
// context. Tool-call fidelity is intentionally NOT persisted: assistant
// tool calls and role=tool bindings live only in the in-memory turn history
// (provider wire fidelity, see openrouter.go) while chat_contexts keeps the
// role/content shape, so a hydrated chat restarts a turn without the tool
// loop context of the previous turn.
type contextEntry struct {
	Role       string                   `json:"role"`
	Content    string                   `json:"content"`
	Compact    bool                     `json:"compact,omitempty"`
	Attachment bool                     `json:"attachment,omitempty"`
	Files      []attachments.NativeFile `json:"files,omitempty"`
}

// encodeContext serializes the orchestrator history into the chat_contexts
// JSON array shape.
func encodeContext(history []orchestrator.Message) ([]byte, error) {
	entries := make([]contextEntry, 0, len(history))
	for _, m := range history {
		entries = append(entries, contextEntry{Role: m.Role, Content: m.Content, Compact: m.Compact, Attachment: m.Attachment, Files: m.Files})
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
		msgs = append(msgs, orchestrator.Message{Role: e.Role, Content: e.Content, Compact: e.Compact, Attachment: e.Attachment, Files: e.Files})
	}
	return msgs, nil
}

// contextSnapshot is one immutable view of the chat context, captured under
// c.mu and persisted asynchronously. seq orders snapshots so the newest
// write always lands last.
type contextSnapshot struct {
	seq          int64
	chatID       string
	workspaceID  string
	context      []byte
	compactAtSeq *int64
}

// snapshotContextLocked captures the current history as a persistence
// snapshot. Callers hold c.mu.
func (c *Chat) snapshotContextLocked() contextSnapshot {
	raw, err := encodeContext(c.history)
	if err != nil {
		log.Printf("chat: encode context %s: %v", c.chatID, err)
		return contextSnapshot{}
	}
	c.snapSeq++
	return contextSnapshot{
		seq:          c.snapSeq,
		chatID:       c.chatID,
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
	go func() {
		c.ctxWriteMu.Lock()
		defer c.ctxWriteMu.Unlock()
		// Skip when a newer snapshot already landed while we queued.
		c.mu.Lock()
		if snap.seq <= c.lastContextWritten {
			c.mu.Unlock()
			return
		}
		c.mu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), contextWriteTimeout)
		defer cancel()
		if err := store.Upsert(ctx, snap.chatID, snap.workspaceID, snap.context, snap.compactAtSeq); err != nil {
			log.Printf("chat: persist context %s: %v", snap.chatID, err)
			return
		}
		c.mu.Lock()
		if snap.seq > c.lastContextWritten {
			c.lastContextWritten = snap.seq
		}
		c.mu.Unlock()
	}()
}

// traceRecord builds the sanitized trace record of one buffered event: the
// row id is the event's own evt_ id.
func (c *Chat) traceRecord(e orchestrator.Event) trace.Record {
	data := trace.Sanitize(e.Payload)
	if e.Type == orchestrator.EventChatTitleUpdated {
		delete(data, "title")
	}
	rec := trace.Record{
		ID:          e.ID,
		ChatID:      e.ChatID,
		WorkspaceID: c.workspaceID,
		Seq:         e.Seq,
		TurnID:      e.TurnID,
		Type:        e.Type,
		Ts:          e.Timestamp,
		Data:        data,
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
