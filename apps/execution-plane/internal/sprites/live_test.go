// Live integration tests against the real Fly.io Sprites API. Skipped by
// default; enable with ENVAI_SPRITES_TEST=1 and a SPRITES_TOKEN. They run
// trivial commands (print/exit), so the cost is negligible, and every Exec
// destroys its Sprite in a defer, so no ephemeral resources leak. The token
// is read through ConfigFromEnv and never logged.
package sprites

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// liveClient returns a Client bound to the real Sprites API from the
// environment, skipping the test unless ENVAI_SPRITES_TEST=1. The token is
// mandatory: without it every Exec would fail at authorization, which is
// not a useful signal, so the test fails with a clear message instead of
// silently exercising the wrong path.
func liveClient(t *testing.T) *Client {
	t.Helper()
	if os.Getenv("ENVAI_SPRITES_TEST") != "1" {
		t.Skip("ENVAI_SPRITES_TEST not set")
	}
	cfg := ConfigFromEnv()
	if cfg.Token == "" {
		t.Fatal("SPRITES_TOKEN required")
	}
	return New(cfg)
}

// liveExec runs one Exec against the real API under a 120s safety-net
// context that bounds the whole test call, independent of the per-call
// ExecRequest.Timeout.
func liveExec(t *testing.T, c *Client, req ExecRequest) ExecResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	res, err := c.Exec(ctx, req)
	if err != nil {
		t.Fatalf("Exec() error = %v", err)
	}
	return res
}

// TestSpritesLiveExecSuccess proves a real python run end to end: the
// command exits 0, stdout and stderr are captured separately, and the
// CPU/RAM pricing metrics are positive.
func TestSpritesLiveExecSuccess(t *testing.T) {
	c := liveClient(t)
	res := liveExec(t, c, ExecRequest{
		Code:     "import sys\nprint('envai-live-ok')\nprint('envai-live-err', file=sys.stderr)",
		Language: "python",
		Timeout:  60 * time.Second,
	})
	if res.ExitCode != 0 {
		t.Errorf("ExitCode = %d, want 0", res.ExitCode)
	}
	if !strings.Contains(res.Stdout, "envai-live-ok") {
		t.Errorf("Stdout = %q, want it to contain envai-live-ok", res.Stdout)
	}
	if !strings.Contains(res.Stderr, "envai-live-err") {
		t.Errorf("Stderr = %q, want it to contain envai-live-err", res.Stderr)
	}
	if res.Duration <= 0 {
		t.Errorf("Duration = %v, want > 0", res.Duration)
	}
	if res.CPUMs <= 0 {
		t.Errorf("CPUMs = %d, want > 0", res.CPUMs)
	}
	if res.RAMGBMs <= 0 {
		t.Errorf("RAMGBMs = %d, want > 0", res.RAMGBMs)
	}
}

// TestSpritesLiveNonZeroExit proves a non-zero exit code from a real
// command surfaces on the result, not as a Go error.
func TestSpritesLiveNonZeroExit(t *testing.T) {
	c := liveClient(t)
	res := liveExec(t, c, ExecRequest{
		Code:     "import sys\nsys.exit(7)",
		Language: "python",
	})
	if res.ExitCode != 7 {
		t.Errorf("ExitCode = %d, want 7", res.ExitCode)
	}
}

// TestSpritesLiveNoPersistence proves no state survives between Exec calls
// against the real API. The client generates a unique Sprite name per call
// and destroys it in a defer, and that name is not exposed to callers, so
// the simplest and safest live assertion is behavioral: the first Exec
// writes a marker file and confirms it landed, the second Exec checks that
// the same path is absent on its fresh Sprite. This catches both name
// reuse and a destroy that does not actually free the filesystem.
func TestSpritesLiveNoPersistence(t *testing.T) {
	c := liveClient(t)

	write := liveExec(t, c, ExecRequest{
		Code: "with open('/root/envai-live-marker.txt', 'w') as f:\n" +
			"    f.write('marker')\n" +
			"print('envai-live-marker-written')",
		Language: "python",
		Timeout:  60 * time.Second,
	})
	if !strings.Contains(write.Stdout, "envai-live-marker-written") {
		t.Fatalf("marker write not confirmed; Stdout = %q", write.Stdout)
	}

	check := liveExec(t, c, ExecRequest{
		Code:     "import os\nprint(os.path.exists('/root/envai-live-marker.txt'))",
		Language: "python",
		Timeout:  60 * time.Second,
	})
	if !strings.Contains(check.Stdout, "False") {
		t.Errorf("marker survived into a later Exec; Stdout = %q, want False", check.Stdout)
	}
}
