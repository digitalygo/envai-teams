package gateway

import (
	"context"
	"errors"
	"log"
	"math"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/completions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/decisions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/fakesystem"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/wiki"
	"github.com/jackc/pgx/v5/pgxpool"
)

type wikiConfig struct {
	Enabled         bool
	ControlURL      string
	ServiceToken    string
	FilesystemURL   string
	RetrievalToken  string
	OutboxToken     string
	Model           string
	ProviderAccount string
	DecisionsURL    string
	OperationLease  time.Duration
	PollInterval    time.Duration
	MaxInputBytes   int
	QueryThreshold  float64
}

func wikiConfigFromEnv() (wikiConfig, error) {
	config := wikiConfig{Enabled: os.Getenv("WIKI_ENABLED") == "true", ControlURL: os.Getenv("WIKI_CONTROL_PLANE_URL"), ServiceToken: os.Getenv("WIKI_SERVICE_TOKEN"), FilesystemURL: os.Getenv("FAKESYSTEM_API_URL"), RetrievalToken: os.Getenv("FAKESYSTEM_MANAGED_TOKEN"), OutboxToken: os.Getenv("FAKESYSTEM_OUTBOX_TOKEN"), Model: os.Getenv("WIKI_MAINTENANCE_MODEL"), ProviderAccount: os.Getenv("OPENROUTER_ACCOUNT_ID"), DecisionsURL: os.Getenv("OPENROUTER_DECISIONS_URL"), OperationLease: 90 * time.Second, PollInterval: time.Second, MaxInputBytes: 8 << 20, QueryThreshold: 0.5}
	if config.ProviderAccount == "" {
		config.ProviderAccount = "default"
	}
	if !config.Enabled {
		return config, nil
	}
	if config.ControlURL == "" || config.ServiceToken == "" || config.FilesystemURL == "" || config.RetrievalToken == "" || config.OutboxToken == "" || config.Model == "" || os.Getenv("OPENROUTER_API_KEY") == "" {
		return config, errors.New("wiki enabled but required service URLs, scoped service tokens, model or provider key are not configured")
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
	if value := os.Getenv("WIKI_QUERY_THRESHOLD"); value != "" {
		config.QueryThreshold, err = strconv.ParseFloat(value, 64)
		if err != nil || math.IsNaN(config.QueryThreshold) || math.IsInf(config.QueryThreshold, 0) || config.QueryThreshold < 0 || config.QueryThreshold > 1 {
			return config, errors.New("invalid wiki query threshold")
		}
	}
	return config, nil
}

func wireWiki(ctx context.Context, rt *orchestrator.Runtime, provider *orchestrator.OpenRouterClient, pool *pgxpool.Pool) (func(), error) {
	config, err := wikiConfigFromEnv()
	if err != nil {
		return nil, err
	}
	spool, err := usage.NewSpool(os.Getenv("EXECUTION_USAGE_SPOOL_DIR"))
	if err != nil {
		return nil, err
	}
	recorder := usage.NewDurableRecorder(pool, spool)
	journal := &completions.Journal{DB: pool, Spool: spool}
	rt.SetJournal(journal)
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
		for {
			runCtx, cancel := context.WithTimeout(recoveryCtx, 10*time.Second)
			err := journal.Recover(runCtx)
			cancel()
			if err != nil {
				log.Printf("turn recovery pending")
			}
			select {
			case <-recoveryCtx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	stopRecovery := func() { recoveryCancel(); <-recoveryDone; <-journalDone; spool.Close() }
	provider.SetUsageRecorder(recorder, config.ProviderAccount)
	rt.SetUsageReporter(recorder)
	if !config.Enabled {
		return stopRecovery, nil
	}
	classifier := &wiki.Classifier{Provider: decisions.NewClient(os.Getenv("OPENROUTER_API_KEY"), config.DecisionsURL, config.ProviderAccount, recorder), MaxInputBytes: config.MaxInputBytes}
	service := &wiki.Service{Domain: wiki.NewDomainClient(config.ControlURL, config.ServiceToken), Classifier: classifier, QueryThreshold: config.QueryThreshold}
	service.Filesystem = func(actor wiki.Actor) (wiki.ManagedFS, error) {
		token := config.RetrievalToken
		if actor.Role() == "outbox" {
			token = config.OutboxToken
		}
		return fakesystem.NewManagedClient(actor.WorkspaceID, config.FilesystemURL, token, &http.Client{Timeout: 30 * time.Second})
	}
	rt.SetWiki(service)
	worker := &wiki.Worker{Queue: &wiki.Queue{DB: pool, Lease: config.OperationLease}, Service: service, Runner: &orchestrator.ManagedRunner{Provider: provider, Wiki: service, Model: config.Model}, PollInterval: config.PollInterval, OnError: func(err error) { log.Printf("wiki worker: %s", wiki.ErrorCode(err)) }}
	workerCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); worker.Run(workerCtx) }()
	return func() {
		defer stopRecovery()
		cancel()
		select {
		case <-done:
		case <-time.After(15 * time.Second):
			log.Printf("wiki worker shutdown pending; durable claim will expire")
		}
	}, nil
}
