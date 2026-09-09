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

	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/gateway"
)

func main() {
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

	go func() {
		<-ctx.Done()
		// Mark every active turn as interrupted BEFORE HTTP acceptance
		// stops, so reconnecting clients see a terminal turn.failed
		// {code: "interrupted"} and no turn is left running half-way.
		mgr.InterruptActiveTurns()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			log.Printf("graceful shutdown: %v", err)
		}
		// Flush the pending event trace records and stop the trace flusher.
		mgr.Close()
	}()

	log.Printf("envai gateway listening on %s", addr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("listen: %v", err)
	}
	log.Printf("envai gateway stopped")
}
