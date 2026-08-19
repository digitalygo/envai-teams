package completions

import "time"

// Status values of a completion record. They mirror the runtime statuses of
// internal/orchestrator and the ATP completion lifecycle.
const (
	StatusRunning   = "running"
	StatusSucceeded = "succeeded"
	StatusFailed    = "failed"
	StatusCanceled  = "canceled"
)

// FinishReason values of a completion record, aligned with the runtime
// finish reasons (stop/error/canceled).
const (
	FinishStop     = "stop"
	FinishError    = "error"
	FinishCanceled = "canceled"
)

// Usage aggregates the resource usage of one completion: LLM tokens (all
// models of the run summed together) and Sprite runtime (CPU milliseconds,
// RAM GB-ms). The runtime does not split tokens per model, so the LLM side is
// priced with the orchestrator model rate on the aggregate (see Pricing.Cost).
type Usage struct {
	PromptTokens     int
	CompletionTokens int
	SpriteCPUMs      int64
	SpriteRAMGBMs    int64
}

// Record is one metadata-only completion row, mirroring the completions
// table columns. Pointer fields are NULL when nil.
type Record struct {
	ID                string
	WorkspaceID       string
	ChatID            string
	TeamID            string
	UserID            string
	ModelOrchestrator string
	ModelsSubagents   []string
	StartedAt         time.Time
	FinishedAt        *time.Time
	DurationMs        *int64
	Usage             Usage
	CostCents         int64
	Status            string
	FinishReason      string
	ContentHash       *string
}
