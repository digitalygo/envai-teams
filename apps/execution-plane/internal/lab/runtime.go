package lab

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/provider"
	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/store"
)

// errProviderProtocol is returned when a provider response violates the expected
// OpenAI-compatible shape (no choices, malformed choice, an assistant choice with
// empty/whitespace content and no tool calls, or tool call without a usable id).
// It is persisted and sanitized like any other provider error and never panics the
// runtime. Together with transient provider errors it is one of exactly two kinds
// of failure the runtime retries (bounded, exactly once total per call-site
// invocation).
var errProviderProtocol = fmt.Errorf("provider protocol violation")

// errAuditPersistence is the stable wrapped sentinel for a provider-call AUDIT
// persistence failure: a real provider request (chat or models metadata) happened
// but its provider_call row could not be durably recorded. It is terminal and
// permanent — deliberately NOT transient, NOT a provider protocol violation, and
// NOT a provider error — so the runtime never retries an unrecorded provider call
// as if it is a provider failure, and the caller never reports a successful
// completion or adds cost/success accounting before the call row persists.
var errAuditPersistence = fmt.Errorf("lab: provider call audit persistence failed")

// providerRuntimeRetries is the exact number of total bounded runtime-level
// retries allowed per call-site invocation: exactly ONE, shared across both
// retryable failure kinds (provider protocol violation OR transient provider
// error). It is deliberately one (never unlimited): a misbehaving provider can
// never multiply requests or bills, and each retry is a fresh real request through
// the same semaphore/budget/metrics/persistence path as the original call.
const providerRuntimeRetries = 1

// shouldRetryRuntime is the single pure decision point for the bounded
// runtime-retry policy. It returns true only while the caller context is still
// active (never for a cancelled or already-expired caller) and only for a failure
// that is either a provider protocol violation or a transient provider error, and
// only while the number of failed attempts already made (0-based) is below
// providerRuntimeRetries — so exactly ONE total retry happens per call-site
// invocation no matter which kind of error caused the first failure (a
// protocol-then-transient or transient-then-protocol pair still counts as one
// retry). Permanent 4xx, parse/tool/runtime errors, context.Canceled and an
// expired caller context are never retried. Because attempt starts at 0 for every
// call-site invocation, the one-shot allowance resets after a valid response: a
// later invocation gets a fresh retry.
func shouldRetryRuntime(ctx context.Context, attempt int, err error) bool {
	if ctx == nil || err == nil {
		return false
	}
	if attempt >= providerRuntimeRetries {
		return false
	}
	// Never retry once the caller context is cancelled or already expired, nor an
	// explicit context.Canceled: cancellation is honored, never papered over.
	if ctx.Err() != nil || errors.Is(err, context.Canceled) {
		return false
	}
	if errors.Is(err, errProviderProtocol) {
		return true
	}
	return provider.IsTransient(err)
}

// deepSeekDSMLMarkers are the DeepSeek tool-control DSML markup tokens that, when
// they leak into a PLAIN assistant content field with no parsed tool call, are a
// clear provider-protocol violation rather than final user content. The set is
// deliberately narrow and stable so ordinary prose (e.g. the word "parameter") is
// never misclassified; detection is case-insensitive: content is lowercased before
// matching. Alongside the ASCII tags we also match the observed fullwidth form in
// which DeepSeek wraps ASCII "DSML" in U+FF5C FULLWIDTH VERTICAL LINE characters
// (`</\uff5cDSML\uff5cinvoke>` and `</\uff5cDSML\uff5ctool_calls>`); its narrow
// substring marker is "\uff5cdsml\uff5c", which appears verbatim when DSML markup
// leaks into content but never ordinary prose.
var deepSeekDSMLMarkers = []string{
	"<invoke name=",
	"<parameter name=",
	"</parameter>",
	"</invoke>",
	"<tool_calls>",
	"</tool_calls>",
	"\uff5cdsml\uff5c",
	// Fullwidth DSML result-marker forms: U+FF5C FULLWIDTH VERTICAL LINE wrapping the
	// ASCII "begin"/"end" tokens (e.g. `<|begin...|>` / `<|end...|>`). The marker
	// requires the adjacent fullwidth vertical line, so ordinary prose containing the
	// bare words "begin" or "end" is never misclassified.
	"\uff5cbegin",
	"\uff5cend",
}

// containsDSMLMarker reports whether content carries any obvious DeepSeek DSML
// tool-control marker (case-insensitive).
func containsDSMLMarker(content string) bool {
	lower := strings.ToLower(content)
	for _, m := range deepSeekDSMLMarkers {
		if strings.Contains(lower, m) {
			return true
		}
	}
	return false
}

// callResult is the outcome of one real provider call: the parsed response plus
// the resolved cost (actual/estimated/unknown) and the real request window.
type callResult struct {
	resp   *provider.ChatResponse
	cost   provider.Cost
	start  time.Time
	finish time.Time
}

// providerCall performs one real OpenRouter chat-completion call for a task,
// respecting the global provider semaphore and the hard budget cap. Every real
// HTTP attempt reserves exactly one request slot (see budget.reserve) after
// acquiring the semaphore and before issuing the request, so concurrent callers
// can never overshoot LiveMaxRequests. It persists the provider_call window with
// usage/cost/model, emits task.provider_started / task.provider_finished events
// with the real windows, records resource samples at start/end and never logs
// keys, headers or raw bodies. taskID may be empty for a parent (orchestrator)
// call. When the completion reports no usage cost, pricing is resolved lazily via
// a metadata request counted by the same semaphore/budget/metrics path.
func (l *Lab) providerCall(ctx context.Context, sessionID, taskID string, msgs []provider.ChatMessage,
	tools []provider.ToolDefinition, toolChoice string) (callResult, error) {
	var res callResult

	// Acquire the global provider-concurrency budget first.
	select {
	case l.sem <- struct{}{}:
	case <-ctx.Done():
		return res, ctx.Err()
	}
	release := func() { <-l.sem }

	// Atomically reserve exactly one real HTTP attempt. reserve() is the single
	// gatekeeper of the request cap and also refuses when the accumulated cost is
	// already at the cost cap, so the budget can never be exceeded even under
	// full concurrency. A budget refusal means NO provider request is issued, so it
	// is not a provider-call failure and must not bump provider_calls_failed.
	if err := l.budget.reserve(); err != nil {
		release()
		return res, err
	}

	res.start = time.Now()
	l.metrics.BeginCall()
	l.emitProviderEvent(sessionID, taskID, "task.provider_started", res.start, res.start, nil)
	_ = l.recordSample(ctx, sessionID, taskID)

	parallel := true
	req := provider.ChatRequest{
		Model:             l.cfg.OpenRouterModel,
		Messages:          msgs,
		Tools:             tools,
		ToolChoice:        toolChoice,
		ParallelToolCalls: &parallel,
		Temperature:       &l.temp,
		MaxTokens:         l.cfg.MaxOutputTokens,
	}
	// Preferred provider order with fallbacks keeps the run alive when the
	// preferred upstream is capacity-limited. Only send the routing field when an
	// explicit order is configured; otherwise the field is omitted entirely.
	if len(l.cfg.ProviderOrder) > 0 {
		allow := l.cfg.ProviderAllowFallbacks
		req.Provider = &provider.ProviderRouting{
			Order:          l.cfg.ProviderOrder,
			AllowFallbacks: &allow,
		}
	}
	// A per-call provider timeout bounds every real HTTP OpenRouter call so a hung
	// provider can never wedge a parent or child goroutine indefinitely.
	pcCtx, pcCancel := context.WithTimeout(ctx, l.cfg.ProviderTimeout)
	resp, err := l.client.Chat(pcCtx, req)
	pcCancel()
	res.finish = time.Now()

	if err != nil {
		l.metrics.EndCall()
		l.metrics.CallFailed()
		_ = l.recordSample(ctx, sessionID, taskID)
		// The requested model is still the required configured model even on a
		// failed call; the reported model is empty (allowed for failed calls only).
		perr := l.persistCall(sessionID, taskID, l.cfg.OpenRouterModel, "", provider.Usage{}, 0, provider.CostSourceUnknown, "error: "+l.sanitizeError(err), res.start, res.finish)
		l.emitProviderEvent(sessionID, taskID, "task.provider_finished", res.start, res.finish, err)
		release()
		if perr != nil {
			// The real attempt is released and marked failed honestly above; the
			// audit row could not be persisted, so this is a terminal, permanent
			// error — never retried as a provider failure.
			return res, fmt.Errorf("%w: %v", errAuditPersistence, perr)
		}
		return res, err
	}

	// Validate the response shape BEFORE touching Choices so a malformed provider
	// response can never panic the runtime.
	if verr := validateResponse(resp); verr != nil {
		l.metrics.EndCall()
		l.metrics.CallFailed()
		_ = l.recordSample(ctx, sessionID, taskID)
		// The audit view must never dereference a nil response: on a validation
		// failure the response may be nil (a protocol violation), so the fields are
		// selected through callAuditFields, which falls back to the configured
		// requested model and empty reported model/usage for a nil response.
		reqModel, model, usage := callAuditFields(resp, l.cfg.OpenRouterModel)
		perr := l.persistCall(sessionID, taskID, reqModel, model, usage, 0,
			provider.CostSourceUnknown, "error: "+l.sanitizeError(verr), res.start, res.finish)
		l.emitProviderEvent(sessionID, taskID, "task.provider_finished", res.start, res.finish, verr)
		release()
		if perr != nil {
			return res, fmt.Errorf("%w: %v", errAuditPersistence, perr)
		}
		return res, verr
	}

	res.resp = resp

	// Resolve cost lazily. A reported usage.cost wins immediately; otherwise a
	// cached price is used; only when neither exists is a metadata request issued.
	// The metadata request is counted by the same semaphore/budget/metrics path, so
	// it can never deadlock or hide a request.
	cost := provider.ResolveCost(resp.Usage, l.cachedPrice())
	if !cost.CostReported && !l.pricesCached() {
		// Release the chat slot and close its in-flight accounting BEFORE the
		// metadata request, so a MaxProviderConcurrency==1 lab cannot deadlock on a
		// slot held by the very chat that needs the metadata.
		l.metrics.EndCall()
		release()
		p, ok, aerr := l.price(ctx, sessionID, taskID)
		if aerr != nil {
			// The metadata audit could NOT be persisted: the chat already happened
			// but its cost cannot be resolved durably. This is a terminal, permanent
			// failure — propagate it through lazy price resolution instead of
			// silently degrading to unknown — and the chat attempt is marked failed
			// honestly. The chat call must still be recorded (best-effort via the
			// same store); if even that row fails the audit error still stands.
			l.metrics.CallFailed()
			cperr := l.persistCall(sessionID, taskID, resp.RequestedModel, resp.Model, resp.Usage, 0,
				provider.CostSourceUnknown, "error: "+l.sanitizeError(aerr), res.start, res.finish)
			_ = l.recordSample(ctx, sessionID, taskID)
			l.emitProviderEvent(sessionID, taskID, "task.provider_finished", res.start, res.finish, aerr)
			if cperr != nil {
				return res, fmt.Errorf("%w: %v", errAuditPersistence, cperr)
			}
			return res, fmt.Errorf("%w: metadata audit: %v", errAuditPersistence, aerr)
		}
		if ok {
			cost = provider.ResolveCost(resp.Usage, p)
		}
		// With neither a price nor an allowed metadata request, cost stays unknown.
		// Always assign the resolved cost back to the returned result so the caller
		// observes the estimated/unknown cost it actually incurs, not an empty one.
		res.cost = cost
		// Persist the call row BEFORE cost/success accounting: the completion is
		// only a success once its audit row is durable.
		perr := l.persistCall(sessionID, taskID, resp.RequestedModel, resp.Model, resp.Usage, cost.USD, cost.Source, "", res.start, res.finish)
		if perr != nil {
			l.metrics.CallFailed()
			_ = l.recordSample(ctx, sessionID, taskID)
			l.emitProviderEvent(sessionID, taskID, "task.provider_finished", res.start, res.finish, perr)
			return res, fmt.Errorf("%w: %v", errAuditPersistence, perr)
		}
		l.metrics.AddCost(cost.USD)
		_ = l.recordSample(ctx, sessionID, taskID)
		l.emitProviderEvent(sessionID, taskID, "task.provider_finished", res.start, res.finish, nil)
		return res, nil
	}

	res.cost = cost
	// Persist the call row BEFORE cost/success accounting: the completion is only
	// a success once its audit row is durable. On failure the attempt is marked
	// failed honestly (no cost/success accounting) and a terminal permanent error
	// is returned, never a successful completion.
	perr := l.persistCall(sessionID, taskID, resp.RequestedModel, resp.Model, resp.Usage, cost.USD, cost.Source, "", res.start, res.finish)
	l.metrics.EndCall()
	if perr != nil {
		l.metrics.CallFailed()
		_ = l.recordSample(ctx, sessionID, taskID)
		l.emitProviderEvent(sessionID, taskID, "task.provider_finished", res.start, res.finish, perr)
		release()
		return res, fmt.Errorf("%w: %v", errAuditPersistence, perr)
	}
	l.metrics.AddCost(cost.USD)
	_ = l.recordSample(ctx, sessionID, taskID)
	l.emitProviderEvent(sessionID, taskID, "task.provider_finished", res.start, res.finish, nil)
	release()
	return res, nil
}

// callAuditFields returns the model/usage fields to persist for a provider-call
// audit row. When resp is nil (a provider protocol violation with no usable
// response), it returns the configured requested model and empty reported
// model/zero usage, so a nil response can never be dereferenced to build the
// audit view: the audit row stays safe to persist on any validation failure.
func callAuditFields(resp *provider.ChatResponse, requestedModel string) (string, string, provider.Usage) {
	if resp == nil {
		return requestedModel, "", provider.Usage{}
	}
	return resp.RequestedModel, resp.Model, resp.Usage
}

// validateResponse checks that a parsed provider response has at least one choice
// and a well-formed message: an assistant choice with empty/whitespace content and
// no tool calls is invalid even when the role is "assistant", and plain content
// carrying obvious DeepSeek DSML tool-control markers (with no parsed tool call)
// is a protocol violation rather than final user content. Tool calls must have a
// non-empty id and name. It returns an error that is persisted and sanitized.
func validateResponse(resp *provider.ChatResponse) error {
	if resp == nil {
		return fmt.Errorf("%w: nil response", errProviderProtocol)
	}
	if len(resp.Choices) == 0 {
		return fmt.Errorf("%w: response has no choices", errProviderProtocol)
	}
	u := resp.Usage
	if u.PromptTokens < 0 || u.CompletionTokens < 0 || u.TotalTokens < 0 || u.ReasoningTokens < 0 ||
		u.CostUSD < 0 || math.IsNaN(u.CostUSD) || math.IsInf(u.CostUSD, 0) {
		return fmt.Errorf("%w: response carries invalid negative or non-finite usage", errProviderProtocol)
	}
	msg := resp.Choices[0].Message
	if msg.Role == "" && msg.Content == "" && len(msg.ToolCalls) == 0 {
		return fmt.Errorf("%w: choice has an empty message", errProviderProtocol)
	}
	// An assistant choice with empty/whitespace content and no tool calls is a
	// protocol violation even when the role is "assistant": a blank turn must never
	// be mistaken for a completed assistant message.
	if strings.TrimSpace(msg.Content) == "" && len(msg.ToolCalls) == 0 {
		return fmt.Errorf("%w: assistant choice has empty/whitespace content and no tool calls", errProviderProtocol)
	}
	// Leaked DeepSeek DSML tool-control markers in plain content with no parsed tool
	// call mean the provider emitted an unparseable tool call as user-facing text. It
	// is a protocol violation, not final content, and must never be appended as a
	// completed assistant message.
	if containsDSMLMarker(msg.Content) && len(msg.ToolCalls) == 0 {
		return fmt.Errorf("%w: content carries leaked tool-control markers without a parsed tool call", errProviderProtocol)
	}
	for _, tc := range msg.ToolCalls {
		if tc.ID == "" {
			return fmt.Errorf("%w: tool call has empty id", errProviderProtocol)
		}
		if tc.Name == "" {
			return fmt.Errorf("%w: tool call has empty name", errProviderProtocol)
		}
	}
	return nil
}

// providerCallWithRetry performs one real provider call for a parent/child call
// point and retries EXACTLY ONCE total when the failure is either a provider
// protocol violation or a transient provider error, and only while the caller
// context is still active. Each retry issues a fresh real request through the same
// semaphore/budget/metrics/persistence path as the original call (providerCall), so
// it is fully accounted and never double-counted. No other failure is ever retried
// and there is no unbounded retry (shouldRetryRuntime caps it at
// providerRuntimeRetries): the retry budget is shared, so a first failure of one
// kind followed by a retry failure of the other kind still counts as one total
// retry and is surfaced honestly to the caller. The allowance of one resets after
// any valid response because attempt starts at 0 for every invocation.
//
// Rationale: a hung/transient provider must never cost a parent an entire task.
// When the first parent OpenRouter request times out or transport-fails with no
// task created, a single bounded retry reissues the same call so a transient
// failure cannot silently drop work.
func (l *Lab) providerCallWithRetry(ctx context.Context, sessionID, taskID string,
	msgs []provider.ChatMessage, tools []provider.ToolDefinition, toolChoice string) (callResult, error) {
	res, err := l.providerCall(ctx, sessionID, taskID, msgs, tools, toolChoice)
	if !shouldRetryRuntime(ctx, 0, err) {
		return res, err
	}
	// Exactly one bounded retry: a fresh real request through the same
	// semaphore/budget/metrics/persistence path as the original call. The failed
	// first call is already persisted as a failed call and never appended anywhere,
	// so nothing is duplicated on the retry. No further retry happens after this
	// one, regardless of which error kind caused it.
	return l.providerCall(ctx, sessionID, taskID, msgs, tools, toolChoice)
}

// emitProviderEvent persists a task.provider_started / task.provider_finished
// event carrying the real request window in its payload. On error it records the
// sanitized error in the payload as well.
func (l *Lab) emitProviderEvent(sessionID, taskID, typ string, start, finish time.Time, err error) {
	payload := map[string]any{
		"started_at":  start.UTC().Format(time.RFC3339Nano),
		"finished_at": finish.UTC().Format(time.RFC3339Nano),
	}
	if err != nil {
		payload["error"] = l.sanitizeError(err)
	}
	raw, _ := json.Marshal(payload)
	l.appendEvent(sessionID, taskID, typ, string(raw))
}

// persistCall records a provider_call row (usage/cost/model/window) and never any
// headers, keys or raw request/response bodies. It always persists through a short
// NON-cancelled cleanup context so the record is never dropped by the same
// cancellation (error, protocol violation, success, or caller cancellation) that
// bounded the triggering call — a provider call that happened is always recorded.
func (l *Lab) persistCall(sessionID, taskID, requestedModel, model string,
	usage provider.Usage, costUSD float64, source provider.CostSource, note string, start, finish time.Time) error {
	cctx, cancel := l.cleanupCtx()
	defer cancel()
	return l.store.RecordProviderCallWindow(cctx, sessionID, taskID, requestedModel, model, usage, costUSD, source, note, start, finish)
}

// recordSample writes a resource sample for the current moment scoped to the
// session/task. It uses a short cleanup context so a cancelled task can still
// record its terminal sample. Persistence is best-effort: the sample is never
// transactionally critical, but a store failure is counted in
// resource_sample_persistence_failures (via /metrics) before the error is
// returned, so a silent resource-history degradation stays observable.
func (l *Lab) recordSample(ctx context.Context, sessionID, taskID string) error {
	rs := sampleResources()
	rs.SessionID = sessionID
	rs.TaskID = taskID
	cctx, cancel := l.cleanupCtx()
	defer cancel()
	if err := l.store.RecordResourceSample(cctx, sessionID, taskID, rs); err != nil {
		l.metrics.ResourceSamplePersistenceFailure()
		return err
	}
	return nil
}

// appendEvent appends an event to the store timeline. It always uses a fresh,
// bounded, non-cancelled cleanup context so audit events are neither dropped by
// the cancellation that triggered them nor allowed to block shutdown forever.
// Appending is best-effort: an event loss is
// not treated as a transaction atomicity violation, but a store failure is
// counted in event_persistence_failures (via /metrics), so an event-history
// degradation is visible rather than silently discarded.
func (l *Lab) appendEvent(sessionID, taskID, typ, payload string) {
	cctx, cancel := l.cleanupCtx()
	defer cancel()
	_, err := l.store.AppendEvent(cctx, store.Event{
		SessionID: sessionID, Type: typ, TaskID: taskID, Payload: payload,
	})
	if err != nil {
		l.metrics.EventPersistenceFailure()
	}
}

// jsonStr marshals v to a JSON string for event payloads, falling back to "{}"
// when marshaling fails so a payload can never carry invalid JSON.
func jsonStr(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "{}"
	}
	return string(b)
}
