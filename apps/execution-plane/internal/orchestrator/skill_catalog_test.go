package orchestrator

import (
	"context"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/fakesystem"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator/skills"
)

func TestSkillCatalogUsesMetadataWithoutInjectingBodies(t *testing.T) {
	ctx := context.Background()
	base := fakesystem.NewMemory("skills")
	projects := []fakesystem.ProjectSkill{
		{Name: "guide", Description: "Project guide", Content: []byte("---\ndescription: hidden alternate\n---\nproject body")},
		{Name: "fallback", Content: []byte("---\ndescription: Read about triage\n---\nother body")},
	}
	if err := base.Preseed(map[string][]byte{
		"/skills/guide/SKILL.md":        []byte("---\ndescription: hidden collision\n---\nworkspace body"),
		"/skills/memory":                []byte("---\ndescription: hidden built-in collision\n---"),
		"/skills/bundle/SKILL.md":       []byte("---\r\ndescription: >-\r\n  Verify releases\r\n  after building\r\n---\r\nfull workspace procedure"),
		"/skills/file.md":               []byte("plain content"),
		"/skills/malformed":             []byte("---\ndescription: [invalid\n---\nnot public"),
		"/skills/not-a-skill/notes.txt": []byte("not a skill body"),
	}); err != nil {
		t.Fatal(err)
	}
	fs, err := fakesystem.NewProjectSkillsFilesystem(base, projects)
	if err != nil {
		t.Fatal(err)
	}
	index := collectSkillCatalog(ctx, fs, projects)
	items := map[string]string{}
	for i, entry := range index {
		if i > 0 && index[i-1].Title >= entry.Title {
			t.Fatalf("catalog not sorted or contains duplicates: %+v", index)
		}
		items[entry.Title] = entry.Description
	}
	for name, want := range map[string]string{
		"guide":     "Project guide",
		"fallback":  "Read about triage",
		"bundle":    "Verify releases after building",
		"file.md":   "Workspace procedure.",
		"malformed": "Workspace procedure.",
	} {
		if got := items[name]; got != want {
			t.Errorf("%s: description = %q, want %q", name, got, want)
		}
	}
	prompt := skillCatalogPrompt(true, index)
	for _, fragment := range []string{"hidden", "project body", "workspace body", "full workspace procedure", "not-a-skill"} {
		if strings.Contains(prompt, fragment) {
			t.Errorf("initial prompt unexpectedly contains %q", fragment)
		}
	}
	if skillCatalogPrompt(false, index) != "" {
		t.Fatal("agent without read permission received the catalog")
	}
	rt := &Runtime{}
	output, _, failed, _ := rt.executeSubagentTool(ctx, fs, nil, ToolCall{
		Name: "skill_read", Arguments: `{"title":"bundle"}`,
	})
	if failed || !strings.Contains(output, "full workspace procedure") {
		t.Fatalf("failed to read bundled skill: %q", output)
	}
	output, _, failed, _ = rt.executeSubagentTool(ctx, fs, nil, ToolCall{
		Name: "skill_read", Arguments: `{"title":"bundle/SKILL.md"}`,
	})
	if !failed || !strings.Contains(output, "invalid_path") {
		t.Fatalf("skill_read should take a title, not a path: %q", output)
	}
}

func TestSkillCatalogBoundsDescriptionAndHandlesWorkspaceUnavailability(t *testing.T) {
	if got := compactSkillDescription(strings.Repeat("è", 300), "fallback"); utf8.RuneCountInString(got) != 240 || !strings.HasSuffix(got, "…") {
		t.Fatalf("description was not bounded safely: %q", got)
	}
	for _, body := range []string{"---\ndescription: " + strings.Repeat("x", 9000), "---\ndescription: open header"} {
		if description := skillDescription([]byte(body)); description != "" {
			t.Fatalf("unclosed or oversized frontmatter was accepted")
		}
	}
	fs := &countingFilesystem{base: fakesystem.NewMemory("skills"), listErr: errors.New("unavailable")}
	projects := []fakesystem.ProjectSkill{{Name: "project"}}
	if prompt := skillCatalogPrompt(true, collectSkillCatalog(context.Background(), fs, projects)); !strings.Contains(prompt, "Shared project procedure.") || !strings.Contains(prompt, "filesystem") {
		t.Fatalf("workspace failure hid non-workspace skills: %q", prompt)
	}
}

func TestGenericWritePreservesWorkspaceSkillPermissions(t *testing.T) {
	rt := &Runtime{}
	fs := fakesystem.NewMemory("skills")
	for _, p := range []string{"/skills", "/skills//filesystem/child", "/skills/restricted"} {
		output, _, failed, _ := rt.executeSubagentTool(context.Background(), fs, nil, ToolCall{
			Name: "write", Arguments: `{"path":"` + p + `","content":"unexpected"}`,
		})
		if !failed || (!strings.Contains(output, "permission_denied") && !strings.Contains(output, "read_only")) {
			t.Errorf("%s: generic write bypassed skills permission: %q", p, output)
		}
	}
	if len(fs.Snapshot()) != 0 {
		t.Fatal("rejected skill write mutated workspace")
	}
}

func TestAgentSkillWriteRequiresDescriptionButReadsLegacyBody(t *testing.T) {
	const target = "/skills/legacy"
	const legacy = "# Older skill"
	fs := fakesystem.NewMemory("skills")
	if err := fs.Preseed(map[string][]byte{target: []byte(legacy)}); err != nil {
		t.Fatal(err)
	}
	rt := &Runtime{}
	ctx := context.Background()
	read := workspaceCall("read", skillReadToolName, map[string]string{"title": "legacy"})
	result, _, failed, _ := rt.executeAgentTool(ctx, fs, nil, read, true)
	if failed || result != legacy {
		t.Fatalf("legacy read = %q, error %v", result, failed)
	}
	write := workspaceCall("write", "write", map[string]string{"path": target, "content": "# Edit without description"})
	result, _, failed, _ = rt.executeAgentTool(ctx, fs, nil, write, true)
	if !failed || !strings.Contains(result, "invalid_skill_description") {
		t.Fatalf("legacy edit without description = %q, error %v", result, failed)
	}
	result, _, failed, _ = rt.executeAgentTool(ctx, fs, nil, read, true)
	if failed || result != legacy {
		t.Fatalf("rejected write changed legacy content: %q, error %v", result, failed)
	}
	const updated = "\xef\xbb\xbf---\ndescription: |-\n  Read this\n  ---\n  and this.\n---\n# Updated"
	write = workspaceCall("correct", "write", map[string]string{"path": target, "content": updated})
	result, _, failed, _ = rt.executeAgentTool(ctx, fs, nil, write, true)
	if failed || result != "" {
		t.Fatalf("corrected skill write = %q, error %v", result, failed)
	}
	if description := collectSkillCatalog(ctx, fs, nil); !strings.Contains(skillCatalogPrompt(true, description), "Read this --- and this.") {
		t.Fatalf("accepted description missing from catalog: %+v", description)
	}
	for _, skill := range skills.List() {
		if !fakesystem.ValidSkillDescription(skill.Description) {
			t.Errorf("built-in %q lacks a valid description", skill.Name)
		}
	}
}
