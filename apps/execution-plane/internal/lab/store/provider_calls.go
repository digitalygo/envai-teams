package store

import (
	"context"
	"time"

	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/provider"
)

// RecordProviderCall persists a provider call with usage, reported cost and its
// source, recording a zero-length window at "now". It preserves the original
// simple API for test/harness compatibility. No headers, keys or raw requests are
// ever stored.
func (s *Store) RecordProviderCall(ctx context.Context, sessionID, taskID, requestedModel, model string,
	usage provider.Usage, costUSD float64, costSource provider.CostSource, note string) error {
	now := time.Now()
	return s.RecordProviderCallWindow(ctx, sessionID, taskID, requestedModel, model, usage, costUSD, costSource, note, now, now)
}

// RecordProviderCallWindow persists a provider call with usage, reported cost and
// its source plus the REAL request window (started_at / finished_at). The persisted
// windows are the primary evidence for provider-parallelism overlap proofs.
func (s *Store) RecordProviderCallWindow(ctx context.Context, sessionID, taskID, requestedModel, model string,
	usage provider.Usage, costUSD float64, costSource provider.CostSource, note string, started, finished time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO provider_calls(session_id, task_id, requested_model, model,
		   prompt_tokens, completion_tokens, total_tokens, reasoning_tokens, cost_usd, cost_source, note,
		   started_at, finished_at, created_at)
		 VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		sessionID, taskID, requestedModel, model,
		usage.PromptTokens, usage.CompletionTokens, usage.TotalTokens, usage.ReasoningTokens,
		costUSD, string(costSource), note, started.UnixNano(), finished.UnixNano(), nowNano())
	return err
}

// ProviderCalls returns a session's provider calls in insertion order.
func (s *Store) ProviderCalls(ctx context.Context, sessionID string) ([]ProviderCall, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, session_id, task_id, requested_model, model,
		   prompt_tokens, completion_tokens, total_tokens, reasoning_tokens, cost_usd, cost_source, note,
		   started_at, finished_at, created_at
		 FROM provider_calls WHERE session_id = ? ORDER BY id`, sessionID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []ProviderCall
	for rows.Next() {
		var p ProviderCall
		var cs string
		var started, finished, at int64
		if err := rows.Scan(&p.ID, &p.SessionID, &p.TaskID, &p.RequestedModel, &p.Model,
			&p.Usage.PromptTokens, &p.Usage.CompletionTokens, &p.Usage.TotalTokens, &p.Usage.ReasoningTokens,
			&p.CostUSD, &cs, &p.Note, &started, &finished, &at); err != nil {
			return nil, err
		}
		p.CostSource = provider.CostSource(cs)
		p.StartedAt = fromNano(started)
		p.FinishedAt = fromNano(finished)
		p.CreatedAt = fromNano(at)
		out = append(out, p)
	}
	return out, rows.Err()
}

// TaskProviderCalls returns the provider calls attributable to a single task
// (taskID) in insertion order. The parent's own calls carry an empty task id, so
// this isolates the child's real provider calls for per-task counts and cost.
func (s *Store) TaskProviderCalls(ctx context.Context, taskID string) ([]ProviderCall, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, session_id, task_id, requested_model, model,
		   prompt_tokens, completion_tokens, total_tokens, reasoning_tokens, cost_usd, cost_source, note,
		   started_at, finished_at, created_at
		 FROM provider_calls WHERE task_id = ? ORDER BY id`, taskID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []ProviderCall
	for rows.Next() {
		var p ProviderCall
		var cs string
		var started, finished, at int64
		if err := rows.Scan(&p.ID, &p.SessionID, &p.TaskID, &p.RequestedModel, &p.Model,
			&p.Usage.PromptTokens, &p.Usage.CompletionTokens, &p.Usage.TotalTokens, &p.Usage.ReasoningTokens,
			&p.CostUSD, &cs, &p.Note, &started, &finished, &at); err != nil {
			return nil, err
		}
		p.CostSource = provider.CostSource(cs)
		p.StartedAt = fromNano(started)
		p.FinishedAt = fromNano(finished)
		p.CreatedAt = fromNano(at)
		out = append(out, p)
	}
	return out, rows.Err()
}
