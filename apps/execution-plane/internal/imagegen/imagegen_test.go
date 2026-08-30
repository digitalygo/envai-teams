package imagegen

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/digitalygo/envai-api/apps/execution-plane/internal/fakesystem"
)

func TestRegistryNotifyWait(t *testing.T) {
	registry := NewRegistry(Config{})
	scope := Request{UserID: "user-1", WorkspaceID: "workspace-1", ChatID: "chat-1", TurnID: "turn-1"}
	token, entry, err := registry.Register(scope, time.Now().Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if entry.Scope != scope {
		t.Fatalf("entry scope = %+v, want %+v", entry.Scope, scope)
	}
	if err := registry.BindGeneration(token, "igr_1"); err != nil {
		t.Fatal(err)
	}
	result := make(chan struct {
		status string
		err    error
	}, 1)
	go func() {
		status, waitErr := registry.Wait(context.Background(), entry)
		result <- struct {
			status string
			err    error
		}{status: status, err: waitErr}
	}()
	if err := registry.Notify(token, "igr_1", StatusSucceeded); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-result:
		if got.err != nil || got.status != StatusSucceeded {
			t.Fatalf("wait = %q, %v", got.status, got.err)
		}
	case <-time.After(time.Second):
		t.Fatal("waiter did not resolve")
	}
}

func TestRegistryEarlyWebhookBeforeBind(t *testing.T) {
	registry := NewRegistry(Config{})
	token, entry, err := registry.Register(Request{TurnID: "turn-early"}, time.Now().Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if err := registry.Notify(token, "igr_early", StatusSucceeded); err != nil {
		t.Fatal(err)
	}
	waitResult := make(chan struct {
		status string
		err    error
	}, 1)
	go func() {
		status, waitErr := registry.Wait(context.Background(), entry)
		waitResult <- struct {
			status string
			err    error
		}{status: status, err: waitErr}
	}()
	select {
	case <-waitResult:
		t.Fatal("early webhook resolved before binding")
	case <-time.After(10 * time.Millisecond):
	}
	if err := registry.BindGeneration(token, "igr_early"); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-waitResult:
		if got.err != nil || got.status != StatusSucceeded {
			t.Fatalf("wait = %q, %v", got.status, got.err)
		}
	case <-time.After(time.Second):
		t.Fatal("early webhook did not resolve after binding")
	}
}

func TestRegistryNotificationErrorsAndIdempotency(t *testing.T) {
	registry := NewRegistry(Config{})
	token, entry, err := registry.Register(Request{TurnID: "turn-errors"}, time.Now().Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if err := registry.BindGeneration(token, "igr_errors"); err != nil {
		t.Fatal(err)
	}
	if err := registry.Notify(token, "igr_other", StatusSucceeded); !errors.Is(err, ErrIDMismatch) {
		t.Fatalf("mismatch error = %v", err)
	}
	if err := registry.Notify(token, "igr_errors", StatusFailed); err != nil {
		t.Fatal(err)
	}
	if err := registry.Notify(token, "igr_errors", StatusFailed); err != nil {
		t.Fatalf("duplicate notification = %v", err)
	}
	status, err := registry.Wait(context.Background(), entry)
	if err != nil || status != StatusFailed {
		t.Fatalf("wait = %q, %v", status, err)
	}
	if err := registry.Notify("not-a-token", "igr_errors", StatusFailed); !errors.Is(err, ErrUnknownToken) {
		t.Fatalf("unknown token error = %v", err)
	}
}

func TestRegistryTimeoutCancellationAndCaps(t *testing.T) {
	t.Run("timeout", func(t *testing.T) {
		registry := NewRegistry(Config{})
		_, entry, err := registry.Register(Request{TurnID: "turn-timeout"}, time.Now().Add(15*time.Millisecond))
		if err != nil {
			t.Fatal(err)
		}
		_, err = registry.Wait(context.Background(), entry)
		if !errors.Is(err, ErrTimeout) {
			t.Fatalf("wait error = %v", err)
		}
	})

	t.Run("cancellation", func(t *testing.T) {
		registry := NewRegistry(Config{})
		token, entry, err := registry.Register(Request{TurnID: "turn-cancel"}, time.Now().Add(time.Second))
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err = registry.Wait(ctx, entry)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("wait error = %v", err)
		}
		if err := registry.Notify(token, "igr_cancel", StatusSucceeded); !errors.Is(err, ErrUnknownToken) {
			t.Fatalf("late notification error = %v", err)
		}
	})

	t.Run("caps", func(t *testing.T) {
		cfg := Config{MaxPendingGlobal: 2, MaxPendingPerUser: 1, MaxPendingPerTurn: 1}
		registry := NewRegistry(cfg)
		firstScope := Request{UserID: "user-caps", TurnID: "turn-a"}
		firstToken, _, err := registry.Register(firstScope, time.Now().Add(time.Second))
		if err != nil {
			t.Fatal(err)
		}
		_, _, err = registry.Register(Request{UserID: "user-caps", TurnID: "turn-b"}, time.Now().Add(time.Second))
		var limitErr *PendingLimitError
		if !errors.As(err, &limitErr) || limitErr.Scope != "user" || !errors.Is(err, ErrPendingLimit) {
			t.Fatalf("per-user cap error = %v", err)
		}
		_, _, err = registry.Register(Request{UserID: "other-user", TurnID: "turn-b"}, time.Now().Add(time.Second))
		if err != nil {
			t.Fatal(err)
		}
		_, _, err = registry.Register(Request{UserID: "third-user", TurnID: "turn-c"}, time.Now().Add(time.Second))
		if !errors.As(err, &limitErr) || limitErr.Scope != "global" {
			t.Fatalf("global cap error = %v", err)
		}
		registry.Cancel(firstScope)
		if err := registry.Notify(firstToken, "igr_late", StatusSucceeded); !errors.Is(err, ErrUnknownToken) {
			t.Fatalf("cancelled token error = %v", err)
		}
	})
}

func TestConfigFromEnvAndValidation(t *testing.T) {
	t.Setenv("IMAGE_CONTROL_PLANE_BASE_URL", "https://control.example")
	t.Setenv("IMAGE_WEBHOOK_PUBLIC_BASE_URL", "https://gateway.example")
	t.Setenv("IMAGE_DEFAULT_MODEL", "model/default")
	t.Setenv("IMAGE_GENERATION_TIMEOUT", "2s")
	t.Setenv("IMAGE_MAX_FILE_BYTES", "1234")
	t.Setenv("IMAGE_MAX_PENDING_GLOBAL", "8")
	t.Setenv("IMAGE_MAX_PENDING_PER_USER", "3")
	t.Setenv("IMAGE_MAX_PENDING_PER_TURN", "2")
	cfg := ConfigFromEnv()
	if cfg.DefaultModel != "model/default" || cfg.Timeout != 2*time.Second || cfg.MaxFileBytes != 1234 || cfg.MaxPendingGlobal != 8 || cfg.MaxPendingPerUser != 3 || cfg.MaxPendingPerTurn != 2 {
		t.Fatalf("config from env = %+v", cfg)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	cfg.ControlPlaneBaseURL = "ftp://control.example"
	if err := cfg.Validate(); err == nil {
		t.Fatal("invalid scheme accepted")
	}
}

func TestClientModels(t *testing.T) {
	var gotAuthorization string
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodGet || request.URL.Path != "/api/v1/images/models" {
			http.NotFound(writer, request)
			return
		}
		gotAuthorization = request.Header.Get("Authorization")
		writer.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(writer, `{"data":[{"model":"model/first"},{"model":"model/second"},{"model":"model/first"},{"model":""},{"model":"model/third"}]}`)
	}))
	defer server.Close()

	models, err := NewClient(Config{ControlPlaneBaseURL: server.URL, WebhookPublicBaseURL: server.URL}).Models(context.Background(), "api-key")
	if err != nil {
		t.Fatal(err)
	}
	if gotAuthorization != "Bearer api-key" {
		t.Fatalf("models authorization = %q", gotAuthorization)
	}
	want := []string{"model/first", "model/second", "model/third"}
	if !equalStrings(models, want) {
		t.Fatalf("models = %#v, want %#v", models, want)
	}
}

func TestUnknownModelErrorCapsValidModels(t *testing.T) {
	valid := make([]string, 17)
	for index := range valid {
		valid[index] = "model/" + string(rune('a'+index))
	}
	err := (&UnknownModelError{Requested: "model/missing", Valid: valid}).Error()
	want := `unknown image model "model/missing". valid models: model/a, model/b, model/c, model/d, model/e, model/f, model/g, model/h, model/i, model/j, model/k, model/l, model/m, model/n, model/o, ...`
	if err != want {
		t.Fatalf("UnknownModelError.Error() = %q, want %q", err, want)
	}
}

func TestServiceResolveModelConfiguredDefault(t *testing.T) {
	resetImageModelCatalog(t)

	service := NewService(Config{DefaultModel: "model/configured"})
	model, err := service.resolveModel(context.Background(), "api-key", "")
	if err != nil {
		t.Fatal(err)
	}
	if model != "model/configured" {
		t.Fatalf("resolved model = %q, want configured default", model)
	}
}

func TestServiceResolveModelUsesFirstCatalogEntry(t *testing.T) {
	resetImageModelCatalog(t)
	server := catalogServer(t, http.StatusOK, `{"data":[{"model":"model/first"},{"model":"model/second"}]}`)
	defer server.Close()

	service := NewService(Config{ControlPlaneBaseURL: server.URL, WebhookPublicBaseURL: server.URL})
	model, err := service.resolveModel(context.Background(), "api-key", "")
	if err != nil {
		t.Fatal(err)
	}
	if model != "model/first" {
		t.Fatalf("resolved model = %q, want first catalog model", model)
	}
}

func TestServiceResolveModelRejectsUnknownModel(t *testing.T) {
	resetImageModelCatalog(t)
	server := catalogServer(t, http.StatusOK, `{"data":[{"model":"model/one"},{"model":"model/two"}]}`)
	defer server.Close()

	service := NewService(Config{ControlPlaneBaseURL: server.URL, WebhookPublicBaseURL: server.URL})
	_, err := service.resolveModel(context.Background(), "api-key", "model/missing")
	var unknownErr *UnknownModelError
	if !errors.As(err, &unknownErr) || unknownErr == nil {
		t.Fatalf("resolveModel() error = %v, want UnknownModelError", err)
	}
	if unknownErr.Requested != "model/missing" || !equalStrings(unknownErr.Valid, []string{"model/one", "model/two"}) {
		t.Fatalf("unknown model error = %+v", unknownErr)
	}
	wantMessage := `unknown image model "model/missing". valid models: model/one, model/two`
	if err.Error() != wantMessage {
		t.Fatalf("unknown model message = %q, want %q", err, wantMessage)
	}
}

func TestServiceResolveModelFailsOpenForExplicitModelWhenCatalogUnavailable(t *testing.T) {
	resetImageModelCatalog(t)
	server := catalogServer(t, http.StatusServiceUnavailable, `{"error":"catalog unavailable"}`)
	defer server.Close()

	service := NewService(Config{ControlPlaneBaseURL: server.URL, WebhookPublicBaseURL: server.URL})
	model, err := service.resolveModel(context.Background(), "api-key", "model/explicit")
	if err != nil {
		t.Fatal(err)
	}
	if model != "model/explicit" {
		t.Fatalf("resolved model = %q, want explicit model", model)
	}
}

func TestServiceGenerateRejectsUnknownModelBeforeRegistering(t *testing.T) {
	resetImageModelCatalog(t)
	var submitCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch {
		case request.Method == http.MethodGet && request.URL.Path == "/api/v1/images/models":
			_, _ = io.WriteString(writer, `{"data":[{"model":"model/valid"}]}`)
		case request.Method == http.MethodPost && request.URL.Path == "/api/v1/images/generations":
			submitCalls.Add(1)
			writer.WriteHeader(http.StatusAccepted)
			_, _ = io.WriteString(writer, `{"data":{"id":"igr_unexpected"}}`)
		default:
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()

	service := NewService(Config{ControlPlaneBaseURL: server.URL, WebhookPublicBaseURL: server.URL})
	_, err := service.Generate(context.Background(), "api-key", Request{
		UserID: "user-1",
		TurnID: "turn-1",
		Model:  "model/invalid",
		Prompt: "draw a landscape",
	}, fakesystem.NewMemory("workspace-1"))
	var unknownErr *UnknownModelError
	if !errors.As(err, &unknownErr) || unknownErr == nil {
		t.Fatalf("Generate() error = %v, want UnknownModelError", err)
	}
	if calls := submitCalls.Load(); calls != 0 {
		t.Fatalf("submit calls = %d, want 0", calls)
	}
	service.registry.mu.Lock()
	active := service.registry.activeGlobal
	entries := len(service.registry.entries)
	service.registry.mu.Unlock()
	if active != 0 || entries != 0 {
		t.Fatalf("registry after invalid model = active %d, entries %d, want 0/0", active, entries)
	}
}

func TestClientSubmitAndStatus(t *testing.T) {
	var gotAuthorization string
	var gotPayload map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		gotAuthorization = request.Header.Get("Authorization")
		if request.URL.Path == "/api/v1/images/generations" && request.Method == http.MethodPost {
			if err := json.NewDecoder(request.Body).Decode(&gotPayload); err != nil {
				t.Errorf("decode submit body: %v", err)
			}
			writer.Header().Set("Content-Type", "application/json")
			writer.WriteHeader(http.StatusAccepted)
			_, _ = io.WriteString(writer, `{"data":{"id":"igr_submit","status":"accepted"}}`)
			return
		}
		if request.URL.Path == "/api/v1/images/generations/igr_status" {
			writer.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(writer, `{"data":{"id":"igr_status","status":"succeeded","result":{"images":[{"source_url":"/api/v1/artifacts/download?path=generated%2Figr_status%2Fimage.png","mime_type":"image/png"}]},"completed_at":"2026-08-29T12:00:00Z"}}`)
			return
		}
		http.NotFound(writer, request)
	}))
	defer server.Close()

	client := NewClient(Config{ControlPlaneBaseURL: server.URL, WebhookPublicBaseURL: server.URL})
	generationID, err := client.Submit(context.Background(), "api-key", Request{
		Model:       "model/name",
		Prompt:      "a prompt",
		Resolution:  "1k",
		Width:       1024,
		Height:      768,
		AspectRatio: "4:3",
		Format:      "png",
		Quality:     80,
	})
	if err != nil {
		t.Fatal(err)
	}
	if generationID != "igr_submit" || gotAuthorization != "Bearer api-key" {
		t.Fatalf("submit id/auth = %q/%q", generationID, gotAuthorization)
	}
	if gotPayload["webhook_url"] != server.URL+"/api/v1/webhooks/image-generations/api-key" {
		t.Fatalf("webhook_url = %v", gotPayload["webhook_url"])
	}
	if gotPayload["model"] != "model/name" || gotPayload["prompt"] != "a prompt" || gotPayload["resolution"] != "1k" || gotPayload["aspect_ratio"] != "4:3" || gotPayload["format"] != "png" || gotPayload["quality"] != float64(80) {
		t.Fatalf("submit payload = %#v", gotPayload)
	}
	dimensions, ok := gotPayload["dimensions"].(map[string]any)
	if !ok || dimensions["width"] != float64(1024) || dimensions["height"] != float64(768) {
		t.Fatalf("dimensions = %#v", gotPayload["dimensions"])
	}
	status, err := client.Status(context.Background(), "api-key", "igr_status")
	if err != nil {
		t.Fatal(err)
	}
	if status.Status != StatusSucceeded || status.ID != "igr_status" || status.CompletedAt.IsZero() {
		t.Fatalf("status = %+v", status)
	}
	if status.CostUSD != 0 || status.PriceCurrency != "" {
		t.Fatalf("status price = %.6f/%q, want 0/empty when price is absent", status.CostUSD, status.PriceCurrency)
	}
	if got := status.ImageURLs(); len(got) != 1 || !strings.HasPrefix(got[0], "/api/v1/artifacts/download") {
		t.Fatalf("image urls = %#v", got)
	}
}

func TestStatusImageSourcesPreferSignedDownloadURL(t *testing.T) {
	const signedURL = "/api/v1/artifacts/download?path=generated%2Figr_status%2Fimage.png&expires=1788000000&signature=signed-status"
	const publicURL = "https://public.example.com/storage/generated/igr_status/image.png"
	status := StatusResponse{
		Result: map[string]any{
			"images": []any{
				map[string]any{"source_url": "https://public.example.com/provider/image.png"},
			},
		},
		Files: []any{
			map[string]any{
				"path":         "generated/igr_status/image.png",
				"public_url":   publicURL,
				"download_url": signedURL,
			},
		},
	}
	sources := status.ImageSources()
	if len(sources) != 1 || sources[0].URL != signedURL {
		t.Fatalf("image sources = %#v, want signed download URL", sources)
	}
	if got := status.ImageURLs(); len(got) != 1 || got[0] != signedURL {
		t.Fatalf("image URLs = %#v, want signed download URL", got)
	}

	var gotPath, gotQuery string
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		gotPath = request.URL.Path
		gotQuery = request.URL.RawQuery
		if request.URL.Path != "/api/v1/artifacts/download" {
			http.NotFound(writer, request)
			return
		}
		_, _ = writer.Write(pngBytes())
	}))
	defer server.Close()
	client := NewClient(Config{ControlPlaneBaseURL: server.URL, WebhookPublicBaseURL: server.URL})
	if _, _, err := client.Download(context.Background(), "api-key", sources[0].URL); err != nil {
		t.Fatal(err)
	}
	if gotPath != "/api/v1/artifacts/download" {
		t.Fatalf("download path = %q", gotPath)
	}
	if gotQuery != "path=generated%2Figr_status%2Fimage.png&expires=1788000000&signature=signed-status" {
		t.Fatalf("download query = %q", gotQuery)
	}
}

func TestClientDownloadOriginSizeAndMagic(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		_, _ = writer.Write(pngBytes())
	}))
	defer other.Close()
	var servedPath atomic.Value
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		servedPath.Store(request.URL.Path)
		switch request.URL.Path {
		case "/png":
			_, _ = writer.Write(pngBytes())
		case "/jpeg":
			_, _ = writer.Write([]byte{0xff, 0xd8, 0xff, 0xd9})
		case "/webp":
			_, _ = writer.Write([]byte("RIFF1234WEBP"))
		case "/svg":
			writer.Header().Set("Content-Type", "image/svg+xml")
			_, _ = writer.Write([]byte("<?xml version=\"1.0\"?><svg></svg>"))
		case "/large":
			_, _ = writer.Write([]byte(strings.Repeat("x", 65)))
		case "/bad":
			_, _ = writer.Write([]byte("not an image"))
		default:
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()
	client := NewClient(Config{ControlPlaneBaseURL: server.URL, WebhookPublicBaseURL: server.URL, MaxFileBytes: 64})
	cases := []struct {
		name      string
		path      string
		mediaType string
	}{
		{name: "png", path: "/png", mediaType: "image/png"},
		{name: "jpeg", path: "/jpeg", mediaType: "image/jpeg"},
		{name: "webp", path: "/webp", mediaType: "image/webp"},
		{name: "svg", path: "/svg", mediaType: "image/svg+xml"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			data, mediaType, err := client.Download(context.Background(), "api-key", testCase.path)
			if err != nil {
				t.Fatal(err)
			}
			if len(data) == 0 || mediaType != testCase.mediaType {
				t.Fatalf("download = %d bytes, %q", len(data), mediaType)
			}
		})
	}
	if _, _, err := client.Download(context.Background(), "api-key", other.URL+"/png"); err == nil || !strings.Contains(err.Error(), "outside") {
		t.Fatalf("external origin error = %v", err)
	}
	if _, _, err := client.Download(context.Background(), "api-key", "/large"); err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("size error = %v", err)
	}
	if _, _, err := client.Download(context.Background(), "api-key", "/bad"); err == nil || !strings.Contains(err.Error(), "supported image") {
		t.Fatalf("magic error = %v", err)
	}
	if got := servedPath.Load(); got == nil || got.(string) != "/bad" {
		t.Fatalf("last served path = %v", got)
	}
}

func TestClientDownloadNormalizesGeneratedSources(t *testing.T) {
	var originCalls, foreignCalls atomic.Int32
	origin := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		originCalls.Add(1)
		switch request.URL.Path {
		case "/storage/generated/a/b.png", "/storage/generated/x.png":
			_, _ = writer.Write(pngBytes())
		default:
			http.NotFound(writer, request)
		}
	}))
	defer origin.Close()
	foreign := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		foreignCalls.Add(1)
		_, _ = writer.Write(pngBytes())
	}))
	defer foreign.Close()

	client := NewClient(Config{ControlPlaneBaseURL: origin.URL, WebhookPublicBaseURL: origin.URL})
	if _, _, err := client.Download(context.Background(), "api-key", foreign.URL+"/storage/generated/a/b.png?ignored=query#ignored-fragment"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := client.Download(context.Background(), "api-key", "generated/x.png"); err != nil {
		t.Fatal(err)
	}
	if got := originCalls.Load(); got != 2 {
		t.Fatalf("origin calls = %d, want 2", got)
	}
	if got := foreignCalls.Load(); got != 0 {
		t.Fatalf("foreign calls = %d, want 0", got)
	}

	for _, source := range []string{
		"generated/../secret.png",
		foreign.URL + "/storage/generated/../secret.png",
		"/storage/generated/../secret.png",
	} {
		if _, _, err := client.Download(context.Background(), "api-key", source); err == nil || !strings.Contains(err.Error(), "invalid control-plane artifact path") {
			t.Fatalf("source %q error = %v, want invalid artifact path", source, err)
		}
	}
	if _, _, err := client.Download(context.Background(), "api-key", foreign.URL+"/provider/image.png"); err == nil || !strings.Contains(err.Error(), "outside the configured control-plane origin") {
		t.Fatalf("foreign non-storage source error = %v", err)
	}
	if got := foreignCalls.Load(); got != 0 {
		t.Fatalf("foreign calls after SSRF checks = %d, want 0", got)
	}
}

func TestServiceGenerateHappyPathAndSidecar(t *testing.T) {
	resetImageModelCatalog(t)
	var service *Service
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch {
		case request.Method == http.MethodGet && request.URL.Path == "/api/v1/images/models":
			_, _ = io.WriteString(writer, `{"data":[{"model":"model/default"}]}`)
		case request.Method == http.MethodPost && request.URL.Path == "/api/v1/images/generations":
			var payload struct {
				WebhookURL string `json:"webhook_url"`
			}
			if err := json.NewDecoder(request.Body).Decode(&payload); err != nil {
				t.Errorf("decode payload: %v", err)
			}
			callback, err := url.Parse(payload.WebhookURL)
			if err != nil {
				t.Errorf("parse callback: %v", err)
			} else {
				callbackToken := path.Base(callback.Path)
				go func() {
					if notifyErr := service.Notify(callbackToken, "igr_service", StatusSucceeded); notifyErr != nil {
						t.Errorf("notify: %v", notifyErr)
					}
				}()
			}
			writer.WriteHeader(http.StatusAccepted)
			_, _ = io.WriteString(writer, `{"data":{"id":"igr_service","status":"accepted"}}`)
		case request.Method == http.MethodGet && request.URL.Path == "/api/v1/images/generations/igr_service":
			_, _ = io.WriteString(writer, `{"data":{"id":"igr_service","status":"succeeded","result":{"images":[{"source_url":"/image.png","mime_type":"image/png"}]},"price":{"amount":"0.003900","currency":"USD","source":"provider"}}}`)
		case request.Method == http.MethodGet && request.URL.Path == "/image.png":
			_, _ = writer.Write(pngBytes())
		default:
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()
	fs := fakesystem.NewMemory("workspace-1")
	service = NewService(Config{ControlPlaneBaseURL: server.URL, WebhookPublicBaseURL: server.URL, Timeout: time.Second})
	result, err := service.Generate(context.Background(), "caller-key", Request{UserID: "user-1", WorkspaceID: "workspace-1", ChatID: "chat-1", TurnID: "turn-1", OutputName: "render.png"}, fs)
	if err != nil {
		t.Fatal(err)
	}
	if result.GenerationID != "igr_service" || len(result.Artifacts) != 1 {
		t.Fatalf("result = %+v", result)
	}
	if result.CostUSD != 0.0039 {
		t.Fatalf("result cost = %.6f, want 0.0039", result.CostUSD)
	}
	artifact := result.Artifacts[0]
	if !strings.HasPrefix(artifact.ID, "art_") || artifact.Path != "/artifact/"+artifact.ID+"/render.png" || artifact.MediaType != "image/png" || artifact.Size != int64(len(pngBytes())) {
		t.Fatalf("artifact = %+v", artifact)
	}
	snapshot := fs.Snapshot()
	image := snapshot[artifact.Path]
	if string(image) != string(pngBytes()) {
		t.Fatalf("stored image = %v", image)
	}
	sidecarPath := "/artifact/" + artifact.ID + "/artifact.json"
	var sidecar map[string]any
	if err := json.Unmarshal(snapshot[sidecarPath], &sidecar); err != nil {
		t.Fatal(err)
	}
	if sidecar["schema_version"] != float64(1) || sidecar["artifact_id"] != artifact.ID || sidecar["name"] != artifact.Name || sidecar["path"] != artifact.Path || sidecar["media_type"] != artifact.MediaType || sidecar["size"] != float64(artifact.Size) || sidecar["sha256"] != hex.EncodeToString(func() []byte { digest := sha256.Sum256(pngBytes()); return digest[:] }()) {
		t.Fatalf("sidecar = %#v", sidecar)
	}
	source, ok := sidecar["source"].(map[string]any)
	if !ok || source["type"] != "image_generation" || source["generation_id"] != "igr_service" {
		t.Fatalf("sidecar source = %#v", sidecar["source"])
	}
}

func TestServiceGeneratePrefersSignedFileDownloadURL(t *testing.T) {
	resetImageModelCatalog(t)
	const signedURL = "/api/v1/artifacts/download?path=generated%2Figr_signed%2Fimage.png&expires=1788000000&signature=signed-service"
	var service *Service
	var gotDownloadPath, gotDownloadQuery atomic.Value
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch {
		case request.Method == http.MethodGet && request.URL.Path == "/api/v1/images/models":
			_, _ = io.WriteString(writer, `{"data":[{"model":"model/default"}]}`)
		case request.Method == http.MethodPost && request.URL.Path == "/api/v1/images/generations":
			var payload struct {
				WebhookURL string `json:"webhook_url"`
			}
			if err := json.NewDecoder(request.Body).Decode(&payload); err != nil {
				t.Errorf("decode payload: %v", err)
			}
			callback, err := url.Parse(payload.WebhookURL)
			if err != nil {
				t.Errorf("parse callback: %v", err)
			} else {
				go func() {
					if notifyErr := service.Notify(path.Base(callback.Path), "igr_signed", StatusSucceeded); notifyErr != nil {
						t.Errorf("notify: %v", notifyErr)
					}
				}()
			}
			writer.WriteHeader(http.StatusAccepted)
			_, _ = io.WriteString(writer, `{"data":{"id":"igr_signed","status":"accepted"}}`)
		case request.Method == http.MethodGet && request.URL.Path == "/api/v1/images/generations/igr_signed":
			_, _ = io.WriteString(writer, `{"data":{"id":"igr_signed","status":"succeeded","result":{"images":[{"source_url":"https://public.example.com/provider/image.png","mime_type":"image/png"}]},"files":[{"path":"generated/igr_signed/image.png","public_url":"https://public.example.com/storage/generated/igr_signed/image.png","download_url":"`+signedURL+`"}]}}`)
		case request.Method == http.MethodGet && request.URL.Path == "/api/v1/artifacts/download":
			gotDownloadPath.Store(request.URL.Path)
			gotDownloadQuery.Store(request.URL.RawQuery)
			_, _ = writer.Write(pngBytes())
		default:
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()

	service = NewService(Config{ControlPlaneBaseURL: server.URL, WebhookPublicBaseURL: server.URL, Timeout: time.Second})
	fs := fakesystem.NewMemory("workspace-1")
	result, err := service.Generate(context.Background(), "caller-key", Request{
		UserID:      "user-1",
		WorkspaceID: "workspace-1",
		ChatID:      "chat-1",
		TurnID:      "turn-1",
		OutputName:  "signed.png",
	}, fs)
	if err != nil {
		t.Fatal(err)
	}
	if result.GenerationID != "igr_signed" || len(result.Artifacts) != 1 {
		t.Fatalf("result = %+v", result)
	}
	if got, ok := gotDownloadPath.Load().(string); !ok || got != "/api/v1/artifacts/download" {
		t.Fatalf("download path = %v", gotDownloadPath.Load())
	}
	if got, ok := gotDownloadQuery.Load().(string); !ok || got != "path=generated%2Figr_signed%2Fimage.png&expires=1788000000&signature=signed-service" {
		t.Fatalf("download query = %v", gotDownloadQuery.Load())
	}
	artifact := result.Artifacts[0]
	if got := fs.Snapshot()[artifact.Path]; string(got) != string(pngBytes()) {
		t.Fatalf("stored image = %v", got)
	}
}

func TestServiceFailureTimeoutAndCancellation(t *testing.T) {
	t.Run("failed", func(t *testing.T) {
		var service *Service
		server := generationServer(t, func(callbackToken string) {
			go func() { _ = service.Notify(callbackToken, "igr_failed", StatusFailed) }()
		}, `{"data":{"id":"igr_failed","status":"failed","error":{"code":"provider_failed"}}}`)
		defer server.Close()
		service = NewService(Config{ControlPlaneBaseURL: server.URL, WebhookPublicBaseURL: server.URL, Timeout: time.Second})
		_, err := service.Generate(context.Background(), "caller-key", Request{TurnID: "turn-failed"}, fakesystem.NewMemory("workspace"))
		var generationErr *GenerationError
		if !errors.As(err, &generationErr) || generationErr.Status != StatusFailed || generationErr.GenerationID != "igr_failed" {
			t.Fatalf("failure = %v", err)
		}
	})

	t.Run("terminal fallback", func(t *testing.T) {
		server := generationServer(t, nil, `{"data":{"id":"igr_fallback","status":"succeeded","result":{"images":[{"url":"/fallback.png"}]}}}`)
		defer server.Close()
		service := NewService(Config{ControlPlaneBaseURL: server.URL, WebhookPublicBaseURL: server.URL, Timeout: 15 * time.Millisecond})
		_, err := service.Generate(context.Background(), "caller-key", Request{TurnID: "turn-fallback"}, fakesystem.NewMemory("workspace"))
		if err != nil {
			t.Fatal(err)
		}
	})

	t.Run("nonterminal timeout", func(t *testing.T) {
		server := generationServer(t, nil, `{"data":{"id":"igr_pending","status":"processing"}}`)
		defer server.Close()
		service := NewService(Config{ControlPlaneBaseURL: server.URL, WebhookPublicBaseURL: server.URL, Timeout: 15 * time.Millisecond})
		_, err := service.Generate(context.Background(), "caller-key", Request{TurnID: "turn-pending"}, fakesystem.NewMemory("workspace"))
		var timeoutErr *ImageGenerationTimeoutError
		if !errors.As(err, &timeoutErr) || timeoutErr.GenerationID != "igr_failed" || !errors.Is(err, ErrTimeout) {
			t.Fatalf("timeout = %v", err)
		}
	})

	t.Run("cancellation", func(t *testing.T) {
		accepted := make(chan struct{})
		server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			if request.Method == http.MethodGet && request.URL.Path == "/api/v1/images/models" {
				_, _ = io.WriteString(writer, `{"data":[{"model":"model/default"}]}`)
				return
			}
			if request.Method == http.MethodPost {
				writer.WriteHeader(http.StatusAccepted)
				_, _ = io.WriteString(writer, `{"data":{"id":"igr_cancel_service","status":"accepted"}}`)
				close(accepted)
				return
			}
			http.NotFound(writer, request)
		}))
		defer server.Close()
		service := NewService(Config{ControlPlaneBaseURL: server.URL, WebhookPublicBaseURL: server.URL, Timeout: time.Second})
		ctx, cancel := context.WithCancel(context.Background())
		result := make(chan error, 1)
		go func() {
			_, err := service.Generate(ctx, "caller-key", Request{TurnID: "turn-cancel-service"}, fakesystem.NewMemory("workspace"))
			result <- err
		}()
		select {
		case <-accepted:
		case <-time.After(time.Second):
			t.Fatal("submit did not complete")
		}
		cancel()
		select {
		case err := <-result:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("cancellation = %v", err)
			}
		case <-time.After(time.Second):
			t.Fatal("cancelled generation did not return")
		}
	})
}

func TestDecodeStatusPrice(t *testing.T) {
	cases := []struct {
		name     string
		body     string
		wantCost float64
		currency string
	}{
		{
			name:     "price",
			body:     `{"id":"igr_price","status":"succeeded","price":{"amount":"0.003900","currency":"USD","source":"provider"}}`,
			wantCost: 0.0039,
			currency: "USD",
		},
		{
			name: "missing price",
			body: `{"id":"igr_no_price","status":"succeeded"}`,
		},
		{
			name:     "malformed amount",
			body:     `{"id":"igr_bad_price","status":"succeeded","price":{"amount":"not-a-number","currency":"USD"}}`,
			currency: "USD",
		},
		{
			name: "malformed object",
			body: `{"id":"igr_bad_object","status":"succeeded","price":"0.003900"}`,
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			status, err := decodeStatusResponse([]byte(testCase.body))
			if err != nil {
				t.Fatal(err)
			}
			if status.CostUSD != testCase.wantCost || status.PriceCurrency != testCase.currency {
				t.Fatalf("status price = %.6f/%q, want %.6f/%q", status.CostUSD, status.PriceCurrency, testCase.wantCost, testCase.currency)
			}
		})
	}
}

func TestServiceGenerateRequiresFilesystem(t *testing.T) {
	service := NewService(Config{})
	_, err := service.Generate(context.Background(), "caller-key", Request{TurnID: "turn-no-filesystem"}, nil)
	if err == nil || !strings.Contains(err.Error(), "filesystem is required") {
		t.Fatalf("Generate() error = %v, want filesystem-required error", err)
	}
}

func generationServer(t *testing.T, notify func(string), statusBody string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch {
		case request.Method == http.MethodGet && request.URL.Path == "/api/v1/images/models":
			_, _ = io.WriteString(writer, `{"data":[{"model":"model/default"}]}`)
		case request.Method == http.MethodPost && request.URL.Path == "/api/v1/images/generations":
			var payload struct {
				WebhookURL string `json:"webhook_url"`
			}
			if err := json.NewDecoder(request.Body).Decode(&payload); err != nil {
				t.Errorf("decode submit: %v", err)
			}
			if notify != nil {
				parsed, err := url.Parse(payload.WebhookURL)
				if err != nil {
					t.Errorf("parse callback: %v", err)
				} else {
					notify(path.Base(parsed.Path))
				}
			}
			writer.WriteHeader(http.StatusAccepted)
			_, _ = io.WriteString(writer, `{"data":{"id":"igr_failed","status":"accepted"}}`)
		case request.Method == http.MethodGet && strings.HasPrefix(request.URL.Path, "/api/v1/images/generations/"):
			writer.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(writer, statusBody)
		case request.Method == http.MethodGet:
			_, _ = writer.Write(pngBytes())
		default:
			http.NotFound(writer, request)
		}
	}))
}

func pngBytes() []byte {
	return []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}
}

func equalStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

func catalogServer(t *testing.T, status int, body string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodGet || request.URL.Path != "/api/v1/images/models" {
			http.NotFound(writer, request)
			return
		}
		writer.Header().Set("Content-Type", "application/json")
		writer.WriteHeader(status)
		_, _ = io.WriteString(writer, body)
	}))
}

func resetImageModelCatalog(t *testing.T) {
	t.Helper()
	clear := func() {
		imageCatalogMu.Lock()
		imageCatalog = nil
		imageCatalogFetchedAt = time.Time{}
		imageCatalogMu.Unlock()
	}
	clear()
	t.Cleanup(clear)
}
