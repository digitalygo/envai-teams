package loadreport

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestMetricsAdd(t *testing.T) {
	a := Metrics{
		RequestsAttempted: 10, RequestsSucceeded: 9, RequestsFailed: 1,
		SessionsCompleted: 9, SessionsFailed: 1,
		TasksCompleted: 12, TasksCancelled: 2,
		ProviderConcurrencyPeak: 4,
		PromptTokens:            100, CompletionTokens: 50, ReasoningTokens: 10, TotalTokens: 160,
		ActualCostUSD: 0.001, EstimatedCostUSD: 0.002,
		EventPersistenceFailures:          3,
		ResourceSamplePersistenceFailures: 1,
		CostSource:                        []string{"reported"}, Providers: []string{"deepseek/xyz"},
	}
	b := Metrics{
		RequestsAttempted: 5, RequestsSucceeded: 5,
		SessionsCompleted:       5,
		TasksCompleted:          6,
		ProviderConcurrencyPeak: 2,
		PromptTokens:            20, CompletionTokens: 10, TotalTokens: 30,
		ActualCostUSD:                     0.0005,
		EventPersistenceFailures:          2,
		ResourceSamplePersistenceFailures: 1,
		CostSource:                        []string{"reported"}, Providers: []string{"deepseek/xyz"},
	}
	a.addAcc(b)
	if a.RequestsAttempted != 15 || a.RequestsSucceeded != 14 || a.RequestsFailed != 1 {
		t.Fatalf("request aggregates wrong: %+v", a)
	}
	if a.SessionsCompleted != 14 || a.SessionsFailed != 1 {
		t.Fatalf("session aggregates wrong: %+v", a)
	}
	if a.TasksCompleted != 18 || a.TasksCancelled != 2 {
		t.Fatalf("task aggregates wrong: %+v", a)
	}
	if a.ProviderConcurrencyPeak != 4 {
		t.Fatalf("peak should keep max, got %d", a.ProviderConcurrencyPeak)
	}
	if a.PromptTokens != 120 || a.CompletionTokens != 60 || a.ReasoningTokens != 10 || a.TotalTokens != 190 {
		t.Fatalf("token aggregates wrong: %+v", a)
	}
	if a.ActualCostUSD != 0.0015 || a.EstimatedCostUSD != 0.002 {
		t.Fatalf("cost aggregates wrong: %+v", a)
	}
	// Persistence-degradation counters aggregate additively (3+2 and 1+1).
	if a.EventPersistenceFailures != 5 || a.ResourceSamplePersistenceFailures != 2 {
		t.Fatalf("persistence-degradation aggregates wrong: %+v", a)
	}
	if len(a.CostSource) != 1 || len(a.Providers) != 1 {
		t.Fatalf("dedupe failed: %+v", a)
	}
	if a.LatencyP50 != nil {
		// Only first assignment sets latency; second caller's nil must not overwrite.
		t.Fatal("LatencyP50 should stay nil when both inputs nil")
	}
}

func TestMergeStringsDedup(t *testing.T) {
	want := []string{"a", "b", "c"}
	got := mergeStrings([]string{"a", "b"}, []string{"b", "c", "b"})
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("mergeStrings = %v, want %v", got, want)
	}
	if !reflect.DeepEqual(SortStrings([]string{"z", "a"}), []string{"a", "z"}) {
		t.Fatal("SortStrings failed")
	}
}

func TestNoteJoined(t *testing.T) {
	if got := NoteJoined("base", nil); got != "base" {
		t.Fatalf("NoteJoined no limitations = %q", got)
	}
	got := NoteJoined("base", []string{"lim A", "lim B"})
	if got != "base lim A; lim B" {
		t.Fatalf("NoteJoined = %q", got)
	}
}

func writeTempReport(t *testing.T, data []byte) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "report.json")
	if err := WriteFileAtomic(path, data); err != nil {
		t.Fatalf("WriteFileAtomic: %v", err)
	}
	return path
}

func TestWriteFileAtomicCreatesAndOverwrites(t *testing.T) {
	path := writeTempReport(t, []byte("{\"a\":1}"))
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	var v map[string]int
	if err := json.Unmarshal(got, &v); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if v["a"] != 1 {
		t.Fatalf("content = %v", v)
	}
	// Overwrite atomically.
	if err := WriteFileAtomic(path, []byte("{\"b\":2}")); err != nil {
		t.Fatalf("overwrite: %v", err)
	}
	got2, _ := os.ReadFile(path)
	var v2 map[string]int
	if err := json.Unmarshal(got2, &v2); err != nil {
		t.Fatalf("re-unmarshal: %v", err)
	}
	if v2["b"] != 2 {
		t.Fatalf("overwritten content = %v", v2)
	}
	// No leftover temp files.
	matches, _ := filepath.Glob(filepath.Join(filepath.Dir(path), ".lab-report-*.tmp"))
	if len(matches) != 0 {
		t.Fatalf("leftover temp files: %v", matches)
	}
}

func TestReportMarshalPretty(t *testing.T) {
	r := &Report{Scenario: "s", Batches: []Batch{{BatchIndex: 0, Metrics: Metrics{}}}}
	b, err := r.MarshalPretty()
	if err != nil {
		t.Fatal(err)
	}
	if len(b) == 0 {
		t.Fatal("empty marshal")
	}
	// Top-level required keys present.
	keys := []string{"scenario", "started_at", "finished_at", "batches", "totals", "resources", "local_overhead", "unproven_assumptions", "errors"}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(b, &obj); err != nil {
		t.Fatal(err)
	}
	for _, k := range keys {
		if _, ok := obj[k]; !ok {
			t.Fatalf("report missing key %q", k)
		}
	}
	// Metrics required fields (including unknown-cost accounting) present.
	mKeys := []string{"requests_attempted", "requests_succeeded", "requests_failed", "sessions_completed",
		"sessions_failed", "tasks_completed", "tasks_cancelled", "provider_concurrency_peak",
		"latency_p50", "latency_p95", "prompt_tokens", "completion_tokens", "reasoning_tokens",
		"total_tokens", "actual_cost_usd", "estimated_cost_usd", "unknown_cost_usd", "unknown_cost_calls",
		"cost_source", "providers", "model", "event_persistence_failures", "resource_sample_persistence_failures"}
	var tot map[string]json.RawMessage
	if err := json.Unmarshal(obj["totals"], &tot); err != nil {
		t.Fatal(err)
	}
	for _, k := range mKeys {
		if _, ok := tot[k]; !ok {
			t.Fatalf("totals missing key %q", k)
		}
	}
	// Resources required fields (persisted aggregation + honest RSS nulls) present.
	rKeys := []string{"goroutines_before", "goroutines_peak", "goroutines_after", "heap_alloc_before",
		"heap_alloc_peak", "heap_alloc_after", "rss_before", "rss_peak", "rss_after", "cpu_user_seconds",
		"cpu_system_seconds", "linux_proc_available", "sample_count", "goroutines_peak_persisted",
		"heap_alloc_peak_persisted", "rss_peak_persisted"}
	var res map[string]json.RawMessage
	if err := json.Unmarshal(obj["resources"], &res); err != nil {
		t.Fatal(err)
	}
	for _, k := range rKeys {
		if _, ok := res[k]; !ok {
			t.Fatalf("resources missing key %q", k)
		}
	}
}

// TestMetricsUnknownCostFalsey confirms unknown fields serialize as real zeros
// and that a null pointer field (latency) renders as JSON null, not a missing
// key or invented zero.
func TestMetricsNullAndZeroPresent(t *testing.T) {
	m := Metrics{}
	b, _ := json.Marshal(m)
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(b, &obj); err != nil {
		t.Fatal(err)
	}
	if string(obj["latency_p50"]) != "null" {
		t.Errorf("latency_p50 = %s, want null", obj["latency_p50"])
	}
	if string(obj["unknown_cost_calls"]) != "0" {
		t.Errorf("unknown_cost_calls = %s, want 0", obj["unknown_cost_calls"])
	}
}

// TestMetadataAccountingSerializesAndAdds confirms that metadata (non-completion
// /models GET) counts are reported separately under metadata_calls / metadata_failed
// and never mixed into unknown-cost completion accounting.
func TestMetadataAccountingSerializesAndAdds(t *testing.T) {
	m := Metrics{MetadataCalls: 3, MetadataFailed: 1, UnknownCostCalls: 2}
	b, _ := json.Marshal(m)
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(b, &obj); err != nil {
		t.Fatal(err)
	}
	if string(obj["metadata_calls"]) != "3" || string(obj["metadata_failed"]) != "1" {
		t.Errorf("metadata fields wrong: calls=%s failed=%s", obj["metadata_calls"], obj["metadata_failed"])
	}

	other := Metrics{MetadataCalls: 2, MetadataFailed: 1, UnknownCostCalls: 1}
	m.addAcc(other)
	if m.MetadataCalls != 5 || m.MetadataFailed != 2 {
		t.Errorf("addAcc metadata = calls %d / failed %d, want 5 / 2", m.MetadataCalls, m.MetadataFailed)
	}
	// Unknown-cost completion accounting stays independent of metadata counts.
	if m.UnknownCostCalls != 3 {
		t.Errorf("UnknownCostCalls = %d, want 3 (unaffected by metadata)", m.UnknownCostCalls)
	}
}

// TestPersistenceDegradationSerializesAndAdds pins that the persistence-degradation
// counters (event_persistence_failures / resource_sample_persistence_failures)
// serialize under their snake_case JSON names as real zeros when unused and
// aggregate additively (never peak/max), so a totals row is the exact sum of its
// batch deltas and a nonzero value surfaces in the final JSON.
func TestPersistenceDegradationSerializesAndAdds(t *testing.T) {
	m := Metrics{EventPersistenceFailures: 3, ResourceSamplePersistenceFailures: 1}
	b, _ := json.Marshal(m)
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(b, &obj); err != nil {
		t.Fatal(err)
	}
	if string(obj["event_persistence_failures"]) != "3" {
		t.Errorf("event_persistence_failures = %s, want 3", obj["event_persistence_failures"])
	}
	if string(obj["resource_sample_persistence_failures"]) != "1" {
		t.Errorf("resource_sample_persistence_failures = %s, want 1", obj["resource_sample_persistence_failures"])
	}

	// Additive aggregation: batch deltas sum exactly into a totals row.
	other := Metrics{EventPersistenceFailures: 2, ResourceSamplePersistenceFailures: 1}
	m.addAcc(other)
	if m.EventPersistenceFailures != 5 || m.ResourceSamplePersistenceFailures != 2 {
		t.Errorf("addAcc persistence-degradation = events %d / samples %d, want 5 / 2",
			m.EventPersistenceFailures, m.ResourceSamplePersistenceFailures)
	}

	// Zero values serialize as real zeros (JSON field present, not null/missing).
	zero := Metrics{}
	zb, _ := json.Marshal(zero)
	var zobj map[string]json.RawMessage
	if err := json.Unmarshal(zb, &zobj); err != nil {
		t.Fatal(err)
	}
	if string(zobj["event_persistence_failures"]) != "0" {
		t.Errorf("zero event_persistence_failures = %s, want 0", zobj["event_persistence_failures"])
	}
	if string(zobj["resource_sample_persistence_failures"]) != "0" {
		t.Errorf("zero resource_sample_persistence_failures = %s, want 0", zobj["resource_sample_persistence_failures"])
	}
}
