package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
)

type displayBoundaryAnalyzer struct{}

func (displayBoundaryAnalyzer) Analyze(_ context.Context, text string, dictionary map[string]string) (string, map[string]string, error) {
	replacements := []struct {
		label    string
		original string
	}{
		{label: "EMAIL", original: "alice@example.test"},
		{label: "ORG", original: "Din Din"},
	}
	out := text
	delta := map[string]string{}
	for _, replacement := range replacements {
		if !strings.Contains(out, replacement.original) {
			continue
		}
		placeholder := displayPlaceholderFor(dictionary, replacement.label, replacement.original)
		if _, exists := dictionary[placeholder]; !exists {
			delta[placeholder] = replacement.original
		}
		out = strings.ReplaceAll(out, replacement.original, placeholder)
	}
	if isAllDigitsText(text) {
		placeholder := displayPlaceholderFor(dictionary, "AMOUNT", text)
		if _, exists := dictionary[placeholder]; !exists {
			delta[placeholder] = text
		}
		out = placeholder
	}
	return out, delta, nil
}

func displayPlaceholderFor(dictionary map[string]string, label string, original string) string {
	for key, value := range dictionary {
		if value == original {
			return key
		}
	}
	highest := 0
	prefix := "[" + label + "_"
	for key := range dictionary {
		if !strings.HasPrefix(key, prefix) {
			continue
		}
		var index int
		if _, err := fmt.Sscanf(strings.TrimSuffix(strings.TrimPrefix(key, prefix), "]"), "%d", &index); err == nil && index > highest {
			highest = index
		}
	}
	return fmt.Sprintf("[%s_%d]", label, highest+1)
}

func isAllDigitsText(value string) bool {
	if value == "" {
		return false
	}
	for _, r := range value {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func newDisplayBoundaryTurn(t *testing.T) *pii.Turn {
	t.Helper()
	_, turn := newPrivacyRuntimeTurn(t, displayBoundaryAnalyzer{}, "cht_1", "cmpl_1")
	return turn
}

func displayBoundaryContext(turn *pii.Turn) context.Context {
	return withDisplayPrivacyBinding(pii.WithTurn(context.Background(), turn), turn.Scope().ProjectID, turn.Scope().ProjectID)
}

func TestPrivacyAssistantDisplayAndApprovedToolCallTwoRounds(t *testing.T) {
	turn := newDisplayBoundaryTurn(t)
	ctx := displayBoundaryContext(turn)
	provider := &privacyCaptureProvider{response: ProviderResponse{Message: AssistantMessage{
		Role:    "assistant",
		Content: "Din Din contracts for alice@example.test",
		ToolCalls: []ToolCall{{
			ID:        "call_12345678901234567890",
			Name:      "get_counterparty_info",
			Arguments: `{"name":"[ORG_1]","limit":20,"offset":0}`,
		}},
	}}}
	protected := wrapPrivacyProvider(provider, turn)
	offered := []Tool{{Name: "get_counterparty_info", Kind: ToolKindClient}}
	response, err := protected.Chat(ctx, "model", []Message{{Role: "user", Content: "Din Din alice@example.test"}}, offered)
	if err != nil {
		t.Fatal(err)
	}
	if response.Message.Content != "Din Din contracts for alice@example.test" {
		t.Fatalf("display content = %q, want authenticated display text preserved", response.Message.Content)
	}
	if len(response.Message.ToolCalls) != 1 || response.Message.ToolCalls[0].ID == "call_12345678901234567890" || response.Message.ToolCalls[0].Arguments != `{"name":"[ORG_1]","limit":20,"offset":0}` {
		t.Fatalf("approved tool call mutated or kept provider id: %+v", response.Message.ToolCalls)
	}

	provider.response = ProviderResponse{Message: AssistantMessage{Role: "assistant", Content: "Done for Din Din alice@example.test"}}
	secondLeg := []Message{
		{Role: "user", Content: "Din Din alice@example.test"},
		{Role: "assistant", ToolCalls: response.Message.ToolCalls},
		approvedToolResultMessage(response.Message.ToolCalls[0], "Found Din Din for alice@example.test"),
	}
	response, err = protected.Chat(ctx, "model", secondLeg, offered)
	if err != nil {
		t.Fatal(err)
	}
	if response.Message.Content != "Done for Din Din alice@example.test" {
		t.Fatalf("second leg display content = %q", response.Message.Content)
	}
	provider.mu.Lock()
	defer provider.mu.Unlock()
	if provider.calls != 2 || len(provider.messages) != 3 {
		t.Fatalf("provider calls=%d messages=%d, want 2 captured rounds", provider.calls, len(provider.messages))
	}
	replay := provider.messages
	if len(replay) != 3 {
		t.Fatalf("second leg messages = %+v", replay)
	}
	if replay[2].Content != "Found [ORG_1] for [EMAIL_1]" {
		t.Fatalf("second leg tool result not protected: %q", replay[2].Content)
	}
	if len(replay[1].ToolCalls) != 1 || replay[1].ToolCalls[0].ID != replay[2].ToolCallID || replay[1].ToolCalls[0].ID == "call_12345678901234567890" || !strings.Contains(replay[1].ToolCalls[0].Arguments, `"limit":20`) || !strings.Contains(replay[1].ToolCalls[0].Arguments, `"name":"[ORG_1]"`) {
		t.Fatalf("second leg approved pagination not preserved or not linked by opaque token: %+v", replay[1].ToolCalls)
	}
}

func TestPrivacyApprovedDisplayAllowsUnknownAndOrdinaryLiterals(t *testing.T) {
	analyzer := &recordingDisplayAnalyzer{}
	_, turn := newPrivacyRuntimeTurn(t, analyzer, "cht_1", "cmpl_1")
	if _, err := turn.Text(context.Background(), "alice@example.test"); err != nil {
		t.Fatal(err)
	}
	ctx := displayBoundaryContext(turn)
	content := "Header [wide_header_1] for [EMAIL_999] known [EMAIL_1] tail [EMAIL_1 and [note]"
	provider := &privacyCaptureProvider{response: ProviderResponse{Message: AssistantMessage{Role: "assistant", Content: content}}}
	response, err := wrapPrivacyProvider(provider, turn).Chat(ctx, "model", []Message{{Role: "user", Content: "hello"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if response.Message.Content != content {
		t.Fatalf("display content = %q, want unchanged literals with known placeholder kept masked", response.Message.Content)
	}
	for _, analyzed := range analyzer.analyzedTexts() {
		if strings.Contains(analyzed, "[wide_header_1]") || strings.Contains(analyzed, "[EMAIL_999]") {
			t.Fatalf("analyzer called on display text %q, want no new analyzer calls on display", analyzed)
		}
	}
}

func TestApprovedToolApprovalRequiresOfferedClientKindAndForeground(t *testing.T) {
	cases := []struct {
		name    string
		offered []Tool
		marked  bool
		wantRaw bool
		wantErr bool
	}{
		{name: "offered client foreground", offered: []Tool{{Name: "get_counterparty_info", Kind: ToolKindClient}}, marked: true, wantRaw: true},
		{name: "not offered", offered: nil, marked: true, wantErr: true},
		{name: "offered as server kind", offered: []Tool{{Name: "get_counterparty_info", Kind: ToolKindServer}}, marked: true, wantErr: true},
		{name: "offered client detached", offered: []Tool{{Name: "get_counterparty_info", Kind: ToolKindClient}}, marked: false, wantErr: true},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			turn := newDisplayBoundaryTurn(t)
			ctx := pii.WithTurn(context.Background(), turn)
			if test.marked {
				ctx = withDisplayPrivacyBinding(ctx, turn.Scope().ProjectID, turn.Scope().ProjectID)
			}
			provider := &privacyCaptureProvider{response: ProviderResponse{Message: AssistantMessage{
				Role: "assistant",
				ToolCalls: []ToolCall{{
					ID:        "call_12345678901234567890",
					Name:      "get_counterparty_info",
					Arguments: `{"name":"Din Din","limit":20}`,
				}},
			}}}
			response, err := wrapPrivacyProvider(provider, turn).Chat(ctx, "model", []Message{{Role: "user", Content: "hello"}}, test.offered)
			if test.wantErr {
				if err != nil || len(response.Message.ToolCalls) != 1 {
					t.Fatalf("provider proposal rejected: %+v err=%v", response.Message, err)
				}
				call := response.Message.ToolCalls[0]
				if call.approvedMark != nil || call.Arguments != provider.response.Message.ToolCalls[0].Arguments {
					t.Fatalf("unapproved proposal changed or elevated: %+v", call)
				}
				if _, err := protectExternalToolCall(ctx, turn, call); !errors.Is(err, ErrPrivacyBoundary) || !errors.Is(err, pii.ErrUnsupportedJSON) {
					t.Fatalf("unsafe outbound tool request error = %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			arguments := response.Message.ToolCalls[0].Arguments
			if test.wantRaw {
				if arguments != `{"name":"Din Din","limit":20}` {
					t.Fatalf("approved arguments mutated: %s", arguments)
				}
			} else if !strings.Contains(arguments, `"name":"[ORG_1]"`) || strings.Contains(arguments, "Din Din") {
				t.Fatalf("unapproved arguments not protected: %s", arguments)
			}
		})
	}
}

func TestValidateApprovedToolArgumentsClosedShapes(t *testing.T) {
	turn := newDisplayBoundaryTurn(t)
	if _, err := turn.Text(context.Background(), "Din Din alice@example.test"); err != nil {
		t.Fatal(err)
	}
	counterpartyID := "ctp_01arz3ndektsv4rrffq69g5fav"
	valid := []struct {
		tool      string
		arguments string
	}{
		{tool: "get_counterparty_info", arguments: `{"name":"[ORG_1]","limit":20,"offset":0,"history_limit":10,"history_offset":5}`},
		{tool: "get_counterparty_info", arguments: `{"counterparty_id":"` + counterpartyID + `"}`},
		{tool: "get_counterparty_info", arguments: `{"vat_number":"IT12345678901","limit":50}`},
		{tool: "list_contracts", arguments: `{"status":"active","limit":50,"offset":999999,"include_archived":true}`},
		{tool: "list_contracts", arguments: `{}`},
		{tool: "list_company_counterparties", arguments: `{"query":"supplier","limit":1,"offset":0}`},
		{tool: "list_company_documents", arguments: `{"internal":true}`},
		{tool: "list_company_documents", arguments: `{"counterparty_id":"` + counterpartyID + `","query":"invoice"}`},
	}
	for _, test := range valid {
		if err := validateApprovedToolArguments(turn, test.tool, test.arguments); err != nil {
			t.Fatalf("valid %s %s rejected: %v", test.tool, test.arguments, err)
		}
	}
	invalid := []struct {
		tool      string
		arguments string
	}{
		{tool: "get_counterparty_info", arguments: `{"name":"[ORG_1]","unknown":1}`},
		{tool: "get_counterparty_info", arguments: `{"name":"[ORG_1]","vat_number":"12345678901"}`},
		{tool: "get_counterparty_info", arguments: `{}`},
		{tool: "get_counterparty_info", arguments: `{"name":"   "}`},
		{tool: "get_counterparty_info", arguments: `{"name":"[ORG_9]"}`},
		{tool: "get_counterparty_info", arguments: `{"name":"` + strings.Repeat("a", 256) + `"}`},
		{tool: "get_counterparty_info", arguments: `{"vat_number":"` + strings.Repeat("1", 33) + `"}`},
		{tool: "get_counterparty_info", arguments: `{"name":"[ORG_1]","limit":0}`},
		{tool: "get_counterparty_info", arguments: `{"name":"[ORG_1]","limit":51}`},
		{tool: "get_counterparty_info", arguments: `{"name":"[ORG_1]","limit":"20"}`},
		{tool: "get_counterparty_info", arguments: `{"name":"[ORG_1]","limit":20.0}`},
		{tool: "get_counterparty_info", arguments: `{"name":"[ORG_1]","offset":2e1}`},
		{tool: "list_contracts", arguments: `{"offset":-1}`},
		{tool: "list_contracts", arguments: `{"offset":1000000}`},
		{tool: "list_contracts", arguments: `{"status":"pending"}`},
		{tool: "list_contracts", arguments: `{"counterparty_id":"ctp_invalid"}`},
		{tool: "list_contracts", arguments: `{"include_archived":"yes"}`},
		{tool: "list_contracts", arguments: `{"code":"` + strings.Repeat("c", 65) + `"}`},
		{tool: "list_company_counterparties", arguments: `{"query":123}`},
		{tool: "list_company_documents", arguments: `{"counterparty_id":"` + counterpartyID + `","internal":false}`},
		{tool: "list_contracts", arguments: `["not-an-object"]`},
		{tool: "list_contracts", arguments: `{"limit":20,"limit":21}`},
		{tool: "list_contracts", arguments: ``},
		{tool: "mutate_records", arguments: `{"limit":20}`},
	}
	for _, test := range invalid {
		if err := validateApprovedToolArguments(turn, test.tool, test.arguments); err == nil {
			t.Fatalf("invalid %s %s accepted", test.tool, test.arguments)
		}
	}
	if err := validateApprovedToolArguments(turn, "list_contracts", string([]byte{'{', '"', 'q', '"', ':', '"', 0xff, '"', '}'})); !errors.Is(err, pii.ErrInvalidText) {
		t.Fatalf("non-UTF8 arguments error = %v, want ErrInvalidText", err)
	}
}

func TestValidateApprovedToolArgumentsDetailedTopLevelCount(t *testing.T) {
	turn := newDisplayBoundaryTurn(t)
	if _, err := turn.Text(context.Background(), "Din Din alice@example.test"); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name         string
		tool         string
		arguments    string
		wantCount    int
		wantErr      error
		wantRejected bool
	}{
		{name: "approved shape", tool: "get_counterparty_info", arguments: `{"name":"[ORG_1]","limit":20}`, wantCount: 2},
		{name: "approved empty object", tool: "list_contracts", arguments: `{}`, wantCount: 0},
		{name: "rejected unknown field", tool: "get_counterparty_info", arguments: `{"name":"[ORG_1]","unknown":1}`, wantCount: 2, wantErr: pii.ErrUnsupportedJSON, wantRejected: true},
		{name: "rejected not object", tool: "list_contracts", arguments: `["not-an-object"]`, wantCount: -1, wantErr: pii.ErrUnsupportedJSON, wantRejected: true},
		{name: "rejected empty", tool: "list_contracts", arguments: ``, wantCount: -1, wantErr: pii.ErrUnsupportedJSON, wantRejected: true},
		{name: "rejected oversize", tool: "list_contracts", arguments: strings.Repeat("a", pii.MaxRequestBytes+1), wantCount: -1, wantErr: pii.ErrRequestTooLarge, wantRejected: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			count, err := validateApprovedToolArgumentsDetailed(turn, test.tool, test.arguments)
			if count != test.wantCount {
				t.Fatalf("top-level arg count = %d, want %d", count, test.wantCount)
			}
			if test.wantRejected {
				if !errors.Is(err, test.wantErr) {
					t.Fatalf("error = %v, want %v", err, test.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("valid arguments rejected: %v", err)
			}
		})
	}
}

func TestDisplayDeltaFilterHoldsFragmentedPlaceholders(t *testing.T) {
	turn := newDisplayBoundaryTurn(t)
	if _, err := turn.Text(context.Background(), "Din Din alice@example.test"); err != nil {
		t.Fatal(err)
	}
	var emitted []string
	filter := newDisplayDeltaFilter(func(delta string) error {
		emitted = append(emitted, delta)
		return nil
	})
	if err := filter.push("Hello [EMA"); err != nil {
		t.Fatal(err)
	}
	if len(emitted) != 0 {
		t.Fatalf("emitted after fragment = %q, want complete buffering before emission", emitted)
	}
	if err := filter.push("IL_1] and [OR"); err != nil {
		t.Fatal(err)
	}
	if err := filter.push("G_1] done"); err != nil {
		t.Fatal(err)
	}
	if err := filter.flush(); err != nil {
		t.Fatal(err)
	}
	if strings.Join(emitted, "") != "Hello [EMAIL_1] and [ORG_1] done" {
		t.Fatalf("emitted = %q", emitted)
	}

	emitted = nil
	unknown := newDisplayDeltaFilter(func(delta string) error {
		emitted = append(emitted, delta)
		return nil
	})
	if err := unknown.push("Contact [EMA"); err != nil {
		t.Fatal(err)
	}
	if err := unknown.push("IL_9] end"); err != nil {
		t.Fatal(err)
	}
	if err := unknown.flush(); err != nil {
		t.Fatalf("unknown placeholder flush error = %v, want nil", err)
	}
	if strings.Join(emitted, "") != "Contact [EMAIL_9] end" {
		t.Fatalf("emitted unknown placeholder = %q, want unchanged literal published", emitted)
	}

	emitted = nil
	broken := newDisplayDeltaFilter(func(delta string) error {
		emitted = append(emitted, delta)
		return nil
	})
	if err := broken.push("tail [EMAIL_1"); err != nil {
		t.Fatal(err)
	}
	if err := broken.flush(); err != nil {
		t.Fatalf("broken placeholder flush error = %v, want nil", err)
	}
	if strings.Join(emitted, "") != "tail [EMAIL_1" {
		t.Fatalf("emitted broken placeholder = %q, want unchanged literal published", emitted)
	}

	emitted = nil
	ordinary := newDisplayDeltaFilter(func(delta string) error {
		emitted = append(emitted, delta)
		return nil
	})
	if err := ordinary.push("see [note] and ["); err != nil {
		t.Fatal(err)
	}
	if err := ordinary.flush(); err != nil {
		t.Fatal(err)
	}
	if strings.Join(emitted, "") != "see [note] and [" {
		t.Fatalf("emitted ordinary brackets = %q", emitted)
	}

	emitted = nil
	wideHeader := newDisplayDeltaFilter(func(delta string) error {
		emitted = append(emitted, delta)
		return nil
	})
	if err := wideHeader.push("title [wide_"); err != nil {
		t.Fatal(err)
	}
	if err := wideHeader.push("header_1] done"); err != nil {
		t.Fatal(err)
	}
	if err := wideHeader.flush(); err != nil {
		t.Fatal(err)
	}
	if strings.Join(emitted, "") != "title [wide_header_1] done" {
		t.Fatalf("emitted wide header literal = %q, want unchanged literal published", emitted)
	}

	emitted = nil
	uri := newDisplayDeltaFilter(func(delta string) error {
		emitted = append(emitted, delta)
		return nil
	})
	if err := uri.push("image data:"); err != nil {
		t.Fatal(err)
	}
	if err := uri.push("image/png;base64,AAECAw=="); err != nil {
		t.Fatal(err)
	}
	if err := uri.flush(); !errors.Is(err, pii.ErrUnsupportedJSON) {
		t.Fatalf("data URI error = %v, want ErrUnsupportedJSON", err)
	}
	if len(emitted) != 0 {
		t.Fatalf("emitted data URI delta = %q", emitted)
	}

	emitted = nil
	badUTF8 := newDisplayDeltaFilter(func(delta string) error {
		emitted = append(emitted, delta)
		return nil
	})
	if err := badUTF8.push(string([]byte{0xff, 0xfe})); err != nil {
		t.Fatal(err)
	}
	if err := badUTF8.flush(); !errors.Is(err, pii.ErrInvalidText) {
		t.Fatalf("invalid UTF-8 error = %v, want ErrInvalidText", err)
	}
	if len(emitted) != 0 {
		t.Fatalf("emitted invalid delta = %q", emitted)
	}
}

func TestDisplayDeltaFilterErrorBranches(t *testing.T) {
	sinkErr := errors.New("sink failed")
	failing := newDisplayDeltaFilter(func(delta string) error {
		return sinkErr
	})
	if err := failing.push("hello "); err != nil {
		t.Fatalf("buffered push error = %v, want nil before flush", err)
	}
	if err := failing.flush(); !errors.Is(err, sinkErr) {
		t.Fatalf("downstream error = %v, want sink error", err)
	}
	overflow := newDisplayDeltaFilter(func(delta string) error { return nil })
	if err := overflow.push(strings.Repeat("a", maxDisplayStreamBytes+1)); !errors.Is(err, pii.ErrUnsupportedJSON) {
		t.Fatalf("overflow push error = %v, want ErrUnsupportedJSON", err)
	}
	encoded := newDisplayDeltaFilter(func(delta string) error {
		return nil
	})
	if err := encoded.push(strings.Repeat("aGVsbG8gd29ybGQh", 12)); err != nil {
		t.Fatal(err)
	}
	if err := encoded.flush(); !errors.Is(err, pii.ErrUnsupportedJSON) {
		t.Fatalf("base64 flush error = %v, want ErrUnsupportedJSON", err)
	}
	if err := encoded.push("more"); !errors.Is(err, pii.ErrUnsupportedJSON) {
		t.Fatalf("sticky validation error = %v, want ErrUnsupportedJSON", err)
	}
}

type displayFragmentProvider struct {
	deltas   []string
	response ProviderResponse
}

func (p *displayFragmentProvider) Chat(_ context.Context, _ string, _ []Message, _ []Tool) (ProviderResponse, error) {
	return p.response, nil
}

func (p *displayFragmentProvider) ChatStream(_ context.Context, _ string, _ []Message, _ []Tool, onDelta func(string) error) (ProviderResponse, error) {
	for _, delta := range p.deltas {
		if onDelta != nil {
			if err := onDelta(delta); err != nil {
				return p.response, err
			}
		}
	}
	return p.response, nil
}

func TestPrivacyStreamingWrapperPublishesFragmentedUnknownPlaceholder(t *testing.T) {
	turn := newDisplayBoundaryTurn(t)
	ctx := displayBoundaryContext(turn)
	provider := &displayFragmentProvider{
		deltas:   []string{"Contact [EMA", "IL_9] end"},
		response: ProviderResponse{Message: AssistantMessage{Role: "assistant", Content: "Contact [EMAIL_9] end"}, PromptTokens: 3, CompletionTokens: 2, CostPresent: true},
	}
	var emitted []string
	response, err := wrapPrivacyProvider(provider, turn).(StreamingProvider).ChatStream(ctx, "model", []Message{{Role: "user", Content: "hello"}}, nil, func(delta string) error {
		emitted = append(emitted, delta)
		return nil
	})
	if err != nil {
		t.Fatalf("error = %v, want nil", err)
	}
	if strings.Join(emitted, "") != "Contact [EMAIL_9] end" {
		t.Fatalf("emitted = %q, want unchanged literal published after complete validation", emitted)
	}
	if response.Message.Content != "Contact [EMAIL_9] end" || response.PromptTokens != 3 || response.CompletionTokens != 2 || !response.CostPresent {
		t.Fatalf("response = %+v, want unchanged message with usage retained", response)
	}
}

func TestProtectEventAssistantTextDisplayValidation(t *testing.T) {
	turn := newDisplayBoundaryTurn(t)
	if _, err := turn.Text(context.Background(), "alice@example.test"); err != nil {
		t.Fatal(err)
	}
	ctx := displayBoundaryContext(turn)
	event := NewEvent(EventAgentTextDone, &AgentRef{Name: "alice@example.test", Role: "member"}, map[string]any{"text": "Contact alice@example.test"})
	event.displayTextProvenance = true
	protected, err := ProtectEvent(ctx, turn, event)
	if err != nil {
		t.Fatal(err)
	}
	if protected.Payload["text"] != "Contact alice@example.test" {
		t.Fatalf("display text mutated: %+v", protected.Payload)
	}
	if protected.Agent.Name != "[EMAIL_1]" {
		t.Fatalf("agent name not protected: %+v", protected.Agent)
	}
	unprovenanced := NewEvent(EventAgentTextDone, nil, map[string]any{"text": "Contact alice@example.test"})
	masked, err := ProtectEvent(ctx, turn, unprovenanced)
	if err != nil {
		t.Fatal(err)
	}
	if masked.Payload["text"] != "Contact [EMAIL_1]" {
		t.Fatalf("unprovenanced text event not masked: %+v", masked.Payload)
	}
	unknown := NewEvent(EventAgentTextDone, nil, map[string]any{"text": "Contact [EMAIL_9]"})
	unknown.displayTextProvenance = true
	unknownProtected, err := ProtectEvent(ctx, turn, unknown)
	if err != nil {
		t.Fatal(err)
	}
	if unknownProtected.Payload["text"] != "Contact [EMAIL_9]" {
		t.Fatalf("unknown placeholder event text = %+v, want unchanged literal", unknownProtected.Payload)
	}
	broken := NewEvent(EventAgentTextDone, nil, map[string]any{"text": "tail [EMAIL_1"})
	broken.displayTextProvenance = true
	brokenProtected, err := ProtectEvent(ctx, turn, broken)
	if err != nil {
		t.Fatal(err)
	}
	if brokenProtected.Payload["text"] != "tail [EMAIL_1" {
		t.Fatalf("broken placeholder event text = %+v, want unchanged literal", brokenProtected.Payload)
	}
	wideHeader := NewEvent(EventAgentTextDelta, nil, map[string]any{"delta": "title [wide_header_1]"})
	wideHeader.displayTextProvenance = true
	wideHeaderProtected, err := ProtectEvent(ctx, turn, wideHeader)
	if err != nil {
		t.Fatal(err)
	}
	if wideHeaderProtected.Payload["delta"] != "title [wide_header_1]" {
		t.Fatalf("wide header delta = %+v, want unchanged literal", wideHeaderProtected.Payload)
	}
}

func TestApprovedToolCallBrokerSignatureStaging(t *testing.T) {
	signer := &privacySigningCapture{}
	broker := clienttools.NewForegroundBroker(signer, "cht_1", "cmpl_1")
	requestEvents := make(chan map[string]any, 1)
	resolution := make(chan error, 1)
	go func() {
		payload := <-requestEvents
		resolution <- broker.Resolve(payload["call_id"].(string), `{"sent":true}`, false)
	}()
	_, _, err := broker.Request(context.Background(), clienttools.Definition{Name: "get_counterparty_info", Timeout: time.Second}, json.RawMessage(`{"name":"[ORG_1]","limit":20,"offset":0}`), func(eventType string, payload map[string]any) error {
		if eventType == clienttools.EventToolRequest {
			requestEvents <- payload
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = <-resolution; err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(signer.payload, "envai-teams:client-tool:scope:v1\ncht_1\ncmpl_1\ntc_") {
		t.Fatalf("scoped signer payload = %q", signer.payload)
	}
	if !strings.Contains(signer.payload, "get_counterparty_info\n") || !strings.Contains(signer.payload, `"limit":20`) || !strings.Contains(signer.payload, `"name":"[ORG_1]"`) {
		t.Fatalf("scoped signer payload missing approved args: %q", signer.payload)
	}
	if strings.Contains(signer.payload, "Din Din") {
		t.Fatalf("scoped signer payload leaked original: %q", signer.payload)
	}
}

func TestValidateAssistantDisplayTextBoundedUTF8AndUnsafeBinary(t *testing.T) {
	rejected := []struct {
		name string
		text string
		want error
	}{
		{name: "oversize", text: strings.Repeat("a ", maxDisplayStreamBytes/2+1), want: pii.ErrRequestTooLarge},
		{name: "oversize whitespace", text: strings.Repeat(" ", maxDisplayStreamBytes+1), want: pii.ErrRequestTooLarge},
		{name: "invalid utf8", text: string([]byte{'o', 'k', 0xff}), want: pii.ErrInvalidText},
		{name: "data uri", text: "image data:image/png;base64,AAECAw==", want: pii.ErrUnsupportedJSON},
		{name: "base64 like", text: strings.Repeat("QUJD", 40), want: pii.ErrUnsupportedJSON},
	}
	for _, test := range rejected {
		t.Run(test.name, func(t *testing.T) {
			if err := validateAssistantDisplayText(test.text); !errors.Is(err, test.want) {
				t.Fatalf("final text error = %v, want %v", err, test.want)
			}
			if err := validateDisplayFragment(test.text); !errors.Is(err, test.want) {
				t.Fatalf("fragment error = %v, want %v", err, test.want)
			}
		})
	}
	valid := []string{
		"",
		"ordinary [EMAIL_9] and [wide_header_1] literals",
		strings.Repeat("a ", maxDisplayStreamBytes/2),
	}
	for _, text := range valid {
		if err := validateAssistantDisplayText(text); err != nil {
			t.Fatalf("valid final text rejected: %v", err)
		}
		if err := validateDisplayFragment(text); err != nil {
			t.Fatalf("valid fragment rejected: %v", err)
		}
	}
}

func TestPrivacyApprovedDisplayRejectsOversizeAndInvalidFinalText(t *testing.T) {
	cases := []struct {
		name    string
		content string
		want    error
	}{
		{name: "oversize", content: strings.Repeat("word ", maxDisplayStreamBytes/5+1), want: pii.ErrRequestTooLarge},
		{name: "invalid utf8", content: string([]byte{'d', 'o', 'n', 'e', 0xff}), want: pii.ErrInvalidText},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			turn := newDisplayBoundaryTurn(t)
			ctx := displayBoundaryContext(turn)
			provider := &privacyCaptureProvider{response: ProviderResponse{Message: AssistantMessage{Role: "assistant", Content: test.content}}}
			response, err := wrapPrivacyProvider(provider, turn).Chat(ctx, "model", []Message{{Role: "user", Content: "hello"}}, nil)
			if !errors.Is(err, ErrPrivacyBoundary) || !errors.Is(err, test.want) {
				t.Fatalf("error = %v, want privacy boundary wrapping %v", err, test.want)
			}
			if response.Message.Content != "" {
				t.Fatalf("rejected content published as %q", response.Message.Content)
			}
		})
	}
}

func TestDisplayDeltaFilterPreservesValidChunksAndCoalescesInvalidAlone(t *testing.T) {
	cases := []struct {
		name   string
		chunks []string
		want   []string
	}{
		{name: "valid chunks preserved", chunks: []string{"Hello ", "world"}, want: []string{"Hello ", "world"}},
		{name: "split rune coalesced", chunks: []string{string([]byte{'c', 'a', 'f', 0xc3}), string([]byte{0xa9, ' ', 'd', 'o', 'n', 'e'})}, want: []string{"caf\u00e9 done"}},
		{name: "base64 like chunk with ordinary tail coalesced", chunks: []string{strings.Repeat("QUJD", 40), " report ready."}, want: []string{strings.Repeat("QUJD", 40) + " report ready."}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			var emitted []string
			filter := newDisplayDeltaFilter(func(delta string) error {
				emitted = append(emitted, delta)
				return nil
			})
			for _, chunk := range test.chunks {
				if err := filter.push(chunk); err != nil {
					t.Fatalf("push error = %v, want nil", err)
				}
			}
			if err := filter.flush(); err != nil {
				t.Fatalf("flush error = %v, want nil", err)
			}
			if len(emitted) != len(test.want) {
				t.Fatalf("emitted = %q, want %q", emitted, test.want)
			}
			for index := range test.want {
				if emitted[index] != test.want[index] {
					t.Fatalf("emitted[%d] = %q, want %q", index, emitted[index], test.want[index])
				}
			}
		})
	}
}

func TestDisplayDeltaFilterCoalescedDownstreamError(t *testing.T) {
	sinkErr := errors.New("sink failed")
	attempts := 0
	filter := newDisplayDeltaFilter(func(delta string) error {
		attempts++
		return sinkErr
	})
	if err := filter.push(string([]byte{0xc3})); err != nil {
		t.Fatalf("push error = %v, want nil", err)
	}
	if err := filter.push(string([]byte{0xa9})); err != nil {
		t.Fatalf("push error = %v, want nil", err)
	}
	if err := filter.flush(); !errors.Is(err, sinkErr) {
		t.Fatalf("flush error = %v, want sink error", err)
	}
	if attempts != 1 {
		t.Fatalf("coalesced downstream attempts = %d, want 1", attempts)
	}
}

func TestDisplayDeltaFilterDeniesInvalidJoinedTextAtomically(t *testing.T) {
	cases := []struct {
		name   string
		chunks []string
		want   error
	}{
		{name: "invalid utf8 after valid chunk", chunks: []string{"valid first ", string([]byte{0xff})}, want: pii.ErrInvalidText},
		{name: "base64 like joined text", chunks: []string{strings.Repeat("QUJD", 20), strings.Repeat("QUJD", 20)}, want: pii.ErrUnsupportedJSON},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			var emitted []string
			filter := newDisplayDeltaFilter(func(delta string) error {
				emitted = append(emitted, delta)
				return nil
			})
			for _, chunk := range test.chunks {
				if err := filter.push(chunk); err != nil {
					t.Fatalf("push error = %v, want nil before flush", err)
				}
			}
			if err := filter.flush(); !errors.Is(err, test.want) {
				t.Fatalf("flush error = %v, want %v", err, test.want)
			}
			if len(emitted) != 0 {
				t.Fatalf("invalid text published atomically as %q, want nothing", emitted)
			}
		})
	}
}

func TestProtectEventProvenancedDisplayRejectsInvalidPayloadsAtomically(t *testing.T) {
	turn := newDisplayBoundaryTurn(t)
	ctx := displayBoundaryContext(turn)
	cases := []struct {
		name    string
		event   Event
		key     string
		want    error
		wantVal string
	}{
		{name: "delta base64 like", event: NewEvent(EventAgentTextDelta, nil, map[string]any{"delta": strings.Repeat("QUJD", 40)}), key: "delta", want: pii.ErrUnsupportedJSON},
		{name: "delta invalid utf8", event: NewEvent(EventAgentTextDelta, nil, map[string]any{"delta": string([]byte{'o', 'k', 0xff})}), key: "delta", want: pii.ErrInvalidText},
		{name: "delta oversize", event: NewEvent(EventAgentTextDelta, nil, map[string]any{"delta": strings.Repeat("a ", maxDisplayStreamBytes/2+1)}), key: "delta", want: pii.ErrRequestTooLarge},
		{name: "done data uri", event: NewEvent(EventAgentTextDone, nil, map[string]any{"text": "data:image/png;base64,AAECAw=="}), key: "text", want: pii.ErrUnsupportedJSON},
		{name: "done invalid utf8", event: NewEvent(EventAgentTextDone, nil, map[string]any{"text": string([]byte{0xff})}), key: "text", want: pii.ErrInvalidText},
		{name: "valid unknown placeholder", event: NewEvent(EventAgentTextDelta, nil, map[string]any{"delta": "see [EMAIL_9]"}), key: "delta", wantVal: "see [EMAIL_9]"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			test.event.displayTextProvenance = true
			protected, err := ProtectEvent(ctx, turn, test.event)
			if test.want != nil {
				if !errors.Is(err, test.want) {
					t.Fatalf("error = %v, want %v", err, test.want)
				}
				if len(protected.Payload) != 0 {
					t.Fatalf("invalid event published atomically as %+v, want empty event", protected.Payload)
				}
				return
			}
			if err != nil {
				t.Fatalf("valid provenanced event rejected: %v", err)
			}
			if protected.Payload[test.key] != test.wantVal {
				t.Fatalf("payload[%s] = %v, want unchanged %q", test.key, protected.Payload[test.key], test.wantVal)
			}
		})
	}
}

func TestPrivacyStreamingWrapperDeniesInvalidStreamAtomically(t *testing.T) {
	cases := []struct {
		name    string
		deltas  []string
		content string
		want    error
	}{
		{name: "invalid utf8", deltas: []string{"valid first ", string([]byte{0xff})}, content: "valid first " + string([]byte{0xff}), want: pii.ErrInvalidText},
		{name: "oversize", deltas: []string{strings.Repeat("a ", maxDisplayStreamBytes/2+1)}, content: strings.Repeat("a ", maxDisplayStreamBytes/2+1), want: pii.ErrRequestTooLarge},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			turn := newDisplayBoundaryTurn(t)
			ctx := displayBoundaryContext(turn)
			provider := &displayFragmentProvider{
				deltas:   test.deltas,
				response: ProviderResponse{Message: AssistantMessage{Role: "assistant", Content: test.content}},
			}
			var emitted []string
			_, err := wrapPrivacyProvider(provider, turn).(StreamingProvider).ChatStream(ctx, "model", []Message{{Role: "user", Content: "hello"}}, nil, func(delta string) error {
				emitted = append(emitted, delta)
				return nil
			})
			if !errors.Is(err, ErrPrivacyBoundary) || !errors.Is(err, test.want) {
				t.Fatalf("error = %v, want privacy boundary wrapping %v", err, test.want)
			}
			if len(emitted) != 0 {
				t.Fatalf("invalid stream published as %q, want nothing", emitted)
			}
		})
	}
}
