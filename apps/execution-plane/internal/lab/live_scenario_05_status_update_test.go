//go:build live

package lab

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/digitalygo/envai-api/apps/execution-plane/internal/lab/task"
)

// Scenario 5 — status and same-task_id update. A background child is observed
// mid-run, then the PARENT — via a NEW user message and a second REAL
// delegate_task call with the SAME task_id (never via the direct
// /tasks/{id}/context endpoint) — appends extra context. The runtime must reply
// "Background task updated", must NOT create a second child, and the update must
// be persisted and delivered to the child. The task then finishes with a sanitized
// final-output preview.

func TestLiveScenario05StatusAndUpdate(t *testing.T) {
	h := startLive(t, nil)
	h.requireBudgetFor(t, 3) // parent-start + child + parent-update-turn (+ wake)
	const sessionID = "live_s5"
	h.createSession(t, sessionID)

	const prompt = `You are the orchestrator in a lab scenario.
Use delegate_task with background=true, subagent_type "general".
The child must create_file path "/r5/update_note.txt" content "S5_UPDATE" and return a
final output containing "S5_DONE". You will receive the running status immediately,
do not wait. Remember the returned task_id, you may need it later.`
	h.postMessage(t, sessionID, prompt)

	// Wait for the child to be observable as running via a real provider start.
	var tid string
	deadline := time.Now().Add(3 * time.Minute)
	for time.Now().Before(deadline) {
		tids := h.childTaskIDs(t, sessionID)
		if len(tids) >= 1 {
			tid = tids[0]
			break
		}
		time.Sleep(400 * time.Millisecond)
	}
	if tid == "" {
		t.Fatalf("no background child task appeared; transcript=\n%s", h.transcript(sessionID))
	}
	_ = h.waitForEventType(t, sessionID, map[string]bool{evProviderStarted: true}, 3*time.Minute)
	h.waitForTaskState(t, tid, map[string]bool{"running": true, "queued": true}, 2*time.Minute)

	// Append EXTRA CONTEXT by driving a SECOND REAL parent delegate_task call with
	// the SAME task_id, via a NEW user message — explicitly NOT the direct
	// /tasks/{id}/context endpoint.
	const update = "EXTRA_CONTEXT_5"
	h.postMessage(t, sessionID, "You started a background task earlier with task_id "+tid+
		". Call delegate_task AGAIN with the SAME task_id \""+tid+"\", background=true, "+
		"subagent_type \"general\", description \"context update\", and include this exact "+
		"context text in the prompt: \""+update+"\". Do NOT start a new task. After the tool "+
		"call returns, reply with the exact text \"Background task updated\" and nothing else.")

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

	// Terminal state with sanitized final output preview.
	final := h.waitForTaskState(t, tid, map[string]bool{"completed": true}, 3*time.Minute)
	if final.FinalOutputPreview == "" {
		t.Errorf("task %s empty final output preview", tid)
	}
	if key := h.apiKey(); key != "" && strings.Contains(final.FinalOutputPreview, key) {
		t.Errorf("final output preview leaks the api key")
	}

	h.assertStoreFile(t, sessionID, "/r5/update_note.txt", "S5_UPDATE")
	h.assertAllCallsUseModel(t, sessionID)

	// Parent should reach a completed status after the background wake re-turn.
	h.waitForStatus(t, sessionID, "completed", 2*time.Minute)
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
