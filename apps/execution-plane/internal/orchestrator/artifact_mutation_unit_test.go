package orchestrator

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/fakesystem"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
)

func TestArtifactPathHelpers(t *testing.T) {
	for _, p := range []string{"/artifact/a.txt", "/artifact/nested/b.md"} {
		if !isArtifactDescendant(p) {
			t.Errorf("isArtifactDescendant(%q) = false", p)
		}
		if cleaned, err := cleanArtifactPath(p); err != nil || cleaned != p {
			t.Errorf("cleanArtifactPath(%q) = %q, %v", p, cleaned, err)
		}
	}
	for _, p := range []string{"", "/artifact", "/artifact/", "/artifact/./", "/artifact/../x", "/artifact/a\\b", "/wiki/a", "artifact/a.txt", "/artifact/a.txt\n"} {
		if isArtifactDescendant(p) {
			t.Errorf("isArtifactDescendant(%q) = true", p)
		}
		if _, err := cleanArtifactPath(p); err == nil {
			t.Errorf("cleanArtifactPath(%q) succeeded", p)
		}
	}
	if cleaned, err := cleanArtifactPath("/artifact/./a.txt"); err != nil || cleaned != "/artifact/a.txt" {
		t.Fatalf("clean dot path = %q, %v", cleaned, err)
	}
}

func TestDeleteArtifactArguments(t *testing.T) {
	for _, raw := range []string{`{`, `[]`, `{"path":1}`, `{"path":"/artifact/a.txt","extra":"x"}`, `{"path":"/wiki/a.txt"}`, `{"other":"/artifact/a.txt"}`} {
		if _, err := deleteArtifactArguments(raw); err == nil {
			t.Errorf("deleteArtifactArguments(%s) succeeded", raw)
		}
	}
	p, err := deleteArtifactArguments(`{"path":"/artifact/a.txt"}`)
	if err != nil || p != "/artifact/a.txt" {
		t.Fatalf("deleteArtifactArguments = %q, %v", p, err)
	}
	tools := workspaceFileTools(subagent.PermissionSet{"write": true})
	if tools[len(tools)-1].Name != deleteWorkspaceFileToolName || tools[len(tools)-1].Kind != ToolKindKnowledge {
		t.Fatal("delete tool definition")
	}
}

func TestMutationPayloadValidation(t *testing.T) {
	scope := "prj\x00wsp"
	good := fakesystem.MutationReceipt{Kind: "created", Path: "/artifact/a.txt", FileID: strings.Repeat("a", 64)}
	payload, ok := mutationPayload(scope, good, "/artifact/a.txt", "created", "updated")
	if !ok || payload["operation"] != "created" || payload["path"] != "/artifact/a.txt" {
		t.Fatalf("payload = %v, %v", payload, ok)
	}
	id := payload["artifact_id"].(string)
	again, _ := mutationPayload(scope, good, "/artifact/a.txt", "created", "updated")
	if again["artifact_id"] != id {
		t.Fatal("identity not stable")
	}
	otherScope, _ := mutationPayload("other\x00wsp", good, "/artifact/a.txt", "created", "updated")
	if otherScope["artifact_id"] == id {
		t.Fatal("identity not scoped")
	}
	if _, ok := mutationPayload(scope, fakesystem.MutationReceipt{Kind: "deleted", Path: "/artifact/a.txt", FileID: strings.Repeat("a", 64)}, "/artifact/a.txt", "created", "updated"); ok {
		t.Error("write accepted deleted receipt")
	}
	if _, ok := mutationPayload(scope, fakesystem.MutationReceipt{Kind: "created", Path: "/artifact/a.txt", FileID: strings.Repeat("a", 64)}, "/artifact/a.txt", "deleted"); ok {
		t.Error("delete accepted created receipt")
	}
	for _, receipt := range []fakesystem.MutationReceipt{
		{Kind: "moved", Path: "/artifact/a.txt", FileID: strings.Repeat("a", 64)},
		{Kind: "created", Path: "/artifact/other.txt", FileID: strings.Repeat("a", 64)},
		{Kind: "created", Path: "/wiki/a.txt", FileID: strings.Repeat("a", 64)},
		{Kind: "created", Path: "/artifact/a.txt", FileID: "short"},
		{Kind: "created", Path: "/artifact/a.txt", FileID: ""},
	} {
		if _, ok := mutationPayload(scope, receipt, "/artifact/a.txt", "created", "updated"); ok {
			t.Errorf("mutationPayload(%+v) accepted", receipt)
		}
	}
	if !fakesystem.ValidFileIdentity(strings.Repeat("a", 64)) || fakesystem.ValidFileIdentity("short") || fakesystem.ValidFileIdentity(strings.Repeat("z", 64)) {
		t.Fatal("ValidFileIdentity")
	}
}

func TestMapDeleteError(t *testing.T) {
	if got := mapDeleteError(fakesystem.ErrNotFound); toolErrCode(got, "") != "artifact_not_found" {
		t.Fatal(got)
	}
	if got := mapDeleteError(fakesystem.ErrNotADirectory); toolErrCode(got, "") != "artifact_not_found" {
		t.Fatal(got)
	}
	if got := mapDeleteError(errors.New("boom")); toolErrCode(got, "") != "artifact_error" || strings.Contains(got.Error(), "boom") {
		t.Fatal(got)
	}
}

func TestArtifactWriteErrorMapping(t *testing.T) {
	if got := artifactWriteError("/artifact/a.txt", fakesystem.ErrInvalidMutationReceipt); !strings.Contains(got, "invalid mutation receipt") {
		t.Fatal(got)
	}
	if got := artifactWriteError("/artifact/a.txt", fakesystem.ErrReadOnly); !strings.Contains(got, "Read-only") {
		t.Fatal(got)
	}
	if got := artifactWriteError("/artifact/a.txt", errors.New("secret detail")); strings.Contains(got, "secret") {
		t.Fatalf("leaked error: %q", got)
	}
}

func TestIsArtifactWriteCall(t *testing.T) {
	cases := []struct {
		tc   ToolCall
		want bool
	}{
		{ToolCall{Name: "read", Arguments: `{"path":"/artifact/a.txt","content":"x"}`}, false},
		{ToolCall{Name: "write", Arguments: `{`}, false},
		{ToolCall{Name: "write", Arguments: `{"content":"x"}`}, false},
		{ToolCall{Name: "write", Arguments: `{"path":"/artifact/a.txt"}`}, false},
		{ToolCall{Name: "write", Arguments: `{"path":"/wiki/a.txt","content":"x"}`}, false},
		{ToolCall{Name: "write", Arguments: `{"path":"/artifact/a.txt","content":"x"}`}, true},
		{ToolCall{Name: "write", Arguments: `{"path":"/artifact/./a.txt","content":"x"}`}, true},
	}
	for _, tc := range cases {
		if got := isArtifactWriteCall(tc.tc); got != tc.want {
			t.Errorf("isArtifactWriteCall(%+v) = %v, want %v", tc.tc, got, tc.want)
		}
	}
}

type plainWriteFS struct{}

func (plainWriteFS) Read(context.Context, string) ([]byte, error) { return nil, fakesystem.ErrNotFound }
func (plainWriteFS) Write(context.Context, string, []byte) error  { return fakesystem.ErrNotFound }
func (plainWriteFS) List(context.Context, string) ([]fakesystem.Entry, error) {
	return nil, fakesystem.ErrNotFound
}
func (plainWriteFS) Stat(context.Context, string) (fakesystem.FileInfo, error) {
	return fakesystem.FileInfo{}, fakesystem.ErrNotFound
}
func (plainWriteFS) EnsureWorkspace(context.Context) error { return nil }

type badReceiptFS struct {
	fakesystem.Filesystem
	receipt fakesystem.MutationReceipt
	delErr  error
}

func (f badReceiptFS) WriteWithReceipt(context.Context, string, []byte) (fakesystem.MutationReceipt, bool, error) {
	return f.receipt, true, nil
}

func (f badReceiptFS) DeleteFile(context.Context, string) (fakesystem.MutationReceipt, error) {
	if f.delErr != nil {
		return fakesystem.MutationReceipt{}, f.delErr
	}
	return f.receipt, nil
}

func TestRunArtifactWriteBranches(t *testing.T) {
	ctx := context.Background()
	agent := &AgentRef{InstanceID: "ag_01J5ABCDEFGHJKMNPQRSTVWXYZ", Name: "writer", Role: "member"}
	newState := func(fs fakesystem.Filesystem) (*turnState, *[]Event) {
		var events []Event
		st := &turnState{ctx: ctx, fs: fs, req: CompletionRequest{ProjectID: "prj_1", WorkspaceID: "wsp_1"}, sink: EventSinkFunc(func(_ context.Context, e Event) error { events = append(events, e); return nil })}
		return st, &events
	}
	st, _ := newState(fakesystem.NewMemory("wsp_1"))
	if _, failed, err := runArtifactWrite(ctx, st, agent, ToolCall{Name: "write", Arguments: `{`}, true); err != nil || !failed {
		t.Fatal("parse error branch")
	}
	if _, failed, err := runArtifactWrite(ctx, st, agent, ToolCall{Name: "write", Arguments: `{"path":"/artifact/a.txt","content":"x"}`}, false); err != nil || !failed {
		t.Fatal("denied branch")
	}
	if _, failed, err := runArtifactWrite(ctx, st, agent, ToolCall{Name: "write", Arguments: `{"content":"x"}`}, true); err != nil || !failed {
		t.Fatal("missing path branch")
	}
	if _, failed, err := runArtifactWrite(ctx, st, agent, ToolCall{Name: "write", Arguments: `{"path":"/artifact/a.txt"}`}, true); err != nil || !failed {
		t.Fatal("missing content branch")
	}
	stNil, _ := newState(nil)
	if _, failed, err := runArtifactWrite(ctx, stNil, agent, ToolCall{Name: "write", Arguments: `{"path":"/artifact/a.txt","content":"x"}`}, true); err != nil || !failed {
		t.Fatal("nil fs branch")
	}
	stPlain, events := newState(plainWriteFS{})
	if _, failed, err := runArtifactWrite(ctx, stPlain, agent, ToolCall{Name: "write", Arguments: `{"path":"/artifact/a.txt","content":"x"}`}, true); err != nil || !failed {
		t.Fatal("plain fs write error branch")
	}
	if len(eventsOfType(*events, artifactMutationEventType)) != 0 {
		t.Fatal("plain fs emitted mutation")
	}
	stBad, events := newState(badReceiptFS{Filesystem: fakesystem.NewMemory("wsp_1"), receipt: fakesystem.MutationReceipt{Kind: "created", Path: "/artifact/other.txt", FileID: strings.Repeat("a", 64)}})
	content, failed, err := runArtifactWrite(ctx, stBad, agent, ToolCall{Name: "write", Arguments: `{"path":"/artifact/a.txt","content":"x"}`}, true)
	if err != nil || !failed || !strings.Contains(content, "invalid mutation receipt") {
		t.Fatalf("bad receipt branch = %q failed=%v err=%v", content, failed, err)
	}
	if len(eventsOfType(*events, artifactMutationEventType)) != 0 {
		t.Fatal("bad receipt emitted mutation")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	stCancel, _ := newState(fakesystem.NewMemory("wsp_1"))
	stCancel.ctx = canceled
	if _, _, err := runArtifactWrite(canceled, stCancel, agent, ToolCall{Name: "write", Arguments: `{"path":"/artifact/a.txt","content":"x"}`}, true); err == nil {
		t.Fatal("canceled write branch")
	}
	stFail, _ := newState(fakesystem.NewMemory("wsp_1"))
	stFail.sink = EventSinkFunc(func(_ context.Context, e Event) error {
		if e.Type == EventAgentToolStart {
			return errors.New("sink")
		}
		return nil
	})
	if _, _, err := runArtifactWrite(ctx, stFail, agent, ToolCall{Name: "write", Arguments: `{"path":"/artifact/a.txt","content":"x"}`}, true); err == nil {
		t.Fatal("sink failure branch")
	}
}

func TestRunDeleteArtifactBranches(t *testing.T) {
	ctx := context.Background()
	agent := &AgentRef{InstanceID: "ag_01J5ABCDEFGHJKMNPQRSTVWXYZ", Name: "writer", Role: "member"}
	newState := func(fs fakesystem.Filesystem) *turnState {
		return &turnState{ctx: ctx, fs: fs, req: CompletionRequest{ProjectID: "prj_1", WorkspaceID: "wsp_1"}, sink: EventSinkFunc(func(_ context.Context, e Event) error { return nil })}
	}
	st := newState(fakesystem.NewMemory("wsp_1"))
	if _, failed, err := runDeleteArtifact(ctx, st, agent, ToolCall{Name: deleteWorkspaceFileToolName, Arguments: `{"path":"/artifact/a.txt"}`}, false); err != nil || !failed {
		t.Fatal("denied branch")
	}
	stNil := newState(nil)
	if content, failed, err := runDeleteArtifact(ctx, stNil, agent, ToolCall{Name: deleteWorkspaceFileToolName, Arguments: `{"path":"/artifact/a.txt"}`}, true); err != nil || !failed || !strings.Contains(content, "artifact_unavailable") {
		t.Fatalf("nil fs branch = %q failed=%v err=%v", content, failed, err)
	}
	stBad, _ := func() (*turnState, struct{}) {
		s := newState(badReceiptFS{Filesystem: fakesystem.NewMemory("wsp_1"), receipt: fakesystem.MutationReceipt{Kind: "deleted", Path: "/artifact/other.txt", FileID: strings.Repeat("a", 64)}})
		return s, struct{}{}
	}()
	if content, failed, err := runDeleteArtifact(ctx, stBad, agent, ToolCall{Name: deleteWorkspaceFileToolName, Arguments: `{"path":"/artifact/a.txt"}`}, true); err != nil || !failed || !strings.Contains(content, "artifact_error") {
		t.Fatalf("bad receipt branch = %q failed=%v err=%v", content, failed, err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	stCancel := newState(fakesystem.NewMemory("wsp_1"))
	stCancel.ctx = canceled
	if _, _, err := runDeleteArtifact(canceled, stCancel, agent, ToolCall{Name: deleteWorkspaceFileToolName, Arguments: `{"path":"/artifact/a.txt"}`}, true); err == nil {
		t.Fatal("canceled branch")
	}
	stFail := newState(fakesystem.NewMemory("wsp_1"))
	stFail.sink = EventSinkFunc(func(_ context.Context, e Event) error {
		if e.Type == EventAgentToolStart {
			return errors.New("sink")
		}
		return nil
	})
	if _, _, err := runDeleteArtifact(ctx, stFail, agent, ToolCall{Name: deleteWorkspaceFileToolName, Arguments: `{"path":"/artifact/a.txt"}`}, true); err == nil {
		t.Fatal("sink failure branch")
	}
	stDir := newState(badReceiptFS{Filesystem: fakesystem.NewMemory("wsp_1"), delErr: fakesystem.ErrNotADirectory})
	if content, failed, err := runDeleteArtifact(ctx, stDir, agent, ToolCall{Name: deleteWorkspaceFileToolName, Arguments: `{"path":"/artifact/dir"}`}, true); err != nil || !failed || !strings.Contains(content, "artifact_not_found") {
		t.Fatalf("directory branch = %q failed=%v err=%v", content, failed, err)
	}
}
