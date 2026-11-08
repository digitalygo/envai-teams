package chat

import (
	"context"
	"errors"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
)

var ErrModelPolicyConflict = errors.New("chat: input already accepted with a different model policy")

func (c *Chat) StartTurnWithModelPolicy(ctx context.Context, message string, strictModel bool) error {
	return c.startUserTurnOptions(ctx, message, nil, turnOptions{strictModel: strictModel})
}

func (c *Chat) StartPreparedTurnWithModelPolicy(ctx context.Context, input attachments.Prepared, strictModel bool) error {
	input = clonePrepared(input)
	return c.startUserTurnOptions(ctx, input.Input, &input, turnOptions{strictModel: strictModel})
}
