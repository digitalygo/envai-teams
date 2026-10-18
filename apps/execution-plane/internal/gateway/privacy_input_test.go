package gateway

import (
	"context"
	"errors"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/decisions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
)

func TestWikiDecisionConversionRejectsUnsupportedState(t *testing.T) {
	snapshot := pii.Snapshot{TurnID: "cmpl_1", Dictionary: map[string]string{}, Delta: map[string]string{}, Seed: map[string]string{}, Revision: 1, TurnRevision: 1}
	service, err := pii.NewService(privacyRecoveryAnalyzer{}, privacyRecoveryStore{scope: snapshot, turn: snapshot})
	if err != nil {
		t.Fatal(err)
	}
	turn, err := service.Begin(context.Background(), pii.Scope{UserID: "usr_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}, pii.Claim{TurnID: "cmpl_1", Token: "claim_1", Fence: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = protectDecisionValue(pii.WithTurn(context.Background(), turn), turn, struct{}{}); !errors.Is(err, pii.ErrUnsupportedJSON) {
		t.Fatalf("unsupported value error=%v", err)
	}
	if _, err = protectDecisionState(context.Background(), turn, make(chan int)); !errors.Is(err, pii.ErrUnsupportedJSON) {
		t.Fatalf("unsupported state error=%v", err)
	}
	if !decisionLongNumber("1234567") || decisionLongNumber("12.3") || decisionLongNumber("12abc") {
		t.Fatal("numeric decision classifier mismatch")
	}
}

type privacyDecisionCountingAnalyzer struct {
	calls int
}

func (a *privacyDecisionCountingAnalyzer) Analyze(_ context.Context, text string, _ map[string]string) (string, map[string]string, error) {
	a.calls++
	return text, map[string]string{}, nil
}

func TestWikiDecisionsRejectsBinaryDataBeforeProvider(t *testing.T) {
	snapshot := pii.Snapshot{TurnID: "cmpl_1", Dictionary: map[string]string{}, Delta: map[string]string{}, Seed: map[string]string{}, Revision: 1, TurnRevision: 1}
	analyzer := &privacyDecisionCountingAnalyzer{}
	service, err := pii.NewService(analyzer, privacyRecoveryStore{scope: snapshot, turn: snapshot})
	if err != nil {
		t.Fatal(err)
	}
	turn, err := service.Begin(context.Background(), pii.Scope{UserID: "usr_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}, pii.Claim{TurnID: "cmpl_1", Token: "claim_1", Fence: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	capture := &decisionsCapture{}
	provider := privacyDecisionProvider{provider: capture}
	request := decisions.Request{State: map[string]any{"content": "screenshot: data:image/png;base64,AAECAw=="}, Questions: map[string]decisions.Question{"file_1": {Type: "noul", Instructions: "score", Criteria: map[string]string{"true": "yes", "false": "no"}}}}
	if _, err = provider.Decide(pii.WithTurn(context.Background(), turn), request); !errors.Is(err, orchestrator.ErrPrivacyBoundary) || capture.called || analyzer.calls != 0 {
		t.Fatalf("error=%v providerCalled=%v analyzerCalls=%d", err, capture.called, analyzer.calls)
	}
}
