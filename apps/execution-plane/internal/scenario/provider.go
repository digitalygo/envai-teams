package scenario

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

var _ orchestrator.StreamingProvider = (*Engine)(nil)

type invocation struct {
	run      *runState
	turn     int
	lane     int
	step     int
	script   Step
	recorder usage.Recorder
	account  string
}

func (e *Engine) Chat(ctx context.Context, model string, messages []orchestrator.Message, tools []orchestrator.Tool) (orchestrator.ProviderResponse, error) {
	return e.ChatStream(ctx, model, messages, tools, nil)
}

func (e *Engine) ChatStream(ctx context.Context, model string, messages []orchestrator.Message, tools []orchestrator.Tool, onDelta func(string) error) (response orchestrator.ProviderResponse, callErr error) {
	if err := ctx.Err(); err != nil {
		return response, err
	}
	call, err := e.claim(ctx, model, messages, tools)
	if err != nil {
		return response, err
	}
	defer func() { e.finish(call, callErr) }()
	zeroTokens, zeroCost := 0, "0.000000000000"
	response = orchestrator.ProviderResponse{Model: model, CostPresent: true, ProviderCost: &zeroCost, InputTokensObserved: &zeroTokens, OutputTokensObserved: &zeroTokens, RequestID: fmt.Sprintf("scenario:%s:%d:%s:%d", call.run.binding.RunID, call.turn, call.run.binding.Scenario.Turns[call.turn].Lanes[call.lane].ID, call.step), Message: orchestrator.AssistantMessage{Role: "assistant"}}
	if call.recorder != nil {
		intent, err := usage.Prepare(ctx, call.recorder, "scenario", call.account, model, response.RequestID)
		if err != nil {
			return response, errors.Join(err, e.failCall(call, "usage_prepare", err.Error()))
		}
		response.InvocationID = intent.ID
		defer func() {
			observation := usage.Observation{Status: "completed", RequestID: response.RequestID, Model: model, Cost: &zeroCost, Currency: "USD", InputTokens: &zeroTokens, OutputTokens: &zeroTokens}
			if callErr != nil {
				observation.Status, observation.ErrorCode = "failed", "scenario_call_failed"
				var providerErr *orchestrator.ProviderError
				if errors.As(callErr, &providerErr) {
					observation.ErrorCode = fmt.Sprintf("http_%d", providerErr.StatusCode)
				}
				if errors.Is(callErr, context.Canceled) || errors.Is(callErr, context.DeadlineExceeded) {
					observation.Status, observation.ErrorCode = "cancelled", "scenario_cancelled"
				}
			}
			if err := usage.Complete(ctx, call.recorder, intent, observation); err != nil {
				callErr = errors.Join(callErr, err, e.failCall(call, "usage_complete", err.Error()))
			}
		}()
	}
	for _, chunk := range call.script.Chunks {
		if err := e.wait(ctx, call, nil, 0); err != nil {
			return response, err
		}
		if onDelta != nil {
			if err := onDelta(chunk); err != nil {
				return response, fmt.Errorf("scenario: deliver delta: %w", err)
			}
		}
		response.Message.Content += chunk
		if err := e.wait(ctx, call, nil, time.Duration(call.script.DelayMS)*time.Millisecond); err != nil {
			return response, err
		}
	}
	if len(call.script.Chunks) == 0 {
		if err := e.wait(ctx, call, nil, time.Duration(call.script.DelayMS)*time.Millisecond); err != nil {
			return response, err
		}
	}
	if call.script.WaitFor != "" {
		if err := e.wait(ctx, call, call.run.barriers[call.script.WaitFor].done, 0); err != nil {
			return response, err
		}
	}
	if err := e.wait(ctx, call, nil, 0); err != nil {
		return response, err
	}
	if call.script.Error != nil {
		return response, &orchestrator.ProviderError{StatusCode: call.script.Error.Status, Body: call.script.Error.Message}
	}
	for _, tool := range call.script.ToolCalls {
		response.Message.ToolCalls = append(response.Message.ToolCalls, orchestrator.ToolCall{ID: tool.ID, Name: tool.Name, Arguments: string(tool.Arguments)})
	}
	return response, nil
}

func (e *Engine) claim(ctx context.Context, model string, messages []orchestrator.Message, tools []orchestrator.Tool) (invocation, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	scope, ok := usage.FromContext(ctx)
	if !ok {
		return invocation{}, fmt.Errorf("%w: usage scope is required", ErrInvalid)
	}
	run := e.owners[owner{scope.ProjectID, scope.WorkspaceID, scope.ChatID}]
	if run == nil {
		return invocation{}, fmt.Errorf("%w: chat is not registered", ErrNotFound)
	}
	if run.failure != nil {
		return invocation{}, fail(run, "", "", 0, "", 0)
	}
	identity, ok := orchestrator.ProviderIdentityFromContext(ctx)
	if !ok || !validBindingID(identity.InstanceID) || identity.AgentName == "" || len(identity.AgentName) > 128 || scope.OriginType != "turn" || !validBindingID(scope.OriginID) {
		return invocation{}, fail(run, "missing_identity", "provider identity and turn usage scope are required", -1, "", -1)
	}
	ti, err := selectTurn(run, scope, identity, messages)
	if err != nil {
		return invocation{}, err
	}
	li, err := selectLane(run, ti, scope.Purpose, identity)
	if err != nil {
		return invocation{}, err
	}
	lane := &run.turns[ti].lanes[li]
	script := run.binding.Scenario.Turns[ti].Lanes[li]
	if lane.inFlight {
		return invocation{}, fail(run, "concurrent_lane_call", "lane already has a call in flight", ti, script.ID, lane.nextStep)
	}
	if lane.nextStep >= len(script.Steps) {
		return invocation{}, fail(run, "extra_call", "lane has no pending steps", ti, script.ID, lane.nextStep)
	}
	step := script.Steps[lane.nextStep]
	if err := assertInput(step.Expect, model, messages, tools); err != nil {
		return invocation{}, fail(run, "input_mismatch", err.Error(), ti, script.ID, lane.nextStep)
	}
	lane.instance = identity.InstanceID
	lane.inFlight = true
	lane.steps[lane.nextStep].Status = "in_flight"
	run.inFlight++
	return invocation{run: run, turn: ti, lane: li, step: lane.nextStep, script: step, recorder: e.recorder, account: e.account}, nil
}

func selectTurn(run *runState, scope usage.Scope, identity orchestrator.ProviderIdentity, messages []orchestrator.Message) (int, error) {
	if index, ok := run.origins[scope.OriginID]; ok {
		if scope.Purpose != PurposeSubagent && identity.TaskPrompt != run.binding.Scenario.Turns[index].Message {
			return 0, fail(run, "turn_message_mismatch", "root task prompt changed within a turn", index, "", -1)
		}
		return index, nil
	}
	index := run.nextTurn
	if scope.Purpose != PurposeOrchestrator && scope.Purpose != PurposeTitle && scope.Purpose != PurposeCompaction {
		return 0, fail(run, "unexpected_turn", "a root provider call must start the turn", index, "", -1)
	}
	if index >= len(run.turns) {
		return 0, fail(run, "extra_turn", "scenario has no pending turns", index, "", -1)
	}
	if index > 0 {
		for _, lane := range run.turns[index-1].lanes {
			if lane.inFlight || lane.nextStep != len(lane.steps) {
				return 0, fail(run, "missing_calls", "previous turn still has pending or in-flight calls", index-1, "", -1)
			}
		}
	}
	if identity.TaskPrompt != run.binding.Scenario.Turns[index].Message {
		return 0, fail(run, "turn_message_mismatch", "root task prompt does not match the next expected user message", index, "", -1)
	}
	if scope.Purpose == PurposeOrchestrator {
		latest := ""
		for _, message := range messages {
			if message.Role == "user" && !message.Attachment {
				latest = message.Content
			}
		}
		if latest != identity.TaskPrompt {
			return 0, fail(run, "turn_message_mismatch", "latest provider user message does not match the turn", index, "", -1)
		}
	}
	run.turns[index].origin, run.turns[index].root = scope.OriginID, identity.InstanceID
	run.origins[scope.OriginID] = index
	run.nextTurn++
	return index, nil
}

func selectLane(run *runState, ti int, purpose string, identity orchestrator.ProviderIdentity) (int, error) {
	turn := &run.turns[ti]
	if purpose == PurposeSubagent && identity.InstanceID == turn.root {
		return 0, fail(run, "instance_mismatch", "root and child instances cannot share a lane", ti, "", -1)
	}
	if purpose != PurposeSubagent && identity.InstanceID != turn.root {
		return 0, fail(run, "instance_mismatch", "root purpose requires the turn root instance", ti, "", -1)
	}
	match := -1
	for li, lane := range run.binding.Scenario.Turns[ti].Lanes {
		if lane.Purpose != purpose {
			continue
		}
		selectorMatches := (lane.Agent == "" || lane.Agent == identity.AgentName) && (lane.Prompt == "" || lane.Prompt == identity.TaskPrompt)
		if turn.lanes[li].instance == identity.InstanceID && !selectorMatches {
			return 0, fail(run, "lane_identity_changed", "instance agent or task prompt no longer matches its lane", ti, lane.ID, turn.lanes[li].nextStep)
		}
		if !selectorMatches {
			continue
		}
		if match >= 0 {
			return 0, fail(run, "ambiguous_lane", "multiple lanes match the provider call", ti, "", -1)
		}
		match = li
	}
	if match < 0 {
		return 0, fail(run, "unexpected_lane", fmt.Sprintf("no lane matches purpose %q and agent %q", purpose, identity.AgentName), ti, "", -1)
	}
	lane := &turn.lanes[match]
	if lane.instance != "" && lane.instance != identity.InstanceID {
		return 0, fail(run, "lane_owned", "lane is already owned by a different instance", ti, run.binding.Scenario.Turns[ti].Lanes[match].ID, lane.nextStep)
	}
	return match, nil
}

func assertInput(expect *Expectation, model string, messages []orchestrator.Message, tools []orchestrator.Tool) error {
	if expect == nil {
		return nil
	}
	if expect.Model != "" && expect.Model != model {
		return fmt.Errorf("expected model %q, received %q", expect.Model, model)
	}
	if expect.Tools != nil {
		names := make([]string, len(tools))
		for index, tool := range tools {
			names[index] = tool.Name
		}
		expected := slices.Clone(expect.Tools)
		slices.Sort(names)
		slices.Sort(expected)
		if !slices.Equal(names, expected) {
			return fmt.Errorf("tool names do not match the expected set")
		}
	}
	nextMessage := 0
	for index, assertion := range expect.Messages {
		matched := false
		for nextMessage < len(messages) {
			message := messages[nextMessage]
			nextMessage++
			if assertion.Role != "" && message.Role != assertion.Role || assertion.ToolCallID != "" && message.ToolCallID != assertion.ToolCallID {
				continue
			}
			if assertion.Equals != nil && message.Content != *assertion.Equals || assertion.Contains != nil && !strings.Contains(message.Content, *assertion.Contains) {
				continue
			}
			matched = true
			break
		}
		if !matched {
			return fmt.Errorf("message assertion %d did not match the ordered provider input", index)
		}
	}
	return nil
}

func (e *Engine) wait(ctx context.Context, call invocation, barrier <-chan struct{}, delay time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case <-call.run.failed:
		return e.failCall(call, "", "")
	default:
	}
	if delay <= 0 && barrier == nil {
		return nil
	}
	var timer *time.Timer
	var timerDone <-chan time.Time
	if delay > 0 {
		timer = time.NewTimer(delay)
		timerDone = timer.C
		defer timer.Stop()
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-call.run.failed:
		return e.failCall(call, "", "")
	case <-barrier:
		return e.wait(ctx, call, nil, 0)
	case <-timerDone:
		return e.wait(ctx, call, nil, 0)
	}
}

func (e *Engine) failCall(call invocation, code, message string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	return fail(call.run, code, message, call.turn, call.run.binding.Scenario.Turns[call.turn].Lanes[call.lane].ID, call.step)
}

func (e *Engine) finish(call invocation, callErr error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	lane := &call.run.turns[call.turn].lanes[call.lane]
	lane.inFlight = false
	lane.nextStep++
	call.run.inFlight--
	outcome := "completed"
	if callErr != nil {
		outcome = "error"
		if call.script.Error != nil {
			var providerErr *orchestrator.ProviderError
			if errors.As(callErr, &providerErr) {
				outcome = "scripted_error"
			}
		}
		if errors.Is(callErr, context.Canceled) || errors.Is(callErr, context.DeadlineExceeded) {
			outcome = "cancelled"
		}
	}
	lane.steps[call.step] = StepReport{Index: call.step, Status: "consumed", Outcome: outcome}
}
