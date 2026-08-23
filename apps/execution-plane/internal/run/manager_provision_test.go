package run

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
	"github.com/digitalygo/envai-api/apps/execution-plane/internal/orchestrator"
)

// provisionRecorder is a minimal fake-filesystem command server for the
// provisioning path: it answers every command with the vfs "ok" envelope
// and records the mkdir paths it observed, so a test can assert exactly
// which directories openSession provisioned on the vfs.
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

// TestManagerOpenProvisionsWorkspaceDirs proves openSession provisions the
// canonical workspace layout on the vfs-backed adapter before the session
// becomes usable: opening a run must mkdir the workspace root, /wiki and
// /skills. Without this, list /, wiki_ls, skill_list and read /MEMORY.md
// fail with ENOENT on a fresh workspace.
func TestManagerOpenProvisionsWorkspaceDirs(t *testing.T) {
	t.Parallel()

	rec := &provisionRecorder{}
	srv := httptest.NewServer(rec.handler())
	t.Cleanup(srv.Close)

	cfg := DefaultConfig()
	cfg.FSCfg = fakesystem.Config{APIURL: srv.URL, HTTPTimeout: 5 * time.Second}
	mgr, _ := newTestManager(t, newOKProvider(), cfg)

	sess, err := mgr.Open(context.Background(), testUserID, "wsp_prov", testChatID, testTeamID)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	t.Cleanup(func() { _ = sess.Close() })

	want := []string{
		"/workspaces/wsp_prov",
		"/workspaces/wsp_prov/wiki",
		"/workspaces/wsp_prov/skills",
	}
	if got := rec.paths(); !reflect.DeepEqual(got, want) {
		t.Fatalf("provisioning mkdirs = %v, want %v", got, want)
	}
}

// TestManagerOpenToleratesProvisioningFailure proves provisioning is best
// effort: when the vfs is unreachable at open time the session still opens
// (every Write lazily mkdir -p's its parents, so provisioning failure must
// never fail session open).
func TestManagerOpenToleratesProvisioningFailure(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "vfs down", http.StatusServiceUnavailable)
	}))
	t.Cleanup(srv.Close)

	cfg := DefaultConfig()
	cfg.FSCfg = fakesystem.Config{APIURL: srv.URL, HTTPTimeout: 5 * time.Second}
	mgr, _ := newTestManager(t, newOKProvider(), cfg)

	sess, err := mgr.Open(context.Background(), testUserID, "wsp_down", testChatID, testTeamID)
	if err != nil {
		t.Fatalf("Open() error = %v, want session open despite provisioning failure", err)
	}
	t.Cleanup(func() { _ = sess.Close() })
	if got := sess.State(); got != stateActive {
		t.Fatalf("session State() = %q, want active", got)
	}
	if evs := sess.Replay(0); len(evs) != 1 || evs[0].Type != orchestrator.EventRunStarted {
		t.Fatalf("Replay(0) = %+v, want a single run.started event", evs)
	}
}
