package orchestrator

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

func TestServingProviderRecordedFromActualSelectedEndpoint(t *testing.T) {
	const metadata = `"openrouter_metadata":{"endpoints":{"total":2,"available":[{"provider":"Not selected","selected":false},{"provider":"Mistral","selected":true}]},"summary":"not stored"}`
	ctx := usage.WithScope(context.Background(), usage.Scope{ProjectID: "prj_test", APIKeyID: "key_test", WorkspaceID: "w", ChatID: "c", OriginType: "turn", OriginID: "turn", Purpose: "orchestrator"})
	for _, scenario := range []struct {
		name, want     string
		stream, finish bool
	}{
		{"non-streaming", "Mistral", false, false},
		{"streaming", "Mistral", true, true},
		{"truncated stream", "", true, false},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("X-OpenRouter-Metadata") != "enabled" {
					t.Error("did not request routing metadata")
				}
				if !scenario.stream {
					if _, err := fmt.Fprintf(w, `{"id":"req","choices":[{"message":{"content":"ok"}}],%s}`, metadata); err != nil {
						t.Errorf("write mock OpenRouter response: %v", err)
					}
					return
				}
				if _, err := fmt.Fprintf(w, "data: {\"id\":\"req\",%s,\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\n", metadata); err != nil {
					t.Errorf("write mock OpenRouter response: %v", err)
				}
				if scenario.finish {
					if _, err := fmt.Fprint(w, "data: [DONE]\n\n"); err != nil {
						t.Errorf("write mock OpenRouter response: %v", err)
					}
				}
			}))
			defer server.Close()
			c := NewOpenRouterClient("unused", server.URL)
			recorder := &captureUsageRecorder{}
			c.SetUsageRecorder(recorder, "test")
			var err error
			if scenario.stream {
				_, err = c.ChatStream(ctx, "lab/model", nil, nil, nil)
			} else {
				_, err = c.Chat(ctx, "lab/model", nil, nil)
			}
			if err != nil || recorder.observed.ServingProvider != scenario.want {
				t.Fatalf("provider=%q error=%v, want %q", recorder.observed.ServingProvider, err, scenario.want)
			}
		})
	}
}

func TestServingProviderRejectsAmbiguousAndInternalNames(t *testing.T) {
	for _, raw := range []string{
		`{}`,
		`{"endpoints":{"available":[{"provider":"one","selected":false}]}}`,
		`{"endpoints":{"available":[{"provider":"one","selected":true},{"provider":"two","selected":true}]}}`,
		`{"endpoints":{"available":[{"provider":"Open Router","selected":true}]}}`,
		`{"endpoints":{"available":[{"provider":"https://not-a-name","selected":true}]}}`,
		`{"endpoints":"incompatible"}`,
	} {
		if got := selectedServingProvider([]byte(raw)); got != "" {
			t.Errorf("unexpected serving provider: %q", got)
		}
	}
}
