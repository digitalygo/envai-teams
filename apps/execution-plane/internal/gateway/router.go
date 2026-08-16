package gateway

import (
	"context"
	"fmt"
	"net/http"

	"github.com/digitalygo/envai-api/apps/execution-plane/internal/auth"
	"github.com/go-chi/chi/v5"
)

// NewRouter builds the chi router for the execution plane.
// SSE routes: POST /api/v1/chat/completions, POST /api/v1/completions/native
// WS  route:  WS  /api/v1/completions/native/ws (one per chat_id)
// The streaming routes are protected by the auth middleware; /health stays
// public. Dependencies (Redis, Postgres, JWKS) are lazy, so the gateway
// starts even when they are temporarily unreachable.
func NewRouter(ctx context.Context) (http.Handler, error) {
	cfg := auth.ConfigFromEnv()

	db, err := auth.NewDB(ctx, cfg.DatabaseURL)
	if err != nil {
		return nil, fmt.Errorf("auth db: %w", err)
	}

	rdb, err := auth.NewRedisClient(cfg)
	if err != nil {
		return nil, fmt.Errorf("auth redis: %w", err)
	}
	revoker := auth.NewRevocationChecker(rdb, cfg.DenyListKey, cfg.DenyListCacheTTL, cfg.DenyCacheMaxEntries, db)

	jwks := auth.NewJWKSClientWithCooldown(cfg.JWKSURL, cfg.JWKSRefresh, cfg.JWKSRefreshCooldown, &http.Client{Timeout: cfg.HTTPTimeout})

	authMW := auth.New(jwks, revoker, db, cfg.CompletionBodyLimit)

	r := chi.NewRouter()
	r.Get("/health", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"up"}`))
	})

	streams := authMW.Wrap(http.HandlerFunc(notImplemented))
	r.Post("/api/v1/chat/completions", streams.ServeHTTP)
	r.Post("/api/v1/completions/native", streams.ServeHTTP)
	r.Get("/api/v1/completions/native/ws", streams.ServeHTTP)
	return r, nil
}

func notImplemented(w http.ResponseWriter, _ *http.Request) {
	http.Error(w, `{"error":{"type":"not_implemented","message":"execution plane not yet implemented"}}`, http.StatusNotImplemented)
}
