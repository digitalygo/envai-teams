package chat

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/completions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
)

type chatPrivacyStore struct {
	mu           sync.Mutex
	scopes       map[string]map[string]string
	turns        map[string]pii.Snapshot
	rev          map[string]int64
	pinned       map[string]bool
	saveCalls    int
	recoverCalls int
	recoverErr   error
	forkErr      error
}

func newChatPrivacyStore() *chatPrivacyStore {
	return &chatPrivacyStore{scopes: map[string]map[string]string{}, turns: map[string]pii.Snapshot{}, rev: map[string]int64{}, pinned: map[string]bool{}}
}

func (s *chatPrivacyStore) Begin(ctx context.Context, scope pii.Scope, claim pii.Claim, seed map[string]string) (pii.Snapshot, error) {
	if err := ctx.Err(); err != nil {
		return pii.Snapshot{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if snapshot, ok := s.turns[claim.TurnID]; ok {
		return snapshot, nil
	}
	dictionary := s.scopes[scope.ChatID]
	if dictionary == nil {
		dictionary = map[string]string{}
		s.scopes[scope.ChatID] = dictionary
		s.rev[scope.ChatID] = 1
	}
	for key, value := range seed {
		if current, ok := dictionary[key]; ok && current != value {
			return pii.Snapshot{}, pii.ErrDictionaryConflict
		}
		dictionary[key] = value
	}
	seedCopy := copyMap(dictionary)
	snapshot := pii.Snapshot{TurnID: claim.TurnID, Dictionary: copyMap(dictionary), Delta: map[string]string{}, Seed: seedCopy, Revision: s.rev[scope.ChatID], TurnRevision: 1, PinRequired: s.pinned[scope.ChatID]}
	s.turns[claim.TurnID] = snapshot
	return snapshot, nil
}

func (s *chatPrivacyStore) Save(ctx context.Context, scope pii.Scope, claim pii.Claim, expected pii.Snapshot, dictionary, delta map[string]string) (pii.Snapshot, error) {
	return s.saveFiles(ctx, scope, claim, expected, dictionary, delta, false)
}

func (s *chatPrivacyStore) SaveFiles(ctx context.Context, scope pii.Scope, claim pii.Claim, expected pii.Snapshot, dictionary, delta map[string]string) (pii.Snapshot, error) {
	return s.saveFiles(ctx, scope, claim, expected, dictionary, delta, true)
}

func (s *chatPrivacyStore) saveFiles(ctx context.Context, scope pii.Scope, claim pii.Claim, expected pii.Snapshot, dictionary map[string]string, delta map[string]string, setPinRequired bool) (pii.Snapshot, error) {
	if err := ctx.Err(); err != nil {
		return pii.Snapshot{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.saveCalls++
	current, ok := s.turns[claim.TurnID]
	if !ok || current.Revision != expected.Revision || current.TurnRevision != expected.TurnRevision {
		return pii.Snapshot{}, pii.ErrRevision
	}
	for key, value := range delta {
		s.scopes[scope.ChatID][key] = value
		current.Delta[key] = value
	}
	if !equalStringMap(s.scopes[scope.ChatID], dictionary) {
		return pii.Snapshot{}, pii.ErrDictionaryConflict
	}
	s.rev[scope.ChatID]++
	current.Dictionary = copyMap(s.scopes[scope.ChatID])
	current.Delta = copyMap(current.Delta)
	current.Revision = s.rev[scope.ChatID]
	current.TurnRevision++
	if setPinRequired {
		s.pinned[scope.ChatID] = true
	}
	current.PinRequired = s.pinned[scope.ChatID]
	s.turns[claim.TurnID] = current
	return current, nil
}

func (s *chatPrivacyStore) Recover(ctx context.Context, scope pii.Scope, turnID string) (pii.Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.recoverCalls++
	if s.recoverErr != nil {
		return pii.Snapshot{}, s.recoverErr
	}
	if err := ctx.Err(); err != nil {
		return pii.Snapshot{}, err
	}
	if turnID == "" {
		dictionary, ok := s.scopes[scope.ChatID]
		if !ok {
			return pii.Snapshot{}, pii.ErrNotFound
		}
		return pii.Snapshot{Dictionary: copyMap(dictionary), Delta: map[string]string{}, Seed: map[string]string{}, Revision: s.rev[scope.ChatID], PinRequired: s.pinned[scope.ChatID]}, nil
	}
	snapshot, ok := s.turns[turnID]
	if !ok {
		return pii.Snapshot{}, pii.ErrNotFound
	}
	return snapshot, nil
}

func (s *chatPrivacyStore) Fork(ctx context.Context, source, destination pii.Scope) (pii.Snapshot, error) {
	if s.forkErr != nil {
		return pii.Snapshot{}, s.forkErr
	}
	if err := ctx.Err(); err != nil {
		return pii.Snapshot{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	dictionary, ok := s.scopes[source.ChatID]
	if !ok {
		return pii.Snapshot{}, pii.ErrNotFound
	}
	if _, exists := s.scopes[destination.ChatID]; exists {
		return pii.Snapshot{}, pii.ErrForkConflict
	}
	s.scopes[destination.ChatID] = copyMap(dictionary)
	s.rev[destination.ChatID] = 1
	s.pinned[destination.ChatID] = s.pinned[source.ChatID]
	return pii.Snapshot{Dictionary: copyMap(dictionary), Delta: map[string]string{}, Seed: map[string]string{}, Revision: 1, PinRequired: s.pinned[source.ChatID]}, nil
}

func copyMap(source map[string]string) map[string]string {
	result := make(map[string]string, len(source))
	for key, value := range source {
		result[key] = value
	}
	return result
}

func equalStringMap(left, right map[string]string) bool {
	if len(left) != len(right) {
		return false
	}
	for key, value := range left {
		if right[key] != value {
			return false
		}
	}
	return true
}

type chatPrivacyAnalyzerRequest struct {
	Text       string            `json:"text"`
	Dictionary map[string]string `json:"dictionary"`
}

type chatPrivacyAnalyzerResponse struct {
	Results []struct {
		InputID        string `json:"input_id"`
		AnonymizedText string `json:"anonymized_text"`
		Statistics     struct {
			PlaceholderCount int `json:"placeholder_count"`
		} `json:"statistics"`
	} `json:"results"`
	DictionaryDelta map[string]string `json:"dictionary_delta"`
}

func chatPrivacyServer(t *testing.T, mode string, entered chan struct{}) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if entered != nil {
			select {
			case entered <- struct{}{}:
			default:
			}
		}
		if mode == "cancel" {
			select {
			case <-r.Context().Done():
				return
			case <-time.After(3 * time.Second):
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = w.Write([]byte(`{"code":"unavailable"}`))
				return
			}
		}
		if mode == "error" {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"code":"unavailable"}`))
			return
		}
		var request chatPrivacyAnalyzerRequest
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
			{original: "Alice Smith", token: "[FULLNAME_1]"},
			{original: "4155550123", token: "[TELEPHONENUM_1]"},
		} {
			if !strings.Contains(text, replacement.original) {
				continue
			}
			if request.Dictionary[replacement.token] != replacement.original {
				delta[replacement.token] = replacement.original
			}
			text = strings.ReplaceAll(text, replacement.original, replacement.token)
		}
		response := chatPrivacyAnalyzerResponse{DictionaryDelta: delta}
		response.Results = append(response.Results, struct {
			InputID        string `json:"input_id"`
			AnonymizedText string `json:"anonymized_text"`
			Statistics     struct {
				PlaceholderCount int `json:"placeholder_count"`
			} `json:"statistics"`
		}{InputID: "text", AnonymizedText: text})
		response.Results[0].Statistics.PlaceholderCount = strings.Count(text, "[EMAIL_1]") + strings.Count(text, "[FULLNAME_1]") + strings.Count(text, "[TELEPHONENUM_1]")
		_ = json.NewEncoder(w).Encode(response)
	}))
}

type chatPrivacyProvider struct {
	mu       sync.Mutex
	calls    int
	messages []orchestrator.Message
}

func (p *chatPrivacyProvider) Chat(_ context.Context, _ string, messages []orchestrator.Message, _ []orchestrator.Tool) (orchestrator.ProviderResponse, error) {
	p.mu.Lock()
	p.calls++
	p.messages = append([]orchestrator.Message(nil), messages...)
	p.mu.Unlock()
	return orchestrator.ProviderResponse{Message: orchestrator.AssistantMessage{Role: "assistant", Content: "Contact alice@example.test"}, PromptTokens: 1, CompletionTokens: 1, CostPresent: true}, nil
}

func newPrivacyChat(t *testing.T, provider orchestrator.Provider, mode string, entered chan struct{}) (*Manager, *Chat, *chatPrivacyProvider, *chatPrivacyStore) {
	t.Helper()
	server := chatPrivacyServer(t, mode, entered)
	t.Cleanup(server.Close)
	analyzer, err := pii.NewClient(pii.ClientConfig{BaseURL: server.URL, Token: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	store := newChatPrivacyStore()
	service, err := pii.NewService(analyzer, store)
	if err != nil {
		t.Fatal(err)
	}
	config := DefaultConfig()
	config.PIIService = service
	config.IdleEvictAfter = 0
	manager, _ := newTestManager(t, provider, config)
	manager.rt.SetPIIService(service)
	manager.rt.SetTurnAdmission(func(_ context.Context, request orchestrator.CompletionRequest) (*completions.Claim, error) {
		return &completions.Claim{ProtocolVersion: 3, TurnID: request.CompletionID, ProjectID: request.ProjectID, APIKeyID: request.APIKeyID, Token: "claim_1", Fence: 1, StartedAt: time.Now().UTC()}, nil
	})
	currentChat := getTestChat(t, manager)
	capture, _ := provider.(*chatPrivacyProvider)
	return manager, currentChat, capture, store
}

type chatPrivacySigningKey struct {
	kid        string
	privateKey ed25519.PrivateKey
}

func (s chatPrivacySigningKey) ActiveSigningKey(context.Context) (string, ed25519.PrivateKey, error) {
	return s.kid, s.privateKey, nil
}

func TestAnonymizedClientToolSignatureCoversReplayedAndLiveArgs(t *testing.T) {
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	provider := &toolHistoryProvider{responses: []orchestrator.ProviderResponse{
		toolCallResponse("call_1", "send_email", `{"to":"alice@example.test","member":"Alice Smith","phone":"4155550123","count":42}`),
		textResponse("sent"),
	}}
	def := sendEmailDef(time.Hour)
	def.Parameters = json.RawMessage(`{"type":"object","properties":{"to":{"type":"string"},"member":{"type":"string"},"phone":{"type":"string"},"count":{"type":"integer"}}}`)
	def.PII = clienttools.PIIPolicy{Input: clienttools.PIIFields{"/to": clienttools.PIIRequired, "/member": clienttools.PIIRequired, "/phone": clienttools.PIIRequired}}
	manager := managerWithClientTools(t, provider, []clienttools.Definition{def})
	server := chatPrivacyServer(t, "success", nil)
	t.Cleanup(server.Close)
	analyzer, err := pii.NewClient(pii.ClientConfig{BaseURL: server.URL, Token: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	service, err := pii.NewService(analyzer, newChatPrivacyStore())
	if err != nil {
		t.Fatal(err)
	}
	signer := clienttools.NewSigner(chatPrivacySigningKey{kid: "sig_test", privateKey: privateKey})
	manager.cfg.PIIService = service
	manager.cfg.RequestSigner = signer
	manager.rt.SetPIIService(service)
	manager.rt.SetTurnAdmission(func(_ context.Context, request orchestrator.CompletionRequest) (*completions.Claim, error) {
		return &completions.Claim{ProtocolVersion: 3, TurnID: request.CompletionID, ProjectID: request.ProjectID, APIKeyID: request.APIKeyID, Token: "claim_1", Fence: 1, StartedAt: time.Now().UTC()}, nil
	})
	currentChat := getTestChat(t, manager)
	liveEvents, cancelLive := currentChat.Subscribe()
	defer cancelLive()
	if err = currentChat.StartAnonymizedTurn(testAuthContext(), "send the requested message", nil, nil); err != nil {
		t.Fatal(err)
	}
	var live orchestrator.Event
	deadline := time.After(10 * time.Second)
	for live.Type != orchestrator.EventAgentToolRequest {
		select {
		case event := <-liveEvents:
			live = event
		case <-deadline:
			t.Fatal("live client tool request was not emitted")
		}
	}
	replayed := waitForEventType(t, currentChat, orchestrator.EventAgentToolRequest)
	for _, event := range []orchestrator.Event{live, replayed} {
		callID := event.Payload["call_id"].(string)
		toolName := event.Payload["tool_name"].(string)
		args := event.Payload["args"].(map[string]any)
		signature := event.Payload["signature"].(map[string]any)
		if args["to"] != "alice@example.test" || args["member"] != "Alice Smith" || args["phone"] != "4155550123" || args["count"] != float64(42) {
			t.Fatalf("signed authorized dispatch args were changed: %+v", args)
		}
		if signature["alg"] != "EdDSA" || signature["kid"] != "sig_test" {
			t.Fatalf("signature metadata = %+v", signature)
		}
		argsJSON, marshalErr := json.Marshal(args)
		if marshalErr != nil {
			t.Fatal(marshalErr)
		}
		canonicalArgs, canonicalErr := clienttools.CanonicalizeJSON(argsJSON)
		if canonicalErr != nil {
			t.Fatal(canonicalErr)
		}
		canonical := []byte(callID + "\n" + toolName + "\n" + string(canonicalArgs))
		signatureBytes, decodeErr := base64.RawURLEncoding.DecodeString(signature["sig"].(string))
		if decodeErr != nil || !ed25519.Verify(publicKey, canonical, signatureBytes) {
			t.Fatalf("Ed25519 signature does not verify over emitted args: event=%+v error=%v", event.Payload, decodeErr)
		}
	}
	callID := replayed.Payload["call_id"].(string)
	if err = currentChat.ResolveClientTool(callID, `{"sent":true}`, false, testAPIKeyID); err != nil {
		t.Fatal(err)
	}
	waitForEventType(t, currentChat, orchestrator.EventTurnCompleted)
	protected := false
	for _, message := range provider.request(1) {
		for _, call := range message.ToolCalls {
			if call.Name != "send_email" {
				continue
			}
			var args map[string]any
			if err := json.Unmarshal([]byte(call.Arguments), &args); err != nil {
				t.Fatal(err)
			}
			protected = args["to"] == "[EMAIL_1]" && args["member"] == "[FULLNAME_1]" && args["phone"] == "[TELEPHONENUM_1]" && args["count"] == float64(42)
		}
	}
	if !protected {
		t.Fatal("provider continuation did not get protected required fields and typed none field")
	}
}

func TestAnonymizedTurnProtectsAdmissionProviderAndTerminalWire(t *testing.T) {
	provider := &chatPrivacyProvider{}
	manager, currentChat, capture, store := newPrivacyChat(t, provider, "success", nil)
	if err := currentChat.StartAnonymizedTurn(testAuthContext(), "Please contact alice@example.test", nil, nil); err != nil {
		t.Fatal(err)
	}
	terminal := waitForEventType(t, currentChat, orchestrator.EventTurnCompleted)
	events := currentChat.Replay(0)
	if len(events) < 4 || events[0].Type != orchestrator.EventTurnAnonymizationStarted || events[1].Type != orchestrator.EventTurnStarted || events[2].Type != orchestrator.EventTurnDictionaryDelta || events[2].Payload["dictionary_delta"].(map[string]string)["[EMAIL_1]"] != "alice@example.test" {
		t.Fatalf("initial protected event order/payload: %+v", events)
	}
	if input := events[1].Payload["input"].(string); strings.Contains(input, "alice@example.test") || !strings.Contains(input, "[EMAIL_1]") {
		t.Fatalf("turn.started input = %q", input)
	}
	if capture == nil || capture.calls == 0 {
		t.Fatal("provider was not called")
	}
	for _, message := range capture.messages {
		if strings.Contains(message.Content, "alice@example.test") {
			t.Fatalf("provider received raw content: %q", message.Content)
		}
	}
	if strings.Contains(terminal.Payload["dictionary_delta"].(map[string]string)["[EMAIL_1]"], "[EMAIL_1]") || terminal.Payload["dictionary_revision"].(int64) < 2 {
		t.Fatalf("terminal wire delta or revision = %+v", terminal.Payload)
	}
	if len(store.scopes[testChatID]) != 1 {
		t.Fatalf("stored dictionary = %+v", store.scopes[testChatID])
	}
	currentChat.mu.Lock()
	history := append([]orchestrator.Message(nil), currentChat.history...)
	currentChat.mu.Unlock()
	if len(history) != 2 || strings.Contains(history[0].Content, "alice@example.test") || history[1].Content != "Contact alice@example.test" {
		t.Fatalf("history must retain unchanged provider reply and protected user input: %+v", history)
	}

	destination, err := manager.GetOrCreate(context.Background(), testProjectID, testWSPID, "cht_forked")
	if err != nil {
		t.Fatal(err)
	}
	if err = manager.Fork(context.Background(), testProjectID, testWSPID, testChatID, "cht_forked"); err != nil {
		t.Fatal(err)
	}
	if err = destination.RestoreWithContext(context.Background(), []RestoreEntry{
		{Kind: "compacted", Content: "Known [EMAIL_1]"},
		{Kind: "assistant", Content: "Read the report", ToolCalls: []orchestrator.ToolCall{{ID: "read_1", Name: "read", Arguments: `{"path":"/wiki/[EMAIL_1]/report.md"}`}}},
	}); err != nil {
		t.Fatalf("restore with known token in content and raw tool-call JSON: %v", err)
	}
	if err = destination.RestoreWithContext(context.Background(), []RestoreEntry{
		{Kind: "compacted", Content: "Known [EMAIL_1]"},
		{Kind: "assistant", Content: "Read the report", ToolCalls: []orchestrator.ToolCall{{ID: "read_1", Name: "read", Arguments: `{"path":"/wiki/[EMAIL_9]/report.md"}`}}},
	}); !errors.Is(err, ErrInvalidRestoreContext) {
		t.Fatalf("restore unknown tool-call JSON placeholder error=%v", err)
	}
	if err = destination.RestoreWithContext(context.Background(), []RestoreEntry{{Kind: "compacted", Content: "Unknown [EMAIL_2]"}}); !errors.Is(err, ErrInvalidRestoreContext) {
		t.Fatalf("restore unknown token error = %v", err)
	}
}

func TestAnonymizedAdmissionCleanupBranches(t *testing.T) {
	for _, test := range []struct {
		name string
		fn   orchestrator.TurnAdmissionFunc
		want error
	}{
		{name: "claim failure", fn: func(context.Context, orchestrator.CompletionRequest) (*completions.Claim, error) {
			return nil, errors.New("claim failed")
		}, want: errors.New("claim failed")},
		{name: "replay", fn: func(_ context.Context, request orchestrator.CompletionRequest) (*completions.Claim, error) {
			return &completions.Claim{TurnID: request.CompletionID, Replayed: true}, nil
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			manager, currentChat, _, _ := newPrivacyChat(t, &chatPrivacyProvider{}, "success", nil)
			manager.rt.SetTurnAdmission(test.fn)
			err := currentChat.StartAnonymizedTurn(testAuthContext(), "hello", nil, nil)
			if test.want != nil && (err == nil || err.Error() != test.want.Error()) || test.want == nil && err != nil {
				t.Fatalf("start error=%v want=%v", err, test.want)
			}
			if currentChat.TurnInProgress() {
				t.Fatal("reservation was not released")
			}
		})
	}
	manager, currentChat, _, _ := newPrivacyChat(t, &chatPrivacyProvider{}, "success", nil)
	manager.cfg.PIIService = nil
	if err := currentChat.StartAnonymizedTurn(testAuthContext(), "hello", nil, nil); !errors.Is(err, ErrPrivacyUnavailable) {
		t.Fatalf("missing service error=%v", err)
	}
	if err := currentChat.StartAnonymizedTurn(testAuthContext(), "   ", nil, nil); !errors.Is(err, ErrInvalidMessage) {
		t.Fatalf("blank message error=%v", err)
	}
}

func TestProtectedTextRejectsBinaryPayloads(t *testing.T) {
	entered := make(chan struct{}, 1)
	server := chatPrivacyServer(t, "success", entered)
	defer server.Close()
	analyzer, err := pii.NewClient(pii.ClientConfig{BaseURL: server.URL, Token: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	service, err := pii.NewService(analyzer, newChatPrivacyStore())
	if err != nil {
		t.Fatal(err)
	}
	turn, err := service.Begin(context.Background(), pii.Scope{ProjectID: testProjectID, WorkspaceID: testWSPID, ChatID: testChatID}, pii.Claim{TurnID: "cmpl_1", APIKeyID: testAPIKeyID, Token: "claim_1", Fence: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if value, err := protectText(context.Background(), turn, "   "); err != nil || value != "   " {
		t.Fatalf("blank value=%q error=%v", value, err)
	}
	if _, err := protectText(context.Background(), turn, "screenshot: data:image/png;base64,AAECAw=="); !errors.Is(err, pii.ErrUnsupportedJSON) {
		t.Fatalf("embedded data URI error=%v", err)
	}
	if !base64Payload("aGVsbG8=") || !base64Payload(strings.Repeat("A", 128)) {
		t.Fatal("base64 classifier mismatch")
	}
	if _, err := protectText(context.Background(), turn, strings.Repeat("A", 128)); !errors.Is(err, pii.ErrUnsupportedJSON) {
		t.Fatalf("base64 payload error=%v", err)
	}
	select {
	case <-entered:
		t.Fatal("unsupported text was sent to the PII analyzer")
	default:
	}
}

func TestRestorePlaintextSkipsPIIRecovery(t *testing.T) {
	_, currentChat, _, store := newPrivacyChat(t, &chatPrivacyProvider{}, "success", nil)
	store.mu.Lock()
	store.recoverErr = pii.ErrExpired
	store.mu.Unlock()
	if err := currentChat.RestoreWithContext(context.Background(), validRestoreEntries()); err != nil {
		t.Fatalf("plain restore with unavailable PII state error=%v", err)
	}
	store.mu.Lock()
	recoverCalls := store.recoverCalls
	store.mu.Unlock()
	if recoverCalls != 0 {
		t.Fatalf("PII Recover calls=%d, want 0 for plaintext context", recoverCalls)
	}
}

func TestRestoreWithPlaceholderRejectsExpiredPIIState(t *testing.T) {
	_, currentChat, _, store := newPrivacyChat(t, &chatPrivacyProvider{}, "success", nil)
	store.mu.Lock()
	store.recoverErr = pii.ErrExpired
	store.mu.Unlock()
	entries := []RestoreEntry{{Kind: "compacted", Content: "Protected [EMAIL_1]"}}
	if err := currentChat.RestoreWithContext(context.Background(), entries); !errors.Is(err, ErrInvalidRestoreContext) {
		t.Fatalf("restore with expired protected state error=%v", err)
	}
	store.mu.Lock()
	recoverCalls := store.recoverCalls
	store.mu.Unlock()
	if recoverCalls != 1 {
		t.Fatalf("PII Recover calls=%d, want 1 for protected context", recoverCalls)
	}
}

func TestAnonymizedHistoryRejectsEmbeddedDataURIBeforeAnalyzerOrProvider(t *testing.T) {
	provider := &chatPrivacyProvider{}
	entered := make(chan struct{}, 1)
	_, currentChat, capture, _ := newPrivacyChat(t, provider, "success", entered)
	currentChat.mu.Lock()
	currentChat.history = []orchestrator.Message{{Role: "assistant", Content: "Earlier screenshot: data:image/png;base64,AAECAw=="}}
	currentChat.mu.Unlock()
	if err := currentChat.StartAnonymizedTurn(testAuthContext(), "continue", nil, nil); err != nil {
		t.Fatal(err)
	}
	terminal := waitForEventType(t, currentChat, orchestrator.EventTurnFailed)
	if terminal.Payload["code"] != "pii_preflight_failed" || capture == nil {
		t.Fatalf("terminal=%+v provider=%v", terminal.Payload, capture)
	}
	capture.mu.Lock()
	providerCalls := capture.calls
	capture.mu.Unlock()
	if providerCalls != 0 {
		t.Fatalf("provider calls=%d, want 0", providerCalls)
	}
	select {
	case <-entered:
		t.Fatal("embedded history data URI was sent to the PII analyzer")
	default:
	}
}

func TestDefaultTurnDoesNotCallPIIAnalyzer(t *testing.T) {
	provider := &chatPrivacyProvider{}
	entered := make(chan struct{}, 1)
	_, currentChat, capture, _ := newPrivacyChat(t, provider, "success", entered)
	if err := currentChat.StartTurn(testAuthContext(), "Please contact alice@example.test"); err != nil {
		t.Fatal(err)
	}
	waitForEventType(t, currentChat, orchestrator.EventTurnCompleted)
	if capture == nil || capture.calls == 0 {
		t.Fatal("default turn did not call the provider")
	}
	select {
	case <-entered:
		t.Fatal("default turn called the PII analyzer")
	default:
	}
}

func TestAnonymizedTurnValidatesAllInitialReferencesBeforeAllocation(t *testing.T) {
	provider := &chatPrivacyProvider{}
	entered := make(chan struct{}, 8)
	_, currentChat, capture, store := newPrivacyChat(t, provider, "success", entered)
	currentChat.mu.Lock()
	currentChat.history = []orchestrator.Message{
		{Role: "user", Content: "alice@example.test"},
		{Role: "assistant", ToolCalls: []orchestrator.ToolCall{{ID: "read_1", Name: "read", Arguments: `{"path":"/wiki/[EMAIL_1]/report.md"}`}}},
	}
	currentChat.mu.Unlock()
	if err := currentChat.StartAnonymizedTurn(testAuthContext(), "continue", nil, nil); err != nil {
		t.Fatal(err)
	}
	terminal := waitForEventType(t, currentChat, orchestrator.EventTurnFailed)
	if terminal.Payload["code"] != "pii_preflight_failed" || capture == nil || capture.calls != 0 {
		t.Fatalf("terminal=%+v providerCalls=%d", terminal.Payload, capture.calls)
	}
	select {
	case <-entered:
		t.Fatal("analyzer was called before stale historical references were rejected")
	default:
	}
	store.mu.Lock()
	saveCalls := store.saveCalls
	dictionary := copyMap(store.scopes[testChatID])
	store.mu.Unlock()
	if saveCalls != 0 || len(dictionary) != 0 {
		t.Fatalf("preflight saves=%d dictionary=%v, want no allocation or save", saveCalls, dictionary)
	}
}

func TestRestoreRejectsUnknownPlaceholderInToolIdentifiers(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name    string
		entries []RestoreEntry
	}{
		{name: "message tool call id", entries: []RestoreEntry{{Kind: "compacted", Content: "summary"}, {Kind: "assistant", Content: "answer", ToolCallID: "call_[EMAIL_9]"}}},
		{name: "compacted tool call id", entries: []RestoreEntry{{Kind: "compacted", Content: "summary", ToolCallID: "call_[EMAIL_9]"}, {Kind: "assistant", Content: "answer"}}},
		{name: "call id", entries: []RestoreEntry{{Kind: "compacted", Content: "summary"}, {Kind: "assistant", Content: "answer", ToolCalls: []orchestrator.ToolCall{{ID: "call_[EMAIL_9]", Name: "lookup", Arguments: `{}`}}}}},
		{name: "call name", entries: []RestoreEntry{{Kind: "compacted", Content: "summary"}, {Kind: "assistant", Content: "answer", ToolCalls: []orchestrator.ToolCall{{ID: "call_1", Name: "lookup_[EMAIL_9]", Arguments: `{}`}}}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, currentChat, _, store := newPrivacyChat(t, &chatPrivacyProvider{}, "success", nil)
			if err := currentChat.RestoreWithContext(context.Background(), test.entries); !errors.Is(err, ErrInvalidRestoreContext) {
				t.Fatalf("restore error=%v, want ErrInvalidRestoreContext", err)
			}
			store.mu.Lock()
			recoverCalls := store.recoverCalls
			store.mu.Unlock()
			if recoverCalls != 1 {
				t.Fatalf("PII Recover calls=%d, want 1 for identifier placeholder", recoverCalls)
			}
			currentChat.mu.Lock()
			historyLen := len(currentChat.history)
			currentChat.mu.Unlock()
			if historyLen != 0 {
				t.Fatalf("history after failed restore=%d, want 0", historyLen)
			}
		})
	}
}

func TestRestorePreservesValidPlaceholderInToolIdentifiersWithoutRewriting(t *testing.T) {
	t.Parallel()

	_, currentChat, _, store := newPrivacyChat(t, &chatPrivacyProvider{}, "success", nil)
	store.mu.Lock()
	store.scopes[testChatID] = map[string]string{"[EMAIL_1]": "alice@example.test"}
	store.rev[testChatID] = 1
	store.mu.Unlock()
	entries := []RestoreEntry{
		{Kind: "compacted", Content: "summary"},
		{Kind: "assistant", Content: "answer", ToolCallID: "call_[EMAIL_1]", ToolCalls: []orchestrator.ToolCall{{ID: "call_[EMAIL_1]", Name: "lookup_[EMAIL_1]", Arguments: `{}`}}},
	}
	if err := currentChat.RestoreWithContext(context.Background(), entries); err != nil {
		t.Fatalf("restore with known identifier placeholder error=%v", err)
	}
	store.mu.Lock()
	recoverCalls := store.recoverCalls
	saveCalls := store.saveCalls
	store.mu.Unlock()
	if recoverCalls != 1 || saveCalls != 0 {
		t.Fatalf("PII Recover calls=%d Save calls=%d, want 1 and 0", recoverCalls, saveCalls)
	}
	currentChat.mu.Lock()
	history := cloneMessages(currentChat.history)
	currentChat.mu.Unlock()
	if len(history) != 2 || history[1].ToolCallID != "call_[EMAIL_1]" || len(history[1].ToolCalls) != 1 || history[1].ToolCalls[0].ID != "call_[EMAIL_1]" || history[1].ToolCalls[0].Name != "lookup_[EMAIL_1]" {
		t.Fatalf("restored tool identifiers rewritten: %+v", history)
	}
}

func TestAnonymizedTurnRejectsSyntheticUnknownToolIdentifierPlaceholdersBeforeAllocation(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name    string
		history []orchestrator.Message
	}{
		{name: "message tool call id", history: []orchestrator.Message{{Role: "tool", Content: "result", ToolCallID: "call_[EMAIL_9]"}}},
		{name: "call id", history: []orchestrator.Message{{Role: "assistant", Content: "previous answer", ToolCalls: []orchestrator.ToolCall{{ID: "call_[EMAIL_9]", Name: "lookup", Arguments: `{"q":"ok"}`}}}}},
		{name: "call name", history: []orchestrator.Message{{Role: "assistant", Content: "previous answer", ToolCalls: []orchestrator.ToolCall{{ID: "call_1", Name: "lookup_[EMAIL_9]", Arguments: `{"q":"ok"}`}}}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			provider := &chatPrivacyProvider{}
			entered := make(chan struct{}, 8)
			_, currentChat, capture, store := newPrivacyChat(t, provider, "success", entered)
			currentChat.mu.Lock()
			currentChat.history = test.history
			currentChat.mu.Unlock()
			if err := currentChat.StartAnonymizedTurn(testAuthContext(), "continue", nil, nil); err != nil {
				t.Fatal(err)
			}
			terminal := waitForEventType(t, currentChat, orchestrator.EventTurnFailed)
			if terminal.Payload["code"] != "pii_preflight_failed" || capture == nil || capture.calls != 0 {
				t.Fatalf("terminal=%+v providerCalls=%d", terminal.Payload, capture.calls)
			}
			select {
			case <-entered:
				t.Fatal("analyzer was called before synthetic unknown identifier placeholders were rejected")
			default:
			}
			store.mu.Lock()
			saveCalls := store.saveCalls
			dictionary := copyMap(store.scopes[testChatID])
			store.mu.Unlock()
			if saveCalls != 0 || len(dictionary) != 0 {
				t.Fatalf("preflight saves=%d dictionary=%v, want no allocation or save", saveCalls, dictionary)
			}
			currentChat.mu.Lock()
			history := cloneMessages(currentChat.history)
			currentChat.mu.Unlock()
			if len(history) != 1 {
				t.Fatalf("history after failed preflight=%+v, want synthetic history preserved", history)
			}
		})
	}
}

func TestRestoreRejectsDecodedUnknownToolArgumentReferences(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name      string
		arguments string
	}{
		{name: "escaped value", arguments: `{"path":"/wiki/\u005bEMAIL_9\u005d/report.md"}`},
		{name: "escaped key", arguments: `{"\u005bEMAIL_9\u005d":"ok"}`},
		{name: "escaped nested value", arguments: `{"values":["ok","\u005bEMAIL_9\u005d"]}`},
		{name: "escaped underscore", arguments: `{"path":"/wiki/[EMAIL\u005f9]/report.md"}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, currentChat, _, store := newPrivacyChat(t, &chatPrivacyProvider{}, "success", nil)
			entries := []RestoreEntry{{Kind: "compacted", Content: "summary"}, {Kind: "assistant", Content: "answer", ToolCalls: []orchestrator.ToolCall{{ID: "call_1", Name: "read", Arguments: test.arguments}}}}
			if err := currentChat.RestoreWithContext(context.Background(), entries); !errors.Is(err, ErrInvalidRestoreContext) {
				t.Fatalf("restore error=%v, want ErrInvalidRestoreContext", err)
			}
			store.mu.Lock()
			recoverCalls := store.recoverCalls
			store.mu.Unlock()
			if recoverCalls != 1 {
				t.Fatalf("PII Recover calls=%d, want 1 for decoded identifier placeholder", recoverCalls)
			}
			currentChat.mu.Lock()
			historyLen := len(currentChat.history)
			currentChat.mu.Unlock()
			if historyLen != 0 {
				t.Fatalf("history after failed restore=%d, want 0", historyLen)
			}
		})
	}
}

func TestRestorePreservesValidDecodedToolArgumentReferencesWithoutRewriting(t *testing.T) {
	t.Parallel()

	_, currentChat, _, store := newPrivacyChat(t, &chatPrivacyProvider{}, "success", nil)
	store.mu.Lock()
	store.scopes[testChatID] = map[string]string{"[EMAIL_1]": "alice@example.test"}
	store.rev[testChatID] = 1
	store.mu.Unlock()
	arguments := `{"path":"/wiki/\u005bEMAIL_1\u005d/report.md"}`
	entries := []RestoreEntry{
		{Kind: "compacted", Content: "summary"},
		{Kind: "assistant", Content: "answer", ToolCalls: []orchestrator.ToolCall{{ID: "call_1", Name: "read", Arguments: arguments}}},
	}
	if err := currentChat.RestoreWithContext(context.Background(), entries); err != nil {
		t.Fatalf("restore with known decoded tool argument placeholder error=%v", err)
	}
	store.mu.Lock()
	recoverCalls := store.recoverCalls
	saveCalls := store.saveCalls
	store.mu.Unlock()
	if recoverCalls != 1 || saveCalls != 0 {
		t.Fatalf("PII Recover calls=%d Save calls=%d, want 1 and 0", recoverCalls, saveCalls)
	}
	currentChat.mu.Lock()
	history := cloneMessages(currentChat.history)
	currentChat.mu.Unlock()
	if len(history) != 2 || len(history[1].ToolCalls) != 1 || history[1].ToolCalls[0].Arguments != arguments {
		t.Fatalf("restored tool arguments rewritten: %+v", history)
	}
}

func TestAnonymizedTurnRejectsDecodedUnknownToolArgumentReferencesBeforeAllocation(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name      string
		arguments string
	}{
		{name: "escaped value", arguments: `{"path":"/wiki/\u005bEMAIL_1\u005d/report.md"}`},
		{name: "escaped key", arguments: `{"\u005bEMAIL_1\u005d":"ok"}`},
		{name: "escaped nested value", arguments: `{"values":["ok","\u005bEMAIL_1\u005d"]}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			provider := &chatPrivacyProvider{}
			entered := make(chan struct{}, 8)
			_, currentChat, capture, store := newPrivacyChat(t, provider, "success", entered)
			currentChat.mu.Lock()
			currentChat.history = []orchestrator.Message{
				{Role: "user", Content: "alice@example.test"},
				{Role: "assistant", ToolCalls: []orchestrator.ToolCall{{ID: "read_1", Name: "read", Arguments: test.arguments}}},
			}
			currentChat.mu.Unlock()
			if err := currentChat.StartAnonymizedTurn(testAuthContext(), "continue", nil, nil); err != nil {
				t.Fatal(err)
			}
			terminal := waitForEventType(t, currentChat, orchestrator.EventTurnFailed)
			if terminal.Payload["code"] != "pii_preflight_failed" || capture == nil || capture.calls != 0 {
				t.Fatalf("terminal=%+v providerCalls=%d", terminal.Payload, capture.calls)
			}
			select {
			case <-entered:
				t.Fatal("analyzer was called before decoded stale historical references were rejected")
			default:
			}
			store.mu.Lock()
			saveCalls := store.saveCalls
			dictionary := copyMap(store.scopes[testChatID])
			store.mu.Unlock()
			if saveCalls != 0 || len(dictionary) != 0 {
				t.Fatalf("preflight saves=%d dictionary=%v, want no allocation or save", saveCalls, dictionary)
			}
			currentChat.mu.Lock()
			history := cloneMessages(currentChat.history)
			currentChat.mu.Unlock()
			if len(history) != 2 || len(history[1].ToolCalls) != 1 || history[1].ToolCalls[0].Arguments != test.arguments {
				t.Fatalf("history after failed preflight=%+v, want synthetic history preserved", history)
			}
		})
	}
}

func TestAnonymizedTurnPreservesValidDecodedToolArgumentReferences(t *testing.T) {
	provider := &chatPrivacyProvider{}
	_, currentChat, capture, store := newPrivacyChat(t, provider, "success", nil)
	store.mu.Lock()
	store.scopes[testChatID] = map[string]string{"[EMAIL_1]": "alice@example.test"}
	store.rev[testChatID] = 1
	store.mu.Unlock()
	currentChat.mu.Lock()
	currentChat.history = []orchestrator.Message{{Role: "assistant", Content: "previous answer", ToolCalls: []orchestrator.ToolCall{{ID: "read_1", Name: "read", Arguments: `{"path":"/wiki/\u005bEMAIL_1\u005d/report.md"}`}}}}
	currentChat.mu.Unlock()
	if err := currentChat.StartAnonymizedTurn(testAuthContext(), "continue", nil, nil); err != nil {
		t.Fatal(err)
	}
	waitForEventType(t, currentChat, orchestrator.EventTurnCompleted)
	if capture == nil || capture.calls == 0 {
		t.Fatal("provider was not called for valid decoded tool argument references")
	}
}

func TestAnonymizedTurnRejectsUnknownHistoricalPlaceholder(t *testing.T) {
	provider := &chatPrivacyProvider{}
	_, currentChat, capture, _ := newPrivacyChat(t, provider, "success", nil)
	if err := currentChat.StartAnonymizedTurn(testAuthContext(), "Use [EMAIL_9]", nil, nil); err != nil {
		t.Fatal(err)
	}
	terminal := waitForEventType(t, currentChat, orchestrator.EventTurnFailed)
	started := waitForEventType(t, currentChat, orchestrator.EventTurnStarted)
	if started.Payload["input"] != "" || terminal.Payload["code"] != "pii_preflight_failed" || capture.calls != 0 {
		t.Fatalf("start=%+v terminal=%+v providerCalls=%d", started.Payload, terminal.Payload, capture.calls)
	}
}

func TestAnonymizedAttachmentManifestIsProtectedBeforeStart(t *testing.T) {
	provider := &chatPrivacyProvider{}
	_, currentChat, capture, _ := newPrivacyChat(t, provider, "success", nil)
	prepared := attachments.Prepared{
		ProjectID: testProjectID,
		APIKeyID:  testAPIKeyID,
		InputID:   "input_1",
		TurnID:    "cmpl_attachment",
		Message:   "Read the report",
		Input:     "Read alice@example.test/report.md",
		Manifest: []attachments.Manifest{{
			ID:         "file_1",
			Name:       "alice@example.test.md",
			Revision:   1,
			SHA256:     strings.Repeat("a", 64),
			Conversion: map[string]any{"extracted_text": "alice@example.test"},
		}},
	}
	if err := currentChat.StartAnonymizedTurn(testAuthContext(), prepared.Message, nil, &prepared); err != nil {
		t.Fatal(err)
	}
	started := waitForEventType(t, currentChat, orchestrator.EventTurnStarted)
	encoded, err := json.Marshal(started.Payload["attachments"])
	if err != nil || !strings.Contains(string(encoded), `"original_name":"alice@example.test.md"`) ||
		strings.Count(string(encoded), "alice@example.test") != 1 || !strings.Contains(string(encoded), `"extracted_text":"[EMAIL_1]"`) {
		t.Fatalf("manifest must keep only the original name while protecting content: %s error=%v", encoded, err)
	}
	waitForEventType(t, currentChat, orchestrator.EventTurnCompleted)
	if capture == nil || capture.calls == 0 {
		t.Fatal("provider did not receive the prepared attachment turn")
	}
}

func TestAnonymizedTurnWithoutAdmissionFailsSafe(t *testing.T) {
	provider := &chatPrivacyProvider{}
	manager, currentChat, capture, _ := newPrivacyChat(t, provider, "success", nil)
	manager.rt.SetTurnAdmission(nil)
	if err := currentChat.StartAnonymizedTurn(testAuthContext(), "alice@example.test", nil, nil); err != nil {
		t.Fatal(err)
	}
	terminal := waitForEventType(t, currentChat, orchestrator.EventTurnFailed)
	started := waitForEventType(t, currentChat, orchestrator.EventTurnStarted)
	if started.Payload["input"] != "" || terminal.Payload["code"] != "pii_preflight_failed" || capture.calls != 0 {
		t.Fatalf("start=%+v terminal=%+v providerCalls=%d", started.Payload, terminal.Payload, capture.calls)
	}
}

func TestProtectedCompactionRetainsUnchangedProviderSummary(t *testing.T) {
	provider := &chatPrivacyProvider{}
	manager, currentChat, _, _ := newPrivacyChat(t, provider, "success", nil)
	manager.rt.SetCompaction(orchestrator.CompactionConfig{ContextWindowTokens: 64, Threshold: 0.0001})
	currentChat.mu.Lock()
	currentChat.history = []orchestrator.Message{{Role: "user", Content: "Old contact alice@example.test " + strings.Repeat("x", 128)}, {Role: "assistant", Content: "Previous answer"}}
	currentChat.mu.Unlock()
	if err := currentChat.StartAnonymizedTurn(testAuthContext(), "Continue", nil, nil); err != nil {
		t.Fatal(err)
	}
	waitForEventType(t, currentChat, orchestrator.EventTurnCompleted)
	compacted := waitForEventType(t, currentChat, orchestrator.EventAgentContextCompacted)
	if compacted.Payload["new_context"] != "Contact alice@example.test" {
		t.Fatalf("provider summary was reanalyzed: %+v", compacted.Payload)
	}
}

func TestProviderDisplayAndNewHistoryUnchangedWithoutDictionaryAllocation(t *testing.T) {
	provider := &chatPrivacyProvider{}
	manager, currentChat, _, _ := newPrivacyChat(t, provider, "success", nil)
	manager.rt.SetChatTitleStore(&historyTitleStore{})
	if err := currentChat.StartAnonymizedTurn(testAuthContext(), "hello", nil, nil); err != nil {
		t.Fatal(err)
	}
	waitForEventType(t, currentChat, orchestrator.EventTurnCompleted)
	events := currentChat.Replay(0)
	initialDelta := -1
	allocatedDelta := -1
	dependentText := -1
	for index, event := range events {
		if event.Type == orchestrator.EventTurnDictionaryDelta {
			if initialDelta == -1 {
				initialDelta = index
			} else if len(event.Payload["dictionary_delta"].(map[string]string)) > 0 {
				allocatedDelta = index
			}
		}
		if event.Type == orchestrator.EventAgentTextDone {
			dependentText = index
		}
	}
	if initialDelta < 1 || allocatedDelta != -1 || dependentText <= initialDelta {
		t.Fatalf("delta ordering invalid: initial=%d allocated=%d text=%d events=%+v", initialDelta, allocatedDelta, dependentText, events)
	}
	if events[dependentText].Payload["text"].(string) != "Contact alice@example.test" {
		t.Fatalf("dependent display output = %+v, want authenticated display text", events[dependentText].Payload)
	}
	for eventType, field := range map[string]string{
		orchestrator.EventAgentTextDelta:   "delta",
		orchestrator.EventAgentDone:        "summary",
		orchestrator.EventChatTitleUpdated: "title",
	} {
		event := waitForEventType(t, currentChat, eventType)
		if event.Payload[field] != "Contact alice@example.test" {
			t.Fatalf("%s changed the provider output: %+v", eventType, event.Payload)
		}
	}
	currentChat.mu.Lock()
	history := append([]orchestrator.Message(nil), currentChat.history...)
	currentChat.mu.Unlock()
	last := history[len(history)-1]
	if last.Role != "assistant" || last.Content != "Contact alice@example.test" {
		t.Fatalf("persisted history assistant = %+v, want unchanged provider reply", last)
	}
}

func TestForkWithoutDictionaryStaysOrdinaryAndRejectsUnknownTokens(t *testing.T) {
	manager, source, _, _ := newPrivacyChat(t, &chatPrivacyProvider{}, "success", nil)
	source.mu.Lock()
	source.history = []orchestrator.Message{{Role: "user", Content: "ordinary context"}}
	source.mu.Unlock()
	if _, err := manager.GetOrCreate(context.Background(), testProjectID, testWSPID, "cht_plain_fork"); err != nil {
		t.Fatal(err)
	}
	if err := manager.Fork(context.Background(), testProjectID, testWSPID, testChatID, "cht_plain_fork"); err != nil {
		t.Fatalf("ordinary fork with no PII scope: %v", err)
	}
	sourceUnknown, err := manager.GetOrCreate(context.Background(), testProjectID, testWSPID, "cht_unknown_source")
	if err != nil {
		t.Fatal(err)
	}
	sourceUnknown.mu.Lock()
	sourceUnknown.history = []orchestrator.Message{{Role: "user", Content: "unknown [EMAIL_1]"}}
	sourceUnknown.mu.Unlock()
	if _, err = manager.GetOrCreate(context.Background(), testProjectID, testWSPID, "cht_unknown_destination"); err != nil {
		t.Fatal(err)
	}
	if err = manager.Fork(context.Background(), testProjectID, testWSPID, "cht_unknown_source", "cht_unknown_destination"); !errors.Is(err, ErrInvalidForkDestination) {
		t.Fatalf("fork unknown protected reference error=%v", err)
	}
}

func TestPiiForkStateErrorsFailClosed(t *testing.T) {
	for _, test := range []struct {
		name       string
		forkErr    error
		recoverErr error
	}{
		{name: "expired source", forkErr: pii.ErrExpired},
		{name: "corrupt destination", forkErr: pii.ErrNotFound, recoverErr: pii.ErrCorrupt},
		{name: "database failure", forkErr: errors.New("database unavailable")},
	} {
		t.Run(test.name, func(t *testing.T) {
			manager, _, _, store := newPrivacyChat(t, &chatPrivacyProvider{}, "success", nil)
			store.forkErr = test.forkErr
			store.recoverErr = test.recoverErr
			if _, err := manager.GetOrCreate(context.Background(), testProjectID, testWSPID, "cht_fork_target"); err != nil {
				t.Fatal(err)
			}
			err := manager.Fork(context.Background(), testProjectID, testWSPID, testChatID, "cht_fork_target")
			if err == nil {
				t.Fatal("invalid PII fork state accepted")
			}
		})
	}
}

func TestAnonymizedPreflightFailureAndCancellationNeverCallProvider(t *testing.T) {
	for _, mode := range []string{"error", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			provider := &chatPrivacyProvider{}
			entered := make(chan struct{}, 1)
			_, currentChat, capture, _ := newPrivacyChat(t, provider, mode, entered)
			if err := currentChat.StartAnonymizedTurn(testAuthContext(), "Please contact alice@example.test", nil, nil); err != nil {
				t.Fatal(err)
			}
			select {
			case <-entered:
			case <-time.After(5 * time.Second):
				t.Fatal("privacy preflight did not start")
			}
			if mode == "cancel" {
				if err := currentChat.CancelTurn(testAPIKeyID); err != nil {
					t.Fatal(err)
				}
			}
			terminalType := orchestrator.EventTurnFailed
			if mode == "cancel" {
				terminalType = orchestrator.EventTurnCancelled
			}
			terminal := waitForEventType(t, currentChat, terminalType)
			if capture != nil && capture.calls != 0 {
				t.Fatalf("provider calls=%d after preflight %s", capture.calls, mode)
			}
			terminalData, err := json.Marshal(terminal.Payload)
			if err != nil || strings.Contains(string(terminalData), "alice@example.test") {
				t.Fatalf("terminal retained raw request: %+v error=%v", terminal.Payload, err)
			}
			started := waitForEventType(t, currentChat, orchestrator.EventTurnStarted)
			if strings.Contains(started.Payload["input"].(string), "alice@example.test") {
				t.Fatalf("unsafe start input: %+v", started.Payload)
			}
		})
	}
}

func TestTerminalDictionaryIsAddedOnlyToWireCopy(t *testing.T) {
	manager, currentChat, _, _ := newPrivacyChat(t, &chatPrivacyProvider{}, "success", nil)
	turn, err := manager.cfg.PIIService.Begin(context.Background(), pii.Scope{ProjectID: testProjectID, WorkspaceID: testWSPID, ChatID: testChatID}, pii.Claim{TurnID: "cmpl_1", APIKeyID: testAPIKeyID, Token: "claim_1", Fence: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = turn.Text(context.Background(), "alice@example.test"); err != nil {
		t.Fatal(err)
	}
	currentChat.mu.Lock()
	currentChat.privacyEnabled = true
	currentChat.privacyTurn = turn
	currentChat.privacyRevision = turn.Revision()
	currentChat.mu.Unlock()
	persisted := currentChat.prepareTerminal(orchestrator.NewEvent(orchestrator.EventTurnCompleted, nil, map[string]any{"turn_id": "cmpl_1", "usage": map[string]any{}, "cost": float64(0)}))
	if persisted.Payload["anonymize"] != true || persisted.Payload["dictionary_revision"] != int64(2) {
		t.Fatalf("terminal metadata = %+v", persisted.Payload)
	}
	if _, exists := persisted.Payload["dictionary_delta"]; exists {
		t.Fatalf("persisted metadata contains dictionary: %+v", persisted.Payload)
	}
	wire := cloneEvent(persisted)
	currentChat.mu.Lock()
	currentChat.addPrivacyTerminalLocked(&wire)
	currentChat.mu.Unlock()
	if wire.Payload["dictionary_delta"].(map[string]string)["[EMAIL_1]"] != "alice@example.test" {
		t.Fatalf("wire terminal delta = %+v", wire.Payload)
	}
	if _, exists := persisted.Payload["dictionary_delta"]; exists {
		t.Fatalf("wire enrichment mutated persisted terminal: %+v", persisted.Payload)
	}
}

func TestReplayAndSubscribersDeepCopyDictionaryDelta(t *testing.T) {
	t.Parallel()

	manager, _ := newTestManager(t, newOKProvider(), DefaultConfig())
	currentChat := getTestChat(t, manager)
	first, cancelFirst := currentChat.Subscribe()
	defer cancelFirst()
	second, cancelSecond := currentChat.Subscribe()
	defer cancelSecond()

	wantDelta := map[string]string{"[EMAIL_1]": "alice@example.test"}
	wantNested := map[string]string{"[EMAIL_2]": "bob@example.test"}
	currentChat.appendTestEvent(orchestrator.Event{
		Type: orchestrator.EventTurnDictionaryDelta,
		Payload: map[string]any{
			"dictionary_delta": map[string]string{"[EMAIL_1]": "alice@example.test"},
			"nested":           map[string]any{"dictionary_delta": map[string]string{"[EMAIL_2]": "bob@example.test"}},
		},
	})

	receive := func(ch <-chan orchestrator.Event) orchestrator.Event {
		t.Helper()
		select {
		case event, open := <-ch:
			if !open {
				t.Fatal("subscriber channel closed")
			}
			return event
		case <-time.After(2 * time.Second):
			t.Fatal("subscriber event missing")
			return orchestrator.Event{}
		}
	}
	dictionaryDelta := func(payload map[string]any) map[string]string {
		t.Helper()
		delta, ok := payload["dictionary_delta"].(map[string]string)
		if !ok {
			t.Fatalf("dictionary_delta type = %T", payload["dictionary_delta"])
		}
		return delta
	}
	nestedDictionaryDelta := func(payload map[string]any) map[string]string {
		t.Helper()
		nested, ok := payload["nested"].(map[string]any)
		if !ok {
			t.Fatalf("nested type = %T", payload["nested"])
		}
		delta, ok := nested["dictionary_delta"].(map[string]string)
		if !ok {
			t.Fatalf("nested dictionary_delta type = %T", nested["dictionary_delta"])
		}
		return delta
	}
	assertUntouched := func(payload map[string]any, source string) {
		t.Helper()
		if !equalStringMap(dictionaryDelta(payload), wantDelta) || !equalStringMap(nestedDictionaryDelta(payload), wantNested) {
			t.Fatalf("%s dictionary delta was mutated: %+v", source, payload)
		}
	}

	firstEvent := receive(first)
	dictionaryDelta(firstEvent.Payload)["[EMAIL_1]"] = "mallory@example.test"
	dictionaryDelta(firstEvent.Payload)["[INJECTED_1]"] = "mallory@example.test"
	nestedDictionaryDelta(firstEvent.Payload)["[EMAIL_2]"] = "mallory@example.test"

	assertUntouched(receive(second).Payload, "second subscriber")

	currentChat.mu.Lock()
	buffered := currentChat.events[len(currentChat.events)-1]
	currentChat.mu.Unlock()
	assertUntouched(buffered.Payload, "buffer")

	replayed := currentChat.Replay(0)
	if len(replayed) != 1 || replayed[0].Type != orchestrator.EventTurnDictionaryDelta {
		t.Fatalf("replay = %+v", replayed)
	}
	assertUntouched(replayed[0].Payload, "replay")
	dictionaryDelta(replayed[0].Payload)["[EMAIL_1]"] = "mallory@example.test"
	dictionaryDelta(replayed[0].Payload)["[INJECTED_1]"] = "mallory@example.test"
	nestedDictionaryDelta(replayed[0].Payload)["[EMAIL_2]"] = "mallory@example.test"

	again := currentChat.Replay(0)
	if len(again) != 1 {
		t.Fatalf("subsequent replay length = %d", len(again))
	}
	assertUntouched(again[0].Payload, "subsequent replay")

	currentChat.mu.Lock()
	buffered = currentChat.events[len(currentChat.events)-1]
	currentChat.mu.Unlock()
	assertUntouched(buffered.Payload, "buffer after replay mutation")
}

type modelCapturePrivacyProvider struct {
	mu     sync.Mutex
	models []string
	calls  int
}

func (p *modelCapturePrivacyProvider) Chat(_ context.Context, model string, _ []orchestrator.Message, _ []orchestrator.Tool) (orchestrator.ProviderResponse, error) {
	p.mu.Lock()
	p.calls++
	p.models = append(p.models, model)
	p.mu.Unlock()
	return orchestrator.ProviderResponse{Message: orchestrator.AssistantMessage{Role: "assistant", Content: "ok"}, PromptTokens: 1, CompletionTokens: 1, CostPresent: true, Model: model}, nil
}

func TestStartAnonymizedTurnWithModelSelectionRejectsNativeAttachments(t *testing.T) {
	provider := &modelCapturePrivacyProvider{}
	manager, currentChat, _, store := newPrivacyChat(t, provider, "success", nil)

	nativePrepared := attachments.Prepared{
		ProjectID: testProjectID,
		APIKeyID:  testAPIKeyID,
		InputID:   "input_native",
		TurnID:    "cmpl_native",
		Message:   "Read native",
		Input:     "Read native",
		Model:     "vendor/pinned",
		Manifest: []attachments.Manifest{{
			ID:       "file_native",
			Name:     "secret.pdf",
			MIME:     "application/pdf",
			Mode:     "native",
			Revision: 1,
			SHA256:   strings.Repeat("a", 64),
			Bytes:    128,
		}},
	}
	err := currentChat.StartAnonymizedTurnWithModelSelection(testAuthContext(), nativePrepared.Input, nil, &nativePrepared, false, true, "vendor/pinned")
	if !errors.Is(err, ErrPrivacyNativeAttachment) {
		t.Fatalf("current native attachment error = %v, want ErrPrivacyNativeAttachment", err)
	}

	currentChat.mu.Lock()
	currentChat.history = []orchestrator.Message{{
		Role:  "user",
		Files: []attachments.NativeFile{{ProjectID: testProjectID, OriginAPIKeyID: testAPIKeyID, WorkspaceID: testWSPID, ChatID: testChatID, InputID: "old_in", AttachmentID: "old_file", Name: "old.pdf", MIME: "application/pdf", Revision: 1, SHA256: strings.Repeat("b", 64), Bytes: 64}},
	}}
	currentChat.mu.Unlock()
	err = currentChat.StartAnonymizedTurnWithModelSelection(testAuthContext(), "hello alice@example.test", nil, nil, false, true, "vendor/pinned")
	if !errors.Is(err, ErrPrivacyNativeAttachment) {
		t.Fatalf("historical native attachment error = %v, want ErrPrivacyNativeAttachment", err)
	}

	currentChat.mu.Lock()
	currentChat.history = nil
	currentChat.mu.Unlock()

	if err := currentChat.StartAnonymizedTurnWithModelSelection(testAuthContext(), "hello alice@example.test", nil, nil, true, false, "vendor/pinned"); err != nil {
		t.Fatalf("StartAnonymizedTurnWithModelSelection() error = %v", err)
	}
	waitForEventType(t, currentChat, orchestrator.EventTurnCompleted)

	provider.mu.Lock()
	calls := provider.calls
	models := append([]string(nil), provider.models...)
	provider.mu.Unlock()
	if calls == 0 || len(models) == 0 || models[0] != "vendor/pinned" {
		t.Fatalf("provider calls=%d models=%v, want vendor/pinned", calls, models)
	}
	events := currentChat.Replay(0)
	if len(events) < 3 || events[0].Type != orchestrator.EventTurnAnonymizationStarted || events[1].Type != orchestrator.EventTurnStarted || events[2].Type != orchestrator.EventTurnDictionaryDelta {
		t.Fatalf("unexpected event order: %+v", events)
	}
	_ = manager
	_ = store
}

func TestDeliverSyntheticIntoAnonymizedTurnProtectsContentAndFailsClosed(t *testing.T) {
	provider := newBlockingProvider()
	_, currentChat, _, _ := newPrivacyChat(t, provider, "success", nil)
	if err := currentChat.StartAnonymizedTurn(testAuthContext(), "hello alice@example.test", nil, nil); err != nil {
		t.Fatal(err)
	}
	select {
	case <-provider.called:
	case <-time.After(5 * time.Second):
		t.Fatal("provider was not called")
	}

	_, injected, err := currentChat.DeliverSynthetic(testAuthContext(), "follow up for alice@example.test", DeliveryOptions{
		Source: "cron",
		Event: &orchestrator.Event{
			Type: "cron.wakeup",
			Payload: map[string]any{
				"turn_id": "placeholder",
				"note":    "notify alice@example.test",
			},
		},
	})
	if err != nil || !injected {
		t.Fatalf("DeliverSynthetic() injected=%v err=%v", injected, err)
	}
	close(provider.release)
	waitForEventType(t, currentChat, orchestrator.EventTurnCompleted)

	currentChat.mu.Lock()
	history := cloneMessages(currentChat.history)
	events := append([]orchestrator.Event(nil), currentChat.events...)
	currentChat.mu.Unlock()
	for _, msg := range history {
		if strings.Contains(msg.Content, "alice@example.test") {
			t.Fatalf("history leaked raw PII from synthetic delivery: %q", msg.Content)
		}
	}
	sawCron := false
	for _, ev := range events {
		if ev.Type == "cron.wakeup" {
			sawCron = true
			if note, _ := ev.Payload["note"].(string); strings.Contains(note, "alice@example.test") || !strings.Contains(note, "[EMAIL_1]") {
				t.Fatalf("cron.wakeup event leaked raw PII: %+v", ev.Payload)
			}
		}
	}
	if !sawCron {
		t.Fatal("expected cron.wakeup event")
	}
}

func TestDecodedJSONScanCoversLargeNumbersAndMalformedData(t *testing.T) {
	t.Parallel()

	known := map[string]string{"[EMAIL_1]": "alice@example.test"}
	valid := []struct {
		name      string
		arguments string
		wantFound bool
	}{
		{name: "blank empty", arguments: "", wantFound: false},
		{name: "blank whitespace", arguments: "  \t\n ", wantFound: false},
		{name: "valid without placeholder", arguments: `{"path":"/wiki/report.md","count":42}`, wantFound: false},
		{name: "valid with surrounding whitespace", arguments: "  {\"path\":\"/wiki/report.md\"}  ", wantFound: false},
		{name: "large exponent without placeholder", arguments: `{"big":1e1000,"path":"/wiki/report.md"}`, wantFound: false},
		{name: "large integer without placeholder", arguments: `{"big":123456789012345678901234567890,"path":"/wiki/report.md"}`, wantFound: false},
		{name: "large exponent with placeholder after", arguments: `{"big":1e1000,"path":"/wiki/[EMAIL_1]/report.md"}`, wantFound: true},
		{name: "large integer with escaped placeholder after", arguments: `{"big":123456789012345678901234567890,"path":"/wiki/\u005bEMAIL_1\u005d/report.md"}`, wantFound: true},
		{name: "placeholder before large exponent", arguments: `{"path":"/wiki/[EMAIL_1]/report.md","big":1e1000}`, wantFound: true},
		{name: "nested large exponent with placeholder after", arguments: `{"nested":{"big":1e1000},"path":"/wiki/[EMAIL_1]/report.md"}`, wantFound: true},
		{name: "escaped placeholder before large exponent", arguments: `{"path":"/wiki/\u005bEMAIL_1\u005d/report.md","big":1e1000}`, wantFound: true},
	}
	for _, tt := range valid {
		t.Run(tt.name, func(t *testing.T) {
			found, err := hasDecodedJSONReferences(tt.arguments)
			if err != nil {
				t.Fatalf("hasDecodedJSONReferences(%q) error = %v, want nil", tt.arguments, err)
			}
			if found != tt.wantFound {
				t.Errorf("hasDecodedJSONReferences(%q) = %v, want %v", tt.arguments, found, tt.wantFound)
			}
			if err := validateToolCallArgumentsReferences(tt.arguments, known); err != nil {
				t.Errorf("validateToolCallArgumentsReferences(%q) error = %v, want nil", tt.arguments, err)
			}
		})
	}

	if err := validateToolCallArgumentsReferences(`{"big":1e1000,"path":"/wiki/\u005bEMAIL_9\u005d/report.md"}`, known); !errors.Is(err, pii.ErrPlaceholder) {
		t.Errorf("validateToolCallArgumentsReferences with unknown placeholder after large exponent error = %v, want ErrPlaceholder", err)
	}

	malformed := []struct {
		name      string
		arguments string
	}{
		{name: "incomplete object", arguments: `{"a":1`},
		{name: "incomplete value", arguments: `{"a":`},
		{name: "extra object value", arguments: `{"a":1} {"b":2}`},
		{name: "extra scalar values", arguments: `"a" "b"`},
		{name: "extra number values", arguments: `123 456`},
		{name: "trailing garbage", arguments: `{"a":1} trailing`},
		{name: "plain text", arguments: `not json`},
		{name: "unterminated string", arguments: `{"a":"unterminated}`},
	}
	for _, tt := range malformed {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := hasDecodedJSONReferences(tt.arguments); !errors.Is(err, pii.ErrUnsupportedJSON) {
				t.Errorf("hasDecodedJSONReferences(%q) error = %v, want ErrUnsupportedJSON", tt.arguments, err)
			}
			if err := validateToolCallArgumentsReferences(tt.arguments, known); !errors.Is(err, pii.ErrUnsupportedJSON) {
				t.Errorf("validateToolCallArgumentsReferences(%q) error = %v, want ErrUnsupportedJSON", tt.arguments, err)
			}
		})
	}

	if err := validateToolCallArgumentsReferences(`{"path":"/wiki/[EMAIL_1]/report.md"`, known); !errors.Is(err, pii.ErrUnsupportedJSON) {
		t.Errorf("validateToolCallArgumentsReferences truncated known-placeholder error = %v, want ErrUnsupportedJSON", err)
	}
	if err := validateToolCallArgumentsReferences(`{"path":"/wiki/[EMAIL_1]/report.md"} {"b":2}`, known); !errors.Is(err, pii.ErrUnsupportedJSON) {
		t.Errorf("validateToolCallArgumentsReferences extra value error = %v, want ErrUnsupportedJSON", err)
	}
}

func TestRestoreRejectsMalformedToolArgumentsWithoutRewriting(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name      string
		arguments string
	}{
		{name: "incomplete object", arguments: `{"path":"/wiki/report.md"`},
		{name: "extra object value", arguments: `{"a":1} {"b":2}`},
		{name: "trailing garbage", arguments: `{"a":1} trailing`},
		{name: "plain text", arguments: `not json`},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, currentChat, _, store := newPrivacyChat(t, &chatPrivacyProvider{}, "success", nil)
			entries := []RestoreEntry{{Kind: "compacted", Content: "summary"}, {Kind: "assistant", Content: "answer", ToolCalls: []orchestrator.ToolCall{{ID: "call_1", Name: "read", Arguments: test.arguments}}}}
			if err := currentChat.RestoreWithContext(context.Background(), entries); !errors.Is(err, ErrInvalidRestoreContext) {
				t.Fatalf("restore error = %v, want ErrInvalidRestoreContext", err)
			}
			store.mu.Lock()
			recoverCalls := store.recoverCalls
			store.mu.Unlock()
			if recoverCalls != 0 {
				t.Fatalf("PII Recover calls = %d, want 0 for malformed tool arguments", recoverCalls)
			}
			currentChat.mu.Lock()
			historyLen := len(currentChat.history)
			currentChat.mu.Unlock()
			if historyLen != 0 {
				t.Fatalf("history after failed restore = %d, want 0", historyLen)
			}
		})
	}
}

func TestRestorePreservesLargeNumberBlankAndValidArgumentsWithoutRewriting(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name      string
		arguments string
		seed      map[string]string
		wantCalls int
	}{
		{name: "large exponent without placeholder", arguments: `{"big":1e1000,"path":"/wiki/report.md"}`, wantCalls: 0},
		{name: "large integer without placeholder", arguments: `{"big":123456789012345678901234567890,"path":"/wiki/report.md"}`, wantCalls: 0},
		{name: "blank empty", arguments: ``, wantCalls: 0},
		{name: "blank whitespace", arguments: `   `, wantCalls: 0},
		{name: "valid with surrounding whitespace", arguments: `  {"path":"/wiki/report.md"}  `, wantCalls: 0},
		{name: "large exponent with known placeholder", arguments: `{"big":1e1000,"path":"/wiki/[EMAIL_1]/report.md"}`, seed: map[string]string{"[EMAIL_1]": "alice@example.test"}, wantCalls: 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, currentChat, _, store := newPrivacyChat(t, &chatPrivacyProvider{}, "success", nil)
			if test.seed != nil {
				store.mu.Lock()
				store.scopes[testChatID] = copyMap(test.seed)
				store.rev[testChatID] = 1
				store.mu.Unlock()
			}
			entries := []RestoreEntry{{Kind: "compacted", Content: "summary"}, {Kind: "assistant", Content: "answer", ToolCalls: []orchestrator.ToolCall{{ID: "call_1", Name: "read", Arguments: test.arguments}}}}
			if err := currentChat.RestoreWithContext(context.Background(), entries); err != nil {
				t.Fatalf("restore error = %v, want nil", err)
			}
			store.mu.Lock()
			recoverCalls := store.recoverCalls
			saveCalls := store.saveCalls
			store.mu.Unlock()
			if recoverCalls != test.wantCalls || saveCalls != 0 {
				t.Fatalf("PII Recover calls = %d Save calls = %d, want %d and 0", recoverCalls, saveCalls, test.wantCalls)
			}
			currentChat.mu.Lock()
			history := cloneMessages(currentChat.history)
			currentChat.mu.Unlock()
			if len(history) != 2 || len(history[1].ToolCalls) != 1 || history[1].ToolCalls[0].Arguments != test.arguments {
				t.Fatalf("restored tool arguments rewritten: %+v, want %q", history, test.arguments)
			}
		})
	}
}

func TestAnonymizedTurnRejectsMalformedToolArgumentsBeforeAllocation(t *testing.T) {
	for _, test := range []struct {
		name      string
		arguments string
	}{
		{name: "incomplete object", arguments: `{"path":"/wiki/report.md"`},
		{name: "extra object value", arguments: `{"a":1} {"b":2}`},
		{name: "plain text", arguments: `not json`},
	} {
		t.Run(test.name, func(t *testing.T) {
			provider := &chatPrivacyProvider{}
			entered := make(chan struct{}, 8)
			_, currentChat, capture, store := newPrivacyChat(t, provider, "success", entered)
			currentChat.mu.Lock()
			currentChat.history = []orchestrator.Message{
				{Role: "user", Content: "alice@example.test"},
				{Role: "assistant", Content: "previous answer", ToolCalls: []orchestrator.ToolCall{{ID: "read_1", Name: "read", Arguments: test.arguments}}},
			}
			currentChat.mu.Unlock()
			if err := currentChat.StartAnonymizedTurn(testAuthContext(), "continue", nil, nil); err != nil {
				t.Fatal(err)
			}
			terminal := waitForEventType(t, currentChat, orchestrator.EventTurnFailed)
			if terminal.Payload["code"] != "pii_preflight_failed" || capture == nil || capture.calls != 0 {
				t.Fatalf("terminal = %+v providerCalls = %d", terminal.Payload, capture.calls)
			}
			select {
			case <-entered:
				t.Fatal("analyzer was called before malformed tool arguments were rejected")
			default:
			}
			store.mu.Lock()
			saveCalls := store.saveCalls
			store.mu.Unlock()
			if saveCalls != 0 {
				t.Fatalf("preflight saves = %d, want 0", saveCalls)
			}
			currentChat.mu.Lock()
			history := cloneMessages(currentChat.history)
			currentChat.mu.Unlock()
			if len(history) != 2 || len(history[1].ToolCalls) != 1 || history[1].ToolCalls[0].Arguments != test.arguments {
				t.Fatalf("history after failed preflight = %+v, want synthetic history preserved", history)
			}
		})
	}
}

func TestAnonymizedTurnPreservesLargeExponentToolArguments(t *testing.T) {
	provider := &chatPrivacyProvider{}
	_, currentChat, capture, store := newPrivacyChat(t, provider, "success", nil)
	store.mu.Lock()
	store.scopes[testChatID] = map[string]string{"[EMAIL_1]": "alice@example.test"}
	store.rev[testChatID] = 1
	store.mu.Unlock()
	currentChat.mu.Lock()
	currentChat.history = []orchestrator.Message{{Role: "assistant", Content: "previous answer", ToolCalls: []orchestrator.ToolCall{{ID: "read_1", Name: "read", Arguments: `{"big":1e1000,"path":"/wiki/[EMAIL_1]/report.md"}`}}}}
	currentChat.mu.Unlock()
	if err := currentChat.StartAnonymizedTurn(testAuthContext(), "continue", nil, nil); err != nil {
		t.Fatal(err)
	}
	waitForEventType(t, currentChat, orchestrator.EventTurnCompleted)
	if capture == nil || capture.calls == 0 {
		t.Fatal("provider was not called for valid large-exponent tool arguments")
	}
}
