package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/completions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/decisions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/fakesystem"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/testredis"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/wiki"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/pashagolub/pgxmock/v4"
)

type privacyTestStore struct {
	mu       sync.Mutex
	scope    map[string]string
	turns    map[string]pii.Snapshot
	revision int64
}

func newPrivacyTestStore() *privacyTestStore {
	return &privacyTestStore{scope: map[string]string{}, turns: map[string]pii.Snapshot{}}
}

func (s *privacyTestStore) Begin(ctx context.Context, scope pii.Scope, claim pii.Claim, seed map[string]string) (pii.Snapshot, error) {
	if err := ctx.Err(); err != nil {
		return pii.Snapshot{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if saved, ok := s.turns[claim.TurnID]; ok {
		return saved, nil
	}
	for key, value := range seed {
		if existing, ok := s.scope[key]; ok && existing != value {
			return pii.Snapshot{}, pii.ErrDictionaryConflict
		}
		s.scope[key] = value
	}
	if s.revision == 0 {
		s.revision = 1
	}
	snapshot := pii.Snapshot{TurnID: claim.TurnID, Dictionary: copyPrivacyMap(s.scope), Delta: map[string]string{}, Seed: copyPrivacyMap(s.scope), Revision: s.revision, TurnRevision: 1}
	s.turns[claim.TurnID] = snapshot
	return snapshot, nil
}

func (s *privacyTestStore) SaveFiles(ctx context.Context, scope pii.Scope, claim pii.Claim, expected pii.Snapshot, dictionary, delta map[string]string) (pii.Snapshot, error) {
	return s.Save(ctx, scope, claim, expected, dictionary, delta)
}

func (s *privacyTestStore) Save(ctx context.Context, scope pii.Scope, claim pii.Claim, expected pii.Snapshot, dictionary, delta map[string]string) (pii.Snapshot, error) {
	if err := ctx.Err(); err != nil {
		return pii.Snapshot{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	current, ok := s.turns[claim.TurnID]
	if !ok || current.Revision != expected.Revision || current.TurnRevision != expected.TurnRevision {
		return pii.Snapshot{}, pii.ErrRevision
	}
	for key, value := range delta {
		s.scope[key] = value
		current.Delta[key] = value
	}
	if !maps.Equal(s.scope, dictionary) {
		return pii.Snapshot{}, pii.ErrDictionaryConflict
	}
	s.revision++
	current.Dictionary = copyPrivacyMap(s.scope)
	current.Delta = copyPrivacyMap(current.Delta)
	current.Revision = s.revision
	current.TurnRevision++
	s.turns[claim.TurnID] = current
	return current, nil
}

func (s *privacyTestStore) Recover(ctx context.Context, scope pii.Scope, turnID string) (pii.Snapshot, error) {
	if err := ctx.Err(); err != nil {
		return pii.Snapshot{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if turnID == "" {
		if s.revision == 0 {
			return pii.Snapshot{}, pii.ErrNotFound
		}
		return pii.Snapshot{Dictionary: copyPrivacyMap(s.scope), Delta: map[string]string{}, Seed: map[string]string{}, Revision: s.revision}, nil
	}
	snapshot, ok := s.turns[turnID]
	if !ok {
		return pii.Snapshot{}, pii.ErrNotFound
	}
	return snapshot, nil
}

func (s *privacyTestStore) Fork(ctx context.Context, source, destination pii.Scope) (pii.Snapshot, error) {
	if err := ctx.Err(); err != nil {
		return pii.Snapshot{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.revision == 0 {
		return pii.Snapshot{}, pii.ErrNotFound
	}
	return pii.Snapshot{Dictionary: copyPrivacyMap(s.scope), Delta: map[string]string{}, Seed: map[string]string{}, Revision: 1}, nil
}

func copyPrivacyMap(source map[string]string) map[string]string {
	result := make(map[string]string, len(source))
	for key, value := range source {
		result[key] = value
	}
	return result
}

type privacyHTTPAnalysisRequest struct {
	Text       string            `json:"text"`
	Dictionary map[string]string `json:"dictionary"`
}

type privacyHTTPAnalysisResponse struct {
	Results []struct {
		InputID        string `json:"input_id"`
		AnonymizedText string `json:"anonymized_text"`
		Statistics     struct {
			PlaceholderCount int `json:"placeholder_count"`
		} `json:"statistics"`
	} `json:"results"`
	DictionaryDelta map[string]string `json:"dictionary_delta"`
}

func privacyHTTPServer(t *testing.T, mode ...string) *httptest.Server {
	t.Helper()
	selectedMode := "success"
	if len(mode) > 0 {
		selectedMode = mode[0]
	}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if selectedMode == "error" {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"code":"unavailable"}`))
			return
		}
		var request privacyHTTPAnalysisRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		text := request.Text
		delta := map[string]string{}
		for _, replacement := range []struct {
			original string
			token    string
		}{
			{original: "alice@example.test", token: "[EMAIL_1]"},
			{original: "Alice Researcher", token: "[FULLNAME_1]"},
		} {
			if !strings.Contains(text, replacement.original) {
				continue
			}
			if request.Dictionary[replacement.token] != replacement.original {
				delta[replacement.token] = replacement.original
			}
			text = strings.ReplaceAll(text, replacement.original, replacement.token)
		}
		response := privacyHTTPAnalysisResponse{DictionaryDelta: delta}
		response.Results = append(response.Results, struct {
			InputID        string `json:"input_id"`
			AnonymizedText string `json:"anonymized_text"`
			Statistics     struct {
				PlaceholderCount int `json:"placeholder_count"`
			} `json:"statistics"`
		}{InputID: "text", AnonymizedText: text})
		response.Results[0].Statistics.PlaceholderCount = strings.Count(text, "[EMAIL_1]") + strings.Count(text, "[FULLNAME_1]")
		_ = json.NewEncoder(w).Encode(response)
	}))
}

type privacyCaptureProvider struct {
	mu       sync.Mutex
	messages []Message
	tools    []Tool
	response ProviderResponse
	calls    int
}

func (p *privacyCaptureProvider) Chat(_ context.Context, _ string, messages []Message, tools []Tool) (ProviderResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls++
	p.messages = append([]Message(nil), messages...)
	p.tools = append([]Tool(nil), tools...)
	return p.response, nil
}

type privacySigningCapture struct {
	payload string
}

func (s *privacySigningCapture) Sign(_ context.Context, payload []byte) (string, string, error) {
	s.payload = string(payload)
	return "signature", "key_1", nil
}

func TestPrivacyProviderProtectsCapturedPayloadsAndResponseArguments(t *testing.T) {
	server := privacyHTTPServer(t)
	defer server.Close()
	analyzer, err := pii.NewClient(pii.ClientConfig{BaseURL: server.URL, Token: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	service, err := pii.NewService(analyzer, newPrivacyTestStore())
	if err != nil {
		t.Fatal(err)
	}
	turn, err := service.Begin(context.Background(), pii.Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}, pii.Claim{TurnID: "cmpl_1", APIKeyID: "key_1", Token: "claim_1", Fence: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = turn.Text(context.Background(), "alice@example.test"); err != nil {
		t.Fatal(err)
	}
	provider := &privacyCaptureProvider{response: ProviderResponse{Message: AssistantMessage{Role: "assistant", Content: "Contact alice@example.test", ToolCalls: []ToolCall{{ID: "call_1", Name: "send_email", Arguments: `{"to":"alice@example.test","alice@example.test":"memo","items":["alice@example.test",null,true]}`}}}}}
	protected := wrapPrivacyProvider(provider, turn)
	response, err := protected.Chat(withDisplayPrivacyBinding(pii.WithTurn(context.Background(), turn), turn.Scope().ProjectID, turn.Scope().ProjectID), "model", []Message{{Role: "user", Content: "alice@example.test"}}, []Tool{{Name: "send_email", Kind: ToolKindClient, PII: clienttools.PIIPolicy{Input: clienttools.PIIFields{"/to": clienttools.PIIRequired, "/items/*": clienttools.PIIRequired}}, Description: "Send to alice@example.test", Parameters: map[string]any{"type": "object", "properties": map[string]any{"recipient": map[string]any{"type": "string", "description": "alice@example.test"}}, "$defs": map[string]any{"payload": map[string]any{"type": "string", "description": "alice@example.test"}}}}})
	if err != nil {
		t.Fatal(err)
	}
	provider.mu.Lock()
	messages := append([]Message(nil), provider.messages...)
	tools := append([]Tool(nil), provider.tools...)
	provider.mu.Unlock()
	if len(messages) != 1 || strings.Contains(messages[0].Content, "alice@example.test") || !strings.Contains(messages[0].Content, "[EMAIL_1]") {
		t.Fatalf("captured provider messages = %+v", messages)
	}
	if len(tools) != 1 || tools[0].Description != "Send to alice@example.test" {
		t.Fatalf("captured tool = %+v", tools)
	}
	properties := tools[0].Parameters["properties"].(map[string]any)
	if _, ok := properties["recipient"]; !ok {
		t.Fatalf("captured property names = %+v", properties)
	}
	if properties["recipient"].(map[string]any)["description"] != "alice@example.test" {
		t.Fatalf("captured property schema = %+v", properties["recipient"])
	}
	if response.Message.Content != "Contact alice@example.test" {
		t.Fatalf("provider response display content = %q, want authenticated display text preserved", response.Message.Content)
	}
	if strings.Contains(response.Message.ToolCalls[0].Arguments, `"to":"alice@example.test"`) || !strings.Contains(response.Message.ToolCalls[0].Arguments, "[EMAIL_1]") {
		t.Fatalf("provider proposal changed before tool dispatch: %+v", response.Message)
	}
	outbound, err := protectExternalToolCall(context.Background(), turn, response.Message.ToolCalls[0])
	if err != nil || !strings.Contains(outbound.Arguments, `"to":"alice@example.test"`) {
		t.Fatalf("outbound tool arguments were not protected: %+v err=%v", outbound, err)
	}
	if provider.calls != 1 {
		t.Fatalf("provider calls=%d, want 1", provider.calls)
	}
	signer := &privacySigningCapture{}
	broker := clienttools.NewBroker(signer, "cmpl_1")
	requestEvents := make(chan map[string]any, 1)
	resolution := make(chan error, 1)
	go func() {
		payload := <-requestEvents
		resolution <- broker.Resolve(payload["call_id"].(string), `{"sent":true}`, false)
	}()
	_, _, err = broker.Request(context.Background(), clienttools.Definition{Name: "send_email", Timeout: time.Second}, json.RawMessage(outbound.Arguments), func(eventType string, payload map[string]any) error {
		if eventType == clienttools.EventToolRequest {
			requestEvents <- payload
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = <-resolution; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(signer.payload, "alice@example.test") {
		t.Fatalf("signed authorized local payload missing original: %s", signer.payload)
	}
}

func TestPrivacyClaimHooksAndFailureCancellation(t *testing.T) {
	runtime := newTestRuntime(&fakeResolver{team: testTeam(PermissionSet{}), defaults: map[string]string{RoleOrchestrator: "model"}}, newFakeProvider(nil, nil))
	claim := &completions.Claim{ProtocolVersion: 3, TurnID: "cmpl_1", Token: "claim_1", Fence: 1}
	runtime.SetTurnAdmission(func(context.Context, CompletionRequest) (*completions.Claim, error) {
		return claim, nil
	})
	accepted, err := runtime.AcceptTurn(context.Background(), CompletionRequest{ProtocolVersion: 3, CompletionID: "cmpl_1"})
	if err != nil || accepted != claim {
		t.Fatalf("claim=%+v error=%v", accepted, err)
	}
	if err = runtime.RenewClaim(context.Background(), nil); !errors.Is(err, completions.ErrTurnClaim) {
		t.Fatalf("nil claim renewal error=%v", err)
	}
	if err = runtime.RenewClaim(context.Background(), claim); err != nil {
		t.Fatalf("memory admission renewal error=%v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	lifecycle := newTurnLifecycle(ctx, &EventBuffer{}, &Completion{ID: "cmpl_1"})
	state := &turnState{lifecycle: lifecycle, cancel: cancel}
	state.failPrivacy()
	lifecycle.mu.Lock()
	intent := lifecycle.intent
	lifecycle.mu.Unlock()
	if ctx.Err() == nil || intent == nil || intent.code != "pii_protection_failed" {
		t.Fatalf("privacy failure context=%v intent=%+v", ctx.Err(), intent)
	}
}

func TestPrivacyProviderRejectsUnsafeJSONNumbersBeforeProvider(t *testing.T) {
	server := privacyHTTPServer(t)
	defer server.Close()
	analyzer, err := pii.NewClient(pii.ClientConfig{BaseURL: server.URL, Token: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	service, err := pii.NewService(analyzer, newPrivacyTestStore())
	if err != nil {
		t.Fatal(err)
	}
	turn, err := service.Begin(context.Background(), pii.Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}, pii.Claim{TurnID: "cmpl_1", APIKeyID: "key_1", Token: "claim_1", Fence: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	provider := &privacyCaptureProvider{}
	protected := wrapPrivacyProvider(provider, turn)
	_, err = protected.Chat(pii.WithTurn(context.Background(), turn), "model", []Message{{Role: "tool", Content: "result", ToolCalls: []ToolCall{{ID: "call_1", Name: "lookup", Arguments: `{"phone":1234567890}`}}}}, nil)
	if err != nil || provider.calls != 1 || provider.messages[0].ToolCalls[0].Arguments != `{"phone":1234567890}` {
		t.Fatalf("none numeric must remain exact: %v", err)
	}
}

func TestLocalFilesystemReferencesResolveOnlyKnownPlaceholders(t *testing.T) {
	server := privacyHTTPServer(t)
	defer server.Close()
	analyzer, err := pii.NewClient(pii.ClientConfig{BaseURL: server.URL, Token: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	service, err := pii.NewService(analyzer, newPrivacyTestStore())
	if err != nil {
		t.Fatal(err)
	}
	turn, err := service.Begin(context.Background(), pii.Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}, pii.Claim{TurnID: "cmpl_1", APIKeyID: "key_1", Token: "claim_1", Fence: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = turn.Text(context.Background(), "alice@example.test"); err != nil {
		t.Fatal(err)
	}
	masked := ToolCall{Name: "read", Arguments: `{"path":"/wiki/[EMAIL_1]/report.md"}`}
	resolved, err := resolveLocalToolReferences(turn, masked)
	if err != nil || !strings.Contains(resolved.Arguments, "/wiki/alice@example.test/report.md") {
		t.Fatalf("resolved=%+v error=%v", resolved, err)
	}
	clientCall := ToolCall{Name: "send_email", Arguments: masked.Arguments}
	unchanged, err := resolveLocalToolReferences(turn, clientCall)
	if err != nil || unchanged.Arguments != masked.Arguments {
		t.Fatalf("client tool arguments resolved: %+v error=%v", unchanged, err)
	}
	searchCall := ToolCall{Name: "wiki_search_artifacts", Arguments: `{"query":"search [EMAIL_1]"}`}
	unchanged, err = resolveLocalToolReferences(turn, searchCall)
	if err != nil || unchanged.Arguments != searchCall.Arguments {
		t.Fatalf("wiki search query was deanonymized: %+v error=%v", unchanged, err)
	}
	writeCall := ToolCall{Name: "write", Arguments: `{"path":"/wiki/[EMAIL_1]/draft.md","content":"[EMAIL_1]"}`}
	resolvedWrite, err := resolveLocalToolReferences(turn, writeCall)
	if err != nil || !strings.Contains(resolvedWrite.Arguments, "/wiki/alice@example.test/draft.md") || !strings.Contains(resolvedWrite.Arguments, `"content":"[EMAIL_1]"`) {
		t.Fatalf("write path/content resolution = %+v error=%v", resolvedWrite, err)
	}
	externalURL := ToolCall{Name: "read", Arguments: `{"path":"https://example.test/[EMAIL_1]"}`}
	unchanged, err = resolveLocalToolReferences(turn, externalURL)
	if err != nil || unchanged.Arguments != externalURL.Arguments {
		t.Fatalf("external URL was deanonymized: %+v error=%v", unchanged, err)
	}
	masked.Arguments = `{"path":"/wiki/[EMAIL_2]/report.md"}`
	if _, err = resolveLocalToolReferences(turn, masked); !errors.Is(err, pii.ErrPlaceholder) {
		t.Fatalf("unknown local reference error = %v", err)
	}
}

func TestRuntimeAcceptTurnSelectsProtectedInputAdmission(t *testing.T) {
	mock, err := pgxmock.NewPool()
	if err != nil {
		t.Fatal(err)
	}
	defer mock.Close()
	spool, err := usage.NewSpool(testredis.Options(t), "privacy:protected-admission")
	if err != nil {
		t.Fatal(err)
	}
	defer spool.Close()
	runtime := newTestRuntime(&fakeResolver{team: testTeam(PermissionSet{}), defaults: map[string]string{RoleOrchestrator: "model"}}, newFakeProvider(nil, nil))
	runtime.SetJournal(&completions.Journal{DB: mock, Spool: spool})
	request := CompletionRequest{ProtocolVersion: 3, ProjectID: "prj_1", APIKeyID: "key_1", WorkspaceID: "wsp_1", ChatID: "cht_1", TeamID: "team_1", CompletionID: "cmpl_1", InputID: "input_1", Anonymize: true, ContextSnapshot: []byte(`[{"role":"user","content":"raw PII must not be persisted"}]`)}
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT id FROM chats WHERE id=$1 AND project_id=$2 AND workspace_id=$3 AND team_id=$4 AND deleted_at IS NULL FOR UPDATE`)).WithArgs(request.ChatID, request.ProjectID, request.WorkspaceID, request.TeamID).WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(request.ChatID))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT k.id FROM api_keys k JOIN projects p ON p.id=k.project_id JOIN companies co ON co.id=p.company_id WHERE k.id=$1 AND k.project_id=$2 AND k.revoked_at IS NULL AND (k.expires_at IS NULL OR k.expires_at>clock_timestamp()) AND p.deleted_at IS NULL AND co.deleted_at IS NULL`)).WithArgs(request.APIKeyID, request.ProjectID).WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(request.APIKeyID))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT accepted_at,manifest,retention_days FROM chat_message_inputs WHERE id=$1 AND turn_id=$2 AND chat_id=$3 AND project_id=$4 AND api_key_id=$5 AND workspace_id=$6 AND snapshot_state='ready' FOR UPDATE`)).WithArgs(request.InputID, request.CompletionID, request.ChatID, request.ProjectID, request.APIKeyID, request.WorkspaceID).WillReturnRows(pgxmock.NewRows([]string{"accepted_at", "manifest", "retention_days"}).AddRow(nil, []byte("[]"), 14))
	mock.ExpectQuery("SELECT COALESCE").WithArgs(request.ChatID, request.ProjectID, request.WorkspaceID).WillReturnRows(pgxmock.NewRows([]string{"digest", "key", "pending", "context", "summary_consumed"}).AddRow("", "", false, nil, false))
	mock.ExpectExec(regexp.QuoteMeta(`UPDATE chat_message_inputs SET accepted_at=clock_timestamp(),updated_at=clock_timestamp() WHERE id=$1 AND project_id=$2 AND api_key_id=$3`)).WithArgs(request.InputID, request.ProjectID, request.APIKeyID).WillReturnResult(pgconn.NewCommandTag("UPDATE 1"))
	mock.ExpectExec(regexp.QuoteMeta(`INSERT INTO execution_turn_journal(turn_id,chat_id,project_id,api_key_id,workspace_id,team_id,claim_token,fence,lease_expires_at,status,started_at,completion_payload,execution_kind,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,$7,1,clock_timestamp()+interval '90 seconds','running',$8,$9,$10,clock_timestamp(),clock_timestamp())`)).WithArgs(request.CompletionID, request.ChatID, request.ProjectID, request.APIKeyID, request.WorkspaceID, request.TeamID, pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), "turn").WillReturnResult(pgconn.NewCommandTag("INSERT 0 1"))
	mock.ExpectExec(regexp.QuoteMeta(`INSERT INTO ai_usage_scopes(id,project_id,api_key_id,workspace_id,origin_type,origin_id,chat_id,status,revision,created_at,updated_at) VALUES($1,$2,$3,$4,'turn',$5,$6,'open',1,clock_timestamp(),clock_timestamp())`)).WithArgs(pgxmock.AnyArg(), request.ProjectID, request.APIKeyID, request.WorkspaceID, request.CompletionID, request.ChatID).WillReturnResult(pgconn.NewCommandTag("INSERT 0 1"))
	mock.ExpectExec("INSERT INTO completions").WithArgs(request.CompletionID, request.ProjectID, request.APIKeyID, request.WorkspaceID, request.ChatID, request.TeamID, nil, []byte("[]"), pgxmock.AnyArg(), (*time.Time)(nil), (*int64)(nil), pgxmock.AnyArg(), nil, StatusRunning, nil, (*string)(nil)).WillReturnResult(pgconn.NewCommandTag("INSERT 0 1"))
	mock.ExpectCommit()
	claim, err := runtime.AcceptTurn(context.Background(), request)
	if err != nil || claim == nil || claim.TurnID != request.CompletionID {
		t.Fatalf("claim=%+v error=%v", claim, err)
	}
	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestSubagentProviderReceivesProtectedIngressAndUnchangedModelOutput(t *testing.T) {
	server := privacyHTTPServer(t)
	defer server.Close()
	analyzer, err := pii.NewClient(pii.ClientConfig{BaseURL: server.URL, Token: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	service, err := pii.NewService(analyzer, newPrivacyTestStore())
	if err != nil {
		t.Fatal(err)
	}
	turn, err := service.Begin(context.Background(), pii.Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}, pii.Claim{TurnID: "cmpl_1", APIKeyID: "key_1", Token: "claim_1", Fence: 1}, map[string]string{"[EMAIL_1]": "alice@example.test"})
	if err != nil {
		t.Fatal(err)
	}
	delegate := func(context.Context, providerCall) (ProviderResponse, error) {
		return ProviderResponse{Message: AssistantMessage{Role: "assistant", ToolCalls: []ToolCall{{ID: "delegate_1", Name: "delegate_task", Arguments: `{"description":"Check address","prompt":"Look up alice@example.test","subagent_type":"researcher"}`}}}}, nil
	}
	provider := newFakeProvider([]providerHandler{delegate, respond("Summary complete")}, []providerHandler{respond("Found alice@example.test")})
	resolver := &fakeResolver{team: testTeam(PermissionSet{"read": true}, member("researcher", PermissionSet{"read": true})), defaults: map[string]string{RoleOrchestrator: "model", RoleSubagent: "model"}}
	runtime := newTestRuntime(resolver, provider)
	runtime.SetPIIService(service)
	request := testRequest("cht_1", testUser("check alice@example.test"))
	request.CompletionID = "cmpl_1"
	request.Anonymize = true
	request.PrivacyTurn = turn
	var events EventBuffer
	completion, err := runtime.ExecuteTurn(context.Background(), request, &events)
	if err != nil || completion.Status != StatusSucceeded {
		t.Fatalf("completion=%+v error=%v", completion, err)
	}
	if len(provider.ParentCalls()) != 2 || len(provider.ChildCalls()) != 1 {
		t.Fatal("provider call count changed")
	}
	if strings.Contains(provider.ParentCalls()[0].messages[1].Content, "alice@example.test") || !strings.Contains(provider.ParentCalls()[0].messages[1].Content, "[EMAIL_1]") {
		t.Fatal("raw user input crossed provider boundary")
	}
	if provider.ChildCalls()[0].messages[1].Content != "Look up alice@example.test" {
		t.Fatal("model-authored child prompt changed")
	}
	found := false
	for _, message := range provider.ParentCalls()[1].messages {
		if message.Role == "tool" && strings.Contains(message.Content, "Found alice@example.test") {
			found = true
		}
	}
	if !found {
		t.Fatal("model-authored child output changed")
	}
}

type privacyWikiDomain struct{}

func (privacyWikiDomain) Call(_ context.Context, _ wiki.Actor, action string, _ any, output any) error {
	switch action {
	case "get_category_index":
		*output.(*wiki.Index) = wiki.Index{Entries: []wiki.Entry{{ID: "entry_1", Description: "safe"}}, TotalCount: 1, ReturnedCount: 1, Revision: 1, IsComplete: true}
	case "list_categories":
		*output.(*wiki.Categories) = wiki.Categories{Categories: []wiki.Category{{ID: "category_1", Name: "Category", Description: "safe"}}, Revision: 1}
	default:
		return errors.New("unexpected wiki action")
	}
	return nil
}

type privacyFailDecisions struct{}

func (privacyFailDecisions) Decide(context.Context, decisions.Request) (decisions.Response, error) {
	return decisions.Response{}, ErrPrivacyBoundary
}

func TestDelegateResolvesOnlyMaskedSubagentTypeLocally(t *testing.T) {
	turn, closeServer := newPrivacyTurnForTest(t)
	defer closeServer()
	delegate := func(context.Context, providerCall) (ProviderResponse, error) {
		return ProviderResponse{Message: AssistantMessage{Role: "assistant", ToolCalls: []ToolCall{{
			ID:        "delegate_1",
			Name:      "delegate_task",
			Arguments: `{"description":"Review Alice Researcher","prompt":"Check Alice Researcher","subagent_type":"Alice Researcher"}`,
		}}}}, nil
	}
	provider := newFakeProvider([]providerHandler{delegate, respond("done")}, []providerHandler{respond("child result")})
	resolver := &fakeResolver{team: testTeam(PermissionSet{}, member("Alice Researcher", PermissionSet{"read": true})), defaults: map[string]string{RoleOrchestrator: "model", RoleSubagent: "model"}}
	runtime := newTestRuntime(resolver, provider)
	request := testRequest("cht_1", testUser("start delegation"))
	request.CompletionID = "cmpl_1"
	request.Anonymize = true
	request.PrivacyTurn = turn
	var events EventBuffer
	completion, err := runtime.ExecuteTurn(context.Background(), request, &events)
	if err != nil || completion.Status != StatusSucceeded || len(provider.ChildCalls()) != 1 {
		t.Fatalf("completion=%+v error=%v childCalls=%d", completion, err, len(provider.ChildCalls()))
	}
	for _, event := range events.Events() {
		if event.Type != EventAgentDelegated {
			continue
		}
		for _, key := range []string{"title", "task"} {
			value, _ := event.Payload[key].(string)
			if !strings.Contains(value, "Alice Researcher") {
				t.Fatalf("default none delegation metadata changed: %q", value)
			}
		}
	}
	for _, call := range provider.ChildCalls() {
		for _, message := range call.messages {
			if message.Role == "user" && message.Content != "Check Alice Researcher" {
				t.Fatal("model-authored prompt was reanalyzed")
			}
			if message.Role == "system" && strings.Contains(message.Content, "Alice Researcher") {
				t.Fatal("unprotected system input")
			}
		}
	}
}

func TestDelegateUnknownSubagentTypePlaceholderFailsClosed(t *testing.T) {
	turn, closeServer := newPrivacyTurnForTest(t)
	defer closeServer()
	provider := newFakeProvider([]providerHandler{func(context.Context, providerCall) (ProviderResponse, error) {
		return ProviderResponse{Message: AssistantMessage{Role: "assistant", ToolCalls: []ToolCall{{ID: "delegate_1", Name: "delegate_task", Arguments: `{"description":"Read report","prompt":"Read report","subagent_type":"[FULLNAME_9]"}`}}}}, nil
	}}, nil)
	resolver := &fakeResolver{team: testTeam(PermissionSet{}, member("researcher", PermissionSet{"read": true})), defaults: map[string]string{RoleOrchestrator: "model", RoleSubagent: "model"}}
	runtime := newTestRuntime(resolver, provider)
	request := testRequest("cht_1", testUser("start delegation"))
	request.CompletionID = "cmpl_1"
	request.Anonymize = true
	request.PrivacyTurn = turn
	var events EventBuffer
	completion, err := runtime.ExecuteTurn(context.Background(), request, &events)
	if !errors.Is(err, ErrPrivacyBoundary) || completion.Status != StatusFailed || len(provider.ChildCalls()) != 0 {
		t.Fatalf("completion=%+v error=%v childCalls=%d", completion, err, len(provider.ChildCalls()))
	}
	failed, ok := lastEventOfType(events.Events(), EventTurnFailed)
	if !ok || failed.Payload["code"] != "pii_protection_failed" {
		t.Fatalf("failure terminal=%+v", failed)
	}
}

func TestInTurnWikiDecisionPrivacyFailureStopsTheTurn(t *testing.T) {
	resolver := &fakeResolver{team: testTeam(PermissionSet{}), defaults: map[string]string{RoleOrchestrator: "model"}}
	runtime := newTestRuntime(resolver, newFakeProvider(nil, nil))
	runtime.SetWiki(&wiki.Service{Domain: privacyWikiDomain{}, Classifier: &wiki.Classifier{Provider: privacyFailDecisions{}}})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	lifecycle := newTurnLifecycle(ctx, &EventBuffer{}, &Completion{ID: "cmpl_1"})
	state := &turnState{rt: runtime, ctx: ctx, req: CompletionRequest{ProjectID: "prj_1", APIKeyID: "key_1", WorkspaceID: "wsp_1", ChatID: "cht_1", CompletionID: "cmpl_1", Claim: &completions.Claim{TurnID: "cmpl_1", ProjectID: "prj_1", APIKeyID: "key_1", Token: "claim_1", Fence: 1}}, turnID: "cmpl_1", lifecycle: lifecycle, cancel: cancel}
	result, isError := runtime.executeWikiTool(ctx, state, ToolCall{Name: "wiki_query_category_index", Arguments: `{"category_id":"category_1","query":"question"}`})
	lifecycle.mu.Lock()
	intent := lifecycle.intent
	lifecycle.mu.Unlock()
	if !isError || !strings.Contains(result, "pii_protection_failed") || ctx.Err() == nil || intent == nil || intent.code != "pii_protection_failed" {
		t.Fatalf("tool result=%q error=%v context=%v intent=%+v", result, isError, ctx.Err(), intent)
	}
}

func TestSubagentFilesystemLookupResolvesOnlyKnownLocalReferences(t *testing.T) {
	turnStore := &privacyTestStore{scope: map[string]string{}, turns: map[string]pii.Snapshot{}}
	server := privacyHTTPServer(t)
	defer server.Close()
	analyzer, err := pii.NewClient(pii.ClientConfig{BaseURL: server.URL, Token: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	service, err := pii.NewService(analyzer, turnStore)
	if err != nil {
		t.Fatal(err)
	}
	turn, err := service.Begin(context.Background(), pii.Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}, pii.Claim{TurnID: "cmpl_1", APIKeyID: "key_1", Token: "claim_1", Fence: 1}, map[string]string{"[EMAIL_1]": "alice@example.test"})
	if err != nil {
		t.Fatal(err)
	}
	filesystem := fakesystem.NewMemory("wsp_1")
	if err = filesystem.EnsureWorkspace(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err = filesystem.Write(context.Background(), "/artifact/alice@example.test/report.md", []byte("private report")); err != nil {
		t.Fatal(err)
	}
	delegate := func(context.Context, providerCall) (ProviderResponse, error) {
		return ProviderResponse{Message: AssistantMessage{Role: "assistant", ToolCalls: []ToolCall{{ID: "delegate_1", Name: "delegate_task", Arguments: `{"description":"Read report","prompt":"Read [EMAIL_1] report","subagent_type":"researcher"}`}}}}, nil
	}
	read := func(context.Context, providerCall) (ProviderResponse, error) {
		return ProviderResponse{Message: AssistantMessage{Role: "assistant", ToolCalls: []ToolCall{{ID: "read_1", Name: "read", Arguments: `{"path":"/artifact/[EMAIL_1]/report.md"}`}}}}, nil
	}
	provider := newFakeProvider([]providerHandler{delegate, respond("Report read")}, []providerHandler{read, respond("Found the report")})
	resolver := &fakeResolver{team: testTeam(PermissionSet{"read": true}, member("researcher", PermissionSet{"read": true})), defaults: map[string]string{RoleOrchestrator: "model", RoleSubagent: "model"}}
	runtime := newTestRuntime(resolver, provider)
	request := testRequest("cht_1", testUser("continue"))
	request.CompletionID = "cmpl_1"
	request.Anonymize = true
	request.PrivacyTurn = turn
	request.Filesystem = filesystem
	var events EventBuffer
	completion, err := runtime.ExecuteTurn(context.Background(), request, &events)
	if err != nil || completion.Status != StatusSucceeded {
		t.Fatalf("completion=%+v error=%v", completion, err)
	}
	var started, completed bool
	for _, event := range events.Events() {
		if event.Type == EventAgentToolStart && event.Payload["tool_name"] == "read" {
			args := event.Payload["args"].(map[string]any)
			if args["path"] != "/artifact/[EMAIL_1]/report.md" {
				t.Fatalf("wire path was deanonymized: %+v", args)
			}
			started = true
		}
		if event.Type == EventAgentToolComplete && event.Payload["result"] == "private report" {
			completed = true
		}
	}
	if !started || !completed {
		t.Fatalf("filesystem lookup did not resolve locally: events=%+v", events.Events())
	}
	for _, call := range provider.Calls() {
		for _, message := range call.messages {
			if strings.Contains(message.Content, "alice@example.test") {
				t.Fatalf("provider received original path: %+v", message)
			}
		}
	}
}

func TestSubagentUnknownPlaceholderStopsTheTurn(t *testing.T) {
	server := privacyHTTPServer(t)
	defer server.Close()
	analyzer, err := pii.NewClient(pii.ClientConfig{BaseURL: server.URL, Token: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	service, err := pii.NewService(analyzer, newPrivacyTestStore())
	if err != nil {
		t.Fatal(err)
	}
	turn, err := service.Begin(context.Background(), pii.Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}, pii.Claim{TurnID: "cmpl_1", APIKeyID: "key_1", Token: "claim_1", Fence: 1}, map[string]string{"[EMAIL_1]": "alice@example.test"})
	if err != nil {
		t.Fatal(err)
	}
	delegate := func(context.Context, providerCall) (ProviderResponse, error) {
		return ProviderResponse{Message: AssistantMessage{Role: "assistant", ToolCalls: []ToolCall{{ID: "delegate_1", Name: "delegate_task", Arguments: `{"description":"Read report","prompt":"Read report","subagent_type":"researcher"}`}}}}, nil
	}
	read := func(context.Context, providerCall) (ProviderResponse, error) {
		return ProviderResponse{Message: AssistantMessage{Role: "assistant", ToolCalls: []ToolCall{{ID: "read_1", Name: "read", Arguments: `{"path":"/wiki/[EMAIL_9]/report.md"}`}}}}, nil
	}
	provider := newFakeProvider([]providerHandler{delegate}, []providerHandler{read})
	resolver := &fakeResolver{team: testTeam(PermissionSet{"read": true}, member("researcher", PermissionSet{"read": true})), defaults: map[string]string{RoleOrchestrator: "model", RoleSubagent: "model"}}
	runtime := newTestRuntime(resolver, provider)
	request := testRequest("cht_1", testUser("check"))
	request.CompletionID = "cmpl_1"
	request.Anonymize = true
	request.PrivacyTurn = turn
	var events EventBuffer
	completion, err := runtime.ExecuteTurn(context.Background(), request, &events)
	if err != nil || completion.Status != StatusFailed {
		t.Fatalf("completion=%+v error=%v", completion, err)
	}
	childCalls := len(provider.ChildCalls())
	failed, ok := lastEventOfType(events.Events(), EventTurnFailed)
	if !ok || failed.Payload["code"] != "pii_protection_failed" || childCalls != 1 {
		t.Fatalf("terminal=%+v childCalls=%d", failed, childCalls)
	}
}

func TestRecoverTerminalLoadsDictionaryFromDedicatedStore(t *testing.T) {
	server := privacyHTTPServer(t)
	defer server.Close()
	analyzer, err := pii.NewClient(pii.ClientConfig{BaseURL: server.URL, Token: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	service, err := pii.NewService(analyzer, newPrivacyTestStore())
	if err != nil {
		t.Fatal(err)
	}
	turn, err := service.Begin(context.Background(), pii.Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}, pii.Claim{TurnID: "cmpl_1", APIKeyID: "key_1", Token: "claim_1", Fence: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = turn.Text(context.Background(), "alice@example.test"); err != nil {
		t.Fatal(err)
	}
	mock, err := pgxmock.NewPool()
	if err != nil {
		t.Fatal(err)
	}
	defer mock.Close()
	spool, err := usage.NewSpool(testredis.Options(t), "privacy:recovery")
	if err != nil {
		t.Fatal(err)
	}
	defer spool.Close()
	journal := &completions.Journal{DB: mock, Spool: spool}
	runtime := NewRuntime(&fakeResolver{team: testTeam(PermissionSet{}), defaults: map[string]string{RoleOrchestrator: "model"}}, newFakeProvider(nil, nil), subagent.Config{SubagentDepth: 1})
	runtime.SetJournal(journal)
	runtime.SetPIIService(service)
	now := time.Now().UTC()
	raw := []byte(`{"v":3,"accepted_protocol_version":3,"event_id":"evt_1","event_type":"turn.completed","occurred_at":"` + now.Format(time.RFC3339Nano) + `","data":{"turn_id":"cmpl_1","anonymize":true,"dictionary_revision":2}}`)
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT turn_id,project_id,api_key_id,claim_token,fence,completion_payload,execution_kind FROM execution_turn_journal WHERE status='running' AND lease_expires_at<=clock_timestamp() ORDER BY lease_expires_at,turn_id LIMIT 100`)).WillReturnRows(pgxmock.NewRows([]string{"turn_id", "project_id", "api_key_id", "claim_token", "fence", "completion_payload", "execution_kind"}))
	mock.ExpectRollback()
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT terminal_payload FROM execution_turn_journal WHERE turn_id=$1 AND project_id=$2 AND api_key_id=$3 AND workspace_id=$4 AND chat_id=$5 AND team_id=$6 AND status<>'running'`)).WithArgs("cmpl_1", "prj_1", "key_1", "wsp_1", "cht_1", "team_1").WillReturnRows(pgxmock.NewRows([]string{"terminal_payload"}).AddRow(raw))
	mock.ExpectRollback()
	request := CompletionRequest{ProtocolVersion: 3, CompletionID: "cmpl_1", ProjectID: "prj_1", APIKeyID: "key_1", WorkspaceID: "wsp_1", ChatID: "cht_1", TeamID: "team_1"}
	event, err := runtime.RecoverTerminal(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if event.Payload["dictionary_revision"] != int64(2) || event.Payload["dictionary_delta"].(map[string]string)["[EMAIL_1]"] != "alice@example.test" {
		t.Fatalf("recovered terminal = %+v", event.Payload)
	}
	if strings.Contains(string(raw), "alice@example.test") {
		t.Fatal("terminal journal fixture contains dictionary plaintext")
	}
	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

type privacyRecoverFaultStore struct {
	*privacyTestStore
	err error
}

func (s *privacyRecoverFaultStore) Recover(context.Context, pii.Scope, string) (pii.Snapshot, error) {
	return pii.Snapshot{}, s.err
}

func privacyTerminalSnapshotWithData(t *testing.T, data map[string]any) []byte {
	t.Helper()
	raw, err := json.Marshal(map[string]any{
		"v":                         3,
		"accepted_protocol_version": 3,
		"event_id":                  NewEventID(),
		"event_type":                EventTurnFailed,
		"occurred_at":               time.Now().UTC(),
		"data":                      data,
	})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func recoverTerminalWithJournalFixture(t *testing.T, service *pii.Service, request CompletionRequest, raw []byte) (Event, error) {
	t.Helper()
	mock, err := pgxmock.NewPool()
	if err != nil {
		t.Fatal(err)
	}
	defer mock.Close()
	spool, err := usage.NewSpool(testredis.Options(t), "privacy:recovery")
	if err != nil {
		t.Fatal(err)
	}
	defer spool.Close()
	runtime := NewRuntime(&fakeResolver{team: testTeam(PermissionSet{}), defaults: map[string]string{RoleOrchestrator: "model"}}, newFakeProvider(nil, nil), subagent.Config{SubagentDepth: 1})
	runtime.SetJournal(&completions.Journal{DB: mock, Spool: spool})
	runtime.SetPIIService(service)
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT turn_id,project_id,api_key_id,claim_token,fence,completion_payload,execution_kind FROM execution_turn_journal WHERE status='running' AND lease_expires_at<=clock_timestamp() ORDER BY lease_expires_at,turn_id LIMIT 100`)).WillReturnRows(pgxmock.NewRows([]string{"turn_id", "project_id", "api_key_id", "claim_token", "fence", "completion_payload", "execution_kind"}))
	mock.ExpectRollback()
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT terminal_payload FROM execution_turn_journal WHERE turn_id=$1 AND project_id=$2 AND api_key_id=$3 AND workspace_id=$4 AND chat_id=$5 AND team_id=$6 AND status<>'running'`)).WithArgs(request.CompletionID, request.ProjectID, request.APIKeyID, request.WorkspaceID, request.ChatID, request.TeamID).WillReturnRows(pgxmock.NewRows([]string{"terminal_payload"}).AddRow(raw))
	mock.ExpectRollback()
	event, err := runtime.RecoverTerminal(context.Background(), request)
	if expectationErr := mock.ExpectationsWereMet(); expectationErr != nil {
		t.Fatal(expectationErr)
	}
	return event, err
}

func TestRecoverTerminalOnlyToleratesNotFoundForExplicitZeroRevision(t *testing.T) {
	storageErr := errors.New("dictionary storage unavailable")
	request := CompletionRequest{ProtocolVersion: 3, CompletionID: "cmpl_1", ProjectID: "prj_1", APIKeyID: "key_1", WorkspaceID: "wsp_1", ChatID: "cht_1", TeamID: "team_1"}
	tests := []struct {
		name           string
		revision       any
		omitRevision   bool
		storeErr       error
		wantEmptyDelta bool
		wantErr        error
	}{
		{name: "explicit zero with missing state", revision: 0, wantEmptyDelta: true},
		{name: "positive revision with missing state", revision: 2, wantErr: pii.ErrNotFound},
		{name: "missing revision with missing state", omitRevision: true, wantErr: pii.ErrNotFound},
		{name: "non numeric revision with missing state", revision: "0", wantErr: pii.ErrNotFound},
		{name: "explicit zero with corrupt state", revision: 0, storeErr: pii.ErrCorrupt, wantErr: pii.ErrCorrupt},
		{name: "explicit zero with expired state", revision: 0, storeErr: pii.ErrExpired, wantErr: pii.ErrExpired},
		{name: "explicit zero with invalid scope", revision: 0, storeErr: pii.ErrInvalidScope, wantErr: pii.ErrInvalidScope},
		{name: "explicit zero with storage failure", revision: 0, storeErr: storageErr, wantErr: storageErr},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			data := map[string]any{"turn_id": request.CompletionID, "anonymize": true, "code": "pii_preflight_failed"}
			if !test.omitRevision {
				data["dictionary_revision"] = test.revision
			}
			store := pii.Store(newPrivacyTestStore())
			if test.storeErr != nil {
				store = &privacyRecoverFaultStore{privacyTestStore: newPrivacyTestStore(), err: test.storeErr}
			}
			service, err := pii.NewService(privacyNumericAnalyzer{}, store)
			if err != nil {
				t.Fatal(err)
			}
			event, err := recoverTerminalWithJournalFixture(t, service, request, privacyTerminalSnapshotWithData(t, data))
			if test.wantErr != nil {
				if !errors.Is(err, test.wantErr) {
					t.Fatalf("error = %v, want %v", err, test.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			delta, ok := event.Payload["dictionary_delta"].(map[string]string)
			if !test.wantEmptyDelta || !ok || len(delta) != 0 {
				t.Fatalf("dictionary delta = %+v", event.Payload["dictionary_delta"])
			}
			if event.Payload["dictionary_revision"] != int64(0) {
				t.Fatalf("dictionary revision = %v", event.Payload["dictionary_revision"])
			}
			if event.Type != EventTurnFailed || event.Payload["anonymize"] != true {
				t.Fatalf("recovered terminal = %+v", event)
			}
		})
	}
}

type privacyRecoverSnapshotStore struct {
	*privacyTestStore
	snapshot pii.Snapshot
}

func (s *privacyRecoverSnapshotStore) Recover(context.Context, pii.Scope, string) (pii.Snapshot, error) {
	return s.snapshot, nil
}

func TestRecoverTerminalPrefersCommittedDictionaryForExplicitZeroMetadata(t *testing.T) {
	request := CompletionRequest{ProtocolVersion: 3, CompletionID: "cmpl_1", ProjectID: "prj_1", APIKeyID: "key_1", WorkspaceID: "wsp_1", ChatID: "cht_1", TeamID: "team_1"}
	store := &privacyRecoverSnapshotStore{
		privacyTestStore: newPrivacyTestStore(),
		snapshot: pii.Snapshot{
			TurnID:   request.CompletionID,
			Delta:    map[string]string{"[EMAIL_9]": "committed@example.test"},
			Revision: 9,
		},
	}
	service, err := pii.NewService(privacyNumericAnalyzer{}, store)
	if err != nil {
		t.Fatal(err)
	}
	data := map[string]any{"turn_id": request.CompletionID, "anonymize": true, "dictionary_revision": 0}
	event, err := recoverTerminalWithJournalFixture(t, service, request, privacyTerminalSnapshotWithData(t, data))
	if err != nil {
		t.Fatal(err)
	}
	if event.Payload["dictionary_revision"] != int64(9) {
		t.Fatalf("dictionary revision = %v", event.Payload["dictionary_revision"])
	}
	delta, ok := event.Payload["dictionary_delta"].(map[string]string)
	if !ok || delta["[EMAIL_9]"] != "committed@example.test" {
		t.Fatalf("dictionary delta = %+v", event.Payload["dictionary_delta"])
	}
}

func TestPrivacyProviderAndProtectMessageRejectNativeFilesBeforeProvider(t *testing.T) {
	server := privacyHTTPServer(t)
	defer server.Close()
	analyzer, err := pii.NewClient(pii.ClientConfig{BaseURL: server.URL, Token: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	service, err := pii.NewService(analyzer, newPrivacyTestStore())
	if err != nil {
		t.Fatal(err)
	}
	turn, err := service.Begin(context.Background(), pii.Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}, pii.Claim{TurnID: "cmpl_1", APIKeyID: "key_1", Token: "claim_1", Fence: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	nativeMsg := Message{
		Role:    "user",
		Content: "read file",
		Files:   []attachments.NativeFile{{ProjectID: "prj_1", OriginAPIKeyID: "key_1", WorkspaceID: "wsp_1", ChatID: "cht_1", InputID: "cmi_1", AttachmentID: "catt_1", Name: "secret.pdf", MIME: "application/pdf", Revision: 1, Bytes: 16}},
	}
	if _, err := ProtectMessage(context.Background(), turn, nativeMsg); !errors.Is(err, pii.ErrUnsupportedJSON) {
		t.Fatalf("ProtectMessage(native) error = %v, want ErrUnsupportedJSON", err)
	}
	provider := &privacyCaptureProvider{}
	protected := wrapPrivacyProvider(provider, turn)
	if _, err := protected.Chat(pii.WithTurn(context.Background(), turn), "model", []Message{nativeMsg}, nil); !errors.Is(err, ErrPrivacyBoundary) || provider.calls != 0 {
		t.Fatalf("Chat(native) error = %v calls = %d, want ErrPrivacyBoundary and 0 calls", err, provider.calls)
	}
}

type privacyWikiPIIResultDomain struct {
	content string
}

func (d privacyWikiPIIResultDomain) Call(_ context.Context, _ wiki.Actor, action string, _ any, target any) error {
	if action == "mutation_status" || action == "list_categories" {
		raw, _ := json.Marshal(map[string]any{"note": d.content})
		return json.Unmarshal(raw, target)
	}
	return nil
}

func TestExecuteWikiToolProtectsPIIAndFailsClosedOnNativePayload(t *testing.T) {
	server := privacyHTTPServer(t)
	defer server.Close()
	analyzer, err := pii.NewClient(pii.ClientConfig{BaseURL: server.URL, Token: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	service, err := pii.NewService(analyzer, newPrivacyTestStore())
	if err != nil {
		t.Fatal(err)
	}
	turn, err := service.Begin(context.Background(), pii.Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}, pii.Claim{TurnID: "cmpl_1", APIKeyID: "key_1", Token: "claim_1", Fence: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	resolver := &fakeResolver{team: testTeam(PermissionSet{}), defaults: map[string]string{RoleOrchestrator: "model"}}
	runtime := newTestRuntime(resolver, newFakeProvider(nil, nil))
	runtime.SetWiki(&wiki.Service{Domain: privacyWikiPIIResultDomain{content: "contact alice@example.test"}})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	lifecycle := newTurnLifecycle(ctx, &EventBuffer{}, &Completion{ID: "cmpl_1"})
	state := &turnState{
		rt:        runtime,
		ctx:       ctx,
		req:       CompletionRequest{ProjectID: "prj_1", APIKeyID: "key_1", WorkspaceID: "wsp_1", ChatID: "cht_1", CompletionID: "cmpl_1", Claim: &completions.Claim{TurnID: "cmpl_1", ProjectID: "prj_1", APIKeyID: "key_1", Token: "claim_1", Fence: 1}, Anonymize: true, PrivacyTurn: turn},
		turnID:    "cmpl_1",
		lifecycle: lifecycle,
		cancel:    cancel,
	}
	res, isErr := runtime.executeWikiTool(ctx, state, ToolCall{Name: "wiki_mutation_status", Arguments: `{}`})
	if isErr || !strings.Contains(res, "alice@example.test") {
		t.Fatalf("none native tool changed: %v", isErr)
	}

	runtime.SetWiki(&wiki.Service{Domain: privacyWikiPIIResultDomain{content: strings.Repeat("A", 128)}})
	res, isErr = runtime.executeWikiTool(ctx, state, ToolCall{Name: "wiki_mutation_status", Arguments: `{}`})
	if isErr || !strings.Contains(res, strings.Repeat("A", 128)) || ctx.Err() != nil {
		t.Fatalf("none native tool unexpectedly analyzed: %v", isErr)
	}
}

func TestAppendDeliveryInputsProtectsInjectedMessages(t *testing.T) {
	server := privacyHTTPServer(t)
	defer server.Close()
	analyzer, err := pii.NewClient(pii.ClientConfig{BaseURL: server.URL, Token: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	service, err := pii.NewService(analyzer, newPrivacyTestStore())
	if err != nil {
		t.Fatal(err)
	}
	turn, err := service.Begin(context.Background(), pii.Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}, pii.Claim{TurnID: "cmpl_1", APIKeyID: "key_1", Token: "claim_1", Fence: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	lifecycle := newTurnLifecycle(ctx, &EventBuffer{}, &Completion{ID: "cmpl_1"})
	var synced []Message
	state := &turnState{
		ctx: ctx,
		req: CompletionRequest{
			PrivacyTurn: turn,
			ContextChanged: func(msgs []Message) {
				synced = msgs
			},
		},
		lifecycle: lifecycle,
		cancel:    cancel,
	}
	if err := state.appendDeliveryInputs([]SyntheticInput{{Content: "notify alice@example.test"}}); err != nil {
		t.Fatalf("appendDeliveryInputs() error = %v", err)
	}
	if len(synced) != 1 || strings.Contains(synced[0].Content, "alice@example.test") || !strings.Contains(synced[0].Content, "[EMAIL_1]") {
		t.Fatalf("synced = %+v", synced)
	}
	if err := state.appendDeliveryInputs([]SyntheticInput{{Content: "data:image/png;base64,AAECAw=="}}); !errors.Is(err, ErrPrivacyBoundary) || ctx.Err() == nil {
		t.Fatalf("appendDeliveryInputs(dataURI) error = %v ctxErr = %v", err, ctx.Err())
	}
}
