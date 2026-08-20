package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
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
	msgInvalidRequest    = "invalid request"
	msgBodyTooLarge      = "request body too large"
	msgTargetsRequired   = "workspace_id and chat_id are required"
	msgWorkspaceDenied   = "workspace access denied"
	msgChatDenied        = "chat access denied"
	msgJWKSUnavailable   = "authentication service unavailable"
	msgAuthzUnavailable  = "authorization service unavailable"
)

// Identity is the authenticated caller, injected into the request context.
type Identity struct {
	UserID string
	KeyID  string
}

type identityContextKey struct{}

// WithIdentity returns a context carrying the authenticated Identity.
func WithIdentity(ctx context.Context, id Identity) context.Context {
	return context.WithValue(ctx, identityContextKey{}, id)
}

// IdentityFromContext returns the authenticated Identity, if present.
func IdentityFromContext(ctx context.Context) (Identity, bool) {
	id, ok := ctx.Value(identityContextKey{}).(Identity)
	return id, ok
}

// Middleware authenticates streaming requests before they reach the
// completion handlers.
type Middleware struct {
	jwks      *JWKSClient
	revoker   *RevocationChecker
	db        *DB
	bodyLimit int64
}

// New builds the streaming auth Middleware. bodyLimit bounds POST request
// bodies read for workspace_id and chat_id.
func New(jwks *JWKSClient, revoker *RevocationChecker, db *DB, bodyLimit int64) *Middleware {
	return &Middleware{jwks: jwks, revoker: revoker, db: db, bodyLimit: bodyLimit}
}

// Wrap returns an http.Handler that authenticates the request and, on
// success, invokes next with the Identity injected into the context.
func (m *Middleware) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, ok := m.authenticate(w, r)
		if !ok {
			return
		}
		next.ServeHTTP(w, r.WithContext(WithIdentity(r.Context(), id)))
	})
}

// WrapAuthenticate validates the bearer JWT and injects Identity, without
// workspace/chat target authorization. Run endpoints scope authorization to
// the run_id, so they authenticate here and authorize against the session.
func (m *Middleware) WrapAuthenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, ok := m.authenticateToken(w, r)
		if !ok {
			return
		}
		next.ServeHTTP(w, r.WithContext(WithIdentity(r.Context(), id)))
	})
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

// authenticate authorizes the request against its workspace/chat targets:
// JWT validation first (authenticateToken), then the target extraction and
// the workspace/chat authorization.
func (m *Middleware) authenticate(w http.ResponseWriter, r *http.Request) (Identity, bool) {
	id, ok := m.authenticateToken(w, r)
	if !ok {
		return Identity{}, false
	}

	workspaceID, chatID, ok := m.targets(w, r)
	if !ok {
		return Identity{}, false
	}

	if err := m.db.AuthorizeWorkspace(r.Context(), workspaceID, id.UserID); err != nil {
		if errors.Is(err, ErrWorkspaceDenied) {
			writeError(w, http.StatusForbidden, "access_denied", msgWorkspaceDenied)
		} else {
			writeError(w, http.StatusServiceUnavailable, "unavailable", msgAuthzUnavailable)
		}
		return Identity{}, false
	}

	if err := m.db.AuthorizeChat(r.Context(), chatID, workspaceID); err != nil {
		if errors.Is(err, ErrChatDenied) {
			writeError(w, http.StatusForbidden, "access_denied", msgChatDenied)
		} else {
			writeError(w, http.StatusServiceUnavailable, "unavailable", msgAuthzUnavailable)
		}
		return Identity{}, false
	}

	return id, true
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

	_, jwtRaw, err := SplitAPIKey(raw)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "unauthenticated", msgMalformedAPIKey)
		return Identity{}, false
	}

	tok, err := ParseToken(jwtRaw)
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

	err = m.db.AuthorizeKey(r.Context(), tok.Claims.JTI, tok.Claims.Subject)
	if err != nil {
		switch {
		case errors.Is(err, ErrKeyRevoked):
			writeError(w, http.StatusUnauthorized, "unauthenticated", msgTokenRevoked)
		case errors.Is(err, ErrKeyNotFound), errors.Is(err, ErrKeyUserMismatch):
			writeError(w, http.StatusUnauthorized, "unauthenticated", msgInvalidToken)
		default:
			writeError(w, http.StatusServiceUnavailable, "unavailable", msgAuthzUnavailable)
		}
		return Identity{}, false
	}

	return Identity{UserID: tok.Claims.Subject, KeyID: tok.Claims.JTI}, true
}

// targets extracts workspace_id and chat_id. The websocket route carries them
// as query parameters; the POST routes carry them in the JSON body. The body
// is always restored so downstream handlers can read it again.
func (m *Middleware) targets(w http.ResponseWriter, r *http.Request) (workspaceID, chatID string, ok bool) {
	if r.Method == http.MethodGet {
		workspaceID = r.URL.Query().Get("workspace_id")
		chatID = r.URL.Query().Get("chat_id")
		if workspaceID == "" || chatID == "" {
			writeError(w, http.StatusBadRequest, "invalid_request", msgTargetsRequired)
			return "", "", false
		}
		return workspaceID, chatID, true
	}

	r.Body = http.MaxBytesReader(w, r.Body, m.bodyLimit)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "invalid_request", msgBodyTooLarge)
		} else {
			writeError(w, http.StatusBadRequest, "invalid_request", msgInvalidRequest)
		}
		return "", "", false
	}
	r.Body = io.NopCloser(bytes.NewReader(body))

	var req struct {
		WorkspaceID string `json:"workspace_id"`
		ChatID      string `json:"chat_id"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", msgInvalidRequest)
		return "", "", false
	}
	if req.WorkspaceID == "" || req.ChatID == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", msgTargetsRequired)
		return "", "", false
	}
	return req.WorkspaceID, req.ChatID, true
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
