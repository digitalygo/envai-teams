package gateway

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/digitalygo/envai-api/apps/execution-plane/internal/imagegen"
	"github.com/go-chi/chi/v5"
)

const imageWebhookMaxBodyBytes int64 = 256 << 10

func imageWebhookHandler(svc *imagegen.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		token := chi.URLParam(r, "token")
		if token == "" {
			writeError(w, http.StatusBadRequest, "invalid_request", "token is required")
			return
		}

		body := r.Body
		if body == nil {
			body = http.NoBody
		}
		r.Body = http.MaxBytesReader(w, body, imageWebhookMaxBodyBytes)
		var payload struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		}
		decoder := json.NewDecoder(r.Body)
		if err := decoder.Decode(&payload); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
			return
		}
		var extra any
		if err := decoder.Decode(&extra); err != io.EOF {
			writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
			return
		}

		if err := svc.Notify(token, payload.ID, payload.Status); err != nil {
			switch {
			case errors.Is(err, imagegen.ErrUnknownToken):
				writeError(w, http.StatusNotFound, "not_found", "unknown token")
			case errors.Is(err, imagegen.ErrIDMismatch):
				writeError(w, http.StatusConflict, "conflict", "generation id mismatch")
			default:
				writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
			}
			return
		}

		w.WriteHeader(http.StatusNoContent)
	}
}
