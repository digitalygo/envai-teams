package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/wiki"
)

type ManagedAttemptQueue interface {
	RetryState(context.Context, wiki.Actor) (wiki.RetryState, error)
	SaveRetryState(context.Context, wiki.Actor, wiki.RetryState) error
	StartFileAttempt(context.Context, wiki.Actor, wiki.AssignedFile, string, time.Duration) (wiki.Actor, error)
	FinishFileAttempt(context.Context, wiki.Actor, string) error
	CleaningConfirmed(context.Context, wiki.Actor, string) (bool, error)
}

type ManagedRetryPolicy struct {
	Attempts        int
	Duration        time.Duration
	Backoff         time.Duration
	Cooldown        time.Duration
	CircuitFailures int
}

func (p ManagedRetryPolicy) normalized() ManagedRetryPolicy {
	if p.Attempts <= 0 {
		p.Attempts = 3
	}
	if p.Duration <= 0 {
		p.Duration = 3 * time.Minute
	}
	if p.Backoff <= 0 {
		p.Backoff = time.Second
	}
	if p.Cooldown <= 0 {
		p.Cooldown = 30 * time.Second
	}
	if p.CircuitFailures <= 0 {
		p.CircuitFailures = 3
	}
	return p
}

func managedRetryable(err error) bool {
	var provider *ProviderError
	if errors.As(err, &provider) {
		return provider.StatusCode == 429 || provider.StatusCode >= 500
	}
	if errors.Is(err, context.Canceled) {
		return false
	}
	switch wiki.ErrorCode(err) {
	case "forbidden_scope", "forbidden_wiki_action", "file_not_assigned", "source_withdrawn", "withdrawn", "invalid_retrieval_actor", "file_attempt_superseded", "lease_lost", "source_mime_mismatch", "invalid_request":
		return false
	case "transient_failure", "storage_unavailable", "storage_outcome_unknown", "storage_lease_queued":
		return true
	}
	return errors.Is(err, context.DeadlineExceeded) || wiki.ErrorCode(err) == "internal_error"
}

func managedWait(ctx context.Context, duration time.Duration) error {
	if duration <= 0 {
		return nil
	}
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (r *ManagedRunner) reconcileManaged(ctx context.Context, actor wiki.Actor, file wiki.AssignedFile) (bool, error) {
	if r.Queue == nil {
		return false, nil
	}
	action, args := "confirm_inbox_file", map[string]any{"path": file.Path}
	if actor.Role() == "outbox" {
		confirmed, err := r.Queue.CleaningConfirmed(ctx, actor, file.ID)
		if err != nil || !confirmed {
			return false, err
		}
		action, args = "confirm_outbox_file", map[string]any{"file_id": file.ID}
	}
	var result wiki.Outcome
	err := r.Wiki.Domain.Call(ctx, actor, action, args, &result)
	if err == nil {
		if result.FileID != file.ID {
			return false, &wiki.DomainError{Code: "confirmation_mismatch", Message: "application result does not confirm the assigned source"}
		}

		return result.Status == "succeeded" || result.Status == "withdrawn", nil
	}
	switch wiki.ErrorCode(err) {
	case "raw_reference_missing", "source_not_ready":
		return false, nil
	}
	return false, err
}

func (r *ManagedRunner) runChildAttempts(ctx context.Context, actor wiki.Actor, file wiki.AssignedFile) (string, error) {
	if r.Queue == nil {
		return r.runChild(ctx, actor, file)
	}
	policy := r.RetryPolicy.normalized()
	ctx, cancel := context.WithTimeout(ctx, policy.Duration)
	defer cancel()
	state, err := r.Queue.RetryState(ctx, actor)
	if err != nil {
		return "", err
	}
	for attempt := 0; attempt < policy.Attempts; attempt++ {
		recovered, err := r.reconcileManaged(ctx, actor, file)
		if err != nil {
			return "", err
		}
		if recovered {
			return "confirmed by durable reconciliation", nil
		}
		if err = managedWait(ctx, time.Until(state.RetryAfter)); err != nil {
			return "", &wiki.DomainError{Code: "agent_retry_exhausted", Message: "managed attempt deadline exceeded"}
		}
		model, effort := r.SubagentModel, r.Reasoning.Subagent
		if state.Fallback && r.FallbackSubagentModel != "" {
			model, effort = r.FallbackSubagentModel, r.Reasoning.FallbackSubagent
		}
		deadline, _ := ctx.Deadline()
		attemptActor, err := r.Queue.StartFileAttempt(ctx, actor, file, model, time.Until(deadline))
		if err != nil {
			return "", err
		}
		output, callErr := r.runChildWithModel(ctx, attemptActor, file, model, effort)
		recovered, reconcileErr := r.reconcileManaged(ctx, attemptActor, file)
		if recovered {
			callErr = nil
		}
		if callErr == nil && reconcileErr != nil {
			callErr = reconcileErr
		}
		if callErr == nil && !recovered {
			callErr = &wiki.DomainError{Code: "missing_confirmation", Message: "assignment did not produce a durable confirmation"}
		}
		code := ""
		if callErr != nil {
			code = "managed_attempt_failed"
		}
		finishCtx, finishCancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		finishErr := r.Queue.FinishFileAttempt(finishCtx, attemptActor, code)
		finishCancel()
		if finishErr != nil {
			return "", finishErr
		}
		if callErr == nil {
			state.Failures = 0
			state.RetryAfter = time.Time{}
			if err = r.Queue.SaveRetryState(ctx, actor, state); err != nil {
				return "", err
			}
			return output, nil
		}
		if !managedRetryable(callErr) {
			return "", &wiki.DomainError{Code: "managed_document_or_policy_error", Message: "managed assignment failed without model switching"}
		}
		state.Failures++
		delay := min(policy.Backoff*time.Duration(1<<attempt), 10*time.Second)
		if state.Fallback {
			state.Fallback = false
			delay = max(delay, policy.Cooldown)
		} else if r.FallbackSubagentModel != "" {
			state.Fallback = true
		}
		if state.Failures >= policy.CircuitFailures {
			state.Failures = 0
			delay = max(delay, policy.Cooldown)
		}
		state.RetryAfter = time.Now().UTC().Add(delay)
		if err = r.Queue.SaveRetryState(ctx, actor, state); err != nil {
			return "", err
		}
	}
	recovered, err := r.reconcileManaged(ctx, actor, file)
	if recovered {
		return "confirmed by durable reconciliation", nil
	}
	if err != nil {
		return "", err
	}
	return "", &wiki.DomainError{Code: "agent_retry_exhausted", Message: "managed assignment retry limit reached"}
}

func ManagedRetryPolicyFromEnv() (ManagedRetryPolicy, error) {
	policy := ManagedRetryPolicy{}.normalized()
	integers := map[string]*int{"WIKI_FILE_MAX_ATTEMPTS": &policy.Attempts, "WIKI_CIRCUIT_FAILURES": &policy.CircuitFailures}
	for name, target := range integers {
		if raw := os.Getenv(name); raw != "" {
			value, err := strconv.Atoi(raw)
			if err != nil || value < 1 || value > 10 {
				return policy, fmt.Errorf("invalid %s", name)
			}
			*target = value
		}
	}
	durations := map[string]*time.Duration{"WIKI_FILE_TIMEOUT": &policy.Duration, "WIKI_RETRY_BACKOFF": &policy.Backoff, "WIKI_FALLBACK_COOLDOWN": &policy.Cooldown}
	for name, target := range durations {
		if raw := os.Getenv(name); raw != "" {
			value, err := time.ParseDuration(raw)
			if err != nil || value <= 0 || value > time.Hour {
				return policy, fmt.Errorf("invalid %s", name)
			}
			*target = value
		}
	}
	return policy, nil
}
