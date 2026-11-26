package gateway

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"encoding/base64"
	"github.com/alicebob/miniredis/v2"
	"github.com/pashagolub/pgxmock/v4"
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
		{"dictionary recovery unauthenticated", http.MethodGet, "/api/v1/atp/v3/chats/cht_x/dictionary", http.StatusUnauthorized},
		{"delivery unauthenticated", http.MethodPost, "/api/v1/atp/v3/chats/cht_x/deliveries", http.StatusUnauthorized},
		{"delegation unauthenticated", http.MethodPost, "/api/v1/atp/v3/chats/cht_x/delegations", http.StatusUnauthorized},
		{"task status unauthenticated", http.MethodGet, "/api/v1/atp/v3/chats/cht_x/tasks/task_x", http.StatusUnauthorized},
		{"task cancel unauthenticated", http.MethodPost, "/api/v1/atp/v3/chats/cht_x/tasks/task_x/cancel", http.StatusUnauthorized},
		{"independent job unauthenticated", http.MethodPost, "/api/v1/atp/v3/chats/cht_x/jobs", http.StatusUnauthorized},
		{"choice classification unauthenticated", http.MethodPost, "/api/v1/atp/v3/chats/cht_x/classify-choice", http.StatusUnauthorized},
		{"classification unauthenticated", http.MethodPost, "/api/v1/atp/v3/chats/cht_x/classify-phase", http.StatusUnauthorized},
		{"health", http.MethodGet, "/health", http.StatusOK},
		{"legacy chat completions", http.MethodPost, "/v1/chat/completions", http.StatusNotFound},
		{"removed canonical chat completions", http.MethodPost, "/api/v1/chat/completions", http.StatusNotFound},
		{"removed canonical native completions", http.MethodPost, "/api/v1/completions/native", http.StatusNotFound},
	}

	for _, test := range append(tests[:0:0], tests...) {
		if strings.HasPrefix(test.path, "/api/v1/chats/") || test.path == "/api/v1/capabilities" {
			test.name = "v3 " + test.name
			test.path = strings.Replace(test.path, "/api/v1/", "/api/v1/atp/v3/", 1)
			tests = append(tests, test)
		}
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
		{"dictionary recovery", http.MethodGet, "/api/v1/atp/v3/chats/cht_x/dictionary"},
	}

	for _, test := range append(tests[:0:0], tests...) {
		if strings.HasPrefix(test.path, "/api/v1/chats/") || test.path == "/api/v1/capabilities" {
			test.name = "v3 " + test.name
			test.path = strings.Replace(test.path, "/api/v1/", "/api/v1/atp/v3/", 1)
			tests = append(tests, test)
		}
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

func TestCronDeliveryRouteIsPrivateAndHMACOnly(t *testing.T) {
	t.Setenv("CRON_CONTROL_PLANE_URL", "http://control-plane")
	t.Setenv("ENVAI_CRON_SERVICE_SECRET", "")
	h, _, err := NewRouter(context.Background())
	if err != nil {
		t.Fatalf("NewRouter() error = %v", err)
	}
	private := httptest.NewRequest(http.MethodPost, "/internal/v1/crons/occurrences/occ_01J5ABCDEFGHJKMNPQRSTVWXYZ/deliver", strings.NewReader(`{"lease_token":"0123456789abcdef0123456789abcdef"}`))
	privateResponse := httptest.NewRecorder()
	h.ServeHTTP(privateResponse, private)
	if privateResponse.Code != http.StatusServiceUnavailable {
		t.Fatalf("unsigned private delivery status = %d, want 503 when signing is disabled", privateResponse.Code)
	}
	public := httptest.NewRequest(http.MethodPost, "/api/v1/crons/occurrences/occ_01J5ABCDEFGHJKMNPQRSTVWXYZ/deliver", strings.NewReader(`{"lease_token":"0123456789abcdef0123456789abcdef"}`))
	publicResponse := httptest.NewRecorder()
	h.ServeHTTP(publicResponse, public)
	if publicResponse.Code != http.StatusNotFound {
		t.Fatalf("public delivery alias status = %d, want 404", publicResponse.Code)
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

// validTestKEK is the base64 of 32 bytes of 0x42: an EXECUTION_SIGNING_KEK
// value accepted by clienttools.NewDBKeySource (decodeKEK requires base64 of
// exactly 32 bytes).
const validTestKEK = "QkJCQkJCQkJCQkJCQkJCQkJCQkJCQkJCQkJCQkJCQkI="

// TestWireClientTools verifies the client tools wiring decision: the
// workspace registry is always installed over the pool, while the request
// signer is configured only when EXECUTION_SIGNING_KEK is present and
// valid. The constructors validate at build time and never query the pool,
// so a pgxmock pool with no expectations is enough.
func TestWireClientTools(t *testing.T) {
	tests := []struct {
		name       string
		kek        string
		wantSigner bool
	}{
		{"kek absent", "", false},
		{"kek valid", validTestKEK, true},
		{"kek invalid base64", "not-a-valid-kek!", false},
		{"kek wrong length", base64.StdEncoding.EncodeToString(make([]byte, 16)), false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mock, err := pgxmock.NewPool()
			if err != nil {
				t.Fatalf("pgxmock.NewPool() error = %v", err)
			}

			w := wireClientTools(mock, tt.kek)

			if w.registry == nil {
				t.Error("registry is nil: the workspace registry must be wired regardless of the KEK")
			}
			if got := w.signer != nil; got != tt.wantSigner {
				t.Errorf("signer configured = %v, want %v", got, tt.wantSigner)
			}
		})
	}
}

// TestNewRouterClientToolsEnv verifies the production boot path: NewRouter
// must not fail when EXECUTION_SIGNING_KEK is absent, valid or invalid (the
// signer decision is handled inside wireClientTools; the registry is always
// wired). These subtests must not run in parallel because t.Setenv mutates
// the process environment.
func TestNewRouterClientToolsEnv(t *testing.T) {
	tests := []struct {
		name string
		kek  string
	}{
		{"kek absent", ""},
		{"kek valid", validTestKEK},
		{"kek invalid", "not-a-valid-kek!"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("EXECUTION_SIGNING_KEK", tt.kek)
			h, mgr, err := NewRouter(context.Background())
			if err != nil {
				t.Fatalf("NewRouter() error = %v", err)
			}
			if h == nil || mgr == nil {
				t.Error("NewRouter() returned a nil handler or manager")
			}
		})
	}
}

func TestMain(m *testing.M) {
	server, err := miniredis.Run()
	if err != nil {
		panic(err)
	}
	if err = os.Setenv("REDIS_URL", "redis://"+server.Addr()); err != nil {
		panic(err)
	}
	if err = os.Setenv("EXECUTION_USAGE_REDIS_PREFIX", "test:gateway"); err != nil {
		panic(err)
	}
	code := m.Run()
	server.Close()
	os.Exit(code)
}

func TestRouterRequiresProvider(t *testing.T) {
	handler, manager, err := newRouter(context.Background(), nil, scenarioRouter)
	if err == nil || handler != nil || manager != nil {
		t.Fatalf("newRouter(nil) = %v, %v, %v", handler, manager, err)
	}
}
