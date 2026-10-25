package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/wiki"
)

func TestManagedInboxExplicitRetryKeepsValidProposalAndRetriesOnlySelectedEligibleSlot(t *testing.T) {
	const source = " \t\ncomplete bound source 世界🙂\n  trailing whitespace \t\n"
	runner, actor, file, domain, _ := managedInboxBoundFixture(source)
	runner.RetryPolicy = ManagedRetryPolicy{Attempts: 2, Duration: time.Minute}
	var leaderCalls atomic.Int32
	var slotCalls [3]atomic.Int32
	var mu sync.Mutex
	var slotAgentIDs [3][]string
	var retryFeedback string
	var postRetryFeedback string
	runner.Provider = managedProviderFunc(func(ctx context.Context, model string, messages []Message, tools []Tool) (ProviderResponse, error) {
		if model == runner.SupervisorModel {
			call := leaderCalls.Add(1)
			if call == 1 {
				if len(tools) != 1 || tools[0].Name != "delegate_task" {
					t.Errorf("initial tools = %+v", tools)
				}
				return ProviderResponse{Message: AssistantMessage{ToolCalls: []ToolCall{{ID: "initial", Name: "delegate_task", Arguments: `{"file_id":"file"}`}}}}, nil
			}
			if len(messages) == 0 || messages[len(messages)-1].Role != "tool" {
				t.Errorf("leader did not receive structured proposal feedback: %+v", messages)
			}
			if call == 2 {
				if len(tools) != 2 || tools[0].Name != "delegate_task" || tools[1].Name != "report_problem" {
					t.Errorf("selective retry tools = %+v", tools)
				}
				retryFeedback = messages[len(messages)-1].Content
				return ProviderResponse{Message: AssistantMessage{ToolCalls: []ToolCall{{ID: "retry", Name: "delegate_task", Arguments: `{"file_id":"file","slots":[2]}`}}}}, nil
			}
			if call == 3 {
				if len(tools) != 2 || tools[0].Name != "new_category" || tools[1].Name != "report_problem" {
					t.Errorf("post-retry tools = %+v", tools)
				}
				postRetryFeedback = messages[len(messages)-1].Content
				return ProviderResponse{Message: AssistantMessage{ToolCalls: []ToolCall{{ID: "create", Name: "new_category", Arguments: `{"name":"Broad topic","description":"A reusable macro-topic grounded in related procedures and records."}`}}}}, nil
			}
			t.Errorf("unexpected leader call %d", call)
			return ProviderResponse{}, errors.New("unexpected leader call")
		}
		slot := -1
		for index, configured := range runner.InboxProposerModels {
			if configured == model {
				slot = index
				break
			}
		}
		if slot < 0 {
			t.Errorf("unexpected model %q", model)
			return ProviderResponse{}, errors.New("unexpected model")
		}
		requestNumber := int(slotCalls[slot].Add(1))
		scope, ok := usage.FromContext(ctx)
		if !ok || scope.AgentID != fmt.Sprintf("managed_inbox_proposer_%d", slot+1) || scope.Purpose != managedInboxProposerPurpose {
			t.Errorf("slot %d usage scope = %+v, ok=%v", slot+1, scope, ok)
		}
		if len(tools) != 0 || len(messages) != 3 || messages[2].Role != "user" || messages[2].Content != source {
			t.Errorf("slot %d attempt changed tools or bound source: messages=%+v tools=%+v", slot+1, messages, tools)
		}
		mu.Lock()
		slotAgentIDs[slot] = append(slotAgentIDs[slot], scope.AgentID)
		mu.Unlock()
		switch slot + 1 {
		case 1:
			return ProviderResponse{Model: model, Message: AssistantMessage{Content: `{"name":"Valid one","description":"First reusable topic."}`}}, nil
		case 2:
			if requestNumber == 1 {
				return ProviderResponse{Model: model, Message: AssistantMessage{Content: "not strict JSON"}}, nil
			}
			return ProviderResponse{Model: model, Message: AssistantMessage{Content: `{"name":"Valid two","description":"Second reusable topic."}`}}, nil
		case 3:
			return ProviderResponse{}, &ProviderError{StatusCode: 503, Body: "sensitive provider body"}
		default:
			t.Errorf("unexpected slot %d", slot+1)
			return ProviderResponse{}, errors.New("unexpected slot")
		}
	})

	if err := runner.RunFile(context.Background(), actor, file); err != nil {
		t.Fatal(err)
	}
	if leaderCalls.Load() != 3 || domain.createCalls != 1 || slotCalls[0].Load() != 1 || slotCalls[1].Load() != 2 || slotCalls[2].Load() != 1 {
		t.Fatalf("selective retry counts = leaders:%d slots:%d/%d/%d creates:%d", leaderCalls.Load(), slotCalls[0].Load(), slotCalls[1].Load(), slotCalls[2].Load(), domain.createCalls)
	}
	if len(slotAgentIDs[0]) != 1 || len(slotAgentIDs[1]) != 2 || len(slotAgentIDs[2]) != 1 || slotAgentIDs[1][0] != slotAgentIDs[1][1] {
		t.Fatalf("attempt identities changed: %+v", slotAgentIDs)
	}
	var feedback managedInboxFeedback
	if err := json.Unmarshal([]byte(retryFeedback), &feedback); err != nil {
		t.Fatalf("retry feedback is not structured JSON: %v", err)
	}
	if len(feedback.Proposals) != 1 || feedback.Proposals[0].Slot != 1 || feedback.Proposals[0].Name != "Valid one" || feedback.Slots[1].FailureKind != "invalid_proposal" || !feedback.Slots[1].RetryEligible || feedback.Slots[1].AttemptsUsed != 1 || feedback.Slots[1].AttemptsRemaining != 1 || feedback.Slots[2].Status != "outcome_unknown" || feedback.Slots[2].HTTPStatus != 503 || feedback.Slots[2].RetryEligible {
		t.Fatalf("retry feedback lost cached results or retry boundaries: %+v", feedback)
	}
	if strings.Contains(retryFeedback, "sensitive provider body") {
		t.Fatalf("provider response body leaked into feedback: %s", retryFeedback)
	}
	var postRetry managedInboxFeedback
	if err := json.Unmarshal([]byte(postRetryFeedback), &postRetry); err != nil {
		t.Fatalf("post-retry feedback is not structured JSON: %v", err)
	}
	if len(postRetry.Proposals) != 2 || postRetry.Proposals[0].Slot != 1 || postRetry.Proposals[0].Name != "Valid one" || postRetry.Proposals[1].Slot != 2 || postRetry.Proposals[1].Name != "Valid two" || !postRetry.QuorumMet {
		t.Fatalf("cached and newly valid proposals were not both retained: %+v", postRetry)
	}
	if domain.createArguments["entry_description"] != file.SummaryDescription || domain.createArguments["file_id"] != file.ID {
		t.Fatalf("category creation lost server-bound summary or file: %+v", domain.createArguments)
	}
}

func TestManagedInboxOmittedRetrySlotsSelectAllEligibleFailedSlots(t *testing.T) {
	const source = "complete source"
	runner, actor, file, domain, _ := managedInboxBoundFixture(source)
	runner.RetryPolicy = ManagedRetryPolicy{Attempts: 2, Duration: time.Minute}
	var leaderCalls atomic.Int32
	var slotCalls [3]atomic.Int32
	var initialFeedback string
	var postRetryFeedback string
	runner.Provider = managedProviderFunc(func(ctx context.Context, model string, messages []Message, tools []Tool) (ProviderResponse, error) {
		if model == runner.SupervisorModel {
			call := leaderCalls.Add(1)
			if call == 1 {
				return ProviderResponse{Message: AssistantMessage{ToolCalls: []ToolCall{{ID: "initial", Name: "delegate_task", Arguments: `{"file_id":"file"}`}}}}, nil
			}
			if call == 2 {
				if len(tools) != 2 || tools[0].Name != "delegate_task" {
					t.Errorf("retry tools = %+v", tools)
				}
				initialFeedback = messages[len(messages)-1].Content
				return ProviderResponse{Message: AssistantMessage{ToolCalls: []ToolCall{{ID: "retry-all", Name: "delegate_task", Arguments: `{"file_id":"file"}`}}}}, nil
			}
			postRetryFeedback = messages[len(messages)-1].Content
			return ProviderResponse{Message: AssistantMessage{ToolCalls: []ToolCall{{ID: "create", Name: "new_category", Arguments: `{"name":"Topic","description":"Reusable scope."}`}}}}, nil
		}
		slot := -1
		for index, configured := range runner.InboxProposerModels {
			if configured == model {
				slot = index
			}
		}
		request := slotCalls[slot].Add(1)
		if len(tools) != 0 || len(messages) != 3 || messages[2].Content != source {
			t.Errorf("slot %d retry changed its source or tools", slot+1)
		}
		if slot == 0 {
			return ProviderResponse{Message: AssistantMessage{Content: `{"name":"One","description":"First."}`}}, nil
		}
		if request == 1 {
			if slot == 1 {
				return ProviderResponse{Message: AssistantMessage{Content: "invalid"}}, nil
			}
			return ProviderResponse{}, &ProviderError{StatusCode: 422, Body: "sensitive 422 provider body"}
		}
		return ProviderResponse{Message: AssistantMessage{Content: fmt.Sprintf(`{"name":"Recovered %d","description":"Recovered proposal."}`, slot+1)}}, nil
	})

	if err := runner.RunFile(context.Background(), actor, file); err != nil {
		t.Fatal(err)
	}
	if leaderCalls.Load() != 3 || domain.createCalls != 1 || slotCalls[0].Load() != 1 || slotCalls[1].Load() != 2 || slotCalls[2].Load() != 2 {
		t.Fatalf("omitted-slot retry did not select all eligible failures: leaders=%d slots=%d/%d/%d creates=%d", leaderCalls.Load(), slotCalls[0].Load(), slotCalls[1].Load(), slotCalls[2].Load(), domain.createCalls)
	}
	var initial managedInboxFeedback
	if err := json.Unmarshal([]byte(initialFeedback), &initial); err != nil {
		t.Fatalf("initial feedback is not structured JSON: %v", err)
	}
	if initial.Slots[2].Slot != 3 || initial.Slots[2].Status != "failed" || initial.Slots[2].FailureKind != "http_response_failed" || initial.Slots[2].HTTPStatus != 422 || !initial.Slots[2].RetryEligible {
		t.Fatalf("HTTP 422 feedback lost its status or retry classification: %+v", initial.Slots[2])
	}
	if strings.Contains(initialFeedback, "sensitive 422 provider body") {
		t.Fatalf("provider response body leaked into feedback: %s", initialFeedback)
	}
	var postRetry managedInboxFeedback
	if err := json.Unmarshal([]byte(postRetryFeedback), &postRetry); err != nil {
		t.Fatalf("post-retry feedback is not structured JSON: %v", err)
	}
	if postRetry.Slots[2].Slot != 3 || postRetry.Slots[2].Status != "valid" || postRetry.Slots[2].HTTPStatus != 0 || postRetry.Slots[2].RetryEligible {
		t.Fatalf("retried slot retained a stale HTTP status after success: %+v", postRetry.Slots[2])
	}
}

func TestManagedInboxRetryBudgetExhaustionLeavesOnlyReportProblem(t *testing.T) {
	runner, actor, file, domain, _ := managedInboxBoundFixture("private source")
	runner.RetryPolicy = ManagedRetryPolicy{Attempts: 2, Duration: time.Minute}
	var leaderCalls atomic.Int32
	var slotCalls [3]atomic.Int32
	var finalTools []Tool
	runner.Provider = managedProviderFunc(func(_ context.Context, model string, _ []Message, tools []Tool) (ProviderResponse, error) {
		if model == runner.SupervisorModel {
			call := leaderCalls.Add(1)
			switch call {
			case 1:
				return ProviderResponse{Message: AssistantMessage{ToolCalls: []ToolCall{{ID: "initial", Name: "delegate_task", Arguments: `{"file_id":"file"}`}}}}, nil
			case 2:
				return ProviderResponse{Message: AssistantMessage{ToolCalls: []ToolCall{{ID: "retry-two", Name: "delegate_task", Arguments: `{"file_id":"file","slots":[2]}`}}}}, nil
			case 3:
				return ProviderResponse{Message: AssistantMessage{ToolCalls: []ToolCall{{ID: "retry-three", Name: "delegate_task", Arguments: `{"file_id":"file"}`}}}}, nil
			case 4:
				finalTools = append(finalTools, tools...)
				return ProviderResponse{Message: AssistantMessage{ToolCalls: []ToolCall{{ID: "problem", Name: "report_problem", Arguments: `{"message":"Only one valid proposal remained after every eligible retry reached its attempt limit."}`}}}}, nil
			default:
				return ProviderResponse{}, errors.New("leader step budget exceeded")
			}
		}
		slot := -1
		for index, configured := range runner.InboxProposerModels {
			if configured == model {
				slot = index
				break
			}
		}
		request := slotCalls[slot].Add(1)
		if slot == 0 {
			return ProviderResponse{Message: AssistantMessage{Content: `{"name":"Only valid","description":"Reusable topic."}`}}, nil
		}
		return ProviderResponse{Message: AssistantMessage{Content: fmt.Sprintf("invalid proposal %d", request)}}, nil
	})

	err := runner.RunFile(context.Background(), actor, file)
	var problem *wiki.ReportedProblem
	if !errors.As(err, &problem) || wiki.ErrorCode(err) != wiki.ReportedProblemCode || domain.createCalls != 0 {
		t.Fatalf("exhausted retry budget did not terminate with a typed problem: err=%v creates=%d", err, domain.createCalls)
	}
	if leaderCalls.Load() != 4 || slotCalls[0].Load() != 1 || slotCalls[1].Load() != 2 || slotCalls[2].Load() != 2 || len(finalTools) != 1 || finalTools[0].Name != "report_problem" {
		t.Fatalf("attempt/leader bounds changed: leaders=%d slots=%d/%d/%d final_tools=%+v", leaderCalls.Load(), slotCalls[0].Load(), slotCalls[1].Load(), slotCalls[2].Load(), finalTools)
	}
}

func TestManagedInboxTotalDeadlineStopsProposalsWithoutRetryOrQuorumWrite(t *testing.T) {
	runner, actor, file, domain, _ := managedInboxBoundFixture("source")
	runner.RetryPolicy = ManagedRetryPolicy{Attempts: 3, Duration: 150 * time.Millisecond}
	var leaderCalls atomic.Int32
	var proposerCalls atomic.Int32
	started := make(chan struct{}, 3)
	runner.Provider = managedProviderFunc(func(ctx context.Context, model string, _ []Message, _ []Tool) (ProviderResponse, error) {
		if model == runner.SupervisorModel {
			leaderCalls.Add(1)
			return ProviderResponse{Message: AssistantMessage{ToolCalls: []ToolCall{{ID: "initial", Name: "delegate_task", Arguments: `{"file_id":"file"}`}}}}, nil
		}
		proposerCalls.Add(1)
		started <- struct{}{}
		<-ctx.Done()
		return ProviderResponse{}, ctx.Err()
	})

	err := runner.RunFile(context.Background(), actor, file)
	for range 3 {
		select {
		case <-started:
		case <-time.After(time.Second):
			t.Fatal("not all initial proposer calls started")
		}
	}
	if !errors.Is(err, context.DeadlineExceeded) || leaderCalls.Load() != 1 || proposerCalls.Load() != 3 || domain.createCalls != 0 {
		t.Fatalf("team deadline allowed retries or a write: err=%v leaders=%d proposals=%d creates=%d", err, leaderCalls.Load(), proposerCalls.Load(), domain.createCalls)
	}
}

func TestManagedInboxDelegationSlotSelectionIsStrictAndFailsClosed(t *testing.T) {
	initialCases := []struct {
		name  string
		args  string
		valid bool
	}{
		{name: "omitted slots starts all", args: `{"file_id":"file"}`, valid: true},
		{name: "all slots in any order starts all", args: `{"file_id":"file","slots":[3,1,2]}`, valid: true},
		{name: "partial slots still start all three", args: `{"file_id":"file","slots":[2]}`, valid: true},
		{name: "duplicate slots", args: `{"file_id":"file","slots":[1,1]}`},
		{name: "out of range slot", args: `{"file_id":"file","slots":[4]}`},
		{name: "empty slots", args: `{"file_id":"file","slots":[]}`},
		{name: "null slots", args: `{"file_id":"file","slots":null}`},
		{name: "non integer slots", args: `{"file_id":"file","slots":[1.5]}`},
		{name: "extra argument", args: `{"file_id":"file","prompt":"source"}`},
		{name: "duplicate argument", args: `{"file_id":"file","file_id":"other"}`},
	}
	pending := [3]managedInboxSlotOutcome{}
	for slot := range pending {
		pending[slot] = managedInboxSlotOutcome{Slot: slot + 1, Status: "pending", AttemptLimit: 3, AttemptsRemaining: 3}
	}
	initialTools := managedInboxLeaderTools("file", pending, true)
	slotSchema := initialTools[0].Parameters["properties"].(map[string]any)["slots"].(map[string]any)
	if slotSchema["uniqueItems"] != true || slotSchema["minItems"] != 1 || slotSchema["maxItems"] != 3 {
		t.Fatalf("slots schema is not strict: %+v", slotSchema)
	}
	for _, test := range initialCases {
		t.Run("initial/"+test.name, func(t *testing.T) {
			selected, err := validateManagedInboxDelegation(ToolCall{Arguments: test.args}, "file", true, pending)
			if (err == nil) != test.valid {
				t.Fatalf("initial selection validity = %v, want %v: %v", err == nil, test.valid, err)
			}
			if test.valid && !slices.Equal(selected, []int{1, 2, 3}) {
				t.Fatalf("initial slots reduced the fixed three-proposer fanout: %v", selected)
			}
		})
	}
	states := [3]managedInboxSlotOutcome{
		{Slot: 1, Status: "valid", AttemptsUsed: 1, AttemptLimit: 3, AttemptsRemaining: 2},
		{Slot: 2, Status: "failed", AttemptsUsed: 1, AttemptLimit: 3, AttemptsRemaining: 2, RetryEligible: true},
		{Slot: 3, Status: "outcome_unknown", AttemptsUsed: 1, AttemptLimit: 3, AttemptsRemaining: 2},
	}
	retryCases := []struct {
		name  string
		args  string
		valid bool
	}{
		{name: "omitted slots selects eligible failures", args: `{"file_id":"file"}`, valid: true},
		{name: "selected failed slot", args: `{"file_id":"file","slots":[2]}`, valid: true},
		{name: "valid slot forbidden", args: `{"file_id":"file","slots":[1]}`},
		{name: "unknown slot forbidden", args: `{"file_id":"file","slots":[3]}`},
		{name: "duplicate retry slots", args: `{"file_id":"file","slots":[2,2]}`},
		{name: "mixed valid and failed slots", args: `{"file_id":"file","slots":[1,2]}`},
	}
	for _, test := range retryCases {
		t.Run("retry/"+test.name, func(t *testing.T) {
			_, err := validateManagedInboxDelegation(ToolCall{Arguments: test.args}, "file", false, states)
			if (err == nil) != test.valid {
				t.Fatalf("retry selection validity = %v, want %v: %v", err == nil, test.valid, err)
			}
		})
	}
}

func TestManagedInboxReportedProblemRequiresOneValidBoundedMessage(t *testing.T) {
	states := [3]managedInboxSlotOutcome{}
	for slot := range states {
		states[slot] = managedInboxSlotOutcome{Slot: slot + 1, Status: "outcome_unknown", AttemptLimit: 3, AttemptsUsed: 1, AttemptsRemaining: 2}
	}
	reportTools := managedInboxLeaderTools("file", states, false)
	if len(reportTools) != 1 || reportTools[0].Name != "report_problem" || reportTools[0].Parameters["additionalProperties"] != false {
		t.Fatalf("retry-exhausted leader tools are not report-only and closed: %+v", reportTools)
	}
	reportSchema := reportTools[0].Parameters["properties"].(map[string]any)["message"].(map[string]any)
	if reportSchema["maxLength"] != wiki.MaxReportedProblemRunes || reportSchema["minLength"] != 1 {
		t.Fatalf("report message schema has wrong Unicode bounds: %+v", reportSchema)
	}
	validMaximum, err := json.Marshal(map[string]string{"message": strings.Repeat("界🙂", wiki.MaxReportedProblemRunes/2)})
	if err != nil {
		t.Fatal(err)
	}
	validUnicode := `{"message":"The provider returned an unknown outcome; no cause is known."}`
	valid, err := parseManagedInboxReportedProblem(validUnicode)
	if err != nil || valid == nil || valid.Message != "The provider returned an unknown outcome; no cause is known." {
		t.Fatalf("valid report message rejected or changed: problem=%+v err=%v", valid, err)
	}
	if _, err := parseManagedInboxReportedProblem(string(validMaximum)); err != nil {
		t.Fatalf("maximum-length Unicode message rejected: %v", err)
	}
	invalidMessages := []string{
		`{"message":"  "}`,
		`{"message":"a\u0000b"}`,
		`{"message":12}`,
		`{"message":"reason","extra":"value"}`,
		`{"message":"first","message":"second"}`,
		`{"message":"reason"} trailing`,
		`{"message":"` + strings.Repeat("界", wiki.MaxReportedProblemRunes+1) + `"}`,
		string([]byte{'{', '"', 'm', 'e', 's', 's', 'a', 'g', 'e', '"', ':', '"', 0xff, '"', '}'}),
	}
	for _, message := range invalidMessages {
		if problem, err := parseManagedInboxReportedProblem(message); err == nil || problem != nil {
			t.Errorf("invalid report message accepted: %+v for %q", problem, message)
		}
	}
}

func TestManagedInboxZeroProposalFeedbackRetriesOnlySelectedEligibleSlotsAndCreatesOnce(t *testing.T) {
	const source = " \t\ncomplete bound source 世界🙂\n  trailing whitespace \t\n"
	runner, actor, file, domain, _ := managedInboxBoundFixture(source)
	runner.RetryPolicy = ManagedRetryPolicy{Attempts: 2, Duration: time.Minute}
	var leaderCalls atomic.Int32
	var slotCalls [3]atomic.Int32
	var mu sync.Mutex
	var slotModels [3][]string
	var slotAgentIDs [3][]string
	var initialFeedback string
	var postRetryFeedback string
	runner.Provider = managedProviderFunc(func(ctx context.Context, model string, messages []Message, tools []Tool) (ProviderResponse, error) {
		if model == runner.SupervisorModel {
			call := leaderCalls.Add(1)
			if len(messages) < 3 || messages[2].Role != "user" || messages[2].Content != source {
				t.Errorf("leader request changed the complete source: %+v", messages)
			}
			switch call {
			case 1:
				if len(tools) != 1 || tools[0].Name != "delegate_task" {
					t.Errorf("initial leader tools = %+v", tools)
				}
				return ProviderResponse{Message: AssistantMessage{ToolCalls: []ToolCall{{ID: "initial", Name: "delegate_task", Arguments: `{"file_id":"file"}`}}}}, nil
			case 2:
				if len(tools) != 2 || tools[0].Name != "delegate_task" || tools[1].Name != "report_problem" || len(messages) == 0 || messages[len(messages)-1].Role != "tool" {
					t.Errorf("zero-proposal leader tools or feedback = %+v / %+v", tools, messages)
				}
				initialFeedback = messages[len(messages)-1].Content
				return ProviderResponse{Message: AssistantMessage{ToolCalls: []ToolCall{{ID: "retry", Name: "delegate_task", Arguments: `{"file_id":"file","slots":[1,2]}`}}}}, nil
			case 3:
				if len(tools) != 3 || tools[0].Name != "delegate_task" || tools[1].Name != "new_category" || tools[2].Name != "report_problem" || len(messages) == 0 || messages[len(messages)-1].Role != "tool" {
					t.Errorf("post-retry leader tools or feedback = %+v / %+v", tools, messages)
				}
				postRetryFeedback = messages[len(messages)-1].Content
				return ProviderResponse{Message: AssistantMessage{ToolCalls: []ToolCall{{ID: "create", Name: "new_category", Arguments: `{"name":"Broad topic","description":"A reusable macro-topic grounded in related procedures and records."}`}}}}, nil
			default:
				t.Errorf("unexpected leader call %d", call)
				return ProviderResponse{}, errors.New("unexpected leader call")
			}
		}

		slot := -1
		for index, configured := range runner.InboxProposerModels {
			if configured == model {
				slot = index
				break
			}
		}
		if slot < 0 {
			t.Errorf("unexpected proposer model %q", model)
			return ProviderResponse{}, errors.New("unexpected proposer model")
		}
		request := int(slotCalls[slot].Add(1))
		scope, ok := usage.FromContext(ctx)
		wantAgentID := fmt.Sprintf("managed_inbox_proposer_%d", slot+1)
		if !ok || scope.AgentID != wantAgentID || scope.Purpose != managedInboxProposerPurpose {
			t.Errorf("slot %d usage scope = %+v, ok=%v", slot+1, scope, ok)
		}
		if len(tools) != 0 || len(messages) != 3 || messages[0].Role != "system" || messages[1].Role != "user" || messages[2].Role != "user" || messages[2].Content != source {
			t.Errorf("slot %d attempt changed tools or complete bound source: messages=%+v tools=%+v", slot+1, messages, tools)
		}
		mu.Lock()
		slotModels[slot] = append(slotModels[slot], model)
		slotAgentIDs[slot] = append(slotAgentIDs[slot], scope.AgentID)
		mu.Unlock()
		if request == 1 || slot == 2 {
			return ProviderResponse{Model: model, Message: AssistantMessage{Content: "not strict JSON"}}, nil
		}
		return ProviderResponse{Model: model, Message: AssistantMessage{Content: fmt.Sprintf(`{"name":"Valid %d","description":"Reusable topic %d."}`, slot+1, slot+1)}}, nil
	})

	if err := runner.RunFile(context.Background(), actor, file); err != nil {
		t.Fatal(err)
	}
	if leaderCalls.Load() != 3 || domain.createCalls != 1 || slotCalls[0].Load() != 2 || slotCalls[1].Load() != 2 || slotCalls[2].Load() != 1 {
		t.Fatalf("selected retry counts = leaders:%d slots:%d/%d/%d creates:%d", leaderCalls.Load(), slotCalls[0].Load(), slotCalls[1].Load(), slotCalls[2].Load(), domain.createCalls)
	}
	for slot, model := range runner.InboxProposerModels {
		wantCalls := 1
		if slot < 2 {
			wantCalls = 2
		}
		wantAgentID := fmt.Sprintf("managed_inbox_proposer_%d", slot+1)
		if len(slotModels[slot]) != wantCalls || len(slotAgentIDs[slot]) != wantCalls {
			t.Fatalf("slot %d calls lost identity: models=%v agents=%v", slot+1, slotModels[slot], slotAgentIDs[slot])
		}
		for request := range slotModels[slot] {
			if slotModels[slot][request] != model || slotAgentIDs[slot][request] != wantAgentID {
				t.Fatalf("slot %d request %d changed configured model or identity: models=%v agents=%v", slot+1, request+1, slotModels[slot], slotAgentIDs[slot])
			}
		}
	}
	var initial managedInboxFeedback
	if err := json.Unmarshal([]byte(initialFeedback), &initial); err != nil {
		t.Fatalf("initial retry feedback is not structured JSON: %v", err)
	}
	if len(initial.Proposals) != 0 || initial.QuorumMet || len(initial.Slots) != 3 {
		t.Fatalf("leader did not receive zero-proposal feedback: %+v", initial)
	}
	for _, slot := range initial.Slots {
		if slot.Status != "failed" || slot.FailureKind != "invalid_proposal" || !slot.RetryEligible || slot.AttemptsUsed != 1 || slot.AttemptLimit != 2 || slot.AttemptsRemaining != 1 {
			t.Fatalf("initial invalid proposal feedback lost retry eligibility: %+v", slot)
		}
	}
	var postRetry managedInboxFeedback
	if err := json.Unmarshal([]byte(postRetryFeedback), &postRetry); err != nil {
		t.Fatalf("post-retry feedback is not structured JSON: %v", err)
	}
	if len(postRetry.Proposals) != 2 || postRetry.Proposals[0].Slot != 1 || postRetry.Proposals[0].Name != "Valid 1" || postRetry.Proposals[1].Slot != 2 || postRetry.Proposals[1].Name != "Valid 2" || !postRetry.QuorumMet {
		t.Fatalf("post-retry feedback did not retain exactly two valid proposals: %+v", postRetry)
	}
	if len(postRetry.Slots) != 3 || postRetry.Slots[0].Status != "valid" || postRetry.Slots[1].Status != "valid" || postRetry.Slots[2].Status != "failed" || postRetry.Slots[2].AttemptsUsed != 1 || !postRetry.Slots[2].RetryEligible {
		t.Fatalf("post-retry feedback changed slot state or recalled the unselected slot: %+v", postRetry.Slots)
	}
	if domain.createArguments["entry_description"] != file.SummaryDescription || domain.createArguments["file_id"] != file.ID {
		t.Fatalf("category creation lost server-bound summary or file: %+v", domain.createArguments)
	}
}

func TestManagedInboxRetryBudgetExhaustionReportsOnFinalAllowedLeaderStep(t *testing.T) {
	const source = " \t\ncomplete bound source 世界🙂\n  trailing whitespace \t\n"
	runner, actor, file, domain, _ := managedInboxBoundFixture(source)
	runner.RetryPolicy = ManagedRetryPolicy{Attempts: 2, Duration: time.Minute}
	var leaderCalls atomic.Int32
	var slotCalls [3]atomic.Int32
	var mu sync.Mutex
	var slotModels [3][]string
	var slotAgentIDs [3][]string
	var feedbackByLeaderCall [4]string
	var reportStep int32
	runner.Provider = managedProviderFunc(func(ctx context.Context, model string, messages []Message, tools []Tool) (ProviderResponse, error) {
		if model == runner.SupervisorModel {
			call := leaderCalls.Add(1)
			if len(messages) < 3 || messages[2].Role != "user" || messages[2].Content != source {
				t.Errorf("leader request changed the complete source: %+v", messages)
			}
			switch call {
			case 1:
				if len(tools) != 1 || tools[0].Name != "delegate_task" {
					t.Errorf("initial leader tools = %+v", tools)
				}
				return ProviderResponse{Message: AssistantMessage{ToolCalls: []ToolCall{{ID: "initial", Name: "delegate_task", Arguments: `{"file_id":"file"}`}}}}, nil
			case 2, 3, 4:
				if len(tools) != 2 || tools[0].Name != "delegate_task" || tools[1].Name != "report_problem" || len(messages) == 0 || messages[len(messages)-1].Role != "tool" {
					t.Errorf("leader retry tools or feedback at step %d = %+v / %+v", call, tools, messages)
				}
				feedbackByLeaderCall[call-2] = messages[len(messages)-1].Content
				retrySlot := call - 1
				return ProviderResponse{Message: AssistantMessage{ToolCalls: []ToolCall{{ID: fmt.Sprintf("retry-%d", retrySlot), Name: "delegate_task", Arguments: fmt.Sprintf(`{"file_id":"file","slots":[%d]}`, retrySlot)}}}}, nil
			case 5:
				reportStep = call
				if len(tools) != 1 || tools[0].Name != "report_problem" || len(messages) == 0 || messages[len(messages)-1].Role != "tool" {
					t.Errorf("final allowed leader step did not expose report_problem only: %+v / %+v", tools, messages)
				}
				feedbackByLeaderCall[3] = messages[len(messages)-1].Content
				return ProviderResponse{Message: AssistantMessage{ToolCalls: []ToolCall{{ID: "problem", Name: "report_problem", Arguments: `{"message":"All three slots returned invalid proposals after reaching their two-attempt budgets."}`}}}}, nil
			default:
				t.Errorf("leader loop overshot its step budget at call %d", call)
				return ProviderResponse{}, errors.New("leader step budget exceeded")
			}
		}

		slot := -1
		for index, configured := range runner.InboxProposerModels {
			if configured == model {
				slot = index
				break
			}
		}
		if slot < 0 {
			t.Errorf("unexpected proposer model %q", model)
			return ProviderResponse{}, errors.New("unexpected proposer model")
		}
		request := int(slotCalls[slot].Add(1))
		scope, ok := usage.FromContext(ctx)
		wantAgentID := fmt.Sprintf("managed_inbox_proposer_%d", slot+1)
		if !ok || scope.AgentID != wantAgentID || scope.Purpose != managedInboxProposerPurpose {
			t.Errorf("slot %d usage scope = %+v, ok=%v", slot+1, scope, ok)
		}
		if len(tools) != 0 || len(messages) != 3 || messages[0].Role != "system" || messages[1].Role != "user" || messages[2].Role != "user" || messages[2].Content != source {
			t.Errorf("slot %d attempt changed tools or complete bound source: messages=%+v tools=%+v", slot+1, messages, tools)
		}
		mu.Lock()
		slotModels[slot] = append(slotModels[slot], model)
		slotAgentIDs[slot] = append(slotAgentIDs[slot], scope.AgentID)
		mu.Unlock()
		return ProviderResponse{Model: model, Message: AssistantMessage{Content: fmt.Sprintf("invalid proposal %d", request)}}, nil
	})

	err := runner.RunFile(context.Background(), actor, file)
	var problem *wiki.ReportedProblem
	if !errors.As(err, &problem) || wiki.ErrorCode(err) != wiki.ReportedProblemCode || domain.createCalls != 0 {
		t.Fatalf("exhausted slot budgets did not terminate with a typed report: err=%v creates=%d", err, domain.createCalls)
	}
	maximumLeaderSteps := int32(2 + 3*(runner.RetryPolicy.Attempts-1))
	if leaderCalls.Load() != maximumLeaderSteps || reportStep != maximumLeaderSteps || domain.createCalls != 0 {
		t.Fatalf("report did not occur on the final allowed leader step: calls=%d report_step=%d maximum=%d creates=%d", leaderCalls.Load(), reportStep, maximumLeaderSteps, domain.createCalls)
	}
	for slot, model := range runner.InboxProposerModels {
		if slotCalls[slot].Load() != 2 || len(slotModels[slot]) != 2 || len(slotAgentIDs[slot]) != 2 {
			t.Fatalf("slot %d did not use its full bounded attempt count: calls=%d models=%v agents=%v", slot+1, slotCalls[slot].Load(), slotModels[slot], slotAgentIDs[slot])
		}
		wantAgentID := fmt.Sprintf("managed_inbox_proposer_%d", slot+1)
		for request := range slotModels[slot] {
			if slotModels[slot][request] != model || slotAgentIDs[slot][request] != wantAgentID {
				t.Fatalf("slot %d request %d changed configured model or identity: models=%v agents=%v", slot+1, request+1, slotModels[slot], slotAgentIDs[slot])
			}
		}
	}
	for index, feedback := range feedbackByLeaderCall {
		var decoded managedInboxFeedback
		if err := json.Unmarshal([]byte(feedback), &decoded); err != nil {
			t.Fatalf("leader feedback %d is not structured JSON: %v", index+2, err)
		}
		if len(decoded.Proposals) != 0 || decoded.QuorumMet || len(decoded.Slots) != 3 {
			t.Fatalf("leader feedback %d acquired proposals or lost slots: %+v", index+2, decoded)
		}
		for slot, state := range decoded.Slots {
			wantAttempts := 1
			if slot < index {
				wantAttempts = 2
			}
			if state.Status != "failed" || state.FailureKind != "invalid_proposal" || state.AttemptsUsed != wantAttempts || state.AttemptLimit != 2 || state.AttemptsRemaining != 2-wantAttempts || state.RetryEligible != (wantAttempts == 1) {
				t.Fatalf("leader feedback %d has unexpected slot budget: %+v", index+2, state)
			}
		}
	}
}
