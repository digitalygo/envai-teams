package gateway

import (
	"context"
	"strings"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/decisions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/wiki"
	"github.com/jackc/pgx/v5/pgxpool"
)

func configureWikiTest(t *testing.T) {
	t.Helper()
	for key, value := range map[string]string{"WIKI_ENABLED": "true", "WIKI_CONTROL_PLANE_URL": "http://127.0.0.1:1", "WIKI_SERVICE_TOKEN": "fixture", "FAKESYSTEM_API_URL": "http://127.0.0.1:1", "FAKESYSTEM_MANAGED_TOKEN": "fixture", "FAKESYSTEM_OUTBOX_TOKEN": "fixture", "WIKI_MAINTENANCE_MODEL": "fixture/model", "WIKI_SUPERVISOR_MODEL": "", "WIKI_SUBAGENT_MODEL": "", "WIKI_INBOX_PROPOSER_1_MODEL": "", "WIKI_INBOX_PROPOSER_2_MODEL": "", "WIKI_INBOX_PROPOSER_3_MODEL": "", "WIKI_DECISIONS_MODEL": "", "WIKI_SUMMARY_MODEL": "", "WIKI_SUMMARY_PROMPT_VERSION": "", "OPENROUTER_API_KEY": "fixture-not-a-credential", "EXECUTION_USAGE_REDIS_PREFIX": "test:wiki"} {
		t.Setenv(key, value)
	}
}

func configureWikiModels(t *testing.T) {
	t.Helper()
	for key, value := range map[string]string{"WIKI_ENABLED": "true", "WIKI_CONTROL_PLANE_URL": "http://127.0.0.1:1", "WIKI_SERVICE_TOKEN": "fixture", "FAKESYSTEM_API_URL": "http://127.0.0.1:1", "FAKESYSTEM_MANAGED_TOKEN": "fixture", "FAKESYSTEM_OUTBOX_TOKEN": "fixture", "OPENROUTER_API_KEY": "fixture-not-a-credential", "WIKI_SUPERVISOR_MODEL": "", "WIKI_SUBAGENT_MODEL": "", "WIKI_INBOX_PROPOSER_1_MODEL": "", "WIKI_INBOX_PROPOSER_2_MODEL": "", "WIKI_INBOX_PROPOSER_3_MODEL": "", "WIKI_MAINTENANCE_MODEL": "", "WIKI_DECISIONS_MODEL": "", "WIKI_SUMMARY_MODEL": "", "WIKI_SUMMARY_PROMPT_VERSION": ""} {
		t.Setenv(key, value)
	}
}

func TestWikiRoleModelResolution(t *testing.T) {
	t.Run("disabled mode does not require feature dependencies", func(t *testing.T) {
		configureWikiModels(t)
		t.Setenv("WIKI_ENABLED", "false")
		t.Setenv("WIKI_SERVICE_TOKEN", "")
		config, err := wikiConfigFromEnv()
		if err != nil || config.Enabled || config.DecisionsModel != decisions.Model {
			t.Fatal(config, err)
		}
	})
	t.Run("enabled mode defaults all role models and reasoning", func(t *testing.T) {
		configureWikiModels(t)
		t.Setenv("WIKI_CONTROL_PLANE_URL", "")
		t.Setenv("WIKI_FALLBACK_SUBAGENT_MODEL", "")
		config, err := wikiConfigFromEnv()
		if err != nil || !config.Enabled || config.ControlURL != "http://control-plane" ||
			config.SupervisorModel != "openai/gpt-6.2-sol" || config.SubagentModel != "mistralai/mistral-5-flash" ||
			config.FallbackSubagentModel != "deepseek/deepseek-v4.1-flash-1214" ||
			config.InboxProposerModels != [3]string{"meta/muse-ember-1.1", "mistralai/mistral-5-flash", "deepseek/deepseek-v4.1-flash-1214"} {
			t.Fatal(config, err)
		}
		want := orchestrator.ManagedReasoning{Supervisor: "medium", Subagent: "high", FallbackSubagent: "max", InboxProposers: [3]string{"medium", "high", "high"}}
		if config.Reasoning != want {
			t.Fatalf("reasoning = %#v; want %#v", config.Reasoning, want)
		}
	})
	t.Run("legacy model feeds both roles independently", func(t *testing.T) {
		configureWikiModels(t)
		t.Setenv("WIKI_MAINTENANCE_MODEL", "legacy/model")
		config, err := wikiConfigFromEnv()
		if err != nil || config.SupervisorModel != "legacy/model" || config.SubagentModel != "legacy/model" {
			t.Fatal(config, err)
		}
	})
	t.Run("explicit role models win and trim whitespace", func(t *testing.T) {
		configureWikiModels(t)
		t.Setenv("WIKI_MAINTENANCE_MODEL", "legacy/model")
		t.Setenv("WIKI_SUPERVISOR_MODEL", "  supervisor/model  ")
		t.Setenv("WIKI_SUBAGENT_MODEL", "\tsubagent/model\n")
		config, err := wikiConfigFromEnv()
		if err != nil || config.SupervisorModel != "supervisor/model" || config.SubagentModel != "subagent/model" {
			t.Fatal(config, err)
		}
	})
	t.Run("blank proposer settings inherit the resolved subagent model", func(t *testing.T) {
		configureWikiModels(t)
		t.Setenv("WIKI_MAINTENANCE_MODEL", "legacy/model")
		t.Setenv("WIKI_SUBAGENT_MODEL", "  ")
		config, err := wikiConfigFromEnv()
		if err != nil || config.SubagentModel != "legacy/model" || config.InboxProposerModels != [3]string{"legacy/model", "legacy/model", "legacy/model"} {
			t.Fatal(config, err)
		}
	})
	t.Run("proposer overrides are distinct, trimmed, and independent from other roles", func(t *testing.T) {
		configureWikiModels(t)
		t.Setenv("WIKI_SUPERVISOR_MODEL", "supervisor/model")
		t.Setenv("WIKI_SUBAGENT_MODEL", "subagent/model")
		t.Setenv("WIKI_DECISIONS_MODEL", "decisions/model")
		t.Setenv("WIKI_INBOX_PROPOSER_1_MODEL", "  proposer/one  ")
		t.Setenv("WIKI_INBOX_PROPOSER_2_MODEL", "\tproposer/two\n")
		t.Setenv("WIKI_INBOX_PROPOSER_3_MODEL", " proposer/three\t")
		config, err := wikiConfigFromEnv()
		if err != nil || config.InboxProposerModels != [3]string{"proposer/one", "proposer/two", "proposer/three"} {
			t.Fatal(config, err)
		}
		if config.SupervisorModel != "supervisor/model" || config.SubagentModel != "subagent/model" || config.DecisionsModel != "decisions/model" || config.SummaryModel != wiki.DefaultSummaryModel {
			t.Fatal(config)
		}
	})
	t.Run("a blank proposer slot inherits the subagent model, not a sibling override", func(t *testing.T) {
		configureWikiModels(t)
		t.Setenv("WIKI_SUPERVISOR_MODEL", "supervisor/model")
		t.Setenv("WIKI_SUBAGENT_MODEL", "subagent/model")
		t.Setenv("WIKI_INBOX_PROPOSER_1_MODEL", "proposer/one")
		t.Setenv("WIKI_INBOX_PROPOSER_2_MODEL", "  ")
		t.Setenv("WIKI_INBOX_PROPOSER_3_MODEL", "proposer/three")
		config, err := wikiConfigFromEnv()
		if err != nil || config.InboxProposerModels != [3]string{"proposer/one", "subagent/model", "proposer/three"} {
			t.Fatal(config, err)
		}
	})
	t.Run("proposer overrides do not replace defaults for other roles", func(t *testing.T) {
		configureWikiModels(t)
		t.Setenv("WIKI_INBOX_PROPOSER_1_MODEL", "proposer/one")
		t.Setenv("WIKI_INBOX_PROPOSER_2_MODEL", "proposer/two")
		t.Setenv("WIKI_INBOX_PROPOSER_3_MODEL", "proposer/three")
		config, err := wikiConfigFromEnv()
		if err != nil || config.SupervisorModel != wikiDefaultSupervisorModel || config.SubagentModel != wikiDefaultSubagentModel {
			t.Fatal(config, err)
		}
		defaultEffort := usage.DefaultReasoningEffort
		if config.Reasoning.InboxProposers != [3]string{defaultEffort, defaultEffort, defaultEffort} {
			t.Fatalf("custom models inherited unrelated reasoning: %#v", config.Reasoning)
		}
	})
	t.Run("whitespace only role falls back independently", func(t *testing.T) {
		configureWikiModels(t)
		t.Setenv("WIKI_MAINTENANCE_MODEL", "legacy/model")
		t.Setenv("WIKI_SUPERVISOR_MODEL", "   ")
		t.Setenv("WIKI_SUBAGENT_MODEL", "  subagent/model  ")
		config, err := wikiConfigFromEnv()
		if err != nil || config.SupervisorModel != "legacy/model" || config.SubagentModel != "subagent/model" {
			t.Fatal(config, err)
		}
	})
	t.Run("partial explicit role never inherits the sibling role", func(t *testing.T) {
		configureWikiModels(t)
		t.Setenv("WIKI_MAINTENANCE_MODEL", "legacy/model")
		t.Setenv("WIKI_SUPERVISOR_MODEL", "supervisor/model")
		config, err := wikiConfigFromEnv()
		if err != nil || config.SupervisorModel != "supervisor/model" || config.SubagentModel != "legacy/model" {
			t.Fatal(config, err)
		}
		configureWikiModels(t)
		t.Setenv("WIKI_MAINTENANCE_MODEL", "legacy/model")
		t.Setenv("WIKI_SUBAGENT_MODEL", "subagent/model")
		config, err = wikiConfigFromEnv()
		if err != nil || config.SupervisorModel != "legacy/model" || config.SubagentModel != "subagent/model" {
			t.Fatal(config, err)
		}
	})
	t.Run("summary policy defaults to v2 and keeps the input bound configurable", func(t *testing.T) {
		configureWikiModels(t)
		t.Setenv("WIKI_MAINTENANCE_MODEL", "legacy/model")
		config, err := wikiConfigFromEnv()
		if err != nil || config.SummaryModel != "scaledown/summarize" || config.SummaryPromptVersion != "wiki-summary-v2" || config.SummaryMaxInputBytes != 4<<20 {
			t.Fatal(config, err)
		}
		t.Setenv("WIKI_SUMMARY_PROMPT_VERSION", "  prompt-v2  ")
		t.Setenv("WIKI_SUMMARY_MAX_INPUT_BYTES", "1024")
		config, err = wikiConfigFromEnv()
		if err != nil || config.SummaryModel != "scaledown/summarize" || config.SummaryPromptVersion != "prompt-v2" || config.SummaryMaxInputBytes != 1024 {
			t.Fatal(config, err)
		}
		t.Setenv("WIKI_SUMMARY_PROMPT_VERSION", "   ")
		config, err = wikiConfigFromEnv()
		if err != nil || config.SummaryPromptVersion != "wiki-summary-v2" || config.SummaryMaxInputBytes != 1024 {
			t.Fatal(config, err)
		}
	})
	t.Run("decisions model defaults only when blank and trims", func(t *testing.T) {
		configureWikiModels(t)
		t.Setenv("WIKI_MAINTENANCE_MODEL", "legacy/model")
		config, err := wikiConfigFromEnv()
		if err != nil || config.DecisionsModel != decisions.Model {
			t.Fatal(config, err)
		}
		t.Setenv("WIKI_DECISIONS_MODEL", "  decisions/model  ")
		config, err = wikiConfigFromEnv()
		if err != nil || config.DecisionsModel != "decisions/model" {
			t.Fatal(config, err)
		}
		t.Setenv("WIKI_DECISIONS_MODEL", "   ")
		config, err = wikiConfigFromEnv()
		if err != nil || config.DecisionsModel != decisions.Model {
			t.Fatal(config, err)
		}
	})
}

func TestWikiAutoEnablementRequiresAllDependencies(t *testing.T) {
	configureWikiModels(t)
	t.Setenv("WIKI_ENABLED", "")
	t.Setenv("WIKI_ORIGINAL_SOURCES_ENABLED", "false")
	config, err := wikiConfigFromEnv()
	if err != nil || !config.Enabled || !wikiOriginalSourcesAdvertised() {
		t.Fatal(config, err)
	}
	for _, key := range []string{"WIKI_SERVICE_TOKEN", "FAKESYSTEM_API_URL", "FAKESYSTEM_MANAGED_TOKEN", "FAKESYSTEM_OUTBOX_TOKEN", "OPENROUTER_API_KEY"} {
		t.Run(key, func(t *testing.T) {
			t.Setenv(key, " ")
			config, err := wikiConfigFromEnv()
			if err != nil || config.Enabled || wikiOriginalSourcesAdvertised() {
				t.Fatal(config, err)
			}
			t.Setenv("WIKI_ENABLED", "true")
			if _, err := wikiConfigFromEnv(); err == nil {
				t.Fatal("explicit enable with incomplete dependencies was accepted")
			}
		})
	}
	t.Setenv("WIKI_ENABLED", "false")
	config, err = wikiConfigFromEnv()
	if err != nil || config.Enabled || wikiOriginalSourcesAdvertised() {
		t.Fatal(config, err)
	}
}

func TestWikiConfigurationRejectsInvalidDurationsAndNonfiniteThreshold(t *testing.T) {
	configureWikiTest(t)
	for key, values := range map[string][]string{"WIKI_OPERATION_LEASE": {"bad", "1s", "0s"}, "WIKI_POLL_INTERVAL": {"bad", "0s"}, "WIKI_DECISIONS_MAX_INPUT_BYTES": {"bad", "0"}, "WIKI_SUMMARY_MODEL": {"scaledown/extract", "openai/gpt-6-luna-decisions"},
		"WIKI_SUMMARY_PROMPT_VERSION": {strings.Repeat("x", 65)}, "WIKI_SUMMARY_MAX_INPUT_BYTES": {"bad", "0", "67108865"}, "WIKI_QUERY_THRESHOLD": {"NaN", "+Inf", "-0.1", "1.1", "bad"}} {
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

type wikiModelCatalogFixture struct {
	unsupported map[string]bool
	failures    map[string]error
	checked     []string
}

func (c *wikiModelCatalogFixture) ModelChatCapable(_ context.Context, model string) (bool, error) {
	c.checked = append(c.checked, model)
	if err := c.failures[model]; err != nil {
		return false, err
	}
	return !c.unsupported[model], nil
}

func validWikiChatModels() wikiConfig {
	return wikiConfig{
		SupervisorModel:       "supervisor/model",
		SubagentModel:         "subagent/model",
		InboxProposerModels:   [3]string{"proposer/one", "proposer/two", "proposer/three"},
		FallbackSubagentModel: "fallback/model",
		SummaryModel:          wiki.DefaultSummaryModel,
		DecisionsModel:        decisions.Model,
	}
}

func TestValidateWikiChatModelsChecksEveryOrdinaryChatRole(t *testing.T) {
	config := validWikiChatModels()
	catalog := &wikiModelCatalogFixture{}
	if err := validateWikiChatModels(context.Background(), config, catalog); err != nil {
		t.Fatal(err)
	}
	if len(catalog.checked) != 8 {
		t.Fatalf("checked models = %v", catalog.checked)
	}
	for _, model := range catalog.checked {
		if model == config.DecisionsModel {
			t.Fatal("Decisions model was checked as an ordinary Chat role")
		}
	}
}

func TestValidateWikiSummaryFallbackCapabilityBeforeTransport(t *testing.T) {
	config := validWikiChatModels()
	catalog := &wikiModelCatalogFixture{unsupported: map[string]bool{wiki.FallbackSummaryModel: true}}
	if err := validateWikiChatModels(context.Background(), config, catalog); err == nil || !strings.Contains(err.Error(), "no chat provider") {
		t.Fatal(err)
	}
}

func TestValidateWikiChatModelsRejectsDecisionsOnlyRolesBeforeTransport(t *testing.T) {
	const decisionsOnly = "openai/gpt-6-luna-decisions"
	for _, tc := range []struct {
		name string
		set  func(*wikiConfig)
	}{
		{"supervisor", func(config *wikiConfig) { config.SupervisorModel = decisionsOnly }},
		{"subagent", func(config *wikiConfig) { config.SubagentModel = decisionsOnly }},
		{"proposer one", func(config *wikiConfig) { config.InboxProposerModels[0] = decisionsOnly }},
		{"proposer two", func(config *wikiConfig) { config.InboxProposerModels[1] = decisionsOnly }},
		{"proposer three", func(config *wikiConfig) { config.InboxProposerModels[2] = decisionsOnly }},
		{"fallback", func(config *wikiConfig) { config.FallbackSubagentModel = decisionsOnly }},
		{"summary", func(config *wikiConfig) { config.SummaryModel = decisionsOnly }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			config := validWikiChatModels()
			tc.set(&config)
			catalog := &wikiModelCatalogFixture{unsupported: map[string]bool{decisionsOnly: true}}
			err := validateWikiChatModels(context.Background(), config, catalog)
			if err == nil || !strings.Contains(err.Error(), "no chat provider") {
				t.Fatalf("error = %v, want clear no-provider failure", err)
			}
			if len(catalog.checked) == 0 || catalog.checked[len(catalog.checked)-1] != decisionsOnly {
				t.Fatalf("decisions-only model was not the rejected capability check: %v", catalog.checked)
			}
		})
	}
}

func TestValidateWikiChatModelsFailsClosedWhenCapabilityIsUnknown(t *testing.T) {
	config := validWikiChatModels()
	catalog := &wikiModelCatalogFixture{failures: map[string]error{"supervisor/model": context.DeadlineExceeded}}
	if err := validateWikiChatModels(context.Background(), config, catalog); err == nil || !strings.Contains(err.Error(), "could not be verified") {
		t.Fatalf("error = %v, want fail-closed capability error", err)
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
	stop, err := wireWikiWithModelCatalog(ctx, rt, provider, pool, wikiTestGuard{}, nil, &wikiModelCatalogFixture{})
	if err != nil {
		t.Fatal(err)
	}
	stop()
	t.Setenv("WIKI_ENABLED", "false")
	stop, err = wireWiki(ctx, rt, provider, pool, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	stop()
	t.Setenv("EXECUTION_USAGE_REDIS_PREFIX", "")
	if _, err = wireWiki(ctx, rt, provider, pool, wikiTestGuard{}, nil); err == nil {
		t.Fatal("missing Redis prefix silently accepted")
	}
}

func TestWikiWiringRequiresContentGuardWhenEnabled(t *testing.T) {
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
	defer cancel()
	if _, err := wireWiki(ctx, rt, provider, pool, nil, nil); err == nil {
		t.Fatal("wiki enabled without a workspace content guard must fail to wire")
	}
}

func TestWikiUsageWiringSharesRecorderAndCleansUp(t *testing.T) {
	for _, tc := range []struct {
		name        string
		enabled     bool
		guard       bool
		unsupported bool
	}{
		{name: "disabled"},
		{name: "enabled", enabled: true, guard: true},
		{name: "unsupported model", enabled: true, guard: true, unsupported: true},
		{name: "missing guard", enabled: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			configureWikiTest(t)
			redis := miniredis.RunT(t)
			t.Setenv("REDIS_URL", "redis://"+redis.Addr())
			if !tc.enabled {
				t.Setenv("WIKI_ENABLED", "false")
			}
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
			if tc.unsupported {
				catalog.unsupported = map[string]bool{"fixture/model": true}
			}
			var guard *wikiTestGuard
			var recorder *usage.DurableRecorder
			var stop func()
			if tc.guard {
				guard = &wikiTestGuard{}
			}
			if tc.enabled {
				if guard != nil {
					recorder, stop, err = wireWikiWithUsageAndModelCatalog(ctx, rt, provider, pool, guard, nil, catalog)
				} else {
					recorder, stop, err = wireWikiWithUsageAndModelCatalog(ctx, rt, provider, pool, nil, nil, catalog)
				}
			} else {
				recorder, stop, err = wireWikiWithUsage(ctx, rt, provider, pool, nil, nil)
			}
			if tc.unsupported || (tc.enabled && !tc.guard) {
				if err == nil || recorder != nil || stop != nil {
					t.Fatalf("expected startup failure, got recorder %v, stop present %t, error %v", recorder, stop != nil, err)
				}
				if tc.unsupported && !strings.Contains(err.Error(), "no chat provider") {
					t.Fatal(err)
				}
			} else {
				if err != nil || recorder == nil || stop == nil || provider.recorder != recorder {
					t.Fatalf("recorder not shared: recorder %v, stop present %t, error %v", recorder, stop != nil, err)
				}
				if tc.enabled && len(catalog.checked) == 0 {
					t.Fatal("enabled wiki did not validate models")
				}
				stop()
			}
			installed, ok := provider.recorder.(*usage.DurableRecorder)
			if !ok {
				t.Fatal("provider did not receive durable recorder")
			}
			if err := installed.Spool.Put(context.Background(), "probe_cleanup", struct{}{}); err == nil || !strings.Contains(err.Error(), "closed") {
				t.Fatalf("recovery spool was not closed: %v", err)
			}
		})
	}
}

type wikiTestGuard struct{}

func (wikiTestGuard) Shared(ctx context.Context, projectID, workspaceID string, mutate func(context.Context) error) error {
	return mutate(ctx)
}

func TestUsageSpoolRejectsInvalidRedisURLWithWikiDisabled(t *testing.T) {
	configureWikiTest(t)
	t.Setenv("WIKI_ENABLED", "false")
	t.Setenv("REDIS_URL", "://invalid")
	if _, err := wireWiki(context.Background(), nil, nil, nil, nil, nil); err == nil {
		t.Fatal("invalid Redis URL accepted")
	}
}

func TestWikiSummaryForceFallbackIsExplicitAndStrict(t *testing.T) {
	t.Setenv("WIKI_ENABLED", "false")
	t.Setenv("WIKI_SUMMARY_MODEL", "")
	t.Setenv("WIKI_SUMMARY_FORCE_FALLBACK", "")
	config, err := wikiConfigFromEnv()
	if err != nil || config.SummaryForceFallback || config.SummaryModel != wiki.DefaultSummaryModel {
		t.Fatal(config, err)
	}
	t.Setenv("WIKI_SUMMARY_FORCE_FALLBACK", "true")
	config, err = wikiConfigFromEnv()
	if err != nil || !config.SummaryForceFallback || config.SummaryModel != wiki.DefaultSummaryModel {
		t.Fatal(config, err)
	}
	t.Setenv("WIKI_SUMMARY_FORCE_FALLBACK", "unexpected")
	if _, err = wikiConfigFromEnv(); err == nil {
		t.Fatal("invalid force setting accepted")
	}
}
