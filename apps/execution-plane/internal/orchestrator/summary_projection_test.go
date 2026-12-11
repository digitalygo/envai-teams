package orchestrator

import (
	"context"
	"strings"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/wiki"
)

func TestSummaryRunnerVerifiesOriginalBindingThenProjectsProviderText(t *testing.T) {
	image := "data:image/jpeg;base64," + strings.Repeat("A", 2<<20)
	source := "Source prefix sentinel. ![map alt text](" + image + ") Caption: 重要.\n\nFinal transcription sentinel."
	modelContent := "Source prefix sentinel. ![map alt text]([image omitted: visual content was not analyzed]) Caption: 重要.\n\nFinal transcription sentinel."
	request := wiki.SummaryRequest{FileID: "source_exact", SourceChecksum: summaryChecksum(source), SourceRevision: 17, Content: source, Model: "scaledown/summarize", PromptVersion: "wiki-summary-v1"}
	original := request
	calls := 0
	runner := &SummaryRunner{MaxInputBytes: len(modelContent), Provider: managedProviderFunc(func(_ context.Context, model string, messages []Message, tools []Tool) (ProviderResponse, error) {
		calls++
		if model != request.Model || len(messages) != 2 || messages[1].Content != modelContent || len(tools) != 0 || strings.Contains(messages[1].Content, "data:image/") || !strings.Contains(messages[1].Content, "Final transcription sentinel.") {
			t.Errorf("summary provider payload changed: model=%q messages=%+v tools=%+v", model, messages, tools)
		}
		if !strings.Contains(messages[0].Content, "visual contents were not analyzed") {
			t.Error("summary prompt omitted the visual-content disclosure")
		}
		return ProviderResponse{Model: request.Model, InvocationID: "summary-final-invocation", Message: AssistantMessage{Content: "Exact prepared summary output."}}, nil
	})}
	result, err := runner.Summarize(context.Background(), wiki.Actor{ProjectID: "prj_a", APIKeyID: "key_a", WorkspaceID: "workspace", OperationID: "operation", ClaimToken: "claim", Fence: 3, Phase: "inbox"}, request)
	if err != nil || result.Description != "Exact prepared summary output." || result.InvocationID != "summary-final-invocation" || result.Model != request.Model || calls != 1 {
		t.Fatalf("summary=%+v error=%v calls=%d", result, err, calls)
	}
	if request != original || request.SourceChecksum != summaryChecksum(source) || request.SourceRevision != 17 {
		t.Fatal("summary projection changed the original source or binding")
	}
}

func TestSummaryRunnerRejectsChecksumOfProjectedTextBeforeProvider(t *testing.T) {
	source := "Original text data:image/png;base64,iVBORw0KGgo= ends here."
	projected := wiki.ProjectModelText(source)
	calls := 0
	runner := &SummaryRunner{MaxInputBytes: len(projected), Provider: managedProviderFunc(func(context.Context, string, []Message, []Tool) (ProviderResponse, error) {
		calls++
		return ProviderResponse{}, nil
	})}
	request := wiki.SummaryRequest{FileID: "source", SourceChecksum: summaryChecksum(projected), SourceRevision: 5, Content: source, Model: "scaledown/summarize", PromptVersion: "wiki-summary-v1"}
	if _, err := runner.Summarize(context.Background(), wiki.Actor{ProjectID: "prj_a", APIKeyID: "key_a", WorkspaceID: "workspace", OperationID: "operation", ClaimToken: "claim", Fence: 1, Phase: "inbox"}, request); wiki.ErrorCode(err) != "summary_source_changed" || calls != 0 {
		t.Fatalf("forged projected checksum error=%v calls=%d", err, calls)
	}
}

func TestSummaryRunnerRejectsOversizedProjectedTextWithoutTruncation(t *testing.T) {
	source := "prefix data:image/webp;base64," + strings.Repeat("A", 256<<10) + " transcribed text " + strings.Repeat("長い文章", 80)
	projected := wiki.ProjectModelText(source)
	calls := 0
	runner := &SummaryRunner{MaxInputBytes: len(projected) - 1, Provider: managedProviderFunc(func(context.Context, string, []Message, []Tool) (ProviderResponse, error) {
		calls++
		return ProviderResponse{}, nil
	})}
	request := wiki.SummaryRequest{FileID: "source", SourceChecksum: summaryChecksum(source), SourceRevision: 3, Content: source, Model: "scaledown/summarize", PromptVersion: "wiki-summary-v1"}
	if _, err := runner.Summarize(context.Background(), wiki.Actor{ProjectID: "prj_a", APIKeyID: "key_a", WorkspaceID: "workspace", OperationID: "operation", ClaimToken: "claim", Fence: 1, Phase: "inbox"}, request); wiki.ErrorCode(err) != "summary_input_too_large" || calls != 0 {
		t.Fatalf("oversized transcription error=%v calls=%d", err, calls)
	}
	if !strings.HasSuffix(projected, strings.Repeat("長い文章", 80)) || !strings.HasPrefix(projected, "prefix [image omitted: visual content was not analyzed] transcribed text ") {
		t.Fatal("transcribed text was truncated during projection")
	}
}
