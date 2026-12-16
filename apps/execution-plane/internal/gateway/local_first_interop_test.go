package gateway

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/chat"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
	"github.com/go-chi/chi/v5"
)

type interopAgentFixture struct {
	LogicalName  string `json:"logical_name"`
	WireName     string `json:"wire_name"`
	AgentID      string `json:"agent_id"`
	Source       string `json:"source"`
	PlanModel    string `json:"plan_model"`
	ProjectModel string `json:"project_model"`
}

type interopFixture struct {
	TeamID           string              `json:"team_id"`
	ProjectID        string              `json:"project_id"`
	WorkspaceID      string              `json:"workspace_id"`
	CreatorID        string              `json:"creator_id"`
	Root             interopAgentFixture `json:"root"`
	Coder            interopAgentFixture `json:"coder"`
	Reviewer         interopAgentFixture `json:"reviewer"`
	ProjectRootModel string              `json:"project_root_model"`
	NoncatalogModel  string              `json:"noncatalog_model"`
	ReadTool         string              `json:"read_tool"`
	DiffTool         string              `json:"diff_tool"`
	LaravelTeam      json.RawMessage     `json:"laravel_team"`
	LaravelAgents    []json.RawMessage   `json:"laravel_agents"`
	LaravelModels    json.RawMessage     `json:"laravel_models"`
}

type interopLaravelAgent struct {
	ID                   string `json:"id"`
	Name                 string `json:"name"`
	Model                any    `json:"model"`
	Mode                 string `json:"mode"`
	ExternalToolsEnabled []struct {
		Name string `json:"name"`
	} `json:"external_tools_enabled"`
	Config map[string]any `json:"config"`
}

func loadInteropFixture(t *testing.T) interopFixture {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "local_first_interop_fixture.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture interopFixture
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	return fixture
}

func interopLaravelAgents(t *testing.T, fixture interopFixture) map[string]interopLaravelAgent {
	t.Helper()
	agents := map[string]interopLaravelAgent{}
	for _, raw := range fixture.LaravelAgents {
		var agent interopLaravelAgent
		if err := json.Unmarshal(raw, &agent); err != nil {
			t.Fatal(err)
		}
		agents[agent.ID] = agent
	}
	return agents
}

func interopTeam(t *testing.T, fixture interopFixture) orchestrator.TeamDefinition {
	t.Helper()
	agents := interopLaravelAgents(t, fixture)
	root, ok := agents[fixture.Root.AgentID]
	if !ok || root.Name != fixture.Root.WireName || root.Mode != "primary" || root.Config[orchestrator.PlanModelConfigKey] != fixture.Root.PlanModel {
		t.Fatalf("laravel root agent = %+v, want primary %s with plan pin %s", root, fixture.Root.WireName, fixture.Root.PlanModel)
	}
	coder, ok := agents[fixture.Coder.AgentID]
	if !ok || coder.Name != fixture.Coder.WireName || coder.Mode != "subagent" || coder.Config[orchestrator.PlanModelConfigKey] != fixture.Coder.PlanModel {
		t.Fatalf("laravel coder agent = %+v, want subagent %s with plan pin %s", coder, fixture.Coder.WireName, fixture.Coder.PlanModel)
	}
	reviewer, ok := agents[fixture.Reviewer.AgentID]
	if !ok || reviewer.Name != fixture.Reviewer.WireName || reviewer.Mode != "subagent" || reviewer.Model != fixture.Reviewer.ProjectModel {
		t.Fatalf("laravel reviewer agent = %+v, want subagent %s with project model %s", reviewer, fixture.Reviewer.WireName, fixture.Reviewer.ProjectModel)
	}
	if _, present := reviewer.Config[orchestrator.PlanModelConfigKey]; present {
		t.Fatalf("laravel reviewer agent = %+v, want no plan pin for a project agent", reviewer)
	}
	if len(reviewer.ExternalToolsEnabled) != 2 || reviewer.ExternalToolsEnabled[0].Name != fixture.ReadTool || reviewer.ExternalToolsEnabled[1].Name != fixture.DiffTool {
		t.Fatalf("laravel reviewer external tools = %+v, want %s and %s", reviewer.ExternalToolsEnabled, fixture.ReadTool, fixture.DiffTool)
	}
	var teamResource struct {
		ID             string `json:"id"`
		OrchestratorID string `json:"orchestrator_id"`
		Members        []struct {
			AgentDefinitionID string `json:"agent_definition_id"`
			Name              string `json:"name"`
			Role              string `json:"role"`
		} `json:"members"`
	}
	if err := json.Unmarshal(fixture.LaravelTeam, &teamResource); err != nil {
		t.Fatal(err)
	}
	if teamResource.ID != fixture.TeamID || teamResource.OrchestratorID != fixture.Root.AgentID || len(teamResource.Members) != 2 ||
		teamResource.Members[0].AgentDefinitionID != fixture.Coder.AgentID || teamResource.Members[0].Name != fixture.Coder.WireName || teamResource.Members[0].Role != fixture.Coder.LogicalName ||
		teamResource.Members[1].AgentDefinitionID != fixture.Reviewer.AgentID || teamResource.Members[1].Name != fixture.Reviewer.WireName || teamResource.Members[1].Role != fixture.Reviewer.LogicalName {
		t.Fatalf("laravel team = %+v, want orchestrator %s with coder/reviewer members in order", teamResource, fixture.Root.AgentID)
	}
	return orchestrator.TeamDefinition{
		ID:   fixture.TeamID,
		Name: "Local-first interop team",
		Orchestrator: orchestrator.AgentDefinition{
			ID:     fixture.Root.AgentID,
			Name:   fixture.Root.WireName,
			Mode:   orchestrator.ModePrimary,
			Config: map[string]any{orchestrator.PlanModelConfigKey: fixture.Root.PlanModel},
		},
		Members: []orchestrator.Member{
			{Agent: orchestrator.AgentDefinition{
				ID:     fixture.Coder.AgentID,
				Name:   fixture.Coder.WireName,
				Mode:   orchestrator.ModeSubagent,
				Config: map[string]any{orchestrator.PlanModelConfigKey: fixture.Coder.PlanModel},
			}, Role: fixture.Coder.LogicalName},
			{Agent: orchestrator.AgentDefinition{
				ID:                   fixture.Reviewer.AgentID,
				Name:                 fixture.Reviewer.WireName,
				Mode:                 orchestrator.ModeSubagent,
				Model:                fixture.Reviewer.ProjectModel,
				ExternalToolsEnabled: []orchestrator.ToolSpec{{Name: fixture.ReadTool}, {Name: fixture.DiffTool}},
			}, Role: fixture.Reviewer.LogicalName},
		},
	}
}

type interopResolver struct {
	team    orchestrator.TeamDefinition
	fixture interopFixture
}

func (r *interopResolver) ResolveTeam(context.Context, string, string, string) (orchestrator.TeamDefinition, error) {
	return r.team, nil
}

func (r *interopResolver) ResolveOrchestratorModel(context.Context, string, orchestrator.AgentDefinition) (string, error) {
	return r.fixture.ProjectRootModel, nil
}

func (r *interopResolver) ResolveMemberModel(_ context.Context, agent orchestrator.AgentDefinition, _ string) (string, error) {
	if agent.Model != "" {
		return agent.Model, nil
	}
	return r.fixture.ProjectRootModel, nil
}

func (r *interopResolver) ModelContextWindow(context.Context, string) (int, error) {
	return 128000, nil
}

type interopProviderCall struct {
	Model       string
	ToolTexts   string
	OtherTexts  string
	ToolResults int
}

type interopScriptedProvider struct {
	mu    sync.Mutex
	calls []interopProviderCall
}

func (p *interopScriptedProvider) Chat(_ context.Context, model string, messages []orchestrator.Message, _ []orchestrator.Tool) (orchestrator.ProviderResponse, error) {
	var toolTexts, otherTexts strings.Builder
	toolResults := 0
	for _, message := range messages {
		if message.Role == "tool" {
			toolResults++
			toolTexts.WriteString(message.Content)
			toolTexts.WriteString("\n")
			continue
		}
		otherTexts.WriteString(message.Content)
		otherTexts.WriteString("\n")
	}
	p.mu.Lock()
	p.calls = append(p.calls, interopProviderCall{Model: model, ToolTexts: toolTexts.String(), OtherTexts: otherTexts.String(), ToolResults: toolResults})
	p.mu.Unlock()
	return p.respond(model, messages, toolResults, otherTexts.String()), nil
}

func (p *interopScriptedProvider) respond(model string, messages []orchestrator.Message, toolResults int, otherTexts string) orchestrator.ProviderResponse {
	text := func(body string) orchestrator.ProviderResponse {
		return orchestrator.ProviderResponse{Message: orchestrator.AssistantMessage{Role: "assistant", Content: body}, PromptTokens: 5, CompletionTokens: 3, Model: model}
	}
	toolCall := func(id, name, args string) orchestrator.ProviderResponse {
		return orchestrator.ProviderResponse{Message: orchestrator.AssistantMessage{Role: "assistant", ToolCalls: []orchestrator.ToolCall{{ID: id, Name: name, Arguments: args}}}, PromptTokens: 5, CompletionTokens: 3, Model: model}
	}
	_ = messages
	switch model {
	case "openai/gpt-6.1-terra":
		switch toolResults {
		case 0:
			return toolCall("call_interop_read", "interop_read", `{"path":"note.txt"}`)
		case 1:
			return toolCall("call_interop_diff", "interop_git_diff", `{"path":"note.txt"}`)
		default:
			return text("reviewer approved the local change")
		}
	case "project/root-model":
		if strings.Contains(otherTexts, orchestrator.LocalDelegationCompletedReceipt) || toolResults > 0 {
			return text("project root final")
		}
		return toolCall("call_interop_delegate", "delegate_task", `{"description":"Apply fix locally","prompt":"Apply the fix in note.txt locally and keep the result on the device","subagent_type":"wrapped-coder"}`)
	default:
		return text("interop provider ok")
	}
}

func (p *interopScriptedProvider) snapshot() []interopProviderCall {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]interopProviderCall(nil), p.calls...)
}

type interopRegistry struct{ fixture interopFixture }

func (r *interopRegistry) ForProject(context.Context, string) ([]clienttools.Definition, error) {
	params := json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}},"required":["path"],"additionalProperties":false}`)
	return []clienttools.Definition{
		{Name: r.fixture.ReadTool, Description: "Read a local workspace file", Parameters: params, Timeout: time.Minute},
		{Name: r.fixture.DiffTool, Description: "Show a local workspace diff", Parameters: params, Timeout: time.Minute},
	}, nil
}

type interopKeySource struct {
	kid  string
	priv ed25519.PrivateKey
}

func (s *interopKeySource) ActiveSigningKey(context.Context) (string, ed25519.PrivateKey, error) {
	return s.kid, s.priv, nil
}

type interopAdmission struct {
	mu    sync.Mutex
	calls int
}

func (a *interopAdmission) AdmissionCheck(context.Context, string, string, string, string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.calls++
	return nil
}

func (a *interopAdmission) callCount() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.calls
}

type interopTargetResolver struct {
	mu      sync.Mutex
	targets map[string]auth.ChatTarget
}

func newInteropTargetResolver() *interopTargetResolver {
	return &interopTargetResolver{targets: map[string]auth.ChatTarget{}}
}

func (r *interopTargetResolver) ResolveChatTarget(_ context.Context, chatID, projectID string) (auth.ChatTarget, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	target, ok := r.targets[chatID]
	if !ok || target.ProjectID != projectID {
		return auth.ChatTarget{}, auth.ErrChatNotFound
	}
	return target, nil
}

func (r *interopTargetResolver) register(target auth.ChatTarget) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.targets[target.ChatID] = target
}

func interopCatalog(fixture interopFixture) *stubModelCatalog {
	return &stubModelCatalog{results: map[string]error{
		fixture.Reviewer.ProjectModel: nil,
		fixture.ProjectRootModel:      nil,
	}}
}

func newInteropAPI(t *testing.T, fixture interopFixture, provider *interopScriptedProvider, targets *interopTargetResolver, admission *interopAdmission, signer clienttools.RequestSigner) (*api, *chat.Manager) {
	t.Helper()
	resolver := &interopResolver{team: interopTeam(t, fixture), fixture: fixture}
	rt := orchestrator.NewRuntime(resolver, provider, subagent.Config{SubagentDepth: 1})
	rt.SetClientToolsRegistry(&interopRegistry{fixture: fixture})
	mgr := chat.NewManager(rt, resolver, chat.Config{Billing: admission, RequestSigner: signer})
	t.Cleanup(mgr.Close)
	a := &api{mgr: mgr, authDB: targets, modelCatalog: interopCatalog(fixture), startLocalDelegation: defaultLocalDelegationStarter}
	return a, mgr
}

func TestLocalFirstInteropFixtureDecoders(t *testing.T) {
	fixture := loadInteropFixture(t)
	team := interopTeam(t, fixture)
	provider := &interopScriptedProvider{}
	targets := newInteropTargetResolver()
	targets.register(auth.ChatTarget{ChatID: "cht_interopfixture", ProjectID: fixture.ProjectID, WorkspaceID: fixture.WorkspaceID, TeamID: fixture.TeamID})
	a, _ := newInteropAPI(t, fixture, provider, targets, &interopAdmission{}, nil)

	router := chi.NewRouter()
	router.Post("/api/v1/atp/v3/chats/{chat_id}/local-operations", func(w http.ResponseWriter, r *http.Request) {
		ctx := auth.WithIdentity(r.Context(), auth.Identity{ProjectID: fixture.ProjectID, KeyID: testSimulatorKeyID})
		a.localOperationsChat(w, r.WithContext(ctx))
	})
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)

	post := func(body string) (int, map[string]any) {
		req, err := http.NewRequest(http.MethodPost, server.URL+"/api/v1/atp/v3/chats/cht_interopfixture/local-operations", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("X-Envai-Contract-Version", "3")
		req.Header.Set("X-Envai-Extensions", "native-tasks-v1")
		req.Header.Set("X-Envai-Turn-Proof", strings.Repeat("p", 40))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := resp.Body.Close(); err != nil {
				t.Error(err)
			}
		}()
		data, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		var decoded map[string]any
		if err := json.Unmarshal(data, &decoded); err != nil {
			t.Fatalf("decode %s: %v", data, err)
		}
		return resp.StatusCode, decoded
	}

	status, body := post(fmt.Sprintf(`{"tool":"delegate_task","arguments":{"description":"Code locally","prompt":"Read note.txt locally","subagent_type":%q},"expected_source":"client","expected_model":%q}`, fixture.Coder.WireName, fixture.Coder.PlanModel))
	if status != http.StatusOK || len(body) != 3 || body["status"] != "client_assignment" || body["agent"] != fixture.Coder.WireName || body["model"] != fixture.Coder.PlanModel {
		t.Fatalf("client descriptor = %d %v, want exactly status/agent/model for the exact coder pin", status, body)
	}
	if got := len(provider.snapshot()); got != 0 {
		t.Fatalf("provider calls = %d, want 0 for a client descriptor", got)
	}

	status, body = post(fmt.Sprintf(`{"tool":"delegate_task","arguments":{"description":"Review","prompt":"Review locally","subagent_type":%q},"expected_source":"project","expected_model":%q}`, fixture.Reviewer.WireName, fixture.NoncatalogModel))
	if status != http.StatusConflict || !strings.Contains(fmt.Sprint(body), "local_operation_conflict") {
		t.Fatalf("noncatalog pin = %d %v, want 409 local_operation_conflict", status, body)
	}
	status, body = post(`{"tool":"delegate_task","arguments":{"description":"Ghost","prompt":"Work","subagent_type":"wrapped-ghost"},"expected_source":"client","expected_model":"gpt-5.5-coder"}`)
	if status != http.StatusUnprocessableEntity || !strings.Contains(fmt.Sprint(body), "unknown_agent") {
		t.Fatalf("unknown member = %d %v, want 422 unknown_agent", status, body)
	}
	if got := len(provider.snapshot()); got != 0 {
		t.Fatalf("provider calls = %d, want 0 after rejected pins", got)
	}

	proof := strings.Repeat("p", 40)
	begin := fmt.Sprintf(`{"type":"begin","message":"please delegate locally","model":%q,"turn_proof":%q,"members":[{"agent":%q,"model":%q}]}`, fixture.ProjectRootModel, proof, fixture.Coder.WireName, fixture.Coder.PlanModel)
	message, model, modelSet, members, gotProof, shareFinalResult, ok := decodeLocalDelegationBegin([]byte(begin))
	if !ok || message != "please delegate locally" || model != fixture.ProjectRootModel || !modelSet || gotProof != proof || shareFinalResult || len(members) != 1 {
		t.Fatalf("begin decode = %q %q %v %v %q %v", message, model, modelSet, members, gotProof, ok)
	}
	validated, _, membersOK := validateLocalDelegationMembers(team, members)
	if !membersOK || validated[fixture.Coder.WireName] != fixture.Coder.PlanModel {
		t.Fatalf("validated members = %v %v, want exact coder pin", validated, membersOK)
	}
	for _, declared := range []localDelegationMemberFrame{
		{Agent: fixture.Coder.WireName, Model: fixture.NoncatalogModel},
		{Agent: fixture.Coder.WireName, Model: fixture.Root.PlanModel},
		{Agent: fixture.Reviewer.WireName, Model: fixture.Reviewer.ProjectModel},
		{Agent: fixture.Root.WireName, Model: fixture.Root.PlanModel},
		{Agent: "wrapped-ghost", Model: fixture.Coder.PlanModel},
	} {
		if _, _, accepted := validateLocalDelegationMembers(team, []localDelegationMemberFrame{declared}); accepted {
			t.Fatalf("member %+v accepted, want rejection", declared)
		}
	}
	for _, raw := range []string{
		fmt.Sprintf(`{"type":"begin","message":"hi","content":"child output","members":[{"agent":%q,"model":%q}]}`, fixture.Coder.WireName, fixture.Coder.PlanModel),
		fmt.Sprintf(`{"type":"begin","message":"hi","Type":"begin","members":[{"agent":%q,"model":%q}]}`, fixture.Coder.WireName, fixture.Coder.PlanModel),
		`{"type":"done","id":"ld_x","status":"completed","text":"child output"}`,
	} {
		if strings.HasPrefix(strings.TrimSpace(raw), `{"type":"done"`) {
			if frame, accepted := decodeLocalDelegationDone([]byte(raw)); accepted {
				t.Fatalf("done frame with content accepted as %+v, want rejection", frame)
			}
			continue
		}
		if _, _, _, _, _, _, accepted := decodeLocalDelegationBegin([]byte(raw)); accepted {
			t.Fatalf("begin frame accepted: %s", raw)
		}
	}
	frame, accepted := decodeLocalDelegationDone([]byte(`{"type":"done","id":"ld_x","status":"completed"}`))
	if !accepted || frame.ID != "ld_x" || frame.Status != orchestrator.LocalDelegationCompletedStatus {
		t.Fatalf("done frame = %+v %v, want content-free completed receipt", frame, accepted)
	}
}

type interopRecordedRequest struct {
	Method string
	Path   string
	Body   string
}

type interopRecorder struct {
	mu       sync.Mutex
	requests []interopRecordedRequest
}

func (r *interopRecorder) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var body []byte
		if req.Body != nil {
			var err error
			body, err = io.ReadAll(io.LimitReader(req.Body, 1<<20))
			if err != nil {
				writeError(w, http.StatusInternalServerError, "internal_error", "failed to read request body")
				return
			}
			if err := req.Body.Close(); err != nil {
				writeError(w, http.StatusInternalServerError, "internal_error", "failed to close request body")
				return
			}
			req.Body = io.NopCloser(strings.NewReader(string(body)))
		}
		r.mu.Lock()
		r.requests = append(r.requests, interopRecordedRequest{Method: req.Method, Path: req.URL.Path, Body: string(body)})
		r.mu.Unlock()
		next.ServeHTTP(w, req)
	})
}

func (r *interopRecorder) snapshot() []interopRecordedRequest {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]interopRecordedRequest(nil), r.requests...)
}

func (r *interopTargetResolver) ids() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	ids := make([]string, 0, len(r.targets))
	for id := range r.targets {
		ids = append(ids, id)
	}
	return ids
}

type interopSmidjaDone struct {
	OK                bool     `json:"ok"`
	PrivateSentinels  []string `json:"private_sentinels"`
	ApprovedSentinels []string `json:"approved_sentinels"`
}

func interopContainsAny(value string, sentinels []string) string {
	for _, sentinel := range sentinels {
		if sentinel != "" && strings.Contains(value, sentinel) {
			return sentinel
		}
	}
	return ""
}

func TestLocalFirstInteropHarness(t *testing.T) {
	if os.Getenv("ENVAI_INTEROP_HARNESS") != "1" || os.Getenv("ENVAI_INTEROP_DIR") == "" {
		t.Skip("set ENVAI_INTEROP_HARNESS=1 and ENVAI_INTEROP_DIR to run the hermetic two-repository harness")
	}
	fixture := loadInteropFixture(t)
	dir := os.Getenv("ENVAI_INTEROP_DIR")
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer := clienttools.NewSigner(&interopKeySource{kid: "interop-kid-1", priv: priv})
	provider := &interopScriptedProvider{}
	targets := newInteropTargetResolver()
	admission := &interopAdmission{}
	a, mgr := newInteropAPI(t, fixture, provider, targets, admission, signer)
	control := &simulatorReauthControl{}
	apiKey := "interop-harness-api-key-0123456789abcdef"
	recorder := &interopRecorder{}
	var chatSeqMu sync.Mutex
	chatSeq := 0

	authMiddleware := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer "+apiKey {
				writeError(w, http.StatusUnauthorized, "unauthenticated", "invalid token")
				return
			}
			ctx, err := auth.WithInternalIdentity(r.Context(), auth.Identity{ProjectID: testSimulatorProjectID, KeyID: testSimulatorKeyID}, control.reauthorize)
			if err != nil {
				t.Errorf("WithInternalIdentity: %v", err)
				writeError(w, http.StatusInternalServerError, "internal_error", "identity unavailable")
				return
			}
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}

	laravelAgents := interopLaravelAgents(t, fixture)
	router := chi.NewRouter()
	router.Get("/.well-known/jwks.json", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if _, err := fmt.Fprintf(w, `{"keys":[{"kid":"interop-kid-1","kty":"OKP","crv":"Ed25519","alg":"EdDSA","use":"sig","x":%q}]}`, base64.RawURLEncoding.EncodeToString(pub)); err != nil {
			t.Error(err)
		}
	})
	router.Group(func(r chi.Router) {
		r.Use(authMiddleware)
		r.Get("/api/v1/atp/v3/capabilities", a.capabilities)
		r.Post("/api/v1/atp/v3/chats/{chat_id}/local-operations", a.localOperationsChat)
		r.Get("/api/v1/atp/v3/chats/{chat_id}/local-delegations", a.localDelegationChat)
		r.Get("/api/v1/atp/v3/chats/{chat_id}/events", a.eventsChat)
		r.Post("/api/v1/atp/v3/chats/{chat_id}/tool-output", a.toolOutputChat)
		r.Post("/api/v1/atp/v3/chats/{chat_id}/messages-with-model", a.messagesWithModelChat)
		r.Post("/api/v1/atp/v3/chats/{chat_id}/cancel", a.cancelChat)
		r.Get("/api/v1/teams/{team_id}", func(w http.ResponseWriter, r *http.Request) {
			if chi.URLParam(r, "team_id") != fixture.TeamID {
				writeError(w, http.StatusNotFound, "not_found", "team not found")
				return
			}
			w.Header().Set("Content-Type", "application/json")
			if _, err := fmt.Fprintf(w, `{"data":%s}`, fixture.LaravelTeam); err != nil {
				t.Error(err)
			}
		})
		r.Get("/api/v1/agents/{agent_id}", func(w http.ResponseWriter, r *http.Request) {
			agentID := chi.URLParam(r, "agent_id")
			if _, ok := laravelAgents[agentID]; !ok {
				writeError(w, http.StatusNotFound, "not_found", "agent not found")
				return
			}
			for _, raw := range fixture.LaravelAgents {
				var probe struct {
					ID string `json:"id"`
				}
				_ = json.Unmarshal(raw, &probe)
				if probe.ID == agentID {
					w.Header().Set("Content-Type", "application/json")
					if _, err := fmt.Fprintf(w, `{"data":%s}`, raw); err != nil {
						t.Error(err)
					}
					return
				}
			}
		})
		r.Get("/api/v1/models", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(fixture.LaravelModels)
		})
		r.Post("/api/v1/workspaces/{workspace_id}/chats", func(w http.ResponseWriter, r *http.Request) {
			var body struct {
				TeamID string `json:"team_id"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			chatSeqMu.Lock()
			chatSeq++
			seq := chatSeq
			chatSeqMu.Unlock()
			chatID := fmt.Sprintf("cht_interop%d", seq)
			workspaceID := chi.URLParam(r, "workspace_id")
			targets.register(auth.ChatTarget{ChatID: chatID, ProjectID: testSimulatorProjectID, WorkspaceID: workspaceID, TeamID: body.TeamID})
			w.Header().Set("Content-Type", "application/json")
			if _, err := fmt.Fprintf(w, `{"data":{"id":%q,"team_id":%q,"workspace_id":%q,"title":null}}`, chatID, body.TeamID, workspaceID); err != nil {
				t.Error(err)
			}
		})
	})
	server := httptest.NewServer(recorder.wrap(router))
	t.Cleanup(server.Close)

	ready, err := json.Marshal(map[string]string{"url": server.URL, "api_key": apiKey, "team_id": fixture.TeamID})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ready.json"), ready, 0o600); err != nil {
		t.Fatal(err)
	}

	donePath := filepath.Join(dir, "smidja-done.json")
	deadline := time.Now().Add(4 * time.Minute)
	var doneData []byte
	for time.Now().Before(deadline) {
		doneData, err = os.ReadFile(donePath)
		if err == nil {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("timed out waiting for smidja-done.json: %v", err)
	}
	var done interopSmidjaDone
	if err := json.Unmarshal(doneData, &done); err != nil {
		t.Fatal(err)
	}
	interopAssertHarness(t, fixture, provider, admission, recorder, mgr, targets, done)
}

func interopAssertHarness(t *testing.T, fixture interopFixture, provider *interopScriptedProvider, admission *interopAdmission, recorder *interopRecorder, mgr *chat.Manager, targets *interopTargetResolver, done interopSmidjaDone) {
	t.Helper()
	if !done.OK {
		t.Fatal("smidja side reported failure")
	}
	calls := provider.snapshot()
	byModel := map[string]int{}
	for _, call := range calls {
		byModel[call.Model]++
	}
	if byModel[fixture.Reviewer.ProjectModel] != 3 {
		t.Fatalf("reviewer provider calls = %d (%v), want 3 (read, diff, final)", byModel[fixture.Reviewer.ProjectModel], byModel)
	}
	if byModel[fixture.ProjectRootModel] != 2 {
		t.Fatalf("project root provider calls = %d (%v), want 2 (delegate, final)", byModel[fixture.ProjectRootModel], byModel)
	}
	for _, localModel := range []string{fixture.Root.PlanModel, fixture.Coder.PlanModel, fixture.NoncatalogModel} {
		if byModel[localModel] != 0 {
			t.Fatalf("local model %q reached the Teams provider", localModel)
		}
	}
	if admission.callCount() < 2 {
		t.Fatalf("billing admission calls = %d, want at least 2 billable operations", admission.callCount())
	}
	requests := recorder.snapshot()
	byPath := map[string]int{}
	for _, req := range requests {
		byPath[req.Method+" "+req.Path]++
		if sentinel := interopContainsAny(req.Body, done.PrivateSentinels); sentinel != "" {
			t.Fatalf("private sentinel in %s %s body", req.Method, req.Path)
		}
		if !strings.Contains(req.Path, "/tool-output") {
			if sentinel := interopContainsAny(req.Body, done.ApprovedSentinels); sentinel != "" {
				t.Fatalf("approved-only sentinel in %s %s body outside tool-output", req.Method, req.Path)
			}
		}
	}
	countPath := func(method, suffix string) int {
		total := 0
		for key, count := range byPath {
			if strings.HasPrefix(key, method+" ") && strings.HasSuffix(key, suffix) {
				total += count
			}
		}
		return total
	}
	if got := countPath(http.MethodPost, "/tool-output"); got != 2 {
		t.Fatalf("tool-output posts = %d (%v), want 2", got, byPath)
	}
	if got := countPath(http.MethodPost, "/local-operations"); got < 2 {
		t.Fatalf("local-operations posts = %d (%v), want at least 2", got, byPath)
	}
	if got := countPath(http.MethodGet, "/local-delegations"); got < 1 {
		t.Fatalf("local-delegations upgrades = %d (%v), want at least 1", got, byPath)
	}
	if got := countPath(http.MethodGet, "/api/v1/teams/"+fixture.TeamID); got < 1 {
		t.Fatalf("GetTeam calls = %d (%v), want at least 1", got, byPath)
	}
	receiptSeen := false
	for _, call := range calls {
		if sentinel := interopContainsAny(call.ToolTexts+call.OtherTexts, done.PrivateSentinels); sentinel != "" {
			t.Fatalf("private sentinel reached Teams provider for model %s", call.Model)
		}
		if sentinel := interopContainsAny(call.OtherTexts, done.ApprovedSentinels); sentinel != "" {
			t.Fatalf("approved-only sentinel in non-tool provider text for model %s", call.Model)
		}
		if call.Model == fixture.ProjectRootModel && strings.Contains(call.ToolTexts, orchestrator.LocalDelegationCompletedReceipt) {
			receiptSeen = true
		}
	}
	if !receiptSeen {
		t.Fatal("project root never received the content-free completed receipt")
	}
	for _, chatID := range targets.ids() {
		c, ok := mgr.Get(chatID)
		if !ok {
			continue
		}
		for _, event := range c.Replay(0) {
			payload, _ := json.Marshal(event.Payload)
			if sentinel := interopContainsAny(string(payload), done.PrivateSentinels); sentinel != "" {
				t.Fatalf("private sentinel in event %s of chat %s", event.Type, chatID)
			}
			if event.Type != orchestrator.EventAgentToolResult {
				if sentinel := interopContainsAny(string(payload), done.ApprovedSentinels); sentinel != "" {
					t.Fatalf("approved-only sentinel in event %s of chat %s", event.Type, chatID)
				}
			}
		}
	}
}
