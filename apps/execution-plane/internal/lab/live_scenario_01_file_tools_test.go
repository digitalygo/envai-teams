//go:build live

package lab

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/config"
)

// Scenario 1 — parent uses its own real file tools on the SQLite-backed virtual
// store: create, read, update, delete, expected exists/not-found errors, then an
// observable final artifact. Everything verified through HTTP and SQLite.

func TestLiveScenario01ParentFileTools(t *testing.T) {
	h := startLive(t, nil)
	// Honest minimum: ALL SEVEN file tool calls are emitted together in ONE assistant
	// tool-call turn (executed by the runtime in exact order, all results returned),
	// then ONE final synthesis turn. That is exactly 2 real provider calls (plus any
	// bounded one-shot provider retry — protocol violation or transient provider
	// error — which is managed by the global hard cap).
	h.requireBudgetFor(t, 2)
	const sessionID = "live_s1"
	h.createSession(t, sessionID)

	const prompt = `You are the orchestrator in a lab scenario. Use ONLY your own file tools
(create_file, read_file, update_file, delete_file). Do NOT use delegate_task.
You must emit ALL SEVEN of the following file tool calls TOGETHER IN ONE SINGLE
assistant tool-call turn, in EXACTLY this listed order (do not split them across
turns, do not reorder, do not add extra calls):
1. create_file path "/r1/parent_a.txt" content "S1_A_CONTENT"
2. read_file "/r1/parent_a.txt" (confirm its content)
3. update_file "/r1/parent_a.txt" content "S1_A_UPDATED"
4. create_file again with the SAME path "/r1/parent_a.txt" -> expect an error that the file already exists
5. delete_file path "/r1/ghost.txt" -> expect an error that the file does not exist
6. delete_file "/r1/parent_a.txt" -> this should succeed
7. create_file path "/r1/final.txt" content "S1_FINAL_CONTENT" -> this should succeed
The runtime will execute these tool calls in order and return all results at once.
Then produce ONE final synthesis message ending with the marker "SCENARIO_ONE_DONE",
reporting concisely which steps succeeded and which two produced the expected errors.`
	h.postMessage(t, sessionID, prompt)

	h.waitForFinalMarker(t, sessionID, "SCENARIO_ONE_DONE", 4*time.Minute)

	// The two EXPECTED errors (file_exists on create-twice, file_not_found on
	// delete-missing) MUST be evidenced by REAL role=tool messages carrying the
	// structured error — not merely echoed in the final prose report. These are the
	// primary proof the runtime surfaced genuine tool errors.
	if !h.hasToolError(t, sessionID, "file_exists") {
		t.Errorf("no real role=tool message evidences the structured file_exists error; transcript follows:\n%s", h.transcript(sessionID))
	}
	if !h.hasToolError(t, sessionID, "file_not_found") {
		t.Errorf("no real role=tool message evidences the structured file_not_found error; transcript follows:\n%s", h.transcript(sessionID))
	}

	// Secondary corroboration: the final report also mentions the two expected errors.
	report := strings.ToLower(h.finalReport(t, sessionID, "SCENARIO_ONE_DONE"))
	if !strings.Contains(report, "exists") {
		t.Errorf("final report does not evidence the file_exists (create-twice) error:\n%s", sanitize(report))
	}
	if !strings.Contains(report, "not exist") && !strings.Contains(report, "not found") &&
		!strings.Contains(report, "missing") && !strings.Contains(report, "file_not_found") {
		t.Errorf("final report does not evidence the file_not_found (delete-missing) error:\n%s", sanitize(report))
	}
	if !hasEventType(h, t, sessionID, evProviderStarted) {
		t.Errorf("no provider_started event recorded for the parent tool workflow; transcript=\n%s", h.transcript(sessionID))
	}

	// Real SQLite artifacts produced by the parent's own tool calls.
	h.assertStoreFile(t, sessionID, "/r1/final.txt", "S1_FINAL_CONTENT")
	h.assertStoreFileAbsent(t, sessionID, "/r1/parent_a.txt")
	if got := fileExists(h, t, sessionID, "/r1/ghost.txt"); got {
		t.Fatal("ghost.txt should never have been created")
	}

	h.assertAllCallsUseModel(t, sessionID)
	if got := h.metrics().ProviderCallsTotal; got < 1 {
		t.Errorf("expected at least one provider call, ProviderCallsTotal=%d", got)
	}
	if got := h.cfg.OpenRouterModel; got != config.DefaultOpenRouterModel {
		t.Errorf("model = %q, want %q", got, config.DefaultOpenRouterModel)
	}
}

func fileExists(h *harness, t *testing.T, sessionID, path string) bool {
	t.Helper()
	_, err := h.l.Store().ReadFile(context.Background(), sessionID, path)
	return err == nil
}
