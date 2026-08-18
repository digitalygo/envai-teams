package sprites

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/superfly/sprites-go"
)

// Sentinel errors returned by the client. Compare with errors.Is; the
// client wraps them with context, so compare with errors.Is, never ==.
var (
	// ErrUnsupportedLanguage is returned when ExecRequest.Language is not
	// in the allowlist.
	ErrUnsupportedLanguage = errors.New("sprites: unsupported language")

	// ErrTimeout is returned when the execution context expires before the
	// command finishes (either the caller's deadline or the request
	// timeout). A transport error that is not a deadline is returned unwrapped
	// as a Go error.
	ErrTimeout = errors.New("sprites: execution timed out")
)

// DefaultExecTimeout bounds a single Exec when ExecRequest.Timeout is
// zero or negative. Callers may override with an explicit per-call timeout.
const DefaultExecTimeout = 60 * time.Second

// maxErrorSnippet bounds how much untrusted server/exec text is echoed into
// error messages before truncation and control-character sanitization.
const maxErrorSnippet = 512

// languageSpec binds one allowlisted language to the file it materializes
// and the command that runs it.
type languageSpec struct {
	file string
	run  string
}

// languageAllowlist is the set of accepted languages. Anything not listed
// here yields ErrUnsupportedLanguage. To add a runtime, extend the map in
// the same form (file path under the sprite root plus its run command).
var languageAllowlist = map[string]languageSpec{
	"python":     {file: "/root/main.py", run: "python3 /root/main.py"},
	"javascript": {file: "/root/main.js", run: "node /root/main.js"},
	"js":         {file: "/root/main.js", run: "node /root/main.js"},
	"bash":       {file: "/root/main.sh", run: "bash /root/main.sh"},
	"sh":         {file: "/root/main.sh", run: "bash /root/main.sh"},
	"go":         {file: "/root/main.go", run: "go run /root/main.go"},
}

// ExecRequest describes one code execution on a fresh ephemeral Sprite.
type ExecRequest struct {
	// Code is the source code to materialize and execute.
	Code string

	// Language selects the runtime. See languageAllowlist for the allowed
	// values; anything else yields ErrUnsupportedLanguage.
	Language string

	// Timeout bounds the execution, including its output stream. A zero or
	// negative value uses DefaultExecTimeout.
	Timeout time.Duration
}

// ExecResult is the outcome of one Exec call.
//
// A non-zero ExitCode is NOT a Go error: the command ran to completion and
// reported a non-zero code, and the caller inspects it on the result. Go
// errors from Exec mean the command did not run to a clean exit event
// (timeout or a transport failure).
type ExecResult struct {
	// Stdout holds the concatenated stdout data emitted by the command.
	Stdout string

	// Stderr holds the concatenated stderr data emitted by the command.
	Stderr string

	// ExitCode is the command exit code. Meaningful when Exec returned
	// without error; zero otherwise.
	ExitCode int

	// Duration is the wall-clock time from Exec entry through the exit
	// event (or the failure point), excluding the best-effort destroy call
	// performed on unwind. It drives the CPU/RAM pricing metrics below.
	Duration time.Duration

	// CPUMs is the Sprite CPU time in milliseconds, assuming a 1-vCPU
	// budget (the task default). Formula: CPUMs = Duration.Milliseconds().
	CPUMs int64

	// RAMGBMs is the Sprite RAM usage in GB-milliseconds, assuming a
	// 0.5 GB (512 MB) budget. GB-ms = ms x GB, so with 512 MB = 0.5 GB:
	// RAMGBMs = Duration.Milliseconds() x 512 / 1024.
	RAMGBMs int64
}

// Client is the Fly.io Sprites client used for ephemeral code execution.
// It creates one ephemeral Sprite per Exec and destroys it before
// returning, so no state persists between executions: two consecutive Exec
// calls never share a Sprite. Client is safe for concurrent use.
type Client struct {
	// backend performs the Sprite lifecycle operations. It is the official
	// sprites-go SDK in production (sdkBackend) and a stub in unit tests,
	// which is why the protocol is hidden behind this small internal
	// interface instead of being hand-implemented.
	backend spriteBackend
}

// spriteBackend is the narrow, package-internal seam around the Sprite
// lifecycle operations needed by Exec. The production implementation wraps
// the official sprites-go SDK; tests substitute a stub so the wrapper's
// orchestration logic is exercised without any network.
//
// exec returns the captured stdout/stderr and the process exit code. A
// non-zero exit code is reported on the result, not as an error, so err is
// non-nil only for real failures (timeout, transport, server error).
type spriteBackend interface {
	// create allocates a Sprite with the given name.
	create(ctx context.Context, name string) error
	// writeFile materializes content at path inside the Sprite.
	writeFile(ctx context.Context, name, path, content string) error
	// exec runs command on the Sprite, capturing stdout and stderr.
	exec(ctx context.Context, name, command string) (stdout, stderr string, exitCode int, err error)
	// destroy deletes the Sprite.
	destroy(ctx context.Context, name string) error
}

// sdkBackend adapts the official sprites-go SDK to spriteBackend. It is the
// only component in this package that touches the SDK; the WebSocket exec
// protocol is implemented and maintained upstream, not here.
type sdkBackend struct {
	client *sprites.Client
}

func (b *sdkBackend) create(ctx context.Context, name string) error {
	_, err := b.client.CreateSprite(ctx, name, nil)
	return err
}

func (b *sdkBackend) writeFile(ctx context.Context, name, path, content string) error {
	return b.client.Sprite(name).Filesystem().WriteFileContext(ctx, path, []byte(content), 0o644)
}

func (b *sdkBackend) exec(ctx context.Context, name, command string) (string, string, int, error) {
	sprite := b.client.Sprite(name)
	var stdout, stderr bytes.Buffer
	cmd := sprite.CommandContext(ctx, "bash", "-c", command)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	runErr := cmd.Run()
	code := cmd.ExitCode()

	// A non-zero exit is a normal completion, not a Go error: surface it on
	// the result's ExitCode and clear the error.
	var ee *sprites.ExitError
	if errors.As(runErr, &ee) {
		code = ee.Code
		runErr = nil
	}

	return stdout.String(), stderr.String(), code, runErr
}

func (b *sdkBackend) destroy(ctx context.Context, name string) error {
	return b.client.DeleteSprite(ctx, name)
}

// New builds a Client from cfg. It constructs an official sprites-go SDK
// client configured with cfg.APIURL and an http.Client whose overall
// per-request timeout is cfg.HTTPTimeout.
func New(cfg Config) *Client {
	timeout := cfg.HTTPTimeout
	if timeout <= 0 {
		timeout = DefaultHTTPTimeout
	}
	httpClient := &http.Client{Timeout: timeout}
	sdk := sprites.New(cfg.Token,
		sprites.WithBaseURL(cfg.APIURL),
		sprites.WithHTTPClient(httpClient),
	)
	return &Client{backend: &sdkBackend{client: sdk}}
}

// Exec creates a Sprite with a unique name, materializes req.Code, runs the
// command bound by req.Timeout, captures stdout/stderr and the exit code,
// and destroys the Sprite before returning (best-effort, even on error).
func (c *Client) Exec(ctx context.Context, req ExecRequest) (res ExecResult, err error) {
	spec, ok := languageAllowlist[normalizeLanguage(req.Language)]
	if !ok {
		return res, fmt.Errorf("%w: %q", ErrUnsupportedLanguage, sanitize(req.Language))
	}

	name, nameErr := c.newSpriteName()
	if nameErr != nil {
		return res, nameErr
	}

	timeout := req.Timeout
	if timeout <= 0 {
		timeout = DefaultExecTimeout
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	start := time.Now()

	// Registered first so that on unwind the metrics run before the
	// best-effort destroy: Duration therefore excludes the destroy call.
	defer func() {
		destroyCtx, destroyCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer destroyCancel()
		_ = c.backend.destroy(destroyCtx, name)
	}()
	defer func() {
		res.Duration = time.Since(start)
		res.CPUMs = res.Duration.Milliseconds()
		res.RAMGBMs = res.Duration.Milliseconds() * 512 / 1024 // 0.5 GB x ms
	}()

	if err := c.backend.create(runCtx, name); err != nil {
		return res, c.mapTimeout(runCtx, err)
	}
	if err := c.backend.writeFile(runCtx, name, spec.file, req.Code); err != nil {
		return res, c.mapTimeout(runCtx, err)
	}

	stdout, stderr, code, runErr := c.backend.exec(runCtx, name, spec.run)
	res.Stdout = stdout
	res.Stderr = stderr
	res.ExitCode = code
	if runErr != nil {
		return res, c.mapTimeout(runCtx, runErr)
	}
	return res, nil
}

// normalizeLanguage lowercases and trims the requested language before it
// is looked up in the allowlist.
func normalizeLanguage(lang string) string {
	return strings.ToLower(strings.TrimSpace(lang))
}

// newSpriteName generates a per-execution unique sprite name
// (envai-<24 hex chars> == 96 random bits), guaranteeing that no two Exec
// calls share a Sprite.
func (c *Client) newSpriteName() (string, error) {
	var raw [12]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("sprites: generate sprite name: %w", err)
	}
	return "envai-" + hex.EncodeToString(raw[:]), nil
}

// mapTimeout maps a failure to ErrTimeout when the execution context hit
// its deadline; other errors are returned unchanged.
func (c *Client) mapTimeout(ctx context.Context, err error) error {
	if errors.Is(err, context.DeadlineExceeded) || ctx.Err() == context.DeadlineExceeded {
		return fmt.Errorf("%w: %v", ErrTimeout, err)
	}
	return err
}

// sanitize scrubs control characters and truncates text intended for error
// messages, keeping untrusted output and server responses from polluting
// logs. The source code itself is never embedded in an error.
func sanitize(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r < 0x20 && r != '\t') || r == 0x7f {
			r = ' '
		}
		b.WriteRune(r)
		if b.Len() >= maxErrorSnippet {
			b.WriteString("...")
			break
		}
	}
	return b.String()
}
