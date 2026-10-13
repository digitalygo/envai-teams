package gateway

import (
	"context"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
	"github.com/jackc/pgx/v5/pgxpool"
)

func configureWikiTest(t *testing.T) {
	t.Helper()
	for key, value := range map[string]string{"WIKI_ENABLED": "true", "WIKI_CONTROL_PLANE_URL": "http://127.0.0.1:1", "WIKI_SERVICE_TOKEN": "fixture", "FAKESYSTEM_API_URL": "http://127.0.0.1:1", "FAKESYSTEM_MANAGED_TOKEN": "fixture", "FAKESYSTEM_OUTBOX_TOKEN": "fixture", "WIKI_MAINTENANCE_MODEL": "fixture/model", "OPENROUTER_API_KEY": "fixture-not-a-credential", "EXECUTION_USAGE_SPOOL_DIR": t.TempDir() + "/spool"} {
		t.Setenv(key, value)
	}
}
func TestWikiConfigurationRejectsInvalidDurationsAndNonfiniteThreshold(t *testing.T) {
	configureWikiTest(t)
	for key, values := range map[string][]string{"WIKI_OPERATION_LEASE": {"bad", "1s", "0s"}, "WIKI_POLL_INTERVAL": {"bad", "0s"}, "WIKI_DECISIONS_MAX_INPUT_BYTES": {"bad", "0"}, "WIKI_QUERY_THRESHOLD": {"NaN", "+Inf", "-0.1", "1.1", "bad"}} {
		for _, value := range values {
			t.Run(key+value, func(t *testing.T) {
				t.Setenv(key, value)
				if _, err := wikiConfigFromEnv(); err == nil {
					t.Fatal("invalid configuration accepted")
				}
			})
		}
	}
	t.Setenv("WIKI_QUERY_THRESHOLD", "0.4")
	t.Setenv("WIKI_DECISIONS_MAX_INPUT_BYTES", "1024")
	t.Setenv("WIKI_OPERATION_LEASE", "120s")
	if _, err := wikiConfigFromEnv(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WIKI_SERVICE_TOKEN", "")
	if _, err := wikiConfigFromEnv(); err == nil {
		t.Fatal("missing service token accepted")
	}
}
func TestWikiWiringRecoveryShutdownAndRequiredSpool(t *testing.T) {
	configureWikiTest(t)
	pool, err := pgxpool.New(context.Background(), "postgres://localhost/unused")
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	provider := orchestrator.NewOpenRouterClient("fixture-not-a-credential", "http://127.0.0.1:1")
	rt := orchestrator.NewRuntime(nil, provider, subagent.Config{SubagentDepth: 1})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	stop, err := wireWiki(ctx, rt, provider, pool)
	if err != nil {
		t.Fatal(err)
	}
	stop()
	t.Setenv("WIKI_ENABLED", "false")
	stop, err = wireWiki(ctx, rt, provider, pool)
	if err != nil {
		t.Fatal(err)
	}
	stop()
	t.Setenv("EXECUTION_USAGE_SPOOL_DIR", "")
	if _, err = wireWiki(ctx, rt, provider, pool); err == nil {
		t.Fatal("missing durable volume silently accepted")
	}
}
