package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/chat"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/chatcontext"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/cron"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
	"github.com/go-chi/chi/v5"
)

const (
	cronGWProjectID         = "prj_01J5ABCDEFGHJKMNPQRSTVWXYZ"
	cronGWOriginAPIKeyID    = "key_01J5ABCDEFGHJKMNPQRSTVWXYZ"
	cronGWExecutionAPIKeyID = "key_01J5ZYXWVTSRQPNMKJHGFEDCBA"
	cronGWWorkspaceID       = "wsp_01J5ABCDEFGHJKMNPQRSTVWXYZ"
	cronGWOriginChat        = "cht_01J5ABCDEFGHJKMNPQRSTVWXYZ"
	cronGWChatID            = "cht_01J5ZYXWVTSRQPNMKJHGFEDCBA"
	cronGWTeamID            = "team_01J5ABCDEFGHJKMNPQRSTVWXYZ"
	cronGWAgentID           = "agt_01J5ABCDEFGHJKMNPQRSTVWXYZ"
	cronGWCronID            = "cron_01J5ABCDEFGHJKMNPQRSTVWXYZ"
	cronGWOccurrence        = "occ_01J5ABCDEFGHJKMNPQRSTVWXYZ"
	cronGWLease             = "0123456789abcdef0123456789abcdef"
	cronGWSecret            = "envai-cron-vector-secret-0123456789abcdef"
)

type cronGatewayResolver struct {
	team orchestrator.TeamDefinition
}

func (resolver cronGatewayResolver) ResolveTeam(context.Context, string, string, string) (orchestrator.TeamDefinition, error) {
	return resolver.team, nil
}

func (cronGatewayResolver) ResolveOrchestratorModel(context.Context, string, orchestrator.AgentDefinition) (string, error) {
	return "model_test", nil
}

func (cronGatewayResolver) ResolveMemberModel(context.Context, orchestrator.AgentDefinition, string) (string, error) {
	return "model_test", nil
}

type cronGatewayTargets struct {
	teamID    string
	err       error
	keyErrors map[string]error
}

func (targets cronGatewayTargets) ResolveChatTarget(_ context.Context, chatID, projectID string) (auth.ChatTarget, error) {
	if targets.err != nil {
		return auth.ChatTarget{}, targets.err
	}
	if projectID != cronGWProjectID || (chatID != cronGWChatID && chatID != cronGWOriginChat) {
		return auth.ChatTarget{}, auth.ErrChatNotFound
	}
	return auth.ChatTarget{ChatID: chatID, ProjectID: projectID, WorkspaceID: cronGWWorkspaceID, TeamID: targets.teamID}, nil
}

func (targets cronGatewayTargets) AuthorizeAttributedKey(_ context.Context, keyID, projectID string) error {
	if projectID != cronGWProjectID {
		return auth.ErrKeyProjectMismatch
	}
	if err := targets.keyErrors[keyID]; err != nil {
		return err
	}
	return nil
}

type cronDeliveryOverride struct {
	url  string
	body string
	kind string
}

type cronControlPlaneStub struct {
	mu                   sync.Mutex
	auth                 *cron.Authenticator
	occurrence           cron.Occurrence
	admitCount           int
	resolveCount         int
	failFirstAdmit       bool
	failBeforeFirstAdmit bool
	resolveStatus        int
}

func newCronControlPlaneStub(occurrence cron.Occurrence) *cronControlPlaneStub {
	return &cronControlPlaneStub{auth: cron.NewAuthenticator(cronGWSecret), occurrence: occurrence}
}

func (stub *cronControlPlaneStub) snapshot() (cron.Occurrence, int) {
	stub.mu.Lock()
	defer stub.mu.Unlock()
	return stub.occurrence, stub.admitCount
}

func (stub *cronControlPlaneStub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, err := stub.auth.VerifyRequest(r, cron.AudienceControlPlane, r.Body)
	if err != nil {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	switch {
	case r.URL.Path == "/internal/v1/crons/tool":
		writeCronStubData(w, json.RawMessage(`[]`))
	case strings.HasSuffix(r.URL.Path, "/resolve"):
		stub.mu.Lock()
		stub.resolveCount++
		occurrence := stub.occurrence
		resolveStatus := stub.resolveStatus
		stub.mu.Unlock()
		if resolveStatus != 0 {
			w.WriteHeader(resolveStatus)
			_, _ = io.WriteString(w, `{"error":{"code":"resolve_failed"}}`)
			return
		}
		var request cron.DeliveryRequest
		if json.Unmarshal(body, &request) != nil || request.LeaseToken != cronGWLease {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		writeCronStubData(w, occurrence)
	case strings.HasSuffix(r.URL.Path, "/admit"):
		var request struct {
			LeaseToken        string `json:"lease_token"`
			TurnID            string `json:"turn_id"`
			DispatchMode      string `json:"dispatch_mode"`
			ExecutionAPIKeyID string `json:"execution_api_key_id"`
		}
		if json.Unmarshal(body, &request) != nil || request.LeaseToken != cronGWLease || !cron.ValidID(request.ExecutionAPIKeyID, "key") {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		stub.mu.Lock()
		stub.admitCount++
		outcome := "admitted"
		fail := stub.failFirstAdmit && stub.admitCount == 1
		failBeforeUpdate := fail && stub.failBeforeFirstAdmit
		if stub.occurrence.Status == "admitted" || stub.occurrence.Status == "delivered" {
			outcome = "already_admitted"
		} else if !failBeforeUpdate {
			stub.occurrence.Status = "admitted"
			stub.occurrence.ExecutionAPIKeyID = &request.ExecutionAPIKeyID
			stub.occurrence.TurnID = request.TurnID
			stub.occurrence.DispatchMode = request.DispatchMode
		}
		occurrence := stub.occurrence
		stub.mu.Unlock()
		if fail {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = io.WriteString(w, `{"error":{"code":"ack_lost"}}`)
			return
		}
		writeCronStubData(w, cron.Admission{Occurrence: occurrence, Outcome: outcome})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func writeCronStubData(w http.ResponseWriter, data any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
}

type cronBlockingProvider struct {
	started chan struct{}
	release chan struct{}
	mu      sync.Mutex
	calls   int
}

func (provider *cronBlockingProvider) Chat(ctx context.Context, model string, _ []orchestrator.Message, _ []orchestrator.Tool) (orchestrator.ProviderResponse, error) {
	provider.mu.Lock()
	provider.calls++
	call := provider.calls
	provider.mu.Unlock()
	if call == 1 {
		close(provider.started)
		select {
		case <-ctx.Done():
			return orchestrator.ProviderResponse{}, ctx.Err()
		case <-provider.release:
		}
	}
	return orchestrator.ProviderResponse{Message: orchestrator.AssistantMessage{Role: "assistant", Content: "done"}, Model: model}, nil
}

type cronGatewayProvider struct {
	mu    sync.Mutex
	calls [][]orchestrator.Message
}

func (provider *cronGatewayProvider) Chat(_ context.Context, model string, messages []orchestrator.Message, _ []orchestrator.Tool) (orchestrator.ProviderResponse, error) {
	provider.mu.Lock()
	provider.calls = append(provider.calls, append([]orchestrator.Message(nil), messages...))
	provider.mu.Unlock()
	return orchestrator.ProviderResponse{Message: orchestrator.AssistantMessage{Role: "assistant", Content: "done"}, Model: model}, nil
}

func (provider *cronGatewayProvider) Calls() [][]orchestrator.Message {
	provider.mu.Lock()
	defer provider.mu.Unlock()
	calls := make([][]orchestrator.Message, len(provider.calls))
	for index, messages := range provider.calls {
		calls[index] = append([]orchestrator.Message(nil), messages...)
	}
	return calls
}

type cronGatewayContextStore struct {
	mu   sync.Mutex
	rows map[string]chatcontext.Row
	err  error
}

func (store *cronGatewayContextStore) Load(_ context.Context, _, _, chatID string) (chatcontext.Row, error) {
	store.mu.Lock()
	defer store.mu.Unlock()
	if store.err != nil {
		return chatcontext.Row{}, store.err
	}
	return store.rows[chatID], nil
}

func (store *cronGatewayContextStore) Upsert(_ context.Context, _, _, chatID string, contents []byte, compactAtSeq *int64) error {
	store.mu.Lock()
	defer store.mu.Unlock()
	store.rows[chatID] = chatcontext.Row{Found: true, Context: append([]byte(nil), contents...), CompactAtSeq: compactAtSeq}
	return nil
}

func newCronDeliveryAPI(t *testing.T, occurrence cron.Occurrence, provider orchestrator.Provider) (*api, *chat.Manager, *httptest.Server) {
	api, manager, server, _ := newCronDeliveryAPIWithStoreAndTeams(t, occurrence, provider, cronGWTeamID, cronGWTeamID)
	return api, manager, server
}

func newCronDeliveryAPIWithStore(t *testing.T, occurrence cron.Occurrence, provider orchestrator.Provider) (*api, *chat.Manager, *httptest.Server, *cronGatewayContextStore) {
	return newCronDeliveryAPIWithStoreAndTeams(t, occurrence, provider, cronGWTeamID, cronGWTeamID)
}

func newCronDeliveryAPIWithStoreAndTeams(t *testing.T, occurrence cron.Occurrence, provider orchestrator.Provider, runtimeTeamID, targetTeamID string) (*api, *chat.Manager, *httptest.Server, *cronGatewayContextStore) {
	t.Helper()
	team := orchestrator.TeamDefinition{
		ID:           runtimeTeamID,
		Orchestrator: orchestrator.AgentDefinition{ID: cronGWAgentID, Name: "orchestrator", Mode: orchestrator.ModePrimary},
	}
	resolver := cronGatewayResolver{team: team}
	runtime := orchestrator.NewRuntime(resolver, provider, subagent.Config{SubagentDepth: 1})
	store := &cronGatewayContextStore{rows: map[string]chatcontext.Row{}}
	manager := chat.NewManager(runtime, resolver, chat.Config{ContextStore: store})
	stub := newCronControlPlaneStub(occurrence)
	server := httptest.NewServer(stub)
	client, err := cron.NewClient(cron.Config{ControlPlaneURL: server.URL, ServiceSecret: cronGWSecret})
	if err != nil {
		server.Close()
		t.Fatalf("NewClient() error = %v", err)
	}
	api := &api{
		mgr: manager, authDB: cronGatewayTargets{teamID: targetTeamID},
		cronClient: client, cronAuth: cron.NewAuthenticator(cronGWSecret),
	}
	return api, manager, server, store
}

func cronOccurrence(status, chatID, scheduledAt string) cron.Occurrence {
	occurrence := cron.Occurrence{
		OccurrenceID: cronGWOccurrence, CronID: cronGWCronID, ProjectID: cronGWProjectID, APIKeyID: cronGWOriginAPIKeyID,
		WorkspaceID: cronGWWorkspaceID, OriginChatID: cronGWOriginChat, ChatID: chatID,
		TeamID: cronGWTeamID, Prompt: "scheduled prompt", ScheduledAt: scheduledAt,
		TargetMode: "same_chat", Status: status,
	}
	if status == "admitted" || status == "delivered" {
		executionAPIKeyID := cronGWExecutionAPIKeyID
		occurrence.ExecutionAPIKeyID = &executionAPIKeyID
	}
	return occurrence
}

func serveCronDelivery(t *testing.T, api *api, baseURL, occurrenceID, leaseToken string, override *cronDeliveryOverride) *httptest.ResponseRecorder {
	t.Helper()
	urlPath := "/internal/v1/crons/occurrences/" + occurrenceID + "/deliver"
	body := `{"lease_token":"` + leaseToken + `"}`
	if override != nil {
		urlPath = override.url
		body = override.body
	}
	request := httptest.NewRequest(http.MethodPost, urlPath, strings.NewReader(body))
	if override == nil || override.kind == "signed" || override.kind == "tampered" {
		signedBody := body
		if override != nil && override.kind == "tampered" {
			signedBody = `{"lease_token":"` + leaseToken + `"}`
		}
		headers, err := cron.NewAuthenticator(cronGWSecret).Headers(cron.AudienceExecutionPlane, http.MethodPost, request.URL.EscapedPath(), []byte(signedBody))
		if err != nil {
			t.Fatalf("sign request: %v", err)
		}
		request.Header = headers
	}
	router := chi.NewRouter()
	router.Post("/internal/v1/crons/occurrences/{occurrence_id}/deliver", http.HandlerFunc(api.deliverCronOccurrence))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	return response
}

func waitForCronChatEvent(t *testing.T, live *chat.Chat, eventType string) orchestrator.Event {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		for _, event := range live.Replay(0) {
			if event.Type == eventType {
				return event
			}
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("event %q not emitted", eventType)
	return orchestrator.Event{}
}

func TestCronDeliveryStartsTurnWithSignedReceiptAndExactWakeup(t *testing.T) {
	occurrence := cronOccurrence("dispatching", cronGWOriginChat, "2001-01-01T00:00:00Z")
	api, manager, server := newCronDeliveryAPI(t, occurrence, &cronGatewayProvider{})
	defer server.Close()
	recorder := serveCronDelivery(t, api, server.URL, cronGWOccurrence, cronGWLease, nil)
	if recorder.Code != http.StatusAccepted {
		t.Fatalf("delivery status = %d, want 202: %s", recorder.Code, recorder.Body.String())
	}
	var receipt cron.DeliveryReceipt
	if err := json.Unmarshal(recorder.Body.Bytes(), &receipt); err != nil {
		t.Fatalf("decode receipt: %v", err)
	}
	if receipt.Status != "accepted" || receipt.ChatID != cronGWOriginChat || receipt.TurnID == "" || receipt.DispatchMode != "turn_started" {
		t.Fatalf("receipt = %+v", receipt)
	}
	live, ok := manager.Get(cronGWOriginChat)
	if !ok {
		t.Fatal("delivery did not create the destination chat")
	}
	waitForCronChatEvent(t, live, orchestrator.EventTurnCompleted)
	admitted, _ := server.Config.Handler.(*cronControlPlaneStub).snapshot()
	if admitted.ExecutionAPIKeyID == nil || *admitted.ExecutionAPIKeyID != cronGWOriginAPIKeyID {
		t.Fatalf("new-turn execution key = %v, want origin key", admitted.ExecutionAPIKeyID)
	}
	starts, wakeups := 0, 0
	for _, event := range live.Replay(0) {
		switch event.Type {
		case orchestrator.EventTurnStarted:
			starts++
			if event.Payload["source"] != "cron" || event.Payload["input"] != "scheduled prompt" {
				t.Errorf("turn.started payload = %+v", event.Payload)
			}
		case orchestrator.EventChatCronWakeup:
			wakeups++
			if event.Agent != nil || event.TurnID == nil || event.Payload["dispatch_mode"] != "turn_started" || len(event.Payload) != 7 {
				t.Errorf("wakeup envelope/payload = %+v", event)
			}
			if event.Payload["cron_id"] != cronGWCronID || event.Payload["occurrence_id"] != cronGWOccurrence || event.Payload["prompt"] != "scheduled prompt" || event.Payload["target_mode"] != "same_chat" {
				t.Errorf("wakeup payload = %+v", event.Payload)
			}
		}
	}
	if starts != 1 || wakeups != 1 {
		t.Fatalf("turn starts=%d wakeups=%d", starts, wakeups)
	}
}

func TestCronDeliveryInjectsActiveTurnAndKeepsHumanSource(t *testing.T) {
	provider := &cronBlockingProvider{started: make(chan struct{}), release: make(chan struct{})}
	var releaseOnce sync.Once
	releaseProvider := func() { releaseOnce.Do(func() { close(provider.release) }) }
	defer releaseProvider()
	occurrence := cronOccurrence("dispatching", cronGWOriginChat, "2035-01-01T00:00:00Z")
	api, manager, server, store := newCronDeliveryAPIWithStore(t, occurrence, provider)
	defer server.Close()
	live, err := manager.GetOrCreate(context.Background(), cronGWProjectID, cronGWWorkspaceID, cronGWOriginChat)
	if err != nil {
		t.Fatalf("GetOrCreate() error = %v", err)
	}
	if err := live.StartTurn(auth.WithIdentity(context.Background(), auth.Identity{ProjectID: cronGWProjectID, KeyID: cronGWExecutionAPIKeyID}), "human message"); err != nil {
		t.Fatalf("StartTurn() error = %v", err)
	}
	select {
	case <-provider.started:
	case <-time.After(5 * time.Second):
		t.Fatal("provider did not start")
	}
	recorder := serveCronDelivery(t, api, server.URL, cronGWOccurrence, cronGWLease, nil)
	if recorder.Code != http.StatusAccepted {
		t.Fatalf("delivery status = %d, want 202: %s", recorder.Code, recorder.Body.String())
	}
	wakeup := waitForCronChatEvent(t, live, orchestrator.EventChatCronWakeup)
	if wakeup.TurnID == nil || *wakeup.TurnID != live.TurnID() || wakeup.Payload["dispatch_mode"] != "turn_injected" || wakeup.APIKeyID != cronGWExecutionAPIKeyID || wakeup.ActorAPIKeyID != cronGWOriginAPIKeyID {
		t.Fatalf("injected wakeup = %+v", wakeup)
	}
	admitted, _ := server.Config.Handler.(*cronControlPlaneStub).snapshot()
	if admitted.ExecutionAPIKeyID == nil || *admitted.ExecutionAPIKeyID != cronGWExecutionAPIKeyID {
		t.Fatalf("injected execution key = %v, want active turn key", admitted.ExecutionAPIKeyID)
	}
	starts := 0
	for _, event := range live.Replay(0) {
		if event.Type == orchestrator.EventTurnStarted {
			starts++
			if event.Payload["input"] != "human message" {
				t.Errorf("active turn input changed after injection: %+v", event.Payload)
			}
			if _, exists := event.Payload["source"]; exists {
				t.Errorf("human turn.started has source field: %+v", event.Payload)
			}
		}
	}
	if starts != 1 {
		t.Fatalf("turn.started count = %d, want 1", starts)
	}
	releaseProvider()
	waitForCronChatEvent(t, live, orchestrator.EventTurnCompleted)
	var contextMessages []struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	}
	userMessages := make(map[string]int)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		row, err := store.Load(context.Background(), cronGWProjectID, cronGWWorkspaceID, cronGWOriginChat)
		if err != nil {
			t.Fatalf("load persisted chat context: %v", err)
		}
		if row.Found {
			if err := json.Unmarshal(row.Context, &contextMessages); err != nil {
				t.Fatalf("decode persisted chat context: %v", err)
			}
			userMessages = make(map[string]int)
			for _, message := range contextMessages {
				if message.Role == "user" {
					userMessages[message.Content]++
				}
			}
			if userMessages["human message"] == 1 && userMessages["scheduled prompt"] == 1 {
				break
			}
		}
		time.Sleep(time.Millisecond)
	}
	if userMessages["human message"] != 1 || userMessages["scheduled prompt"] != 1 {
		t.Fatalf("injected turn context = %+v", contextMessages)
	}
}

func TestCronDeliveryRejectsRevokedOriginAndExecutionKeys(t *testing.T) {
	occurrence := cronOccurrence("dispatching", cronGWOriginChat, "2030-01-01T00:00:00Z")
	api, originManager, server := newCronDeliveryAPI(t, occurrence, &cronGatewayProvider{})
	defer originManager.Close()
	defer server.Close()
	api.authDB = cronGatewayTargets{teamID: cronGWTeamID, keyErrors: map[string]error{cronGWOriginAPIKeyID: auth.ErrKeyRevoked}}
	response := serveCronDelivery(t, api, server.URL, cronGWOccurrence, cronGWLease, nil)
	if response.Code != http.StatusNotFound {
		t.Fatalf("revoked origin delivery status = %d, want 404", response.Code)
	}
	stub := server.Config.Handler.(*cronControlPlaneStub)
	unadmitted, count := stub.snapshot()
	if count != 0 || unadmitted.Status != "dispatching" {
		t.Fatalf("revoked origin was admitted: count=%d occurrence=%+v", count, unadmitted)
	}

	provider := &cronBlockingProvider{started: make(chan struct{}), release: make(chan struct{})}
	var releaseOnce sync.Once
	releaseProvider := func() { releaseOnce.Do(func() { close(provider.release) }) }
	defer releaseProvider()
	api, manager, server := newCronDeliveryAPI(t, occurrence, provider)
	defer manager.Close()
	defer server.Close()
	api.authDB = cronGatewayTargets{teamID: cronGWTeamID, keyErrors: map[string]error{cronGWExecutionAPIKeyID: auth.ErrKeyRevoked}}
	live, err := manager.GetOrCreate(context.Background(), cronGWProjectID, cronGWWorkspaceID, cronGWOriginChat)
	if err != nil {
		t.Fatal(err)
	}
	if err := live.StartTurn(auth.WithIdentity(context.Background(), auth.Identity{ProjectID: cronGWProjectID, KeyID: cronGWExecutionAPIKeyID}), "active turn"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-provider.started:
	case <-time.After(5 * time.Second):
		t.Fatal("provider did not start")
	}
	response = serveCronDelivery(t, api, server.URL, cronGWOccurrence, cronGWLease, nil)
	if response.Code == http.StatusAccepted {
		t.Fatal("revoked execution key admitted a cron injection")
	}
	if !live.TurnInProgress() {
		t.Fatal("failed injection cancelled the unrelated active turn")
	}
	for _, event := range live.Replay(0) {
		if event.Type == orchestrator.EventChatCronWakeup {
			t.Fatal("revoked execution key emitted a cron wakeup")
		}
	}
	_, count = server.Config.Handler.(*cronControlPlaneStub).snapshot()
	if count != 0 {
		t.Fatalf("revoked execution key reached admission %d times", count)
	}
	releaseProvider()
	waitForCronChatEvent(t, live, orchestrator.EventTurnCompleted)
}

func TestRevokedCronOriginKeepsOriginalAdmissionReceiptAndActiveTurn(t *testing.T) {
	provider := &cronBlockingProvider{started: make(chan struct{}), release: make(chan struct{})}
	var releaseOnce sync.Once
	releaseProvider := func() { releaseOnce.Do(func() { close(provider.release) }) }
	defer releaseProvider()
	occurrence := cronOccurrence("dispatching", cronGWOriginChat, "2030-01-01T00:00:00Z")
	api, manager, server := newCronDeliveryAPI(t, occurrence, provider)
	defer manager.Close()
	defer server.Close()
	live, err := manager.GetOrCreate(context.Background(), cronGWProjectID, cronGWWorkspaceID, cronGWOriginChat)
	if err != nil {
		t.Fatal(err)
	}
	if err := live.StartTurn(auth.WithIdentity(context.Background(), auth.Identity{ProjectID: cronGWProjectID, KeyID: cronGWExecutionAPIKeyID}), "active turn"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-provider.started:
	case <-time.After(5 * time.Second):
		t.Fatal("provider did not start")
	}
	stub := server.Config.Handler.(*cronControlPlaneStub)
	stub.mu.Lock()
	stub.occurrence.Status = "admitted"
	stub.occurrence.ExecutionAPIKeyID = stringPointer(cronGWExecutionAPIKeyID)
	stub.occurrence.TurnID = live.TurnID()
	stub.occurrence.DispatchMode = "turn_injected"
	stub.mu.Unlock()
	api.authDB = cronGatewayTargets{teamID: cronGWTeamID, keyErrors: map[string]error{cronGWOriginAPIKeyID: auth.ErrKeyRevoked}}
	response := serveCronDelivery(t, api, server.URL, cronGWOccurrence, cronGWLease, nil)
	if response.Code != http.StatusAccepted || !strings.Contains(response.Body.String(), `"turn_id":"`+live.TurnID()+`"`) {
		t.Fatalf("duplicate admitted receipt = %d %s", response.Code, response.Body.String())
	}
	if !live.TurnInProgress() {
		t.Fatal("revoking the origin key cancelled the active execution-key turn")
	}
	for _, event := range live.Replay(0) {
		if event.Type == orchestrator.EventChatCronWakeup {
			t.Fatal("duplicate admitted occurrence replayed the provider input")
		}
	}
	releaseProvider()
	waitForCronChatEvent(t, live, orchestrator.EventTurnCompleted)
}

func TestNewCronTurnReauthorizationOutlivesDeliveryRequest(t *testing.T) {
	provider := &cronBlockingProvider{started: make(chan struct{}), release: make(chan struct{})}
	var releaseOnce sync.Once
	releaseProvider := func() { releaseOnce.Do(func() { close(provider.release) }) }
	defer releaseProvider()
	occurrence := cronOccurrence("dispatching", cronGWOriginChat, "2030-01-01T00:00:00Z")
	api, manager, server := newCronDeliveryAPI(t, occurrence, provider)
	defer manager.Close()
	defer server.Close()
	path := "/internal/v1/crons/occurrences/" + cronGWOccurrence + "/deliver"
	requestCtx, cancel := context.WithCancel(context.Background())
	request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"lease_token":"`+cronGWLease+`"}`)).WithContext(requestCtx)
	body := `{"lease_token":"` + cronGWLease + `"}`
	headers, err := cron.NewAuthenticator(cronGWSecret).Headers(cron.AudienceExecutionPlane, http.MethodPost, request.URL.EscapedPath(), []byte(body))
	if err != nil {
		t.Fatal(err)
	}
	request.Header = headers
	router := chi.NewRouter()
	router.Post("/internal/v1/crons/occurrences/{occurrence_id}/deliver", http.HandlerFunc(api.deliverCronOccurrence))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	cancel()
	if response.Code != http.StatusAccepted {
		t.Fatalf("delivery status = %d, want 202: %s", response.Code, response.Body.String())
	}
	live, ok := manager.Get(cronGWOriginChat)
	if !ok {
		t.Fatal("delivery did not create the chat")
	}
	select {
	case <-provider.started:
	case <-time.After(5 * time.Second):
		t.Fatal("provider did not start")
	}
	if !live.TurnInProgress() {
		t.Fatal("request cancellation stopped the admitted turn")
	}
	releaseProvider()
	waitForCronChatEvent(t, live, orchestrator.EventTurnCompleted)
}

func stringPointer(value string) *string {
	return &value
}

func TestCronNewChatUsesControlPlaneDestinationWithoutCopyingHistory(t *testing.T) {
	occurrence := cronOccurrence("dispatching", cronGWChatID, "2030-01-01T00:00:00Z")
	occurrence.TargetMode = "new_chat"
	provider := &cronGatewayProvider{}
	api, manager, server := newCronDeliveryAPI(t, occurrence, provider)
	defer server.Close()
	recorder := serveCronDelivery(t, api, server.URL, cronGWOccurrence, cronGWLease, nil)
	if recorder.Code != http.StatusAccepted {
		t.Fatalf("new-chat delivery status = %d, want 202: %s", recorder.Code, recorder.Body.String())
	}
	live, ok := manager.Get(cronGWChatID)
	if !ok {
		t.Fatal("control-plane destination chat was not resolved")
	}
	if _, ok := manager.Get(cronGWOriginChat); ok {
		t.Fatal("gateway opened the origin chat instead of the control-plane destination")
	}
	waitForCronChatEvent(t, live, orchestrator.EventTurnCompleted)
	calls := provider.Calls()
	if len(calls) != 1 || len(calls[0]) < 2 || calls[0][len(calls[0])-1].Content != "scheduled prompt" {
		t.Fatalf("new-chat provider history = %+v", calls)
	}
	for _, message := range calls[0] {
		if strings.Contains(message.Content, "origin history") {
			t.Fatal("new chat copied origin history")
		}
	}
	wakeups := 0
	for _, event := range live.Replay(0) {
		if event.Type == orchestrator.EventChatCronWakeup {
			wakeups++
			if event.Payload["target_mode"] != "new_chat" || event.Payload["dispatch_mode"] != "turn_started" {
				t.Errorf("new-chat wakeup payload = %+v", event.Payload)
			}
		}
	}
	if wakeups != 1 {
		t.Fatalf("new-chat wakeup count = %d, want 1", wakeups)
	}
}

func TestCronDeliveryReturnsPriorReceiptWithoutLocalReplay(t *testing.T) {
	occurrence := cronOccurrence("admitted", cronGWOriginChat, "2030-01-01T00:00:00Z")
	occurrence.TurnID = "cmpl_01J5ZYXWVTSRQPNMKJHGFEDCBA"
	occurrence.DispatchMode = "turn_started"
	api, manager, server := newCronDeliveryAPI(t, occurrence, &cronGatewayProvider{})
	defer server.Close()
	recorder := serveCronDelivery(t, api, server.URL, cronGWOccurrence, cronGWLease, nil)
	if recorder.Code != http.StatusAccepted {
		t.Fatalf("duplicate status = %d, want 202: %s", recorder.Code, recorder.Body.String())
	}
	var receipt cron.DeliveryReceipt
	if err := json.Unmarshal(recorder.Body.Bytes(), &receipt); err != nil {
		t.Fatalf("decode receipt: %v", err)
	}
	if receipt.TurnID != occurrence.TurnID || receipt.DispatchMode != occurrence.DispatchMode {
		t.Fatalf("duplicate receipt = %+v, want prior turn %s", receipt, occurrence.TurnID)
	}
	if _, ok := manager.Get(cronGWOriginChat); ok {
		t.Fatal("already-admitted receipt created a local chat")
	}
}

func TestCronDeliveryReturnsDeliveredReceiptWithoutReplay(t *testing.T) {
	occurrence := cronOccurrence("delivered", cronGWOriginChat, "2030-01-01T00:00:00Z")
	occurrence.TurnID = "cmpl_01J5ABCDEFGHJKMNPQRSTVWXYZ"
	occurrence.DispatchMode = "turn_injected"
	api, manager, server := newCronDeliveryAPI(t, occurrence, &cronGatewayProvider{})
	defer server.Close()
	recorder := serveCronDelivery(t, api, server.URL, cronGWOccurrence, cronGWLease, nil)
	if recorder.Code != http.StatusAccepted {
		t.Fatalf("delivered duplicate status = %d, want 202: %s", recorder.Code, recorder.Body.String())
	}
	var receipt cron.DeliveryReceipt
	if err := json.Unmarshal(recorder.Body.Bytes(), &receipt); err != nil {
		t.Fatalf("decode receipt: %v", err)
	}
	if receipt.TurnID != occurrence.TurnID || receipt.DispatchMode != occurrence.DispatchMode {
		t.Fatalf("delivered receipt = %+v, want prior receipt", receipt)
	}
	if _, ok := manager.Get(cronGWOriginChat); ok {
		t.Fatal("delivered receipt inserted a local message")
	}
}

func TestCronDeliveryReconcilesLostAdmissionAcknowledgementWithoutDoubleStart(t *testing.T) {
	occurrence := cronOccurrence("dispatching", cronGWOriginChat, "2030-01-01T00:00:00Z")
	api, manager, server := newCronDeliveryAPI(t, occurrence, &cronGatewayProvider{})
	stub := server.Config.Handler.(*cronControlPlaneStub)
	stub.failFirstAdmit = true
	defer server.Close()
	recorder := serveCronDelivery(t, api, server.URL, cronGWOccurrence, cronGWLease, nil)
	if recorder.Code != http.StatusAccepted {
		t.Fatalf("reconciled status = %d, want 202: %s", recorder.Code, recorder.Body.String())
	}
	live, ok := manager.Get(cronGWOriginChat)
	if !ok {
		t.Fatal("target chat was not resolved")
	}
	waitForCronChatEvent(t, live, orchestrator.EventTurnCompleted)
	wakeups, starts := 0, 0
	for _, event := range live.Replay(0) {
		switch event.Type {
		case orchestrator.EventChatCronWakeup:
			wakeups++
		case orchestrator.EventTurnStarted:
			starts++
		}
	}
	if wakeups != 1 || starts != 1 {
		t.Fatalf("ambiguous admission wakeups=%d starts=%d", wakeups, starts)
	}
	admitted, count := stub.snapshot()
	if count != 1 || admitted.Status != "admitted" {
		t.Fatalf("admit count=%d occurrence=%+v", count, admitted)
	}
}

func TestCronDeliveryRetriesSameAdmissionWhenFirstRequestWasNotCommitted(t *testing.T) {
	occurrence := cronOccurrence("dispatching", cronGWOriginChat, "2030-01-01T00:00:00Z")
	api, manager, server := newCronDeliveryAPI(t, occurrence, &cronGatewayProvider{})
	stub := server.Config.Handler.(*cronControlPlaneStub)
	stub.failFirstAdmit = true
	stub.failBeforeFirstAdmit = true
	defer server.Close()
	recorder := serveCronDelivery(t, api, server.URL, cronGWOccurrence, cronGWLease, nil)
	if recorder.Code != http.StatusAccepted {
		t.Fatalf("reconciled delivery status = %d, want 202: %s", recorder.Code, recorder.Body.String())
	}
	if _, ok := manager.Get(cronGWOriginChat); !ok {
		t.Fatal("successful retried admission did not resolve the target chat")
	}
	admitted, count := stub.snapshot()
	if count != 2 || admitted.Status != "admitted" || admitted.DispatchMode != "turn_started" {
		t.Fatalf("reconciled admission count=%d occurrence=%+v", count, admitted)
	}
}

func TestCronDeliveryRejectsFullInboxBeforeAdmissionAndReconcilesPending(t *testing.T) {
	provider := &cronBlockingProvider{started: make(chan struct{}), release: make(chan struct{})}
	var releaseOnce sync.Once
	releaseProvider := func() { releaseOnce.Do(func() { close(provider.release) }) }
	defer releaseProvider()
	occurrence := cronOccurrence("dispatching", cronGWOriginChat, "2030-01-01T00:00:00Z")
	api, manager, server := newCronDeliveryAPI(t, occurrence, provider)
	defer server.Close()
	live, err := manager.GetOrCreate(context.Background(), cronGWProjectID, cronGWWorkspaceID, cronGWOriginChat)
	if err != nil {
		t.Fatalf("GetOrCreate() error = %v", err)
	}
	if err := live.StartTurn(auth.WithIdentity(context.Background(), auth.Identity{ProjectID: cronGWProjectID, KeyID: cronGWExecutionAPIKeyID}), "active human turn"); err != nil {
		t.Fatalf("StartTurn() error = %v", err)
	}
	select {
	case <-provider.started:
	case <-time.After(5 * time.Second):
		t.Fatal("provider did not start")
	}
	for range orchestrator.DefaultDeliveryInboxCapacity {
		if _, injected, err := live.DeliverSynthetic(context.Background(), "filler", chat.DeliveryOptions{}); err != nil || !injected {
			t.Fatalf("filler delivery = injected %v, error %v", injected, err)
		}
	}
	recorder := serveCronDelivery(t, api, server.URL, cronGWOccurrence, cronGWLease, nil)
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("full inbox status = %d, want 503: %s", recorder.Code, recorder.Body.String())
	}
	stub := server.Config.Handler.(*cronControlPlaneStub)
	_, count := stub.snapshot()
	if count != 0 {
		t.Fatalf("full inbox admitted the occurrence %d times", count)
	}
	releaseProvider()
	waitForCronChatEvent(t, live, orchestrator.EventTurnCompleted)
	for _, event := range live.Replay(0) {
		if event.Type == orchestrator.EventChatCronWakeup {
			t.Fatal("full inbox emitted a cron wakeup")
		}
	}
}

func TestCronDeliveryRejectsForeignTargetAndTeamMismatch(t *testing.T) {
	for _, test := range []struct {
		name        string
		workspaceID string
		teamID      string
		want        int
	}{
		{name: "workspace mismatch", workspaceID: "wsp_01J5ZYXWVTSRQPNMKJHGFEDCBA", teamID: cronGWTeamID, want: http.StatusNotFound},
		{name: "team mismatch", workspaceID: cronGWWorkspaceID, teamID: "team_01J5ZYXWVTSRQPNMKJHGFEDCBA", want: http.StatusNotFound},
	} {
		t.Run(test.name, func(t *testing.T) {
			occurrence := cronOccurrence("dispatching", cronGWOriginChat, "2030-01-01T00:00:00Z")
			occurrence.WorkspaceID = test.workspaceID
			occurrence.TeamID = test.teamID
			api, _, server := newCronDeliveryAPI(t, occurrence, &cronGatewayProvider{})
			defer server.Close()
			recorder := serveCronDelivery(t, api, server.URL, cronGWOccurrence, cronGWLease, nil)
			if recorder.Code != test.want {
				t.Fatalf("status = %d, want %d: %s", recorder.Code, test.want, recorder.Body.String())
			}
		})
	}
	foreignProject := cronOccurrence("dispatching", cronGWOriginChat, "2030-01-01T00:00:00Z")
	foreignProject.ProjectID = "prj_01J5ZYXWVTSRQPNMKJHGFEDCBA"
	foreignAPI, _, foreignServer := newCronDeliveryAPI(t, foreignProject, &cronGatewayProvider{})
	defer foreignServer.Close()
	foreignResponse := serveCronDelivery(t, foreignAPI, foreignServer.URL, cronGWOccurrence, cronGWLease, nil)
	if foreignResponse.Code != http.StatusNotFound {
		t.Fatalf("cross-project occurrence status = %d, want 404", foreignResponse.Code)
	}

	occurrence := cronOccurrence("dispatching", cronGWOriginChat, "2030-01-01T00:00:00Z")
	api, _, server, _ := newCronDeliveryAPIWithStoreAndTeams(t, occurrence, &cronGatewayProvider{}, "team_01J5ZYXWVTSRQPNMKJHGFEDCBA", cronGWTeamID)
	defer server.Close()
	recorder := serveCronDelivery(t, api, server.URL, cronGWOccurrence, cronGWLease, nil)
	if recorder.Code != http.StatusConflict {
		t.Fatalf("runtime team mismatch status = %d, want 409: %s", recorder.Code, recorder.Body.String())
	}
}

func TestConcurrentCronDeliveriesAdmitOnlyOnce(t *testing.T) {
	occurrence := cronOccurrence("dispatching", cronGWOriginChat, "2030-01-01T00:00:00Z")
	api, manager, server := newCronDeliveryAPI(t, occurrence, &cronGatewayProvider{})
	defer server.Close()
	type result struct {
		status  int
		receipt cron.DeliveryReceipt
	}
	results := make(chan result, 2)
	for range 2 {
		go func() {
			response := serveCronDelivery(t, api, server.URL, cronGWOccurrence, cronGWLease, nil)
			var receipt cron.DeliveryReceipt
			_ = json.Unmarshal(response.Body.Bytes(), &receipt)
			results <- result{status: response.Code, receipt: receipt}
		}()
	}
	first, second := <-results, <-results
	if first.status != http.StatusAccepted || second.status != http.StatusAccepted || first.receipt.TurnID != second.receipt.TurnID {
		t.Fatalf("concurrent receipts = %+v / %+v", first, second)
	}
	live, ok := manager.Get(cronGWOriginChat)
	if !ok {
		t.Fatal("concurrent deliveries did not resolve chat")
	}
	waitForCronChatEvent(t, live, orchestrator.EventTurnCompleted)
	wakeupCount, startCount := 0, 0
	for _, event := range live.Replay(0) {
		switch event.Type {
		case orchestrator.EventChatCronWakeup:
			wakeupCount++
		case orchestrator.EventTurnStarted:
			startCount++
		}
	}
	if wakeupCount != 1 || startCount != 1 {
		t.Fatalf("concurrent wakeups=%d turn starts=%d", wakeupCount, startCount)
	}
	admitted, count := server.Config.Handler.(*cronControlPlaneStub).snapshot()
	if count < 1 || admitted.Status != "admitted" {
		t.Fatalf("concurrent admission count=%d occurrence=%+v", count, admitted)
	}
}

func TestCronDeliveryAcceptsExpiredScheduledPendingOccurrence(t *testing.T) {
	occurrence := cronOccurrence("dispatching", cronGWOriginChat, "2000-01-01T00:00:00Z")
	api, _, server := newCronDeliveryAPI(t, occurrence, &cronGatewayProvider{})
	defer server.Close()
	recorder := serveCronDelivery(t, api, server.URL, cronGWOccurrence, cronGWLease, nil)
	if recorder.Code != http.StatusAccepted {
		t.Fatalf("expired pending occurrence status = %d, want 202: %s", recorder.Code, recorder.Body.String())
	}
}

func TestCronDeliveryRejectsMissingOrTamperedAuthenticationAndPublicAlias(t *testing.T) {
	occurrence := cronOccurrence("dispatching", cronGWOriginChat, "2030-01-01T00:00:00Z")
	api, _, server := newCronDeliveryAPI(t, occurrence, &cronGatewayProvider{})
	defer server.Close()
	path := "/internal/v1/crons/occurrences/" + cronGWOccurrence + "/deliver"
	for _, test := range []cronDeliveryOverride{
		{kind: "missing", url: path, body: `{"lease_token":"` + cronGWLease + `"}`},
		{kind: "tampered", url: path, body: `{"lease_token":"` + strings.Repeat("0", 32) + `"}`},
		{kind: "signed", url: path + "?x=1", body: `{"lease_token":"` + cronGWLease + `"}`},
		{kind: "public", url: "/api/v1/crons/occurrences/" + cronGWOccurrence + "/deliver", body: `{"lease_token":"` + cronGWLease + `"}`},
	} {
		t.Run(test.kind, func(t *testing.T) {
			recorder := serveCronDelivery(t, api, server.URL, cronGWOccurrence, cronGWLease, &test)
			if test.kind == "public" {
				if recorder.Code != http.StatusNotFound {
					t.Fatalf("public alias status = %d, want 404", recorder.Code)
				}
			} else if recorder.Code != http.StatusUnauthorized {
				t.Fatalf("authentication status = %d, want 401: %s", recorder.Code, recorder.Body.String())
			}
		})
	}
}

func TestCronDeliveryStrictBodyAndBound(t *testing.T) {
	occurrence := cronOccurrence("dispatching", cronGWOriginChat, "2030-01-01T00:00:00Z")
	api, _, server := newCronDeliveryAPI(t, occurrence, &cronGatewayProvider{})
	defer server.Close()
	for _, body := range []string{
		`{"lease_token":"` + cronGWLease + `","extra":true}`,
		`{"lease_token":"bad"}`,
		`{"lease_token":"` + cronGWLease + `"} {}`,
		`{"lease_token":"` + cronGWLease + `","lease_token":"` + cronGWLease + `"}`,
		`{`,
	} {
		recorder := serveCronDelivery(t, api, server.URL, cronGWOccurrence, cronGWLease, &cronDeliveryOverride{
			url: "/internal/v1/crons/occurrences/" + cronGWOccurrence + "/deliver", body: body, kind: "signed",
		})
		if recorder.Code != http.StatusBadRequest {
			t.Errorf("strict body status = %d, want 400: %s", recorder.Code, recorder.Body.String())
		}
	}
	recorder := serveCronDelivery(t, api, server.URL, cronGWOccurrence, cronGWLease, &cronDeliveryOverride{
		url: "/internal/v1/crons/occurrences/" + cronGWOccurrence + "/deliver", body: strings.Repeat("x", cron.MaxBodyBytes+1), kind: "signed",
	})
	if recorder.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized body status = %d, want 413", recorder.Code)
	}
}

func TestCronDeliveryRejectsInvalidPathStatusAndReceipt(t *testing.T) {
	occurrence := cronOccurrence("dispatching", cronGWOriginChat, "2030-01-01T00:00:00Z")
	api, _, server := newCronDeliveryAPI(t, occurrence, &cronGatewayProvider{})
	defer server.Close()
	invalidID := serveCronDelivery(t, api, server.URL, "occ_bad", cronGWLease, nil)
	if invalidID.Code != http.StatusNotFound {
		t.Fatalf("invalid occurrence id status = %d, want 404", invalidID.Code)
	}
	stub := server.Config.Handler.(*cronControlPlaneStub)
	for _, status := range []string{"cancelled", "failed"} {
		stub.mu.Lock()
		stub.occurrence.Status = status
		stub.mu.Unlock()
		response := serveCronDelivery(t, api, server.URL, cronGWOccurrence, cronGWLease, nil)
		if response.Code != http.StatusConflict {
			t.Fatalf("%s occurrence status = %d, want 409", status, response.Code)
		}
	}
	stub.mu.Lock()
	stub.occurrence.Status = "admitted"
	stub.occurrence.TurnID = ""
	stub.occurrence.DispatchMode = "turn_started"
	stub.mu.Unlock()
	invalidReceipt := serveCronDelivery(t, api, server.URL, cronGWOccurrence, cronGWLease, nil)
	if invalidReceipt.Code != http.StatusBadGateway {
		t.Fatalf("invalid prior receipt status = %d, want 502", invalidReceipt.Code)
	}
}

func TestCronDeliveryFailsClosedForConfigurationAndResolutionErrors(t *testing.T) {
	occurrence := cronOccurrence("dispatching", cronGWOriginChat, "2030-01-01T00:00:00Z")
	api, _, server := newCronDeliveryAPI(t, occurrence, &cronGatewayProvider{})
	defer server.Close()
	api.cronAuth = nil
	request := serveCronDelivery(t, api, server.URL, cronGWOccurrence, cronGWLease, nil)
	if request.Code != http.StatusServiceUnavailable {
		t.Fatalf("missing authenticator status = %d, want 503", request.Code)
	}
	api.cronAuth = cron.NewAuthenticator(cronGWSecret)
	api.cronClient = nil
	request = serveCronDelivery(t, api, server.URL, cronGWOccurrence, cronGWLease, nil)
	if request.Code != http.StatusServiceUnavailable {
		t.Fatalf("missing service client status = %d, want 503", request.Code)
	}
	api.cronClient, _ = cron.NewClient(cron.Config{ControlPlaneURL: server.URL, ServiceSecret: cronGWSecret})
	stub := server.Config.Handler.(*cronControlPlaneStub)
	stub.mu.Lock()
	stub.resolveStatus = http.StatusNotFound
	stub.mu.Unlock()
	request = serveCronDelivery(t, api, server.URL, cronGWOccurrence, cronGWLease, nil)
	if request.Code != http.StatusNotFound {
		t.Fatalf("control-plane not-found status = %d, want 404", request.Code)
	}
}

func TestCronAdmissionReconciliationFailsClosed(t *testing.T) {
	for _, test := range []struct {
		name       string
		status     string
		mutate     func(*cronControlPlaneStub)
		cancel     bool
		wantError  bool
		wantResult string
	}{
		{name: "already admitted", status: "admitted", wantResult: "already_admitted"},
		{name: "pending cancelled context", status: "dispatching", cancel: true, wantError: true},
		{name: "non-dispatching", status: "cancelled", wantError: true},
		{name: "scope mismatch", status: "dispatching", mutate: func(stub *cronControlPlaneStub) { stub.occurrence.ChatID = cronGWChatID }, wantError: true},
		{name: "resolve error", status: "dispatching", mutate: func(stub *cronControlPlaneStub) { stub.resolveStatus = http.StatusInternalServerError }, wantError: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			occurrence := cronOccurrence(test.status, cronGWOriginChat, "2030-01-01T00:00:00Z")
			if test.status == "admitted" {
				occurrence.TurnID = "cmpl_01J5ZYXWVTSRQPNMKJHGFEDCBA"
				occurrence.DispatchMode = "turn_started"
			}
			api, _, server := newCronDeliveryAPI(t, occurrence, &cronGatewayProvider{})
			defer server.Close()
			stub := server.Config.Handler.(*cronControlPlaneStub)
			if test.mutate != nil {
				stub.mu.Lock()
				test.mutate(stub)
				stub.mu.Unlock()
			}
			ctx := context.Background()
			if test.cancel {
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			}
			admission, err := api.reconcileCronAdmission(ctx, occurrence, cronGWLease, cronGWExecutionAPIKeyID, "cmpl_01J5ABCDEFGHJKMNPQRSTVWXYZ", "turn_started")
			if (err != nil) != test.wantError || (test.wantResult != "" && admission.Outcome != test.wantResult) {
				t.Fatalf("reconcileCronAdmission() = %+v, %v", admission, err)
			}
		})
	}
}

func TestValidateCronTargetChecksChatModeAndOwnership(t *testing.T) {
	occurrence := cronOccurrence("dispatching", cronGWOriginChat, "2030-01-01T00:00:00Z")
	if err := validateCronTarget(context.Background(), cronGatewayTargets{teamID: cronGWTeamID}, occurrence); err != nil {
		t.Fatalf("valid target error = %v", err)
	}
	for _, invalid := range []cron.Occurrence{
		{OccurrenceID: cronGWOccurrence, TargetMode: "same_chat", ChatID: cronGWChatID, OriginChatID: cronGWOriginChat},
		{OccurrenceID: cronGWOccurrence, TargetMode: "new_chat", ChatID: cronGWOriginChat, OriginChatID: cronGWOriginChat},
	} {
		if err := validateCronTarget(context.Background(), cronGatewayTargets{teamID: cronGWTeamID}, invalid); !errors.Is(err, auth.ErrChatNotFound) {
			t.Errorf("invalid target mode/scope error = %v", err)
		}
	}
	if err := validateCronTarget(context.Background(), nil, occurrence); !errors.Is(err, auth.ErrChatNotFound) {
		t.Errorf("nil target resolver error = %v", err)
	}
	if err := validateCronTarget(context.Background(), cronGatewayTargets{teamID: "team_01J5ZYXWVTSRQPNMKJHGFEDCBA"}, occurrence); !errors.Is(err, auth.ErrChatNotFound) {
		t.Errorf("team mismatch error = %v", err)
	}
	if err := validateCronTarget(context.Background(), cronGatewayTargets{err: auth.ErrDatabase}, occurrence); !errors.Is(err, auth.ErrDatabase) {
		t.Errorf("database error = %v", err)
	}
}

func TestCronDeliveryTargetAndRemoteErrorMappings(t *testing.T) {
	for _, test := range []struct {
		name string
		err  error
		want int
	}{
		{name: "database target", err: auth.ErrDatabase, want: http.StatusServiceUnavailable},
		{name: "foreign target", err: auth.ErrChatNotFound, want: http.StatusNotFound},
	} {
		t.Run(test.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			writeCronTargetError(recorder, test.err)
			if recorder.Code != test.want {
				t.Fatalf("target error status = %d, want %d", recorder.Code, test.want)
			}
		})
	}
	for _, test := range []struct {
		name string
		err  error
		want int
	}{
		{name: "revoked execution key", err: auth.ErrKeyRevoked, want: http.StatusForbidden},
		{name: "key authorization database unavailable", err: auth.ErrDatabase, want: http.StatusServiceUnavailable},
		{name: "new chat already has history", err: chat.ErrCronTargetNotFresh, want: http.StatusConflict},
		{name: "inbox full", err: chat.ErrDeliveryInboxFull, want: http.StatusServiceUnavailable},
		{name: "turn cancelled", err: chat.ErrDeliveryCancelled, want: http.StatusServiceUnavailable},
		{name: "draining", err: chat.ErrDraining, want: http.StatusServiceUnavailable},
		{name: "context cancelled", err: context.Canceled, want: http.StatusServiceUnavailable},
		{name: "deadline", err: context.DeadlineExceeded, want: http.StatusServiceUnavailable},
		{name: "invalid prompt", err: chat.ErrInvalidMessage, want: http.StatusUnprocessableEntity},
		{name: "not found", err: &cron.Error{Status: http.StatusNotFound}, want: http.StatusNotFound},
		{name: "conflict", err: &cron.Error{Status: http.StatusConflict}, want: http.StatusConflict},
		{name: "validation", err: &cron.Error{Status: http.StatusUnprocessableEntity}, want: http.StatusUnprocessableEntity},
		{name: "unavailable", err: &cron.Error{Status: http.StatusServiceUnavailable}, want: http.StatusServiceUnavailable},
		{name: "upstream", err: &cron.Error{Status: http.StatusInternalServerError}, want: http.StatusBadGateway},
		{name: "unknown", err: errors.New("safe generic error"), want: http.StatusBadGateway},
	} {
		t.Run(test.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			writeCronRemoteError(recorder, test.err)
			if recorder.Code != test.want {
				t.Fatalf("remote error status = %d, want %d", recorder.Code, test.want)
			}
		})
	}
	for _, test := range []struct {
		err  error
		want int
	}{
		{err: cron.ErrNotConfigured, want: http.StatusServiceUnavailable},
		{err: cron.ErrBodyTooLarge, want: http.StatusRequestEntityTooLarge},
		{err: cron.ErrReplay, want: http.StatusConflict},
		{err: cron.ErrNonceCapacity, want: http.StatusServiceUnavailable},
		{err: cron.ErrInvalidAuth, want: http.StatusUnauthorized},
	} {
		recorder := httptest.NewRecorder()
		writeCronAuthError(recorder, test.err)
		if recorder.Code != test.want {
			t.Errorf("authentication error %v status = %d, want %d", test.err, recorder.Code, test.want)
		}
	}
}

func TestPublicMessageCannotSetCronSource(t *testing.T) {
	occurrence := cronOccurrence("dispatching", cronGWOriginChat, "2030-01-01T00:00:00Z")
	api, manager, server := newCronDeliveryAPI(t, occurrence, &cronGatewayProvider{})
	defer server.Close()
	request := v3TestRequest(http.MethodPost, "/api/v1/atp/v3/chats/"+cronGWOriginChat+"/messages", strings.NewReader(`{"message":"human","source":"cron"}`))
	request = request.WithContext(auth.WithIdentity(context.Background(), auth.Identity{ProjectID: cronGWProjectID, KeyID: cronGWOriginAPIKeyID}))
	router := chi.NewRouter()
	router.Post("/api/v1/atp/v3/chats/{chat_id}/messages", http.HandlerFunc(api.messagesChat))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusAccepted {
		t.Fatalf("message status = %d, want 202: %s", response.Code, response.Body.String())
	}
	live, ok := manager.Get(cronGWOriginChat)
	if !ok {
		t.Fatal("human message did not create a chat")
	}
	started := waitForCronChatEvent(t, live, orchestrator.EventTurnStarted)
	if _, exists := started.Payload["source"]; exists {
		t.Fatalf("public message injected source: %+v", started.Payload)
	}
}

func TestCronDeliveryStrictHydrationFailsClosed(t *testing.T) {
	occurrence := cronOccurrence("dispatching", cronGWOriginChat, "2030-01-01T00:00:00Z")
	api, manager, server, store := newCronDeliveryAPIWithStore(t, occurrence, &cronGatewayProvider{})
	defer server.Close()
	store.err = errors.New("context storage unavailable")
	if _, err := manager.GetOrCreate(context.Background(), cronGWProjectID, cronGWWorkspaceID, cronGWOriginChat); err != nil {
		t.Fatalf("normal GetOrCreate() error = %v", err)
	}
	recorder := serveCronDelivery(t, api, server.URL, cronGWOccurrence, cronGWLease, nil)
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("cron hydration status = %d, want 503: %s", recorder.Code, recorder.Body.String())
	}
	stub := server.Config.Handler.(*cronControlPlaneStub)
	unadmitted, count := stub.snapshot()
	if count != 0 || unadmitted.Status != "dispatching" {
		t.Fatalf("failed hydration admitted occurrence: count=%d occurrence=%+v", count, unadmitted)
	}
}
