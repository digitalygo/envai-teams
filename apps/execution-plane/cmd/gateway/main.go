// Package main — Go execution plane gateway for Envai AaaS.
// Routing is in internal/gateway. See docs/envai-aaas-infra.md §4.
package main

import (
	"context"
	"log"
	"net/http"
	"os"

	"github.com/digitalygo/envai-api/apps/execution-plane/internal/gateway"
)

func main() {
	addr := os.Getenv("GATEWAY_ADDR")
	if addr == "" {
		addr = ":8081"
	}
	ctx := context.Background()
	r, err := gateway.NewRouter(ctx)
	if err != nil {
		log.Fatalf("gateway init: %v", err)
	}
	log.Printf("envai gateway listening on %s", addr)
	if err := http.ListenAndServe(addr, r); err != nil {
		log.Fatalf("listen: %v", err)
	}
}
