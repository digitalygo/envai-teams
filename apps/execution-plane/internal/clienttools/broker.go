package clienttools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"
)

// Event names emitted by the Broker. They mirror docs/agent-team-protocol.md
// §10 and DRC-envai-aaas-client-tools.md ("Events on the stream"); they are
// defined here so the broker is self-contained and tests can assert them
// without importing the orchestrator.
const (
	EventToolRequest = "agent.tool.request"
	EventToolResult  = "agent.tool.result"
)

// Sentinel errors returned by Broker methods. The chat layer maps them to
// gateway-facing errors (DRC client tools §idempotency).
var (
	// ErrNotFound reports a tool-output for a call_id the broker has never
	// seen (or whose turn already ended).
	ErrNotFound = errors.New("clienttools: tool call not found")
	// ErrAlreadyResolved reports a duplicate tool-output for a call already
	// resolved (409 tool_already_resolved).
	ErrAlreadyResolved = errors.New("clienttools: tool call already resolved")
	// ErrTimedOut reports a tool-output arriving after the caller-side
	// deadline (409 tool_timed_out), even when the timer callback has not
	// fired yet.
	ErrTimedOut = errors.New("clienttools: tool call timed out")
	// ErrSignerNotConfigured reports a client tool request when no signer
	// was wired into the broker: client tools fail closed.
	ErrSignerNotConfigured = errors.New("clienttools: request signer not configured")
)

// EmitFunc emits one client tool event (agent.tool.request or
// agent.tool.result) with the agent envelope of the issuing agent. It is
// injected by the caller (the parent or child runtime loop) so events carry
// the correct agent attribution; each event is emitted exactly once.
type EmitFunc func(eventType string, payload map[string]any) error

type status int

const (
	statusPending status = iota
	statusResolved
	statusTimedOut
)

// pending is one in-flight client tool call of a turn. The result channel is
// buffered (1) so the resolver never blocks. Tombstones (resolved/timed_out)
// stay alive for the whole broker lifetime (one turn, "nessuna retention") so
// a duplicate tool-output answers the idempotency sentinels instead of 404.
type pending struct {
	callID   string
	turnID   string
	toolName string
	deadline time.Time
	status   status
	result   chan toolResult
	emit     EmitFunc
}

type toolResult struct {
	output  string
	isError bool
}

// Broker tracks the pending client tool calls of ONE chat turn: Register
// records a call, Resolve completes it (idempotently, with a deadline
// recheck) and Request orchestrates register -> sign -> emit -> wait. All
// methods are safe for concurrent use.
type Broker struct {
	signer RequestSigner
	turnID string
	now    func() time.Time

	mu      sync.Mutex
	pending map[string]*pending
}

// BrokerOption tunes a Broker.
type BrokerOption func(*Broker)

// WithBrokerClock overrides the time source used by a Broker for deadline
// checks; it is used by tests to exercise the late-output rejection without
// waiting for the real timer. (The registry package already owns WithClock.)
func WithBrokerClock(now func() time.Time) BrokerOption {
	return func(b *Broker) { b.now = now }
}

// NewBroker returns a Broker for one chat turn (turnID is the orchestrator
// completion id cmpl_<ulid>). signer may be nil; Request then fails with
// ErrSignerNotConfigured so client tools fail closed when no signer is wired.
func NewBroker(signer RequestSigner, turnID string, opts ...BrokerOption) *Broker {
	b := &Broker{
		signer:  signer,
		turnID:  turnID,
		now:     time.Now,
		pending: make(map[string]*pending),
	}
	for _, opt := range opts {
		opt(b)
	}
	return b
}

// Register records one pending client tool call and returns its entry. The
// entry must be registered BEFORE the agent.tool.request event is emitted so
// a fast client tool-output can never race the registration.
func (b *Broker) Register(callID, turnID, toolName string, deadline time.Time) *pending {
	e := &pending{
		callID:   callID,
		turnID:   turnID,
		toolName: toolName,
		deadline: deadline,
		status:   statusPending,
		result:   make(chan toolResult, 1),
	}
	b.mu.Lock()
	b.pending[callID] = e
	b.mu.Unlock()
	return e
}

// Request runs one client tool call end-to-end: it generates the tc_<ulid>
// call id, builds and signs the canonical payload (call_id, tool name and
// RFC 8785 canonicalized arguments), registers the pending call BEFORE
// emitting agent.tool.request, emits it and waits for the client result.
// The whole call runs inside one end-to-end window: the deadline is fixed
// at entry and context.WithTimeout bounds signing, emission and client wait
// alike, so slow signing, slow emission and caller cancellation are all
// covered by the same budget. A window expired before the request is
// emitted (ctx already done at entry, or expired while signing) exits with
// ctx.Err() without emitting anything and without registering a pending
// call. Once the request went out, a caller cancellation returns ctx.Err()
// without a result event, while the tool deadline itself transitions the
// call to timed_out and resumes with the tool_timeout error payload
// (isError=true). On success it returns the client output with its error
// flag; the branch resumes with that output.
func (b *Broker) Request(ctx context.Context, def Definition, args json.RawMessage, emit EmitFunc) (string, bool, error) {
	if b == nil || b.signer == nil {
		return "", false, ErrSignerNotConfigured
	}
	// The deadline is fixed at entry, before any work: timeout, slow signing
	// and cancellation share one end-to-end window.
	deadline := b.now().Add(def.Timeout)
	ctx, cancel := context.WithTimeout(ctx, def.Timeout)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return "", false, err
	}

	callID := "tc_" + newULID()
	argsObj := parsedArgs(args)
	canonicalArgs, err := CanonicalizeJSON(args)
	if err != nil || len(canonicalArgs) == 0 {
		// Malformed or empty arguments: degrade to the canonical empty
		// object so the signature stays verifiable against the emitted
		// args {} (provider arguments are expected to be a JSON object).
		canonicalArgs = []byte(`{}`)
	}
	canonical := callID + "\n" + def.Name + "\n" + string(canonicalArgs)
	sig, kid, err := b.signer.Sign(ctx, []byte(canonical))
	if err != nil {
		return "", false, fmt.Errorf("clienttools: sign tool request %s: %w", callID, err)
	}
	// Re-check the window right before the emit: if it expired while
	// signing, exit with ctx.Err() without emitting and without registering
	// a pending call (no request event, so no result event may ever pair
	// with it).
	if err := ctx.Err(); err != nil {
		return "", false, err
	}
	e := b.Register(callID, b.turnID, def.Name, deadline)
	e.emit = emit

	payload := map[string]any{
		"call_id":   callID,
		"tool_name": def.Name,
		"kind":      "client",
		"args":      argsObj,
		"signature": map[string]any{
			"alg": "EdDSA",
			"kid": kid,
			"sig": sig,
		},
	}
	if err := emit(EventToolRequest, payload); err != nil {
		// The request never went out: forget the entry (no request event,
		// so no result event must ever pair with it) and fail the branch.
		b.mu.Lock()
		delete(b.pending, callID)
		b.mu.Unlock()
		return "", false, fmt.Errorf("clienttools: emit tool request %s: %w", callID, err)
	}

	select {
	case <-ctx.Done():
		// The window expired. Caller cancellation returns ctx.Err() without
		// a result event; the tool deadline transitions the call to
		// timed_out (emitting the timeout result exactly once) and the
		// branch resumes with the timeout output.
		if !errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return "", false, ctx.Err()
		}
		res, ok := b.expire(e)
		if ok {
			return res.output, res.isError, nil
		}
		// Another path (Resolve) already transitioned the call (resolved or
		// timed out): its result is already on the channel.
		select {
		case res := <-e.result:
			return res.output, res.isError, nil
		default:
			return "", false, ctx.Err()
		}
	case res := <-e.result:
		return res.output, res.isError, nil
	}
}

// Resolve completes a pending client tool call with the client output,
// emitting agent.tool.result and waking the waiter exactly once. The
// transition is atomic under lock WITH a deadline recheck: an output that
// arrives after the deadline is rejected (the call transitions to
// timed_out, the timeout result is emitted and ErrTimedOut is returned)
// even when the timer callback is still in flight.
func (b *Broker) Resolve(callID, output string, isError bool) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	e, ok := b.pending[callID]
	if !ok {
		return ErrNotFound
	}
	switch e.status {
	case statusResolved:
		return ErrAlreadyResolved
	case statusTimedOut:
		return ErrTimedOut
	}
	if !b.now().Before(e.deadline) {
		// Late output: not accepted. Transition to timed_out and emit the
		// timeout result (the timer callback, when it eventually fires,
		// observes timed_out and stays silent).
		e.status = statusTimedOut
		res := timeoutResult()
		e.result <- res
		e.emitResult(res)
		return ErrTimedOut
	}
	e.status = statusResolved
	e.result <- toolResult{output: output, isError: isError}
	e.emitResult(toolResult{output: output, isError: isError})
	return nil
}

// expire performs the pending->timed_out transition for e when its deadline
// has passed, emitting the timeout agent.tool.result exactly once and waking
// the waiter. ok reports whether THIS call performed the transition; a false
// return means another path (Resolve) already resolved or timed the call out
// and the waiter result is already on the channel.
func (b *Broker) expire(e *pending) (toolResult, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if e.status != statusPending {
		return toolResult{}, false
	}
	if b.now().Before(e.deadline) {
		return toolResult{}, false
	}
	e.status = statusTimedOut
	res := timeoutResult()
	e.result <- res
	e.emitResult(res)
	return res, true
}

// CancelTurn drops every pending call of the turn WITHOUT emitting anything:
// blocked waiters exit via their context cancellation (the runtime cancels
// the turn context right after the terminal event). It is called by the chat
// when the turn ends.
func (b *Broker) CancelTurn() {
	b.mu.Lock()
	b.pending = make(map[string]*pending)
	b.mu.Unlock()
}

// emitResult emits the agent.tool.result event of a transition, best-effort:
// an emission failure (broken stream) is dropped because the waiter is
// already being released with the result and the turn fails on its next emit
// anyway. Callers hold b.mu: the emit callback (injected by the parent/child
// loop) never re-enters the broker, so holding the broker lock is safe.
func (e *pending) emitResult(res toolResult) {
	if e.emit == nil {
		return
	}
	_ = e.emit(EventToolResult, map[string]any{
		"call_id":  e.callID,
		"output":   res.output,
		"is_error": res.isError,
	})
}

// timeoutResult is the auto-emitted result of a timed-out client tool call
// (DRC client tools §tool timeout): output is a JSON string (double-encoded,
// matching the OpenAI/ATP convention) and the error flag is set.
func timeoutResult() toolResult {
	return toolResult{
		output:  `{"code":"tool_timeout","message":"Client tool output was not received before the deadline"}`,
		isError: true,
	}
}

// parsedArgs returns the tool arguments as a JSON object for the
// agent.tool.request payload; invalid or non-object arguments degrade to an
// empty object so the event always carries an object.
func parsedArgs(raw json.RawMessage) map[string]any {
	var args map[string]any
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &args)
	}
	if args == nil {
		return map[string]any{}
	}
	return args
}
