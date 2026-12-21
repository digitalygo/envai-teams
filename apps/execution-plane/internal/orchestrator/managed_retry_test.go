package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/wiki"
)

type retryQueue struct {
	state    wiki.RetryState
	starts   []string
	finishes []string
	domain   *retryDomain
}

func (q *retryQueue) RetryState(context.Context, wiki.Actor) (wiki.RetryState, error) {
	return q.state, nil
}
func (q *retryQueue) SaveRetryState(_ context.Context, _ wiki.Actor, state wiki.RetryState) error {
	q.state = state
	return nil
}
func (q *retryQueue) StartFileAttempt(_ context.Context, a wiki.Actor, f wiki.AssignedFile, m string, _ time.Duration) (wiki.Actor, error) {
	q.starts = append(q.starts, m)
	a.FileID = f.ID
	a.AttemptID = fmt.Sprintf("attempt-%d", len(q.starts))
	a.AttemptFence = int64(len(q.starts))
	return a, nil
}
func (q *retryQueue) FinishFileAttempt(_ context.Context, a wiki.Actor, code string) error {
	q.finishes = append(q.finishes, a.AttemptID+":"+code)
	return nil
}
func (q *retryQueue) CleaningConfirmed(_ context.Context, actor wiki.Actor, fileID string) (bool, error) {
	if actor.Role() != "outbox" || fileID != "file" || q.domain == nil {
		return false, nil
	}
	return q.domain.committed, nil
}

type retryDomain struct{ committed bool }

func (d *retryDomain) Call(_ context.Context, _ wiki.Actor, action string, _ any, output any) error {
	if action != "confirm_outbox_file" {
		return errors.New("unexpected action")
	}
	if !d.committed {
		return &wiki.DomainError{Code: "raw_reference_missing"}
	}
	bytes, _ := json.Marshal(map[string]any{"status": "succeeded", "file_id": "file"})
	return json.Unmarshal(bytes, output)
}

func retryRunner(t *testing.T, failures []int, committedOnError bool) (*ManagedRunner, *retryQueue, *retryDomain, *[]string) {
	t.Helper()
	queue := &retryQueue{}
	domain := &retryDomain{}
	queue.domain = domain
	models := []string{}
	provider := managedProviderFunc(func(ctx context.Context, model string, messages []Message, _ []Tool) (ProviderResponse, error) {
		scope, _ := usage.FromContext(ctx)
		if scope.Purpose == "orchestrator" {
			if messages[len(messages)-1].Role == "tool" {
				return ProviderResponse{Message: AssistantMessage{Content: "done"}}, nil
			}
			return ProviderResponse{Message: AssistantMessage{ToolCalls: []ToolCall{{ID: "delegate", Name: "delegate_task", Arguments: `{"file_id":"file"}`}}}}, nil
		}
		models = append(models, model)
		if scope.FileAttemptID == "" || scope.FileID != "file" || scope.LogicalRequestID == "" {
			t.Fatal("missing distinct assignment and attempt authority")
		}
		if len(failures) > 0 {
			status := failures[0]
			failures = failures[1:]
			if status > 0 {
				domain.committed = committedOnError
				return ProviderResponse{}, &ProviderError{StatusCode: status, Body: "secret body must not escape"}
			}
		}
		domain.committed = true
		return ProviderResponse{Message: AssistantMessage{Content: "done"}}, nil
	})
	return &ManagedRunner{Provider: provider, Wiki: &wiki.Service{Domain: domain}, Queue: queue, SupervisorModel: "configured-supervisor", SubagentModel: "configured-primary", FallbackSubagentModel: "configured-fallback", RetryPolicy: ManagedRetryPolicy{Attempts: 3, Duration: time.Second, Backoff: time.Millisecond, Cooldown: time.Millisecond, CircuitFailures: 3}}, queue, domain, &models
}

func TestManagedFallbackPersistsAcrossDocuments(t *testing.T) {
	runner, queue, domain, models := retryRunner(t, []int{503}, false)
	file := managedOutboxFile()
	if err := runner.RunFile(context.Background(), managedOutboxActor(), file); err != nil {
		t.Fatal(err)
	}
	domain.committed = false
	if err := runner.RunFile(context.Background(), managedOutboxActor(), file); err != nil {
		t.Fatal(err)
	}
	if strings.Join(*models, ",") != "configured-primary,configured-fallback,configured-fallback" || !queue.state.Fallback || len(queue.starts) != len(queue.finishes) {
		t.Fatal(*models, queue)
	}
}

func TestManagedOutboxUsesRoleReasoningAcrossFallback(t *testing.T) {
	runner, _, _, _ := retryRunner(t, []int{503}, false)
	runner.Reasoning = ManagedReasoning{Supervisor: "medium", Subagent: "high", FallbackSubagent: "max"}
	provider := runner.Provider
	var selected []string
	runner.Provider = managedProviderFunc(func(ctx context.Context, model string, messages []Message, tools []Tool) (ProviderResponse, error) {
		wire, err := buildWireChatRequestWithFiles(ctx, nil, model, messages, tools, false)
		if err != nil {
			return ProviderResponse{}, err
		}
		if wire.Reasoning == nil {
			t.Fatalf("missing reasoning on %s", model)
		}
		selected = append(selected, model+":"+wire.Reasoning.Effort)
		return provider.Chat(ctx, model, messages, tools)
	})
	if err := runner.RunFile(context.Background(), managedOutboxActor(), managedOutboxFile()); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(selected, ","); got != "configured-supervisor:medium,configured-primary:high,configured-fallback:max,configured-supervisor:medium" {
		t.Fatalf("routing = %s", got)
	}
}

func TestManagedFallbackFailureReturnsToPrimaryAfterCooldown(t *testing.T) {
	runner, _, _, models := retryRunner(t, []int{503, 503}, false)
	if err := runner.RunFile(context.Background(), managedOutboxActor(), managedOutboxFile()); err != nil {
		t.Fatal(err)
	}
	if strings.Join(*models, ",") != "configured-primary,configured-fallback,configured-primary" {
		t.Fatal(*models)
	}
}

func TestManagedCommittedAfter502DoesNotRelaunch(t *testing.T) {
	runner, queue, _, models := retryRunner(t, []int{502}, true)
	if err := runner.RunFile(context.Background(), managedOutboxActor(), managedOutboxFile()); err != nil {
		t.Fatal(err)
	}
	if len(*models) != 1 || len(queue.starts) != 1 {
		t.Fatal(*models, queue)
	}
}

func TestManagedDocumentAndCredentialErrorsNeverSwitchModels(t *testing.T) {
	for _, status := range []int{400, 401, 403, 422} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			runner, queue, _, models := retryRunner(t, []int{status}, false)
			err := runner.RunFile(context.Background(), managedOutboxActor(), managedOutboxFile())
			if err == nil || len(*models) != 1 || queue.state.Fallback || strings.Contains(err.Error(), "secret") {
				t.Fatal(err, *models, queue)
			}
		})
	}
}

func TestManagedSupervisorUnavailableIsDedicatedAndNeverProbed(t *testing.T) {
	runner, queue, _, models := retryRunner(t, nil, false)
	calls := 0
	runner.Provider = managedProviderFunc(func(context.Context, string, []Message, []Tool) (ProviderResponse, error) {
		calls++
		return ProviderResponse{}, &ProviderError{StatusCode: 503, Body: "secret"}
	})
	err := runner.RunFile(context.Background(), managedOutboxActor(), managedOutboxFile())
	if wiki.ErrorCode(err) != "wiki_orchestrator_unavailable" || calls != 1 || len(*models) != 0 || len(queue.starts) != 0 {
		t.Fatal(err, calls, queue)
	}
}

func TestManagedRetryBudgetAndConfiguration(t *testing.T) {
	runner, queue, _, models := retryRunner(t, []int{503, 503, 503, 503}, false)
	err := runner.RunFile(context.Background(), managedOutboxActor(), managedOutboxFile())
	if wiki.ErrorCode(err) != "agent_retry_exhausted" || len(*models) != 3 || len(queue.finishes) != 3 {
		t.Fatal(err, queue)
	}
	t.Setenv("WIKI_FILE_MAX_ATTEMPTS", "0")
	if _, err := ManagedRetryPolicyFromEnv(); err == nil {
		t.Fatal("invalid retry policy accepted")
	}
	t.Setenv("WIKI_FILE_MAX_ATTEMPTS", "2")
	t.Setenv("WIKI_FILE_TIMEOUT", "1ms")
	if p, err := ManagedRetryPolicyFromEnv(); err != nil || p.Attempts != 2 || p.Duration != time.Millisecond {
		t.Fatal(p, err)
	}
}

func TestManagedRetryPolicyDistinguishesInfrastructureFromPermanentFailures(t *testing.T) {
	for _, code := range []string{"forbidden_scope", "forbidden_wiki_action", "file_not_assigned", "source_withdrawn", "withdrawn", "invalid_retrieval_actor", "file_attempt_superseded", "lease_lost", "source_mime_mismatch", "invalid_request"} {
		if managedRetryable(&wiki.DomainError{Code: code}) {
			t.Fatal("permanent failure may switch models", code)
		}
	}
	for _, code := range []string{"transient_failure", "storage_unavailable", "storage_outcome_unknown", "storage_lease_queued"} {
		if !managedRetryable(&wiki.DomainError{Code: code}) {
			t.Fatal("transient recovery disabled", code)
		}
	}
	if managedRetryable(context.Canceled) || !managedRetryable(context.DeadlineExceeded) {
		t.Fatal("cancellation policy")
	}
}
func TestManagedReconcileRequiresMatchingApplicationFileIdentity(t *testing.T) {
	for name, fileID := range map[string]string{"missing": "", "different": "other"} {
		t.Run(name, func(t *testing.T) {
			runner := &ManagedRunner{Queue: &retryQueue{}, Wiki: &wiki.Service{Domain: ordinaryWikiDomain(func(_ context.Context, _ wiki.Actor, _ string, _, output any) error {
				encoded, _ := json.Marshal(map[string]any{"status": "succeeded", "file_id": fileID})
				return json.Unmarshal(encoded, output)
			})}}
			_, err := runner.reconcileManaged(context.Background(), managedActor(), wiki.AssignedFile{ID: "file", Path: "inbox/file.md"})
			if wiki.ErrorCode(err) != "confirmation_mismatch" {
				t.Fatal(err)
			}
		})
	}
}

func TestManagedCommittedAssignmentAndCooldownDoNotProbePaidModels(t *testing.T) {
	runner, queue, domain, models := retryRunner(t, nil, false)
	domain.committed = true
	calls := 0
	runner.Provider = managedProviderFunc(func(context.Context, string, []Message, []Tool) (ProviderResponse, error) {
		calls++
		return ProviderResponse{}, errors.New("must not probe")
	})
	file := managedOutboxFile()
	if err := runner.RunFile(context.Background(), managedOutboxActor(), file); err != nil || calls != 0 {
		t.Fatal(err, calls)
	}
	domain.committed = false
	queue.state = wiki.RetryState{RetryAfter: time.Now().Add(time.Minute)}
	runner.RetryPolicy.Duration = time.Millisecond
	if _, err := runner.runChildAttempts(context.Background(), managedOutboxActor(), file); wiki.ErrorCode(err) != "agent_retry_exhausted" || len(*models) != 0 || len(queue.starts) != 0 {
		t.Fatal(err, queue)
	}
}
