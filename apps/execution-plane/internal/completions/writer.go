package completions

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"
)

// Writer persists one completion record. Implementations must be safe for
// concurrent use; Write is best-effort from the runtime (errors are ignored
// so a persistence failure never fails the run stream).
type Writer interface {
	Write(ctx context.Context, r Record) error
}

// DBTX is the pgx surface used by PGWriter. It is satisfied by *pgxpool.Pool
// and by pgxmock in tests.
type DBTX interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// PGWriter writes completion records to Postgres through pgbouncer with the
// limited Go role (docs/envai-aaas-infra.md §6). It never migrates: the
// completions table is owned by the control plane.
type PGWriter struct {
	db DBTX
}

// NewPGWriter returns a PGWriter using db.
func NewPGWriter(db DBTX) *PGWriter {
	return &PGWriter{db: db}
}

// upsertCompletion is the idempotent metadata-only upsert: the same record
// can be written as running first and terminal later without duplication.
// finished_at, duration_ms and content_hash are NULL when the record is not
// terminal yet.
const upsertCompletion = `INSERT INTO completions (
	id, workspace_id, chat_id, team_id, user_id, model_orchestrator,
	models_subagents, started_at, finished_at, duration_ms, usage,
	cost_cents, status, finish_reason, content_hash
) VALUES (
	$1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15
)
ON CONFLICT (id) DO UPDATE SET
	workspace_id = EXCLUDED.workspace_id,
	chat_id = EXCLUDED.chat_id,
	team_id = EXCLUDED.team_id,
	user_id = EXCLUDED.user_id,
	model_orchestrator = EXCLUDED.model_orchestrator,
	models_subagents = EXCLUDED.models_subagents,
	started_at = EXCLUDED.started_at,
	finished_at = EXCLUDED.finished_at,
	duration_ms = EXCLUDED.duration_ms,
	usage = EXCLUDED.usage,
	cost_cents = EXCLUDED.cost_cents,
	status = EXCLUDED.status,
	finish_reason = EXCLUDED.finish_reason,
	content_hash = EXCLUDED.content_hash`

// usagePayload is the JSON shape of the usage jsonb column. Integers stay
// integers: encoding/json marshals int and int64 without a decimal point.
type usagePayload struct {
	PromptTokens     int   `json:"prompt_tokens"`
	CompletionTokens int   `json:"completion_tokens"`
	SpriteCPUMs      int64 `json:"sprite_cpu_ms"`
	SpriteRAMGBMs    int64 `json:"sprite_ram_gb_ms"`
}

// Write persists r with the idempotent upsert. models_subagents is serialized
// as a JSON array of strings and usage as the JSON object above; a nil
// models_subagents slice becomes [] (the column default), never null.
func (w *PGWriter) Write(ctx context.Context, r Record) error {
	models := r.ModelsSubagents
	if models == nil {
		models = []string{}
	}
	modelsJSON, err := json.Marshal(models)
	if err != nil {
		return fmt.Errorf("completions: marshal models_subagents: %w", err)
	}
	usageJSON, err := json.Marshal(usagePayload{
		PromptTokens:     r.Usage.PromptTokens,
		CompletionTokens: r.Usage.CompletionTokens,
		SpriteCPUMs:      r.Usage.SpriteCPUMs,
		SpriteRAMGBMs:    r.Usage.SpriteRAMGBMs,
	})
	if err != nil {
		return fmt.Errorf("completions: marshal usage: %w", err)
	}

	_, err = w.db.Exec(ctx, upsertCompletion,
		r.ID, r.WorkspaceID, r.ChatID, r.TeamID, r.UserID,
		nullableString(r.ModelOrchestrator), modelsJSON, r.StartedAt,
		r.FinishedAt, r.DurationMs, usageJSON, r.CostCents, r.Status,
		nullableString(r.FinishReason), r.ContentHash,
	)
	if err != nil {
		return fmt.Errorf("completions: write %s: %w", r.ID, err)
	}
	return nil
}

// nullableString maps an empty string to NULL (the column is nullable); any
// other value is passed through. time.Time and pointer args are passed
// through directly: pgx encodes a nil pointer as NULL.
func nullableString(s string) any {
	if s == "" {
		return nil
	}
	return s
}
