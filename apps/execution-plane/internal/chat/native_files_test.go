package chat

import (
	"context"
	"strings"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/chatcontext"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

func testNativeFile() attachments.NativeFile {
	return attachments.NativeFile{ProjectID: testProjectID, OriginAPIKeyID: testAPIKeyID, WorkspaceID: testWSPID, ChatID: testChatID, InputID: "cmi_input", AttachmentID: "catt_file", Name: "document.pdf", MIME: "application/pdf", SHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Revision: 1, Bytes: 42}
}

func TestContextPersistencePreservesPrivateNativeReferences(t *testing.T) {
	file := testNativeFile()
	messages := []orchestrator.Message{{Role: "assistant", ToolCalls: []orchestrator.ToolCall{{ID: "call_1", Name: "lookup", Arguments: `{"id":"a"}`}}}, {Role: "tool", ToolCallID: "call_1", Content: "result"}, {Role: "user", Content: "read", Attachment: true, Files: []attachments.NativeFile{file}}}
	raw, err := encodeContext(messages)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := decodeContext(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(decoded) != 3 || len(decoded[0].ToolCalls) != 1 || decoded[0].ToolCalls[0].ID != "call_1" || decoded[0].ToolCalls[0].Arguments != `{"id":"a"}` || decoded[1].ToolCallID != "call_1" || len(decoded[2].Files) != 1 || decoded[2].Files[0] != file {
		t.Fatalf("decoded = %+v", decoded)
	}
}

func TestCloneMessagesCopiesToolCallsAndNativeFiles(t *testing.T) {
	messages := []orchestrator.Message{{
		Role:      "assistant",
		ToolCalls: []orchestrator.ToolCall{{ID: "call_1", Name: "lookup", Arguments: `{"id":"a"}`}},
		Files:     []attachments.NativeFile{testNativeFile()},
	}}
	cloned := cloneMessages(messages)
	cloned[0].ToolCalls[0].Arguments = `{"id":"changed"}`
	cloned[0].Files[0].AttachmentID = "catt_changed"
	if messages[0].ToolCalls[0].Arguments != `{"id":"a"}` || messages[0].Files[0].AttachmentID != "catt_file" {
		t.Fatalf("clone mutation escaped to source: %+v", messages)
	}
	messages[0].ToolCalls[0].Arguments = `{"id":"source_changed"}`
	messages[0].Files[0].AttachmentID = "catt_source_changed"
	if cloned[0].ToolCalls[0].Arguments != `{"id":"changed"}` || cloned[0].Files[0].AttachmentID != "catt_changed" {
		t.Fatalf("source mutation escaped to clone: %+v", cloned)
	}
}

func TestHydrationRestoresNativeFileReferences(t *testing.T) {
	file := testNativeFile()
	raw, err := encodeContext([]orchestrator.Message{{Role: "user", Content: "read", Attachment: true, Files: []attachments.NativeFile{file}}})
	if err != nil {
		t.Fatal(err)
	}
	store := newFakeContextStore()
	store.rows[contextScopeKey(testProjectID, testWSPID, testChatID)] = chatcontext.Row{Found: true, Context: raw}
	mgr, _ := newTestManager(t, newOKProvider(), Config{ContextStore: store})
	c := getTestChat(t, mgr)
	c.mu.Lock()
	history := append([]orchestrator.Message(nil), c.history...)
	c.mu.Unlock()
	if len(history) != 1 || len(history[0].Files) != 1 || history[0].Files[0] != file {
		t.Fatalf("hydrated history = %+v", history)
	}
}

func TestForkCopiesNativeFileReferencesWithoutCopyingAttachments(t *testing.T) {
	file := testNativeFile()
	mgr, _ := newTestManager(t, newOKProvider(), DefaultConfig())
	src := getTestChat(t, mgr)
	src.mu.Lock()
	src.history = []orchestrator.Message{{Role: "user", Content: "read", Attachment: true, Files: []attachments.NativeFile{file}}}
	src.mu.Unlock()
	dst, err := mgr.GetOrCreate(context.Background(), testProjectID, testWSPID, "cht_fork_native")
	if err != nil {
		t.Fatal(err)
	}
	if err := mgr.Fork(context.Background(), testProjectID, testWSPID, testChatID, "cht_fork_native"); err != nil {
		t.Fatal(err)
	}
	dst.mu.Lock()
	history := append([]orchestrator.Message(nil), dst.history...)
	dst.mu.Unlock()
	if len(history) != 1 || len(history[0].Files) != 1 || history[0].Files[0] != file {
		t.Fatalf("fork history = %+v", history)
	}
	src.mu.Lock()
	src.history[0].Files[0].AttachmentID = "catt_mutated"
	src.mu.Unlock()
	if dst.history[0].Files[0].AttachmentID != "catt_file" {
		t.Fatal("fork shares mutable file slice with source")
	}
}

func TestTurnAfterHydrationSendsNativeFilesToProvider(t *testing.T) {
	file := testNativeFile()
	provider := newRecProvider()
	mgr, _ := newTestManager(t, provider, DefaultConfig())
	c := getTestChat(t, mgr)
	c.mu.Lock()
	c.history = []orchestrator.Message{{Role: "user", Content: "read", Attachment: true, Files: []attachments.NativeFile{file}}}
	c.mu.Unlock()
	turnOn(t, c, "continue")
	calls := provider.Messages(0)
	if len(calls) == 0 || len(calls[len(calls)-1].Files) != 1 && len(calls[1].Files) != 1 {
		t.Fatalf("provider messages = %+v", calls)
	}
	found := false
	for _, message := range calls {
		if len(message.Files) == 1 && message.Files[0] == file {
			found = true
		}
	}
	if !found {
		t.Fatalf("native file missing from provider request: %+v", calls)
	}
}

func TestActiveCronDeliveryKeepsNativeHistoryAndUnknownCost(t *testing.T) {
	file := testNativeFile()
	provider := newBlockingProvider()
	provider.resp.CostPresent = false
	manager, _ := newTestManager(t, provider, DefaultConfig())
	live := getTestChat(t, manager)
	live.mu.Lock()
	live.history = []orchestrator.Message{{Role: "user", Content: "prior file input", Attachment: true, Files: []attachments.NativeFile{file}}}
	live.chatCostUnknown = true
	live.mu.Unlock()
	if err := live.StartTurn(testAuthContext(), "continue"); err != nil {
		t.Fatal(err)
	}
	waitForCall(t, provider, 1)
	turnID, injected, err := live.DeliverSynthetic(context.Background(), "scheduled prompt", DeliveryOptions{Source: "cron"})
	if err != nil || !injected || turnID != live.TurnID() {
		t.Fatalf("DeliverSynthetic() = %q/%v/%v", turnID, injected, err)
	}
	close(provider.release)
	waitForCall(t, provider, 2)
	terminal := waitForEventType(t, live, orchestrator.EventTurnCompleted)
	usagePayload, ok := terminal.Payload["usage"].(map[string]any)
	if !ok || terminal.Payload["cost"] != nil || terminal.Payload["chat_cost"] != nil || usagePayload["cost_usd"] != nil {
		t.Fatalf("unknown cost was fabricated: %+v", terminal.Payload)
	}
	calls := provider.RecordedMessages()
	for i, messages := range calls {
		foundFile := false
		for _, message := range messages {
			for _, native := range message.Files {
				foundFile = foundFile || native.AttachmentID == file.AttachmentID
			}
		}
		if !foundFile {
			t.Fatalf("provider call %d lost native history: %+v", i, messages)
		}
	}
	if !strings.Contains(providerText(calls[1]), "scheduled prompt") {
		t.Fatalf("second provider call omitted synthetic prompt: %+v", calls[1])
	}
	live.mu.Lock()
	history := cloneMessages(live.history)
	live.mu.Unlock()
	prompts := 0
	for _, message := range history {
		if message.Role == "user" && message.Content == "scheduled prompt" {
			prompts++
		}
	}
	if prompts != 1 {
		t.Fatalf("synthetic history occurrences = %d, want 1: %+v", prompts, history)
	}
}

func TestPreparedNativeTurnAttachesFilesWithoutTextProjection(t *testing.T) {
	file := testNativeFile()
	provider := newRecProvider()
	mgr, _ := newTestManager(t, provider, DefaultConfig())
	c := getTestChat(t, mgr)
	prepared := attachments.Prepared{ProjectID: testProjectID, APIKeyID: testAPIKeyID, TurnID: usage.ID("cmpl_"), Message: "read", Input: "read", Manifest: []attachments.Manifest{{ID: file.AttachmentID, Name: file.Name, MIME: file.MIME, Mode: "native", Revision: file.Revision, SHA256: file.SHA256, Bytes: file.Bytes, Conversion: map[string]any{"status": "not_required"}}}}
	if err := c.StartPreparedTurn(testAuthContextForKey("key_retry"), prepared); err != nil {
		t.Fatal(err)
	}
	waitForTerminalAfter(t, c, 0)
	calls := provider.Messages(0)
	found := false
	for _, message := range calls {
		if len(message.Files) == 1 && message.Files[0].AttachmentID == file.AttachmentID {
			found = true
		}
	}
	if !found {
		t.Fatalf("provider request lost native files: %+v", calls)
	}
	c.mu.Lock()
	history := append([]orchestrator.Message(nil), c.history...)
	c.mu.Unlock()
	if len(history) == 0 || len(history[0].Files) != 1 || history[0].Files[0].ProjectID != testProjectID || history[0].Files[0].OriginAPIKeyID != testAPIKeyID || strings.Contains(history[0].Content, "not_required") {
		t.Fatalf("history = %+v", history)
	}
}

func TestPublicRestoreCannotManufactureNativeFileAuthority(t *testing.T) {
	mgr, _ := newTestManager(t, newOKProvider(), DefaultConfig())
	c := getTestChat(t, mgr)
	if err := c.Restore([]RestoreEntry{{Kind: "compacted", Content: "summary"}, {Kind: "assistant", Content: "answer"}}); err != nil {
		t.Fatal(err)
	}
	c.mu.Lock()
	history := append([]orchestrator.Message(nil), c.history...)
	c.mu.Unlock()
	for _, message := range history {
		if len(message.Files) != 0 {
			t.Fatalf("restore manufactured file references: %+v", message)
		}
	}
}
