package wiki

import (
	"context"
	"errors"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/decisions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"github.com/jackc/pgx/v5/pgxpool"
)

func assignedInboxWorker(t *testing.T) (string, *Operation, *pipelineFixture, *Worker) {
	t.Helper()
	q, user, workspace := queueFixture(t)
	seedOperation(t, q, user, workspace, "inbox", 1)
	id := seedSource(t, q, user, workspace, "inbox")
	op := claimOperation(t, q)
	if _, err := q.Snapshot(context.Background(), op, "inbox"); err != nil {
		t.Fatal(err)
	}
	mustExec(t, q.DB.(*pgxpool.Pool), `UPDATE wiki_operation_files SET classification_status='assigned',category_id='cat' WHERE operation_id=$1 AND file_id=$2`, op.Actor.OperationID, id)
	fixture := pipeline(t, q)
	fixture.categories = Categories{Revision: 1, Categories: []Category{{ID: "cat", Name: "Category", Description: "Source material"}}}
	return id, op, fixture, fixture.worker()
}

func forceInvoke(fixture *pipelineFixture) domainFunc {
	return func(ctx context.Context, a Actor, action string, args, output any) error {
		err := fixture.domain(ctx, a, action, args, output)
		if err == nil && action == "begin_source_summary" {
			if checkpoint, ok := output.(*SummaryCheckpoint); ok {
				checkpoint.Invoke = true
			}
		}
		return err
	}
}

func inboxFileStatus(t *testing.T, q *Queue, operationID, id string) (string, string) {
	t.Helper()
	var status, code string
	if err := q.DB.QueryRow(context.Background(), `SELECT status,COALESCE(error_code,'') FROM wiki_operation_files WHERE operation_id=$1 AND file_id=$2`, operationID, id).Scan(&status, &code); err != nil {
		t.Fatal(err)
	}
	return status, code
}

func TestPGWorkerSummaryCheckpointValidationFailsClosed(t *testing.T) {
	for name, checkpoint := range map[string]func(id string) *SummaryCheckpoint{
		"ready without description": func(id string) *SummaryCheckpoint {
			return &SummaryCheckpoint{Status: "ready", SourceChecksum: pipelineChecksum(id), SourceRevision: 1, OwnerNonce: usage.ID("wsn_")}
		},
		"unknown status": func(id string) *SummaryCheckpoint {
			return &SummaryCheckpoint{Status: "corrupt", SourceChecksum: pipelineChecksum(id), SourceRevision: 1, OwnerNonce: usage.ID("wsn_")}
		},
	} {
		t.Run(name, func(t *testing.T) {
			id, op, fixture, worker := assignedInboxWorker(t)
			fixture.summary[id] = checkpoint(id)
			fixture.saveSummary(op.Actor.OperationID, id)
			if err := worker.Process(context.Background(), op); err != nil {
				t.Fatal(err)
			}
			status, code := inboxFileStatus(t, fixture.q, op.Actor.OperationID, id)
			if status != "failed" || code != "summary_checkpoint_invalid" {
				t.Fatal(status, code)
			}
			if len(fixture.summaryCalls) != 0 || len(fixture.upsertDescriptions) != 0 || len(fixture.run) != 0 {
				t.Fatal("invalid checkpoint reached inference or indexing", fixture.summaryCalls, fixture.upsertDescriptions, fixture.run)
			}
		})
	}
}

func TestPGWorkerInvocableCheckpointRequiresBindingAndSummarizer(t *testing.T) {
	t.Run("missing binding", func(t *testing.T) {
		id, op, fixture, worker := assignedInboxWorker(t)
		fixture.summary[id] = &SummaryCheckpoint{Status: "submitting", Invoke: true, OwnerNonce: usage.ID("wsn_")}
		fixture.saveSummary(op.Actor.OperationID, id)
		worker.Service.Domain = forceInvoke(fixture)
		if err := worker.Process(context.Background(), op); err != nil {
			t.Fatal(err)
		}
		status, code := inboxFileStatus(t, fixture.q, op.Actor.OperationID, id)
		if status != "failed" || code != "summary_checkpoint_invalid" || len(fixture.summaryCalls) != 0 {
			t.Fatal(status, code, fixture.summaryCalls)
		}
	})
	t.Run("missing summarizer", func(t *testing.T) {
		id, op, fixture, worker := assignedInboxWorker(t)
		fixture.summary[id] = &SummaryCheckpoint{Status: "submitting", SourceChecksum: pipelineChecksum(id), SourceRevision: 1, OwnerNonce: usage.ID("wsn_")}
		fixture.saveSummary(op.Actor.OperationID, id)
		worker.Service.Domain = forceInvoke(fixture)
		worker.Summarizer = nil
		if err := worker.Process(context.Background(), op); err != nil {
			t.Fatal(err)
		}
		status, code := inboxFileStatus(t, fixture.q, op.Actor.OperationID, id)
		if status != "failed" || code != "summary_provider_unavailable" || len(fixture.summaryCalls) != 0 {
			t.Fatal(status, code, fixture.summaryCalls)
		}
	})
}

func TestPGWorkerSummaryConfigurationFailsClosedWithoutInference(t *testing.T) {
	for name, tc := range map[string]struct {
		configure func(*Worker)
		code      string
	}{
		"missing model":  {configure: func(worker *Worker) { worker.SummaryModel = "  " }, code: "summary_model_unavailable"},
		"missing prompt": {configure: func(worker *Worker) { worker.SummaryPromptVersion = " " }, code: "summary_prompt_unavailable"},
	} {
		t.Run(name, func(t *testing.T) {
			id, op, fixture, worker := assignedInboxWorker(t)
			tc.configure(worker)
			if err := worker.Process(context.Background(), op); err != nil {
				t.Fatal(err)
			}
			status, code := inboxFileStatus(t, fixture.q, op.Actor.OperationID, id)
			if status != "failed" || code != tc.code {
				t.Fatal(status, code)
			}
			if len(fixture.summaryCalls) != 0 || len(fixture.upsertDescriptions) != 0 {
				t.Fatal("invalid summary configuration reached inference", fixture.summaryCalls)
			}
		})
	}
}

func TestPGWorkerSummaryReadFailureStaysDeferred(t *testing.T) {
	id, op, fixture, worker := assignedInboxWorker(t)
	resolves := 0
	worker.Service.Domain = domainFunc(func(ctx context.Context, a Actor, action string, args, output any) error {
		if action == "resolve_source" {
			resolves++
			if resolves > 1 {
				return &DomainError{Code: "transient_failure"}
			}
		}
		return fixture.domain(ctx, a, action, args, output)
	})
	if err := worker.Process(context.Background(), op); err != nil {
		t.Fatal(err)
	}
	status, code := inboxFileStatus(t, fixture.q, op.Actor.OperationID, id)
	if status != "deferred" || code != "transient_failure" || len(fixture.summaryCalls) != 0 || len(fixture.run) != 0 {
		t.Fatal(status, code, fixture.summaryCalls, fixture.run)
	}
}

func TestPGWorkerSummaryCompletionFailuresDoNotPublish(t *testing.T) {
	t.Run("complete error", func(t *testing.T) {
		id, op, fixture, worker := assignedInboxWorker(t)
		worker.Service.Domain = domainFunc(func(ctx context.Context, a Actor, action string, args, output any) error {
			if action == "complete_source_summary" {
				return &DomainError{Code: "transient_failure"}
			}
			return fixture.domain(ctx, a, action, args, output)
		})
		if err := worker.Process(context.Background(), op); err != nil {
			t.Fatal(err)
		}
		status, code := inboxFileStatus(t, fixture.q, op.Actor.OperationID, id)
		if status != "deferred" || code != "transient_failure" || len(fixture.summaryCalls) != 1 || len(fixture.upsertDescriptions) != 0 {
			t.Fatal(status, code, fixture.summaryCalls, fixture.upsertDescriptions)
		}
	})
	t.Run("complete description mismatch", func(t *testing.T) {
		id, op, fixture, worker := assignedInboxWorker(t)
		worker.Service.Domain = domainFunc(func(ctx context.Context, a Actor, action string, args, output any) error {
			err := fixture.domain(ctx, a, action, args, output)
			if err == nil && action == "complete_source_summary" {
				output.(*SummaryCheckpoint).Description = "tampered description"
			}
			return err
		})
		if err := worker.Process(context.Background(), op); err != nil {
			t.Fatal(err)
		}
		status, code := inboxFileStatus(t, fixture.q, op.Actor.OperationID, id)
		if status != "failed" || code != "summary_checkpoint_invalid" || len(fixture.upsertDescriptions) != 0 || len(fixture.run) != 0 {
			t.Fatal(status, code, fixture.upsertDescriptions, fixture.run)
		}
	})
	t.Run("fail error", func(t *testing.T) {
		id, op, fixture, worker := assignedInboxWorker(t)
		fixture.summaryFailures[id] = &DomainError{Code: "summary_output_too_large"}
		worker.Service.Domain = domainFunc(func(ctx context.Context, a Actor, action string, args, output any) error {
			if action == "fail_source_summary" {
				return &DomainError{Code: "transient_failure"}
			}
			return fixture.domain(ctx, a, action, args, output)
		})
		if err := worker.Process(context.Background(), op); err != nil {
			t.Fatal(err)
		}
		status, code := inboxFileStatus(t, fixture.q, op.Actor.OperationID, id)
		if status != "deferred" || code != "transient_failure" || len(fixture.summaryCalls) != 1 || len(fixture.upsertDescriptions) != 0 {
			t.Fatal(status, code, fixture.summaryCalls, fixture.upsertDescriptions)
		}
	})
	t.Run("empty result", func(t *testing.T) {
		id, op, fixture, worker := assignedInboxWorker(t)
		worker.Summarizer = summaryFunc(func(context.Context, Actor, SummaryRequest) (SummaryResult, error) {
			return SummaryResult{InvocationID: "ainv_empty", Model: DefaultSummaryModel}, nil
		})
		if err := worker.Process(context.Background(), op); err != nil {
			t.Fatal(err)
		}
		status, code := inboxFileStatus(t, fixture.q, op.Actor.OperationID, id)
		if status != "failed" || code != "summary_checkpoint_invalid" || len(fixture.upsertDescriptions) != 0 {
			t.Fatal(status, code, fixture.upsertDescriptions)
		}
	})
	t.Run("stored ready authority", func(t *testing.T) {
		id, op, fixture, worker := assignedInboxWorker(t)
		fixture.summaryFailures[id] = &DomainError{Code: "summary_provider_failed"}
		worker.Service.Domain = domainFunc(func(ctx context.Context, a Actor, action string, args, output any) error {
			if action == "fail_source_summary" {
				checkpoint := fixture.loadSummary(a.OperationID, id)
				checkpoint.Status = "ready"
				checkpoint.Description = "authoritative stored description"
				fixture.saveSummary(a.OperationID, id)
				return resultInto(*checkpoint, output)
			}
			return fixture.domain(ctx, a, action, args, output)
		})
		if err := worker.Process(context.Background(), op); err != nil {
			t.Fatal(err)
		}
		if len(fixture.summaryCalls) != 1 || fixture.upsertDescriptions[id] != "authoritative stored description" || op.Phases["inbox"].Succeeded != 1 {
			t.Fatal(fixture.summaryCalls, fixture.upsertDescriptions, op.Phases)
		}
	})
}

func TestPGWorkerIndexingFailuresRemainDeferred(t *testing.T) {
	for name, failingAction := range map[string]string{"upsert": "upsert_raw_reference", "confirmation": "confirm_inbox_file"} {
		t.Run(name, func(t *testing.T) {
			id, op, fixture, worker := assignedInboxWorker(t)
			worker.Service.Domain = domainFunc(func(ctx context.Context, a Actor, action string, args, output any) error {
				if action == failingAction {
					return &DomainError{Code: "transient_failure"}
				}
				return fixture.domain(ctx, a, action, args, output)
			})
			if err := worker.Process(context.Background(), op); err != nil {
				t.Fatal(err)
			}
			status, code := inboxFileStatus(t, fixture.q, op.Actor.OperationID, id)
			if status != "deferred" || code != "transient_failure" || len(fixture.summaryCalls) != 1 {
				t.Fatal(status, code, fixture.summaryCalls)
			}
			wantUpsert := 0
			if failingAction == "confirm_inbox_file" {
				wantUpsert = 1
			}
			if len(fixture.upsertDescriptions) != wantUpsert || len(fixture.run) != 0 {
				t.Fatal(fixture.upsertDescriptions, fixture.run)
			}
		})
	}
}

func TestPGWorkerClassificationCheckpointWritesFailClosedOnCancellation(t *testing.T) {
	t.Run("mark classifying", func(t *testing.T) {
		q, user, workspace := queueFixture(t)
		seedOperation(t, q, user, workspace, "inbox", 1)
		id := seedSource(t, q, user, workspace, "inbox")
		op := claimOperation(t, q)
		fixture := pipeline(t, q)
		fixture.categories = Categories{Revision: 1, Categories: []Category{{ID: "cat", Name: "Category", Description: "Source material"}}}
		worker := fixture.worker()
		ctx, cancel := context.WithCancel(context.Background())
		resolves := 0
		worker.Service.Domain = domainFunc(func(callCtx context.Context, a Actor, action string, args, output any) error {
			if action == "resolve_source" {
				resolves++
				if resolves == 2 {
					cancel()
				}
			}
			return fixture.domain(callCtx, a, action, args, output)
		})
		err := worker.Process(ctx, op)
		if !errors.Is(err, context.Canceled) || fixture.classificationCalls != 0 || len(fixture.summaryCalls) != 0 {
			t.Fatal(err, fixture.classificationCalls, fixture.summaryCalls)
		}
		status, _ := inboxFileStatus(t, q, op.Actor.OperationID, id)
		if status == "succeeded" {
			t.Fatal("canceled classification checkpoint was committed", status)
		}
	})
	t.Run("save classifications", func(t *testing.T) {
		q, user, workspace := queueFixture(t)
		seedOperation(t, q, user, workspace, "inbox", 1)
		seedSource(t, q, user, workspace, "inbox")
		op := claimOperation(t, q)
		fixture := pipeline(t, q)
		fixture.categories = Categories{Revision: 1, Categories: []Category{{ID: "cat", Name: "Category", Description: "Source material"}}}
		worker := fixture.worker()
		ctx, cancel := context.WithCancel(context.Background())
		providerCalls := 0
		worker.Service.Classifier.Provider = decisionsFunc(func(_ context.Context, request decisions.Request) (decisions.Response, error) {
			providerCalls++
			cancel()
			response := decisions.Response{Model: decisions.Model, InvocationID: usage.ID("ainv_"), Answers: map[string]decisions.Answer{}}
			for fileID, question := range request.Questions {
				probabilities := map[string]float64{}
				for criterion := range question.Criteria.(map[string]string) {
					probabilities[criterion] = 0
				}
				probabilities["cat"] = 1
				response.Answers[fileID] = decisions.Answer{Type: "choice", Choice: "cat", Probabilities: probabilities}
			}
			return response, nil
		})
		err := worker.Process(ctx, op)
		if !errors.Is(err, context.Canceled) || providerCalls != 1 || len(fixture.summaryCalls) != 0 {
			t.Fatal(err, providerCalls, fixture.summaryCalls)
		}
	})
}

func TestPGWorkerRecoveryWriteFailureStopsThePhase(t *testing.T) {
	q, user, workspace := queueFixture(t)
	seedOperation(t, q, user, workspace, "inbox", 1)
	seedSource(t, q, user, workspace, "inbox")
	op := claimOperation(t, q)
	fixture := pipeline(t, q)
	worker := fixture.worker()
	ctx, cancel := context.WithCancel(context.Background())
	worker.Service.Domain = domainFunc(func(callCtx context.Context, a Actor, action string, args, output any) error {
		if action == "resolve_source" {
			cancel()
			return &DomainError{Code: "transient_failure"}
		}
		return fixture.domain(callCtx, a, action, args, output)
	})
	if err := worker.Process(ctx, op); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if fixture.classificationCalls != 0 || len(fixture.summaryCalls) != 0 {
		t.Fatal(fixture.classificationCalls, fixture.summaryCalls)
	}
}

func TestPGWorkerCancellationDuringSummaryAndFailureHandlingIsNotReplayed(t *testing.T) {
	t.Run("summarize", func(t *testing.T) {
		id, op, fixture, worker := assignedInboxWorker(t)
		ctx, cancel := context.WithCancel(context.Background())
		calls := 0
		worker.Summarizer = summaryFunc(func(summaryCtx context.Context, _ Actor, _ SummaryRequest) (SummaryResult, error) {
			calls++
			cancel()
			return SummaryResult{}, summaryCtx.Err()
		})
		err := worker.Process(ctx, op)
		if !errors.Is(err, context.Canceled) || calls != 1 || len(fixture.upsertDescriptions) != 0 {
			t.Fatal(err, calls, fixture.upsertDescriptions)
		}
		status, _ := inboxFileStatus(t, fixture.q, op.Actor.OperationID, id)
		if status == "succeeded" {
			t.Fatal("canceled summary was published")
		}
	})
	t.Run("fail summary", func(t *testing.T) {
		id, op, fixture, worker := assignedInboxWorker(t)
		fixture.summaryFailures[id] = &DomainError{Code: "summary_output_too_large"}
		ctx, cancel := context.WithCancel(context.Background())
		calls := 0
		worker.Service.Domain = domainFunc(func(callCtx context.Context, a Actor, action string, args, output any) error {
			if action == "fail_source_summary" {
				calls++
				cancel()
				return &DomainError{Code: "transient_failure"}
			}
			return fixture.domain(callCtx, a, action, args, output)
		})
		err := worker.Process(ctx, op)
		if !errors.Is(err, context.Canceled) || calls != 1 || len(fixture.summaryCalls) != 1 || len(fixture.upsertDescriptions) != 0 {
			t.Fatal(err, calls, fixture.summaryCalls, fixture.upsertDescriptions)
		}
	})
}
