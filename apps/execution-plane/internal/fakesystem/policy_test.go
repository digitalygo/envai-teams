package fakesystem

import (
	"errors"
	"reflect"
	"testing"
)

func TestKnowledgePolicyAuthorizeWrite(t *testing.T) {
	member := Actor{Role: "researcher"}
	curator := Actor{Role: "researcher", CanWriteKnowledge: true}
	updater := Actor{Role: RoleWikiUpdater}
	orchestrator := Actor{Role: RoleOrchestrator}

	tests := []struct {
		name  string
		actor Actor
		path  string
		want  error
	}{
		// /skills/**
		{"skills denied for member", member, SkillsDir + "/code-review/SKILL.md", ErrPermissionDenied},
		{"skills denied at root", member, SkillsDir, ErrPermissionDenied},
		{"skills allowed for curator", curator, SkillsDir + "/code-review/SKILL.md", nil},
		{"skills allowed at root", curator, SkillsDir, nil},
		// /wiki/**
		{"wiki denied for member", member, WikiDir + "/notes.md", ErrPermissionDenied},
		{"wiki denied for curator without wiki role", curator, WikiDir + "/notes.md", ErrPermissionDenied},
		{"wiki allowed for updater", updater, WikiDir + "/notes.md", nil},
		{"wiki index allowed for updater", updater, WikiDir + "/index.md", nil},
		{"wiki log allowed for updater", updater, WikiDir + "/log.md", nil},
		{"wiki summary allowed for orchestrator", orchestrator, WikiDir + "/summaries/2026-01.md", nil},
		{"wiki notes allowed for orchestrator", orchestrator, WikiDir + "/notes.md", nil},
		{"wiki index denied for orchestrator", orchestrator, WikiDir + "/index.md", ErrPermissionDenied},
		{"wiki index bare denied for orchestrator", orchestrator, WikiDir + "/index", ErrPermissionDenied},
		{"wiki log denied for orchestrator", orchestrator, WikiDir + "/log.md", ErrPermissionDenied},
		{"wiki log dir denied for orchestrator", orchestrator, WikiDir + "/log/2026.md", ErrPermissionDenied},
		{"wiki index prefix denied for orchestrator", orchestrator, WikiDir + "/indexical.md", ErrPermissionDenied},
		// /MEMORY.md
		{"memory allowed for member", member, MemoryPath, nil},
		{"memory allowed for curator", curator, MemoryPath, nil},
		{"memory allowed for updater", updater, MemoryPath, nil},
		{"memory allowed for orchestrator", orchestrator, MemoryPath, nil},
		{"memory allowed for empty role", Actor{}, MemoryPath, nil},
		// outside the canonical layout (fail closed)
		{"unknown path denied", member, "/scratch.md", ErrPermissionDenied},
		{"root denied", member, "/", ErrPermissionDenied},
		// invalid paths short-circuit before authorization
		{"invalid path", member, "../etc/passwd", ErrInvalidPath},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := &KnowledgePolicy{}
			got := p.AuthorizeWrite(tt.actor, tt.path)
			if !errors.Is(got, tt.want) {
				t.Errorf("AuthorizeWrite(%+v, %q) = %v, want %v", tt.actor, tt.path, got, tt.want)
			}
		})
	}
}

func TestKnowledgePolicyAllowsArtifactsForEveryActor(t *testing.T) {
	p := &KnowledgePolicy{}
	actors := []struct {
		name  string
		actor Actor
	}{
		{"member", Actor{Role: "researcher"}},
		{"curator", Actor{Role: "researcher", CanWriteKnowledge: true}},
		{"wiki updater", Actor{Role: RoleWikiUpdater}},
		{"orchestrator", Actor{Role: RoleOrchestrator}},
		{"empty role", Actor{}},
	}
	for _, tt := range actors {
		t.Run(tt.name, func(t *testing.T) {
			for _, artifactPath := range []string{ArtifactDir, ArtifactDir + "/foo.bin"} {
				if err := p.AuthorizeWrite(tt.actor, artifactPath); err != nil {
					t.Errorf("AuthorizeWrite(%+v, %q) = %v, want nil", tt.actor, artifactPath, err)
				}
			}
		})
	}
}

func TestKnowledgePolicyCustomReservedPrefixes(t *testing.T) {
	p := &KnowledgePolicy{ReservedWikiPrefixes: []string{WikiDir + "/private"}}
	orchestrator := Actor{Role: RoleOrchestrator}
	if err := p.AuthorizeWrite(orchestrator, WikiDir+"/notes.md"); err != nil {
		t.Fatalf("notes write should be allowed: %v", err)
	}
	if err := p.AuthorizeWrite(orchestrator, WikiDir+"/private/x.md"); !errors.Is(err, ErrPermissionDenied) {
		t.Fatalf("custom reserved write: got %v, want ErrPermissionDenied", err)
	}
}

func TestPolicyFSWriteGuard(t *testing.T) {
	mem := NewMemory("ws-1")
	wrapped := NewPolicyFS(mem, Actor{Role: "researcher"})

	if err := wrapped.Write(testCtx, SkillsDir+"/x.md", []byte("x")); !errors.Is(err, ErrPermissionDenied) {
		t.Fatalf("skills write: got %v, want ErrPermissionDenied", err)
	}
	if _, err := mem.Read(testCtx, SkillsDir+"/x.md"); !errors.Is(err, ErrNotFound) {
		t.Fatal("denied write leaked into the underlying filesystem")
	}
	if err := wrapped.Write(testCtx, MemoryPath, []byte("m")); err != nil {
		t.Fatalf("MEMORY.md write should be allowed: %v", err)
	}
	got, err := mem.Read(testCtx, MemoryPath)
	if err != nil || string(got) != "m" {
		t.Fatalf("MEMORY.md after PolicyFS write: %q, %v", got, err)
	}

	binary := []byte{0xff, 0x00, 0x89}
	if err := wrapped.WriteBinary(testCtx, ArtifactDir+"/x.bin", binary); err != nil {
		t.Fatalf("artifact binary write should be allowed: %v", err)
	}
	got, err = mem.Read(testCtx, ArtifactDir+"/x.bin")
	if err != nil || !reflect.DeepEqual(got, binary) {
		t.Fatalf("artifact after PolicyFS binary write: %#v, %v", got, err)
	}
	if err := wrapped.WriteBinary(testCtx, WikiDir+"/x.bin", binary); !errors.Is(err, ErrPermissionDenied) {
		t.Fatalf("wiki binary write: got %v, want ErrPermissionDenied", err)
	}
	if _, err := mem.Read(testCtx, WikiDir+"/x.bin"); !errors.Is(err, ErrNotFound) {
		t.Fatal("denied binary write leaked into the underlying filesystem")
	}
}

func TestPolicyFSOrchestratorSummaries(t *testing.T) {
	mem := NewMemory("ws-1")
	wrapped := NewPolicyFS(mem, Actor{Role: RoleOrchestrator})
	if err := wrapped.Write(testCtx, WikiDir+"/summaries/x.md", []byte("s")); err != nil {
		t.Fatalf("summary write: %v", err)
	}
	if err := wrapped.Write(testCtx, WikiDir+"/index.md", []byte("i")); !errors.Is(err, ErrPermissionDenied) {
		t.Fatalf("index write: got %v, want ErrPermissionDenied", err)
	}
	if _, err := mem.Read(testCtx, WikiDir+"/index.md"); !errors.Is(err, ErrNotFound) {
		t.Fatal("denied index write leaked into the underlying filesystem")
	}
}

func TestPolicyFSReadPassThrough(t *testing.T) {
	mem := NewMemory("ws-1")
	if err := mem.Write(testCtx, WikiDir+"/a.md", []byte("a")); err != nil {
		t.Fatal(err)
	}
	wrapped := NewPolicyFS(mem, Actor{Role: "researcher"})
	got, err := wrapped.Read(testCtx, WikiDir+"/a.md")
	if err != nil || string(got) != "a" {
		t.Fatalf("Read: %q, %v", got, err)
	}
	entries, err := wrapped.List(testCtx, WikiDir)
	if err != nil || len(entries) != 1 || entries[0].Name != "a.md" {
		t.Fatalf("List: %+v, %v", entries, err)
	}
	info, err := wrapped.Stat(testCtx, WikiDir+"/a.md")
	if err != nil || info.Size != 1 {
		t.Fatalf("Stat: %+v, %v", info, err)
	}
}
