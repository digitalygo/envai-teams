package orchestrator

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
)

type assistantDiagnosticProvider struct {
	response ProviderResponse
	err      error
	calls    int
}

func (p *assistantDiagnosticProvider) Chat(_ context.Context, _ string, _ []Message, _ []Tool) (ProviderResponse, error) {
	p.calls++
	return p.response, p.err
}

type assistantDiagnosticStreamingProvider struct {
	response ProviderResponse
	err      error
	calls    int
}

func (p *assistantDiagnosticStreamingProvider) Chat(_ context.Context, _ string, _ []Message, _ []Tool) (ProviderResponse, error) {
	p.calls++
	return p.response, p.err
}

func (p *assistantDiagnosticStreamingProvider) ChatStream(_ context.Context, _ string, _ []Message, _ []Tool, onDelta func(string) error) (ProviderResponse, error) {
	p.calls++
	if p.err == nil && onDelta != nil && p.response.Message.Content != "" {
		if err := onDelta(p.response.Message.Content); err != nil {
			return p.response, err
		}
	}
	return p.response, p.err
}

func captureAssistantDiagnosticLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buffer bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&buffer)
	t.Cleanup(func() { log.SetOutput(previous) })
	return &buffer
}

func assistantDiagnosticFilteredLines(output string, wants ...string) []string {
	trimmed := strings.TrimSpace(output)
	if trimmed == "" {
		return nil
	}
	var lines []string
	for _, line := range strings.Split(trimmed, "\n") {
		matches := true
		for _, want := range wants {
			if !strings.Contains(line, want) {
				matches = false
				break
			}
		}
		if matches {
			lines = append(lines, line)
		}
	}
	return lines
}

func assertAssistantDiagnostic(t *testing.T, buffer *bytes.Buffer, reason string, forbidden ...string) {
	t.Helper()
	output := buffer.String()
	want := "pii_protection_failed stage=assistant_response reason=" + reason
	if lines := assistantDiagnosticFilteredLines(output, want); len(lines) != 1 {
		t.Fatalf("diagnostic output = %q, want exactly one line containing %q, got %d", output, want, len(lines))
	}
	for _, value := range forbidden {
		if value != "" && strings.Contains(output, value) {
			t.Fatalf("diagnostic output = %q, must not contain %q", output, value)
		}
	}
}

func assertAssistantDiagnosticLine(t *testing.T, buffer *bytes.Buffer, want string, forbidden ...string) {
	t.Helper()
	output := buffer.String()
	lines := assistantDiagnosticFilteredLines(output, "pii_protection_failed stage=assistant_response")
	if len(lines) != 1 || !strings.HasSuffix(lines[0], want) {
		t.Fatalf("diagnostic output = %q, want exactly one assistant failure line ending %q, got %q", output, want, lines)
	}
	for _, value := range forbidden {
		if value != "" && strings.Contains(output, value) {
			t.Fatalf("diagnostic output = %q, must not contain %q", output, value)
		}
	}
}

func assertAssistantDiagnosticContains(t *testing.T, buffer *bytes.Buffer, forbidden []string, wants ...string) {
	t.Helper()
	output := buffer.String()
	if lines := assistantDiagnosticFilteredLines(output, wants...); len(lines) != 1 {
		t.Fatalf("diagnostic output = %q, want exactly one line containing %q, got %d lines %q", output, wants, len(lines), lines)
	}
	for _, value := range forbidden {
		if value != "" && strings.Contains(output, value) {
			t.Fatalf("diagnostic output = %q, must not contain %q", output, value)
		}
	}
}

func assertNoAssistantDiagnostic(t *testing.T, buffer *bytes.Buffer) {
	t.Helper()
	if strings.Contains(buffer.String(), "pii_protection_failed stage=assistant_response") {
		t.Fatalf("diagnostic output = %q, want no assistant failure line", buffer.String())
	}
}

func newAssistantDiagnosticTurn(t *testing.T) *pii.Turn {
	t.Helper()
	server := privacyHTTPServer(t)
	t.Cleanup(server.Close)
	return newAssistantDiagnosticTurnForURL(t, server.URL)
}

func newAssistantDiagnosticTurnForURL(t *testing.T, baseURL string) *pii.Turn {
	t.Helper()
	analyzer, err := pii.NewClient(pii.ClientConfig{BaseURL: baseURL, Token: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	service, err := pii.NewService(analyzer, newPrivacyTestStore())
	if err != nil {
		t.Fatal(err)
	}
	turn, err := service.Begin(context.Background(), pii.Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}, pii.Claim{TurnID: "cmpl_1", APIKeyID: "key_1", Token: "claim_1", Fence: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return turn
}

func TestPrivacyProtectionFailureReasonClassification(t *testing.T) {
	for _, test := range []struct {
		name string
		err  error
		want string
	}{
		{name: "placeholder prioritized over invalid response", err: fmt.Errorf("%w: %w", pii.ErrInvalidResponse, pii.ErrPlaceholder), want: "placeholder_conflict"},
		{name: "placeholder wrapped with arbitrary prefix", err: fmt.Errorf("SECRET_TOKEN [EMAIL_9] DinDin.pdf: %w", pii.ErrPlaceholder), want: "placeholder_conflict"},
		{name: "invalid response", err: pii.ErrInvalidResponse, want: "invalid_response"},
		{name: "response too large", err: pii.ErrResponseTooLarge, want: "invalid_response"},
		{name: "unsupported json", err: fmt.Errorf("SECRET: %w", pii.ErrUnsupportedJSON), want: "unsupported_json"},
		{name: "invalid text", err: pii.ErrInvalidText, want: "invalid_text"},
		{name: "request too large", err: pii.ErrRequestTooLarge, want: "analyzer_request_too_large"},
		{name: "http 413 request too large", err: &pii.HTTPError{Status: http.StatusRequestEntityTooLarge, Code: "payload_too_large"}, want: "analyzer_request_too_large"},
		{name: "busy", err: fmt.Errorf("SECRET: %w", pii.ErrBusy), want: "analyzer_busy"},
		{name: "unavailable", err: pii.ErrUnavailable, want: "analyzer_unavailable"},
		{name: "transport", err: pii.ErrTransport, want: "analyzer_unavailable"},
		{name: "status", err: pii.ErrStatus, want: "analyzer_unavailable"},
		{name: "timeout over transport", err: fmt.Errorf("%w: %w", pii.ErrTransport, context.DeadlineExceeded), want: "analyzer_timeout"},
		{name: "deadline alone", err: fmt.Errorf("SECRET: %w", context.DeadlineExceeded), want: "analyzer_timeout"},
		{name: "claim", err: fmt.Errorf("SECRET: %w", pii.ErrClaim), want: "dictionary_claim"},
		{name: "invalid claim", err: pii.ErrInvalidClaim, want: "dictionary_claim"},
		{name: "revision", err: pii.ErrRevision, want: "dictionary_revision"},
		{name: "dictionary conflict", err: pii.ErrDictionaryConflict, want: "dictionary_revision"},
		{name: "corrupt", err: pii.ErrCorrupt, want: "dictionary_corrupt"},
		{name: "invalid dictionary", err: pii.ErrInvalidDictionary, want: "dictionary_corrupt"},
		{name: "observer over timeout", err: fmt.Errorf("%w: %w", pii.ErrObserver, context.DeadlineExceeded), want: "dictionary_observer"},
		{name: "observer alone", err: pii.ErrObserver, want: "dictionary_observer"},
		{name: "arbitrary secret error", err: errors.New("SECRET_TOKEN [EMAIL_9] DinDin.pdf https://example.test/key"), want: "unknown"},
		{name: "arbitrary wrapped secret error", err: fmt.Errorf("SECRET_TOKEN: %w", errors.New("internal detail")), want: "unknown"},
		{name: "nil", err: nil, want: "unknown"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := privacyProtectionFailureReason(test.err); got != test.want {
				t.Fatalf("reason = %q, want %q", got, test.want)
			}
		})
	}
}

func TestLogAssistantProtectionFailureRedactsArbitraryError(t *testing.T) {
	buffer := captureAssistantDiagnosticLog(t)
	rejection := newPrivacyRejection(0)
	rejection.field = "content"
	rejection.detail = "unspecified"
	logAssistantProtectionFailure(fmt.Errorf("filename DinDin.pdf token SECRET_TOKEN category SECRET_CATEGORY scope SECRET_SCOPE: %w", pii.ErrBusy), rejection)
	assertAssistantDiagnosticLine(t, buffer, "pii_protection_failed stage=assistant_response reason=analyzer_busy has_tool_calls=false rejected_field=content detail=unspecified outcome=failed duration_ms=0 turn_correlation=unavailable proposed_tool_calls=0 rejected_call_index=-1 rejected_kind=unspecified numeric_shape=none digit_bucket=none preorder_position=-1 preorder_depth=-1 top_level_arg_count=-1 tool_name=unavailable tool_category=unknown", "DinDin.pdf", "SECRET_TOKEN", "SECRET_CATEGORY", "SECRET_SCOPE")
}

func TestAssistantResponseProtectionDiagnosticWrapper(t *testing.T) {
	buffer := captureAssistantDiagnosticLog(t)
	turn := newAssistantDiagnosticTurn(t)
	ctx := pii.WithTurn(context.Background(), turn)
	usageResponse := func(message AssistantMessage) ProviderResponse {
		return ProviderResponse{Message: message, PromptTokens: 11, CompletionTokens: 7, Model: "model_test", CostUSD: 0.25, CostPresent: true}
	}
	assertUsageRetained := func(response ProviderResponse) {
		t.Helper()
		if response.PromptTokens != 11 || response.CompletionTokens != 7 || response.Model != "model_test" || response.CostUSD != 0.25 || !response.CostPresent {
			t.Fatalf("usage/cost not retained: %+v", response)
		}
	}
	assertZeroMessage := func(response ProviderResponse) {
		t.Helper()
		if response.Message.Role != "" || response.Message.Content != "" || len(response.Message.ToolCalls) != 0 {
			t.Fatalf("assistant message = %+v, want zeroed", response.Message)
		}
	}

	provider := &assistantDiagnosticProvider{response: usageResponse(AssistantMessage{Role: "assistant", Content: "hello back"})}
	protected := wrapPrivacyProvider(provider, turn)
	response, err := protected.Chat(ctx, "model", []Message{{Role: "user", Content: "hello"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if response.Message.Content != "hello back" {
		t.Fatalf("assistant content = %q, want hello back", response.Message.Content)
	}
	assertUsageRetained(response)
	assertNoAssistantDiagnostic(t, buffer)
	assertAssistantDiagnosticContains(t, buffer, []string{"http_status=200", "hello back"}, "pii_protection_succeeded stage=request outcome=succeeded", "duration_ms=", "turn_correlation=unavailable")
	assertAssistantDiagnosticContains(t, buffer, []string{"http_status=200"}, "pii_provider_execution_succeeded stage=provider_execution outcome=succeeded", "duration_ms=", "turn_correlation=unavailable", "http_status=0")
	assertAssistantDiagnosticContains(t, buffer, nil, "pii_protection_succeeded stage=assistant_response outcome=succeeded", "duration_ms=", "turn_correlation=unavailable", "has_tool_calls=false", "proposed_tool_calls=0")
	buffer.Reset()

	streamingProvider := &assistantDiagnosticStreamingProvider{response: usageResponse(AssistantMessage{Role: "assistant", Content: "hello back"})}
	protectedStreaming := wrapPrivacyProvider(streamingProvider, turn)
	streaming, ok := protectedStreaming.(StreamingProvider)
	if !ok {
		t.Fatal("wrapped streaming provider does not implement StreamingProvider")
	}
	var deltas []string
	response, err = streaming.ChatStream(ctx, "model", []Message{{Role: "user", Content: "hello"}}, nil, func(delta string) error {
		deltas = append(deltas, delta)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(deltas) != 1 || deltas[0] != "hello back" || response.Message.Content != "hello back" {
		t.Fatalf("deltas=%q content=%q, want hello back", deltas, response.Message.Content)
	}
	assertUsageRetained(response)
	assertNoAssistantDiagnostic(t, buffer)
	assertAssistantDiagnosticContains(t, buffer, []string{"http_status=200"}, "pii_protection_succeeded stage=request outcome=succeeded")
	assertAssistantDiagnosticContains(t, buffer, []string{"http_status=200"}, "pii_provider_execution_succeeded stage=provider_execution outcome=succeeded", "http_status=0")
	assertAssistantDiagnosticContains(t, buffer, nil, "pii_protection_succeeded stage=assistant_response outcome=succeeded", "has_tool_calls=false")
	buffer.Reset()

	provider.response = usageResponse(AssistantMessage{Role: "assistant", Content: "contact [EMAIL_2]"})
	callsBefore := provider.calls
	response, err = protected.Chat(ctx, "model", []Message{{Role: "user", Content: "hello"}}, nil)
	if !errors.Is(err, ErrPrivacyBoundary) || !errors.Is(err, pii.ErrPlaceholder) || !errors.Is(err, pii.ErrInvalidResponse) {
		t.Fatalf("error = %v, want privacy boundary preserving placeholder and invalid response", err)
	}
	if provider.calls != callsBefore+1 {
		t.Fatalf("provider calls = %d, want %d", provider.calls, callsBefore+1)
	}
	assertZeroMessage(response)
	assertUsageRetained(response)
	assertAssistantDiagnostic(t, buffer, "placeholder_conflict", "[EMAIL_2]", "contact")
	buffer.Reset()

	streamingProvider.response = usageResponse(AssistantMessage{Role: "assistant", Content: "contact [EMAIL_2]"})
	deltas = nil
	response, err = streaming.ChatStream(ctx, "model", []Message{{Role: "user", Content: "hello"}}, nil, func(delta string) error {
		deltas = append(deltas, delta)
		return nil
	})
	if !errors.Is(err, ErrPrivacyBoundary) || !errors.Is(err, pii.ErrPlaceholder) || !errors.Is(err, pii.ErrInvalidResponse) {
		t.Fatalf("streaming error = %v, want privacy boundary preserving placeholder and invalid response", err)
	}
	if len(deltas) != 0 {
		t.Fatalf("deltas=%q, want no unvalidated delta published", deltas)
	}
	assertZeroMessage(response)
	assertUsageRetained(response)
	assertAssistantDiagnostic(t, buffer, "placeholder_conflict", "[EMAIL_2]", "contact")
	buffer.Reset()

	provider.response = usageResponse(AssistantMessage{Role: "assistant", Content: string([]byte{0xff, 0xfe})})
	response, err = protected.Chat(ctx, "model", []Message{{Role: "user", Content: "hello"}}, nil)
	if !errors.Is(err, ErrPrivacyBoundary) || !errors.Is(err, pii.ErrInvalidText) {
		t.Fatalf("unsupported content error = %v, want privacy boundary invalid text", err)
	}
	assertZeroMessage(response)
	assertUsageRetained(response)
	assertAssistantDiagnostic(t, buffer, "invalid_text")
	buffer.Reset()

	provider.response = usageResponse(AssistantMessage{Role: "assistant", ToolCalls: []ToolCall{{ID: "call_synthetic", Name: "lookup", Arguments: `["not-an-object"]`}}})
	response, err = protected.Chat(ctx, "model", []Message{{Role: "user", Content: "hello"}}, nil)
	if !errors.Is(err, ErrPrivacyBoundary) || !errors.Is(err, pii.ErrUnsupportedJSON) {
		t.Fatalf("non-object tool call error = %v, want privacy boundary unsupported json", err)
	}
	assertZeroMessage(response)
	assertUsageRetained(response)
	assertAssistantDiagnostic(t, buffer, "unsupported_json", "not-an-object", "call_synthetic")
	buffer.Reset()

	secretErr := errors.New("SECRET_UPSTREAM_TOKEN DinDin.pdf")
	provider.response = usageResponse(AssistantMessage{Role: "assistant", Content: "hello back"})
	provider.err = secretErr
	callsBefore = provider.calls
	response, err = protected.Chat(ctx, "model", []Message{{Role: "user", Content: "hello"}}, nil)
	if err == nil || strings.Contains(err.Error(), "SECRET_UPSTREAM_TOKEN") {
		t.Fatalf("upstream error = %v, want sanitized failure", err)
	}
	if provider.calls != callsBefore+1 {
		t.Fatalf("provider calls = %d, want %d", provider.calls, callsBefore+1)
	}
	assertZeroMessage(response)
	assertUsageRetained(response)
	assertNoAssistantDiagnostic(t, buffer)
	assertAssistantDiagnosticContains(t, buffer, []string{"SECRET_UPSTREAM_TOKEN"}, "pii_provider_execution_failed stage=provider_execution", "outcome=failed", "http_status=0")
	buffer.Reset()
	provider.err = nil

	streamingProvider.response = usageResponse(AssistantMessage{Role: "assistant", Content: "hello back"})
	streamingProvider.err = secretErr
	deltas = nil
	response, err = streaming.ChatStream(ctx, "model", []Message{{Role: "user", Content: "hello"}}, nil, func(delta string) error {
		deltas = append(deltas, delta)
		return nil
	})
	if err == nil || strings.Contains(err.Error(), "SECRET_UPSTREAM_TOKEN") {
		t.Fatalf("streaming upstream error = %v, want sanitized failure", err)
	}
	if len(deltas) != 0 {
		t.Fatalf("deltas=%q, want none on upstream failure", deltas)
	}
	assertZeroMessage(response)
	assertUsageRetained(response)
	assertNoAssistantDiagnostic(t, buffer)
	assertAssistantDiagnosticContains(t, buffer, []string{"SECRET_UPSTREAM_TOKEN"}, "pii_provider_execution_failed stage=provider_execution", "outcome=failed", "http_status=0")
	buffer.Reset()
	streamingProvider.err = nil

	provider.response = usageResponse(AssistantMessage{Role: "assistant", Content: "hello back"})
	callsBefore = provider.calls
	response, err = protected.Chat(ctx, "model", []Message{{Role: "user", Content: "request [EMAIL_9]"}}, nil)
	if !errors.Is(err, ErrPrivacyBoundary) || !errors.Is(err, pii.ErrPlaceholder) {
		t.Fatalf("request error = %v, want privacy boundary placeholder", err)
	}
	if provider.calls != callsBefore {
		t.Fatalf("provider calls = %d, want %d on request failure", provider.calls, callsBefore)
	}
	if len(response.Message.Content) != 0 || response.PromptTokens != 0 {
		t.Fatalf("request failure response = %+v, want empty", response)
	}
	assertNoAssistantDiagnostic(t, buffer)
	assertAssistantDiagnosticContains(t, buffer, []string{"[EMAIL_9]", "SECRET_UPSTREAM_TOKEN"}, "pii_protection_failed stage=request", "reason=placeholder_conflict", "outcome=failed", "duration_ms=", "turn_correlation=unavailable")
	if strings.Contains(buffer.String(), "pii_provider_execution_succeeded") {
		t.Fatalf("diagnostic output = %q, want no provider execution line on request failure", buffer.String())
	}
}

func TestAssistantResponseDisplayIgnoresAnalyzer413Diagnostic(t *testing.T) {
	buffer := captureAssistantDiagnosticLog(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request privacyHTTPAnalysisRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if request.Text == "hello back" {
			w.WriteHeader(http.StatusRequestEntityTooLarge)
			_, _ = w.Write([]byte(`{"code":"payload_too_large"}`))
			return
		}
		response := privacyHTTPAnalysisResponse{DictionaryDelta: map[string]string{}}
		response.Results = append(response.Results, struct {
			InputID        string `json:"input_id"`
			AnonymizedText string `json:"anonymized_text"`
			Statistics     struct {
				PlaceholderCount int `json:"placeholder_count"`
			} `json:"statistics"`
		}{InputID: "text", AnonymizedText: request.Text})
		_ = json.NewEncoder(w).Encode(response)
	}))
	t.Cleanup(server.Close)
	turn := newAssistantDiagnosticTurnForURL(t, server.URL)
	ctx := withDisplayPrivacyBinding(pii.WithTurn(context.Background(), turn), turn.Scope().ProjectID, turn.Scope().ProjectID)
	provider := &assistantDiagnosticProvider{response: ProviderResponse{Message: AssistantMessage{Role: "assistant", Content: "hello back"}, PromptTokens: 11, CompletionTokens: 7, Model: "model_test", CostUSD: 0.25, CostPresent: true}}
	protected := wrapPrivacyProvider(provider, turn)
	response, err := protected.Chat(ctx, "model", []Message{{Role: "user", Content: "hello"}}, nil)
	if err != nil {
		t.Fatalf("413 error = %v, want display text delivered without analyzer", err)
	}
	if response.Message.Content != "hello back" {
		t.Fatalf("assistant message = %+v, want display text preserved", response.Message)
	}
	if response.PromptTokens != 11 || response.CompletionTokens != 7 || response.Model != "model_test" || response.CostUSD != 0.25 || !response.CostPresent {
		t.Fatalf("usage/cost not retained: %+v", response)
	}
	assertNoAssistantDiagnostic(t, buffer)
}

func TestAssistantResponseProtectionDiagnosticFields(t *testing.T) {
	buffer := captureAssistantDiagnosticLog(t)
	turn := newAssistantDiagnosticTurn(t)
	ctx := pii.WithTurn(context.Background(), turn)
	if _, err := turn.Text(ctx, "alice@example.test"); err != nil {
		t.Fatal(err)
	}
	provider := &assistantDiagnosticProvider{}
	protected := wrapPrivacyProvider(provider, turn)
	validCall := ToolCall{ID: "call_1", Name: "lookup", Arguments: `{"q":"x"}`}
	for _, test := range []struct {
		name      string
		message   AssistantMessage
		want      string
		sentinel  error
		forbidden []string
	}{
		{name: "data uri content without tool proposal", message: AssistantMessage{Role: "assistant", Content: "data:image/png;base64,SECRET_DATA_URI\nINJECTED_LINE"}, want: "pii_protection_failed stage=assistant_response reason=unsupported_json has_tool_calls=false rejected_field=content detail=data_uri", sentinel: pii.ErrUnsupportedJSON, forbidden: []string{"SECRET_DATA_URI", "INJECTED_LINE", "data:image"}},
		{name: "base64 like content without tool proposal", message: AssistantMessage{Role: "assistant", Content: strings.Repeat("QUJD", 40)}, want: "pii_protection_failed stage=assistant_response reason=unsupported_json has_tool_calls=false rejected_field=content detail=base64_like_text", sentinel: pii.ErrUnsupportedJSON, forbidden: []string{strings.Repeat("QUJD", 40)}},
		{name: "content fails before tool proposal", message: AssistantMessage{Role: "assistant", Content: "data:text/plain;base64,SECRET_CONTENT_FIRST", ToolCalls: []ToolCall{{ID: "call_SECRET_ID", Name: "lookup\nSECRET_NAME", Arguments: "{"}}}, want: "pii_protection_failed stage=assistant_response reason=unsupported_json has_tool_calls=true rejected_field=content detail=data_uri", sentinel: pii.ErrUnsupportedJSON, forbidden: []string{"SECRET_CONTENT_FIRST", "call_SECRET_ID", "SECRET_NAME"}},
		{name: "placeholder content fallback detail", message: AssistantMessage{Role: "assistant", Content: "contact [EMAIL_2]"}, want: "pii_protection_failed stage=assistant_response reason=placeholder_conflict has_tool_calls=false rejected_field=content detail=unspecified", sentinel: pii.ErrPlaceholder, forbidden: []string{"[EMAIL_2]", "contact"}},
		{name: "tool call id rewritten", message: AssistantMessage{Role: "assistant", Content: "hello back", ToolCalls: []ToolCall{{ID: "alice@example.test\nSECRET_ID", Name: "lookup", Arguments: `{"q":"x"}`}}}, want: "pii_protection_failed stage=assistant_response reason=unsupported_json has_tool_calls=true rejected_field=tool_call_id detail=schema_text_rewritten", sentinel: pii.ErrUnsupportedJSON, forbidden: []string{"SECRET_ID", "alice@example.test"}},
		{name: "tool call name rewritten", message: AssistantMessage{Role: "assistant", Content: "hello back", ToolCalls: []ToolCall{{ID: "call_1", Name: "Alice Researcher\nSECRET_TOOL_NAME", Arguments: `{"q":"x"}`}}}, want: "pii_protection_failed stage=assistant_response reason=unsupported_json has_tool_calls=true rejected_field=tool_call_name detail=schema_text_rewritten", sentinel: pii.ErrUnsupportedJSON, forbidden: []string{"SECRET_TOOL_NAME", "Alice Researcher"}},
		{name: "empty arguments", message: AssistantMessage{Role: "assistant", Content: "hello back", ToolCalls: []ToolCall{{ID: "call_1", Name: "lookup", Arguments: "  \n\t"}}}, want: "pii_protection_failed stage=assistant_response reason=unsupported_json has_tool_calls=true rejected_field=tool_call_arguments detail=empty_arguments", sentinel: pii.ErrUnsupportedJSON},
		{name: "malformed arguments", message: AssistantMessage{Role: "assistant", Content: "hello back", ToolCalls: []ToolCall{{ID: "call_1", Name: "lookup", Arguments: `{"q":}`}}}, want: "pii_protection_failed stage=assistant_response reason=unsupported_json has_tool_calls=true rejected_field=tool_call_arguments detail=json_decode_or_validation_failed", sentinel: pii.ErrUnsupportedJSON, forbidden: []string{`{"q":}`}},
		{name: "duplicate key arguments", message: AssistantMessage{Role: "assistant", Content: "hello back", ToolCalls: []ToolCall{{ID: "call_1", Name: "lookup", Arguments: `{"q":1,"q":2}`}}}, want: "pii_protection_failed stage=assistant_response reason=unsupported_json has_tool_calls=true rejected_field=tool_call_arguments detail=json_decode_or_validation_failed", sentinel: pii.ErrUnsupportedJSON, forbidden: []string{`"q":1`}},
		{name: "trailing value arguments", message: AssistantMessage{Role: "assistant", Content: "hello back", ToolCalls: []ToolCall{{ID: "call_1", Name: "lookup", Arguments: `{"q":1} {"q":2}`}}}, want: "pii_protection_failed stage=assistant_response reason=unsupported_json has_tool_calls=true rejected_field=tool_call_arguments detail=json_decode_or_validation_failed", sentinel: pii.ErrUnsupportedJSON, forbidden: []string{`{"q":1} {"q":2}`}},
		{name: "arguments not object", message: AssistantMessage{Role: "assistant", Content: "hello back", ToolCalls: []ToolCall{{ID: "call_1", Name: "lookup", Arguments: `["SECRET_NOT_OBJECT"]`}}}, want: "pii_protection_failed stage=assistant_response reason=unsupported_json has_tool_calls=true rejected_field=tool_call_arguments detail=json_not_object", sentinel: pii.ErrUnsupportedJSON, forbidden: []string{"SECRET_NOT_OBJECT"}},
		{name: "nested normalized key collision", message: AssistantMessage{Role: "assistant", Content: "hello back", ToolCalls: []ToolCall{{ID: "call_1", Name: "lookup", Arguments: `{"outer":{"alice@example.test":1,"[EMAIL_1]":2}}`}}}, want: "pii_protection_failed stage=assistant_response reason=unsupported_json has_tool_calls=true rejected_field=tool_call_arguments detail=normalized_key_collision", sentinel: pii.ErrUnsupportedJSON, forbidden: []string{"alice@example.test", "[EMAIL_1]"}},
		{name: "nested data uri", message: AssistantMessage{Role: "assistant", Content: "hello back", ToolCalls: []ToolCall{{ID: "call_1", Name: "lookup", Arguments: `{"outer":[{"note":"data:text/plain;base64,SECRET_NESTED"}]}`}}}, want: "pii_protection_failed stage=assistant_response reason=unsupported_json has_tool_calls=true rejected_field=tool_call_arguments detail=data_uri", sentinel: pii.ErrUnsupportedJSON, forbidden: []string{"SECRET_NESTED"}},
		{name: "nested rejected numeric value", message: AssistantMessage{Role: "assistant", Content: "hello back", ToolCalls: []ToolCall{{ID: "call_1", Name: "lookup", Arguments: `{"outer":{"count":12345678}}`}}}, want: "pii_protection_failed stage=assistant_response reason=unsupported_json has_tool_calls=true rejected_field=tool_call_arguments detail=rejected_numeric_value", sentinel: pii.ErrUnsupportedJSON, forbidden: []string{"12345678"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			buffer.Reset()
			provider.err = nil
			provider.response = ProviderResponse{Message: test.message, PromptTokens: 11, CompletionTokens: 7, Model: "model_test", CostUSD: 0.25, CostPresent: true}
			response, err := protected.Chat(ctx, "model", []Message{{Role: "user", Content: "hello"}}, nil)
			if !errors.Is(err, ErrPrivacyBoundary) || !errors.Is(err, test.sentinel) {
				t.Fatalf("error = %v, want privacy boundary sentinel %v", err, test.sentinel)
			}
			if response.Message.Role != "" || response.Message.Content != "" || len(response.Message.ToolCalls) != 0 {
				t.Fatalf("assistant message = %+v, want zeroed", response.Message)
			}
			if response.PromptTokens != 11 || response.CompletionTokens != 7 || response.Model != "model_test" || response.CostUSD != 0.25 || !response.CostPresent {
				t.Fatalf("usage/cost not retained: %+v", response)
			}
			assertAssistantDiagnosticContains(t, buffer, test.forbidden, test.want, "outcome=failed", "turn_correlation=unavailable")
		})
	}
	buffer.Reset()
	provider.err = nil
	provider.response = ProviderResponse{Message: AssistantMessage{Role: "assistant", Content: "hello back", ToolCalls: []ToolCall{validCall}}, PromptTokens: 11, CompletionTokens: 7, Model: "model_test", CostUSD: 0.25, CostPresent: true}
	response, err := protected.Chat(ctx, "model", []Message{{Role: "user", Content: "hello"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(response.Message.ToolCalls) != 1 || response.Message.ToolCalls[0].Arguments != `{"q":"x"}` {
		t.Fatalf("protected tool calls = %+v, want retained proposal", response.Message.ToolCalls)
	}
	assertNoAssistantDiagnostic(t, buffer)
	assertAssistantDiagnosticContains(t, buffer, nil, "pii_protection_succeeded stage=assistant_response outcome=succeeded", "has_tool_calls=true", "proposed_tool_calls=1")
	buffer.Reset()
	numericService, err := pii.NewService(privacyNumericAnalyzer{}, newPrivacyTestStore())
	if err != nil {
		t.Fatal(err)
	}
	numericTurn, err := numericService.Begin(context.Background(), pii.Scope{ProjectID: "prj_9", WorkspaceID: "wsp_9", ChatID: "cht_9"}, pii.Claim{TurnID: "cmpl_9", APIKeyID: "key_9", Token: "claim_9", Fence: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	numericProvider := &assistantDiagnosticProvider{response: ProviderResponse{Message: AssistantMessage{Role: "assistant", Content: "hello back", ToolCalls: []ToolCall{{ID: "call_1", Name: "lookup", Arguments: `{"count":123}`}}}, PromptTokens: 11, CompletionTokens: 7, Model: "model_test", CostUSD: 0.25, CostPresent: true}}
	numericResponse, err := wrapPrivacyProvider(numericProvider, numericTurn).Chat(pii.WithTurn(context.Background(), numericTurn), "model", []Message{{Role: "user", Content: "hello"}}, nil)
	if !errors.Is(err, ErrPrivacyBoundary) || !errors.Is(err, pii.ErrUnsupportedJSON) {
		t.Fatalf("numeric rewritten error = %v, want privacy boundary unsupported json", err)
	}
	if len(numericResponse.Message.ToolCalls) != 0 || numericResponse.PromptTokens != 11 {
		t.Fatalf("numeric rewritten response = %+v, want zeroed message with retained usage", numericResponse)
	}
	assertAssistantDiagnosticContains(t, buffer, []string{"123"}, "detail=rejected_numeric_value", "rejected_kind=numeric_rewritten", "numeric_shape=integer", "digit_bucket=lt7", "preorder_position=2", "preorder_depth=1", "top_level_arg_count=1")
	buffer.Reset()
	streamingProvider := &assistantDiagnosticStreamingProvider{response: ProviderResponse{Message: AssistantMessage{Role: "assistant", Content: "hello back", ToolCalls: []ToolCall{{ID: "call_1", Name: "lookup", Arguments: `["streamed-not-object"]`}}}, PromptTokens: 11, CompletionTokens: 7, Model: "model_test", CostUSD: 0.25, CostPresent: true}}
	streaming, ok := wrapPrivacyProvider(streamingProvider, turn).(StreamingProvider)
	if !ok {
		t.Fatal("wrapped streaming provider does not implement StreamingProvider")
	}
	var deltas []string
	response, err = streaming.ChatStream(ctx, "model", []Message{{Role: "user", Content: "hello"}}, nil, func(delta string) error {
		deltas = append(deltas, delta)
		return nil
	})
	if !errors.Is(err, ErrPrivacyBoundary) || !errors.Is(err, pii.ErrUnsupportedJSON) {
		t.Fatalf("streaming error = %v, want privacy boundary unsupported json", err)
	}
	if len(deltas) != 0 {
		t.Fatalf("deltas = %q, want no unvalidated delta published", deltas)
	}
	if len(response.Message.ToolCalls) != 0 || response.PromptTokens != 11 || response.CompletionTokens != 7 {
		t.Fatalf("streaming response = %+v, want zeroed message with retained usage", response)
	}
	assertAssistantDiagnosticContains(t, buffer, []string{"streamed-not-object", "call_1", "lookup"}, "detail=json_not_object", "rejected_kind=json_not_object", "top_level_arg_count=-1", "preorder_position=-1", "preorder_depth=-1")
	buffer.Reset()
	directRejection := newPrivacyRejection(0)
	directRejection.field = "content"
	directRejection.detail = "unsupported_json"
	logAssistantProtectionFailure(fmt.Errorf("SECRET_DIRECT_LINE\nINJECTED_DIRECT: %w", pii.ErrUnsupportedJSON), directRejection)
	assertAssistantDiagnosticLine(t, buffer, "pii_protection_failed stage=assistant_response reason=unsupported_json has_tool_calls=false rejected_field=content detail=unsupported_json outcome=failed duration_ms=0 turn_correlation=unavailable proposed_tool_calls=0 rejected_call_index=-1 rejected_kind=unsupported_json numeric_shape=none digit_bucket=none preorder_position=-1 preorder_depth=-1 top_level_arg_count=-1 tool_name=unavailable tool_category=unknown", "SECRET_DIRECT_LINE", "INJECTED_DIRECT")
	buffer.Reset()
	directRejection.detail = "unspecified"
	logAssistantProtectionFailure(fmt.Errorf("SECRET_BUSY_LINE\nINJECTED_BUSY: %w", pii.ErrBusy), directRejection)
	assertAssistantDiagnosticLine(t, buffer, "pii_protection_failed stage=assistant_response reason=analyzer_busy has_tool_calls=false rejected_field=content detail=unspecified outcome=failed duration_ms=0 turn_correlation=unavailable proposed_tool_calls=0 rejected_call_index=-1 rejected_kind=unspecified numeric_shape=none digit_bucket=none preorder_position=-1 preorder_depth=-1 top_level_arg_count=-1 tool_name=unavailable tool_category=unknown", "SECRET_BUSY_LINE", "INJECTED_BUSY")
}

type diagnosticNumericRewriteAnalyzer struct{}

func (diagnosticNumericRewriteAnalyzer) Analyze(_ context.Context, text string, _ map[string]string) (string, map[string]string, error) {
	placeholders := map[string]string{"123": "[AMOUNT_1]", "12.5": "[AMOUNT_2]", "1.5e3": "[AMOUNT_3]", "-42": "[AMOUNT_4]", "123456": "[AMOUNT_5]"}
	if placeholder, ok := placeholders[text]; ok {
		return placeholder, map[string]string{placeholder: text}, nil
	}
	return text, map[string]string{}, nil
}

func newAssistantDiagnosticTurnWithID(t *testing.T, turnID string) *pii.Turn {
	t.Helper()
	server := privacyHTTPServer(t)
	t.Cleanup(server.Close)
	analyzer, err := pii.NewClient(pii.ClientConfig{BaseURL: server.URL, Token: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	service, err := pii.NewService(analyzer, newPrivacyTestStore())
	if err != nil {
		t.Fatal(err)
	}
	turn, err := service.Begin(context.Background(), pii.Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}, pii.Claim{TurnID: turnID, APIKeyID: "key_1", Token: "claim_1", Fence: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return turn
}

func runAssistantDiagnosticChat(t *testing.T, buffer *bytes.Buffer, turn *pii.Turn, message AssistantMessage, offered []Tool) {
	t.Helper()
	buffer.Reset()
	provider := &assistantDiagnosticProvider{response: ProviderResponse{Message: message, PromptTokens: 11, CompletionTokens: 7, Model: "model_test", CostUSD: 0.25, CostPresent: true}}
	ctx := pii.WithTurn(context.Background(), turn)
	response, err := wrapPrivacyProvider(provider, turn).Chat(ctx, "model", []Message{{Role: "user", Content: "hello"}}, offered)
	if !errors.Is(err, ErrPrivacyBoundary) {
		t.Fatalf("error = %v, want privacy boundary", err)
	}
	if len(response.Message.ToolCalls) != 0 || response.PromptTokens != 11 {
		t.Fatalf("response = %+v, want zeroed message with retained usage", response)
	}
}

func TestAssistantDiagnosticNumericBranches(t *testing.T) {
	buffer := captureAssistantDiagnosticLog(t)
	turn := newAssistantDiagnosticTurn(t)
	longCases := []struct {
		name      string
		arguments string
		forbidden string
		wants     []string
	}{
		{name: "long integer", arguments: `{"count":12345678}`, forbidden: "12345678", wants: []string{"rejected_kind=numeric_long_digit_sequence", "numeric_shape=integer", "digit_bucket=7_9", "preorder_position=2", "preorder_depth=1", "top_level_arg_count=1"}},
		{name: "long decimal", arguments: `{"count":1234567.89}`, forbidden: "1234567.89", wants: []string{"rejected_kind=numeric_long_digit_sequence", "numeric_shape=decimal", "digit_bucket=7_9"}},
		{name: "long exponent", arguments: `{"count":1.23456789e10}`, forbidden: "1.23456789e10", wants: []string{"rejected_kind=numeric_long_digit_sequence", "numeric_shape=exponent", "digit_bucket=10_15"}},
		{name: "long negative integer", arguments: `{"count":-12345678}`, forbidden: "-12345678", wants: []string{"numeric_shape=neg_integer", "digit_bucket=7_9"}},
		{name: "long sixteen digits", arguments: `{"count":1234567890123456}`, forbidden: "1234567890123456", wants: []string{"digit_bucket=16_31"}},
		{name: "long huge", arguments: `{"count":` + strings.Repeat("9", 40) + `}`, forbidden: strings.Repeat("9", 40), wants: []string{"digit_bucket=32_plus"}},
		{name: "long nested", arguments: `{"outer":{"count":987654321}}`, forbidden: "987654321", wants: []string{"preorder_position=4", "preorder_depth=2", "digit_bucket=7_9"}},
	}
	for _, test := range longCases {
		t.Run(test.name, func(t *testing.T) {
			runAssistantDiagnosticChat(t, buffer, turn, AssistantMessage{Role: "assistant", Content: "hello back", ToolCalls: []ToolCall{{ID: "call_1", Name: "read", Arguments: test.arguments}}}, []Tool{{Name: "read", Kind: ToolKindKnowledge}})
			assertAssistantDiagnosticContains(t, buffer, []string{test.forbidden}, append([]string{"detail=rejected_numeric_value", "tool_name=read", "tool_category=knowledge", "duration_ms="}, test.wants...)...)
		})
	}
	service, err := pii.NewService(diagnosticNumericRewriteAnalyzer{}, newPrivacyTestStore())
	if err != nil {
		t.Fatal(err)
	}
	rewrittenTurn, err := service.Begin(context.Background(), pii.Scope{ProjectID: "prj_2", WorkspaceID: "wsp_2", ChatID: "cht_2"}, pii.Claim{TurnID: "cmpl_2", APIKeyID: "key_2", Token: "claim_2", Fence: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	rewrittenCases := []struct {
		name      string
		arguments string
		forbidden string
		wants     []string
	}{
		{name: "rewritten integer", arguments: `{"count":123}`, forbidden: "123", wants: []string{"numeric_shape=integer"}},
		{name: "rewritten decimal", arguments: `{"count":12.5}`, forbidden: "12.5", wants: []string{"numeric_shape=decimal"}},
		{name: "rewritten exponent", arguments: `{"count":1.5e3}`, forbidden: "1.5e3", wants: []string{"numeric_shape=exponent"}},
		{name: "rewritten negative", arguments: `{"count":-42}`, forbidden: "-42", wants: []string{"numeric_shape=neg_integer"}},
		{name: "rewritten six digits", arguments: `{"count":123456}`, forbidden: "123456", wants: []string{"numeric_shape=integer"}},
	}
	for _, test := range rewrittenCases {
		t.Run(test.name, func(t *testing.T) {
			runAssistantDiagnosticChat(t, buffer, rewrittenTurn, AssistantMessage{Role: "assistant", Content: "hello back", ToolCalls: []ToolCall{{ID: "call_1", Name: "read", Arguments: test.arguments}}}, []Tool{{Name: "read", Kind: ToolKindKnowledge}})
			assertAssistantDiagnosticContains(t, buffer, []string{test.forbidden}, append([]string{"detail=rejected_numeric_value", "rejected_kind=numeric_rewritten", "digit_bucket=lt7", "preorder_position=2", "preorder_depth=1", "top_level_arg_count=1"}, test.wants...)...)
		})
	}
}

func TestAssistantDiagnosticPreorderAndToolClassification(t *testing.T) {
	buffer := captureAssistantDiagnosticLog(t)
	turn := newAssistantDiagnosticTurn(t)
	runAssistantDiagnosticChat(t, buffer, turn, AssistantMessage{Role: "assistant", Content: "hello back", ToolCalls: []ToolCall{{ID: "call_1", Name: "read", Arguments: `{"b":12345678,"a":[{"x":"ok"},9999999]}`}}}, []Tool{{Name: "read", Kind: ToolKindKnowledge}})
	assertAssistantDiagnosticContains(t, buffer, []string{"9999999", "12345678", "\"x\""}, "preorder_position=6", "preorder_depth=2", "top_level_arg_count=2", "digit_bucket=7_9")
	runAssistantDiagnosticChat(t, buffer, turn, AssistantMessage{Role: "assistant", Content: "hello back", ToolCalls: []ToolCall{{ID: "call_1", Name: "read", Arguments: `{"data:text/plain;base64,SECRET_KEY":1}`}}}, []Tool{{Name: "read", Kind: ToolKindKnowledge}})
	assertAssistantDiagnosticContains(t, buffer, []string{"SECRET_KEY"}, "detail=data_uri", "rejected_kind=data_uri", "preorder_position=1", "preorder_depth=1", "top_level_arg_count=1")
	for _, test := range []struct {
		name     string
		toolName string
		offered  []Tool
		wants    []string
		forbid   []string
	}{
		{name: "vetted delegate offered", toolName: "delegate_task", offered: []Tool{{Name: "delegate_task", Kind: ToolKindServer}}, wants: []string{"tool_name=delegate_task", "tool_category=server"}},
		{name: "vetted delegate not offered", toolName: "delegate_task", wants: []string{"tool_name=unavailable", "tool_category=unknown"}, forbid: []string{"tool_name=delegate_task"}},
		{name: "vetted offered mismatched kind", toolName: "calculator", offered: []Tool{{Name: "calculator", Kind: ToolKindClient}}, wants: []string{"tool_name=calculator", "tool_category=client"}},
		{name: "vetted offered invalid kind", toolName: "read", offered: []Tool{{Name: "read", Kind: "SECRET_KIND_XYZ"}}, wants: []string{"tool_name=unavailable", "tool_category=unknown"}, forbid: []string{"SECRET_KIND_XYZ", "tool_name=read"}},
		{name: "arbitrary offered client", toolName: "SECRET_TOOL_XYZ", offered: []Tool{{Name: "SECRET_TOOL_XYZ", Kind: ToolKindClient}}, wants: []string{"tool_name=unavailable", "tool_category=client"}, forbid: []string{"SECRET_TOOL_XYZ"}},
		{name: "arbitrary offered invalid kind", toolName: "SECRET_TOOL_XYZ", offered: []Tool{{Name: "SECRET_TOOL_XYZ", Kind: "SECRET_KIND_XYZ"}}, wants: []string{"tool_name=unavailable", "tool_category=unknown"}, forbid: []string{"SECRET_TOOL_XYZ", "SECRET_KIND_XYZ"}},
		{name: "arbitrary not offered", toolName: "SECRET_TOOL_XYZ", wants: []string{"tool_name=unavailable", "tool_category=unknown"}, forbid: []string{"SECRET_TOOL_XYZ"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			runAssistantDiagnosticChat(t, buffer, turn, AssistantMessage{Role: "assistant", Content: "hello back", ToolCalls: []ToolCall{{ID: "call_SECRET", Name: test.toolName, Arguments: `{"count":12345678}`}}}, test.offered)
			assertAssistantDiagnosticContains(t, buffer, append([]string{"12345678", "call_SECRET"}, test.forbid...), test.wants...)
		})
	}
	runAssistantDiagnosticChat(t, buffer, turn, AssistantMessage{Role: "assistant", Content: "hello back", ToolCalls: []ToolCall{{ID: "call_1", Name: "read", Arguments: `{"q":"x"}`}, {ID: "call_2", Name: "write", Arguments: `{"count":12345678}`}, {ID: "call_3", Name: "list", Arguments: `{"q":"y"}`}}}, []Tool{{Name: "read", Kind: ToolKindKnowledge}, {Name: "write", Kind: ToolKindKnowledge}, {Name: "list", Kind: ToolKindKnowledge}})
	assertAssistantDiagnosticContains(t, buffer, []string{"12345678"}, "proposed_tool_calls=3", "rejected_call_index=1", "tool_name=write", "tool_category=knowledge")
}

func TestAssistantDiagnosticTurnCorrelation(t *testing.T) {
	buffer := captureAssistantDiagnosticLog(t)
	turn := newAssistantDiagnosticTurnWithID(t, "cmpl_01ARZ3NDEKTSV4RRFFQ69G5FAV")
	runAssistantDiagnosticChat(t, buffer, turn, AssistantMessage{Role: "assistant", Content: "hello back", ToolCalls: []ToolCall{{ID: "call_1", Name: "read", Arguments: `{"count":12345678}`}}}, []Tool{{Name: "read", Kind: ToolKindKnowledge}})
	assertAssistantDiagnosticContains(t, buffer, []string{"12345678"}, "turn_correlation=cmpl_01ARZ3NDEKTSV4RRFFQ69G5FAV", "outcome=failed")
	shortTurn := newAssistantDiagnosticTurnWithID(t, "cmpl_1")
	runAssistantDiagnosticChat(t, buffer, shortTurn, AssistantMessage{Role: "assistant", Content: "hello back", ToolCalls: []ToolCall{{ID: "call_1", Name: "read", Arguments: `{"count":12345678}`}}}, []Tool{{Name: "read", Kind: ToolKindKnowledge}})
	assertAssistantDiagnosticContains(t, buffer, []string{"12345678", "cmpl_1"}, "pii_protection_failed stage=assistant_response", "turn_correlation=unavailable")
}

func TestPrivacyProviderExecutionFailureDiagnostic(t *testing.T) {
	buffer := captureAssistantDiagnosticLog(t)
	turn := newAssistantDiagnosticTurn(t)
	ctx := pii.WithTurn(context.Background(), turn)
	for _, test := range []struct {
		name      string
		err       error
		wants     []string
		forbidden []string
	}{
		{name: "http status", err: &ProviderError{StatusCode: 429, Body: "SECRET_PROVIDER_BODY"}, wants: []string{"outcome=failed", "http_status=429"}, forbidden: []string{"SECRET_PROVIDER_BODY"}},
		{name: "cancelled", err: fmt.Errorf("SECRET_PROVIDER_BODY: %w", context.Canceled), wants: []string{"outcome=cancelled", "http_status=0"}, forbidden: []string{"SECRET_PROVIDER_BODY"}},
		{name: "timeout", err: fmt.Errorf("SECRET_PROVIDER_BODY: %w", context.DeadlineExceeded), wants: []string{"outcome=timeout", "http_status=0"}, forbidden: []string{"SECRET_PROVIDER_BODY"}},
		{name: "unsanitized status", err: &ProviderError{StatusCode: 9999, Body: "SECRET_PROVIDER_BODY"}, wants: []string{"outcome=failed", "http_status=0"}, forbidden: []string{"SECRET_PROVIDER_BODY"}},
		{name: "pii http status", err: &pii.HTTPError{Status: 502, Code: "SECRET_PROVIDER_BODY"}, wants: []string{"outcome=failed", "http_status=502"}, forbidden: []string{"SECRET_PROVIDER_BODY"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			buffer.Reset()
			provider := &assistantDiagnosticProvider{err: test.err}
			_, err := wrapPrivacyProvider(provider, turn).Chat(ctx, "model", []Message{{Role: "user", Content: "hello"}}, nil)
			if err == nil {
				t.Fatal("error = nil, want provider failure")
			}
			assertAssistantDiagnosticContains(t, buffer, test.forbidden, append([]string{"pii_provider_execution_failed stage=provider_execution", "duration_ms=", "turn_correlation=unavailable"}, test.wants...)...)
		})
	}
	buffer.Reset()
	streamingProvider := &assistantDiagnosticStreamingProvider{err: &ProviderError{StatusCode: 503, Body: "SECRET_PROVIDER_BODY"}}
	streaming, ok := wrapPrivacyProvider(streamingProvider, turn).(StreamingProvider)
	if !ok {
		t.Fatal("wrapped streaming provider does not implement StreamingProvider")
	}
	_, err := streaming.ChatStream(ctx, "model", []Message{{Role: "user", Content: "hello"}}, nil, nil)
	if err == nil {
		t.Fatal("streaming error = nil, want provider failure")
	}
	assertAssistantDiagnosticContains(t, buffer, []string{"SECRET_PROVIDER_BODY"}, "pii_provider_execution_failed stage=provider_execution", "outcome=failed", "http_status=503")
}

func TestPrivacyProviderExecutionSuccessDiagnostic(t *testing.T) {
	buffer := captureAssistantDiagnosticLog(t)
	canonicalTurn := "cmpl_01ARZ3NDEKTSV4RRFFQ69G5FAV"
	turn := newAssistantDiagnosticTurnWithID(t, canonicalTurn)
	ctx := pii.WithTurn(context.Background(), turn)
	provider := &assistantDiagnosticProvider{response: ProviderResponse{Message: AssistantMessage{Role: "assistant", Content: "hello back"}, PromptTokens: 11, CompletionTokens: 7}}
	response, err := wrapPrivacyProvider(provider, turn).Chat(ctx, "model", []Message{{Role: "user", Content: "hello"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if response.Message.Content != "hello back" {
		t.Fatalf("content = %q, want hello back", response.Message.Content)
	}
	assertAssistantDiagnosticContains(t, buffer, []string{"http_status=200", "hello back"}, "pii_provider_execution_succeeded stage=provider_execution outcome=succeeded", "duration_ms=", "turn_correlation="+canonicalTurn, "http_status=0")
	assertAssistantDiagnosticContains(t, buffer, nil, "pii_protection_succeeded stage=request outcome=succeeded", "turn_correlation="+canonicalTurn)
	assertAssistantDiagnosticContains(t, buffer, nil, "pii_protection_succeeded stage=assistant_response outcome=succeeded", "turn_correlation="+canonicalTurn)
	buffer.Reset()
	streamingProvider := &assistantDiagnosticStreamingProvider{response: ProviderResponse{Message: AssistantMessage{Role: "assistant", Content: "hello back"}}}
	streaming, ok := wrapPrivacyProvider(streamingProvider, turn).(StreamingProvider)
	if !ok {
		t.Fatal("wrapped streaming provider does not implement StreamingProvider")
	}
	var deltas []string
	if _, err := streaming.ChatStream(ctx, "model", []Message{{Role: "user", Content: "hello"}}, nil, func(delta string) error { deltas = append(deltas, delta); return nil }); err != nil {
		t.Fatal(err)
	}
	if len(deltas) != 1 || deltas[0] != "hello back" {
		t.Fatalf("deltas = %q, want hello back", deltas)
	}
	assertAssistantDiagnosticContains(t, buffer, []string{"http_status=200"}, "pii_provider_execution_succeeded stage=provider_execution outcome=succeeded", "turn_correlation="+canonicalTurn, "http_status=0")
}

func TestPrivacyProtectionRequestFailureDiagnostic(t *testing.T) {
	buffer := captureAssistantDiagnosticLog(t)
	canonicalTurn := "cmpl_01ARZ3NDEKTSV4RRFFQ69G5FAV"
	turn := newAssistantDiagnosticTurnWithID(t, canonicalTurn)
	ctx := pii.WithTurn(context.Background(), turn)
	provider := &assistantDiagnosticProvider{response: ProviderResponse{Message: AssistantMessage{Role: "assistant", Content: "hello back"}}}
	_, err := wrapPrivacyProvider(provider, turn).Chat(ctx, "model", []Message{{Role: "user", Content: "request [EMAIL_9]"}}, nil)
	if !errors.Is(err, ErrPrivacyBoundary) || !errors.Is(err, pii.ErrPlaceholder) {
		t.Fatalf("error = %v, want privacy boundary placeholder", err)
	}
	if provider.calls != 0 {
		t.Fatalf("provider calls = %d, want 0 on request failure", provider.calls)
	}
	assertAssistantDiagnosticContains(t, buffer, []string{"[EMAIL_9]", "request [EMAIL_9]"}, "pii_protection_failed stage=request", "reason=placeholder_conflict", "outcome=failed", "duration_ms=", "turn_correlation="+canonicalTurn)
	assertNoAssistantDiagnostic(t, buffer)
	if strings.Contains(buffer.String(), "pii_provider_execution") || strings.Contains(buffer.String(), "stage=assistant_response") {
		t.Fatalf("diagnostic output = %q, want only the request failure line", buffer.String())
	}
	buffer.Reset()
	streamingProvider := &assistantDiagnosticStreamingProvider{response: ProviderResponse{Message: AssistantMessage{Role: "assistant", Content: "hello back"}}}
	streaming, ok := wrapPrivacyProvider(streamingProvider, turn).(StreamingProvider)
	if !ok {
		t.Fatal("wrapped streaming provider does not implement StreamingProvider")
	}
	if _, err := streaming.ChatStream(ctx, "model", []Message{{Role: "user", Content: "request [EMAIL_9]"}}, nil, nil); !errors.Is(err, ErrPrivacyBoundary) {
		t.Fatalf("streaming error = %v, want privacy boundary", err)
	}
	if streamingProvider.calls != 0 {
		t.Fatalf("streaming provider calls = %d, want 0 on request failure", streamingProvider.calls)
	}
	assertAssistantDiagnosticContains(t, buffer, []string{"[EMAIL_9]"}, "pii_protection_failed stage=request", "reason=placeholder_conflict", "turn_correlation="+canonicalTurn)
}

func TestPrivacyDiagnosticNormalizationHelpers(t *testing.T) {
	buffer := captureAssistantDiagnosticLog(t)
	logAssistantProtectionFailure(pii.ErrBusy, privacyRejection{})
	assertAssistantDiagnosticContains(t, buffer, nil, "rejected_field=unspecified", "detail=unspecified", "turn_correlation=unavailable", "rejected_kind=unspecified", "numeric_shape=none", "digit_bucket=none", "tool_name=unavailable", "tool_category=unknown")
	if got := capPrivacyDiagnosticCount(-5); got != 0 {
		t.Fatalf("cap negative = %d, want 0", got)
	}
	if got := capPrivacyDiagnosticCount(100000); got != 9999 {
		t.Fatalf("cap huge = %d, want 9999", got)
	}
	if got := capPrivacyDiagnosticCount(7); got != 7 {
		t.Fatalf("cap normal = %d, want 7", got)
	}
	if got := privacyTurnCorrelation(context.Background(), nil); got != "unavailable" {
		t.Fatalf("correlation nil = %q, want unavailable", got)
	}
	fallbackTurn := newAssistantDiagnosticTurnWithID(t, "cmpl_01ARZ3NDEKTSV4RRFFQ69G5FAV")
	if got := privacyTurnCorrelation(context.Background(), fallbackTurn); got != "cmpl_01ARZ3NDEKTSV4RRFFQ69G5FAV" {
		t.Fatalf("correlation fallback = %q, want canonical turn", got)
	}
	markPrivacyRejection(nil, 3, 1)
	diagnostic := newPrivacyArgumentsDiagnostic()
	markPrivacyRejection(diagnostic, -1, 1)
	markPrivacyRejection(diagnostic, 50000, 500)
	markPrivacyRejection(diagnostic, 1, 1)
	if diagnostic.rejectedPosition != 9999 || diagnostic.rejectedDepth != 99 {
		t.Fatalf("marked rejection = %d/%d, want capped 9999/99", diagnostic.rejectedPosition, diagnostic.rejectedDepth)
	}
	negativeDepth := newPrivacyArgumentsDiagnostic()
	markPrivacyRejection(negativeDepth, 2, -3)
	if negativeDepth.rejectedDepth != 0 {
		t.Fatalf("negative depth = %d, want 0", negativeDepth.rejectedDepth)
	}
	if got := privacyProviderHTTPStatus(&pii.HTTPError{Status: 502}); got != 502 {
		t.Fatalf("pii http status = %d, want 502", got)
	}
	if got := privacyProviderHTTPStatus(nil); got != 0 {
		t.Fatalf("nil http status = %d, want 0", got)
	}
	if got := capPrivacyDiagnosticDurationMS(-5); got != 0 {
		t.Fatalf("cap negative duration = %d, want 0", got)
	}
	if got := capPrivacyDiagnosticDurationMS(7200000); got != 3600000 {
		t.Fatalf("cap huge duration = %d, want 3600000", got)
	}
	if got := capPrivacyDiagnosticDurationMS(42); got != 42 {
		t.Fatalf("cap normal duration = %d, want 42", got)
	}
	if got := capPrivacyDiagnosticIndex(-5); got != -1 {
		t.Fatalf("cap negative index = %d, want -1", got)
	}
	if got := capPrivacyDiagnosticIndex(100000); got != 9999 {
		t.Fatalf("cap huge index = %d, want 9999", got)
	}
	if got := capPrivacyDiagnosticDepth(-3); got != -1 {
		t.Fatalf("cap negative depth = %d, want -1", got)
	}
	if got := capPrivacyDiagnosticDepth(500); got != 99 {
		t.Fatalf("cap huge depth = %d, want 99", got)
	}
	buffer.Reset()
	hugeRejection := newPrivacyRejection(100000)
	hugeRejection.field = "tool_call_arguments"
	hugeRejection.detail = "rejected_numeric_value"
	hugeRejection.rejectedCallIndex = 100000
	hugeRejection.durationMS = 7200000
	hugeRejection.preorderPosition = 100000
	hugeRejection.preorderDepth = 500
	hugeRejection.topLevelArgCount = 100000
	logAssistantProtectionFailure(pii.ErrBusy, hugeRejection)
	assertAssistantDiagnosticContains(t, buffer, []string{"100000", "7200000"}, "rejected_call_index=9999", "duration_ms=3600000", "preorder_position=9999", "preorder_depth=99", "top_level_arg_count=9999", "proposed_tool_calls=9999")
	buffer.Reset()
	logAssistantProtectionSuccess(privacyRejection{})
	assertAssistantDiagnosticContains(t, buffer, nil, "pii_protection_succeeded stage=assistant_response outcome=succeeded", "duration_ms=0", "turn_correlation=unavailable", "has_tool_calls=false", "proposed_tool_calls=0")
	buffer.Reset()
	bogusRejection := newPrivacyRejection(1)
	bogusRejection.field = "tool_call_arguments"
	bogusRejection.detail = "rejected_numeric_value"
	bogusRejection.turnCorrelation = "SECRET_CORRELATION"
	bogusRejection.rejectedKind = "SECRET_KIND"
	bogusRejection.numericShape = "SECRET_SHAPE"
	bogusRejection.digitBucket = "SECRET_BUCKET"
	bogusRejection.toolName = "SECRET_TOOL_XYZ"
	bogusRejection.toolCategory = "SECRET_CATEGORY"
	logAssistantProtectionFailure(pii.ErrBusy, bogusRejection)
	assertAssistantDiagnosticContains(t, buffer, []string{"SECRET_CORRELATION", "SECRET_KIND", "SECRET_SHAPE", "SECRET_BUCKET", "SECRET_TOOL_XYZ", "SECRET_CATEGORY"}, "pii_protection_failed stage=assistant_response", "turn_correlation=unavailable", "rejected_kind=unspecified", "numeric_shape=none", "digit_bucket=none", "tool_name=unavailable", "tool_category=unknown")
	buffer.Reset()
	logPrivacyProviderExecutionSuccess(context.Background(), nil, 7200000*1000000)
	assertAssistantDiagnosticContains(t, buffer, []string{"http_status=200"}, "pii_provider_execution_succeeded stage=provider_execution outcome=succeeded", "duration_ms=3600000", "turn_correlation=unavailable", "http_status=0")
}

func TestClassifyPrivacyToolCall(t *testing.T) {
	for _, test := range []struct {
		name     string
		toolName string
		offered  []Tool
		wantName string
		wantCat  string
	}{
		{name: "wiki vetted offered", toolName: "wiki_read_source", offered: []Tool{{Name: "wiki_read_source", Kind: ToolKindKnowledge}}, wantName: "wiki_read_source", wantCat: ToolKindKnowledge},
		{name: "calculator vetted offered", toolName: "calculator", offered: []Tool{{Name: "calculator", Kind: ToolKindServer}}, wantName: "calculator", wantCat: ToolKindServer},
		{name: "execute vetted offered", toolName: "execute", offered: []Tool{{Name: "execute", Kind: ToolKindCode}}, wantName: "execute", wantCat: ToolKindCode},
		{name: "delete artifact vetted offered", toolName: "delete_artifact", offered: []Tool{{Name: "delete_artifact", Kind: ToolKindServer}}, wantName: "delete_artifact", wantCat: ToolKindServer},
		{name: "vetted not offered", toolName: "calculator", wantName: "unavailable", wantCat: "unknown"},
		{name: "vetted offered mismatched kind", toolName: "calculator", offered: []Tool{{Name: "calculator", Kind: ToolKindClient}}, wantName: "calculator", wantCat: ToolKindClient},
		{name: "vetted offered invalid kind", toolName: "read", offered: []Tool{{Name: "read", Kind: "SECRET_KIND_XYZ"}}, wantName: "unavailable", wantCat: "unknown"},
		{name: "offered code", toolName: "custom_code_tool", offered: []Tool{{Name: "custom_code_tool", Kind: ToolKindCode}}, wantName: "unavailable", wantCat: ToolKindCode},
		{name: "offered empty kind", toolName: "custom_code_tool", offered: []Tool{{Name: "custom_code_tool"}}, wantName: "unavailable", wantCat: "unknown"},
		{name: "empty name", toolName: "", wantName: "unavailable", wantCat: "unknown"},
	} {
		t.Run(test.name, func(t *testing.T) {
			gotName, gotCategory := classifyPrivacyToolCall(test.toolName, test.offered)
			if gotName != test.wantName || gotCategory != test.wantCat {
				t.Fatalf("classify(%q) = %q/%q, want %q/%q", test.toolName, gotName, gotCategory, test.wantName, test.wantCat)
			}
		})
	}
}
