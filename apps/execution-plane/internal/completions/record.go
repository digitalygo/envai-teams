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
// models of the turn summed together), the LLM cost in USD reported by the
// provider (OpenRouter usage.cost), Sprite runtime (CPU milliseconds, RAM
// GB-ms) and the number of tool invocations.
type Usage struct {
	PromptTokens     int
	CompletionTokens int
	ToolCalls        int
	SpriteCPUMs      int64
	SpriteRAMGBMs    int64
	CostUSD          float64
}

// Record is one metadata-only completion row, mirroring the completions
// table columns. Pointer fields are NULL when nil.
type Record struct {
	ProtocolVersion   int `json:"protocol_version,omitempty"`
	ID                string
	ProjectID         string
	APIKeyID          string
	WorkspaceID       string
	ChatID            string
	TeamID            string
	ModelOrchestrator string
	ModelsSubagents   []string
	StartedAt         time.Time
	FinishedAt        *time.Time
	DurationMs        *int64
	Usage             Usage
	// CostUSD is the total completion cost in USD: LLM cost from OpenRouter
	// usage.cost plus Sprite runtime priced at the Fly.io rates.
	CostUnknown        bool
	CostUSD            float64
	Status             string
	FinishReason       string
	ContentHash        *string
	Anonymize          bool   `json:"anonymize,omitempty"`
	DictionaryRevision int64  `json:"dictionary_revision,omitempty"`
	ContextSummary     bool   `json:"context_summary,omitempty"`
	ContextDigest      string `json:"-"`
}
