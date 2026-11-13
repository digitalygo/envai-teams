package auth

import "context"

type forwardedCredentialKey struct{}

type forwardedCredential struct {
	identity Identity
	token    string
}

func withForwardedCredential(ctx context.Context, identity Identity, token string) context.Context {
	return context.WithValue(ctx, forwardedCredentialKey{}, forwardedCredential{identity: identity, token: token})
}

func ForwardedBearer(ctx context.Context, projectID, keyID string) string {
	credential, ok := ctx.Value(forwardedCredentialKey{}).(forwardedCredential)
	identity, authenticated := IdentityFromContext(ctx)
	if !ok || !authenticated || identity.ProjectID != projectID || identity.KeyID != keyID || credential.identity.ProjectID != projectID || credential.identity.KeyID != keyID || credential.identity.TokenHash != identity.TokenHash {
		return ""
	}
	return credential.token
}
