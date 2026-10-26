package wiki_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/completions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/decisions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/fakesystem"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/testredis"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/wiki"
	"github.com/jackc/pgx/v5/pgxpool"
)

type crossSource struct {
	ID      string `json:"file_id"`
	Handle  string `json:"handle"`
	Path    string `json:"raw_path"`
	Content string `json:"content"`
}

type crossState struct {
	Team      string                 `json:"team_id"`
	Workspace string                 `json:"workspace_id"`
	Project   string                 `json:"project_id"`
	APIKey    string                 `json:"api_key_id"`
	Operation string                 `json:"operation_id"`
	Chat      string                 `json:"chat_id"`
	Turn      string                 `json:"turn_id"`
	Sources   map[string]crossSource `json:"sources"`
}

type crossMessage struct {
	Role       string `json:"role"`
	Content    string `json:"content"`
	ToolCallID string `json:"tool_call_id"`
	Calls      []struct {
		ID       string `json:"id"`
		Function struct {
			Name      string `json:"name"`
			Arguments string `json:"arguments"`
		} `json:"function"`
	} `json:"tool_calls"`
}

type crossProviderTool struct {
	Type     string `json:"type"`
	Function struct {
		Name string `json:"name"`
	} `json:"function"`
}

type crossProviderRequest struct {
	Model    string              `json:"model"`
	Messages []crossMessage      `json:"messages"`
	Tools    []crossProviderTool `json:"tools"`
}

const crossSyntheticSummaryDescription = "Synthetic catalog description of the complete source."

type crossInboxMetadata struct {
	FileID             string          `json:"file_id"`
	SourceRevision     int64           `json:"source_revision"`
	SourceChecksum     string          `json:"source_checksum"`
	SummaryDescription json.RawMessage `json:"summary_description"`
}

func TestCrossRuntimeWikiLifecycle(t *testing.T) {
	statePath := os.Getenv("WIKI_SMOKE_STATE")
	if statePath == "" {
		t.Skip("scripts/wiki-integration/run.sh supplies real FFS and Laravel servers")
	}
	data, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatal(err)
	}
	var state crossState
	if err = json.Unmarshal(data, &state); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var calls atomic.Int64
	var providerFailure atomic.Value
	var fixtureCallsMu sync.Mutex
	summaryCallsByFile := map[string]int{}
	proposalModelsByFile := map[string]map[string]int{}
	inboxLeaderCallsByFile := map[string]int{}
	inboxLeaderDelegationsByFile := map[string]int{}
	inboxLeaderCreationsByFile := map[string]int{}
	inboxProposerModels := [3]string{"fixture-proposer-one", "fixture-proposer-two", "fixture-proposer-three"}
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		fail := func(message string) { providerFailure.Store(message); http.Error(w, message, 400) }
		if r.Header.Get("Authorization") != "Bearer synthetic-provider" {
			fail("missing provider authorization")
			return
		}
		if r.URL.Path == "/api/alpha/decisions" {
			var request struct {
				Model     string `json:"model"`
				Questions map[string]struct {
					Type     string            `json:"type"`
					Criteria map[string]string `json:"criteria"`
				} `json:"questions"`
			}
			if json.NewDecoder(r.Body).Decode(&request) != nil || request.Model != decisions.Model {
				fail("incorrect Decisions request")
				return
			}
			answers := map[string]any{}
			for id, question := range request.Questions {
				if question.Type == "noul" {
					answers[id] = map[string]any{"type": "noul", "noul": 1}
					continue
				}
				choice := "new_category"
				probabilities := map[string]float64{}
				for option := range question.Criteria {
					probabilities[option] = 0
					if option != "new_category" {
						choice = option
					}
				}
				probabilities[choice] = 1
				answers[id] = map[string]any{"type": "choice", "choice": choice, "probabilities": probabilities}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"id": fmt.Sprintf("decision-%d", calls.Load()), "model": decisions.Model, "answers": answers, "usage": map[string]any{"input_tokens": 1, "output_tokens": 1, "cost": 0.001}})
			return
		}
		if r.URL.Path != "/chat/completions" {
			fail("unexpected provider path: " + r.URL.Path)
			return
		}
		var request crossProviderRequest
		if json.NewDecoder(r.Body).Decode(&request) != nil || request.Model == "" || len(request.Messages) < 2 || request.Messages[0].Role != "system" {
			fail("bad chat request")
			return
		}
		systemPrompt := crossSystemPrompt(request.Messages)
		respond := func(message map[string]any) {
			_ = json.NewEncoder(w).Encode(map[string]any{"id": fmt.Sprintf("chat-%d", calls.Load()), "model": request.Model, "choices": []any{map[string]any{"message": message, "finish_reason": "stop"}}, "usage": map[string]any{"prompt_tokens": 1, "completion_tokens": 1, "cost": 0.001}})
		}
		toolResponse := func(name string, args map[string]any) map[string]any {
			encoded, _ := json.Marshal(args)
			return map[string]any{"role": "assistant", "content": "Done", "tool_calls": []any{map[string]any{"id": fmt.Sprintf("call-%d", calls.Load()), "type": "function", "function": map[string]any{"name": name, "arguments": string(encoded)}}}}
		}
		if request.Model == wiki.DefaultSummaryModel {
			if len(request.Messages) != 2 || request.Messages[1].Role != "user" || len(request.Tools) != 0 || !strings.Contains(systemPrompt, "Write a complete plain-text catalog description") {
				fail("incorrect summary request")
				return
			}
			source, ok := crossSourceForContent(state, request.Messages[1].Content)
			if !ok {
				fail("summary request did not contain a complete known source")
				return
			}
			fixtureCallsMu.Lock()
			summaryCallsByFile[source.ID]++
			fixtureCallsMu.Unlock()
			respond(map[string]any{"role": "assistant", "content": crossSyntheticSummaryDescription})
			return
		}
		if slot := crossProposalSlot(request.Model, inboxProposerModels); slot >= 0 {
			var metadata crossInboxMetadata
			if len(request.Messages) != 3 || request.Messages[1].Role != "user" || request.Messages[2].Role != "user" || len(request.Tools) != 0 || !strings.Contains(systemPrompt, "Propose one broad, reusable category name and description") || json.Unmarshal([]byte(request.Messages[1].Content), &metadata) != nil || !crossBoundInboxSource(state, metadata, request.Messages[2].Content) {
				fail("incorrect inbox proposal request")
				return
			}
			fixtureCallsMu.Lock()
			if proposalModelsByFile[metadata.FileID] == nil {
				proposalModelsByFile[metadata.FileID] = map[string]int{}
			}
			proposalModelsByFile[metadata.FileID][request.Model]++
			fixtureCallsMu.Unlock()
			proposal, err := json.Marshal(struct {
				Name        string `json:"name"`
				Description string `json:"description"`
			}{Name: fmt.Sprintf("Reusable knowledge proposal %d", slot+1), Description: fmt.Sprintf("A broad reusable subject for related knowledge and source records, proposal %d.", slot+1)})
			if err != nil {
				fail("could not encode inbox proposal")
				return
			}
			respond(map[string]any{"role": "assistant", "content": string(proposal)})
			return
		}
		if strings.Contains(systemPrompt, "managed inbox category leader") {
			var metadata crossInboxMetadata
			if request.Model != "fixture-supervisor" || len(request.Messages) < 3 || request.Messages[1].Role != "user" || request.Messages[2].Role != "user" || json.Unmarshal([]byte(request.Messages[1].Content), &metadata) != nil || !crossBoundInboxSource(state, metadata, request.Messages[2].Content) {
				fail("incorrect inbox leader request")
				return
			}
			fixtureCallsMu.Lock()
			inboxLeaderCallsByFile[metadata.FileID]++
			leaderCall := inboxLeaderCallsByFile[metadata.FileID]
			fixtureCallsMu.Unlock()
			if leaderCall == 1 {
				if len(request.Messages) != 3 || !crossToolsMatch(request.Tools, "delegate_task") {
					fail("inbox leader did not begin with delegation")
					return
				}
				fixtureCallsMu.Lock()
				inboxLeaderDelegationsByFile[metadata.FileID]++
				fixtureCallsMu.Unlock()
				respond(toolResponse("delegate_task", map[string]any{"file_id": metadata.FileID, "background": false}))
				return
			}
			if leaderCall != 2 || !crossToolsMatch(request.Tools, "new_category", "report_problem") || len(request.Messages) != 5 || request.Messages[3].Role != "assistant" || len(request.Messages[3].Calls) != 1 || request.Messages[3].Calls[0].Function.Name != "delegate_task" || request.Messages[4].Role != "tool" || request.Messages[4].ToolCallID != request.Messages[3].Calls[0].ID {
				fail("inbox leader did not receive one completed delegation")
				return
			}
			var delegated struct {
				FileID     string `json:"file_id"`
				Background *bool  `json:"background"`
			}
			if json.Unmarshal([]byte(request.Messages[3].Calls[0].Function.Arguments), &delegated) != nil || delegated.FileID != metadata.FileID || delegated.Background == nil || *delegated.Background {
				fail("inbox leader delegation was not fixed and foreground")
				return
			}
			var proposals struct {
				Proposals []struct {
					Slot        int    `json:"slot"`
					Name        string `json:"name"`
					Description string `json:"description"`
				} `json:"proposals"`
			}
			if json.Unmarshal([]byte(request.Messages[4].Content), &proposals) != nil || len(proposals.Proposals) != 3 {
				fail("inbox leader did not receive three proposals")
				return
			}
			for index, proposal := range proposals.Proposals {
				if proposal.Slot != index+1 || strings.TrimSpace(proposal.Name) == "" || strings.TrimSpace(proposal.Description) == "" {
					fail("inbox proposal slots were incomplete or unordered")
					return
				}
			}
			fixtureCallsMu.Lock()
			inboxLeaderCreationsByFile[metadata.FileID]++
			fixtureCallsMu.Unlock()
			respond(toolResponse("new_category", map[string]any{"name": proposals.Proposals[0].Name, "description": proposals.Proposals[0].Description}))
			return
		}
		supervisor := strings.Contains(systemPrompt, "maintenance supervisor")
		outbox := strings.Contains(systemPrompt, "wiki outbox team")
		if !supervisor && !outbox {
			fail("unexpected chat system role or model: " + request.Model)
			return
		}
		if request.Messages[1].Role != "user" || (supervisor && (request.Model != "fixture-supervisor" || !crossToolsMatch(request.Tools, "delegate_task"))) || (outbox && (request.Model != "fixture-subagent" || len(request.Tools) == 0)) {
			fail("incorrect legacy outbox model or tools")
			return
		}
		var assignment wiki.AssignedFile
		if json.Unmarshal([]byte(request.Messages[1].Content), &assignment) != nil {
			fail("bad managed assignment")
			return
		}
		lastTool, lastResult := "", ""
		for _, message := range request.Messages {
			if len(message.Calls) > 0 {
				lastTool = message.Calls[len(message.Calls)-1].Function.Name
			}
			if message.Role == "tool" {
				lastResult = message.Content
			}
		}
		if strings.Contains(lastResult, `"error"`) {
			fail("runtime tool error: " + lastResult)
			return
		}
		name := ""
		args := map[string]any{}
		switch {
		case supervisor && lastTool == "":
			name = "delegate_task"
			args = map[string]any{"file_id": assignment.ID, "background": false}
		case supervisor:
		case outbox && lastTool == "":
			name = "wiki_search_artifacts"
			args = map[string]any{"query": assignment.ID}
		case outbox && lastTool == "wiki_search_artifacts":
			var page struct {
				Entries []struct {
					ID string `json:"artifact_id"`
				} `json:"entries"`
				Complete bool `json:"is_complete"`
			}
			if json.Unmarshal([]byte(lastResult), &page) != nil || !page.Complete {
				fail("incomplete artifact search: " + lastResult)
				return
			}
			if len(page.Entries) == 0 {
				name = "wiki_confirm_outbox_file"
				args = map[string]any{"file_id": assignment.ID}
			} else {
				name = "wiki_read_artifact"
				args = map[string]any{"artifact_id": page.Entries[0].ID}
			}
		case outbox && lastTool == "wiki_read_artifact":
			var artifact struct {
				ID       string              `json:"artifact_id"`
				Document fakesystem.Document `json:"document"`
			}
			if json.Unmarshal([]byte(lastResult), &artifact) != nil {
				fail("bad artifact read")
				return
			}
			name = "wiki_update_artifact"
			args = map[string]any{"mutation_id": usage.ID("wmut_"), "artifact_id": artifact.ID, "expected_revision": artifact.Document.Revision, "content": "# Combined\nBeta fact: 29. Source: " + state.Sources["beta"].Path + "\n"}
			if !strings.Contains(artifact.Document.Content, state.Sources["beta"].Path) {
				name = "wiki_delete_artifact"
				delete(args, "content")
			}
		case outbox && (lastTool == "wiki_update_artifact" || lastTool == "wiki_delete_artifact"):
			name = "wiki_search_artifacts"
			args = map[string]any{"query": assignment.ID}
		}
		message := map[string]any{"role": "assistant", "content": "Done"}
		if name != "" {
			encoded, _ := json.Marshal(args)
			message["tool_calls"] = []any{map[string]any{"id": fmt.Sprintf("call-%d", calls.Load()), "type": "function", "function": map[string]any{"name": name, "arguments": string(encoded)}}}
		}
		respond(message)
	}))
	defer provider.Close()
	recorder := &usage.PGRecorder{DB: pool}
	chatProvider := orchestrator.NewOpenRouterClient("synthetic-provider", provider.URL)
	chatProvider.SetUsageRecorder(recorder, "synthetic-account")
	service := &wiki.Service{Domain: wiki.NewDomainClient(os.Getenv("WIKI_SMOKE_CP_URL"), os.Getenv("WIKI_SERVICE_TOKEN")), Classifier: &wiki.Classifier{Provider: decisions.NewClient("synthetic-provider", provider.URL+"/api/alpha/decisions", "synthetic-account", "", recorder)}, QueryThreshold: 0.5}
	service.Filesystem = func(actor wiki.Actor) (wiki.ManagedFS, error) {
		return fakesystem.NewManagedClient(actor.WorkspaceID, os.Getenv("WIKI_SMOKE_FFS_URL"), os.Getenv("WIKI_FFS_SERVICE_TOKEN"), nil)
	}
	queue := &wiki.Queue{DB: pool, Lease: 90 * time.Second}
	worker := &wiki.Worker{
		Queue:                queue,
		Service:              service,
		Summarizer:           &orchestrator.SummaryRunner{Provider: chatProvider, MaxInputBytes: 4 << 20},
		SummaryModel:         wiki.DefaultSummaryModel,
		SummaryPromptVersion: wiki.DefaultSummaryPromptVersion,
		Runner: &orchestrator.ManagedRunner{
			Provider:            chatProvider,
			Wiki:                service,
			Queue:               queue,
			SupervisorModel:     "fixture-supervisor",
			SubagentModel:       "fixture-subagent",
			InboxProposerModels: inboxProposerModels,
		},
	}
	run := func(expected string) {
		t.Helper()
		operation, claimErr := queue.Claim(ctx)
		if claimErr != nil || operation == nil || operation.Actor.OperationID != expected {
			t.Fatalf("claim %v %v", operation, claimErr)
		}
		if processErr := worker.Process(ctx, operation); processErr != nil {
			t.Fatal(processErr)
		}
		var status string
		if err := pool.QueryRow(ctx, `SELECT status FROM wiki_operations WHERE id=$1`, expected).Scan(&status); err != nil || status != "completed" {
			var details []byte
			_ = pool.QueryRow(ctx, `SELECT phase_results::text FROM wiki_operations WHERE id=$1`, expected).Scan(&details)
			t.Fatalf("operation status=%s error=%v provider=%v phases=%s", status, err, providerFailure.Load(), details)
		}
	}
	run(state.Operation)
	rows, err := pool.Query(ctx, `
		SELECT f.file_id,COALESCE(f.source_summary->>'status',''),COALESCE(f.source_summary->>'description',''),COALESCE(e.id,''),COALESCE(e.description,'')
		FROM wiki_operation_files f
		LEFT JOIN wiki_category_entries e ON e.workspace_id=f.workspace_id AND e.target_id=f.file_id AND e.type='raw'
		WHERE f.operation_id=$1 AND f.workspace_id=$2 AND f.phase='inbox' AND f.status='succeeded'
		ORDER BY f.file_id,e.id`, state.Operation, state.Workspace)
	if err != nil {
		t.Fatal(err)
	}
	processedRawEntries := 0
	for rows.Next() {
		var fileID, summaryStatus, summaryDescription, entryID, entryDescription string
		if err = rows.Scan(&fileID, &summaryStatus, &summaryDescription, &entryID, &entryDescription); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		if summaryStatus != "ready" || summaryDescription != crossSyntheticSummaryDescription || entryID == "" || entryDescription != summaryDescription {
			rows.Close()
			t.Fatalf("RAW entry for source %s has summary status %q and description %q, entry %s description %q; want ready summary and exact description %q", fileID, summaryStatus, summaryDescription, entryID, entryDescription, crossSyntheticSummaryDescription)
		}
		processedRawEntries++
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		t.Fatal(err)
	}
	rows.Close()
	if processedRawEntries == 0 {
		t.Fatal("operation produced no processed RAW category entries")
	}
	fixtureCallsMu.Lock()
	summaryCounts := make(map[string]int, len(summaryCallsByFile))
	for fileID, count := range summaryCallsByFile {
		summaryCounts[fileID] = count
	}
	proposalCounts := make(map[string]map[string]int, len(proposalModelsByFile))
	for fileID, models := range proposalModelsByFile {
		proposalCounts[fileID] = make(map[string]int, len(models))
		for model, count := range models {
			proposalCounts[fileID][model] = count
		}
	}
	leaderCounts := make(map[string]int, len(inboxLeaderCallsByFile))
	for fileID, count := range inboxLeaderCallsByFile {
		leaderCounts[fileID] = count
	}
	delegationCounts := make(map[string]int, len(inboxLeaderDelegationsByFile))
	for fileID, count := range inboxLeaderDelegationsByFile {
		delegationCounts[fileID] = count
	}
	creationCounts := make(map[string]int, len(inboxLeaderCreationsByFile))
	for fileID, count := range inboxLeaderCreationsByFile {
		creationCounts[fileID] = count
	}
	fixtureCallsMu.Unlock()
	if len(summaryCounts) != len(state.Sources) {
		t.Fatalf("summary calls by source = %v, want one for each of %d sources", summaryCounts, len(state.Sources))
	}
	for _, source := range state.Sources {
		if summaryCounts[source.ID] != 1 {
			t.Fatalf("summary calls for source %s = %d, want 1", source.ID, summaryCounts[source.ID])
		}
	}
	if len(proposalCounts) == 0 {
		t.Fatal("inbox created no three-slot proposal set")
	}
	for fileID, models := range proposalCounts {
		if len(models) != len(inboxProposerModels) || leaderCounts[fileID] != 2 || delegationCounts[fileID] != 1 || creationCounts[fileID] != 1 {
			t.Fatalf("inbox source %s calls = models:%v leader:%d delegates:%d creates:%d", fileID, models, leaderCounts[fileID], delegationCounts[fileID], creationCounts[fileID])
		}
		for _, model := range inboxProposerModels {
			if models[model] != 1 {
				t.Fatalf("inbox source %s proposer model %s calls = %d, want 1", fileID, model, models[model])
			}
		}
	}
	if providerFailure.Load() != nil {
		t.Fatal(providerFailure.Load())
	}
	spool, err := usage.NewSpool(testredis.Options(t), usage.ID("test_"))
	if err != nil {
		t.Fatal(err)
	}
	journal := &completions.Journal{DB: pool, Spool: spool}
	claim, err := journal.Accept(ctx, completions.Record{ID: state.Turn, ProjectID: state.Project, APIKeyID: state.APIKey, WorkspaceID: state.Workspace, ChatID: state.Chat, TeamID: state.Team, StartedAt: time.Now().UTC(), Status: completions.StatusRunning, CostUnknown: true})
	if err != nil {
		t.Fatal(err)
	}
	retrieval := wiki.Actor{ProjectID: state.Project, APIKeyID: state.APIKey, WorkspaceID: state.Workspace, ChatID: state.Chat, TurnID: state.Turn, ClaimToken: claim.Token, Fence: claim.Fence}
	for _, source := range state.Sources {
		document, readErr := service.ReadSource(ctx, retrieval, map[string]any{"file_id": source.ID})
		if readErr != nil || document.Content != source.Content {
			t.Fatalf("exact source %v %v", document, readErr)
		}
	}
	var category string
	if err = pool.QueryRow(ctx, `SELECT id FROM wiki_categories WHERE workspace_id=$1`, state.Workspace).Scan(&category); err != nil {
		t.Fatal(err)
	}
	created, err := service.MutateArtifact(ctx, retrieval, "create", map[string]any{"mutation_id": usage.ID("wmut_"), "path": "artifacts/combined.md", "content": "# Combined\nAlpha fact: 17. Source: " + state.Sources["alpha"].Path + "\nBeta fact: 29. Source: " + state.Sources["beta"].Path + "\n"})
	if err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(created)
	var artifact wiki.Artifact
	if err = json.Unmarshal(encoded, &artifact); err != nil {
		t.Fatal(err)
	}
	crossRejectInvalidArtifactContent(t, ctx, pool, service, retrieval, artifact)
	if _, err = service.Execute(ctx, retrieval, "wiki_request_artifact_reference", map[string]any{"mutation_id": usage.ID("wmut_"), "artifact_id": artifact.ID, "category_id": category, "expected_revision": artifact.Revision, "description": "Combined facts"}); err != nil {
		t.Fatal(err)
	}
	single, err := service.MutateArtifact(ctx, retrieval, "create", map[string]any{"mutation_id": usage.ID("wmut_"), "path": "artifacts/only-alpha.md", "content": "# Alpha only\nSource: " + state.Sources["alpha"].Path + "\n"})
	if err != nil {
		t.Fatal(err)
	}
	singleBytes, _ := json.Marshal(single)
	var singleArtifact wiki.Artifact
	if err = json.Unmarshal(singleBytes, &singleArtifact); err != nil {
		t.Fatal(err)
	}
	if _, err = service.Execute(ctx, retrieval, "wiki_request_artifact_reference", map[string]any{"mutation_id": usage.ID("wmut_"), "artifact_id": singleArtifact.ID, "category_id": category, "expected_revision": singleArtifact.Revision, "description": "Alpha only"}); err != nil {
		t.Fatal(err)
	}
	crossPHP(t, "references")
	syncID := crossPHP(t, "stage")
	if _, err = service.ReadSource(ctx, retrieval, map[string]any{"file_id": state.Sources["alpha"].ID}); err == nil {
		t.Fatal("withdrawn source remains readable")
	}
	run(syncID)
	updated, err := service.ReadArtifact(ctx, retrieval, map[string]any{"artifact_id": artifact.ID})
	if err != nil {
		t.Fatal(err)
	}
	encoded, _ = json.Marshal(updated)
	if strings.Contains(string(encoded), state.Sources["alpha"].ID) || !strings.Contains(string(encoded), state.Sources["beta"].ID) {
		t.Fatalf("artifact cleanup mismatch: %s", encoded)
	}
	fs, err := service.Filesystem(retrieval)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = fs.ReadAll(ctx, state.Sources["alpha"].Handle); fakesystem.ManagedCode(err) != "not_found" {
		t.Fatalf("deleted FFS RAW survives: %v", err)
	}
	if _, err = service.ReadArtifact(ctx, retrieval, map[string]any{"artifact_id": singleArtifact.ID}); err == nil {
		t.Fatal("deleted nonempty artifact projection remains live")
	}
	var staleReference int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM wiki_category_entries WHERE target_id=$1`, singleArtifact.ID).Scan(&staleReference); err != nil || staleReference != 0 {
		t.Fatalf("deleted artifact reference survived: %d %v", staleReference, err)
	}
	var eventCount, invocationCount int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM wiki_webhook_events WHERE workspace_id=$1`, state.Workspace).Scan(&eventCount); err != nil || eventCount != 5 {
		t.Fatalf("event count=%d err=%v", eventCount, err)
	}
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM ai_invocations WHERE workspace_id=$1`, state.Workspace).Scan(&invocationCount); err != nil || int64(invocationCount) != calls.Load() {
		t.Fatalf("invocations=%d calls=%d error=%v", invocationCount, calls.Load(), err)
	}
	var lifecycle string
	if err = pool.QueryRow(ctx, `SELECT lifecycle FROM wiki_sources WHERE id=$1`, state.Sources["alpha"].ID).Scan(&lifecycle); err != nil || lifecycle != "deleted" {
		t.Fatalf("source lifecycle=%s err=%v", lifecycle, err)
	}
	t.Logf("Actual FFS/Laravel/Go flow: two native uploads, inbox/reclassification, artifact CAS/reference, staging, sync/outbox; %d fake-provider HTTP calls, %d durable events", calls.Load(), eventCount)
}

func crossSystemPrompt(messages []crossMessage) string {
	for _, message := range messages {
		if message.Role == "system" {
			return message.Content
		}
	}

	return ""
}

func crossProposalSlot(model string, models [3]string) int {
	for slot, configuredModel := range models {
		if model == configuredModel {
			return slot
		}
	}

	return -1
}

func crossSourceForContent(state crossState, content string) (crossSource, bool) {
	for _, source := range state.Sources {
		if source.Content == content {
			return source, true
		}
	}

	return crossSource{}, false
}

func crossBoundInboxSource(state crossState, metadata crossInboxMetadata, content string) bool {
	if len(metadata.SummaryDescription) != 0 || metadata.SourceRevision <= 0 {
		return false
	}
	for _, source := range state.Sources {
		if source.ID != metadata.FileID || source.Content != content {
			continue
		}
		checksum := sha256.Sum256([]byte(content))
		return metadata.SourceChecksum == hex.EncodeToString(checksum[:])
	}

	return false
}

func crossToolsMatch(tools []crossProviderTool, names ...string) bool {
	if len(tools) != len(names) {
		return false
	}
	for index, name := range names {
		if tools[index].Type != "function" || tools[index].Function.Name != name {
			return false
		}
	}

	return true
}

func crossPHP(t *testing.T, command string) string {
	t.Helper()
	output, err := exec.Command("php", os.Getenv("WIKI_SMOKE_FIXTURES"), command).CombinedOutput()
	if err != nil {
		t.Fatalf("PHP %s: %v: %s", command, err, output)
	}
	return strings.TrimSpace(string(output))
}
