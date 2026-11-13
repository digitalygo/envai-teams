package orchestrator

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/fakesystem"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
)

func TestArtifactArguments(t *testing.T) {
	for _, raw := range []string{`[]`, `{"path":1}`, `{"path":"/artifact/a","extra":"x"}`, `{"path":"/wiki/a"}`, `{"path":"/artifact"}`, `{"path":"/artifact/../a"}`, `{"path":"/artifact/./"}`, `{"path":"/artifact/a","name":"../x"}`, `{"path":"/artifact/a","media_type":"bad"}`, `{"path":"/artifact/a\\b"}`, `{"path":"/artifact/a","path":"/artifact/b"}`} {
		if _, _, _, err := artifactArguments(raw); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
	p, n, m, err := artifactArguments(`{"path":"/artifact/report.md"}`)
	if err != nil || p != "/artifact/report.md" || n != "report.md" || !strings.HasPrefix(m, "text/markdown") {
		t.Fatalf("%s %s %s %v", p, n, m, err)
	}
	_, _, m, err = artifactArguments(`{"path":"/artifact/unknown.zzz","name":"file.zzz"}`)
	if err != nil || m != "application/octet-stream" {
		t.Fatal(m, err)
	}
	if registerArtifactTool().Name != "register_artifact" {
		t.Fatal("tool name")
	}
}

type artifactStatFS struct {
	fakesystem.Filesystem
	info fakesystem.FileInfo
	err  error
}

func (f artifactStatFS) Stat(context.Context, string) (fakesystem.FileInfo, error) {
	return f.info, f.err
}

func TestArtifactPayload(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		fs  fakesystem.Filesystem
		raw string
	}{
		{nil, `{"path":"/artifact/a"}`}, {nil, `{`}, {artifactStatFS{err: fakesystem.ErrNotFound}, `{"path":"/artifact/a"}`}, {artifactStatFS{err: errors.New("secret")}, `{"path":"/artifact/a"}`}, {artifactStatFS{info: fakesystem.FileInfo{IsDir: true}}, `{"path":"/artifact/a"}`}, {artifactStatFS{info: fakesystem.FileInfo{Size: -1}}, `{"path":"/artifact/a"}`},
	} {
		if _, err := artifactPayload(ctx, tc.fs, tc.raw, "scope"); err == nil {
			t.Fatal("expected error")
		}
	}
	fs := artifactStatFS{info: fakesystem.FileInfo{Size: 9}}
	a, err := artifactPayload(ctx, fs, `{"path":"/artifact/a"}`, "scope")
	b, _ := artifactPayload(ctx, fs, `{"path":"/artifact/a"}`, "scope")
	c, _ := artifactPayload(ctx, fs, `{"path":"/artifact/a"}`, "other")
	if err != nil || a["artifact_id"] != b["artifact_id"] || a["artifact_id"] == c["artifact_id"] || a["size"] != int64(9) {
		t.Fatal(a, b, c, err)
	}
}

func TestRegisterArtifactRuntime(t *testing.T) {
	ctx := context.Background()
	fs := fakesystem.NewMemory("ws")
	if err := fs.Write(ctx, "/artifact/a.txt", []byte("hi")); err != nil {
		t.Fatal(err)
	}
	call := ToolCall{Name: "register_artifact", Arguments: `{"path":"/artifact/a.txt"}`}
	for _, allowed := range []bool{true, false} {
		var events []Event
		st := &turnState{ctx: ctx, fs: fs, perms: PermissionSet{"register_artifact": allowed}, sink: EventSinkFunc(func(_ context.Context, e Event) error { events = append(events, e); return nil })}
		result := (&Runtime{}).executeParentRegisterArtifactTool(st, call)
		if result.isError == allowed {
			t.Fatal(result)
		}
		expected := 2
		if allowed {
			expected = 3
		}
		if len(events) != expected {
			t.Fatal(events)
		}
		child := &childTask{st: st, derived: subagent.PermissionSet{"register_artifact": allowed}}
		_, failed, err := (&Runtime{}).executeChildRegisterArtifactTool(ctx, child, call)
		if err != nil || failed == allowed {
			t.Fatal(failed, err)
		}
	}
	for _, failAt := range []string{EventAgentToolStart, EventAgentArtifact, EventAgentToolComplete} {
		st := &turnState{ctx: ctx, fs: fs, perms: PermissionSet{"register_artifact": true}, sink: EventSinkFunc(func(_ context.Context, e Event) error {
			if e.Type == failAt {
				return errors.New("sink")
			}
			return nil
		})}
		if !(&Runtime{}).executeParentRegisterArtifactTool(st, call).isError {
			t.Fatal(failAt)
		}
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	st := &turnState{ctx: canceled}
	if _, _, err := runRegisterArtifact(canceled, st, nil, call, true); err == nil {
		t.Fatal("canceled")
	}
	st = &turnState{ctx: ctx, fs: fs, sink: EventSinkFunc(func(_ context.Context, e Event) error { return nil })}
	content, failed, err := runRegisterArtifact(ctx, st, nil, ToolCall{Arguments: `{`}, true)
	if !failed || err != nil || !strings.Contains(content, "invalid_args") {
		t.Fatal(content, failed, err)
	}
	canceled, cancel = context.WithCancel(ctx)
	st = &turnState{ctx: canceled, fs: fs, sink: EventSinkFunc(func(_ context.Context, e Event) error { cancel(); return nil })}
	if _, _, err = runRegisterArtifact(canceled, st, nil, call, true); err == nil {
		t.Fatal("canceled after start")
	}
}

func TestRegisterArtifactParentLoopIntegration(t *testing.T) {
	ctx := context.Background()
	fs := fakesystem.NewMemory("wsp_1")
	if err := fs.Write(ctx, "/artifact/report.md", []byte("report")); err != nil {
		t.Fatal(err)
	}
	team := testTeam(nil)
	team.Orchestrator.ToolsEnabled = []ToolSpec{{Name: "register_artifact"}}
	provider := newFakeProvider([]providerHandler{
		respondUsage("", 1, 1, ToolCall{ID: "register-parent", Name: "register_artifact", Arguments: `{"path":"/artifact/report.md"}`}),
		respondUsage("done", 1, 1),
	}, nil)
	runtime := newTestRuntime(&fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "model"}}, provider)
	runtime.SetFilesystem(fs)
	buffer := &EventBuffer{}
	if _, err := runtime.ExecuteTurn(ctx, testRequest("artifact-parent", testUser("Publish report")), buffer); err != nil {
		t.Fatal(err)
	}
	calls := provider.ParentCalls()
	if len(calls) != 2 {
		t.Fatalf("parent calls %d", len(calls))
	}
	assertArtifactToolOffered(t, calls[0].tools, true)
	artifacts := eventsOfType(buffer.Events(), EventAgentArtifact)
	if len(artifacts) != 1 || artifacts[0].Payload["path"] != "/artifact/report.md" || artifacts[0].Payload["size"] != int64(6) {
		t.Fatalf("artifacts %+v", artifacts)
	}
	if !strings.Contains(calls[1].messages[len(calls[1].messages)-1].Content, "/artifact/report.md") {
		t.Fatal("tool result absent from next provider call")
	}
}

func TestRegisterArtifactChildLoopIntegration(t *testing.T) {
	for _, parentEnabled := range []bool{true, false} {
		ctx := context.Background()
		fs := fakesystem.NewMemory("wsp_1")
		if err := fs.Write(ctx, "/artifact/report.md", []byte("child report")); err != nil {
			t.Fatal(err)
		}
		child := member("writer", nil)
		child.Agent.ToolsEnabled = []ToolSpec{{Name: "register_artifact"}}
		team := testTeam(nil, child)
		if parentEnabled {
			team.Orchestrator.ToolsEnabled = []ToolSpec{{Name: "register_artifact"}}
		}
		provider := newFakeProvider([]providerHandler{
			respondUsage("", 1, 1, ToolCall{ID: "delegate-writer", Name: "delegate_task", Arguments: `{"description":"Report","prompt":"Publish report","subagent_type":"writer"}`}),
			respondUsage("done", 1, 1),
		}, []providerHandler{
			respondUsage("", 1, 1, ToolCall{ID: "register-child", Name: "register_artifact", Arguments: `{"path":"/artifact/report.md"}`}),
			respondUsage("published", 1, 1),
		})
		runtime := newTestRuntime(&fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "model", RoleSubagent: "model"}}, provider)
		runtime.SetFilesystem(fs)
		buffer := &EventBuffer{}
		if _, err := runtime.ExecuteTurn(ctx, testRequest("artifact-child", testUser("Delegate report")), buffer); err != nil {
			t.Fatal(err)
		}
		calls := provider.ChildCalls()
		if len(calls) != 2 {
			t.Fatalf("child calls %d", len(calls))
		}
		assertArtifactToolOffered(t, calls[0].tools, parentEnabled)
		artifacts := eventsOfType(buffer.Events(), EventAgentArtifact)
		if !parentEnabled {
			if len(artifacts) != 0 {
				t.Fatal("child bypassed parent permission")
			}
			if !containsToolError(calls[1].messages, "forbidden_tool") {
				t.Fatal("denial missing from child result")
			}
			continue
		}
		if len(artifacts) != 1 || artifacts[0].Payload["path"] != "/artifact/report.md" || artifacts[0].Agent == nil || artifacts[0].Agent.Name != "writer" {
			t.Fatalf("artifacts %+v", artifacts)
		}
	}
}

func assertArtifactToolOffered(t *testing.T, tools []Tool, want bool) {
	t.Helper()
	found := false
	for _, tool := range tools {
		if tool.Name == "register_artifact" {
			found = true
		}
	}
	if found != want {
		t.Fatalf("register_artifact advertised=%v, want %v", found, want)
	}
}
