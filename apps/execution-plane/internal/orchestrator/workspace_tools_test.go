package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/fakesystem"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
)

func workspaceCall(id, name string, args map[string]string) ToolCall {
	data, _ := json.Marshal(args)
	return ToolCall{ID: id, Name: name, Arguments: string(data)}
}

func TestOrchestratorMaintainsSkillsWithoutDelegation(t *testing.T) {
	memory := fakesystem.NewMemory("wsp_skills")
	if err := memory.Preseed(map[string][]byte{"/skills/shared": []byte("shadowed"), "/skills/other/SKILL.md": []byte("keep")}); err != nil {
		t.Fatal(err)
	}
	resolver := newProjectSkillsTestResolver()
	resolver.team = rootSkillTeam(nil)
	resolver.defaults = map[string]string{RoleOrchestrator: "orch-model"}
	resolver.setSkills(testProjectID, fakesystem.ProjectSkill{Name: "shared", Content: []byte("project")})
	file := "/skills/review/SKILL.md"
	original := "---\nname: review\ndescription: When a review is requested.\n---\n# Review\nCheck facts."
	updated := original + "\nVerify sources."
	var offered []string
	var results map[string]string
	provider := rootSkillProvider(&offered, &results, []ToolCall{
		workspaceCall("guide", skillReadToolName, map[string]string{"title": "create_skills"}),
		workspaceCall("create", "write", map[string]string{"path": file, "content": original}),
		workspaceCall("read", skillReadToolName, map[string]string{"title": "review"}),
		workspaceCall("update", "write", map[string]string{"path": file, "content": updated}),
		workspaceCall("verify", skillReadToolName, map[string]string{"title": "review"}),
		workspaceCall("outside", "write", map[string]string{"path": "/MEMORY.md", "content": "durable workspace fact"}),
		workspaceCall("readonly_delete", deleteWorkspaceFileToolName, map[string]string{"path": "/skills/shared"}),
		workspaceCall("readonly_write", "write", map[string]string{"path": "/skills/shared", "content": "no"}),
		workspaceCall("builtin", deleteWorkspaceFileToolName, map[string]string{"path": "/skills/create_skills"}),
		workspaceCall("directory", deleteWorkspaceFileToolName, map[string]string{"path": "/skills/other"}),
		workspaceCall("wiki", deleteWorkspaceFileToolName, map[string]string{"path": "/wiki/raw/unsafe.txt"}),
		workspaceCall("delete", deleteWorkspaceFileToolName, map[string]string{"path": file}),
		workspaceCall("missing", skillReadToolName, map[string]string{"title": "review"}),
	})
	runtime := NewRuntime(resolver, provider, subagent.Config{SubagentDepth: 1})
	completed := runRootSkillTurn(t, runtime, memory, "cht_skill_lifecycle", &EventBuffer{})
	for _, name := range []string{"read", "list", "stat", "write", deleteWorkspaceFileToolName, skillReadToolName} {
		if !slices.Contains(offered, name) {
			t.Errorf("missing default tool %s from %v", name, offered)
		}
	}
	if slices.Contains(offered, "skill_write") || slices.Contains(offered, "skill_list") {
		t.Fatalf("legacy tools leaked: %v", offered)
	}
	if len(provider.ChildCalls()) != 0 || completed.Usage.ToolCalls != 13 {
		t.Fatalf("calls: root %d child %d", completed.Usage.ToolCalls, len(provider.ChildCalls()))
	}
	if !strings.Contains(results["guide"], "Maintain workspace skills") || results["read"] != original || results["verify"] != updated {
		t.Fatalf("incorrect guide or readback: %#v", results)
	}
	for _, id := range []string{"create", "update", "outside", "delete"} {
		if results[id] != "" {
			t.Errorf("%s = %s", id, results[id])
		}
	}
	if !strings.Contains(results["readonly_write"], "Read-only file system") {
		t.Errorf("project write was not blocked: %q", results["readonly_write"])
	}
	for id, code := range map[string]string{"readonly_delete": "read_only", "builtin": "read_only", "directory": "not_a_directory", "wiki": "read_only", "missing": "not_found"} {
		if !strings.Contains(results[id], `"error":"`+code+`"`) {
			t.Errorf("%s = %s, expected %s", id, results[id], code)
		}
	}
	if _, err := memory.Read(context.Background(), file); !errors.Is(err, fakesystem.ErrNotFound) {
		t.Errorf("deleted file: %v", err)
	}
	for path, want := range map[string]string{"/skills/shared": "shadowed", "/skills/other/SKILL.md": "keep", "/MEMORY.md": "durable workspace fact"} {
		if b, err := memory.Read(context.Background(), path); err != nil || string(b) != want {
			t.Errorf("%s = %q, %v", path, b, err)
		}
	}
}

func TestOrchestratorSkillMutationOptOut(t *testing.T) {
	cases := []struct {
		name                                       string
		perms                                      PermissionSet
		offeredWrite, offeredDelete, allowOrdinary bool
	}{
		{"skill edits disabled", PermissionSet{"write_skills": false}, true, true, true},
		{"write disabled", PermissionSet{"write": false}, false, false, false},
		{"delete disabled", PermissionSet{"write_skills": false, "delete_file": false}, true, false, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var offered []string
			var results map[string]string
			fs := rootSkillMemory(t)
			provider := rootSkillProvider(&offered, &results, []ToolCall{
				workspaceCall("write", "write", map[string]string{"path": "/skills/workspace-only", "content": "bad"}),
				workspaceCall("delete", deleteWorkspaceFileToolName, map[string]string{"path": "/skills/workspace-only"}),
				workspaceCall("ordinary", "write", map[string]string{"path": "/MEMORY.md", "content": "ok"}),
			})
			runtime := NewRuntime(rootSkillResolver(rootSkillTeam(tc.perms)), provider, subagent.Config{SubagentDepth: 1})
			runRootSkillTurn(t, runtime, fs, "cht_optout", &EventBuffer{})
			if slices.Contains(offered, "write") != tc.offeredWrite || slices.Contains(offered, deleteWorkspaceFileToolName) != tc.offeredDelete ||
				!strings.Contains(results["write"], "permission_denied") || !strings.Contains(results["delete"], "permission_denied") ||
				(results["ordinary"] == "") != tc.allowOrdinary {
				t.Fatalf("offered %v, results %#v", offered, results)
			}
			if b, err := fs.Read(context.Background(), "/skills/workspace-only"); err != nil || string(b) != "workspace only content" {
				t.Fatalf("skill changed: %q, %v", b, err)
			}
		})
	}
}

func TestOrchestratorArtifactWritePreservesMutationEvent(t *testing.T) {
	producer := &mutationModelProducer{files: map[string]string{}, ids: map[string]string{}}
	fs := mutationModelRemote(t, producer)
	var offered []string
	var results map[string]string
	file := "/artifact/report.md"
	provider := rootSkillProvider(&offered, &results, []ToolCall{workspaceCall("write", "write", map[string]string{"path": file, "content": "report"})})
	rt := NewRuntime(rootSkillResolver(rootSkillTeam(nil)), provider, subagent.Config{SubagentDepth: 1})
	buffer := &EventBuffer{}
	runRootSkillTurn(t, rt, fs, "cht_root_artifact", buffer)
	if results["write"] != "" {
		t.Fatalf("artifact write = %q", results["write"])
	}
	if got := mutationEvents(buffer.Events()); len(got) != 1 {
		t.Fatalf("expected one artifact mutation, got %+v", got)
	}
	if data, err := fs.Read(context.Background(), file); err != nil || string(data) != "report" {
		t.Fatalf("artifact = %q, %v", data, err)
	}
}

func TestOrchestratorDeletesArtifactWithUnifiedTool(t *testing.T) {
	producer := &mutationModelProducer{files: map[string]string{}, ids: map[string]string{}}
	fs := mutationModelRemote(t, producer)
	file := "/artifact/report.md"
	var offered []string
	var results map[string]string
	provider := rootSkillProvider(&offered, &results, []ToolCall{
		workspaceCall("write", "write", map[string]string{"path": file, "content": "report"}),
		workspaceCall("delete", deleteWorkspaceFileToolName, map[string]string{"path": file}),
	})
	rt := NewRuntime(rootSkillResolver(rootSkillTeam(nil)), provider, subagent.Config{SubagentDepth: 1})
	buffer := &EventBuffer{}
	runRootSkillTurn(t, rt, fs, "cht_root_artifact_delete", buffer)
	if !slices.Contains(offered, deleteWorkspaceFileToolName) || slices.Contains(offered, deleteArtifactToolName) {
		t.Fatalf("unexpected root tools: %v", offered)
	}
	if results["write"] != "" || results["delete"] != "" {
		t.Fatalf("write/delete: %#v", results)
	}
	evs := mutationEvents(buffer.Events())
	if len(evs) != 2 || evs[0].Payload["operation"] != "created" || evs[1].Payload["operation"] != "deleted" || evs[0].Payload["artifact_id"] != evs[1].Payload["artifact_id"] {
		t.Fatalf("artifact event continuity: %+v", evs)
	}
	if _, err := fs.Read(context.Background(), file); !errors.Is(err, fakesystem.ErrNotFound) {
		t.Fatalf("file still present: %v", err)
	}
}
