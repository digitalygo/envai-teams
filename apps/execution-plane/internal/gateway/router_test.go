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

	h, _, err := NewRouter(context.Background())
	if err != nil {
		t.Fatalf("NewRouter() error = %v", err)
	}

	tests := []struct {
		name   string
		method string
		path   string
		want   int
	}{
		{"messages unauthenticated", http.MethodPost, "/api/v1/chats/cht_x/messages", http.StatusUnauthorized},
		{"events unauthenticated", http.MethodGet, "/api/v1/chats/cht_x/events", http.StatusUnauthorized},
		{"cancel unauthenticated", http.MethodPost, "/api/v1/chats/cht_x/cancel", http.StatusUnauthorized},
		{"steer unauthenticated", http.MethodPost, "/api/v1/chats/cht_x/steer", http.StatusUnauthorized},
		{"tool-output unauthenticated", http.MethodPost, "/api/v1/chats/cht_x/tool-output", http.StatusUnauthorized},
		{"approval unauthenticated", http.MethodPost, "/api/v1/chats/cht_x/approval", http.StatusUnauthorized},
		{"fork unauthenticated", http.MethodPost, "/api/v1/chats/cht_x/fork", http.StatusUnauthorized},
		{"restore unauthenticated", http.MethodPost, "/api/v1/chats/cht_x/restore", http.StatusUnauthorized},
		{"capabilities unauthenticated", http.MethodGet, "/api/v1/capabilities", http.StatusUnauthorized},
		{"health", http.MethodGet, "/health", http.StatusOK},
		{"legacy chat completions", http.MethodPost, "/v1/chat/completions", http.StatusNotFound},
		{"removed canonical chat completions", http.MethodPost, "/api/v1/chat/completions", http.StatusNotFound},
		{"removed canonical native completions", http.MethodPost, "/api/v1/completions/native", http.StatusNotFound},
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

func TestRouterUnauthenticatedBody(t *testing.T) {
	t.Parallel()

	h, _, err := NewRouter(context.Background())
	if err != nil {
		t.Fatalf("NewRouter() error = %v", err)
	}

	const wantBody = `{"error":{"type":"unauthenticated","message":"missing bearer token"}}`

	tests := []struct {
		name   string
		method string
		path   string
	}{
		{"messages", http.MethodPost, "/api/v1/chats/cht_x/messages"},
		{"events", http.MethodGet, "/api/v1/chats/cht_x/events"},
		{"cancel", http.MethodPost, "/api/v1/chats/cht_x/cancel"},
		{"steer", http.MethodPost, "/api/v1/chats/cht_x/steer"},
		{"tool-output", http.MethodPost, "/api/v1/chats/cht_x/tool-output"},
		{"approval", http.MethodPost, "/api/v1/chats/cht_x/approval"},
		{"fork", http.MethodPost, "/api/v1/chats/cht_x/fork"},
		{"restore", http.MethodPost, "/api/v1/chats/cht_x/restore"},
		{"capabilities", http.MethodGet, "/api/v1/capabilities"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			req := httptest.NewRequest(tt.method, tt.path, nil)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("%s %s status = %d, want %d", tt.method, tt.path, rec.Code, http.StatusUnauthorized)
			}
			if body := strings.TrimSpace(rec.Body.String()); body != wantBody {
				t.Errorf("%s %s body = %q, want %q", tt.method, tt.path, body, wantBody)
			}
		})
	}
}

func TestHealthPayload(t *testing.T) {
	t.Parallel()

	h, _, err := NewRouter(context.Background())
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
