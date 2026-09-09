package lab

// Deterministic, OFFLINE tests for the strict provider-protocol validation
// and the single bounded runtime retry policy (protocol violation OR transient
// provider error, exactly one total retry). These are pure unit tests: they call
// validateResponse and shouldRetryRuntime directly on in-memory structs — no fake
// LLM client and no network.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/provider"
)

// timeoutErr implements net.Error and stands in for a wrapped network/transport
// timeout so the retry policy can be exercised purely without any real network.
func timeoutErr() error {
	return fmt.Errorf("provider: request: %w", transientNetError{})
}

type transientNetError struct{}

func (transientNetError) Error() string   { return "dial tcp: i/o timeout" }
func (transientNetError) Timeout() bool   { return true }
func (transientNetError) Temporary() bool { return false }

// TestRuntimeRetryPolicy asserts the bounded one-total retry decision is pure:
// a protocol violation OR a transient provider error is retried on the first
// (attempt 0) try, never after the single retry, no other error is ever retried,
// and a cancelled/expired caller or an explicit context.Canceled never retries.
// No fake LLM client is used: the policy is exercised directly.
func TestRuntimeRetryPolicy(t *testing.T) {
	alive := context.Background()
	cancelledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	expiredCtx, expCancel := context.WithTimeout(context.Background(), time.Nanosecond)
	defer expCancel()
	<-expiredCtx.Done()

	// A protocol violation is retried on the first (attempt 0) try.
	if !shouldRetryRuntime(alive, 0, errProviderProtocol) {
		t.Error("protocol violation on the first attempt must be retried")
	}
	// A wrapped protocol violation is still recognized via errors.Is.
	if !shouldRetryRuntime(alive, 0, fmt.Errorf("%w: tool call has empty id", errProviderProtocol)) {
		t.Error("wrapped protocol error must be recognized by errors.Is")
	}
	// A transient provider error (429/5xx or wrapped network timeout/deadline) is
	// retried on the first try as well, under the same single shared budget.
	transients := map[string]error{
		"deadline":        fmt.Errorf("provider: request: %w", context.DeadlineExceeded),
		"network timeout": timeoutErr(),
	}
	for name, terr := range transients {
		if !shouldRetryRuntime(alive, 0, terr) {
			t.Errorf("transient %s on the first attempt must be retried", name)
		}
	}
	// After the single bound (attempt 1) no further retry is allowed, regardless of
	// error kind — a protocol-then-transient or transient-then-protocol pair still
	// counts as one total retry.
	if shouldRetryRuntime(alive, 1, errProviderProtocol) {
		t.Error("protocol violation after the single retry must NOT be retried (bounded)")
	}
	if shouldRetryRuntime(alive, 1, transients["deadline"]) {
		t.Error("transient error after the single retry must NOT be retried (bounded)")
	}
	if shouldRetryRuntime(alive, 2, errProviderProtocol) {
		t.Error("protocol violation after two attempts must NOT be retried (bounded)")
	}
	// context.Canceled is never retried, and a cancelled or expired caller context
	// is never retried even when the underlying failure looks retryable.
	if shouldRetryRuntime(alive, 0, context.Canceled) {
		t.Error("context.Canceled must never be retried")
	}
	if shouldRetryRuntime(cancelledCtx, 0, errProviderProtocol) {
		t.Error("cancelled caller context must never trigger a retry")
	}
	if shouldRetryRuntime(expiredCtx, 0, transients["deadline"]) {
		t.Error("expired caller context must never trigger a retry")
	}
	// No other non-transient error (e.g. a parse/runtime error or permanent 4xx) is
	// ever retried, on any attempt.
	other := errors.New("some other provider error")
	for _, attempt := range []int{0, 1} {
		if shouldRetryRuntime(alive, attempt, other) {
			t.Errorf("non-protocol, non-transient error must never be retried (attempt %d)", attempt)
		}
		if shouldRetryRuntime(alive, attempt, nil) {
			t.Errorf("nil error must never be retried (attempt %d)", attempt)
		}
	}
	// nil context is never retried.
	var nilCtx context.Context
	if shouldRetryRuntime(nilCtx, 0, errProviderProtocol) {
		t.Error("nil context must never trigger a retry")
	}
	// The allowance is scoped to each call-site invocation: every invocation
	// starts at attempt 0 and retries its first eligible failure once.
	if !shouldRetryRuntime(alive, 0, errProviderProtocol) {
		t.Error("one-shot allowance must reset for a fresh invocation after a valid response")
	}
}

// TestIsTransientExposedThroughRuntime asserts the transient classification of
// wrapped network/deadline errors is honored by the runtime retry policy exactly
// as the pure provider.IsTransient reports it.
func TestIsTransientExposedThroughRuntime(t *testing.T) {
	if !provider.IsTransient(fmt.Errorf("provider: request: %w", context.DeadlineExceeded)) {
		t.Error("wrapped deadline must be classified transient")
	}
	if !provider.IsTransient(timeoutErr()) {
		t.Error("wrapped network timeout must be classified transient")
	}
	if provider.IsTransient(context.Canceled) {
		t.Error("context.Canceled must NOT be classified transient")
	}
	if provider.IsTransient(nil) {
		t.Error("nil error must NOT be classified transient")
	}
	var _ net.Error = transientNetError{} // compile-guard: it stays a real net.Error
}

// TestValidateResponseEmptyOrWhitespaceContentNoTools asserts an assistant choice
// with empty/whitespace content and no tool calls is a protocol violation even when
// the role is "assistant".
func TestValidateResponseEmptyOrWhitespaceContentNoTools(t *testing.T) {
	cases := []struct {
		name string
		msg  provider.Message
	}{
		{"assistant empty content, no tools", provider.Message{Role: provider.RoleAssistant, Content: ""}},
		{"assistant whitespace-only content, no tools", provider.Message{Role: provider.RoleAssistant, Content: "   \t\n  "}},
		{"empty role, empty content, no tools", provider.Message{}},
	}
	for _, c := range cases {
		resp := responseWithMsg(c.msg)
		if err := validateResponse(resp); err == nil {
			t.Errorf("[%s] accepted an empty/whitespace no-tool choice", c.name)
		} else if !errors.Is(err, errProviderProtocol) {
			t.Errorf("[%s] error is not a provider protocol violation: %v", c.name, err)
		}
	}

	// A tool-call-only assistant turn with empty content is still VALID (the normal
	// shape for a tool-calling round).
	toolOnly := responseWithMsg(provider.Message{
		Role: provider.RoleAssistant,
		ToolCalls: []provider.ToolCall{
			{ID: "call_1", Name: toolCreateFile, Type: "function", Arguments: json.RawMessage(`{"path":"/x","content":"data"}`)},
		},
	})
	if err := validateResponse(toolOnly); err != nil {
		t.Errorf("valid tool-call-only assistant turn rejected: %v", err)
	}

	// Ordinary final text is valid.
	real := responseWithMsg(provider.Message{Role: provider.RoleAssistant, Content: "S6_A_DONE step1 created"})
	if err := validateResponse(real); err != nil {
		t.Errorf("valid final text rejected: %v", err)
	}
}

func TestValidateResponseRejectsInvalidUsage(t *testing.T) {
	cases := []provider.Usage{
		{PromptTokens: -1},
		{CompletionTokens: -1},
		{TotalTokens: -1},
		{ReasoningTokens: -1},
		{CostReported: true, CostUSD: -0.01},
		{CostReported: true, CostUSD: math.NaN()},
		{CostReported: true, CostUSD: math.Inf(1)},
	}
	for _, usage := range cases {
		resp := responseWithMsg(provider.Message{Role: provider.RoleAssistant, Content: "ok"})
		resp.Usage = usage
		if err := validateResponse(resp); !errors.Is(err, errProviderProtocol) {
			t.Errorf("usage %+v validation = %v, want protocol violation", usage, err)
		}
	}
}

// TestValidateResponseDSMLMarkers asserts plain content carrying obvious DeepSeek
// DSML tool-control markers, with no parsed tool call, is a protocol violation and
// is never accepted as final user content.
func TestValidateResponseDSMLMarkers(t *testing.T) {
	leaks := []string{
		`<invoke name="create_file"><parameter name="path">/x</parameter></invoke>`,
		`I tried but only got: </parameter>`,
		`</parameter>`,
		`</invoke>`,
		`<tool_calls> ... </tool_calls>`,
		`</tool_calls>`,
		`Unexpected end of stream at </parameter></invoke></tool_calls>`,
		// Fullwidth DSML closing tags (U+FF5C FULLWIDTH VERTICAL LINE around ASCII
		// "DSML") leaking verbatim into plain content.
		"assistant paused at </\uff5cDSML\uff5cinvoke>", "</\uff5cDSML\uff5ctool_calls>",
		// Fullwidth U+FF5C-form result-marker leaks:<|begin...|> / <|end...|>.
		"<\uff5cbegin\uff5cresult>raw output<\uff5cend\uff5cresult>",
		"assistant emitted <\uff5cbegin▁part\uff5c> before finishing",
		"left <\uff5cend\uff5c> trailing literal",
	}
	for _, content := range leaks {
		resp := responseWithMsg(provider.Message{Role: provider.RoleAssistant, Content: content})
		if err := validateResponse(resp); err == nil {
			t.Errorf("leaked DSML content accepted as final content: %q", content)
		} else if !errors.Is(err, errProviderProtocol) {
			t.Errorf("leaked DSML content error is not a protocol violation (%q): %v", content, err)
		}
	}

	// DSML markers present but WITH a parsed tool call are valid: the model emitted
	// a proper tool call alongside any stray markup.
	parsed := responseWithMsg(provider.Message{
		Role:    provider.RoleAssistant,
		Content: `</tool_calls>`,
		ToolCalls: []provider.ToolCall{
			{ID: "call_2", Name: toolCreateFile, Type: "function", Arguments: json.RawMessage(`{"path":"/x","content":"data"}`)},
		},
	})
	if err := validateResponse(parsed); err != nil {
		t.Errorf("DSML marker with a parsed tool call rejected: %v", err)
	}

	// The detection must stay narrow: ordinary prose containing the word "parameter"
	// (without the DSML tag) is still valid final content.
	prose := responseWithMsg(provider.Message{Role: provider.RoleAssistant, Content: "set the temperature parameter to 0 before continuing"})
	if err := validateResponse(prose); err != nil {
		t.Errorf("ordinary prose containing 'parameter' rejected: %v", err)
	}
	// A tool call without an ID is invalid.
	if err := validateResponse(responseWithMsg(provider.Message{
		Role: provider.RoleAssistant, ToolCalls: []provider.ToolCall{{Name: "create_file"}},
	})); err == nil {
		t.Error("tool call without an id accepted")
	}
}

// TestCallAuditFieldsNilSafe pins the safe-audit-field selection for a nil
// protocol response: a nil response (validation failure) persists the configured
// requested model and empty reported model/zero usage, never dereferencing the
// nil response. A non-nil response keeps its own reported model/usage instead.
func TestCallAuditFieldsNilSafe(t *testing.T) {
	// A nil response always yields the configured requested model and empty
	// reported model/zero usage, so the audit row stays safe to persist.
	cfgModel := "test/model"
	rm, m, u := callAuditFields(nil, cfgModel)
	if rm != cfgModel {
		t.Fatalf("requested model for nil response = %q, want configured %q", rm, cfgModel)
	}
	if m != "" {
		t.Errorf("reported model for nil response = %q, want empty", m)
	}
	if u.PromptTokens != 0 || u.CompletionTokens != 0 || u.TotalTokens != 0 || u.ReasoningTokens != 0 {
		t.Errorf("usage for nil response = %+v, want zero", u)
	}

	// validateResponse(nil) must still be a provider protocol violation (never a
	// successful validation that leads to listed dereference).
	if err := validateResponse(nil); err == nil || !errors.Is(err, errProviderProtocol) {
		t.Fatalf("validateResponse(nil) = %v, want wrapped errProviderProtocol", err)
	}

	// A non-nil response keeps its own requested/reported model and usage.
	resp := &provider.ChatResponse{RequestedModel: "req/m", Model: "rep/m", Usage: provider.Usage{PromptTokens: 7, CompletionTokens: 3, TotalTokens: 10}}
	rm, m, u = callAuditFields(resp, cfgModel)
	if rm != "req/m" || m != "rep/m" || u.PromptTokens != 7 || u.TotalTokens != 10 {
		t.Errorf("non-nil audit fields = %q/%q/%+v, want the response's own fields", rm, m, u)
	}
}

// responseWithMsg builds a single-choice ChatResponse around a message.
func responseWithMsg(msg provider.Message) *provider.ChatResponse {
	return &provider.ChatResponse{Choices: []provider.Choice{{Message: msg}}}
}

// TestContainsDSMLMarkerIsStable asserts the marker matcher is narrow and stable:
// it flags only the documented DSML markup tokens — including the observed fullwidth
// U+FF5C-form DSML closing tags — never ordinary English prose even when it contains
// words like "parameter" or "invoke".
func TestContainsDSMLMarkerIsStable(t *testing.T) {
	flagged := []string{
		`</parameter>`, `<parameter name="x">`, `</invoke>`, `<invoke name="t">`,
		`</tool_calls>`, `<tool_calls>`,
		// Fullwidth DSML form: closing tags wrapping ASCII "DSML" in U+FF5C FULLWIDTH
		// VERTICAL LINE characters.
		"</\uff5cDSML\uff5cinvoke>", "</\uff5cDSML\uff5ctool_calls>",
		"broken </\uff5cDSML\uff5cinvoke>]", "left </\uff5cDSML\uff5ctool_calls> right",
		// Fullwidth U+FF5C-form result markers:<|begin...|> / <|end...|>.
		"<\uff5cbegin\uff5cresult>payload<\uff5cend\uff5cresult>",
		"<\uff5cbegin▁of▁part\uff5c>",
		"trailing <\uff5cend\uff5c> marker",
	}
	for _, s := range flagged {
		if !containsDSMLMarker(s) {
			t.Errorf("expected %q to be flagged as a DSML marker", s)
		}
	}
	clean := []string{
		"set the temperature parameter to 0",
		"please invoke the function now",
		"the tool calls finished",
		"call create_file with path /x",
		"",
		"plain user-facing summary of results",
		"DSML spec compliance review (no fullwidth wrappers)",
		"please begin the task now and continue until the end",
		"The end state is reached after we begin writing",
		"begin▁ of a plain word (no fullwidth wrapper)",
	}
	for _, s := range clean {
		if containsDSMLMarker(s) {
			t.Errorf("clean prose was misclassified as a DSML marker: %q", s)
		}
	}
	// Case-insensitive: DSML tags may arrive mixed/high case.
	if !containsDSMLMarker(`</PARAMETER>`) {
		t.Error("uppercase </PARAMETER> not flagged")
	}
	// Content that merely contains a marker substring inside a longer word is still
	// a leak only when the exact tag form appears; the narrow tags below are real.
	if containsDSMLMarker(strings.Repeat("parameter", 3)) {
		t.Error("repeated plain word 'parameter' misclassified")
	}
}
