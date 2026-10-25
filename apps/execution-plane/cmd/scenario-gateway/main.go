package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/gateway"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/scenario"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/scenariohttp"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := start(ctx); err != nil {
		log.Fatal(err)
	}
}

func start(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	for _, name := range []string{"DATABASE_URL", "EXECUTION_SIGNING_KEK", "REDIS_URL"} {
		secret, err := readSecret(name)
		if err != nil {
			return err
		}
		if secret != "" {
			if err := os.Setenv(name, secret); err != nil {
				return fmt.Errorf("cannot configure %s", name)
			}
		}
	}
	token, err := readSecret("SCENARIO_ADMIN_TOKEN")
	if err != nil {
		return err
	}
	engine := scenario.NewEngine()
	if _, err := scenariohttp.New(engine, token, nil); err != nil {
		return err
	}
	apiListener, err := net.Listen("tcp", address("GATEWAY_ADDR", "127.0.0.1:8081"))
	if err != nil {
		return fmt.Errorf("scenario API listener: %w", err)
	}
	defer func() { _ = apiListener.Close() }()
	adminListener, err := net.Listen("tcp", address("SCENARIO_ADMIN_ADDR", "127.0.0.1:8082"))
	if err != nil {
		return fmt.Errorf("scenario controller listener: %w", err)
	}
	defer func() { _ = adminListener.Close() }()
	handler, manager, err := gateway.NewScenarioRouter(ctx, engine)
	if err != nil {
		return errors.New("scenario gateway initialization failed; verify the isolated database, Redis and disabled external integrations")
	}
	controller, err := scenariohttp.New(engine, token, func(chatID string) bool {
		chat, exists := manager.Get(chatID)
		return exists && chat.TurnInProgress()
	})
	if err != nil {
		cancel()
		manager.Close()
		return err
	}
	apiServer := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: time.Minute}
	adminServer := &http.Server{Handler: controller, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: time.Minute, MaxHeaderBytes: 16 << 10}
	log.Printf("scenario API listening on %s; isolated controller on %s", apiListener.Addr(), adminListener.Addr())
	return serve(ctx, apiServer, apiListener, adminServer, adminListener, func() {
		cancel()
		manager.BeginDrain()
		manager.InterruptActiveTurns()
		manager.CloseStreams()
	}, manager.Close)
}

func serve(ctx context.Context, api *http.Server, apiListener net.Listener, admin *http.Server, adminListener net.Listener, drain, closeManager func()) error {
	results := make(chan error, 2)
	go func() { results <- api.Serve(apiListener) }()
	go func() { results <- admin.Serve(adminListener) }()
	var serveErr error
	remaining := 2
	select {
	case <-ctx.Done():
	case serveErr = <-results:
		remaining--
	}
	drain()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	apiErr := api.Shutdown(shutdownCtx)
	adminErr := admin.Shutdown(shutdownCtx)
	if apiErr != nil {
		_ = api.Close()
	}
	if adminErr != nil {
		_ = admin.Close()
	}
	for i := 0; i < remaining; i++ {
		if err := <-results; err != nil && !errors.Is(err, http.ErrServerClosed) {
			serveErr = errors.Join(serveErr, err)
		}
	}
	closeManager()
	if errors.Is(serveErr, http.ErrServerClosed) {
		serveErr = nil
	}
	return errors.Join(serveErr, apiErr, adminErr)
}

func address(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

func readSecret(name string) (string, error) {
	value, path := os.Getenv(name), os.Getenv(name+"_FILE")
	if path == "" {
		return value, nil
	}
	if value != "" {
		return "", fmt.Errorf("configure only one of %s or %s_FILE", name, name)
	}
	file, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("cannot open %s_FILE", name)
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return "", fmt.Errorf("%s_FILE must be a regular file readable only by its owner", name)
	}
	raw, err := io.ReadAll(io.LimitReader(file, 16<<10+1))
	if err != nil || len(raw) > 16<<10 {
		return "", fmt.Errorf("cannot read bounded %s_FILE", name)
	}
	value = strings.TrimSpace(string(raw))
	if value == "" {
		return "", fmt.Errorf("%s_FILE must not be empty", name)
	}
	return value, nil
}
