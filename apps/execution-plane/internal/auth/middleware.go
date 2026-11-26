package auth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
)

// Stable error messages for the JSON error contract.
const (
	msgMissingBearer     = "missing bearer token"
	msgInvalidAuthHeader = "invalid authorization header"
	msgMalformedAPIKey   = "malformed api key"
	msgInvalidToken      = "invalid token"
	msgUnknownSigningKey = "unknown signing key"
	msgInvalidSignature  = "invalid token signature"
	msgTokenExpired      = "token expired"
	msgTokenRevoked      = "token revoked"
	msgMissingScope      = "missing required scope"
	msgJWKSUnavailable   = "authentication service unavailable"
	msgAuthzUnavailable  = "authorization service unavailable"
)

// Identity is the authenticated caller, injected into the request context.
type Identity struct {
	ProjectID string
	KeyID     string
	TokenHash string
	ExpiresAt *int64
}

type identityContextKey struct{}
type reauthorizationContextKey struct{}
type keyReauthorizationContextKey struct{}

// WithIdentity returns a context carrying the authenticated Identity.
func WithIdentity(ctx context.Context, id Identity) context.Context {
	return context.WithValue(ctx, identityContextKey{}, id)
}

// IdentityFromContext returns the authenticated Identity, if present.
func IdentityFromContext(ctx context.Context) (Identity, bool) {
	id, ok := ctx.Value(identityContextKey{}).(Identity)
	return id, ok
}

// Middleware authenticates requests before they reach the gateway handlers.
type Middleware struct {
	jwks    *JWKSClient
	revoker *RevocationChecker
	db      *DB
}

// New builds the auth Middleware: bearer-token authentication and identity
// injection only. Chat target resolution and authorization live in the
// gateway handlers (ResolveChatTarget), which answer 404 for unknown or
// foreign chats.
func New(jwks *JWKSClient, revoker *RevocationChecker, db *DB) *Middleware {
	return &Middleware{jwks: jwks, revoker: revoker, db: db}
}

// Wrap returns an http.Handler that authenticates the request and, on
// success, invokes next with the Identity injected into the context.
func (m *Middleware) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, ok := m.authenticateToken(w, r)
		if !ok {
			return
		}
		ctx := withReauthorization(WithIdentity(r.Context(), id), func(ctx context.Context) error {
			return m.reauthorize(ctx, id)
		}, func(ctx context.Context, projectID, keyID string) error {
			return m.reauthorizeAttribution(ctx, projectID, keyID)
		})
		raw, _ := extractBearer(r)
		ctx = withForwardedCredential(ctx, id, raw)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// WrapAuthenticate validates the bearer JWT and injects Identity, without
// any further target authorization: the gateway handlers scope
// authorization to the chat resolved from the request path.
func (m *Middleware) WrapAuthenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, ok := m.authenticateToken(w, r)
		if !ok {
			return
		}
		ctx := withReauthorization(WithIdentity(r.Context(), id), func(ctx context.Context) error {
			return m.reauthorize(ctx, id)
		}, func(ctx context.Context, projectID, keyID string) error {
			return m.reauthorizeAttribution(ctx, projectID, keyID)
		})
		raw, _ := extractBearer(r)
		ctx = withForwardedCredential(ctx, id, raw)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func withReauthorization(ctx context.Context, reauthorize func(context.Context) error, reauthorizeKey func(context.Context, string, string) error) context.Context {
	ctx = context.WithValue(ctx, reauthorizationContextKey{}, reauthorize)
	return context.WithValue(ctx, keyReauthorizationContextKey{}, reauthorizeKey)
}

func HasReauthorization(ctx context.Context) bool {
	_, ok := ctx.Value(reauthorizationContextKey{}).(func(context.Context) error)
	return ok
}

func HasKeyReauthorization(ctx context.Context) bool {
	_, ok := ctx.Value(keyReauthorizationContextKey{}).(func(context.Context, string, string) error)
	return ok
}

func CopyReauthorization(from, to context.Context) context.Context {
	if credential, ok := from.Value(forwardedCredentialKey{}).(forwardedCredential); ok {
		to = context.WithValue(to, forwardedCredentialKey{}, credential)
	}
	if identity, ok := IdentityFromContext(from); ok {
		to = WithIdentity(to, identity)
	}
	if reauthorize, ok := from.Value(reauthorizationContextKey{}).(func(context.Context) error); ok {
		to = context.WithValue(to, reauthorizationContextKey{}, reauthorize)
	}
	if reauthorizeKey, ok := from.Value(keyReauthorizationContextKey{}).(func(context.Context, string, string) error); ok {
		to = context.WithValue(to, keyReauthorizationContextKey{}, reauthorizeKey)
	}
	return to
}

func WithInternalIdentity(ctx context.Context, identity Identity, reauthorizeKey func(context.Context, string, string) error) (context.Context, error) {
	if !validEntityID(identity.ProjectID, "prj_") || !validEntityID(identity.KeyID, "key_") || identity.TokenHash != "" || identity.ExpiresAt != nil || reauthorizeKey == nil {
		return nil, ErrInvalidClaims
	}
	ctx = WithIdentity(ctx, identity)
	return withReauthorization(ctx, func(ctx context.Context) error {
		return reauthorizeKey(ctx, identity.ProjectID, identity.KeyID)
	}, reauthorizeKey), nil
}

func Reauthorize(ctx context.Context) error {
	reauthorize, ok := ctx.Value(reauthorizationContextKey{}).(func(context.Context) error)
	if !ok {
		return ErrInvalidClaims
	}
	return reauthorize(ctx)
}

func ReauthorizeKey(ctx context.Context, projectID, keyID string) error {
	reauthorize, ok := ctx.Value(keyReauthorizationContextKey{}).(func(context.Context, string, string) error)
	if !ok {
		return ErrInvalidClaims
	}
	return reauthorize(ctx, projectID, keyID)
}

type bearerState int

const (
	bearerMissing bearerState = iota
	bearerInvalid
	bearerOK
)

func extractBearer(r *http.Request) (string, bearerState) {
	h := r.Header.Get("Authorization")
	if h == "" {
		return "", bearerMissing
	}
	if !strings.HasPrefix(h, "Bearer ") {
		return "", bearerInvalid
	}
	return strings.TrimPrefix(h, "Bearer "), bearerOK
}

// authenticateToken validates the bearer JWT against the JWKS, the Redis
// revocation denylist and the api_keys table, returning the Identity of the
// caller on success. It writes the error response itself on failure.
func (m *Middleware) authenticateToken(w http.ResponseWriter, r *http.Request) (Identity, bool) {
	raw, state := extractBearer(r)
	switch state {
	case bearerMissing:
		writeError(w, http.StatusUnauthorized, "unauthenticated", msgMissingBearer)
		return Identity{}, false
	case bearerInvalid:
		writeError(w, http.StatusUnauthorized, "unauthenticated", msgInvalidAuthHeader)
		return Identity{}, false
	}

	outerULID, jwtRaw, err := SplitAPIKey(raw)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "unauthenticated", msgMalformedAPIKey)
		return Identity{}, false
	}

	tok, err := ParseTokenForKey(jwtRaw, outerULID)
	if err != nil {
		switch {
		case errors.Is(err, ErrMalformedToken):
			writeError(w, http.StatusUnauthorized, "unauthenticated", msgMalformedAPIKey)
		case errors.Is(err, ErrTokenExpired):
			writeError(w, http.StatusUnauthorized, "unauthenticated", msgTokenExpired)
		case errors.Is(err, ErrMissingScope):
			writeError(w, http.StatusUnauthorized, "unauthenticated", msgMissingScope)
		default:
			writeError(w, http.StatusUnauthorized, "unauthenticated", msgInvalidToken)
		}
		return Identity{}, false
	}

	key, err := m.jwks.Key(r.Context(), tok.header.Kid)
	if err != nil {
		if errors.Is(err, ErrUnknownKey) {
			writeError(w, http.StatusUnauthorized, "unauthenticated", msgUnknownSigningKey)
		} else {
			writeError(w, http.StatusServiceUnavailable, "unavailable", msgJWKSUnavailable)
		}
		return Identity{}, false
	}

	if err := tok.Verify(key); err != nil {
		writeError(w, http.StatusUnauthorized, "unauthenticated", msgInvalidSignature)
		return Identity{}, false
	}

	revoked, err := m.revoker.Revoked(r.Context(), tok.Claims.JTI)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", msgAuthzUnavailable)
		return Identity{}, false
	}
	if revoked {
		writeError(w, http.StatusUnauthorized, "unauthenticated", msgTokenRevoked)
		return Identity{}, false
	}

	if projectHeader := r.Header.Get("X-Envai-Project-Id"); projectHeader != "" && projectHeader != tok.Claims.Subject {
		writeError(w, http.StatusUnauthorized, "unauthenticated", msgInvalidToken)
		return Identity{}, false
	}
	digest := sha256.Sum256([]byte(jwtRaw))
	tokenHash := hex.EncodeToString(digest[:])
	err = m.db.AuthorizeKey(r.Context(), tok.Claims.JTI, tok.Claims.Subject, tokenHash)
	if err != nil {
		switch {
		case errors.Is(err, ErrKeyRevoked):
			writeError(w, http.StatusUnauthorized, "unauthenticated", msgTokenRevoked)
		case errors.Is(err, ErrKeyExpired):
			writeError(w, http.StatusUnauthorized, "unauthenticated", msgTokenExpired)
		case errors.Is(err, ErrKeyNotFound), errors.Is(err, ErrKeyProjectMismatch), errors.Is(err, ErrKeyHashMismatch), errors.Is(err, ErrProjectUnavailable):
			writeError(w, http.StatusUnauthorized, "unauthenticated", msgInvalidToken)
		default:
			writeError(w, http.StatusServiceUnavailable, "unavailable", msgAuthzUnavailable)
		}
		return Identity{}, false
	}

	return Identity{ProjectID: tok.Claims.Subject, KeyID: tok.Claims.JTI, TokenHash: tokenHash, ExpiresAt: tok.Claims.ExpiresAt}, true
}

func (m *Middleware) reauthorize(ctx context.Context, identity Identity) error {
	if identity.ExpiresAt != nil && time.Now().Unix() >= *identity.ExpiresAt {
		return ErrTokenExpired
	}
	revoked, err := m.revoker.Revoked(ctx, identity.KeyID)
	if err != nil {
		return err
	}
	if revoked {
		return ErrKeyRevoked
	}
	return m.db.AuthorizeKey(ctx, identity.KeyID, identity.ProjectID, identity.TokenHash)
}

func (m *Middleware) reauthorizeAttribution(ctx context.Context, projectID, keyID string) error {
	revoked, err := m.revoker.Revoked(ctx, keyID)
	if err != nil {
		return err
	}
	if revoked {
		return ErrKeyRevoked
	}
	return m.db.AuthorizeAttributedKey(ctx, keyID, projectID)
}

type apiError struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}

type errorBody struct {
	Error apiError `json:"error"`
}

func writeError(w http.ResponseWriter, status int, typ, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(errorBody{Error: apiError{Type: typ, Message: message}})
}
