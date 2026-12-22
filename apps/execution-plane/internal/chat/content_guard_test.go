package chat

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/fakesystem"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/vfsguard"
)

type guardSpy struct {
	calls       int
	projectID   string
	workspaceID string
	refuse      bool
}

func (s *guardSpy) Shared(ctx context.Context, projectID, workspaceID string, mutate func(context.Context) error) error {
	s.calls++
	s.projectID = projectID
	s.workspaceID = workspaceID
	if s.refuse {
		return vfsguard.ErrWorkspaceUnavailable
	}
	return mutate(ctx)
}

func TestWorkspaceFSRunsMutationsUnderContentGuard(t *testing.T) {
	t.Parallel()

	spy := &guardSpy{}
	mgr, _ := newTestManager(t, &fakeProvider{}, Config{FSCfg: fakesystem.Config{}, ContentGuard: spy})
	c := getTestChat(t, mgr)

	wrapped, ok := c.fs.(*vfsguard.Filesystem)
	if !ok {
		t.Fatalf("chat fs = %T, want *vfsguard.Filesystem when ContentGuard is configured", c.fs)
	}
	if err := wrapped.EnsureWorkspace(context.Background()); err != nil {
		t.Fatalf("EnsureWorkspace() error = %v", err)
	}
	if err := wrapped.Write(context.Background(), "/skills/note.md", []byte("content")); err != nil {
		t.Fatalf("Write() error = %v", err)
	}
	if err := fakesystem.RemoveWorkspaceFile(context.Background(), c.fs, "/skills/note.md"); err != nil {
		t.Fatalf("RemoveWorkspaceFile() error = %v", err)
	}
	if _, err := c.fs.Stat(context.Background(), "/skills/note.md"); !errors.Is(err, fakesystem.ErrNotFound) {
		t.Fatalf("deleted skill Stat() error = %v, want ErrNotFound", err)
	}
	if spy.calls != 4 {
		t.Fatalf("guard saw %d calls, want 4 (creation provisioning + ensure + write + remove)", spy.calls)
	}
	if spy.projectID != testProjectID || spy.workspaceID != testWSPID {
		t.Errorf("guard scope = (%q, %q), want the chat project and workspace", spy.projectID, spy.workspaceID)
	}
}

func TestWorkspaceFSRefusesLateWriteAfterContentGuardCleanup(t *testing.T) {
	t.Parallel()

	spy := &guardSpy{refuse: true}
	mgr, _ := newTestManager(t, &fakeProvider{}, Config{FSCfg: fakesystem.Config{}, ContentGuard: spy})
	c := getTestChat(t, mgr)

	if err := c.fs.Write(context.Background(), "/skills/late.md", []byte("resurrected")); !errors.Is(err, vfsguard.ErrWorkspaceUnavailable) {
		t.Fatalf("Write() error = %v, want ErrWorkspaceUnavailable", err)
	}
	if err := c.fs.EnsureWorkspace(context.Background()); !errors.Is(err, vfsguard.ErrWorkspaceUnavailable) {
		t.Fatalf("EnsureWorkspace() error = %v, want ErrWorkspaceUnavailable", err)
	}
	if spy.calls != 3 {
		t.Fatalf("guard saw %d calls, want 2", spy.calls)
	}
}

func TestWorkspaceFSWithoutContentGuardKeepsRawAdapter(t *testing.T) {
	t.Parallel()

	mgr, _ := newTestManager(t, &fakeProvider{}, Config{FSCfg: fakesystem.Config{APIURL: "http://vfs.invalid", HTTPTimeout: time.Second}})
	if _, ok := mgr.newWorkspaceFS(testProjectID, "ws_raw").(*fakesystem.Remote); !ok {
		t.Fatal("without ContentGuard the manager must keep the raw workspace adapter")
	}
}
