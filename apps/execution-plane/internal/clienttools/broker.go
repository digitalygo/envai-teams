package clienttools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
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

const (
	ScopedSignatureVersion          = 1
	ClientToolScopeSignatureFeature = "client_tool_scope_signature_v1"
	scopedPreimagePrefix            = "envai-teams:client-tool:scope:v1\n"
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

	ErrScopedCoordinatesInvalid = errors.New("clienttools: scoped signature coordinates invalid")
	ErrScopedArgsInvalid        = errors.New("clienttools: scoped arguments invalid")
)

// EmitFunc emits one client tool event (agent.tool.request or
// agent.tool.result) with the agent envelope of the issuing agent. It is
// injected by the caller (the parent or child runtime loop) so events carry
// the correct agent attribution; each event is emitted exactly once.
type EmitFunc func(eventType string, payload map[string]any) error

type status int

const (
	statusPending status = iota
	statusResolving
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
	settled  chan struct{}
	emit     EmitFunc
	policy   PIIPolicy
	selected PIISelection
	ctx      context.Context
	protect  func(context.Context, string) (string, error)
	validate func(string) error
}

type toolResult struct {
	output   string
	isError  bool
	resolved bool // Actual accepted client response, not a local timeout.
}

// Broker tracks the pending client tool calls of ONE chat turn: Register
// records a call, Resolve completes it (idempotently, with a deadline
// recheck) and Request orchestrates register -> sign -> emit -> wait. All
// methods are safe for concurrent use.
type Broker struct {
	signer RequestSigner
	chatID string
	turnID string
	scoped bool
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

func NewForegroundBroker(signer RequestSigner, chatID string, turnID string, opts ...BrokerOption) *Broker {
	b := NewBroker(signer, turnID, opts...)
	b.chatID = chatID
	b.scoped = true
	return b
}

func validScopedID(value string, prefix string) bool {
	if len(value) <= len(prefix) {
		return false
	}
	if !strings.HasPrefix(value, prefix) {
		return false
	}
	if strings.ContainsAny(value, "\r\n") {
		return false
	}
	suffix := value[len(prefix):]
	if len(suffix) > 64 {
		return false
	}
	for _, r := range suffix {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			continue
		}
		return false
	}
	return true
}

func validScopedToolName(name string) bool {
	if len(name) == 0 || len(name) > 255 {
		return false
	}
	if strings.ContainsAny(name, "\r\n") {
		return false
	}
	for i, r := range name {
		if i == 0 {
			if r < 'a' || r > 'z' {
				return false
			}
			continue
		}
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' {
			continue
		}
		return false
	}
	return true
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
		settled:  make(chan struct{}),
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
	output, isError, _, err := b.RequestWithResolution(ctx, def, args, emit)
	return output, isError, err
}

// RequestWithResolution also reports whether an actual accepted response
// closed a signed foreground request. A timeout, unsigned/detached request,
// emission error or cancellation never attests to a completed client pair.
func (b *Broker) RequestWithResolution(ctx context.Context, def Definition, args json.RawMessage, emit EmitFunc) (string, bool, bool, error) {
	if b == nil || b.signer == nil {
		return "", false, false, ErrSignerNotConfigured
	}
	if err := def.PII.Input.ValidateSelection(def.PIISelected.Input); err != nil {
		return "", false, false, err
	}
	if err := def.PII.Output.ValidateSelection(def.PIISelected.Output); err != nil {
		return "", false, false, err
	}
	if def.PII.RequiresProtection(def.PIISelected) && def.PIIProtect == nil {
		return "", false, false, ErrInvalidPIIPolicy
	}
	// The deadline is fixed at entry, before any work: timeout, slow signing
	// and cancellation share one end-to-end window.
	deadline := b.now().Add(def.Timeout)
	ctx, cancel := context.WithTimeout(ctx, def.Timeout)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return "", false, false, err
	}

	if b.scoped && (!validScopedID(b.chatID, "cht_") || !validScopedID(b.turnID, "cmpl_") || !validScopedToolName(def.Name)) {
		return "", false, false, ErrScopedCoordinatesInvalid
	}
	var (
		argsObj       map[string]any
		canonicalArgs []byte
	)
	if b.scoped {
		var err error
		canonicalArgs, argsObj, err = scopedCanonicalArgs(args)
		if err != nil {
			return "", false, false, err
		}
	}
	if err := ctx.Err(); err != nil {
		return "", false, false, err
	}

	callID := "tc_" + newULID()
	if b.scoped && !validScopedID(callID, "tc_") {
		return "", false, false, ErrScopedCoordinatesInvalid
	}
	if !b.scoped {
		argsObj = parsedArgs(args)
		var err error
		canonicalArgs, err = CanonicalizeJSON(args)
		if err != nil || len(canonicalArgs) == 0 {
			// Malformed or empty arguments: degrade to the canonical empty
			// object so the signature stays verifiable against the emitted
			// args {} (provider arguments are expected to be a JSON object).
			canonicalArgs = []byte(`{}`)
		}
	}
	canonical := callID + "\n" + def.Name + "\n" + string(canonicalArgs)
	sig, kid, err := b.signer.Sign(ctx, []byte(canonical))
	if err != nil {
		return "", false, false, fmt.Errorf("clienttools: sign tool request %s: %w", callID, err)
	}
	scopedSig, scopedKid := "", ""
	if b.scoped {
		scopedPreimage := scopedPreimagePrefix + b.chatID + "\n" + b.turnID + "\n" + callID + "\n" + def.Name + "\n" + string(canonicalArgs)
		scopedSig, scopedKid, err = b.signer.Sign(ctx, []byte(scopedPreimage))
		if err != nil {
			return "", false, false, fmt.Errorf("clienttools: sign scoped tool request %s: %w", callID, err)
		}
	}
	// Re-check the window right before the emit: if it expired while
	// signing, exit with ctx.Err() without emitting and without registering
	// a pending call (no request event, so no result event may ever pair
	// with it).
	if err := ctx.Err(); err != nil {
		return "", false, false, err
	}
	e := b.Register(callID, b.turnID, def.Name, deadline)
	e.emit = emit
	e.policy = def.PII
	e.selected = def.PIISelected
	e.ctx = ctx
	e.protect = def.PIIProtect
	e.validate = def.PIIValidate

	signature := map[string]any{
		"alg": "EdDSA",
		"kid": kid,
		"sig": sig,
	}
	if b.scoped {
		signature["scoped"] = map[string]any{
			"version": ScopedSignatureVersion,
			"kid":     scopedKid,
			"sig":     scopedSig,
		}
	}
	payload := map[string]any{
		"call_id":   callID,
		"tool_name": def.Name,
		"kind":      "client",
		"args":      argsObj,
		"signature": signature,
	}
	if err := emit(EventToolRequest, payload); err != nil {
		// The request never went out: forget the entry (no request event,
		// so no result event must ever pair with it) and fail the branch.
		b.mu.Lock()
		delete(b.pending, callID)
		b.mu.Unlock()
		return "", false, false, fmt.Errorf("clienttools: emit tool request %s: %w", callID, err)
	}

	select {
	case <-ctx.Done():
		// The window expired. Caller cancellation returns ctx.Err() without
		// a result event; the tool deadline transitions the call to
		// timed_out (emitting the timeout result exactly once) and the
		// branch resumes with the timeout output.
		if !errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return "", false, false, ctx.Err()
		}
		res, ok := b.expire(e)
		if ok {
			return res.output, res.isError, b.scoped && res.resolved, nil
		}
		// Another path (Resolve) already transitioned the call (resolved or
		// timed out): its result is already on the channel.
		select {
		case res := <-e.result:
			return res.output, res.isError, b.scoped && res.resolved, nil
		default:
			return "", false, false, ctx.Err()
		}
	case res := <-e.result:
		return res.output, res.isError, b.scoped && res.resolved, nil
	}
}

// Resolve completes a pending client tool call with the client output,
// emitting agent.tool.result and waking the waiter exactly once. The
// transition is atomic under lock WITH a deadline recheck: an output that
// arrives after the deadline is rejected (the call transitions to
// timed_out, the timeout result is emitted and ErrTimedOut is returned)
// even when the timer callback is still in flight.
func (b *Broker) Resolve(callID, output string, isError bool) error {
	return b.ResolveWithPII(callID, output, isError, nil, nil)
}

func (b *Broker) ResolveWithPII(callID, output string, isError bool, fields []string, protect func(context.Context, string) (string, error), validate ...func(string) error) error {
	b.mu.Lock()
	e, ok := b.pending[callID]
	if !ok {
		b.mu.Unlock()
		return ErrNotFound
	}
	if e.status == statusResolved || e.status == statusResolving {
		b.mu.Unlock()
		return ErrAlreadyResolved
	}
	if e.status == statusTimedOut {
		b.mu.Unlock()
		return ErrTimedOut
	}
	if !b.now().Before(e.deadline) {
		e.status = statusTimedOut
		b.mu.Unlock()
		e.publish(timeoutResult())
		return ErrTimedOut
	}
	if err := e.policy.Output.ValidateSelection(fields); err != nil {
		b.mu.Unlock()
		return err
	}
	if e.protect != nil {
		protect = e.protect
	}
	if e.validate != nil {
		validate = []func(string) error{e.validate}
	}
	if protect == nil && len(fields) != 0 {
		b.mu.Unlock()
		return ErrInvalidPIIPolicy
	}
	selected := append([]string(nil), e.selected.Output...)
	seen := map[string]bool{}
	for _, p := range selected {
		seen[p] = true
	}
	for _, p := range fields {
		if !seen[p] {
			selected = append(selected, p)
		}
	}
	policy := e.policy.Output
	if protect == nil && (PIIPolicy{Output: policy}).RequiresProtection(PIISelection{Output: selected}) {
		b.mu.Unlock()
		return ErrInvalidPIIPolicy
	}
	ctx := e.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	e.status = statusResolving
	b.mu.Unlock()

	var err error
	if len(validate) > 0 && validate[0] != nil {
		err = ValidatePIIReferences(output, validate[0])
	}
	if err == nil && protect != nil {
		output, err = policy.Apply(output, selected, func(value string) (string, error) { return protect(ctx, value) })
	}

	b.mu.Lock()
	if b.pending[callID] != e {
		b.mu.Unlock()
		return ErrNotFound
	}
	if e.status == statusTimedOut {
		b.mu.Unlock()
		return ErrTimedOut
	}
	if e.status != statusResolving {
		b.mu.Unlock()
		return ErrAlreadyResolved
	}
	if !b.now().Before(e.deadline) {
		e.status = statusTimedOut
		b.mu.Unlock()
		e.publish(timeoutResult())
		return ErrTimedOut
	}
	if err != nil {
		e.status = statusPending
		b.mu.Unlock()
		return err
	}
	e.status = statusResolved
	b.mu.Unlock()
	e.publish(toolResult{output: output, isError: isError, resolved: true})
	return nil
}

// expire performs the pending->timed_out transition for e when its deadline
// has passed, emitting the timeout agent.tool.result exactly once and waking
// the waiter. ok reports whether THIS call performed the transition; a false
// return means another path (Resolve) already resolved or timed the call out
// and the waiter result is already on the channel.
func (b *Broker) expire(e *pending) (toolResult, bool) {
	b.mu.Lock()
	if b.pending[e.callID] != e {
		b.mu.Unlock()
		return toolResult{}, false
	}
	if e.status != statusPending && e.status != statusResolving {
		b.mu.Unlock()
		<-e.settled
		return toolResult{}, false
	}
	if b.now().Before(e.deadline) {
		b.mu.Unlock()
		return toolResult{}, false
	}
	e.status = statusTimedOut
	b.mu.Unlock()
	res := timeoutResult()
	e.publish(res)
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

func (e *pending) publish(res toolResult) {
	e.emitResult(res)
	e.result <- res
	close(e.settled)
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

func scopedCanonicalArgs(raw json.RawMessage) ([]byte, map[string]any, error) {
	canonical, err := CanonicalizeJSON(raw)
	if err != nil || len(canonical) == 0 || canonical[0] != '{' {
		return nil, nil, ErrScopedArgsInvalid
	}
	dec := json.NewDecoder(bytes.NewReader(canonical))
	var obj map[string]any
	if err := dec.Decode(&obj); err != nil || obj == nil {
		return nil, nil, ErrScopedArgsInvalid
	}
	var trailing any
	if err := dec.Decode(&trailing); !errors.Is(err, io.EOF) {
		return nil, nil, ErrScopedArgsInvalid
	}
	return canonical, obj, nil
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
