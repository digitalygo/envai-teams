package wiki_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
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
	Role    string `json:"role"`
	Content string `json:"content"`
	Calls   []struct {
		ID       string `json:"id"`
		Function struct {
			Name string `json:"name"`
		} `json:"function"`
	} `json:"tool_calls"`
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
		var request struct {
			Messages []crossMessage `json:"messages"`
		}
		if json.NewDecoder(r.Body).Decode(&request) != nil || len(request.Messages) < 2 {
			fail("bad chat request")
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
		supervisor := strings.Contains(request.Messages[0].Content, "maintenance supervisor")
		outbox := strings.Contains(request.Messages[0].Content, "wiki outbox team")
		switch {
		case supervisor && lastTool == "":
			name = "delegate_task"
			args = map[string]any{"file_id": assignment.ID, "background": false}
		case supervisor:
		case !outbox && lastTool == "":
			name = "wiki_read_source"
			args = map[string]any{"file_id": assignment.ID}
		case !outbox && lastTool == "wiki_read_source":
			if assignment.CategoryID == "" {
				name = "wiki_create_category_with_raw"
				args = map[string]any{"file_id": assignment.ID, "name": "Facts", "description": "Synthetic integration facts", "entry_description": "Source fact"}
			} else {
				name = "wiki_upsert_raw_reference"
				args = map[string]any{"file_id": assignment.ID, "category_id": assignment.CategoryID, "description": "Source fact"}
			}
		case !outbox && (lastTool == "wiki_create_category_with_raw" || lastTool == "wiki_upsert_raw_reference"):
			name = "wiki_confirm_inbox_file"
			args = map[string]any{"path": assignment.Path}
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
		_ = json.NewEncoder(w).Encode(map[string]any{"id": fmt.Sprintf("chat-%d", calls.Load()), "model": "fixture", "choices": []any{map[string]any{"message": message, "finish_reason": "stop"}}, "usage": map[string]any{"prompt_tokens": 1, "completion_tokens": 1, "cost": 0.001}})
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
	worker := &wiki.Worker{Queue: queue, Service: service, Runner: &orchestrator.ManagedRunner{Provider: chatProvider, Wiki: service, Queue: queue, SupervisorModel: "fixture-supervisor", SubagentModel: "fixture-subagent"}}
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

func crossPHP(t *testing.T, command string) string {
	t.Helper()
	output, err := exec.Command("php", os.Getenv("WIKI_SMOKE_FIXTURES"), command).CombinedOutput()
	if err != nil {
		t.Fatalf("PHP %s: %v: %s", command, err, output)
	}
	return strings.TrimSpace(string(output))
}
