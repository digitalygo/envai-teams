package main

// Offline deterministic tests for the auto-created SQLite DB cleanup helper. These
// prove the cleanup contract on temp files only — no live provider or lab calls.
//
// Contract under test:
//   - auto DB + Close success (nil error)  -> main DB and sidecars are removed;
//     a missing sidecar is fine (no note).
//   - auto DB + Close error/timeout        -> nothing is removed; every existing
//     auto file is retained behind a secret-free note carrying the retained path.
//   - remove failures are surfaced as notes, not silently ignored.
//   - an explicit user DB is never touched (the helper is only ever called for
//     auto paths; this is enforced by the caller in main.go).

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// mustTouch creates a file with the given content, failing the test on error.
func mustTouch(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("touch %q: %v", path, err)
	}
}

// mustExist asserts a path exists on disk.
func mustExist(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); err != nil {
		t.Errorf("expected %q to exist, got stat error: %v", path, err)
	}
}

// mustNotExist asserts a path is absent from disk.
func mustNotExist(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); err == nil {
		t.Errorf("expected %q to be removed, but it still exists", path)
	} else if !os.IsNotExist(err) {
		t.Errorf("stat %q: %v", path, err)
	}
}

// TestCleanupCloseOKRemovesAll proves auto DB + successful Close removes the main
// DB and both sidecars, leaving no cleanup note.
func TestCleanupCloseOKRemovesAll(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(dir, "auto.sqlite")
	for _, p := range dbFiles(db) {
		mustTouch(t, p, "x")
	}

	notes := cleanupAutoDB(db, nil)
	if len(notes) != 0 {
		t.Fatalf("cleanup on successful Close returned unexpected notes: %v", notes)
	}
	for _, p := range dbFiles(db) {
		mustNotExist(t, p)
	}
}

// TestCleanupCloseOKMissingSidecarIsFine proves a missing -wal/-shm sidecar (e.g.
// WAL never activated) is not an error: the main DB is removed and no note appears.
func TestCleanupCloseOKMissingSidecarIsFine(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(dir, "auto.sqlite")
	mustTouch(t, db, "x") // only the main DB, no sidecars

	notes := cleanupAutoDB(db, nil)
	if len(notes) != 0 {
		t.Fatalf("cleanup with missing sidecar returned unexpected notes: %v", notes)
	}
	mustNotExist(t, db)
}

// TestCleanupCloseErrRetainsAll proves auto DB + failing/timed-out Close (which
// explicitly leaves the store open) removes NOTHING, retains every existing auto
// file, and returns a secret-free note carrying the retained path.
func TestCleanupCloseErrRetainsAll(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(dir, "auto.sqlite")
	for _, p := range dbFiles(db) {
		mustTouch(t, p, "x")
	}

	closeErr := errors.New("lab: close timed out after 30s waiting for tracked goroutines; store left open")
	notes := cleanupAutoDB(db, closeErr)

	// Nothing may be removed while the store is (still) open.
	for _, p := range dbFiles(db) {
		mustExist(t, p)
	}
	if len(notes) != 1 {
		t.Fatalf("expected exactly one retention note, got: %v", notes)
	}
	n := notes[0]
	if !strings.Contains(n, db) {
		t.Errorf("retention note does not carry the retained path %q: %q", db, n)
	}
	if !strings.Contains(n, "NOT removed") {
		t.Errorf("retention note does not state files were retained: %q", n)
	}
	if !strings.Contains(n, "left open") {
		t.Errorf("retention note does not mention the store was left open: %q", n)
	}
}

// TestCleanupCloseErrNotesOnlyExisting proves the retention note lists only the
// auto files that actually exist (a missing sidecar is not claimed as retained).
func TestCleanupCloseErrNotesOnlyExisting(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(dir, "auto.sqlite")
	mustTouch(t, db, "x") // no sidecars created

	notes := cleanupAutoDB(db, errors.New("store left open"))
	if len(notes) != 1 {
		t.Fatalf("expected one retention note, got: %v", notes)
	}
	if !strings.Contains(notes[0], db) {
		t.Errorf("retention note missing main DB path: %q", notes[0])
	}
	if strings.Contains(notes[0], "-wal") || strings.Contains(notes[0], "-shm") {
		t.Errorf("retention note should not list non-existent sidecars: %q", notes[0])
	}
}

// TestCleanupCloseErrStatErrorSurfaced proves that, when Close failed (store left
// open), a stat error that is NOT the file being absent is never silently treated
// as absent: the helper surfaces a diagnostic note naming the affected path and
// error. A regular file used as a parent component of the DB path forces a genuine
// non-NotExist stat error (ENOTDIR); the test skips only if the platform does not
// treat a non-directory parent as a stat error.
func TestCleanupCloseErrStatErrorSurfaced(t *testing.T) {
	dir := t.TempDir()
	// A regular file standing in as a parent component makes os.Stat return a
	// genuine non-NotExist error for any child path.
	blocker := filepath.Join(dir, "blocker")
	mustTouch(t, blocker, "x")
	db := filepath.Join(blocker, "auto.sqlite")

	if _, err := os.Stat(db); err == nil {
		t.Skip("platform does not treat a non-directory parent as a stat error")
	}

	notes := cleanupAutoDB(db, errors.New("store left open"))
	if len(notes) == 0 {
		t.Fatalf("expected stat-error notes for the close-error scan, got none")
	}
	found := false
	for _, n := range notes {
		if strings.Contains(n, "could not stat auto database file") && strings.Contains(n, db) {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("no stat-error note naming affected path %q among notes: %v", db, notes)
	}
}

// TestCleanupRemoveErrorSurfaced proves a genuine removal failure (here a non-empty
// directory standing in for the main DB) is surfaced as a note and the path is
// retained rather than silently ignored.
func TestCleanupRemoveErrorSurfaced(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(dir, "auto.sqlite")
	// A non-empty directory cannot be os.Remove'd, forcing a real remove error.
	if err := os.Mkdir(db, 0o700); err != nil {
		t.Fatalf("mkdir %q: %v", db, err)
	}
	mustTouch(t, filepath.Join(db, "child"), "x")

	notes := cleanupAutoDB(db, nil)
	if len(notes) != 1 {
		t.Fatalf("expected one remove-error note, got: %v", notes)
	}
	if !strings.Contains(notes[0], db) {
		t.Errorf("remove-error note missing affected path %q: %q", db, notes[0])
	}
	mustExist(t, db) // the path is retained
}

// TestCleanupFailedNewRemovesAll proves a failed lab.New removes the auto main DB
// and both sidecars unconditionally (no store is open after a failed New) and
// leaves no cleanup note.
func TestCleanupFailedNewRemovesAll(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(dir, "auto.sqlite")
	for _, p := range dbFiles(db) {
		mustTouch(t, p, "x")
	}

	notes := cleanupAutoDBAfterFailedNew(db)
	if len(notes) != 0 {
		t.Fatalf("failed-New cleanup returned unexpected notes: %v", notes)
	}
	for _, p := range dbFiles(db) {
		mustNotExist(t, p)
	}
}

// TestCleanupFailedNewMissingSidecarIsFine proves a missing -wal/-shm sidecar is
// not an error after a failed New: the main DB is removed and no note appears.
func TestCleanupFailedNewMissingSidecarIsFine(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(dir, "auto.sqlite")
	mustTouch(t, db, "x") // only the main DB, no sidecars

	notes := cleanupAutoDBAfterFailedNew(db)
	if len(notes) != 0 {
		t.Fatalf("failed-New cleanup with missing sidecar returned unexpected notes: %v", notes)
	}
	mustNotExist(t, db)
}

// TestCleanupFailedNewRemoveErrorSurfaced proves a genuine removal failure (here a
// non-empty directory standing in for the main DB) is surfaced as a note and the
// path is retained rather than silently ignored, so the caller stays non-zero.
func TestCleanupFailedNewRemoveErrorSurfaced(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(dir, "auto.sqlite")
	if err := os.Mkdir(db, 0o700); err != nil {
		t.Fatalf("mkdir %q: %v", db, err)
	}
	mustTouch(t, filepath.Join(db, "child"), "x")

	notes := cleanupAutoDBAfterFailedNew(db)
	if len(notes) != 1 {
		t.Fatalf("expected one remove-error note, got: %v", notes)
	}
	if !strings.Contains(notes[0], db) {
		t.Errorf("remove-error note missing affected path %q: %q", db, notes[0])
	}
	mustExist(t, db) // the path is retained
}

// TestCleanupExitCodeContract proves the pure exit-code decision cleanupExitCode:
//   - cleanup notes on close-success imply a non-zero code (exitClose);
//   - a no-note close-success stays zero (exitOK);
//   - a close-error stays exitClose.
func TestCleanupExitCodeContract(t *testing.T) {
	removalNotes := []string{`removing auto database file "/x/auto.sqlite": permission denied`}
	retentionNotes := []string{
		"lab.Close did not succeed; the on-disk SQLite store is left open, so auto database files are retained and NOT removed: /x/auto.sqlite",
	}

	tests := []struct {
		name     string
		closeErr error
		notes    []string
		want     int
	}{
		{
			name:     "close-error stays exitClose",
			closeErr: errors.New("lab: close timed out after 30s waiting for tracked goroutines; store left open"),
			notes:    retentionNotes,
			want:     exitClose,
		},
		{
			name:  "removal error on close-success implies nonzero",
			notes: removalNotes,
			want:  exitClose,
		},
		{
			name: "no-note close-success stays zero",
			want: exitOK,
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			if got := cleanupExitCode(tc.closeErr, tc.notes); got != tc.want {
				t.Fatalf("cleanupExitCode(%v, %v) = %d, want %d", tc.closeErr, tc.notes, got, tc.want)
			}
		})
	}
}
