package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/go-chi/chi/v5"
)

func TestDebugUIV3HTTPContract(t *testing.T) {
	for _, scenario := range []string{"unknown", "known-zero", "cancel"} {
		t.Run(scenario, func(t *testing.T) {
			a, manager, provider := newToolAPI(t, time.Hour)
			defer manager.Close()
			provider.first.CostPresent = scenario == "known-zero"
			provider.second.CostPresent = scenario == "known-zero"
			if scenario == "known-zero" {
				provider.first.Message.ToolCalls = nil
				provider.first.Message.Content = "synthetic known-zero answer"
			}
			router := chi.NewRouter()
			for _, prefix := range []string{"/api/v1/chats/", "/api/v1/atp/v3/chats/"} {
				router.Post(prefix+"{chat_id}/messages", a.messagesChat)
				router.Post(prefix+"{chat_id}/cancel", a.cancelChat)
				router.Post(prefix+"{chat_id}/steer", a.steerChat)
				router.Post(prefix+"{chat_id}/tool-output", a.toolOutputChat)
				router.Get(prefix+"{chat_id}/events", a.eventsChat)
			}
			router.Get("/api/v1/debug-fixture/state", func(w http.ResponseWriter, r *http.Request) {
				provider.mu.Lock()
				defer provider.mu.Unlock()
				_ = json.NewEncoder(w).Encode(map[string]int{"provider_calls": provider.calls})
			})
			router.Post("/api/v1/debug-fixture/release", func(w http.ResponseWriter, r *http.Request) {
				provider.releaseOnce()
				w.WriteHeader(http.StatusNoContent)
			})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				r = r.WithContext(auth.WithIdentity(r.Context(), auth.Identity{ProjectID: "prj_test", KeyID: "key_test"}))
				router.ServeHTTP(w, r)
			}))
			defer server.Close()
			defer manager.CloseStreams()
			script, err := filepath.Abs("../../../../debug-ui/gateway-integration.mjs")
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
			defer cancel()
			command := exec.CommandContext(ctx, "node", script)
			command.Env = append(os.Environ(), "DEBUG_UI_GATEWAY_URL="+server.URL, "DEBUG_UI_SCENARIO="+scenario)
			output, err := command.CombinedOutput()
			t.Log(string(output))
			if err != nil {
				t.Fatal(err)
			}
			provider.mu.Lock()
			calls := provider.calls
			provider.mu.Unlock()
			expectedCalls := 2
			if scenario == "known-zero" {
				expectedCalls = 1
			}
			if calls != expectedCalls {
				t.Fatalf("synthetic provider calls = %d, want %d", calls, expectedCalls)
			}
		})
	}
}
