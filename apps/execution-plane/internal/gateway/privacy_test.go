package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/chat"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/completions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/decisions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
	"github.com/go-chi/chi/v5"
)

type privacyRecoveryStore struct {
	scope      pii.Snapshot
	turn       pii.Snapshot
	recoverErr error
}

func (s privacyRecoveryStore) Begin(context.Context, pii.Scope, pii.Claim, map[string]string) (pii.Snapshot, error) {
	return s.turn, nil
}

func (s privacyRecoveryStore) Save(context.Context, pii.Scope, pii.Claim, pii.Snapshot, map[string]string, map[string]string) (pii.Snapshot, error) {
	return pii.Snapshot{}, pii.ErrRevision
}

func (s privacyRecoveryStore) SaveFiles(context.Context, pii.Scope, pii.Claim, pii.Snapshot, map[string]string, map[string]string) (pii.Snapshot, error) {
	return pii.Snapshot{}, pii.ErrRevision
}

func (s privacyRecoveryStore) Recover(_ context.Context, _ pii.Scope, turnID string) (pii.Snapshot, error) {
	if s.recoverErr != nil {
		return pii.Snapshot{}, s.recoverErr
	}
	if turnID == "" {
		return s.scope, nil
	}
	if turnID == s.turn.TurnID {
		return s.turn, nil
	}
	return pii.Snapshot{}, pii.ErrNotFound
}

func (s privacyRecoveryStore) Fork(context.Context, pii.Scope, pii.Scope) (pii.Snapshot, error) {
	return pii.Snapshot{}, pii.ErrNotFound
}

type privacyRecoveryAnalyzer struct{}

func (privacyRecoveryAnalyzer) Analyze(_ context.Context, text string, dictionary map[string]string) (string, map[string]string, error) {
	if original, ok := dictionary["[EMAIL_1]"]; ok && original == "alice@example.test" {
		return strings.ReplaceAll(text, original, "[EMAIL_1]"), map[string]string{}, nil
	}
	return text, map[string]string{}, nil
}

type privacyChatTarget struct{}

func (privacyChatTarget) ResolveChatTarget(_ context.Context, chatID, subject string) (auth.ChatTarget, error) {
	if chatID != "cht_1" || subject != "prj_test" {
		return auth.ChatTarget{}, auth.ErrChatNotFound
	}
	return auth.ChatTarget{ChatID: chatID, ProjectID: "prj_test", WorkspaceID: "wsp_1", TeamID: "team_1"}, nil
}

func TestAuthenticatedDictionaryRecoveryResponsesAreNoStore(t *testing.T) {
	scope := pii.Snapshot{Dictionary: map[string]string{"[EMAIL_1]": "alice@example.test"}, Revision: 3}
	turn := pii.Snapshot{TurnID: "cmpl_1", Dictionary: scope.Dictionary, Delta: map[string]string{"[EMAIL_1]": "alice@example.test"}, Seed: map[string]string{}, Revision: 3, TurnRevision: 2}
	service, err := pii.NewService(privacyRecoveryAnalyzer{}, privacyRecoveryStore{scope: scope, turn: turn})
	if err != nil {
		t.Fatal(err)
	}
	api := &api{piiService: service, authDB: privacyChatTarget{}}
	router := chi.NewRouter()
	router.Get("/api/v1/atp/v3/chats/{chat_id}/dictionary", http.HandlerFunc(api.dictionaryChat))
	for _, test := range []struct {
		name     string
		query    string
		wantBody map[string]any
	}{
		{name: "full scope", wantBody: map[string]any{"chat_id": "cht_1", "dictionary": map[string]any{"[EMAIL_1]": "alice@example.test"}, "dictionary_revision": float64(3)}},
		{name: "turn delta", query: "?turn_id=cmpl_1", wantBody: map[string]any{"chat_id": "cht_1", "turn_id": "cmpl_1", "dictionary_delta": map[string]any{"[EMAIL_1]": "alice@example.test"}, "dictionary_revision": float64(3)}},
	} {
		t.Run(test.name, func(t *testing.T) {
			req := v3TestRequest(http.MethodGet, "/api/v1/atp/v3/chats/cht_1/dictionary"+test.query, nil)
			req = req.WithContext(auth.WithIdentity(context.Background(), auth.Identity{ProjectID: "prj_test", KeyID: "key_test"}))
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, req)
			if recorder.Code != http.StatusOK || recorder.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("status=%d cache=%q body=%s", recorder.Code, recorder.Header().Get("Cache-Control"), recorder.Body.String())
			}
			var body map[string]any
			if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if !equalJSONValue(body, test.wantBody) {
				t.Fatalf("body=%v want=%v", body, test.wantBody)
			}
		})
	}

	req := v3TestRequest(http.MethodGet, "/api/v1/atp/v3/chats/cht_1/dictionary?turn_id=cmpl_unknown", nil)
	req = req.WithContext(auth.WithIdentity(context.Background(), auth.Identity{ProjectID: "prj_test", KeyID: "key_test"}))
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, req)
	if recorder.Code != http.StatusNotFound || recorder.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("unknown turn status=%d cache=%q", recorder.Code, recorder.Header().Get("Cache-Control"))
	}
}

func TestDictionaryRecoveryDoesNotRevealForeignChat(t *testing.T) {
	service, err := pii.NewService(privacyRecoveryAnalyzer{}, privacyRecoveryStore{})
	if err != nil {
		t.Fatal(err)
	}
	api := &api{piiService: service, authDB: privacyChatTarget{}}
	req := v3TestRequest(http.MethodGet, "/api/v1/atp/v3/chats/cht_foreign/dictionary", nil)
	req = req.WithContext(auth.WithIdentity(context.Background(), auth.Identity{ProjectID: "prj_test", KeyID: "key_test"}))
	recorder := httptest.NewRecorder()
	api.dictionaryChat(recorder, req)
	if recorder.Code != http.StatusNotFound || recorder.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("foreign chat status=%d cache=%q", recorder.Code, recorder.Header().Get("Cache-Control"))
	}
}

func equalJSONValue(left, right any) bool {
	leftRaw, leftErr := json.Marshal(left)
	rightRaw, rightErr := json.Marshal(right)
	return leftErr == nil && rightErr == nil && string(leftRaw) == string(rightRaw)
}

func TestDictionaryRecoveryFailsClosedOnUnavailableState(t *testing.T) {
	service, err := pii.NewService(privacyRecoveryAnalyzer{}, privacyRecoveryStore{recoverErr: pii.ErrExpired})
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name      string
		api       *api
		path      string
		projectID string
		want      int
	}{
		{name: "service disabled", api: &api{authDB: privacyChatTarget{}}, path: "/api/v1/atp/v3/chats/cht_1/dictionary", projectID: "prj_test", want: http.StatusServiceUnavailable},
		{name: "expired", api: &api{piiService: service, authDB: privacyChatTarget{}}, path: "/api/v1/atp/v3/chats/cht_1/dictionary", projectID: "prj_test", want: http.StatusServiceUnavailable},
		{name: "invalid turn id", api: &api{piiService: service, authDB: privacyChatTarget{}}, path: "/api/v1/atp/v3/chats/cht_1/dictionary?turn_id=" + strings.Repeat("x", 81), projectID: "prj_test", want: http.StatusUnprocessableEntity},
		{name: "unauthenticated", api: &api{piiService: service, authDB: privacyChatTarget{}}, path: "/api/v1/atp/v3/chats/cht_1/dictionary", want: http.StatusUnauthorized},
	} {
		t.Run(test.name, func(t *testing.T) {
			req := v3TestRequest(http.MethodGet, test.path, nil)
			if test.projectID != "" {
				req = req.WithContext(auth.WithIdentity(context.Background(), auth.Identity{ProjectID: test.projectID, KeyID: "key_test"}))
			}
			router := chi.NewRouter()
			router.Get("/api/v1/atp/v3/chats/{chat_id}/dictionary", http.HandlerFunc(test.api.dictionaryChat))
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, req)
			if recorder.Code != test.want || recorder.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("status=%d cache=%q want=%d", recorder.Code, recorder.Header().Get("Cache-Control"), test.want)
			}
		})
	}
}

type decisionsCapture struct {
	request decisions.Request
	called  bool
}

func (p *decisionsCapture) Decide(_ context.Context, request decisions.Request) (decisions.Response, error) {
	p.called = true
	p.request = request
	return decisions.Response{}, nil
}

type gatewayPrivacyResolver struct {
	request attachments.Request
	result  attachments.Prepared
}

func (r *gatewayPrivacyResolver) Prepare(_ context.Context, request attachments.Request) (attachments.Prepared, error) {
	r.request = request
	return r.result, nil
}

func TestMessageResolverMustConfirmPrivacyOptions(t *testing.T) {
	api, manager, _ := newToolAPI(t, time.Hour)
	api.piiService = &pii.Service{}
	resolver := &gatewayPrivacyResolver{result: attachments.Prepared{InputID: "input_1", TurnID: "cmpl_1", Message: "Read", Input: "Read protected document", Manifest: []attachments.Manifest{{ID: "file_1"}}}}
	api.attachments = resolver
	router := chi.NewRouter()
	router.Post("/api/v1/atp/v3/chats/{chat_id}/messages", http.HandlerFunc(api.messagesChat))
	request := v3TestRequest(http.MethodPost, "/api/v1/atp/v3/chats/cht_1/messages", strings.NewReader(`{"message":"Read","attachment_ids":["file_1"],"anonymize":true,"dictionary":{"[EMAIL_1]":"alice@example.test"}}`))
	request.Header.Set("Idempotency-Key", "idem-1")
	request = request.WithContext(auth.WithIdentity(context.Background(), auth.Identity{ProjectID: "prj_test", KeyID: "key_test"}))
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusServiceUnavailable || !strings.Contains(recorder.Body.String(), "privacy_preparation_unavailable") {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	if !resolver.request.Anonymize || resolver.request.Dictionary["[EMAIL_1]"] != "alice@example.test" {
		t.Fatalf("resolver request omitted privacy options: %+v", resolver.request)
	}
	if provider, ok := manager.Get("cht_1"); ok && provider.TurnInProgress() {
		t.Fatal("unconfirmed privacy preparation opened a turn")
	}
	resolver.result.Anonymize = true
	request = v3TestRequest(http.MethodPost, "/api/v1/atp/v3/chats/cht_1/messages", strings.NewReader(`{"message":"Read","attachment_ids":["file_1"],"anonymize":true,"dictionary":{"[EMAIL_1]":"alice@example.test"}}`))
	request.Header.Set("Idempotency-Key", "idem-2")
	request = request.WithContext(auth.WithIdentity(context.Background(), auth.Identity{ProjectID: "prj_test", KeyID: "key_test"}))
	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusServiceUnavailable || !strings.Contains(recorder.Body.String(), "pii_unavailable") {
		t.Fatalf("confirmed request without runtime service status=%d body=%s", recorder.Code, recorder.Body.String())
	}
}

func TestMessagesChatRejectsInvalidPrivacyFieldsAndMissingService(t *testing.T) {
	api, _, _ := newToolAPI(t, time.Hour)
	router := chi.NewRouter()
	router.Post("/api/v1/atp/v3/chats/{chat_id}/messages", http.HandlerFunc(api.messagesChat))
	for _, test := range []struct {
		name string
		body string
		code string
		want int
	}{
		{name: "malformed body", body: `{not json`, want: http.StatusBadRequest},
		{name: "invalid strict boolean", body: `{"message":"hello","anonymize":"true"}`, code: "invalid_anonymize", want: http.StatusUnprocessableEntity},
		{name: "seed without opt-in", body: `{"message":"hello","dictionary":{"[EMAIL_1]":"alice@example.test"}}`, code: "invalid_dictionary", want: http.StatusUnprocessableEntity},
		{name: "opt-in without service", body: `{"message":"hello","anonymize":true}`, code: "pii_unavailable", want: http.StatusServiceUnavailable},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := v3TestRequest(http.MethodPost, "/api/v1/atp/v3/chats/cht_1/messages", strings.NewReader(test.body))
			request = request.WithContext(auth.WithIdentity(context.Background(), auth.Identity{ProjectID: "prj_test", KeyID: "key_test"}))
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, request)
			if recorder.Code != test.want || test.code != "" && !strings.Contains(recorder.Body.String(), test.code) {
				t.Fatalf("status=%d body=%s want=%d code=%s", recorder.Code, recorder.Body.String(), test.want, test.code)
			}
		})
	}
}

func TestProtectedBodyLimitDoesNotChangeLegacyBodyErrors(t *testing.T) {
	api, _, _ := newToolAPI(t, time.Hour)
	api.messageBodyLimit = 8
	router := chi.NewRouter()
	router.Post("/api/v1/atp/v3/chats/{chat_id}/messages", http.HandlerFunc(api.messagesChat))
	request := v3TestRequest(http.MethodPost, "/api/v1/atp/v3/chats/cht_1/messages", strings.NewReader(`{"message":"hello"}`))
	request = request.WithContext(auth.WithIdentity(context.Background(), auth.Identity{ProjectID: "prj_test", KeyID: "key_test"}))
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusBadRequest || !strings.Contains(recorder.Body.String(), "invalid_request") {
		t.Fatalf("default false body status=%d body=%s", recorder.Code, recorder.Body.String())
	}
}

type privacyCountingProvider struct {
	calls int
}

func (p *privacyCountingProvider) Chat(context.Context, string, []orchestrator.Message, []orchestrator.Tool) (orchestrator.ProviderResponse, error) {
	p.calls++
	return orchestrator.ProviderResponse{Message: orchestrator.AssistantMessage{Role: "assistant", Content: "ok"}}, nil
}

func TestMessageAdmissionAcknowledgesProtectedTurnBeforeAsyncPreflight(t *testing.T) {
	snapshot := pii.Snapshot{TurnID: "cmpl_1", Dictionary: map[string]string{}, Delta: map[string]string{}, Seed: map[string]string{}, Revision: 1, TurnRevision: 1}
	service, err := pii.NewService(privacyRecoveryAnalyzer{}, privacyRecoveryStore{scope: snapshot, turn: snapshot})
	if err != nil {
		t.Fatal(err)
	}
	provider := &privacyCountingProvider{}
	resolver := &gwFakeResolver{team: gwTeam(), model: "model_test"}
	runtime := orchestrator.NewRuntime(resolver, provider, subagent.Config{SubagentDepth: 1})
	runtime.SetTurnAdmission(func(_ context.Context, request orchestrator.CompletionRequest) (*completions.Claim, error) {
		return &completions.Claim{ProtocolVersion: 3, TurnID: request.CompletionID, Token: "claim_1", Fence: 1, StartedAt: time.Now().UTC()}, nil
	})
	manager := chat.NewManager(runtime, resolver, chat.Config{PIIService: service})
	t.Cleanup(manager.Close)
	api := &api{mgr: manager, authDB: gwTargetResolver{}, piiService: service}
	router := chi.NewRouter()
	router.Post("/api/v1/atp/v3/chats/{chat_id}/messages", http.HandlerFunc(api.messagesChat))
	request := v3TestRequest(http.MethodPost, "/api/v1/atp/v3/chats/cht_1/messages", strings.NewReader(`{"message":"alice@example.test","anonymize":true}`))
	request = request.WithContext(auth.WithIdentity(context.Background(), auth.Identity{ProjectID: "prj_test", KeyID: "key_test"}))
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusAccepted {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	var response map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response["anonymize"] != true || response["turn_id"] == "" {
		t.Fatalf("acknowledgment=%v", response)
	}
	currentChat, ok := manager.Get("cht_1")
	if !ok {
		t.Fatal("accepted chat was not created")
	}
	terminal := waitForGatewayEvent(t, manager, orchestrator.EventTurnFailed)
	if terminal.Payload["code"] != "pii_preflight_failed" || provider.calls != 0 {
		t.Fatalf("terminal=%+v provider calls=%d", terminal.Payload, provider.calls)
	}
	started := waitForGatewayEvent(t, manager, orchestrator.EventTurnStarted)
	if started.Payload["input"] != "" || currentChat.TurnInProgress() {
		t.Fatalf("started=%+v active=%v", started.Payload, currentChat.TurnInProgress())
	}
}

func TestWikiDecisionsProviderRejectsLongNumericData(t *testing.T) {
	snapshot := pii.Snapshot{TurnID: "cmpl_1", Dictionary: map[string]string{}, Delta: map[string]string{}, Seed: map[string]string{}, Revision: 1, TurnRevision: 1}
	service, err := pii.NewService(privacyRecoveryAnalyzer{}, privacyRecoveryStore{scope: snapshot, turn: snapshot})
	if err != nil {
		t.Fatal(err)
	}
	turn, err := service.Begin(context.Background(), pii.Scope{ProjectID: "prj_test", WorkspaceID: "wsp_1", ChatID: "cht_1"}, pii.Claim{TurnID: "cmpl_1", APIKeyID: "key_test", Token: "claim_1", Fence: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	capture := &decisionsCapture{}
	provider := privacyDecisionProvider{provider: capture}
	request := decisions.Request{State: map[string]any{"documents": []any{map[string]any{"record_number": 1234567890}}}, Questions: map[string]decisions.Question{"file_1": {Type: "noul", Instructions: "score", Criteria: map[string]string{"true": "yes", "false": "no"}}}}
	if _, err = provider.Decide(pii.WithTurn(context.Background(), turn), request); !errors.Is(err, orchestrator.ErrPrivacyBoundary) || capture.called {
		t.Fatalf("error=%v providerCalled=%v", err, capture.called)
	}
}

func TestWikiDecisionsProviderProtectsCapturedRequest(t *testing.T) {
	dictionary := map[string]string{"[EMAIL_1]": "alice@example.test"}
	snapshot := pii.Snapshot{TurnID: "cmpl_1", Dictionary: dictionary, Delta: map[string]string{}, Seed: dictionary, Revision: 2, TurnRevision: 1}
	service, err := pii.NewService(privacyRecoveryAnalyzer{}, privacyRecoveryStore{scope: snapshot, turn: snapshot})
	if err != nil {
		t.Fatal(err)
	}
	turn, err := service.Begin(context.Background(), pii.Scope{ProjectID: "prj_test", WorkspaceID: "wsp_1", ChatID: "cht_1"}, pii.Claim{TurnID: "cmpl_1", APIKeyID: "key_test", Token: "claim_1", Fence: 1}, dictionary)
	if err != nil {
		t.Fatal(err)
	}
	capture := &decisionsCapture{}
	provider := privacyDecisionProvider{provider: capture}
	request := decisions.Request{
		State:     map[string]any{"documents": []any{map[string]any{"path": "/wiki/alice@example.test.md", "content": "alice@example.test"}}, "alice@example.test": "sensitive key"},
		Questions: map[string]decisions.Question{"file_1": {Type: "choice", Instructions: "Choose for alice@example.test", Criteria: map[string]string{"category_1": "owner alice@example.test", "new_category": "No category fits"}}, "file_2": {Type: "choice", Instructions: "Score", Criteria: map[string]any{"true": "yes", "false": "no"}}},
	}
	if _, err = provider.Decide(pii.WithTurn(context.Background(), turn), request); err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(capture.request)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "alice@example.test") || !strings.Contains(string(encoded), "[EMAIL_1]") {
		t.Fatalf("decisions provider received unsafe request: %s", encoded)
	}
	if _, err = protectDecisionValue(pii.WithTurn(context.Background(), turn), turn, map[string]any{"alice@example.test": "first", "[EMAIL_1]": "second"}); !errors.Is(err, pii.ErrUnsupportedJSON) {
		t.Fatalf("colliding protected keys error=%v", err)
	}
}

type privacyAdmissionCounts struct {
	mu       sync.Mutex
	claims   int
	analyzer int
	provider int
}

func (c *privacyAdmissionCounts) addClaim() {
	c.mu.Lock()
	c.claims++
	c.mu.Unlock()
}

func (c *privacyAdmissionCounts) addAnalyzer() {
	c.mu.Lock()
	c.analyzer++
	c.mu.Unlock()
}

func (c *privacyAdmissionCounts) addProvider() {
	c.mu.Lock()
	c.provider++
	c.mu.Unlock()
}

func (c *privacyAdmissionCounts) snapshot() (int, int, int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.claims, c.analyzer, c.provider
}

type privacyAdmissionAnalyzer struct {
	counts *privacyAdmissionCounts
}

func (a privacyAdmissionAnalyzer) Analyze(_ context.Context, text string, _ map[string]string) (string, map[string]string, error) {
	a.counts.addAnalyzer()
	return text, map[string]string{}, nil
}

type privacyAdmissionProvider struct {
	counts *privacyAdmissionCounts
}

func (p privacyAdmissionProvider) Chat(_ context.Context, model string, _ []orchestrator.Message, _ []orchestrator.Tool) (orchestrator.ProviderResponse, error) {
	p.counts.addProvider()
	return orchestrator.ProviderResponse{Message: orchestrator.AssistantMessage{Role: "assistant", Content: "ok"}, Model: model}, nil
}

type privacyAdmissionStore struct {
	mu           sync.Mutex
	scope        map[string]string
	recoverErr   error
	recoverCalls int
	beginCalls   int
}

func (s *privacyAdmissionStore) Begin(_ context.Context, _ pii.Scope, claim pii.Claim, seed map[string]string) (pii.Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.beginCalls++
	dictionary := cloneGatewayPrivacyMap(s.scope)
	for key, value := range seed {
		if existing, found := dictionary[key]; found && existing != value {
			return pii.Snapshot{}, pii.ErrDictionaryConflict
		}
		dictionary[key] = value
	}
	s.scope = cloneGatewayPrivacyMap(dictionary)
	return pii.Snapshot{TurnID: claim.TurnID, Dictionary: dictionary, Delta: map[string]string{}, Seed: cloneGatewayPrivacyMap(dictionary), Revision: 1, TurnRevision: 1}, nil
}

func (s *privacyAdmissionStore) Save(context.Context, pii.Scope, pii.Claim, pii.Snapshot, map[string]string, map[string]string) (pii.Snapshot, error) {
	return pii.Snapshot{}, pii.ErrRevision
}

func (s *privacyAdmissionStore) SaveFiles(context.Context, pii.Scope, pii.Claim, pii.Snapshot, map[string]string, map[string]string) (pii.Snapshot, error) {
	return pii.Snapshot{}, pii.ErrRevision
}

func (s *privacyAdmissionStore) Recover(_ context.Context, _ pii.Scope, turnID string) (pii.Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.recoverCalls++
	if s.recoverErr != nil {
		return pii.Snapshot{}, s.recoverErr
	}
	if turnID != "" {
		return pii.Snapshot{}, pii.ErrNotFound
	}
	return pii.Snapshot{Dictionary: cloneGatewayPrivacyMap(s.scope), Revision: 1}, nil
}

func (s *privacyAdmissionStore) Fork(context.Context, pii.Scope, pii.Scope) (pii.Snapshot, error) {
	return pii.Snapshot{}, pii.ErrNotFound
}

func (s *privacyAdmissionStore) SetScope(scope map[string]string) {
	s.mu.Lock()
	s.scope = cloneGatewayPrivacyMap(scope)
	s.mu.Unlock()
}

func (s *privacyAdmissionStore) counts() (int, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.recoverCalls, s.beginCalls
}

type privacySeedResolver struct {
	mu     sync.Mutex
	first  *attachments.Request
	result attachments.Prepared
}

func (r *privacySeedResolver) Prepare(_ context.Context, request attachments.Request) (attachments.Prepared, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	request.Dictionary = cloneGatewayPrivacyMap(request.Dictionary)
	if r.first != nil {
		if request.Key != r.first.Key || request.Message != r.first.Message || request.Anonymize != r.first.Anonymize || !maps.Equal(request.Dictionary, r.first.Dictionary) {
			return attachments.Prepared{}, &attachments.Error{Status: http.StatusConflict, Code: "idempotency_conflict"}
		}
		result := r.result
		result.Accepted = true
		return result, nil
	}
	r.first = &request
	result := r.result
	result.Message = request.Message
	result.Input = request.Message
	result.Anonymize = request.Anonymize
	result.ProjectID = request.ProjectID
	result.APIKeyID = request.APIKeyID
	r.result = result
	return result, nil
}

func cloneGatewayPrivacyMap(source map[string]string) map[string]string {
	result := make(map[string]string, len(source))
	for key, value := range source {
		result[key] = value
	}
	return result
}

func newPrivacyAdmissionAPI(t *testing.T, scope map[string]string, resolver attachments.Resolver) (*api, http.Handler, *chat.Manager, *privacyAdmissionStore, *privacyAdmissionCounts) {
	t.Helper()
	counts := &privacyAdmissionCounts{}
	store := &privacyAdmissionStore{scope: cloneGatewayPrivacyMap(scope)}
	service, err := pii.NewService(privacyAdmissionAnalyzer{counts: counts}, store)
	if err != nil {
		t.Fatal(err)
	}
	teamResolver := &gwFakeResolver{team: gwTeam(), model: "model_test"}
	runtime := orchestrator.NewRuntime(teamResolver, privacyAdmissionProvider{counts: counts}, subagent.Config{SubagentDepth: 1})
	claims := counts
	runtime.SetTurnAdmission(func(_ context.Context, request orchestrator.CompletionRequest) (*completions.Claim, error) {
		claims.addClaim()
		return &completions.Claim{ProtocolVersion: 3, TurnID: request.CompletionID, Token: "claim_1", Fence: 1, StartedAt: time.Now().UTC()}, nil
	})
	manager := chat.NewManager(runtime, teamResolver, chat.Config{PIIService: service})
	t.Cleanup(manager.Close)
	messageAPI := &api{mgr: manager, authDB: gwTargetResolver{}, piiService: service, attachments: resolver}
	router := chi.NewRouter()
	router.Post("/api/v1/atp/v3/chats/{chat_id}/messages", http.HandlerFunc(messageAPI.messagesChat))
	return messageAPI, router, manager, store, counts
}

func sendPrivacyMessage(t *testing.T, router http.Handler, body, key string) *httptest.ResponseRecorder {
	t.Helper()
	request := v3TestRequest(http.MethodPost, "/api/v1/atp/v3/chats/cht_1/messages", strings.NewReader(body))
	if key != "" {
		request.Header.Set("Idempotency-Key", key)
	}
	request = request.WithContext(auth.WithIdentity(context.Background(), auth.Identity{ProjectID: "prj_test", KeyID: "key_test"}))
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	return recorder
}

func privacyMessageBody(t *testing.T, seed map[string]string, anonymize bool) string {
	t.Helper()
	body, err := json.Marshal(map[string]any{"message": "hello", "anonymize": anonymize, "dictionary": seed})
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func TestMessagesChatRejectsSeedRebindAndNormalizedAliasBeforeTurnClaim(t *testing.T) {
	for _, test := range []struct {
		name string
		seed map[string]string
	}{
		{name: "placeholder rebind", seed: map[string]string{"[EMAIL_1]": "bob@example.test"}},
		{name: "normalized alias", seed: map[string]string{"[FULLNAME_1]": "  ALICE@example.test  "}},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, router, _, store, counts := newPrivacyAdmissionAPI(t, map[string]string{"[EMAIL_1]": "Alice@example.test"}, nil)
			recorder := sendPrivacyMessage(t, router, privacyMessageBody(t, test.seed, true), "")
			if recorder.Code != http.StatusUnprocessableEntity || !strings.Contains(recorder.Body.String(), "invalid_dictionary") {
				t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
			}
			if strings.Contains(recorder.Body.String(), "Alice@example.test") || strings.Contains(recorder.Body.String(), "bob@example.test") {
				t.Fatalf("response exposed a dictionary original: %s", recorder.Body.String())
			}
			claims, analyzerCalls, providerCalls := counts.snapshot()
			recoverCalls, beginCalls := store.counts()
			if claims != 0 || analyzerCalls != 0 || providerCalls != 0 || recoverCalls != 1 || beginCalls != 0 {
				t.Fatalf("claims=%d analyzer=%d provider=%d recover=%d begin=%d", claims, analyzerCalls, providerCalls, recoverCalls, beginCalls)
			}
		})
	}
}

func TestMessagesChatFailsClosedWhenSeedStateCannotBeRead(t *testing.T) {
	_, router, _, store, counts := newPrivacyAdmissionAPI(t, map[string]string{}, nil)
	store.recoverErr = pii.ErrExpired
	recorder := sendPrivacyMessage(t, router, privacyMessageBody(t, map[string]string{"[ORG_1]": "Envai"}, true), "")
	if recorder.Code != http.StatusServiceUnavailable || !strings.Contains(recorder.Body.String(), "pii_unavailable") {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	claims, analyzerCalls, providerCalls := counts.snapshot()
	recoverCalls, beginCalls := store.counts()
	if claims != 0 || analyzerCalls != 0 || providerCalls != 0 || recoverCalls != 1 || beginCalls != 0 {
		t.Fatalf("claims=%d analyzer=%d provider=%d recover=%d begin=%d", claims, analyzerCalls, providerCalls, recoverCalls, beginCalls)
	}
}

func TestMessagesChatValidatesNewSeedAndPreservesIdempotentReplay(t *testing.T) {
	seed := map[string]string{"[ORG_1]": "Envai"}
	resolver := &privacySeedResolver{result: attachments.Prepared{InputID: "input_1", TurnID: "cmpl_seed", Accepted: false}}
	_, router, manager, store, counts := newPrivacyAdmissionAPI(t, map[string]string{"[EMAIL_1]": "alice@example.test"}, resolver)
	body := privacyMessageBody(t, seed, true)
	first := sendPrivacyMessage(t, router, body, "idem_seed")
	if first.Code != http.StatusAccepted {
		t.Fatalf("first request status=%d body=%s", first.Code, first.Body.String())
	}
	waitForGatewayEvent(t, manager, orchestrator.EventTurnCompleted)
	claimsBeforeReplay, analyzerBeforeReplay, providerBeforeReplay := counts.snapshot()
	recoverBeforeReplay, beginBeforeReplay := store.counts()
	if claimsBeforeReplay != 1 || analyzerBeforeReplay == 0 || providerBeforeReplay != 1 || recoverBeforeReplay != 1 || beginBeforeReplay != 1 {
		t.Fatalf("first turn claims=%d analyzer=%d provider=%d recover=%d begin=%d", claimsBeforeReplay, analyzerBeforeReplay, providerBeforeReplay, recoverBeforeReplay, beginBeforeReplay)
	}
	store.SetScope(map[string]string{"[EMAIL_1]": "alice@example.test", "[ORG_1]": "Changed after acceptance"})
	replay := sendPrivacyMessage(t, router, body, "idem_seed")
	if replay.Code != http.StatusAccepted {
		t.Fatalf("replay status=%d body=%s", replay.Code, replay.Body.String())
	}
	changedSeed := privacyMessageBody(t, map[string]string{"[ORG_1]": "Different seed"}, true)
	conflict := sendPrivacyMessage(t, router, changedSeed, "idem_seed")
	if conflict.Code != http.StatusConflict || !strings.Contains(conflict.Body.String(), "idempotency_conflict") {
		t.Fatalf("changed-seed status=%d body=%s", conflict.Code, conflict.Body.String())
	}
	claimsAfterReplay, analyzerAfterReplay, providerAfterReplay := counts.snapshot()
	recoverAfterReplay, beginAfterReplay := store.counts()
	if claimsAfterReplay != claimsBeforeReplay || analyzerAfterReplay != analyzerBeforeReplay || providerAfterReplay != providerBeforeReplay || recoverAfterReplay != recoverBeforeReplay || beginAfterReplay != beginBeforeReplay {
		t.Fatalf("replay effects claims=%d analyzer=%d provider=%d recover=%d begin=%d", claimsAfterReplay, analyzerAfterReplay, providerAfterReplay, recoverAfterReplay, beginAfterReplay)
	}
}

func TestMessagesChatDefaultPathMakesNoPIIStateCalls(t *testing.T) {
	_, router, manager, store, counts := newPrivacyAdmissionAPI(t, map[string]string{"[EMAIL_1]": "alice@example.test"}, nil)
	recorder := sendPrivacyMessage(t, router, `{"message":"hello"}`, "")
	if recorder.Code != http.StatusAccepted {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	waitForGatewayEvent(t, manager, orchestrator.EventTurnCompleted)
	claims, analyzerCalls, providerCalls := counts.snapshot()
	recoverCalls, beginCalls := store.counts()
	if claims != 1 || analyzerCalls != 0 || providerCalls != 1 || recoverCalls != 0 || beginCalls != 0 {
		t.Fatalf("claims=%d analyzer=%d provider=%d recover=%d begin=%d", claims, analyzerCalls, providerCalls, recoverCalls, beginCalls)
	}
}

func (privacyRecoveryStore) CheckContextFreshness(context.Context, pii.Scope, string) error {
	return nil
}
func (*privacyAdmissionStore) CheckContextFreshness(context.Context, pii.Scope, string) error {
	return nil
}
