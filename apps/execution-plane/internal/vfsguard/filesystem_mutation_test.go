package vfsguard

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/fakesystem"
)

type stubMutationFS struct {
	*fakesystem.Memory
}

func (s stubMutationFS) WriteWithReceipt(ctx context.Context, p string, data []byte) (fakesystem.MutationReceipt, bool, error) {
	if err := s.Write(ctx, p, data); err != nil {
		return fakesystem.MutationReceipt{}, false, err
	}
	return fakesystem.MutationReceipt{Kind: "created", Path: p, FileID: strings.Repeat("a", 64)}, true, nil
}

func (s stubMutationFS) DeleteFile(_ context.Context, p string) (fakesystem.MutationReceipt, error) {
	return fakesystem.MutationReceipt{Kind: "deleted", Path: p, FileID: strings.Repeat("a", 64)}, nil
}

func TestFilesystemWrapperMutationThroughGuard(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	base := stubMutationFS{Memory: fakesystem.NewMemory(testWorkspaceID)}
	locker := &fakeLocker{}
	fs := NewFilesystem(base, locker, testProjectID, testWorkspaceID)
	created, present, err := fs.WriteWithReceipt(ctx, "/artifact/a.txt", []byte("one"))
	if err != nil || !present || created.Kind != "created" {
		t.Fatalf("created = %+v present=%v err=%v", created, present, err)
	}
	deleted, err := fs.DeleteFile(ctx, "/artifact/a.txt")
	if err != nil || deleted.Kind != "deleted" || deleted.FileID != created.FileID {
		t.Fatalf("deleted = %+v err=%v", deleted, err)
	}
	if locker.calls != 2 || locker.ran != 2 {
		t.Fatalf("locker calls=%d ran=%d, want 2 and 2", locker.calls, locker.ran)
	}
}

func TestFilesystemWrapperMutationGuardFailure(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	base := stubMutationFS{Memory: fakesystem.NewMemory(testWorkspaceID)}
	locker := &fakeLocker{err: ErrWorkspaceUnavailable}
	fs := NewFilesystem(base, locker, testProjectID, testWorkspaceID)
	if _, _, err := fs.WriteWithReceipt(ctx, "/artifact/a.txt", []byte("one")); !errors.Is(err, ErrWorkspaceUnavailable) {
		t.Fatalf("write err = %v, want workspace unavailable", err)
	}
	if _, err := fs.DeleteFile(ctx, "/artifact/a.txt"); !errors.Is(err, ErrWorkspaceUnavailable) {
		t.Fatalf("delete err = %v, want workspace unavailable", err)
	}
	if _, err := base.Read(ctx, "/artifact/a.txt"); !errors.Is(err, fakesystem.ErrNotFound) {
		t.Fatalf("guard failure mutated base: %v", err)
	}
}

type plainFilesystem struct {
	fakesystem.Filesystem
}

func TestFilesystemWrapperMutationUnsupportedBase(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	base := plainFilesystem{Filesystem: fakesystem.NewMemory(testWorkspaceID)}
	fs := NewFilesystem(base, &fakeLocker{}, testProjectID, testWorkspaceID)
	receipt, present, err := fs.WriteWithReceipt(ctx, "/artifact/a.txt", []byte("one"))
	if err != nil || present || receipt.Kind != "" {
		t.Fatalf("plain write = %+v present=%v err=%v", receipt, present, err)
	}
	if _, err := fs.DeleteFile(ctx, "/artifact/a.txt"); !errors.Is(err, fakesystem.ErrMutationUnsupported) {
		t.Fatalf("plain delete err = %v, want unsupported", err)
	}
	if err := fakesystem.RemoveWorkspaceFile(ctx, fs, "/skills/a.md"); !errors.Is(err, fakesystem.ErrMutationUnsupported) {
		t.Fatalf("plain workspace file removal err = %v, want unsupported", err)
	}
}

func TestFilesystemWrapperWorkspaceFileRemovalGuardFailure(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	const skill = "/skills/example/SKILL.md"
	base := fakesystem.NewMemory(testWorkspaceID)
	if err := base.Write(ctx, skill, []byte("keep")); err != nil {
		t.Fatal(err)
	}
	locker := &fakeLocker{err: ErrWorkspaceUnavailable}
	fs := NewFilesystem(base, locker, testProjectID, testWorkspaceID)
	if err := fakesystem.RemoveWorkspaceFile(ctx, fs, skill); !errors.Is(err, ErrWorkspaceUnavailable) {
		t.Fatalf("workspace file removal err = %v, want workspace unavailable", err)
	}
	if data, err := base.Read(ctx, skill); err != nil || string(data) != "keep" {
		t.Fatalf("guard failure changed skill: Read() = %q, %v", data, err)
	}
	if locker.calls != 1 || locker.ran != 0 || locker.projectID != testProjectID || locker.workspaceID != testWorkspaceID {
		t.Fatalf("unexpected guard state: %+v", locker)
	}
}
