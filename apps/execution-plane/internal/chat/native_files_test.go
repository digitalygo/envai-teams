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
	return attachments.NativeFile{UserID: testUserID, WorkspaceID: testWSPID, ChatID: testChatID, InputID: "cmi_input", AttachmentID: "catt_file", Name: "document.pdf", MIME: "application/pdf", SHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Revision: 1, Bytes: 42}
}

func TestContextPersistencePreservesPrivateNativeReferences(t *testing.T) {
	file := testNativeFile()
	messages := []orchestrator.Message{{Role: "user", Content: "read", Attachment: true, Files: []attachments.NativeFile{file}}}
	raw, err := encodeContext(messages)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := decodeContext(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(decoded) != 1 || len(decoded[0].Files) != 1 || decoded[0].Files[0] != file {
		t.Fatalf("decoded = %+v", decoded)
	}
}

func TestHydrationRestoresNativeFileReferences(t *testing.T) {
	file := testNativeFile()
	raw, err := encodeContext([]orchestrator.Message{{Role: "user", Content: "read", Attachment: true, Files: []attachments.NativeFile{file}}})
	if err != nil {
		t.Fatal(err)
	}
	store := newFakeContextStore()
	store.rows[testChatID] = chatcontext.Row{Found: true, Context: raw}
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
	dst, err := mgr.GetOrCreate(context.Background(), testUserID, testWSPID, "cht_fork_native")
	if err != nil {
		t.Fatal(err)
	}
	if err := mgr.Fork(context.Background(), testUserID, testWSPID, testChatID, "cht_fork_native"); err != nil {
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

func TestPreparedNativeTurnAttachesFilesWithoutTextProjection(t *testing.T) {
	file := testNativeFile()
	provider := newRecProvider()
	mgr, _ := newTestManager(t, provider, DefaultConfig())
	c := getTestChat(t, mgr)
	prepared := attachments.Prepared{TurnID: usage.ID("cmpl_"), Message: "read", Input: "read", Manifest: []attachments.Manifest{{ID: file.AttachmentID, Name: file.Name, MIME: file.MIME, Mode: "native", Revision: file.Revision, SHA256: file.SHA256, Bytes: file.Bytes, Conversion: map[string]any{"status": "not_required"}}}}
	if err := c.StartPreparedTurn(context.Background(), prepared); err != nil {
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
	if len(history) == 0 || len(history[0].Files) != 1 || strings.Contains(history[0].Content, "not_required") {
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
