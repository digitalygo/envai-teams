package pii

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func fileTestClient(t *testing.T, server *httptest.Server) *FileClient {
	t.Helper()
	client, err := NewFileClient(ClientConfig{BaseURL: server.URL, Token: "fixture-token", PinnedIP: "127.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func parseFileMultipart(t *testing.T, request *http.Request) ([][]byte, map[string]string, []string) {
	t.Helper()
	if err := request.ParseMultipartForm(1 << 20); err != nil {
		t.Fatal(err)
	}
	var bodies [][]byte
	for _, header := range request.MultipartForm.File["files"] {
		file, err := header.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(file)
		_ = file.Close()
		if err != nil {
			t.Fatal(err)
		}
		bodies = append(bodies, data)
	}
	var filenames []string
	for _, header := range request.MultipartForm.File["files"] {
		filenames = append(filenames, header.Filename)
	}
	fields := map[string]string{}
	for key, values := range request.MultipartForm.Value {
		if len(values) > 0 {
			fields[key] = values[0]
		}
	}
	return bodies, fields, filenames
}

func TestFileClientMultipartContract(t *testing.T) {
	t.Parallel()
	var sawContentType string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/analyses" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer fixture-token" {
			t.Errorf("authorization missing")
		}
		sawContentType = r.Header.Get("Content-Type")
		media, _, err := mime.ParseMediaType(sawContentType)
		if err != nil || media != "multipart/form-data" {
			t.Errorf("content-type = %q", sawContentType)
		}
		bodies, fields, filenames := parseFileMultipart(t, r)
		if len(bodies) != 2 || string(bodies[0]) != "%PDF-1" || string(bodies[1]) != "%PDF-2" {
			t.Errorf("bodies = %q", bodies)
		}
		if fields["text"] != "Summarize the protected file" {
			t.Errorf("text field = %q", fields["text"])
		}
		var seed map[string]string
		if err := json.Unmarshal([]byte(fields["dictionary"]), &seed); err != nil {
			t.Errorf("dictionary field = %q err=%v", fields["dictionary"], err)
		}
		if seed["[FULLNAME_7]"] != "Mario Rossi" {
			t.Errorf("seed = %+v", seed)
		}
		if len(filenames) != 2 || filenames[0] != "file_1.pdf" || filenames[1] != "file_2.pdf" {
			t.Errorf("filenames = %v", filenames)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"results":[{"input_id":"file_1","anonymized_text":"First [EMAIL_1]","statistics":{"placeholder_count":1}},{"input_id":"file_2","anonymized_text":"Second [EMAIL_1]","statistics":{"placeholder_count":1}},{"input_id":"text","anonymized_text":"Summarize the protected file","statistics":{"placeholder_count":0}}],"dictionary_delta":{"[EMAIL_1]":"synthetic@example.test"}}`)
	}))
	defer server.Close()
	client := fileTestClient(t, server)
	result, err := client.AnalyzeFiles(context.Background(), []FileInput{{MIME: "application/pdf", Data: []byte("%PDF-1")}, {MIME: "application/pdf", Data: []byte("%PDF-2")}}, "Summarize the protected file", map[string]string{"[FULLNAME_7]": "Mario Rossi"})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Files) != 2 || result.Files[0] != "First [EMAIL_1]" || result.Files[1] != "Second [EMAIL_1]" {
		t.Fatalf("files = %v", result.Files)
	}
	if !result.HasText || result.Text != "Summarize the protected file" {
		t.Fatalf("text = %q has=%v", result.Text, result.HasText)
	}
	if result.Delta["[EMAIL_1]"] != "synthetic@example.test" {
		t.Fatalf("delta = %+v", result.Delta)
	}
	if !strings.Contains(sawContentType, "boundary=") {
		t.Fatalf("content-type = %q", sawContentType)
	}
}

func TestFileClientMultipartWithoutText(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, fields, _ := parseFileMultipart(t, r)
		if _, exists := fields["text"]; exists {
			t.Errorf("unexpected text field %q", fields["text"])
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"results":[{"input_id":"file_1","anonymized_text":"Body","statistics":{"placeholder_count":0}}],"dictionary_delta":{}}`)
	}))
	defer server.Close()
	result, err := fileTestClient(t, server).AnalyzeFiles(context.Background(), []FileInput{{MIME: "application/pdf", Data: []byte("%PDF-only")}}, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Files) != 1 || result.HasText {
		t.Fatalf("result = %+v", result)
	}
}

func TestFileClientRejectsExternalEndpoint(t *testing.T) {
	t.Parallel()
	rejected := []struct {
		base string
		pin  string
	}{
		{base: "https://api.example.com", pin: "10.0.0.5"},
		{base: "https://pii.example.com", pin: "10.0.0.5"},
		{base: "http://example.com", pin: "10.0.0.5"},
		{base: "https://containers.datacrunch.io/envai-pii-test", pin: "10.0.0.5"},
		{base: "http://pii.internal:5005", pin: "10.0.0.5"},
		{base: "http://foo.internal:5005", pin: "10.0.0.5"},
		{base: "http://10.0.0.6:5005", pin: "10.0.0.5"},
		{base: "http://8.8.8.8:5005", pin: "8.8.8.8"},
		{base: "http://pii:5005", pin: ""},
		{base: "http://pii:5005", pin: "not-an-ip"},
		{base: "http://pii:5005", pin: "example.com"},
		{base: "http://pii:5005", pin: "0.0.0.0"},
		{base: "http://pii:5005", pin: "256.0.0.1"},
	}
	for _, tc := range rejected {
		if _, err := NewFileClient(ClientConfig{BaseURL: tc.base, Token: "token", PinnedIP: tc.pin}); err == nil {
			t.Fatalf("endpoint %q with pin %q accepted", tc.base, tc.pin)
		}
	}
	accepted := []struct {
		base string
		pin  string
	}{
		{base: "http://pii:5005", pin: "10.0.0.5"},
		{base: "http://localhost:5005", pin: "127.0.0.1"},
		{base: "http://127.0.0.1:5005", pin: "127.0.0.1"},
		{base: "http://10.0.0.5:5005", pin: "10.0.0.5"},
		{base: "http://192.168.1.10:5005", pin: "192.168.1.10"},
	}
	for _, tc := range accepted {
		if _, err := NewFileClient(ClientConfig{BaseURL: tc.base, Token: "token", PinnedIP: tc.pin}); err != nil {
			t.Fatalf("endpoint %q with pin %q rejected: %v", tc.base, tc.pin, err)
		}
	}
}

func TestFileClientRejectsOversizeFileBeforeNetwork(t *testing.T) {
	t.Parallel()
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	client := fileTestClient(t, server)
	_, err := client.AnalyzeFiles(context.Background(), []FileInput{{MIME: "application/pdf", Data: bytes.Repeat([]byte("a"), MaxFileBytes+1)}}, "", nil)
	if err == nil {
		t.Fatal("oversize file accepted")
	}
	if calls != 0 {
		t.Fatalf("server calls = %d, want 0", calls)
	}
}

func TestFileClientRejectsOversizeMultipartBeforeNetwork(t *testing.T) {
	t.Parallel()
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	unit := bytes.Repeat([]byte("b"), 4<<20)
	files := []FileInput{{MIME: "application/pdf", Data: unit}, {MIME: "application/pdf", Data: unit}, {MIME: "application/pdf", Data: unit}, {MIME: "application/pdf", Data: unit}, {MIME: "application/pdf", Data: unit}}
	_, err := fileTestClient(t, server).AnalyzeFiles(context.Background(), files, "", nil)
	if err == nil {
		t.Fatal("oversize multipart accepted")
	}
	if calls != 0 {
		t.Fatalf("server calls = %d, want 0", calls)
	}
}

func TestFileClientRejectsOversizeAggregate(t *testing.T) {
	t.Parallel()
	large := strings.Repeat("a", MaxAggregateChars+1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"results": []map[string]any{{"input_id": "file_1", "anonymized_text": large, "statistics": map[string]int{"placeholder_count": 0}}}, "dictionary_delta": map[string]string{}})
	}))
	defer server.Close()
	_, err := fileTestClient(t, server).AnalyzeFiles(context.Background(), []FileInput{{MIME: "application/pdf", Data: []byte("%PDF-x")}}, "", nil)
	if err == nil {
		t.Fatal("oversize aggregate accepted")
	}
	if !strings.Contains(err.Error(), ErrResponseTooLarge.Error()) && err != ErrResponseTooLarge {
		t.Fatalf("error = %v", err)
	}
}

func TestFileClientRejectsOutOfOrderIDs(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		body  string
		files int
	}{
		{name: "swapped", body: `{"results":[{"input_id":"file_2","anonymized_text":"B"},{"input_id":"file_1","anonymized_text":"A"}],"dictionary_delta":{}}`, files: 2},
		{name: "missing", body: `{"results":[{"input_id":"file_1","anonymized_text":"A"}],"dictionary_delta":{}}`, files: 2},
		{name: "extra", body: `{"results":[{"input_id":"file_1","anonymized_text":"A"},{"input_id":"file_2","anonymized_text":"B"},{"input_id":"file_3","anonymized_text":"C"}],"dictionary_delta":{}}`, files: 2},
		{name: "text_first", body: `{"results":[{"input_id":"text","anonymized_text":"Q"},{"input_id":"file_1","anonymized_text":"A"}],"dictionary_delta":{}}`, files: 1},
		{name: "wrong_text_id", body: `{"results":[{"input_id":"file_1","anonymized_text":"A"},{"input_id":"question","anonymized_text":"Q"}],"dictionary_delta":{}}`, files: 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, tc.body)
			}))
			defer server.Close()
			files := make([]FileInput, tc.files)
			for i := range files {
				files[i] = FileInput{MIME: "application/pdf", Data: []byte(fmt.Sprintf("%%PDF-%d", i+1))}
			}
			text := ""
			if strings.HasPrefix(tc.name, "text") || strings.HasPrefix(tc.name, "wrong") {
				text = "Q"
			}
			if _, err := fileTestClient(t, server).AnalyzeFiles(context.Background(), files, text, nil); err == nil {
				t.Fatal("invalid ordered response accepted")
			}
		})
	}
}

func TestFileClientRejectsInvalidUTF8(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if _, err := w.Write(headerWithInvalidUTF8()); err != nil {
			t.Errorf("write invalid utf8 response: %v", err)
		}
	}))
	defer server.Close()
	_, err := fileTestClient(t, server).AnalyzeFiles(context.Background(), []FileInput{{MIME: "application/pdf", Data: []byte("%PDF-x")}}, "", nil)
	if err == nil {
		t.Fatal("invalid utf8 accepted")
	}
}

func headerWithInvalidUTF8() []byte {
	body := []byte(`{"results":[{"input_id":"file_1","anonymized_text":"`)
	body = append(body, 0xff, 0xfe)
	body = append(body, []byte(`"}],"dictionary_delta":{}}`)...)
	return body
}

func TestFileClientRejectsIncoherentDelta(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		body string
		seed map[string]string
	}{
		{name: "unknown_placeholder", body: `{"results":[{"input_id":"file_1","anonymized_text":"Body [EMAIL_9]","statistics":{"placeholder_count":1}}],"dictionary_delta":{}}`, seed: nil},
		{name: "delta_absent", body: `{"results":[{"input_id":"file_1","anonymized_text":"Body","statistics":{"placeholder_count":0}}],"dictionary_delta":{"[EMAIL_1]":"synthetic@example.test"}}`, seed: nil},
		{name: "rebind", body: `{"results":[{"input_id":"file_1","anonymized_text":"Body [EMAIL_1]","statistics":{"placeholder_count":1}}],"dictionary_delta":{"[EMAIL_1]":"other@example.test"}}`, seed: map[string]string{"[EMAIL_1]": "synthetic@example.test"}},
		{name: "duplicate_original", body: `{"results":[{"input_id":"file_1","anonymized_text":"Body [EMAIL_1] [EMAIL_2]","statistics":{"placeholder_count":2}}],"dictionary_delta":{"[EMAIL_1]":"synthetic@example.test","[EMAIL_2]":"synthetic@example.test"}}`, seed: nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, fields, _ := parseFileMultipart(t, r)
				var seed map[string]string
				if fields["dictionary"] != "" {
					_ = json.Unmarshal([]byte(fields["dictionary"]), &seed)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, tc.body)
			}))
			defer server.Close()
			if _, err := fileTestClient(t, server).AnalyzeFiles(context.Background(), []FileInput{{MIME: "application/pdf", Data: []byte("%PDF-y")}}, "", tc.seed); err == nil {
				t.Fatal("incoherent delta accepted")
			}
		})
	}
}

func TestFileClientRejectsNonAdvancingDelta(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"results":[{"input_id":"file_1","anonymized_text":"Value [EMAIL_1]","statistics":{"placeholder_count":1}}],"dictionary_delta":{"[EMAIL_1]":"synthetic@example.test"}}`)
	}))
	defer server.Close()
	_, err := fileTestClient(t, server).AnalyzeFiles(context.Background(), []FileInput{{MIME: "application/pdf", Data: []byte("%PDF-a")}}, "", map[string]string{"[EMAIL_2]": "known@example.test"})
	if err == nil {
		t.Fatal("non-advancing file delta accepted")
	}
}

func TestFileClientSanitizesHTTPErrorCodes(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = io.WriteString(w, `{"code":"unavailable"}`)
	}))
	defer server.Close()
	_, err := fileTestClient(t, server).AnalyzeFiles(context.Background(), []FileInput{{MIME: "application/pdf", Data: []byte("%PDF-e")}}, "", nil)
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("error = %v", err)
	}
	secret := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"code":"secret signed URL with pdf bytes"}`)
	}))
	defer secret.Close()
	_, err = fileTestClient(t, secret).AnalyzeFiles(context.Background(), []FileInput{{MIME: "application/pdf", Data: []byte("%PDF-s")}}, "", nil)
	if err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatalf("error leaked sensitive code: %v", err)
	}
}

func TestIsPinnedPIIHostname(t *testing.T) {
	t.Parallel()
	pin, err := parsePinnedIP("10.0.0.5")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		host string
		want bool
	}{
		{host: "", want: false},
		{host: " ", want: false},
		{host: "pii", want: true},
		{host: "PII", want: true},
		{host: "localhost", want: true},
		{host: "LOCALHOST", want: true},
		{host: "10.0.0.5", want: true},
		{host: "pii.internal", want: false},
		{host: "foo.internal", want: false},
		{host: "127.0.0.1", want: false},
		{host: "192.168.0.2", want: false},
		{host: "8.8.8.8", want: false},
		{host: "example.com", want: false},
		{host: "pii.example.com", want: false},
	}
	for _, tc := range cases {
		if got := isPinnedPIIHostname(tc.host, pin); got != tc.want {
			t.Errorf("isPinnedPIIHostname(%q) = %v, want %v", tc.host, got, tc.want)
		}
	}
}

func TestNewFileClientRejectsInvalidConfig(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		config ClientConfig
	}{
		{name: "empty_token", config: ClientConfig{BaseURL: "http://pii:5005", Token: "", PinnedIP: "10.0.0.5"}},
		{name: "token_whitespace", config: ClientConfig{BaseURL: "http://pii:5005", Token: " token", PinnedIP: "10.0.0.5"}},
		{name: "token_newline", config: ClientConfig{BaseURL: "http://pii:5005", Token: "token\n", PinnedIP: "10.0.0.5"}},
		{name: "empty_base", config: ClientConfig{BaseURL: "", Token: "token", PinnedIP: "10.0.0.5"}},
		{name: "no_scheme", config: ClientConfig{BaseURL: "pii:5005", Token: "token", PinnedIP: "10.0.0.5"}},
		{name: "userinfo", config: ClientConfig{BaseURL: "http://user@localhost:5005", Token: "token", PinnedIP: "127.0.0.1"}},
		{name: "query", config: ClientConfig{BaseURL: "http://pii:5005?x=1", Token: "token", PinnedIP: "10.0.0.5"}},
		{name: "fragment", config: ClientConfig{BaseURL: "http://pii:5005#frag", Token: "token", PinnedIP: "10.0.0.5"}},
		{name: "opaque", config: ClientConfig{BaseURL: "http:opaque", Token: "token", PinnedIP: "10.0.0.5"}},
		{name: "wrong_scheme", config: ClientConfig{BaseURL: "ftp://pii:5005", Token: "token", PinnedIP: "10.0.0.5"}},
		{name: "negative_timeout", config: ClientConfig{BaseURL: "http://pii:5005", Token: "token", Timeout: -time.Second, PinnedIP: "10.0.0.5"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if _, err := NewFileClient(tc.config); err == nil {
				t.Fatal("invalid file client config accepted")
			}
		})
	}
}

func TestFileClientRejectsInvalidInputsBeforeNetwork(t *testing.T) {
	t.Parallel()
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	client := fileTestClient(t, server)
	cases := []struct {
		name       string
		files      []FileInput
		text       string
		dictionary map[string]string
	}{
		{name: "empty_files", files: nil, text: "", dictionary: nil},
		{name: "empty_data", files: []FileInput{{MIME: "application/pdf", Data: nil}}, text: "", dictionary: nil},
		{name: "blank_text", files: []FileInput{{MIME: "application/pdf", Data: []byte("%PDF-x")}}, text: "   ", dictionary: nil},
		{name: "invalid_utf8_text", files: []FileInput{{MIME: "application/pdf", Data: []byte("%PDF-x")}}, text: string([]byte{0xff}), dictionary: nil},
		{name: "bad_dictionary", files: []FileInput{{MIME: "application/pdf", Data: []byte("%PDF-x")}}, text: "", dictionary: map[string]string{"bad": "value"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if _, err := client.AnalyzeFiles(context.Background(), tc.files, tc.text, tc.dictionary); err == nil {
				t.Fatal("invalid file inputs accepted")
			}
		})
	}
	if calls != 0 {
		t.Fatalf("server calls = %d, want 0", calls)
	}
}

func TestNewFileClientWithCustomTransport(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"results":[{"input_id":"file_1","anonymized_text":"ok","statistics":{"placeholder_count":0}}],"dictionary_delta":{}}`)
	}))
	defer server.Close()
	client, err := NewFileClient(ClientConfig{BaseURL: server.URL, Token: "token", PinnedIP: "127.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	result, err := client.AnalyzeFiles(context.Background(), []FileInput{{MIME: "application/pdf", Data: []byte("%PDF-ok")}}, "", nil)
	if err != nil || len(result.Files) != 1 {
		t.Fatalf("result = %+v err = %v", result, err)
	}
}

func pinnedTestPort(t *testing.T, server *httptest.Server) string {
	t.Helper()
	return strings.TrimPrefix(server.URL, "http://127.0.0.1:")
}

func TestFileClientDialsPinnedIPForPIIHostname(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"results":[{"input_id":"file_1","anonymized_text":"Body","statistics":{"placeholder_count":0}}],"dictionary_delta":{}}`)
	}))
	defer server.Close()
	client, err := NewFileClient(ClientConfig{BaseURL: "http://pii:" + pinnedTestPort(t, server), Token: "token", PinnedIP: "127.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	result, err := client.AnalyzeFiles(context.Background(), []FileInput{{MIME: "application/pdf", Data: []byte("%PDF-pin")}}, "", nil)
	if err != nil || len(result.Files) != 1 {
		t.Fatalf("result = %+v err = %v", result, err)
	}
	transport, ok := client.httpClient.Transport.(*http.Transport)
	if !ok || transport.Proxy != nil || transport.DialContext == nil {
		t.Fatalf("transport = %+v, want pinned transport with nil proxy", client.httpClient.Transport)
	}
}

func TestFileClientIgnoresEnvironmentProxy(t *testing.T) {
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	t.Setenv("http_proxy", "http://127.0.0.1:1")
	t.Setenv("https_proxy", "http://127.0.0.1:1")
	t.Setenv("ALL_PROXY", "http://127.0.0.1:1")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"results":[{"input_id":"file_1","anonymized_text":"Body","statistics":{"placeholder_count":0}}],"dictionary_delta":{}}`)
	}))
	defer server.Close()
	result, err := fileTestClient(t, server).AnalyzeFiles(context.Background(), []FileInput{{MIME: "application/pdf", Data: []byte("%PDF-proxy")}}, "", nil)
	if err != nil || len(result.Files) != 1 {
		t.Fatalf("result = %+v err = %v", result, err)
	}
}

func TestFileClientRejectsRedirect(t *testing.T) {
	t.Parallel()
	followed := 0
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		followed++
		_, _ = io.WriteString(w, `{}`)
	}))
	defer target.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	_, err := fileTestClient(t, server).AnalyzeFiles(context.Background(), []FileInput{{MIME: "application/pdf", Data: []byte("%PDF-r")}}, "", nil)
	if err == nil || followed != 0 {
		t.Fatalf("redirect followed=%d err=%v", followed, err)
	}
}

func TestFileClientAbortBeforeNetwork(t *testing.T) {
	t.Parallel()
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := fileTestClient(t, server).AnalyzeFiles(ctx, []FileInput{{MIME: "application/pdf", Data: []byte("%PDF-a")}}, "", nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context canceled", err)
	}
	if calls != 0 {
		t.Fatalf("server calls = %d, want 0", calls)
	}
}

func TestFileClientRejectsInvalidResultFields(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		body  string
		files int
		text  string
	}{
		{name: "missing_statistics", body: `{"results":[{"input_id":"file_1","anonymized_text":"Body"}],"dictionary_delta":{}}`, files: 1},
		{name: "null_statistics", body: `{"results":[{"input_id":"file_1","anonymized_text":"Body","statistics":null}],"dictionary_delta":{}}`, files: 1},
		{name: "null_text", body: `{"results":[{"input_id":"file_1","anonymized_text":null,"statistics":{"placeholder_count":0}}],"dictionary_delta":{}}`, files: 1},
		{name: "blank_text", body: `{"results":[{"input_id":"file_1","anonymized_text":"   ","statistics":{"placeholder_count":0}}],"dictionary_delta":{}}`, files: 1},
		{name: "negative_count", body: `{"results":[{"input_id":"file_1","anonymized_text":"Body","statistics":{"placeholder_count":-1}}],"dictionary_delta":{}}`, files: 1},
		{name: "count_mismatch", body: `{"results":[{"input_id":"file_1","anonymized_text":"Body [EMAIL_1]","statistics":{"placeholder_count":0}}],"dictionary_delta":{"[EMAIL_1]":"synthetic@example.test"}}`, files: 1},
		{name: "null_results", body: `{"results":null,"dictionary_delta":{}}`, files: 1},
		{name: "null_delta", body: `{"results":[{"input_id":"file_1","anonymized_text":"Body","statistics":{"placeholder_count":0}}],"dictionary_delta":null}`, files: 1},
		{name: "missing_input_id", body: `{"results":[{"input_id":"","anonymized_text":"Body","statistics":{"placeholder_count":0}}],"dictionary_delta":{}}`, files: 1},
		{name: "blank_text_result", body: `{"results":[{"input_id":"file_1","anonymized_text":"Body","statistics":{"placeholder_count":0}},{"input_id":"text","anonymized_text":" ","statistics":{"placeholder_count":0}}],"dictionary_delta":{}}`, files: 1, text: "Q"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, tc.body)
			}))
			defer server.Close()
			files := make([]FileInput, tc.files)
			for i := range files {
				files[i] = FileInput{MIME: "application/pdf", Data: []byte("%PDF-v")}
			}
			if _, err := fileTestClient(t, server).AnalyzeFiles(context.Background(), files, tc.text, nil); err == nil {
				t.Fatal("invalid result fields accepted")
			}
		})
	}
}
