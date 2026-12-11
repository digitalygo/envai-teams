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
)

type choiceFixture struct{ *classificationFixture }

func (f *choiceFixture) Decide(ctx context.Context, r decisions.Request) (decisions.Response, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	f.scope, _ = usage.FromContext(ctx)
	f.request = r
	probabilities := map[string]float64{}
	criteria := r.Questions["choice"].Criteria.(map[string]string)
	for label := range criteria {
		probabilities[label] = 1 / float64(len(criteria))
	}
	response := decisions.Response{Model: decisions.Model, InvocationID: "ainv_choice", Answers: map[string]decisions.Answer{"choice": {Type: "choice", Choice: f.choice, Probabilities: probabilities}}}
	if f.invalid {
		response.Model = ""
	}
	return response, f.providerErr
}
func choiceAPI(f *choiceFixture) *api {
	return &api{authDB: classificationTarget{}, classifier: &phaseClassifier{db: f, provider: f, reporter: f}}
}
func serveChoice(a *api, body, user string) *httptest.ResponseRecorder {
	router := chi.NewRouter()
	router.Post("/api/v1/atp/v3/chats/{chat_id}/classify-choice", a.classifyChoice)
	request := v3TestRequest("POST", "/api/v1/atp/v3/chats/cht_1/classify-choice", strings.NewReader(body))
	if user != "" {
		request = request.WithContext(auth.WithIdentity(request.Context(), auth.Identity{ProjectID: user, KeyID: "key_1"}))
	}
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	return response
}

const choiceBody = `{"request_id":"request_1","context":{"output":"full evidence\nquoted \"value\""},"question":"Which route fits?","choices":[{"label":"review","description":"Needs review"},{"label":"ready","description":"Ready to publish"}]}`

func TestChoiceClassificationClosedLabelsAndDurableDeduplication(t *testing.T) {
	for _, choice := range []string{"review", "ready"} {
		f := &choiceFixture{classificationFixture: &classificationFixture{claims: map[string]bool{}, choice: choice}}
		response := serveChoice(choiceAPI(f), choiceBody, "prj_1")
		if response.Code != 200 {
			t.Fatal(response.Code, response.Body.String())
		}
		var result map[string]string
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if result["choice"] != choice || result["model"] != decisions.Model || result["invocation_id"] != "ainv_choice" {
			t.Fatal(result)
		}
		if len(f.scope.OriginID) != 40 || f.scope.Purpose != "finite_choice_classification" || f.scope.ChatID != "cht_1" || f.scope.ProjectID != "prj_1" || f.scope.WorkspaceID != "wsp_1" {
			t.Fatal(f.scope)
		}
		if string(f.request.State.(json.RawMessage)) != `{"output":"full evidence\nquoted \"value\""}` {
			t.Fatal(f.request.State)
		}
		criteria := f.request.Questions["choice"].Criteria.(map[string]string)
		if len(criteria) != 2 || criteria["review"] != "Needs review" || f.request.Validate() != nil {
			t.Fatal(f.request)
		}
		if retry := serveChoice(choiceAPI(f), choiceBody, "prj_1"); retry.Code != 409 || f.calls != 1 {
			t.Fatal(retry.Code, f.calls)
		}
	}
}

func TestChoiceClassificationValidationBeforeAdmission(t *testing.T) {
	base := choiceClassificationRequest{RequestID: "request", Context: json.RawMessage(`{}`), Question: "Choose", Choices: []classificationChoice{{Label: "A", Description: "one"}, {Label: "B", Description: "two"}}}
	cases := []struct {
		name   string
		mutate func(*choiceClassificationRequest)
	}{
		{"missing request", func(r *choiceClassificationRequest) { r.RequestID = " " }},
		{"long request", func(r *choiceClassificationRequest) { r.RequestID = strings.Repeat("a", 129) }},
		{"null context", func(r *choiceClassificationRequest) { r.Context = json.RawMessage(`null`) }},
		{"missing question", func(r *choiceClassificationRequest) { r.Question = " " }},
		{"long question", func(r *choiceClassificationRequest) { r.Question = strings.Repeat("x", 8193) }},
		{"one choice", func(r *choiceClassificationRequest) { r.Choices = r.Choices[:1] }},
		{"many choices", func(r *choiceClassificationRequest) { r.Choices = make([]classificationChoice, 33) }},
		{"duplicate labels", func(r *choiceClassificationRequest) { r.Choices[1].Label = "A" }},
		{"empty label", func(r *choiceClassificationRequest) { r.Choices[0].Label = "" }},
		{"spaced label", func(r *choiceClassificationRequest) { r.Choices[0].Label = " A" }},
		{"control label", func(r *choiceClassificationRequest) { r.Choices[0].Label = "A\nB" }},
		{"long label", func(r *choiceClassificationRequest) { r.Choices[0].Label = strings.Repeat("a", 129) }},
		{"empty description", func(r *choiceClassificationRequest) { r.Choices[0].Description = " " }},
		{"long description", func(r *choiceClassificationRequest) { r.Choices[0].Description = strings.Repeat("x", 4097) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := base
			r.Choices = append([]classificationChoice(nil), base.Choices...)
			tc.mutate(&r)
			body, _ := json.Marshal(r)
			f := &choiceFixture{classificationFixture: &classificationFixture{claims: map[string]bool{}}}
			response := serveChoice(choiceAPI(f), string(body), "prj_1")
			if response.Code != 422 || f.calls != 0 || len(f.claims) != 0 {
				t.Fatal(response.Code, response.Body.String(), f.calls)
			}
		})
	}
	for _, tc := range []struct {
		body, user string
		status     int
	}{{choiceBody, "", 401}, {choiceBody, "foreign", 404}, {"{", "prj_1", 422}, {choiceBody + "{}", "prj_1", 422}, {strings.Replace(choiceBody, `"question"`, `"tool"`, 1), "prj_1", 422}, {strings.Replace(choiceBody, "full evidence", strings.Repeat("x", 1<<20), 1), "prj_1", 413}} {
		f := &choiceFixture{classificationFixture: &classificationFixture{claims: map[string]bool{}}}
		response := serveChoice(choiceAPI(f), tc.body, tc.user)
		if response.Code != tc.status || f.calls != 0 {
			t.Fatal(response.Code, response.Body.String(), f.calls)
		}
	}
	if response := serveChoice(&api{authDB: classificationTarget{}}, choiceBody, "prj_1"); response.Code != 503 {
		t.Fatal(response.Code)
	}
}

func TestChoiceClassificationFailureNeverInventsOrReplays(t *testing.T) {
	for _, tc := range []struct {
		name    string
		fixture *classificationFixture
		status  int
		code    string
	}{
		{"unknown label", &classificationFixture{choice: "invented"}, 502, "classification_invalid_response"},
		{"invalid model", &classificationFixture{choice: "ready", invalid: true}, 502, "classification_invalid_response"},
		{"unknown outcome", &classificationFixture{providerErr: decisions.ErrOutcomeUnknown}, 502, "classification_outcome_unknown"},
		{"provider error", &classificationFixture{providerErr: errors.New("private error")}, 502, "classification_failed"},
		{"accounting pending", &classificationFixture{choice: "ready", closeErr: errors.New("db")}, 503, "classification_outcome_unknown"},
		{"admission", &classificationFixture{admissionErr: errors.New("db")}, 503, "classification_admission_failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &choiceFixture{classificationFixture: tc.fixture}
			f.claims = map[string]bool{}
			response := serveChoice(choiceAPI(f), choiceBody, "prj_1")
			if response.Code != tc.status || !strings.Contains(response.Body.String(), tc.code) || strings.Contains(response.Body.String(), "private error") {
				t.Fatal(response.Code, response.Body.String())
			}
			if tc.name != "admission" {
				if retry := serveChoice(choiceAPI(f), choiceBody, "prj_1"); retry.Code != 409 || f.calls != 1 {
					t.Fatal(retry.Code, f.calls)
				}
			}
		})
	}
}

func TestChoiceClassificationConcurrentAndBinaryNamespaces(t *testing.T) {
	f := &choiceFixture{classificationFixture: &classificationFixture{claims: map[string]bool{}, choice: "ready"}}
	var wg sync.WaitGroup
	for range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			response := serveChoice(choiceAPI(f), choiceBody, "prj_1")
			if response.Code != 200 && response.Code != 409 {
				t.Error(response.Code)
			}
		}()
	}
	wg.Wait()
	if f.calls != 1 {
		t.Fatal(f.calls)
	}
	f.choice = "NOT BLOCKED"
	response := serveClassification(classificationAPI(f.classificationFixture), classificationBody, "prj_1")
	if response.Code != 200 || len(f.claims) != 2 || f.calls != 2 {
		t.Fatal(response.Code, response.Body.String(), f.calls, len(f.claims))
	}
}

func TestChoiceClassificationRealAdapterHasNoToolsOrFallbacksAndAccountsOnce(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var wire map[string]json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&wire); err != nil {
			t.Error(err)
		}
		if _, exists := wire["tools"]; exists {
			t.Error("classifier received tools")
		}
		if !strings.Contains(string(wire["provider"]), `"allow_fallbacks":false`) {
			t.Error("fallback enabled")
		}
		if !strings.Contains(string(wire["questions"]), `"ready":"Ready to publish"`) {
			t.Error(string(wire["questions"]))
		}
		_, _ = w.Write([]byte(`{"id":"provider","model":"openai/gpt-6-luna-decisions","answers":{"choice":{"type":"choice","choice":"ready","probabilities":{"review":0.1,"ready":0.9}}},"usage":{"cost":"0.003","input_tokens":30,"output_tokens":1}}`))
	}))
	defer server.Close()
	f := &choiceFixture{classificationFixture: &classificationFixture{claims: map[string]bool{}}}
	recorder := &classificationRecorder{}
	a := choiceAPI(f)
	a.classifier.provider = decisions.NewClient("fixture", server.URL, "fixture", decisions.Model, recorder)
	response := serveChoice(a, choiceBody, "prj_1")
	if response.Code != 200 {
		t.Fatal(response.Code, response.Body.String())
	}
	if len(recorder.intents) != 1 || len(recorder.observations) != 1 || recorder.intents[0].Scope.Purpose != "finite_choice_classification" || *recorder.observations[0].Cost != "0.003000000000" {
		t.Fatal(recorder)
	}
	if retry := serveChoice(a, choiceBody, "prj_1"); retry.Code != 409 || calls != 1 {
		t.Fatal(retry.Code, calls)
	}
}
