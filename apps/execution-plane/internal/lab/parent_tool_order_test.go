package lab

// Deterministic OFFLINE test proving the parent tool executor (executeParentTools)
// really preserves the direct file-tool call order: it never uses a fake/scripted
// LLM client and never touches the network — it drives real file tools against the
// in-memory SQLite store and asserts both the persisted tool-message order and the
// resulting store state.

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/provider"
)

// TestParentToolExecutionPreservesFileCallOrder drives a sequence of dependent real
// file-tool calls through executeParentTools and asserts:
//   - each tool result is appended to the parent history in the ORIGINAL call order,
//   - a later call that depends on the preceding mutation observes the mutated state
//     (create → read → update → read → delete → read), proving the runtime preserves
//     file-call order without reordering or batching.
//
// The final read (call index 5) operates on a file deleted by call index 4 and must
// therefore observe a file_not_found error — impossible if the calls are reordered.
func TestParentToolExecutionPreservesFileCallOrder(t *testing.T) {
	l := offlineLab(t, nil)
	const sid = "ses_file_order"
	if err := l.store.CreateSession(context.Background(), sid); err != nil {
		t.Fatal(err)
	}
	s, err := l.newSession(sid)
	if err != nil {
		t.Fatalf("newSession: %v", err)
	}
	l.putSession(sid, s)

	arg := func(raw string) json.RawMessage { return json.RawMessage(raw) }
	calls := []provider.ToolCall{
		{ID: "c0", Name: toolCreateFile, Type: "function", Arguments: arg(`{"path":"/o/a.txt","content":"v1"}`)},
		{ID: "c1", Name: toolReadFile, Type: "function", Arguments: arg(`{"path":"/o/a.txt"}`)},
		{ID: "c2", Name: toolUpdateFile, Type: "function", Arguments: arg(`{"path":"/o/a.txt","content":"v2"}`)},
		{ID: "c3", Name: toolReadFile, Type: "function", Arguments: arg(`{"path":"/o/a.txt"}`)},
		{ID: "c4", Name: toolDeleteFile, Type: "function", Arguments: arg(`{"path":"/o/a.txt"}`)},
		{ID: "c5", Name: toolReadFile, Type: "function", Arguments: arg(`{"path":"/o/a.txt"}`)},
	}

	if err := s.executeParentTools(context.Background(), calls); err != nil {
		t.Fatalf("executeParentTools: %v", err)
	}

	// The tool results must be appended in the ORIGINAL call order, one per call.
	if len(s.history) != len(calls) {
		t.Fatalf("tool history length = %d, want %d", len(s.history), len(calls))
	}
	for i, m := range s.history {
		if m.Role != provider.RoleTool {
			t.Fatalf("history[%d] role = %q, want tool", i, m.Role)
		}
		if m.ToolCallID != calls[i].ID {
			t.Errorf("history[%d] tool_call_id = %q, want %q (order not preserved)", i, m.ToolCallID, calls[i].ID)
		}
	}

	// Order-sensitive store/content proof:
	// c1 read must see the created content "v1" (before the update at c2).
	// c3 read must see the updated content "v2" (after the update, before the delete).
	// c5 read must fail with file_not_found (the file is deleted at c4) — only
	// possible if the delete executes before the final read.
	if got := s.history[1].Content; strings.TrimSpace(got) != "v1" {
		t.Errorf("read after create returned %q, want v1 (create-then-read order broken)", got)
	}
	if got := s.history[3].Content; strings.TrimSpace(got) != "v2" {
		t.Errorf("read after update returned %q, want v2 (update-then-read order broken)", got)
	}
	if !strings.Contains(s.history[5].Content, "file_not_found") {
		t.Errorf("read after delete did not surface file_not_found: %q (delete-then-read order broken)", s.history[5].Content)
	}

	// End state: /o/a.txt deleted; /o/final absent. The store must reflect the
	// exact order of operations (no skipped or swapped mutation).
	if _, err := l.store.ReadFile(context.Background(), sid, "/o/a.txt"); err == nil {
		t.Error("/o/a.txt unexpectedly still exists (delete did not run in order)")
	}

	// The persisted tool messages must likewise be in call-index order.
	msgs, err := l.store.ListMessages(context.Background(), sid)
	if err != nil {
		t.Fatal(err)
	}
	var toolContents []string
	for _, m := range msgs {
		if m.Role == provider.RoleTool {
			toolContents = append(toolContents, m.Content)
		}
	}
	if len(toolContents) != len(calls) {
		t.Fatalf("persisted tool messages = %d, want %d", len(toolContents), len(calls))
	}
	if !strings.Contains(toolContents[3], "v2") {
		t.Errorf("persisted tool message[3] does not show the updated content (order broken): %q", toolContents[3])
	}
}
