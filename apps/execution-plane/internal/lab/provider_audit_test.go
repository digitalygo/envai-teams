package lab

// Deterministic, OFFLINE provider-accounting tests for the audit-durability
// contract: a real provider HTTP response (via local httptest) followed by a
// store persistence failure must surface a terminal, permanent audit error —
// never a successful completion, never cost/success accounting, with the
// semaphore and in-flight gauge released and the attempt marked failed honestly.
// These are direct provider-accounting proofs, not orchestration proofs: no fake
// LLM client and no orchestration loop is exercised.

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/config"
	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/provider"
)

const (
	// chatWithCost is a valid chat response with a provider-reported usage cost,
	// so cost resolution skips the metadata branch entirely.
	chatWithCost = `{"id":"cmpl-1","model":"test/model","choices":[{"index":0,"message":{"role":"assistant","content":"S_DONE"}}],"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15,"cost":0.000123}}`
	// chatNoCost is a valid chat response with NO reported cost, forcing the lazy
	// price/metadata path.
	chatNoCost = `{"id":"cmpl-2","model":"test/model","choices":[{"index":0,"message":{"role":"assistant","content":"S_DONE"}}],"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15}}`
	// modelsBody is valid /models metadata covering the configured lab model.
	modelsBody = `{"data":[{"id":"test/model","pricing":{"prompt":"0.0000001","completion":"0.0000002","request":"0"}}]}`
)

// auditLab builds a Lab whose OpenRouter client is wired to a local httptest
// server and whose store is already CLOSED, so every persistence write fails
// deterministically while the provider HTTP path is fully real.
func auditLab(t *testing.T, srv *httptest.Server, mutate func(*config.Config)) *Lab {
	t.Helper()
	l := offlineLab(t, func(c *config.Config) {
		c.MaxProviderConcurrency = 1
		c.OpenRouterModel = "test/model"
		if mutate != nil {
			mutate(c)
		}
	})
	l.client = provider.NewOpenRouterClient("sk-audit-test", srv.URL+"/chat/completions")
	if err := l.store.Close(); err != nil {
		t.Fatalf("store.Close: %v", err)
	}
	return l
}

// chatMsgs is a minimal valid chat request.
func chatMsgs() []provider.ChatMessage {
	return []provider.ChatMessage{{Role: provider.RoleUser, Content: "hi"}}
}

// assertAuditFailure pins the audit-failure contract shared by every provider
// path: the wrapped terminal sentinel, never retried, in-flight gauge zero,
// failed accounting recorded, cost/success accounting untouched and the provider
// semaphore released.
func assertAuditFailure(t *testing.T, l *Lab, err error, wantTotal, wantFailed int) {
	t.Helper()
	if err == nil {
		t.Fatal("provider call with closed store = nil error, want terminal audit error")
	}
	if !errors.Is(err, errAuditPersistence) {
		t.Fatalf("error = %v, want wrapped errAuditPersistence", err)
	}
	if shouldRetryRuntime(context.Background(), 0, err) {
		t.Errorf("audit persistence error classified retryable: %v (must be permanent)", err)
	}
	snap := l.metrics.Snapshot()
	if snap.ProviderCallsInFlight != 0 {
		t.Errorf("in-flight provider calls = %d, want 0 (gauge released)", snap.ProviderCallsInFlight)
	}
	if snap.ProviderCallsTotal != wantTotal {
		t.Errorf("provider calls total = %d, want %d", snap.ProviderCallsTotal, wantTotal)
	}
	if snap.ProviderCallsFailed != wantFailed {
		t.Errorf("provider calls failed = %d, want %d (attempt marked failed honestly)", snap.ProviderCallsFailed, wantFailed)
	}
	if snap.TotalCostUSD != 0 {
		t.Errorf("total cost = %v, want 0 (no cost accounting before the audit row persists)", snap.TotalCostUSD)
	}
	// The semaphore must be fully released: with MaxProviderConcurrency==1 a
	// leaked slot would make this send block.
	select {
	case l.sem <- struct{}{}:
		<-l.sem
	default:
		t.Fatal("provider semaphore not released after the failed call")
	}
}

// TestProviderCallAuditFailureOnProviderError pins the provider-error path: a
// real non-2xx response followed by an audit persistence failure yields the
// terminal audit error (NOT the transient provider error, NOT retried) with the
// attempt released and marked failed.
func TestProviderCallAuditFailureOnProviderError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte("upstream down"))
	}))
	defer srv.Close()

	l := auditLab(t, srv, nil)
	_, err := l.providerCall(context.Background(), "ses_a", "task_a", chatMsgs(), nil, "")
	assertAuditFailure(t, l, err, 1, 1)
}

// TestProviderCallAuditFailureOnProtocolError pins the protocol-violation path:
// a 200 response with no choices followed by an audit persistence failure yields
// the terminal audit error (never the retryable protocol violation).
func TestProviderCallAuditFailureOnProtocolError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"id":"x","model":"m","choices":[]}`))
	}))
	defer srv.Close()

	l := auditLab(t, srv, nil)
	_, err := l.providerCall(context.Background(), "ses_a", "task_a", chatMsgs(), nil, "")
	assertAuditFailure(t, l, err, 1, 1)
}

// TestProviderCallAuditFailureOnSuccessfulCall pins the successful-chat path: a
// VALID provider response (with reported cost) followed by an audit persistence
// failure is a terminal audit error — no completion success, no cost added, the
// attempt marked failed honestly, semaphore/in-flight released.
func TestProviderCallAuditFailureOnSuccessfulCall(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(chatWithCost))
	}))
	defer srv.Close()

	l := auditLab(t, srv, nil)
	_, err := l.providerCall(context.Background(), "ses_a", "task_a", chatMsgs(), nil, "")
	assertAuditFailure(t, l, err, 1, 1)
}

// TestMetadataAuditPersistenceFailurePropagates pins the lazy-price path: a
// valid chat response with no reported cost plus a VALID /models response whose
// metadata audit row cannot be persisted must propagate through price resolution
// as a terminal audit error — never silently degrade to an unknown-cost success.
func TestMetadataAuditPersistenceFailurePropagates(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/chat/completions"):
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(chatNoCost))
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/models"):
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(modelsBody))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	l := auditLab(t, srv, nil)
	// The metadata request is a second real provider attempt (counted by the same
	// semaphore/budget/metrics path), so both attempts are accounted: total=2,
	// failed=2 (metadata + chat both marked failed honestly).
	_, err := l.providerCall(context.Background(), "ses_a", "task_a", chatMsgs(), nil, "")
	assertAuditFailure(t, l, err, 2, 2)
}

// TestMetadataOrdinaryFailureRetainsUnknownCost pins that an ORDINARY metadata
// failure (a non-2xx /models response, no audit problem) keeps the existing
// unknown-cost behavior: the chat completes successfully with unknown cost and
// no audit error, and the metadata attempt is recorded as a failed call.
func TestMetadataOrdinaryFailureRetainsUnknownCost(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/chat/completions"):
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(chatNoCost))
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/models"):
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("metadata down"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	l := offlineLab(t, func(c *config.Config) {
		c.MaxProviderConcurrency = 1
		c.OpenRouterModel = "test/model"
	})
	l.client = provider.NewOpenRouterClient("sk-audit-test", srv.URL+"/chat/completions")

	res, err := l.providerCall(context.Background(), "ses_a", "task_a", chatMsgs(), nil, "")
	if err != nil {
		t.Fatalf("ordinary metadata failure must NOT fail the chat: %v", err)
	}
	if res.resp == nil {
		t.Fatal("chat response missing on the unknown-cost success path")
	}
	if res.cost.Source != provider.CostSourceUnknown {
		t.Errorf("cost source = %v, want unknown for an ordinary metadata failure", res.cost.Source)
	}
	snap := l.metrics.Snapshot()
	if snap.ProviderCallsTotal != 2 {
		t.Errorf("provider calls total = %d, want 2 (chat + metadata attempt)", snap.ProviderCallsTotal)
	}
	if snap.ProviderCallsFailed != 1 {
		t.Errorf("provider calls failed = %d, want 1 (only the metadata attempt failed)", snap.ProviderCallsFailed)
	}
	if snap.ProviderCallsInFlight != 0 {
		t.Errorf("in-flight provider calls = %d, want 0", snap.ProviderCallsInFlight)
	}
	select {
	case l.sem <- struct{}{}:
		<-l.sem
	default:
		t.Fatal("provider semaphore not released on the unknown-cost success path")
	}
}
