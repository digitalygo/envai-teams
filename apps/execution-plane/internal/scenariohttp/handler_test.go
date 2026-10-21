package scenariohttp

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/scenario"
)

const testToken = "synthetic-controller-token-for-unit-tests"
const testManifest = `{"version":1,"turns":[{"message":"hello","lanes":[{"id":"parent","purpose":"orchestrator","steps":[{"chunks":["hello"],"wait_for":"continue"}]}]}]}`
const registration = `{"run_id":"run-1","project_id":"prj_test","api_key_id":"key_test","workspace_id":"workspace-1","chat_id":"chat-1","scenario":` + testManifest + `}`

func request(handler http.Handler, method, path, body, contentType string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+testToken)
	r.Header.Set("Content-Type", contentType)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	return w
}

func newHandler(t *testing.T, active func(string) bool) http.Handler {
	t.Helper()
	handler, err := New(scenario.NewEngine(), testToken, active)
	if err != nil {
		t.Fatal(err)
	}
	return handler
}

func TestControllerAuthenticationAndBrowserIsolation(t *testing.T) {
	t.Parallel()
	for _, token := range []string{"", "short", " " + testToken, testToken + "\n"} {
		if _, err := New(scenario.NewEngine(), token, nil); err == nil {
			t.Fatalf("accepted token %q", token)
		}
	}
	if _, err := New(nil, testToken, nil); err == nil {
		t.Fatal("accepted nil engine")
	}
	handler := newHandler(t, nil)
	for _, auth := range []string{"", "Bearer invalid", "Basic " + testToken, "Bearer " + testToken + "extra"} {
		r := httptest.NewRequest(http.MethodGet, "/runs/run-1", nil)
		r.Header.Set("Authorization", auth)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != http.StatusUnauthorized || w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), testToken) {
			t.Fatalf("auth response = %d %s", w.Code, w.Body.String())
		}
	}
	r := httptest.NewRequest(http.MethodGet, "/runs/run-1", nil)
	r.Header.Set("Authorization", "Bearer "+testToken)
	r.Header.Set("Origin", "https://untrusted.invalid")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	if w.Code != http.StatusForbidden || w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("origin response = %d", w.Code)
	}
}

func TestControllerRunLifecycle(t *testing.T) {
	t.Parallel()
	handler := newHandler(t, nil)
	for _, test := range []struct {
		method, path, body string
		status             int
	}{
		{http.MethodPost, "/runs", registration, 201},
		{http.MethodGet, "/runs/run-1", "", 200},
		{http.MethodPost, "/runs", registration, 409},
		{http.MethodPost, "/runs/run-1/barriers/continue/release", "", 204},
		{http.MethodPost, "/runs/run-1/barriers/continue/release", "", 204},
		{http.MethodPost, "/runs/run-1/barriers/unknown/release", "", 404},
		{http.MethodDelete, "/runs/run-1", "", 204},
		{http.MethodGet, "/runs/run-1", "", 404},
		{http.MethodDelete, "/runs/run-1", "", 404},
	} {
		response := request(handler, test.method, test.path, test.body, "application/json")
		if response.Code != test.status {
			t.Fatalf("%s %s = %d %s", test.method, test.path, response.Code, response.Body.String())
		}
	}
}

func TestControllerAcceptsRawJSONAndYAML(t *testing.T) {
	t.Parallel()
	for _, test := range []struct{ media, manifest string }{
		{"application/json; charset=utf-8", testManifest},
		{"application/yaml", "version: 1\nturns:\n  - message: hello\n    lanes:\n      - id: parent\n        purpose: orchestrator\n        steps:\n          - chunks: [hello]\n"},
	} {
		handler := newHandler(t, nil)
		response := request(handler, http.MethodPut, "/runs/raw?project_id=prj_test&api_key_id=key_test&workspace_id=workspace-1&chat_id=chat-1", test.manifest, test.media)
		if response.Code != http.StatusCreated || !strings.Contains(response.Body.String(), `"run_id":"raw"`) {
			t.Fatalf("raw %s = %d %s", test.media, response.Code, response.Body.String())
		}
	}
}

func TestControllerRejectsMalformedRegistrations(t *testing.T) {
	t.Parallel()
	for _, body := range []string{
		`[]`, `null`, `{`, `{"run_id":`, `{"run_id":"a",`, `{"run_id":true}`, `{"unknown":1}`,
		`{"run_id":"a","run_id":"b"}`, `{"scenario":null}`, `{"scenario":` + testManifest + `} true`,
		strings.Replace(registration, `"run-1"`, `"bad/path"`, 1),
		strings.Replace(registration, `"prj_test"`, `null`, 1),
		strings.Replace(registration, `"version":1`, `"version":1,"version":1`, 1),
		strings.Replace(registration, `"chunks"`, `"unknown"`, 1),
	} {
		t.Run(body[:min(len(body), 40)], func(t *testing.T) {
			response := request(newHandler(t, nil), http.MethodPost, "/runs", body, "application/json")
			if response.Code != http.StatusBadRequest {
				t.Fatalf("%s = %d %s", body, response.Code, response.Body.String())
			}
		})
	}
	for _, method := range []string{http.MethodPost, http.MethodPut} {
		path := "/runs"
		if method == http.MethodPut {
			path = "/runs/large"
		}
		response := request(newHandler(t, nil), method, path, strings.Repeat(" ", scenario.MaxManifestBytes+4097), "application/json")
		if response.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("large body = %d", response.Code)
		}
		for _, media := range []string{"", "text/plain", "bad/media; invalid"} {
			response = request(newHandler(t, nil), method, path, registration, media)
			if response.Code != http.StatusUnsupportedMediaType {
				t.Fatalf("media %q = %d", media, response.Code)
			}
		}
	}
	for _, path := range []string{"/runs/raw?project_id=a&project_id=b", "/runs/raw?unexpected=a", "/runs/raw?api_key_id=a"} {
		response := request(newHandler(t, nil), http.MethodPut, path, testManifest, "application/json")
		if response.Code != http.StatusBadRequest {
			t.Fatalf("query = %d %s", response.Code, response.Body.String())
		}
	}
	response := request(newHandler(t, nil), http.MethodPut, "/runs/raw", "bad: true", "application/yaml")
	if response.Code != http.StatusBadRequest {
		t.Fatalf("invalid manifest = %d", response.Code)
	}
}

func TestControllerProtectsActiveChatBinding(t *testing.T) {
	t.Parallel()
	active := true
	handler := newHandler(t, func(chatID string) bool { return active && chatID == "chat-1" })
	if got := request(handler, http.MethodPost, "/runs", registration, "application/json"); got.Code != 409 {
		t.Fatalf("active register = %d", got.Code)
	}
	active = false
	if got := request(handler, http.MethodPost, "/runs", registration, "application/json"); got.Code != 201 {
		t.Fatalf("register = %d", got.Code)
	}
	active = true
	if got := request(handler, http.MethodDelete, "/runs/run-1", "", "application/json"); got.Code != 409 {
		t.Fatalf("active delete = %d", got.Code)
	}
}

type failedEngine struct{ err error }

func (e failedEngine) Register(scenario.Binding) (scenario.Report, error) {
	return scenario.Report{}, e.err
}
func (e failedEngine) Get(string) (scenario.Report, error) {
	return scenario.Report{RunID: "run-1"}, nil
}
func (e failedEngine) Delete(string) error          { return e.err }
func (e failedEngine) Release(string, string) error { return e.err }

func TestControllerMapsEngineFailures(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		err    error
		status int
	}{
		{scenario.ErrLimit, 429}, {scenario.ErrConflict, 409}, {scenario.ErrNotFound, 404}, {scenario.ErrInvalid, 400}, {errors.New("private failure"), 500},
	} {
		handler, err := New(failedEngine{test.err}, testToken, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, call := range []struct{ method, path, body string }{
			{http.MethodPost, "/runs", registration}, {http.MethodDelete, "/runs/run-1", ""}, {http.MethodPost, "/runs/run-1/barriers/continue/release", ""},
		} {
			response := request(handler, call.method, call.path, call.body, "application/json")
			if response.Code != test.status || strings.Contains(response.Body.String(), "private failure") {
				t.Fatalf("error response = %d %s", response.Code, response.Body.String())
			}
		}
	}
}

type failedReader struct{}

func (failedReader) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }

func TestControllerReadFailureIsBounded(t *testing.T) {
	t.Parallel()
	r := httptest.NewRequest(http.MethodPost, "/runs", failedReader{})
	r.Header.Set("Authorization", "Bearer "+testToken)
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	newHandler(t, nil).ServeHTTP(w, r)
	if w.Code != 500 {
		t.Fatalf("read failure = %d", w.Code)
	}
}
