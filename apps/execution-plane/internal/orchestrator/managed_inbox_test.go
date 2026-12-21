package orchestrator

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/fakesystem"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/wiki"
)

type managedInboxTestFilesystem struct {
	wiki.ManagedFS
	document  fakesystem.Document
	readError error
	reads     int
}

type managedInboxUsageRecorder struct {
	intent      usage.Intent
	observation usage.Observation
}

func (recorder *managedInboxUsageRecorder) Begin(_ context.Context, intent usage.Intent) error {
	recorder.intent = intent
	return nil
}

func (recorder *managedInboxUsageRecorder) Finish(_ context.Context, _ usage.Intent, observation usage.Observation) error {
	recorder.observation = observation
	return nil
}

func (fs *managedInboxTestFilesystem) ReadAll(_ context.Context, handle string) (fakesystem.Document, error) {
	fs.reads++
	if fs.readError != nil {
		return fakesystem.Document{}, fs.readError
	}
	if handle != fs.document.Handle {
		return fakesystem.Document{}, errors.New("unexpected source handle")
	}
	return fs.document, nil
}

type managedInboxAttemptQueue struct {
	retryQueue
	startErr  error
	finishErr error
}

func (queue *managedInboxAttemptQueue) StartFileAttempt(ctx context.Context, actor wiki.Actor, file wiki.AssignedFile, model string, duration time.Duration) (wiki.Actor, error) {
	if queue.startErr != nil {
		return wiki.Actor{}, queue.startErr
	}
	return queue.retryQueue.StartFileAttempt(ctx, actor, file, model, duration)
}

func (queue *managedInboxAttemptQueue) FinishFileAttempt(ctx context.Context, actor wiki.Actor, code string) error {
	if queue.finishErr != nil {
		return queue.finishErr
	}
	return queue.retryQueue.FinishFileAttempt(ctx, actor, code)
}

type managedInboxTestDomain struct {
	mu                  sync.Mutex
	file                wiki.AssignedFile
	document            fakesystem.Document
	sourceError         error
	createError         error
	applyBeforeError    bool
	sourceReads         int
	confirmations       int
	createCalls         int
	created             bool
	createArguments     map[string]any
	createActor         wiki.Actor
	lastSourceReadActor wiki.Actor
}

func (domain *managedInboxTestDomain) Call(_ context.Context, actor wiki.Actor, action string, args, output any) error {
	domain.mu.Lock()
	defer domain.mu.Unlock()
	if actor.Role() != "inbox" {
		return errors.New("untrusted actor")
	}
	switch action {
	case "resolve_source":
		domain.sourceReads++
		domain.lastSourceReadActor = actor
		if domain.sourceError != nil {
			return domain.sourceError
		}
		*output.(*wiki.Source) = wiki.Source{
			ID:             domain.file.ID,
			Path:           domain.file.Path,
			Handle:         domain.document.Handle,
			Revision:       domain.document.Revision,
			Checksum:       domain.document.Checksum,
			SourceRevision: domain.file.Revision,
			Lifecycle:      "inbox",
		}
		return nil
	case "confirm_inbox_file":
		domain.confirmations++
		if !domain.created {
			return &wiki.DomainError{Code: "raw_reference_missing", Message: "reference is not applied"}
		}
		*outcomePointer(output) = wiki.Outcome{Status: "succeeded", FileID: domain.file.ID}
		return nil
	case "create_category_with_raw":
		domain.createCalls++
		domain.createArguments = cloneManagedArguments(args.(map[string]any))
		domain.createActor = actor
		if domain.applyBeforeError {
			domain.created = true
		}
		if domain.createError != nil {
			return domain.createError
		}
		domain.created = true
		*output.(*any) = map[string]any{"status": "succeeded", "file_id": domain.file.ID, "category_id": "category", "entry_id": "entry"}
		return nil
	default:
		return fmt.Errorf("unexpected wiki action: %s", action)
	}
}

func outcomePointer(output any) *wiki.Outcome {
	return output.(*wiki.Outcome)
}

func cloneManagedArguments(arguments map[string]any) map[string]any {
	cloned := make(map[string]any, len(arguments))
	for key, value := range arguments {
		cloned[key] = value
	}
	return cloned
}

func managedInboxBoundFixture(source string) (*ManagedRunner, wiki.Actor, wiki.AssignedFile, *managedInboxTestDomain, *managedInboxTestFilesystem) {
	file := managedInboxFile()
	file.Revision = 7
	file.SourceChecksum = summaryChecksum(source)
	document := fakesystem.Document{Handle: "document-handle", Revision: 11, Content: source, Checksum: file.SourceChecksum}
	domain := &managedInboxTestDomain{file: file, document: document}
	filesystem := &managedInboxTestFilesystem{document: document}
	service := &wiki.Service{Domain: domain, Filesystem: func(wiki.Actor) (wiki.ManagedFS, error) { return filesystem, nil }}
	runner := &ManagedRunner{
		Provider:            nil,
		Wiki:                service,
		SupervisorModel:     "leader-model",
		SubagentModel:       "inherited-model",
		InboxProposerModels: [3]string{"proposer-one", "proposer-two", "proposer-three"},
		RetryPolicy:         ManagedRetryPolicy{Duration: time.Minute},
	}
	return runner, managedActor(), file, domain, filesystem
}

func TestManagedInboxUsesBoundSourceForLeaderAndThreeConcurrentOrderedProposals(t *testing.T) {
	source := " \t\n" + strings.Repeat("  Καλημέρα 世界🙂\t\n", 8000) + "\n  trailing whitespace \t\n"
	runner, actor, file, domain, filesystem := managedInboxBoundFixture(source)
	models := runner.InboxProposerModels
	started := make(chan string, 3)
	completed := make(chan string, 3)
	releases := map[string]chan struct{}{}
	for _, model := range models {
		releases[model] = make(chan struct{})
	}
	var mu sync.Mutex
	leaderCalls := 0
	proposerCalls := map[string]int{}
	proposerAgentIDs := map[string]string{}
	servedModelsByAgent := map[string][]string{}
	var secondLeaderToolResult string
	queue := &retryQueue{}
	runner.Queue = queue
	runner.Provider = managedProviderFunc(func(ctx context.Context, model string, messages []Message, tools []Tool) (ProviderResponse, error) {
		scope, ok := usage.FromContext(ctx)
		if !ok || scope.OriginType != "wiki_operation" || scope.OriginID != "operation" || scope.Phase != "inbox" || scope.FileID != file.ID || scope.FileAttemptID == "" || scope.AttemptFence != 1 || scope.ClaimToken != actor.ClaimToken || scope.ClaimFence != actor.Fence {
			t.Errorf("usage attribution = %+v, ok=%v", scope, ok)
		}
		metadata := managedInboxMetadata{}
		if len(messages) > 1 {
			if err := json.Unmarshal([]byte(messages[1].Content), &metadata); err != nil {
				t.Errorf("fixed metadata is invalid: %v", err)
			}
		}
		if metadata.FileID != file.ID || metadata.SourceRevision != file.Revision || metadata.SourceChecksum != file.SourceChecksum {
			t.Errorf("fixed metadata changed: %+v", metadata)
		}
		metadataFields := map[string]json.RawMessage{}
		if len(messages) > 1 {
			if err := json.Unmarshal([]byte(messages[1].Content), &metadataFields); err != nil {
				t.Errorf("fixed metadata fields are invalid: %v", err)
			}
		}
		if _, exposed := metadataFields["summary_description"]; exposed {
			t.Error("prepared summary was exposed in model metadata")
		}
		servedModel := "served/" + model + "/versioned"
		mu.Lock()
		servedModelsByAgent[scope.AgentID] = append(servedModelsByAgent[scope.AgentID], servedModel)
		mu.Unlock()
		if scope.Purpose == "orchestrator" {
			mu.Lock()
			leaderCalls++
			callNumber := leaderCalls
			mu.Unlock()
			wantToolCount := 2
			if callNumber == 1 {
				wantToolCount = 1
			}
			if model != runner.SupervisorModel || scope.AgentID != managedInboxLeaderAgentID || len(tools) != wantToolCount || len(messages) < 3 || messages[2].Role != "user" || messages[2].Content != source {
				t.Errorf("leader request did not retain fixed model, tools, or full source: model=%q scope=%+v messages=%+v tools=%+v", model, scope, messages, tools)
			}
			if callNumber == 1 {
				if tools[0].Name != "delegate_task" {
					t.Errorf("initial leader tools = %+v", tools)
				}
				properties := tools[0].Parameters["properties"].(map[string]any)
				if properties["file_id"].(map[string]any)["const"] != file.ID || tools[0].Parameters["additionalProperties"] != false {
					t.Errorf("leader tool is not fixed and closed: %+v", tools[0])
				}
				return ProviderResponse{Model: servedModel, Message: AssistantMessage{ToolCalls: []ToolCall{{ID: "delegate", Name: "delegate_task", Arguments: `{"file_id":"file"}`}}}}, nil
			}
			if messages[len(messages)-1].Role != "tool" {
				t.Errorf("missing ordered proposal result: %+v", messages)
			} else {
				secondLeaderToolResult = messages[len(messages)-1].Content
			}
			return ProviderResponse{Model: servedModel, Message: AssistantMessage{ToolCalls: []ToolCall{{ID: "create", Name: "new_category", Arguments: `{"name":"Coherent topic","description":"A broad reusable subject including related procedures and records."}`}}}}, nil
		}

		mu.Lock()
		proposerCalls[model]++
		proposerAgentIDs[model] = scope.AgentID
		mu.Unlock()
		if scope.Purpose != managedInboxProposerPurpose || len(tools) != 0 || len(messages) != 3 || messages[2].Role != "user" || messages[2].Content != source {
			t.Errorf("proposer request changed source or exposed tools: model=%q scope=%+v messages=%+v tools=%+v", model, scope, messages, tools)
		}
		started <- model
		select {
		case <-ctx.Done():
			return ProviderResponse{}, ctx.Err()
		case <-releases[model]:
		}
		completed <- model
		proposalNumber := map[string]int{"proposer-one": 1, "proposer-two": 2, "proposer-three": 3}[model]
		return ProviderResponse{Model: servedModel, Message: AssistantMessage{Content: fmt.Sprintf(`{"name":"proposal-%d","description":"description-%d"}`, proposalNumber, proposalNumber)}}, nil
	})

	done := make(chan error, 1)
	go func() { done <- runner.RunFile(context.Background(), actor, file) }()
	for range 3 {
		select {
		case <-started:
		case <-time.After(2 * time.Second):
			for _, release := range releases {
				close(release)
			}
			t.Fatal("all three proposer calls did not start concurrently")
		}
	}
	for _, model := range []string{"proposer-three", "proposer-one", "proposer-two"} {
		close(releases[model])
		select {
		case <-completed:
		case <-time.After(2 * time.Second):
			t.Fatal("proposer did not complete after release", model)
		}
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if leaderCalls != 2 || proposerCalls["proposer-one"] != 1 || proposerCalls["proposer-two"] != 1 || proposerCalls["proposer-three"] != 1 {
		t.Fatalf("leader/proposer calls = %d / %v", leaderCalls, proposerCalls)
	}
	seenAgentIDs := map[string]bool{}
	for slot, model := range models {
		wantAgentID := fmt.Sprintf("managed_inbox_proposer_%d", slot+1)
		if proposerAgentIDs[model] != wantAgentID || seenAgentIDs[proposerAgentIDs[model]] {
			t.Fatalf("agent id for %s = %q", model, proposerAgentIDs[model])
		}
		seenAgentIDs[wantAgentID] = true
		if got := servedModelsByAgent[wantAgentID]; len(got) != 1 || got[0] != "served/"+model+"/versioned" {
			t.Fatalf("served model for %s = %v", wantAgentID, got)
		}
	}
	if got := servedModelsByAgent[managedInboxLeaderAgentID]; len(got) != 2 || got[0] != "served/"+runner.SupervisorModel+"/versioned" || got[1] != got[0] {
		t.Fatalf("leader served models = %v", got)
	}
	var ordered struct {
		Proposals []managedInboxProposalSlot `json:"proposals"`
	}
	if err := json.Unmarshal([]byte(secondLeaderToolResult), &ordered); err != nil {
		t.Fatal(err)
	}
	if len(ordered.Proposals) != 3 || ordered.Proposals[0].Name != "proposal-1" || ordered.Proposals[1].Name != "proposal-2" || ordered.Proposals[2].Name != "proposal-3" {
		t.Fatalf("proposal result order changed: %+v", ordered)
	}
	if filesystem.reads != 1 || domain.sourceReads != 2 || len(queue.starts) != 1 || len(queue.finishes) != 1 || queue.starts[0] != runner.SupervisorModel || domain.lastSourceReadActor.AttemptID != "attempt-1" || domain.createActor.AttemptID != "attempt-1" {
		t.Fatalf("source reads or file attempt lifecycle = reads:%d resolves:%d source_actor:%+v create_actor:%+v queue:%+v", filesystem.reads, domain.sourceReads, domain.lastSourceReadActor, domain.createActor, queue)
	}
	if domain.createCalls != 1 || domain.createArguments["file_id"] != file.ID || domain.createArguments["entry_description"] != file.SummaryDescription {
		t.Fatalf("category creation authority = %+v", domain.createArguments)
	}
}

func TestManagedInboxLeaderPromptRequiresBroadMacroTopicSelection(t *testing.T) {
	for _, instruction := range []string{"broad, coherent macro-topic name and description", "document-specific label", "blindly concatenate proposal text"} {
		if !strings.Contains(managedInboxLeaderPrompt, instruction) {
			t.Errorf("leader prompt is missing %q", instruction)
		}
	}
}

func TestManagedInboxProviderTracksConfiguredRequestAndServedModelSeparately(t *testing.T) {
	const requestModel = "configured/proposer-alias"
	const servedModel = "provider/canonical-model-version"
	var requestedModel string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Model string `json:"model"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Errorf("decode provider request: %v", err)
		}
		requestedModel = request.Model
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"id":"served-response","model":%q,"choices":[{"message":{"role":"assistant","content":"{}"}}],"usage":{"prompt_tokens":2,"completion_tokens":1}}`, servedModel)
	}))
	defer server.Close()

	recorder := &managedInboxUsageRecorder{}
	provider := NewOpenRouterClient("test-key", server.URL)
	provider.SetUsageRecorder(recorder, "managed-inbox-test")
	ctx := usage.WithScope(context.Background(), usage.Scope{
		ProjectID:   "project",
		APIKeyID:    "key",
		WorkspaceID: "workspace",
		OriginType:  "wiki_operation",
		OriginID:    "operation",
		Purpose:     managedInboxProposerPurpose,
	})
	response, err := provider.Chat(ctx, requestModel, []Message{{Role: "user", Content: "complete source"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if requestedModel != requestModel || recorder.intent.Model != requestModel {
		t.Fatalf("configured request model changed: request=%q intent=%q", requestedModel, recorder.intent.Model)
	}
	if response.Model != servedModel || recorder.observation.Model != servedModel || recorder.observation.RequestID != "served-response" {
		t.Fatalf("served model metadata was not retained: response=%+v observation=%+v", response, recorder.observation)
	}
}

func TestManagedInboxModelsUseSlotInheritanceWithoutCrossSlotFallback(t *testing.T) {
	runner := &ManagedRunner{SubagentModel: "inherited", InboxProposerModels: [3]string{"explicit-one", "", "explicit-three"}}
	models, err := runner.managedInboxProposerModels()
	if err != nil || models != [3]string{"explicit-one", "inherited", "explicit-three"} {
		t.Fatal(models, err)
	}
	runner.SubagentModel = ""
	models, err = runner.managedInboxProposerModels()
	if err == nil || models != [3]string{} {
		t.Fatal("blank slot inherited from a sibling", models, err)
	}
}

func TestManagedInboxRejectsMissingSourceServiceBeforePaidWork(t *testing.T) {
	for _, field := range []string{"domain", "filesystem"} {
		t.Run(field, func(t *testing.T) {
			runner, actor, file, domain, _ := managedInboxBoundFixture("source")
			if field == "domain" {
				runner.Wiki.Domain = nil
			} else {
				runner.Wiki.Filesystem = nil
			}
			providerCalls := 0
			runner.Provider = managedProviderFunc(func(context.Context, string, []Message, []Tool) (ProviderResponse, error) {
				providerCalls++
				return ProviderResponse{}, errors.New("provider must not be called")
			})
			if err := runner.RunFile(context.Background(), actor, file); err == nil || providerCalls != 0 || domain.createCalls != 0 {
				t.Fatalf("missing source service allowed work: err=%v calls=%d creates=%d", err, providerCalls, domain.createCalls)
			}
		})
	}
}

func TestManagedInboxMissingProposerModelFailsBeforeSourceReadOrInference(t *testing.T) {
	runner, actor, file, domain, filesystem := managedInboxBoundFixture("source")
	runner.SubagentModel = ""
	runner.InboxProposerModels = [3]string{"explicit-one", "", "explicit-three"}
	providerCalls := 0
	runner.Provider = managedProviderFunc(func(context.Context, string, []Message, []Tool) (ProviderResponse, error) {
		providerCalls++
		return ProviderResponse{}, errors.New("provider must not be called")
	})
	if err := runner.RunFile(context.Background(), actor, file); err == nil || providerCalls != 0 || domain.sourceReads != 0 || filesystem.reads != 0 {
		t.Fatalf("missing slot model allowed paid work: err=%v calls=%d resolves=%d reads=%d", err, providerCalls, domain.sourceReads, filesystem.reads)
	}
}

func TestManagedNewCategoryUsesPreparedSummaryDescriptionVerbatim(t *testing.T) {
	source := "# Complete source\n\n" + strings.Repeat("complete text \t\n", 500)
	runner, actor, file, domain, _ := managedInboxBoundFixture(source)
	prepared := " \t" + strings.Repeat("界", 12001) + "\n\n" + strings.Repeat("é", 12001) + " \n"
	file.SummaryDescription = prepared
	expectedMetadata, err := json.Marshal(managedInboxMetadata{FileID: file.ID, SourceRevision: file.Revision, SourceChecksum: file.SourceChecksum})
	if err != nil {
		t.Fatal(err)
	}
	sourceHash := sha256.Sum256([]byte(source))
	preparedHash := sha256.Sum256([]byte(prepared))
	var leaderCalls, proposerCalls atomic.Int32
	runner.SupervisorModel = "openai/gpt-6.2-sol"
	runner.InboxProposerModels = [3]string{"meta/muse-ember-1.1", "mistralai/mistral-5-flash", "deepseek/deepseek-v4.1-flash-1214"}
	runner.Reasoning = ManagedReasoning{Supervisor: "medium", InboxProposers: [3]string{"medium", "high", "high"}}
	efforts := map[string]string{
		runner.SupervisorModel:        "medium",
		runner.InboxProposerModels[0]: "medium",
		runner.InboxProposerModels[1]: "high",
		runner.InboxProposerModels[2]: "high",
	}
	runner.Provider = managedProviderFunc(func(ctx context.Context, model string, messages []Message, tools []Tool) (ProviderResponse, error) {
		wire, err := buildWireChatRequestWithFiles(ctx, nil, model, messages, tools, false)
		if err != nil || wire.Reasoning == nil || wire.Reasoning.Effort != efforts[model] || wire.Provider.RequireParameters == nil || !*wire.Provider.RequireParameters {
			t.Errorf("model %s did not receive configured effort %q: %#v, %v", model, efforts[model], wire.Reasoning, err)
		}
		if model == runner.SupervisorModel {
			if len(messages) < 3 {
				t.Errorf("leader history too short: model=%q messages=%d", model, len(messages))
			}
		} else {
			if len(messages) != 3 {
				t.Errorf("proposer history length = %d, want 3: model=%q", len(messages), model)
			}
			if len(tools) != 0 {
				t.Errorf("proposer received %d tools: model=%q", len(tools), model)
			}
		}
		if len(messages) <= 2 {
			t.Errorf("source message missing: model=%q messages=%d want_index=2 source_len=%d source_sha256=%x", model, len(messages), len(source), sourceHash)
		} else {
			sourceMessage := messages[2]
			if sourceMessage.Role != "user" || sourceMessage.Content != source {
				actualHash := sha256.Sum256([]byte(sourceMessage.Content))
				t.Errorf("source message changed: model=%q history_len=%d role=%q content_len=%d content_sha256=%x want_role=user content_len=%d content_sha256=%x", model, len(messages), sourceMessage.Role, len(sourceMessage.Content), actualHash, len(source), sourceHash)
			}
		}
		if len(messages) > 1 {
			metadataContent := messages[1].Content
			metadataHash := sha256.Sum256([]byte(metadataContent))
			if metadataContent != string(expectedMetadata) {
				t.Errorf("fixed metadata changed: model=%q history_len=%d metadata_len=%d metadata_sha256=%x want_len=%d want_sha256=%x", model, len(messages), len(metadataContent), metadataHash, len(expectedMetadata), sha256.Sum256(expectedMetadata))
			}
			var metadataFields map[string]json.RawMessage
			if err := json.Unmarshal([]byte(metadataContent), &metadataFields); err != nil {
				t.Errorf("fixed metadata is invalid: model=%q metadata_len=%d metadata_sha256=%x error=%v", model, len(metadataContent), metadataHash, err)
			} else if _, exposed := metadataFields["summary_description"]; exposed {
				t.Errorf("prepared summary was exposed in model metadata: model=%q metadata_len=%d metadata_sha256=%x", model, len(metadataContent), metadataHash)
			}
		}
		for index, message := range messages {
			if strings.Contains(message.Content, prepared) {
				messageHash := sha256.Sum256([]byte(message.Content))
				t.Errorf("private summary leaked into model history: model=%q message_index=%d role=%q content_len=%d content_sha256=%x prepared_len=%d prepared_sha256=%x", model, index, message.Role, len(message.Content), messageHash, len(prepared), preparedHash)
			}
		}
		if model == runner.SupervisorModel {
			if leaderCalls.Add(1) == 1 {
				return ProviderResponse{Model: model, Message: AssistantMessage{ToolCalls: []ToolCall{{ID: "d", Name: "delegate_task", Arguments: `{"file_id":"file","background":false}`}}}}, nil
			}
			return ProviderResponse{Model: model, Message: AssistantMessage{ToolCalls: []ToolCall{{ID: "c", Name: "new_category", Arguments: `{"name":"Topic","description":"Reusable scope."}`}}}}, nil
		}
		proposerCalls.Add(1)
		return ProviderResponse{Model: model, Message: AssistantMessage{Content: `{"name":"Proposed","description":"A broad topic."}`}}, nil
	})
	if err := runner.RunFile(context.Background(), actor, file); err != nil {
		t.Fatal(err)
	}
	if domain.createCalls != 1 || len(domain.createArguments) != 4 || domain.createArguments["entry_description"] != prepared || domain.createArguments["file_id"] != file.ID || leaderCalls.Load() != 2 || proposerCalls.Load() != 3 {
		t.Fatalf("summary or create calls changed: creates=%d argument_count=%d entry_description_matches=%t file_id_matches=%t leader=%d proposers=%d", domain.createCalls, len(domain.createArguments), domain.createArguments["entry_description"] == prepared, domain.createArguments["file_id"] == file.ID, leaderCalls.Load(), proposerCalls.Load())
	}
}

func TestManagedInboxRejectsInvalidAssignmentAndSourceBindingBeforePaidCalls(t *testing.T) {
	source := "complete source"
	cases := []struct {
		name   string
		mutate func(*wiki.AssignedFile)
		domain error
	}{
		{name: "wrong classification", mutate: func(file *wiki.AssignedFile) { file.ClassificationStatus = "assigned" }},
		{name: "new category has category id", mutate: func(file *wiki.AssignedFile) { file.CategoryID = "category" }},
		{name: "missing summary", mutate: func(file *wiki.AssignedFile) { file.SummaryDescription = " \t " }},
		{name: "missing revision", mutate: func(file *wiki.AssignedFile) { file.Revision = 0 }},
		{name: "invalid checksum", mutate: func(file *wiki.AssignedFile) { file.SourceChecksum = "not-a-checksum" }},
		{name: "checksum mismatch", mutate: func(file *wiki.AssignedFile) { file.SourceChecksum = summaryChecksum("different source") }},
		{name: "revision mismatch", mutate: func(file *wiki.AssignedFile) { file.Revision++ }},
		{name: "claim lost", domain: &wiki.DomainError{Code: "lease_lost", Message: "claim expired"}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			runner, actor, file, domain, _ := managedInboxBoundFixture(source)
			if test.mutate != nil {
				test.mutate(&file)
			}
			domain.sourceError = test.domain
			var paidCalls atomic.Int32
			runner.Provider = managedProviderFunc(func(context.Context, string, []Message, []Tool) (ProviderResponse, error) {
				paidCalls.Add(1)
				return ProviderResponse{}, errors.New("paid inference must not start")
			})
			err := runner.RunFile(context.Background(), actor, file)
			if err == nil || paidCalls.Load() != 0 || domain.createCalls != 0 {
				t.Fatalf("invalid source reached inference or mutation: err=%v paid=%d creates=%d", err, paidCalls.Load(), domain.createCalls)
			}
		})
	}
}

func TestManagedInboxRejectsEmptySourceBeforePaidWork(t *testing.T) {
	runner, actor, file, domain, filesystem := managedInboxBoundFixture("complete source")
	filesystem.document.Content = " \t\n "
	queue := &managedInboxAttemptQueue{}
	runner.Queue = queue
	providerCalls := 0
	runner.Provider = managedProviderFunc(func(context.Context, string, []Message, []Tool) (ProviderResponse, error) {
		providerCalls++
		return ProviderResponse{}, errors.New("provider must not be called")
	})
	if err := runner.RunFile(context.Background(), actor, file); wiki.ErrorCode(err) != "source_unavailable" || providerCalls != 0 || domain.createCalls != 0 || len(queue.state.InboxAdmitted) != 0 {
		t.Fatalf("empty source allowed admission or inference: err=%v calls=%d creates=%d state=%+v", err, providerCalls, domain.createCalls, queue.state)
	}
}

func TestManagedInboxAcceptsTwoValidProposalsAfterOneSlotFails(t *testing.T) {
	cases := []struct {
		name        string
		failureKind string
		failureSlot int
	}{
		{name: "provider error in slot one", failureKind: "provider error", failureSlot: 1},
		{name: "individual timeout in slot two", failureKind: "individual timeout", failureSlot: 2},
		{name: "invalid json in slot three", failureKind: "invalid json", failureSlot: 3},
		{name: "tool call in slot one", failureKind: "tool call", failureSlot: 1},
		{name: "empty response in slot two", failureKind: "empty response", failureSlot: 2},
		{name: "extra field in slot three", failureKind: "extra field", failureSlot: 3},
		{name: "extra json in slot one", failureKind: "extra json", failureSlot: 1},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			const source = "complete private source"
			runner, actor, file, domain, _ := managedInboxBoundFixture(source)
			var leaderCalls, proposerCalls atomic.Int32
			var requestCounts [3]atomic.Int32
			var requestAgentIDs [3]string
			var fallbackCalls atomic.Int32
			var secondLeaderToolResult string
			runner.FallbackSubagentModel = "never-use-fallback"
			runner.Provider = managedProviderFunc(func(ctx context.Context, model string, messages []Message, tools []Tool) (ProviderResponse, error) {
				if model == runner.SupervisorModel {
					callNumber := leaderCalls.Add(1)
					if callNumber == 1 {
						return ProviderResponse{Model: model, Message: AssistantMessage{ToolCalls: []ToolCall{{ID: "d", Name: "delegate_task", Arguments: `{"file_id":"file"}`}}}}, nil
					}
					if callNumber != 2 || len(messages) == 0 || messages[len(messages)-1].Role != "tool" {
						t.Errorf("unexpected leader call or missing proposal result: call=%d messages=%+v", callNumber, messages)
						return ProviderResponse{}, errors.New("unexpected leader call")
					}
					secondLeaderToolResult = messages[len(messages)-1].Content
					return ProviderResponse{Model: model, Message: AssistantMessage{ToolCalls: []ToolCall{{ID: "c", Name: "new_category", Arguments: `{"name":"Topic","description":"Broad topic"}`}}}}, nil
				}
				if model == runner.FallbackSubagentModel {
					fallbackCalls.Add(1)
				}
				slot := -1
				for index, configuredModel := range runner.InboxProposerModels {
					if configuredModel == model {
						slot = index
						break
					}
				}
				if slot < 0 {
					t.Errorf("unexpected proposer model %q", model)
					return ProviderResponse{}, errors.New("unexpected proposer model")
				}
				proposerCalls.Add(1)
				requestCounts[slot].Add(1)
				scope, ok := usage.FromContext(ctx)
				if !ok || scope.AgentID != fmt.Sprintf("managed_inbox_proposer_%d", slot+1) || len(tools) != 0 || len(messages) != 3 || messages[2].Content != source {
					t.Errorf("slot %d request lost identity, complete source, or no-tool restriction: scope=%+v messages=%+v tools=%+v", slot+1, scope, messages, tools)
				}
				requestAgentIDs[slot] = scope.AgentID
				if slot+1 == test.failureSlot {
					switch test.failureKind {
					case "provider error":
						return ProviderResponse{}, &ProviderError{StatusCode: 503, Body: "sensitive provider response"}
					case "individual timeout":
						return ProviderResponse{}, context.DeadlineExceeded
					case "invalid json":
						return ProviderResponse{Model: model, Message: AssistantMessage{Content: "not json"}}, nil
					case "tool call":
						return ProviderResponse{Model: model, Message: AssistantMessage{ToolCalls: []ToolCall{{ID: "hidden", Name: "wiki_create_category_with_raw", Arguments: `{}`}}}}, nil
					case "empty response":
						return ProviderResponse{Model: model}, nil
					case "extra field":
						return ProviderResponse{Model: model, Message: AssistantMessage{Content: `{"name":"Topic","description":"Broad topic","extra":"forbidden"}`}}, nil
					case "extra json":
						return ProviderResponse{Model: model, Message: AssistantMessage{Content: `{"name":"Topic","description":"Broad topic"}{"name":"Injected","description":"extra"}`}}, nil
					}
				}
				return ProviderResponse{Model: "served/" + model + "/versioned", Message: AssistantMessage{Content: fmt.Sprintf(`{"name":"proposal-%d","description":"description-%d"}`, slot+1, slot+1)}}, nil
			})
			err := runner.RunFile(context.Background(), actor, file)
			if err != nil || leaderCalls.Load() != 2 || proposerCalls.Load() != 3 || domain.createCalls != 1 || fallbackCalls.Load() != 0 {
				t.Fatalf("one failed slot blocked or replayed valid proposals: err=%v leaders=%d proposals=%d creates=%d fallbacks=%d", err, leaderCalls.Load(), proposerCalls.Load(), domain.createCalls, fallbackCalls.Load())
			}
			if strings.Contains(secondLeaderToolResult, "sensitive provider response") || strings.Contains(secondLeaderToolResult, source) {
				t.Fatalf("private failure data reached the leader result: %q", secondLeaderToolResult)
			}
			var result struct {
				Proposals []managedInboxProposalSlot `json:"proposals"`
			}
			if err := json.Unmarshal([]byte(secondLeaderToolResult), &result); err != nil {
				t.Fatal(err)
			}
			if len(result.Proposals) != 2 {
				t.Fatalf("leader received %d proposals, want two: %+v", len(result.Proposals), result.Proposals)
			}
			proposalIndex := 0
			for slot, model := range runner.InboxProposerModels {
				if requestCounts[slot].Load() != 1 || requestAgentIDs[slot] != fmt.Sprintf("managed_inbox_proposer_%d", slot+1) {
					t.Fatalf("slot %d was retried or lost identity: count=%d agent=%q model=%q", slot+1, requestCounts[slot].Load(), requestAgentIDs[slot], model)
				}
				if slot+1 == test.failureSlot {
					continue
				}
				proposal := result.Proposals[proposalIndex]
				if proposal.Slot != slot+1 || proposal.Name != fmt.Sprintf("proposal-%d", slot+1) || proposal.Description != fmt.Sprintf("description-%d", slot+1) {
					t.Fatalf("valid slot ordering or identity changed: %+v", result.Proposals)
				}
				proposalIndex++
			}
		})
	}
}

func TestManagedInboxInsufficientQuorumReturnsSafeFeedbackAndAllowsProblemReport(t *testing.T) {
	cases := []struct {
		name        string
		failedSlots []int
		failureKind string
	}{
		{name: "one valid proposal after unknown 5xx outcomes", failedSlots: []int{1, 2}, failureKind: "5xx"},
		{name: "zero valid proposals after unknown transport outcomes", failedSlots: []int{1, 2, 3}, failureKind: "transport"},
		{name: "one valid proposal after unknown timeouts", failedSlots: []int{1, 2}, failureKind: "timeout"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			const source = "complete private source"
			runner, actor, file, domain, _ := managedInboxBoundFixture(source)
			var leaderCalls, proposerCalls atomic.Int32
			var requestCounts [3]atomic.Int32
			var requestAgentIDs [3]string
			var fallbackCalls atomic.Int32
			var safeFeedback string
			runner.FallbackSubagentModel = "never-use-fallback"
			runner.Provider = managedProviderFunc(func(ctx context.Context, model string, messages []Message, tools []Tool) (ProviderResponse, error) {
				if model == runner.SupervisorModel {
					if leaderCalls.Add(1) == 1 {
						if len(tools) != 1 || tools[0].Name != "delegate_task" {
							t.Errorf("initial leader tools = %+v", tools)
						}
						return ProviderResponse{Model: model, Message: AssistantMessage{ToolCalls: []ToolCall{{ID: "d", Name: "delegate_task", Arguments: `{"file_id":"file"}`}}}}, nil
					}
					if len(tools) != 1 || tools[0].Name != "report_problem" || len(messages) == 0 || messages[len(messages)-1].Role != "tool" {
						t.Errorf("leader could not report after unusable quorum: tools=%+v messages=%+v", tools, messages)
					}
					safeFeedback = messages[len(messages)-1].Content
					return ProviderResponse{Model: model, Message: AssistantMessage{ToolCalls: []ToolCall{{ID: "problem", Name: "report_problem", Arguments: `{"message":"The initial proposal results did not provide two usable responses. The unknown outcomes cannot be safely retried."}`}}}}, nil
				}
				if model == runner.FallbackSubagentModel {
					fallbackCalls.Add(1)
				}
				slot := -1
				for index, configuredModel := range runner.InboxProposerModels {
					if configuredModel == model {
						slot = index
						break
					}
				}
				if slot < 0 {
					t.Errorf("unexpected proposer model %q", model)
					return ProviderResponse{}, errors.New("unexpected proposer model")
				}
				proposerCalls.Add(1)
				requestCounts[slot].Add(1)
				scope, ok := usage.FromContext(ctx)
				if !ok || scope.AgentID != fmt.Sprintf("managed_inbox_proposer_%d", slot+1) || len(tools) != 0 || len(messages) != 3 || messages[2].Content != source {
					t.Errorf("slot %d request lost identity, complete source, or no-tool policy: scope=%+v messages=%+v tools=%+v", slot+1, scope, messages, tools)
				}
				requestAgentIDs[slot] = scope.AgentID
				for _, failedSlot := range test.failedSlots {
					if slot+1 == failedSlot {
						switch test.failureKind {
						case "5xx":
							return ProviderResponse{}, &ProviderError{StatusCode: 503, Body: "sensitive provider response"}
						case "transport":
							return ProviderResponse{}, errors.New("sensitive transport details")
						case "timeout":
							return ProviderResponse{}, context.DeadlineExceeded
						}
					}
				}
				return ProviderResponse{Model: "served/" + model + "/versioned", Message: AssistantMessage{Content: fmt.Sprintf(`{"name":"proposal-%d","description":"description-%d"}`, slot+1, slot+1)}}, nil
			})
			err := runner.RunFile(context.Background(), actor, file)
			var problem *wiki.ReportedProblem
			if !errors.As(err, &problem) || wiki.ErrorCode(err) != wiki.ReportedProblemCode || strings.Contains(err.Error(), "sensitive provider response") || strings.Contains(err.Error(), source) {
				t.Fatalf("reported problem was missing, untyped, or unsanitized: %v", err)
			}
			if leaderCalls.Load() != 2 || proposerCalls.Load() != 3 || domain.createCalls != 0 || fallbackCalls.Load() != 0 {
				t.Fatalf("insufficient quorum did not terminate through report_problem: err=%v leaders=%d proposals=%d creates=%d fallbacks=%d", err, leaderCalls.Load(), proposerCalls.Load(), domain.createCalls, fallbackCalls.Load())
			}
			if strings.Contains(safeFeedback, "sensitive provider response") || strings.Contains(safeFeedback, "sensitive transport details") || strings.Contains(safeFeedback, source) || strings.Contains(strings.ToLower(safeFeedback), "offline") {
				t.Fatalf("unsafe provider/source/offline claim reached leader: %q", safeFeedback)
			}
			var feedback managedInboxFeedback
			if err := json.Unmarshal([]byte(safeFeedback), &feedback); err != nil {
				t.Fatal(err)
			}
			wantProposals := 3 - len(test.failedSlots)
			if len(feedback.Proposals) != wantProposals || feedback.QuorumMet || len(feedback.Slots) != 3 {
				t.Fatalf("feedback omitted partial outcomes: %+v", feedback)
			}
			wantFailureKind := map[string]string{"5xx": "http_5xx_outcome_unknown", "transport": "transport_outcome_unknown", "timeout": "timeout_outcome_unknown"}[test.failureKind]
			for _, slot := range feedback.Slots {
				if containsManagedInboxSlot(test.failedSlots, slot.Slot) {
					if slot.Status != "outcome_unknown" || slot.FailureKind != wantFailureKind || slot.RetryEligible || slot.AttemptsUsed != 1 || slot.AttemptLimit != 3 || slot.AttemptsRemaining != 2 {
						t.Fatalf("unknown provider outcome was represented unsafely: %+v", slot)
					}
				}
			}
			for slot := range runner.InboxProposerModels {
				if requestCounts[slot].Load() != 1 || requestAgentIDs[slot] != fmt.Sprintf("managed_inbox_proposer_%d", slot+1) {
					t.Fatalf("slot %d did not receive exactly one configured call: count=%d agent=%q", slot+1, requestCounts[slot].Load(), requestAgentIDs[slot])
				}
			}
		})
	}
}

func TestManagedInboxLeaderProviderFailuresFailClosed(t *testing.T) {
	for _, stage := range []string{"first provider error", "second provider error"} {
		t.Run(stage, func(t *testing.T) {
			runner, actor, file, domain, _ := managedInboxBoundFixture("source")
			var leaderCalls, proposerCalls atomic.Int32
			runner.Provider = managedProviderFunc(func(_ context.Context, model string, _ []Message, _ []Tool) (ProviderResponse, error) {
				if model != runner.SupervisorModel {
					proposerCalls.Add(1)
					return ProviderResponse{Model: model, Message: AssistantMessage{Content: `{"name":"Topic","description":"Description"}`}}, nil
				}
				callNumber := leaderCalls.Add(1)
				if (stage == "first provider error" && callNumber == 1) || (stage == "second provider error" && callNumber == 2) {
					return ProviderResponse{}, &ProviderError{StatusCode: 503, Body: "sensitive provider response"}
				}
				servedModel := "served/" + model + "/versioned"
				if callNumber == 1 {
					return ProviderResponse{Model: servedModel, Message: AssistantMessage{ToolCalls: []ToolCall{{ID: "d", Name: "delegate_task", Arguments: `{"file_id":"file"}`}}}}, nil
				}
				return ProviderResponse{Model: servedModel, Message: AssistantMessage{ToolCalls: []ToolCall{{ID: "c", Name: "new_category", Arguments: `{"name":"Topic","description":"Description"}`}}}}, nil
			})
			err := runner.RunFile(context.Background(), actor, file)
			wantLeaderCalls, wantProposerCalls := int32(1), int32(0)
			if strings.HasPrefix(stage, "second") {
				wantLeaderCalls, wantProposerCalls = 2, 3
			}
			if err == nil || leaderCalls.Load() != wantLeaderCalls || proposerCalls.Load() != wantProposerCalls || domain.createCalls != 0 || strings.Contains(err.Error(), "sensitive provider response") {
				t.Fatalf("leader failure was replayed or mutated: err=%v leader=%d proposers=%d creates=%d", err, leaderCalls.Load(), proposerCalls.Load(), domain.createCalls)
			}
		})
	}
}

func TestManagedInboxAttemptStartAndFinishFailuresDoNotReplayWork(t *testing.T) {
	t.Run("start fails before source read", func(t *testing.T) {
		runner, actor, file, domain, filesystem := managedInboxBoundFixture("source")
		runner.Queue = &managedInboxAttemptQueue{startErr: errors.New("attempt could not start")}
		providerCalls := 0
		runner.Provider = managedProviderFunc(func(context.Context, string, []Message, []Tool) (ProviderResponse, error) {
			providerCalls++
			return ProviderResponse{}, errors.New("provider must not be called")
		})
		if err := runner.RunFile(context.Background(), actor, file); err == nil || providerCalls != 0 || filesystem.reads != 0 || domain.createCalls != 0 {
			t.Fatalf("failed attempt start reached paid work: err=%v calls=%d reads=%d creates=%d", err, providerCalls, filesystem.reads, domain.createCalls)
		}
	})
	t.Run("finish fails after one write", func(t *testing.T) {
		runner, actor, file, domain, _ := managedInboxBoundFixture("source")
		runner.Queue = &managedInboxAttemptQueue{finishErr: errors.New("attempt could not finish")}
		var leaderCalls, proposerCalls atomic.Int32
		runner.Provider = managedProviderFunc(func(_ context.Context, model string, _ []Message, _ []Tool) (ProviderResponse, error) {
			if model == runner.SupervisorModel {
				if leaderCalls.Add(1) == 1 {
					return ProviderResponse{Model: model, Message: AssistantMessage{ToolCalls: []ToolCall{{ID: "d", Name: "delegate_task", Arguments: `{"file_id":"file"}`}}}}, nil
				}
				return ProviderResponse{Model: model, Message: AssistantMessage{ToolCalls: []ToolCall{{ID: "c", Name: "new_category", Arguments: `{"name":"Topic","description":"Description"}`}}}}, nil
			}
			proposerCalls.Add(1)
			return ProviderResponse{Model: model, Message: AssistantMessage{Content: `{"name":"Topic","description":"Description"}`}}, nil
		})
		if err := runner.RunFile(context.Background(), actor, file); err == nil || domain.createCalls != 1 || leaderCalls.Load() != 2 || proposerCalls.Load() != 3 {
			t.Fatalf("attempt finish failure replayed inference or write: err=%v creates=%d leaders=%d proposers=%d", err, domain.createCalls, leaderCalls.Load(), proposerCalls.Load())
		}
	})
}

func TestManagedInboxCancellationReachesEveryStartedProposer(t *testing.T) {
	runner, actor, file, domain, _ := managedInboxBoundFixture("source")
	started := make(chan struct{}, 3)
	canceled := make(chan struct{}, 3)
	var leaders atomic.Int32
	runner.Provider = managedProviderFunc(func(ctx context.Context, model string, _ []Message, _ []Tool) (ProviderResponse, error) {
		if model == runner.SupervisorModel {
			leaders.Add(1)
			return ProviderResponse{Model: model, Message: AssistantMessage{ToolCalls: []ToolCall{{ID: "d", Name: "delegate_task", Arguments: `{"file_id":"file"}`}}}}, nil
		}
		started <- struct{}{}
		<-ctx.Done()
		canceled <- struct{}{}
		return ProviderResponse{}, ctx.Err()
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- runner.RunFile(ctx, actor, file) }()
	for range 3 {
		select {
		case <-started:
		case <-time.After(2 * time.Second):
			cancel()
			t.Fatal("not all proposer calls started")
		}
	}
	cancel()
	for range 3 {
		select {
		case <-canceled:
		case <-time.After(2 * time.Second):
			t.Fatal("parent cancellation did not reach every proposer")
		}
	}
	if err := <-done; !errors.Is(err, context.Canceled) || leaders.Load() != 1 || domain.createCalls != 0 {
		t.Fatalf("canceled inbox did not fail closed: err=%v leaders=%d creates=%d", err, leaders.Load(), domain.createCalls)
	}
}

func TestManagedInboxParentCancellationAfterTwoProposalsBlocksAndWaitsForThird(t *testing.T) {
	runner, actor, file, domain, _ := managedInboxBoundFixture("source")
	started := make(chan int, 3)
	completed := make(chan struct{}, 2)
	thirdCanceled := make(chan struct{}, 1)
	releaseThird := make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(releaseThird) }) }
	defer release()
	var leaderCalls, proposerCalls atomic.Int32
	runner.Provider = managedProviderFunc(func(ctx context.Context, model string, _ []Message, _ []Tool) (ProviderResponse, error) {
		if model == runner.SupervisorModel {
			leaderCalls.Add(1)
			return ProviderResponse{Model: model, Message: AssistantMessage{ToolCalls: []ToolCall{{ID: "d", Name: "delegate_task", Arguments: `{"file_id":"file"}`}}}}, nil
		}
		slot := -1
		for index, configuredModel := range runner.InboxProposerModels {
			if configuredModel == model {
				slot = index
				break
			}
		}
		if slot < 0 {
			return ProviderResponse{}, errors.New("unexpected proposer model")
		}
		proposerCalls.Add(1)
		started <- slot + 1
		if slot == 2 {
			<-ctx.Done()
			thirdCanceled <- struct{}{}
			<-releaseThird
			return ProviderResponse{}, ctx.Err()
		}
		completed <- struct{}{}
		return ProviderResponse{Model: model, Message: AssistantMessage{Content: fmt.Sprintf(`{"name":"proposal-%d","description":"description-%d"}`, slot+1, slot+1)}}, nil
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- runner.RunFile(ctx, actor, file) }()
	for range 3 {
		select {
		case <-started:
		case <-time.After(2 * time.Second):
			cancel()
			t.Fatal("all three proposal attempts did not start")
		}
	}
	for range 2 {
		select {
		case <-completed:
		case <-time.After(2 * time.Second):
			cancel()
			t.Fatal("two proposal attempts did not complete")
		}
	}
	cancel()
	select {
	case <-thirdCanceled:
	case <-time.After(2 * time.Second):
		t.Fatal("parent cancellation did not reach the third proposal attempt")
	}
	select {
	case err := <-done:
		t.Fatalf("inbox returned before the third proposal attempt completed: %v", err)
	case <-time.After(25 * time.Millisecond):
	}
	release()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) || leaderCalls.Load() != 1 || proposerCalls.Load() != 3 || domain.createCalls != 0 {
			t.Fatalf("parent cancellation did not block final synthesis and mutation: err=%v leaders=%d proposals=%d creates=%d", err, leaderCalls.Load(), proposerCalls.Load(), domain.createCalls)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("inbox did not finish after canceled proposal returned")
	}
}

func TestManagedInboxRejectsWrongLeaderToolOrderAndClosedSchemaViolations(t *testing.T) {
	cases := []struct {
		name                  string
		stage                 string
		firstCall             []ToolCall
		second                []ToolCall
		expectedLeaderCalls   int32
		expectedProposerCalls int32
	}{
		{name: "early create", stage: "initial", firstCall: []ToolCall{{ID: "c", Name: "new_category", Arguments: `{"name":"Topic","description":"Description"}`}}, expectedLeaderCalls: 1, expectedProposerCalls: 0},
		{name: "early report", stage: "initial", firstCall: []ToolCall{{ID: "p", Name: "report_problem", Arguments: `{"message":"No attempts were made."}`}}, expectedLeaderCalls: 1, expectedProposerCalls: 0},
		{name: "extra delegation field", stage: "initial", firstCall: []ToolCall{{ID: "d", Name: "delegate_task", Arguments: `{"file_id":"file","prompt":"forwarded"}`}}, expectedLeaderCalls: 1, expectedProposerCalls: 0},
		{name: "background delegation", stage: "initial", firstCall: []ToolCall{{ID: "d", Name: "delegate_task", Arguments: `{"file_id":"file","background":true}`}}, expectedLeaderCalls: 1, expectedProposerCalls: 0},
		{name: "wrong file delegation", stage: "initial", firstCall: []ToolCall{{ID: "d", Name: "delegate_task", Arguments: `{"file_id":"other"}`}}, expectedLeaderCalls: 1, expectedProposerCalls: 0},
		{name: "duplicate JSON field", stage: "initial", firstCall: []ToolCall{{ID: "d", Name: "delegate_task", Arguments: `{"file_id":"file","file_id":"other"}`}}, expectedLeaderCalls: 1, expectedProposerCalls: 0},
		{name: "duplicate delegation", stage: "initial", firstCall: []ToolCall{{ID: "d1", Name: "delegate_task", Arguments: `{"file_id":"file"}`}, {ID: "d2", Name: "delegate_task", Arguments: `{"file_id":"file"}`}}, expectedLeaderCalls: 1, expectedProposerCalls: 0},
		{name: "repeated delegation", stage: "final", firstCall: []ToolCall{{ID: "d", Name: "delegate_task", Arguments: `{"file_id":"file"}`}}, second: []ToolCall{{ID: "d2", Name: "delegate_task", Arguments: `{"file_id":"file"}`}}, expectedLeaderCalls: 2, expectedProposerCalls: 3},
		{name: "duplicate creation", stage: "final", firstCall: []ToolCall{{ID: "d", Name: "delegate_task", Arguments: `{"file_id":"file"}`}}, second: []ToolCall{{ID: "c1", Name: "new_category", Arguments: `{"name":"Topic","description":"Description"}`}, {ID: "c2", Name: "new_category", Arguments: `{"name":"Topic","description":"Description"}`}}, expectedLeaderCalls: 2, expectedProposerCalls: 3},
		{name: "extra creation field", stage: "final", firstCall: []ToolCall{{ID: "d", Name: "delegate_task", Arguments: `{"file_id":"file"}`}}, second: []ToolCall{{ID: "c", Name: "new_category", Arguments: `{"name":"Topic","description":"Description","file_id":"other"}`}}, expectedLeaderCalls: 2, expectedProposerCalls: 3},
		{name: "extra summary override", stage: "final", firstCall: []ToolCall{{ID: "d", Name: "delegate_task", Arguments: `{"file_id":"file"}`}}, second: []ToolCall{{ID: "c", Name: "new_category", Arguments: `{"name":"Topic","description":"Description","entry_description":"rewritten summary"}`}}, expectedLeaderCalls: 2, expectedProposerCalls: 3},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			runner, actor, file, domain, _ := managedInboxBoundFixture("source")
			var leaderCalls, proposerCalls atomic.Int32
			runner.Provider = managedProviderFunc(func(_ context.Context, model string, _ []Message, _ []Tool) (ProviderResponse, error) {
				if model != runner.SupervisorModel {
					proposerCalls.Add(1)
					return ProviderResponse{Model: model, Message: AssistantMessage{Content: `{"name":"Topic","description":"Description"}`}}, nil
				}
				callNumber := leaderCalls.Add(1)
				calls := test.firstCall
				if test.stage == "final" && callNumber == 2 {
					calls = test.second
				}
				return ProviderResponse{Model: model, Message: AssistantMessage{ToolCalls: calls}}, nil
			})
			err := runner.RunFile(context.Background(), actor, file)
			if !errors.Is(err, errManagedInboxProtocol) || leaderCalls.Load() != test.expectedLeaderCalls || proposerCalls.Load() != test.expectedProposerCalls || domain.createCalls != 0 {
				t.Fatalf("invalid %s-stage tool sequence was not rejected as expected: err=%v leaders=%d/%d proposers=%d/%d creates=%d", test.stage, err, leaderCalls.Load(), test.expectedLeaderCalls, proposerCalls.Load(), test.expectedProposerCalls, domain.createCalls)
			}
		})
	}
}

func TestManagedInboxDoesNotReplayAmbiguousCategoryWrite(t *testing.T) {
	runner, actor, file, domain, filesystem := managedInboxBoundFixture("source")
	queue := &managedInboxAttemptQueue{}
	runner.Queue = queue
	domain.createError = &wiki.DomainError{Code: "storage_outcome_unknown", Message: "write outcome unknown"}
	domain.applyBeforeError = true
	var leaderCalls, proposerCalls atomic.Int32
	runner.Provider = managedProviderFunc(func(_ context.Context, model string, _ []Message, _ []Tool) (ProviderResponse, error) {
		if model == runner.SupervisorModel {
			if leaderCalls.Add(1) == 1 {
				return ProviderResponse{Model: model, Message: AssistantMessage{ToolCalls: []ToolCall{{ID: "d", Name: "delegate_task", Arguments: `{"file_id":"file"}`}}}}, nil
			}
			return ProviderResponse{Model: model, Message: AssistantMessage{ToolCalls: []ToolCall{{ID: "c", Name: "new_category", Arguments: `{"name":"Topic","description":"Description"}`}}}}, nil
		}
		proposerCalls.Add(1)
		return ProviderResponse{Model: model, Message: AssistantMessage{Content: `{"name":"Topic","description":"Description"}`}}, nil
	})
	if err := runner.RunFile(context.Background(), actor, file); err != nil {
		t.Fatal(err)
	}
	reads, sourceReads, starts := filesystem.reads, domain.sourceReads, len(queue.starts)
	if domain.createCalls != 1 || leaderCalls.Load() != 2 || proposerCalls.Load() != 3 || !queue.state.InboxAdmitted[file.ID] {
		t.Fatalf("ambiguous applied write was replayed or admission was not persisted: creates=%d leaders=%d proposers=%d state=%+v", domain.createCalls, leaderCalls.Load(), proposerCalls.Load(), queue.state)
	}
	if err := runner.RunFile(context.Background(), actor, file); err != nil {
		t.Fatal(err)
	}
	if domain.createCalls != 1 || leaderCalls.Load() != 2 || proposerCalls.Load() != 3 || filesystem.reads != reads || domain.sourceReads != sourceReads || len(queue.starts) != starts {
		t.Fatalf("reconciled applied outcome started new work: creates=%d leaders=%d proposers=%d reads=%d/%d source_reads=%d/%d attempts=%d/%d", domain.createCalls, leaderCalls.Load(), proposerCalls.Load(), filesystem.reads, reads, domain.sourceReads, sourceReads, len(queue.starts), starts)
	}
}

func TestManagedInboxStrictJSONRejectsDuplicatesAndTrailingData(t *testing.T) {
	for _, value := range []string{
		`{"name":"A","name":"B","description":"topic"}`,
		`{"name":"A","description":"topic"} trailing`,
		`{"name":"A","description":"topic","other":"x"}`,
		`[]`,
	} {
		if _, err := parseManagedInboxProposal(value); err == nil {
			t.Errorf("invalid strict JSON accepted: %q", value)
		}
	}
}
