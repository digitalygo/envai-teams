package chat

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/completions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
	"github.com/pashagolub/pgxmock/v4"
)

type pinnedModelProvider struct {
	*fakeProvider
	mu     sync.Mutex
	models []string
}

func (p *pinnedModelProvider) Chat(ctx context.Context, model string, messages []orchestrator.Message, tools []orchestrator.Tool) (orchestrator.ProviderResponse, error) {
	p.mu.Lock()
	p.models = append(p.models, model)
	p.mu.Unlock()
	return p.fakeProvider.Chat(ctx, model, messages, tools)
}

func (p *pinnedModelProvider) recordedModels() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.models...)
}

type textOnlyAttachmentResolver struct{ *fakeResolver }

func (r *textOnlyAttachmentResolver) ModelInputModalities(context.Context, string) ([]string, error) {
	return []string{"text"}, nil
}

func TestIncompatibleSelectedAttachmentPreservesHistory(t *testing.T) {
	provider := newOKProvider()
	resolver := &textOnlyAttachmentResolver{&fakeResolver{team: testTeam(), model: testModel}}
	runtime := orchestrator.NewRuntime(resolver, provider, subagent.Config{SubagentDepth: 1})
	journalDB, err := pgxmock.NewPool()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(journalDB.Close)
	runtime.SetJournal(&completions.Journal{DB: journalDB})
	manager := NewManager(runtime, resolver, Config{})
	t.Cleanup(manager.Close)
	c := getTestChat(t, manager)
	original := orchestrator.Message{Role: "user", Content: "original"}
	c.history = []orchestrator.Message{original}
	input := attachments.Prepared{ProjectID: testProjectID, APIKeyID: testAPIKeyID, Model: "vendor/text", Input: "read", TurnID: "cmpl_image", InputID: "input", Manifest: []attachments.Manifest{{ID: "image", Mode: "native", MIME: "image/png", Bytes: 10, Revision: 1}}}
	if err := c.StartPreparedTurnWithModelSelection(testAuthContext(), input, false, true, "vendor/text"); !errors.Is(err, orchestrator.ErrModelIncompatible) {
		t.Fatalf("attachment error = %v", err)
	}
	if len(c.history) != 1 || c.history[0].Content != original.Content || c.TurnInProgress() || len(c.Replay(0)) != 0 || provider.CallCount() != 0 {
		t.Fatal("rejected attachment changed history or admitted work")
	}
	if err := journalDB.ExpectationsWereMet(); err != nil {
		t.Fatalf("journal activity: %v", err)
	}
}

func TestPreparedModelSelectionRejectsEchoMismatchBeforeAdmission(t *testing.T) {
	provider := &pinnedModelProvider{fakeProvider: newOKProvider()}
	manager, _ := newTestManager(t, provider, Config{})
	chat := getTestChat(t, manager)
	for _, tc := range []struct {
		prepared string
		request  string
	}{
		{prepared: "vendor/a", request: ""},
		{prepared: "", request: "vendor/a"},
		{prepared: "vendor/a", request: "vendor/b"},
	} {
		input := attachments.Prepared{ProjectID: testProjectID, APIKeyID: testAPIKeyID, Model: tc.prepared, Input: "prepared request", TurnID: "cmpl_mismatch"}
		if err := chat.StartPreparedTurnWithModelSelection(testAuthContext(), input, false, true, tc.request); !errors.Is(err, ErrModelPolicyConflict) {
			t.Fatalf("prepared=%q request=%q error=%v", tc.prepared, tc.request, err)
		}
	}
	if provider.CallCount() != 0 || chat.TurnInProgress() || len(chat.Replay(0)) != 0 {
		t.Fatalf("mismatch admitted work: provider=%d turn=%v events=%d", provider.CallCount(), chat.TurnInProgress(), len(chat.Replay(0)))
	}
}

func TestPreparedExecutionPolicyRejectsModelBoundInputWithoutSelection(t *testing.T) {
	provider := &pinnedModelProvider{fakeProvider: newOKProvider()}
	manager, _ := newTestManager(t, provider, Config{})
	chat := getTestChat(t, manager)
	input := attachments.Prepared{ProjectID: testProjectID, APIKeyID: testAPIKeyID, Model: "vendor/pinned", Input: "prepared request", TurnID: "cmpl_unselected"}
	if err := chat.StartPreparedTurnWithExecutionPolicy(testAuthContext(), input, false, true); !errors.Is(err, ErrModelPolicyConflict) {
		t.Fatalf("model-bound input without selection=%v", err)
	}
	if provider.CallCount() != 0 || chat.TurnInProgress() || len(chat.Replay(0)) != 0 {
		t.Fatalf("unselected input admitted work: provider=%d turn=%v events=%d", provider.CallCount(), chat.TurnInProgress(), len(chat.Replay(0)))
	}
}

func TestPreparedModelSelectionPinsActiveReplay(t *testing.T) {
	provider := &pinnedModelProvider{fakeProvider: newBlockingProvider()}
	manager, _ := newTestManager(t, provider, Config{})
	chat := getTestChat(t, manager)
	input := attachments.Prepared{ProjectID: testProjectID, APIKeyID: testAPIKeyID, Model: "vendor/pinned", Input: "prepared request", TurnID: "cmpl_pinned"}
	defer func() {
		select {
		case <-provider.release:
		default:
			close(provider.release)
		}
	}()
	if err := chat.StartPreparedTurnWithModelSelection(testAuthContext(), input, false, true, "vendor/pinned"); err != nil {
		t.Fatal(err)
	}
	waitForCall(t, provider.fakeProvider, 1)
	if err := chat.StartPreparedTurnWithModelSelection(testAuthContext(), input, false, true, "vendor/pinned"); err != nil {
		t.Fatalf("same policy replay=%v", err)
	}
	if err := chat.StartPreparedTurnWithModelSelection(testAuthContext(), input, false, true, "vendor/other"); !errors.Is(err, ErrModelPolicyConflict) {
		t.Fatalf("changed policy replay=%v", err)
	}
	if provider.CallCount() != 1 || !slices.Equal(provider.recordedModels(), []string{"vendor/pinned"}) {
		t.Fatalf("replay called provider: calls=%d models=%v", provider.CallCount(), provider.recordedModels())
	}
	close(provider.release)
	waitForNthTerminal(t, chat, 1)
}

func TestCronInjectionKeepsPinnedModelAndNextTurnUsesDefault(t *testing.T) {
	provider := &pinnedModelProvider{fakeProvider: newBlockingProvider()}
	manager, _ := newTestManager(t, provider, Config{})
	t.Cleanup(manager.Close)
	chat := getTestChat(t, manager)
	defer func() {
		select {
		case <-provider.release:
		default:
			close(provider.release)
		}
	}()
	if err := chat.StartTurnWithModelSelection(testAuthContext(), "active request", false, true, "vendor/pinned"); err != nil {
		t.Fatal(err)
	}
	waitForCall(t, provider.fakeProvider, 1)
	turnID, injected, err := chat.DeliverSynthetic(testAuthContext(), "cron input", DeliveryOptions{Source: "cron"})
	if err != nil || !injected || turnID != chat.TurnID() {
		t.Fatalf("cron injection turn=%q injected=%v error=%v", turnID, injected, err)
	}
	close(provider.release)
	waitForNthTerminal(t, chat, 1)
	if err := chat.StartTurnWithModelSelection(testAuthContext(), "next request", false, true, ""); err != nil {
		t.Fatal(err)
	}
	waitForNthTerminal(t, chat, 2)
	if models := provider.recordedModels(); !slices.Equal(models, []string{"vendor/pinned", "vendor/pinned", "model_test"}) {
		t.Fatalf("provider models = %v", models)
	}
}

type reasoningChatResolver struct{ *fakeResolver }

func (*reasoningChatResolver) ValidateReasoningEffort(context.Context, string, string) error {
	return nil
}

func TestPreparedReasoningSelectionPinsActiveReplay(t *testing.T) {
	provider := &pinnedModelProvider{fakeProvider: newBlockingProvider()}
	resolver := &reasoningChatResolver{&fakeResolver{team: testTeam(), model: testModel}}
	runtime := orchestrator.NewRuntime(resolver, orchestrator.NewOpenRouterModelRouter(provider), subagent.Config{SubagentDepth: 1})
	manager := NewManager(runtime, resolver, Config{})
	t.Cleanup(manager.Close)
	c := getTestChat(t, manager)
	input := attachments.Prepared{ProjectID: testProjectID, APIKeyID: testAPIKeyID, Model: "vendor/pinned", ReasoningEffort: "high", Input: "prepared request", TurnID: "cmpl_reasoning_pinned"}
	defer func() {
		select {
		case <-provider.release:
		default:
			close(provider.release)
		}
	}()
	if err := c.StartPreparedTurnWithModelAndReasoningSelection(testAuthContext(), input, false, true, "vendor/pinned", "none"); !errors.Is(err, ErrModelPolicyConflict) {
		t.Fatalf("mismatched preparation echo=%v", err)
	}
	if err := c.StartPreparedTurnWithModelAndReasoningSelection(testAuthContext(), input, false, true, "vendor/pinned", "high"); err != nil {
		t.Fatal(err)
	}
	waitForCall(t, provider.fakeProvider, 1)
	if err := c.StartPreparedTurnWithModelAndReasoningSelection(testAuthContext(), input, false, true, "vendor/pinned", "high"); err != nil {
		t.Fatalf("same replay=%v", err)
	}
	changed := input
	changed.ReasoningEffort = "none"
	if err := c.StartPreparedTurnWithModelAndReasoningSelection(testAuthContext(), changed, false, true, "vendor/pinned", "none"); !errors.Is(err, ErrModelPolicyConflict) {
		t.Fatalf("changed replay=%v", err)
	}
	if provider.CallCount() != 1 {
		t.Fatalf("replayed provider work: %d", provider.CallCount())
	}
	close(provider.release)
	waitForNthTerminal(t, c, 1)
}

type outputChatResolver struct{ *fakeResolver }

func (*outputChatResolver) ValidateMaxOutputTokens(context.Context, string, int) error { return nil }

func TestPreparedOutputCapPinsActiveReplayWithoutReasoning(t *testing.T) {
	provider := &pinnedModelProvider{fakeProvider: newBlockingProvider()}
	resolver := &outputChatResolver{&fakeResolver{team: testTeam(), model: testModel}}
	runtime := orchestrator.NewRuntime(resolver, orchestrator.NewOpenRouterModelRouter(provider), subagent.Config{SubagentDepth: 1})
	manager := NewManager(runtime, resolver, Config{})
	t.Cleanup(manager.Close)
	c := getTestChat(t, manager)
	input := attachments.Prepared{ProjectID: testProjectID, APIKeyID: testAPIKeyID, Model: "vendor/pinned", MaxOutputTokens: 128, Input: "prepared request", TurnID: "cmpl_output_pinned"}
	defer func() {
		select {
		case <-provider.release:
		default:
			close(provider.release)
		}
	}()
	if err := c.StartPreparedTurnWithModelReasoningAndOutputSelection(testAuthContext(), input, false, true, "vendor/pinned", "", 256); !errors.Is(err, ErrModelPolicyConflict) {
		t.Fatalf("mismatched preparation echo=%v", err)
	}
	if err := c.StartPreparedTurnWithModelReasoningAndOutputSelection(testAuthContext(), input, false, true, "vendor/pinned", "", 128); err != nil {
		t.Fatal(err)
	}
	waitForCall(t, provider.fakeProvider, 1)
	if err := c.StartPreparedTurnWithModelReasoningAndOutputSelection(testAuthContext(), input, false, true, "vendor/pinned", "", 128); err != nil {
		t.Fatalf("same replay=%v", err)
	}
	changed := input
	changed.MaxOutputTokens = 256
	if err := c.StartPreparedTurnWithModelReasoningAndOutputSelection(testAuthContext(), changed, false, true, "vendor/pinned", "", 256); !errors.Is(err, ErrModelPolicyConflict) {
		t.Fatalf("changed replay=%v", err)
	}
	changed.MaxOutputTokens = 0
	if err := c.StartPreparedTurnWithModelReasoningAndOutputSelection(testAuthContext(), changed, false, true, "vendor/pinned", "", 0); !errors.Is(err, ErrModelPolicyConflict) {
		t.Fatalf("omitted replay=%v", err)
	}
	if provider.CallCount() != 1 {
		t.Fatalf("replayed provider work: %d", provider.CallCount())
	}
	close(provider.release)
	waitForNthTerminal(t, c, 1)
}
