package fakesystem

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestProjectSkillsFilesystemReadsVirtualFiles(t *testing.T) {
	updated := time.Date(2026, 10, 27, 9, 0, 0, 0, time.UTC)
	filesystem, err := NewProjectSkillsFilesystem(nil, []ProjectSkill{{Name: "project-guide", Content: []byte("project content"), UpdatedAt: updated}})
	if err != nil {
		t.Fatal(err)
	}

	content, err := filesystem.Read(context.Background(), "/skills//project-guide/")
	if err != nil || string(content) != "project content" {
		t.Fatalf("Read() = %q, %v", content, err)
	}
	content[0] = 'X'
	content, err = filesystem.Read(context.Background(), "/skills/project-guide")
	if err != nil || string(content) != "project content" {
		t.Fatalf("Read() after caller mutation = %q, %v", content, err)
	}
	if _, err = filesystem.Read(context.Background(), "/skills/project-guide/child"); !errors.Is(err, ErrNotADirectory) {
		t.Errorf("Read(descendant) error = %v, want ErrNotADirectory", err)
	}
	if _, err = filesystem.Read(context.Background(), SkillsDir); !errors.Is(err, ErrNotADirectory) {
		t.Errorf("Read(skills directory) error = %v, want ErrNotADirectory", err)
	}
	if _, err = filesystem.Read(context.Background(), "/"); !errors.Is(err, ErrNotADirectory) {
		t.Errorf("Read(root) error = %v, want ErrNotADirectory", err)
	}
	if _, err = filesystem.Read(context.Background(), "/skills/../project-guide"); !errors.Is(err, ErrInvalidPath) {
		t.Errorf("Read(traversal) error = %v, want ErrInvalidPath", err)
	}
}

func TestProjectSkillsFilesystemListsMergedSkills(t *testing.T) {
	base := NewMemory("workspace")
	if err := base.Preseed(map[string][]byte{
		"/skills/shared":            []byte("workspace version"),
		"/skills/workspace-only":    []byte("workspace skill"),
		"/skills/project-dir/child": []byte("workspace child"),
	}); err != nil {
		t.Fatal(err)
	}
	filesystem, err := NewProjectSkillsFilesystem(base, []ProjectSkill{
		{Name: "shared", Content: []byte("project version")},
		{Name: "project-dir", Content: []byte("project file")},
		{Name: "project-only", Content: []byte("project skill")},
	})
	if err != nil {
		t.Fatal(err)
	}

	entries, err := filesystem.List(context.Background(), "/skills//")
	if err != nil {
		t.Fatal(err)
	}
	got := make([]string, len(entries))
	for i, entry := range entries {
		got[i] = entry.Name
	}
	want := []string{"project-dir", "project-only", "shared", "workspace-only"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("List(/skills) = %v, want %v", got, want)
	}
	for _, entry := range entries {
		if entry.Name == "shared" && (entry.IsDir || entry.Size != int64(len("project version"))) {
			t.Errorf("collision entry = %+v, want project file metadata", entry)
		}
		if entry.Name == "project-dir" && entry.IsDir {
			t.Errorf("project file did not override workspace directory: %+v", entry)
		}
	}
	if _, err = filesystem.List(context.Background(), "/skills/project-dir"); !errors.Is(err, ErrNotADirectory) {
		t.Errorf("List(project file) error = %v, want ErrNotADirectory", err)
	}
	if _, err = filesystem.List(context.Background(), "/skills/project-dir/child"); !errors.Is(err, ErrNotADirectory) {
		t.Errorf("List(project descendant) error = %v, want ErrNotADirectory", err)
	}
	rootEntries, err := filesystem.List(context.Background(), "/")
	if err != nil {
		t.Fatal(err)
	}
	if len(rootEntries) != 1 || rootEntries[0] != (Entry{Name: "skills", IsDir: true}) {
		t.Errorf("List(/) = %+v, want virtual skills directory", rootEntries)
	}
}

func TestProjectSkillsFilesystemProjectTreeOverridesWorkspaceFile(t *testing.T) {
	base := NewMemory("workspace")
	if err := base.Write(context.Background(), SkillsDir, []byte("workspace file")); err != nil {
		t.Fatal(err)
	}
	filesystem, err := NewProjectSkillsFilesystem(base, []ProjectSkill{{Name: "guide", Content: []byte("project file")}})
	if err != nil {
		t.Fatal(err)
	}
	entries, err := filesystem.List(context.Background(), SkillsDir)
	if err != nil || len(entries) != 1 || entries[0].Name != "guide" {
		t.Errorf("List(skills directory) = %+v, %v, want project directory", entries, err)
	}
	info, err := filesystem.Stat(context.Background(), SkillsDir)
	if err != nil || !info.IsDir || info.Size != 0 {
		t.Errorf("Stat(skills directory) = %+v, %v, want virtual directory", info, err)
	}
}

func TestProjectSkillsFilesystemProtectsFixedTreeWrites(t *testing.T) {
	base := NewMemory("workspace")
	if err := base.Preseed(map[string][]byte{"/skills/workspace-only": []byte("before")}); err != nil {
		t.Fatal(err)
	}
	filesystem, err := NewProjectSkillsFilesystem(base, []ProjectSkill{{Name: "fixed", Content: []byte("immutable")}})
	if err != nil {
		t.Fatal(err)
	}

	for _, path := range []string{
		"/",
		"/skills",
		"/skills/fixed",
		"/skills//fixed/",
		"/skills/fixed/child",
		"/skills/fixed//child",
	} {
		if err := filesystem.Write(context.Background(), path, []byte("overwrite")); !errors.Is(err, ErrReadOnly) {
			t.Errorf("Write(%q) error = %v, want ErrReadOnly", path, err)
		}
	}
	if err := filesystem.Write(context.Background(), "/skills/workspace-only", []byte("updated")); err != nil {
		t.Fatalf("Write(workspace skill) error = %v", err)
	}
	content, err := filesystem.Read(context.Background(), "/skills/workspace-only")
	if err != nil || string(content) != "updated" {
		t.Errorf("workspace skill after write = %q, %v", content, err)
	}
	content, err = filesystem.Read(context.Background(), "/skills/fixed")
	if err != nil || string(content) != "immutable" {
		t.Errorf("project skill after rejected writes = %q, %v", content, err)
	}
	if err = filesystem.Write(context.Background(), "/skills/../fixed", []byte("bad")); !errors.Is(err, ErrInvalidPath) {
		t.Errorf("Write(traversal alias) error = %v, want ErrInvalidPath", err)
	}
}

type projectSkillsEnsureFilesystem struct {
	Filesystem
	calls int
}

func (f *projectSkillsEnsureFilesystem) EnsureWorkspace(context.Context) error {
	f.calls++
	return nil
}

func TestProjectSkillsFilesystemStatAndEnsureWorkspace(t *testing.T) {
	updated := time.Date(2026, 10, 27, 9, 0, 0, 0, time.UTC)
	filesystem, err := NewProjectSkillsFilesystem(nil, []ProjectSkill{{Name: "guide", Content: []byte("abc"), UpdatedAt: updated}})
	if err != nil {
		t.Fatal(err)
	}

	info, err := filesystem.Stat(context.Background(), "/skills/guide")
	if err != nil || info.Path != "/skills/guide" || info.Size != 3 || info.IsDir || !info.ModifiedAt.Equal(updated) {
		t.Errorf("Stat(project skill) = %+v, %v", info, err)
	}
	directory, err := filesystem.Stat(context.Background(), "/skills")
	if err != nil || directory.Path != "/skills" || !directory.IsDir || !directory.ModifiedAt.Equal(updated) {
		t.Errorf("Stat(skills directory) = %+v, %v", directory, err)
	}
	if err := filesystem.EnsureWorkspace(context.Background()); err != nil {
		t.Errorf("EnsureWorkspace(nil base) error = %v", err)
	}

	base := &projectSkillsEnsureFilesystem{Filesystem: NewMemory("workspace")}
	wrapped, err := NewProjectSkillsFilesystem(base, []ProjectSkill{{Name: "guide", Content: []byte("abc")}})
	if err != nil {
		t.Fatal(err)
	}
	if err := wrapped.EnsureWorkspace(context.Background()); err != nil {
		t.Errorf("EnsureWorkspace(base) error = %v", err)
	}
	if err := base.Write(context.Background(), "/skills/workspace", []byte("workspace content")); err != nil {
		t.Fatal(err)
	}
	workspaceInfo, err := wrapped.Stat(context.Background(), "/skills/workspace")
	if err != nil || workspaceInfo.IsDir || workspaceInfo.Size != int64(len("workspace content")) {
		t.Errorf("Stat(workspace skill) = %+v, %v", workspaceInfo, err)
	}
	if base.calls != 1 {
		t.Errorf("base EnsureWorkspace calls = %d, want 1", base.calls)
	}
}

func TestProjectSkillsFilesystemValidatesNamesAndCopiesInput(t *testing.T) {
	for _, name := range []string{"", "Upper", "1leading", "with.dot", "with/slash", strings.Repeat("a", 65), "naïve"} {
		t.Run(name, func(t *testing.T) {
			if _, err := NewProjectSkillsFilesystem(nil, []ProjectSkill{{Name: name}}); !errors.Is(err, ErrInvalidProjectSkill) {
				t.Errorf("NewProjectSkillsFilesystem(%q) error = %v, want ErrInvalidProjectSkill", name, err)
			}
		})
	}
	for _, name := range []string{"filesystem", "read_wiki", "read_skills", "memory", "execute", "server_tools", "write_wiki", "create_skills"} {
		if _, err := NewProjectSkillsFilesystem(nil, []ProjectSkill{{Name: name}}); !errors.Is(err, ErrInvalidProjectSkill) {
			t.Errorf("NewProjectSkillsFilesystem(reserved %q) error = %v, want ErrInvalidProjectSkill", name, err)
		}
	}
	if _, err := NewProjectSkillsFilesystem(nil, []ProjectSkill{{Name: "duplicate"}, {Name: "duplicate"}}); !errors.Is(err, ErrInvalidProjectSkill) {
		t.Errorf("NewProjectSkillsFilesystem(duplicate) error = %v, want ErrInvalidProjectSkill", err)
	}

	input := []byte("original")
	filesystem, err := NewProjectSkillsFilesystem(nil, []ProjectSkill{{Name: "valid-1_name", Content: input}})
	if err != nil {
		t.Fatal(err)
	}
	input[0] = 'X'
	content, err := filesystem.Read(context.Background(), "/skills/valid-1_name")
	if err != nil || string(content) != "original" {
		t.Errorf("Read() after input mutation = %q, %v", content, err)
	}
	if !filesystem.IsProjectSkill("valid-1_name") || filesystem.IsProjectSkill("changed") {
		t.Error("IsProjectSkill() returned an unexpected result")
	}
}

func TestProjectSkillsFilesystemNilBaseReportsMissingWorkspaceFiles(t *testing.T) {
	filesystem, err := NewProjectSkillsFilesystem(nil, []ProjectSkill{{Name: "project", Content: []byte("content")}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := filesystem.Read(context.Background(), "/wiki/missing"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Read(non-project path) error = %v, want ErrNotFound", err)
	}
	if _, err := filesystem.List(context.Background(), "/wiki"); !errors.Is(err, ErrNotFound) {
		t.Errorf("List(non-project path) error = %v, want ErrNotFound", err)
	}
	if err := filesystem.Write(context.Background(), "/wiki/file", []byte("content")); !errors.Is(err, ErrNotFound) {
		t.Errorf("Write(non-project path) error = %v, want ErrNotFound", err)
	}
	if _, err := filesystem.Stat(context.Background(), "/wiki/missing"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Stat(non-project path) error = %v, want ErrNotFound", err)
	}
}
