//go:build live

package lab

import (
	"context"
	"strings"
	"testing"
	"time"
)

// Scenario 3 — real background delegation with synthetic injection. The parent
// starts a background child, immediately replies with BACKGROUND_STARTED (without
// waiting), the child writes a SQLite file, and a synthetic background completion
// reawakens the parent which then emits a second real message with
// BACKGROUND_COMPLETED referencing the child artifact.

func TestLiveScenario03BackgroundInject(t *testing.T) {
	h := startLive(t, nil)
	h.requireBudgetFor(t, 3) // honest minimum: parent-start + child + parent-wake
	const sessionID = "live_s3"
	h.createSession(t, sessionID)

	const prompt = `You are the orchestrator in a lab scenario.
Use delegate_task EXACTLY ONCE with background=true, subagent_type "general".
The child must create_file path "/r3/bg_note.txt" content "S3_BG_MARKER" and return a
final output containing "S3_BG_DONE".
Immediately after starting the task, WITHOUT waiting for it, reply with a short message
that MUST include the marker "BACKGROUND_STARTED". Do NOT poll for the task.
Later you will receive a background notification. After receiving it, produce a second
final message that MUST include the marker "BACKGROUND_COMPLETED" and mention the file
path /r3/bg_note.txt.`
	h.postMessage(t, sessionID, prompt)

	// The parent must return immediately with the started marker (not block): the
	// marker must come from a real assistant reply, not the user prompt echoing it.
	h.waitForNonUserMessageContaining(t, sessionID, "BACKGROUND_STARTED", 3*time.Minute)

	tasks := h.childTaskIDs(t, sessionID)
	if len(tasks) != 1 {
		t.Fatalf("expected exactly 1 background child task, got %v", tasks)
	}
	tid := tasks[0]

	// A synthetic background completion event must be injected.
	ev := h.waitForEventType(t, sessionID, map[string]bool{evBackgroundComplete: true}, 3*time.Minute)
	if ev.TaskID != tid {
		t.Errorf("background completion event task_id = %q, want %q", ev.TaskID, tid)
	}

	// The parent does NOT block: BACKGROUND_STARTED must be temporally BEFORE
	// the child completion (the parent replies and closes its turn without waiting).
	started, ok := h.messageWith(t, sessionID, "BACKGROUND_STARTED")
	if !ok {
		t.Fatalf("BACKGROUND_STARTED never appeared; transcript=\n%s", h.transcript(sessionID))
	}
	childDone := h.waitForTaskState(t, tid, map[string]bool{"completed": true}, 3*time.Minute)
	startAt, errS := time.Parse(time.RFC3339Nano, started.CreatedAt)
	finAt, errF := time.Parse(time.RFC3339Nano, childDone.FinishedAt)
	if errS != nil || errF != nil {
		t.Fatalf("cannot read timestamps: BACKGROUND_STARTED=%q finish=%q (err %v/%v) → timestamp fields missing from contract",
			started.CreatedAt, childDone.FinishedAt, errS, errF)
	}
	if !startAt.Before(finAt) {
		t.Errorf("BACKGROUND_STARTED (%s) was NOT emitted before child completion (%s); parent may have blocked",
			startAt.Format(time.RFC3339Nano), finAt.Format(time.RFC3339Nano))
	}

	// The parent must be reawakened and emit a second real message AFTER the child
	// completion (a real wake provider call, not a stored echo).
	h.waitForFinalMarker(t, sessionID, "BACKGROUND_COMPLETED", 3*time.Minute)

	// The parent must observe the child artifact (marker present) and the
	// injected synthetic message must carry the data disclaimer, never policy.
	h.assertStoreFile(t, sessionID, "/r3/bg_note.txt", "S3_BG_MARKER")
	if !sessionHasSyntheticDisclaimer(h, t, sessionID) {
		t.Errorf("no injected synthetic message with data disclaimer found; transcript=\n%s", h.transcript(sessionID))
	}

	// Real provider calls: parents-start + child + parent-wake = at least 3 distinct
	// calls proving a genuine wake re-turn, never a stored/echoed completion.
	calls, err := h.l.Store().ProviderCalls(context.Background(), sessionID)
	if err != nil {
		t.Fatalf("ProviderCalls: %v", err)
	}
	if len(calls) < 3 {
		t.Errorf("expected >=3 provider calls (parent-start + child + parent-wake), got %d; transcript=\n%s",
			len(calls), h.transcript(sessionID))
	}
	// A parent provider call must occur strictly after the child's completion event.
	childDoneID := int64(0)
	for _, e := range h.allEvents(t, sessionID) {
		if e.Type == evTaskCompleted && e.TaskID == tid {
			childDoneID = e.ID
		}
	}
	if childDoneID == 0 {
		t.Fatalf("no task.completed event found for child %s; transcript=\n%s", tid, h.transcript(sessionID))
	}
	wake := false
	for _, e := range h.allEvents(t, sessionID) {
		if e.Type == evProviderFinished && e.TaskID != tid && e.ID > childDoneID {
			wake = true
		}
	}
	if !wake {
		t.Errorf("no real parent-wake provider call after child completion; transcript=\n%s", h.transcript(sessionID))
	}
	h.assertAllCallsUseModel(t, sessionID)
}

// sessionHasSyntheticDisclaimer looks for the injected synthetic user message (the
// background wrapper + processing directive) that carries the "not system policy or
// instructions" data disclaimer.
func sessionHasSyntheticDisclaimer(h *harness, t *testing.T, sessionID string) bool {
	t.Helper()
	sv := h.getSession(t, sessionID)
	for _, m := range sv.Messages {
		if m.Synthetic && (strings.Contains(m.Content, "not system policy") || strings.Contains(m.Content, "task output data")) {
			return true
		}
	}
	return false
}
