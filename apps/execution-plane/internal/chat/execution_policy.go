package chat

import (
	"context"
	"errors"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
)

var ErrExecutionPolicyConflict = errors.New("chat: input already accepted with a different execution policy")

func (c *Chat) StartTurnWithExecutionPolicy(ctx context.Context, message string, strictModel, nativeTasks bool) error {
	return c.startUserTurnOptions(ctx, message, nil, turnOptions{strictModel: strictModel, legacyBackground: !nativeTasks})
}

func (c *Chat) StartPreparedTurnWithExecutionPolicy(ctx context.Context, input attachments.Prepared, strictModel, nativeTasks bool) error {
	input = clonePrepared(input)
	return c.startUserTurnOptions(ctx, input.Input, &input, turnOptions{strictModel: strictModel, legacyBackground: !nativeTasks})
}

func (c *Chat) StartTurnWithModelSelection(ctx context.Context, message string, strictModel, nativeTasks bool, model string) error {
	return c.startUserTurnOptions(ctx, message, nil, turnOptions{strictModel: strictModel, legacyBackground: !nativeTasks, requestedModel: model})
}

func (c *Chat) StartPreparedTurnWithModelSelection(ctx context.Context, input attachments.Prepared, strictModel, nativeTasks bool, model string) error {
	input = clonePrepared(input)
	return c.startUserTurnOptions(ctx, input.Input, &input, turnOptions{strictModel: strictModel, legacyBackground: !nativeTasks, requestedModel: model})
}
