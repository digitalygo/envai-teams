package clienttools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeSigner is a scripted RequestSigner recording the canonical payloads it
// signs.
type fakeSigner struct {
	mu       sync.Mutex
	sig      string
	kid      string
	err      error
	payloads []string
}

func (f *fakeSigner) Sign(_ context.Context, canonicalPayload []byte) (string, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.payloads = append(f.payloads, string(canonicalPayload))
	return f.sig, f.kid, f.err
}

func (f *fakeSigner) SignedPayloads() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.payloads...)
}

// fakeEmit records emitted client tool events.
type fakeEmit struct {
	mu     sync.Mutex
	calls  []emitCall
	failOn string // event type whose emission fails
}

type emitCall struct {
	typ     string
	payload map[string]any
}

func (f *fakeEmit) emit(typ string, payload map[string]any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failOn == typ {
		return errors.New("sink closed")
	}
	f.calls = append(f.calls, emitCall{typ: typ, payload: cloneMap(payload)})
	return nil
}

func (f *fakeEmit) Events() []emitCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]emitCall(nil), f.calls...)
}

func cloneMap(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		switch t := v.(type) {
		case map[string]any:
			out[k] = cloneMap(t)
		case []any:
			cp := make([]any, len(t))
			copy(cp, t)
			out[k] = cp
		default:
			out[k] = v
		}
	}
	return out
}

// fakeClock is a controllable time source for deadline tests.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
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

func testDefinition(name string, timeout time.Duration) Definition {
	return Definition{
		Name:        name,
		Description: "desc " + name,
		Parameters:  json.RawMessage(`{"type":"object","properties":{"to":{"type":"string"}}}`),
		Timeout:     timeout,
	}
}

// ctxAwareSigner is a RequestSigner that blocks until its context is done
// and only then returns success, used to exercise the window checks of
// Broker.Request around the signing step.
type ctxAwareSigner struct {
	sig, kid string
	entered  chan struct{} // closed when Sign is called
	released chan struct{} // closed when Sign returns
}

func (s *ctxAwareSigner) Sign(ctx context.Context, _ []byte) (string, string, error) {
	close(s.entered)
	<-ctx.Done()
	close(s.released)
	return s.sig, s.kid, nil
}

// slowSigner is a RequestSigner whose signing step takes a fixed delay,
// used to exercise a signing step that alone exceeds the request window.
type slowSigner struct {
	sig, kid string
	delay    time.Duration
}

func (s *slowSigner) Sign(_ context.Context, _ []byte) (string, string, error) {
	time.Sleep(s.delay)
	return s.sig, s.kid, nil
}

// runRequestCtx runs Broker.Request in a goroutine with the given context
// and returns its result.
func runRequestCtx(t *testing.T, ctx context.Context, b *Broker, def Definition, args json.RawMessage, emit EmitFunc) <-chan requestOutcome {
	t.Helper()
	ch := make(chan requestOutcome, 1)
	go func() {
		out, isErr, err := b.Request(ctx, def, args, emit)
		ch <- requestOutcome{out: out, isError: isErr, err: err}
	}()
	return ch
}

// runRequest runs Broker.Request in a goroutine and returns its result.
func runRequest(t *testing.T, b *Broker, def Definition, args json.RawMessage, emit EmitFunc) <-chan requestOutcome {
	t.Helper()
	return runRequestCtx(t, context.Background(), b, def, args, emit)
}

type requestOutcome struct {
	out     string
	isError bool
	err     error
}

func eventsOfType(evs []emitCall, typ string) []emitCall {
	var out []emitCall
	for _, e := range evs {
		if e.typ == typ {
			out = append(out, e)
		}
	}
	return out
}

// callIDFromRequest extracts the call_id of the first request event.
func callIDFromRequest(t *testing.T, emit *fakeEmit) string {
	t.Helper()
	for _, e := range emit.Events() {
		if e.typ == EventToolRequest {
			id, _ := e.payload["call_id"].(string)
			return id
		}
	}
	t.Fatal("no agent.tool.request event emitted")
	return ""
}

// waitForRequestCallID polls the fake emit until the request event appears
// and returns its call id (the emission happens in a goroutine).
func waitForRequestCallID(t *testing.T, emit *fakeEmit) string {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if evs := eventsOfType(emit.Events(), EventToolRequest); len(evs) == 1 {
			id, _ := evs[0].payload["call_id"].(string)
			if id != "" {
				return id
			}
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("no agent.tool.request event appeared")
	return ""
}

// waitForRequestPayload polls the fake emit until the request event appears
// and returns its payload.
func waitForRequestPayload(t *testing.T, emit *fakeEmit) map[string]any {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if evs := eventsOfType(emit.Events(), EventToolRequest); len(evs) >= 1 {
			return evs[0].payload
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("no agent.tool.request event appeared")
	return nil
}

const (
	brokerTestSig = "c2lnbmF0dXJl"
	brokerTestKID = "sig_01ARZ3NDEKTSV4RRFFQ69G5FAV"
)

func newTestBroker(signer RequestSigner, opts ...BrokerOption) *Broker {
	return NewBroker(signer, "cmpl_01ARZ3NDEKTSV4RRFFQ69G5FAV", opts...)
}

// TestRequestResolveRoundTrip covers the happy path: the request event is
// emitted exactly once with the full payload (call_id tc_<ulid>, tool_name,
// kind client, parsed args, signature alg/kid/sig), the canonical payload
// covers call_id + tool_name + canonical args, and Resolve delivers the
// output to the waiter and emits the result event exactly once.
func TestRequestResolveRoundTrip(t *testing.T) {
	t.Parallel()
	signer := &fakeSigner{sig: brokerTestSig, kid: brokerTestKID}
	emit := &fakeEmit{}
	b := newTestBroker(signer)

	args := json.RawMessage(`{"to":"a@b.c","subject":"hi"}`)
	resCh := runRequest(t, b, testDefinition("send_email", time.Hour), args, emit.emit)

	// The request event is emitted exactly once, before the timer starts.
	req := waitForRequestPayload(t, emit)
	if n := len(eventsOfType(emit.Events(), EventToolRequest)); n != 1 {
		t.Fatalf("agent.tool.request count = %d, want 1", n)
	}
	callID, _ := req["call_id"].(string)
	if !strings.HasPrefix(callID, "tc_") || len(callID) != 29 {
		t.Errorf("call_id = %q, want tc_<ulid> with 29 chars", callID)
	}
	if req["tool_name"] != "send_email" || req["kind"] != "client" {
		t.Errorf("request payload = %v, want tool_name/kind client", req)
	}
	gotArgs, ok := req["args"].(map[string]any)
	if !ok || gotArgs["to"] != "a@b.c" || gotArgs["subject"] != "hi" {
		t.Errorf("request args = %v, want the parsed object", req["args"])
	}
	sig, ok := req["signature"].(map[string]any)
	if !ok {
		t.Fatal("request signature missing")
	}
	if sig["alg"] != "EdDSA" || sig["kid"] != brokerTestKID || sig["sig"] != brokerTestSig {
		t.Errorf("signature = %v, want alg EdDSA / kid %s / sig %s", sig, brokerTestKID, brokerTestSig)
	}

	// The signer received exactly the canonical payload.
	payloads := signer.SignedPayloads()
	if len(payloads) != 1 {
		t.Fatalf("signed payload count = %d, want 1", len(payloads))
	}
	wantCanonical := callID + "\n" + "send_email" + "\n" + `{"subject":"hi","to":"a@b.c"}`
	if payloads[0] != wantCanonical {
		t.Errorf("canonical payload = %q, want %q", payloads[0], wantCanonical)
	}

	// Resolve wakes the waiter with the output.
	if err := b.Resolve(callID, `{"sent":true}`, false); err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	select {
	case res := <-resCh:
		if res.out != `{"sent":true}` || res.isError || res.err != nil {
			t.Errorf("Request() = (%q, %v, %v), want the client output", res.out, res.isError, res.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Request() never returned after Resolve")
	}

	results := eventsOfType(emit.Events(), EventToolResult)
	if len(results) != 1 {
		t.Fatalf("agent.tool.result count = %d, want 1", len(results))
	}
	res := results[0].payload
	if res["call_id"] != callID || res["output"] != `{"sent":true}` || res["is_error"] != false {
		t.Errorf("result payload = %v, want call_id/output/is_error", res)
	}
}

// TestResolveIdempotency covers the duplicate and unknown paths: a second
// Resolve answers ErrAlreadyResolved (409), an unknown call_id answers
// ErrNotFound (404).
func TestResolveIdempotency(t *testing.T) {
	t.Parallel()
	b := newTestBroker(&fakeSigner{sig: "s", kid: "k"})
	e := b.Register("tc_01", "cmpl_1", "send_email", time.Now().Add(time.Hour))
	e.emit = (&fakeEmit{}).emit

	if err := b.Resolve("tc_01", "out", false); err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	if err := b.Resolve("tc_01", "out2", false); !errors.Is(err, ErrAlreadyResolved) {
		t.Errorf("second Resolve() error = %v, want ErrAlreadyResolved", err)
	}
	if err := b.Resolve("tc_unknown", "out", false); !errors.Is(err, ErrNotFound) {
		t.Errorf("Resolve(unknown) error = %v, want ErrNotFound", err)
	}
}

// TestRequestTimeout covers the timeout outcome with the real clock: no
// tool-output arrives, the timer fires, the waiter resumes with the
// tool_timeout error payload and exactly one result event is emitted.
func TestRequestTimeout(t *testing.T) {
	t.Parallel()
	signer := &fakeSigner{sig: brokerTestSig, kid: brokerTestKID}
	emit := &fakeEmit{}
	b := newTestBroker(signer)

	resCh := runRequest(t, b, testDefinition("send_email", 30*time.Millisecond), json.RawMessage(`{}`), emit.emit)
	select {
	case res := <-resCh:
		if !res.isError {
			t.Error("Request() isError = false, want true on timeout")
		}
		wantOut := `{"code":"tool_timeout","message":"Client tool output was not received before the deadline"}`
		if res.out != wantOut {
			t.Errorf("Request() output = %q, want %q", res.out, wantOut)
		}
		if res.err != nil {
			t.Errorf("Request() err = %v, want nil (the branch resumes with the error output)", res.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Request() never timed out")
	}

	if n := len(eventsOfType(emit.Events(), EventToolRequest)); n != 1 {
		t.Errorf("agent.tool.request count = %d, want 1", n)
	}
	results := eventsOfType(emit.Events(), EventToolResult)
	if len(results) != 1 {
		t.Fatalf("agent.tool.result count = %d, want 1", len(results))
	}
	if results[0].payload["is_error"] != true {
		t.Errorf("timeout result is_error = %v, want true", results[0].payload["is_error"])
	}
	if !strings.Contains(results[0].payload["output"].(string), "tool_timeout") {
		t.Errorf("timeout result output = %v, want tool_timeout payload", results[0].payload["output"])
	}

	// The tombstone survives: a late Resolve answers the timed-out sentinel.
	callID := callIDFromRequest(t, emit)
	if err := b.Resolve(callID, "late", false); !errors.Is(err, ErrTimedOut) {
		t.Errorf("Resolve() after timeout error = %v, want ErrTimedOut", err)
	}
	// No second result event from the rejected resolve.
	if n := len(eventsOfType(emit.Events(), EventToolResult)); n != 1 {
		t.Errorf("agent.tool.result count after late resolve = %d, want 1", n)
	}
}

// TestResolveWinsBeforeDeadline covers the race outcome where the resolve
// lands before the deadline: the client output is delivered, the deadline
// recheck accepts it and the timer never fires.
func TestResolveWinsBeforeDeadline(t *testing.T) {
	t.Parallel()
	clock := &fakeClock{t: time.Date(2026, 8, 25, 12, 0, 0, 0, time.UTC)}
	signer := &fakeSigner{sig: brokerTestSig, kid: brokerTestKID}
	emit := &fakeEmit{}
	b := newTestBroker(signer, WithBrokerClock(clock.now))

	resCh := runRequest(t, b, testDefinition("send_email", time.Hour), json.RawMessage(`{}`), emit.emit)
	callID := waitForRequestCallID(t, emit)
	if err := b.Resolve(callID, `{"sent":true}`, false); err != nil {
		t.Fatalf("Resolve() before deadline error = %v", err)
	}
	select {
	case res := <-resCh:
		if res.out != `{"sent":true}` || res.isError {
			t.Errorf("Request() = (%q, %v), want the client output", res.out, res.isError)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Request() never returned")
	}
	if n := len(eventsOfType(emit.Events(), EventToolResult)); n != 1 {
		t.Errorf("agent.tool.result count = %d, want 1", n)
	}
}

// TestResolveLateOutputRejected covers the deadline recheck in Resolve: an
// output arriving after the deadline is rejected with ErrTimedOut even when
// the timer callback has not fired yet (fake clock), the waiter resumes with
// the timeout result (never the client output) and exactly one result event
// is emitted.
func TestResolveLateOutputRejected(t *testing.T) {
	t.Parallel()
	clock := &fakeClock{t: time.Date(2026, 8, 25, 12, 0, 0, 0, time.UTC)}
	signer := &fakeSigner{sig: brokerTestSig, kid: brokerTestKID}
	emit := &fakeEmit{}
	b := newTestBroker(signer, WithBrokerClock(clock.now))

	// The real timer runs for an hour: it never fires during the test, only
	// the deadline recheck of Resolve decides.
	resCh := runRequest(t, b, testDefinition("send_email", time.Hour), json.RawMessage(`{}`), emit.emit)
	callID := waitForRequestCallID(t, emit)

	clock.advance(2 * time.Hour)
	if err := b.Resolve(callID, "late-output", false); !errors.Is(err, ErrTimedOut) {
		t.Fatalf("Resolve() after deadline error = %v, want ErrTimedOut", err)
	}

	select {
	case res := <-resCh:
		if res.out == "late-output" {
			t.Error("Request() delivered the late client output, want the timeout result")
		}
		if !res.isError || !strings.Contains(res.out, "tool_timeout") {
			t.Errorf("Request() = (%q, %v), want the tool_timeout error output", res.out, res.isError)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Request() never returned after the rejected resolve")
	}

	results := eventsOfType(emit.Events(), EventToolResult)
	if len(results) != 1 {
		t.Fatalf("agent.tool.result count = %d, want exactly 1 (the timeout, emitted by the rejecting Resolve)", len(results))
	}
	if results[0].payload["output"].(string) == "late-output" {
		t.Error("result event carries the late client output, want the timeout payload")
	}
	if results[0].payload["is_error"] != true {
		t.Error("result event is_error = false, want true")
	}
}

func TestResolveTimeoutRace(t *testing.T) {
	t.Parallel()
	for i := 0; i < 20; i++ {
		clock := &fakeClock{t: time.Date(2026, 8, 25, 12, 0, 0, 0, time.UTC)}
		signer := &fakeSigner{sig: brokerTestSig, kid: brokerTestKID}
		emit := &fakeEmit{}
		b := newTestBroker(signer, WithBrokerClock(clock.now))
		requestEmitted := make(chan string, 1)
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		resCh := runRequestCtx(t, ctx, b, testDefinition("send_email", time.Hour), json.RawMessage(`{}`), func(typ string, payload map[string]any) error {
			if err := emit.emit(typ, payload); err != nil {
				return err
			}
			if typ == EventToolRequest {
				requestEmitted <- payload["call_id"].(string)
			}
			return nil
		})
		var callID string
		select {
		case callID = <-requestEmitted:
		case <-time.After(5 * time.Second):
			t.Fatal("request event was not emitted")
		}
		b.mu.Lock()
		entry := b.pending[callID]
		b.mu.Unlock()
		if entry == nil {
			t.Fatal("request was emitted before registration")
		}
		ready := make(chan struct{}, 2)
		start := make(chan struct{})
		resolved := make(chan error, 1)
		expired := make(chan bool, 1)
		go func() {
			ready <- struct{}{}
			<-start
			resolved <- b.Resolve(callID, `{"sent":true}`, false)
		}()
		go func() {
			ready <- struct{}{}
			<-start
			clock.advance(time.Hour)
			_, changed := b.expire(entry)
			expired <- changed
		}()
		<-ready
		<-ready
		close(start)
		var resolveErr error
		var expiryWon bool
		select {
		case resolveErr = <-resolved:
		case <-time.After(5 * time.Second):
			t.Fatal("Resolve never returned")
		}
		select {
		case expiryWon = <-expired:
		case <-time.After(5 * time.Second):
			t.Fatal("expire never returned")
		}
		var result requestOutcome
		select {
		case result = <-resCh:
		case <-time.After(5 * time.Second):
			t.Fatal("Request never returned")
		}
		cancel()
		if result.err != nil {
			t.Fatalf("Request error = %v", result.err)
		}
		b.mu.Lock()
		finalStatus := entry.status
		b.mu.Unlock()
		switch {
		case resolveErr == nil:
			if expiryWon || finalStatus != statusResolved || result.isError || result.out != `{"sent":true}` {
				t.Fatalf("resolution disagrees with waiter/expiry: changed=%v status=%v result=%+v", expiryWon, finalStatus, result)
			}
		case errors.Is(resolveErr, ErrTimedOut):
			if finalStatus != statusTimedOut || !result.isError || result.out != timeoutResult().output {
				t.Fatalf("timeout disagrees with waiter: status=%v result=%+v", finalStatus, result)
			}
		default:
			t.Fatalf("unexpected Resolve error: %v", resolveErr)
		}
		requests := eventsOfType(emit.Events(), EventToolRequest)
		results := eventsOfType(emit.Events(), EventToolResult)
		if len(requests) != 1 || len(results) != 1 {
			t.Fatalf("iteration %d: request/result event counts = %d/%d, want 1/1", i, len(requests), len(results))
		}
		if results[0].payload["output"] != result.out || results[0].payload["is_error"] != result.isError || results[0].payload["call_id"] != callID {
			t.Fatalf("event disagrees with settled result: %+v / %+v", results[0].payload, result)
		}
	}
}

func TestRequestWaitsForInFlightResolvePublish(t *testing.T) {
	t.Parallel()
	signer := &fakeSigner{sig: brokerTestSig, kid: brokerTestKID}
	requestID := make(chan string, 1)
	resultEntered := make(chan struct{})
	resultRelease := make(chan struct{})
	var once sync.Once
	resultCount := 0
	emit := func(typ string, payload map[string]any) error {
		switch typ {
		case EventToolRequest:
			id, _ := payload["call_id"].(string)
			requestID <- id
		case EventToolResult:
			resultCount++
			once.Do(func() { close(resultEntered) })
			<-resultRelease
		}
		return nil
	}
	b := newTestBroker(signer)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	resCh := runRequestCtx(t, ctx, b, testDefinition("send_email", time.Hour), json.RawMessage(`{}`), emit)
	callID := <-requestID

	resolved := make(chan error, 1)
	go func() { resolved <- b.Resolve(callID, `{"ok":true}`, false) }()
	<-resultEntered
	<-ctx.Done()
	close(resultRelease)

	select {
	case res := <-resCh:
		if res.err != nil {
			t.Fatalf("Request() err = %v, want the in-flight resolved output", res.err)
		}
		if res.out != `{"ok":true}` || res.isError {
			t.Errorf("Request() = (%q, %v), want the client output", res.out, res.isError)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Request() never returned after the in-flight publication")
	}
	if err := <-resolved; err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	if resultCount != 1 {
		t.Errorf("result emissions = %d, want exactly 1", resultCount)
	}
}

// TestCancelTurnReleasesWaiterWithoutEvents covers the turn cancellation
// path: CancelTurn drops the pending calls without emitting anything and the
// waiter exits via its cancelled context (no result event, no timeout).
func TestCancelTurnReleasesWaiterWithoutEvents(t *testing.T) {
	t.Parallel()
	signer := &fakeSigner{sig: brokerTestSig, kid: brokerTestKID}
	emit := &fakeEmit{}
	b := newTestBroker(signer)

	ctx, cancel := context.WithCancel(context.Background())
	out := make(chan requestOutcome, 1)
	go func() {
		o, isErr, err := b.Request(ctx, testDefinition("send_email", time.Hour), json.RawMessage(`{}`), emit.emit)
		out <- requestOutcome{out: o, isError: isErr, err: err}
	}()
	waitForRequestCallID(t, emit)

	b.CancelTurn()
	cancel()

	select {
	case res := <-out:
		if !errors.Is(res.err, context.Canceled) {
			t.Errorf("Request() err = %v, want context.Canceled", res.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Request() never exited after CancelTurn + ctx cancel")
	}

	// The request event went out exactly once; no result event at all.
	if n := len(eventsOfType(emit.Events(), EventToolRequest)); n != 1 {
		t.Errorf("agent.tool.request count = %d, want 1", n)
	}
	if n := len(eventsOfType(emit.Events(), EventToolResult)); n != 0 {
		t.Errorf("agent.tool.result count = %d, want 0 on cancellation", n)
	}
	// The cleared broker answers 404 for the old call.
	if err := b.Resolve("tc_x", "o", false); !errors.Is(err, ErrNotFound) {
		t.Errorf("Resolve() after CancelTurn error = %v, want ErrNotFound", err)
	}
}

// TestRequestEmitFailure covers a broken stream at request time: the entry
// is forgotten (the client never saw the request, so no result may ever
// pair with it) and the branch fails with the emit error.
func TestRequestEmitFailure(t *testing.T) {
	t.Parallel()
	b := newTestBroker(&fakeSigner{sig: "s", kid: "k"})
	emit := &fakeEmit{failOn: EventToolRequest}

	out, isErr, err := b.Request(context.Background(), testDefinition("send_email", time.Hour), json.RawMessage(`{}`), emit.emit)
	if err == nil || !strings.Contains(err.Error(), "emit tool request") {
		t.Fatalf("Request() err = %v, want the emit error wrapped", err)
	}
	if out != "" || isErr {
		t.Errorf("Request() = (%q, %v), want empty on emit failure", out, isErr)
	}
	if n := len(emit.Events()); n != 0 {
		t.Errorf("emitted events = %d, want 0 (the emission failed)", n)
	}
	if err := b.Resolve("tc_whatever", "o", false); !errors.Is(err, ErrNotFound) {
		t.Errorf("Resolve() after failed emission error = %v, want ErrNotFound", err)
	}
}

// TestSignerNotConfigured verifies client tools fail closed without a signer.
func TestSignerNotConfigured(t *testing.T) {
	t.Parallel()
	b := newTestBroker(nil)
	_, _, err := b.Request(context.Background(), testDefinition("send_email", time.Hour), json.RawMessage(`{}`), (&fakeEmit{}).emit)
	if !errors.Is(err, ErrSignerNotConfigured) {
		t.Errorf("Request() error = %v, want ErrSignerNotConfigured", err)
	}
}

// TestCanonicalPayloadCoversArgs verifies the canonical payload signed by the
// broker covers call_id + tool_name + canonicalized args (jcs.go owns the
// CanonicalizeJSON implementation and its tests).

// TestRequestContextAlreadyDone verifies a caller context already cancelled
// at entry aborts Request before any work: no signing, no event, no pending
// registration.
func TestRequestContextAlreadyDone(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	signer := &fakeSigner{sig: brokerTestSig, kid: brokerTestKID}
	emit := &fakeEmit{}
	b := newTestBroker(signer)

	_, _, err := b.Request(ctx, testDefinition("send_email", time.Hour), json.RawMessage(`{}`), emit.emit)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Request() err = %v, want context.Canceled", err)
	}
	if n := len(signer.SignedPayloads()); n != 0 {
		t.Errorf("signed payloads = %d, want 0 (no signing after cancellation)", n)
	}
	if n := len(emit.Events()); n != 0 {
		t.Errorf("emitted events = %d, want 0", n)
	}
}

// TestRequestContextExpiredBetweenSignAndEmit verifies the re-check right
// before the emit: a context cancelled while the signing step is in flight
// makes Request exit with ctx.Err() without emitting agent.tool.request and
// without registering a pending call, so the cancelled request can never be
// resolved or answered.
func TestRequestContextExpiredBetweenSignAndEmit(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	signer := &ctxAwareSigner{sig: brokerTestSig, kid: brokerTestKID, entered: make(chan struct{}), released: make(chan struct{})}
	emit := &fakeEmit{}
	b := newTestBroker(signer)

	resCh := runRequestCtx(t, ctx, b, testDefinition("send_email", time.Hour), json.RawMessage(`{}`), emit.emit)
	// Cancel while the signing step is blocked on the context: Sign returns
	// success only after the cancellation, so the pre-emit re-check is the
	// path that must reject the request.
	<-signer.entered
	cancel()

	select {
	case res := <-resCh:
		if !errors.Is(res.err, context.Canceled) {
			t.Errorf("Request() err = %v, want context.Canceled", res.err)
		}
		if res.out != "" || res.isError {
			t.Errorf("Request() = (%q, %v), want empty output", res.out, res.isError)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Request() never returned after the mid-sign cancellation")
	}
	<-signer.released

	if n := len(emit.Events()); n != 0 {
		t.Errorf("emitted events = %d, want 0 (the request never went out)", n)
	}
	if n := len(b.pending); n != 0 {
		t.Errorf("pending calls = %d, want 0 (nothing registered)", n)
	}
}

// TestRequestSignerSlowExceedsWindow verifies the end-to-end window: a
// signing step that alone takes longer than def.Timeout blows the budget, so
// the request is never emitted and Request exits with the deadline error.
func TestRequestSignerSlowExceedsWindow(t *testing.T) {
	t.Parallel()

	signer := &slowSigner{sig: brokerTestSig, kid: brokerTestKID, delay: 200 * time.Millisecond}
	emit := &fakeEmit{}
	b := newTestBroker(signer)

	_, _, err := b.Request(context.Background(), testDefinition("send_email", 30*time.Millisecond), json.RawMessage(`{}`), emit.emit)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Request() err = %v, want context.DeadlineExceeded", err)
	}
	if n := len(emit.Events()); n != 0 {
		t.Errorf("emitted events = %d, want 0 (window expired during signing)", n)
	}
	if n := len(b.pending); n != 0 {
		t.Errorf("pending calls = %d, want 0 (nothing registered)", n)
	}
}

func TestScopedResolutionDistinguishesRealErrorTimeoutAndDetached(t *testing.T) {
	for _, test := range []struct {
		name                                                  string
		scoped, clientError, timeout, cancel, emitError, want bool
	}{
		{name: "success", scoped: true, want: true},
		{name: "actual client error", scoped: true, clientError: true, want: true},
		{name: "late response", scoped: true, timeout: true},
		{name: "caller cancellation", scoped: true, cancel: true},
		{name: "emission failure", scoped: true, emitError: true},
		{name: "detached response", clientError: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			signer := &fakeSigner{sig: brokerTestSig, kid: brokerTestKID}
			clock := &fakeClock{t: time.Now()}
			b := newTestBroker(signer, WithBrokerClock(clock.now))
			if test.scoped {
				b = NewForegroundBroker(signer, "cht_01ARZ3NDEKTSV4RRFFQ69G5FAV", "cmpl_01ARZ3NDEKTSV4RRFFQ69G5FAV", WithBrokerClock(clock.now))
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			out, isError, resolved, err := b.RequestWithResolution(ctx, testDefinition("send_email", time.Second), json.RawMessage(`{}`), func(typ string, payload map[string]any) error {
				if typ != EventToolRequest {
					return nil
				}
				if test.emitError {
					return errors.New("fixture emission failure")
				}
				if test.cancel {
					cancel()
					return nil
				}
				if test.timeout {
					clock.advance(2 * time.Second)
				}
				resolveErr := b.Resolve(payload["call_id"].(string), `{"status":"fixture"}`, test.clientError)
				if test.timeout {
					if !errors.Is(resolveErr, ErrTimedOut) {
						t.Fatal("late response accepted")
					}
				} else if resolveErr != nil {
					t.Fatal(resolveErr)
				}
				return nil
			})
			if resolved != test.want {
				t.Fatalf("actual scoped resolution=%v want %v", resolved, test.want)
			}
			if test.cancel || test.emitError {
				if err == nil {
					t.Fatal("missing request failure")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if test.timeout {
				if !isError || !strings.Contains(out, "tool_timeout") {
					t.Fatal("wrong timeout result")
				}
			} else if isError != test.clientError {
				t.Fatal("client error flag changed")
			}
		})
	}
}
