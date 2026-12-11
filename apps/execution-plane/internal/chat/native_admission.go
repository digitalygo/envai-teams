package chat

import (
	"context"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
)

func (c *Chat) startTurnWithOptions(ctx context.Context, message string, prepared *attachments.Prepared, options turnOptions) error {
	options.prepared = prepared
	return c.startAcceptedTurn(ctx, message, options)
}

func executionAuthority(source, lifecycle context.Context, identity auth.Identity) (context.Context, error) {
	original, _ := auth.IdentityFromContext(source)
	if original.ProjectID == identity.ProjectID && original.KeyID == identity.KeyID {
		return auth.CopyReauthorization(source, lifecycle), nil
	}
	if !auth.HasKeyReauthorization(source) {
		return auth.WithIdentity(auth.CopyReauthorization(source, lifecycle), identity), nil
	}
	return auth.WithInternalIdentity(lifecycle, auth.Identity{ProjectID: identity.ProjectID, KeyID: identity.KeyID}, func(check context.Context, projectID, keyID string) error {
		return auth.ReauthorizeKey(auth.CopyReauthorization(source, check), projectID, keyID)
	})
}
