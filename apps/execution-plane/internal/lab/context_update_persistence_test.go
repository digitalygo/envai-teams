package lab

// Deterministic tests for context-update persistence ordering: a
// context update is constructed WITHOUT mutating the in-memory history, persisted
// FIRST, and only a durable save commits the in-memory history AND pending queue.
// A failed save must leave no in-memory/pending/store mutation and surface a
// distinct structured task_persistence error to the parent (never task_not_active).
// All tests are OFFLINE (no provider).

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/store"
	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/task"
)

// TestContextUpdatePersistedBeforeCommit pins the ordering: the update is saved
// durably and only then appears in the in-memory history and pending queue; a
// failed save mutates neither history nor pending nor the store.
func TestContextUpdatePersistedBeforeCommit(t *testing.T) {
	l, dbPath := onDiskLab(t)
	sid := "ses_cu_order"
	_ = l.store.CreateSession(context.Background(), sid)
	s, _ := l.newSession(sid)
	l.putSession(sid, s)

	tr := l.newTaskRuntime(s, testDelegateArgs(), false)
	if err := tr.admitQueued(s, 0); err != nil {
		t.Fatalf("admitQueued: %v", err)
	}

	// Durably saved update commits history and is delivered.
	if err := tr.deliverUpdate(context.Background(), "alpha"); err != nil {
		t.Fatalf("deliverUpdate (open store): %v", err)
	}
	if len(tr.tk.ContextUpdates) != 1 {
		t.Fatalf("history len after successful save = %d, want 1", len(tr.tk.ContextUpdates))
	}
	if drained := tr.drainUpdates(); len(drained) != 1 || drained[0] != "alpha" {
		t.Fatalf("drained after successful save = %v, want [alpha]", drained)
	}
	beforeHist := len(tr.tk.ContextUpdates) // 1

	// Close the store: the next save must fail, leaving history/pending/store
	// untouched.
	if err := l.store.Close(); err != nil {
		t.Fatalf("store.Close: %v", err)
	}
	err := tr.deliverUpdate(context.Background(), "beta")
	if err == nil {
		t.Fatal("deliverUpdate with closed store = nil, want wrapped persistence error")
	}
	if !errors.Is(err, errTaskPersistence) {
		t.Fatalf("deliverUpdate error = %v, want wrapped errTaskPersistence", err)
	}
	// No in-memory history mutation on failure.
	if len(tr.tk.ContextUpdates) != beforeHist {
		t.Errorf("history mutated on failed save: len=%d, want %d", len(tr.tk.ContextUpdates), beforeHist)
	}
	// No pending mutation on failure.
	if len(tr.pending) != 0 {
		t.Errorf("pending mutated on failed save: len=%d, want 0", len(tr.pending))
	}
	// The in-memory history entry (if any) still holds only the committed update.
	if len(tr.tk.ContextUpdates) > 0 && tr.tk.ContextUpdates[len(tr.tk.ContextUpdates)-1].Content == "beta" {
		t.Errorf("failed update leaked into in-memory history")
	}
	// Reopen the store: only "alpha" persisted, never "beta".
	ro, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	defer func() { _ = ro.Close() }()
	ups, err := ro.ListContextUpdates(context.Background(), tr.taskID())
	if err != nil {
		t.Fatalf("ListContextUpdates: %v", err)
	}
	if len(ups) != 1 || ups[0].Content != "alpha" {
		t.Errorf("stored context updates = %+v, want only [alpha]", ups)
	}
}

// TestContextUpdatePersistenceParentErrorCode pins that a persistence failure
// surfaces a distinct structured tool error (task_persistence), never
// task_not_active; the caller maps an empty return to task_not_active.
func TestContextUpdatePersistenceParentErrorCode(t *testing.T) {
	l := offlineLab(t, nil)
	sid := "ses_cu_code"
	_ = l.store.CreateSession(context.Background(), sid)
	s, _ := l.newSession(sid)
	l.putSession(sid, s)

	tr := l.newTaskRuntime(s, testDelegateArgs(), false)
	if err := tr.admitQueued(s, 0); err != nil {
		t.Fatalf("admitQueued: %v", err)
	}
	// newTaskRuntime already registered the runtime as active.
	if _, ok := l.activeRuntime(tr.taskID()); !ok {
		t.Fatalf("task not active after newTaskRuntime")
	}

	// Close the store: a deliver must fail distinctly.
	if err := l.store.Close(); err != nil {
		t.Fatalf("store.Close: %v", err)
	}
	ok, text := s.handleActiveTaskUpdate(tr.taskID(), "payload")
	if ok {
		t.Fatal("handleActiveTaskUpdate with closed store returned ok=true")
	}
	if !strings.Contains(text, `"error":"task_persistence"`) {
		t.Errorf("parent error = %q, want structured task_persistence, not task_not_active", text)
	}
}

// TestContextUpdateNotActiveAndBufferErrorCode pins the distinct codes for the
// non-persistence rejections: an unknown/terminal id stays task_not_active (empty
// return), and a full buffer surfaces an explicit context_update_buffer_full
// error.
func TestContextUpdateNotActiveAndBufferErrorCode(t *testing.T) {
	l := testLab(t, nil)
	sess := l.mkSession("ses_cu_codes")
	l.putSession(sess.id, sess)

	// Unknown task id: ok=false, empty text (caller maps to task_not_active).
	ok, text := sess.handleActiveTaskUpdate("task_does_not_exist", "x")
	if ok {
		t.Fatal("handleActiveTaskUpdate on unknown id returned ok=true")
	}
	if text != "" {
		t.Errorf("unknown id returned text %q, want empty (task_not_active path)", text)
	}

	// Active task with a full buffer: explicit buffer error, not task_not_active.
	tr := l.newTaskRuntime(sess, testDelegateArgs(), false)
	if err := tr.admitQueued(sess, 0); err != nil {
		t.Fatalf("admitQueued: %v", err)
	}
	for i := 0; i < taskUpdateChanCap; i++ {
		if err := tr.deliverUpdate(context.Background(), "u"); err != nil {
			t.Fatalf("deliverUpdate %d: %v", i, err)
		}
	}
	ok, text = sess.handleActiveTaskUpdate(tr.taskID(), "overflow")
	if ok {
		t.Fatal("handleActiveTaskUpdate on full buffer returned ok=true")
	}
	if !strings.Contains(text, `"error":"context_update_buffer_full"`) {
		t.Errorf("full-buffer parent error = %q, want context_update_buffer_full", text)
	}
}

// TestPrepareCommitContextUpdate exercises the task-package prepare/commit split
// directly: PrepareContextUpdate constructs without mutating history, and
// CommitContextUpdate persists the record into history.
func TestPrepareCommitContextUpdate(t *testing.T) {
	tk := &task.Task{ID: "task_prep"}
	cu := tk.PrepareContextUpdate("content")
	// Prepare must NOT mutate the in-memory history.
	if len(tk.ContextUpdates) != 0 {
		t.Fatalf("PrepareContextUpdate mutated history: len=%d, want 0", len(tk.ContextUpdates))
	}
	if cu.TaskID != "task_prep" || cu.Content != "content" {
		t.Fatalf("prepared context update = %+v", cu)
	}
	tk.CommitContextUpdate(cu)
	if len(tk.ContextUpdates) != 1 || tk.ContextUpdates[0].Content != "content" {
		t.Fatalf("CommitContextUpdate did not append: %+v", tk.ContextUpdates)
	}
	// AppendContextUpdate remains the combined convenience API.
	cu2 := tk.AppendContextUpdate("second")
	if len(tk.ContextUpdates) != 2 || tk.ContextUpdates[1].Content != "second" {
		t.Fatalf("AppendContextUpdate combined path failed: %+v", tk.ContextUpdates)
	}
	if cu2.TaskID != "task_prep" {
		t.Errorf("AppendContextUpdate returned update with TaskID %q", cu2.TaskID)
	}
}
