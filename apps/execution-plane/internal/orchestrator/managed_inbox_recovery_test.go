package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/wiki"
)

type managedInboxStateErrorQueue struct {
	*managedInboxAttemptQueue
	readError              error
	saveError              error
	persistBeforeSaveError bool
}

type managedInboxOperationQueue struct {
	*managedInboxAttemptQueue
	states map[string]wiki.RetryState
}

func (queue *managedInboxStateErrorQueue) RetryState(ctx context.Context, actor wiki.Actor) (wiki.RetryState, error) {
	if queue.readError != nil {
		return wiki.RetryState{}, queue.readError
	}
	return queue.managedInboxAttemptQueue.RetryState(ctx, actor)
}

func (queue *managedInboxStateErrorQueue) SaveRetryState(ctx context.Context, actor wiki.Actor, state wiki.RetryState) error {
	if queue.saveError == nil {
		return queue.managedInboxAttemptQueue.SaveRetryState(ctx, actor, state)
	}
	if queue.persistBeforeSaveError {
		if err := queue.managedInboxAttemptQueue.SaveRetryState(ctx, actor, state); err != nil {
			return err
		}
	}
	return queue.saveError
}

func (queue *managedInboxOperationQueue) RetryState(_ context.Context, actor wiki.Actor) (wiki.RetryState, error) {
	return queue.states[actor.OperationID], nil
}

func (queue *managedInboxOperationQueue) SaveRetryState(_ context.Context, actor wiki.Actor, state wiki.RetryState) error {
	if queue.states == nil {
		queue.states = make(map[string]wiki.RetryState)
	}
	queue.states[actor.OperationID] = state
	return nil
}

func TestManagedInboxSourceReadFailureDoesNotRecordAdmission(t *testing.T) {
	runner, actor, file, domain, filesystem := managedInboxBoundFixture("complete source")
	filesystem.readError = errors.New("filesystem read failed")
	queue := &managedInboxAttemptQueue{}
	runner.Queue = queue
	providerCalls := 0
	runner.Provider = managedProviderFunc(func(context.Context, string, []Message, []Tool) (ProviderResponse, error) {
		providerCalls++
		return ProviderResponse{}, errors.New("provider must not be called")
	})
	if err := runner.RunFile(context.Background(), actor, file); err == nil || providerCalls != 0 || domain.createCalls != 0 || len(queue.state.InboxAdmitted) != 0 {
		t.Fatalf("source read failure allowed admission or inference: err=%v calls=%d creates=%d state=%+v", err, providerCalls, domain.createCalls, queue.state)
	}
	if filesystem.reads != 1 || len(queue.starts) != 1 || len(queue.finishes) != 1 {
		t.Fatalf("source read failure changed file-attempt lifecycle: reads=%d queue=%+v", filesystem.reads, queue)
	}
}

func TestManagedInboxAdmissionStateFailuresBlockInference(t *testing.T) {
	t.Run("state read fails before source and attempt", func(t *testing.T) {
		runner, actor, file, domain, filesystem := managedInboxBoundFixture("complete source")
		queue := &managedInboxStateErrorQueue{managedInboxAttemptQueue: &managedInboxAttemptQueue{}, readError: errors.New("private database detail")}
		runner.Queue = queue
		providerCalls := 0
		runner.Provider = managedProviderFunc(func(context.Context, string, []Message, []Tool) (ProviderResponse, error) {
			providerCalls++
			return ProviderResponse{}, errors.New("provider must not be called")
		})
		err := runner.RunFile(context.Background(), actor, file)
		if wiki.ErrorCode(err) != "managed_inbox_admission_unavailable" || strings.Contains(err.Error(), "private database detail") || providerCalls != 0 || domain.sourceReads != 0 || filesystem.reads != 0 || len(queue.starts) != 0 {
			t.Fatalf("state read failure allowed source or paid work: err=%v calls=%d resolves=%d reads=%d starts=%d", err, providerCalls, domain.sourceReads, filesystem.reads, len(queue.starts))
		}
	})
	t.Run("save acknowledgment loss retains admission", func(t *testing.T) {
		runner, actor, file, domain, filesystem := managedInboxBoundFixture("complete source")
		queue := &managedInboxStateErrorQueue{
			managedInboxAttemptQueue: &managedInboxAttemptQueue{},
			saveError:                errors.New("private database detail"),
			persistBeforeSaveError:   true,
		}
		runner.Queue = queue
		var providerCalls atomic.Int32
		runner.Provider = managedProviderFunc(func(context.Context, string, []Message, []Tool) (ProviderResponse, error) {
			providerCalls.Add(1)
			return ProviderResponse{}, errors.New("provider must not be called")
		})
		err := runner.RunFile(context.Background(), actor, file)
		if wiki.ErrorCode(err) != "managed_inbox_admission_unavailable" || strings.Contains(err.Error(), "private database detail") || providerCalls.Load() != 0 || domain.createCalls != 0 || !queue.state.InboxAdmitted[file.ID] {
			t.Fatalf("save acknowledgment loss allowed inference or cleared admission: err=%v calls=%d creates=%d state=%+v", err, providerCalls.Load(), domain.createCalls, queue.state)
		}
		reads, attempts := filesystem.reads, len(queue.starts)
		err = runner.RunFile(context.Background(), actor, file)
		if wiki.ErrorCode(err) != "managed_inbox_admission_unknown" || providerCalls.Load() != 0 || domain.createCalls != 0 || filesystem.reads != reads || len(queue.starts) != attempts {
			t.Fatalf("lost save acknowledgment was replayed: err=%v calls=%d creates=%d reads=%d/%d attempts=%d/%d", err, providerCalls.Load(), domain.createCalls, filesystem.reads, reads, len(queue.starts), attempts)
		}
	})
}

func TestManagedInboxDoesNotReplayPaidAdmissionWithinOperationFile(t *testing.T) {
	for _, failure := range []string{"leader provider failure", "proposal quorum failure"} {
		t.Run(failure, func(t *testing.T) {
			runner, actor, file, domain, filesystem := managedInboxBoundFixture("complete private source")
			queue := &managedInboxAttemptQueue{}
			runner.Queue = queue
			var leaderCalls, proposerCalls atomic.Int32
			runner.Provider = managedProviderFunc(func(_ context.Context, model string, _ []Message, _ []Tool) (ProviderResponse, error) {
				if model == runner.SupervisorModel {
					callNumber := leaderCalls.Add(1)
					if failure == "leader provider failure" {
						return ProviderResponse{}, &ProviderError{StatusCode: 503, Body: "private provider detail"}
					}
					if callNumber == 1 {
						return ProviderResponse{Message: AssistantMessage{ToolCalls: []ToolCall{{ID: "delegate", Name: "delegate_task", Arguments: `{"file_id":"file"}`}}}}, nil
					}
					return ProviderResponse{Message: AssistantMessage{ToolCalls: []ToolCall{{ID: "problem", Name: "report_problem", Arguments: `{"message":"All three initial proposals were invalid, so no usable proposal was available."}`}}}}, nil
				}
				proposerCalls.Add(1)
				return ProviderResponse{Message: AssistantMessage{Content: "invalid proposal"}}, nil
			})
			firstErr := runner.RunFile(context.Background(), actor, file)
			if firstErr == nil || !queue.state.InboxAdmitted[file.ID] {
				t.Fatalf("initial paid admission failure was not recorded: err=%v state=%+v", firstErr, queue.state)
			}
			wantLeaderCalls, wantProposerCalls := int32(1), int32(0)
			if failure == "proposal quorum failure" {
				wantLeaderCalls, wantProposerCalls = 2, 3
				var problem *wiki.ReportedProblem
				if !errors.As(firstErr, &problem) || wiki.ErrorCode(firstErr) != wiki.ReportedProblemCode {
					t.Fatalf("proposal failure did not return a typed problem: %v", firstErr)
				}
			}
			reads, sourceReads, starts := filesystem.reads, domain.sourceReads, len(queue.starts)
			err := runner.RunFile(context.Background(), actor, file)
			if wiki.ErrorCode(err) != "managed_inbox_admission_unknown" || strings.Contains(err.Error(), "private provider detail") || leaderCalls.Load() != wantLeaderCalls || proposerCalls.Load() != wantProposerCalls || domain.createCalls != 0 || filesystem.reads != reads || domain.sourceReads != sourceReads || len(queue.starts) != starts {
				t.Fatalf("recorded admission was replayed: err=%v leaders=%d proposers=%d creates=%d reads=%d/%d source_reads=%d/%d attempts=%d/%d", err, leaderCalls.Load(), proposerCalls.Load(), domain.createCalls, filesystem.reads, reads, domain.sourceReads, sourceReads, len(queue.starts), starts)
			}
		})
	}
}

func TestManagedInboxAdmissionMarkersSurviveOutboxRetryStateUpdates(t *testing.T) {
	runner, queue, _, _ := retryRunner(t, []int{503}, false)
	queue.state.InboxAdmitted = map[string]bool{"inbox-file": true}
	if _, err := runner.runChildAttempts(context.Background(), managedOutboxActor(), managedOutboxFile()); err != nil {
		t.Fatal(err)
	}
	if !queue.state.Fallback || queue.state.Failures != 0 || !queue.state.InboxAdmitted["inbox-file"] || len(queue.state.InboxAdmitted) != 1 {
		t.Fatalf("outbox retry update dropped inbox admission or legacy fields: %+v", queue.state)
	}
}

func TestManagedInboxAdmissionIsScopedToOperationAndFile(t *testing.T) {
	queue := &managedInboxOperationQueue{managedInboxAttemptQueue: &managedInboxAttemptQueue{}, states: make(map[string]wiki.RetryState)}
	runner, actor, file, _, _ := managedInboxBoundFixture("complete source")
	runner.Queue = queue
	var firstProviderCalls atomic.Int32
	runner.Provider = managedProviderFunc(func(context.Context, string, []Message, []Tool) (ProviderResponse, error) {
		firstProviderCalls.Add(1)
		return ProviderResponse{}, &ProviderError{StatusCode: 503, Body: "provider failure"}
	})
	if err := runner.RunFile(context.Background(), actor, file); err == nil || !queue.states[actor.OperationID].InboxAdmitted[file.ID] {
		t.Fatalf("first operation did not record admission: err=%v states=%+v", err, queue.states)
	}

	otherFileRunner, _, otherFile, otherFileDomain, _ := managedInboxBoundFixture("other complete source")
	otherFile.ID = "other-file"
	otherFile.Path = "inbox/other-file.md"
	otherFile.SourceChecksum = summaryChecksum("other complete source")
	otherFileDomain.file = otherFile
	otherFileRunner.Queue = queue
	var otherFileLeaderCalls, otherFileProposerCalls atomic.Int32
	otherFileRunner.Provider = managedProviderFunc(func(_ context.Context, model string, _ []Message, _ []Tool) (ProviderResponse, error) {
		return managedInboxSuccessfulResponse(model, otherFileRunner.SupervisorModel, otherFile.ID, &otherFileLeaderCalls, &otherFileProposerCalls), nil
	})
	if err := otherFileRunner.RunFile(context.Background(), actor, otherFile); err != nil {
		t.Fatal(err)
	}
	if otherFileLeaderCalls.Load() != 2 || otherFileProposerCalls.Load() != 3 || otherFileDomain.createCalls != 1 || !queue.states[actor.OperationID].InboxAdmitted[file.ID] || !queue.states[actor.OperationID].InboxAdmitted[otherFile.ID] {
		t.Fatalf("another file in the same operation was blocked or lost its marker: leaders=%d proposers=%d creates=%d state=%+v", otherFileLeaderCalls.Load(), otherFileProposerCalls.Load(), otherFileDomain.createCalls, queue.states[actor.OperationID])
	}

	newOperationRunner, newOperationActor, newOperationFile, newOperationDomain, _ := managedInboxBoundFixture("complete source")
	newOperationActor.OperationID = "new-operation"
	newOperationRunner.Queue = queue
	var newOperationLeaderCalls, newOperationProposerCalls atomic.Int32
	newOperationRunner.Provider = managedProviderFunc(func(_ context.Context, model string, _ []Message, _ []Tool) (ProviderResponse, error) {
		return managedInboxSuccessfulResponse(model, newOperationRunner.SupervisorModel, newOperationFile.ID, &newOperationLeaderCalls, &newOperationProposerCalls), nil
	})
	if err := newOperationRunner.RunFile(context.Background(), newOperationActor, newOperationFile); err != nil {
		t.Fatal(err)
	}
	if newOperationLeaderCalls.Load() != 2 || newOperationProposerCalls.Load() != 3 || newOperationDomain.createCalls != 1 || !queue.states[newOperationActor.OperationID].InboxAdmitted[newOperationFile.ID] || len(queue.states[newOperationActor.OperationID].InboxAdmitted) != 1 || firstProviderCalls.Load() != 1 {
		t.Fatalf("new operation inherited another operation's admission marker: leaders=%d proposers=%d creates=%d state=%+v", newOperationLeaderCalls.Load(), newOperationProposerCalls.Load(), newOperationDomain.createCalls, queue.states[newOperationActor.OperationID])
	}
}

func managedInboxSuccessfulResponse(model, leaderModel, fileID string, leaderCalls, proposerCalls *atomic.Int32) ProviderResponse {
	if model != leaderModel {
		proposerCalls.Add(1)
		return ProviderResponse{Model: model, Message: AssistantMessage{Content: `{"name":"Proposal","description":"Broad proposal"}`}}
	}
	if leaderCalls.Add(1) == 1 {
		return ProviderResponse{Model: leaderModel, Message: AssistantMessage{ToolCalls: []ToolCall{{ID: "delegate", Name: "delegate_task", Arguments: fmt.Sprintf(`{"file_id":%q}`, fileID)}}}}
	}
	return ProviderResponse{Model: leaderModel, Message: AssistantMessage{ToolCalls: []ToolCall{{ID: "create", Name: "new_category", Arguments: `{"name":"Topic","description":"Broad topic"}`}}}}
}
