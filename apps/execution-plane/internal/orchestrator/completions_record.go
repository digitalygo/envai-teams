package orchestrator

import (
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/completions"
)

func RecordFromCompletion(c Completion) completions.Record {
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
		ProtocolVersion:   c.ProtocolVersion,
		ContextSummary:    c.ContextSummary,
		ID:                c.ID,
		ProjectID:         c.ProjectID,
		APIKeyID:          c.APIKeyID,
		WorkspaceID:       c.WorkspaceID,
		ChatID:            c.ChatID,
		TeamID:            c.TeamID,
		ModelOrchestrator: c.Model,
		ModelsSubagents:   append([]string(nil), c.SubagentModels...),
		StartedAt:         c.StartedAt,
		FinishedAt:        finishedAt,
		DurationMs:        durationMs,
		Usage: completions.Usage{
			PromptTokens:     c.Usage.PromptTokens,
			CompletionTokens: c.Usage.CompletionTokens,
			ToolCalls:        c.Usage.ToolCalls,
			SpriteCPUMs:      c.Usage.SpriteCPUMs,
			SpriteRAMGBMs:    c.Usage.SpriteRAMGBMs,
		},
		CostUnknown:        c.CostUnknown,
		CostUSD:            c.CostUSD,
		Status:             c.Status,
		FinishReason:       c.FinishReason,
		Anonymize:          c.Anonymize,
		DictionaryRevision: c.DictionaryRevision,
	}
}
