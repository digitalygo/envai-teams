//go:build live

package lab

import (
	"net/http"
	"testing"
	"time"
)

// Scenario 6 — real cancellation. A background child is observed running through a
// real provider call start (no artificial sleep), then cancelled; it must reach
// state cancelled, never emit a false completed, and not inject a positive
// background completion. Finally the whole session is cancelled with a child
// active and must propagate cancellation without spurious completions.

func TestLiveScenario06Cancellation(t *testing.T) {
	h := startLive(t, nil)
	h.requireBudgetFor(t, 2)
	const sessionID = "live_s6"
	h.createSession(t, sessionID)

	const prompt = `You are the orchestrator in a lab scenario.
Use delegate_task with background=true, subagent_type "general".
The child must FIRST create_file path "/r6/long_note.txt" content "S6_INIT", then
continue a long multi-step analysis, and only afterwards produce a final output
containing "S6_DONE". Return the running status immediately; do not wait.`
	h.postMessage(t, sessionID, prompt)

	// Wait for an actually-running child (real provider call in flight).
	var tid string
	deadline := time.Now().Add(2 * time.Minute)
	for time.Now().Before(deadline) {
		tids := h.childTaskIDs(t, sessionID)
		if len(tids) >= 1 {
			tid = tids[0]
			break
		}
		time.Sleep(300 * time.Millisecond)
	}
	if tid == "" {
		t.Fatalf("no background child appeared; transcript=\n%s", h.transcript(sessionID))
	}
	_ = h.waitForEventType(t, sessionID, map[string]bool{evProviderStarted: true}, 2*time.Minute)

	// Cancel the single task.
	h.deleteTask(t, tid)

	// It must reach cancelled (not completed), with a cancellation event.
	tv := h.waitForTaskState(t, tid, map[string]bool{"cancelled": true, "failed": true}, 2*time.Minute)
	if tv.State != "cancelled" {
		t.Fatalf("task %s state = %s, want cancelled", tid, tv.State)
	}
	if !hasEventType(h, t, sessionID, evTaskCancelled) {
		t.Errorf("no task.cancelled event; transcript=\n%s", h.transcript(sessionID))
	}
	// No positive background completion may be injected for a cancelled task.
	if hasEventType(h, t, sessionID, evBackgroundComplete) {
		t.Errorf("a positive background completion was injected for a cancelled task")
	}

	// Now cancel the whole session while a fresh child is active.
	const prompt2 = `Start a NEW background task: delegate_task background=true, subagent_type "general".
The child must do a long task: first create_file "/r6/session_a.txt" content "S6B", then keep
working and finally return "S6B_DONE". Return running status immediately.`
	h.postMessage(t, sessionID, prompt2)

	var tid2 string
	deadline = time.Now().Add(2 * time.Minute)
	for time.Now().Before(deadline) {
		tids := h.childTaskIDs(t, sessionID)
		if len(tids) == 2 {
			tid2 = tids[1]
			break
		}
		time.Sleep(300 * time.Millisecond)
	}
	if tid2 == "" {
		t.Fatalf("second child not created; transcript=\n%s", h.transcript(sessionID))
	}

	h.deleteSession(t, sessionID)

	// The active second child must also be cancelled by the session cancellation and
	// must NOT emit a false completed, and no positive completion may be injected.
	// (Observed from a real task record, not a synthetic happy path.)
	tv2 := h.waitForTaskState(t, tid2, map[string]bool{"cancelled": true, "completed": true, "failed": true}, 2*time.Minute)
	if tv2.State != "cancelled" {
		t.Errorf("session-cancelled second child state = %s, want cancelled; transcript follows:\n%s", tv2.State, h.transcript(sessionID))
	}

	// Read the retained AUDIT events directly — never through a session GET, which now
	// 404s. The contract preserves audit events after session deletion, so they must
	// still answer an explicit event query.
	audit := h.allEvents(t, sessionID)
	if hasEventTypeIn(audit, evBackgroundComplete) {
		t.Errorf("a positive background completion was injected despite session cancellation")
	}
	if !hasEventTypeIn(audit, evTaskCancelled) {
		t.Errorf("no task.cancelled audit event retained for the cancelled child; transcript follows:\n%s", h.transcript(sessionID))
	}

	// Session must be gone and the task audit must remain retrievable.
	resp, err := http.Get(h.base + "/lab/v1/sessions/" + sessionID)
	if err == nil {
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Errorf("deleted session GET = %d, want 404", resp.StatusCode)
		}
	}
	auditTask := h.getTask(t, tid2)
	if auditTask.ID != tid2 {
		t.Errorf("task audit for %s not retrievable after session deletion", tid2)
	}
	if auditTask.State != "cancelled" {
		t.Errorf("retrieved task audit state = %s, want cancelled", auditTask.State)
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
