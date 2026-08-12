package loadreport

import (
	"encoding/json"
	"sort"
	"strings"
	"time"
)

// Metrics is the numeric aggregation for one batch (or for the whole-run
// totals). Every field is present under its snake_case JSON name; fields that
// cannot be computed honestly are rendered as null (pointer) rather than an
// invented zero.
type Metrics struct {
	RequestsAttempted int `json:"requests_attempted"`
	RequestsSucceeded int `json:"requests_succeeded"`
	RequestsFailed    int `json:"requests_failed"`

	// MetadataCalls / MetadataFailed count the non-completion /models metadata
	// GETs (successful and failed) reported separately from billed chat
	// completions. They are reported but never treated as unknown billed-completion
	// cost, so a metadata call can never invalidate the cost proof.
	MetadataCalls  int `json:"metadata_calls"`
	MetadataFailed int `json:"metadata_failed"`

	SessionsCompleted int `json:"sessions_completed"`
	SessionsFailed    int `json:"sessions_failed"`

	TasksCompleted int `json:"tasks_completed"`
	TasksCancelled int `json:"tasks_cancelled"`

	ProviderConcurrencyPeak int `json:"provider_concurrency_peak"`

	// LatencyP50 / LatencyP95 are milliseconds, null when no provider call window
	// is persisted for the scope.
	LatencyP50 *float64 `json:"latency_p50"`
	LatencyP95 *float64 `json:"latency_p95"`

	PromptTokens     int64 `json:"prompt_tokens"`
	CompletionTokens int64 `json:"completion_tokens"`
	ReasoningTokens  int64 `json:"reasoning_tokens"`
	TotalTokens      int64 `json:"total_tokens"`

	ActualCostUSD    float64  `json:"actual_cost_usd"`
	EstimatedCostUSD float64  `json:"estimated_cost_usd"`
	UnknownCostUSD   float64  `json:"unknown_cost_usd"`
	UnknownCostCalls int      `json:"unknown_cost_calls"`
	CostSource       []string `json:"cost_source"`
	Providers        []string `json:"providers"`
	Model            string   `json:"model"`

	// EventPersistenceFailures / ResourceSamplePersistenceFailures are best-effort
	// persistence degradation counters sourced from the metrics snapshot delta:
	// the number of timeline events (task.*, background_*, provider_*, task.rejected)
	// and resource samples respectively that the store could not append/record for
	// this scope. They are monotonic counters, so a scope delta is that scope's own
	// loss. Any nonzero persistence-failure total invalidates the run as clean
	// evidence, so consumers must fail non-zero on them rather than treating a
	// silently degraded history as a verified load proof.
	EventPersistenceFailures          int `json:"event_persistence_failures"`
	ResourceSamplePersistenceFailures int `json:"resource_sample_persistence_failures"`
}

// Batch is one run's worth of a single CSV batch size (e.g. 1, then 10, then 25).
type Batch struct {
	Scenario          string  `json:"scenario"`
	BatchIndex        int     `json:"batch_index"`
	SessionsRequested int     `json:"sessions_requested"`
	StartedAt         string  `json:"started_at"`
	FinishedAt        string  `json:"finished_at"`
	DurationTotalMS   int64   `json:"duration_total_ms"`
	Metrics           Metrics `json:"metrics"`
}

// Resources captures runtime/process resource samples as before/peak/after
// deltas. Goroutine and heap counts always come from the Go runtime and are
// always present; RSS and CPU read the Linux /proc filesystem and are null when
// that data is unavailable rather than being silently reported as zero.
type Resources struct {
	GoroutinesBefore int64 `json:"goroutines_before"`
	GoroutinesPeak   int64 `json:"goroutines_peak"`
	GoroutinesAfter  int64 `json:"goroutines_after"`

	HeapAllocBefore int64 `json:"heap_alloc_before"`
	HeapAllocPeak   int64 `json:"heap_alloc_peak"`
	HeapAllocAfter  int64 `json:"heap_alloc_after"`

	RSSBefore *int64 `json:"rss_before"`
	RSSPeak   *int64 `json:"rss_peak"`
	RSSAfter  *int64 `json:"rss_after"`

	// CPUUserSeconds / CPUSystemSeconds are run DELTAS (after-before) computed
	// from /proc cumulative CPU times, not the raw cumulative process CPU.
	CPUUserSeconds   *float64 `json:"cpu_user_seconds"`
	CPUSystemSeconds *float64 `json:"cpu_system_seconds"`

	LinuxProcAvailable bool `json:"linux_proc_available"`

	// Persisted resource-sample aggregation from the on-disk resource_samples
	// table (recorded at provider boundaries and terminal transitions).
	SampleCount             int    `json:"sample_count"`
	GoroutinesPeakPersisted int64  `json:"goroutines_peak_persisted"`
	HeapAllocPeakPersisted  int64  `json:"heap_alloc_peak_persisted"`
	RSSPeakPersisted        *int64 `json:"rss_peak_persisted"`
}

// LocalOverhead contrasts the driver/run wall time with the real provider busy
// time (the UNION of persisted provider-call windows, so overlapping parallel
// windows are never double-counted). It deliberately does NOT present the
// residual as a pure local Go driver overhead: that residual (wall minus union)
// mixes remote provider scheduling time, harness polling, orchestration and local
// work, so it is labeled non_provider_wall_ms only. IsolatedLocalGoOverheadMS is
// nullable (JSON null) because the local Go driver overhead is NOT independently
// isolated from those other components; the Note states this explicitly.
type LocalOverhead struct {
	ProviderWindowSumMS       int64  `json:"provider_window_sum_ms"`
	ProviderBusyUnionMS       int64  `json:"provider_busy_union_ms"`
	NonProviderWallMS         int64  `json:"non_provider_wall_ms"`
	IsolatedLocalGoOverheadMS *int64 `json:"isolated_local_go_overhead_ms"`
	Note                      string `json:"note"`
}

// Report is the top-level JSON document written atomically to disk.
type Report struct {
	Scenario                 string        `json:"scenario"`
	StartedAt                string        `json:"started_at"`
	FinishedAt               string        `json:"finished_at"`
	DurationTotalMS          int64         `json:"duration_total_ms"`
	Batches                  []Batch       `json:"batches"`
	Totals                   Metrics       `json:"totals"`
	Resources                Resources     `json:"resources"`
	LocalOverhead            LocalOverhead `json:"local_overhead"`
	UnprovenAssumptions      []string      `json:"unproven_assumptions"`
	Errors                   []string      `json:"errors"`
	OrchestratorsRequested   int           `json:"orchestrators_requested"`
	SubagentsPerOrchestrator int           `json:"subagents_per_orchestrator"`
}

// addAccumulates another Metrics into m in place. Slices for cost source and
// providers are merged (deduplicated) so a totals row lists every distinct
// source/provider observed.
func (m *Metrics) addAcc(other Metrics) {
	m.RequestsAttempted += other.RequestsAttempted
	m.RequestsSucceeded += other.RequestsSucceeded
	m.RequestsFailed += other.RequestsFailed
	m.MetadataCalls += other.MetadataCalls
	m.MetadataFailed += other.MetadataFailed
	m.SessionsCompleted += other.SessionsCompleted
	m.SessionsFailed += other.SessionsFailed
	m.TasksCompleted += other.TasksCompleted
	m.TasksCancelled += other.TasksCancelled
	if other.ProviderConcurrencyPeak > m.ProviderConcurrencyPeak {
		m.ProviderConcurrencyPeak = other.ProviderConcurrencyPeak
	}
	if other.LatencyP50 != nil && m.LatencyP50 == nil {
		v := *other.LatencyP50
		m.LatencyP50 = &v
	}
	if other.LatencyP95 != nil && m.LatencyP95 == nil {
		v := *other.LatencyP95
		m.LatencyP95 = &v
	}
	m.PromptTokens += other.PromptTokens
	m.CompletionTokens += other.CompletionTokens
	m.ReasoningTokens += other.ReasoningTokens
	m.TotalTokens += other.TotalTokens
	m.ActualCostUSD += other.ActualCostUSD
	m.EstimatedCostUSD += other.EstimatedCostUSD
	m.UnknownCostUSD += other.UnknownCostUSD
	m.UnknownCostCalls += other.UnknownCostCalls
	m.EventPersistenceFailures += other.EventPersistenceFailures
	m.ResourceSamplePersistenceFailures += other.ResourceSamplePersistenceFailures
	m.Model = other.Model
	m.CostSource = mergeStrings(m.CostSource, other.CostSource)
	m.Providers = mergeStrings(m.Providers, other.Providers)
}

// mergeStrings returns the union of two string slices preserving order and
// dropping duplicates.
func mergeStrings(a, b []string) []string {
	seen := make(map[string]struct{}, len(a)+len(b))
	var out []string
	for _, s := range append(append([]string{}, a...), b...) {
		if s == "" {
			continue
		}
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out
}

// DurationMS returns the whole milliseconds between two times.
func DurationMS(from, to time.Time) int64 {
	if to.Before(from) {
		return 0
	}
	return to.Sub(from).Milliseconds()
}

// MarshalPretty returns an indented JSON encoding of the report.
func (r *Report) MarshalPretty() ([]byte, error) {
	return json.MarshalIndent(r, "", "  ")
}

// SortStrings sorts a string slice in place and returns it (for deterministic
// providers/cost_source output).
func SortStrings(s []string) []string { sort.Strings(s); return s }

// UniqueStrings returns the deduplicated, order-preserving copy of s, dropping
// empty strings, so repeated provider models / cost sources collapse into one
// entry. It is pure and unit-testable without I/O.
func UniqueStrings(s []string) []string { return mergeStrings(nil, s) }

// NoteJoined joins a note and a list of explicit limitations into one readable
// string. It is a pure helper so tests can assert the local-overhead note text
// without the driver's I/O.
func NoteJoined(note string, limitations []string) string {
	if len(limitations) == 0 {
		return note
	}
	return note + " " + strings.Join(limitations, "; ")
}
