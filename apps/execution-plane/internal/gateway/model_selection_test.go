package gateway

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/chat"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
	"github.com/go-chi/chi/v5"
)

type selectionResolver struct {
	gwFakeResolver
	mu              sync.Mutex
	available       bool
	modelErr        error
	resolveCalls    int
	availableCall   int
	modalityErr     error
	defaultTextOnly bool
}

func (r *selectionResolver) ResolveOrchestratorModel(ctx context.Context, requested string, definition orchestrator.AgentDefinition) (string, error) {
	r.mu.Lock()
	r.resolveCalls++
	r.mu.Unlock()
	if r.modelErr != nil {
		return "", r.modelErr
	}
	return r.gwFakeResolver.ResolveOrchestratorModel(ctx, requested, definition)
}

func (r *selectionResolver) ModelAvailable(_ context.Context, model string) (bool, error) {
	r.mu.Lock()
	r.availableCall++
	r.mu.Unlock()
	return r.available && model == "configured/model", r.modelErr
}

func (r *selectionResolver) ModelContextWindow(context.Context, string) (int, error) {
	return 128000, nil
}

func (r *selectionResolver) ModelInputModalities(_ context.Context, model string) ([]string, error) {
	if r.modalityErr != nil {
		return nil, r.modalityErr
	}
	if model == "vendor/exact" || r.defaultTextOnly {
		return []string{"text"}, nil
	}
	return []string{"text", "image"}, nil
}

func (r *selectionResolver) counts() (int, int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.resolveCalls, r.availableCall
}

type selectionProvider struct {
	mu    sync.Mutex
	calls []string
}

func (p *selectionProvider) Chat(_ context.Context, model string, _ []orchestrator.Message, _ []orchestrator.Tool) (orchestrator.ProviderResponse, error) {
	p.mu.Lock()
	p.calls = append(p.calls, model)
	p.mu.Unlock()
	return orchestrator.ProviderResponse{Model: model, Message: orchestrator.AssistantMessage{Role: "assistant", Content: "ok"}}, nil
}

func (p *selectionProvider) models() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.calls...)
}

type stubModelCatalog struct {
	mu      sync.Mutex
	calls   int
	err     error
	results map[string]error
}

func (c *stubModelCatalog) ValidateModelSelection(_ context.Context, model string) error {
	c.mu.Lock()
	c.calls++
	err := c.err
	results := c.results
	c.mu.Unlock()
	if err != nil {
		return err
	}
	if results != nil {
		if result, ok := results[model]; ok {
			return result
		}
		return orchestrator.ErrUnknownModel
	}
	return nil
}

func (c *stubModelCatalog) setResults(results map[string]error, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.results = results
	c.err = err
}

func (c *stubModelCatalog) callCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.calls
}

type countingAdmissionChecker struct {
	mu    sync.Mutex
	calls int
}

func (c *countingAdmissionChecker) AdmissionCheck(context.Context, string, string, string, string) error {
	c.mu.Lock()
	c.calls++
	c.mu.Unlock()
	return nil
}

func (c *countingAdmissionChecker) callCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.calls
}

func newSelectionAPI(t *testing.T, resolver *selectionResolver, catalog *stubModelCatalog) (*api, *chat.Manager, *selectionProvider, *countingAdmissionChecker) {
	t.Helper()
	team := gwTeam()
	team.Orchestrator.Model = "configured/model"
	resolver.team = team
	resolver.model = "configured/model"
	provider := &selectionProvider{}
	rt := orchestrator.NewRuntime(resolver, provider, subagent.Config{SubagentDepth: 1})
	checker := &countingAdmissionChecker{}
	manager := chat.NewManager(rt, resolver, chat.Config{Billing: checker})
	t.Cleanup(manager.Close)
	return &api{mgr: manager, authDB: gwTargetResolver{}, modelCatalog: catalog}, manager, provider, checker
}

func selectionRequest(a *api, body, idempotencyKey, keyID string) *httptest.ResponseRecorder {
	request := v3TestRequest(http.MethodPost, "/api/v1/atp/v3/chats/cht_1/messages", strings.NewReader(body))
	request = request.WithContext(auth.WithIdentity(context.Background(), auth.Identity{ProjectID: "prj_test", KeyID: keyID}))
	if idempotencyKey != "" {
		request.Header.Set("Idempotency-Key", idempotencyKey)
	}
	router := chi.NewRouter()
	router.Post("/api/v1/atp/v3/chats/{chat_id}/messages", a.messagesChat)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	return response
}

func waitForTerminalCount(t *testing.T, manager *chat.Manager, count int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if c, ok := manager.Get("cht_1"); ok {
			terminals := 0
			for _, event := range c.Replay(0) {
				switch event.Type {
				case orchestrator.EventTurnCompleted, orchestrator.EventTurnCancelled, orchestrator.EventTurnFailed:
					terminals++
				}
			}
			if terminals >= count {
				return
			}
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("no %d terminal events buffered", count)
}

func TestMessageModelValidationErrorsArePreAdmission(t *testing.T) {
	for _, tc := range []struct {
		name        string
		body        string
		results     map[string]error
		catalogErr  error
		nilCatalog  bool
		wantStatus  int
		wantCode    string
		wantCatalog int
	}{
		{name: "malformed json", body: `{"message":"go",`, wantStatus: 400, wantCode: "invalid_request"},
		{name: "trailing json", body: `{"message":"go"} {}`, wantStatus: 400, wantCode: "invalid_request"},
		{name: "malformed strict flag", body: `{"message":"go","strict_model":"yes"}`, wantStatus: 400, wantCode: "invalid_request"},
		{name: "null model", body: `{"message":"go","model":null}`, wantStatus: 422, wantCode: "invalid_model"},
		{name: "number model", body: `{"message":"go","model":7}`, wantStatus: 422, wantCode: "invalid_model"},
		{name: "object model", body: `{"message":"go","model":{"id":"x"}}`, wantStatus: 422, wantCode: "invalid_model"},
		{name: "empty model", body: `{"message":"go","model":""}`, wantStatus: 422, wantCode: "invalid_model"},
		{name: "padded model", body: `{"message":"go","model":" vendor/exact "}`, wantStatus: 422, wantCode: "invalid_model"},
		{name: "unknown model", body: `{"message":"go","model":"vendor/unknown"}`, results: map[string]error{"vendor/unknown": orchestrator.ErrUnknownModel}, wantStatus: 422, wantCode: "unknown_model", wantCatalog: 1},
		{name: "unavailable model", body: `{"message":"go","model":"vendor/unavailable"}`, results: map[string]error{"vendor/unavailable": orchestrator.ErrModelUnavailable}, wantStatus: 422, wantCode: "model_unavailable", wantCatalog: 1},
		{name: "incompatible model", body: `{"message":"go","model":"vendor/incompatible"}`, results: map[string]error{"vendor/incompatible": orchestrator.ErrModelIncompatible}, wantStatus: 422, wantCode: "model_incompatible", wantCatalog: 1},
		{name: "catalog outage", body: `{"message":"go","model":"vendor/exact"}`, catalogErr: orchestrator.ErrModelCatalogUnavailable, wantStatus: 503, wantCode: "model_catalog_unavailable", wantCatalog: 1},
		{name: "no catalog validator", body: `{"message":"go","model":"vendor/exact"}`, nilCatalog: true, wantStatus: 503, wantCode: "model_catalog_unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resolver := &selectionResolver{available: true}
			catalog := &stubModelCatalog{results: tc.results, err: tc.catalogErr}
			a, manager, provider, checker := newSelectionAPI(t, resolver, catalog)
			if tc.nilCatalog {
				a.modelCatalog = nil
			}
			response := selectionRequest(a, tc.body, "", "key_test")
			if response.Code != tc.wantStatus || !strings.Contains(response.Body.String(), `"code":"`+tc.wantCode+`"`) {
				t.Fatalf("response = %d %s", response.Code, response.Body.String())
			}
			if catalog.callCount() != tc.wantCatalog {
				t.Fatalf("catalog calls = %d, want %d", catalog.callCount(), tc.wantCatalog)
			}
			if len(provider.models()) != 0 || checker.callCount() != 0 {
				t.Fatalf("provider=%v billing=%d", provider.models(), checker.callCount())
			}
			if c, ok := manager.Get("cht_1"); ok && (c.TurnInProgress() || len(c.Replay(0)) != 0) {
				t.Fatal("rejected admission admitted a turn or appended events")
			}
		})
	}
}

func TestMessageAuthorizationPrecedesModelSelection(t *testing.T) {
	resolver := &selectionResolver{available: true}
	catalog := &stubModelCatalog{}
	a, _, provider, _ := newSelectionAPI(t, resolver, catalog)
	a.authDB = &mutableTargetResolver{available: false}
	response := selectionRequest(a, `{"message":"go","model":"vendor/exact"}`, "", "key_test")
	if response.Code != http.StatusNotFound || catalog.callCount() != 0 || len(provider.models()) != 0 {
		t.Fatalf("foreign target response = %d %s, catalog=%d provider=%v", response.Code, response.Body.String(), catalog.callCount(), provider.models())
	}
}

func TestMessageModelStrictInterplay(t *testing.T) {
	for _, tc := range []struct {
		name              string
		body              string
		available         bool
		modelErr          error
		wantStatus        int
		wantModel         string
		wantResolveCalls  int
		wantCatalogCalls  int
		wantStrictFailure bool
	}{
		{name: "strict omitted unavailable", body: `{"message":"go","strict_model":true}`, wantStatus: 422, wantStrictFailure: true},
		{name: "strict omitted catalog failure", body: `{"message":"go","strict_model":true}`, modelErr: errors.New("catalog offline"), wantStatus: 422, wantStrictFailure: true},
		{name: "strict omitted available", body: `{"message":"go","strict_model":true}`, available: true, wantStatus: 202, wantModel: "configured/model"},
		{name: "omitted default", body: `{"message":"go"}`, available: true, wantStatus: 202, wantModel: "configured/model", wantResolveCalls: 2},
		{name: "explicit false strict", body: `{"message":"go","model":"vendor/not-in-client-list","strict_model":false}`, wantStatus: 202, wantModel: "vendor/not-in-client-list", wantCatalogCalls: 1},
		{name: "explicit true strict without configured root", body: `{"message":"go","model":"vendor/not-in-client-list","strict_model":true}`, wantStatus: 202, wantModel: "vendor/not-in-client-list", wantCatalogCalls: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resolver := &selectionResolver{available: tc.available, modelErr: tc.modelErr}
			catalog := &stubModelCatalog{}
			a, manager, provider, _ := newSelectionAPI(t, resolver, catalog)
			response := selectionRequest(a, tc.body, "", "key_test")
			if response.Code != tc.wantStatus {
				t.Fatalf("response = %d %s", response.Code, response.Body.String())
			}
			if tc.wantStrictFailure && !strings.Contains(response.Body.String(), "strict_model_unavailable") {
				t.Fatalf("strict failure body = %s", response.Body.String())
			}
			if catalog.callCount() != tc.wantCatalogCalls {
				t.Fatalf("catalog calls = %d, want %d", catalog.callCount(), tc.wantCatalogCalls)
			}
			if tc.wantStatus == 202 {
				waitForTerminalCount(t, manager, 1)
			}
			resolveCalls, _ := resolver.counts()
			if resolveCalls != tc.wantResolveCalls {
				t.Fatalf("default resolver calls = %d, want %d", resolveCalls, tc.wantResolveCalls)
			}
			if tc.wantStatus == 202 {
				models := provider.models()
				if len(models) != 1 || models[0] != tc.wantModel {
					t.Fatalf("provider models = %v, want [%s]", models, tc.wantModel)
				}
			} else if len(provider.models()) != 0 {
				t.Fatalf("rejected strict turn called provider = %v", provider.models())
			}
		})
	}
}

func TestExplicitModelSelectionSkipsDefaultResolution(t *testing.T) {
	resolver := &selectionResolver{modelErr: errors.New("catalog offline")}
	catalog := &stubModelCatalog{}
	a, manager, provider, checker := newSelectionAPI(t, resolver, catalog)
	response := selectionRequest(a, `{"message":"go","model":"vendor/exact"}`, "", "key_test")
	if response.Code != http.StatusAccepted {
		t.Fatalf("response = %d %s", response.Code, response.Body.String())
	}
	waitForTerminalCount(t, manager, 1)
	resolveCalls, _ := resolver.counts()
	if resolveCalls != 0 || catalog.callCount() != 1 || checker.callCount() == 0 {
		t.Fatalf("default resolves=%d catalog=%d billing=%d", resolveCalls, catalog.callCount(), checker.callCount())
	}
	if models := provider.models(); len(models) != 1 || models[0] != "vendor/exact" {
		t.Fatalf("provider models = %v", models)
	}
}

func TestOmittedModelDefaultResolutionFailureIsPreAdmission(t *testing.T) {
	resolver := &selectionResolver{modelErr: errors.New("catalog offline")}
	catalog := &stubModelCatalog{}
	a, manager, provider, checker := newSelectionAPI(t, resolver, catalog)
	response := selectionRequest(a, `{"message":"go"}`, "", "key_test")
	if response.Code != http.StatusServiceUnavailable || !strings.Contains(response.Body.String(), `"code":"model_catalog_unavailable"`) {
		t.Fatalf("response = %d %s", response.Code, response.Body.String())
	}
	resolveCalls, _ := resolver.counts()
	if resolveCalls != 1 || catalog.callCount() != 0 || len(provider.models()) != 0 || checker.callCount() != 0 {
		t.Fatalf("default resolves=%d catalog=%d provider=%v billing=%d", resolveCalls, catalog.callCount(), provider.models(), checker.callCount())
	}
	if c, ok := manager.Get("cht_1"); ok && (c.TurnInProgress() || len(c.Replay(0)) != 0) {
		t.Fatal("failed default resolution admitted a turn or appended events")
	}
}

func TestExplicitModelAttachmentContextErrorIsPreserved(t *testing.T) {
	resolver := &selectionResolver{available: true}
	catalog := &stubModelCatalog{}
	a, manager, provider, _ := newSelectionAPI(t, resolver, catalog)
	a.messageInputs = attachmentPrepareFunc(func(_ context.Context, request attachments.Request) (attachments.Prepared, error) {
		model := ""
		if request.Model != nil {
			model = *request.Model
		}
		return attachments.Prepared{ProjectID: request.ProjectID, APIKeyID: request.APIKeyID, Model: model, TurnID: "cmpl_attachment", Message: request.Message, Input: strings.Repeat("x", 600000), Manifest: []attachments.Manifest{{ID: "file"}}, NativeTasks: request.NativeTasks}, nil
	})
	response := selectionRequest(a, `{"message":"read","model":"vendor/exact"}`, "stable", "key_test")
	if response.Code != http.StatusUnprocessableEntity || !strings.Contains(response.Body.String(), `"code":"attachment_context_limit_exceeded"`) {
		t.Fatalf("response = %d %s", response.Code, response.Body.String())
	}
	if len(provider.models()) != 0 {
		t.Fatalf("attachment context failure called provider = %v", provider.models())
	}
	if c, ok := manager.Get("cht_1"); ok && (c.TurnInProgress() || len(c.Replay(0)) != 0) {
		t.Fatal("attachment context failure admitted a turn or appended events")
	}
}

func TestNativeAttachmentModelAdmission(t *testing.T) {
	for _, tc := range []struct {
		name            string
		body            string
		modalityErr     error
		code            string
		status          int
		billing         int
		resolves        int
		defaultTextOnly bool
	}{
		{name: "explicit incompatible", body: `{"message":"read","model":"vendor/exact"}`, code: "model_incompatible", status: 422},
		{name: "explicit catalog unavailable", body: `{"message":"read","model":"vendor/exact"}`, modalityErr: errors.New("catalog offline"), code: "model_catalog_unavailable", status: 503},
		{name: "omitted legacy guard", body: `{"message":"read"}`, modalityErr: errors.New("catalog offline"), code: "attachment_context_limit_exceeded", status: 422, billing: 1, resolves: 2},
		{name: "omitted incompatible modality", body: `{"message":"read"}`, defaultTextOnly: true, code: "attachment_context_limit_exceeded", status: 422, billing: 1, resolves: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resolver := &selectionResolver{available: true, modalityErr: tc.modalityErr, defaultTextOnly: tc.defaultTextOnly}
			a, manager, provider, checker := newSelectionAPI(t, resolver, &stubModelCatalog{})
			a.messageInputs = attachmentPrepareFunc(func(_ context.Context, request attachments.Request) (attachments.Prepared, error) {
				model := ""
				if request.Model != nil {
					model = *request.Model
				}
				return attachments.Prepared{ProjectID: request.ProjectID, APIKeyID: request.APIKeyID, Model: model, TurnID: "cmpl_attachment", InputID: "input", Message: request.Message, Input: "read", Manifest: []attachments.Manifest{{ID: "image", Mode: "native", MIME: "image/png", Bytes: 10, Revision: 1}}, NativeTasks: request.NativeTasks}, nil
			})
			response := selectionRequest(a, tc.body, "stable", "key_test")
			if response.Code != tc.status || !strings.Contains(response.Body.String(), `"code":"`+tc.code+`"`) {
				t.Fatalf("response = %d %s", response.Code, response.Body.String())
			}
			calls, _ := resolver.counts()
			if calls != tc.resolves || checker.callCount() != tc.billing || len(provider.models()) != 0 {
				t.Fatalf("resolves=%d billing=%d provider=%v", calls, checker.callCount(), provider.models())
			}
			if c, ok := manager.Get("cht_1"); ok && (c.TurnInProgress() || len(c.Replay(0)) != 0) {
				t.Fatal("rejected attachment admitted a turn or appended events")
			}
		})
	}
}

func TestMessageModelTurnIsolation(t *testing.T) {
	resolver := &selectionResolver{available: true}
	catalog := &stubModelCatalog{}
	a, manager, provider, checker := newSelectionAPI(t, resolver, catalog)
	serve := func(body string, wantStatus int) {
		response := selectionRequest(a, body, "", "key_test")
		if response.Code != wantStatus {
			t.Fatalf("body=%s response=%d %s", body, response.Code, response.Body.String())
		}
	}
	serve(`{"message":"first"}`, http.StatusAccepted)
	waitForTerminalCount(t, manager, 1)
	serve(`{"message":"second","model":"vendor/b"}`, http.StatusAccepted)
	waitForTerminalCount(t, manager, 2)
	serve(`{"message":"third"}`, http.StatusAccepted)
	waitForTerminalCount(t, manager, 3)
	serve(`{"message":"fourth","model":"vendor/b"}`, http.StatusAccepted)
	waitForTerminalCount(t, manager, 4)
	serve(`{"message":"fifth","model":"vendor/c"}`, http.StatusAccepted)
	waitForTerminalCount(t, manager, 5)
	catalog.setResults(map[string]error{"vendor/rejected": orchestrator.ErrUnknownModel}, nil)
	billingBefore := checker.callCount()
	serve(`{"message":"rejected","model":"vendor/rejected"}`, http.StatusUnprocessableEntity)
	if checker.callCount() != billingBefore {
		t.Fatalf("rejected model reserved credit: before=%d after=%d", billingBefore, checker.callCount())
	}
	catalog.setResults(nil, nil)
	serve(`{"message":"sixth"}`, http.StatusAccepted)
	waitForTerminalCount(t, manager, 6)
	want := []string{"configured/model", "vendor/b", "configured/model", "vendor/b", "vendor/c", "configured/model"}
	models := provider.models()
	if len(models) != len(want) {
		t.Fatalf("provider models = %v, want %v", models, want)
	}
	for i := range want {
		if models[i] != want[i] {
			t.Fatalf("provider models = %v, want %v", models, want)
		}
	}
}

func TestPreparedModelIdempotencyAndColdReplay(t *testing.T) {
	resolver := &selectionResolver{modelErr: errors.New("catalog offline")}
	catalog := &stubModelCatalog{err: orchestrator.ErrModelCatalogUnavailable}
	a, manager, provider, checker := newSelectionAPI(t, resolver, catalog)
	preparedCalls := 0
	a.messageInputs = attachmentPrepareFunc(func(_ context.Context, request attachments.Request) (attachments.Prepared, error) {
		preparedCalls++
		if request.APIKeyID != "key_other" || request.Model == nil || *request.Model != "vendor/exact" {
			t.Fatalf("preparation request = %+v", request)
		}
		return attachments.Prepared{ProjectID: request.ProjectID, APIKeyID: "key_original", Model: "vendor/exact", StrictModel: request.StrictModel, NativeTasks: request.NativeTasks, InputID: "input", TurnID: "cmpl_prepared", Message: request.Message, Input: request.Message, Accepted: true}, nil
	})
	for i := 0; i < 2; i++ {
		response := selectionRequest(a, `{"message":"already admitted","model":"vendor/exact"}`, "stable", "key_other")
		if response.Code != http.StatusAccepted || !strings.Contains(response.Body.String(), "cmpl_prepared") {
			t.Fatalf("replay %d = %d %s", i, response.Code, response.Body.String())
		}
	}
	if catalog.callCount() != 0 || checker.callCount() != 0 || len(provider.models()) != 0 || preparedCalls != 2 {
		t.Fatalf("cold replay catalog=%d billing=%d provider=%v preparations=%d", catalog.callCount(), checker.callCount(), provider.models(), preparedCalls)
	}
	resolveCalls, _ := resolver.counts()
	if resolveCalls != 0 {
		t.Fatalf("cold replay resolved a default model %d times", resolveCalls)
	}
	c, ok := manager.Get("cht_1")
	if !ok || c.TurnInProgress() || len(c.Replay(0)) != 0 {
		t.Fatal("cold replay admitted a turn or appended events")
	}
	for _, tc := range []struct {
		body           string
		echoedModel    string
		wantPrepared   bool
		wantStatusCode int
	}{
		{body: `{"message":"go","model":"vendor/exact"}`, echoedModel: "", wantPrepared: true, wantStatusCode: http.StatusConflict},
		{body: `{"message":"go"}`, echoedModel: "vendor/exact", wantPrepared: true, wantStatusCode: http.StatusConflict},
	} {
		a.messageInputs = attachmentPrepareFunc(func(_ context.Context, request attachments.Request) (attachments.Prepared, error) {
			return attachments.Prepared{ProjectID: request.ProjectID, APIKeyID: "key_original", Model: tc.echoedModel, InputID: "input", TurnID: "cmpl_other", Message: request.Message, Input: request.Message, Accepted: true}, nil
		})
		response := selectionRequest(a, tc.body, "stable", "key_other")
		if response.Code != tc.wantStatusCode || !strings.Contains(response.Body.String(), "idempotency_conflict") {
			t.Fatalf("mismatch response = %d %s", response.Code, response.Body.String())
		}
		if catalog.callCount() != 0 || len(provider.models()) != 0 {
			t.Fatal("model policy mismatch performed fresh selection or paid work")
		}
	}
}

func TestModelSelectionErrorFallbackIsSanitized(t *testing.T) {
	response := httptest.NewRecorder()
	writeModelSelectionError(response, errors.New("sensitive provider detail"))
	if response.Code != http.StatusInternalServerError || strings.Contains(response.Body.String(), "sensitive") {
		t.Fatalf("fallback response = %d %s", response.Code, response.Body.String())
	}
}

func TestTerminalPreparedReplaySkipsCatalogAndPaidWork(t *testing.T) {
	resolver := &selectionResolver{available: true}
	catalog := &stubModelCatalog{}
	a, manager, provider, checker := newSelectionAPI(t, resolver, catalog)
	accepted := false
	a.messageInputs = attachmentPrepareFunc(func(_ context.Context, request attachments.Request) (attachments.Prepared, error) {
		model := ""
		if request.Model != nil {
			model = *request.Model
		}
		return attachments.Prepared{ProjectID: request.ProjectID, APIKeyID: request.APIKeyID, Model: model, TurnID: "cmpl_terminal", Message: request.Message, Input: request.Message, Accepted: accepted}, nil
	})
	body := `{"message":"terminal","model":"vendor/exact"}`
	if response := selectionRequest(a, body, "stable", "key_test"); response.Code != http.StatusAccepted {
		t.Fatalf("first response = %d %s", response.Code, response.Body.String())
	}
	waitForTerminalCount(t, manager, 1)
	c, ok := manager.Get("cht_1")
	if !ok {
		t.Fatal("chat not resident")
	}
	eventsBefore := len(c.Replay(0))
	providerBefore := len(provider.models())
	billingBefore := checker.callCount()
	accepted = true
	catalog.setResults(nil, orchestrator.ErrModelCatalogUnavailable)
	replay := selectionRequest(a, body, "stable", "key_test")
	if replay.Code != http.StatusAccepted || !strings.Contains(replay.Body.String(), "cmpl_terminal") {
		t.Fatalf("terminal replay = %d %s", replay.Code, replay.Body.String())
	}
	if catalog.callCount() != 1 || len(provider.models()) != providerBefore || checker.callCount() != billingBefore || len(c.Replay(0)) != eventsBefore {
		t.Fatalf("terminal replay catalog=%d provider=%d->%d billing=%d->%d events=%d->%d", catalog.callCount(), providerBefore, len(provider.models()), billingBefore, checker.callCount(), eventsBefore, len(c.Replay(0)))
	}
}
