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

func TestApprovedBudgetMindProjectConfigValidation(t *testing.T) {
	valid, err := parseApprovedBudgetMindProjectID(trustProjectA)
	if err != nil || valid != trustProjectA {
		t.Fatalf("valid project = %q err=%v", valid, err)
	}
	empty, err := parseApprovedBudgetMindProjectID("")
	if err != nil || empty != "" {
		t.Fatalf("empty project = %q err=%v, want default-off", empty, err)
	}
	for _, value := range []string{"prj_test", "prj_01arz3ndektsv4rrffq69g5fav", trustProjectA + "," + trustProjectB, " " + trustProjectA, trustProjectA + " ", "prj_01ARZ3NDEKTSV4RRFFQ69G5FA"} {
		if _, err := parseApprovedBudgetMindProjectID(value); err == nil {
			t.Fatalf("project %q accepted, want strict single prj_<ulid>", value)
		}
	}
	t.Setenv(approvedBudgetMindProjectEnv, trustProjectA)
	fromEnv, err := ApprovedBudgetMindProjectFromEnv()
	if err != nil || fromEnv != trustProjectA {
		t.Fatalf("env project = %q err=%v", fromEnv, err)
	}
	rt := NewRuntime(nil, nil, subagent.Config{})
	if got := rt.approvedBudgetMindProject(); got != trustProjectA {
		t.Fatalf("runtime env project = %q, want %q", got, trustProjectA)
	}
	if err := rt.SetApprovedBudgetMindProjectID("prj_test"); err == nil {
		t.Fatal("runtime accepted invalid project id")
	}
	t.Setenv(approvedBudgetMindProjectEnv, "prj_test")
	if _, err := ApprovedBudgetMindProjectFromEnv(); err == nil {
		t.Fatal("env accepted invalid project id, want startup validation error")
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
