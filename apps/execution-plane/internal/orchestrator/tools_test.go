package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/digitalygo/envai-api/apps/execution-plane/internal/fakesystem"
	"github.com/digitalygo/envai-api/apps/execution-plane/internal/orchestrator/skills"
	"github.com/digitalygo/envai-api/apps/execution-plane/internal/sprites"
	"github.com/digitalygo/envai-api/apps/execution-plane/internal/subagent"
)

// fakeCodeExecutor is a scripted CodeExecutor recording every ExecRequest.
type fakeCodeExecutor struct {
	mu   sync.Mutex
	reqs []sprites.ExecRequest
	res  sprites.ExecResult
	err  error
}

func (f *fakeCodeExecutor) Exec(_ context.Context, req sprites.ExecRequest) (sprites.ExecResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reqs = append(f.reqs, req)
	return f.res, f.err
}

func (f *fakeCodeExecutor) Reqs() []sprites.ExecRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]sprites.ExecRequest(nil), f.reqs...)
}

func TestNewCallIDShape(t *testing.T) {
	t.Parallel()
	id := NewCallID()
	if !strings.HasPrefix(id, "call_") {
		t.Fatalf("NewCallID() = %q, want call_ prefix", id)
	}
	if id == "call_" {
		t.Error("NewCallID() = call_, want a non-empty suffix")
	}
}

func TestBuildSubagentToolsGating(t *testing.T) {
	t.Parallel()
	full := subagent.PermissionSet{"read": true, "list": true, "stat": true, "write": true, "execute": true}
	cases := []struct {
		name    string
		derived subagent.PermissionSet
		def     AgentDefinition
		want    string
	}{
		{"all tools", full, AgentDefinition{CanWriteKnowledge: true, CanWriteSkills: true}, "read, list, stat, write, execute, wiki_read, wiki_ls, wiki_write, skill_read, skill_list, skill_write, register_artifact"},
		{"read only", subagent.PermissionSet{"read": true}, AgentDefinition{}, "read, wiki_read, skill_read, register_artifact"},
		{"write and execute", subagent.PermissionSet{"write": true, "execute": true}, AgentDefinition{CanWriteKnowledge: true, CanWriteSkills: true}, "write, execute, wiki_write, skill_write, register_artifact"},
		{"no code", subagent.PermissionSet{"read": true, "list": true, "stat": true, "write": true}, AgentDefinition{CanWriteKnowledge: true, CanWriteSkills: true}, "read, list, stat, write, wiki_read, wiki_ls, wiki_write, skill_read, skill_list, skill_write, register_artifact"},
		{"false values denied", subagent.PermissionSet{"read": false, "execute": true}, AgentDefinition{}, "execute, register_artifact"},
		{"empty set", subagent.PermissionSet{}, AgentDefinition{}, "register_artifact"},
		{"nil set", nil, AgentDefinition{}, "register_artifact"},
		{"write perm without knowledge flag", subagent.PermissionSet{"write": true}, AgentDefinition{}, "write, register_artifact"},
		{"write perm with knowledge only", subagent.PermissionSet{"write": true}, AgentDefinition{CanWriteKnowledge: true}, "write, wiki_write, register_artifact"},
		{"write perm with skills only", subagent.PermissionSet{"write": true}, AgentDefinition{CanWriteSkills: true}, "write, skill_write, register_artifact"},
		{"read perm flags do not unlock write tools", subagent.PermissionSet{"read": true}, AgentDefinition{CanWriteKnowledge: true, CanWriteSkills: true}, "read, wiki_read, skill_read, register_artifact"},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			// fs and ce are nil: the tools must still be listed and the
			// gating is purely permission-driven.
			tools := buildSubagentTools(nil, nil, tt.derived, tt.def, nil)
			got := make([]string, len(tools))
			for i, tool := range tools {
				got[i] = tool.Name
			}
			if joined := strings.Join(got, ", "); joined != tt.want {
				t.Errorf("buildSubagentTools() = [%s], want [%s]", joined, tt.want)
			}
		})
	}
}

func TestBuildSubagentToolsKinds(t *testing.T) {
	t.Parallel()
	tools := buildSubagentTools(nil, nil, subagent.PermissionSet{
		"read": true, "list": true, "stat": true, "write": true, "execute": true,
	}, AgentDefinition{CanWriteKnowledge: true, CanWriteSkills: true}, nil)
	if len(tools) != 12 {
		t.Fatalf("tool count = %d, want 12", len(tools))
	}
	wantKinds := map[string]string{
		"read": ToolKindKnowledge, "list": ToolKindKnowledge,
		"stat": ToolKindKnowledge, "write": ToolKindKnowledge,
		"execute":   ToolKindCode,
		"wiki_read": ToolKindKnowledge, "wiki_ls": ToolKindKnowledge, "wiki_write": ToolKindKnowledge,
		"skill_read": ToolKindKnowledge, "skill_list": ToolKindKnowledge, "skill_write": ToolKindKnowledge,
		"register_artifact": ToolKindServer,
	}
	for i, tool := range tools {
		if tool.Kind != wantKinds[tool.Name] {
			t.Errorf("tool[%d] %s kind = %q, want %q", i, tool.Name, tool.Kind, wantKinds[tool.Name])
		}
		if tool.Name == "" {
			t.Errorf("tool[%d] has empty name", i)
		}
		if tool.Description == "" {
			t.Errorf("tool[%d] %s has empty Description", i, tool.Name)
		}
		if tool.Parameters == nil {
			t.Errorf("tool %s has nil Parameters", tool.Name)
		}
	}
}

func TestKindForTool(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		want string
	}{
		{"read", ToolKindKnowledge},
		{"list", ToolKindKnowledge},
		{"stat", ToolKindKnowledge},
		{"write", ToolKindKnowledge},
		{"execute", ToolKindCode},
		{"wiki_read", ToolKindKnowledge},
		{"wiki_ls", ToolKindKnowledge},
		{"wiki_write", ToolKindKnowledge},
		{"skill_read", ToolKindKnowledge},
		{"skill_list", ToolKindKnowledge},
		{"skill_write", ToolKindKnowledge},
		{"generate_image", ToolKindServer},
		{"register_artifact", ToolKindServer},
		{"delegate_task", ToolKindServer},
		{"unknown", ToolKindServer},
		{"", ToolKindServer},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := kindForTool(tt.name); got != tt.want {
				t.Errorf("kindForTool(%q) = %q, want %q", tt.name, got, tt.want)
			}
		})
	}
}

func TestBuildSubagentToolsImageGenerationGating(t *testing.T) {
	t.Parallel()

	denied := buildSubagentTools(nil, nil, subagent.PermissionSet{}, AgentDefinition{}, nil)
	for _, tool := range denied {
		if tool.Name == "generate_image" {
			t.Fatal("generate_image listed without permission")
		}
	}

	allowed := buildSubagentTools(nil, nil, subagent.PermissionSet{"generate_image": true}, AgentDefinition{}, nil)
	if len(allowed) != 2 || allowed[0].Name != "generate_image" || allowed[0].Kind != ToolKindServer || allowed[1].Name != "register_artifact" || allowed[1].Kind != ToolKindServer {
		t.Fatalf("allowed tools = %+v, want generate_image and register_artifact server tools", allowed)
	}
}

func TestMapFsError(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"not found", fakesystem.ErrNotFound, "not_found"},
		{"not a directory", fakesystem.ErrNotADirectory, "not_a_directory"},
		{"invalid path", fakesystem.ErrInvalidPath, "invalid_path"},
		{"read only", fakesystem.ErrReadOnly, "read_only"},
		{"other", errors.New("boom"), "filesystem_error"},
		{"nil", nil, "filesystem_error"},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := mapFsError(tt.err); got != tt.want {
				t.Errorf("mapFsError(%v) = %q, want %q", tt.err, got, tt.want)
			}
		})
	}
}

// TestExecuteSubagentToolKnowledge round-trips the knowledge tools against an
// in-memory filesystem: write, read, stat, list, plus the error paths.
func TestExecuteSubagentToolKnowledge(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	fs := fakesystem.NewMemory("wsp_1")
	rt := &Runtime{}

	// write -> "wrote <path>".
	content, kind, isError, usage := rt.executeSubagentTool(ctx, fs, nil, ToolCall{
		Name: "write", Arguments: `{"path":"/wiki/a.md","content":"alpha"}`,
	})
	if isError {
		t.Fatalf("write errored: %s", content)
	}
	if content != "" {
		t.Errorf("write content = %q, want empty (POSIX write_file)", content)
	}
	if kind != ToolKindKnowledge {
		t.Errorf("write kind = %q, want knowledge", kind)
	}
	if usage != nil {
		t.Errorf("write usage = %v, want nil", usage)
	}

	// read round trip.
	content, kind, isError, usage = rt.executeSubagentTool(ctx, fs, nil, ToolCall{
		Name: "read", Arguments: `{"path":"/wiki/a.md"}`,
	})
	if isError {
		t.Fatalf("read errored: %s", content)
	}
	if content != "alpha" {
		t.Errorf("read content = %q, want alpha", content)
	}
	if kind != ToolKindKnowledge {
		t.Errorf("read kind = %q, want knowledge", kind)
	}
	if usage != nil {
		t.Errorf("read usage = %v, want nil", usage)
	}

	// stat.
	content, kind, isError, _ = rt.executeSubagentTool(ctx, fs, nil, ToolCall{
		Name: "stat", Arguments: `{"path":"/wiki/a.md"}`,
	})
	if isError {
		t.Fatalf("stat errored: %s", content)
	}
	if !strings.Contains(content, "File: /wiki/a.md") || !strings.Contains(content, "Size: 5") || !strings.Contains(content, "Type: file") {
		t.Errorf("stat result = %q, want POSIX stat with File /wiki/a.md, Size 5, Type file", content)
	}

	// list: files plus a nested directory, sorted, dirs with trailing slash.
	if err := fs.Write(ctx, "/wiki/sub/x.md", []byte("x")); err != nil {
		t.Fatalf("seed write: %v", err)
	}
	content, kind, isError, _ = rt.executeSubagentTool(ctx, fs, nil, ToolCall{
		Name: "list", Arguments: `{"path":"/wiki"}`,
	})
	if isError {
		t.Fatalf("list errored: %s", content)
	}
	if content != "a.md\nsub" {
		t.Errorf("list content = %q, want %q", content, "a.md\nsub")
	}
	if kind != ToolKindKnowledge {
		t.Errorf("list kind = %q, want knowledge", kind)
	}

	// list of a directory with a single child.
	content, _, isError, _ = rt.executeSubagentTool(ctx, fs, nil, ToolCall{
		Name: "list", Arguments: `{"path":"/wiki/sub"}`,
	})
	if isError {
		t.Fatalf("list (sub) errored: %s", content)
	}
	if content != "x.md" {
		t.Errorf("list (sub) content = %q, want x.md", content)
	}

	// list of a directory with no children yields the empty-listing marker.
	empty := fakesystem.NewMemory("wsp_2")
	content, _, isError, _ = rt.executeSubagentTool(ctx, empty, nil, ToolCall{
		Name: "list", Arguments: `{"path":"/"}`,
	})
	if isError {
		t.Fatalf("list (empty) errored: %s", content)
	}
	if content != "" {
		t.Errorf("list (empty) content = %q, want empty (POSIX ls)", content)
	}

	// read of a missing path maps the sentinel to not_found.
	content, kind, isError, _ = rt.executeSubagentTool(ctx, fs, nil, ToolCall{
		Name: "read", Arguments: `{"path":"/wiki/missing.md"}`,
	})
	if !isError {
		t.Fatal("read of missing path: want error")
	}
	if !strings.Contains(content, "No such file or directory") {
		t.Errorf("read missing error = %q, want No such file or directory", content)
	}
	if kind != ToolKindKnowledge {
		t.Errorf("read missing kind = %q, want knowledge", kind)
	}

	// write into a file (not a directory) maps to not_a_directory.
	content, _, isError, _ = rt.executeSubagentTool(ctx, fs, nil, ToolCall{
		Name: "write", Arguments: `{"path":"/wiki/a.md/x","content":"x"}`,
	})
	if !isError || !strings.Contains(content, "Not a directory") {
		t.Errorf("write under file error = %q, want Not a directory", content)
	}
}

// TestExecuteSubagentToolWikiSkills round-trips the dedicated wiki and skills
// tools against an in-memory filesystem: writes land under the canonical
// /wiki and /skills prefixes, reads return the content and lists enumerate
// the pages, plus the argument and nil-filesystem error paths.
func TestExecuteSubagentToolWikiSkills(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	fs := fakesystem.NewMemory("wsp_1")
	rt := &Runtime{}

	// wiki_write -> canonical /wiki path.
	content, kind, isError, usage := rt.executeSubagentTool(ctx, fs, nil, ToolCall{
		Name: "wiki_write", Arguments: `{"page":"alpha.md","content":"alpha"}`,
	})
	if isError {
		t.Fatalf("wiki_write errored: %s", content)
	}
	if content != "" {
		t.Errorf("wiki_write content = %q, want empty (POSIX write_file)", content)
	}
	if kind != ToolKindKnowledge {
		t.Errorf("wiki_write kind = %q, want knowledge", kind)
	}
	if usage != nil {
		t.Errorf("wiki_write usage = %v, want nil", usage)
	}

	// wiki_read round trip via the canonical prefix.
	content, kind, isError, _ = rt.executeSubagentTool(ctx, fs, nil, ToolCall{
		Name: "wiki_read", Arguments: `{"page":"alpha.md"}`,
	})
	if isError {
		t.Fatalf("wiki_read errored: %s", content)
	}
	if content != "alpha" {
		t.Errorf("wiki_read content = %q, want alpha", content)
	}
	if kind != ToolKindKnowledge {
		t.Errorf("wiki_read kind = %q, want knowledge", kind)
	}

	// wiki_ls enumerates the pages.
	content, _, isError, _ = rt.executeSubagentTool(ctx, fs, nil, ToolCall{
		Name: "wiki_ls", Arguments: `{}`,
	})
	if isError {
		t.Fatalf("wiki_ls errored: %s", content)
	}
	if content != "alpha.md" {
		t.Errorf("wiki_ls content = %q, want alpha.md", content)
	}

	// skill_write -> canonical /skills path.
	content, _, isError, _ = rt.executeSubagentTool(ctx, fs, nil, ToolCall{
		Name: "skill_write", Arguments: `{"name":"search.md","content":"cerca"}`,
	})
	if isError {
		t.Fatalf("skill_write errored: %s", content)
	}
	if content != "wrote /skills/search.md" {
		t.Errorf("skill_write content = %q, want %q", content, "wrote /skills/search.md")
	}

	// skill_read round trip.
	content, _, isError, _ = rt.executeSubagentTool(ctx, fs, nil, ToolCall{
		Name: "skill_read", Arguments: `{"name":"search.md"}`,
	})
	if isError {
		t.Fatalf("skill_read errored: %s", content)
	}
	if content != "cerca" {
		t.Errorf("skill_read content = %q, want cerca", content)
	}

	// skill_list enumerates the readonly in-code skills first, then the
	// workspace skills.
	const hardcodedSkillLines = "filesystem (readonly)\nread_wiki (readonly)\nread_skills (readonly)\nmemory (readonly)\nexecute (readonly)\nserver_tools (readonly)\nwrite_wiki (readonly)\ncreate_skills (readonly)"
	content, _, isError, _ = rt.executeSubagentTool(ctx, fs, nil, ToolCall{
		Name: "skill_list", Arguments: `{}`,
	})
	if isError {
		t.Fatalf("skill_list errored: %s", content)
	}
	if content != hardcodedSkillLines+"\nsearch.md" {
		t.Errorf("skill_list content = %q, want %q", content, hardcodedSkillLines+"\nsearch.md")
	}

	// A missing /wiki directory reports the POSIX ls error.
	empty := fakesystem.NewMemory("wsp_2")
	content, _, isError, _ = rt.executeSubagentTool(ctx, empty, nil, ToolCall{Name: "wiki_ls", Arguments: `{}`})
	if !isError || !strings.Contains(content, "No such file or directory") {
		t.Fatalf("wiki_ls (missing dir) = %q (isError=%v), want ls: cannot access error", content, isError)
	}
	// An empty skills directory still lists the readonly in-code skills;
	// the workspace part is empty, so the result is never the empty marker.
	content, _, isError, _ = rt.executeSubagentTool(ctx, empty, nil, ToolCall{Name: "skill_list", Arguments: `{}`})
	if isError {
		t.Fatalf("skill_list (empty) errored: %s", content)
	}
	if content != hardcodedSkillLines {
		t.Errorf("skill_list (empty) content = %q, want %q", content, hardcodedSkillLines)
	}

	// read of a missing page maps the sentinel to not_found.
	content, kind, isError, _ = rt.executeSubagentTool(ctx, fs, nil, ToolCall{
		Name: "wiki_read", Arguments: `{"page":"missing.md"}`,
	})
	if !isError {
		t.Fatal("wiki_read of missing page: want error")
	}
	if !strings.Contains(content, "No such file or directory") {
		t.Errorf("wiki_read missing error = %q, want No such file or directory", content)
	}
	if kind != ToolKindKnowledge {
		t.Errorf("wiki_read missing kind = %q, want knowledge", kind)
	}
}

// TestExecuteSubagentToolHardcodedSkills covers the readonly, in-code
// skills: skill_read serves their embedded content even with an empty fake
// filesystem, skill_write rejects overwriting them with a read_only error
// and skill_list always reports them.
func TestExecuteSubagentToolHardcodedSkills(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	empty := fakesystem.NewMemory("wsp_2")
	rt := &Runtime{}

	names := []string{"filesystem", "read_wiki", "read_skills", "memory", "execute", "server_tools", "write_wiki", "create_skills"}
	for _, name := range names {
		name := name
		t.Run("read_"+name, func(t *testing.T) {
			t.Parallel()
			want, ok := skills.Read(name)
			if !ok {
				t.Fatalf("skills.Read(%s) miss", name)
			}
			content, kind, isError, usage := rt.executeSubagentTool(ctx, empty, nil, ToolCall{
				Name: "skill_read", Arguments: `{"name":"` + name + `"}`,
			})
			if isError {
				t.Fatalf("skill_read(%s) errored: %s", name, content)
			}
			if content != want.Content {
				t.Errorf("skill_read(%s) content = %q, want the embedded skill", name, content)
			}
			if kind != ToolKindKnowledge {
				t.Errorf("skill_read(%s) kind = %q, want knowledge", name, kind)
			}
			if usage != nil {
				t.Errorf("skill_read(%s) usage = %v, want nil", name, usage)
			}
		})
		t.Run("write_"+name, func(t *testing.T) {
			t.Parallel()
			content, kind, isError, usage := rt.executeSubagentTool(ctx, empty, nil, ToolCall{
				Name: "skill_write", Arguments: `{"name":"` + name + `","content":"overwrite"}`,
			})
			if !isError {
				t.Fatalf("skill_write(%s): want error, got %q", name, content)
			}
			if !strings.Contains(content, `"read_only"`) || !strings.Contains(content, "skill read-only: "+name) {
				t.Errorf("skill_write(%s) error = %q, want read_only for %s", name, content, name)
			}
			if kind != ToolKindKnowledge {
				t.Errorf("skill_write(%s) kind = %q, want knowledge", name, kind)
			}
			if usage != nil {
				t.Errorf("skill_write(%s) usage = %v, want nil", name, usage)
			}
		})
	}

	// The blocked writes never reached the fake filesystem.
	if _, err := empty.Read(ctx, fakesystem.SkillsDir+"/read_wiki"); !errors.Is(err, fakesystem.ErrNotFound) {
		t.Errorf("fs after blocked write = %v, want ErrNotFound", err)
	}
}

func TestExecuteSubagentToolWikiSkillsInvalidArgs(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	fs := fakesystem.NewMemory("wsp_1")
	rt := &Runtime{}

	// Missing page.
	content, _, isError, _ := rt.executeSubagentTool(ctx, fs, nil, ToolCall{
		Name: "wiki_read", Arguments: `{}`,
	})
	if !isError || !strings.Contains(content, "page is required") {
		t.Errorf("wiki_read missing page error = %q, want page is required", content)
	}

	// Missing name.
	content, _, isError, _ = rt.executeSubagentTool(ctx, fs, nil, ToolCall{
		Name: "skill_read", Arguments: `{}`,
	})
	if !isError || !strings.Contains(content, "name is required") {
		t.Errorf("skill_read missing name error = %q, want name is required", content)
	}

	// wiki_write without content.
	content, _, isError, _ = rt.executeSubagentTool(ctx, fs, nil, ToolCall{
		Name: "wiki_write", Arguments: `{"page":"a.md"}`,
	})
	if !isError || !strings.Contains(content, "content is required") {
		t.Errorf("wiki_write missing content error = %q, want content is required", content)
	}

	// skill_write without content.
	content, _, isError, _ = rt.executeSubagentTool(ctx, fs, nil, ToolCall{
		Name: "skill_write", Arguments: `{"name":"a.md"}`,
	})
	if !isError || !strings.Contains(content, "content is required") {
		t.Errorf("skill_write missing content error = %q, want content is required", content)
	}

	// Empty content is rejected too.
	content, _, isError, _ = rt.executeSubagentTool(ctx, fs, nil, ToolCall{
		Name: "wiki_write", Arguments: `{"page":"a.md","content":""}`,
	})
	if !isError || !strings.Contains(content, "content is required") {
		t.Errorf("wiki_write empty content error = %q, want content is required", content)
	}

	// nil filesystem reports not configured for the dedicated tools.
	content, _, isError, _ = rt.executeSubagentTool(ctx, nil, nil, ToolCall{
		Name: "wiki_read", Arguments: `{"page":"a.md"}`,
	})
	if !isError || !strings.Contains(content, "filesystem not configured") {
		t.Errorf("nil fs wiki_read error = %q, want filesystem not configured", content)
	}
	content, _, isError, _ = rt.executeSubagentTool(ctx, nil, nil, ToolCall{
		Name: "wiki_ls", Arguments: `{}`,
	})
	if !isError || !strings.Contains(content, "filesystem not configured") {
		t.Errorf("nil fs wiki_ls error = %q, want filesystem not configured", content)
	}
	content, _, isError, _ = rt.executeSubagentTool(ctx, nil, nil, ToolCall{
		Name: "skill_write", Arguments: `{"name":"a.md","content":"x"}`,
	})
	if !isError || !strings.Contains(content, "filesystem not configured") {
		t.Errorf("nil fs skill_write error = %q, want filesystem not configured", content)
	}
}

func TestExecuteSubagentToolInvalidArgs(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	fs := fakesystem.NewMemory("wsp_1")
	rt := &Runtime{}

	// Malformed JSON yields invalid_args and the registry kind.
	content, kind, isError, _ := rt.executeSubagentTool(ctx, fs, nil, ToolCall{
		Name: "read", Arguments: `not json`,
	})
	if !isError || !strings.Contains(content, `"invalid_args"`) {
		t.Errorf("bad JSON error = %q, want invalid_args", content)
	}
	if kind != ToolKindKnowledge {
		t.Errorf("bad JSON kind = %q, want knowledge from registry", kind)
	}

	// Missing path.
	content, _, isError, _ = rt.executeSubagentTool(ctx, fs, nil, ToolCall{
		Name: "read", Arguments: `{"content":"x"}`,
	})
	if !isError || !strings.Contains(content, "path is required") {
		t.Errorf("missing path error = %q, want path is required", content)
	}

	// Missing content.
	content, _, isError, _ = rt.executeSubagentTool(ctx, fs, nil, ToolCall{
		Name: "write", Arguments: `{"path":"/a.md"}`,
	})
	if !isError || !strings.Contains(content, "content is required") {
		t.Errorf("missing content error = %q, want content is required", content)
	}

	// Missing code/language.
	content, _, isError, _ = rt.executeSubagentTool(ctx, fs, nil, ToolCall{
		Name: "execute", Arguments: `{"code":"x"}`,
	})
	if !isError || !strings.Contains(content, "language is required") {
		t.Errorf("missing language error = %q, want language is required", content)
	}

	// Unknown tool.
	content, kind, isError, _ = rt.executeSubagentTool(ctx, nil, nil, ToolCall{
		Name: "totally_unknown", Arguments: `{}`,
	})
	if !isError || !strings.Contains(content, "unknown tool: totally_unknown") {
		t.Errorf("unknown tool error = %q, want unknown tool text", content)
	}
	if kind != ToolKindServer {
		t.Errorf("unknown tool kind = %q, want server", kind)
	}
}

func TestExecuteSubagentToolNotConfigured(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	rt := &Runtime{}

	// nil filesystem.
	content, _, isError, _ := rt.executeSubagentTool(ctx, nil, nil, ToolCall{
		Name: "read", Arguments: `{"path":"/a.md"}`,
	})
	if !isError || !strings.Contains(content, "filesystem not configured") {
		t.Errorf("nil fs error = %q, want filesystem not configured", content)
	}

	// nil code executor.
	content, kind, isError, _ := rt.executeSubagentTool(ctx, nil, nil, ToolCall{
		Name: "execute", Arguments: `{"code":"x","language":"python"}`,
	})
	if !isError || !strings.Contains(content, "code executor not configured") {
		t.Errorf("nil ce error = %q, want code executor not configured", content)
	}
	if kind != ToolKindCode {
		t.Errorf("nil ce kind = %q, want code", kind)
	}
}

func TestExecuteSubagentToolCodeSuccess(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ce := &fakeCodeExecutor{res: sprites.ExecResult{
		Stdout: "ok\n", Stderr: "warn", ExitCode: 0, CPUMs: 1500, RAMGBMs: 768,
	}}
	rt := &Runtime{}

	content, kind, isError, usage := rt.executeSubagentTool(ctx, nil, ce, ToolCall{
		Name: "execute", Arguments: `{"code":"print(1)","language":"python","timeout":5}`,
	})
	if isError {
		t.Fatalf("execute errored: %s", content)
	}
	if kind != ToolKindCode {
		t.Errorf("execute kind = %q, want code", kind)
	}
	var out struct {
		Stdout   string `json:"stdout"`
		Stderr   string `json:"stderr"`
		ExitCode int    `json:"exit_code"`
	}
	if err := json.Unmarshal([]byte(content), &out); err != nil {
		t.Fatalf("execute result %q is not JSON: %v", content, err)
	}
	if out.Stdout != "ok\n" || out.Stderr != "warn" || out.ExitCode != 0 {
		t.Errorf("execute result = %+v, want stdout ok\\n stderr warn exit 0", out)
	}
	if usage == nil || usage["sprite_ms"] != int64(1500) {
		t.Errorf("execute usage = %v, want sprite_ms 1500", usage)
	}
	if usage == nil || usage["sprite_ram_gb_ms"] != int64(768) {
		t.Errorf("execute usage = %v, want sprite_ram_gb_ms 768", usage)
	}

	reqs := ce.Reqs()
	if len(reqs) != 1 {
		t.Fatalf("exec calls = %d, want 1", len(reqs))
	}
	if reqs[0].Code != "print(1)" || reqs[0].Language != "python" {
		t.Errorf("exec request = %+v, want python print(1)", reqs[0])
	}
	if reqs[0].Timeout != 5e9 {
		t.Errorf("exec timeout = %v, want 5s", reqs[0].Timeout)
	}
}

func TestExecuteSubagentToolCodeDefaultsAndError(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	rt := &Runtime{}

	// Absent timeout maps to 0 (executor default).
	ce := &fakeCodeExecutor{res: sprites.ExecResult{Stdout: "x", CPUMs: 10}}
	_, _, isError, _ := rt.executeSubagentTool(ctx, nil, ce, ToolCall{
		Name: "execute", Arguments: `{"code":"x","language":"bash"}`,
	})
	if isError {
		t.Fatal("execute with valid args errored")
	}
	if reqs := ce.Reqs(); len(reqs) != 1 || reqs[0].Timeout != 0 {
		t.Errorf("exec request = %+v, want zero timeout default", reqs)
	}

	// Executor error maps to exec_failed, no usage.
	boom := errors.New("sprite exploded")
	ceErr := &fakeCodeExecutor{err: boom}
	content, kind, isError, usage := rt.executeSubagentTool(ctx, nil, ceErr, ToolCall{
		Name: "execute", Arguments: `{"code":"x","language":"python"}`,
	})
	if !isError {
		t.Fatal("execute with failing executor: want error")
	}
	if !strings.Contains(content, `"exec_failed"`) {
		t.Errorf("execute error = %q, want exec_failed code", content)
	}
	if !strings.Contains(content, "sprite exploded") {
		t.Errorf("execute error = %q, want the executor message", content)
	}
	if kind != ToolKindCode {
		t.Errorf("execute error kind = %q, want code", kind)
	}
	if usage != nil {
		t.Errorf("execute error usage = %v, want nil", usage)
	}
}

// TestChildKnowledgeToolEndToEnd drives a full run where the child uses the
// read tool against the runtime filesystem: the agent.tool.start carries the
// tool id/name/kind/args, agent.tool.complete carries the result and
// agent.done closes the child.
func TestChildKnowledgeToolEndToEnd(t *testing.T) {
	t.Parallel()

	team := testTeam(PermissionSet{"read": true}, member("researcher", PermissionSet{"read": true}))
	resolver := &fakeResolver{team: team, defaults: map[string]string{
		RoleOrchestrator: "orch-model",
		RoleSubagent:     "sub-model",
	}}
	mem := fakesystem.NewMemory("wsp_1")
	if err := mem.Preseed(map[string][]byte{"/MEMORY.md": []byte("memory content")}); err != nil {
		t.Fatalf("preseed: %v", err)
	}
	provider := newFakeProvider(
		[]providerHandler{
			respond("", delegateCall("call_1", "Leggi memoria", "Leggi la memoria", "researcher", "", false)),
			respond("Fatto."),
		},
		[]providerHandler{
			respond("", ToolCall{ID: "tc_1", Name: "read", Arguments: `{"path":"/MEMORY.md"}`}),
			respond("Ho letto la memoria."),
		},
	)
	rt := newTestRuntime(resolver, provider)
	rt.SetFilesystem(mem)
	buf := &EventBuffer{}

	completion, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("Vai")), buf)
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if completion.Status != StatusSucceeded {
		t.Fatalf("completion.Status = %q, want succeeded", completion.Status)
	}

	events := buf.Events()

	starts := eventsOfType(events, EventAgentToolStart)
	if len(starts) != 1 {
		t.Fatalf("agent.tool.start count = %d, want 1", len(starts))
	}
	start := starts[0]
	if start.Payload["tool_name"] != "read" {
		t.Errorf("agent.tool.start tool_name = %v, want read", start.Payload["tool_name"])
	}
	if start.Payload["kind"] != ToolKindKnowledge {
		t.Errorf("agent.tool.start kind = %v, want knowledge", start.Payload["kind"])
	}
	callID, _ := start.Payload["call_id"].(string)
	if !strings.HasPrefix(callID, "call_") {
		t.Errorf("agent.tool.start call_id = %q, want call_ prefix", callID)
	}
	args, ok := start.Payload["args"].(map[string]any)
	if !ok || args["path"] != "/MEMORY.md" {
		t.Errorf("agent.tool.start args = %v, want path /MEMORY.md", start.Payload["args"])
	}

	completes := eventsOfType(events, EventAgentToolComplete)
	if len(completes) != 1 {
		t.Fatalf("agent.tool.complete count = %d, want 1", len(completes))
	}
	complete := completes[0]
	if complete.Payload["call_id"] != callID {
		t.Errorf("agent.tool.complete call_id = %v, want %q (same as start)", complete.Payload["call_id"], callID)
	}
	if complete.Payload["is_error"] != false {
		t.Errorf("agent.tool.complete is_error = %v, want false", complete.Payload["is_error"])
	}
	result, _ := complete.Payload["result"].(string)
	if !strings.Contains(result, "memory content") {
		t.Errorf("agent.tool.complete result = %q, want it to contain memory content", result)
	}
	if _, hasUsage := complete.Payload["usage"]; hasUsage {
		t.Errorf("agent.tool.complete usage = %v, want absent for knowledge tools", complete.Payload["usage"])
	}

	done := eventsOfType(events, EventAgentDone)
	if len(done) != 1 {
		t.Fatalf("agent.done count = %d, want 1 (the child)", len(done))
	}
	if done[0].Payload["status"] != "completed" {
		t.Errorf("agent.done status = %v, want completed", done[0].Payload["status"])
	}

	// The child received the knowledge tools granted by its read
	// permission: the generic read plus the dedicated wiki/skills reads.
	childCalls := provider.ChildCalls()
	if len(childCalls) != 2 {
		t.Fatalf("child call count = %d, want 2 (tool turn + final)", len(childCalls))
	}
	childTools := childCalls[0].tools
	if len(childTools) != 4 {
		t.Fatalf("child tools = %+v, want [read wiki_read skill_read register_artifact]", childTools)
	}
	gotNames := make([]string, len(childTools))
	for i, tool := range childTools {
		gotNames[i] = tool.Name
	}
	if joined := strings.Join(gotNames, ", "); joined != "read, wiki_read, skill_read, register_artifact" {
		t.Errorf("child tools = [%s], want [read, wiki_read, skill_read, register_artifact]", joined)
	}
	toolMsgs := toolMessages(childCalls[1])
	if len(toolMsgs) != 1 || !strings.Contains(toolMsgs[0].Content, "memory content") {
		t.Errorf("child tool messages = %+v, want the memory content", toolMsgs)
	}
}
