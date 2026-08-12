//go:build live

package lab

import (
	"os"
	"runtime"
	"testing"
)

// Same-process / no-child-OS-process proof: this is part of Scenario 2's real
// foreground child (there is no separate eighth paid scenario: the live suite runs
// exactly seven paid scenarios under the shared 40-call cap). Parent and child
// are goroutines of the single lab Go process, never fork/exec'd subprocesses.
// Robust proof: every task records the PID of the process it runs in (must equal
// our own), and on Linux a best-effort /proc read confirms the lab process forks
// no child OS processes. Coordination uses real events, never runtime sleeps.

// assertSameProcessNoChildProcess verifies that every delegated child task of the
// session runs in the SAME OS PID as the test/lab process (goroutines, not
// subprocesses) and, on Linux, that the lab process forks no child OS processes
// when inspected after a terminal run. It is applied inside Scenario 2's real
// foreground child (whose run is terminal here, ensured by real completion
// events), so no separate paid scenario is needed.
func assertSameProcessNoChildProcess(t *testing.T, h *harness, sessionID string) {
	t.Helper()
	me := os.Getpid()

	// Every task (parent + child) must report the SAME OS PID as this test process:
	// they are goroutines, not separate processes. No sleep — the run is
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

	// Best-effort Linux proof: after the whole run our process forks no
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
}
