package gateway

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"
)

// NewRouter builds the chi router for the execution plane.
// SSE routes: POST /api/v1/chat/completions, POST /api/v1/completions/native
// WS  route:  WS  /api/v1/completions/native/ws (one per chat_id)
func NewRouter(_ context.Context) (http.Handler, error) {
	r := chi.NewRouter()
	r.Get("/health", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"up"}`))
	})
	// TODO: wire jwks validation, sse, ws (see docs/envai-aaas-infra.md §5, §8)
	r.Post("/api/v1/chat/completions", notImplemented)
	r.Post("/api/v1/completions/native", notImplemented)
	r.Get("/api/v1/completions/native/ws", notImplemented)
	return r, nil
}

func notImplemented(w http.ResponseWriter, _ *http.Request) {
	http.Error(w, `{"error":{"type":"not_implemented","message":"execution plane not yet implemented"}}`, http.StatusNotImplemented)
}
