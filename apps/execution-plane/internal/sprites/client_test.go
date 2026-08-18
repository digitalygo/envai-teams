package sprites

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

// stubBackend is an in-memory spriteBackend that records every lifecycle
// call and serves scripted outcomes. Unit tests exercise only the wrapper's
// orchestration logic (create -> write -> exec -> destroy, timeout and
// error mapping, name generation, metrics); the WebSocket exec protocol of
// the real SDK is deliberately not exercised here.
type stubBackend struct {
	mu sync.Mutex

	created    []string
	writeNames []string
	writePaths []string
	writeCodes []string
	execNames  []string
	execCmds   []string
	destroyed  []string

	createErr error
	writeErr  error
	execErr   error

	execStdout string
	execStderr string
	execExit   int
	// blockExec makes exec block on ctx.Done() before returning, to
	// simulate a command that never completes within the deadline.
	blockExec bool
}

func newStub() *stubBackend {
	return &stubBackend{}
}

func (s *stubBackend) create(ctx context.Context, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.created = append(s.created, name)
	return s.createErr
}

func (s *stubBackend) writeFile(ctx context.Context, name, path, content string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.writeNames = append(s.writeNames, name)
	s.writePaths = append(s.writePaths, path)
	s.writeCodes = append(s.writeCodes, content)
	return s.writeErr
}

func (s *stubBackend) exec(ctx context.Context, name, command string) (string, string, int, error) {
	s.mu.Lock()
	s.execNames = append(s.execNames, name)
	s.execCmds = append(s.execCmds, command)
	block := s.blockExec
	stdout := s.execStdout
	stderr := s.execStderr
	code := s.execExit
	runErr := s.execErr
	s.mu.Unlock()

	if block {
		<-ctx.Done()
		return "", "", 0, ctx.Err()
	}
	return stdout, stderr, code, runErr
}

func (s *stubBackend) destroy(ctx context.Context, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.destroyed = append(s.destroyed, name)
	return nil
}

// setExec is a convenience for the common "one successful exec" setup.
func (s *stubBackend) setExec(stdout, stderr string, code int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.execStdout = stdout
	s.execStderr = stderr
	s.execExit = code
}

// fixture wires a stub backend into a real Client (no network is touched).
type fixture struct {
	stub   *stubBackend
	client *Client
}

func newFixture(t *testing.T, stub *stubBackend) *fixture {
	t.Helper()
	if stub == nil {
		stub = newStub()
	}
	return &fixture{stub: stub, client: &Client{backend: stub}}
}

func TestExecAccumulatesStdoutAndExitCodeZero(t *testing.T) {
	stub := newStub()
	stub.setExec("line one\nline two\n", "", 0)
	fx := newFixture(t, stub)

	res, err := fx.client.Exec(context.Background(),
		ExecRequest{Code: "print(1)", Language: "python"})
	if err != nil {
		t.Fatal(err)
	}
	if res.ExitCode != 0 {
		t.Errorf("ExitCode = %d, want 0", res.ExitCode)
	}
	if res.Stdout != "line one\nline two\n" {
		t.Errorf("Stdout = %q", res.Stdout)
	}
	if res.Stderr != "" {
		t.Errorf("Stderr = %q, want empty", res.Stderr)
	}
	assertOrchestration(t, fx, "python3 /root/main.py", "print(1)", "/root/main.py")
	assertMetrics(t, res)
}

func TestExecSeparatesStderrFromStdout(t *testing.T) {
	stub := newStub()
	stub.setExec("out\n", "err\n", 0)
	fx := newFixture(t, stub)

	res, err := fx.client.Exec(context.Background(),
		ExecRequest{Code: "0", Language: "javascript"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Stdout != "out\n" {
		t.Errorf("Stdout = %q, want %q", res.Stdout, "out\n")
	}
	if res.Stderr != "err\n" {
		t.Errorf("Stderr = %q, want %q", res.Stderr, "err\n")
	}
	assertOrchestration(t, fx, "node /root/main.js", "0", "/root/main.js")
}

func TestExecNonZeroExitIsNotAGoError(t *testing.T) {
	stub := newStub()
	stub.setExec("partial\n", "", 3)
	fx := newFixture(t, stub)

	res, err := fx.client.Exec(context.Background(),
		ExecRequest{Code: "x", Language: "bash"})
	if err != nil {
		t.Fatal("non-zero exit must not surface as a Go error")
	}
	if res.ExitCode != 3 {
		t.Errorf("ExitCode = %d, want 3", res.ExitCode)
	}
	if res.Stdout != "partial\n" {
		t.Errorf("Stdout = %q", res.Stdout)
	}
	assertOrchestration(t, fx, "bash /root/main.sh", "x", "/root/main.sh")
}

func TestExecTimeoutReturnsErrTimeout(t *testing.T) {
	stub := newStub()
	stub.blockExec = true // exec never completes until the deadline
	fx := newFixture(t, stub)

	ctx, cancel := context.WithDeadline(context.Background(),
		time.Now().Add(100*time.Millisecond))
	defer cancel()

	_, err := fx.client.Exec(ctx, ExecRequest{Code: "x", Language: "go", Timeout: 10 * time.Second})
	if err == nil {
		t.Fatal("expected a timeout error")
	}
	if !errors.Is(err, ErrTimeout) {
		t.Errorf("want ErrTimeout, got %v", err)
	}
	if len(stub.destroyed) != 1 {
		t.Errorf("destroy not issued after timeout: destroyed=%v", stub.destroyed)
	}
}

func TestExecTransportErrorPropagates(t *testing.T) {
	stub := newStub()
	stub.execErr = errors.New("sprites: connection closed")
	fx := newFixture(t, stub)

	res, err := fx.client.Exec(context.Background(),
		ExecRequest{Code: "x", Language: "sh"})
	if err == nil {
		t.Fatal("transport error must surface as a Go error")
	}
	if errors.Is(err, ErrTimeout) {
		t.Errorf("transport error must not map to ErrTimeout, got %v", err)
	}
	if res.ExitCode != 0 {
		t.Errorf("ExitCode = %d, want 0 on transport error", res.ExitCode)
	}
	// The ephemeral sprite must still be destroyed despite the failure.
	if len(stub.destroyed) != 1 {
		t.Errorf("destroy not issued after exec failure: destroyed=%v", stub.destroyed)
	}
}

func TestExecCreateErrorStopsShort(t *testing.T) {
	stub := newStub()
	stub.createErr = errors.New("boom")
	fx := newFixture(t, stub)

	_, err := fx.client.Exec(context.Background(),
		ExecRequest{Code: "x", Language: "python"})
	if err == nil {
		t.Fatal("create failure must surface")
	}
	if len(stub.writePaths) != 0 {
		t.Errorf("no write expected after create failure, got %v", stub.writePaths)
	}
	if len(stub.execCmds) != 0 {
		t.Errorf("no exec expected after create failure, got %v", stub.execCmds)
	}
	if len(stub.destroyed) != 1 {
		t.Errorf("destroy expected even after create failure, got %v", stub.destroyed)
	}
}

func TestExecWriteErrorStopsShort(t *testing.T) {
	stub := newStub()
	stub.writeErr = errors.New("boom")
	fx := newFixture(t, stub)

	_, err := fx.client.Exec(context.Background(),
		ExecRequest{Code: "x", Language: "python"})
	if err == nil {
		t.Fatal("write failure must surface")
	}
	if len(stub.execCmds) != 0 {
		t.Errorf("no exec expected after write failure, got %v", stub.execCmds)
	}
	if len(stub.destroyed) != 1 {
		t.Errorf("destroy expected even after write failure, got %v", stub.destroyed)
	}
}

func TestExecUsesDistinctSpriteNamePerCall(t *testing.T) {
	stub := newStub()
	stub.setExec("ok\n", "", 0)
	fx := newFixture(t, stub)

	for i := 0; i < 2; i++ {
		if _, err := fx.client.Exec(context.Background(),
			ExecRequest{Code: "print(1)", Language: "python"}); err != nil {
			t.Fatal(err)
		}
	}

	if len(stub.created) != 2 {
		t.Fatalf("expected two sprite creations, got %v", stub.created)
	}
	if stub.created[0] == stub.created[1] {
		t.Errorf("two Exec calls reused sprite name %q", stub.created[0])
	}
	for _, n := range stub.created {
		if !strings.HasPrefix(n, "envai-") {
			t.Errorf("sprite name %q lacks the envai- prefix", n)
		}
	}
	if len(stub.destroyed) != 2 {
		t.Errorf("expected two destroys, got %v", stub.destroyed)
	}
	for i, n := range stub.created {
		if stub.destroyed[i] != n {
			t.Errorf("destroy %q does not match created %q", stub.destroyed[i], n)
		}
	}
}

func TestExecRejectsUnknownLanguage(t *testing.T) {
	stub := newStub()
	fx := newFixture(t, stub)

	_, err := fx.client.Exec(context.Background(),
		ExecRequest{Code: "x", Language: "cobol"})
	if err == nil {
		t.Fatal("expected ErrUnsupportedLanguage")
	}
	if !errors.Is(err, ErrUnsupportedLanguage) {
		t.Errorf("got %v, want ErrUnsupportedLanguage", err)
	}
	if len(stub.created) != 0 {
		t.Errorf("unsupported language must not create a Sprite: %v", stub.created)
	}
}

// assertOrchestration checks the create -> write -> exec -> destroy sequence
// for one successful exec: the same sprite name flows through every hop, the
// run command and materialized file path match the language allowlist, and
// the write body matches the source code.
func assertOrchestration(t *testing.T, fx *fixture, runCmd, code, path string) {
	t.Helper()
	stub := fx.stub
	stub.mu.Lock()
	defer stub.mu.Unlock()

	if len(stub.created) != 1 {
		t.Fatalf("expected one create, got %v", stub.created)
	}
	name := stub.created[0]

	if len(stub.writeNames) != 1 || stub.writeNames[0] != name {
		t.Errorf("write name = %v, want same sprite [%q]", stub.writeNames, name)
	}
	if len(stub.writePaths) != 1 || stub.writePaths[0] != path {
		t.Errorf("write path = %v, want [%q]", stub.writePaths, path)
	}
	if len(stub.writeCodes) != 1 || stub.writeCodes[0] != code {
		t.Errorf("written code = %q, want %q", stub.writeCodes, code)
	}
	if len(stub.execNames) != 1 || stub.execNames[0] != name {
		t.Errorf("exec name = %v, want same sprite [%q]", stub.execNames, name)
	}
	if len(stub.execCmds) != 1 || stub.execCmds[0] != runCmd {
		t.Errorf("exec command = %q, want %q", stub.execCmds, runCmd)
	}
	if len(stub.destroyed) != 1 || stub.destroyed[0] != name {
		t.Errorf("destroyed = %v, want the created sprite destroyed", stub.destroyed)
	}
}

// assertMetrics verifies the M8 pricing formulas on a successful result.
func assertMetrics(t *testing.T, res ExecResult) {
	durationMs := res.Duration.Milliseconds()
	if res.CPUMs != durationMs {
		t.Errorf("CPUMs = %d, want Duration ms = %d", res.CPUMs, durationMs)
	}
	wantRam := durationMs * 512 / 1024
	if res.RAMGBMs != wantRam {
		t.Errorf("RAMGBMs = %d, want %d", res.RAMGBMs, wantRam)
	}
}
