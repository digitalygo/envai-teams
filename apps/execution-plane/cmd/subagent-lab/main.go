// Command subagent-lab runs the isolated Envai AaaS live subagent lab: a local
// HTTP server under /lab/v1 backed by a real on-disk SQLite store and real
// OpenRouter calls. It is a spike, deliberately separate from the production
// /api/v1 gateway. The OpenRouter API key is read only from OPENROUTER_API_KEY
// and never logged.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab"
	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/config"
)

func main() {
	if err := run(); err != nil {
		log.Printf("subagent-lab: %v", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.LoadFromEnv()
	if err != nil {
		return fmt.Errorf("configuration error: %w", err)
	}
	l, err := lab.New(cfg)
	if err != nil {
		return err
	}

	// Local bind default: loopback only. Override with LAB_BIND_ADDR for remote.
	addr := os.Getenv("LAB_BIND_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8090"
	}
	srv := newLabServer(addr, l.Handler())

	signalCtx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()
	serveErr := make(chan error, 1)
	go func() {
		log.Printf("subagent-lab listening on %s (model=%q)", addr, cfg.OpenRouterModel)
		err := srv.ListenAndServe()
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		serveErr <- err
	}()

	var listenErr error
	select {
	case <-signalCtx.Done():
	case listenErr = <-serveErr:
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	shutdownErr := shutdownLabServer(shutdownCtx, srv, l)
	if listenErr != nil || shutdownErr != nil {
		return errors.Join(listenErr, shutdownErr)
	}
	log.Println("subagent-lab stopped")
	return nil
}

func newLabServer(addr string, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
}

type labCloser interface {
	Close() error
}

// shutdownLabServer first stops and joins HTTP handlers, then closes the Lab so
// no handler can race SQLite shutdown. A graceful-shutdown timeout also forces
// listener/connection closure, and every shutdown error is returned to main so
// the command exits nonzero instead of claiming a clean stop.
func shutdownLabServer(ctx context.Context, srv *http.Server, l labCloser) error {
	serverErr := srv.Shutdown(ctx)
	if serverErr != nil {
		serverErr = errors.Join(serverErr, srv.Close())
	}
	return errors.Join(serverErr, l.Close())
}
