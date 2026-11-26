package orchestrator

import "context"

type ProviderIdentity struct {
	AgentName  string
	InstanceID string
	TaskPrompt string
}

type providerIdentityKey struct{}

func WithProviderIdentity(ctx context.Context, identity ProviderIdentity) context.Context {
	return context.WithValue(ctx, providerIdentityKey{}, identity)
}

func ProviderIdentityFromContext(ctx context.Context) (ProviderIdentity, bool) {
	identity, ok := ctx.Value(providerIdentityKey{}).(ProviderIdentity)
	return identity, ok
}

func latestUserPrompt(messages []Message) string {
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Role == "user" && !messages[i].Attachment {
			return messages[i].Content
		}
	}
	return ""
}
