//go:build live

package lab

import (
	"context"
	"testing"
	"time"
)

// Scenario 4 — real parallelism. In a single parent assistant turn two delegate_task
// calls run as parallel goroutines; both make overlapping real OpenRouter calls
// (proven by the runtime max_observed_provider_concurrency >= 2), each writes a
// distinct SQLite file, and the parent synthesizes a final answer.

func TestLiveScenario04Parallel(t *testing.T) {
	h := startLive(t, nil)
	// Honest minimum: the parent turn + two parallel child calls = at least 3.
	h.requireBudgetFor(t, 3)
	const sessionID = "live_s4"
	h.createSession(t, sessionID)

	const prompt = `You are the orchestrator in a lab scenario.
In a SINGLE assistant turn emit EXACTLY TWO delegate_task calls AT THE SAME TIME, both
foreground (background false or omitted), subagent_type "general":
- Task A: child must create_file path "/r4/note_a.txt" content "S4_A" and return "S4_A_DONE".
- Task B: child must create_file path "/r4/note_b.txt" content "S4_B" and return "S4_B_DONE".
Emit both tool calls together in the same turn. After both complete, synthesize and
reply ending with marker "SCENARIO_FOUR_DONE".`
	h.postMessage(t, sessionID, prompt)

	h.waitForFinalMarker(t, sessionID, "SCENARIO_FOUR_DONE", 5*time.Minute)

	tids := h.childTaskIDs(t, sessionID)
	if len(tids) != 2 {
		t.Fatalf("expected exactly 2 child tasks, got %v; transcript=\n%s", tids, h.transcript(sessionID))
	}

	for _, tid := range tids {
		tv := h.waitForTaskState(t, tid, map[string]bool{"completed": true}, 3*time.Minute)
		if tv.ProviderCalls < 1 {
			t.Errorf("task %s provider_calls = %d, want >=1", tid, tv.ProviderCalls)
		}
	}

	// Two distinct artifacts, real SQLite writes.
	h.assertStoreFile(t, sessionID, "/r4/note_a.txt", "S4_A")
	h.assertStoreFile(t, sessionID, "/r4/note_b.txt", "S4_B")

	// PRIMARY overlap proof from PERSISTED provider-call windows (started_at /
	// finished_at), not only a live gauge: two recorded windows must overlap in time.
	calls, err := h.l.Store().ProviderCalls(context.Background(), sessionID)
	if err != nil {
		t.Fatalf("ProviderCalls: %v", err)
	}
	if len(calls) < 2 {
		t.Fatalf("expected >=2 real child provider requests, recorded %d; transcript=\n%s", len(calls), h.transcript(sessionID))
	}
	overlap := false
	for i := range calls {
		for j := i + 1; j < len(calls); j++ {
			a, b := calls[i], calls[j]
			if a.StartedAt.IsZero() || a.FinishedAt.IsZero() || b.StartedAt.IsZero() || b.FinishedAt.IsZero() {
				continue // window timestamps must exist in the persisted contract
			}
			if a.StartedAt.Before(b.FinishedAt) && b.StartedAt.Before(a.FinishedAt) {
				overlap = true
			}
		}
	}
	if !overlap {
		t.Errorf("no two persisted provider windows overlapped (parallelism not proven); transcript=\n%s", h.transcript(sessionID))
	}

	// Secondary corroboration with the live concurrency gauge: >=2 in flight.
	if got := h.metrics().MaxObservedProviderConcurrency; got < 2 {
		t.Errorf("MaxObservedProviderConcurrency = %d, want >=2; transcript=\n%s", got, h.transcript(sessionID))
	}

	// Two distinct child provider_started events (two child requests, not one).
	started := map[string]bool{}
	for _, e := range h.allEvents(t, sessionID) {
		if e.Type == evProviderStarted {
			started[e.TaskID] = true
		}
	}
	if len(started) < 2 {
		t.Errorf("expected >=2 tasks with provider_started, got %v", started)
	}

	// ORIGINAL ORDER of tool results / call_index: the two child results are fed
	// back to the parent tagged with the original call_index (0 then 1) in that
	// order — never swapped.
	saw0, saw1 := false, false
	for _, m := range h.getSession(t, sessionID).Messages {
		if m.Synthetic || m.CallIndex == nil {
			continue
		}
		ci := *m.CallIndex
		if ci == 1 {
			saw1 = true
			if !saw0 {
				t.Errorf("child result with call_index 1 appeared before call_index 0; order not preserved")
			}
		}
		if ci == 0 {
			saw0 = true
		}
	}
	if !saw0 || !saw1 {
		t.Errorf("expected tool results delimited by original call_index 0 and 1, saw0=%v saw1=%v; transcript=\n%s",
			saw0, saw1, h.transcript(sessionID))
	}

	// Parent synthesizes (has text) and all calls use the exact required model.
	if !sessionContains(h.getSession(t, sessionID), "SCENARIO_FOUR_DONE") {
		t.Errorf("final marker missing in session; transcript=\n%s", h.transcript(sessionID))
	}
	h.assertAllCallsUseModel(t, sessionID)
}

func (h *harness) allEvents(t *testing.T, sessionID string) []eventView {
	t.Helper()
	er := h.events(t, sessionID, 0)
	return er.Events
}
