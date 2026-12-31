package wiki

import (
	"context"
	"errors"
	"strings"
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
		fixture.summary[id] = &SummaryCheckpoint{Status: "submitting", SourceChecksum: pipelineChecksum(id), SourceRevision: 1, Model: DefaultSummaryModel, PromptVersion: DefaultSummaryPromptVersion, OwnerNonce: usage.ID("wsn_")}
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

func TestPGWorkerReusesLegacyReadySummaryVerbatimWithoutInference(t *testing.T) {
	id, op, fixture, worker := assignedInboxWorker(t)
	description := " \t" + strings.Repeat("界", 12001) + "\n\n" + strings.Repeat("é", 12001) + " \n"
	fixture.summary[id] = &SummaryCheckpoint{Status: "ready", SourceChecksum: pipelineChecksum(id), SourceRevision: 1, Model: DefaultSummaryModel, PromptVersion: "wiki-summary-v1", OwnerNonce: usage.ID("wsn_"), InvocationID: "ainv_legacy", Description: description}
	fixture.saveSummary(op.Actor.OperationID, id)
	if err := worker.Process(context.Background(), op); err != nil {
		t.Fatal(err)
	}
	if len(fixture.summaryCalls) != 0 || fixture.upsertDescriptions[id] != description || op.Phases["inbox"].Succeeded != 1 {
		t.Fatalf("calls=%d description matches=%t phases=%+v", len(fixture.summaryCalls), fixture.upsertDescriptions[id] == description, op.Phases)
	}
	stored := fixture.loadSummary(op.Actor.OperationID, id)
	if stored.PromptVersion != "wiki-summary-v1" || stored.Description != description || stored.InvocationID != "ainv_legacy" {
		t.Fatalf("legacy checkpoint changed: %+v", stored)
	}
}

func TestPGWorkerNewCategoryRunnerReceivesSummarySourceBinding(t *testing.T) {
	for _, test := range []struct {
		name           string
		hasChecksum    bool
		sourceRevision int64
		wantStatus     string
		wantCode       string
		wantRun        bool
	}{
		{name: "matching snapshot revision", hasChecksum: true, sourceRevision: 1, wantStatus: "succeeded", wantRun: true},
		{name: "stale checkpoint revision", hasChecksum: true, sourceRevision: 2, wantStatus: "failed", wantCode: "summary_source_changed"},
		{name: "missing source checksum", sourceRevision: 1, wantStatus: "failed", wantCode: "summary_checkpoint_invalid"},
	} {
		t.Run(test.name, func(t *testing.T) {
			id, op, fixture, worker := assignedInboxWorker(t)
			description := "\tAuthoritative description stays exact. \n\n "
			checksum := ""
			if test.hasChecksum {
				checksum = pipelineChecksum(id)
			}
			mustExec(t, fixture.q.DB.(*pgxpool.Pool), `UPDATE wiki_operation_files SET classification_status='new_category' WHERE operation_id=$1 AND file_id=$2`, op.Actor.OperationID, id)
			fixture.summary[id] = &SummaryCheckpoint{Status: "ready", SourceChecksum: checksum, SourceRevision: test.sourceRevision, Model: DefaultSummaryModel, PromptVersion: DefaultSummaryPromptVersion, OwnerNonce: usage.ID("wsn_"), InvocationID: "ainv_ready", Description: description}
			fixture.saveSummary(op.Actor.OperationID, id)
			var received AssignedFile
			runs := 0
			worker.Runner = runnerFunc(func(_ context.Context, _ Actor, file AssignedFile) error {
				runs++
				received = file
				fixture.references[id] = true
				return nil
			})
			if err := worker.Process(context.Background(), op); err != nil {
				t.Fatal(err)
			}
			status, code := inboxFileStatus(t, fixture.q, op.Actor.OperationID, id)
			if status != test.wantStatus || code != test.wantCode {
				t.Fatalf("status=%s code=%s", status, code)
			}
			if test.wantRun {
				if runs != 1 || received.SourceChecksum != checksum || received.Revision != test.sourceRevision || received.SummaryDescription != description {
					t.Fatalf("runner received %+v after %d runs", received, runs)
				}
			} else if runs != 0 {
				t.Fatalf("stale summary reached runner %d times", runs)
			}
		})
	}
}

func TestPGWorkerKeepsStoredLegacyPolicyForInflightCompletionAndFailure(t *testing.T) {
	for _, test := range []struct {
		name       string
		failure    error
		wantAction string
		wantStatus string
	}{
		{name: "complete", wantAction: "complete_source_summary", wantStatus: "ready"},
		{name: "fail", failure: &DomainError{Code: "summary_provider_failed"}, wantAction: "fail_source_summary", wantStatus: "failed"},
	} {
		t.Run(test.name, func(t *testing.T) {
			id, op, fixture, worker := assignedInboxWorker(t)
			worker.SummaryPromptVersion = "wiki-summary-v1"
			var bound map[string]any
			worker.Service.Domain = domainFunc(func(ctx context.Context, actor Actor, action string, args, output any) error {
				if action == test.wantAction {
					bound, _ = args.(map[string]any)
				}
				return fixture.domain(ctx, actor, action, args, output)
			})
			worker.Summarizer = summaryFunc(func(_ context.Context, _ Actor, request SummaryRequest) (SummaryResult, error) {
				if request.Model != DefaultSummaryModel || request.PromptVersion != "wiki-summary-v1" {
					t.Fatalf("summary request lost stored provenance: %+v", request)
				}
				worker.SummaryPromptVersion = "wiki-summary-v2"
				return SummaryResult{Description: "  Stored policy result.\n\nSecond paragraph.  ", InvocationID: "ainv_inflight", Model: request.Model}, test.failure
			})
			if err := worker.Process(context.Background(), op); err != nil {
				t.Fatal(err)
			}
			checkpoint := fixture.loadSummary(op.Actor.OperationID, id)
			if bound["model"] != DefaultSummaryModel || bound["prompt_version"] != "wiki-summary-v1" || bound["owner_nonce"] != checkpoint.OwnerNonce || bound["source_checksum"] != checkpoint.SourceChecksum {
				t.Fatalf("summary transition changed stored binding: args=%v checkpoint=%+v", bound, checkpoint)
			}
			if checkpoint.Status != test.wantStatus || checkpoint.PromptVersion != "wiki-summary-v1" {
				t.Fatalf("summary transition changed stored policy: %+v", checkpoint)
			}
		})
	}
}

func TestPGWorkerDoesNotInvokeMismatchedFreshSummaryPolicy(t *testing.T) {
	id, op, fixture, worker := assignedInboxWorker(t)
	worker.Service.Domain = domainFunc(func(ctx context.Context, actor Actor, action string, args, output any) error {
		err := fixture.domain(ctx, actor, action, args, output)
		if err == nil && action == "begin_source_summary" {
			checkpoint := output.(*SummaryCheckpoint)
			checkpoint.PromptVersion = "wiki-summary-v1"
			checkpoint.Invoke = true
		}
		return err
	})
	if err := worker.Process(context.Background(), op); err != nil {
		t.Fatal(err)
	}
	status, code := inboxFileStatus(t, fixture.q, op.Actor.OperationID, id)
	if status != "failed" || code != "summary_checkpoint_invalid" || len(fixture.summaryCalls) != 0 || len(fixture.upsertDescriptions) != 0 {
		t.Fatalf("status=%s code=%s calls=%d upserts=%v", status, code, len(fixture.summaryCalls), fixture.upsertDescriptions)
	}
}

func TestPGWorkerDoesNotResetLegacyTerminalSummaryStates(t *testing.T) {
	for _, test := range []struct {
		name       string
		status     string
		errorCode  string
		wantStatus string
	}{
		{name: "submitting", status: "submitting", wantStatus: "deferred"},
		{name: "failed oversized legacy code", status: "failed", errorCode: "summary_output_too_large", wantStatus: "failed"},
		{name: "outcome unknown", status: "outcome_unknown", errorCode: "provider_outcome_unknown", wantStatus: "deferred"},
	} {
		t.Run(test.name, func(t *testing.T) {
			id, op, fixture, worker := assignedInboxWorker(t)
			fixture.summary[id] = &SummaryCheckpoint{Status: test.status, SourceChecksum: pipelineChecksum(id), SourceRevision: 1, Model: DefaultSummaryModel, PromptVersion: "wiki-summary-v1", OwnerNonce: usage.ID("wsn_"), ErrorCode: test.errorCode}
			fixture.saveSummary(op.Actor.OperationID, id)
			before := *fixture.summary[id]
			if err := worker.Process(context.Background(), op); err != nil {
				t.Fatal(err)
			}
			status, _ := inboxFileStatus(t, fixture.q, op.Actor.OperationID, id)
			stored := fixture.loadSummary(op.Actor.OperationID, id)
			if status != test.wantStatus || len(fixture.summaryCalls) != 0 || len(fixture.upsertDescriptions) != 0 || stored.Status != before.Status || stored.ErrorCode != before.ErrorCode || stored.PromptVersion != before.PromptVersion {
				t.Fatalf("status=%s calls=%d upserts=%v checkpoint=%+v", status, len(fixture.summaryCalls), fixture.upsertDescriptions, stored)
			}
		})
	}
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

func TestPGWorkerSummaryFallbackOnlyForDistinctNewSource(t *testing.T) {
	q, user, workspace := queueFixture(t)
	seedOperation(t, q, user, workspace, "inbox", 1)
	first := seedSource(t, q, user, workspace, "inbox")
	second := seedSource(t, q, user, workspace, "inbox")
	op := claimOperation(t, q)
	files, err := q.Snapshot(context.Background(), op, "inbox")
	if err != nil || len(files) != 2 {
		t.Fatal(files, err)
	}
	// Actual stable queue order, independent of generated fixture IDs.
	first, second = files[0].ID, files[1].ID
	mustExec(t, q.DB.(*pgxpool.Pool), `UPDATE wiki_operation_files SET classification_status='assigned',category_id='cat' WHERE operation_id=$1`, op.Actor.OperationID)
	fixture := pipeline(t, q)
	fixture.categories = Categories{Revision: 1, Categories: []Category{{ID: "cat", Name: "Category", Description: "Source material"}}}
	fixture.summaryFailures[first] = ErrSummaryOutcomeUnknown
	worker := fixture.worker()
	worker.SummaryAvailability = &SummaryAvailability{}
	if err = worker.Process(context.Background(), op); err != nil {
		t.Fatal(err)
	}
	// Verify actual persisted checkpoints and exact number of provider calls.
	if len(fixture.summaryCalls) != 2 {
		t.Fatal(fixture.summaryCalls)
	}
	a := fixture.loadSummary(op.Actor.OperationID, first)
	b := fixture.loadSummary(op.Actor.OperationID, second)
	if a == nil || a.Status != "outcome_unknown" || a.Model != DefaultSummaryModel || b == nil || b.Status != "ready" || b.Model != FallbackSummaryModel {
		t.Fatal(a, b)
	}
	if status, code := inboxFileStatus(t, q, op.Actor.OperationID, first); status != "deferred" || code != "provider_outcome_unknown" {
		t.Fatal(status, code)
	}
	if status, code := inboxFileStatus(t, q, op.Actor.OperationID, second); status != "succeeded" || code != "" {
		t.Fatal(status, code)
	}
	mustExec(t, q.DB.(*pgxpool.Pool), `UPDATE wiki_operations SET status='running',lease_expires_at=clock_timestamp()-interval '1 second' WHERE id=$1`, op.Actor.OperationID)
	retry := claimOperation(t, q)
	if err = worker.Process(context.Background(), retry); err != nil {
		t.Fatal(err)
	}
	if len(fixture.summaryCalls) != 2 {
		t.Fatal("same operation replayed inference", fixture.summaryCalls)
	}
}
