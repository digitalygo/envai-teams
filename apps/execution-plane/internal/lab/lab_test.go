package lab

import (
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/metrics"
	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/msg"
	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/store"
)

// Deterministic local tests only — they never touch the provider, never simulate
// a tool call or an LLM response, and never create a fake Client. The live
// acceptance suite (//go:build live) exercises the real OpenRouter path.

func TestNewTaskIDShape(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 200; i++ {
		id := newTaskID()
		if !validTaskID.MatchString(id) {
			t.Fatalf("newTaskID()=%q does not match the canonical task id shape", id)
		}
		if len(id) > maxIDLen {
			t.Fatalf("task id %q exceeds max length %d", id, maxIDLen)
		}
		if seen[id] {
			t.Fatalf("duplicate task id %q", id)
		}
		seen[id] = true
	}
}

func TestSessionIDValidation(t *testing.T) {
	valid := []string{"live_s1", "chat_123", "a-b_c.d", "IDENT"}
	for _, v := range valid {
		if !validSessionID.MatchString(v) {
			t.Errorf("expected %q to be a valid session id", v)
		}
	}
	invalid := []string{"", "bad id", "a\nb", "x" + strings.Repeat("y", 200)}
	for _, v := range invalid {
		if validSessionID.MatchString(v) {
			t.Errorf("expected %q to be rejected as a session id", v)
		}
	}
}

func TestBudgetReserveEnforcesCap(t *testing.T) {
	m := metrics.New()
	// Request cap: exactly 2 requests can be reserved; the 3rd is refused atomically.
	b := newBudget(2, 10, m)
	for i := 0; i < 2; i++ {
		if err := b.reserve(); err != nil {
			t.Fatalf("reserve %d should be allowed within cap 2: %v", i+1, err)
		}
	}
	if err := b.reserve(); err == nil {
		t.Fatal("expected budget refusal at the 3rd reserve (cap 2)")
	}

	// Cost cap: accumulated cost at/above the cap refuses before the next request.
	m2 := metrics.New()
	b2 := newBudget(5, 0.001, m2)
	m2.AddCost(0.002) // exceeds the 0.001 cap
	if err := b2.reserve(); err == nil {
		t.Fatal("expected budget refusal when accumulated cost reaches/exceeds cap")
	}
}

func TestBudgetReserveConcurrentAtomic(t *testing.T) {
	// With a request cap and many concurrent reserves, exactly cap reservations
	// succeed and never more — the cap is enforced atomically under concurrency.
	m := metrics.New()
	const cap = 16
	b := newBudget(cap, 1e6, m)
	const callers = 64
	var wg sync.WaitGroup
	var ok atomic.Int64
	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if b.reserve() == nil {
				ok.Add(1)
			}
		}()
	}
	wg.Wait()
	if got := ok.Load(); got != cap {
		t.Fatalf("concurrent reserves succeeded = %d, want exactly %d", got, cap)
	}
}

func TestBudgetRejectsPositiveCapsRequired(t *testing.T) {
	// Budgets must be positive hard limits (config.Validate rejects <= 0). A
	// zero request cap refuses every reservation; a zero cost cap refuses at once.
	m := metrics.New()
	b := newBudget(0, 100, m)
	if err := b.reserve(); err == nil {
		t.Fatal("zero request cap should refuse every reservation")
	}
	m2 := metrics.New()
	b2 := newBudget(100, 0, m2)
	if err := b2.reserve(); err == nil {
		t.Fatal("zero cost cap should refuse the first reservation")
	}
}

func TestFileToolErrorStructuredCodes(t *testing.T) {
	text, code := fileToolError(store.ErrFileExists)
	if code != "file_exists" || !strings.Contains(text, `"file_exists"`) {
		t.Errorf("file_exists mapping wrong: code=%q text=%q", code, text)
	}
	text, code = fileToolError(store.ErrFileNotFound)
	if code != "file_not_found" || !strings.Contains(text, `"file_not_found"`) {
		t.Errorf("file_not_found mapping wrong: code=%q text=%q", code, text)
	}
}

func TestResourceSampleBestEffort(t *testing.T) {
	rs := sampleResources()
	if rs.Goroutines < 1 {
		t.Errorf("sample goroutines = %d, want >= 1", rs.Goroutines)
	}
	if rs.HeapAlloc < 0 {
		t.Errorf("negative heap alloc: %d", rs.HeapAlloc)
	}
	if rs.TotalAlloc < 0 {
		t.Errorf("negative total alloc: %d", rs.TotalAlloc)
	}
	if rs.RSS < 0 || rs.RSSHighWater < 0 || rs.CPUUser < 0 || rs.CPUSystem < 0 {
		t.Errorf("negative resource metric: rss=%d hwm=%d cpu=(%v,%v)", rs.RSS, rs.RSSHighWater, rs.CPUUser, rs.CPUSystem)
	}
	if rs.TotalAlloc < rs.HeapAlloc {
		t.Errorf("TotalAlloc (%d) < HeapAlloc (%d), impossible", rs.TotalAlloc, rs.HeapAlloc)
	}
}

func TestRedactDoesNotLeakSecret(t *testing.T) {
	secret := "sk-test-secret-value"
	in := "prefix sk-test-secret-value suffix"
	if out := msg.Redact(in, secret); strings.Contains(out, secret) {
		t.Errorf("secret leaked in redacted output: %q", out)
	}
}
