package pii

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestClientAnalyzeContract(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost || request.URL.Path != "/prefix/api/v1/analyses" {
			t.Errorf("request = %s %s", request.Method, request.URL.Path)
		}
		if request.Header.Get("Authorization") != "Bearer secret-token" || request.Header.Get("Content-Type") != "application/json" {
			t.Errorf("headers = %v", request.Header)
		}
		var payload analysisRequest
		if err := json.NewDecoder(request.Body).Decode(&payload); err != nil {
			t.Error(err)
		}
		if payload.Text != "Ciao a@example.com" || payload.Dictionary["[FULLNAME_7]"] != "Mario Rossi" {
			t.Errorf("payload = %+v", payload)
		}
		writer.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(writer, `{"results":[{"input_id":"text","anonymized_text":"Ciao [EMAIL_1]","statistics":{"placeholder_count":1}}],"dictionary_delta":{"[EMAIL_1]":"a@example.com"}}`)
	}))
	defer server.Close()
	client, err := NewClient(ClientConfig{BaseURL: server.URL + "/prefix", Token: "secret-token"})
	if err != nil {
		t.Fatal(err)
	}
	anonymized, delta, err := client.Analyze(context.Background(), "Ciao a@example.com", map[string]string{"[FULLNAME_7]": "Mario Rossi"})
	if err != nil {
		t.Fatal(err)
	}
	if anonymized != "Ciao [EMAIL_1]" || delta["[EMAIL_1]"] != "a@example.com" {
		t.Fatal(anonymized, delta)
	}
}

type closeErrorBody struct {
	io.Reader
	closed bool
}

func (b *closeErrorBody) Close() error {
	b.closed = true
	return errors.New("close failed")
}

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func TestClientAnalyzeSucceedsWhenResponseBodyCloseFails(t *testing.T) {
	t.Parallel()
	body := &closeErrorBody{Reader: strings.NewReader(`{"results":[{"input_id":"text","anonymized_text":"Ciao [EMAIL_1]","statistics":{"placeholder_count":1}}],"dictionary_delta":{"[EMAIL_1]":"a@example.com"}}`)}
	transport := roundTripperFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: body, Header: make(http.Header)}, nil
	})
	client, err := NewClient(ClientConfig{BaseURL: "http://pii.test", Token: "token", HTTPClient: &http.Client{Transport: transport}})
	if err != nil {
		t.Fatal(err)
	}
	anonymized, delta, err := client.Analyze(context.Background(), "Ciao a@example.com", nil)
	if err != nil {
		t.Fatalf("Analyze() error = %v", err)
	}
	if anonymized != "Ciao [EMAIL_1]" || delta["[EMAIL_1]"] != "a@example.com" {
		t.Fatalf("anonymized = %q delta = %+v", anonymized, delta)
	}
	if !body.closed {
		t.Fatal("response body was not closed")
	}
}

func TestClientHTTPSWithCustomTransport(t *testing.T) {
	t.Parallel()
	server := httptest.NewTLSServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		_, _ = io.WriteString(writer, `{"results":[{"input_id":"text","anonymized_text":"ok"}],"dictionary_delta":{}}`)
	}))
	defer server.Close()
	client, err := NewClient(ClientConfig{BaseURL: server.URL, Token: "token", HTTPClient: server.Client()})
	if err != nil {
		t.Fatal(err)
	}
	anonymized, delta, err := client.Analyze(context.Background(), "ok", nil)
	if err != nil || anonymized != "ok" || len(delta) != 0 {
		t.Fatal(anonymized, delta, err)
	}
}

func TestClientHTTPErrorSanitization(t *testing.T) {
	t.Parallel()
	cases := []struct {
		status int
		code   string
		want   error
	}{
		{http.StatusUnauthorized, "unauthorized", ErrUnauthorized},
		{http.StatusTooManyRequests, "busy", ErrBusy},
		{http.StatusServiceUnavailable, "unavailable", ErrUnavailable},
		{http.StatusRequestEntityTooLarge, "payload_too_large", ErrRequestTooLarge},
		{http.StatusBadRequest, "invalid_request", ErrStatus},
		{http.StatusInternalServerError, "internal_error", ErrStatus},
	}
	for _, testCase := range cases {
		testCase := testCase
		t.Run(http.StatusText(testCase.status), func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				writer.WriteHeader(testCase.status)
				_, _ = io.WriteString(writer, `{"error":"Mario Rossi secret-token","code":"`+testCase.code+`"}`)
			}))
			defer server.Close()
			client, err := NewClient(ClientConfig{BaseURL: server.URL, Token: "secret-token"})
			if err != nil {
				t.Fatal(err)
			}
			_, _, err = client.Analyze(context.Background(), "Mario Rossi", nil)
			if !errors.Is(err, testCase.want) {
				t.Fatalf("error = %v, want %v", err, testCase.want)
			}
			for _, forbidden := range []string{"Mario Rossi", "secret-token"} {
				if strings.Contains(err.Error(), forbidden) {
					t.Fatalf("error leaked %q: %v", forbidden, err)
				}
			}
			var httpError *HTTPError
			if !errors.As(err, &httpError) || httpError.Status != testCase.status || httpError.Code != testCase.code {
				t.Fatalf("http error = %+v", httpError)
			}
		})
	}
}

func TestClientDoesNotFollowRedirects(t *testing.T) {
	t.Parallel()
	var followed atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		followed.Add(1)
		_, _ = io.WriteString(writer, `{}`)
	}))
	defer target.Close()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		http.Redirect(writer, request, target.URL, http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	client, err := NewClient(ClientConfig{BaseURL: server.URL, Token: "token"})
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = client.Analyze(context.Background(), "Hello", nil)
	if !errors.Is(err, ErrStatus) || followed.Load() != 0 {
		t.Fatalf("redirect followed=%d err=%v", followed.Load(), err)
	}
}

func TestClientRejectsMalformedResponses(t *testing.T) {
	t.Parallel()
	cases := []string{
		`not json`,
		`{"results":[],"dictionary_delta":{}}`,
		`{"results":[{"input_id":"file_1","anonymized_text":"[EMAIL_1]"}],"dictionary_delta":{"[EMAIL_1]":"a@example.com"}}`,
		`{"results":[{"input_id":"text","anonymized_text":"[EMAIL_1]"}]}`,
		`{"results":[{"input_id":"text","anonymized_text":"[EMAIL_1]"}],"dictionary_delta":null}`,
		`{"results":[{"input_id":"text","anonymized_text":"[EMAIL_1]","extra":true}],"dictionary_delta":{"[EMAIL_1]":"a@example.com"}}`,
		`{"results":[{"input_id":"text","anonymized_text":"[EMAIL_1]"}],"dictionary_delta":{"[EMAIL_1]":"a@example.com"}} trailing`,
		`{"results":[{"input_id":"text","anonymized_text":"[EMAIL_1]"}],"dictionary_delta":{"[EMAIL_1]":"a@example.com"},"extra":true}`,
		`{"results":[{"input_id":"text","anonymized_text":"[EMAIL_1]"}],"dictionary_delta":{"[EMAIL_0]":"a@example.com"}}`,
		`{"results":[{"input_id":"text","anonymized_text":"[EMAIL_9]"}],"dictionary_delta":{"[EMAIL_1]":"a@example.com"}}`,
		string([]byte{0xff}),
	}
	for index, body := range cases {
		server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			_, _ = io.WriteString(writer, body)
		}))
		client, err := NewClient(ClientConfig{BaseURL: server.URL, Token: "token"})
		if err != nil {
			server.Close()
			t.Fatal(err)
		}
		_, _, err = client.Analyze(context.Background(), "a@example.com", nil)
		server.Close()
		if !errors.Is(err, ErrInvalidResponse) {
			t.Fatalf("case %d error = %v", index, err)
		}
	}
}

func TestClientResponseSizeCap(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Length", "8388609")
		_, _ = io.WriteString(writer, strings.Repeat("a", MaxResponseBytes+1))
	}))
	defer server.Close()
	client, err := NewClient(ClientConfig{BaseURL: server.URL, Token: "token"})
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = client.Analyze(context.Background(), "Hello", nil)
	if !errors.Is(err, ErrResponseTooLarge) {
		t.Fatal(err)
	}
}

func TestClientRequestSizeCap(t *testing.T) {
	t.Parallel()
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		requests.Add(1)
		_, _ = io.WriteString(writer, `{}`)
	}))
	defer server.Close()
	client, err := NewClient(ClientConfig{BaseURL: server.URL, Token: "token"})
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = client.Analyze(context.Background(), strings.Repeat("a", MaxRequestBytes+1), nil)
	if !errors.Is(err, ErrRequestTooLarge) || requests.Load() != 0 {
		t.Fatal(err, requests.Load())
	}
}

func TestClientCancellationAndTimeout(t *testing.T) {
	t.Parallel()
	t.Run("cancel", func(t *testing.T) {
		started := make(chan struct{})
		release := make(chan struct{})
		server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			close(started)
			<-release
		}))
		defer server.Close()
		defer close(release)
		client, err := NewClient(ClientConfig{BaseURL: server.URL, Token: "token"})
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		done := make(chan error, 1)
		go func() {
			_, _, analyzeErr := client.Analyze(ctx, "Hello", nil)
			done <- analyzeErr
		}()
		select {
		case <-started:
		case err = <-done:
			t.Fatalf("request ended before cancellation: %v", err)
		case <-time.After(5 * time.Second):
			t.Fatal("request did not reach test server")
		}
		cancel()
		select {
		case err = <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("cancelled request did not return")
		}
		if !errors.Is(err, context.Canceled) || !errors.Is(err, ErrTransport) {
			t.Fatal(err)
		}
	})
	t.Run("timeout", func(t *testing.T) {
		release := make(chan struct{})
		server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			<-release
		}))
		defer server.Close()
		defer close(release)
		client, err := NewClient(ClientConfig{BaseURL: server.URL, Token: "token", Timeout: 20 * time.Millisecond})
		if err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() {
			_, _, analyzeErr := client.Analyze(context.Background(), "Hello", nil)
			done <- analyzeErr
		}()
		// The deadline can expire before the handler runs on a loaded
		// race-instrumented runner. Either order must return a timeout;
		// waiting unconditionally on handler entry deadlocks in that case.
		select {
		case err = <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("timed-out request did not return")
		}
		if !errors.Is(err, context.DeadlineExceeded) || !errors.Is(err, ErrTransport) {
			t.Fatal(err)
		}
	})
}

func TestClientConfigurationAndInputValidation(t *testing.T) {
	t.Parallel()
	invalidConfigs := []ClientConfig{
		{BaseURL: "http://127.0.0.1", Token: ""},
		{BaseURL: "http://127.0.0.1", Token: " token"},
		{BaseURL: "ftp://127.0.0.1", Token: "token"},
		{BaseURL: "/relative", Token: "token"},
		{BaseURL: "http://user@127.0.0.1", Token: "token"},
		{BaseURL: "http://127.0.0.1?query=1", Token: "token"},
		{BaseURL: "http://127.0.0.1#fragment", Token: "token"},
		{BaseURL: "http://127.0.0.1", Token: "token", Timeout: -time.Second},
	}
	for _, config := range invalidConfigs {
		if _, err := NewClient(config); err == nil {
			t.Fatalf("accepted config %+v", config)
		}
	}
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		t.Fatal("request sent for invalid input")
	}))
	defer server.Close()
	client, err := NewClient(ClientConfig{BaseURL: server.URL, Token: "token"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = client.Analyze(context.Background(), "", nil); !errors.Is(err, ErrInvalidText) {
		t.Fatal(err)
	}
	if _, _, err = client.Analyze(context.Background(), "Hello", map[string]string{"[EMAIL_0]": "x"}); !errors.Is(err, ErrInvalidDictionary) {
		t.Fatal(err)
	}
}

func TestClientPinnedTransportDialsPinForPIIHostname(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		_, _ = io.WriteString(writer, `{"results":[{"input_id":"text","anonymized_text":"Ciao [EMAIL_1]","statistics":{"placeholder_count":1}}],"dictionary_delta":{"[EMAIL_1]":"a@example.com"}}`)
	}))
	defer server.Close()
	port := strings.TrimPrefix(server.URL, "http://127.0.0.1:")
	client, err := NewClient(ClientConfig{BaseURL: "http://pii:" + port, Token: "token", PinnedIP: "127.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	anonymized, _, err := client.Analyze(context.Background(), "Ciao a@example.com", nil)
	if err != nil || anonymized != "Ciao [EMAIL_1]" {
		t.Fatalf("anonymized = %q err = %v", anonymized, err)
	}
	transport, ok := client.httpClient.Transport.(*http.Transport)
	if !ok || transport.Proxy != nil || transport.DialContext == nil {
		t.Fatalf("transport = %+v, want pinned transport with nil proxy", client.httpClient.Transport)
	}
}

func TestClientPinnedRejectsUnapprovedEndpoint(t *testing.T) {
	t.Parallel()
	cases := []struct {
		base string
		pin  string
	}{
		{base: "https://api.example.com", pin: "10.0.0.5"},
		{base: "http://pii.internal:5005", pin: "10.0.0.5"},
		{base: "http://10.0.0.6:5005", pin: "10.0.0.5"},
		{base: "http://8.8.8.8:5005", pin: "8.8.8.8"},
		{base: "http://pii:5005", pin: "not-an-ip"},
		{base: "http://pii:5005", pin: "0.0.0.0"},
	}
	for _, tc := range cases {
		if _, err := NewClient(ClientConfig{BaseURL: tc.base, Token: "token", PinnedIP: tc.pin}); err == nil {
			t.Fatalf("endpoint %q with pin %q accepted", tc.base, tc.pin)
		}
	}
}

func TestClientPinnedRejectsRedirect(t *testing.T) {
	t.Parallel()
	var followed atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		followed.Add(1)
		_, _ = io.WriteString(writer, `{}`)
	}))
	defer target.Close()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		http.Redirect(writer, request, target.URL, http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	port := strings.TrimPrefix(server.URL, "http://127.0.0.1:")
	client, err := NewClient(ClientConfig{BaseURL: "http://pii:" + port, Token: "token", PinnedIP: "127.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = client.Analyze(context.Background(), "Hello", nil)
	if !errors.Is(err, ErrStatus) || followed.Load() != 0 {
		t.Fatalf("redirect followed=%d err=%v", followed.Load(), err)
	}
}
