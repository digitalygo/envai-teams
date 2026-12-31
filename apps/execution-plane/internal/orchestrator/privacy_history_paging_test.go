package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
)

func TestCertifiedToolHistoryDoesNotReanalyzeNumericOrOtherFields(t *testing.T) {
	calls := 0
	armed := false
	analyzer := pagingAnalyzerFunc(func(_ context.Context, text string, dict map[string]string) (string, map[string]string, error) {
		if !armed {
			return (&protocolRewritingAnalyzer{}).Analyze(context.Background(), text, dict)
		}
		calls++
		return "", nil, errors.New("historical data must not be sent")
	})
	turn := newProtocolTurn(t, analyzer, trustProjectA)
	armed = true
	history := []Message{
		{Role: "assistant", ToolCalls: []ToolCall{{ID: "opaque_call", Name: "lookup_records", Arguments: `{"limit":17,"offset":123456789,"id":"stable","query":"[ORG_1]"}`}}},
		{Role: "tool", ToolCallID: "opaque_call", Content: `{"id":"stable","count":123456789,"name":"[ORG_1]"}`},
		{Role: "assistant", Content: "[ORG_1]"},
	}
	encoded, err := json.Marshal(history)
	if err != nil {
		t.Fatal(err)
	}
	var hydrated []Message
	if err = json.Unmarshal(encoded, &hydrated); err != nil {
		t.Fatal(err)
	}
	for _, message := range hydrated {
		if IsProtectedHistory(message) {
			t.Fatal("JSON forged certified flag")
		}
	}
	MarkProtectedHistory(hydrated)
	for i, message := range hydrated {
		got, err := ProtectMessage(context.Background(), turn, message)
		if err != nil || !reflect.DeepEqual(got, message) {
			t.Fatalf("history changed at %d: %v", i, err)
		}
	}
	if calls != 0 {
		t.Fatal("certified history was re-analyzed")
	}
}
func TestUncertifiedTextStillFailsOnUnknownPlaceholder(t *testing.T) {
	turn := newTrustTurn(t, trustProjectA)
	if _, err := ProtectMessage(context.Background(), turn, Message{Role: "assistant", Content: "[ORG_999]"}); err == nil {
		t.Fatal("uncertified placeholder accepted")
	}
}

type pagingAnalyzerFunc func(context.Context, string, map[string]string) (string, map[string]string, error)

func (f pagingAnalyzerFunc) Analyze(ctx context.Context, text string, dictionary map[string]string) (string, map[string]string, error) {
	return f(ctx, text, dictionary)
}

var _ pii.Analyzer = pagingAnalyzerFunc(nil)
