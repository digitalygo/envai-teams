package chat

import (
	"context"
	"errors"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
)

var ErrExecutionPolicyConflict = errors.New("chat: input already accepted with a different execution policy")

func (c *Chat) StartTurnWithExecutionPolicy(ctx context.Context, message string, strictModel, nativeTasks bool) error {
	return c.startTurnWithOptions(ctx, message, nil, turnOptions{strictModel: strictModel, legacyBackground: !nativeTasks})
}

func (c *Chat) StartPreparedTurnWithExecutionPolicy(ctx context.Context, input attachments.Prepared, strictModel, nativeTasks bool) error {
	return c.startTurnWithOptions(ctx, input.Input, &input, turnOptions{strictModel: strictModel, legacyBackground: !nativeTasks})
}
