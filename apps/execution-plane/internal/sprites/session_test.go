package sprites

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestStartSessionIsLazy verifies StartSession performs no network calls:
// the Sprite is created on the first Exec, not at session start.
func TestStartSessionIsLazy(t *testing.T) {
	fx := newFixture(t, newStub())

	sess, err := fx.client.StartSession(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if sess == nil {
		t.Fatal("StartSession returned a nil session")
	}
	fx.stub.mu.Lock()
	defer fx.stub.mu.Unlock()
	if len(fx.stub.created) != 0 || len(fx.stub.destroyed) != 0 {
		t.Errorf("StartSession must not touch the backend: created=%v destroyed=%v",
			fx.stub.created, fx.stub.destroyed)
	}
}

// TestSessionExecReusesOneSprite verifies two Exec calls on the same
// session produce exactly ONE create, the same sprite name flows through
// both execs, and no destroy happens before Close.
func TestSessionExecReusesOneSprite(t *testing.T) {
	stub := newStub()
	stub.setExec("ok\n", "", 0)
	fx := newFixture(t, stub)

	sess, err := fx.client.StartSession(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		res, err := sess.Exec(context.Background(),
			ExecRequest{Code: "print(1)", Language: "python"})
		if err != nil {
			t.Fatal(err)
		}
		if res.ExitCode != 0 || res.Stdout != "ok\n" {
			t.Errorf("exec %d: ExitCode=%d Stdout=%q", i, res.ExitCode, res.Stdout)
		}
		assertMetrics(t, res)
	}

	stub.mu.Lock()
	defer stub.mu.Unlock()
	if len(stub.created) != 1 {
		t.Fatalf("created = %v, want exactly one sprite", stub.created)
	}
	if len(stub.destroyed) != 0 {
		t.Errorf("destroyed = %v, want none before Close", stub.destroyed)
	}
	name := stub.created[0]
	if !strings.HasPrefix(name, "envai-") {
		t.Errorf("sprite name %q lacks the envai- prefix", name)
	}
	if len(stub.writeNames) != 2 || stub.writeNames[0] != name || stub.writeNames[1] != name {
		t.Errorf("write names = %v, want %q on both execs", stub.writeNames, name)
	}
	if len(stub.execNames) != 2 || stub.execNames[0] != name || stub.execNames[1] != name {
		t.Errorf("exec names = %v, want %q on both execs", stub.execNames, name)
	}
}

// TestSessionCloseDestroysOnce verifies Close issues exactly one destroy
// for the session sprite and is idempotent: a second Close is a no-op.
func TestSessionCloseDestroysOnce(t *testing.T) {
	stub := newStub()
	stub.setExec("", "", 0)
	fx := newFixture(t, stub)

	sess, err := fx.client.StartSession(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sess.Exec(context.Background(),
		ExecRequest{Code: "x", Language: "bash"}); err != nil {
		t.Fatal(err)
	}
	if err := sess.Close(context.Background()); err != nil {
		t.Fatalf("first Close() error = %v", err)
	}
	if err := sess.Close(context.Background()); err != nil {
		t.Fatalf("second Close() error = %v, want a no-op", err)
	}

	stub.mu.Lock()
	defer stub.mu.Unlock()
	if len(stub.destroyed) != 1 {
		t.Errorf("destroyed = %v, want exactly one destroy", stub.destroyed)
	}
	if len(stub.created) != 1 || stub.destroyed[0] != stub.created[0] {
		t.Errorf("destroy %v does not match created %v", stub.destroyed, stub.created)
	}
}

// TestSessionCloseWithoutExecIsNoop verifies Close on a session that never
// created a Sprite returns nil without touching the backend.
func TestSessionCloseWithoutExecIsNoop(t *testing.T) {
	stub := newStub()
	fx := newFixture(t, stub)

	sess, err := fx.client.StartSession(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := sess.Close(context.Background()); err != nil {
		t.Fatalf("Close() error = %v, want nil", err)
	}
	stub.mu.Lock()
	defer stub.mu.Unlock()
	if len(stub.destroyed) != 0 {
		t.Errorf("destroyed = %v, want none", stub.destroyed)
	}
}

// TestSessionFailedCreateStaysRetryable verifies a failed create does not
// pin the sprite name: the next Exec retries the creation and the session
// recovers.
func TestSessionFailedCreateStaysRetryable(t *testing.T) {
	stub := newStub()
	stub.createErr = errors.New("boom")
	fx := newFixture(t, stub)

	sess, err := fx.client.StartSession(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sess.Exec(context.Background(),
		ExecRequest{Code: "x", Language: "python"}); err == nil {
		t.Fatal("first exec must fail on create")
	}
	if len(stub.created) != 1 {
		t.Fatalf("created = %v, want one attempt", stub.created)
	}

	stub.createErr = nil
	stub.setExec("ok\n", "", 0)
	res, err := sess.Exec(context.Background(),
		ExecRequest{Code: "y", Language: "python"})
	if err != nil {
		t.Fatalf("retry after failed create: %v", err)
	}
	if res.Stdout != "ok\n" {
		t.Errorf("Stdout = %q, want ok\n", res.Stdout)
	}

	stub.mu.Lock()
	defer stub.mu.Unlock()
	if len(stub.created) != 2 {
		t.Errorf("created = %v, want a retried create", stub.created)
	}
	if len(stub.destroyed) != 0 {
		t.Errorf("destroyed = %v, want none", stub.destroyed)
	}
}

// TestSessionExecFailureKeepsSpriteAlive verifies a failed write/exec after
// a successful create does NOT destroy the Sprite: the session continues
// and later Exec calls reuse the same sprite.
func TestSessionExecFailureKeepsSpriteAlive(t *testing.T) {
	stub := newStub()
	stub.setExec("", "", 0)
	fx := newFixture(t, stub)

	sess, err := fx.client.StartSession(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sess.Exec(context.Background(),
		ExecRequest{Code: "x", Language: "python"}); err != nil {
		t.Fatal(err)
	}

	stub.execErr = errors.New("sprites: connection closed")
	if _, err := sess.Exec(context.Background(),
		ExecRequest{Code: "y", Language: "python"}); err == nil {
		t.Fatal("failing exec must surface as a Go error")
	}

	stub.execErr = nil
	stub.setExec("recovered\n", "", 0)
	res, err := sess.Exec(context.Background(),
		ExecRequest{Code: "z", Language: "python"})
	if err != nil {
		t.Fatalf("exec after failure: %v", err)
	}
	if res.Stdout != "recovered\n" {
		t.Errorf("Stdout = %q, want recovered\n", res.Stdout)
	}

	stub.mu.Lock()
	defer stub.mu.Unlock()
	if len(stub.created) != 1 {
		t.Errorf("created = %v, want one sprite for the whole session", stub.created)
	}
	if len(stub.destroyed) != 0 {
		t.Errorf("destroyed = %v, want none before Close", stub.destroyed)
	}
	if len(stub.execNames) != 3 ||
		stub.execNames[0] != stub.execNames[1] || stub.execNames[1] != stub.execNames[2] {
		t.Errorf("exec names = %v, want the same sprite on all three execs", stub.execNames)
	}
}

// TestSessionExecTimeoutMapsToErrTimeout verifies the session maps a
// deadline expiry to ErrTimeout exactly like Client.Exec and keeps the
// Sprite alive afterwards.
func TestSessionExecTimeoutMapsToErrTimeout(t *testing.T) {
	stub := newStub()
	stub.blockExec = true // exec never completes until the deadline
	fx := newFixture(t, stub)

	sess, err := fx.client.StartSession(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithDeadline(context.Background(),
		time.Now().Add(100*time.Millisecond))
	defer cancel()

	_, err = sess.Exec(ctx, ExecRequest{Code: "x", Language: "go", Timeout: 10 * time.Second})
	if !errors.Is(err, ErrTimeout) {
		t.Errorf("got %v, want ErrTimeout", err)
	}
	stub.mu.Lock()
	defer stub.mu.Unlock()
	if len(stub.destroyed) != 0 {
		t.Errorf("destroyed = %v, want none after a timeout", stub.destroyed)
	}
}

// fakeClock is a scriptable time source for PoweredMS tests: advance moves
// the clock forward deterministically.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func newFakeClock(t time.Time) *fakeClock {
	return &fakeClock{t: t}
}

func (c *fakeClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// TestSessionPoweredMS verifies the powered-on billing window with a fake
// clock: PoweredMS is 0 before any Exec, grows with the clock while the
// Sprite is open across Exec calls, and freezes at the Close timestamp once
// the session is closed.
func TestSessionPoweredMS(t *testing.T) {
	clock := newFakeClock(time.Unix(1_000_000, 0))
	stub := newStub()
	stub.setExec("ok\n", "", 0)
	fx := newFixture(t, stub)

	sess, err := fx.client.StartSession(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	sess.now = clock.now

	if got := sess.PoweredMS(); got != 0 {
		t.Errorf("PoweredMS before any Exec = %d, want 0", got)
	}

	clock.advance(1 * time.Second)
	if _, err := sess.Exec(context.Background(),
		ExecRequest{Code: "print(1)", Language: "python"}); err != nil {
		t.Fatal(err)
	}
	// The Sprite was created at now(); while open PoweredMS tracks the clock.
	clock.advance(2 * time.Second)
	if got := sess.PoweredMS(); got != 2000 {
		t.Errorf("PoweredMS while open = %d, want 2000", got)
	}

	clock.advance(3 * time.Second)
	if _, err := sess.Exec(context.Background(),
		ExecRequest{Code: "print(2)", Language: "python"}); err != nil {
		t.Fatal(err)
	}
	clock.advance(1 * time.Second)
	if got := sess.PoweredMS(); got != 6000 {
		t.Errorf("PoweredMS across Exec calls = %d, want 6000", got)
	}

	clock.advance(4 * time.Second)
	if err := sess.Close(context.Background()); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	// After Close the window freezes at the Close timestamp.
	clock.advance(1 * time.Hour)
	if got := sess.PoweredMS(); got != 10000 {
		t.Errorf("PoweredMS after Close = %d, want 10000 (frozen at close)", got)
	}
}

// TestSessionPoweredMSZeroWithoutExec verifies a session closed before any
// Exec ever created a Sprite bills 0 powered-on time.
func TestSessionPoweredMSZeroWithoutExec(t *testing.T) {
	clock := newFakeClock(time.Unix(1_000_000, 0))
	stub := newStub()
	fx := newFixture(t, stub)

	sess, err := fx.client.StartSession(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	sess.now = clock.now

	clock.advance(5 * time.Second)
	if err := sess.Close(context.Background()); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	clock.advance(1 * time.Hour)
	if got := sess.PoweredMS(); got != 0 {
		t.Errorf("PoweredMS after Close without Exec = %d, want 0", got)
	}
}

// TestSessionRejectsUnknownLanguage verifies the session enforces the same
// language allowlist as Client.Exec and never touches the backend for an
// unsupported language.
func TestSessionRejectsUnknownLanguage(t *testing.T) {
	stub := newStub()
	fx := newFixture(t, stub)

	sess, err := fx.client.StartSession(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	_, err = sess.Exec(context.Background(),
		ExecRequest{Code: "x", Language: "cobol"})
	if !errors.Is(err, ErrUnsupportedLanguage) {
		t.Errorf("got %v, want ErrUnsupportedLanguage", err)
	}
	stub.mu.Lock()
	defer stub.mu.Unlock()
	if len(stub.created) != 0 {
		t.Errorf("unsupported language must not create a Sprite: %v", stub.created)
	}
}
