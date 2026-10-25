package orchestrator

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
)

const privacyErrorCode = "insufficient_credits"

const privacyRequestID = "req_ok7f3d"

func privacyProviderErrorBody(echoes ...string) string {
	var builder strings.Builder
	builder.WriteString(`{"error":{"message":"upstream failed: `)
	for _, echo := range echoes {
		builder.WriteString(echo)
		builder.WriteString(" ")
	}
	builder.WriteString(`","code":"` + privacyErrorCode + `","metadata":{"request_id":"` + privacyRequestID + `"}}}`)
	return builder.String()
}

func assertProviderErrorPrivacy(t *testing.T, err error, wantStatus int, wantCode string, secrets ...string) {
	t.Helper()
	var providerErr *ProviderError
	if !errors.As(err, &providerErr) {
		t.Fatalf("error = %v, want *ProviderError", err)
	}
	if providerErr.StatusCode != wantStatus {
		t.Errorf("StatusCode = %d, want %d", providerErr.StatusCode, wantStatus)
	}
	if !strings.Contains(providerErr.Body, redactedProviderErrorMarker) {
		t.Errorf("Body = %q, want the %s marker", providerErr.Body, redactedProviderErrorMarker)
	}
	if !strings.Contains(providerErr.Body, "code="+wantCode) {
		t.Errorf("Body = %q, want the stable error code", providerErr.Body)
	}
	if !strings.Contains(providerErr.Body, "request_id="+privacyRequestID) {
		t.Errorf("Body = %q, want the validated request id", providerErr.Body)
	}
	for _, secret := range secrets {
		if strings.Contains(providerErr.Body, secret) {
			t.Errorf("Body = %q, leaks %q", providerErr.Body, secret)
		}
		if strings.Contains(err.Error(), secret) {
			t.Errorf("Error() = %q, leaks %q", err.Error(), secret)
		}
	}
}

func base64Fragments(data []byte, size int) []string {
	encoded := base64.StdEncoding.EncodeToString(data)
	fragments := make([]string, 0, (len(encoded)+size-1)/size)
	for offset := 0; offset < len(encoded); offset += size {
		end := min(offset+size, len(encoded))
		fragments = append(fragments, encoded[offset:end])
	}
	return fragments
}

func TestOpenRouterNativeFileProviderErrorNeverEchoesOriginals(t *testing.T) {
	t.Parallel()
	audioData := []byte("RIFF\x24\x00\x00\x00WAVEfmt \x10\x00\x00\x00\x01\x00\x01\x00synthetic")
	textData := []byte("synthetic native secret original text")
	pdfData := []byte("%PDF-1.7\nsynthetic fragmented original\n1 0 obj\nendobj\n%%EOF\n")
	cases := []struct {
		name string
		data []byte
		mime string
		file string
		echo []string
	}{
		{
			name: "short raw base64 audio",
			data: audioData,
			mime: "audio/wav",
			file: "synthetic.wav",
			echo: append(base64Fragments(audioData, 160), "data:audio/wav;base64,"+base64.StdEncoding.EncodeToString(audioData)),
		},
		{
			name: "decoded plaintext",
			data: textData,
			mime: "text/plain",
			file: "synthetic.txt",
			echo: []string{string(textData), base64.StdEncoding.EncodeToString(textData)},
		},
		{
			name: "fragmented pdf base64",
			data: pdfData,
			mime: "application/pdf",
			file: "synthetic.pdf",
			echo: append(base64Fragments(pdfData, 120), "data:application/pdf;base64,"+base64.StdEncoding.EncodeToString(pdfData)),
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			file, resolve := nativeFile(test.data, test.mime, test.file)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusBadGateway)
				_, _ = w.Write([]byte(privacyProviderErrorBody(test.echo...)))
			}))
			defer server.Close()
			client := NewOpenRouterClient("sk", server.URL)
			client.SetFileResolver(resolverFunc(resolve))
			messages := []Message{{Role: "user", Content: "Read this", Files: []attachments.NativeFile{file}}}
			_, err := client.Chat(context.Background(), "model", messages, nil)
			assertProviderErrorPrivacy(t, err, http.StatusBadGateway, privacyErrorCode, test.echo...)
		})
	}
}

func TestOpenRouterNativeFileHTTPErrorKeepsNumericCode(t *testing.T) {
	t.Parallel()
	file, resolve := nativeFile([]byte("synthetic original"), "text/plain", "synthetic.txt")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"error":{"code":503,"message":"unavailable"}}`))
	}))
	defer server.Close()
	client := NewOpenRouterClient("sk", server.URL)
	client.SetFileResolver(resolverFunc(resolve))
	messages := []Message{{Role: "user", Files: []attachments.NativeFile{file}}}
	var providerErr *ProviderError
	_, err := client.Chat(context.Background(), "model", messages, nil)
	if !errors.As(err, &providerErr) {
		t.Fatalf("Chat error = %v, want *ProviderError", err)
	}
	if providerErr.Body != redactedProviderErrorMarker+" code=503" {
		t.Errorf("Body = %q, want marker plus numeric code", providerErr.Body)
	}
	if strings.Contains(providerErr.Body, "unavailable") {
		t.Errorf("Body = %q, leaks the provider message", providerErr.Body)
	}
}

func TestOpenRouterNativeFileErrorDropsUnsafeRequestID(t *testing.T) {
	t.Parallel()
	file, resolve := nativeFile([]byte("synthetic original"), "text/plain", "synthetic.txt")
	unsafeBlob := strings.Repeat("QUJD", 40)
	body := `{"error":{"code":"rate_limited","request_id":"` + unsafeBlob + `","metadata":{"request_id":"data:text/plain;base64,AAAA"}}}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(body))
	}))
	defer server.Close()
	client := NewOpenRouterClient("sk", server.URL)
	client.SetFileResolver(resolverFunc(resolve))
	messages := []Message{{Role: "user", Files: []attachments.NativeFile{file}}}
	var providerErr *ProviderError
	_, err := client.Chat(context.Background(), "model", messages, nil)
	if !errors.As(err, &providerErr) {
		t.Fatalf("Chat error = %v, want *ProviderError", err)
	}
	if strings.Contains(providerErr.Body, "request_id=") {
		t.Errorf("Body = %q, echoed an unsafe request id", providerErr.Body)
	}
	if strings.Contains(providerErr.Body, unsafeBlob) {
		t.Errorf("Body = %q, leaked the unsafe request id blob", providerErr.Body)
	}
}

func TestOpenRouterNativeFileStreamHTTPErrorNeverEchoesOriginals(t *testing.T) {
	t.Parallel()
	audioData := []byte("RIFFsynthetic-stream")
	file, resolve := nativeFile(audioData, "audio/wav", "synthetic.wav")
	echoes := append(base64Fragments(audioData, 60), "data:audio/wav;base64,"+base64.StdEncoding.EncodeToString(audioData))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(privacyProviderErrorBody(echoes...)))
	}))
	defer server.Close()
	client := NewOpenRouterClient("sk", server.URL)
	client.SetFileResolver(resolverFunc(resolve))
	messages := []Message{{Role: "user", Content: "Listen", Files: []attachments.NativeFile{file}}}
	_, err := client.ChatStream(context.Background(), "model", messages, nil, func(string) error { return nil })
	assertProviderErrorPrivacy(t, err, http.StatusInternalServerError, privacyErrorCode, echoes...)
}

func TestOpenRouterNativeFileStreamSSEErrorFrameSanitized(t *testing.T) {
	t.Parallel()
	textData := []byte("synthetic native secret original text")
	file, resolve := nativeFile(textData, "text/plain", "synthetic.txt")
	encoded := base64.StdEncoding.EncodeToString(textData)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"partial\"}}]}\n\n")
		_, _ = io.WriteString(w, "data: {\"error\":{\"message\":\"echo "+string(textData)+" "+encoded+"\",\"code\":429,\"metadata\":{\"request_id\":\""+privacyRequestID+"\"}}}\n\n")
		_, _ = io.WriteString(w, "data: [DONE]\n")
	}))
	defer server.Close()
	client := NewOpenRouterClient("sk", server.URL)
	client.SetFileResolver(resolverFunc(resolve))
	messages := []Message{{Role: "user", Content: "Read this", Files: []attachments.NativeFile{file}}}
	_, err := client.ChatStream(context.Background(), "model", messages, nil, func(string) error { return nil })
	assertProviderErrorPrivacy(t, err, http.StatusTooManyRequests, "429", string(textData), encoded)
}

func TestOpenRouterTextOnlyStreamErrorBehaviorUnchanged(t *testing.T) {
	t.Parallel()
	secret := "text-only provider body stays available"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"error\":{\"message\":\""+secret+"\",\"code\":429}}\n\n")
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"ok\"}}]}\n\ndata: [DONE]\n")
	}))
	defer server.Close()
	client := NewOpenRouterClient("sk", server.URL)
	_, err := client.ChatStream(context.Background(), "model", nil, nil, func(string) error { return nil })
	if err != nil {
		t.Fatalf("ChatStream error = %v, want nil because text-only streams keep ignoring mid-stream error events", err)
	}
}
