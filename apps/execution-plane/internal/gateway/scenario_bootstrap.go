package gateway

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/chat"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/fakesystem"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/sprites"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

type MeteredProvider interface {
	orchestrator.Provider
	SetUsageRecorder(usage.Recorder, string)
}

type routerMode uint8

const (
	productionRouter routerMode = iota
	scenarioRouter
)

func NewScenarioRouter(ctx context.Context, provider MeteredProvider) (http.Handler, *chat.Manager, error) {
	if provider == nil {
		return nil, nil, errors.New("scenario gateway requires a metered provider")
	}
	if err := validateScenarioEnvironment(os.Getenv); err != nil {
		return nil, nil, err
	}
	return newRouter(ctx, provider, scenarioRouter)
}

func validateScenarioEnvironment(getenv func(string) string) error {
	for _, key := range []string{"WIKI_ENABLED", "CHAT_ATTACHMENTS_ENABLED"} {
		value := strings.TrimSpace(getenv(key))
		if value != "" && value != "false" {
			return fmt.Errorf("scenario gateway requires %s=false", key)
		}
	}
	for _, key := range []string{
		"OPENROUTER_API_KEY",
		"OPENROUTER_BASE_URL",
		"OPENROUTER_DECISIONS_URL",
		"SPRITES_TOKEN",
		"SPRITES_API_URL",
		"EXA_API_KEY",
		"EXA_API_TOKEN",
		"FAKESYSTEM_API_URL",
		"CHAT_ATTACHMENTS_CONTROL_URL",
		"CHAT_ATTACHMENTS_SERVICE_TOKEN",
	} {
		if getenv(key) != "" {
			return fmt.Errorf("scenario gateway requires %s to be unset", key)
		}
	}
	return nil
}

func configureRouterAdapters(rt *orchestrator.Runtime, cfg *chat.Config, mode routerMode) {
	if mode == scenarioRouter {
		cfg.FSCfg = fakesystem.Config{}
		return
	}
	rt.SetCodeExecutor(sprites.New(sprites.ConfigFromEnv()))
}
