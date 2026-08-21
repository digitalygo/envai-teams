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
		{"open run unauthenticated", http.MethodPost, "/api/v1/runs", http.StatusUnauthorized},
		{"list runs unauthenticated", http.MethodGet, "/api/v1/runs", http.StatusUnauthorized},
		{"get run unauthenticated", http.MethodGet, "/api/v1/runs/run_x", http.StatusUnauthorized},
		{"run events unauthenticated", http.MethodGet, "/api/v1/runs/run_x/events", http.StatusUnauthorized},
		{"run input unauthenticated", http.MethodPost, "/api/v1/runs/run_x/input", http.StatusUnauthorized},
		{"run cancel unauthenticated", http.MethodPost, "/api/v1/runs/run_x/cancel", http.StatusUnauthorized},
		{"run close unauthenticated", http.MethodPost, "/api/v1/runs/run_x/close", http.StatusUnauthorized},
		{"run tool-output unauthenticated", http.MethodPost, "/api/v1/runs/run_x/tool-output", http.StatusUnauthorized},
		{"run approval unauthenticated", http.MethodPost, "/api/v1/runs/run_x/approval", http.StatusUnauthorized},
		{"run steer unauthenticated", http.MethodPost, "/api/v1/runs/run_x/steer", http.StatusUnauthorized},
		{"restore unauthenticated", http.MethodPost, "/api/v1/runs/restore", http.StatusUnauthorized},
		{"fork unauthenticated", http.MethodPost, "/api/v1/runs/fork", http.StatusUnauthorized},
		{"capabilities unauthenticated", http.MethodGet, "/api/v1/capabilities", http.StatusUnauthorized},
		{"health", http.MethodGet, "/health", http.StatusOK},
		{"legacy runs", http.MethodPost, "/v1/runs", http.StatusNotFound},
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

	h, err := NewRouter(context.Background())
	if err != nil {
		t.Fatalf("NewRouter() error = %v", err)
	}

	const wantBody = `{"error":{"type":"unauthenticated","message":"missing bearer token"}}`

	tests := []struct {
		name   string
		method string
		path   string
	}{
		{"open run", http.MethodPost, "/api/v1/runs"},
		{"list runs", http.MethodGet, "/api/v1/runs"},
		{"get run", http.MethodGet, "/api/v1/runs/run_x"},
		{"run events", http.MethodGet, "/api/v1/runs/run_x/events"},
		{"run input", http.MethodPost, "/api/v1/runs/run_x/input"},
		{"run cancel", http.MethodPost, "/api/v1/runs/run_x/cancel"},
		{"run close", http.MethodPost, "/api/v1/runs/run_x/close"},
		{"run tool-output", http.MethodPost, "/api/v1/runs/run_x/tool-output"},
		{"run approval", http.MethodPost, "/api/v1/runs/run_x/approval"},
		{"run steer", http.MethodPost, "/api/v1/runs/run_x/steer"},
		{"restore", http.MethodPost, "/api/v1/runs/restore"},
		{"fork", http.MethodPost, "/api/v1/runs/fork"},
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
