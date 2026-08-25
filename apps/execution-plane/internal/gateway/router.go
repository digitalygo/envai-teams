package gateway

import (
	"context"
	"fmt"
	"net/http"
	"os"

	"github.com/digitalygo/envai-api/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-api/apps/execution-plane/internal/chat"
	"github.com/digitalygo/envai-api/apps/execution-plane/internal/chatcontext"
	"github.com/digitalygo/envai-api/apps/execution-plane/internal/completions"
	"github.com/digitalygo/envai-api/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-api/apps/execution-plane/internal/sprites"
	"github.com/digitalygo/envai-api/apps/execution-plane/internal/subagent"
	"github.com/digitalygo/envai-api/apps/execution-plane/internal/trace"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// NewRouter builds the chi router for the execution plane and returns it with
// the chat manager that drives it (the manager is exposed so the embedding
// process can mark active turns interrupted on graceful shutdown).
// The Agent Team Protocol chat surface (/api/v1/chats/*, /api/v1/capabilities)
// is served over SSE plus control endpoints, protected by JWT auth; /health
// stays public. Dependencies (Redis, Postgres, JWKS) are lazy, so the
// gateway starts even when they are temporarily unreachable.
func NewRouter(ctx context.Context) (http.Handler, *chat.Manager, error) {
	cfg := auth.ConfigFromEnv()

	db, err := auth.NewDB(ctx, cfg.DatabaseURL)
	if err != nil {
		return nil, nil, fmt.Errorf("auth db: %w", err)
	}

	rdb, err := auth.NewRedisClient(cfg)
	if err != nil {
		return nil, nil, fmt.Errorf("auth redis: %w", err)
	}
	revoker := auth.NewRevocationChecker(rdb, cfg.DenyListKey, cfg.DenyListCacheTTL, cfg.DenyCacheMaxEntries, db)

	jwks := auth.NewJWKSClientWithCooldown(cfg.JWKSURL, cfg.JWKSRefresh, cfg.JWKSRefreshCooldown, &http.Client{Timeout: cfg.HTTPTimeout})

	authMW := auth.New(jwks, revoker, db)

	subCfg := subagent.ConfigFromEnv()
	provider := orchestrator.NewOpenRouterClient(os.Getenv("OPENROUTER_API_KEY"), os.Getenv("OPENROUTER_BASE_URL"))
	pool, err := pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		return nil, nil, fmt.Errorf("orchestrator db: %w", err)
	}
	store := orchestrator.NewStore(pool)
	rt := orchestrator.NewRuntime(store, provider, subCfg)

	// The per-workspace fake filesystem adapter is created by the chat
	// manager at chat creation (see chat.Manager.newWorkspaceFS), so the
	// runtime here only wires the ephemeral code executor: the execute tool
	// of every subagent resolves against the sandbox, while the knowledge
	// tools (read/list/stat/write) resolve against the workspace-scoped
	// adapter carried by each CompletionRequest.
	rt.SetCodeExecutor(sprites.New(sprites.ConfigFromEnv()))
	// Completion metadata persists for every turn: one record per turn
	// (orchestrator + subagents), written best-effort by the runtime.
	rt.SetWriter(completions.NewPGWriter(pool))
	mgrCfg := chat.DefaultConfig()
	// Event trace: every buffered event, sanitized, metadata only, written
	// best-effort by an async writer with a bounded queue and a background
	// flusher, so a slow database never blocks the stream. Conversation
	// context: chat_contexts persisted incrementally and used to hydrate
	// chats on reload. Both use the existing pool through pgbouncer with the
	// limited Go role and never run DDL.
	mgrCfg.Trace = trace.NewAsyncWriter(trace.NewPGWriter(pool), trace.AsyncConfigFromEnv())
	mgrCfg.ContextStore = chatcontext.NewStore(pool)
	mgr := chat.NewManager(rt, store, mgrCfg)

	api := &api{mgr: mgr, authDB: db}

	r := chi.NewRouter()

	r.Get("/health", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"up"}`))
	})

	// JSON POST bodies are bounded by the gateway itself (the auth
	// middleware no longer reads bodies); the SSE and cancel routes carry no
	// body.
	bodyLimit := withBodyLimit(cfg.CompletionBodyLimit)

	r.Post("/api/v1/chats/{chat_id}/messages", authMW.Wrap(bodyLimit(http.HandlerFunc(api.messagesChat))).ServeHTTP)
	r.Get("/api/v1/chats/{chat_id}/events", authMW.Wrap(http.HandlerFunc(api.eventsChat)).ServeHTTP)
	r.Post("/api/v1/chats/{chat_id}/cancel", authMW.Wrap(http.HandlerFunc(api.cancelChat)).ServeHTTP)
	r.Post("/api/v1/chats/{chat_id}/steer", authMW.Wrap(bodyLimit(http.HandlerFunc(api.steerChat))).ServeHTTP)
	r.Post("/api/v1/chats/{chat_id}/tool-output", authMW.Wrap(bodyLimit(http.HandlerFunc(api.toolOutputChat))).ServeHTTP)
	r.Post("/api/v1/chats/{chat_id}/approval", authMW.Wrap(bodyLimit(http.HandlerFunc(api.approvalChat))).ServeHTTP)
	r.Post("/api/v1/chats/{chat_id}/fork", authMW.Wrap(bodyLimit(http.HandlerFunc(api.forkChat))).ServeHTTP)
	r.Post("/api/v1/chats/{chat_id}/restore", authMW.Wrap(bodyLimit(http.HandlerFunc(api.restoreChat))).ServeHTTP)
	r.Get("/api/v1/capabilities", authMW.Wrap(http.HandlerFunc(api.capabilities)).ServeHTTP)

	return r, mgr, nil
}

// withBodyLimit returns a handler wrapper limiting the request body to limit
// bytes via http.MaxBytesReader, so JSON handlers reject oversized payloads
// with 413.
func withBodyLimit(limit int64) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Body != nil {
				r.Body = http.MaxBytesReader(w, r.Body, limit)
			}
			next.ServeHTTP(w, r)
		})
	}
}
