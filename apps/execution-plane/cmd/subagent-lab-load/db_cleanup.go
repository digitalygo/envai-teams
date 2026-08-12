package main

// db_cleanup.go holds the post-run fate of an auto-created on-disk SQLite store.
// It is a small, deterministic, testable helper (filesystem-only, no provider or
// network interaction) so the driver's main() never mixes DB-file bookkeeping
// into the report construction.

import (
	"fmt"
	"os"
	"strings"
)

// dbFiles returns the on-disk SQLite store main file path plus its two WAL
// sidecars. These are the only files an auto-created store owns and the only
// files cleanup ever considers.
func dbFiles(dbPath string) []string {
	return []string{dbPath, dbPath + "-wal", dbPath + "-shm"}
}

// cleanupAutoDB decides and performs the post-run cleanup of an auto-created
// on-disk SQLite store. It is called ONLY for auto paths — an explicit user DB is
// never passed here and is never removed.
//
// Removal is allowed only when Lab.Close succeeded (closeErr == nil): at that
// point the store is closed and all files are released, so the main DB and both
// sidecars are removed. A missing sidecar (-wal/-shm, e.g. when WAL is never
// activated during the run) is not an error. A real removal failure is surfaced as a
// returned note — never silently swallowed — and the affected path is retained.
//
// When Close failed or timed out and explicitly left the store open
// (closeErr != nil), NO file is removed: the still-open store may be writing to
// them right now. Every existing auto file is retained and a clear, secret-free
// diagnostic note carrying the retained path(s) is returned. A stat error on any
// auto path that is NOT the file being absent (e.g. a permission/I/O error) is
// never silently treated as absent: it is surfaced as its own note naming the
// affected path/error, and nothing is removed either way. The caller appends the
// returned notes to the report/exit diagnostics; they never hold secrets.
func cleanupAutoDB(dbPath string, closeErr error) (notes []string) {
	if closeErr != nil {
		// Store left open: retain every auto file that exists, remove nothing.
		var retained []string
		for _, p := range dbFiles(dbPath) {
			_, err := os.Stat(p)
			switch {
			case err == nil:
				retained = append(retained, p)
			case os.IsNotExist(err):
				// Missing sidecar (or file) — simply absent, not an error.
				continue
			default:
				// A permission/I/O stat error means we cannot tell whether the
				// file exists. Never silently treat it as absent: surface a
				// diagnostic note naming the affected path and error. Removal
				// is forbidden here anyway (store left open), so the path stays
				// on disk regardless of its on-disk state.
				notes = append(notes, fmt.Sprintf(
					"could not stat auto database file %q (lab.Close did not succeed; store left open, nothing removed, on-disk state unknown): %v",
					p, err))
			}
		}
		if len(retained) > 0 {
			notes = append(notes, fmt.Sprintf(
				"lab.Close did not succeed; the on-disk SQLite store was left open, so auto database files were retained and NOT removed: %s",
				strings.Join(retained, ", ")))
		}
		return notes
	}
	for _, p := range dbFiles(dbPath) {
		if err := os.Remove(p); err != nil {
			if os.IsNotExist(err) {
				// Missing sidecar (e.g. WAL never used) is fine.
				continue
			}
			// A genuine remove failure must be surfaced, not silently ignored.
			notes = append(notes, fmt.Sprintf("removing auto database file %q: %v", p, err))
		}
	}
	return notes
}

// cleanupAutoDBAfterFailedNew removes an auto-created on-disk SQLite store when
// lab.New failed. A failed New returns an error without ever handing back a Lab
// instance, so no store remains open when this runs: the main DB and both WAL
// sidecars are removed unconditionally right away. A missing sidecar (e.g. WAL
// never activated) is not an error; a real removal failure is surfaced as a
// returned note (never silently swallowed) so the caller can stay non-zero. Like
// cleanupAutoDB it must only ever be called for AUTO paths — an explicit user DB
// is never passed here and is never removed.
func cleanupAutoDBAfterFailedNew(dbPath string) (notes []string) {
	for _, p := range dbFiles(dbPath) {
		if err := os.Remove(p); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			notes = append(notes, fmt.Sprintf("removing auto database file after failed New %q: %v", p, err))
		}
	}
	return notes
}

// cleanupExitCode is the pure exit-code decision for the auto-DB cleanup. It
// guarantees the command never exits 0 while its report carries a real cleanup
// error: a genuine removal-error note after a successful Close yields exitClose
// (nonzero). A failed/timed-out Close also stays exitClose — the caller records
// that code once for the Close failure itself and does not append a duplicate for
// the retention notes it produces. Cleanup with a successful Close and no note
// stays exitOK.
func cleanupExitCode(closeErr error, notes []string) int {
	if closeErr != nil {
		return exitClose
	}
	if len(notes) > 0 {
		// On close-success the only notes cleanup can return are real removal
		// errors; any note means the report carries a cleanup failure that must
		// turn the exit code non-zero.
		return exitClose
	}
	return exitOK
}
