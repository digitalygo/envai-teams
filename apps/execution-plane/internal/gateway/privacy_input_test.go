package gateway

import (
	"context"
	"errors"
	"strings"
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
	turn, err := service.Begin(context.Background(), pii.Scope{ProjectID: "prj_test", WorkspaceID: "wsp_1", ChatID: "cht_1"}, pii.Claim{TurnID: "cmpl_1", APIKeyID: "key_test", Token: "claim_1", Fence: 1}, nil)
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

func TestWikiDecisionsRejectsLongBase64PayloadBeforeEgress(t *testing.T) {
	for _, test := range []struct {
		name         string
		payload      string
		wantRejected bool
	}{
		{name: "127 bytes", payload: strings.Repeat("A", 127)},
		{name: "128 bytes", payload: strings.Repeat("A", 128), wantRejected: true},
		{name: "non-base64 bytes", payload: strings.Repeat("A", 127) + "!"},
	} {
		t.Run(test.name, func(t *testing.T) {
			snapshot := pii.Snapshot{TurnID: "cmpl_1", Dictionary: map[string]string{}, Delta: map[string]string{}, Seed: map[string]string{}, Revision: 1, TurnRevision: 1}
			analyzer := &privacyDecisionCountingAnalyzer{}
			service, err := pii.NewService(analyzer, privacyRecoveryStore{scope: snapshot, turn: snapshot})
			if err != nil {
				t.Fatal(err)
			}
			turn, err := service.Begin(context.Background(), pii.Scope{ProjectID: "prj_test", WorkspaceID: "wsp_1", ChatID: "cht_1"}, pii.Claim{TurnID: "cmpl_1", APIKeyID: "key_test", Token: "claim_1", Fence: 1}, nil)
			if err != nil {
				t.Fatal(err)
			}
			capture := &decisionsCapture{}
			provider := privacyDecisionProvider{provider: capture}
			request := decisions.Request{Questions: map[string]decisions.Question{"file_1": {Type: "noul", Instructions: test.payload}}}
			_, err = provider.Decide(pii.WithTurn(context.Background(), turn), request)
			if test.wantRejected {
				if !errors.Is(err, orchestrator.ErrPrivacyBoundary) || capture.called || analyzer.calls != 0 {
					t.Fatalf("error=%v providerCalled=%v analyzerCalls=%d", err, capture.called, analyzer.calls)
				}
				return
			}
			if err != nil || !capture.called || analyzer.calls == 0 {
				t.Fatalf("error=%v providerCalled=%v analyzerCalls=%d", err, capture.called, analyzer.calls)
			}
		})
	}
}

func TestWikiDecisionsWithoutProtectedTurnRemainUnchanged(t *testing.T) {
	payload := strings.Repeat("A", 128)
	request := decisions.Request{
		State: map[string]any{"content": payload},
		Questions: map[string]decisions.Question{
			"file_1": {Type: "noul", Instructions: payload, Criteria: map[string]string{"true": "yes", "false": "no"}},
		},
	}
	capture := &decisionsCapture{}
	provider := privacyDecisionProvider{provider: capture}
	if _, err := provider.Decide(context.Background(), request); err != nil {
		t.Fatal(err)
	}
	if !capture.called || !equalJSONValue(capture.request, request) {
		t.Fatalf("unprotected decision changed: called=%v request=%+v", capture.called, capture.request)
	}
}

func TestWikiDecisionsRejectsBinaryDataBeforeProvider(t *testing.T) {
	snapshot := pii.Snapshot{TurnID: "cmpl_1", Dictionary: map[string]string{}, Delta: map[string]string{}, Seed: map[string]string{}, Revision: 1, TurnRevision: 1}
	analyzer := &privacyDecisionCountingAnalyzer{}
	service, err := pii.NewService(analyzer, privacyRecoveryStore{scope: snapshot, turn: snapshot})
	if err != nil {
		t.Fatal(err)
	}
	turn, err := service.Begin(context.Background(), pii.Scope{ProjectID: "prj_test", WorkspaceID: "wsp_1", ChatID: "cht_1"}, pii.Claim{TurnID: "cmpl_1", APIKeyID: "key_test", Token: "claim_1", Fence: 1}, nil)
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
