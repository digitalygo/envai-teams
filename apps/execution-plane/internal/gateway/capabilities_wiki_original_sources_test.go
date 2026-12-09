package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
	"github.com/jackc/pgx/v5/pgxpool"
)

const envUnset = "<unset>"

func unsetEnvForTest(t *testing.T, key string) {
	t.Helper()
	t.Setenv(key, os.Getenv(key))
	if err := os.Unsetenv(key); err != nil {
		t.Fatal(err)
	}
}

func advertisedFeatures(t *testing.T, target string) []string {
	t.Helper()
	recorder := httptest.NewRecorder()
	(&api{}).capabilities(recorder, v3TestRequest(http.MethodGet, target, nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d", recorder.Code)
	}
	var response CapabilitiesResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	return response.Features
}

func TestWikiOriginalSourcesCapabilityGating(t *testing.T) {
	cases := []struct {
		name      string
		wiki      string
		originals string
		want      bool
	}{
		{name: "default both unset", wiki: envUnset, originals: envUnset, want: false},
		{name: "both off", wiki: "false", originals: "false", want: false},
		{name: "original sources only", wiki: "false", originals: "true", want: true},
		{name: "full wiki only", wiki: "true", originals: "false", want: true},
		{name: "full wiki with independent flag", wiki: "true", originals: "true", want: true},
		{name: "non literal original sources value", wiki: "false", originals: "TRUE", want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("CHAT_ATTACHMENTS_ENABLED", "false")
			for key, value := range map[string]string{"WIKI_ENABLED": tc.wiki, "WIKI_ORIGINAL_SOURCES_ENABLED": tc.originals} {
				if value == envUnset {
					unsetEnvForTest(t, key)
					continue
				}
				t.Setenv(key, value)
			}
			v3 := advertisedFeatures(t, "/api/v1/atp/v3/capabilities")
			if got := slices.Contains(v3, "wiki_original_sources"); got != tc.want {
				t.Fatalf("v3 wiki_original_sources = %v, want %v: %v", got, tc.want, v3)
			}
			if count := countFeature(v3, "wiki_original_sources"); count > 1 {
				t.Fatalf("v3 wiki_original_sources count = %d, want at most 1", count)
			}
			v2 := advertisedFeatures(t, "/api/v1/capabilities")
			if slices.Contains(v2, "wiki_original_sources") {
				t.Fatalf("v2 advertised wiki_original_sources: %v", v2)
			}
			if slices.Contains(CapabilitiesFor(2).Features, "wiki_original_sources") {
				t.Fatal("CapabilitiesFor(2) advertised wiki_original_sources")
			}
			if got := slices.Contains(CapabilitiesWithExtensions(3, true).Features, "wiki_original_sources"); got != tc.want {
				t.Fatalf("CapabilitiesWithExtensions(3, true) wiki_original_sources = %v, want %v", got, tc.want)
			}
		})
	}
}

func countFeature(features []string, name string) int {
	count := 0
	for _, feature := range features {
		if feature == name {
			count++
		}
	}
	return count
}

func TestWikiConfigFromEnvIgnoresIndependentOriginalSourcesFlag(t *testing.T) {
	t.Run("flag alone keeps the managed wiki disabled", func(t *testing.T) {
		configureWikiModels(t)
		t.Setenv("WIKI_ENABLED", "false")
		t.Setenv("WIKI_ORIGINAL_SOURCES_ENABLED", "true")
		t.Setenv("WIKI_CONTROL_PLANE_URL", "")
		t.Setenv("WIKI_SERVICE_TOKEN", "")
		t.Setenv("FAKESYSTEM_API_URL", "")
		t.Setenv("FAKESYSTEM_MANAGED_TOKEN", "")
		t.Setenv("FAKESYSTEM_OUTBOX_TOKEN", "")
		t.Setenv("OPENROUTER_API_KEY", "")
		config, err := wikiConfigFromEnv()
		if err != nil {
			t.Fatal(err)
		}
		if config.Enabled {
			t.Fatal("independent flag enabled the managed wiki configuration")
		}
	})
	t.Run("flag does not satisfy managed wiki requirements", func(t *testing.T) {
		configureWikiTest(t)
		t.Setenv("WIKI_ORIGINAL_SOURCES_ENABLED", "true")
		t.Setenv("WIKI_SERVICE_TOKEN", "")
		if _, err := wikiConfigFromEnv(); err == nil {
			t.Fatal("independent flag replaced a required managed wiki setting")
		}
	})
	t.Run("full wiki stays enabled without the flag", func(t *testing.T) {
		configureWikiTest(t)
		unsetEnvForTest(t, "WIKI_ORIGINAL_SOURCES_ENABLED")
		config, err := wikiConfigFromEnv()
		if err != nil || !config.Enabled {
			t.Fatal(config, err)
		}
	})
}

func TestIndependentOriginalSourcesFlagDoesNotWireWikiRuntime(t *testing.T) {
	configureWikiModels(t)
	t.Setenv("WIKI_ENABLED", "false")
	t.Setenv("WIKI_ORIGINAL_SOURCES_ENABLED", "true")
	t.Setenv("WIKI_CONTROL_PLANE_URL", "")
	t.Setenv("WIKI_SERVICE_TOKEN", "")
	t.Setenv("FAKESYSTEM_API_URL", "")
	t.Setenv("FAKESYSTEM_MANAGED_TOKEN", "")
	t.Setenv("FAKESYSTEM_OUTBOX_TOKEN", "")
	t.Setenv("WIKI_MAINTENANCE_MODEL", "")
	t.Setenv("OPENROUTER_API_KEY", "")
	redis := miniredis.RunT(t)
	t.Setenv("REDIS_URL", "redis://"+redis.Addr())
	pool, err := pgxpool.New(context.Background(), "postgres://localhost/unused")
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	provider := &bootstrapProvider{}
	rt := orchestrator.NewRuntime(nil, provider, subagent.Config{SubagentDepth: 1})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	catalog := &wikiModelCatalogFixture{}
	recorder, stop, err := wireWikiWithUsageAndModelCatalog(ctx, rt, provider, pool, nil, nil, catalog)
	if err != nil || recorder == nil || stop == nil {
		t.Fatalf("independent flag changed usage wiring: recorder %v, stop present %t, error %v", recorder, stop != nil, err)
	}
	defer stop()
	if len(catalog.checked) != 0 {
		t.Fatalf("independent flag consulted the model catalog: %v", catalog.checked)
	}
	if provider.calls.Load() != 0 {
		t.Fatal("independent flag called the external provider")
	}
}

func TestScenarioBootstrapValidationIgnoresIndependentOriginalSourcesFlag(t *testing.T) {
	cases := []struct {
		name      string
		wiki      string
		originals string
		wantError bool
	}{
		{name: "wiki unset with flag on", wiki: "", originals: "true"},
		{name: "wiki off with flag on", wiki: "false", originals: "true"},
		{name: "wiki on with flag on", wiki: "true", originals: "true", wantError: true},
		{name: "wiki on with flag off", wiki: "true", originals: "false", wantError: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			environment := map[string]string{"WIKI_ENABLED": tc.wiki, "WIKI_ORIGINAL_SOURCES_ENABLED": tc.originals}
			err := validateScenarioEnvironment(func(key string) string { return environment[key] })
			if (err != nil) != tc.wantError {
				t.Fatalf("error = %v, want error %v", err, tc.wantError)
			}
		})
	}
}
