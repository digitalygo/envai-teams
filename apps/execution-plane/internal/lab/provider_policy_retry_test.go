package lab

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/config"
	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/provider"
	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/openrouter"
)

func assertRuntimeRequestPolicy(t *testing.T, attempt int, raw []byte) {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("attempt %d: unmarshal request: %v (%s)", attempt, err, raw)
	}
	prov, ok := body["provider"].(map[string]any)
	if !ok {
		t.Fatalf("attempt %d: provider missing: %v", attempt, body)
	}
	onlyRaw, ok := prov["only"].([]any)
	if !ok {
		t.Fatalf("attempt %d: provider.only missing: %v", attempt, prov)
	}
	only := make([]string, 0, len(onlyRaw))
	for _, v := range onlyRaw {
		s, ok := v.(string)
		if !ok {
			t.Fatalf("attempt %d: provider.only entry is not a string: %v", attempt, v)
		}
		only = append(only, s)
	}
	if !slices.Equal(only, openrouter.TrustedProviders()) {
		t.Fatalf("attempt %d: provider.only = %v, want the trusted provider list", attempt, only)
	}
	if prov["allow_fallbacks"] != true {
		t.Fatalf("attempt %d: allow_fallbacks = %v, want explicit true", attempt, prov["allow_fallbacks"])
	}
	for _, forbidden := range []string{"service_tier", "quantization", "require_parameters", "price"} {
		if _, ok := body[forbidden]; ok {
			t.Fatalf("attempt %d: request added forbidden field %q", attempt, forbidden)
		}
		if _, ok := prov[forbidden]; ok {
			t.Fatalf("attempt %d: provider added forbidden field %q", attempt, forbidden)
		}
	}
}

func TestProviderCallWithRetryRebuildsRestrictedPayload(t *testing.T) {
	cases := []struct {
		name      string
		firstCode int
		firstBody string
	}{
		{
			name:      "protocol failure",
			firstCode: http.StatusOK,
			firstBody: `{"id":"x","model":"test/model","choices":[]}`,
		},
		{
			name:      "transient 503",
			firstCode: http.StatusServiceUnavailable,
			firstBody: `{"error":{"message":"busy"}}`,
		},
		{
			name:      "transient 429",
			firstCode: http.StatusTooManyRequests,
			firstBody: `{"error":{"message":"slow down"}}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var mu sync.Mutex
			var raws [][]byte
			attempts := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				raw, err := io.ReadAll(r.Body)
				if err != nil {
					t.Errorf("read request body: %v", err)
					w.WriteHeader(http.StatusInternalServerError)
					return
				}
				mu.Lock()
				raws = append(raws, raw)
				attempts++
				n := attempts
				mu.Unlock()
				w.Header().Set("Content-Type", "application/json")
				if n == 1 {
					w.WriteHeader(tc.firstCode)
					_, _ = io.WriteString(w, tc.firstBody)
					return
				}
				_, _ = io.WriteString(w, chatWithCost)
			}))
			defer srv.Close()

			l := offlineLab(t, func(c *config.Config) {
				c.MaxProviderConcurrency = 1
				c.OpenRouterModel = "test/model"
			})
			l.client = provider.NewOpenRouterClient("sk-retry-runtime", srv.URL+"/chat/completions")

			res, err := l.providerCallWithRetry(context.Background(), "ses_retry", "task_retry", chatMsgs(), nil, "")
			if err != nil {
				t.Fatalf("providerCallWithRetry() error = %v", err)
			}
			if len(res.resp.Choices) != 1 || res.resp.Choices[0].Message.Content != "S_DONE" {
				t.Fatalf("response = %+v, want the successful retry", res.resp)
			}

			mu.Lock()
			captured := append([][]byte(nil), raws...)
			mu.Unlock()
			if len(captured) != 2 {
				t.Fatalf("HTTP attempts = %d, want 2 (one bounded retry)", len(captured))
			}
			for i, raw := range captured {
				assertRuntimeRequestPolicy(t, i, raw)
			}
			if !bytes.Equal(captured[0], captured[1]) {
				t.Fatalf("the retry rebuilt a different payload:\nfirst  %s\nsecond %s", captured[0], captured[1])
			}

			snap := l.metrics.Snapshot()
			if snap.ProviderCallsTotal != 2 || snap.ProviderCallsFailed != 1 {
				t.Fatalf("provider accounting = total %d failed %d, want 2/1", snap.ProviderCallsTotal, snap.ProviderCallsFailed)
			}
			if snap.ProviderCallsInFlight != 0 {
				t.Fatalf("in-flight provider calls = %d, want 0", snap.ProviderCallsInFlight)
			}
			if snap.TotalCostUSD != 0.000123 {
				t.Fatalf("total cost = %v, want 0.000123 counted once by the successful retry", snap.TotalCostUSD)
			}

			calls, err := l.store.ProviderCalls(context.Background(), "ses_retry")
			if err != nil {
				t.Fatalf("ProviderCalls: %v", err)
			}
			if len(calls) != 2 {
				t.Fatalf("persisted provider calls = %d, want 2 (failed attempt + successful retry)", len(calls))
			}
			if !strings.HasPrefix(calls[0].Note, "error: ") || calls[0].Usage.PromptTokens != 0 || calls[0].CostUSD != 0 {
				t.Fatalf("first persisted call = %+v, want the failed attempt recorded without usage or cost", calls[0])
			}
			if calls[1].Note != "" || calls[1].Usage.PromptTokens != 10 || calls[1].Usage.CompletionTokens != 5 || calls[1].CostUSD != 0.000123 {
				t.Fatalf("second persisted call = %+v, want the successful retry with usage and cost", calls[1])
			}
		})
	}
}
