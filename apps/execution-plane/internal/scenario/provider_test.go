package scenario

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

func TestInputAssertionsUseOrderedActualMessages(t *testing.T) {
	t.Parallel()
	text := func(value string) *string { return &value }
	messages := []orchestrator.Message{{Role: "system", Content: "rules"}, {Role: "user", Content: "hello"}, {Role: "assistant", Content: "checking"}, {Role: "tool", ToolCallID: "lookup", Content: `{"order_id":"real","status":"shipped"}`}, {Role: "user", Content: "continue"}}
	for _, test := range []struct {
		name    string
		expect  *Expectation
		model   string
		tools   []orchestrator.Tool
		wantErr bool
	}{
		{name: "none"},
		{name: "model", expect: &Expectation{Model: "model"}, model: "model"},
		{name: "wrong model", expect: &Expectation{Model: "wanted"}, model: "other", wantErr: true},
		{name: "unordered tools", expect: &Expectation{Tools: []string{"a", "b"}}, tools: []orchestrator.Tool{{Name: "b"}, {Name: "a"}}},
		{name: "extra tool", expect: &Expectation{Tools: []string{}}, tools: []orchestrator.Tool{{Name: "a"}}, wantErr: true},
		{name: "missing tool", expect: &Expectation{Tools: []string{"a"}}, wantErr: true},
		{name: "empty tools", expect: &Expectation{Tools: []string{}}},
		{name: "real tool exact", expect: &Expectation{Messages: []MessageExpectation{{Role: "user", Equals: text("hello")}, {Role: "tool", ToolCallID: "lookup", Equals: text(`{"order_id":"real","status":"shipped"}`)}}}},
		{name: "real tool contains", expect: &Expectation{Messages: []MessageExpectation{{ToolCallID: "lookup", Contains: text(`"status":"shipped"`)}}}},
		{name: "wrong tool ID", expect: &Expectation{Messages: []MessageExpectation{{Role: "tool", ToolCallID: "fabricated", Contains: text("shipped")}}}, wantErr: true},
		{name: "wrong content", expect: &Expectation{Messages: []MessageExpectation{{Role: "tool", ToolCallID: "lookup", Contains: text("pending")}}}, wantErr: true},
		{name: "wrong order", expect: &Expectation{Messages: []MessageExpectation{{Equals: text("continue")}, {Equals: text("hello")}}}, wantErr: true},
		{name: "cannot reuse a message", expect: &Expectation{Messages: []MessageExpectation{{Equals: text("hello")}, {Equals: text("hello")}}}, wantErr: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			if err := assertInput(test.expect, test.model, messages, test.tools); (err != nil) != test.wantErr {
				t.Fatalf("assertion err: %v", err)
			}
		})
	}
}

func TestUnexpectedCallsLatchFirstFailure(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, code string
		mutate     func(*Binding)
		context    func(Binding) context.Context
		model      string
		messages   []orchestrator.Message
		tools      []orchestrator.Tool
	}{
		{name: "model", code: "input_mismatch", mutate: func(b *Binding) { b.Scenario.Turns[0].Lanes[0].Steps[0].Expect = &Expectation{Model: "wanted"} }},
		{name: "empty tools", code: "input_mismatch", mutate: func(b *Binding) { b.Scenario.Turns[0].Lanes[0].Steps[0].Expect = &Expectation{Tools: []string{}} }, tools: []orchestrator.Tool{{Name: "extra"}}},
		{name: "identity", code: "missing_identity", context: func(b Binding) context.Context {
			return usage.WithScope(context.Background(), usage.Scope{ProjectID: b.ProjectID, APIKeyID: b.APIKeyID, WorkspaceID: b.WorkspaceID, ChatID: b.ChatID, OriginType: "turn", OriginID: "turn", Purpose: PurposeOrchestrator})
		}},
		{name: "wrong origin type", code: "missing_identity", context: func(b Binding) context.Context {
			ctx := rootContext(b)
			scope, _ := usage.FromContext(ctx)
			scope.OriginType = "upload"
			return usage.WithScope(ctx, scope)
		}},
		{name: "empty origin", code: "missing_identity", context: func(b Binding) context.Context {
			return invocationContext(b, "", PurposeOrchestrator, "root-instance", "leader", "hello")
		}},
		{name: "child first", code: "unexpected_turn", context: func(b Binding) context.Context {
			return invocationContext(b, "turn", PurposeSubagent, "child", "helper", "task")
		}},
		{name: "wrong prompt", code: "turn_message_mismatch", context: func(b Binding) context.Context {
			return invocationContext(b, "turn", PurposeOrchestrator, "root-instance", "leader", "other")
		}},
		{name: "wrong actual message", code: "turn_message_mismatch", messages: userMessages("other")},
		{name: "unconfigured title", code: "unexpected_lane", context: func(b Binding) context.Context {
			return invocationContext(b, "turn", PurposeTitle, "root-instance", "leader", "hello")
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			binding := engineFixture(Step{})
			if test.mutate != nil {
				test.mutate(&binding)
			}
			engine := registerEngine(t, binding)
			ctx := rootContext(binding)
			if test.context != nil {
				ctx = test.context(binding)
			}
			messages := test.messages
			if messages == nil {
				messages = userMessages("hello")
			}
			_, err := engine.Chat(ctx, test.model, messages, test.tools)
			if !errors.Is(err, ErrFailed) {
				t.Fatalf("unexpected err: %v", err)
			}
			first := err.Error()
			_, err = engine.Chat(rootContext(binding), "wanted", userMessages("hello"), nil)
			if err == nil || err.Error() != first {
				t.Fatalf("failure not sticky: %v", err)
			}
			report := getReport(t, engine, "run")
			if report.Status != "failed" || report.Failure == nil || report.Failure.Code != test.code || report.ConsumedSteps != 0 {
				t.Fatalf("failure report: %+v", report)
			}
			report.Failure.Code = "mutated"
			if got := getReport(t, engine, "run"); got.Failure.Code != test.code {
				t.Fatal("report mutation changed engine")
			}
			if err := engine.Delete("run"); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestMissingScopeAndForeignOwnersDoNotConsumeOrFailRun(t *testing.T) {
	t.Parallel()
	binding := engineFixture(Step{})
	engine := registerEngine(t, binding)
	if _, err := engine.Chat(context.Background(), "model", nil, nil); !errors.Is(err, ErrInvalid) {
		t.Fatalf("missing scope: %v", err)
	}
	for _, field := range []string{"user", "workspace", "chat"} {
		foreign := binding
		switch field {
		case "user":
			foreign.ProjectID = "foreign"
		case "workspace":
			foreign.WorkspaceID = "foreign"
		case "chat":
			foreign.ChatID = "foreign"
		}
		if _, err := engine.Chat(rootContext(foreign), "model", userMessages("hello"), nil); !errors.Is(err, ErrNotFound) {
			t.Fatalf("foreign owner: %v", err)
		}
	}
	if report := getReport(t, engine, "run"); report.Status != "pending" || report.Failure != nil {
		t.Fatalf("foreign call changed report: %+v", report)
	}
}

func TestMultipleTurnsTitleCompactionAndHistory(t *testing.T) {
	t.Parallel()
	first := engineFixture(Step{Chunks: []string{"first"}})
	first.Scenario.Turns[0].Lanes = append(first.Scenario.Turns[0].Lanes, Lane{ID: "title", Purpose: PurposeTitle, Steps: []Step{{Chunks: []string{"a title"}}}}, Lane{ID: "compact", Purpose: PurposeCompaction, Steps: []Step{{Chunks: []string{"summary"}}}})
	second := engineFixture(Step{Chunks: []string{"second"}}).Scenario.Turns[0]
	second.Message = "again"
	first.Scenario.Turns = append(first.Scenario.Turns, second)
	engine := registerEngine(t, first)
	for _, purpose := range []string{PurposeTitle, PurposeCompaction, PurposeOrchestrator} {
		ctx := invocationContext(first, "turn", purpose, "root-instance", "leader", "hello")
		if _, err := engine.Chat(ctx, "model", userMessages("hello"), nil); err != nil {
			t.Fatal(err)
		}
	}
	ctx := invocationContext(first, "next-turn", PurposeOrchestrator, "next-root", "leader", "again")
	response, err := engine.Chat(ctx, "model", append(userMessages("hello"), orchestrator.Message{Role: "assistant", Content: "first"}, orchestrator.Message{Role: "user", Content: "again"}, orchestrator.Message{Role: "user", Content: "attachment", Attachment: true}), nil)
	if err != nil || response.Message.Content != "second" {
		t.Fatalf("next turn: %+v %v", response, err)
	}
	report := getReport(t, engine, "run")
	if report.Status != "completed" || report.ConsumedSteps != 4 || report.Turns[1].OriginID != "next-turn" {
		t.Fatalf("turn report: %+v", report)
	}
	if _, err := engine.Chat(invocationContext(first, "extra-turn", PurposeOrchestrator, "extra-root", "leader", "again"), "model", userMessages("again"), nil); !errors.Is(err, ErrFailed) {
		t.Fatalf("extra turn: %v", err)
	}
	if getReport(t, engine, "run").Failure.Code != "extra_turn" {
		t.Fatal("missing extra turn diagnostic")
	}
}

func TestTurnAndInstanceOwnership(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, code string
		ctx        func(Binding) context.Context
		mutate     func(*Binding)
	}{
		{name: "extra call", code: "extra_call", ctx: rootContext},
		{name: "different root", code: "instance_mismatch", ctx: func(b Binding) context.Context {
			return invocationContext(b, "turn", PurposeOrchestrator, "other", "leader", "hello")
		}},
		{name: "changed root prompt", code: "turn_message_mismatch", ctx: func(b Binding) context.Context {
			return invocationContext(b, "turn", PurposeOrchestrator, "root-instance", "leader", "changed")
		}},
		{name: "root acts as child", code: "instance_mismatch", ctx: func(b Binding) context.Context {
			return invocationContext(b, "turn", PurposeSubagent, "root-instance", "leader", "task")
		}},
		{name: "unknown purpose", code: "unexpected_lane", ctx: func(b Binding) context.Context {
			return invocationContext(b, "turn", "unknown", "root-instance", "leader", "hello")
		}},
		{name: "pending previous turn", code: "missing_calls", mutate: func(b *Binding) {
			b.Scenario.Turns[0].Lanes[0].Steps = append(b.Scenario.Turns[0].Lanes[0].Steps, Step{})
			b.Scenario.Turns = append(b.Scenario.Turns, engineFixture(Step{}).Scenario.Turns[0])
		}, ctx: func(b Binding) context.Context {
			return invocationContext(b, "next-turn", PurposeOrchestrator, "next-root", "leader", "hello")
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			binding := engineFixture(Step{})
			if test.mutate != nil {
				test.mutate(&binding)
			}
			engine := registerEngine(t, binding)
			if _, err := engine.Chat(rootContext(binding), "model", userMessages("hello"), nil); err != nil {
				t.Fatal(err)
			}
			if _, err := engine.Chat(test.ctx(binding), "model", userMessages("hello"), nil); !errors.Is(err, ErrFailed) {
				t.Fatalf("ownership accepted: %v", err)
			}
			if report := getReport(t, engine, "run"); report.Failure.Code != test.code {
				t.Fatalf("report: %+v", report)
			}
		})
	}
}

func TestParallelSameAgentChildrenUsePromptLanes(t *testing.T) {
	t.Parallel()
	binding := engineFixture(Step{})
	for _, name := range []string{"left", "right"} {
		binding.Scenario.Turns[0].Lanes = append(binding.Scenario.Turns[0].Lanes, Lane{ID: name, Purpose: PurposeSubagent, Agent: "helper", Prompt: name, Steps: []Step{{Chunks: []string{name}, WaitFor: "children"}}})
	}
	engine := registerEngine(t, binding)
	if _, err := engine.Chat(rootContext(binding), "model", userMessages("hello"), nil); err != nil {
		t.Fatal(err)
	}
	started := make(chan string, 2)
	done := make(chan error, 2)
	for _, name := range []string{"right", "left"} {
		go func() {
			ctx := invocationContext(binding, "turn", PurposeSubagent, name+"-instance", "helper", name)
			response, err := engine.ChatStream(ctx, "model", userMessages(name), nil, func(delta string) error { started <- delta; return nil })
			if err == nil && response.Message.Content != name {
				err = fmt.Errorf("response crossed lanes: %q", response.Message.Content)
			}
			done <- err
		}()
	}
	<-started
	<-started
	if report := getReport(t, engine, "run"); report.InFlight != 2 || report.ConsumedSteps != 1 {
		t.Fatalf("parallel report: %+v", report)
	}
	if err := engine.Release("run", "children"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	if report := getReport(t, engine, "run"); report.Status != "completed" || report.ConsumedSteps != 3 {
		t.Fatalf("parallel report: %+v", report)
	}
}

func TestChildLaneOwnershipAndSelectors(t *testing.T) {
	t.Parallel()
	for _, test := range []struct{ name, code, instance, agent, prompt string }{
		{name: "different child", code: "lane_owned", instance: "second", agent: "helper", prompt: "task"},
		{name: "changed agent", code: "lane_identity_changed", instance: "child", agent: "other", prompt: "task"},
		{name: "changed prompt", code: "lane_identity_changed", instance: "child", agent: "helper", prompt: "other"},
		{name: "unmatched child", code: "unexpected_lane", instance: "second", agent: "other", prompt: "other"},
	} {
		t.Run(test.name, func(t *testing.T) {
			binding := engineFixture(Step{})
			binding.Scenario.Turns[0].Lanes = append(binding.Scenario.Turns[0].Lanes, Lane{ID: "child", Purpose: PurposeSubagent, Agent: "helper", Prompt: "task", Steps: []Step{{}, {}}})
			engine := registerEngine(t, binding)
			if _, err := engine.Chat(rootContext(binding), "model", userMessages("hello"), nil); err != nil {
				t.Fatal(err)
			}
			if _, err := engine.Chat(invocationContext(binding, "turn", PurposeSubagent, "child", "helper", "task"), "model", nil, nil); err != nil {
				t.Fatal(err)
			}
			_, err := engine.Chat(invocationContext(binding, "turn", PurposeSubagent, test.instance, test.agent, test.prompt), "model", nil, nil)
			if !errors.Is(err, ErrFailed) || getReport(t, engine, "run").Failure.Code != test.code {
				t.Fatalf("child ownership: %v %+v", err, getReport(t, engine, "run"))
			}
		})
	}
}

func TestConcurrentLaneFailureWakesBlockedCalls(t *testing.T) {
	t.Parallel()
	for _, delay := range []bool{false, true} {
		t.Run(fmt.Sprint(delay), func(t *testing.T) {
			step := Step{Chunks: []string{"partial"}, WaitFor: "hold"}
			if delay {
				step.DelayMS = 60000
				step.WaitFor = ""
			}
			binding := engineFixture(step)
			engine := registerEngine(t, binding)
			started := make(chan struct{})
			done := make(chan error, 1)
			go func() {
				_, err := engine.ChatStream(rootContext(binding), "model", userMessages("hello"), nil, func(string) error { close(started); return nil })
				done <- err
			}()
			<-started
			_, err := engine.Chat(rootContext(binding), "model", userMessages("hello"), nil)
			if !errors.Is(err, ErrFailed) || getReport(t, engine, "run").Failure.Code != "concurrent_lane_call" {
				t.Fatalf("concurrent lane: %v", err)
			}
			select {
			case err := <-done:
				if !errors.Is(err, ErrFailed) {
					t.Fatalf("blocked call: %v", err)
				}
			case <-time.After(time.Second):
				t.Fatal("failed run did not wake blocked call")
			}
			if report := getReport(t, engine, "run"); report.InFlight != 0 || report.Status != "failed" {
				t.Fatalf("leaked in-flight: %+v", report)
			}
		})
	}
}

func TestParallelChatBindingsAreIndependent(t *testing.T) {
	t.Parallel()
	engine := NewEngine()
	var group sync.WaitGroup
	errorsFound := make(chan error, 20)
	for index := range 20 {
		binding := engineFixture(Step{Chunks: []string{fmt.Sprint(index)}})
		binding.RunID, binding.ChatID = fmt.Sprint(index), fmt.Sprint(index)
		if _, err := engine.Register(binding); err != nil {
			t.Fatal(err)
		}
		group.Go(func() {
			response, err := engine.Chat(rootContext(binding), "model", userMessages("hello"), nil)
			if err == nil && response.Message.Content != fmt.Sprint(index) {
				err = errors.New("crossed chat output")
			}
			errorsFound <- err
		})
	}
	group.Wait()
	close(errorsFound)
	for err := range errorsFound {
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestUsageFailuresAreStickyAndCancellationStillRecords(t *testing.T) {
	t.Parallel()
	for _, failAt := range []string{"prepare", "complete"} {
		t.Run(failAt, func(t *testing.T) {
			binding := engineFixture(Step{Chunks: []string{"response"}})
			engine := registerEngine(t, binding)
			recorder := &scenarioRecorder{}
			if failAt == "prepare" {
				recorder.beginErr = errors.New("storage unavailable")
			} else {
				recorder.finishErr = errors.New("storage unavailable")
			}
			engine.SetUsageRecorder(recorder, "account")
			_, err := engine.Chat(rootContext(binding), "model", userMessages("hello"), nil)
			if !errors.Is(err, ErrFailed) || getReport(t, engine, "run").Failure.Code != "usage_"+failAt {
				t.Fatalf("usage failure: %v", err)
			}
			if failAt == "complete" && (!errors.Is(err, usage.ErrPending) || len(recorder.observations) != 3) {
				t.Fatalf("completion retries: %v, %d", err, len(recorder.observations))
			}
			if failAt == "prepare" && !errors.Is(err, usage.ErrUntracked) {
				t.Fatalf("prepare error classification lost: %v", err)
			}
			if getReport(t, engine, "run").InFlight != 0 {
				t.Fatal("usage failure leaked in-flight call")
			}
		})
	}
	binding := engineFixture(Step{Chunks: []string{"partial", "never"}})
	engine := registerEngine(t, binding)
	recorder := &scenarioRecorder{}
	engine.SetUsageRecorder(recorder, "account")
	ctx, cancel := context.WithCancel(rootContext(binding))
	defer cancel()
	response, err := engine.ChatStream(ctx, "model", userMessages("hello"), nil, func(string) error { cancel(); return nil })
	if !errors.Is(err, context.Canceled) || response.Message.Content != "partial" || len(recorder.observations) != 1 {
		t.Fatalf("cancelled observation: %+v %v", response, err)
	}
	if recorder.observations[0].Status != "cancelled" || recorder.finishContextErr != nil {
		t.Fatalf("cancellation bookkeeping: %+v", recorder)
	}
}

func TestCompletedUsageUsesMatchingTurnScope(t *testing.T) {
	t.Parallel()
	binding := engineFixture(Step{Chunks: []string{"finished"}})
	engine := registerEngine(t, binding)
	recorder := &scenarioRecorder{}
	engine.SetUsageRecorder(recorder, "synthetic")
	response, err := engine.Chat(rootContext(binding), "model", userMessages("hello"), nil)
	if err != nil {
		t.Fatal(err)
	}
	intent := recorder.intents[0]
	observation := recorder.observations[0]
	if intent.Scope.ProjectID != "prj_test" || intent.Scope.APIKeyID != "key_test" || intent.Scope.WorkspaceID != "workspace" || intent.Scope.ChatID != "chat" || intent.Scope.OriginID != "turn" || intent.Scope.Purpose != PurposeOrchestrator || intent.LogicalRequestID != response.RequestID || intent.ID != response.InvocationID {
		t.Fatalf("usage scope: %+v", intent)
	}
	if observation.Status != "completed" || observation.ErrorCode != "" || observation.RequestID != response.RequestID || observation.Model != "model" || observation.FinishedAt.IsZero() || observation.Cost == nil || *observation.Cost != "0.000000000000" || observation.InputTokens == nil || *observation.InputTokens != 0 || observation.OutputTokens == nil || *observation.OutputTokens != 0 {
		t.Fatalf("usage observation: %+v", observation)
	}
}

func TestDiagnosticsAreBounded(t *testing.T) {
	t.Parallel()
	binding := engineFixture(Step{Expect: &Expectation{Model: "wanted"}})
	engine := registerEngine(t, binding)
	_, err := engine.Chat(rootContext(binding), strings.Repeat("🧪", 10000), userMessages("hello"), nil)
	diagnostic := getReport(t, engine, "run").Failure.Message
	if !errors.Is(err, ErrFailed) || len(diagnostic) > 1024 || !utf8.ValidString(diagnostic) {
		t.Fatalf("unbounded diagnostic: %v", err)
	}
}
