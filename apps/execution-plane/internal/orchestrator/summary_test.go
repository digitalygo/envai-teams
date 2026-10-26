package orchestrator

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/wiki"
)

func TestSummaryRunnerSendsCompleteSourceWithoutToolsOrSamplingAndMetersFileScopedPurpose(t *testing.T) {
	var raw []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"request","model":"scaledown/summarize","choices":[{"message":{"role":"assistant","content":"  Authoritative catalog description.  "}}],"usage":{"prompt_tokens":7,"completion_tokens":5,"cost":0.000001}}`)
	}))
	defer server.Close()
	client := NewOpenRouterClient("fixture-not-a-credential", server.URL)
	recorder := &captureUsageRecorder{}
	client.SetUsageRecorder(recorder, "account")
	runner := &SummaryRunner{Provider: client, MaxInputBytes: 4096}
	content := strings.Repeat("complete source line\n", 32) + "last source line"
	result, err := runner.Summarize(context.Background(), wiki.Actor{ProjectID: "prj_a", APIKeyID: "key_a", WorkspaceID: "wsp_a", OperationID: "wop_a", ClaimToken: "claim", Fence: 4, Phase: "inbox"}, wiki.SummaryRequest{FileID: "wsrc_a", SourceChecksum: summaryChecksum(content), SourceRevision: 1, Content: content, Model: "scaledown/summarize", PromptVersion: "wiki-summary-v1"})
	if err != nil || result.Description != "  Authoritative catalog description.  " || result.InvocationID == "" {
		t.Fatal(result, err)
	}
	var body map[string]any
	if err = json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	if body["model"] != "scaledown/summarize" {
		t.Fatal(body["model"])
	}
	for _, forbidden := range []string{"tools", "response_format", "temperature", "top_p", "top_k", "max_tokens", "stream"} {
		if _, ok := body[forbidden]; ok {
			t.Fatalf("summary request carried %q: %s", forbidden, raw)
		}
	}
	provider := body["provider"].(map[string]any)
	if only := provider["only"].([]any); len(only) != 1 || only[0] != "scaledown" || provider["allow_fallbacks"] != false {
		t.Fatalf("summary provider policy = %v", provider)
	}
	messages := body["messages"].([]any)
	if len(messages) != 2 || messages[0].(map[string]any)["role"] != "system" || messages[1].(map[string]any)["content"] != content {
		t.Fatalf("summary messages = %v", messages)
	}
	system := messages[0].(map[string]any)["content"].(string)
	if !strings.Contains(system, "essential qualifications") || !strings.Contains(system, "natural paragraph breaks") || strings.Contains(system, "characters") || strings.Contains(system, "word limit") || strings.Contains(system, "one paragraph") {
		t.Fatalf("summary prompt does not require complete natural plain text: %q", system)
	}
	scope := recorder.intent.Scope
	if scope.Purpose != "wiki_summary" || scope.FileID != "wsrc_a" || scope.OriginID != "wop_a" || scope.LogicalRequestID == "" || scope.ClaimToken != "claim" || scope.ClaimFence != 4 {
		t.Fatalf("summary usage scope = %+v", scope)
	}
}

func TestSummaryRunnerFailsClosedOnBoundsModelAndInvalidOutput(t *testing.T) {
	actor := wiki.Actor{ProjectID: "prj_a", APIKeyID: "key_a", WorkspaceID: "wsp_a", OperationID: "wop_a", ClaimToken: "claim", Fence: 1, Phase: "inbox"}
	valid := wiki.SummaryRequest{FileID: "wsrc_a", SourceChecksum: summaryChecksum("complete source"), SourceRevision: 1, Content: "complete source", Model: "scaledown/summarize", PromptVersion: "wiki-summary-v1"}
	for _, tc := range []struct {
		name   string
		runner *SummaryRunner
		req    wiki.SummaryRequest
		code   string
	}{
		{name: "missing provider", runner: &SummaryRunner{MaxInputBytes: 100}, req: valid, code: "summary_provider_unavailable"},
		{name: "missing model", runner: &SummaryRunner{Provider: managedProviderFunc(func(context.Context, string, []Message, []Tool) (ProviderResponse, error) {
			t.Fatal("provider called")
			return ProviderResponse{}, nil
		}), MaxInputBytes: 100}, req: wiki.SummaryRequest{FileID: "wsrc_a", Content: "source", Model: " "}, code: "summary_model_unavailable"},
		{name: "unapproved model", runner: &SummaryRunner{Provider: managedProviderFunc(func(context.Context, string, []Message, []Tool) (ProviderResponse, error) {
			t.Fatal("provider called")
			return ProviderResponse{}, nil
		}), MaxInputBytes: 100}, req: wiki.SummaryRequest{FileID: "wsrc_a", SourceChecksum: summaryChecksum("source"), SourceRevision: 1, Content: "source", Model: "scaledown/extract", PromptVersion: "wiki-summary-v1"}, code: "summary_model_unavailable"},
		{name: "missing prompt version", runner: &SummaryRunner{Provider: managedProviderFunc(func(context.Context, string, []Message, []Tool) (ProviderResponse, error) {
			t.Fatal("provider called")
			return ProviderResponse{}, nil
		}), MaxInputBytes: 100}, req: wiki.SummaryRequest{FileID: "wsrc_a", SourceChecksum: summaryChecksum("source"), SourceRevision: 1, Content: "source", Model: "scaledown/summarize"}, code: "summary_prompt_unavailable"},
		{name: "source checksum mismatch", runner: &SummaryRunner{Provider: managedProviderFunc(func(context.Context, string, []Message, []Tool) (ProviderResponse, error) {
			t.Fatal("provider called")
			return ProviderResponse{}, nil
		}), MaxInputBytes: 100}, req: wiki.SummaryRequest{FileID: "wsrc_a", SourceChecksum: summaryChecksum("other source"), SourceRevision: 1, Content: "source", Model: "scaledown/summarize", PromptVersion: "wiki-summary-v1"}, code: "summary_source_changed"},
		{name: "invalid source revision", runner: &SummaryRunner{Provider: managedProviderFunc(func(context.Context, string, []Message, []Tool) (ProviderResponse, error) {
			t.Fatal("provider called")
			return ProviderResponse{}, nil
		}), MaxInputBytes: 100}, req: wiki.SummaryRequest{FileID: "wsrc_a", SourceChecksum: summaryChecksum("source"), Content: "source", Model: "scaledown/summarize", PromptVersion: "wiki-summary-v1"}, code: "summary_source_changed"},
		{name: "missing file", runner: &SummaryRunner{Provider: managedProviderFunc(func(context.Context, string, []Message, []Tool) (ProviderResponse, error) {
			t.Fatal("provider called")
			return ProviderResponse{}, nil
		}), MaxInputBytes: 100}, req: wiki.SummaryRequest{Content: "source", Model: "scaledown/summarize", PromptVersion: "wiki-summary-v1"}, code: "summary_source_unavailable"},
		{name: "empty input", runner: &SummaryRunner{Provider: managedProviderFunc(func(context.Context, string, []Message, []Tool) (ProviderResponse, error) {
			t.Fatal("provider called")
			return ProviderResponse{}, nil
		}), MaxInputBytes: 100}, req: wiki.SummaryRequest{FileID: "wsrc_a", Content: "  \n", Model: "scaledown/summarize", PromptVersion: "wiki-summary-v1"}, code: "summary_input_empty"},
		{name: "missing input bound", runner: &SummaryRunner{Provider: managedProviderFunc(func(context.Context, string, []Message, []Tool) (ProviderResponse, error) {
			t.Fatal("provider called")
			return ProviderResponse{}, nil
		}), MaxInputBytes: 0}, req: valid, code: "summary_configuration_invalid"},
		{name: "oversized input", runner: &SummaryRunner{Provider: managedProviderFunc(func(context.Context, string, []Message, []Tool) (ProviderResponse, error) {
			t.Fatal("provider called")
			return ProviderResponse{}, nil
		}), MaxInputBytes: 4}, req: valid, code: "summary_input_too_large"},
		{name: "short checksum", runner: &SummaryRunner{Provider: managedProviderFunc(func(context.Context, string, []Message, []Tool) (ProviderResponse, error) {
			t.Fatal("provider called")
			return ProviderResponse{}, nil
		}), MaxInputBytes: 100}, req: wiki.SummaryRequest{FileID: "wsrc_a", SourceChecksum: "abcdef", SourceRevision: 1, Content: "source", Model: "scaledown/summarize", PromptVersion: "wiki-summary-v1"}, code: "summary_source_changed"},
		{name: "uppercase checksum", runner: &SummaryRunner{Provider: managedProviderFunc(func(context.Context, string, []Message, []Tool) (ProviderResponse, error) {
			t.Fatal("provider called")
			return ProviderResponse{}, nil
		}), MaxInputBytes: 100}, req: wiki.SummaryRequest{FileID: "wsrc_a", SourceChecksum: strings.ToUpper(summaryChecksum("source")), SourceRevision: 1, Content: "source", Model: "scaledown/summarize", PromptVersion: "wiki-summary-v1"}, code: "summary_source_changed"},
		{name: "non-hex checksum", runner: &SummaryRunner{Provider: managedProviderFunc(func(context.Context, string, []Message, []Tool) (ProviderResponse, error) {
			t.Fatal("provider called")
			return ProviderResponse{}, nil
		}), MaxInputBytes: 100}, req: wiki.SummaryRequest{FileID: "wsrc_a", SourceChecksum: strings.Repeat("g", 64), SourceRevision: 1, Content: "source", Model: "scaledown/summarize", PromptVersion: "wiki-summary-v1"}, code: "summary_source_changed"},
		{name: "empty output", runner: summaryRunnerForResponse(ProviderResponse{Message: AssistantMessage{Content: "   "}, InvocationID: "ainv_a"}), req: valid, code: "summary_output_invalid"},
		{name: "NUL output", runner: summaryRunnerForResponse(ProviderResponse{Message: AssistantMessage{Content: "description\x00hidden"}, InvocationID: "ainv_a"}), req: valid, code: "summary_output_invalid"},
		{name: "invalid UTF-8 output", runner: summaryRunnerForResponse(ProviderResponse{Message: AssistantMessage{Content: string([]byte{0xff})}, InvocationID: "ainv_a"}), req: valid, code: "summary_output_invalid"},
		{name: "tool call output", runner: summaryRunnerForResponse(ProviderResponse{Message: AssistantMessage{Content: "description", ToolCalls: []ToolCall{{ID: "tc", Name: "x"}}}, InvocationID: "ainv_a"}), req: valid, code: "summary_output_invalid"},
		{name: "missing invocation", runner: summaryRunnerForResponse(ProviderResponse{Message: AssistantMessage{Content: "description"}}), req: valid, code: "summary_invocation_missing"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := tc.runner.Summarize(context.Background(), actor, tc.req)
			if err == nil || wiki.ErrorCode(err) != tc.code {
				t.Fatalf("error=%v code=%s want=%s", err, wiki.ErrorCode(err), tc.code)
			}
		})
	}
}

func TestSummaryRunnerPreservesLongMultilineDescriptionVerbatim(t *testing.T) {
	description := " \t" + strings.Repeat("界", 12001) + "\n\n" + strings.Repeat("é", 12001) + " \n"
	runner := summaryRunnerForResponse(ProviderResponse{Message: AssistantMessage{Content: description}, InvocationID: "ainv_long"})
	source := "complete source"
	result, err := runner.Summarize(context.Background(), wiki.Actor{ProjectID: "prj_a", APIKeyID: "key_a", WorkspaceID: "wsp_a", OperationID: "wop_a", ClaimToken: "claim", Fence: 1, Phase: "inbox"}, wiki.SummaryRequest{FileID: "wsrc_a", SourceChecksum: summaryChecksum(source), SourceRevision: 1, Content: source, Model: "scaledown/summarize", PromptVersion: "wiki-summary-v2"})
	if err != nil || result.Description != description {
		t.Fatalf("description was changed: runes=%d error=%v", len([]rune(result.Description)), err)
	}
}

func summaryRunnerForResponse(response ProviderResponse) *SummaryRunner {
	if response.Model == "" {
		response.Model = "scaledown/summarize"
	}

	return &SummaryRunner{Provider: managedProviderFunc(func(context.Context, string, []Message, []Tool) (ProviderResponse, error) {
		return response, nil
	}), MaxInputBytes: 100}
}

func summaryChecksum(content string) string {
	digest := sha256.Sum256([]byte(content))

	return hex.EncodeToString(digest[:])
}

func TestSummaryRunnerDistinguishesDefiniteAndUnknownProviderFailures(t *testing.T) {
	actor := wiki.Actor{ProjectID: "prj_a", APIKeyID: "key_a", WorkspaceID: "wsp_a", OperationID: "wop_a", ClaimToken: "claim", Fence: 1, Phase: "inbox"}
	request := wiki.SummaryRequest{FileID: "wsrc_a", SourceChecksum: summaryChecksum("source"), SourceRevision: 1, Content: "source", Model: "scaledown/summarize", PromptVersion: "wiki-summary-v1"}
	for _, tc := range []struct {
		name        string
		err         error
		code        string
		unknown     bool
		contextLost bool
	}{
		{name: "client error", err: &ProviderError{StatusCode: http.StatusBadRequest}, code: "summary_provider_failed"},
		{name: "rate limited", err: &ProviderError{StatusCode: http.StatusTooManyRequests}, code: "summary_provider_failed"},
		{name: "server error", err: &ProviderError{StatusCode: http.StatusServiceUnavailable}, unknown: true},
		{name: "transport", err: errors.New("connection reset"), unknown: true},
		{name: "unmetered", err: usage.ErrUntracked, code: "summary_not_metered"},
		{name: "canceled", err: context.Canceled, contextLost: true},
		{name: "deadline exceeded", err: context.DeadlineExceeded, contextLost: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			runner := &SummaryRunner{Provider: managedProviderFunc(func(context.Context, string, []Message, []Tool) (ProviderResponse, error) {
				calls++
				return ProviderResponse{}, tc.err
			}), MaxInputBytes: 100}
			_, err := runner.Summarize(context.Background(), actor, request)
			if calls != 1 {
				t.Fatalf("summary provider calls = %d, want 1", calls)
			}
			if tc.contextLost {
				if !errors.Is(err, tc.err) || errors.Is(err, wiki.ErrSummaryOutcomeUnknown) {
					t.Fatalf("error=%v is not the original context error", err)
				}
				return
			}
			if tc.unknown {
				if !errors.Is(err, wiki.ErrSummaryOutcomeUnknown) {
					t.Fatalf("error=%v is not outcome unknown", err)
				}
				return
			}
			if err == nil || wiki.ErrorCode(err) != tc.code {
				t.Fatalf("error=%v code=%s want=%s", err, wiki.ErrorCode(err), tc.code)
			}
		})
	}
}

func TestSummaryRunnerHonorsCancellationWithoutCallingProviderTwice(t *testing.T) {
	var calls atomic.Int32
	runner := &SummaryRunner{Provider: managedProviderFunc(func(ctx context.Context, _ string, _ []Message, _ []Tool) (ProviderResponse, error) {
		calls.Add(1)
		<-ctx.Done()
		return ProviderResponse{}, ctx.Err()
	}), MaxInputBytes: 100}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := runner.Summarize(ctx, wiki.Actor{ProjectID: "prj_a", APIKeyID: "key_a", WorkspaceID: "w", OperationID: "o", ClaimToken: "c", Fence: 1, Phase: "inbox"}, wiki.SummaryRequest{FileID: "f", SourceChecksum: summaryChecksum("source"), SourceRevision: 1, Content: "source", Model: "scaledown/summarize", PromptVersion: "wiki-summary-v1"})
	if !errors.Is(err, context.Canceled) || calls.Load() != 0 {
		t.Fatalf("error=%v calls=%d", err, calls.Load())
	}
}

func TestOrdinaryChatPolicyDoesNotDependOnModelString(t *testing.T) {
	for _, model := range []string{"scaledown/summarize", "openai/gpt-6-luna-decisions"} {
		policy := buildWireChatRequest(model, nil, nil, false).Provider
		if len(policy.Only) != 37 || policy.AllowFallbacks == nil || !*policy.AllowFallbacks {
			t.Fatalf("ordinary policy changed for %s = %+v", model, policy)
		}
	}
}

func TestSummaryRunnerRejectsProviderModelMismatchAfterMetering(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"request","model":"scaledown/summarize-preview","choices":[{"message":{"role":"assistant","content":"Description"}}],"usage":{"prompt_tokens":7,"completion_tokens":5,"cost":0.000001}}`)
	}))
	defer server.Close()
	client := NewOpenRouterClient("fixture-not-a-credential", server.URL)
	recorder := &captureUsageRecorder{}
	client.SetUsageRecorder(recorder, "account")
	runner := &SummaryRunner{Provider: client, MaxInputBytes: 100}
	request := wiki.SummaryRequest{FileID: "wsrc_a", SourceChecksum: summaryChecksum("source"), SourceRevision: 1, Content: "source", Model: "scaledown/summarize", PromptVersion: "wiki-summary-v1"}
	_, err := runner.Summarize(context.Background(), wiki.Actor{ProjectID: "prj_a", APIKeyID: "key_a", WorkspaceID: "wsp_a", OperationID: "wop_a", ClaimToken: "claim", Fence: 1, Phase: "inbox"}, request)
	if wiki.ErrorCode(err) != "summary_model_mismatch" || recorder.calls != 1 || recorder.observed.Status != "completed" {
		t.Fatalf("error=%v recorder=%+v", err, recorder)
	}
}

func TestManagedNewCategoryUsesPreparedSummaryDescriptionVerbatim(t *testing.T) {
	var createArguments map[string]any
	domain := ordinaryWikiDomain(func(_ context.Context, _ wiki.Actor, action string, args, output any) error {
		if action == "create_category_with_raw" {
			createArguments, _ = args.(map[string]any)
		}
		if output == nil {
			return nil
		}
		encoded, _ := json.Marshal(map[string]any{"status": "succeeded", "file_id": "file", "category_id": "cat", "entry_id": "entry"})
		return json.Unmarshal(encoded, output)
	})
	root, child := 0, 0
	provider := managedProviderFunc(func(ctx context.Context, _ string, _ []Message, _ []Tool) (ProviderResponse, error) {
		scope, _ := usage.FromContext(ctx)
		if scope.Purpose == "orchestrator" {
			root++
			if root == 1 {
				return ProviderResponse{Message: AssistantMessage{ToolCalls: []ToolCall{{ID: "d", Name: "delegate_task", Arguments: `{"file_id":"file"}`}}}}, nil
			}
			return ProviderResponse{Message: AssistantMessage{Content: "done"}}, nil
		}
		child++
		if child == 1 {
			return ProviderResponse{Message: AssistantMessage{ToolCalls: []ToolCall{{ID: "c", Name: "wiki_create_category_with_raw", Arguments: `{"file_id":"file","name":"Topic","description":"Topic description","entry_description":"rewritten by model"}`}}}}, nil
		}
		if child == 2 {
			return ProviderResponse{Message: AssistantMessage{ToolCalls: []ToolCall{{ID: "f", Name: "wiki_confirm_inbox_file", Arguments: `{"path":"inbox/file.md"}`}}}}, nil
		}
		return ProviderResponse{Message: AssistantMessage{Content: "indexed"}}, nil
	})
	runner := &ManagedRunner{Provider: provider, Wiki: &wiki.Service{Domain: domain}, SupervisorModel: "supervisor-model", SubagentModel: "subagent-model"}
	preparedDescription := " \t" + strings.Repeat("界", 12001) + "\n\n" + strings.Repeat("é", 12001) + " \n"
	file := wiki.AssignedFile{ID: "file", Path: "inbox/file.md", ClassificationStatus: "new_category", SummaryDescription: preparedDescription}
	if err := runner.RunFile(context.Background(), managedActor(), file); err != nil {
		t.Fatal(err)
	}
	if createArguments["entry_description"] != preparedDescription {
		t.Fatalf("create entry_description = %v", createArguments["entry_description"])
	}
	file.SummaryDescription = ""
	if err := runner.RunFile(context.Background(), managedActor(), file); err == nil || !strings.Contains(err.Error(), "prepared summary description") {
		t.Fatal("managed inbox accepted a new category without a prepared summary", err)
	}
}
