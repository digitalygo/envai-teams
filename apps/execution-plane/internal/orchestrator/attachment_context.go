package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
)

type modelWindowResolver interface {
	ModelContextWindow(context.Context, string) (int, error)
}

func (rt *Runtime) attachmentWindow(ctx context.Context, model string) (int, error) {
	window := rt.compactionConfig().ContextWindowTokens
	if window <= 0 {
		return 0, errors.New("context window unavailable")
	}
	if resolver, ok := rt.resolver.(modelWindowResolver); ok {
		actual, err := resolver.ModelContextWindow(ctx, model)
		if err != nil {
			return 0, err
		}
		window = min(window, actual)
	}
	return window, nil
}

func (rt *Runtime) checkAttachmentProviderInput(ctx context.Context, model string, messages []Message, tools []Tool) error {
	window, err := rt.attachmentWindow(ctx, model)
	if err != nil {
		return err
	}
	definitions, err := json.Marshal(tools)
	if err != nil {
		return err
	}
	if estimateBytes(messages)+len(definitions)+4096 > window {
		return &codedError{code: "attachment_context_limit_exceeded", err: errors.New("complete attachment context exceeds model window")}
	}
	return nil
}

func hasAttachmentContext(messages []Message) bool {
	for _, message := range messages {
		if message.Attachment {
			return true
		}
	}
	return false
}
