package wiki

import (
	"context"
	"errors"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/decisions"
)

type FileRunner interface {
	RunFile(context.Context, Actor, AssignedFile) error
}

type Worker struct {
	Queue        *Queue
	Service      *Service
	Runner       FileRunner
	PollInterval time.Duration
	OnError      func(error)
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
				if file.Status != "succeeded" && file.Status != "withdrawn" {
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
	pending := []AssignedFile{}
	for _, file := range files {
		if file.Status == "succeeded" || file.Status == "withdrawn" {
			continue
		}
		recovered, err := w.recoverInbox(ctx, operation.Actor, file)
		if err != nil {
			if updateErr := w.Queue.SetFileStatus(ctx, operation.Actor, file.ID, "failed", ErrorCode(err)); updateErr != nil {
				return updateErr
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
		pending = append(pending, file)
	}
	reclassify := false
	for len(pending) > 0 {
		var catalog Categories
		if err := w.Service.Domain.Call(ctx, operation.Actor, "list_categories", map[string]any{}, &catalog); err != nil {
			return err
		}
		activeCategories := map[string]bool{}
		for _, category := range catalog.Categories {
			activeCategories[category.ID] = true
		}
		for start := 0; start < len(pending); start += min(operation.InboxBatchSize, decisions.MaxQuestions) {
			end := min(start+min(operation.InboxBatchSize, decisions.MaxQuestions), len(pending))
			documents := []ClassificationDocument{}
			indices := []int{}
			for index := start; index < end; index++ {
				file := pending[index]
				if !reclassify && ((file.ClassificationStatus == "assigned" && activeCategories[file.CategoryID]) || file.ClassificationStatus == "new_category") {
					continue
				}
				doc, err := w.Service.ReadSource(ctx, operation.Actor, map[string]any{"file_id": file.ID})
				if err != nil {
					status := "failed"
					if ErrorCode(err) == "source_withdrawn" || ErrorCode(err) == "withdrawn" {
						status = "withdrawn"
					}
					if updateErr := w.Queue.SetFileStatus(ctx, operation.Actor, file.ID, status, ErrorCode(err)); updateErr != nil {
						return updateErr
					}
					pending[index].Status = status
					continue
				}
				documents = append(documents, ClassificationDocument{FileID: file.ID, Path: file.Path, Content: doc.Content})
				indices = append(indices, index)
			}
			if len(documents) == 0 {
				continue
			}
			if err := w.Queue.MarkClassifying(ctx, operation.Actor, documents); err != nil {
				return err
			}
			classified, err := w.Service.Classifier.Classify(ctx, operation.Actor, catalog, documents, reclassify)
			if err != nil {
				code := "classification_unavailable"
				if errors.Is(err, decisions.ErrOutcomeUnknown) {
					code = "classification_outcome_unknown"
				}
				return &DomainError{Code: code, Message: "classification batch could not be evaluated; sources remain resumable in inbox"}
			}
			if err = w.Queue.SaveClassifications(ctx, operation.Actor, classified); err != nil {
				return err
			}
			for n, index := range indices {
				pending[index].CategoryID = classified[n].CategoryID
				pending[index].ClassificationStatus = "assigned"
				if classified[n].NewCategory {
					pending[index].ClassificationStatus = "new_category"
				}
			}
		}
		residual := []AssignedFile{}
		for _, file := range pending {
			if file.Status == "failed" || file.Status == "withdrawn" {
				continue
			}
			if file.ClassificationStatus == "new_category" {
				residual = append(residual, file)
				continue
			}
			if err := w.runInboxFile(ctx, operation.Actor, file); err != nil {
				return err
			}
		}
		if len(residual) == 0 {
			break
		}
		if err := w.runInboxFile(ctx, operation.Actor, residual[0]); err != nil {
			return err
		}
		pending = residual[1:]
		reclassify = true
	}
	return nil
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
	if runErr != nil {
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
