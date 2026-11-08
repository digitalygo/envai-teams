package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/decisions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type classificationFixture struct {
	mu           sync.Mutex
	claims       map[string]bool
	calls        int
	choice       string
	providerErr  error
	admissionErr error
	closeErr     error
	invalid      bool
	scope        usage.Scope
	request      decisions.Request
}

func (f *classificationFixture) Exec(_ context.Context, _ string, args ...any) (pgconn.CommandTag, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.admissionErr != nil {
		return pgconn.CommandTag{}, f.admissionErr
	}
	key := args[4].(string)
	if len(key) > 40 {
		return pgconn.CommandTag{}, &pgconn.PgError{Code: "22001", Message: "origin_id exceeds varchar(40)"}
	}
	if f.claims[key] {
		return pgconn.NewCommandTag("INSERT 0 0"), nil
	}
	f.claims[key] = true
	return pgconn.NewCommandTag("INSERT 0 1"), nil
}
func (f *classificationFixture) Decide(ctx context.Context, r decisions.Request) (decisions.Response, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	f.scope, _ = usage.FromContext(ctx)
	f.request = r
	result := decisions.Response{Model: decisions.Model, InvocationID: "ainv_test", Answers: map[string]decisions.Answer{"blocked": {Type: "choice", Choice: f.choice, Probabilities: map[string]float64{"BLOCKED": 0.5, "NOT BLOCKED": 0.5}}}}
	if f.invalid {
		result.Model = ""
	}
	return result, f.providerErr
}
func (f *classificationFixture) CloseScope(context.Context, usage.Scope) error { return f.closeErr }
func (f *classificationFixture) Summary(context.Context, usage.Scope) (usage.Summary, error) {
	return usage.Summary{}, nil
}

type classificationTarget struct{ fail bool }

func (f classificationTarget) ResolveChatTarget(_ context.Context, chatID, userID string) (auth.ChatTarget, error) {
	if f.fail || userID != "prj_1" || chatID != "cht_1" {
		return auth.ChatTarget{}, errors.New("not found")
	}
	return auth.ChatTarget{WorkspaceID: "wsp_1"}, nil
}

func classificationAPI(f *classificationFixture) *api {
	return &api{authDB: classificationTarget{}, classifier: &phaseClassifier{provider: f, db: f, reporter: f}}
}
func serveClassification(a *api, body, user string) *httptest.ResponseRecorder {
	return serveClassificationContext(a, body, auth.WithIdentity(context.Background(), auth.Identity{ProjectID: user, KeyID: "key_1"}), user != "")
}
func serveClassificationContext(a *api, body string, ctx context.Context, authenticated bool) *httptest.ResponseRecorder {
	r := chi.NewRouter()
	r.Post("/api/v1/atp/v3/chats/{chat_id}/classify-phase", a.classifyPhase)
	req := v3TestRequest(http.MethodPost, "/api/v1/atp/v3/chats/cht_1/classify-phase", strings.NewReader(body))
	if authenticated {
		req = req.WithContext(ctx)
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

const classificationBody = `{"request_id":"request_1","task_context":{"original":"Review PR"},"phase_id":"review","attempt":1,"final_output":"Found a bug.\nFull output, no truncation."}`

func TestPhaseClassification(t *testing.T) {
	for _, choice := range []string{"BLOCKED", "NOT BLOCKED"} {
		t.Run(choice, func(t *testing.T) {
			f := &classificationFixture{claims: map[string]bool{}, choice: choice}
			a := classificationAPI(f)
			rec := serveClassification(a, classificationBody, "prj_1")
			if rec.Code != 200 {
				t.Fatalf("%d %s", rec.Code, rec.Body.String())
			}
			var result map[string]string
			if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			if result["decision"] != choice || result["model"] != decisions.Model || result["invocation_id"] != "ainv_test" {
				t.Fatal(result)
			}
			if f.scope.ProjectID != "prj_1" || f.scope.WorkspaceID != "wsp_1" || f.scope.ChatID != "cht_1" || f.scope.OriginType != "classification" || f.scope.Purpose != "phase_classification" {
				t.Fatal(f.scope)
			}
			input := f.request.State.(phaseClassificationRequest)
			if input.FinalOutput != "Found a bug.\nFull output, no truncation." {
				t.Fatal(input)
			}
			restarted := classificationAPI(f)
			again := serveClassification(restarted, classificationBody, "prj_1")
			if again.Code != 409 || f.calls != 1 {
				t.Fatalf("repeat status %d calls %d", again.Code, f.calls)
			}
		})
	}
}
func TestPhaseClassificationValidation(t *testing.T) {
	cases := []struct {
		name, body, user string
		status           int
	}{
		{"unauthenticated", classificationBody, "", 401},
		{"foreign", classificationBody, "prj_other", 404},
		{"invalid json", "{", "prj_1", 422},
		{"unknown field", strings.TrimSuffix(classificationBody, "}") + `,"model":"arbitrary"}`, "prj_1", 422},
		{"trailing json", classificationBody + `{}`, "prj_1", 422},
		{"missing request", strings.Replace(classificationBody, `"request_1"`, `""`, 1), "prj_1", 422},
		{"missing phase", strings.Replace(classificationBody, `"phase_id":"review"`, `"phase_id":""`, 1), "prj_1", 422},
		{"missing context", strings.Replace(classificationBody, `{"original":"Review PR"}`, `null`, 1), "prj_1", 422},
		{"invalid attempt", strings.Replace(classificationBody, `"attempt":1`, `"attempt":0`, 1), "prj_1", 422},
		{"too large", strings.Replace(classificationBody, "Review PR", strings.Repeat("x", 1<<20), 1), "prj_1", 413},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := &classificationFixture{claims: map[string]bool{}}
			rec := serveClassification(classificationAPI(f), tc.body, tc.user)
			if rec.Code != tc.status || f.calls != 0 {
				t.Fatalf("status %d calls %d body %s", rec.Code, f.calls, rec.Body.String())
			}
		})
	}
	a := &api{authDB: classificationTarget{}}
	if got := serveClassification(a, classificationBody, "prj_1"); got.Code != 503 {
		t.Fatal(got.Code)
	}
}
func TestPhaseClassificationFailures(t *testing.T) {
	cases := []struct {
		name    string
		fixture classificationFixture
		status  int
		code    string
	}{
		{"admission", classificationFixture{admissionErr: errors.New("db")}, 503, "classification_admission_failed"},
		{"provider", classificationFixture{providerErr: errors.New("provider")}, 502, "classification_failed"},
		{"unknown", classificationFixture{providerErr: decisions.ErrOutcomeUnknown}, 502, "classification_outcome_unknown"},
		{"pending", classificationFixture{providerErr: usage.ErrPending}, 502, "classification_outcome_unknown"},
		{"close", classificationFixture{closeErr: errors.New("db")}, 503, "classification_outcome_unknown"},
		{"invalid", classificationFixture{invalid: true}, 502, "classification_invalid_response"},
	}
	for i := range cases {
		tc := &cases[i]
		t.Run(tc.name, func(t *testing.T) {
			f := &tc.fixture
			f.claims = map[string]bool{}
			f.choice = "NOT BLOCKED"
			a := classificationAPI(f)
			rec := serveClassification(a, classificationBody, "prj_1")
			if rec.Code != tc.status || !strings.Contains(rec.Body.String(), tc.code) {
				t.Fatalf("%d %s", rec.Code, rec.Body.String())
			}
			if tc.name != "admission" {
				again := serveClassification(a, classificationBody, "prj_1")
				if again.Code != 409 || f.calls != 1 {
					t.Fatalf("retry %d calls %d", again.Code, f.calls)
				}
			}
		})
	}
}
func TestPhaseClassificationConcurrentClaim(t *testing.T) {
	f := &classificationFixture{claims: map[string]bool{}, choice: "NOT BLOCKED"}
	a := classificationAPI(f)
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec := serveClassification(a, classificationBody, "prj_1")
			if rec.Code != 200 && rec.Code != 409 {
				t.Errorf("status %d", rec.Code)
			}
		}()
	}
	wg.Wait()
	if f.calls != 1 {
		t.Fatal(f.calls)
	}
}
func TestNewPhaseClassifier(t *testing.T) {
	t.Setenv("OPENROUTER_ACCOUNT_ID", "")
	t.Setenv("DECISIONS_MODEL", "")
	classifier := newPhaseClassifier(nil, nil, nil)
	client := classifier.provider.(*decisions.Client)
	if client.Model != decisions.Model || client.Account != "default" {
		t.Fatal(client.Model, client.Account)
	}
	t.Setenv("DECISIONS_MODEL", "custom/decisions")
	t.Setenv("OPENROUTER_ACCOUNT_ID", "account")
	client = newPhaseClassifier(nil, nil, nil).provider.(*decisions.Client)
	if client.Model != "custom/decisions" || client.Account != "account" {
		t.Fatal(client.Model, client.Account)
	}
}

type classificationRecorder struct {
	intents      []usage.Intent
	observations []usage.Observation
}

func (r *classificationRecorder) Begin(_ context.Context, intent usage.Intent) error {
	r.intents = append(r.intents, intent)
	return nil
}
func (r *classificationRecorder) Finish(_ context.Context, _ usage.Intent, observation usage.Observation) error {
	r.observations = append(r.observations, observation)
	return nil
}

func TestPhaseClassificationAdapterAccounting(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var wire map[string]json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&wire); err != nil {
			t.Error(err)
		}
		var provider struct {
			AllowFallbacks bool `json:"allow_fallbacks"`
		}
		if err := json.Unmarshal(wire["provider"], &provider); err != nil {
			t.Error(err)
		}
		if provider.AllowFallbacks {
			t.Error("provider fallbacks enabled")
		}
		_, _ = w.Write([]byte(`{"id":"provider_id","model":"openai/gpt-6-luna-decisions","answers":{"blocked":{"type":"choice","choice":"NOT BLOCKED","probabilities":{"BLOCKED":0.1,"NOT BLOCKED":0.9}}},"usage":{"cost":"0.002","input_tokens":20,"output_tokens":1}}`))
	}))
	defer server.Close()
	f := &classificationFixture{claims: map[string]bool{}}
	recorder := &classificationRecorder{}
	client := decisions.NewClient("fixture", server.URL, "fixture", decisions.Model, recorder)
	a := classificationAPI(f)
	a.classifier.provider = client
	rec := serveClassification(a, classificationBody, "prj_1")
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if len(recorder.intents) != 1 || len(recorder.observations) != 1 {
		t.Fatal(recorder)
	}
	intent := recorder.intents[0]
	observation := recorder.observations[0]
	if intent.Scope.OriginType != "classification" || intent.Scope.ChatID != "cht_1" || intent.Scope.ProjectID != "prj_1" || intent.Scope.WorkspaceID != "wsp_1" {
		t.Fatal(intent)
	}
	if observation.Status != "completed" || observation.Cost == nil || *observation.Cost != "0.002000000000" {
		t.Fatal(observation)
	}
	again := serveClassification(classificationAPI(f), classificationBody, "prj_1")
	if again.Code != 409 || calls != 1 {
		t.Fatalf("duplicate %d calls %d", again.Code, calls)
	}
}

func TestPhaseClassificationIdentityIsolation(t *testing.T) {
	fixture := &classificationFixture{claims: map[string]bool{}, choice: "NOT BLOCKED"}
	for _, requestID := range []string{"request_1", "request_2", strings.Repeat("x", 128)} {
		body := strings.Replace(classificationBody, "request_1", requestID, 1)
		response := serveClassification(classificationAPI(fixture), body, "prj_1")
		if response.Code != 200 || len(fixture.scope.OriginID) != 40 || !strings.HasPrefix(fixture.scope.OriginID, "cls_") {
			t.Fatal(response.Code, response.Body.String(), fixture.scope)
		}
		if again := serveClassification(classificationAPI(fixture), body, "prj_1"); again.Code != 409 {
			t.Fatal(again.Code)
		}
	}
	if len(fixture.claims) != 3 || fixture.calls != 3 {
		t.Fatal(fixture.claims, fixture.calls)
	}
}
