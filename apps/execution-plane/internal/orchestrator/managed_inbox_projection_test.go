package orchestrator

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestManagedInboxSharesOriginalBindingAndProjectedSourceAcrossRetries(t *testing.T) {
	image := "data:image/jpeg;base64," + strings.Repeat("A", 256<<10)
	source := "Prefix sentinel. ![map alt](" + image + ") Caption: résumé.\n\nFinal transcription sentinel."
	projected := "Prefix sentinel. ![map alt]([image omitted: visual content was not analyzed]) Caption: résumé.\n\nFinal transcription sentinel."
	runner, actor, file, domain, filesystem := managedInboxBoundFixture(source)
	file.SummaryDescription = " \tPrepared summary remains exact.\n"
	runner.RetryPolicy = ManagedRetryPolicy{Attempts: 2, Duration: time.Minute}
	models := runner.InboxProposerModels
	var mu sync.Mutex
	leaderCalls := 0
	proposerCalls := map[string]int{}
	runner.Provider = managedProviderFunc(func(_ context.Context, model string, messages []Message, tools []Tool) (ProviderResponse, error) {
		if len(messages) < 3 || messages[2].Role != "user" || messages[2].Content != projected || strings.Contains(messages[2].Content, "data:image/") {
			t.Errorf("model %q did not receive the shared projected source: %+v", model, messages)
		}
		metadata := managedInboxMetadata{}
		if err := json.Unmarshal([]byte(messages[1].Content), &metadata); err != nil {
			t.Errorf("invalid model metadata: %v", err)
		}
		if metadata.FileID != file.ID || metadata.SourceRevision != file.Revision || metadata.SourceChecksum != summaryChecksum(source) || metadata.SourceChecksum != file.SourceChecksum {
			t.Errorf("source binding changed: %+v file=%+v", metadata, file)
		}
		if strings.Contains(messages[1].Content, "summary_description") || strings.Contains(messages[1].Content, file.SummaryDescription) {
			t.Error("private prepared summary reached model metadata")
		}
		if model == runner.SupervisorModel {
			if !strings.Contains(messages[0].Content, "visual contents were not analyzed") || !strings.Contains(messages[0].Content, "bind the original complete document") {
				t.Error("leader prompt omitted the projection or source-binding disclosure")
			}
			mu.Lock()
			leaderCalls++
			callNumber := leaderCalls
			mu.Unlock()
			if callNumber == 1 {
				return ProviderResponse{Model: model, Message: AssistantMessage{ToolCalls: []ToolCall{{ID: "first", Name: "delegate_task", Arguments: `{"file_id":"file"}`}}}}, nil
			}
			if callNumber == 2 {
				return ProviderResponse{Model: model, Message: AssistantMessage{ToolCalls: []ToolCall{{ID: "retry", Name: "delegate_task", Arguments: `{"file_id":"file","slots":[2]}`}}}}, nil
			}
			return ProviderResponse{Model: model, Message: AssistantMessage{ToolCalls: []ToolCall{{ID: "create", Name: "new_category", Arguments: `{"name":"Broad topic","description":"Reusable category."}`}}}}, nil
		}

		mu.Lock()
		proposerCalls[model]++
		attempt := proposerCalls[model]
		mu.Unlock()
		if len(tools) != 0 || !strings.Contains(messages[0].Content, "visual contents were not analyzed") || !strings.Contains(messages[0].Content, "bind the original complete document") {
			t.Errorf("proposer %q received tools or an undisclosed prompt", model)
		}
		if model == models[1] && attempt == 1 {
			return ProviderResponse{}, &ProviderError{StatusCode: 400, Body: "synthetic definite failure"}
		}
		proposal := strings.TrimPrefix(model, "proposer-")
		return ProviderResponse{Model: model, Message: AssistantMessage{Content: fmt.Sprintf(`{"name":"Topic %s","description":"Description %s."}`, proposal, proposal)}}, nil
	})
	if err := runner.RunFile(context.Background(), actor, file); err != nil {
		t.Fatal(err)
	}
	if leaderCalls != 3 || proposerCalls[models[0]] != 1 || proposerCalls[models[1]] != 2 || proposerCalls[models[2]] != 1 {
		t.Fatalf("leader calls=%d proposer calls=%v", leaderCalls, proposerCalls)
	}
	if filesystem.document.Content != source || filesystem.document.Checksum != file.SourceChecksum || domain.createArguments["entry_description"] != file.SummaryDescription || domain.createCalls != 1 {
		t.Fatalf("canonical source or prepared summary changed: document=%+v create=%+v", filesystem.document, domain.createArguments)
	}
	if strings.Contains(domain.createArguments["entry_description"].(string), "[image omitted:") {
		t.Fatal("prepared summary was projected before category mutation")
	}
}
