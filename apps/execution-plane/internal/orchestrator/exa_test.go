package orchestrator

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/digitalygo/envai-api/apps/execution-plane/internal/subagent"
)

// The exa tests point the client at an httptest server (exaBaseURL) with a
// test API key and are sequential: they mutate package-level state, so they
// must not run in parallel with each other. Other tests never touch the exa
// client, so the package parallel batch cannot race them.

// withExaServer starts an httptest server for the exa client, configures a
// test API key and restores the previous client configuration on cleanup.
func withExaServer(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	oldBase := exaBaseURL
	oldTimeout := exaRequestTimeout
	t.Setenv("EXA_API_KEY", "test-key")
	t.Setenv("EXA_API_TOKEN", "")
	srv := httptest.NewServer(handler)
	exaBaseURL = srv.URL
	exaRequestTimeout = 30 * time.Second
	t.Cleanup(func() {
		srv.Close()
		exaBaseURL = oldBase
		exaRequestTimeout = oldTimeout
	})
	return srv
}

// TestServerToolsGating covers the permission gating of the new server
// tools: exa_search (websearch), exa_contents (webfetch), calculator
// (calculator) and convert_units (unit_converter), in the stable tool order.
func TestServerToolsGating(t *testing.T) {
	t.Parallel()
	all := subagent.PermissionSet{
		"read": true, "websearch": true, "webfetch": true,
		"calculator": true, "unit_converter": true,
	}
	got := toolNames(buildSubagentTools(nil, nil, all, AgentDefinition{}, nil))
	want := "read, wiki_read, skill_read, exa_search, exa_contents, calculator, convert_units, register_artifact"
	if strings.Join(got, ", ") != want {
		t.Errorf("all-perm tools = [%s], want [%s]", strings.Join(got, ", "), want)
	}

	for _, tc := range []struct {
		perm string
		name string
	}{
		{"websearch", "exa_search"},
		{"webfetch", "exa_contents"},
		{"calculator", "calculator"},
		{"unit_converter", "convert_units"},
	} {
		tools := buildSubagentTools(nil, nil, subagent.PermissionSet{tc.perm: true}, AgentDefinition{}, nil)
		if len(tools) != 2 || tools[0].Name != tc.name || tools[1].Name != "register_artifact" {
			t.Errorf("single-perm tools for %q = %+v, want %q and register_artifact", tc.perm, tools, tc.name)
		}
		if tools[0].Kind != ToolKindServer {
			t.Errorf("tool %s kind = %q, want server", tc.name, tools[0].Kind)
		}
		if tools[0].Description == "" || tools[0].Parameters == nil {
			t.Errorf("tool %s has empty description or parameters", tc.name)
		}
	}

	// Absent keys do not unlock the tools.
	if tools := buildSubagentTools(nil, nil, subagent.PermissionSet{"read": true}, AgentDefinition{}, nil); len(tools) != 4 {
		t.Errorf("read-only tools = %+v, want the 3 read tools and register_artifact", tools)
	}
}

func toolNames(tools []Tool) []string {
	names := make([]string, len(tools))
	for i, tool := range tools {
		names[i] = tool.Name
	}
	return names
}

// searchPayload is the reference /search response used by the formatting
// tests (matches the extension reference output).
var searchPayload = map[string]any{
	"results": []any{
		map[string]any{
			"title": "  Example  Corp  ", "url": "https://example.com/page",
			"publishedDate": "2024-01-15", "author": "A.  Author", "score": 0.87654,
			"highlights": []any{"  First   highlight  ", "  Second highlight  "},
			"text":       "Full   page text   here.", "summary": "A   short   summary",
		},
		map[string]any{
			"title": "Untitled-ish", "url": "https://two.example", "score": 0.5,
		},
		map[string]any{"title": "No url"},
	},
	"requestId":   "req-123",
	"costDollars": 0.0032,
}

func TestExaSearchRequestAndFormatting(t *testing.T) {
	type captured struct {
		method string
		path   string
		key    string
		body   map[string]any
	}
	var got captured
	withExaServer(t, func(w http.ResponseWriter, r *http.Request) {
		got.method = r.Method
		got.path = r.URL.Path
		got.key = r.Header.Get("x-api-key")
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode request body: %v", err)
		}
		got.body = body
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(searchPayload)
	})

	content, err := executeExaSearch(context.Background(), map[string]any{
		"query":        "  golang  web  ",
		"userLocation": "us",
		"text":         true,
		"summary":      true,
	})
	if err != nil {
		t.Fatalf("exa_search error = %v", err)
	}

	if got.method != http.MethodPost || got.path != "/search" {
		t.Errorf("request = %s %s, want POST /search", got.method, got.path)
	}
	if got.key != "test-key" {
		t.Errorf("x-api-key header = %q, want test-key", got.key)
	}
	if got.body["query"] != "golang  web" {
		t.Errorf("body query = %v, want the trimmed query", got.body["query"])
	}
	if got.body["numResults"] != float64(10) {
		t.Errorf("body numResults = %v, want 10", got.body["numResults"])
	}
	if got.body["type"] != "auto" {
		t.Errorf("body type = %v, want auto", got.body["type"])
	}
	if got.body["userLocation"] != "US" {
		t.Errorf("body userLocation = %v, want US", got.body["userLocation"])
	}
	contents, _ := got.body["contents"].(map[string]any)
	if contents["text"] != true || contents["highlights"] != true || contents["summary"] != true {
		t.Errorf("body contents = %v, want text/highlights/summary true", got.body["contents"])
	}

	want := `# Exa search: golang  web

1. Example Corp
URL: https://example.com/page
Date: 2024-01-15
Author: A. Author
Score: 0.877
First highlight
Second highlight
Full page text here.
Summary: A short summary

2. Untitled-ish
URL: https://two.example
Score: 0.500

3. No url

Request ID: req-123 | Cost: $0.0032`
	if content != want {
		t.Errorf("exa_search output =\n%q\nwant:\n%q", content, want)
	}
}

func TestExaSearchNumResultsCap(t *testing.T) {
	srv := withExaServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(searchPayload)
	})
	defer srv.Close()

	content, err := executeExaSearch(context.Background(), map[string]any{"query": "q", "numResults": 2})
	if err != nil {
		t.Fatalf("exa_search error = %v", err)
	}
	if !strings.Contains(content, "2. Untitled-ish") {
		t.Errorf("output missing result 2: %s", content)
	}
	if strings.Contains(content, "3. No url") {
		t.Errorf("output includes result 3 despite numResults=2: %s", content)
	}
}

func TestExaSearchEmptyResults(t *testing.T) {
	srv := withExaServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"requestId": "r1"})
	})
	defer srv.Close()

	content, err := executeExaSearch(context.Background(), map[string]any{"query": "nothing"})
	if err != nil {
		t.Fatalf("exa_search error = %v", err)
	}
	want := "# Exa search: nothing\n\n## Raw response\n\n{\n  \"requestId\": \"r1\"\n}\n\nRequest ID: r1"
	if content != want {
		t.Errorf("exa_search empty output =\n%q\nwant:\n%q", content, want)
	}
}

// contentsPayload is the reference /contents response used by the formatting
// tests.
var contentsPayload = map[string]any{
	"results": []any{
		map[string]any{"id": "u1", "url": "https://a.example/one", "text": "  First page text  "},
		map[string]any{"id": "u2", "url": "https://b.example/two", "text": "Second"},
		map[string]any{"id": "u3", "url": "https://c.example/three", "text": nil},
		map[string]any{"id": "u4", "url": "https://d.example/four", "text": "x"},
		"not an object",
	},
	"statuses": []any{
		map[string]any{"id": "u3", "status": "success"},
		map[string]any{"id": "u4", "status": "timeout"},
		map[string]any{"id": "u9", "status": "failed"},
	},
	"requestId": "req-c1",
}

func TestExaContentsRequestAndFormatting(t *testing.T) {
	type captured struct {
		path string
		body map[string]any
	}
	var got captured
	withExaServer(t, func(w http.ResponseWriter, r *http.Request) {
		got.path = r.URL.Path
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode request body: %v", err)
		}
		got.body = body
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(contentsPayload)
	})

	content, err := executeExaContents(context.Background(), map[string]any{
		"urls": []any{
			"https://a.example/one", "https://b.example/two", "https://c.example/three",
			"https://d.example/four", "https://e.example/five",
		},
		"maxAgeHours": 24,
	})
	if err != nil {
		t.Fatalf("exa_contents error = %v", err)
	}

	if got.path != "/contents" {
		t.Errorf("request path = %q, want /contents", got.path)
	}
	urls, _ := got.body["urls"].([]any)
	if len(urls) != 5 {
		t.Errorf("body urls = %v, want 5 URLs", got.body["urls"])
	}
	if got.body["text"] != true {
		t.Errorf("body text = %v, want true default", got.body["text"])
	}
	if got.body["highlights"] != false || got.body["summary"] != false {
		t.Errorf("body highlights/summary = %v/%v, want false defaults", got.body["highlights"], got.body["summary"])
	}
	if got.body["maxAgeHours"] != float64(24) {
		t.Errorf("body maxAgeHours = %v, want 24", got.body["maxAgeHours"])
	}

	want := `# Exa Contents

## https://a.example/one

First page text

## https://b.example/two

Second

## https://c.example/three

No text returned.

## https://d.example/four

Fetch failed: timeout

## Page 5

Unexpected response: "not an object"

Request ID: req-c1 | Failures: u4: timeout, u9: failed`
	if content != want {
		t.Errorf("exa_contents output =\n%q\nwant:\n%q", content, want)
	}
}

func TestExaContentsTextOptions(t *testing.T) {
	var gotBody map[string]any
	srv := withExaServer(t, func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"results":[]}`))
	})
	defer srv.Close()

	_, err := executeExaContents(context.Background(), map[string]any{
		"urls":            []any{"https://a.example/one"},
		"text":            false,
		"includeHtmlTags": true,
		"maxCharacters":   5000,
	})
	if err != nil {
		t.Fatalf("exa_contents error = %v", err)
	}
	if gotBody["text"] != false {
		t.Errorf("text=false body text = %v, want false", gotBody["text"])
	}

	// maxCharacters + includeHtmlTags build the text options object.
	_, err = executeExaContents(context.Background(), map[string]any{
		"urls":            []any{"https://a.example/one"},
		"includeHtmlTags": true,
		"maxCharacters":   5000,
	})
	if err != nil {
		t.Fatalf("exa_contents error = %v", err)
	}
	textOpts, _ := gotBody["text"].(map[string]any)
	if textOpts["maxCharacters"] != float64(5000) || textOpts["includeHtmlTags"] != true {
		t.Errorf("body text = %v, want {maxCharacters: 5000, includeHtmlTags: true}", gotBody["text"])
	}

	// Plain text default with no options stays a boolean true.
	_, err = executeExaContents(context.Background(), map[string]any{"urls": []any{"https://a.example/one"}})
	if err != nil {
		t.Fatalf("exa_contents error = %v", err)
	}
	if gotBody["text"] != true {
		t.Errorf("default body text = %v, want true", gotBody["text"])
	}
}

func TestExaSearchValidation(t *testing.T) {
	cases := []struct {
		name string
		args map[string]any
		want string
	}{
		{"missing query", map[string]any{}, "query is required"},
		{"blank query", map[string]any{"query": "   "}, "query must not be empty."},
		{"userLocation too long", map[string]any{"query": "q", "userLocation": "USA"}, "userLocation must be a two-letter ISO country code."},
		{"userLocation with space", map[string]any{"query": "q", "userLocation": "U S"}, "userLocation must be a two-letter ISO country code."},
		{"numResults zero", map[string]any{"query": "q", "numResults": 0}, "numResults must be an integer between 1 and 100."},
		{"numResults too large", map[string]any{"query": "q", "numResults": 101}, "numResults must be an integer between 1 and 100."},
		{"numResults fractional", map[string]any{"query": "q", "numResults": 2.5}, "numResults must be an integer between 1 and 100."},
		{"type invalid", map[string]any{"query": "q", "type": "bogus"}, "type must be one of: auto, fast, instant, deep-lite, deep, deep-reasoning."},
		{"category invalid", map[string]any{"query": "q", "category": "bogus"}, "category must be one of: company, publication, news, personal site, financial report, people."},
		{"includeDomains not array", map[string]any{"query": "q", "includeDomains": "example.com"}, "includeDomains must be an array of strings."},
		{"excludeDomains not array", map[string]any{"query": "q", "excludeDomains": []any{42}}, "excludeDomains must be an array of strings."},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			_, err := executeExaSearch(context.Background(), tt.args)
			if err == nil {
				t.Fatalf("exa_search(%v): want error %q", tt.args, tt.want)
			}
			if err.Error() != tt.want {
				t.Errorf("exa_search(%v) error = %q, want %q", tt.args, err.Error(), tt.want)
			}
			if code := toolErrCode(err, ""); code != "invalid_args" {
				t.Errorf("exa_search(%v) error code = %q, want invalid_args", tt.args, code)
			}
		})
	}
}

func TestExaContentsValidation(t *testing.T) {
	many := make([]any, 11)
	for i := range many {
		many[i] = "https://a.example/"
	}
	cases := []struct {
		name string
		args map[string]any
		want string
	}{
		{"missing urls", map[string]any{}, "urls must be an array of strings."},
		{"empty urls", map[string]any{"urls": []any{}}, "urls must contain at least one URL."},
		{"too many urls", map[string]any{"urls": many}, "urls must contain at most 10 URLs."},
		{"http url", map[string]any{"urls": []any{"http://example.com"}}, "urls[0] must be an HTTPS URL: http://example.com"},
		{"ftp url", map[string]any{"urls": []any{"ftp://example.com/x"}}, "urls[0] must be an HTTPS URL: ftp://example.com/x"},
		{"not a url", map[string]any{"urls": []any{"not a url"}}, "urls[0] is not a valid URL: not a url"},
		{"non-string element", map[string]any{"urls": []any{42}}, "urls must be an array of strings."},
		{"maxCharacters zero", map[string]any{"urls": []any{"https://a.example/"}, "maxCharacters": 0}, "maxCharacters must be a positive integer."},
		{"maxAgeHours zero", map[string]any{"urls": []any{"https://a.example/"}, "maxAgeHours": 0}, "maxAgeHours must be a positive integer."},
		{"livecrawlTimeout negative", map[string]any{"urls": []any{"https://a.example/"}, "livecrawlTimeout": -1}, "livecrawlTimeout must be a positive integer."},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			_, err := executeExaContents(context.Background(), tt.args)
			if err == nil {
				t.Fatalf("exa_contents(%v): want error %q", tt.args, tt.want)
			}
			if err.Error() != tt.want {
				t.Errorf("exa_contents(%v) error = %q, want %q", tt.args, err.Error(), tt.want)
			}
		})
	}
}

func TestExaHTTPErrors(t *testing.T) {
	t.Run("missing api key", func(t *testing.T) {
		t.Setenv("EXA_API_KEY", "")
		t.Setenv("EXA_API_TOKEN", "")
		_, err := executeExaSearch(context.Background(), map[string]any{"query": "q"})
		if err == nil {
			t.Fatal("exa_search with no key: want error")
		}
		if !strings.Contains(err.Error(), "Exa API key not configured") {
			t.Errorf("missing key error = %q, want not configured", err.Error())
		}
		if code := toolErrCode(err, ""); code != "exa_not_configured" {
			t.Errorf("missing key error code = %q, want exa_not_configured", code)
		}
	})

	t.Run("http 401", func(t *testing.T) {
		srv := withExaServer(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"message": "invalid api key"}`))
		})
		defer srv.Close()
		_, err := executeExaSearch(context.Background(), map[string]any{"query": "q"})
		if err == nil {
			t.Fatal("401 response: want error")
		}
		want := "Exa API returned HTTP 401: invalid api key Check the configured Exa API key."
		if err.Error() != want {
			t.Errorf("401 error = %q, want %q", err.Error(), want)
		}
		if code := toolErrCode(err, ""); code != "exa_error" {
			t.Errorf("401 error code = %q, want exa_error", code)
		}
	})

	t.Run("http 429", func(t *testing.T) {
		srv := withExaServer(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error": "rate limited"}`))
		})
		defer srv.Close()
		_, err := executeExaContents(context.Background(), map[string]any{"urls": []any{"https://a.example/"}})
		if err == nil {
			t.Fatal("429 response: want error")
		}
		want := "Exa API returned HTTP 429: rate limited Exa rate or usage limit reached."
		if err.Error() != want {
			t.Errorf("429 error = %q, want %q", err.Error(), want)
		}
	})

	t.Run("http 500 raw body", func(t *testing.T) {
		srv := withExaServer(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("  boom  \n\n"))
		})
		defer srv.Close()
		_, err := executeExaSearch(context.Background(), map[string]any{"query": "q"})
		if err == nil || err.Error() != "Exa API returned HTTP 500: boom" {
			t.Errorf("500 error = %v, want HTTP 500 with boom body", err)
		}
	})

	t.Run("200 non-json body", func(t *testing.T) {
		srv := withExaServer(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte("not json"))
		})
		defer srv.Close()
		_, err := executeExaSearch(context.Background(), map[string]any{"query": "q"})
		if err == nil || err.Error() != "Exa API returned an unexpected non-JSON response." {
			t.Errorf("non-json error = %v, want unexpected non-JSON response", err)
		}
	})

	t.Run("request timeout", func(t *testing.T) {
		srv := withExaServer(t, func(w http.ResponseWriter, r *http.Request) {
			time.Sleep(2 * time.Second)
			_, _ = w.Write([]byte(`{"results":[]}`))
		})
		defer srv.Close()
		exaRequestTimeout = 300 * time.Millisecond
		_, err := executeExaSearch(context.Background(), map[string]any{"query": "q"})
		if err == nil || !strings.Contains(err.Error(), "timed out") {
			t.Errorf("timeout error = %v, want timed out message", err)
		}
	})

	t.Run("context cancelled", func(t *testing.T) {
		srv := withExaServer(t, func(w http.ResponseWriter, r *http.Request) {
			time.Sleep(2 * time.Second)
			_, _ = w.Write([]byte(`{"results":[]}`))
		})
		defer srv.Close()
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := executeExaSearch(ctx, map[string]any{"query": "q"})
		if err == nil || err.Error() != "Exa API request cancelled." {
			t.Errorf("cancel error = %v, want cancelled message", err)
		}
	})
}

func TestExaToolsThroughSwitch(t *testing.T) {
	rt := &Runtime{}
	srv := withExaServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(searchPayload)
	})
	defer srv.Close()

	content, kind, isError, usage := rt.executeSubagentTool(context.Background(), nil, nil, ToolCall{
		Name: "exa_search", Arguments: `{"query":"golang"}`,
	})
	if isError {
		t.Fatalf("exa_search errored: %s", content)
	}
	if !strings.HasPrefix(content, "# Exa search: golang") {
		t.Errorf("exa_search content = %q, want search header", content)
	}
	if kind != ToolKindServer {
		t.Errorf("exa_search kind = %q, want server", kind)
	}
	if usage != nil {
		t.Errorf("exa_search usage = %v, want nil", usage)
	}

	// exa_contents through the switch.
	content, kind, isError, usage = rt.executeSubagentTool(context.Background(), nil, nil, ToolCall{
		Name: "exa_contents", Arguments: `{"urls":["https://a.example/one"]}`,
	})
	if isError {
		t.Fatalf("exa_contents errored: %s", content)
	}
	if !strings.HasPrefix(content, "# Exa Contents") {
		t.Errorf("exa_contents content = %q, want contents header", content)
	}
	if kind != ToolKindServer {
		t.Errorf("exa_contents kind = %q, want server", kind)
	}
	if usage != nil {
		t.Errorf("exa_contents usage = %v, want nil", usage)
	}

	// Missing key surfaces as a structured error through the switch.
	t.Setenv("EXA_API_KEY", "")
	t.Setenv("EXA_API_TOKEN", "")
	content, _, isError, _ = rt.executeSubagentTool(context.Background(), nil, nil, ToolCall{
		Name: "exa_search", Arguments: `{"query":"golang"}`,
	})
	if !isError || !strings.Contains(content, `"exa_not_configured"`) {
		t.Errorf("exa_search missing key error = %q, want exa_not_configured", content)
	}
}

func TestTruncateOutput(t *testing.T) {
	t.Parallel()

	short := "line1\nline2\nline3"
	text, trunc := truncateOutput(short, 1000)
	if trunc.truncated {
		t.Errorf("short output reported truncated: %+v", trunc)
	}
	if text != short {
		t.Errorf("short output changed: %q", text)
	}

	lines := make([]string, 20)
	for i := range lines {
		lines[i] = "line-of-text-0123456789"
	}
	long := strings.Join(lines, "\n")
	text, trunc = truncateOutput(long, 100)
	if !trunc.truncated {
		t.Fatal("long output not truncated")
	}
	if trunc.totalLines != 20 || trunc.outputLines != 4 {
		t.Errorf("truncation = %+v, want 4 of 20 lines", trunc)
	}
	// Each line is 23 bytes + newline; the kept head is 4 lines (96 bytes)
	// of 479 total.
	if !strings.Contains(text, "[Output truncated: showing 4 of 20 lines; 16 lines (383 bytes) omitted]") {
		t.Errorf("truncation notice missing: %q", text)
	}
	if !strings.HasPrefix(text, lines[0]+"\n"+lines[1]+"\n"+lines[2]+"\n"+lines[3]) {
		t.Errorf("truncation did not keep the first whole lines: %q", text)
	}

	// A single over-long line still keeps the whole line (whole-line cut).
	giant := strings.Repeat("x", 500)
	text, trunc = truncateOutput(giant, 100)
	if !trunc.truncated || trunc.totalLines != 1 || trunc.outputLines != 1 {
		t.Errorf("single-line truncation = %+v, want 1 of 1 lines", trunc)
	}
	if !strings.HasPrefix(text, giant) {
		t.Error("single-line output lost content")
	}
}
