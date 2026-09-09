package main

// HTTP / session / prompt / model-verification helpers for the subagent-lab-load
// driver. This file owns the real HTTP calls against the booted lab's /lab/v1
// API, the deterministic per-session prompts, the task/file/marker session proof,
// and central provider-model verification. It performs live lab HTTP calls at
// run time but no external service calls of its own.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab"
	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/loadreport"
	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/metrics"
	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/msg"
	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/store"
)

type sessionView struct {
	ID       string        `json:"id"`
	Status   string        `json:"status"`
	Messages []messageView `json:"messages"`
	Tasks    []string      `json:"tasks"`
}

type messageView struct {
	Role      string `json:"role"`
	Content   string `json:"content"`
	Synthetic bool   `json:"synthetic"`
}

const maxLocalResponseBytes = 4 << 20

func doJSON(ctx context.Context, client *http.Client, method, url string, body io.Reader, want int) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return nil, 0, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxLocalResponseBytes+1))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	if len(data) > maxLocalResponseBytes {
		return nil, resp.StatusCode, fmt.Errorf("local lab response exceeds %d-byte cap", maxLocalResponseBytes)
	}
	if resp.StatusCode != want {
		return data, resp.StatusCode, fmt.Errorf("unexpected status %d (want %d): %s", resp.StatusCode, want, boundDiag(string(data)))
	}
	return data, resp.StatusCode, nil
}

// boundDiag renders a diagnostic-safe, bounded rendering of an untrusted HTTP
// body for error messages: control characters are stripped and the text is
// truncated on a UTF-8 rune boundary (never splitting a multi-byte rune, so the
// result is always valid UTF-8) so a huge or hostile body can never be dumped
// into an error/report.
func boundDiag(s string) string {
	s = msg.SanitizeDiagnostic(s)
	if len(s) > 512 {
		s = runeTruncatePrefix(s, 512) + "…[truncated]"
	}
	return s
}

// runeTruncatePrefix returns the longest prefix of s whose byte length is
// <= maxBytes and ends on a UTF-8 rune boundary, so truncation can never create
// invalid UTF-8.
func runeTruncatePrefix(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	i := maxBytes
	for i > 0 && !utf8.RuneStart(s[i]) {
		i--
	}
	return s[:i]
}

func buildPrompt(k, subagents int, background bool) string {
	if background {
		// Background stays single-delegation (child index 0) regardless of
		// -subagents: the parent starts ONE background task, replies immediately,
		// then reacts to the background notification.
		return fmt.Sprintf(
			`You are the orchestrator in a lab load scenario (session %d, mode background).
Use delegate_task EXACTLY ONCE with background=true, subagent_type "general".
The child MUST create_file path %q content %q and return a final output containing %q.
Immediately after starting, WITHOUT waiting, reply with a short message that MUST include the marker "BACKGROUND_STARTED". Do NOT poll for the task.
Later you will receive a background notification. After receiving it, produce a second final message that MUST include the marker %q and mention the file path %q.`,
			k, filePath(k, 0), fileContent(k, 0), childMarker(k, 0), doneMarkerFor(k, true), filePath(k, 0))
	}
	// Foreground: emit EXACTLY N delegate_task calls, ALL in one assistant turn,
	// each foreground (background false/omitted), subagent_type "general". The
	// parent uses no file tools itself. Each child i (0..N-1) creates its own file
	// and returns its own child done marker; after all children complete the
	// parent replies with a single final message ending in the parent done marker.
	var b strings.Builder
	fmt.Fprintf(&b, "You are the orchestrator in a lab load scenario (session %d, mode foreground).\n", k)
	fmt.Fprintf(&b, "Use delegate_task EXACTLY %d time(s), ALL in ONE single assistant turn, each foreground (background must be false or omitted), subagent_type \"general\". Do not use any file tools yourself and do not call delegate_task more than %d time(s) in total.\n", subagents, subagents)
	for i := 0; i < subagents; i++ {
		// Prescribe the exact compact delegation arguments for every child so
		// output size and variance stay low under load.
		fmt.Fprintf(&b, "Child %d: delegate_task(description=\"child %d\", prompt=\"Use create_file to create %s with content %s, then reply exactly %s.\", subagent_type=\"general\", background=false).\n",
			i, i, filePath(k, i), fileContent(k, i), childMarker(k, i))
	}
	fmt.Fprintf(&b, "After ALL %d children complete, synthesize their results and reply with a single final message ending with the marker %q.\n", subagents, doneMarkerFor(k, false))
	fmt.Fprintf(&b, "If a delegate_task call returns an error result, re-issue exactly that one delegation once (this does not count as an extra delegation).\n")
	return b.String()
}

// doneMarkerFor returns the marker that proves the parent completed the turn for
// the given mode.
func doneMarkerFor(k int, background bool) string {
	if background {
		return fmt.Sprintf("LD_%d_BG_COMPLETED", k)
	}
	return fmt.Sprintf("LD_%d_DONE", k)
}

func filePath(k, i int) string    { return fmt.Sprintf("/ld/%d/%d/child_note.txt", k, i) }
func fileContent(k, i int) string { return fmt.Sprintf("LD_%d_S%d_CHILD_MARKER", k, i) }
func childMarker(k, i int) string { return fmt.Sprintf("LD_%d_S%d_CHILD_DONE", k, i) }
func sessionID(batch, k int) string {
	return fmt.Sprintf("ld_b%d_k%d", batch, k)
}

// runSession drives one real session to completion and runs the task/file proof.
func runSession(ctx context.Context, client *http.Client, base string, l *lab.Lab,
	batch, k int, background bool, subagents int, timeout time.Duration) error {
	sid := sessionID(batch, k)
	marker := doneMarkerFor(k, background)

	resp, _, err := doJSON(ctx, client, http.MethodPost, base+"/lab/v1/sessions", strings.NewReader(
		fmt.Sprintf(`{"workspace_id":"wsp_lab_load","chat_id":%q}`, sid)), http.StatusCreated)
	if err != nil {
		return fmt.Errorf("create session: %w", err)
	}
	_ = resp
	body := fmt.Sprintf(`{"content":%q}`, buildPrompt(k, subagents, background))
	if _, _, err := doJSON(ctx, client, http.MethodPost, base+"/lab/v1/sessions/"+sid+"/messages",
		strings.NewReader(body), http.StatusOK); err != nil {
		return fmt.Errorf("post message: %w", err)
	}

	// Wait for the session to reach completed AND contain the done marker in a
	// non-user, non-synthetic message.
	deadline := time.Now().Add(timeout)
	var sv sessionView
	poll := time.NewTicker(800 * time.Millisecond)
	defer poll.Stop()
	for {
		select {
		case <-ctx.Done():
			return fmt.Errorf("context cancelled while waiting for session %s: %w", sid, ctx.Err())
		case <-poll.C:
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("session %s did not complete within %s", sid, timeout)
		}
		data, _, err := doJSON(ctx, client, http.MethodGet, base+"/lab/v1/sessions/"+sid, nil, http.StatusOK)
		if err != nil {
			return fmt.Errorf("get session: %w", err)
		}
		if err := json.Unmarshal(data, &sv); err != nil {
			return fmt.Errorf("decode session view: %w", err)
		}
		if sv.Status == "completed" && sessionHasMarker(sv, marker) {
			break
		}
	}

	// Background proof: the "started" marker must also be present.
	if background && !sessionHasMarker(sv, "BACKGROUND_STARTED") {
		return fmt.Errorf("background session %s never produced BACKGROUND_STARTED", sid)
	}

	// Task proof: exactly N delegated child tasks for a foreground session (or
	// exactly 1 for background, which is always single-delegation with child
	// index 0). Each task must be terminal completed, run foreground (never
	// background) and have at least one real provider call. A different count is
	// a proof failure.
	want := 1
	if !background {
		want = subagents
	}
	if len(sv.Tasks) != want {
		return fmt.Errorf("session %s produced %d delegated child task(s), want exactly %d", sid, len(sv.Tasks), want)
	}
	for _, tid := range sv.Tasks {
		tv, err := getTask(ctx, client, base, tid)
		if err != nil {
			return fmt.Errorf("get task %s: %w", tid, err)
		}
		if tv.State != "completed" {
			return fmt.Errorf("task %s state = %q, want completed", tid, tv.State)
		}
		if tv.Background {
			return fmt.Errorf("task %s ran background, want foreground (background=false)", tid)
		}
		if tv.ProviderCalls < 1 {
			return fmt.Errorf("task %s had %d provider calls, want >=1", tid, tv.ProviderCalls)
		}
	}

	// File proof: every child i (0..N-1) must have created its exact virtual file
	// with the exact content. Background keeps a single child at index 0.
	for i := 0; i < want; i++ {
		content, err := l.Store().ReadFile(ctx, sid, filePath(k, i))
		if err != nil {
			return fmt.Errorf("session %s virtual file proof missing (child %d): %v", sid, i, err)
		}
		if string(content) != fileContent(k, i) {
			return fmt.Errorf("session %s virtual file proof mismatch (child %d): got %q want %q", sid, i, string(content), fileContent(k, i))
		}
	}
	// NOTE: model verification is intentionally NOT here. It runs centrally over
	// every created session (including ones whose task/file proof fails above) so a
	// model drift can never be hidden by another proof failure.
	return nil
}

// verifyProviderModelsAcross runs model verification for every created session in
// the scope, INCLUDING sessions whose task/file proof already failed, so a model
// drift can never be masked by another proof failure. It returns the
// accumulated errors for every session.
func verifyProviderModelsAcross(ctx context.Context, l *lab.Lab, sessionIDs []string, expectedModel string) []string {
	var errs []string
	for _, sid := range sessionIDs {
		if err := verifyProviderModels(ctx, l, sid, expectedModel); err != nil {
			errs = append(errs, err.Error())
		}
	}
	return errs
}

// verifyProviderModels verifies that every persisted provider call's requested
// model equals the ACTUAL configured model, and its reported model equals it
// too — except that an EMPTY reported model is tolerated only for a FAILED call
// (its note carries an error). Any mismatch is a hard proof failure, so a run with
// model drift is never reported as clean.
func verifyProviderModels(ctx context.Context, l *lab.Lab, sid, expectedModel string) error {
	calls, err := l.Store().ProviderCalls(ctx, sid)
	if err != nil {
		return fmt.Errorf("session %s: read provider calls for model proof: %w", sid, err)
	}
	for _, c := range calls {
		if c.RequestedModel != expectedModel {
			return fmt.Errorf("session %s: provider call %d requested model %q != required %q", sid, c.ID, c.RequestedModel, expectedModel)
		}
		if c.Model == expectedModel {
			continue
		}
		if c.Model == "" && readErrNote(c.Note) {
			// Failed call: empty reported model is acceptable, but still reported.
			continue
		}
		return fmt.Errorf("session %s: provider call %d reported model %q != required %q (empty only allowed for failed calls)",
			sid, c.ID, readableModel(c.Model), expectedModel)
	}
	return nil
}

// readErrNote reports whether a persisted provider call note denotes a failed/errored
// call (the caller records the failure with an "error:" note), which is the case
// where an empty reported model is permitted.
func readErrNote(note string) bool { return strings.Contains(note, "error:") }

func readableModel(m string) string {
	if m == "" {
		return "(empty)"
	}
	return m
}

func getTask(ctx context.Context, client *http.Client, base, tid string) (struct {
	State         string  `json:"state"`
	Background    bool    `json:"background"`
	ProviderCalls int     `json:"provider_calls"`
	CostUSD       float64 `json:"cost_usd"`
}, error) {
	var tv struct {
		State         string  `json:"state"`
		Background    bool    `json:"background"`
		ProviderCalls int     `json:"provider_calls"`
		CostUSD       float64 `json:"cost_usd"`
	}
	data, _, err := doJSON(ctx, client, http.MethodGet, base+"/lab/v1/tasks/"+tid, nil, http.StatusOK)
	if err != nil {
		return tv, err
	}
	if err := json.Unmarshal(data, &tv); err != nil {
		return tv, err
	}
	return tv, nil
}

func sessionHasMarker(sv sessionView, marker string) bool {
	for _, m := range sv.Messages {
		if m.Role == "user" || m.Synthetic {
			continue
		}
		if strings.Contains(m.Content, marker) {
			return true
		}
	}
	return false
}

// labQuiescent reports whether all per-session actors, active task gauges,
// provider attempts and pending background notifications have drained. A batch
// is measured only after this predicate holds, preventing failed/timed-out
// sessions from leaking provider calls into a later batch or past report capture.
func labQuiescent(s metrics.Snapshot) bool {
	return s.SessionsActive == 0 &&
		s.TasksQueued == 0 &&
		s.TasksRunning == 0 &&
		s.ProviderCallsInFlight == 0 &&
		s.PendingSessionEvents == 0 &&
		s.BackgroundQueueDepth == 0
}

// retireSessions durably deletes every session in a completed batch and waits
// for cancellation to drain its actors/tasks before metrics and persisted calls
// are aggregated. Cleanup uses an independent bounded context so SIGINT/SIGTERM
// still joins work already admitted instead of abandoning it in the report.
func retireSessions(client *http.Client, base string, l *lab.Lab, sessionIDs []string, timeout time.Duration) []string {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	var errs []string
	for _, sid := range sessionIDs {
		if _, _, err := doJSON(ctx, client, http.MethodDelete, base+"/lab/v1/sessions/"+sid, nil, http.StatusNoContent); err != nil {
			errs = append(errs, fmt.Sprintf("retire session %s: %v", sid, err))
		}
	}

	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for {
		if labQuiescent(l.Metrics().Snapshot()) {
			return errs
		}
		select {
		case <-ctx.Done():
			s := l.Metrics().Snapshot()
			return append(errs, fmt.Sprintf(
				"batch did not quiesce within %s (sessions=%d queued=%d running=%d provider_in_flight=%d pending_events=%d background_queue=%d)",
				timeout, s.SessionsActive, s.TasksQueued, s.TasksRunning, s.ProviderCallsInFlight,
				s.PendingSessionEvents, s.BackgroundQueueDepth))
		case <-ticker.C:
		}
	}
}

// collectProviderCalls reads every persisted provider call for the given
// sessions. It MUST be called while the DB is open (before Lab.Close) and its
// read errors are never ignored.
func collectProviderCalls(ctx context.Context, l *lab.Lab, sessionIDs []string) ([]store.ProviderCall, error) {
	var out []store.ProviderCall
	for _, sid := range sessionIDs {
		calls, err := l.Store().ProviderCalls(ctx, sid)
		if err != nil {
			return nil, fmt.Errorf("read provider calls for local overhead (%s): %w", sid, err)
		}
		out = append(out, calls...)
	}
	return out, nil
}

// collectPersistedResources aggregates the persisted resource_samples across the
// given sessions (sample count and persisted peaks), so the report reflects the
// actual persisted measurements rather than only the driver's coarse process
// sampling. Read errors are never ignored.
func collectPersistedResources(ctx context.Context, l *lab.Lab, sessionIDs []string) (persistedRes, error) {
	var p persistedRes
	for _, sid := range sessionIDs {
		samples, err := l.Store().ResourceSamples(ctx, sid)
		if err != nil {
			return p, fmt.Errorf("read resource samples (%s): %w", sid, err)
		}
		for _, rs := range samples {
			p.count++
			if rs.Goroutines > p.goroutinesPeak {
				p.goroutinesPeak = rs.Goroutines
			}
			if rs.HeapAlloc > p.heapAllocPeak {
				p.heapAllocPeak = rs.HeapAlloc
			}
			peakHWM := rs.RSSHighWater
			if rs.RSS > peakHWM {
				peakHWM = rs.RSS
			}
			if peakHWM > p.rssHWMPeak {
				p.rssHWMPeak = peakHWM
			}
		}
	}
	return p, nil
}

// buildResources composes the report Resources from the process before/after
// samples (CPU as a run DELTA, honest RSS), the driver-side sampler peaks, and
// the persisted resource-sample aggregation.
func buildResources(before, after procSample, peakG, peakH, peakR int64, pres persistedRes) loadreport.Resources {
	res := loadreport.Resources{
		GoroutinesBefore: before.goroutines, GoroutinesPeak: peakG, GoroutinesAfter: after.goroutines,
		HeapAllocBefore: before.heapAlloc, HeapAllocPeak: peakH, HeapAllocAfter: after.heapAlloc,
		LinuxProcAvailable: before.procOK && after.procOK && before.cpuUser != nil && after.cpuUser != nil,
	}
	if before.rss != nil {
		v := *before.rss
		res.RSSBefore = &v
	}
	if after.rss != nil {
		v := *after.rss
		res.RSSAfter = &v
	}
	if peakR > 0 {
		v := peakR
		res.RSSPeak = &v
	}
	// CPU is the run DELTA (after-before), never the cumulative process CPU.
	if before.cpuUser != nil && after.cpuUser != nil {
		d := *after.cpuUser - *before.cpuUser
		if d < 0 {
			d = 0
		}
		res.CPUUserSeconds = &d
	}
	if before.cpuSystem != nil && after.cpuSystem != nil {
		d := *after.cpuSystem - *before.cpuSystem
		if d < 0 {
			d = 0
		}
		res.CPUSystemSeconds = &d
	}
	// Persisted resource-sample aggregation.
	res.SampleCount = pres.count
	res.GoroutinesPeakPersisted = pres.goroutinesPeak
	res.HeapAllocPeakPersisted = pres.heapAllocPeak
	if pres.rssHWMPeak > 0 {
		v := pres.rssHWMPeak
		res.RSSPeakPersisted = &v
	}
	return res
}
