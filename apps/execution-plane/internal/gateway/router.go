package gateway

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/chat"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/chatcontext"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/completions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/cron"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/trace"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/vfsguard"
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
	provider := orchestrator.NewOpenRouterClient(os.Getenv("OPENROUTER_API_KEY"), os.Getenv("OPENROUTER_BASE_URL"))
	return newRouter(ctx, provider, productionRouter)
}

func newRouter(ctx context.Context, provider MeteredProvider, mode routerMode) (http.Handler, *chat.Manager, error) {
	if provider == nil {
		return nil, nil, fmt.Errorf("gateway provider is required")
	}
	modelRouter := orchestrator.NewOpenRouterModelRouter(provider)
	provider = modelRouter
	cfg := auth.ConfigFromEnv()
	billing := wireBilling()
	if bc, ok := provider.(interface {
		SetBillingLedger(orchestrator.BillingLedger)
	}); ok {
		bc.SetBillingLedger(billing)
	}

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
	poolConfig, err := pgxpool.ParseConfig(cfg.DatabaseURL)
	if err != nil {
		return nil, nil, err
	}
	poolConfig.ConnConfig.RuntimeParams["timezone"] = "UTC"
	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil {
		return nil, nil, fmt.Errorf("orchestrator db: %w", err)
	}
	store := orchestrator.NewStore(pool)
	if mode == productionRouter {
		modelRouter.SetOpenRouterCatalogRouting(store)
	}
	approvedProjectID, err := orchestrator.ApprovedBudgetMindProjectFromEnv()
	if err != nil {
		return nil, nil, err
	}
	rt := orchestrator.NewRuntime(store, provider, subCfg)
	if err := rt.SetApprovedBudgetMindProjectID(approvedProjectID); err != nil {
		return nil, nil, err
	}
	rt.SetChatTitleStore(store)
	piiService, piiConfigErr := piiServiceFromEnv(pool)
	if piiConfigErr != nil {
		log.Printf("PII anonymization opt-in disabled: invalid configuration")
	}
	rt.SetPIIService(piiService)
	contentGuard := vfsguard.NewGuard(pool, vfsguard.DefaultLockWait)

	ctw := wireClientTools(pool, os.Getenv("EXECUTION_SIGNING_KEK"))
	rt.SetClientToolsRegistry(ctw.registry)
	cronConfig := cron.ConfigFromEnv()
	cronClient, err := cron.NewClient(cronConfig)
	if err != nil {
		return nil, nil, fmt.Errorf("cron client: %w", err)
	}
	rt.SetCronToolCaller(cronClient)
	if mode == productionRouter {
		configureImageGeneration(rt)
	}

	// Completion metadata persists for every turn: one record per turn
	// (orchestrator + subagents), written best-effort by the runtime.
	rt.SetWriter(completions.NewPGWriter(pool))
	var wikiShutdown func()
	var usageRecorder *usage.DurableRecorder
	if mode == scenarioRouter {
		account := os.Getenv("OPENROUTER_ACCOUNT_ID")
		if account == "" {
			account = "default"
		}
		usageRecorder, wikiShutdown, err = wireUsage(ctx, rt, provider, pool, account, billing)
	} else {
		usageRecorder, wikiShutdown, err = wireWikiWithUsage(ctx, rt, provider, pool, contentGuard, billing)
	}
	if err != nil {
		return nil, nil, err
	}
	mgrCfg := chat.DefaultConfig()
	mgrCfg.Billing = billing
	configureRouterAdapters(rt, &mgrCfg, mode)
	mgrCfg.OnClose = wikiShutdown
	mgrCfg.PIIService = piiService
	// Event trace: every buffered event, sanitized, metadata only, written
	// best-effort by an async writer with a bounded queue and a background
	// flusher, so a slow database never blocks the stream. Conversation
	// context: chat_contexts persisted incrementally and used to hydrate
	// chats on reload. Both use the existing pool through pgbouncer with the
	// limited Go role and never run DDL.
	mgrCfg.Trace = trace.NewAsyncWriter(trace.NewPGWriter(pool), trace.AsyncConfigFromEnv())
	mgrCfg.ContextStore = chatcontext.NewStore(pool)
	mgrCfg.ContentGuard = contentGuard
	mgrCfg.ParentLiveness = db
	mgrCfg.LifecycleContext = ctx
	// RequestSigner signs the canonical payload of every client tool
	// request of the chat (DRC client tools §signature): nil leaves the
	// broker fail-closed with clienttools.ErrSignerNotConfigured.
	mgrCfg.RequestSigner = ctw.signer

	api := &api{
		authDB:                     db,
		modelCatalog:               store,
		cronClient:                 cronClient,
		cronAuth:                   cron.NewAuthenticator(cronConfig.ServiceSecret),
		classifier:                 newPhaseClassifier(pool, usageRecorder, billing),
		piiService:                 piiService,
		clientToolSignerConfigured: ctw.signer != nil,
		messageBodyLimit:           cfg.CompletionBodyLimit,
		startClientInference:       defaultClientInferenceStarter,
		startLocalDelegation:       defaultLocalDelegationStarter,
	}
	if mode == productionRouter {
		base := os.Getenv("CHAT_ATTACHMENTS_CONTROL_URL")
		token := os.Getenv("CHAT_ATTACHMENTS_SERVICE_TOKEN")
		if base != "" && token != "" {
			api.messageInputs = attachments.NewClient(base, token)
		}
		if os.Getenv("CHAT_ATTACHMENTS_ENABLED") == "true" {
			if api.messageInputs == nil {
				if mgrCfg.Trace != nil {
					mgrCfg.Trace.Close()
				}
				if wikiShutdown != nil {
					wikiShutdown()
				}
				return nil, nil, fmt.Errorf("chat attachments enabled without internal service configuration")
			}
			api.attachments = api.messageInputs
		}
		if resolver, ok := api.messageInputs.(orchestrator.FileResolver); ok {
			if setter, ok := provider.(interface {
				SetFileResolver(orchestrator.FileResolver)
			}); ok {
				setter.SetFileResolver(resolver)
			}
		}
		if resolver, ok := api.messageInputs.(chat.ProtectedTextResolver); ok {
			mgrCfg.ProtectedText = resolver
		}
		if resolver, ok := api.messageInputs.(chat.DirectTextResolver); ok {
			mgrCfg.DirectText = resolver
		}
		mgrCfg.ProtectedOCR = api.protectedOCRResolver()
	}
	mgr := chat.NewManager(rt, store, mgrCfg)
	api.mgr = mgr
	billing.notifier = mgr
	rt.SetBillingNotifier(mgr)

	r := chi.NewRouter()

	r.Post("/internal/v1/crons/occurrences/{occurrence_id}/deliver", http.HandlerFunc(api.deliverCronOccurrence))

	r.Post(imageNotificationPath, acknowledgeImageNotification)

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
	r.Post("/api/v1/atp/v3/chats/{chat_id}/messages", authMW.Wrap(withBodyLimit(pii.MaxRequestBytes)(http.HandlerFunc(api.messagesChat))).ServeHTTP)
	r.Post("/api/v1/atp/v3/chats/{chat_id}/messages-with-model", authMW.Wrap(bodyLimit(http.HandlerFunc(api.messagesWithModelChat))).ServeHTTP)
	r.Get("/api/v1/atp/v3/chats/{chat_id}/client-inference", authMW.Wrap(http.HandlerFunc(api.clientInferenceChat)).ServeHTTP)
	r.Get("/api/v1/atp/v3/chats/{chat_id}/client-inference-live", authMW.Wrap(http.HandlerFunc(api.clientInferenceLiveChat)).ServeHTTP)
	r.Get("/api/v1/atp/v3/chats/{chat_id}/events", authMW.Wrap(http.HandlerFunc(api.eventsChat)).ServeHTTP)
	r.Get("/api/v1/atp/v3/chats/{chat_id}/dictionary", withNoStore(authMW.Wrap(http.HandlerFunc(api.dictionaryChat))).ServeHTTP)
	r.Post("/api/v1/atp/v3/chats/{chat_id}/cancel", authMW.Wrap(http.HandlerFunc(api.cancelChat)).ServeHTTP)
	r.Post("/api/v1/atp/v3/chats/{chat_id}/steer", authMW.Wrap(bodyLimit(http.HandlerFunc(api.steerChat))).ServeHTTP)
	r.Post("/api/v1/atp/v3/chats/{chat_id}/tool-output", authMW.Wrap(bodyLimit(http.HandlerFunc(api.toolOutputChat))).ServeHTTP)
	r.Post("/api/v1/atp/v3/chats/{chat_id}/approval", authMW.Wrap(bodyLimit(http.HandlerFunc(api.approvalChat))).ServeHTTP)
	r.Post("/api/v1/atp/v3/chats/{chat_id}/fork", authMW.Wrap(bodyLimit(http.HandlerFunc(api.forkChat))).ServeHTTP)
	r.Post("/api/v1/atp/v3/chats/{chat_id}/restore", authMW.Wrap(bodyLimit(http.HandlerFunc(api.restoreChat))).ServeHTTP)
	r.Get("/api/v1/atp/v3/chats/{chat_id}/tasks/{task_id}", authMW.Wrap(http.HandlerFunc(api.taskChat)).ServeHTTP)
	r.Post("/api/v1/atp/v3/chats/{chat_id}/tasks/{task_id}/cancel", authMW.Wrap(bodyLimit(http.HandlerFunc(api.cancelTaskChat))).ServeHTTP)
	r.Post("/api/v1/atp/v3/chats/{chat_id}/deliveries", authMW.Wrap(bodyLimit(http.HandlerFunc(api.deliverChat))).ServeHTTP)
	r.Post("/api/v1/atp/v3/chats/{chat_id}/delegations", authMW.Wrap(bodyLimit(http.HandlerFunc(api.delegateChat))).ServeHTTP)
	r.Post("/api/v1/atp/v3/chats/{chat_id}/classify-phase", authMW.Wrap(bodyLimit(http.HandlerFunc(api.classifyPhase))).ServeHTTP)
	r.Post("/api/v1/atp/v3/chats/{chat_id}/classify-choice", authMW.Wrap(bodyLimit(http.HandlerFunc(api.classifyChoice))).ServeHTTP)
	r.Post("/api/v1/atp/v3/chats/{chat_id}/jobs", authMW.Wrap(bodyLimit(http.HandlerFunc(api.startJob))).ServeHTTP)
	r.Post("/api/v1/atp/v3/chats/{chat_id}/local-operations", authMW.Wrap(bodyLimit(http.HandlerFunc(api.localOperationsChat))).ServeHTTP)
	r.Get("/api/v1/atp/v3/chats/{chat_id}/local-delegations", authMW.Wrap(http.HandlerFunc(api.localDelegationChat)).ServeHTTP)
	r.Get("/api/v1/atp/v3/capabilities", authMW.Wrap(http.HandlerFunc(api.capabilities)).ServeHTTP)

	return r, mgr, nil
}

type clientToolsWiring struct {
	registry clienttools.Registry
	signer   clienttools.RequestSigner
}

// clientToolsPool is the pgx surface consumed by the client tools wiring:
// the db Registry queries rows (Query) and the signing KeySource resolves
// the active key row (QueryRow). *pgxpool.Pool satisfies it in production,
// pgxmock in tests.
type clientToolsPool interface {
	clienttools.DB
	clienttools.RowQueryer
}

// kekBase64 is the raw EXECUTION_SIGNING_KEK value: when empty, or present
// but not a base64 of exactly 32 bytes, the gateway still boots with a nil
// signer so client tool calls fail closed at request time
// (clienttools.ErrSignerNotConfigured) instead of blocking startup.
func wireClientTools(pool clientToolsPool, kekBase64 string) clientToolsWiring {
	w := clientToolsWiring{registry: clienttools.NewRegistry(pool)}
	if kekBase64 == "" {
		log.Printf("client tools signing disabled: EXECUTION_SIGNING_KEK not set")
		return w
	}
	ks, err := clienttools.NewDBKeySource(pool, kekBase64)
	if err != nil {
		log.Printf("client tools signing disabled: invalid EXECUTION_SIGNING_KEK: %v", err)
		return w
	}
	w.signer = clienttools.NewSigner(ks)
	return w
}

// withBodyLimit returns a handler wrapper limiting the request body to limit
// bytes via http.MaxBytesReader, so JSON handlers reject oversized payloads
// with 413.
func withNoStore(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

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
