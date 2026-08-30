package chat

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-api/apps/execution-plane/internal/fakesystem"
)

// provisionRecorder is a minimal fake-filesystem command server for the
// provisioning path: it answers every command with the vfs "ok" envelope
// and records the mkdir paths it observed, so a test can assert exactly
// which directories GetOrCreate provisioned on the vfs.
type provisionRecorder struct {
	mu     sync.Mutex
	mkdirs []string
}

func (rec *provisionRecorder) handler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if p, ok := body["path"].(string); ok {
			rec.mu.Lock()
			rec.mkdirs = append(rec.mkdirs, p)
			rec.mu.Unlock()
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"response": "ok", "truncated": false})
	}
}

func (rec *provisionRecorder) paths() []string {
	rec.mu.Lock()
	defer rec.mu.Unlock()
	out := make([]string, len(rec.mkdirs))
	copy(out, rec.mkdirs)
	return out
}

// TestManagerGetOrCreateProvisionsWorkspaceDirs proves GetOrCreate
// provisions the canonical workspace layout on the vfs-backed adapter before
// the chat becomes usable: creating a chat must mkdir the workspace root,
// /wiki, /skills and /artifact. Without this, list /, wiki_ls, skill_list and
// read /MEMORY.md fail with ENOENT on a fresh workspace.
func TestManagerGetOrCreateProvisionsWorkspaceDirs(t *testing.T) {
	t.Parallel()

	rec := &provisionRecorder{}
	srv := httptest.NewServer(rec.handler())
	t.Cleanup(srv.Close)

	cfg := DefaultConfig()
	cfg.FSCfg = fakesystem.Config{APIURL: srv.URL, HTTPTimeout: 5 * time.Second}
	mgr, _ := newTestManager(t, newOKProvider(), cfg)

	c, err := mgr.GetOrCreate(context.Background(), testUserID, "wsp_prov", "cht_prov")
	if err != nil {
		t.Fatalf("GetOrCreate() error = %v", err)
	}
	if c.ChatID() != "cht_prov" {
		t.Errorf("chat id = %q, want cht_prov", c.ChatID())
	}

	want := []string{
		"/workspaces/wsp_prov",
		"/workspaces/wsp_prov/wiki",
		"/workspaces/wsp_prov/skills",
		"/workspaces/wsp_prov/artifact",
	}
	if got := rec.paths(); !reflect.DeepEqual(got, want) {
		t.Fatalf("provisioning mkdirs = %v, want %v", got, want)
	}
}

// TestManagerGetOrCreateToleratesProvisioningFailure proves provisioning is
// best effort: when the vfs is unreachable at creation time the chat still
// opens (every Write lazily mkdir -p's its parents, so provisioning failure
// must never fail chat creation).
func TestManagerGetOrCreateToleratesProvisioningFailure(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "vfs down", http.StatusServiceUnavailable)
	}))
	t.Cleanup(srv.Close)

	cfg := DefaultConfig()
	cfg.FSCfg = fakesystem.Config{APIURL: srv.URL, HTTPTimeout: 5 * time.Second}
	mgr, _ := newTestManager(t, newOKProvider(), cfg)

	c, err := mgr.GetOrCreate(context.Background(), testUserID, "wsp_down", "cht_down")
	if err != nil {
		t.Fatalf("GetOrCreate() error = %v, want chat despite provisioning failure", err)
	}
	if evs := c.Replay(0); len(evs) != 0 {
		t.Fatalf("Replay(0) = %+v, want no events before the first turn", evs)
	}
}
