package orchestrator

import (
	"context"
	"errors"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"testing"
	"time"
)

type rootNumericRefusalAnalyzer struct{}

func (rootNumericRefusalAnalyzer) Analyze(ctx context.Context, text string, dictionary map[string]string) (string, map[string]string, error) {
	if text == "sensitive outage fixture" {
		return "", nil, errors.New("synthetic analyzer outage")
	}
	return displayBoundaryAnalyzer{}.Analyze(ctx, text, dictionary)
}
func TestRequiredFieldAnalyzerFailureBlocksEntireToolBatch(t *testing.T) {
	turn := newProtocolTurn(t, rootNumericRefusalAnalyzer{}, trustProjectA)
	tool := genericFieldTool()
	team := testTeam(nil, member("researcher", nil))
	team.Orchestrator.ExternalToolsEnabled = []ToolSpec{{Name: tool.Name}}
	provider := newFakeProvider([]providerHandler{respond("", clientToolCall("safe", tool.Name, `{"limit":17}`), clientToolCall("rejected", tool.Name, `{"query":"sensitive outage fixture"}`))}, nil)
	rt := newTestRuntime(&fakeResolver{team: team}, provider)
	def := clientToolDef(tool.Name, time.Second)
	def.PII = tool.PII
	rt.SetClientToolsRegistry(&fakeClientToolsRegistry{defs: []clienttools.Definition{def}})
	signer := &privacySigningCapture{}
	req := testRequest("cht_1", testUser("Find records"))
	req.ProjectID, req.CompletionID, req.Anonymize, req.PrivacyTurn, req.ClientTools = trustProjectA, "cmpl_1", true, turn, clienttools.NewForegroundBroker(signer, "cht_1", "cmpl_1")
	var events EventBuffer
	result, err := rt.ExecuteTurn(context.Background(), req, &events)
	if !errors.Is(err, ErrPrivacyBoundary) || result.Status != StatusFailed {
		t.Fatal("required field outage did not fail closed", err)
	}
	if len(eventsOfType(events.Events(), EventAgentToolRequest)) != 0 || signer.payload != "" {
		t.Fatal("unsafe batch dispatched")
	}
}
