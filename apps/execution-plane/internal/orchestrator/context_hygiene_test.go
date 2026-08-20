package orchestrator

import (
	"strings"
	"testing"
)

// TestDedupToolHistory verifies that dedupToolHistory keeps only the last
// maxDedupToolResults occurrences of each distinct tool-result content and
// removes older duplicates atomically with their preceding empty assistant
// message, while preserving every other message (and never the most recent
// tool result).
func TestDedupToolHistory(t *testing.T) {
	t.Parallel()

	in := []Message{
		{Role: "user", Content: "u0"},
		{Role: "assistant", Content: ""},
		{Role: "tool", Content: "alpha"},
		{Role: "assistant", Content: ""},
		{Role: "tool", Content: "alpha"},
		{Role: "user", Content: "u1"},
		{Role: "assistant", Content: "text"},
		{Role: "tool", Content: "beta"},
	}
	out := dedupToolHistory(in, 1)
	assertMessageRoles(t, out, "user,assistant,tool,user,assistant,tool")
	// The surviving tool contents are the newest alpha and the beta (the
	// oldest duplicate alpha is dropped with its empty assistant message).
	var contents []string
	for _, m := range out {
		if m.Role == "tool" {
			contents = append(contents, m.Content)
		}
	}
	if strings.Join(contents, ",") != "alpha,beta" {
		t.Errorf("kept tool contents = [%s], want [alpha,beta]", strings.Join(contents, ","))
	}
	// The non-empty assistant "text" is preserved.
	for _, m := range out {
		if m.Role == "assistant" && m.Content == "text" {
			return
		}
	}
	t.Error("non-empty assistant message lost by dedup")

	// Three occurrences of the same content: only the newest pair survives.
	triple := []Message{
		{Role: "user", Content: "u"},
		{Role: "assistant", Content: ""},
		{Role: "tool", Content: "same"},
		{Role: "assistant", Content: ""},
		{Role: "tool", Content: "same"},
		{Role: "assistant", Content: ""},
		{Role: "tool", Content: "same"},
	}
	tripleOut := dedupToolHistory(triple, 2)
	tools := 0
	for _, m := range tripleOut {
		if m.Role == "tool" {
			tools++
		}
	}
	if tools != 2 {
		t.Errorf("dedup triple tools = %d, want 2 (last 2 kept)", tools)
	}

	// keepLast 1 keeps only the newest occurrence.
	singleOut := dedupToolHistory(triple, 1)
	singleTools := 0
	for _, m := range singleOut {
		if m.Role == "tool" {
			singleTools++
		}
	}
	if singleTools != 1 {
		t.Errorf("dedup keepLast=1 tools = %d, want 1", singleTools)
	}

	// The most recent tool result is never removed even with keepLast=1.
	if singleOut[len(singleOut)-1].Content != "same" {
		t.Error("most recent tool result was deduplicated away")
	}

	// Spread duplicates: the last two occurrences are kept even when other
	// messages interleave.
	spread := []Message{
		{Role: "assistant", Content: ""},
		{Role: "tool", Content: "x"},
		{Role: "user", Content: "mid"},
		{Role: "assistant", Content: ""},
		{Role: "tool", Content: "x"},
	}
	spreadOut := dedupToolHistory(spread, 2)
	spreadTools := 0
	for _, m := range spreadOut {
		if m.Role == "tool" {
			spreadTools++
		}
	}
	if spreadTools != 2 {
		t.Errorf("spread dedup tools = %d, want 2", spreadTools)
	}

	// Empty input and keepLast<1 are no-ops.
	if len(dedupToolHistory([]Message{}, 2)) != 0 {
		t.Error("empty dedup not a no-op")
	}
	if len(dedupToolHistory(triple, 0)) != len(triple) {
		t.Error("keepLast 0 should be a no-op")
	}
}

// TestPurgeOldToolErrors verifies that purgeOldToolErrors removes a tool
// result whose content is the structured error marker once minErrorPurgeFollow
// messages of any role follow it, atomically with its preceding empty
// assistant message, while keeping every other message and never touching a
// trailing user message.
func TestPurgeOldToolErrors(t *testing.T) {
	t.Parallel()

	errContent := StructuredToolError("not_found", "missing")
	history := []Message{
		{Role: "system", Content: "sys"},
		{Role: "assistant", Content: ""},
		{Role: "tool", Content: errContent},
		{Role: "assistant", Content: "t1"},
		{Role: "tool", Content: "ok1"},
		{Role: "assistant", Content: "t2"},
		{Role: "user", Content: "final"},
	}
	out := purgeOldToolErrors(history, 4)
	// The error sits at index 2 with exactly 4 following messages (indices
	// 3..6), so it crosses the threshold and is removed with its empty
	// assistant; the trailing user message is intact.
	assertMessageRoles(t, out, "system,assistant,tool,assistant,user")
	if out[len(out)-1].Role != "user" || out[len(out)-1].Content != "final" {
		t.Errorf("trailing user message lost or reordered by purge")
	}
	foundOK := false
	for _, m := range out {
		if m.Role == "tool" && m.Content == "ok1" {
			foundOK = true
		}
	}
	if !foundOK {
		t.Error("a non-error tool result was removed by the error purge")
	}

	// A recent error (fewer than minErrorPurgeFollow following messages) is
	// preserved.
	recent := []Message{
		{Role: "assistant", Content: ""},
		{Role: "tool", Content: errContent},
		{Role: "assistant", Content: "t1"},
	}
	if out := purgeOldToolErrors(recent, 4); len(out) != len(recent) {
		t.Errorf("recent error should be preserved, got %d messages", len(out))
	}

	// A trailing user message is never consumed by the purge, even when the
	// error is old enough.
	tail := []Message{
		{Role: "assistant", Content: ""},
		{Role: "tool", Content: errContent},
		{Role: "assistant", Content: "a"},
		{Role: "assistant", Content: "b"},
		{Role: "assistant", Content: "c"},
		{Role: "assistant", Content: "d"},
		{Role: "user", Content: "last"},
	}
	tailOut := purgeOldToolErrors(tail, 4)
	if tailOut[len(tailOut)-1].Role != "user" || tailOut[len(tailOut)-1].Content != "last" {
		t.Errorf("trailing user message lost by purge")
	}

	// A non-error tool result is never purged even after many messages.
	nonErr := []Message{
		{Role: "assistant", Content: ""},
		{Role: "tool", Content: "wrote /wiki/a.md"},
		{Role: "assistant", Content: "a"},
		{Role: "assistant", Content: "b"},
		{Role: "assistant", Content: "c"},
		{Role: "assistant", Content: "d"},
	}
	if out := purgeOldToolErrors(nonErr, 4); len(out) != len(nonErr) {
		t.Errorf("non-error tool result should not be purged")
	}

	// Empty input is a no-op.
	if len(purgeOldToolErrors([]Message{}, 4)) != 0 {
		t.Error("empty purge input should be a no-op")
	}
}

// assertMessageRoles checks the role sequence of out against a comma-joined
// string of the same length.
func assertMessageRoles(t *testing.T, out []Message, wantCsv string) {
	t.Helper()
	want := strings.Split(wantCsv, ",")
	if len(out) != len(want) {
		t.Errorf("message count = %d, want %d (%+v)", len(out), len(want), out)
		return
	}
	for i, m := range out {
		if got := m.Role; got != want[i] {
			t.Errorf("message[%d].role = %q, want %q", i, got, want[i])
		}
	}
}

// userMessagesOf returns the role=user messages of out.
func userMessagesOf(msgs []Message) []Message {
	out := make([]Message, 0)
	for _, m := range msgs {
		if m.Role == "user" {
			out = append(out, m)
		}
	}
	return out
}
