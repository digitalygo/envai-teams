package completions

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"
)

// Writer persists one completion record. Implementations must be safe for
// concurrent use; Write is best-effort from the runtime (errors are ignored
// so a persistence failure never fails the turn stream).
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

func NewPGWriter(db DBTX) *PGWriter {
	return &PGWriter{db: db}
}

const upsertCompletion = `INSERT INTO completions (
	id, project_id, api_key_id, workspace_id, chat_id, team_id, model_orchestrator,
	models_subagents, started_at, finished_at, duration_ms, usage,
	cost_usd, status, finish_reason, content_hash
) VALUES (
	$1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16
)
ON CONFLICT (id) DO UPDATE SET
	project_id = EXCLUDED.project_id,
	api_key_id = EXCLUDED.api_key_id,
	workspace_id = EXCLUDED.workspace_id,
	chat_id = EXCLUDED.chat_id,
	team_id = EXCLUDED.team_id,
	model_orchestrator = EXCLUDED.model_orchestrator,
	models_subagents = EXCLUDED.models_subagents,
	started_at = EXCLUDED.started_at,
	finished_at = EXCLUDED.finished_at,
	duration_ms = EXCLUDED.duration_ms,
	usage = EXCLUDED.usage,
	cost_usd = EXCLUDED.cost_usd,
	status = EXCLUDED.status,
	finish_reason = EXCLUDED.finish_reason,
	content_hash = EXCLUDED.content_hash
WHERE completions.project_id=EXCLUDED.project_id AND completions.api_key_id=EXCLUDED.api_key_id AND completions.workspace_id=EXCLUDED.workspace_id AND completions.chat_id=EXCLUDED.chat_id AND completions.team_id=EXCLUDED.team_id`

type usagePayload struct {
	PromptTokens     int   `json:"prompt_tokens"`
	CompletionTokens int   `json:"completion_tokens"`
	SpriteCPUMs      int64 `json:"sprite_cpu_ms"`
	SpriteRAMGBMs    int64 `json:"sprite_ram_gb_ms"`
}

func (w *PGWriter) Write(ctx context.Context, r Record) error {
	if r.ProjectID == "" || r.APIKeyID == "" {
		return ErrTurnClaim
	}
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

	tag, err := w.db.Exec(ctx, upsertCompletion,
		r.ID, r.ProjectID, r.APIKeyID, r.WorkspaceID, r.ChatID, r.TeamID,
		nullableString(r.ModelOrchestrator), modelsJSON, r.StartedAt,
		r.FinishedAt, r.DurationMs, usageJSON, nullableCost(r), r.Status,
		nullableString(r.FinishReason), r.ContentHash,
	)
	if err != nil {
		return fmt.Errorf("completions: write %s: %w", r.ID, err)
	}
	if tag.RowsAffected() != 1 {
		return ErrTurnClaim
	}
	return nil
}

func nullableString(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func nullableCost(record Record) any {
	if record.CostUnknown {
		return nil
	}
	return record.CostUSD
}
