package store

import (
	"errors"
	"time"

	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/provider"
)

// Sentinel errors returned by the store API.
var (
	ErrFileExists   = errors.New("store: file already exists")
	ErrFileNotFound = errors.New("store: file not found")
	ErrNotFound     = errors.New("store: record not found")
	// ErrStateMismatch is returned when an UpdateTaskState call supplies a `from`
	// state that does not match the task's current persisted state (compare-and-set
	// mismatch), so a stale writer can never overwrite the current persisted transition.
	ErrStateMismatch = errors.New("store: task state compare-and-set mismatch")
)

// Event is a persisted session/task event on the timeline.
type Event struct {
	ID        int64
	SessionID string
	Type      string
	TaskID    string
	Payload   string
	CreatedAt time.Time
}

// SessionMeta is the persisted session metadata exposed by the live views:
// workspace/chat identity, lifecycle status and timestamps.
type SessionMeta struct {
	ID          string
	WorkspaceID string
	ChatID      string
	Status      string
	CreatedAt   time.Time
	UpdatedAt   *time.Time
}

// Message is a persisted session message (user, assistant, tool, synthetic).
type Message struct {
	ID        int64
	SessionID string
	Role      string
	Content   string
	Synthetic bool
	CallIndex *int
	CreatedAt time.Time
}

// File is a virtual file row summary.
type File struct {
	SessionID   string
	Path        string
	Size        int
	ContentHash string
	Version     int
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// ProviderCall is a persisted provider call with usage, cost attribution and the
// real request window (started_at / finished_at) used to prove parallelism.
type ProviderCall struct {
	ID             int64
	SessionID      string
	TaskID         string
	RequestedModel string
	Model          string
	Usage          provider.Usage
	CostUSD        float64
	CostSource     provider.CostSource
	Note           string
	StartedAt      time.Time
	FinishedAt     time.Time
	CreatedAt      time.Time
}

// ResourceSample is a point-in-time process resource measurement. TotalAlloc is
// the cumulative bytes allocated by the Go runtime (monotonic, never decreasing)
// and RSSHighWater is the peak resident set size (VmHWM); RSS is the current
// resident set size (VmRSS). Together they expose both allocatable memory volume
// and peak physical footprint.
type ResourceSample struct {
	At           time.Time
	SessionID    string
	TaskID       string
	Goroutines   int64
	HeapAlloc    int64
	TotalAlloc   int64
	RSS          int64
	RSSHighWater int64
	CPUUser      float64
	CPUSystem    float64
}
