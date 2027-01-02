// Package trace persists the per-chat event trace of the execution plane:
// every event of every chat, metadata only, append only, never rewritten.
//
// A Record mirrors one row of the chat_events table owned by the control
// plane (DRC-envai-aaas-chat-execution-model.md, "Event trace"): the
// envelope (chat_id, seq, turn_id, type, ts, agent) plus a sanitized
// metadata payload. Sanitize strips every content-bearing field (text,
// delta, input, output, result, arguments, plan, summary, new_context,
// content) so the trace answers what happened, when, by which agent and at
// what cost, never what was said. The writer never migrates: the table is
// owned by the control plane.
//
// PGWriter is the pgx implementation backed by an idempotent INSERT ...
// ON CONFLICT (chat_id, seq) DO NOTHING, so a retried record is never
// duplicated nor rewritten. AsyncWriter wraps an Inserter in a bounded
// queue and a background flusher so a slow database never blocks the event
// stream: on overflow or write failure the record is dropped and counted.
package trace

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

// Record is one metadata-only event trace entry, ready to be persisted.
// ID is the event's own evt_ id (the chat layer reuses it as the row id,
// matching the string(31) primary key); Agent carries the JSON-encoded agent
// envelope (nil for events without an agent); Data is the sanitized metadata
// payload.
type Record struct {
	ID            string
	ProjectID     string
	APIKeyID      string
	ActorAPIKeyID string
	ChatID        string
	WorkspaceID   string
	Seq           int64
	TurnID        *string
	Type          string
	Ts            time.Time
	Agent         json.RawMessage
	Data          map[string]any
}

// keepKeys is the metadata whitelist applied to the TOP level of every event
// payload: everything else, including every content-bearing field, is
// dropped. The list is the one fixed by the chat execution model directive:
// usage, cost, finish reason, error code, call id, tool name, tool kind,
// status, duration, model, names, roles, ids and artifact metadata.
var keepKeys = map[string]bool{
	"usage":                      true,
	"cost":                       true,
	"cost_usd":                   true,
	"finish_reason":              true,
	"code":                       true,
	"call_id":                    true,
	"tool_name":                  true,
	"kind":                       true,
	"status":                     true,
	"duration_ms":                true,
	"duration":                   true,
	"reason":                     true,
	"model":                      true,
	"reasoning_effort":           true,
	"requested_reasoning_effort": true,
	"name":                       true,
	"role":                       true,
	"mode":                       true,
	"title":                      true,
	"source":                     true,
	"cron_id":                    true,
	"occurrence_id":              true,
	"scheduled_at":               true,
	"delivered_at":               true,
	"target_mode":                true,
	"dispatch_mode":              true,
	"parent_id":                  true,
	"instance_id":                true,
	"child_instance_id":          true,
	"artifact_id":                true,
	"media_type":                 true,
	"size":                       true,
	// signature keeps the key id of a client tool request while the sig is
	// stripped by the content blacklist; is_error is the boolean error flag
	// of a client tool result (metadata, like status/code).
	"signature": true,
	"is_error":  true,
	"scope":     true,
	"currency":  true,
	"reset_at":  true,
	"amount":    true,
	"remaining": true,
}

// excludeKeys is the content blacklist applied at EVERY nesting level: the
// named fields are dropped wherever they appear, so content never leaks into
// the trace even inside a kept subtree.
var excludeKeys = map[string]bool{
	"text":        true,
	"delta":       true,
	"input":       true,
	"output":      true,
	"result":      true,
	"arguments":   true,
	"args":        true,
	"plan":        true,
	"summary":     true,
	"new_context": true,
	"content":     true,
	// sig is the base64url EdDSA signature of a client tool request: never
	// persisted (the signature authenticates the wire event, not the trace).
	"sig": true,
}

// Sanitize returns the metadata-only view of an event payload: top-level
// fields not in the keep list are dropped, content-bearing fields are
// dropped at any depth, and everything else (numbers, statuses, ids, nested
// usage objects) is preserved. The result is safe to persist in
// chat_events.data.
func Sanitize(data map[string]any) map[string]any {
	return sanitizeMap(data, true)
}

func sanitizeMap(m map[string]any, top bool) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		if top && !keepKeys[k] {
			continue
		}
		if excludeKeys[k] {
			continue
		}
		if k == "reasoning_effort" || k == "requested_reasoning_effort" {
			effort, ok := v.(string)
			if !ok {
				continue
			}
			switch effort {
			case "default", "none", "minimal", "low", "medium", "high", "xhigh", "max":
				out[k] = effort
			}
			continue
		}
		out[k] = sanitizeValue(v)
	}
	return out
}

func sanitizeValue(v any) any {
	switch t := v.(type) {
	case map[string]any:
		return sanitizeMap(t, false)
	case []any:
		out := make([]any, len(t))
		for i, e := range t {
			out[i] = sanitizeValue(e)
		}
		return out
	default:
		return v
	}
}

// DBTX is the pgx surface used by PGWriter. It is satisfied by
// *pgxpool.Pool and by pgxmock in tests.
type DBTX interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// Inserter persists one trace record. Implementations must be safe for
// concurrent use; Insert is best-effort from the async writer (errors are
// dropped and counted, never propagated to the event stream).
type Inserter interface {
	Insert(ctx context.Context, rec Record) error
}

// PGWriter inserts trace records into chat_events through pgbouncer with the
// limited Go role. It never migrates: the table is owned by the control
// plane.
type PGWriter struct {
	db DBTX
}

// NewPGWriter returns a PGWriter persisting through db.
func NewPGWriter(db DBTX) *PGWriter {
	return &PGWriter{db: db}
}

const insertEvent = `INSERT INTO chat_events (id, project_id, api_key_id, actor_api_key_id, chat_id, workspace_id, seq, turn_id, type, ts, agent, data)
VALUES ($1, $2, $3, NULLIF($4,''), $5, $6, $7, $8, $9, $10, $11, $12)
ON CONFLICT (chat_id, seq) DO NOTHING`

// Insert persists one sanitized record. The row id is the event's own id
// (evt_<ulid>, within the string(31) primary key); a record whose
// (chat_id, seq) already exists is a duplicate retry and is ignored.
func (w *PGWriter) Insert(ctx context.Context, rec Record) error {
	data, err := json.Marshal(rec.Data)
	if err != nil {
		return fmt.Errorf("trace: marshal data: %w", err)
	}
	if string(data) == "null" {
		data = []byte(`{}`)
	}
	if rec.ID == "" {
		return errors.New("trace: record id is required")
	}
	// Normalize a nil agent to SQL NULL (a typed nil json.RawMessage would
	// otherwise reach pgx as a non-nil empty slice).
	var agent any
	if len(rec.Agent) > 0 {
		agent = rec.Agent
	}
	if rec.ProjectID == "" || rec.APIKeyID == "" {
		return errors.New("trace: project and api key attribution is required")
	}
	_, err = w.db.Exec(ctx, insertEvent,
		rec.ID, rec.ProjectID, rec.APIKeyID, rec.ActorAPIKeyID, rec.ChatID,
		rec.WorkspaceID, rec.Seq, rec.TurnID, rec.Type, rec.Ts, agent, data,
	)
	if err != nil {
		return fmt.Errorf("trace: write seq %d chat %s: %w", rec.Seq, rec.ChatID, err)
	}
	return nil
}
