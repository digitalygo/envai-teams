package wiki

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/decisions"
)

type FileRunner interface {
	RunFile(context.Context, Actor, AssignedFile) error
}

type Worker struct {
	Queue                *Queue
	Service              *Service
	Runner               FileRunner
	Summarizer           Summarizer
	SummaryModel         string
	SummaryPromptVersion string
	SummaryAvailability  *SummaryAvailability
	PollInterval         time.Duration
	OnError              func(error)
}

func (w *Worker) Run(ctx context.Context) {
	interval := w.PollInterval
	if interval <= 0 {
		interval = time.Second
	}
	for ctx.Err() == nil {
		operation, err := w.Queue.Claim(ctx)
		if err == nil && operation != nil {
			err = w.Process(ctx, operation)
		}
		if err != nil && w.OnError != nil {
			w.OnError(err)
		}
		if operation != nil && err == nil {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(interval):
		}
	}
}

func (w *Worker) Process(ctx context.Context, operation *Operation) error {
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	heartbeatDone := make(chan struct{})
	heartbeatErr := make(chan error, 1)
	heartbeatActor := operation.Actor
	go func() {
		defer close(heartbeatDone)
		interval := time.Duration(w.Queue.leaseSeconds()) * time.Second / 6
		if interval < time.Millisecond {
			interval = time.Millisecond
		}
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-runCtx.Done():
				return
			case <-ticker.C:
				if err := w.Queue.Heartbeat(runCtx, heartbeatActor); err != nil {
					heartbeatErr <- err
					cancel()
					return
				}
			}
		}
	}()
	defer func() { cancel(); <-heartbeatDone }()
	phases := []string{operation.Kind}
	if operation.Kind == "sync" {
		phases = []string{"inbox", "outbox"}
	}
	for _, phase := range phases {
		if err := runCtx.Err(); err != nil {
			return err
		}
		files, err := w.Queue.Snapshot(runCtx, operation, phase)
		if err != nil {
			return err
		}
		if operation.Exhausted {
			for _, file := range files {
				if file.Status != "succeeded" && file.Status != "withdrawn" && file.Status != "failed" {
					if phase == "inbox" {
						recovered, recoverErr := w.recoverInbox(runCtx, operation.Actor, file)
						if recoverErr == nil && recovered {
							continue
						}
					}
					if phase == "outbox" {
						cleaned, cleanErr := w.Queue.CleaningConfirmed(runCtx, operation.Actor, file.ID)
						if cleanErr == nil && cleaned {
							var result Outcome
							if confirmErr := w.Service.Domain.Call(runCtx, operation.Actor, "confirm_outbox_file", map[string]any{"file_id": file.ID}, &result); confirmErr == nil {
								if err = w.Queue.SetFileStatus(runCtx, operation.Actor, file.ID, "succeeded", ""); err != nil {
									return err
								}
								continue
							}
						}
					}
					if err = w.Queue.SetFileStatus(runCtx, operation.Actor, file.ID, "deferred", "technical_attempts_exhausted"); err != nil {
						return err
					}
				}
			}
		} else if phase == "inbox" {
			err = w.inbox(runCtx, operation, files)
		} else {
			err = w.outbox(runCtx, operation, files)
		}
		if errors.Is(err, ErrLeaseLost) || runCtx.Err() != nil {
			return errors.Join(err, runCtx.Err())
		}
		if err != nil {
			if w.OnError != nil {
				w.OnError(err)
			}
			latest, readErr := w.Queue.Files(runCtx, operation.Actor)
			if readErr != nil {
				return readErr
			}
			for _, file := range latest {
				if file.Status == "pending" || file.Status == "running" {
					if phase == "inbox" {
						recovered, recoverErr := w.recoverInbox(runCtx, operation.Actor, file)
						if recoverErr == nil && recovered {
							continue
						}
					}
					if updateErr := w.Queue.SetFileStatus(runCtx, operation.Actor, file.ID, "deferred", ErrorCode(err)); updateErr != nil {
						return updateErr
					}
				}
			}
		}
		if err = w.Queue.FinishPhase(runCtx, operation, phase); err != nil {
			return err
		}
	}
	status := "completed"
	for _, phase := range operation.Phases {
		if phase.Status == "failed" {
			status = "failed"
		}
	}
	select {
	case err := <-heartbeatErr:
		return err
	default:
	}
	return w.Service.Domain.Call(runCtx, operation.Actor, "finish_operation", map[string]any{"status": status, "phases": operation.Phases}, nil)
}

func (w *Worker) inbox(ctx context.Context, operation *Operation, files []AssignedFile) error {
	for _, file := range files {
		if file.Status == "succeeded" || file.Status == "withdrawn" || file.Status == "failed" {
			continue
		}
		recovered, err := w.recoverInbox(ctx, operation.Actor, file)
		if err != nil {
			status, code := inboxFailureOutcome(err)
			if setErr := w.Queue.SetFileStatus(ctx, operation.Actor, file.ID, status, code); setErr != nil {
				return setErr
			}
			continue
		}
		if recovered {
			continue
		}
		if file.Status == "running" || file.ClassificationStatus == "submitting" {
			if err = w.Queue.SetFileStatus(ctx, operation.Actor, file.ID, "deferred", "provider_outcome_unknown"); err != nil {
				return err
			}
			continue
		}
		if err = w.processInboxFile(ctx, operation, file); err != nil {
			if errors.Is(err, ErrLeaseLost) || ctx.Err() != nil {
				return errors.Join(err, ctx.Err())
			}
			return err
		}
	}
	return nil
}

func (w *Worker) processInboxFile(ctx context.Context, operation *Operation, file AssignedFile) error {
	actor := operation.Actor
	actor.FileID = file.ID
	var catalog Categories
	if err := w.Service.Domain.Call(ctx, actor, "list_categories", map[string]any{}, &catalog); err != nil {
		return err
	}
	activeCategories := map[string]bool{}
	for _, category := range catalog.Categories {
		activeCategories[category.ID] = true
	}
	needsClassification := file.ClassificationStatus != "new_category" && (file.ClassificationStatus != "assigned" || !activeCategories[file.CategoryID])
	if needsClassification {
		document, err := w.Service.ReadSource(ctx, actor, map[string]any{"file_id": file.ID})
		if err != nil {
			status, code := inboxFailureOutcome(err)
			return w.failInboxFile(ctx, actor, file, status, code)
		}
		input := ClassificationDocument{FileID: file.ID, Path: file.Path, Content: document.Content}
		if err = w.Queue.MarkClassifying(ctx, actor, []ClassificationDocument{input}); err != nil {
			return err
		}
		reclassify := file.ClassificationStatus == "assigned"
		classified, err := w.Service.Classifier.Classify(ctx, actor, catalog, []ClassificationDocument{input}, reclassify)
		if err != nil {
			code := "classification_unavailable"
			if errors.Is(err, decisions.ErrOutcomeUnknown) {
				code = "classification_outcome_unknown"
			}
			return w.failInboxFile(ctx, actor, file, "deferred", code)
		}
		if err = w.Queue.SaveClassifications(ctx, actor, classified); err != nil {
			return err
		}
		file.CategoryID = classified[0].CategoryID
		file.ClassificationStatus = "assigned"
		if classified[0].NewCategory {
			file.ClassificationStatus = "new_category"
		}
	}
	if !needsClassification && w.Summarizer != nil {
		if _, err := w.Service.ReadSource(ctx, actor, map[string]any{"file_id": file.ID}); err != nil {
			status, code := inboxFailureOutcome(err)
			return w.failInboxFile(ctx, actor, file, status, code)
		}
	}
	model := strings.TrimSpace(w.SummaryModel)
	promptVersion := strings.TrimSpace(w.SummaryPromptVersion)
	if model == "" {
		return w.failInboxFile(ctx, actor, file, "failed", "summary_model_unavailable")
	}
	if promptVersion == "" {
		return w.failInboxFile(ctx, actor, file, "failed", "summary_prompt_unavailable")
	}
	model, available := w.SummaryAvailability.SelectFor(ctx, model)
	checkpoint, err := w.Service.BeginSummary(ctx, actor, file.ID, model, promptVersion, w.Summarizer != nil && available)
	if err != nil {
		return w.handleInboxDomainFailure(ctx, actor, file, err)
	}
	description := checkpoint.Description
	switch checkpoint.Status {
	case "ready":
		if strings.TrimSpace(description) == "" {
			return w.failInboxFile(ctx, actor, file, "failed", "summary_checkpoint_invalid")
		}
	case "submitting":
		if !checkpoint.Invoke {
			return w.failInboxFile(ctx, actor, file, "deferred", summaryCheckpointErrorCode(checkpoint, "provider_outcome_unknown"))
		}
	case "outcome_unknown":
		return w.failInboxFile(ctx, actor, file, "deferred", summaryCheckpointErrorCode(checkpoint, "provider_outcome_unknown"))
	case "failed":
		return w.failInboxFile(ctx, actor, file, "failed", summaryCheckpointErrorCode(checkpoint, "summary_failed"))
	default:
		return w.failInboxFile(ctx, actor, file, "failed", "summary_checkpoint_invalid")
	}
	if checkpoint.Invoke {
		if checkpoint.Status != "submitting" || checkpoint.OwnerNonce == "" || len(checkpoint.OwnerNonce) > 64 || checkpoint.SourceChecksum == "" || checkpoint.SourceRevision <= 0 || checkpoint.Model != model || checkpoint.PromptVersion != promptVersion {
			return w.failInboxFile(ctx, actor, file, "failed", "summary_checkpoint_invalid")
		}
		document, readErr := w.Service.ReadSourceBound(ctx, actor, file.ID, checkpoint.SourceChecksum, checkpoint.SourceRevision)
		if readErr != nil {
			status, code := inboxFailureOutcome(readErr)
			return w.failInboxFile(ctx, actor, file, status, code)
		}
		if w.Summarizer == nil {
			return w.failInboxFile(ctx, actor, file, "failed", "summary_provider_unavailable")
		}
		result, summarizeErr := w.Summarizer.Summarize(ctx, actor, SummaryRequest{FileID: file.ID, SourceChecksum: checkpoint.SourceChecksum, SourceRevision: checkpoint.SourceRevision, Content: document.Content, Model: checkpoint.Model, PromptVersion: checkpoint.PromptVersion})
		if summarizeErr != nil {
			w.SummaryAvailability.RecordFailure(checkpoint.Model, summarizeErr)
			if ctx.Err() != nil {
				return errors.Join(summarizeErr, ctx.Err())
			}
			status, code := "failed", ErrorCode(summarizeErr)
			if code == "internal_error" {
				code = "summary_failed"
			}
			if errors.Is(summarizeErr, ErrSummaryOutcomeUnknown) {
				status, code = "outcome_unknown", "provider_outcome_unknown"
			}
			failed, failErr := w.Service.FailSummary(ctx, actor, file.ID, checkpoint.OwnerNonce, checkpoint.SourceChecksum, status, result.InvocationID, code, checkpoint.Model, checkpoint.PromptVersion)
			if failErr != nil {
				return w.handleInboxDomainFailure(ctx, actor, file, failErr)
			}
			if failed.Status != "ready" || strings.TrimSpace(failed.Description) == "" {
				stored := summaryCheckpointErrorCode(failed, code)
				if failed.Status == "failed" {
					return w.failInboxFile(ctx, actor, file, "failed", stored)
				}
				return w.failInboxFile(ctx, actor, file, "deferred", stored)
			}
			checkpoint = failed
			description = failed.Description
		} else {
			completed, completeErr := w.Service.CompleteSummary(ctx, actor, file.ID, checkpoint.OwnerNonce, checkpoint.SourceChecksum, result.InvocationID, result.Description, checkpoint.Model, checkpoint.PromptVersion)
			if completeErr != nil {
				return w.handleInboxDomainFailure(ctx, actor, file, completeErr)
			}
			if completed.Status != "ready" || completed.Description != result.Description {
				return w.failInboxFile(ctx, actor, file, "failed", "summary_checkpoint_invalid")
			}
			checkpoint = completed
			description = completed.Description
		}
	}
	if strings.TrimSpace(description) == "" {
		return w.failInboxFile(ctx, actor, file, "failed", "summary_checkpoint_invalid")
	}
	if file.ClassificationStatus == "assigned" && activeCategories[file.CategoryID] {
		var ignored any
		if err = w.Service.Domain.Call(ctx, actor, "upsert_raw_reference", map[string]any{"file_id": file.ID, "category_id": file.CategoryID, "description": description}, &ignored); err != nil {
			return w.handleInboxDomainFailure(ctx, actor, file, err)
		}
		var outcome Outcome
		if err = w.Service.Domain.Call(ctx, actor, "confirm_inbox_file", map[string]any{"path": file.Path}, &outcome); err != nil {
			return w.handleInboxDomainFailure(ctx, actor, file, err)
		}
		return w.Queue.SetFileStatus(ctx, actor, file.ID, outcome.Status, "")
	}
	if file.ClassificationStatus == "new_category" {
		if checkpoint.SourceChecksum == "" || checkpoint.SourceRevision <= 0 {
			return w.failInboxFile(ctx, actor, file, "failed", "summary_checkpoint_invalid")
		}
		if checkpoint.SourceRevision != file.Revision {
			return w.failInboxFile(ctx, actor, file, "failed", "summary_source_changed")
		}
		file.SourceChecksum = checkpoint.SourceChecksum
		file.Revision = checkpoint.SourceRevision
		file.SummaryDescription = description
		return w.runInboxFile(ctx, actor, file)
	}
	return w.failInboxFile(ctx, actor, file, "failed", "classification_unavailable")
}

func inboxFailureOutcome(err error) (string, string) {
	code := ErrorCode(err)
	switch code {
	case "source_withdrawn", "withdrawn":
		return "withdrawn", ""
	case "source_changed":
		return "failed", "summary_source_changed"
	case "source_unavailable", "not_found", "summary_source_changed", "summary_binding_mismatch", "summary_description_mismatch", "summary_description_invalid", "summary_invocation_invalid", "summary_error_invalid", "summary_checkpoint_invalid", "summary_ready_conflict", "summary_not_started", "summary_not_ready", "summary_provider_unavailable", "summary_model_unavailable", "summary_prompt_unavailable", "summary_model_mismatch", "summary_configuration_invalid", "summary_input_empty", "summary_input_too_large", "summary_output_invalid", "summary_output_too_large", "summary_invocation_missing", "summary_not_metered", "summary_provider_failed":
		return "failed", code
	default:
		return "deferred", code
	}
}

func summaryCheckpointErrorCode(checkpoint SummaryCheckpoint, fallback string) string {
	if code := strings.TrimSpace(checkpoint.ErrorCode); code != "" {
		return code
	}

	return fallback
}

func (w *Worker) failInboxFile(ctx context.Context, actor Actor, file AssignedFile, status, code string) error {
	return w.Queue.SetFileStatus(ctx, actor, file.ID, status, code)
}

func (w *Worker) handleInboxDomainFailure(ctx context.Context, actor Actor, file AssignedFile, err error) error {
	if ctx.Err() != nil {
		return errors.Join(err, ctx.Err())
	}
	code := ErrorCode(err)
	if code == "lease_lost" {
		return err
	}
	status, stored := inboxFailureOutcome(err)

	return w.failInboxFile(ctx, actor, file, status, stored)
}

func (w *Worker) recoverInbox(ctx context.Context, actor Actor, file AssignedFile) (bool, error) {
	var source Source
	err := w.Service.Domain.Call(ctx, actor, "resolve_source", map[string]any{"file_id": file.ID}, &source)
	if err != nil {
		if ErrorCode(err) == "source_unavailable" {
			var result Outcome
			if confirmErr := w.Service.Domain.Call(ctx, actor, "confirm_inbox_file", map[string]any{"path": file.Path}, &result); confirmErr == nil {
				return true, w.Queue.SetFileStatus(ctx, actor, file.ID, result.Status, "")
			}
		}
		if ErrorCode(err) == "source_withdrawn" || ErrorCode(err) == "withdrawn" {
			return true, w.Queue.SetFileStatus(ctx, actor, file.ID, "withdrawn", "")
		}
		return false, err
	}
	if source.HasReference {
		var result Outcome
		err = w.Service.Domain.Call(ctx, actor, "confirm_inbox_file", map[string]any{"path": file.Path}, &result)
		if err != nil {
			return false, err
		}
		return true, w.Queue.SetFileStatus(ctx, actor, file.ID, result.Status, "")
	}
	return false, nil
}

func (w *Worker) runInboxFile(ctx context.Context, actor Actor, file AssignedFile) error {
	if recovered, err := w.recoverInbox(ctx, actor, file); err != nil {
		return err
	} else if recovered {
		return nil
	}
	if err := w.Queue.SetFileStatus(ctx, actor, file.ID, "running", ""); err != nil {
		return err
	}
	runErr := w.Runner.RunFile(ctx, actor, file)
	recovered, err := w.recoverInbox(ctx, actor, file)
	if err == nil && recovered {
		return nil
	}
	if ctx.Err() != nil {
		return errors.Join(runErr, err, ctx.Err())
	}
	if errors.Is(err, ErrLeaseLost) {
		return errors.Join(runErr, err)
	}
	if runErr != nil {
		if errors.Is(runErr, ErrLeaseLost) || errors.Is(runErr, context.Canceled) || errors.Is(runErr, context.DeadlineExceeded) {
			return runErr
		}
		var problem *ReportedProblem
		if errors.As(runErr, &problem) {
			if problem == nil {
				return errInvalidReportedProblem
			}
			return w.Queue.SetFileReportedProblem(ctx, actor, file.ID, problem.Message)
		}
		code := ErrorCode(runErr)
		if code == "wiki_orchestrator_unavailable" {
			return runErr
		}
		if code == "internal_error" {
			code = "agent_failed"
		}
		return w.Queue.SetFileStatus(ctx, actor, file.ID, "deferred", code)
	}
	if err != nil {
		return w.Queue.SetFileStatus(ctx, actor, file.ID, "deferred", ErrorCode(err))
	}
	return w.Queue.SetFileStatus(ctx, actor, file.ID, "deferred", "missing_confirmation")
}

func (w *Worker) outbox(ctx context.Context, operation *Operation, files []AssignedFile) error {
	for start := 0; start < len(files); start += operation.OutboxBatchSize {
		end := min(start+operation.OutboxBatchSize, len(files))
		for _, file := range files[start:end] {
			if file.Status == "succeeded" || file.Status == "withdrawn" || file.Status == "failed" {
				continue
			}
			cleaned, err := w.Queue.CleaningConfirmed(ctx, operation.Actor, file.ID)
			if err != nil {
				return err
			}
			if cleaned {
				var result Outcome
				err = w.Service.Domain.Call(ctx, operation.Actor, "confirm_outbox_file", map[string]any{"file_id": file.ID}, &result)
				if err == nil {
					err = w.Queue.SetFileStatus(ctx, operation.Actor, file.ID, "succeeded", "")
				}
				if err != nil {
					if updateErr := w.Queue.SetFileStatus(ctx, operation.Actor, file.ID, "deferred", ErrorCode(err)); updateErr != nil {
						return updateErr
					}
				}
				continue
			}
			if file.Status == "running" {
				if err = w.Queue.SetFileStatus(ctx, operation.Actor, file.ID, "deferred", "provider_outcome_unknown"); err != nil {
					return err
				}
				continue
			}
			if err = w.Queue.SetFileStatus(ctx, operation.Actor, file.ID, "running", ""); err != nil {
				return err
			}
			err = w.Runner.RunFile(ctx, operation.Actor, file)
			if err != nil {
				if confirmed, checkErr := w.Queue.CleaningConfirmed(ctx, operation.Actor, file.ID); checkErr == nil && confirmed {
					var result Outcome
					if confirmErr := w.Service.Domain.Call(ctx, operation.Actor, "confirm_outbox_file", map[string]any{"file_id": file.ID}, &result); confirmErr == nil {
						if statusErr := w.Queue.SetFileStatus(ctx, operation.Actor, file.ID, "succeeded", ""); statusErr != nil {
							return statusErr
						}
						continue
					}
				}
				if ErrorCode(err) == "wiki_orchestrator_unavailable" {
					return err
				}
				if err = w.Queue.SetFileStatus(ctx, operation.Actor, file.ID, "deferred", "agent_failed"); err != nil {
					return err
				}
				continue
			}
			refreshed, err := w.Queue.Files(ctx, operation.Actor)
			if err != nil {
				return err
			}
			for _, current := range refreshed {
				if current.ID == file.ID && current.Status != "succeeded" {
					if err = w.Queue.SetFileStatus(ctx, operation.Actor, file.ID, "deferred", "missing_confirmation"); err != nil {
						return err
					}
				}
			}
		}
	}
	return nil
}
