package vfsguard

import (
	"context"
	"errors"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/fakesystem"
)

type fakeLocker struct {
	calls         int
	projectID     string
	workspaceID   string
	err           error
	ran           int
	refusedWrites int
}

func (l *fakeLocker) Shared(ctx context.Context, projectID, workspaceID string, mutate func(context.Context) error) error {
	l.calls++
	l.projectID = projectID
	l.workspaceID = workspaceID
	if l.err != nil {
		return l.err
	}
	if err := mutate(ctx); err != nil {
		l.refusedWrites++
		return err
	}
	l.ran++
	return nil
}

func TestFilesystemWrapperGuardsOnlyContentMutations(t *testing.T) {
	t.Parallel()

	base := fakesystem.NewMemory(testWorkspaceID)
	locker := &fakeLocker{}
	fs := NewFilesystem(base, locker, testProjectID, testWorkspaceID)

	if err := fs.EnsureWorkspace(context.Background()); err != nil {
		t.Fatalf("EnsureWorkspace() error = %v", err)
	}
	if err := fs.Write(context.Background(), "/skills/note.md", []byte("content")); err != nil {
		t.Fatalf("Write() error = %v", err)
	}
	if locker.calls != 2 || locker.ran != 2 {
		t.Fatalf("locker saw %d calls and %d mutations, want 2 and 2", locker.calls, locker.ran)
	}
	if locker.projectID != testProjectID || locker.workspaceID != testWorkspaceID {
		t.Errorf("locker scope = (%q, %q), want the workspace and the authorized project", locker.projectID, locker.workspaceID)
	}

	if _, err := fs.Read(context.Background(), "/skills/note.md"); err != nil {
		t.Fatalf("Read() error = %v", err)
	}
	if _, err := fs.List(context.Background(), "/"); err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if _, err := fs.Stat(context.Background(), "/skills/note.md"); err != nil {
		t.Fatalf("Stat() error = %v", err)
	}
	if locker.calls != 2 {
		t.Errorf("locker saw %d calls after reads, want 2: reads must not take the lock", locker.calls)
	}
}

func TestFilesystemWrapperRefusesLateWriteAfterCleanup(t *testing.T) {
	t.Parallel()

	base := fakesystem.NewMemory(testWorkspaceID)
	locker := &fakeLocker{err: ErrWorkspaceUnavailable}
	fs := NewFilesystem(base, locker, testProjectID, testWorkspaceID)

	if err := fs.Write(context.Background(), "/skills/late.md", []byte("resurrected")); !errors.Is(err, ErrWorkspaceUnavailable) {
		t.Fatalf("Write() error = %v, want ErrWorkspaceUnavailable", err)
	}
	if err := fs.EnsureWorkspace(context.Background()); !errors.Is(err, ErrWorkspaceUnavailable) {
		t.Fatalf("EnsureWorkspace() error = %v, want ErrWorkspaceUnavailable", err)
	}
	if _, err := base.Read(context.Background(), "/skills/late.md"); !errors.Is(err, fakesystem.ErrNotFound) {
		t.Errorf("late write recreated content: Read() error = %v, want ErrNotFound", err)
	}
}

func TestFilesystemWrapperPassesThroughWithoutLocker(t *testing.T) {
	t.Parallel()

	base := fakesystem.NewMemory(testWorkspaceID)
	fs := NewFilesystem(base, nil, testProjectID, testWorkspaceID)

	if err := fs.Write(context.Background(), "/MEMORY.md", []byte("facts")); err != nil {
		t.Fatalf("Write() error = %v", err)
	}
	if data, err := base.Read(context.Background(), "/MEMORY.md"); err != nil || string(data) != "facts" {
		t.Fatalf("Read() = %q, %v; want the mutation to reach the base adapter", data, err)
	}
}

func TestFilesystemWrapperPropagatesMutationContext(t *testing.T) {
	t.Parallel()

	base := fakesystem.NewMemory(testWorkspaceID)
	locker := &fakeLocker{}
	fs := NewFilesystem(base, locker, testProjectID, testWorkspaceID)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := fs.Write(ctx, "/MEMORY.md", []byte("facts")); err != nil {
		t.Fatalf("Write() error = %v", err)
	}
	if locker.calls != 1 {
		t.Fatalf("locker saw %d calls, want 1", locker.calls)
	}
}
