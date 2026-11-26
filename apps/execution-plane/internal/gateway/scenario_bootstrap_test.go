package gateway

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/chat"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/fakesystem"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/sprites"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

type bootstrapProvider struct {
	recorder usage.Recorder
	account  string
	calls    atomic.Int32
}

func (p *bootstrapProvider) Chat(context.Context, string, []orchestrator.Message, []orchestrator.Tool) (orchestrator.ProviderResponse, error) {
	p.calls.Add(1)
	return orchestrator.ProviderResponse{}, fmt.Errorf("unexpected provider call")
}

func (p *bootstrapProvider) SetUsageRecorder(recorder usage.Recorder, account string) {
	p.recorder, p.account = recorder, account
}

func clearScenarioIntegrations(t *testing.T) {
	t.Helper()
	for _, key := range []string{
		"WIKI_ENABLED", "CHAT_ATTACHMENTS_ENABLED", "OPENROUTER_API_KEY",
		"OPENROUTER_BASE_URL", "OPENROUTER_DECISIONS_URL", "SPRITES_TOKEN",
		"SPRITES_API_URL", "EXA_API_KEY", "EXA_API_TOKEN", "FAKESYSTEM_API_URL",
		"CHAT_ATTACHMENTS_CONTROL_URL", "CHAT_ATTACHMENTS_SERVICE_TOKEN",
	} {
		t.Setenv(key, "")
	}
	t.Setenv("DATABASE_URL", "postgres://127.0.0.1:1/scenario?sslmode=disable&connect_timeout=1")
}

func TestScenarioEnvironmentRejectsExternalIntegrations(t *testing.T) {
	t.Parallel()
	for _, key := range []string{
		"OPENROUTER_API_KEY", "OPENROUTER_BASE_URL", "OPENROUTER_DECISIONS_URL",
		"SPRITES_TOKEN", "SPRITES_API_URL", "EXA_API_KEY", "EXA_API_TOKEN",
		"FAKESYSTEM_API_URL", "CHAT_ATTACHMENTS_CONTROL_URL", "CHAT_ATTACHMENTS_SERVICE_TOKEN",
	} {
		t.Run(key, func(t *testing.T) {
			t.Parallel()
			for _, value := range []string{"fixture-value", " "} {
				err := validateScenarioEnvironment(func(name string) string {
					if name == key {
						return value
					}
					return ""
				})
				if err == nil || !strings.Contains(err.Error(), key) || strings.Contains(err.Error(), "fixture-value") {
					t.Fatalf("validation for %s = %v", key, err)
				}
			}
		})
	}
}

func TestScenarioEnvironmentRejectsEnabledAndAmbiguousFeatures(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"WIKI_ENABLED", "CHAT_ATTACHMENTS_ENABLED"} {
		for _, value := range []string{"true", " true ", "TRUE", "1", "invalid"} {
			t.Run(key+"="+value, func(t *testing.T) {
				t.Parallel()
				err := validateScenarioEnvironment(func(name string) string {
					if name == key {
						return value
					}
					return ""
				})
				if err == nil || !strings.Contains(err.Error(), key) {
					t.Fatalf("validation = %v", err)
				}
			})
		}
	}
}

func TestScenarioEnvironmentAcceptsCoreServices(t *testing.T) {
	t.Parallel()
	values := map[string]string{
		"WIKI_ENABLED": "false", "CHAT_ATTACHMENTS_ENABLED": " false ",
		"DATABASE_URL": "postgres://database/scenario", "REDIS_URL": "redis://redis:6379",
		"JWKS_URL":              "http://control-plane/.well-known/jwks.json",
		"EXECUTION_SIGNING_KEK": "fixture-key", "EXECUTION_USAGE_REDIS_PREFIX": "scenario:usage",
		"OPENROUTER_ACCOUNT_ID": "scenario-account",
	}
	if err := validateScenarioEnvironment(func(key string) string { return values[key] }); err != nil {
		t.Fatal(err)
	}
}

func TestScenarioRouterRejectsConfigurationBeforeServicesStart(t *testing.T) {
	clearScenarioIntegrations(t)
	t.Setenv("DATABASE_URL", "://invalid")
	provider := &bootstrapProvider{}
	for _, key := range []string{"WIKI_ENABLED", "CHAT_ATTACHMENTS_ENABLED", "EXA_API_KEY"} {
		t.Run(key, func(t *testing.T) {
			t.Setenv(key, "true")
			handler, manager, err := NewScenarioRouter(context.Background(), provider)
			if err == nil || !strings.Contains(err.Error(), key) || handler != nil || manager != nil {
				t.Fatalf("constructor = %v, %v, %v", handler, manager, err)
			}
			if provider.recorder != nil || provider.calls.Load() != 0 {
				t.Fatal("provider was configured before environment validation")
			}
		})
	}
	if handler, manager, err := NewScenarioRouter(context.Background(), nil); err == nil || handler != nil || manager != nil {
		t.Fatalf("nil provider constructor = %v, %v, %v", handler, manager, err)
	}
}

func TestRouterAdaptersPreserveProductionAndIsolateScenarios(t *testing.T) {
	t.Setenv("FAKESYSTEM_API_URL", "https://filesystem.invalid")
	t.Setenv("WIKI_ENABLED", "true")
	t.Setenv("SPRITES_TOKEN", "fixture-not-a-credential")
	for _, test := range []struct {
		name string
		mode routerMode
	}{
		{name: "production", mode: productionRouter},
		{name: "scenario", mode: scenarioRouter},
	} {
		t.Run(test.name, func(t *testing.T) {
			runtime := orchestrator.NewRuntime(nil, &bootstrapProvider{}, subagent.ConfigFromEnv())
			config := chat.DefaultConfig()
			original := config
			configureRouterAdapters(runtime, &config, test.mode)
			if test.mode == productionRouter {
				if _, ok := runtime.CodeExecutor().(*sprites.Client); !ok {
					t.Fatalf("production executor = %T", runtime.CodeExecutor())
				}
				if config.FSCfg != original.FSCfg {
					t.Fatalf("production filesystem config = %+v, want %+v", config.FSCfg, original.FSCfg)
				}
			} else {
				if runtime.CodeExecutor() != nil || runtime.Filesystem() != nil || config.FSCfg != (fakesystem.Config{}) {
					t.Fatalf("scenario adapters = executor %T, filesystem %T, config %+v", runtime.CodeExecutor(), runtime.Filesystem(), config.FSCfg)
				}
			}
			if config.MaxBufferedEvents != original.MaxBufferedEvents || config.HeartbeatInterval != original.HeartbeatInterval || config.IdleEvictAfter != original.IdleEvictAfter {
				t.Fatal("chat lifecycle defaults changed")
			}
		})
	}
}

func TestScenarioRouterPreservesAuthRoutesAndDurableRecorder(t *testing.T) {
	clearScenarioIntegrations(t)
	t.Setenv("OPENROUTER_ACCOUNT_ID", "scenario-account")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	provider := &bootstrapProvider{}
	handler, manager, err := NewScenarioRouter(ctx, provider)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(manager.Close)
	recorder, ok := provider.recorder.(*usage.DurableRecorder)
	if !ok || recorder.PGRecorder == nil || recorder.DB == nil || recorder.Spool == nil || provider.account != "scenario-account" {
		t.Fatalf("usage wiring = %T, account %q", provider.recorder, provider.account)
	}
	for _, prefix := range []string{"/api/v1", "/api/v1/atp/v3"} {
		for _, route := range []struct {
			method string
			path   string
		}{
			{http.MethodGet, "/capabilities"},
			{http.MethodGet, "/chats/cht_fixture/events"},
			{http.MethodPost, "/chats/cht_fixture/messages"},
			{http.MethodPost, "/chats/cht_fixture/cancel"},
			{http.MethodPost, "/chats/cht_fixture/steer"},
			{http.MethodPost, "/chats/cht_fixture/tool-output"},
			{http.MethodPost, "/chats/cht_fixture/approval"},
			{http.MethodPost, "/chats/cht_fixture/fork"},
			{http.MethodPost, "/chats/cht_fixture/restore"},
		} {
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, httptest.NewRequest(route.method, prefix+route.path, nil))
			if response.Code != http.StatusUnauthorized || !strings.Contains(response.Body.String(), "missing bearer token") {
				t.Fatalf("%s %s%s = %d %s", route.method, prefix, route.path, response.Code, response.Body.String())
			}
		}
	}
	for _, path := range []string{"/scenarios", "/__scenario", "/api/v1/scenarios", "/api/v1/atp/v3/scenarios"} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, path, nil))
		if response.Code != http.StatusNotFound {
			t.Fatalf("control path %s = %d", path, response.Code)
		}
	}
	if provider.calls.Load() != 0 {
		t.Fatal("bootstrap or unauthenticated request called the provider")
	}
}

func TestScenarioRouterRequiresProductionUsageSpool(t *testing.T) {
	clearScenarioIntegrations(t)
	t.Setenv("EXECUTION_USAGE_REDIS_PREFIX", "")
	provider := &bootstrapProvider{}
	if handler, manager, err := NewScenarioRouter(context.Background(), provider); err == nil || handler != nil || manager != nil {
		t.Fatalf("missing spool constructor = %v, %v, %v", handler, manager, err)
	}
	if provider.recorder != nil {
		t.Fatal("scenario substituted a recorder when the durable spool was unavailable")
	}
}

func TestProductionRouterDoesNotSelectScenarioModeFromEnvironment(t *testing.T) {
	clearScenarioIntegrations(t)
	t.Setenv("EXECUTION_PROVIDER", "scenario")
	t.Setenv("SCENARIO_ENABLED", "true")
	t.Setenv("OPENROUTER_API_KEY", "fixture-not-a-credential")
	t.Setenv("EXA_API_KEY", "fixture-not-a-credential")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	handler, manager, err := NewRouter(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(manager.Close)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/health", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("production health = %d", response.Code)
	}
}

func TestScenarioRouterValidatesJWKSAndRedisRevocation(t *testing.T) {
	clearScenarioIntegrations(t)
	redis := miniredis.RunT(t)
	t.Setenv("REDIS_URL", "redis://"+redis.Addr())
	t.Setenv("DENY_LIST_KEY", "scenario:denied")
	const keyID = "key_01ARZ3NDEKTSV4RRFFQ69G5FAV"
	if _, err := redis.SAdd("scenario:denied", keyID); err != nil {
		t.Fatal(err)
	}
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	var jwksRequests atomic.Int32
	jwks := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		jwksRequests.Add(1)
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]any{"keys": []any{map[string]string{
			"kty": "OKP", "crv": "Ed25519", "kid": "sig_01ARZ3NDEKTSV4RRFFQ69G5FAV", "alg": "EdDSA", "use": "sig", "x": base64.RawURLEncoding.EncodeToString(publicKey),
		}}}); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(jwks.Close)
	t.Setenv("JWKS_URL", jwks.URL)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	provider := &bootstrapProvider{}
	handler, manager, err := NewScenarioRouter(ctx, provider)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(manager.Close)
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"EdDSA","kid":"sig_01ARZ3NDEKTSV4RRFFQ69G5FAV"}`))
	_, foreignPrivateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name       string
		keyID      string
		privateKey ed25519.PrivateKey
		status     int
		message    string
	}{
		{"revoked token", keyID, privateKey, http.StatusUnauthorized, "token revoked"},
		{"invalid signature", keyID, foreignPrivateKey, http.StatusUnauthorized, "invalid token signature"},
		{"database authorization unavailable", "key_01ARZ3NDEKTSV4RRFFQ69G5FAW", privateKey, http.StatusServiceUnavailable, "authorization service unavailable"},
	} {
		t.Run(test.name, func(t *testing.T) {
			claims, err := json.Marshal(auth.Claims{Subject: "prj_01ARZ3NDEKTSV4RRFFQ69G5FAV", JTI: test.keyID, TokenUse: "project_api_key", Issuer: "envai-teams", Audience: "envai-project-api", Scopes: []string{auth.RequiredScope}, IssuedAt: time.Now().Unix()})
			if err != nil {
				t.Fatal(err)
			}
			input := header + "." + base64.RawURLEncoding.EncodeToString(claims)
			token := auth.TokenPrefix + strings.TrimPrefix(test.keyID, "key_") + input + "." + base64.RawURLEncoding.EncodeToString(ed25519.Sign(test.privateKey, []byte(input)))
			request := httptest.NewRequest(http.MethodPost, "/api/v1/atp/v3/chats/cht_fixture/messages", strings.NewReader(`{"message":"hello"}`))
			request.Header.Set("Authorization", "Bearer "+token)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != test.status || !strings.Contains(response.Body.String(), test.message) || jwksRequests.Load() != 1 {
				t.Fatalf("request = %d %s, JWKS requests = %d", response.Code, response.Body.String(), jwksRequests.Load())
			}
		})
	}
	if provider.calls.Load() != 0 {
		t.Fatal("unauthorized request called the provider")
	}
}

func TestScenarioBuilderNeverConstructsWikiOrAttachmentAdapters(t *testing.T) {
	clearScenarioIntegrations(t)
	t.Setenv("WIKI_ENABLED", "true")
	t.Setenv("CHAT_ATTACHMENTS_ENABLED", "true")
	t.Setenv("WIKI_SUPERVISOR_MODEL", "")
	t.Setenv("WIKI_SUBAGENT_MODEL", "")
	t.Setenv("WIKI_MAINTENANCE_MODEL", "")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	provider := &bootstrapProvider{}
	handler, manager, err := newRouter(ctx, provider, scenarioRouter)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(manager.Close)
	if handler == nil || provider.recorder == nil || provider.calls.Load() != 0 {
		t.Fatalf("scenario dependencies = handler %T, recorder %T, calls %d", handler, provider.recorder, provider.calls.Load())
	}
}
