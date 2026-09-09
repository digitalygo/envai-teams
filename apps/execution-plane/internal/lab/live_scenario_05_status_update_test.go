//go:build live

package lab

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/config"
	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/task"
)

// Scenario 5 — status and same-task_id context delivery under a REAL mid-run
// window. A background child is observed mid-run, then the PARENT — via a NEW
// user message and a second REAL delegate_task call with the SAME task_id (never
// via the direct /tasks/{id}/context endpoint) — appends extra context. The
// runtime must reply "Background task updated", must NOT create a second child,
// and the update must be delivered INTO the still-running child.
//
// The child is given a bounded, deterministic chain of meaningful real file-tool
// operations with EXACTLY ONE tool call per child turn (turn 1 create step_a,
// turn 2 create step_c). That two-tool window gives the parent a real opportunity
// to send the same-task context while the child is still mid-run. The secret is
// NEVER present in the child's initial prompt, so it can only reach the child's
// final output if the runtime genuinely delivers the same-task context update
// into the child's subsequent turn. After the update arrives the child MUST NOT
// call another tool; it returns ONE concise plain-text final output containing
// BOTH the exact delivered marker (S5_DELIVERED_9F3A) AND "S5_DONE". This avoids
// flaky post-update create_file tool syntax (a post-update turn that greets twice
// would be a DSML protocol violation) while still proving actual delivery.

func TestLiveScenario05StatusAndUpdate(t *testing.T) {
	// MaxProviderConcurrency=1 for this scenario ONLY: the single shared provider
	// semaphore enforces FIFO/backpressure so the SERIALIZED parent actor gets a real
	// opportunity to process the same-task_id context update (its second delegate
	// call) while the child still holds the in-flight provider slot mid-run. With a
	// higher concurrency the parent and child provider calls could run side by side
	// and the update is observable only after the child also finishes, never
	// closing the race this scenario targets. This concurrency limit is event-driven
	// (no sleep): the parent's own turn is naturally serialized behind the child's
	// active call by the semaphore.
	h := startLive(t, func(cfg *config.Config) {
		cfg.MaxProviderConcurrency = 1
	})
	// Honest minimum (observed live): parent initial + ack (2), child pre-update
	// step_a + step_c + post-update final (3), parent update-turn + ack (2),
	// background wake re-turn (1) — 8 real provider calls under the serialized
	// single-slot provider. This is the expected provider-call floor; no
	// post-update tool call is part of the scenario.
	h.requireBudgetFor(t, 8)
	const sessionID = "live_s5"
	h.createSession(t, sessionID)

	// Distinctive arbitrary marker text. It is NEVER present in the child's initial
	// prompt, so its appearance in the child's FINAL OUTPUT is proof the runtime
	// genuinely delivers the same-task context update into the running child.
	const update = "S5_DELIVERED_9F3A"

	// Initial prompt: the orchestrator starts a background child running a bounded
	// chain (one tool call per turn). The prompt makes it unambiguous that the exact
	// arbitrary text of a later context update IS the marker value itself — there is
	// NO separate secret/prefix to wait for. After the two artifact turns the child
	// must NOT call any more tools; it waits for the update and then returns one
	// concise plain-text final output carrying BOTH the delivered marker verbatim
	// AND "S5_DONE". The value S5_DELIVERED_9F3A is NOT in this prompt, so its
	// presence in the final output is proof of runtime delivery.
	const prompt = `You are the orchestrator in a lab scenario.
Use delegate_task with background=true, subagent_type "general".
The child MUST execute this bounded, deterministic chain of real file-tool
operations, with EXACTLY ONE tool call per turn, in this fixed order:
  turn 1: create_file path "/r5/step_a.txt" content "S5_STEP_A"
  turn 2: create_file path "/r5/step_c.txt" content "S5_STEP_C"
Do NOT combine two tool calls in one turn. After turn 2 the child MUST NOT call
any tool again. Later, while the child is still working, a context update will be
delivered. The EXACT TEXT of that context update — whatever arbitrary text it is —
IS the marker value itself; there is no separate secret, prefix, or label. The
child must NOT respond to the update with any tool call. Once the update has
arrived, the child must return ONE concise plain-text final output (no tool
calls) containing BOTH the exact delivered context-update text, copied verbatim,
AND the literal text "S5_DONE". Do not guess the delivered text; copy only what
the update actually contains.
You will receive the running status immediately, do not wait. Remember the
returned task_id, you may need it later.`
	h.postMessage(t, sessionID, prompt)

	// Event-driven discovery of the child task (real event, not a blind sleep loop).
	ev := h.waitForEventType(t, sessionID, map[string]bool{evTaskQueued: true}, 2*time.Minute)
	tid := ev.TaskID
	if tid == "" {
		t.Fatalf("queued child event carried no task id; transcript=\n%s", h.transcript(sessionID))
	}
	h.waitForEventType(t, sessionID, map[string]bool{evProviderStarted: true}, 3*time.Minute)

	// Wait until the child is genuinely mid-chain: step_a exists (its turn-1 file
	// tool runs) but the run is not yet terminal. This is the real window during
	// which the parent sends the same-task context update.
	h.waitForStoreFile(t, sessionID, "/r5/step_a.txt", 2*time.Minute)

	// Append EXTRA CONTEXT by driving a SECOND REAL parent delegate_task call with
	// the SAME task_id, via a NEW user message — explicitly NOT the direct
	// /tasks/{id}/context endpoint. The parent relays the marker in the delegate
	// prompt, which the runtime delivers into the running child.
	h.postMessage(t, sessionID, "You started a background task earlier with task_id "+tid+
		". The promised marker payload for that child is exactly: \""+update+"\" \u2014 no other "+
		"secret, prefix, or label is expected; the payload text itself is the value. Call "+
		"delegate_task AGAIN with the SAME task_id \""+tid+"\", background=true, subagent_type "+
		"\"general\", description \"context update\", and deliver that exact marker payload "+
		update+" in the prompt so the child receives it verbatim. Do NOT start a new task. "+
		"After the tool call returns, reply with the exact text \"Background task updated\" and "+
		"nothing else.")

	// The runtime must answer the same-task_id delegation with the dedicated marker,
	// produced by a real tool result / assistant turn (never the user prompt echo).
	h.waitForNonUserMessageContaining(t, sessionID, "Background task updated", 3*time.Minute)

	// No second child may be created; still exactly the original task.
	if got := h.childTaskIDs(t, sessionID); len(got) != 1 || got[0] != tid {
		t.Fatalf("same task_id created/swapped a child: got %v, want [%s]", got, tid)
	}

	// Update persisted and notified: visible via HTTP and in SQLite.
	after := h.getTask(t, tid)
	if !hasContext(after, update) {
		t.Errorf("context update not visible via HTTP: %+v", after.ContextUpdates)
	}
	ups, err := h.l.Store().ListContextUpdates(context.Background(), tid)
	if err != nil {
		t.Fatal(err)
	}
	if !hasContextContent(ups, update) {
		t.Errorf("context update not persisted in SQLite: %+v", ups)
	}

	// Terminal wait accepts ANY terminal state so a failure surfaces DIAGNOSTICALLY
	// right now instead of a pointless 3-minute wait that only polls for completed.
	final := h.waitForTaskState(t, tid, map[string]bool{"completed": true, "failed": true, "cancelled": true}, 3*time.Minute)
	if final.State != "completed" {
		t.Fatalf("child task %s ended in state %q, want completed; transcript=\n%s", tid, final.State, h.transcript(sessionID))
	}

	// Sanitized final output preview must carry BOTH markers: S5_DONE (the child's
	// own final marker) and the delivered context-update marker S5_DELIVERED_9F3A,
	// which does not occur in the child's initial prompt. The delivered marker in the
	// final preview is proof the runtime really delivered the same-task context
	// update into the child's running turn — closing the race window with no
	// post-update tool call. Also verify key redaction.
	if final.FinalOutputPreview == "" {
		t.Errorf("task %s empty final output preview", tid)
	}
	if key := h.apiKey(); key != "" && strings.Contains(final.FinalOutputPreview, key) {
		t.Errorf("final output preview leaks the api key")
	}
	if !strings.Contains(final.FinalOutputPreview, update) {
		t.Errorf("final output preview %q does not contain the delivered marker %q; the same-task update never reached the child (race not closed)", sanitize(final.FinalOutputPreview), update)
	}
	if !strings.Contains(final.FinalOutputPreview, "S5_DONE") {
		t.Errorf("final output preview %q does not contain S5_DONE", sanitize(final.FinalOutputPreview))
	}

	// Intermediate artifacts of the deterministic chain: step_a and step_c written
	// in their own turns as required.
	h.assertStoreFile(t, sessionID, "/r5/step_a.txt", "S5_STEP_A")
	h.assertStoreFile(t, sessionID, "/r5/step_c.txt", "S5_STEP_C")

	h.assertAllCallsUseModel(t, sessionID)

	// Parent should reach a completed status after the background wake re-turn.
	h.waitForStatus(t, sessionID, "completed", 2*time.Minute)
}

// waitForStoreFile polls the SQLite-backed store until the exact virtual file
// exists (bounded by timeout), proving a real artifact is produced. It is
// diagnostic-safe and fails the test only on timeout. The file write happens
// right after the child's turn-1 provider call, so this marks the child as
// genuinely mid-chain without a runtime sleep.
func (h *harness) waitForStoreFile(t *testing.T, sessionID, path string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if fileExists(h, t, sessionID, path) {
			return
		}
		time.Sleep(150 * time.Millisecond)
	}
	t.Fatalf("virtual file %q never appeared within %s; transcript=\n%s", path, timeout, h.transcript(sessionID))
}

func hasContext(tv taskView, want string) bool {
	for _, u := range tv.ContextUpdates {
		if strings.Contains(u.Content, want) {
			return true
		}
	}
	return false
}

func hasContextContent(ups []task.ContextUpdate, want string) bool {
	for _, u := range ups {
		if strings.Contains(u.Content, want) {
			return true
		}
	}
	return false
}

func (h *harness) apiKey() string {
	return h.cfg.OpenRouterAPIKey
}
