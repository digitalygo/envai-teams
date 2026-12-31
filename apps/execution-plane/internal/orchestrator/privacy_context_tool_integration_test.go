package orchestrator_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/chat"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/chatcontext"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

type protectedPolicyKeySource struct{}

func (protectedPolicyKeySource) ActiveSigningKey(context.Context) (string, ed25519.PrivateKey, error) {
	return "synthetic-pii-policy-test", ed25519.NewKeyFromSeed(bytes.Repeat([]byte{9}, ed25519.SeedSize)), nil
}

type protectedPolicyProvider struct {
	mu        sync.Mutex
	responses []orchestrator.ProviderResponse
	messages  [][]orchestrator.Message
}

func (p *protectedPolicyProvider) Chat(_ context.Context, _ string, messages []orchestrator.Message, _ []orchestrator.Tool) (orchestrator.ProviderResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	i := len(p.messages)
	p.messages = append(p.messages, append([]orchestrator.Message(nil), messages...))
	if i >= len(p.responses) {
		return orchestrator.ProviderResponse{}, fmt.Errorf("unexpected provider request %d", i)
	}
	return p.responses[i], nil
}

func TestProtectedContextRetainedToolPIIProjectionAcrossCompletePurge(t *testing.T) {
	fixture := newPipelineFixture(t)
	ctx := context.Background()
	// Exercise the real HTTP client as well as the real dictionary store.
	// The loopback analyzer is deterministic and sees synthetic records only.
	type analysisPayload struct {
		Text       string            `json:"text"`
		Dictionary map[string]string `json:"dictionary"`
	}
	var captureMu sync.Mutex
	var capture []analysisPayload
	analyzerHTTP := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input analysisPayload
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/analyses" || r.Header.Get("Authorization") != "Bearer synthetic-test-token" || json.NewDecoder(r.Body).Decode(&input) != nil {
			http.Error(w, "invalid synthetic request", http.StatusBadRequest)
			return
		}
		captureMu.Lock()
		capture = append(capture, input)
		captureMu.Unlock()
		anonymized, delta, err := fixture.analyzer.Analyze(r.Context(), input.Text, input.Dictionary)
		if err != nil {
			http.Error(w, "synthetic analyzer error", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"results": []any{map[string]any{"input_id": "text", "anonymized_text": anonymized}}, "dictionary_delta": delta})
	}))
	defer analyzerHTTP.Close()
	analyzerClient, err := pii.NewClient(pii.ClientConfig{BaseURL: analyzerHTTP.URL, Token: "synthetic-test-token"})
	if err != nil {
		t.Fatal(err)
	}
	store, err := pii.NewPostgresStore(fixture.pool, pipelineKeyring(t), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	fixture.service, err = pii.NewService(analyzerClient, store)
	if err != nil {
		t.Fatal(err)
	}
	const tool = "pii_projection_fixture"
	const params = `{"type":"object","properties":{"name":{"type":"string"},"limit":{"type":"integer"}},"required":["name","limit"],"additionalProperties":false}`
	const policy = `{"input":{"/name":"required","/limit":"none"},"output":{"/response":"required","/maybe":"optional","/id":"none","/count":"none"}}`
	if _, err := fixture.pool.Exec(ctx, `INSERT INTO project_tools(id,project_id,name,kind,parameters,pii,timeout_seconds,created_at,updated_at) VALUES($1,$2,$3,'client',$4::jsonb,$5::jsonb,30,clock_timestamp(),clock_timestamp())`, usage.ID("twl_"), fixture.project, tool, params, policy); err != nil {
		t.Fatal(err)
	}
	fixture.resolver.team.Orchestrator.ExternalToolsEnabled = []orchestrator.ToolSpec{{Name: tool}}
	response := func(assistant orchestrator.AssistantMessage) orchestrator.ProviderResponse {
		return orchestrator.ProviderResponse{Message: assistant, PromptTokens: 10, CompletionTokens: 5, Model: "model_test"}
	}
	provider := &protectedPolicyProvider{responses: []orchestrator.ProviderResponse{
		response(orchestrator.AssistantMessage{Role: "assistant", ToolCalls: []orchestrator.ToolCall{{ID: "call_fixture_1", Name: tool, Arguments: `{"name":"Alice Researcher","limit":20}`}}}),
		response(orchestrator.AssistantMessage{Role: "assistant", Content: "First lookup complete."}),
		response(orchestrator.AssistantMessage{Role: "assistant", ToolCalls: []orchestrator.ToolCall{{ID: "call_fixture_2", Name: tool, Arguments: `{"name":"Bob Builder","limit":5}`}}}),
		response(orchestrator.AssistantMessage{Role: "assistant", Content: "Second lookup complete."}),
	}}
	create := func() *chat.Manager {
		runtime := orchestrator.NewRuntime(fixture.resolver, provider, subagent.Config{SubagentDepth: 1})
		runtime.SetJournal(fixture.journal)
		runtime.SetPIIService(fixture.service)
		runtime.SetClientToolsRegistry(clienttools.NewRegistry(fixture.pool))
		return chat.NewManager(runtime, fixture.resolver, chat.Config{
			PIIService: fixture.service, ContextStore: chatcontext.NewStore(fixture.pool),
			RequestSigner:     clienttools.NewSigner(protectedPolicyKeySource{}),
			MaxBufferedEvents: 128, HeartbeatInterval: time.Hour,
		})
	}
	authCtx := auth.WithIdentity(ctx, auth.Identity{ProjectID: fixture.project, KeyID: fixture.apiKey})
	manager := create()
	current, err := manager.GetOrCreate(ctx, fixture.project, fixture.workspace, fixture.chat)
	if err != nil {
		t.Fatal(err)
	}
	if err = current.StartAnonymizedTurn(authCtx, "OLD_USER_SENTINEL Alice Researcher", nil, nil); err != nil {
		t.Fatal(err)
	}
	firstRequest := pipelineWaitEvent(t, current, orchestrator.EventAgentToolRequest)
	callID, _ := firstRequest.Payload["call_id"].(string)
	if callID == "" || firstRequest.Payload["signature"] == nil {
		t.Fatal("missing authorized signed client request")
	}
	firstArgs, _ := json.Marshal(firstRequest.Payload["args"])
	if !strings.Contains(string(firstArgs), "Alice Researcher") || !strings.Contains(string(firstArgs), `"limit":20`) {
		t.Fatal("local invocation did not preserve authorized query and typed limit")
	}
	firstOut := `{"response":"FIRST_REQUIRED Alice Researcher","maybe":"FIRST_OPTIONAL Bob Builder","id":"FIRST_NONE carol@example.test","count":20}`
	if err = current.ResolveClientToolWithPII(callID, firstOut, false, fixture.apiKey, "", []string{"/maybe"}); err != nil {
		t.Fatal(err)
	}
	terminal := pipelineWaitEvent(t, current, orchestrator.EventTurnCompleted)
	snapshot, err := current.ProtectedContextSnapshot(ctx, *terminal.TurnID)
	if err != nil {
		t.Fatalf("first snapshot unavailable: %v", err)
	}
	old, err := json.Marshal(snapshot.Messages)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(old), "FIRST_REQUIRED Alice Researcher") || strings.Contains(string(old), "FIRST_OPTIONAL Bob Builder") || !strings.Contains(string(old), "FIRST_NONE carol@example.test") {
		t.Fatal("first snapshot failed required/optional/none projection")
	}
	if snapshot.SourceSeq <= 0 {
		t.Fatal("missing certified event cursor")
	}
	manager.Close()
	// Synthetic complete retention purge; no real user data.
	for _, q := range []string{
		`DELETE FROM pii_dictionary_turns WHERE chat_id=$1`,
		`DELETE FROM pii_dictionary_scopes WHERE chat_id=$1`,
		`DELETE FROM chat_contexts WHERE chat_id=$1`,
	} {
		if _, err = fixture.pool.Exec(ctx, q, fixture.chat); err != nil {
			t.Fatal(err)
		}
	}
	manager = create()
	defer manager.Close()
	current, err = manager.GetOrCreate(ctx, fixture.project, fixture.workspace, fixture.chat)
	if err != nil {
		t.Fatal(err)
	}
	fixture.analyzer.mu.Lock()
	fixture.analyzer.texts = nil
	fixture.analyzer.mu.Unlock()
	captureMu.Lock()
	capture = nil
	captureMu.Unlock()
	inputID, turnID := usage.ID("cmi_"), usage.ID("cmpl_")
	msg := "NEW_USER_SENTINEL Bob Builder"
	if _, err = fixture.pool.Exec(ctx, `INSERT INTO chat_message_inputs(id,project_id,api_key_id,workspace_id,chat_id,idempotency_key,payload_hash,turn_id,message,prepared_input,manifest,retention_days,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$1,repeat('b',64),$6,$7,$7,'[]'::jsonb,14,clock_timestamp(),clock_timestamp())`, inputID, fixture.project, fixture.apiKey, fixture.workspace, fixture.chat, turnID, msg); err != nil {
		t.Fatal(err)
	}
	prepared := &attachments.Prepared{ProjectID: fixture.project, APIKeyID: fixture.apiKey, InputID: inputID, TurnID: turnID, Message: msg, Input: msg, Anonymize: true}
	resume := snapshot.SourceSeq + 10
	if err = current.StartAnonymizedTurnWithProtectedContext(authCtx, msg, nil, prepared, false, true, "", "", 0, &snapshot, resume); err != nil {
		t.Fatal(err)
	}
	secondRequest := pipelineWaitEvent(t, current, orchestrator.EventAgentToolRequest)
	callID, _ = secondRequest.Payload["call_id"].(string)
	if callID == "" || secondRequest.Payload["signature"] == nil {
		t.Fatal("missing second signed call")
	}
	secondOut := `{"response":"SECOND_REQUIRED Alice Researcher","maybe":"SECOND_OPTIONAL Bob Builder","id":"SECOND_NONE carol@example.test","count":5}`
	// No optional override: the first invocation's opt-in must not persist.
	if err = current.ResolveClientToolWithPII(callID, secondOut, false, fixture.apiKey, "", nil); err != nil {
		t.Fatal(err)
	}
	pipelineWaitEvent(t, current, orchestrator.EventTurnCompleted)
	next, err := current.ProtectedContextSnapshot(ctx, turnID)
	if err != nil {
		t.Fatal(err)
	}
	if next.SourceSeq <= resume {
		t.Fatalf("cursor did not advance: %d <= %d", next.SourceSeq, resume)
	}
	fixture.analyzer.mu.Lock()
	analyzed := append([]string(nil), fixture.analyzer.texts...)
	fixture.analyzer.mu.Unlock()
	captureMu.Lock()
	seenOldDictionary := false
	for _, request := range capture {
		if request.Dictionary["[FULLNAME_1]"] == "Alice Researcher" {
			seenOldDictionary = true
		}
		if strings.Contains(request.Text, "OLD_USER_SENTINEL") || strings.Contains(request.Text, "FIRST_") || strings.Contains(request.Text, "SECOND_OPTIONAL") || strings.Contains(request.Text, "SECOND_NONE") {
			t.Fatal("wire sent historical or unselected tool text to analyzer")
		}
	}
	captureMu.Unlock()
	if !seenOldDictionary {
		t.Fatal("private analyzer failed to receive the prior chat dictionary as separate metadata")
	}
	for _, text := range analyzed {
		if strings.Contains(text, "OLD_USER_SENTINEL") || strings.Contains(text, "FIRST_") || strings.Contains(text, "SECOND_OPTIONAL") || strings.Contains(text, "SECOND_NONE") {
			t.Fatal("analyzer reprocessed old or unselected tool content")
		}
	}
	provider.mu.Lock()
	defer provider.mu.Unlock()
	if len(provider.messages) != 4 {
		t.Fatalf("provider calls=%d want 4", len(provider.messages))
	}
	last, _ := json.Marshal(provider.messages[3])
	final := string(last)
	for _, want := range []string{"OLD_USER_SENTINEL [FULLNAME_1]", "NEW_USER_SENTINEL [FULLNAME_2]", "FIRST_REQUIRED [FULLNAME_1]", "FIRST_OPTIONAL [FULLNAME_2]", "FIRST_NONE carol@example.test", "SECOND_REQUIRED [FULLNAME_1]", "SECOND_OPTIONAL Bob Builder", "SECOND_NONE carol@example.test"} {
		if !strings.Contains(final, want) {
			t.Fatalf("missing protected projection marker: %s", want)
		}
	}
	for _, forbidden := range []string{"OLD_USER_SENTINEL Alice Researcher", "NEW_USER_SENTINEL Bob Builder", "FIRST_REQUIRED Alice Researcher", "FIRST_OPTIONAL Bob Builder", "SECOND_REQUIRED Alice Researcher"} {
		if strings.Contains(final, forbidden) {
			t.Fatalf("required field leaked: %s", forbidden)
		}
	}
}
