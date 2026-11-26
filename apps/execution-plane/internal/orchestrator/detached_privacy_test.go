package orchestrator

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

type detachedToggleAnalyzer struct {
	mu   sync.Mutex
	fail bool
}

func (a *detachedToggleAnalyzer) Analyze(_ context.Context, text string, dictionary map[string]string) (string, map[string]string, error) {
	a.mu.Lock()
	shouldFail := a.fail
	a.mu.Unlock()
	if shouldFail {
		return "", nil, errors.New("analyzer unavailable")
	}
	delta := map[string]string{}
	out := text
	if strings.Contains(out, "alice@example.test") {
		placeholder := "[EMAIL_1]"
		for k, v := range dictionary {
			if v == "alice@example.test" {
				placeholder = k
				break
			}
		}
		if _, exists := dictionary[placeholder]; !exists {
			delta[placeholder] = "alice@example.test"
		}
		out = strings.ReplaceAll(out, "alice@example.test", placeholder)
	}
	return out, delta, nil
}

func (a *detachedToggleAnalyzer) setFail(fail bool) {
	a.mu.Lock()
	a.fail = fail
	a.mu.Unlock()
}

func TestDetachedPrivacyFailureSetsTaskCancelAndIsContained(t *testing.T) {
	t.Parallel()

	analyzer := &detachedToggleAnalyzer{}
	_, turn := newPrivacyRuntimeTurn(t, analyzer, "cht_1", "cmpl_1")

	results := make(chan DetachedResult, 2)
	child1Started := make(chan struct{})
	child2Release := make(chan struct{})

	provider := newFakeProvider(
		[]providerHandler{
			respond("",
				delegateCall("c1", "child one", "inspect report.txt", "researcher", "", true),
				delegateCall("c2", "child two", "safe work", "researcher", "", true),
			),
			respond("Parent finished"),
		},
		[]providerHandler{
			func(ctx context.Context, _ providerCall) (ProviderResponse, error) {
				close(child1Started)
				return ProviderResponse{
					Message: AssistantMessage{
						ToolCalls: []ToolCall{{
							ID:        "tc_read_1",
							Name:      "read",
							Arguments: `{"path":"[EMAIL_999]"}`,
						}},
					},
				}, nil
			},
			func(ctx context.Context, _ providerCall) (ProviderResponse, error) {
				<-child2Release
				return ProviderResponse{Message: AssistantMessage{Content: "Child two ok"}}, nil
			},
		},
	)

	rt := newTestRuntime(&fakeResolver{team: testTeam(nil, member("researcher", PermissionSet{"read": true}))}, provider)
	req := testRequest("cht_1", testUser("hello"))
	req.CompletionID = "cmpl_1"
	req.Anonymize = true
	req.PrivacyTurn = turn
	req.DetachedTasks = &DetachedHooks{
		Start: func(_ context.Context, task DetachedTask) (DetachedExecution, error) {
			return DetachedExecution{
				Sink: &EventBuffer{},
				Finish: func(result DetachedResult) {
					results <- result
				},
			}, nil
		},
	}

	parentEvents := &EventBuffer{}
	parentCompletion, err := rt.ExecuteTurn(context.Background(), req, parentEvents)
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if parentCompletion.Status != StatusSucceeded {
		t.Fatalf("parent status = %s, want succeeded", parentCompletion.Status)
	}

	select {
	case <-child1Started:
	case <-time.After(3 * time.Second):
		t.Fatal("child 1 never started")
	}
	close(child2Release)

	var failedResult, succeededResult *DetachedResult
	for range 2 {
		select {
		case res := <-results:
			resCopy := res
			if res.Completion.Status == StatusFailed {
				failedResult = &resCopy
			} else if res.Completion.Status == StatusSucceeded {
				succeededResult = &resCopy
			}
		case <-time.After(3 * time.Second):
			t.Fatal("timed out waiting for detached results")
		}
	}

	if failedResult == nil {
		t.Fatal("expected child 1 to fail with StatusFailed")
	}
	if failedResult.Output != "" || failedResult.Error != "privacy protection failed" || !failedResult.Completion.Anonymize {
		t.Fatalf("failed detached result = %+v", *failedResult)
	}
	if succeededResult == nil || succeededResult.Output != "Child two ok" || !succeededResult.Completion.Anonymize {
		t.Fatalf("succeeded detached result = %+v", succeededResult)
	}
}

func TestDetachedPrivacyMissingTurnRejected(t *testing.T) {
	t.Parallel()

	rt := newTestRuntime(&fakeResolver{team: testTeam(nil, member("researcher", nil))}, newFakeProvider(nil, nil))
	st := &turnState{
		rt:  rt,
		ctx: context.Background(),
		req: CompletionRequest{
			ProjectID:   "prj_test",
			APIKeyID:    "key_test",
			WorkspaceID: "wsp_1",
			ChatID:      "cht_1",
			Anonymize:   true,
			DetachedTasks: &DetachedHooks{
				Start: func(context.Context, DetachedTask) (DetachedExecution, error) {
					t.Fatal("DetachedTasks.Start must not be called without PrivacyTurn")
					return DetachedExecution{}, nil
				},
			},
		},
		team:   testTeam(nil, member("researcher", nil)),
		turnID: "cmpl_1",
		model:  "model",
	}

	res := rt.startDetachedDelegate(st, delegateArgs{
		Description:  "work",
		Prompt:       "do work",
		SubagentType: "researcher",
		Background:   true,
	})
	if !res.isError || !strings.Contains(res.content, "privacy protection failed") {
		t.Fatalf("startDetachedDelegate() = %+v, want privacy protection failed", res)
	}
}

func TestDetachedPrivacySequentialCancelledBeforeSlotSetsStateCancel(t *testing.T) {
	t.Parallel()

	_, turn := newPrivacyRuntimeTurn(t, &detachedToggleAnalyzer{}, "cht_seq", "cmpl_seq")
	firstRelease := make(chan struct{})
	firstStarted := make(chan struct{})
	secondFinished := make(chan DetachedResult, 1)

	provider := newFakeProvider(nil, []providerHandler{
		func(ctx context.Context, _ providerCall) (ProviderResponse, error) {
			close(firstStarted)
			<-firstRelease
			return ProviderResponse{Message: AssistantMessage{Content: "first done"}}, nil
		},
	})
	rt := newTestRuntime(&fakeResolver{team: testTeam(nil, member("researcher", nil))}, provider)

	var cancelSecond context.CancelFunc
	st := &turnState{
		rt:       rt,
		ctx:      context.Background(),
		parent:   &Completion{ID: "cmpl_seq", InstanceID: "inst_parent"},
		provider: wrapPrivacyProvider(provider, turn),
		req: CompletionRequest{
			ProjectID:    "prj_test",
			APIKeyID:     "key_test",
			WorkspaceID:  "wsp_1",
			ChatID:       "cht_seq",
			CompletionID: "cmpl_seq",
			Anonymize:    true,
			PrivacyTurn:  turn,
			DetachedTasks: &DetachedHooks{
				Start: func(_ context.Context, task DetachedTask) (DetachedExecution, error) {
					if task.Description == "first" {
						return DetachedExecution{
							Sink:   &EventBuffer{},
							Finish: func(DetachedResult) {},
						}, nil
					}
					ctx, cancel := context.WithCancel(context.Background())
					cancelSecond = cancel
					return DetachedExecution{
						Context: ctx,
						Sink:    &EventBuffer{},
						Finish: func(result DetachedResult) {
							secondFinished <- result
						},
					}, nil
				},
			},
		},
		team:   testTeam(nil, member("researcher", nil)),
		turnID: "cmpl_seq",
		model:  "model",
	}

	res1 := rt.startDetachedDelegate(st, delegateArgs{Description: "first", Prompt: "p1", SubagentType: "researcher", Background: true, Scheduling: "sequential"})
	if res1.isError {
		t.Fatalf("first startDetachedDelegate failed: %s", res1.content)
	}
	select {
	case <-firstStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("first sequential task did not start")
	}

	res2 := rt.startDetachedDelegate(st, delegateArgs{Description: "second", Prompt: "p2", SubagentType: "researcher", Background: true, Scheduling: "sequential"})
	if res2.isError {
		t.Fatalf("second startDetachedDelegate failed: %s", res2.content)
	}
	cancelSecond()

	select {
	case res := <-secondFinished:
		if res.Completion.Status != StatusCanceled {
			t.Fatalf("second status = %s, want cancelled", res.Completion.Status)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("second sequential task did not finish after cancel")
	}
	close(firstRelease)
}
