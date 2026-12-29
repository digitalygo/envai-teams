package chat

import (
	"context"
	"errors"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
)

var ErrExecutionPolicyConflict = errors.New("chat: input already accepted with a different execution policy")

// ValidateReasoningSelection checks the actual managed route before any attachment draft is prepared.
// Admission checks the same policy again, because catalogue availability may change meanwhile.
func (c *Chat) ValidateReasoningSelection(ctx context.Context, model, effort string) error {
	return c.manager.rt.ValidateRootReasoningEffort(ctx, model, effort)
}

func (c *Chat) ValidateMaxOutputSelection(ctx context.Context, model string, maxTokens int) error {
	return c.manager.rt.ValidateRootMaxOutputTokens(ctx, model, maxTokens)
}

func (c *Chat) StartTurnWithExecutionPolicy(ctx context.Context, message string, strictModel, nativeTasks bool) error {
	return c.startUserTurnOptions(ctx, message, nil, turnOptions{strictModel: strictModel, legacyBackground: !nativeTasks})
}

func (c *Chat) StartPreparedTurnWithExecutionPolicy(ctx context.Context, input attachments.Prepared, strictModel, nativeTasks bool) error {
	input = clonePrepared(input)
	return c.startUserTurnOptions(ctx, input.Input, &input, turnOptions{strictModel: strictModel, legacyBackground: !nativeTasks})
}

func (c *Chat) StartTurnWithModelSelection(ctx context.Context, message string, strictModel, nativeTasks bool, model string) error {
	return c.StartTurnWithModelAndReasoningSelection(ctx, message, strictModel, nativeTasks, model, "")
}

func (c *Chat) StartTurnWithModelAndReasoningSelection(ctx context.Context, message string, strictModel, nativeTasks bool, model, effort string) error {
	return c.StartTurnWithModelReasoningAndOutputSelection(ctx, message, strictModel, nativeTasks, model, effort, 0)
}

func (c *Chat) StartTurnWithModelReasoningAndOutputSelection(ctx context.Context, message string, strictModel, nativeTasks bool, model, effort string, maxOutputTokens int) error {
	return c.startUserTurnOptions(ctx, message, nil, turnOptions{strictModel: strictModel, legacyBackground: !nativeTasks, requestedModel: model, reasoningEffort: effort, maxOutputTokens: maxOutputTokens})
}

func (c *Chat) StartPreparedTurnWithModelSelection(ctx context.Context, input attachments.Prepared, strictModel, nativeTasks bool, model string) error {
	return c.StartPreparedTurnWithModelAndReasoningSelection(ctx, input, strictModel, nativeTasks, model, "")
}

func (c *Chat) StartPreparedTurnWithModelAndReasoningSelection(ctx context.Context, input attachments.Prepared, strictModel, nativeTasks bool, model, effort string) error {
	return c.StartPreparedTurnWithModelReasoningAndOutputSelection(ctx, input, strictModel, nativeTasks, model, effort, 0)
}

func (c *Chat) StartPreparedTurnWithModelReasoningAndOutputSelection(ctx context.Context, input attachments.Prepared, strictModel, nativeTasks bool, model, effort string, maxOutputTokens int) error {
	input = clonePrepared(input)
	return c.startUserTurnOptions(ctx, input.Input, &input, turnOptions{strictModel: strictModel, legacyBackground: !nativeTasks, requestedModel: model, reasoningEffort: effort, maxOutputTokens: maxOutputTokens})
}
