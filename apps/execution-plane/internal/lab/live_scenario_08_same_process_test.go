//go:build live

package lab

import (
	"os"
	"runtime"
	"testing"
	"time"
)

// Scenario 8 — same-process / no child OS process. Parent and child must be
// goroutines of the single lab Go process, never fork/exec'd subprocesses. Robust
// proof: every task records the PID of the process it ran in (must equal our own),
// and on Linux a best-effort /proc read confirms the lab process forked no child
// OS processes. Coordination uses real events, never runtime sleeps.

func TestLiveScenario08SameProcessNoChildProcess(t *testing.T) {
	h := startLive(t, nil)
	h.requireBudgetFor(t, 2)
	const sessionID = "live_s8"
	h.createSession(t, sessionID)

	me := os.Getpid()

	const prompt = `You are the orchestrator in a same-process lab scenario.
Use delegate_task EXACTLY ONCE, foreground (background false or omitted),
subagent_type "general".
The child must create_file path "/r8/child.txt" content "S8_CHILD" and return an
output containing "S8_DONE". After it completes reply ending with "SCENARIO_EIGHT_DONE".`
	h.postMessage(t, sessionID, prompt)

	h.waitForFinalMarker(t, sessionID, "SCENARIO_EIGHT_DONE", 4*time.Minute)

	// Every task (parent + child) must report the SAME OS PID as this test process:
	// they are goroutines, not separate processes. No sleep — the run is already
	// terminal here, ensured by real completion events.
	for _, tid := range h.childTaskIDs(t, sessionID) {
		tv := h.getTask(t, tid)
		if tv.PID == 0 {
			t.Errorf("task %s did not record a PID (missing pid contract)", tid)
			continue
		}
		if tv.PID != me {
			t.Errorf("task %s ran with pid=%d, want the lab process pid=%d → possible OS subprocess", tid, tv.PID, me)
		}
	}

	// Best-effort Linux proof: after the whole run our process must have forked no
	// child OS processes (goroutines are threads inside the process, invisible in
	// /proc/<pid>/task/<pid>/children).
	if runtime.GOOS == "linux" {
		kids := procChildren(me)
		for _, pid := range kids {
			if pid != me {
				t.Errorf("the lab process (pid=%d) has a child OS process pid=%d; child agents must be goroutines, not subprocesses", me, pid)
			}
		}
	}

	// The child really wrote same-process SQLite state.
	h.assertStoreFile(t, sessionID, "/r8/child.txt", "S8_CHILD")
	h.assertAllCallsUseModel(t, sessionID)
}
