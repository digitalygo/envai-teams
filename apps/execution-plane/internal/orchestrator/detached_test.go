package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

func TestDetachedParentTerminatesBeforeChildAndAcceptsNextTurn(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	started := make(chan usage.Scope, 1)
	completed := make(chan DetachedResult, 1)
	childEvents := &EventBuffer{}
	provider := newFakeProvider([]providerHandler{
		respondUsage("", 10, 20, delegateCall("c1", "work", "do work", "researcher", "", true)),
		respondUsage("Started", 30, 40),
		respondUsage("Next request", 50, 60),
	}, []providerHandler{func(ctx context.Context, call providerCall) (ProviderResponse, error) {
		scope, _ := usage.FromContext(ctx)
		started <- scope
		select {
		case <-release:
		case <-ctx.Done():
			return ProviderResponse{}, ctx.Err()
		}
		return respondUsage("Full child output", 70, 80)(ctx, call)
	}})
	rt := newTestRuntime(&fakeResolver{team: testTeam(nil, member("researcher", nil))}, provider)
	req := testRequest("cht_1", testUser("start"))
	req.DetachedTasks = &DetachedHooks{Start: func(_ context.Context, task DetachedTask) (DetachedExecution, error) {
		return DetachedExecution{Sink: childEvents, Finish: func(result DetachedResult) { completed <- result }}, nil
	}}
	parentEvents := &EventBuffer{}
	parentDone := make(chan Completion, 1)
	go func() {
		completion, err := rt.ExecuteTurn(context.Background(), req, parentEvents)
		if err != nil {
			t.Error(err)
		}
		parentDone <- completion
	}()
	var parent Completion
	select {
	case parent = <-parentDone:
	case <-time.After(3 * time.Second):
		t.Fatal("parent waited for detached child")
	}
	var scope usage.Scope
	select {
	case scope = <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("child never started")
	}
	if parent.Usage.PromptTokens != 40 || parent.Usage.CompletionTokens != 60 {
		t.Fatalf("parent includes child usage: %+v", parent.Usage)
	}
	if scope.OriginID == parent.ID || scope.OriginType != "turn" {
		t.Fatalf("child scope not independent: %+v", scope)
	}
	second, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("next")), &EventBuffer{})
	if err != nil || second.Status != StatusSucceeded {
		t.Fatalf("next request failed: %+v %v", second, err)
	}
	terminalCount := len(parentEvents.Events())
	release <- struct{}{}
	select {
	case result := <-completed:
		if result.Output != "Full child output" || result.Completion.Status != StatusSucceeded || result.Task.OriginTurnID != parent.ID {
			t.Fatalf("result: %+v", result)
		}
		if result.Completion.Usage.PromptTokens != 70 {
			t.Fatalf("child usage: %+v", result.Completion.Usage)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("child did not complete")
	}
	if len(parentEvents.Events()) != terminalCount {
		t.Fatal("child emitted after parent terminal")
	}
	if len(eventsOfType(childEvents.Events(), EventAgentDone)) != 1 {
		t.Fatal("child missing terminal agent event")
	}
}

func TestDetachedClientBrokerSurvivesParentCancellationAndRejectsForeignCancel(t *testing.T) {
	release := make(chan struct{})
	completed := make(chan DetachedResult, 1)
	childEvents := &EventBuffer{}
	var task DetachedTask
	var broker *clienttools.Broker
	researcher := member("researcher", nil)
	researcher.Agent.ExternalToolsEnabled = []ToolSpec{{Name: "send_email"}}
	provider := newFakeProvider([]providerHandler{
		respond("", delegateCall("c1", "work", "do work", "researcher", "", true)), respond("Started"),
	}, []providerHandler{func(ctx context.Context, call providerCall) (ProviderResponse, error) {
		select {
		case <-release:
		case <-ctx.Done():
			return ProviderResponse{}, ctx.Err()
		}
		return respond("", clientToolCall("client1", "send_email", `{"to":"a"}`))(ctx, call)
	}, respond("tool complete")})
	rt := newTestRuntime(&fakeResolver{team: testTeam(nil, researcher)}, provider)
	rt.SetClientToolsRegistry(&fakeClientToolsRegistry{defs: []clienttools.Definition{clientToolDef("send_email", time.Minute)}})
	parentBroker := clienttools.NewBroker(&fakeClientSigner{sig: "sig", kid: "kid"}, "parent")
	req := testRequest("cht_1", testUser("start"))
	req.ClientTools = parentBroker
	req.DetachedTasks = &DetachedHooks{Start: func(_ context.Context, info DetachedTask) (DetachedExecution, error) {
		task = info
		broker = clienttools.NewBroker(&fakeClientSigner{sig: "sig", kid: "kid"}, task.TaskID)
		return DetachedExecution{Sink: childEvents, Broker: broker, Finish: func(result DetachedResult) { completed <- result }}, nil
	}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if _, err := rt.ExecuteTurn(ctx, req, &EventBuffer{}); err != nil {
		t.Fatal(err)
	}
	cancel()
	parentBroker.CancelTurn()
	if rt.CancelDetached("other", task.WorkspaceID, task.ChatID, task.TaskID) {
		t.Fatal("foreign owner cancelled task")
	}
	close(release)
	event := waitForEvent(t, childEvents, EventAgentToolRequest)
	callID := event.Payload["call_id"].(string)
	if err := parentBroker.Resolve(callID, "wrong", false); !errors.Is(err, clienttools.ErrNotFound) {
		t.Fatalf("parent broker owns child request: %v", err)
	}
	if err := broker.Resolve(callID, "correct", false); err != nil {
		t.Fatal(err)
	}
	select {
	case result := <-completed:
		if result.Completion.Status != StatusSucceeded {
			t.Fatalf("result %+v", result)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("child blocked")
	}
}

func TestDetachedExplicitCancellationAndAdmissionFailure(t *testing.T) {
	for _, admissionError := range []bool{false, true} {
		t.Run(map[bool]string{false: "cancel", true: "admission error"}[admissionError], func(t *testing.T) {
			completed := make(chan DetachedResult, 1)
			var task DetachedTask
			provider := newFakeProvider([]providerHandler{respond("", delegateCall("c1", "work", "do work", "researcher", "", true)), respond("Done")}, []providerHandler{func(ctx context.Context, _ providerCall) (ProviderResponse, error) {
				<-ctx.Done()
				return ProviderResponse{}, ctx.Err()
			}})
			rt := newTestRuntime(&fakeResolver{team: testTeam(nil, member("researcher", nil))}, provider)
			req := testRequest("cht_1", testUser("start"))
			req.DetachedTasks = &DetachedHooks{Start: func(_ context.Context, info DetachedTask) (DetachedExecution, error) {
				task = info
				if admissionError {
					return DetachedExecution{}, errors.New("unavailable")
				}
				return DetachedExecution{Finish: func(result DetachedResult) { completed <- result }}, nil
			}}
			if _, err := rt.ExecuteTurn(context.Background(), req, &EventBuffer{}); err != nil {
				t.Fatal(err)
			}
			if admissionError {
				if rt.CancelDetached(task.ProjectID, task.WorkspaceID, task.ChatID, task.TaskID) {
					t.Fatal("failed admission retained")
				}
				return
			}
			if !rt.CancelDetached(task.ProjectID, task.WorkspaceID, task.ChatID, task.TaskID) {
				t.Fatal("task unavailable after parent terminal")
			}
			select {
			case result := <-completed:
				if result.Completion.Status != StatusCanceled {
					t.Fatalf("result %+v", result)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("cancel failed")
			}
		})
	}
}

type detachedReporter struct {
	closeErr   error
	summaryErr error
	summary    usage.Summary
	scopes     []usage.Scope
}

func (r *detachedReporter) CloseScope(_ context.Context, scope usage.Scope) error {
	r.scopes = append(r.scopes, scope)
	return r.closeErr
}
func (r *detachedReporter) Summary(context.Context, usage.Scope) (usage.Summary, error) {
	return r.summary, r.summaryErr
}

func TestDetachedAccountingScopeAndErrors(t *testing.T) {
	for _, tc := range []struct {
		name                   string
		closeErr, errorSummary error
		status                 string
		unknown                bool
	}{
		{name: "complete", status: "complete"},
		{name: "pending", status: "pending", unknown: true},
		{name: "close error", closeErr: errors.New("close"), unknown: true},
		{name: "summary error", errorSummary: errors.New("summary"), unknown: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reporter := &detachedReporter{closeErr: tc.closeErr, summaryErr: tc.errorSummary, summary: usage.Summary{Status: tc.status}}
			rt := &Runtime{usageReporter: reporter}
			scope := usage.Scope{ProjectID: "u", WorkspaceID: "w", ChatID: "c", OriginType: "turn", OriginID: "child"}
			completion := Completion{}
			rt.finishDetachedUsage(usage.WithScope(context.Background(), scope), &completion)
			if completion.CostUnknown != tc.unknown || len(reporter.scopes) != 1 || reporter.scopes[0].OriginID != "child" {
				t.Fatalf("completion %+v scope %+v", completion, reporter.scopes)
			}
		})
	}
}

func TestDetachedFailureAndCompletionPersistence(t *testing.T) {
	completed := make(chan DetachedResult, 1)
	provider := newFakeProvider([]providerHandler{respond("", delegateCall("c1", "work", "do work", "researcher", "", true)), respond("Done")}, []providerHandler{func(context.Context, providerCall) (ProviderResponse, error) {
		return ProviderResponse{}, errors.New("child failed")
	}})
	rt := newTestRuntime(&fakeResolver{team: testTeam(nil, member("researcher", nil))}, provider)
	writer := &fakeWriter{}
	rt.SetWriter(writer)
	req := testRequest("cht_1", testUser("start"))
	req.DetachedTasks = &DetachedHooks{Start: func(context.Context, DetachedTask) (DetachedExecution, error) {
		return DetachedExecution{Finish: func(result DetachedResult) { completed <- result }}, nil
	}}
	if _, err := rt.ExecuteTurn(context.Background(), req, &EventBuffer{}); err != nil {
		t.Fatal(err)
	}
	select {
	case result := <-completed:
		if result.Completion.Status != StatusFailed || result.Error == "" {
			t.Fatalf("result %+v", result)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("child never completed")
	}
	if writer.WriteCount() != 2 {
		t.Fatalf("completion records %d, want parent and task", writer.WriteCount())
	}
}

func TestDetachedAdmissionValidatesMemberAndConfiguration(t *testing.T) {
	for _, tc := range []struct {
		name, member string
		hooks        *DetachedHooks
	}{
		{name: "unknown member", member: "missing", hooks: &DetachedHooks{}},
		{name: "missing hook", member: "researcher", hooks: &DetachedHooks{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			provider := newFakeProvider([]providerHandler{respond("", delegateCall("c1", "work", "do work", tc.member, "", true)), respond("Done")}, nil)
			rt := newTestRuntime(&fakeResolver{team: testTeam(nil, member("researcher", nil))}, provider)
			req := testRequest("cht_1", testUser("start"))
			req.DetachedTasks = tc.hooks
			if _, err := rt.ExecuteTurn(context.Background(), req, &EventBuffer{}); err != nil {
				t.Fatal(err)
			}
			if len(provider.ChildCalls()) != 0 {
				t.Fatal("invalid admission reached provider")
			}
		})
	}
}

func TestDetachedCapacityAndQueuedCancellation(t *testing.T) {
	tasks := make([]DetachedTask, 0)
	completed := make(chan DetachedResult, maxRunningBackground+maxQueuedBackground)
	started := make(chan struct{}, maxRunningBackground+maxQueuedBackground)
	calls := make([]ToolCall, maxRunningBackground+maxQueuedBackground+1)
	handlers := make([]providerHandler, maxRunningBackground+maxQueuedBackground)
	for i := range calls {
		calls[i] = delegateCall(NewCompletionID(), "work", NewCompletionID(), "researcher", "", true)
	}
	for i := range handlers {
		handlers[i] = func(ctx context.Context, _ providerCall) (ProviderResponse, error) {
			started <- struct{}{}
			<-ctx.Done()
			return ProviderResponse{}, ctx.Err()
		}
	}
	provider := newFakeProvider([]providerHandler{respond("", calls...), respond("Started")}, handlers)
	rt := newTestRuntime(&fakeResolver{team: testTeam(nil, member("researcher", nil))}, provider)
	req := testRequest("cht_1", testUser("start"))
	req.DetachedTasks = &DetachedHooks{Start: func(_ context.Context, task DetachedTask) (DetachedExecution, error) {
		tasks = append(tasks, task)
		return DetachedExecution{Finish: func(result DetachedResult) { completed <- result }}, nil
	}}
	if _, err := rt.ExecuteTurn(context.Background(), req, &EventBuffer{}); err != nil {
		t.Fatal(err)
	}
	if len(tasks) != maxRunningBackground+maxQueuedBackground {
		t.Fatalf("admitted %d", len(tasks))
	}
	for range maxRunningBackground {
		select {
		case <-started:
		case <-time.After(3 * time.Second):
			t.Fatal("running capacity not reached")
		}
	}
	select {
	case <-started:
		t.Fatal("running limit exceeded")
	default:
	}
	for _, task := range tasks {
		if !rt.CancelDetached(task.ProjectID, task.WorkspaceID, task.ChatID, task.TaskID) {
			t.Fatal("cancel missing task")
		}
	}
	for range tasks {
		select {
		case result := <-completed:
			if result.Completion.Status != StatusCanceled {
				t.Fatalf("result %+v", result)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("queued task did not cancel")
		}
	}
}

func TestDetachedSequentialSchedulingAndInvalidEnum(t *testing.T) {
	for _, scheduling := range []string{"sequential", "invalid"} {
		t.Run(scheduling, func(t *testing.T) {
			started := make(chan struct{}, 3)
			release := make(chan struct{})
			completed := make(chan DetachedResult, 3)
			defer close(release)
			calls := make([]ToolCall, 3)
			handlers := make([]providerHandler, 3)
			for i := range calls {
				call := delegateCall(NewCompletionID(), "work", NewCompletionID(), "researcher", "", true)
				args, err := parseDelegateArgs(call.Arguments)
				if err != nil {
					t.Fatal(err)
				}
				args.Scheduling = scheduling
				encoded, err := json.Marshal(args)
				if err != nil {
					t.Fatal(err)
				}
				call.Arguments = string(encoded)
				calls[i] = call
				handlers[i] = func(ctx context.Context, call providerCall) (ProviderResponse, error) {
					started <- struct{}{}
					select {
					case <-release:
					case <-ctx.Done():
						return ProviderResponse{}, ctx.Err()
					}
					return respond("done")(ctx, call)
				}
			}
			provider := newFakeProvider([]providerHandler{respond("", calls...), respond("Started")}, handlers)
			rt := newTestRuntime(&fakeResolver{team: testTeam(nil, member("researcher", nil))}, provider)
			admitted := 0
			req := testRequest("cht_1", testUser("start"))
			req.DetachedTasks = &DetachedHooks{Start: func(_ context.Context, task DetachedTask) (DetachedExecution, error) {
				admitted++
				if task.Scheduling != scheduling {
					t.Errorf("schedule %q", task.Scheduling)
				}
				return DetachedExecution{Finish: func(result DetachedResult) { completed <- result }}, nil
			}}
			if _, err := rt.ExecuteTurn(context.Background(), req, &EventBuffer{}); err != nil {
				t.Fatal(err)
			}
			if scheduling == "invalid" {
				if admitted != 0 || len(provider.ChildCalls()) != 0 {
					t.Fatal("invalid schedule reached child")
				}
				return
			}
			for range 3 {
				select {
				case <-started:
				case <-time.After(3 * time.Second):
					t.Fatal("sequential task did not start")
				}
				select {
				case <-started:
					t.Fatal("sequential tasks overlapped")
				case <-time.After(10 * time.Millisecond):
				}
				release <- struct{}{}
				select {
				case result := <-completed:
					if result.Completion.Status != StatusSucceeded {
						t.Fatalf("result %+v", result)
					}
				case <-time.After(3 * time.Second):
					t.Fatal("task did not complete")
				}
			}
		})
	}
}
