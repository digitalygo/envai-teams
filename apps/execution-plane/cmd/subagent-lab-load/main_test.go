package main

// Offline unit tests for the load-driver helpers. These exercise only pure code
// paths (bounded UTF-8-safe diagnostics, metadata-call classification) and make
// no live provider calls.

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab"
	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/config"
	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/loadreport"
	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/metrics"
	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/provider"
	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/store"
)

func TestRetireSessionsJoinsCreatedActorOffline(t *testing.T) {
	cfg := config.Default()
	cfg.OpenRouterAPIKey = "offline-test-key"
	cfg.DatabasePath = t.TempDir() + "/lab.sqlite"
	l, err := lab.New(cfg)
	if err != nil {
		t.Fatalf("lab.New: %v", err)
	}
	srv := httptest.NewServer(l.Handler())
	defer srv.Close()

	body := strings.NewReader(`{"workspace_id":"w","chat_id":"retire_1"}`)
	if _, _, err := doJSON(context.Background(), srv.Client(), http.MethodPost, srv.URL+"/lab/v1/sessions", body, http.StatusCreated); err != nil {
		t.Fatalf("create session: %v", err)
	}
	if errs := retireSessions(srv.Client(), srv.URL, l, []string{"retire_1"}, 3*time.Second); len(errs) != 0 {
		t.Fatalf("retireSessions errors: %v", errs)
	}
	if !labQuiescent(l.Metrics().Snapshot()) {
		t.Fatalf("lab did not quiesce: %+v", l.Metrics().Snapshot())
	}
	if err := l.Close(); err != nil {
		t.Fatalf("lab.Close: %v", err)
	}
}

func TestLabQuiescentRequiresEveryTransientGaugeToDrain(t *testing.T) {
	if !labQuiescent(metrics.Snapshot{}) {
		t.Fatal("zero snapshot must be quiescent")
	}
	cases := []metrics.Snapshot{
		{SessionsActive: 1},
		{TasksQueued: 1},
		{TasksRunning: 1},
		{ProviderCallsInFlight: 1},
		{PendingSessionEvents: 1},
		{BackgroundQueueDepth: 1},
	}
	for _, snapshot := range cases {
		if labQuiescent(snapshot) {
			t.Fatalf("snapshot with transient work reported quiescent: %+v", snapshot)
		}
	}
}

func TestDoJSONRejectsOversizedLocalResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(strings.Repeat("x", maxLocalResponseBytes+1)))
	}))
	defer srv.Close()

	_, _, err := doJSON(context.Background(), srv.Client(), http.MethodGet, srv.URL, nil, http.StatusOK)
	if err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("oversized local response error = %v, want bounded-response rejection", err)
	}
}

// TestBoundDiagUTF8Safe pins that boundDiag truncates a large multi-byte body on a
// UTF-8 rune boundary so its output is always valid UTF-8, never splits a
// multi-byte character, and stays diagnostic-safe (control chars stripped).
func TestBoundDiagUTF8Safe(t *testing.T) {
	long := strings.Repeat("é", 2000) // way past the 512-byte bound
	out := boundDiag("head:" + long + "\x1b[31mred\x1b[0m tail")
	if !utf8.ValidString(out) {
		t.Fatalf("boundDiag returned invalid UTF-8: %q", out)
	}
	if !strings.HasPrefix(out, "head:") {
		t.Errorf("head lost in boundDiag: %q", out)
	}
	if !strings.Contains(out, "…[truncated]") {
		t.Errorf("truncation marker missing: %q", out)
	}
	if strings.ContainsRune(out, '\x1b') {
		t.Errorf("control char (ESC) not stripped: %q", out)
	}
	// Short inputs pass through unchanged.
	if got := boundDiag("fine"); got != "fine" {
		t.Errorf("short boundDiag changed: %q", got)
	}
}

// TestRuneTruncatePrefixBoundary verifies the rune-boundary truncation used by
// boundDiag never splits a multi-byte rune.
func TestRuneTruncatePrefixBoundary(t *testing.T) {
	s := "aé界" // 1 + 2 + 3 = 6 bytes
	if out := runeTruncatePrefix(s, 4); out != "aé" || !utf8.ValidString(out) {
		t.Errorf("runeTruncatePrefix(s,4) = %q (valid=%v), want %q", out, utf8.ValidString(out), "aé")
	}
	if out := runeTruncatePrefix(s, 3); out != "aé" {
		t.Errorf("runeTruncatePrefix(s,3) = %q, want %q", out, "aé")
	}
	if out := runeTruncatePrefix(s, 2); out != "a" {
		t.Errorf("runeTruncatePrefix(s,2) = %q, want %q", out, "a")
	}
	if out := runeTruncatePrefix(s, 1); out != "a" {
		t.Errorf("runeTruncatePrefix(s,1) = %q, want %q", out, "a")
	}
	if out := runeTruncatePrefix(s, 100); out != s {
		t.Errorf("runeTruncatePrefix under bound changed input: %q", out)
	}
}

// TestCloseAutoTempCloseOK proves a successful close returns no errors and the
// follow-up remove is not even attempted.
func TestCloseAutoTempCloseOK(t *testing.T) {
	removed := false
	closeErr, cleanupErr := closeAutoTemp(
		func() error { return nil },
		func(string) error { removed = true; return nil },
		"/tmp/x.sqlite")
	if closeErr != nil || cleanupErr != nil {
		t.Fatalf("closeAutoTemp ok: closeErr=%v cleanupErr=%v, want nil/nil", closeErr, cleanupErr)
	}
	if removed {
		t.Error("remove must not run when close succeeds")
	}
}

// TestCloseAutoTempCloseFailCleanupOK proves a failed close surfaces the close
// error and, when the follow-up remove succeeds, surfaces no cleanup error.
func TestCloseAutoTempCloseFailCleanupOK(t *testing.T) {
	removed := ""
	closeErr, cleanupErr := closeAutoTemp(
		func() error { return errors.New("close failed") },
		func(name string) error { removed = name; return nil },
		"/tmp/x.sqlite")
	if closeErr == nil || !strings.Contains(closeErr.Error(), "close failed") {
		t.Fatalf("close error not surfaced: %v", closeErr)
	}
	if cleanupErr != nil {
		t.Fatalf("unexpected cleanup error: %v", cleanupErr)
	}
	if removed != "/tmp/x.sqlite" {
		t.Errorf("remove called with %q, want /tmp/x.sqlite", removed)
	}
}

// TestCloseAutoTempCloseFailCleanupErrSurfaced proves that when both the close
// and the follow-up remove fail for a real reason, BOTH errors are surfaced so the
// caller can stay non-zero instead of silently leaking the temp path.
func TestCloseAutoTempCloseFailCleanupErrSurfaced(t *testing.T) {
	closeErr, cleanupErr := closeAutoTemp(
		func() error { return errors.New("close failed") },
		func(string) error { return errors.New("permission denied") },
		"/tmp/x.sqlite")
	if closeErr == nil {
		t.Fatalf("close error not surfaced")
	}
	if cleanupErr == nil {
		t.Fatalf("cleanup error not surfaced; temp path would be silently leaked")
	}
}

// TestCloseAutoTempCleanupNotExistIsFine proves a removal failing because the path
// is already gone (IsNotExist) is NOT a leak: the temp path is not silently left
// behind, so only the close error is surfaced.
func TestCloseAutoTempCleanupNotExistIsFine(t *testing.T) {
	closeErr, cleanupErr := closeAutoTemp(
		func() error { return errors.New("close failed") },
		func(string) error { return os.ErrNotExist },
		"/tmp/x.sqlite")
	if closeErr == nil {
		t.Fatalf("close error not surfaced")
	}
	if cleanupErr != nil {
		t.Fatalf("remove-not-exist should not be a cleanup error, got: %v", cleanupErr)
	}
}

func TestIsMetadataNote(t *testing.T) {
	// Successful and failed models-metadata calls are classified as metadata.
	if !isMetadataNote("models metadata") {
		t.Error("notes 'models metadata' should be metadata")
	}
	if !isMetadataNote("models metadata error: provider: status 500: …") {
		t.Error("failed metadata note should be metadata")
	}
	// Chat completions and generic chat failures are NOT metadata.
	if isMetadataNote("") {
		t.Error("empty note must not be metadata")
	}
	if isMetadataNote("error: provider protocol violation") {
		t.Error("chat error note must not be metadata")
	}
	if isMetadataNote("some other note") {
		t.Error("unrelated note must not be metadata")
	}
}

// TestApplyProviderCallMetadataVsUnknownChat pins the cost-accounting split: a
// /models metadata GET (successful or failed) is counted under metadata_calls /
// metadata_failed and NEVER increments unknown-cost completion accounting, while a
// genuine chat completion whose cost is unknown still increments
// UnknownCostCalls (which fails the cost proof centrally) and contributes tokens.
func TestApplyProviderCallMetadataVsUnknownChat(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	tk := func(note string, cost provider.CostSource, tokens int, model string) store.ProviderCall {
		return store.ProviderCall{
			Model:      model,
			Usage:      provider.Usage{PromptTokens: tokens, TotalTokens: tokens},
			CostSource: cost,
			Note:       note,
			StartedAt:  now,
			FinishedAt: now.Add(10 * time.Millisecond),
		}
	}

	m := loadreport.Metrics{}
	var windows []loadreport.Interval
	var lat []float64

	// Unknown-cost chat completion: MUST count as an unknown-cost call.
	if n := applyProviderCall(&m, tk("", provider.CostSourceUnknown, 10, "m1"), &windows, &lat); n != 1 {
		t.Fatalf("chat call returned %d rows, want 1", n)
	}
	// Successful metadata: counted as metadata, NOT unknown cost.
	if n := applyProviderCall(&m, tk("models metadata", provider.CostSourceUnknown, 0, "m1"), &windows, &lat); n != 1 {
		t.Fatalf("metadata success returned %d rows, want 1", n)
	}
	// Failed metadata: counted as metadata + metadata_failed, NOT unknown cost.
	if n := applyProviderCall(&m, tk("models metadata error: status 500", provider.CostSourceUnknown, 0, ""), &windows, &lat); n != 1 {
		t.Fatalf("metadata failure returned %d rows, want 1", n)
	}
	// Failed chat attempt (CostSourceUnknown, "error:" note): already accounted in
	// requests_failed, carries no billable cost. Must contribute its busy window
	// but NOT UnknownCostCalls, NOT unknown-cost USD, and NOT tokens.
	if n := applyProviderCall(&m, tk("error: provider: request: context canceled", provider.CostSourceUnknown, 10, "m1"), &windows, &lat); n != 1 {
		t.Fatalf("failed chat call returned %d rows, want 1", n)
	}

	if m.MetadataCalls != 2 {
		t.Errorf("MetadataCalls = %d, want 2", m.MetadataCalls)
	}
	if m.MetadataFailed != 1 {
		t.Errorf("MetadataFailed = %d, want 1", m.MetadataFailed)
	}
	// Only the one genuine unknown-cost CHAT completion counts; the two metadata
	// calls and the FAILED chat attempt must never inflate UnknownCostCalls or
	// fail the cost proof.
	if m.UnknownCostCalls != 1 {
		t.Errorf("UnknownCostCalls = %d, want 1 (only the unknown succeeded chat completion)", m.UnknownCostCalls)
	}
	if m.UnknownCostUSD != 0 {
		t.Errorf("UnknownCostUSD = %v, want 0 (failed attempt has no cost)", m.UnknownCostUSD)
	}
	// Only the unknown succeeded chat completion contributes tokens; the failed
	// chat attempt contributes none.
	if m.PromptTokens != 10 {
		t.Errorf("PromptTokens = %d, want 10 (only the unknown succeeded chat contributes tokens)", m.PromptTokens)
	}
	// All four calls contribute busy/overlap windows; only the succeeded chat
	// contributes latency.
	if len(windows) != 4 {
		t.Errorf("windows = %d, want 4", len(windows))
	}
	if len(lat) != 1 {
		t.Errorf("latency samples = %d, want 1 (succeeded chat only)", len(lat))
	}
}

// persistenceDegradation is the pure exit-code decision for persistence counters,
// so the following deterministic tests exercise it without any paid/live provider.

// TestPersistenceDegradationCleanReturnsZero proves a clean run (both counters
// zero) contributes the zero exit code and no diagnostic.
func TestPersistenceDegradationCleanReturnsZero(t *testing.T) {
	code, diag := persistenceDegradation(loadreport.Metrics{})
	if code != 0 {
		t.Fatalf("clean persistence code = %d, want 0 (exitOK)", code)
	}
	if diag != "" {
		t.Fatalf("clean persistence diag = %q, want empty", diag)
	}
}

// TestPersistenceDegradationEventNonzeroExitsRun proves a nonzero event counter
// drives the run to exitRun with a diagnostic naming the event loss.
func TestPersistenceDegradationEventNonzeroExitsRun(t *testing.T) {
	code, diag := persistenceDegradation(loadreport.Metrics{EventPersistenceFailures: 2})
	if code != exitRun {
		t.Fatalf("event degradation code = %d, want exitRun(%d)", code, exitRun)
	}
	if !strings.Contains(diag, "2") || !strings.Contains(diag, "event") {
		t.Fatalf("event degradation diag = %q, want to state 2 event(s)", diag)
	}
	if !strings.Contains(diag, "event_persistence_failures") {
		t.Fatalf("event degradation diag = %q, missing event_persistence_failures field name", diag)
	}
}

// TestPersistenceDegradationResourceNonzeroExitsRun proves a nonzero resource-sample
// counter alone also drives the run to exitRun with a diagnostic naming the loss.
func TestPersistenceDegradationResourceNonzeroExitsRun(t *testing.T) {
	code, diag := persistenceDegradation(loadreport.Metrics{ResourceSamplePersistenceFailures: 1})
	if code != exitRun {
		t.Fatalf("resource degradation code = %d, want exitRun(%d)", code, exitRun)
	}
	if !strings.Contains(diag, "1") || !strings.Contains(diag, "resource sample") {
		t.Fatalf("resource degradation diag = %q, want to state 1 resource sample(s)", diag)
	}
	if !strings.Contains(diag, "resource_sample_persistence_failures") {
		t.Fatalf("resource degradation diag = %q, missing resource_sample_persistence_failures field name", diag)
	}
}

// TestPersistenceDegradationBothNonzeroExitsRun proves that when both counters are
// nonzero the run still exits non-zero (exitRun stays the decision) and the
// diagnostic reports both losses.
func TestPersistenceDegradationBothNonzeroExitsRun(t *testing.T) {
	code, diag := persistenceDegradation(loadreport.Metrics{
		EventPersistenceFailures:          1,
		ResourceSamplePersistenceFailures: 3,
	})
	if code != exitRun {
		t.Fatalf("both-degradation code = %d, want exitRun(%d)", code, exitRun)
	}
	if !strings.Contains(diag, "1") || !strings.Contains(diag, "3") {
		t.Fatalf("both-degradation diag = %q, want to state 1 event and 3 resource samples", diag)
	}
}
