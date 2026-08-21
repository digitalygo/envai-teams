package gateway

import (
	"context"
	"fmt"
	"net/http"
	"os"

	"github.com/digitalygo/envai-api/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-api/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-api/apps/execution-plane/internal/run"
	"github.com/digitalygo/envai-api/apps/execution-plane/internal/sprites"
	"github.com/digitalygo/envai-api/apps/execution-plane/internal/subagent"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// NewRouter builds the chi router for the execution plane.
// The Agent Team Protocol run surface (/api/v1/runs*, /api/v1/capabilities)
// is served over SSE plus control endpoints, protected by JWT auth; /health
// stays public. Dependencies (Redis, Postgres, JWKS) are lazy, so the
// gateway starts even when they are temporarily unreachable.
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

	subCfg := subagent.ConfigFromEnv()
	provider := orchestrator.NewOpenRouterClient(os.Getenv("OPENROUTER_API_KEY"), os.Getenv("OPENROUTER_BASE_URL"))
	pool, err := pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		return nil, fmt.Errorf("orchestrator db: %w", err)
	}
	store := orchestrator.NewStore(pool)
	rt := orchestrator.NewRuntime(store, provider, subCfg)

	// The per-workspace fake filesystem adapter is created by the run
	// manager at session open (see run.Manager.newWorkspaceFS), so the
	// runtime here only wires the ephemeral code executor: the execute
	// tool of every subagent resolves against the sandbox, while the
	// knowledge tools (read/list/stat/write) resolve against the
	// workspace-scoped adapter carried by each CompletionRequest.
	rt.SetCodeExecutor(sprites.New(sprites.ConfigFromEnv()))
	mgr := run.NewManager(rt, store, run.DefaultConfig())

	api := &api{mgr: mgr}

	r := chi.NewRouter()

	r.Get("/health", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"up"}`))
	})

	r.Post("/api/v1/runs", authMW.Wrap(http.HandlerFunc(api.openRun)).ServeHTTP)
	r.Get("/api/v1/runs", authMW.Wrap(http.HandlerFunc(api.listRuns)).ServeHTTP)
	r.Post("/api/v1/runs/restore", authMW.Wrap(http.HandlerFunc(api.restoreRun)).ServeHTTP)
	r.Post("/api/v1/runs/fork", authMW.Wrap(http.HandlerFunc(api.forkRun)).ServeHTTP)
	r.Get("/api/v1/runs/{run_id}", authMW.WrapAuthenticate(http.HandlerFunc(api.getRun)).ServeHTTP)
	r.Get("/api/v1/runs/{run_id}/events", authMW.WrapAuthenticate(http.HandlerFunc(api.eventsRun)).ServeHTTP)
	r.Post("/api/v1/runs/{run_id}/input", authMW.WrapAuthenticate(http.HandlerFunc(api.inputRun)).ServeHTTP)
	r.Post("/api/v1/runs/{run_id}/cancel", authMW.WrapAuthenticate(http.HandlerFunc(api.cancelRun)).ServeHTTP)
	r.Post("/api/v1/runs/{run_id}/close", authMW.WrapAuthenticate(http.HandlerFunc(api.closeRun)).ServeHTTP)
	r.Post("/api/v1/runs/{run_id}/tool-output", authMW.WrapAuthenticate(http.HandlerFunc(api.toolOutputRun)).ServeHTTP)
	r.Post("/api/v1/runs/{run_id}/approval", authMW.WrapAuthenticate(http.HandlerFunc(api.approvalRun)).ServeHTTP)
	r.Post("/api/v1/runs/{run_id}/steer", authMW.WrapAuthenticate(http.HandlerFunc(api.steerRun)).ServeHTTP)
	r.Get("/api/v1/capabilities", authMW.WrapAuthenticate(http.HandlerFunc(api.capabilities)).ServeHTTP)

	return r, nil
}
