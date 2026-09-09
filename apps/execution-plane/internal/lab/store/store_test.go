package store

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/provider"
	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/task"
	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/vfs"
)

// store_test verifies SQLite file semantics and task/event persistence strictly
// through the store API (backed on modernc.org/sqlite); the test must never
// touch raw SQL or the driver directly.

// intPtr converts n to a *int for Message.CallIndex. An untyped int literal
// cannot be assigned to a *int field, so the conversion is explicit.
func intPtr(n int) *int { return &n }

func newStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(":memory:")
	if err != nil {
		t.Fatalf("Open(:memory:) error: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func mustSession(t *testing.T, s *Store, id string) {
	t.Helper()
	if err := s.CreateSession(context.Background(), id); err != nil {
		t.Fatalf("CreateSession(%s): %v", id, err)
	}
}

func TestFileLifecycleThroughAPI(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	mustSession(t, s, "ses_1")

	if err := s.CreateFile(ctx, "ses_1", "/r/file.txt", []byte("hello")); err != nil {
		t.Fatalf("CreateFile: %v", err)
	}
	got, err := s.ReadFile(ctx, "ses_1", "/r/file.txt")
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if string(got) != "hello" {
		t.Fatalf("ReadFile = %q, want hello", got)
	}
	if err := s.UpdateFile(ctx, "ses_1", "/r/file.txt", []byte("updated")); err != nil {
		t.Fatalf("UpdateFile: %v", err)
	}
	got, _ = s.ReadFile(ctx, "ses_1", "/r/file.txt")
	if string(got) != "updated" {
		t.Fatalf("after update = %q", got)
	}
	if err := s.DeleteFile(ctx, "ses_1", "/r/file.txt"); err != nil {
		t.Fatalf("DeleteFile: %v", err)
	}
	ok, err := s.FileExists(ctx, "ses_1", "/r/file.txt")
	if err != nil || ok {
		t.Fatalf("FileExists after delete = %v,%v want false,nil", ok, err)
	}
}

func TestCreateFileTwiceFails(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	mustSession(t, s, "ses_1")
	if err := s.CreateFile(ctx, "ses_1", "/x", []byte("a")); err != nil {
		t.Fatal(err)
	}
	err := s.CreateFile(ctx, "ses_1", "/x", []byte("b"))
	if !errors.Is(err, ErrFileExists) {
		t.Fatalf("CreateFile twice = %v, want ErrFileExists", err)
	}
}

func TestUpdateFileMissingFails(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	mustSession(t, s, "ses_1")
	if err := s.UpdateFile(ctx, "ses_1", "/missing", []byte("x")); !errors.Is(err, ErrFileNotFound) {
		t.Fatalf("UpdateFile missing = %v, want ErrFileNotFound", err)
	}
}

func TestDeleteFileMissingFails(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	mustSession(t, s, "ses_1")
	if err := s.DeleteFile(ctx, "ses_1", "/missing"); !errors.Is(err, ErrFileNotFound) {
		t.Fatalf("DeleteFile missing = %v, want ErrFileNotFound", err)
	}
}

func TestReadFileMissingFails(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	mustSession(t, s, "ses_1")
	if _, err := s.ReadFile(ctx, "ses_1", "/missing"); !errors.Is(err, ErrFileNotFound) {
		t.Fatalf("ReadFile missing = %v, want ErrFileNotFound", err)
	}
}

func TestStoreRejectsNonCanonicalPath(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	mustSession(t, s, "ses_1")
	bad := []string{"", "relative.txt", "/a/../b", "/a//b", "/a/", "/a/./b", "/a\x00b"}
	for _, p := range bad {
		if err := s.CreateFile(ctx, "ses_1", p, []byte("x")); err == nil {
			t.Errorf("CreateFile(%q) = nil, want canonicalization error", p)
		}
		// traversal must be rejected by the vfs sentinel
		if p == "/a/../b" || p == "/a/.." {
			if err := s.CreateFile(ctx, "ses_1", p, []byte("x")); !errors.Is(err, vfs.ErrTraversal) {
				t.Errorf("CreateFile(%q) = %v, want vfs.ErrTraversal", p, err)
			}
		}
	}
}

func TestFilesScopedToSession(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	mustSession(t, s, "ses_a")
	mustSession(t, s, "ses_b")
	if err := s.CreateFile(ctx, "ses_a", "/same.txt", []byte("A")); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateFile(ctx, "ses_b", "/same.txt", []byte("B")); err != nil {
		t.Fatal(err)
	}
	ga, _ := s.ReadFile(ctx, "ses_a", "/same.txt")
	gb, _ := s.ReadFile(ctx, "ses_b", "/same.txt")
	if string(ga) != "A" || string(gb) != "B" {
		t.Fatalf("session scoping broken: A=%q B=%q", ga, gb)
	}
	// deleting in one session leaves the other intact
	if err := s.DeleteFile(ctx, "ses_a", "/same.txt"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ReadFile(ctx, "ses_b", "/same.txt"); err != nil {
		t.Fatalf("ses_b file lost: %v", err)
	}
}

func TestListFiles(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	mustSession(t, s, "ses_1")
	for _, p := range []string{"/a.txt", "/b.txt", "/c.txt"} {
		if err := s.CreateFile(ctx, "ses_1", p, []byte("x")); err != nil {
			t.Fatal(err)
		}
	}
	files, err := s.ListFiles(ctx, "ses_1")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 3 {
		t.Fatalf("ListFiles len = %d, want 3", len(files))
	}
	paths := make([]string, 0, len(files))
	for _, f := range files {
		paths = append(paths, f.Path)
	}
	want := []string{"/a.txt", "/b.txt", "/c.txt"}
	if !reflect.DeepEqual(paths, want) {
		t.Fatalf("ListFiles = %v, want %v (sorted)", paths, want)
	}
}

func TestTaskStatePersistence(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	mustSession(t, s, "ses_1")

	tk := &task.Task{ID: "task_1", SessionID: "ses_1", SubagentType: "general", State: task.StateQueued}
	if err := s.CreateTask(ctx, tk); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateTaskState(ctx, "task_1", task.StateQueued, task.StateRunning); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetTask(ctx, "task_1")
	if err != nil {
		t.Fatal(err)
	}
	if got.State != task.StateRunning {
		t.Fatalf("GetTask.State = %s, want running", got.State)
	}
	// invalid transition from running to queued must fail and leave state unchanged
	if err := s.UpdateTaskState(ctx, "task_1", task.StateRunning, task.StateQueued); !errors.Is(err, task.ErrInvalidTransition) {
		t.Fatalf("invalid transition = %v, want task.ErrInvalidTransition", err)
	}
}

// TestUpdateTaskStateCompareAndSetMismatch verifies the CAS contract: supplying a
// stale `from` must fail with ErrStateMismatch and leave the persisted
// state untouched — a stale writer can never overwrite the current persisted transition.
func TestUpdateTaskStateCompareAndSetMismatch(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	mustSession(t, s, "ses_1")

	tk := &task.Task{ID: "task_1", SessionID: "ses_1", State: task.StateQueued}
	if err := s.CreateTask(ctx, tk); err != nil {
		t.Fatal(err)
	}
	// Advance to running with the correct `from`.
	if err := s.UpdateTaskState(ctx, "task_1", task.StateQueued, task.StateRunning); err != nil {
		t.Fatal(err)
	}
	// A stale writer whose `from=queued` no longer matches the persisted running
	// state must be rejected by CAS (not blindly applied).
	if err := s.UpdateTaskState(ctx, "task_1", task.StateQueued, task.StateCompleted); !errors.Is(err, ErrStateMismatch) {
		t.Fatalf("stale from=queued -> completed = %v, want ErrStateMismatch", err)
	}
	got, err := s.GetTask(ctx, "task_1")
	if err != nil {
		t.Fatal(err)
	}
	if got.State != task.StateRunning {
		t.Fatalf("state after CAS mismatch = %s, want running (must remain unchanged)", got.State)
	}
}

// TestTaskPIDPersistence verifies a task's PID round-trips through the store — the
// live same-process view depends on it to prove children are goroutines, not OS
// subprocesses.
func TestTaskPIDPersistence(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	mustSession(t, s, "ses_1")
	tk := &task.Task{ID: "task_pid", SessionID: "ses_1", State: task.StateQueued, PID: 12345}
	if err := s.CreateTask(ctx, tk); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetTask(ctx, "task_pid")
	if err != nil {
		t.Fatal(err)
	}
	if got.PID != 12345 {
		t.Errorf("PID = %d, want 12345", got.PID)
	}
}

func TestTaskContextUpdatePersistence(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	mustSession(t, s, "ses_1")
	if err := s.SaveContextUpdate(ctx, task.ContextUpdate{ID: "upd_1", TaskID: "task_1", Content: "context A"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveContextUpdate(ctx, task.ContextUpdate{ID: "upd_2", TaskID: "task_1", Content: "context B"}); err != nil {
		t.Fatal(err)
	}
	ups, err := s.ListContextUpdates(ctx, "task_1")
	if err != nil {
		t.Fatal(err)
	}
	if len(ups) != 2 || ups[0].Content != "context A" || ups[1].Content != "context B" {
		t.Fatalf("ListContextUpdates = %+v", ups)
	}
}

func TestEventAppendAndAfter(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	mustSession(t, s, "ses_1")
	_, err := s.AppendEvent(ctx, Event{SessionID: "ses_1", Type: "task.started", TaskID: "t1"})
	if err != nil {
		t.Fatal(err)
	}
	id2, err := s.AppendEvent(ctx, Event{SessionID: "ses_1", Type: "task.completed", TaskID: "t1"})
	if err != nil {
		t.Fatal(err)
	}
	all, err := s.Events(ctx, "ses_1", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 {
		t.Fatalf("Events(after=0) len = %d, want 2", len(all))
	}
	after, err := s.Events(ctx, "ses_1", all[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != 1 {
		t.Fatalf("Events(after=first) len = %d, want 1", len(after))
	}
	if after[0].ID != id2 {
		t.Errorf("after[0].ID = %d, want %d", after[0].ID, id2)
	}
}

func TestProviderCallRecording(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	mustSession(t, s, "ses_1")
	u := provider.Usage{PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15}
	err := s.RecordProviderCall(ctx, "ses_1", "task_1", "deepseek/deepseek-v4-flash-0731",
		"deepseek/deepseek-v4-flash-0731", u, 0, provider.CostSourceEstimated, "")
	if err != nil {
		t.Fatal(err)
	}
	calls, err := s.ProviderCalls(ctx, "ses_1")
	if err != nil {
		t.Fatal(err)
	}
	if len(calls) != 1 {
		t.Fatalf("ProviderCalls len = %d", len(calls))
	}
	if calls[0].Model != "deepseek/deepseek-v4-flash-0731" {
		t.Errorf("call model = %q", calls[0].Model)
	}
	if calls[0].Usage.TotalTokens != 15 {
		t.Errorf("call usage = %+v", calls[0].Usage)
	}
	if calls[0].CostSource != provider.CostSourceEstimated {
		t.Errorf("cost source = %v", calls[0].CostSource)
	}
	// The compatibility API records a real (non-zero) window so parallelism
	// overlap proofs never trip on zero timestamps.
	if calls[0].StartedAt.IsZero() || calls[0].FinishedAt.IsZero() {
		t.Errorf("window timestamps missing: started=%v finished=%v", calls[0].StartedAt, calls[0].FinishedAt)
	}
}

// TestProviderCallWindowPersistence exercises the real-window runtime API: an
// explicit started/finished window must round-trip through persistence so live
// overlap proofs can rely on persisted windows.
func TestProviderCallWindowPersistence(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	mustSession(t, s, "ses_1")
	started := time.Unix(1700000000, 0)
	finished := time.Unix(1700000002, 0)
	u := provider.Usage{PromptTokens: 1, CompletionTokens: 1, TotalTokens: 2}
	if err := s.RecordProviderCallWindow(ctx, "ses_1", "task_1", "m", "m", u, 0, provider.CostSourceEstimated, "", started, finished); err != nil {
		t.Fatalf("RecordProviderCallWindow: %v", err)
	}
	calls, err := s.ProviderCalls(ctx, "ses_1")
	if err != nil {
		t.Fatal(err)
	}
	if len(calls) != 1 {
		t.Fatalf("ProviderCalls len = %d", len(calls))
	}
	if !calls[0].StartedAt.Equal(started) || !calls[0].FinishedAt.Equal(finished) {
		t.Errorf("window not preserved: started=%v finished=%v, want %v..%v",
			calls[0].StartedAt, calls[0].FinishedAt, started, finished)
	}
}

// TestSessionMetadata exercises workspace/chat/status/timestamp session metadata.
func TestSessionMetadata(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	mustSession(t, s, "ses_1")
	if err := s.CreateSessionWithMeta(ctx, "ses_2", "wsp_x", "chat_y"); err != nil {
		t.Fatalf("CreateSessionWithMeta: %v", err)
	}
	if err := s.SetSessionMetadata(ctx, "ses_1", "wsp_x", "chat_y"); err != nil {
		t.Fatalf("SetSessionMetadata: %v", err)
	}
	if err := s.UpdateSessionStatus(ctx, "ses_1", "running"); err != nil {
		t.Fatalf("UpdateSessionStatus: %v", err)
	}
	m, err := s.SessionMeta(ctx, "ses_1")
	if err != nil {
		t.Fatalf("SessionMeta: %v", err)
	}
	if m.WorkspaceID != "wsp_x" || m.ChatID != "chat_y" || m.Status != "running" {
		t.Errorf("session meta = %+v", m)
	}
	if m.CreatedAt.IsZero() {
		t.Errorf("session created_at missing")
	}
	if m.UpdatedAt == nil {
		t.Errorf("session updated_at missing after status/metadata updates")
	}
	if _, err := s.SessionMeta(ctx, "missing"); !errors.Is(err, ErrNotFound) {
		t.Errorf("SessionMeta(missing) = %v, want ErrNotFound", err)
	}
}

// TestAuditRetainedAfterSessionDelete verifies the audit contract: events and task
// records survive session deletion (only virtual files die with the session).
func TestAuditRetainedAfterSessionDelete(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	mustSession(t, s, "ses_1")
	tk := &task.Task{ID: "task_audit", SessionID: "ses_1", State: task.StateQueued}
	if err := s.CreateTask(ctx, tk); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AppendEvent(ctx, Event{SessionID: "ses_1", Type: "task.started", TaskID: "task_audit"}); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateFile(ctx, "ses_1", "/f.txt", []byte("x")); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteSession(ctx, "ses_1"); err != nil {
		t.Fatal(err)
	}
	// Session is gone…
	if ok, _ := s.SessionExists(ctx, "ses_1"); ok {
		t.Fatal("session should be gone")
	}
	// …and its virtual files are gone…
	if _, err := s.ReadFile(ctx, "ses_1", "/f.txt"); err == nil {
		t.Fatal("file should be gone after session delete")
	}
	// …but audit events are retained…
	evts, err := s.Events(ctx, "ses_1", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(evts) != 1 || evts[0].Type != "task.started" {
		t.Errorf("audit events not retained: %+v", evts)
	}
	// …and the task record remains queryable.
	got, err := s.GetTask(ctx, "task_audit")
	if err != nil {
		t.Fatalf("task audit lost after session delete: %v", err)
	}
	if got.ID != "task_audit" {
		t.Errorf("retrieved task = %q", got.ID)
	}
}

// TestPragmasConfigured verifies the pure-Go pragmas are applied without breaking
// :memory: databases: busy_timeout and foreign_keys are on, and on-disk databases
// switch to WAL while :memory: stays in the default journal mode.
func TestPragmasConfigured(t *testing.T) {
	// In-memory: must open cleanly and stay in-memory journal mode.
	mem, err := Open(":memory:")
	if err != nil {
		t.Fatalf("Open(:memory:): %v", err)
	}
	defer func() { _ = mem.Close() }()
	assertPragma(t, mem, "busy_timeout", func(n int64) bool { return n == 5000 })
	assertPragma(t, mem, "foreign_keys", func(n int64) bool { return n == 1 })

	// On-disk: WAL journal mode must be applied. Assert it on the live database,
	// not merely that Open() succeeded.
	disk, err := Open(filepath.Join(t.TempDir(), "lab.db"))
	if err != nil {
		t.Fatalf("Open(disk): %v", err)
	}
	defer func() { _ = disk.Close() }()
	assertPragma(t, disk, "busy_timeout", func(n int64) bool { return n == 5000 })
	assertPragma(t, disk, "foreign_keys", func(n int64) bool { return n == 1 })
	// The on-disk database must actually be in WAL journal mode (multi-reader
	// durability), queried straight from the disk DB.
	assertJournalMode(t, disk, "wal")
}

// assertJournalMode reads the live PRAGMA journal_mode string from a store and
// asserts it equals want (e.g. "wal").
func assertJournalMode(t *testing.T, s *Store, want string) {
	t.Helper()
	var mode string
	if err := s.db.QueryRow("PRAGMA journal_mode").Scan(&mode); err != nil {
		t.Fatalf("PRAGMA journal_mode: %v", err)
	}
	if strings.EqualFold(mode, want) == false {
		t.Errorf("PRAGMA journal_mode = %q, want %q (on-disk DB must use WAL)", mode, want)
	}
}

func assertPragma(t *testing.T, s *Store, name string, check func(int64) bool) {
	t.Helper()
	var n int64
	if err := s.db.QueryRow("PRAGMA " + name).Scan(&n); err != nil {
		t.Fatalf("PRAGMA %s: %v", name, err)
	}
	if !check(n) {
		t.Errorf("PRAGMA %s = %d, failed check", name, n)
	}
}

func TestSessionExistsAndDeleteRemovesFiles(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	mustSession(t, s, "ses_1")
	if err := s.CreateFile(ctx, "ses_1", "/f.txt", []byte("x")); err != nil {
		t.Fatal(err)
	}
	if ok, _ := s.SessionExists(ctx, "ses_1"); !ok {
		t.Fatal("session should exist")
	}
	if err := s.DeleteSession(ctx, "ses_1"); err != nil {
		t.Fatal(err)
	}
	if ok, _ := s.SessionExists(ctx, "ses_1"); ok {
		t.Fatal("session should not exist after delete")
	}
	if _, err := s.ReadFile(ctx, "ses_1", "/f.txt"); err == nil {
		t.Fatal("file should be gone after session delete")
	}
}

func TestMessagePersistence(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	mustSession(t, s, "ses_1")

	if err := s.AppendMessage(ctx, "ses_1", Message{SessionID: "ses_1", Role: "user", Content: "hello", Synthetic: false, CallIndex: intPtr(0)}); err != nil {
		t.Fatalf("AppendMessage: %v", err)
	}
	if err := s.AppendMessage(ctx, "ses_1", Message{SessionID: "ses_1", Role: "assistant", Content: "hi there", Synthetic: false}); err != nil {
		t.Fatalf("AppendMessage: %v", err)
	}
	// Injected synthetic background completion is persisted as a message too.
	if err := s.AppendMessage(ctx, "ses_1", Message{SessionID: "ses_1", Role: "system", Content: "<background_task ...>", Synthetic: true}); err != nil {
		t.Fatalf("AppendMessage synthetic: %v", err)
	}

	msgs, err := s.ListMessages(ctx, "ses_1")
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 3 {
		t.Fatalf("ListMessages len = %d, want 3", len(msgs))
	}
	if msgs[1].Content != "hi there" || msgs[1].Role != "assistant" {
		t.Errorf("msgs[1] = %+v", msgs[1])
	}
	if !msgs[2].Synthetic {
		t.Errorf("synthetic message lost its flag: %+v", msgs[2])
	}
	if msgs[0].CallIndex == nil || *msgs[0].CallIndex != 0 {
		t.Errorf("call_index not preserved: %+v", msgs[0])
	}
}

func TestResourceSamplePersistence(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	mustSession(t, s, "ses_1")

	at := time.Unix(1700000000, 0)
	if err := s.RecordResourceSample(ctx, "ses_1", "", ResourceSample{At: at, Goroutines: 5, HeapAlloc: 1024, TotalAlloc: 2048, RSS: 2048, RSSHighWater: 4096, CPUUser: 0.1, CPUSystem: 0.0}); err != nil {
		t.Fatalf("RecordResourceSample: %v", err)
	}
	if err := s.RecordResourceSample(ctx, "ses_1", "task_1", ResourceSample{At: at.Add(time.Second), Goroutines: 8, HeapAlloc: 2048, TotalAlloc: 4096, RSS: 4096, RSSHighWater: 8192, CPUUser: 0.2, CPUSystem: 0.1}); err != nil {
		t.Fatalf("RecordResourceSample: %v", err)
	}

	samples, err := s.ResourceSamples(ctx, "ses_1")
	if err != nil {
		t.Fatal(err)
	}
	if len(samples) != 2 {
		t.Fatalf("ResourceSamples len = %d, want 2", len(samples))
	}
	if samples[0].TaskID != "" || samples[1].TaskID != "task_1" {
		t.Errorf("task attribution wrong: %+v", samples)
	}
	if samples[1].Goroutines != 8 || samples[1].HeapAlloc != 2048 || samples[1].RSS != 4096 {
		t.Errorf("sample values not persisted: %+v", samples[1])
	}
	if samples[1].TotalAlloc != 4096 || samples[1].RSSHighWater != 8192 {
		t.Errorf("total_alloc / rss_hwm not persisted: %+v", samples[1])
	}
	if !samples[1].At.After(samples[0].At) {
		t.Errorf("sample order not chronological: %v then %v", samples[0].At, samples[1].At)
	}
}

func TestUpdateTaskOutcomeMissingTask(t *testing.T) {
	s := newStore(t)
	err := s.UpdateTaskOutcome(context.Background(), "task_missing", "result", "")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("UpdateTaskOutcome missing task = %v, want ErrNotFound", err)
	}
}

func TestActiveSessions(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	mustSession(t, s, "ses_1")
	mustSession(t, s, "ses_2")
	ids, err := s.ActiveSessions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 2 {
		t.Fatalf("ActiveSessions len = %d, want 2", len(ids))
	}
}
