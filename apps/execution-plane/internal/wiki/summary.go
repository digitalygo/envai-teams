package wiki

import (
	"context"
	"errors"
)

const (
	DefaultSummaryModel         = "scaledown/summarize"
	DefaultSummaryPromptVersion = "wiki-summary-v1"
)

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
