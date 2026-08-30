package gateway

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
)

func TestImageWebhookHandlerMapsUnknownToken(t *testing.T) {
	r := chi.NewRouter()
	r.Post("/api/v1/webhooks/image-generations/{token}", imageWebhookHandler(nil))

	req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/image-generations/unknown", strings.NewReader(`{"id":"igr_1","status":"succeeded"}`))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404; body %s", rec.Code, rec.Body.String())
	}
	var payload struct {
		Error struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if payload.Error.Type != "not_found" || payload.Error.Message != "unknown token" {
		t.Errorf("error = (%q, %q), want (not_found, unknown token)", payload.Error.Type, payload.Error.Message)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", got)
	}
}

func TestImageWebhookHandlerRejectsMissingToken(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/image-generations/", strings.NewReader(`{}`))
	rec := httptest.NewRecorder()
	imageWebhookHandler(nil).ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body %s", rec.Code, rec.Body.String())
	}
}

func TestImageWebhookHandlerRejectsInvalidBody(t *testing.T) {
	tests := []struct {
		name string
		path string
		body string
	}{
		{name: "malformed json", path: "/api/v1/webhooks/image-generations/token", body: `{`},
		{name: "too large", path: "/api/v1/webhooks/image-generations/token", body: strings.Repeat("x", int(imageWebhookMaxBodyBytes)+1)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := chi.NewRouter()
			r.Post("/api/v1/webhooks/image-generations/{token}", imageWebhookHandler(nil))
			req := httptest.NewRequest(http.MethodPost, tt.path, strings.NewReader(tt.body))
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)

			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400; body %s", rec.Code, rec.Body.String())
			}
		})
	}
}
