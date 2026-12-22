package usage

import (
	"context"
	"errors"
)

const DefaultReasoningEffort = "default"

var ErrInvalidReasoningEffort = errors.New("invalid reasoning effort")

type reasoningEffortKey struct{}

func WithReasoningEffort(ctx context.Context, effort string) (context.Context, error) {
	switch effort {
	case "", DefaultReasoningEffort:
		effort = DefaultReasoningEffort
	case "none", "minimal", "low", "medium", "high", "xhigh", "max":
	default:
		return ctx, ErrInvalidReasoningEffort
	}
	return context.WithValue(ctx, reasoningEffortKey{}, effort), nil
}

func ReasoningEffortFromContext(ctx context.Context) string {
	if effort, ok := ctx.Value(reasoningEffortKey{}).(string); ok {
		return effort
	}
	return DefaultReasoningEffort
}
