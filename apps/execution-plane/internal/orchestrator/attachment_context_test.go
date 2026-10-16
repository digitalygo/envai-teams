package orchestrator

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/pashagolub/pgxmock/v4"
	"strings"
	"testing"
)

type attachmentResolver struct {
	*fakeResolver
	windows   map[string]int
	windowErr error
}

func (r *attachmentResolver) ModelContextWindow(_ context.Context, model string) (int, error) {
	return r.windows[model], r.windowErr
}
func TestAttachmentContextUsesSmallestMemberWindowAndRejectsWithoutTruncation(t *testing.T) {
	team := testTeam(nil, member("reader", nil))
	team.Members[0].Agent.Model = "small"
	resolver := &attachmentResolver{fakeResolver: &fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "parent"}}, windows: map[string]int{"parent": 128000, "small": 22000}}
	rt := newTestRuntime(resolver, nil)
	rt.SetCompaction(CompactionConfig{ContextWindowTokens: 128000, Threshold: .8})
	history := []Message{{Role: "user", Content: "complete synthetic attachment", Attachment: true}}
	if err := rt.ValidateAttachmentContext(context.Background(), "u", "w", "c", "", history); err != nil {
		t.Fatal(err)
	}
	history[0].Content = strings.Repeat("x", 30000)
	original := history[0].Content
	if err := rt.ValidateAttachmentContext(context.Background(), "u", "w", "c", "", history); err == nil || history[0].Content != original {
		t.Fatal("context was silently reduced", err)
	}
	resolver.windowErr = errors.New("catalog unavailable")
	if err := rt.ValidateAttachmentContext(context.Background(), "u", "w", "c", "", history); err == nil {
		t.Fatal("catalog failure ignored")
	}
	resolver.windowErr = nil
	resolver.teamErr = errors.New("foreign chat")
	if err := rt.ValidateAttachmentContext(context.Background(), "u", "w", "c", "", history); err == nil {
		t.Fatal("team failure ignored")
	}
	resolver.teamErr = nil
	rt.SetCompaction(CompactionConfig{})
	if err := rt.ValidateAttachmentContext(context.Background(), "u", "w", "c", "", history); err == nil {
		t.Fatal("unbounded context allowed")
	}
}
func TestAttachmentProviderBudgetIncludesToolDefinitions(t *testing.T) {
	resolver := &attachmentResolver{fakeResolver: &fakeResolver{}, windows: map[string]int{"parent": 10000}}
	rt := newTestRuntime(resolver, nil)
	rt.SetCompaction(CompactionConfig{ContextWindowTokens: 128000, Threshold: .8})
	messages := []Message{{Role: "user", Content: "synthetic", Attachment: true}}
	if err := rt.checkAttachmentProviderInput(context.Background(), "parent", messages, nil); err != nil {
		t.Fatal(err)
	}
	tools := []Tool{{Name: "large", Description: strings.Repeat("x", 10000)}}
	if err := rt.checkAttachmentProviderInput(context.Background(), "parent", messages, tools); err == nil {
		t.Fatal("tool budget ignored")
	}
	if !hasAttachmentContext(messages) || hasAttachmentContext([]Message{{Role: "user", Content: "plain"}}) {
		t.Fatal("context marker lost")
	}
	if _, err := rt.AcceptTurn(context.Background(), CompletionRequest{InputID: "prepared"}); err == nil {
		t.Fatal("non-durable attachment turn accepted")
	}
}
func TestModelCatalogContextLengthMustBePositiveAndAvailable(t *testing.T) {
	for _, value := range []any{int64(128000), nil, int64(0)} {
		t.Run("window", func(t *testing.T) {
			mock := newStoreMock(t)
			mock.ExpectQuery("SELECT context_length FROM models").WithArgs("model").WillReturnRows(pgxmock.NewRows([]string{"context_length"}).AddRow(value))
			got, err := NewStore(mock).ModelContextWindow(context.Background(), "model")
			if value == int64(128000) {
				if err != nil || got != 128000 {
					t.Fatal(got, err)
				}
			} else if err == nil {
				t.Fatal("unknown context accepted")
			}
		})
	}
	mock := newStoreMock(t)
	mock.ExpectQuery("SELECT context_length FROM models").WithArgs("missing").WillReturnError(pgx.ErrNoRows)
	if _, err := NewStore(mock).ModelContextWindow(context.Background(), "missing"); err == nil {
		t.Fatal("unavailable model accepted")
	}
}

func TestDelegatedAttachmentContextReachesChildWithoutReadingMutableParentHistory(t *testing.T) {
	team := testTeam(nil, member("reader", nil))
	resolver := &fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "parent", RoleSubagent: "child"}}
	const source = "synthetic source token retained in complete context"
	provider := newFakeProvider([]providerHandler{respond("", delegateCall("delegation", "Read attachment", "Read the attached source", "reader", "", false)), respond("done")}, []providerHandler{func(_ context.Context, call providerCall) (ProviderResponse, error) {
		if !strings.Contains(call.messages[len(call.messages)-1].Content, source) {
			t.Fatal("child did not receive full attachment context")
		}
		return ProviderResponse{Message: AssistantMessage{Content: "read"}}, nil
	}})
	runtime := newTestRuntime(resolver, provider)
	runtime.SetCompaction(CompactionConfig{ContextWindowTokens: 128000, Threshold: .8})
	request := testRequest("chat", Message{Role: "user", Content: source, Attachment: true})
	_, err := runtime.ExecuteTurn(context.Background(), request, &EventBuffer{})
	if err != nil {
		t.Fatal(err)
	}
}
