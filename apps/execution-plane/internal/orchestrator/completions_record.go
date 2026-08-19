package orchestrator

import (
	"time"

	"github.com/digitalygo/envai-api/apps/execution-plane/internal/completions"
)

// RecordFromCompletion maps a terminal orchestrator Completion to the
// metadata-only completions.Record persisted by the writer. The user is not
// carried by Completion, so it is passed separately. DurationMs is derived
// from StartedAt/FinishedAt; finished_at, duration_ms and finish_reason stay
// NULL on the running record (FinishedAt zero). ContentHash is not computed
// in M8 and stays nil.
func RecordFromCompletion(c Completion, userID string) completions.Record {
	var finishedAt *time.Time
	var durationMs *int64
	if !c.FinishedAt.IsZero() {
		t := c.FinishedAt
		finishedAt = &t
		if !c.StartedAt.IsZero() && c.FinishedAt.After(c.StartedAt) {
			d := c.FinishedAt.Sub(c.StartedAt).Milliseconds()
			durationMs = &d
		}
	}
	return completions.Record{
		ID:                c.ID,
		WorkspaceID:       c.WorkspaceID,
		ChatID:            c.ChatID,
		TeamID:            c.TeamID,
		UserID:            userID,
		ModelOrchestrator: c.Model,
		ModelsSubagents:   append([]string(nil), c.SubagentModels...),
		StartedAt:         c.StartedAt,
		FinishedAt:        finishedAt,
		DurationMs:        durationMs,
		Usage: completions.Usage{
			PromptTokens:     c.Usage.PromptTokens,
			CompletionTokens: c.Usage.CompletionTokens,
			SpriteCPUMs:      c.Usage.SpriteCPUMs,
			SpriteRAMGBMs:    c.Usage.SpriteRAMGBMs,
		},
		CostCents:    c.CostCents,
		Status:       c.Status,
		FinishReason: c.FinishReason,
	}
}
