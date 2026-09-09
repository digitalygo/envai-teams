//go:build live

package lab

import (
	"net/http"
	"testing"
	"time"

	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/config"
)

// Scenario 6 — real cancellation, both paths in ONE real session via a single
// parent turn that emits EXACTLY TWO background delegate_task calls in the same
// assistant response. Each child runs a bounded multi-step task long enough to
// observe a real provider_started (no artificial sleep). Then:
//  1. DELETE task A ONLY → A is cancelled while B stays active / not cancelled
//     (task-cancellation isolation).
//  2. DELETE the whole session while B is still active → B is cancelled with no
//     false completed / no injected positive completion, and the audit is
//     retained.
// This proves both cancellation requirements in one real session/turn, expecting a
// real-call floor of 4.

func TestLiveScenario06Cancellation(t *testing.T) {
	// MaxProviderConcurrency=3 permits the parent's acknowledgement turn to run
	// simultaneously with BOTH children's first requests (parent ack + A start + B
	// start occupy the three permits in parallel). The parent then reaches its tool-
	// result turn/ack, and the test cancels task/session right after observing both
	// child provider_started, so the children's SECOND requests are prevented by the
	// cancellation. This yields an observed floor of 4 real calls: parent tool-call
	// turn + parent ack + A first request + B first request.
	h := startLive(t, func(c *config.Config) { c.MaxProviderConcurrency = 3 })
	// Honest minimum/observed floor: parent tool-call turn + parent ack + A first +
	// B first = 4 real provider calls (the children's second requests are cancelled).
	h.requireBudgetFor(t, 4)
	const sessionID = "live_s6"
	h.createSession(t, sessionID)

	// ONE parent turn emits EXACTLY TWO background delegates (parallel, same
	// assistant response). Each child runs a bounded multi-step chain (real file
	// tools) long enough to observe provider_started, and only produces its final
	// output at the very end — so there is a real running window to cancel into.
	const prompt = `You are the orchestrator in a lab scenario.
In a SINGLE assistant turn emit EXACTLY TWO delegate_task calls AT THE SAME TIME, both
background=true, subagent_type "general":
- Task A: child must create_file "/r6/a_step1.txt" content "S6_A1" in one turn, then in a
  LATER fresh turn create_file "/r6/a_step2.txt" content "S6_A2", and only at the very end
  return a final output containing "S6_A_DONE".
- Task B: child must create_file "/r6/b_step1.txt" content "S6_B1" in one turn, then in a
  LATER fresh turn create_file "/r6/b_step2.txt" content "S6_B2", and only at the very end
  return a final output containing "S6_B_DONE".
Emit BOTH delegate_task calls in the same single turn (parallel). Do NOT create any other
task. Return the running statuses immediately; do not wait.`
	h.postMessage(t, sessionID, prompt)

	// Discover the two child task ids (exactly two delegate_task calls in the ONE
	// parent turn).
	var tidA, tidB string
	deadline := time.Now().Add(2 * time.Minute)
	for time.Now().Before(deadline) {
		tids := h.childTaskIDs(t, sessionID)
		if len(tids) == 2 {
			tidA, tidB = tids[0], tids[1]
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	if tidA == "" || tidB == "" {
		t.Fatalf("expected two background children, got A=%q B=%q; transcript=\n%s", tidA, tidB, h.transcript(sessionID))
	}

	// Wait for a real provider_started on BOTH children (each genuinely running
	// through a real provider call, no fake/template).
	bothStarted := map[string]bool{}
	deadline = time.Now().Add(3 * time.Minute)
	for time.Now().Before(deadline) {
		for _, e := range h.allEvents(t, sessionID) {
			if e.Type == evProviderStarted {
				bothStarted[e.TaskID] = true
			}
		}
		if bothStarted[tidA] && bothStarted[tidB] {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	if !bothStarted[tidA] || !bothStarted[tidB] {
		t.Fatalf("both children must be running via real provider calls, got %v; transcript=\n%s", bothStarted, h.transcript(sessionID))
	}

	// 1) DELETE task A ONLY → task-cancellation isolation: A cancelled, B untouched.
	h.deleteTask(t, tidA)
	tvA := h.waitForTaskState(t, tidA, map[string]bool{"cancelled": true, "failed": true}, 2*time.Minute)
	if tvA.State != "cancelled" {
		t.Fatalf("task A %s state = %s, want cancelled", tidA, tvA.State)
	}
	if !hasEventTypeIn(h.allEvents(t, sessionID), evTaskCancelled) {
		t.Errorf("no task.cancelled event for A; transcript=\n%s", h.transcript(sessionID))
	}

	// B must remain active / NOT cancelled while A is cancelled (isolation).
	tvB := h.getTask(t, tidB)
	if tvB.State == "cancelled" {
		t.Errorf("task B %s was cancelled by cancelling A (isolation broken)", tidB)
	}

	// 2) DELETE the whole session while B is still active.
	h.deleteSession(t, sessionID)

	// The active child B must also be cancelled by the session cancellation and must
	// NOT emit a false completed, and no positive completion may be injected.
	tvB2 := h.waitForTaskState(t, tidB, map[string]bool{"cancelled": true, "completed": true, "failed": true}, 2*time.Minute)
	if tvB2.State != "cancelled" {
		t.Errorf("session-cancelled child B state = %s, want cancelled; transcript follows:\n%s", tvB2.State, h.transcript(sessionID))
	}

	// Read the retained AUDIT events directly — never through a session GET, which now
	// 404s. The contract preserves audit events after session deletion.
	audit := h.allEvents(t, sessionID)
	if hasEventTypeIn(audit, evBackgroundComplete) {
		t.Errorf("a positive background completion was injected despite session cancellation")
	}
	if !hasEventTypeIn(audit, evTaskCancelled) {
		t.Errorf("no task.cancelled audit event retained; transcript follows:\n%s", h.transcript(sessionID))
	}

	// Session must be gone and the task audit must remain retrievable.
	resp, err := http.Get(h.base + "/lab/v1/sessions/" + sessionID)
	if err == nil {
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Errorf("deleted session GET = %d, want 404", resp.StatusCode)
		}
	}
	for _, tid := range []string{tidA, tidB} {
		at := h.getTask(t, tid)
		if at.ID != tid || at.State != "cancelled" {
			t.Errorf("retrieved task audit %s state = %s, want cancelled", tid, at.State)
		}
	}

	if m := h.metrics(); m.TasksCancelled < 2 {
		t.Errorf("TasksCancelled = %d, want >=2 (both cancelled children)", m.TasksCancelled)
	}
}

func hasEventType(h *harness, t *testing.T, sessionID, typ string) bool {
	t.Helper()
	return hasEventTypeIn(h.allEvents(t, sessionID), typ)
}

func hasEventTypeIn(evs []eventView, typ string) bool {
	for _, e := range evs {
		if e.Type == typ {
			return true
		}
	}
	return false
}
