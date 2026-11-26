package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/chat"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/chatcontext"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
	"github.com/go-chi/chi/v5"
)

// gwFakeResolver is a scripted orchestrator.TeamResolver for gateway tests.
type gwFakeResolver struct {
	team    orchestrator.TeamDefinition
	model   string
	teamErr error
}

func (r *gwFakeResolver) ResolveTeam(context.Context, string, string, string) (orchestrator.TeamDefinition, error) {
	return r.team, r.teamErr
}

func (r *gwFakeResolver) ResolveOrchestratorModel(context.Context, string, orchestrator.AgentDefinition) (string, error) {
	return r.model, nil
}

func (r *gwFakeResolver) ResolveMemberModel(context.Context, orchestrator.AgentDefinition, string) (string, error) {
	return r.model, nil
}

func (r *gwFakeResolver) ModelContextWindow(context.Context, string) (int, error) {
	return 128000, nil
}

func gwTeam() orchestrator.TeamDefinition {
	return orchestrator.TeamDefinition{
		ID:   "team_1",
		Name: "test team",
		Orchestrator: orchestrator.AgentDefinition{
			ID:   "agt_o",
			Name: "orchestrator",
			Mode: orchestrator.ModePrimary,
		},
	}
}

// gwProvider answers Chat immediately, or blocks when block is set.
// blocked is closed the moment a blocking Chat enters its wait, and
// releaseOnce unblocks it; both are safe to use from the test goroutine.
type gwProvider struct {
	mu       sync.Mutex
	block    bool
	blocked  chan struct{}
	release  chan struct{}
	released bool
}

func (p *gwProvider) Chat(ctx context.Context, model string, messages []orchestrator.Message, tools []orchestrator.Tool) (orchestrator.ProviderResponse, error) {
	p.mu.Lock()
	block := p.block
	if block && p.blocked != nil {
		select {
		case <-p.blocked:
		default:
			close(p.blocked)
		}
	}
	p.mu.Unlock()
	if block {
		select {
		case <-ctx.Done():
			return orchestrator.ProviderResponse{}, ctx.Err()
		case <-p.release:
		}
	}
	return orchestrator.ProviderResponse{
		Message:          orchestrator.AssistantMessage{Role: "assistant", Content: "ok"},
		PromptTokens:     5,
		CompletionTokens: 3,
		Model:            model,
	}, nil
}

// releaseOnce unblocks a blocking Chat; idempotent so test cleanup and the
// test body can both release safely.
func (p *gwProvider) releaseOnce() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.released {
		close(p.release)
		p.released = true
	}
}

// gwTargetResolver resolves chat targets: cht_1 exists, everything else is
// foreign (404).
type gwTargetResolver struct{}

func (gwTargetResolver) ResolveChatTarget(_ context.Context, chatID, _ string) (auth.ChatTarget, error) {
	if chatID == "cht_1" {
		return auth.ChatTarget{ChatID: "cht_1", ProjectID: "prj_test", WorkspaceID: "wsp_1", TeamID: "team_1"}, nil
	}
	return auth.ChatTarget{}, auth.ErrChatNotFound
}

// gwContextStore records chat_contexts upserts for assertions.
type gwContextStore struct {
	mu      sync.Mutex
	rows    map[string]chatcontext.Row
	upserts map[string][]byte
}

func newGWContextStore() *gwContextStore {
	return &gwContextStore{rows: map[string]chatcontext.Row{}, upserts: map[string][]byte{}}
}

func (s *gwContextStore) Load(_ context.Context, projectID, workspaceID, chatID string) (chatcontext.Row, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.rows[projectID+"\x00"+workspaceID+"\x00"+chatID], nil
}

func (s *gwContextStore) Upsert(_ context.Context, projectID, workspaceID, chatID string, context []byte, compactAtSeq *int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := projectID + "\x00" + workspaceID + "\x00" + chatID
	s.upserts[key] = append([]byte(nil), context...)
	s.rows[key] = chatcontext.Row{Found: true, Context: append([]byte(nil), context...), CompactAtSeq: compactAtSeq}
	return nil
}

func (s *gwContextStore) contextFor(chatID string) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.upserts["prj_test\x00wsp_1\x00"+chatID]
}

// newRestoreAPI wires an api over a real chat.Manager with a fake resolver,
// provider and context store, and a target resolver knowing cht_1.
func newRestoreAPI(t *testing.T, store *gwContextStore) (*api, *chat.Manager) {
	t.Helper()
	resolver := &gwFakeResolver{team: gwTeam(), model: "model_test"}
	rt := orchestrator.NewRuntime(resolver, &gwProvider{}, subagent.Config{SubagentDepth: 1})
	mgr := chat.NewManager(rt, resolver, chat.Config{ContextStore: store})
	return &api{mgr: mgr, authDB: gwTargetResolver{}}, mgr
}

func restoreRequest(t *testing.T, chatID, body string) *http.Request {
	t.Helper()
	req := v3TestRequest(http.MethodPost, "/api/v1/atp/v3/chats/"+chatID+"/restore", strings.NewReader(body))
	req = req.WithContext(auth.WithIdentity(context.Background(), auth.Identity{ProjectID: "prj_test", KeyID: "key_test"}))
	return req
}

// serveRestore routes the request through a chi router so the chat_id path
// parameter is resolved, exactly like the production route.
func serveRestore(t *testing.T, a *api, req *http.Request) *httptest.ResponseRecorder {
	t.Helper()
	r := chi.NewRouter()
	r.Post("/api/v1/atp/v3/chats/{chat_id}/restore", http.HandlerFunc(a.restoreChat))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

// waitForContext polls until a context row for chatID is persisted (the
// writes are best-effort and asynchronous).
func waitForContext(t *testing.T, store *gwContextStore, chatID string) []byte {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if raw := store.contextFor(chatID); raw != nil {
			return raw
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("no context row persisted for chat %s", chatID)
	return nil
}

const validRestoreBody = `{"orchestrator_context":[{"kind":"compacted","content":"dense summary"},{"kind":"assistant","turn_id":"cmpl_1","content":"first answer"}]}`

// TestRestoreChatOK verifies a valid restore answers 200 with
// {"status":"restored","turn_id":null} and persists the context row.
func TestRestoreChatOK(t *testing.T) {
	t.Parallel()

	store := newGWContextStore()
	a, mgr := newRestoreAPI(t, store)
	rec := serveRestore(t, a, restoreRequest(t, "cht_1", validRestoreBody))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body %s", rec.Code, rec.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if body["status"] != "restored" {
		t.Errorf("status field = %v, want restored", body["status"])
	}
	if turnID, ok := body["turn_id"]; !ok || turnID != nil {
		t.Errorf("turn_id = %v, want null", body["turn_id"])
	}

	// The context row is persisted with the restored messages.
	raw := waitForContext(t, store, "cht_1")
	var entries []map[string]any
	if err := json.Unmarshal(raw, &entries); err != nil {
		t.Fatalf("decode persisted context: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("persisted entries = %d, want 2", len(entries))
	}
	if entries[0]["role"] != "system" || entries[0]["compact"] != true || entries[0]["content"] != "dense summary" {
		t.Errorf("persisted[0] = %+v, want the compacted system message", entries[0])
	}
	if entries[1]["role"] != "assistant" || entries[1]["content"] != "first answer" {
		t.Errorf("persisted[1] = %+v, want the assistant message", entries[1])
	}
	if c, ok := mgr.Get("cht_1"); !ok || c.TurnID() != "" {
		t.Errorf("chat turn id after restore = %q, want empty", mgrGetTurnID(t, mgr))
	}
}

func mgrGetTurnID(t *testing.T, mgr *chat.Manager) string {
	t.Helper()
	c, ok := mgr.Get("cht_1")
	if !ok {
		t.Fatal("chat not in manager")
	}
	return c.TurnID()
}

// TestRestoreChatValidation verifies malformed orchestrator contexts answer
// 422 validation_error invalid orchestrator context and nothing is persisted.
func TestRestoreChatValidation(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		body string
	}{
		{"empty context", `{"orchestrator_context":[]}`},
		{"first not compacted", `{"orchestrator_context":[{"kind":"assistant","content":"x"}]}`},
		{"first blank content", `{"orchestrator_context":[{"kind":"compacted","content":"  "}]}`},
		{"later not assistant", `{"orchestrator_context":[{"kind":"compacted","content":"s"},{"kind":"user","content":"x"}]}`},
		{"later blank content", `{"orchestrator_context":[{"kind":"compacted","content":"s"},{"kind":"assistant","content":""}]}`},
		{"unknown tool-call placeholder", `{"orchestrator_context":[{"kind":"compacted","content":"s"},{"kind":"assistant","content":"answer","tool_calls":[{"id":"read_1","name":"read","arguments":"{\"path\":\"[EMAIL_1]\"}"}]}]}`},
		{"missing field", `{}`},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			store := newGWContextStore()
			a, _ := newRestoreAPI(t, store)
			rec := serveRestore(t, a, restoreRequest(t, "cht_1", tt.body))

			if rec.Code != http.StatusUnprocessableEntity {
				t.Fatalf("status = %d, want 422; body %s", rec.Code, rec.Body.String())
			}
			if !strings.Contains(rec.Body.String(), `"validation_error"`) || !strings.Contains(rec.Body.String(), `"invalid orchestrator context"`) {
				t.Errorf("body = %s, want validation_error invalid orchestrator context", rec.Body.String())
			}
			if raw := store.contextFor("cht_1"); raw != nil {
				t.Error("invalid restore persisted a context row")
			}
		})
	}
}

// TestRestoreChatMalformedJSON verifies a malformed body answers 400.
func TestRestoreChatMalformedJSON(t *testing.T) {
	t.Parallel()

	a, _ := newRestoreAPI(t, newGWContextStore())
	rec := serveRestore(t, a, restoreRequest(t, "cht_1", `{not json`))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", rec.Code)
	}
}

// TestRestoreChatTurnInProgress verifies a restore during an active turn
// answers 409 conflict turn_in_progress and the active turn completes
// unaffected.
func TestRestoreChatTurnInProgress(t *testing.T) {
	t.Parallel()

	resolver := &gwFakeResolver{team: gwTeam(), model: "model_test"}
	provider := &gwProvider{block: true, blocked: make(chan struct{}), release: make(chan struct{})}
	rt := orchestrator.NewRuntime(resolver, provider, subagent.Config{SubagentDepth: 1})
	mgr := chat.NewManager(rt, resolver, chat.Config{})
	a := &api{mgr: mgr, authDB: gwTargetResolver{}}
	t.Cleanup(provider.releaseOnce)

	// Open a turn via the messages endpoint, routed like production.
	msgReq := v3TestRequest(http.MethodPost, "/api/v1/atp/v3/chats/cht_1/messages", strings.NewReader(`{"message":"run"}`))
	msgReq = msgReq.WithContext(auth.WithIdentity(context.Background(), auth.Identity{ProjectID: "prj_test", KeyID: "key_test"}))
	msgRec := httptest.NewRecorder()
	msgRouter := chi.NewRouter()
	msgRouter.Post("/api/v1/atp/v3/chats/{chat_id}/messages", http.HandlerFunc(a.messagesChat))
	msgRouter.ServeHTTP(msgRec, msgReq)
	if msgRec.Code != http.StatusAccepted {
		t.Fatalf("messages status = %d, want 202", msgRec.Code)
	}
	// Wait until the turn goroutine is actually blocked inside the provider
	// call, so the turn is provably in flight before the restore attempt.
	select {
	case <-provider.blocked:
	case <-time.After(5 * time.Second):
		t.Fatal("provider Chat never blocked")
	}

	rec := serveRestore(t, a, restoreRequest(t, "cht_1", validRestoreBody))
	if rec.Code != http.StatusConflict {
		t.Fatalf("restore status = %d, want 409; body %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"turn_in_progress"`) {
		t.Errorf("body = %s, want turn_in_progress code", rec.Body.String())
	}

	// The active turn completes unaffected.
	provider.releaseOnce()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		c, _ := mgr.Get("cht_1")
		if c == nil || !c.TurnInProgress() {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	if c, ok := mgr.Get("cht_1"); ok && c.TurnInProgress() {
		t.Error("active turn still running after provider release")
	}
}

// TestRestoreChatNotFound verifies an unknown or foreign chat answers 404
// fail closed.
func TestRestoreChatNotFound(t *testing.T) {
	t.Parallel()

	a, _ := newRestoreAPI(t, newGWContextStore())
	rec := serveRestore(t, a, restoreRequest(t, "cht_ghost", validRestoreBody))
	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"not_found"`) {
		t.Errorf("body = %s, want not_found", rec.Body.String())
	}
}
