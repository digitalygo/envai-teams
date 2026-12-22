package orchestrator

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
)

func TestTitlePrivacyFailureIsNotAbsorbedByFallback(t *testing.T) {
	server := privacyHTTPServer(t, "error")
	defer server.Close()
	analyzer, err := pii.NewClient(pii.ClientConfig{BaseURL: server.URL, Token: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	service, err := pii.NewService(analyzer, newPrivacyTestStore())
	if err != nil {
		t.Fatal(err)
	}
	turn, err := service.Begin(context.Background(), pii.Scope{ProjectID: "prj_test", WorkspaceID: "wsp_1", ChatID: "cht_1"}, pii.Claim{TurnID: "cmpl_1", APIKeyID: "key_test", Token: "claim_1", Fence: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	store := &fakeTitleStore{}
	provider := newFakeProvider([]providerHandler{respond("main response")}, nil)
	runtime := newTitleRuntime(store, provider)
	request := testRequest("cht_1", testUser("safe message"))
	request.CompletionID = "cmpl_1"
	request.Anonymize = true
	request.PrivacyTurn = turn
	var events EventBuffer
	completion, err := runtime.ExecuteTurn(context.Background(), request, &events)
	if err == nil || err.Error() != "privacy protection failed" {
		t.Fatalf("execution error=%v, want a safe privacy failure", err)
	}
	if completion.Status != StatusFailed || len(provider.TitleCalls()) != 0 || len(provider.ParentCalls()) != 0 || len(store.setCalls()) != 0 {
		t.Fatalf("completion=%+v titleCalls=%d parentCalls=%d storedTitles=%v", completion, len(provider.TitleCalls()), len(provider.ParentCalls()), store.setCalls())
	}
	failed, ok := lastEventOfType(events.Events(), EventTurnFailed)
	if !ok || failed.Payload["code"] != "pii_protection_failed" {
		t.Fatalf("terminal=%+v", failed)
	}
}

func TestCompactionPrivacyFailureIsNotAbsorbed(t *testing.T) {
	server := privacyHTTPServer(t, "error")
	defer server.Close()
	analyzer, err := pii.NewClient(pii.ClientConfig{BaseURL: server.URL, Token: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	service, err := pii.NewService(analyzer, newPrivacyTestStore())
	if err != nil {
		t.Fatal(err)
	}
	turn, err := service.Begin(context.Background(), pii.Scope{ProjectID: "prj_test", WorkspaceID: "wsp_1", ChatID: "cht_1"}, pii.Claim{TurnID: "cmpl_1", APIKeyID: "key_test", Token: "claim_1", Fence: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	provider := newFakeProvider([]providerHandler{respond("must not run")}, nil)
	runtime := newTestRuntime(&fakeResolver{team: testTeam(PermissionSet{}), defaults: map[string]string{RoleOrchestrator: "model"}}, provider)
	runtime.SetCompaction(CompactionConfig{ContextWindowTokens: 32, Threshold: 0.5})
	request := testRequest("cht_1",
		testUser("old history "+strings.Repeat("x", 128)),
		Message{Role: "assistant", Content: "prior answer"},
		testUser("new message"),
	)
	request.CompletionID = "cmpl_1"
	request.Anonymize = true
	request.PrivacyTurn = turn
	request.PromptTokensHint = 100
	var events EventBuffer
	completion, err := runtime.ExecuteTurn(context.Background(), request, &events)
	if !errors.Is(err, ErrPrivacyBoundary) {
		t.Fatalf("execution error=%v, want privacy boundary failure", err)
	}
	if completion.Status != StatusFailed || provider.CallCount() != 0 {
		t.Fatalf("completion=%+v providerCalls=%d", completion, provider.CallCount())
	}
	failed, ok := lastEventOfType(events.Events(), EventTurnFailed)
	if !ok || failed.Payload["code"] != "pii_protection_failed" {
		t.Fatalf("terminal=%+v error=%v", failed, err)
	}
}
