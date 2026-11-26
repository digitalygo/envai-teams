package orchestrator

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/openrouter"
)

type resolverFunc func(context.Context, attachments.NativeFile) ([]byte, error)

func (f resolverFunc) Resolve(ctx context.Context, file attachments.NativeFile) ([]byte, error) {
	return f(ctx, file)
}

func nativeFile(data []byte, mime, name string) (attachments.NativeFile, func(context.Context, attachments.NativeFile) ([]byte, error)) {
	sum := sha256.Sum256(data)
	file := attachments.NativeFile{ProjectID: "prj_test", OriginAPIKeyID: "key_test", WorkspaceID: "wsp", ChatID: "cht", InputID: "cmi", AttachmentID: "catt", Name: name, MIME: mime, SHA256: hex.EncodeToString(sum[:]), Revision: 1, Bytes: int64(len(data))}
	return file, func(context.Context, attachments.NativeFile) ([]byte, error) { return data, nil }
}

func TestOpenRouterNativePDFCarriesExactBytesAndForcedNativeEngine(t *testing.T) {
	data := []byte("%PDF-1.7\nsynthetic original\n")
	file, resolve := nativeFile(data, "application/pdf", "synthetic.pdf")
	for _, stream := range []bool{false, true} {
		t.Run(map[bool]string{false: "chat", true: "stream"}[stream], func(t *testing.T) {
			var captured map[string]any
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				raw, err := io.ReadAll(r.Body)
				if err != nil {
					t.Fatal(err)
				}
				if err := json.Unmarshal(raw, &captured); err != nil {
					t.Fatal(err)
				}
				if stream {
					w.Header().Set("Content-Type", "text/event-stream")
					_, _ = io.WriteString(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"ok\"}}]}\n\ndata: [DONE]\n")
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, chatOKBody)
			}))
			defer server.Close()
			client := NewOpenRouterClient("sk", server.URL)
			client.SetFileResolver(resolverFunc(resolve))
			messages := []Message{{Role: "user", Content: "Read this", Files: []attachments.NativeFile{file}}}
			var err error
			if stream {
				_, err = client.ChatStream(context.Background(), "model", messages, nil, func(string) error { return nil })
			} else {
				_, err = client.Chat(context.Background(), "model", messages, nil)
			}
			if err != nil {
				t.Fatal(err)
			}
			msgs := captured["messages"].([]any)
			content := msgs[0].(map[string]any)["content"].([]any)
			if len(content) != 2 || content[0].(map[string]any)["type"] != "text" || content[0].(map[string]any)["text"] != "Read this" {
				t.Fatalf("content = %v", content)
			}
			part := content[1].(map[string]any)
			filePart := part["file"].(map[string]any)
			if part["type"] != "file" || filePart["filename"] != "synthetic.pdf" || filePart["file_data"] != "data:application/pdf;base64,"+base64.StdEncoding.EncodeToString(data) {
				t.Fatalf("file part = %v", part)
			}
			plugins := captured["plugins"].([]any)
			if len(plugins) != 1 || plugins[0].(map[string]any)["id"] != "file-parser" || plugins[0].(map[string]any)["pdf"].(map[string]any)["engine"] != "native" {
				t.Fatalf("plugins = %v", plugins)
			}
			provider := captured["provider"].(map[string]any)
			if provider["allow_fallbacks"] != false {
				t.Fatalf("allow_fallbacks = %v, want false", provider["allow_fallbacks"])
			}
			only := provider["only"].([]any)
			if len(only) != len(openrouter.TrustedProviders()) || only[0] != openrouter.TrustedProviders()[0] {
				t.Fatalf("only = %v", only)
			}
		})
	}
}

func TestBuildWireChatRequestWithFilesKeepsDefaultNativePolicy(t *testing.T) {
	data := []byte("%PDF-1.7\nsynthetic helper original\n")
	file, resolve := nativeFile(data, "application/pdf", "synthetic.pdf")
	request, err := buildWireChatRequestWithFiles(context.Background(), resolverFunc(resolve), "model", []Message{{Role: "user", Content: "Read", Files: []attachments.NativeFile{file}}}, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(request.Provider.Only, openrouter.TrustedProviders()) || request.Provider.AllowFallbacks == nil || *request.Provider.AllowFallbacks {
		t.Fatalf("provider = %+v, want the default trusted policy without fallbacks", request.Provider)
	}
	if len(request.Plugins) != 1 || request.Plugins[0].ID != "file-parser" || request.Plugins[0].PDF == nil || request.Plugins[0].PDF.Engine != "native" {
		t.Fatalf("plugins = %+v, want only the native PDF parser", request.Plugins)
	}
}

func TestOpenRouterTextFileOmitsPDFPluginAndKeepsExactBytes(t *testing.T) {
	data := []byte("native text file bytes\n")
	file, resolve := nativeFile(data, "text/plain", "notes.txt")
	var captured map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &captured)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, chatOKBody)
	}))
	defer server.Close()
	client := NewOpenRouterClient("sk", server.URL)
	client.SetFileResolver(resolverFunc(resolve))
	if _, err := client.Chat(context.Background(), "model", []Message{{Role: "user", Content: "Read", Files: []attachments.NativeFile{file}}}, nil); err != nil {
		t.Fatal(err)
	}
	if _, ok := captured["plugins"]; ok {
		t.Fatalf("text-only file request carried PDF parser plugins: %v", captured["plugins"])
	}
	content := captured["messages"].([]any)[0].(map[string]any)["content"].([]any)
	if content[1].(map[string]any)["file"].(map[string]any)["file_data"] != "data:text/plain;base64,"+base64.StdEncoding.EncodeToString(data) {
		t.Fatal(content[1])
	}
}

func TestNativeContentPartMapsDocumentedModalities(t *testing.T) {
	data := []byte("native")
	for _, tc := range []struct {
		name string
		mime string
		kind string
		key  string
	}{
		{"image", "image/png", "image_url", "image_url"},
		{"audio", "audio/mpeg", "input_audio", "input_audio"},
		{"video", "video/mp4", "video_url", "video_url"},
		{"video_application_mp4", "application/mp4", "video_url", "video_url"},
		{"text", "text/markdown", "file", "file"},
		{"pdf", "application/pdf", "file", "file"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			part, pdf, err := nativeContentPart(attachments.NativeFile{Name: "file.bin", MIME: tc.mime}, data)
			if err != nil || part.Type != tc.kind || pdf != (tc.mime == "application/pdf") {
				t.Fatalf("part = %+v pdf=%v err=%v", part, pdf, err)
			}
			if part.Type == "file" && part.File.FileData != "data:"+tc.mime+";base64,"+base64.StdEncoding.EncodeToString(data) {
				t.Fatal(part.File.FileData)
			}
			if part.Type == "input_audio" && (part.InputAudio.Format != "mp3" || part.InputAudio.Data != base64.StdEncoding.EncodeToString(data)) {
				t.Fatal(part.InputAudio)
			}
		})
	}
	if _, _, err := nativeContentPart(attachments.NativeFile{Name: "file.docx", MIME: "application/vnd.openxmlformats-officedocument.wordprocessingml.document"}, data); err == nil {
		t.Fatal("unsupported format accepted")
	}
	if _, _, err := nativeContentPart(attachments.NativeFile{Name: "file.bin", MIME: "audio/x-unknown"}, data); err == nil {
		t.Fatal("unknown audio format accepted")
	}
}

func TestNativeFileFailuresHappenBeforePaidTransport(t *testing.T) {
	data := []byte("actual")
	for _, tc := range []struct {
		name     string
		mime     string
		resolved []byte
		code     string
	}{
		{"unsupported", "application/vnd.openxmlformats-officedocument.wordprocessingml.document", data, "attachment_format_unsupported"},
		{"checksum", "application/pdf", []byte("different"), "attachment_checksum_mismatch"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file, _ := nativeFile(data, tc.mime, "document.bin")
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				w.WriteHeader(http.StatusOK)
			}))
			defer server.Close()
			client := NewOpenRouterClient("sk", server.URL)
			client.SetFileResolver(resolverFunc(func(context.Context, attachments.NativeFile) ([]byte, error) { return tc.resolved, nil }))
			_, err := client.Chat(context.Background(), "model", []Message{{Role: "user", Content: "Read", Files: []attachments.NativeFile{file}}}, nil)
			var failure *attachments.Error
			if !errors.As(err, &failure) || failure.Code != tc.code || calls != 0 {
				t.Fatalf("err = %v calls = %d", err, calls)
			}
		})
	}
}

func TestOpenRouterNativePDFHonorsCallerPolicyAndKeepsPrivacy(t *testing.T) {
	data := []byte("%PDF-1.7\nsynthetic policy original\n")
	file, resolve := nativeFile(data, "application/pdf", "synthetic.pdf")
	encoded := base64.StdEncoding.EncodeToString(data)
	dataURL := "data:application/pdf;base64," + encoded
	for _, stream := range []bool{false, true} {
		t.Run(map[bool]string{false: "chat", true: "stream"}[stream], func(t *testing.T) {
			only := []string{"google-ai-studio", "anthropic"}
			order := []string{"anthropic", "google-ai-studio"}
			allow := true
			policy := openrouter.ProviderRouting{Only: append([]string(nil), only...), Order: append([]string(nil), order...), AllowFallbacks: &allow}
			ctx := withChatOptions(context.Background(), chatOptions{providerPolicy: &policy})
			var raw []byte
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				raw, _ = io.ReadAll(r.Body)
				w.WriteHeader(http.StatusBadRequest)
				_, _ = io.WriteString(w, privacyProviderErrorBody(encoded, dataURL))
			}))
			defer server.Close()
			client := NewOpenRouterClient("sk", server.URL)
			client.SetFileResolver(resolverFunc(resolve))
			messages := []Message{{Role: "user", Content: "Read this", Files: []attachments.NativeFile{file}}}
			var err error
			if stream {
				_, err = client.ChatStream(ctx, "model", messages, nil, func(string) error { return nil })
			} else {
				_, err = client.Chat(ctx, "model", messages, nil)
			}
			assertProviderErrorPrivacy(t, err, http.StatusBadRequest, privacyErrorCode, encoded, dataURL)

			body := decodeCapturedBody(t, raw)
			provider := body["provider"].(map[string]any)
			if got := provider["only"].([]any); !slices.Equal(got, []any{"google-ai-studio", "anthropic"}) {
				t.Fatalf("provider.only = %v, want the caller policy", got)
			}
			if got := provider["order"].([]any); !slices.Equal(got, []any{"anthropic", "google-ai-studio"}) {
				t.Fatalf("provider.order = %v, want the caller policy", got)
			}
			if provider["allow_fallbacks"] != false {
				t.Fatalf("provider.allow_fallbacks = %v, want false for native files", provider["allow_fallbacks"])
			}
			if !allow || !slices.Equal(policy.Only, only) || !slices.Equal(policy.Order, order) {
				t.Fatal("native request mutated the caller policy")
			}
			plugins := body["plugins"].([]any)
			plugin := plugins[0].(map[string]any)
			if len(plugins) != 1 || plugin["id"] != "file-parser" || plugin["pdf"].(map[string]any)["engine"] != "native" {
				t.Fatalf("plugins = %v, want only the native PDF parser", plugins)
			}
			content := body["messages"].([]any)[0].(map[string]any)["content"].([]any)
			if content[1].(map[string]any)["file"].(map[string]any)["file_data"] != dataURL {
				t.Fatal("native PDF bytes were not preserved")
			}
		})
	}
}

func TestProviderErrorsRedactNativeBytes(t *testing.T) {
	data := []byte(strings.Repeat("binary", 200))
	sum := sha256.Sum256(data)
	file := attachments.NativeFile{ProjectID: "prj_test", OriginAPIKeyID: "key_test", WorkspaceID: "wsp", ChatID: "cht", InputID: "cmi", AttachmentID: "catt", Name: "document.pdf", MIME: "application/pdf", SHA256: hex.EncodeToString(sum[:]), Revision: 1, Bytes: int64(len(data))}
	encoded := base64.StdEncoding.EncodeToString(data)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"error":{"message":"bad data:application/pdf;base64,`+encoded+`"}}`)
	}))
	defer server.Close()
	client := NewOpenRouterClient("sk", server.URL)
	client.SetFileResolver(resolverFunc(func(context.Context, attachments.NativeFile) ([]byte, error) { return data, nil }))
	_, err := client.Chat(context.Background(), "model", []Message{{Role: "user", Content: "Read", Files: []attachments.NativeFile{file}}}, nil)
	var failure *ProviderError
	if !errors.As(err, &failure) {
		t.Fatal(err)
	}
	if strings.Contains(failure.Body, encoded) || !strings.Contains(failure.Body, redactedProviderErrorMarker) || strings.Contains(failure.Body, "bad data") {
		t.Fatalf("body = %q", failure.Body)
	}
}
