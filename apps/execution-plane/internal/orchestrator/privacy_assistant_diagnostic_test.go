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
			return ProviderResponse{}, err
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

func assertAssistantDiagnostic(t *testing.T, buffer *bytes.Buffer, reason string, forbidden ...string) {
	t.Helper()
	output := buffer.String()
	want := "pii_protection_failed stage=assistant_response reason=" + reason
	if strings.Count(output, want) != 1 {
		t.Fatalf("diagnostic output = %q, want exactly one %q", output, want)
	}
	if strings.Count(strings.TrimSpace(output), "\n") != 0 {
		t.Fatalf("diagnostic output = %q, want exactly one line", output)
	}
	for _, value := range forbidden {
		if value != "" && strings.Contains(output, value) {
			t.Fatalf("diagnostic output = %q, must not contain %q", output, value)
		}
	}
}

func assertNoAssistantDiagnostic(t *testing.T, buffer *bytes.Buffer) {
	t.Helper()
	if strings.Contains(buffer.String(), "pii_protection_failed") {
		t.Fatalf("diagnostic output = %q, want none", buffer.String())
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
	logAssistantProtectionFailure(fmt.Errorf("filename DinDin.pdf token SECRET_TOKEN category SECRET_CATEGORY scope SECRET_SCOPE: %w", pii.ErrBusy))
	assertAssistantDiagnostic(t, buffer, "analyzer_busy", "DinDin.pdf", "SECRET_TOKEN", "SECRET_CATEGORY", "SECRET_SCOPE")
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
	if len(deltas) != 1 || deltas[0] != "contact [EMAIL_2]" {
		t.Fatalf("deltas=%q, want the unchanged pre-protection delta", deltas)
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
}

func TestAssistantResponseProtection413Diagnostic(t *testing.T) {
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
	ctx := pii.WithTurn(context.Background(), turn)
	provider := &assistantDiagnosticProvider{response: ProviderResponse{Message: AssistantMessage{Role: "assistant", Content: "hello back"}, PromptTokens: 11, CompletionTokens: 7, Model: "model_test", CostUSD: 0.25, CostPresent: true}}
	protected := wrapPrivacyProvider(provider, turn)
	response, err := protected.Chat(ctx, "model", []Message{{Role: "user", Content: "hello"}}, nil)
	if !errors.Is(err, ErrPrivacyBoundary) || !errors.Is(err, pii.ErrRequestTooLarge) {
		t.Fatalf("413 error = %v, want privacy boundary request too large", err)
	}
	if response.Message.Role != "" || response.Message.Content != "" || len(response.Message.ToolCalls) != 0 {
		t.Fatalf("assistant message = %+v, want zeroed", response.Message)
	}
	if response.PromptTokens != 11 || response.CompletionTokens != 7 || response.Model != "model_test" || response.CostUSD != 0.25 || !response.CostPresent {
		t.Fatalf("usage/cost not retained: %+v", response)
	}
	assertAssistantDiagnostic(t, buffer, "analyzer_request_too_large", "hello back", "payload_too_large")
}
