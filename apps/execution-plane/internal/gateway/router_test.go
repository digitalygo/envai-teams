package gateway

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRouterStatusCodes(t *testing.T) {
	t.Parallel()

	h, err := NewRouter(context.Background())
	if err != nil {
		t.Fatalf("NewRouter() error = %v", err)
	}

	tests := []struct {
		name   string
		method string
		path   string
		want   int
	}{
		{"canonical chat completions", http.MethodPost, "/api/v1/chat/completions", http.StatusNotImplemented},
		{"canonical native completions", http.MethodPost, "/api/v1/completions/native", http.StatusNotImplemented},
		{"canonical native websocket", http.MethodGet, "/api/v1/completions/native/ws", http.StatusNotImplemented},
		{"legacy chat completions", http.MethodPost, "/v1/chat/completions", http.StatusNotFound},
		{"legacy native completions", http.MethodPost, "/v1/completions/native", http.StatusNotFound},
		{"legacy native websocket", http.MethodGet, "/v1/completions/native/ws", http.StatusNotFound},
		{"GET canonical chat completions", http.MethodGet, "/api/v1/chat/completions", http.StatusMethodNotAllowed},
		{"GET canonical native completions", http.MethodGet, "/api/v1/completions/native", http.StatusMethodNotAllowed},
		{"health", http.MethodGet, "/health", http.StatusOK},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			req := httptest.NewRequest(tt.method, tt.path, nil)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			if rec.Code != tt.want {
				t.Errorf("%s %s status = %d, want %d", tt.method, tt.path, rec.Code, tt.want)
			}
		})
	}
}

func TestNotImplementedPayload(t *testing.T) {
	t.Parallel()

	h, err := NewRouter(context.Background())
	if err != nil {
		t.Fatalf("NewRouter() error = %v", err)
	}

	const wantBody = `{"error":{"type":"not_implemented","message":"execution plane not yet implemented"}}`

	tests := []struct {
		name   string
		method string
		path   string
	}{
		{"chat completions", http.MethodPost, "/api/v1/chat/completions"},
		{"native completions", http.MethodPost, "/api/v1/completions/native"},
		{"native websocket", http.MethodGet, "/api/v1/completions/native/ws"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			req := httptest.NewRequest(tt.method, tt.path, nil)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			if body := strings.TrimSpace(rec.Body.String()); body != wantBody {
				t.Errorf("%s %s body = %q, want %q", tt.method, tt.path, body, wantBody)
			}
		})
	}
}

func TestHealthPayload(t *testing.T) {
	t.Parallel()

	h, err := NewRouter(context.Background())
	if err != nil {
		t.Fatalf("NewRouter() error = %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("GET /health status = %d, want %d", rec.Code, http.StatusOK)
	}

	if body := strings.TrimSpace(rec.Body.String()); body != `{"status":"up"}` {
		t.Errorf("GET /health body = %q, want %q", body, `{"status":"up"}`)
	}
}
