//go:build live

package lab

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/config"
)

// Scenario 7 — low-limit backpressure with a prompt session cancellation. With a
// very low MaxBackgroundTasks (running=1) and a sized background queue (queue=1),
// ONE real parent turn bursts EXACTLY THREE background delegations. The contract
// must admit exactly one to running, queue exactly one, and explicitly reject the
// third — so exactly two task rows exist plus one task.rejected, and at least one
// admitted task reaches a real provider_started. Then we promptly DELETE the whole
// session to cancel the running + queued work BEFORE the queued job can be promoted
// or provider calls multiply. Both persisted task rows must reach an explicit
// terminal cancelled (or, for a race-completed admitted one, completed with >=1
// real provider call is acceptable) — the queued task must NEVER disappear. We
// verify the EXACT call_index accounting (running/admitted, queued/cancelled,
// rejected), no ghost/lost tasks, queue/goroutine/concurrency caps, retained audit,
// and no deadlock (bounded terminal waits + responsive metrics).

// rejectionPayload is the structured payload of an explicit task.rejected event:
// it must carry the original call_index and a human reason, proving the runtime
// rejected that specific delegation instead of letting it vanish.
type rejectionPayload struct {
	CallIndex int    `json:"call_index"`
	Reason    string `json:"reason"`
}

// admissionPayload is the structured payload of a task.queued event: it carries
// the original call_index so each persisted task row can be mapped back to the
// delegation that creates it (no loss/duplication).
type admissionPayload struct {
	CallIndex int `json:"call_index"`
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
	// Honest minimum: parent initial call + parent continuation re-entering under
	// the semaphore + the one admitted child provider call = 3 real calls. Three is
	// the observed minimum because a single bounded provider retry (protocol
	// violation or transient provider error) in both S3 and S5 already drives the
	// full hard-cap accounting to exactly 40 across the suite.
	h.requireBudgetFor(t, 3)
	h.createSession(t, sessionID)

	const prompt = `You are the orchestrator in a low-limit backpressure lab scenario.
In a SINGLE assistant turn emit EXACTLY THREE delegate_task calls AT THE SAME TIME, all
background=true, subagent_type "general":
- A: child must create_file "/r7/a_step1.txt" content "S7_A1", then a LATER create_file
  "/r7/a_step2.txt" content "S7_A2", then return "S7_A_DONE".
- B: child must create_file "/r7/b_step1.txt" content "S7_B1", then a LATER create_file
  "/r7/b_step2.txt" content "S7_B2", then return "S7_B_DONE".
- C: child must create_file "/r7/c_step1.txt" content "S7_C1", then return "S7_C_DONE".
Emit ALL THREE delegate_task calls together in the same single turn. The lab is at
capacity (running=1, queue=1): some calls may be rejected or queued. Handle each
response gracefully (running / queued / explicit rejection). Do not retry infinitely.`
	h.postMessage(t, sessionID, prompt)

	// Observe the admission steady-state BEFORE cancelling: exactly two task rows,
	// an explicit task.rejected, EXACTLY one task.started (the admitted disposition),
	// and a NONEMPTY child provider_started for that admitted task. The maps are kept
	// separate on purpose: taskStarted identifies the one admitted disposition, while
	// childProviderStarted requires e.Type==evProviderStarted AND a nonempty TaskID.
	// A child "admitted to running" is proven ONLY by its own task.started, and a real
	// call only by a provider_started carrying the child's TaskID — never by the
	// PARENT's own provider calls, which carry an EMPTY TaskID.
	var tasks []string
	rejected := false
	taskStarted := map[string]bool{}          // the ONE admitted disposition (task.started)
	childProviderStarted := map[string]bool{} // real child provider calls (nonempty TaskID)
	deadline := time.Now().Add(3 * time.Minute)
	for time.Now().Before(deadline) {
		tasks = h.childTaskIDs(t, sessionID)
		rejected = false
		taskStarted = map[string]bool{}
		childProviderStarted = map[string]bool{}
		for _, e := range h.allEvents(t, sessionID) {
			switch e.Type {
			case evTaskRejected:
				rejected = true
			case evTaskStarted:
				// A delegation is admitted to running only by its own task.started,
				// which always carries the child's real TaskID (the parent is not a
				// task). This map identifies THE one admitted disposition.
				if e.TaskID != "" {
					taskStarted[e.TaskID] = true
				}
			case evProviderStarted:
				// A REAL child provider call, never the parent's own: parent calls
				// carry an EMPTY TaskID and must be ignored. A nonempty
				// provider_started for the admitted task proves a child actually
				// reaches the provider before we cancel (3 real calls, then DELETE).
				if e.TaskID != "" {
					childProviderStarted[e.TaskID] = true
				}
			}
		}
		// DELETE gate: do not DELETE until exactly two task rows + an explicit
		// rejection + EXACTLY one task.started (the admitted disposition) + a nonempty
		// child provider_started for THAT admitted task. Never fire on a task.started
		// or the parent's own (empty-TaskID) provider_started alone.
		var admittedID string
		for tid := range taskStarted {
			admittedID = tid
		}
		if len(tasks) == 2 && rejected && len(taskStarted) == 1 && childProviderStarted[admittedID] {
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	if len(tasks) != 2 {
		t.Fatalf("expected exactly 2 persisted task rows, got %v; transcript follows:\n%s", tasks, h.transcript(sessionID))
	}
	if !rejected {
		t.Fatalf("no explicit task.rejected observed; transcript follows:\n%s", h.transcript(sessionID))
	}
	var admittedID string
	for tid := range taskStarted {
		admittedID = tid
	}
	if len(taskStarted) != 1 {
		t.Fatalf("expected EXACTLY one task.started (THE admitted disposition), got %d; transcript follows:\n%s", len(taskStarted), h.transcript(sessionID))
	}
	if !childProviderStarted[admittedID] {
		t.Fatalf("admitted task %q has no nonempty child provider_started before cancel; transcript follows:\n%s", admittedID, h.transcript(sessionID))
	}
	// taskStarted is the immutable pre-cancellation admission set: it is
	// used below (before and independent of any post-cancel state) to classify each
	// delegation's disposition as admitted vs queued.

	// Promptly DELETE the session to cancel running + queued work BEFORE the queued
	// job is promoted / provider calls multiply. No sleep — delete immediately once
	// the admission steady-state is observed.
	h.deleteSession(t, sessionID)

	// Wait for BOTH persisted task rows to reach an explicit terminal state via
	// bounded waits (no deadlock). The queued task must NEVER disappear; the
	// admitted one is cancelled (or, by a race, completed with >=1 real call).
	terminal := map[string]string{} // taskID -> state
	terminalDeadline := time.Now().Add(2 * time.Minute)
	for time.Now().Before(terminalDeadline) {
		allTerminal := true
		for _, tid := range tasks {
			if _, done := terminal[tid]; done {
				continue
			}
			tv := h.getTask(t, tid)
			if tv.State == "cancelled" || tv.State == "completed" || tv.State == "failed" {
				terminal[tid] = tv.State
			} else {
				allTerminal = false
			}
		}
		if allTerminal {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	if len(terminal) != 2 {
		t.Fatalf("both persisted task rows must become terminal, got %v (queued task must never disappear); transcript follows:\n%s", terminal, h.transcript(sessionID))
	}
	for tid, st := range terminal {
		if taskStarted[tid] {
			// The admitted (running) task: cancelled, or completed with >=1 real call.
			tv := h.getTask(t, tid)
			if st != "cancelled" && !(st == "completed" && tv.ProviderCalls >= 1) {
				t.Errorf("admitted task %s terminal state=%s calls=%d, want cancelled (or completed with >=1 real call); transcript follows:\n%s",
					tid, st, tv.ProviderCalls, h.transcript(sessionID))
			}
		} else {
			// The queued task must be explicitly cancelled, never disappear.
			if st != "cancelled" {
				t.Errorf("queued task %s terminal state=%s, want cancelled (must never disappear); transcript follows:\n%s", tid, st, h.transcript(sessionID))
			}
		}
	}

	// EXACT call_index accounting of the three original delegations (0,1,2):
	// running/admitted, queued/cancelled, and explicitly rejected must each be
	// present exactly once — nothing lost, nothing duplicated, nothing implicitly
	// rejected because its task record is missing.
	const (
		dispAdmitted = iota
		dispQueued
		dispRejected
		dispUndefined
	)
	idxTask := map[int]string{} // call_index -> task id (from task.queued)
	for _, e := range h.allEvents(t, sessionID) {
		if e.Type != evTaskQueued || e.TaskID == "" {
			continue
		}
		var p admissionPayload
		if json.Unmarshal(e.Payload, &p) != nil || p.CallIndex < 0 || p.CallIndex > 2 {
			t.Errorf("task.queued payload malformed or call_index out of range (%s)", sanitize(string(e.Payload)))
			continue
		}
		idxTask[p.CallIndex] = e.TaskID
	}
	rejectedIdx := map[int]bool{}
	for _, e := range h.allEvents(t, sessionID) {
		if e.Type != evTaskRejected {
			continue
		}
		var p rejectionPayload
		if json.Unmarshal(e.Payload, &p) != nil || p.CallIndex < 0 || p.CallIndex > 2 {
			t.Errorf("task.rejected payload malformed or call_index out of range (%s)", sanitize(string(e.Payload)))
			continue
		}
		if rejectedIdx[p.CallIndex] {
			t.Errorf("task.rejected emitted twice for call_index %d", p.CallIndex)
		}
		if p.Reason == "" {
			t.Errorf("task.rejected for call_index %d has empty reason", p.CallIndex)
		}
		rejectedIdx[p.CallIndex] = true
	}

	disp := map[int]int{0: dispUndefined, 1: dispUndefined, 2: dispUndefined}
	for ci := 0; ci < 3; ci++ {
		if rejectedIdx[ci] {
			disp[ci] = dispRejected
			continue
		}
		tid, ok := idxTask[ci]
		if !ok {
			// A non-rejected delegation with no task record = lost, not an implicit
			// rejection.
			t.Errorf("delegation call_index %d has no task record and no explicit rejection (lost)", ci)
			disp[ci] = dispUndefined
			continue
		}
		if taskStarted[tid] {
			disp[ci] = dispAdmitted
		} else {
			disp[ci] = dispQueued
		}
	}

	admittedCount, queuedCount, rejectedCount := 0, 0, 0
	for ci := 0; ci < 3; ci++ {
		switch disp[ci] {
		case dispAdmitted:
			admittedCount++
		case dispQueued:
			queuedCount++
		case dispRejected:
			rejectedCount++
		default:
			t.Errorf("delegation call_index %d has no explicit disposition (lost/ghost)", ci)
		}
	}
	// Assert the EXACT pre-cancellation disposition split the low-limit backpressure
	// contract guarantees, not merely the sum: exactly one admitted (running),
	// exactly one queued, exactly one rejected. Counts + transcript stay explicit
	// for race diagnostics.
	if admittedCount != 1 || queuedCount != 1 || rejectedCount != 1 {
		t.Fatalf("delegation accounting = admitted %d + queued %d + rejected %d, want EXACTLY admitted=1 queued=1 rejected=1 (capacity running=1 queue=1 admits one to running, queues one, rejects one); transcript follows:\n%s",
			admittedCount, queuedCount, rejectedCount, h.transcript(sessionID))
	}
	// No ghost/lost: every task row maps to a distinct original delegation.
	if len(idxTask) != len(tasks) {
		t.Errorf("task rows (%d) do not match delegated task records (%d), ghost/lost detected", len(tasks), len(idxTask))
	}

	// Limits respected end-to-end (no unbounded growth, no leaks).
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
		t.Errorf("expected real provider calls (the admitted task), got %d", h.metrics().ProviderCallsTotal)
	}

	// Retained audit: task.cancelled retained for every task; no false positive
	// completion injected on session cancellation.
	audit := h.allEvents(t, sessionID)
	if !hasEventTypeIn(audit, evTaskCancelled) {
		t.Errorf("no task.cancelled event retained; transcript follows:\n%s", h.transcript(sessionID))
	}
	if hasEventTypeIn(audit, evBackgroundComplete) {
		t.Errorf("a positive background completion was injected despite session cancellation")
	}
	h.assertAllCallsUseModel(t, sessionID)
}
