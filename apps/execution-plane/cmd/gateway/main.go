// Package main — Go execution plane gateway for Envai AaaS.
// Routing is in internal/gateway. See docs/envai-aaas-infra.md §4.
package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/chat"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/gateway"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "check-client-tool-signing" {
		os.Exit(runCheckClientToolSigningCLI(os.Args[2:], os.Stdout, os.Stderr))
	}
	addr := os.Getenv("GATEWAY_ADDR")
	if addr == "" {
		addr = ":8081"
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	r, mgr, err := gateway.NewRouter(ctx)
	if err != nil {
		log.Fatalf("gateway init: %v", err)
	}

	srv := &http.Server{Addr: addr, Handler: r}

	log.Printf("envai gateway listening on %s", addr)
	if err := run(ctx, mgr, srv); err != nil {
		log.Fatalf("listen: %v", err)
	}
	log.Printf("envai gateway stopped")
}

func run(ctx context.Context, mgr *chat.Manager, srv *http.Server) error {
	shutdownDone := make(chan struct{})
	go func() {
		defer close(shutdownDone)
		<-ctx.Done()
		coordinateShutdown(mgr, srv)
	}()

	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	<-shutdownDone
	return nil
}

func coordinateShutdown(mgr *chat.Manager, srv *http.Server) {
	mgr.BeginDrain()
	mgr.InterruptActiveTurns()
	mgr.CloseStreams()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("graceful shutdown: %v", err)
	}
	mgr.Close()
}
