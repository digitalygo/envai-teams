//go:build live

package lab

import (
	"strings"
	"testing"
	"time"
)

// Scenario 2 — real foreground delegation. The parent calls delegate_task once,
// the child (a goroutine in the same process) creates a SQLite file and returns a
// known output; the parent blocks until the child is terminal, then synthesizes.
// State must flow queued -> running -> completed with a real provider call. The
// same-process / no-child-OS-process proof (that child agents run as goroutines in
// this process) is applied to this session's real foreground child, so no separate
// paid scenario is needed under the shared 40-call cap.

func TestLiveScenario02Foreground(t *testing.T) {
	h := startLive(t, nil)
	h.requireBudgetFor(t, 3) // parent + child + parent synth turn, the honest minimum
	const sessionID = "live_s2"
	h.createSession(t, sessionID)

	const prompt = `You are the orchestrator in a lab scenario.
Use delegate_task EXACTLY ONCE, foreground (background must be false or omitted),
subagent_type "general".
The child must create_file path "/r2/child_note.txt" content "S2_CHILD_MARKER" and
return a final output containing the marker "S2_CHILD_DONE".
After the child completes, synthesize its result and reply ending with marker "SCENARIO_TWO_DONE".
Do not call delegate_task more than once.`
	h.postMessage(t, sessionID, prompt)

	h.waitForFinalMarker(t, sessionID, "SCENARIO_TWO_DONE", 4*time.Minute)

	tasks := h.childTaskIDs(t, sessionID)
	if len(tasks) != 1 {
		t.Fatalf("expected exactly 1 child task, got %v", tasks)
	}
	tid := tasks[0]

	// Child must pass through queued/running/completed with a real provider call.
	tv := h.waitForTaskState(t, tid, map[string]bool{"completed": true}, 3*time.Minute)
	if tv.ProviderCalls < 1 {
		t.Errorf("child task %s had %d provider calls, want >=1", tid, tv.ProviderCalls)
	}
	if tv.FinalOutputPreview == "" {
		t.Errorf("child task %s returned empty final output", tid)
	}
	if !strings.Contains(tv.FinalOutputPreview, "S2_CHILD_DONE") {
		t.Errorf("child final output does not contain S2_CHILD_DONE: %q", sanitize(tv.FinalOutputPreview))
	}

	// Timeline proof: the child must follow queued -> running -> completed, in
	// that order, with a real provider window in between.
	evs := h.allEvents(t, sessionID)
	qIdx, sIdx, cIdx := -1, -1, -1
	childDoneID := int64(0)
	for i, e := range evs {
		if e.TaskID != tid {
			continue
		}
		switch e.Type {
		case evTaskQueued:
			if qIdx == -1 {
				qIdx = i
			}
		case evTaskStarted:
			if sIdx == -1 {
				sIdx = i
			}
		case evTaskCompleted:
			if cIdx == -1 {
				cIdx = i
				childDoneID = e.ID
			}
		}
	}
	if qIdx == -1 || sIdx == -1 || cIdx == -1 {
		t.Fatalf("child %s missing queued/running/completed timeline events; transcript=\n%s", tid, h.transcript(sessionID))
	}
	if !(qIdx < sIdx && sIdx < cIdx) {
		t.Errorf("child timeline not ordered queued(%d) < running(%d) < completed(%d)", qIdx, sIdx, cIdx)
	}

	// The foreground tool result must be delimited and carry the child output.
	delimited := false
	for _, m := range h.getSession(t, sessionID).Messages {
		if m.Synthetic {
			continue
		}
		if strings.Contains(m.Content, "<task id=") && strings.Contains(m.Content, `state="completed"`) &&
			strings.Contains(m.Content, "<task_result>") && strings.Contains(m.Content, "S2_CHILD_DONE") {
			delimited = true
		}
	}
	if !delimited {
		t.Errorf("no delimited foreground tool result with child output; transcript=\n%s", h.transcript(sessionID))
	}

	// The child artifact must exist in the same-process SQLite store.
	h.assertStoreFile(t, sessionID, "/r2/child_note.txt", "S2_CHILD_MARKER")

	// Same-process proof: every child task runs in this lab process's PID and no
	// child OS process is ever forked — child agents are goroutines, not subprocesses.
	assertSameProcessNoChildProcess(t, h, sessionID)

	// The parent must run its own real turn AFTER the child reaches terminal.
	if got := h.metrics().ProviderCallsTotal; got < 2 {
		t.Errorf("expected >=2 provider calls (parent+child), got %d", got)
	}
	parentAfterChild := false
	for _, e := range evs {
		if e.Type == evProviderFinished && e.TaskID != tid && e.ID > childDoneID {
			parentAfterChild = true
		}
	}
	if !parentAfterChild {
		t.Errorf("no parent provider turn observed after child terminal; transcript=\n%s", h.transcript(sessionID))
	}
	h.assertAllCallsUseModel(t, sessionID)
}
