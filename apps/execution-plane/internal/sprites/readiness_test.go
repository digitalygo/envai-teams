package sprites

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func backendCallCount(s *stubBackend) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.created) + len(s.writeNames) + len(s.execNames) + len(s.destroyed)
}

func TestReadyReflectsConfiguredToken(t *testing.T) {
	t.Parallel()

	if err := New(Config{}).Ready(); !errors.Is(err, ErrNotConfigured) {
		t.Errorf("New(Config{}).Ready() = %v, want ErrNotConfigured", err)
	}
	whitespaceErr := New(Config{Token: "   "}).Ready()
	if !errors.Is(whitespaceErr, ErrNotConfigured) {
		t.Errorf("whitespace token Ready() = %v, want ErrNotConfigured", whitespaceErr)
	}
	if !strings.HasPrefix(whitespaceErr.Error(), "sprites: credentials not configured") {
		t.Errorf("whitespace token error = %q, want the stable sentinel message without token material", whitespaceErr.Error())
	}
	if err := New(Config{Token: "tok"}).Ready(); err != nil {
		t.Errorf("configured Ready() = %v, want nil", err)
	}
	if err := (&Client{backend: newStub()}).Ready(); err != nil {
		t.Errorf("directly built client Ready() = %v, want nil (fakes stay usable)", err)
	}
}

func TestExecWithoutTokenNeverTouchesBackend(t *testing.T) {
	t.Parallel()

	stub := newStub()
	client := New(Config{Token: "  "})
	client.backend = stub

	res, err := client.Exec(context.Background(), ExecRequest{Code: "print(1)", Language: "python"})
	if !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("Exec() error = %v, want ErrNotConfigured", err)
	}
	if res != (ExecResult{}) {
		t.Errorf("Exec() result = %+v, want zero value", res)
	}
	if calls := backendCallCount(stub); calls != 0 {
		t.Errorf("backend calls = %d, want 0 before any provider activity", calls)
	}
}

func TestStartSessionWithoutTokenIsRefused(t *testing.T) {
	t.Parallel()

	stub := newStub()
	client := New(Config{})
	client.backend = stub

	sess, err := client.StartSession(context.Background())
	if !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("StartSession() error = %v, want ErrNotConfigured", err)
	}
	if sess != nil {
		t.Fatalf("StartSession() session = %v, want nil", sess)
	}
	if calls := backendCallCount(stub); calls != 0 {
		t.Errorf("backend calls = %d, want 0", calls)
	}
}

func TestSessionExecWithoutTokenNeverTouchesBackend(t *testing.T) {
	t.Parallel()

	stub := newStub()
	client := New(Config{})
	client.backend = stub
	sess := &Session{client: client, now: time.Now}

	res, err := sess.Exec(context.Background(), ExecRequest{Code: "print(1)", Language: "python"})
	if !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("Session.Exec() error = %v, want ErrNotConfigured", err)
	}
	if res != (ExecResult{}) {
		t.Errorf("Session.Exec() result = %+v, want zero value", res)
	}
	if calls := backendCallCount(stub); calls != 0 {
		t.Errorf("backend calls = %d, want 0 (no create before the readiness refusal)", calls)
	}
}

func TestConfiguredTokenPreservesExecFlow(t *testing.T) {
	t.Parallel()

	stub := newStub()
	stub.setExec("out", "", 0)
	client := New(Config{Token: "tok"})
	client.backend = stub

	res, err := client.Exec(context.Background(), ExecRequest{Code: "print(1)", Language: "python"})
	if err != nil {
		t.Fatalf("Exec() error = %v, want nil", err)
	}
	if res.Stdout != "out" || res.ExitCode != 0 {
		t.Errorf("Exec() result = %+v, want stdout out with exit 0", res)
	}
	stub.mu.Lock()
	defer stub.mu.Unlock()
	if len(stub.created) != 1 || len(stub.writeNames) != 1 || len(stub.execNames) != 1 || len(stub.destroyed) != 1 {
		t.Errorf("backend lifecycle = create %d write %d exec %d destroy %d, want one of each",
			len(stub.created), len(stub.writeNames), len(stub.execNames), len(stub.destroyed))
	}
}
