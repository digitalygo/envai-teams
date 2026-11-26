package scenario

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

func engineFixture(steps ...Step) Binding {
	return Binding{RunID: "run", ProjectID: "prj_test", APIKeyID: "key_test", WorkspaceID: "workspace", ChatID: "chat", Scenario: Scenario{Version: 1, Name: "example", Turns: []Turn{{Message: "hello", Lanes: []Lane{{ID: "root", Purpose: PurposeOrchestrator, Steps: steps}}}}}}
}

func registerEngine(t *testing.T, binding Binding) *Engine {
	t.Helper()
	engine := NewEngine()
	if _, err := engine.Register(binding); err != nil {
		t.Fatal(err)
	}
	return engine
}

func invocationContext(binding Binding, origin, purpose, instance, agent, prompt string) context.Context {
	ctx := usage.WithScope(context.Background(), usage.Scope{ProjectID: binding.ProjectID, APIKeyID: binding.APIKeyID, WorkspaceID: binding.WorkspaceID, ChatID: binding.ChatID, OriginType: "turn", OriginID: origin, Purpose: purpose})
	return orchestrator.WithProviderIdentity(ctx, orchestrator.ProviderIdentity{AgentName: agent, InstanceID: instance, TaskPrompt: prompt})
}

func rootContext(binding Binding) context.Context {
	return invocationContext(binding, "turn", PurposeOrchestrator, "root-instance", "leader", "hello")
}

func userMessages(text string) []orchestrator.Message {
	return []orchestrator.Message{{Role: "system", Content: "system"}, {Role: "user", Content: text}}
}

func getReport(t *testing.T, engine *Engine, runID string) Report {
	t.Helper()
	report, err := engine.Get(runID)
	if err != nil {
		t.Fatal(err)
	}
	return report
}

func TestEngineStreamReportsAndIsolatesCopies(t *testing.T) {
	t.Parallel()
	binding := engineFixture(Step{Expect: &Expectation{Model: "model", Tools: []string{"beta", "alpha"}}, Chunks: []string{"Hello", " ", "world"}, ToolCalls: []ToolCall{{ID: "lookup", Name: "alpha", Arguments: json.RawMessage(`{"value":"original"}`)}}}, Step{Chunks: []string{"done"}})
	engine := registerEngine(t, binding)
	binding.Scenario.Turns[0].Lanes[0].Steps[0].Chunks[0] = "mutated"
	binding.Scenario.Turns[0].Lanes[0].Steps[0].ToolCalls[0].Arguments[2] = 'X'
	report := getReport(t, engine, "run")
	if report.Status != "pending" || report.PendingSteps != 2 || report.ScenarioName != "example" {
		t.Fatalf("initial report: %+v", report)
	}
	report.Turns[0].Lanes[0].Steps[0].Status = "changed"
	var chunks []string
	response, err := engine.ChatStream(rootContext(binding), "model", userMessages("hello"), []orchestrator.Tool{{Name: "alpha"}, {Name: "beta"}}, func(delta string) error { chunks = append(chunks, delta); return nil })
	if err != nil || response.Message.Content != "Hello world" || !reflect.DeepEqual(chunks, []string{"Hello", " ", "world"}) {
		t.Fatalf("response %+v, chunks %v, err %v", response, chunks, err)
	}
	if response.Message.ToolCalls[0].Arguments != `{"value":"original"}` || response.Message.ToolCalls[0].ID != "lookup" || response.RequestID != "scenario:run:0:root:0" {
		t.Fatalf("tool response %+v", response)
	}
	if !response.CostPresent || response.ProviderCost == nil || *response.ProviderCost != "0.000000000000" || response.InputTokensObserved == nil || *response.InputTokensObserved != 0 {
		t.Fatalf("zero usage missing: %+v", response)
	}
	report = getReport(t, engine, "run")
	if report.Status != "running" || report.ConsumedSteps != 1 || report.PendingSteps != 1 || report.Turns[0].Lanes[0].InstanceID != "root-instance" {
		t.Fatalf("partial report: %+v", report)
	}
	response, err = engine.Chat(rootContext(binding), "model", userMessages("hello"), nil)
	if err != nil || response.Message.Content != "done" {
		t.Fatalf("final call: %+v %v", response, err)
	}
	report = getReport(t, engine, "run")
	if report.Status != "completed" || report.ConsumedSteps != 2 || report.PendingSteps != 0 || report.Turns[0].Status != "completed" {
		t.Fatalf("final report: %+v", report)
	}
	if err := engine.Delete("run"); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.Get("run"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted report found: %v", err)
	}
	if _, err := engine.Register(engineFixture(Step{})); err != nil {
		t.Fatal(err)
	}
}

func TestEngineRegistrationBoundsAndConflicts(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"run", "project", "api_key", "workspace", "chat"} {
		t.Run(key, func(t *testing.T) {
			binding := engineFixture(Step{})
			switch key {
			case "run":
				binding.RunID = ""
			case "project":
				binding.ProjectID = "has space"
			case "api_key":
				binding.APIKeyID = ""
			case "workspace":
				binding.WorkspaceID = "\x00"
			case "chat":
				binding.ChatID = strings.Repeat("c", 257)
			}
			if _, err := NewEngine().Register(binding); !errors.Is(err, ErrInvalid) {
				t.Fatalf("invalid binding accepted: %v", err)
			}
		})
	}
	engine := registerEngine(t, engineFixture(Step{}))
	malformedID := engineFixture(Step{})
	malformedID.RunID = string([]byte{0xff})
	if _, err := engine.Register(malformedID); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid UTF-8 ID accepted: %v", err)
	}
	for _, change := range []func(*Binding){func(b *Binding) { b.ChatID = "other" }, func(b *Binding) { b.RunID = "other" }} {
		binding := engineFixture(Step{})
		change(&binding)
		if _, err := engine.Register(binding); !errors.Is(err, ErrConflict) {
			t.Fatalf("conflict accepted: %v", err)
		}
	}
	invalid := engineFixture(Step{})
	invalid.Scenario.Version = 2
	if _, err := engine.Register(invalid); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid manifest accepted: %v", err)
	}
	for index := 1; index < MaxRuns; index++ {
		binding := engineFixture(Step{})
		binding.RunID, binding.ChatID = fmt.Sprint(index), fmt.Sprint(index)
		if _, err := engine.Register(binding); err != nil {
			t.Fatal(err)
		}
	}
	last := engineFixture(Step{})
	last.RunID, last.ChatID = "overflow", "overflow"
	if _, err := engine.Register(last); !errors.Is(err, ErrLimit) {
		t.Fatalf("run limit bypassed: %v", err)
	}
	for _, action := range []func() error{func() error { return engine.Delete("missing") }, func() error { return engine.Release("missing", "gate") }, func() error { return engine.Release("run", "missing") }} {
		if err := action(); !errors.Is(err, ErrNotFound) {
			t.Fatalf("unknown resource: %v", err)
		}
	}
	if err := engine.Delete("run"); err != nil {
		t.Fatal(err)
	}
}

func TestEngineBarriersCancellationAndDeletion(t *testing.T) {
	t.Parallel()
	for _, cancelCall := range []bool{false, true} {
		t.Run(fmt.Sprint(cancelCall), func(t *testing.T) {
			t.Parallel()
			binding := engineFixture(Step{Chunks: []string{"visible"}, WaitFor: "gate"})
			engine := registerEngine(t, binding)
			ctx, cancel := context.WithCancel(rootContext(binding))
			defer cancel()
			started := make(chan struct{})
			done := make(chan error, 1)
			go func() {
				_, err := engine.ChatStream(ctx, "model", userMessages("hello"), nil, func(string) error { close(started); return nil })
				done <- err
			}()
			<-started
			report := getReport(t, engine, "run")
			if report.Status != "running" || report.InFlight != 1 || report.PendingSteps != 0 || report.ConsumedSteps != 0 || report.Turns[0].Lanes[0].Steps[0].Status != "in_flight" {
				t.Fatalf("in-flight report: %+v", report)
			}
			if err := engine.Delete("run"); !errors.Is(err, ErrConflict) {
				t.Fatalf("deleted active run: %v", err)
			}
			if cancelCall {
				cancel()
			} else {
				if err := engine.Release("run", "gate"); err != nil {
					t.Fatal(err)
				}
				if err := engine.Release("run", "gate"); err != nil {
					t.Fatal(err)
				}
			}
			select {
			case err := <-done:
				if cancelCall && !errors.Is(err, context.Canceled) || !cancelCall && err != nil {
					t.Fatalf("call err: %v", err)
				}
			case <-time.After(time.Second):
				t.Fatal("barrier call stuck")
			}
			report = getReport(t, engine, "run")
			if report.Status != "completed" || report.InFlight != 0 || report.ConsumedSteps != 1 {
				t.Fatalf("final report: %+v", report)
			}
			if cancelCall && report.Turns[0].Lanes[0].Steps[0].Outcome != "cancelled" {
				t.Fatalf("outcome: %+v", report)
			}
			if !cancelCall && !reflect.DeepEqual(report.ReleasedBarriers, []string{"gate"}) {
				t.Fatalf("release not reported: %+v", report)
			}
			if err := engine.Delete("run"); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestEngineDelaysAndCallbackErrors(t *testing.T) {
	t.Parallel()
	for _, chunks := range [][]string{nil, {"one", "two"}} {
		t.Run(fmt.Sprint(len(chunks)), func(t *testing.T) {
			binding := engineFixture(Step{Chunks: chunks, DelayMS: 60000})
			engine := registerEngine(t, binding)
			ctx, cancel := context.WithTimeout(rootContext(binding), 10*time.Millisecond)
			defer cancel()
			response, err := engine.Chat(ctx, "model", userMessages("hello"), nil)
			if !errors.Is(err, context.DeadlineExceeded) || len(chunks) > 0 && response.Message.Content != "one" {
				t.Fatalf("response %+v err %v", response, err)
			}
			if report := getReport(t, engine, "run"); report.InFlight != 0 {
				t.Fatalf("leaked call: %+v", report)
			}
		})
	}
	binding := engineFixture(Step{Chunks: []string{"one"}, DelayMS: 1}, Step{DelayMS: 1})
	engine := registerEngine(t, binding)
	for range 2 {
		if _, err := engine.Chat(rootContext(binding), "model", userMessages("hello"), nil); err != nil {
			t.Fatal(err)
		}
	}
	binding = engineFixture(Step{Chunks: []string{"one", "two"}})
	engine = registerEngine(t, binding)
	streamErr := errors.New("connection closed")
	_, err := engine.ChatStream(rootContext(binding), "model", userMessages("hello"), nil, func(string) error { return streamErr })
	if !errors.Is(err, streamErr) || getReport(t, engine, "run").InFlight != 0 {
		t.Fatalf("callback failure: %v", err)
	}
	ctx, cancel := context.WithCancel(rootContext(binding))
	cancel()
	if _, err := engine.Chat(ctx, "model", nil, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("pre-cancelled call: %v", err)
	}
}

func TestEngineCancelledIncompleteRunCanBeDeletedAndRegisteredAgain(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name          string
		remainingStep bool
		remainingTurn bool
	}{
		{name: "remaining step", remainingStep: true},
		{name: "remaining turn", remainingTurn: true},
		{name: "remaining step and turn", remainingStep: true, remainingTurn: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			binding := engineFixture(Step{Chunks: []string{"partial"}, WaitFor: "gate"})
			if test.remainingStep {
				binding.Scenario.Turns[0].Lanes[0].Steps = append(binding.Scenario.Turns[0].Lanes[0].Steps, Step{Chunks: []string{"finished"}})
			}
			if test.remainingTurn {
				binding.Scenario.Turns = append(binding.Scenario.Turns, engineFixture(Step{Chunks: []string{"next turn"}}).Scenario.Turns[0])
			}
			engine := registerEngine(t, binding)
			initial := getReport(t, engine, binding.RunID)
			ctx, cancel := context.WithCancel(rootContext(binding))
			defer cancel()
			started := make(chan struct{})
			done := make(chan error, 1)
			go func() {
				_, err := engine.ChatStream(ctx, "model", userMessages("hello"), nil, func(string) error {
					close(started)
					return nil
				})
				done <- err
			}()
			<-started
			if err := engine.Delete(binding.RunID); !errors.Is(err, ErrConflict) {
				t.Fatalf("deleted call still in flight: %v", err)
			}
			cancel()
			select {
			case err := <-done:
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("cancelled call: %v", err)
				}
			case <-time.After(time.Second):
				t.Fatal("cancelled provider call did not finish")
			}
			report := getReport(t, engine, binding.RunID)
			if report.InFlight != 0 || report.ConsumedSteps != 1 || report.PendingSteps != initial.PendingSteps-1 || report.PendingSteps == 0 || report.Turns[0].Lanes[0].Steps[0].Outcome != "cancelled" {
				t.Fatalf("cancelled incomplete report: %+v", report)
			}
			if err := engine.Delete(binding.RunID); err != nil {
				t.Fatalf("could not discard cancelled incomplete run: %v", err)
			}
			if _, err := engine.Get(binding.RunID); !errors.Is(err, ErrNotFound) {
				t.Fatalf("deleted run still exists: %v", err)
			}
			reset, err := engine.Register(binding)
			if err != nil {
				t.Fatalf("could not register the same run and owner again: %v", err)
			}
			if reset.Status != "pending" || reset.ConsumedSteps != 0 || reset.PendingSteps != initial.PendingSteps || reset.InFlight != 0 || reset.Turns[0].OriginID != "" || reset.Turns[0].Lanes[0].InstanceID != "" || len(reset.ReleasedBarriers) != 0 {
				t.Fatalf("new registration retained old execution state: %+v", reset)
			}
			if err := engine.Release(binding.RunID, "gate"); err != nil {
				t.Fatal(err)
			}
			for turnIndex, turn := range binding.Scenario.Turns {
				freshContext := invocationContext(binding, fmt.Sprintf("fresh-turn-%d", turnIndex), PurposeOrchestrator, fmt.Sprintf("fresh-root-%d", turnIndex), "leader", turn.Message)
				for _, step := range turn.Lanes[0].Steps {
					response, err := engine.Chat(freshContext, "model", userMessages(turn.Message), nil)
					if err != nil || response.Message.Content != strings.Join(step.Chunks, "") {
						t.Fatalf("registered scenario could not run again: %+v %v", response, err)
					}
				}
			}
			if report := getReport(t, engine, binding.RunID); report.Status != "completed" || report.PendingSteps != 0 || report.ConsumedSteps != initial.PendingSteps {
				t.Fatalf("registered scenario did not complete: %+v", report)
			}
		})
	}
}

func TestEngineErrorIsConsumedAndUsageObserved(t *testing.T) {
	t.Parallel()
	for _, status := range []int{400, 503} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			binding := engineFixture(Step{Chunks: []string{"partial"}, Error: &ScriptError{Status: status, Message: "scripted outage"}})
			engine := registerEngine(t, binding)
			recorder := &scenarioRecorder{}
			engine.SetUsageRecorder(recorder, "test-account")
			response, err := engine.Chat(rootContext(binding), "model", userMessages("hello"), nil)
			var providerErr *orchestrator.ProviderError
			if !errors.As(err, &providerErr) || providerErr.StatusCode != status || response.Message.Content != "partial" {
				t.Fatalf("scripted error: %+v %v", response, err)
			}
			report := getReport(t, engine, "run")
			if report.Status != "completed" || report.Failure != nil || report.Turns[0].Lanes[0].Steps[0].Outcome != "scripted_error" {
				t.Fatalf("scripted failure report: %+v", report)
			}
			if len(recorder.intents) != 1 || len(recorder.observations) != 1 || recorder.intents[0].Provider != "scenario" || recorder.intents[0].Account != "test-account" || response.InvocationID == "" {
				t.Fatalf("usage: %+v %+v", recorder.intents, recorder.observations)
			}
			observation := recorder.observations[0]
			if observation.Status != "failed" || observation.ErrorCode != fmt.Sprintf("http_%d", status) || observation.Cost == nil || *observation.Cost != "0.000000000000" || observation.Currency != "USD" {
				t.Fatalf("observation: %+v", observation)
			}
		})
	}
}

type scenarioRecorder struct {
	mu               sync.Mutex
	intents          []usage.Intent
	observations     []usage.Observation
	beginErr         error
	finishErr        error
	finishContextErr error
}

func (r *scenarioRecorder) Begin(_ context.Context, intent usage.Intent) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.intents = append(r.intents, intent)
	return r.beginErr
}

func (r *scenarioRecorder) Finish(ctx context.Context, _ usage.Intent, observation usage.Observation) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.observations = append(r.observations, observation)
	r.finishContextErr = ctx.Err()
	return r.finishErr
}
