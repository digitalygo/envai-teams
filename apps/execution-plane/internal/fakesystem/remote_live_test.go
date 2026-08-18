// Live integration tests against the real fake-filesystem-for-agents api
// (vfs-api). Skipped by default; enable with ENVAI_VFS_TEST=1 and point
// FAKESYSTEM_API_URL at the running service (for example
// http://127.0.0.1:8080 or http://host.docker.internal:8080). Every test
// works under a unique /workspaces/envai-live-* prefix and removes the
// whole prefix in t.Cleanup with the VFS rm command (POST
// /v1/filesystem/commands/rm, {"path": ..., "recursive": true}), so no
// state leaks between runs or into real workspaces.
package fakesystem

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// vfsLiveRemote returns a Remote bound to a unique test workspace on the
// real fake-filesystem-for-agents api, skipping the test unless
// ENVAI_VFS_TEST=1. The workspace id is unique per run
// (envai-live-<unix nano>) so the test never collides with real data. The
// workspace state root is bootstrapped like workspace provisioning does,
// and the whole /workspaces/{id} prefix is removed in t.Cleanup.
func vfsLiveRemote(t *testing.T) *Remote {
	t.Helper()
	if os.Getenv("ENVAI_VFS_TEST") != "1" {
		t.Skip("ENVAI_VFS_TEST not set")
	}
	apiURL := os.Getenv("FAKESYSTEM_API_URL")
	if apiURL == "" {
		t.Fatal("FAKESYSTEM_API_URL required")
	}
	ws := fmt.Sprintf("envai-live-%d", time.Now().UnixNano())
	r := NewRemote(ws, Config{APIURL: apiURL, HTTPTimeout: 10 * time.Second})
	t.Cleanup(func() { removeVFSWorkspace(t, r) })

	// The fake-filesystem api creates neither /workspaces nor the
	// workspace state root implicitly: write_file fails with "No such
	// file or directory" until the root exists. Provisioned workspaces
	// have their state root created before the gateway runs (Remote
	// deliberately skips it in mkdirAll), so mirror that bootstrap here.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := r.doCommand(ctx, commandMkdir, vfsMkdirRequest{
		Path:    "/workspaces/" + ws,
		Parents: true,
	}); err != nil {
		t.Fatalf("bootstrap workspace root: %v", err)
	}
	return r
}

// removeVFSWorkspace deletes the whole /workspaces/{id} prefix of the real
// VFS. The service exposes rm via POST /v1/filesystem/commands/rm with
// {"path": ..., "recursive": true}. A workspace that no longer exists is
// already clean; any other failure is reported without failing the test.
func removeVFSWorkspace(t *testing.T, r *Remote) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	env, err := r.doCommand(ctx, "rm", map[string]any{
		"path":      "/workspaces/" + r.workspaceID,
		"recursive": true,
	})
	if err != nil {
		t.Errorf("cleanup rm failed for workspace %q: %v", r.workspaceID, err)
		return
	}
	if resp := strings.TrimSpace(env.Response); resp != "" && !strings.Contains(strings.ToLower(resp), "no such file or directory") {
		t.Errorf("cleanup rm for workspace %q returned: %s", r.workspaceID, resp)
	}
}

// TestRemoteLiveRoundTrip proves write/read/stat/list against the real VFS
// under a unique workspace prefix. The content ends with a newline because
// the backing store normalizes responses to end with one; with that
// convention the read back matches the write exactly, Stat reports the
// exact size and a file type, and List returns the file.
func TestRemoteLiveRoundTrip(t *testing.T) {
	r := vfsLiveRemote(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	content := "# Ciao\n\ncontenuto di prova: ünïcode ✓\n"
	if err := r.Write(ctx, WikiDir+"/hello.md", []byte(content)); err != nil {
		t.Fatalf("Write() error = %v", err)
	}

	got, err := r.Read(ctx, WikiDir+"/hello.md")
	if err != nil {
		t.Fatalf("Read() error = %v", err)
	}
	if string(got) != content {
		t.Errorf("Read() = %q, want %q", got, content)
	}

	info, err := r.Stat(ctx, WikiDir+"/hello.md")
	if err != nil {
		t.Fatalf("Stat() error = %v", err)
	}
	if info.Path != WikiDir+"/hello.md" || info.Size != int64(len(content)) || info.IsDir {
		t.Errorf("Stat() = %+v, want Path=%q Size=%d IsDir=false", info, WikiDir+"/hello.md", len(content))
	}

	entries, err := r.List(ctx, WikiDir)
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	found := false
	for _, e := range entries {
		if e.Name == "hello.md" {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("List(%q) = %+v, want it to contain hello.md", WikiDir, entries)
	}
}

// TestRemoteLiveMemoryRoundTrip proves the /MEMORY.md round trip against
// the real VFS: the canonical memory path is writable at the workspace
// root and reads back unchanged.
func TestRemoteLiveMemoryRoundTrip(t *testing.T) {
	r := vfsLiveRemote(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	mem := "# MEMORY\n\n- fatto recente: ok\n"
	if err := r.Write(ctx, MemoryPath, []byte(mem)); err != nil {
		t.Fatalf("Write(MEMORY.md) error = %v", err)
	}
	got, err := r.Read(ctx, MemoryPath)
	if err != nil {
		t.Fatalf("Read(MEMORY.md) error = %v", err)
	}
	if string(got) != mem {
		t.Errorf("Read(MEMORY.md) = %q, want %q", got, mem)
	}
}

// TestRemoteLiveCrossWorkspaceIsolation proves the workspace prefix is the
// isolation boundary against the real VFS: a second Remote bound to a
// different workspace cannot read a file written by the first, and the
// failure is ErrNotFound.
func TestRemoteLiveCrossWorkspaceIsolation(t *testing.T) {
	r1 := vfsLiveRemote(t)
	r2 := NewRemote(
		fmt.Sprintf("envai-live-other-%d", time.Now().UnixNano()),
		Config{APIURL: os.Getenv("FAKESYSTEM_API_URL"), HTTPTimeout: 10 * time.Second},
	)
	t.Cleanup(func() { removeVFSWorkspace(t, r2) })

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if err := r1.Write(ctx, WikiDir+"/hello.md", []byte("da r1\n")); err != nil {
		t.Fatalf("Write() error = %v", err)
	}
	if _, err := r2.Read(ctx, WikiDir+"/hello.md"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Read() from another workspace = %v, want ErrNotFound", err)
	}
}

// TestRemoteLiveErrorMapping proves the documented VFS error texts map to
// the package sentinels against the real service: a missing path is
// ErrNotFound, a read of an existing directory is ErrNotADirectory.
func TestRemoteLiveErrorMapping(t *testing.T) {
	r := vfsLiveRemote(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if err := r.Write(ctx, WikiDir+"/a.md", []byte("a\n")); err != nil {
		t.Fatalf("Write() error = %v", err)
	}

	if _, err := r.Read(ctx, "/nope.md"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Read(missing) = %v, want ErrNotFound", err)
	}
	if _, err := r.Read(ctx, WikiDir); !errors.Is(err, ErrNotADirectory) {
		t.Errorf("Read(directory) = %v, want ErrNotADirectory", err)
	}
}
