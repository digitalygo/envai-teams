//go:build live

package lab

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/digitalygo/envai-api/apps/execution-plane/internal/lab/config"
)

// Scenario 7 — low-limit backpressure. With a very low MaxBackgroundTasks and a
// sized background queue, bursting more background delegations than capacity must
// not deadlock, must not lose tasks, must stay inside the configured goroutine /
// queue / concurrency caps, and every one of the three original delegate_task calls
// (call_index 0, 1, 2) must be accounted EXACTLY once as admitted, queued, or
// explicitly rejected — never silently lost, never duplicated, and never treated as
// an implicit rejection merely because its task record is missing.

// rejectionPayload is the structured payload of an explicit task.rejected event:
// it must carry the original call_index and a human reason, proving the runtime
// rejected that specific delegation instead of letting it vanish.
type rejectionPayload struct {
	CallIndex int    `json:"call_index"`
	Reason    string `json:"reason"`
}

func TestLiveScenario07Backpressure(t *testing.T) {
	h := startLive(t, func(cfg *config.Config) {
		cfg.MaxBackgroundTasks = 1
		cfg.MaxQueuedBackgroundTasks = 1
		cfg.MaxProviderConcurrency = 1
		cfg.MaxDelegationsPerTurn = 3
		cfg.MaxPendingEventsPerSession = 2
	})
	const sessionID = "live_s7"
	h.createSession(t, sessionID)

	const prompt = `You are the orchestrator in a low-limit backpressure lab scenario.
Emit EXACTLY THREE delegate_task calls in one single turn, all background=true,
subagent_type "general":
- A: child create_file "/r7/a.txt" content "S7_A", return "S7_A_DONE".
- B: child create_file "/r7/b.txt" content "S7_B", return "S7_B_DONE".
- C: child create_file "/r7/c.txt" content "S7_C", return "S7_C_DONE".
The lab is at capacity: some background tasks may be rejected or queued because the
limit is very low. Handle the responses gracefully. Do not retry infinitely.
Reply with a final message ending with marker "SCENARIO_SEVEN_END".`
	h.postMessage(t, sessionID, prompt)

	// No deadlock: the session must terminate with its final marker.
	h.waitForFinalMarker(t, sessionID, "SCENARIO_SEVEN_END", 5*time.Minute)

	tasks := h.childTaskIDs(t, sessionID)
	events := h.allEvents(t, sessionID)

	// Admitted = tasks that actually reached running (real provider start).
	admitted := map[string]bool{}
	for _, e := range events {
		if e.Type == evTaskStarted {
			admitted[e.TaskID] = true
		}
	}

	// Wait for every admitted task to reach a terminal state and prove it ran with a
	// real provider call — admitted work must never be stranded or deadlocked.
	completedWithCall := false
	for _, tid := range tasks {
		if !admitted[tid] {
			continue
		}
		tv := h.waitForTaskState(t, tid, map[string]bool{"completed": true, "failed": true}, 3*time.Minute)
		if tv.State == "completed" && tv.ProviderCalls >= 1 {
			completedWithCall = true
		}
	}
	if !completedWithCall {
		t.Errorf("no admitted task completed with a real provider call; transcript follows:\n%s", h.transcript(sessionID))
	}

	// EXACT accounting of the three original indices (0,1,2). Rejection MUST be proven
	// by an explicit task.rejected event carrying call_index + reason — a missing task
	// record is NEVER treated as an implicit rejection.
	const (
		dispAdmitted = iota
		dispQueued
		dispRejected
		dispUndefined
	)
	rejected := map[int]bool{}
	for _, e := range events {
		if e.Type != evTaskRejected {
			continue
		}
		var p rejectionPayload
		if err := json.Unmarshal(e.Payload, &p); err != nil {
			t.Errorf("task.rejected payload malformed (%s)", sanitize(string(e.Payload)))
			continue
		}
		if p.CallIndex < 0 || p.CallIndex > 2 {
			t.Errorf("task.rejected call_index = %d, want one of 0,1,2", p.CallIndex)
			continue
		}
		if rejected[p.CallIndex] {
			t.Errorf("task.rejected emitted twice for call_index %d (duplicate disposition)", p.CallIndex)
			continue
		}
		if p.Reason == "" {
			t.Errorf("task.rejected for call_index %d has empty reason", p.CallIndex)
		}
		rejected[p.CallIndex] = true
	}

	disp := map[int]int{0: dispUndefined, 1: dispUndefined, 2: dispUndefined}
	remaining := make([]int, 0, 3) // non-rejected indices that must be backed by real task records
	for ci := 0; ci < 3; ci++ {
		if rejected[ci] {
			disp[ci] = dispRejected
		} else {
			remaining = append(remaining, ci)
		}
	}

	// Every non-rejected delegation must have a REAL task record. If the count of
	// records does not match the non-rejected indices, a delegation was lost or
	// duplicated — not an implicit rejection.
	if len(tasks) != len(remaining) {
		t.Fatalf("expected %d real task records for the %d non-rejected delegations, got %d (loss or duplication); transcript follows:\n%s",
			len(remaining), len(remaining), len(tasks), h.transcript(sessionID))
	}
	seen := map[string]bool{}
	for i, tid := range tasks {
		ci := remaining[i]
		if seen[tid] {
			t.Errorf("duplicate task record %s for call_index %d", tid, ci)
		}
		seen[tid] = true
		tv := h.getTask(t, tid)
		switch {
		case admitted[tid]:
			disp[ci] = dispAdmitted
		case tv.State == "queued" || tv.State == "running":
			disp[ci] = dispQueued
		default:
			// A terminal task record with no explicit task.rejected is a real anomaly,
			// never an implicit capacity rejection.
			t.Errorf("task %s for call_index %d is terminal in state %q without an explicit task.rejected; not an implicit rejection", tid, ci, tv.State)
			disp[ci] = dispRejected
		}
	}

	admittedCount, queuedCount, rejectedCount := 0, 0, 0
	var undefined []int
	for ci := 0; ci < 3; ci++ {
		switch disp[ci] {
		case dispAdmitted:
			admittedCount++
		case dispQueued:
			queuedCount++
		case dispRejected:
			rejectedCount++
		default:
			undefined = append(undefined, ci)
		}
	}
	if len(undefined) > 0 {
		t.Fatalf("delegations %v have no explicit disposition (lost); transcript follows:\n%s", undefined, h.transcript(sessionID))
	}
	if total := admittedCount + queuedCount + rejectedCount; total != 3 {
		t.Fatalf("delegation accounting = admitted %d + queued %d + rejected %d = %d, want exactly 3 (loss detected); transcript follows:\n%s",
			admittedCount, queuedCount, rejectedCount, total, h.transcript(sessionID))
	}
	if admittedCount < 1 {
		t.Errorf("expected at least one admitted task, admitted=%d queued=%d rejected=%d", admittedCount, queuedCount, rejectedCount)
	}

	// Limits are respected end-to-end (no unbounded growth, no leaks).
	m := h.metrics()
	if m.TasksRunning > 1 {
		t.Errorf("TasksRunning = %d, want <=1", m.TasksRunning)
	}
	if m.BackgroundQueueDepth > 1 {
		t.Errorf("BackgroundQueueDepth = %d, want <=1", m.BackgroundQueueDepth)
	}
	if m.MaxObservedProviderConcurrency > 1 {
		t.Errorf("MaxObservedProviderConcurrency = %d, want <=1", m.MaxObservedProviderConcurrency)
	}
	if m.ProviderCallsInFlight > 1 {
		t.Errorf("ProviderCallsInFlight = %d, want <=1", m.ProviderCallsInFlight)
	}
	if m.GoroutinesCurrent > 200 {
		t.Errorf("GoroutinesCurrent = %d, want bounded (<200)", m.GoroutinesCurrent)
	}
	if h.metrics().ProviderCallsTotal < 1 {
		t.Errorf("expected real provider calls, got %d", h.metrics().ProviderCallsTotal)
	}
	h.assertAllCallsUseModel(t, sessionID)
}
