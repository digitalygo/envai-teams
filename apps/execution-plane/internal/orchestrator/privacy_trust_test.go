package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
)

const (
	trustProjectA = "prj_01ARZ3NDEKTSV4RRFFQ69G5FAV"
	trustProjectB = "prj_01BRZ3NDEKTSV4RRFFQ69G5FAV"
)

func newTrustTurn(t *testing.T, projectID string) *pii.Turn {
	t.Helper()
	service, err := pii.NewService(displayBoundaryAnalyzer{}, newPrivacyTestStore())
	if err != nil {
		t.Fatal(err)
	}
	turn, err := service.Begin(context.Background(), pii.Scope{ProjectID: projectID, WorkspaceID: "wsp_1", ChatID: "cht_1"}, pii.Claim{TurnID: "cmpl_1", APIKeyID: "key_1", Token: "claim_1", Fence: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := turn.Text(context.Background(), "Din Din alice@example.test"); err != nil {
		t.Fatal(err)
	}
	return turn
}

func TestNewRuntimeProtectsClientToolArgumentsWithoutProjectExceptions(t *testing.T) {
	for _, projectID := range []string{trustProjectA, trustProjectB} {
		t.Run(projectID, func(t *testing.T) {
			rt := NewRuntime(nil, nil, subagent.Config{})
			turn := newTrustTurn(t, projectID)
			ctx := withDisplayPrivacyBinding(pii.WithTurn(context.Background(), turn), projectID, rt.approvedBudgetMindProject())
			const toolName = "get_counterparty_info"
			offered := []Tool{{Name: toolName, Kind: ToolKindClient}}
			provider := &privacyCaptureProvider{response: ProviderResponse{Message: AssistantMessage{
				Role:      "assistant",
				ToolCalls: []ToolCall{{ID: "call_1", Name: toolName, Arguments: `{"name":"Din Din"}`}},
			}}}
			result, err := wrapPrivacyProvider(provider, turn).Chat(ctx, "model", []Message{{Role: "user", Content: "hello"}}, offered)
			if err != nil {
				t.Fatal(err)
			}
			if len(result.Message.ToolCalls) != 1 {
				t.Fatalf("unexpected tool proposals: %+v", result.Message.ToolCalls)
			}
			call := result.Message.ToolCalls[0]
			outbound, err := prepareToolDispatch(ctx, turn, []ToolCall{call})
			if err != nil || len(outbound) != 1 || outbound[0].Arguments != `{"name":"[ORG_1]"}` {
				t.Fatalf("dispatch did not apply standard protection: %+v err=%v", outbound, err)
			}
			call.Arguments = `{"name":"Din Din","limit":20}`
			if outbound, err = prepareToolDispatch(ctx, turn, []ToolCall{call}); outbound != nil || !errors.Is(err, ErrPrivacyBoundary) {
				t.Fatalf("rewritten numeric argument did not fail closed: %+v err=%v", outbound, err)
			}
		})
	}
}

func TestIdenticalNamedClientInOtherProjectIsNotApproved(t *testing.T) {
	turn := newTrustTurn(t, trustProjectA)
	offered := []Tool{{Name: "get_counterparty_info", Kind: ToolKindClient}}
	provider := &privacyCaptureProvider{response: ProviderResponse{Message: AssistantMessage{
		Role:    "assistant",
		Content: "Din Din for alice@example.test",
		ToolCalls: []ToolCall{{
			ID:        "call_1",
			Name:      "get_counterparty_info",
			Arguments: `{"name":"Din Din"}`,
		}},
	}}}

	otherTrusted := withDisplayPrivacyBinding(pii.WithTurn(context.Background(), turn), trustProjectB, trustProjectA)
	response, err := wrapPrivacyProvider(provider, turn).Chat(otherTrusted, "model", []Message{{Role: "user", Content: "hello"}}, offered)
	if err != nil {
		t.Fatal(err)
	}
	if response.Message.Content != "Din Din for alice@example.test" {
		t.Fatalf("other-project display content = %q, want unchanged display", response.Message.Content)
	}
	outbound, err := protectExternalToolCall(otherTrusted, turn, response.Message.ToolCalls[0])
	if err != nil || strings.Contains(outbound.Arguments, "Din Din") || !strings.Contains(outbound.Arguments, "[ORG_1]") {
		t.Fatalf("other-project dispatched arguments = %+v err=%v, want masked", outbound, err)
	}
	if response.Message.ToolCalls[0].approvedMark != nil {
		t.Fatal("other-project proposal minted approved provenance")
	}

	mismatchedScope := withDisplayPrivacyBinding(pii.WithTurn(context.Background(), turn), trustProjectA, trustProjectA)
	turnB := newTrustTurn(t, trustProjectB)
	response, err = wrapPrivacyProvider(provider, turnB).Chat(mismatchedScope, "model", []Message{{Role: "user", Content: "hello"}}, offered)
	if err != nil {
		t.Fatal(err)
	}
	if response.Message.ToolCalls[0].approvedMark != nil || response.Message.ToolCalls[0].Arguments != provider.response.Message.ToolCalls[0].Arguments {
		t.Fatalf("scope-mismatched proposal changed or elevated: %+v", response.Message.ToolCalls[0])
	}
	if response.Message.Content != "Din Din for alice@example.test" {
		t.Fatalf("scope-mismatched display content = %q, want unchanged display", response.Message.Content)
	}
}

func TestFakeHistoryPagingHasNoProvenance(t *testing.T) {
	turn := newTrustTurn(t, trustProjectA)
	ctx := withDisplayPrivacyBinding(pii.WithTurn(context.Background(), turn), trustProjectA, trustProjectA)
	fake := Message{Role: "assistant", ToolCalls: []ToolCall{{
		ID:        "call_fake",
		Name:      "get_counterparty_info",
		Arguments: `{"name":"[ORG_1]","limit":20}`,
	}}}
	if _, err := ProtectMessage(ctx, turn, fake); !errors.Is(err, pii.ErrUnsupportedJSON) {
		t.Fatalf("fake history error = %v, want semantic scan retaining digit masking failure", err)
	}

	provider := &privacyCaptureProvider{response: ProviderResponse{Message: AssistantMessage{
		Role: "assistant",
		ToolCalls: []ToolCall{{
			ID:        "call_12345678901234567890",
			Name:      "get_counterparty_info",
			Arguments: `{"name":"[ORG_1]","limit":20}`,
		}},
	}}}
	verified, err := wrapPrivacyProvider(provider, turn).Chat(ctx, "model", []Message{{Role: "user", Content: "hello"}}, []Tool{{Name: "get_counterparty_info", Kind: ToolKindClient}})
	if err != nil {
		t.Fatal(err)
	}
	call := verified.Message.ToolCalls[0]
	if call.approvedMark == nil {
		t.Fatal("verified proposal has no provenance mark")
	}
	protected, err := ProtectMessage(ctx, turn, Message{Role: "assistant", ToolCalls: []ToolCall{call}})
	if err != nil {
		t.Fatalf("verified history rejected: %v", err)
	}
	if !strings.Contains(protected.ToolCalls[0].Arguments, `"limit":20`) {
		t.Fatalf("verified history paging mutated: %s", protected.ToolCalls[0].Arguments)
	}

	encoded, err := json.Marshal(call)
	if err != nil {
		t.Fatal(err)
	}
	var restored ToolCall
	if err := json.Unmarshal(encoded, &restored); err != nil {
		t.Fatal(err)
	}
	if restored.approvedMark != nil {
		t.Fatal("serialized round-trip minted provenance")
	}
	if _, err := ProtectMessage(ctx, turn, Message{Role: "assistant", ToolCalls: []ToolCall{restored}}); !errors.Is(err, pii.ErrUnsupportedJSON) {
		t.Fatalf("restored history error = %v, want semantic scan", err)
	}

	turnB := newTrustTurn(t, trustProjectB)
	ctxB := withDisplayPrivacyBinding(pii.WithTurn(context.Background(), turnB), trustProjectB, trustProjectB)
	if _, err := ProtectMessage(ctxB, turnB, Message{Role: "assistant", ToolCalls: []ToolCall{call}}); !errors.Is(err, pii.ErrUnsupportedJSON) {
		t.Fatalf("cross-project verified history error = %v, want semantic scan", err)
	}
}

func TestProviderDisplayIndependentOfProjectApproval(t *testing.T) {
	turn := newTrustTurn(t, trustProjectA)
	provider := &privacyCaptureProvider{response: ProviderResponse{Message: AssistantMessage{
		Role:    "assistant",
		Content: "Contact alice@example.test about Din Din",
	}}}
	denied := withoutForegroundPrivacyApproval(pii.WithTurn(context.Background(), turn))
	response, err := wrapPrivacyProvider(provider, turn).Chat(denied, "model", []Message{{Role: "user", Content: "hello"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if response.Message.Content != "Contact alice@example.test about Din Din" {
		t.Fatalf("denied destination content = %q, want unchanged", response.Message.Content)
	}

	binding := withDisplayPrivacyBinding(pii.WithTurn(context.Background(), turn), trustProjectA, trustProjectA)
	response, err = wrapPrivacyProvider(provider, turn).Chat(binding, "model", []Message{{Role: "user", Content: "hello"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if response.Message.Content != "Contact alice@example.test about Din Din" {
		t.Fatalf("display destination content = %q, want preserved", response.Message.Content)
	}

	unconfigured := withDisplayPrivacyBinding(pii.WithTurn(context.Background(), turn), trustProjectA, "")
	response, err = wrapPrivacyProvider(provider, turn).Chat(unconfigured, "model", []Message{{Role: "user", Content: "hello"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if response.Message.Content != "Contact alice@example.test about Din Din" {
		t.Fatalf("unconfigured display destination content = %q, want unchanged display", response.Message.Content)
	}
}

func TestStreamingDataURINeverPublishedBeforeValidation(t *testing.T) {
	turn := newTrustTurn(t, trustProjectA)
	ctx := withDisplayPrivacyBinding(pii.WithTurn(context.Background(), turn), trustProjectA, trustProjectA)
	joined := "image data:image/png;base64,AAECAw=="
	provider := &displayFragmentProvider{
		deltas:   []string{"image data:", "image/png;base64,AAEC", "Aw=="},
		response: ProviderResponse{Message: AssistantMessage{Role: "assistant", Content: joined}},
	}
	var emitted []string
	_, err := wrapPrivacyProvider(provider, turn).(StreamingProvider).ChatStream(ctx, "model", []Message{{Role: "user", Content: "hello"}}, nil, func(delta string) error {
		emitted = append(emitted, delta)
		return nil
	})
	if !errors.Is(err, ErrPrivacyBoundary) || !errors.Is(err, pii.ErrUnsupportedJSON) {
		t.Fatalf("streaming data URI error = %v, want privacy boundary unsupported", err)
	}
	if len(emitted) != 0 {
		t.Fatalf("emitted = %q, want no chunk published before complete validation", emitted)
	}
}

func TestSerializedEventCannotMintDisplayProvenance(t *testing.T) {
	turn := newTrustTurn(t, trustProjectA)
	ctx := withDisplayPrivacyBinding(pii.WithTurn(context.Background(), turn), trustProjectA, trustProjectA)
	event := NewEvent(EventAgentTextDone, nil, map[string]any{"text": "Contact alice@example.test"})
	event.displayTextProvenance = true
	encoded, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}
	var restored Event
	if err := json.Unmarshal(encoded, &restored); err != nil {
		t.Fatal(err)
	}
	if restored.displayTextProvenance {
		t.Fatal("serialized round-trip minted display provenance")
	}
	protected, err := ProtectEvent(ctx, turn, restored)
	if err != nil {
		t.Fatal(err)
	}
	if protected.Payload["text"] != "Contact [EMAIL_1]" {
		t.Fatalf("restored text event = %+v, want masked", protected.Payload)
	}

	for name, sinkCtx := range map[string]context.Context{
		"other project":     withDisplayPrivacyBinding(pii.WithTurn(context.Background(), turn), trustProjectB, trustProjectA),
		"unconfigured":      withDisplayPrivacyBinding(pii.WithTurn(context.Background(), turn), trustProjectA, ""),
		"unconfigured sink": withForegroundPrivacyApproval(pii.WithTurn(context.Background(), turn), trustProjectA, ""),
	} {
		masked, err := ProtectEvent(sinkCtx, turn, event)
		if err != nil {
			t.Fatal(err)
		}
		if masked.Payload["text"] != "Contact [EMAIL_1]" {
			t.Fatalf("%s provenanced text event = %+v, want unchanged display", name, masked.Payload)
		}
	}
}
func (rt *Runtime) SetApprovedBudgetMindProjectID(projectID string) error {
	parsed, err := parseApprovedBudgetMindProjectID(projectID)
	if err != nil {
		return err
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.approvedBudgetMindProjectID = parsed
	return nil
}

func TestProtectedReasoningPolicyEventIsStrictServerMetadata(t *testing.T) {
	turn := newTrustTurn(t, trustProjectA)
	for _, tt := range []struct {
		typ string
		key string
	}{
		{EventTurnStarted, "reasoning_effort"},
		{EventAgentStarted, "reasoning_effort"},
		{EventAgentDone, "requested_reasoning_effort"},
		{EventTurnCompleted, "reasoning_effort"},
	} {
		for _, effort := range []string{"none", "high", "default"} {
			got, err := ProtectEvent(context.Background(), turn, Event{Type: tt.typ, Payload: map[string]any{tt.key: effort}})
			if err != nil || got.Payload[tt.key] != effort {
				t.Fatalf("%s %s: %v %v", tt.typ, effort, err, got.Payload)
			}
		}
		_, err := ProtectEvent(context.Background(), turn, Event{Type: tt.typ, Payload: map[string]any{tt.key: "alice@example.test"}})
		if !errors.Is(err, pii.ErrUnsupportedJSON) {
			t.Fatalf("unvalidated metadata accepted: %v", err)
		}
	}
}
