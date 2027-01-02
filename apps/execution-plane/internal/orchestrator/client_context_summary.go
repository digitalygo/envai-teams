package orchestrator

import (
	"context"
	"errors"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
	"strings"
)

// ValidateContextSummary verifies a standalone tool-free summarization input.
// This does not grant any permission or replace the server's system prompt.
func (rt *Runtime) ValidateContextSummary(ctx context.Context, team TeamDefinition, model string, messages []Message, maxOutput int, contexts ...*ClientTurnContext) error {
	if !SupportsClientContextImport(team) || len(team.Orchestrator.ExternalToolsEnabled) != 0 || len(messages) != 1 {
		return errors.New("client summary requires a standalone tool-free team")
	}
	m := messages[0]
	if m.Role != "user" || strings.TrimSpace(m.Content) == "" || len(m.Content) > 8<<20 || m.Attachment || len(m.Files) > 0 || len(m.ToolCalls) > 0 || m.ToolCallID != "" || pii.HasPlaceholderReferences(m.Content) {
		return errors.New("invalid client summary input")
	}
	prompt := OrchestratorPrompt(team.Orchestrator, nil)
	var value *ClientTurnContext
	if len(contexts) > 0 {
		value = contexts[0]
	}
	if err := ValidateClientTurnContext(team, value); err != nil {
		return err
	}
	if value != nil {
		if len(value.Tools) != 0 {
			return ErrClientTurnContext
		}
		prompt = value.SystemPrompt
	}
	return rt.checkSummaryBudget(ctx, model, []Message{{Role: "system", Content: prompt}, m}, maxOutput)
}
func (rt *Runtime) checkSummaryBudget(ctx context.Context, model string, messages []Message, maxOutput int) error {
	window, err := rt.attachmentWindow(ctx, model)
	if err != nil {
		return err
	}
	input, err := estimateProviderInputTokens(messages, nil)
	if err != nil {
		return err
	}
	reserve := maxOutput
	if reserve <= 0 {
		reserve = attachmentProviderReserveTokens
	}
	if input > window || reserve > window-input {
		return &codedError{code: "context_summary_limit_exceeded", err: errors.New("summary exceeds model context budget")}
	}
	return nil
}
