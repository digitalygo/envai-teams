package sprites

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// Session is a Sprite sandbox reused across Exec calls for the lifetime of
// one subagent session. The Sprite is created lazily on the first
// successful Exec and reused by every subsequent Exec call; Close destroys
// it when the session ends. A failed create leaves the session retryable
// (the next Exec attempts the creation again); a failed write or exec keeps
// the Sprite alive so later calls can continue. Exec never destroys the
// Sprite: Close owns the teardown. A Session serializes Exec calls on an
// internal mutex and is not intended for concurrent use, matching the
// orchestrator's one child loop per session.
type Session struct {
	client *Client

	mu   sync.Mutex
	name string // sprite name; "" until the first successful create

	// now is the injectable clock used for the powered-on billing window
	// (create and close timestamps, live now while open). Defaults to
	// time.Now; tests override it to drive time deterministically.
	now func() time.Time

	created time.Time // set when backend.create succeeds; zero until then
	closed  time.Time // set by Close when a Sprite was destroyed; zero until then
}

// StartSession returns a Session bound to c. It performs no network calls:
// the Sprite is created lazily on the first Exec. The error return is kept
// for interface symmetry and is always nil.
func (c *Client) StartSession(context.Context) (*Session, error) {
	return &Session{client: c, now: time.Now}, nil
}

// Exec runs one command on the session Sprite with the same semantics as
// Client.Exec: language allowlist, per-call timeout, stdout/stderr capture,
// ExitError mapping and the CPUMs/RAMGBMs pricing metrics. On the first call
// the Sprite is created with a fresh random name; every subsequent call
// reuses the same Sprite (writeFile + exec only, no create, no destroy).
func (s *Session) Exec(ctx context.Context, req ExecRequest) (res ExecResult, err error) {
	spec, ok := languageAllowlist[normalizeLanguage(req.Language)]
	if !ok {
		return res, fmt.Errorf("%w: %q", ErrUnsupportedLanguage, sanitize(req.Language))
	}

	timeout := req.Timeout
	if timeout <= 0 {
		timeout = DefaultExecTimeout
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	s.mu.Lock()
	defer s.mu.Unlock()

	start := time.Now()

	name := s.name
	if name == "" {
		n, nameErr := s.client.newSpriteName()
		if nameErr != nil {
			return res, nameErr
		}
		name = n
		if err := s.client.backend.create(runCtx, name); err != nil {
			return res, s.client.mapTimeout(runCtx, err)
		}
		// Only a successful create pins the name: a failed create leaves
		// the session retryable, so the next Exec tries the creation again.
		s.name = name
		s.created = s.now()
	}

	if err := s.client.backend.writeFile(runCtx, name, spec.file, req.Code); err != nil {
		return res, s.client.mapTimeout(runCtx, err)
	}

	stdout, stderr, code, runErr := s.client.backend.exec(runCtx, name, spec.run)
	res.Stdout = stdout
	res.Stderr = stderr
	res.ExitCode = code
	res.Duration = time.Since(start)
	res.CPUMs = res.Duration.Milliseconds()
	res.RAMGBMs = res.Duration.Milliseconds() * 512 / 1024
	if runErr != nil {
		return res, s.client.mapTimeout(runCtx, runErr)
	}
	return res, nil
}

// Close destroys the session Sprite best-effort with a single attempt and
// clears the stored name, so repeated Close calls (and Close on a session
// that never created a Sprite) are no-ops returning nil. The caller
// supplies the timeout context: cleanup must not depend on a cancelled
// child context.
func (s *Session) Close(ctx context.Context) error {
	s.mu.Lock()
	name := s.name
	s.name = ""
	if name != "" && s.closed.IsZero() {
		// Powered-on time ends when Close tears the Sprite down; recorded
		// before destroy so the destroy latency is not billed.
		s.closed = s.now()
	}
	s.mu.Unlock()
	if name == "" {
		return nil
	}
	return s.client.backend.destroy(ctx, name)
}

// PoweredMS returns the billed powered-on milliseconds of the session
// sandbox: the wall time from the successful Sprite create to Close (or to
// now while the Sprite is still open), floored at 0. It returns 0 when no
// Sprite was ever created, e.g. a session closed without any Exec call.
func (s *Session) PoweredMS() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.created.IsZero() {
		return 0
	}
	end := s.closed
	if end.IsZero() {
		end = s.now()
	}
	if ms := end.Sub(s.created).Milliseconds(); ms > 0 {
		return ms
	}
	return 0
}
