package fakesystem

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type stubMutationFS struct {
	*Memory
}

func (s stubMutationFS) WriteWithReceipt(ctx context.Context, p string, data []byte) (MutationReceipt, bool, error) {
	if err := s.Write(ctx, p, data); err != nil {
		return MutationReceipt{}, false, err
	}
	return MutationReceipt{Kind: "created", Path: p, FileID: strings.Repeat("a", 64)}, true, nil
}

func (s stubMutationFS) DeleteFile(_ context.Context, p string) (MutationReceipt, error) {
	return MutationReceipt{Kind: "deleted", Path: p, FileID: strings.Repeat("a", 64)}, nil
}

func TestPolicyFSMutationForwardingAndDenial(t *testing.T) {
	ctx := context.Background()
	base := stubMutationFS{Memory: NewMemory("wsp_1")}
	allowed := NewPolicyFS(base, Actor{Role: RoleOrchestrator})
	created, present, err := allowed.WriteWithReceipt(ctx, "/artifact/a.txt", []byte("one"))
	if err != nil || !present || created.Kind != "created" {
		t.Fatalf("created = %+v present=%v err=%v", created, present, err)
	}
	deleted, err := allowed.DeleteFile(ctx, "/artifact/a.txt")
	if err != nil || deleted.Kind != "deleted" || deleted.FileID != created.FileID {
		t.Fatalf("deleted = %+v err=%v", deleted, err)
	}
	denied := NewPolicyFS(base, Actor{Role: "member"})
	if _, _, err := denied.WriteWithReceipt(ctx, "/skills/x.md", []byte("x")); !errors.Is(err, ErrPermissionDenied) {
		t.Fatalf("denied write err = %v", err)
	}
	if _, err := denied.DeleteFile(ctx, "/skills/x.md"); !errors.Is(err, ErrPermissionDenied) {
		t.Fatalf("denied delete err = %v", err)
	}
}

func TestProjectSkillsMutationForwardingAndProtected(t *testing.T) {
	ctx := context.Background()
	base := stubMutationFS{Memory: NewMemory("wsp_1")}
	fs, err := NewProjectSkillsFilesystem(base, []ProjectSkill{{Name: "fixed", Content: []byte("skill"), UpdatedAt: time.Now()}})
	if err != nil {
		t.Fatal(err)
	}
	created, present, err := fs.WriteWithReceipt(ctx, "/artifact/a.txt", []byte("one"))
	if err != nil || !present || created.Kind != "created" {
		t.Fatalf("created = %+v present=%v err=%v", created, present, err)
	}
	if _, _, err := fs.WriteWithReceipt(ctx, "/skills/fixed", []byte("no")); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("protected write err = %v", err)
	}
	if _, err := fs.DeleteFile(ctx, "/skills/fixed"); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("protected delete err = %v", err)
	}
	deleted, err := fs.DeleteFile(ctx, "/artifact/a.txt")
	if err != nil || deleted.Kind != "deleted" || deleted.FileID != created.FileID {
		t.Fatalf("deleted = %+v err=%v", deleted, err)
	}
	empty, err := NewProjectSkillsFilesystem(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := empty.WriteWithReceipt(ctx, "/artifact/a.txt", []byte("x")); !errors.Is(err, ErrNotFound) {
		t.Fatalf("nil base write err = %v", err)
	}
	if _, err := empty.DeleteFile(ctx, "/artifact/a.txt"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("nil base delete err = %v", err)
	}
}

func TestLegacyIsolationMutationForwardingAndManaged(t *testing.T) {
	ctx := context.Background()
	base := stubMutationFS{Memory: NewMemory("wsp_1")}
	fs := NewLegacyIsolation(base)
	created, present, err := fs.(MutationFilesystem).WriteWithReceipt(ctx, "/artifact/a.txt", []byte("one"))
	if err != nil || !present || created.Kind != "created" {
		t.Fatalf("created = %+v present=%v err=%v", created, present, err)
	}
	if _, _, err := fs.(MutationFilesystem).WriteWithReceipt(ctx, "/wiki/artifacts/a.md", []byte("x")); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("managed write err = %v", err)
	}
	if _, err := fs.(MutationFilesystem).DeleteFile(ctx, "/wiki/artifacts/a.md"); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("managed delete err = %v", err)
	}
	deleted, err := fs.(MutationFilesystem).DeleteFile(ctx, "/artifact/a.txt")
	if err != nil || deleted.Kind != "deleted" || deleted.FileID != created.FileID {
		t.Fatalf("deleted = %+v err=%v", deleted, err)
	}
}

type plainMutationBase struct {
	Filesystem
}

func TestWrapperMutationPlainBaseFallback(t *testing.T) {
	ctx := context.Background()
	plain := func() Filesystem { return plainMutationBase{Filesystem: NewMemory("wsp_1")} }
	policy := NewPolicyFS(plain(), Actor{Role: RoleOrchestrator})
	if receipt, present, err := policy.WriteWithReceipt(ctx, "/artifact/a.txt", []byte("x")); err != nil || present || receipt.Kind != "" {
		t.Fatalf("policy plain write = %+v present=%v err=%v", receipt, present, err)
	}
	if _, err := policy.DeleteFile(ctx, "/artifact/a.txt"); !errors.Is(err, ErrMutationUnsupported) {
		t.Fatalf("policy plain delete err = %v", err)
	}
	skills, err := NewProjectSkillsFilesystem(plain(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if receipt, present, err := skills.WriteWithReceipt(ctx, "/artifact/a.txt", []byte("x")); err != nil || present || receipt.Kind != "" {
		t.Fatalf("skills plain write = %+v present=%v err=%v", receipt, present, err)
	}
	if _, err := skills.DeleteFile(ctx, "/artifact/a.txt"); !errors.Is(err, ErrMutationUnsupported) {
		t.Fatalf("skills plain delete err = %v", err)
	}
	legacy := NewLegacyIsolation(plain())
	if receipt, present, err := legacy.(MutationFilesystem).WriteWithReceipt(ctx, "/artifact/a.txt", []byte("x")); err != nil || present || receipt.Kind != "" {
		t.Fatalf("legacy plain write = %+v present=%v err=%v", receipt, present, err)
	}
	if _, err := legacy.(MutationFilesystem).DeleteFile(ctx, "/artifact/a.txt"); !errors.Is(err, ErrMutationUnsupported) {
		t.Fatalf("legacy plain delete err = %v", err)
	}
	legacyBad := NewLegacyIsolation(plain())
	if _, _, err := legacyBad.(MutationFilesystem).WriteWithReceipt(ctx, "relative.txt", []byte("x")); !errors.Is(err, ErrInvalidPath) {
		t.Fatalf("legacy invalid write err = %v", err)
	}
	if _, err := legacyBad.(MutationFilesystem).DeleteFile(ctx, "relative.txt"); !errors.Is(err, ErrInvalidPath) {
		t.Fatalf("legacy invalid delete err = %v", err)
	}
}
