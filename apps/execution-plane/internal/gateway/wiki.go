package gateway

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/completions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/decisions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/fakesystem"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/vfsguard"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/wiki"
	"github.com/jackc/pgx/v5/pgxpool"
)

type wikiConfig struct {
	Enabled               bool
	ControlURL            string
	ServiceToken          string
	FilesystemURL         string
	RetrievalToken        string
	OutboxToken           string
	SupervisorModel       string
	SubagentModel         string
	InboxProposerModels   [3]string
	FallbackSubagentModel string
	RetryPolicy           orchestrator.ManagedRetryPolicy
	DecisionsModel        string
	SummaryModel          string
	SummaryPromptVersion  string
	ProviderAccount       string
	DecisionsURL          string
	OperationLease        time.Duration
	PollInterval          time.Duration
	MaxInputBytes         int
	SummaryMaxInputBytes  int
	QueryThreshold        float64
}

func resolveWikiRoleModel(explicit, legacy string) string {
	if model := strings.TrimSpace(explicit); model != "" {
		return model
	}
	return strings.TrimSpace(legacy)
}

func resolveWikiSetting(explicit, fallback string) string {
	if value := strings.TrimSpace(explicit); value != "" {
		return value
	}
	return fallback
}

func resolveWikiRoleModels(explicit [3]string, fallback string) [3]string {
	for index, model := range explicit {
		explicit[index] = resolveWikiRoleModel(model, fallback)
	}
	return explicit
}

func wikiConfigFromEnv() (wikiConfig, error) {
	legacyModel := os.Getenv("WIKI_MAINTENANCE_MODEL")
	policy, policyErr := orchestrator.ManagedRetryPolicyFromEnv()
	if policyErr != nil {
		return wikiConfig{}, policyErr
	}
	config := wikiConfig{RetryPolicy: policy, FallbackSubagentModel: strings.TrimSpace(os.Getenv("WIKI_FALLBACK_SUBAGENT_MODEL")), Enabled: os.Getenv("WIKI_ENABLED") == "true", ControlURL: os.Getenv("WIKI_CONTROL_PLANE_URL"), ServiceToken: os.Getenv("WIKI_SERVICE_TOKEN"), FilesystemURL: os.Getenv("FAKESYSTEM_API_URL"), RetrievalToken: os.Getenv("FAKESYSTEM_MANAGED_TOKEN"), OutboxToken: os.Getenv("FAKESYSTEM_OUTBOX_TOKEN"), SupervisorModel: resolveWikiRoleModel(os.Getenv("WIKI_SUPERVISOR_MODEL"), legacyModel), SubagentModel: resolveWikiRoleModel(os.Getenv("WIKI_SUBAGENT_MODEL"), legacyModel), DecisionsModel: strings.TrimSpace(os.Getenv("WIKI_DECISIONS_MODEL")), SummaryModel: resolveWikiSetting(os.Getenv("WIKI_SUMMARY_MODEL"), wiki.DefaultSummaryModel), SummaryPromptVersion: resolveWikiSetting(os.Getenv("WIKI_SUMMARY_PROMPT_VERSION"), wiki.DefaultSummaryPromptVersion), ProviderAccount: os.Getenv("OPENROUTER_ACCOUNT_ID"), DecisionsURL: os.Getenv("OPENROUTER_DECISIONS_URL"), OperationLease: 90 * time.Second, PollInterval: time.Second, MaxInputBytes: 8 << 20, SummaryMaxInputBytes: 4 << 20, QueryThreshold: 0.5}
	config.InboxProposerModels = resolveWikiRoleModels([3]string{
		os.Getenv("WIKI_INBOX_PROPOSER_1_MODEL"),
		os.Getenv("WIKI_INBOX_PROPOSER_2_MODEL"),
		os.Getenv("WIKI_INBOX_PROPOSER_3_MODEL"),
	}, config.SubagentModel)
	if config.DecisionsModel == "" {
		config.DecisionsModel = decisions.Model
	}
	if config.ProviderAccount == "" {
		config.ProviderAccount = "default"
	}
	if config.SummaryModel != wiki.DefaultSummaryModel {
		return config, errors.New("invalid wiki summary model")
	}
	if strings.TrimSpace(config.SummaryPromptVersion) == "" || len(config.SummaryPromptVersion) > 64 {
		return config, errors.New("invalid wiki summary prompt version")
	}
	if !config.Enabled {
		return config, nil
	}
	if config.ControlURL == "" || config.ServiceToken == "" || config.FilesystemURL == "" || config.RetrievalToken == "" || config.OutboxToken == "" || config.SupervisorModel == "" || config.SubagentModel == "" || os.Getenv("OPENROUTER_API_KEY") == "" {
		return config, errors.New("wiki enabled but required service URLs, scoped service tokens, role models or provider key are not configured")
	}
	for _, model := range config.InboxProposerModels {
		if model == "" {
			return config, errors.New("wiki enabled but inbox proposer models are not configured")
		}
	}
	var err error
	for key, target := range map[string]*time.Duration{"WIKI_OPERATION_LEASE": &config.OperationLease, "WIKI_POLL_INTERVAL": &config.PollInterval} {
		if value := os.Getenv(key); value != "" {
			*target, err = time.ParseDuration(value)
			if err != nil || *target <= 0 {
				return config, errors.New("invalid wiki duration setting")
			}
		}
	}
	if config.OperationLease < 6*time.Second {
		return config, errors.New("wiki operation lease must be at least six seconds")
	}
	if value := os.Getenv("WIKI_DECISIONS_MAX_INPUT_BYTES"); value != "" {
		config.MaxInputBytes, err = strconv.Atoi(value)
		if err != nil || config.MaxInputBytes <= 0 {
			return config, errors.New("invalid wiki input limit")
		}
	}
	if value := os.Getenv("WIKI_SUMMARY_MAX_INPUT_BYTES"); value != "" {
		config.SummaryMaxInputBytes, err = strconv.Atoi(value)
		if err != nil || config.SummaryMaxInputBytes <= 0 || config.SummaryMaxInputBytes > 64<<20 {
			return config, errors.New("invalid wiki summary input limit")
		}
	}
	if len(config.SummaryModel) > 255 || len(config.SummaryPromptVersion) > 64 {
		return config, errors.New("invalid wiki summary model or prompt version")
	}
	if value := os.Getenv("WIKI_QUERY_THRESHOLD"); value != "" {
		config.QueryThreshold, err = strconv.ParseFloat(value, 64)
		if err != nil || math.IsNaN(config.QueryThreshold) || math.IsInf(config.QueryThreshold, 0) || config.QueryThreshold < 0 || config.QueryThreshold > 1 {
			return config, errors.New("invalid wiki query threshold")
		}
	}
	return config, nil
}

type wikiChatModelCatalog interface {
	ModelChatCapable(context.Context, string) (bool, error)
}

func wireWiki(ctx context.Context, rt *orchestrator.Runtime, provider MeteredProvider, pool *pgxpool.Pool, contentGuard vfsguard.Locker, billing *billingLedger) (func(), error) {
	_, stop, err := wireWikiWithUsage(ctx, rt, provider, pool, contentGuard, billing)
	return stop, err
}

func wireWikiWithModelCatalog(ctx context.Context, rt *orchestrator.Runtime, provider MeteredProvider, pool *pgxpool.Pool, contentGuard vfsguard.Locker, billing *billingLedger, modelCatalog wikiChatModelCatalog) (func(), error) {
	_, stop, err := wireWikiWithUsageAndModelCatalog(ctx, rt, provider, pool, contentGuard, billing, modelCatalog)
	return stop, err
}

func wireWikiWithUsage(ctx context.Context, rt *orchestrator.Runtime, provider MeteredProvider, pool *pgxpool.Pool, contentGuard vfsguard.Locker, billing *billingLedger) (*usage.DurableRecorder, func(), error) {
	return wireWikiWithUsageAndModelCatalog(ctx, rt, provider, pool, contentGuard, billing, orchestrator.NewStore(pool))
}

func wireWikiWithUsageAndModelCatalog(ctx context.Context, rt *orchestrator.Runtime, provider MeteredProvider, pool *pgxpool.Pool, contentGuard vfsguard.Locker, billing *billingLedger, modelCatalog wikiChatModelCatalog) (*usage.DurableRecorder, func(), error) {
	config, err := wikiConfigFromEnv()
	if err != nil {
		return nil, nil, err
	}
	recorder, stopRecovery, err := wireUsage(ctx, rt, provider, pool, config.ProviderAccount, billing)
	if err != nil {
		return nil, nil, err
	}
	if !config.Enabled {
		return recorder, stopRecovery, nil
	}
	if contentGuard == nil {
		stopRecovery()
		return nil, nil, errors.New("wiki enabled without a workspace content guard")
	}
	if err := validateWikiChatModels(ctx, config, modelCatalog); err != nil {
		stopRecovery()
		return nil, nil, err
	}
	classifier := &wiki.Classifier{Provider: privacyDecisionProvider{provider: newDecisionsClient(config, recorder, billing)}, MaxInputBytes: config.MaxInputBytes}
	service := &wiki.Service{Domain: wiki.NewDomainClient(config.ControlURL, config.ServiceToken), Guard: contentGuard, Classifier: classifier, QueryThreshold: config.QueryThreshold}
	service.Filesystem = func(actor wiki.Actor) (wiki.ManagedFS, error) {
		token := config.RetrievalToken
		if actor.Role() == "outbox" {
			token = config.OutboxToken
		}
		return fakesystem.NewManagedClient(actor.WorkspaceID, config.FilesystemURL, token, &http.Client{Timeout: 30 * time.Second})
	}
	rt.SetWiki(service)
	queue := &wiki.Queue{DB: pool, Lease: config.OperationLease}
	summarizer := &orchestrator.SummaryRunner{Provider: provider, MaxInputBytes: config.SummaryMaxInputBytes}
	worker := &wiki.Worker{Queue: queue, Service: service, Runner: &orchestrator.ManagedRunner{Provider: provider, Wiki: service, SupervisorModel: config.SupervisorModel, SubagentModel: config.SubagentModel, InboxProposerModels: config.InboxProposerModels, FallbackSubagentModel: config.FallbackSubagentModel, Queue: queue, RetryPolicy: config.RetryPolicy}, Summarizer: summarizer, SummaryModel: config.SummaryModel, SummaryPromptVersion: config.SummaryPromptVersion, PollInterval: config.PollInterval, OnError: func(err error) { log.Printf("wiki worker: %s", wiki.ErrorCode(err)) }}
	workerCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); worker.Run(workerCtx) }()
	return recorder, func() {
		defer stopRecovery()
		cancel()
		select {
		case <-done:
		case <-time.After(15 * time.Second):
			log.Printf("wiki worker shutdown pending; durable claim will expire")
		}
	}, nil
}

func wireUsage(ctx context.Context, rt *orchestrator.Runtime, provider MeteredProvider, pool *pgxpool.Pool, providerAccount string, billing *billingLedger) (*usage.DurableRecorder, func(), error) {
	redisClient, err := auth.NewRedisClient(auth.ConfigFromEnv())
	if err != nil {
		return nil, nil, err
	}
	options := *redisClient.Options()
	options.Dialer = nil
	_ = redisClient.Close()
	spool, err := usage.NewSpool(&options, os.Getenv("EXECUTION_USAGE_REDIS_PREFIX"))
	if err != nil {
		return nil, nil, err
	}
	recorder := usage.NewDurableRecorder(pool, spool)
	journal := &completions.Journal{DB: pool, Spool: spool}
	rt.SetJournal(journal)
	rt.SetMetering(recorder, billing, providerAccount)
	recoveryCtx, recoveryCancel := context.WithCancel(ctx)
	recoveryDone := make(chan struct{})
	go func() {
		defer close(recoveryDone)
		recorder.Run(recoveryCtx, func(err error) { log.Printf("usage recovery pending") })
	}()
	journalDone := make(chan struct{})
	go func() {
		defer close(journalDone)
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		lastBacklog := time.Time{}
		for {
			runCtx, cancel := context.WithTimeout(recoveryCtx, 10*time.Second)
			err := journal.Recover(runCtx)
			cancel()
			if err != nil {
				log.Printf("turn recovery pending")
			}
			if time.Since(lastBacklog) >= 30*time.Second {
				lastBacklog = time.Now()
				backlogCtx, backlogCancel := context.WithTimeout(recoveryCtx, time.Second)
				backlog, backlogErr := spool.Backlog(backlogCtx)
				backlogCancel()
				if backlogErr != nil {
					log.Printf("execution spool backlog unavailable")
				} else {
					log.Printf("execution spool backlog invocations=%d turns=%d quarantined=%d", backlog.Invocations, backlog.Turns, backlog.Quarantined)
				}
			}
			select {
			case <-recoveryCtx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	stopRecovery := func() { recoveryCancel(); <-recoveryDone; <-journalDone; spool.Close() }
	provider.SetUsageRecorder(recorder, providerAccount)
	rt.SetUsageReporter(recorder)
	return recorder, stopRecovery, nil
}

func validateWikiChatModels(ctx context.Context, config wikiConfig, modelCatalog wikiChatModelCatalog) error {
	if modelCatalog == nil {
		return errors.New("wiki chat model capability catalog is not configured")
	}
	models := []string{config.SupervisorModel, config.SubagentModel, config.FallbackSubagentModel, config.SummaryModel}
	models = append(models, config.InboxProposerModels[:]...)
	checked := make(map[string]struct{}, len(models))
	for _, model := range models {
		if model == "" {
			continue
		}
		if _, exists := checked[model]; exists {
			continue
		}
		checked[model] = struct{}{}
		capable, err := modelCatalog.ModelChatCapable(ctx, model)
		if err != nil {
			return errors.New("wiki has no chat provider because model capability could not be verified")
		}
		if !capable {
			return fmt.Errorf("wiki has no chat provider for configured model %q", model)
		}
	}
	return nil
}

func newDecisionsClient(config wikiConfig, recorder usage.Recorder, billing *billingLedger) *decisions.Client {
	client := decisions.NewClient(os.Getenv("OPENROUTER_API_KEY"), config.DecisionsURL, config.ProviderAccount, config.DecisionsModel, recorder)
	client.Billing = billing
	return client
}
