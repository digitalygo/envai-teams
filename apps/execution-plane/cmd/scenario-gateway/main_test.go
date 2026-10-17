package main

import (
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
)

func TestReadSecret(t *testing.T) {
	const name = "SCENARIO_TEST_SECRET"
	for _, test := range []struct {
		name, content, value          string
		mode                          os.FileMode
		missing, directory, wantError bool
	}{
		{name: "private file", content: "synthetic-value\n", mode: 0600},
		{name: "empty", mode: 0600, wantError: true},
		{name: "public file", content: "synthetic-value", mode: 0644, wantError: true},
		{name: "oversized", content: strings.Repeat("x", 16<<10+1), mode: 0600, wantError: true},
		{name: "missing", missing: true, wantError: true},
		{name: "directory", directory: true, wantError: true},
		{name: "conflict", value: "other-value", content: "synthetic-value", mode: 0600, wantError: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "secret")
			if test.directory {
				if err := os.Mkdir(path, 0700); err != nil {
					t.Fatal(err)
				}
			} else if !test.missing {
				if err := os.WriteFile(path, []byte(test.content), test.mode); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv(name, test.value)
			t.Setenv(name+"_FILE", path)
			value, err := readSecret(name)
			if (err != nil) != test.wantError || (!test.wantError && value != "synthetic-value") {
				t.Fatalf("read secret = %q, %v", value, err)
			}
			if err != nil && (strings.Contains(err.Error(), path) || strings.Contains(err.Error(), "synthetic-value")) {
				t.Fatal("secret location or value leaked in diagnostic")
			}
		})
	}
	t.Setenv(name+"_FILE", "")
	t.Setenv(name, "direct-value")
	if value, err := readSecret(name); err != nil || value != "direct-value" {
		t.Fatalf("environment = %q %v", value, err)
	}
}

func scenarioEnvironment(t *testing.T) {
	t.Helper()
	for _, name := range []string{
		"DATABASE_URL_FILE", "EXECUTION_SIGNING_KEK", "EXECUTION_SIGNING_KEK_FILE", "REDIS_URL_FILE", "SCENARIO_ADMIN_TOKEN_FILE",
		"OPENROUTER_API_KEY", "OPENROUTER_BASE_URL", "OPENROUTER_DECISIONS_URL", "SPRITES_TOKEN", "SPRITES_API_URL", "EXA_API_KEY", "EXA_API_TOKEN", "FAKESYSTEM_API_URL", "CHAT_ATTACHMENTS_CONTROL_URL", "CHAT_ATTACHMENTS_SERVICE_TOKEN", "WIKI_ENABLED", "CHAT_ATTACHMENTS_ENABLED",
	} {
		t.Setenv(name, "")
	}
	t.Setenv("DATABASE_URL", "postgres://127.0.0.1:1/scenario?sslmode=disable&connect_timeout=1")
	t.Setenv("REDIS_URL", "redis://127.0.0.1:1")
	t.Setenv("EXECUTION_USAGE_REDIS_PREFIX", "scenario-command-test")
	t.Setenv("SCENARIO_ADMIN_TOKEN", "synthetic-command-controller-token-for-tests")
	t.Setenv("GATEWAY_ADDR", "127.0.0.1:0")
	t.Setenv("SCENARIO_ADMIN_ADDR", "127.0.0.1:0")
}

func TestStartValidatesConfigurationAndClosesBothListeners(t *testing.T) {
	for _, test := range []struct{ name, variable, value string }{
		{"short token", "SCENARIO_ADMIN_TOKEN", "short"},
		{"token file", "SCENARIO_ADMIN_TOKEN_FILE", "/missing/file"},
		{"database file", "DATABASE_URL_FILE", "/missing/file"},
		{"API address", "GATEWAY_ADDR", "invalid address"},
		{"controller address", "SCENARIO_ADMIN_ADDR", "invalid address"},
		{"external service", "EXA_API_KEY", "synthetic-forbidden-value"},
	} {
		t.Run(test.name, func(t *testing.T) {
			scenarioEnvironment(t)
			t.Setenv(test.variable, test.value)
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			if err := start(ctx); err == nil || strings.Contains(err.Error(), "synthetic-forbidden-value") {
				t.Fatalf("start error = %v", err)
			}
		})
	}
	t.Run("successful shutdown", func(t *testing.T) {
		scenarioEnvironment(t)
		redis := miniredis.RunT(t)
		t.Setenv("REDIS_URL", "redis://"+redis.Addr())
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if err := start(ctx); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("private database file", func(t *testing.T) {
		scenarioEnvironment(t)
		redis := miniredis.RunT(t)
		t.Setenv("REDIS_URL", "redis://"+redis.Addr())
		path := filepath.Join(t.TempDir(), "database-url")
		if err := os.WriteFile(path, []byte(os.Getenv("DATABASE_URL")), 0600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("DATABASE_URL", "")
		t.Setenv("DATABASE_URL_FILE", path)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if err := start(ctx); err != nil {
			t.Fatal(err)
		}
	})
}

func TestAddressDefaults(t *testing.T) {
	t.Setenv("SCENARIO_TEST_ADDRESS", "")
	if got := address("SCENARIO_TEST_ADDRESS", "127.0.0.1:8082"); got != "127.0.0.1:8082" {
		t.Fatal(got)
	}
	t.Setenv("SCENARIO_TEST_ADDRESS", "127.0.0.1:0")
	if got := address("SCENARIO_TEST_ADDRESS", "fallback"); got != "127.0.0.1:0" {
		t.Fatal(got)
	}
}

func TestServeCoordinatesSuccessAndListenerFailure(t *testing.T) {
	t.Parallel()
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "cancel", true: "listener failure"}[fail], func(t *testing.T) {
			t.Parallel()
			apiListener, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = apiListener.Close() }()
			adminListener, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = adminListener.Close() }()
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			var requests, drained, closed atomic.Int32
			handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { requests.Add(1); w.WriteHeader(204) })
			done := make(chan error, 1)
			if fail {
				if err := apiListener.Close(); err != nil {
					t.Fatal(err)
				}
			}
			go func() {
				done <- serve(ctx, &http.Server{Handler: handler}, apiListener, &http.Server{Handler: handler}, adminListener, func() { drained.Add(1) }, func() { closed.Add(1) })
			}()
			if !fail {
				for _, listener := range []net.Listener{apiListener, adminListener} {
					response, err := http.Get("http://" + listener.Addr().String())
					if err != nil {
						t.Fatal(err)
					}
					if err := response.Body.Close(); err != nil {
						t.Fatal(err)
					}
					if response.StatusCode != 204 {
						t.Fatal(response.StatusCode)
					}
				}
				cancel()
			}
			if err := <-done; (err != nil) != fail {
				t.Fatalf("serve error = %v", err)
			}
			if drained.Load() != 1 || closed.Load() != 1 {
				t.Fatalf("drain=%d close=%d", drained.Load(), closed.Load())
			}
			if !fail && requests.Load() != 2 {
				t.Fatalf("requests=%d", requests.Load())
			}
		})
	}
}
