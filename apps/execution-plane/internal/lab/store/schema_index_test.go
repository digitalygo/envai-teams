package store

import (
	"testing"
)

// TestProviderCallsTaskIndex verifies the provider_calls(task_id) index exists,
// so per-task provider-call lookups used by the task view stay indexed. This
// reads schema metadata only (PRAGMA index_list), never data rows.
func TestProviderCallsTaskIndex(t *testing.T) {
	s, err := Open(":memory:")
	if err != nil {
		t.Fatalf("Open(:memory:): %v", err)
	}
	defer func() { _ = s.Close() }()

	rows, err := s.db.Query(`PRAGMA index_list(provider_calls)`)
	if err != nil {
		t.Fatalf("PRAGMA index_list: %v", err)
	}
	defer func() { _ = rows.Close() }()

	foundTask := false
	for rows.Next() {
		var seq, unique, partial int
		var name, origin string
		if err := rows.Scan(&seq, &name, &unique, &origin, &partial); err != nil {
			t.Fatalf("scan index_list: %v", err)
		}
		if name == "idx_pc_task" {
			foundTask = true
		}
	}
	if !foundTask {
		t.Error("provider_calls(task_id) index idx_pc_task not found in schema")
	}
}
