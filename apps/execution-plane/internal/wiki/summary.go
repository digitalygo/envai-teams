package wiki

import (
	"context"
	"errors"
	"sync"
	"time"
)

const (
	DefaultSummaryModel         = "scaledown/summarize"
	FallbackSummaryModel        = "mistralai/mistral-5-flash"
	DefaultSummaryPromptVersion = "wiki-summary-v2"
)

var ErrSummaryPrimaryUnavailable = errors.New("wiki: summary provider unavailable; new source intents may use approved fallback")

var ErrSummaryOutcomeUnknown = errors.New("wiki: summary provider outcome unknown; do not replay automatically")

type SummaryCheckpoint struct {
	Status         string `json:"status"`
	Invoke         bool   `json:"invoke"`
	OwnerNonce     string `json:"owner_nonce"`
	SourceChecksum string `json:"source_checksum"`
	SourceRevision int64  `json:"source_revision"`
	Model          string `json:"model"`
	PromptVersion  string `json:"prompt_version"`
	InvocationID   string `json:"invocation_id"`
	Description    string `json:"description"`
	ErrorCode      string `json:"error_code"`
}

type SummaryRequest struct {
	FileID         string
	SourceChecksum string
	SourceRevision int64
	Content        string
	Model          string
	PromptVersion  string
}

type SummaryResult struct {
	Description  string
	InvocationID string
	Model        string
}

type Summarizer interface {
	Summarize(context.Context, Actor, SummaryRequest) (SummaryResult, error)
}

func (s *Service) BeginSummary(ctx context.Context, actor Actor, fileID, model, promptVersion string, invocable bool) (SummaryCheckpoint, error) {
	var checkpoint SummaryCheckpoint
	err := s.Domain.Call(ctx, actor, "begin_source_summary", map[string]any{"file_id": fileID, "model": model, "prompt_version": promptVersion, "invocable": invocable}, &checkpoint)
	return checkpoint, err
}

func (s *Service) CompleteSummary(ctx context.Context, actor Actor, fileID, nonce, checksum, invocationID, description, model, promptVersion string) (SummaryCheckpoint, error) {
	var checkpoint SummaryCheckpoint
	err := s.Domain.Call(ctx, actor, "complete_source_summary", map[string]any{"file_id": fileID, "owner_nonce": nonce, "source_checksum": checksum, "invocation_id": invocationID, "description": description, "model": model, "prompt_version": promptVersion}, &checkpoint)
	return checkpoint, err
}

func (s *Service) FailSummary(ctx context.Context, actor Actor, fileID, nonce, checksum, status, invocationID, errorCode, model, promptVersion string) (SummaryCheckpoint, error) {
	var checkpoint SummaryCheckpoint
	err := s.Domain.Call(ctx, actor, "fail_source_summary", map[string]any{"file_id": fileID, "owner_nonce": nonce, "source_checksum": checksum, "status": status, "invocation_id": invocationID, "error_code": errorCode, "model": model, "prompt_version": promptVersion}, &checkpoint)
	return checkpoint, err
}

// SummaryAvailability is a bounded local circuit for the next new source
// intent only. It never retries a checkpoint; the control plane retains all
// historical bindings. A process restart resets the circuit, not checkpoints.
type SummaryAvailability struct {
	ForceFallback    bool
	Available        func(context.Context, string) (bool, error)
	Cooldown         time.Duration
	mu               sync.Mutex
	unavailableUntil time.Time
	now              func() time.Time
}

func (a *SummaryAvailability) clock() time.Time {
	if a.now != nil {
		return a.now()
	}
	return time.Now()
}
func (a *SummaryAvailability) Select(primary string) string {
	if a == nil || primary != DefaultSummaryModel {
		return primary
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.ForceFallback || a.clock().Before(a.unavailableUntil) {
		return FallbackSummaryModel
	}
	return primary
}

// SelectFor checks the existing authoritative local catalog before opening a
// fresh paid intent. A catalog failure authorizes neither a primary nor a
// fallback call; an already bound checkpoint may still be recovered.
func (a *SummaryAvailability) SelectFor(ctx context.Context, primary string) (string, bool) {
	selected := a.Select(primary)
	if a == nil || a.Available == nil {
		return selected, true
	}
	available, err := a.Available(ctx, selected)
	if err != nil {
		return selected, false
	}
	if available {
		return selected, true
	}
	if selected != DefaultSummaryModel {
		return selected, false
	}
	available, err = a.Available(ctx, FallbackSummaryModel)
	return FallbackSummaryModel, err == nil && available
}

func (a *SummaryAvailability) RecordFailure(model string, err error) {
	if a == nil || model != DefaultSummaryModel || !errors.Is(err, ErrSummaryOutcomeUnknown) && !errors.Is(err, ErrSummaryPrimaryUnavailable) {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	cooldown := a.Cooldown
	if cooldown <= 0 {
		cooldown = 5 * time.Minute
	}
	a.unavailableUntil = a.clock().Add(cooldown)
}
