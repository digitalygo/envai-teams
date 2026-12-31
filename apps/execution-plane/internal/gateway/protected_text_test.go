package gateway

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type gatewayFakePIIStore struct{}

func (gatewayFakePIIStore) Begin(context.Context, pii.Scope, pii.Claim, map[string]string) (pii.Snapshot, error) {
	return pii.Snapshot{}, pii.ErrNotFound
}

func (gatewayFakePIIStore) Save(context.Context, pii.Scope, pii.Claim, pii.Snapshot, map[string]string, map[string]string) (pii.Snapshot, error) {
	return pii.Snapshot{}, pii.ErrNotFound
}

func (gatewayFakePIIStore) SaveFiles(context.Context, pii.Scope, pii.Claim, pii.Snapshot, map[string]string, map[string]string) (pii.Snapshot, error) {
	return pii.Snapshot{}, pii.ErrNotFound
}

func (gatewayFakePIIStore) Recover(context.Context, pii.Scope, string) (pii.Snapshot, error) {
	return pii.Snapshot{}, pii.ErrNotFound
}

func (gatewayFakePIIStore) Fork(context.Context, pii.Scope, pii.Scope) (pii.Snapshot, error) {
	return pii.Snapshot{}, pii.ErrNotFound
}

func gatewayProtectedService(t *testing.T, withFiles bool) *pii.Service {
	t.Helper()
	textClient, err := pii.NewClient(pii.ClientConfig{BaseURL: "http://127.0.0.1:5005", Token: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	var fileAnalyzer pii.FileAnalyzer
	if withFiles {
		fileClient, err := pii.NewFileClient(pii.ClientConfig{BaseURL: "http://127.0.0.1:5005", Token: "fixture", PinnedIP: "127.0.0.1"})
		if err != nil {
			t.Fatal(err)
		}
		fileAnalyzer = fileClient
	}
	service, err := pii.NewServiceWithFileAnalyzer(textClient, fileAnalyzer, gatewayFakePIIStore{})
	if err != nil {
		t.Fatal(err)
	}
	return service
}

func protectedPrepareResolver() attachmentPrepareFunc {
	return attachmentPrepareFunc(func(_ context.Context, r attachments.Request) (attachments.Prepared, error) {
		return attachments.Prepared{ProjectID: r.ProjectID, APIKeyID: r.APIKeyID, Anonymize: r.Anonymize, InputID: "input", TurnID: "cmpl_protected", Message: r.Message, Input: r.Message, Manifest: []attachments.Manifest{{ID: "file", Name: "report.pdf", MIME: "application/pdf", Mode: "protected_text", Revision: 1, SHA256: strings.Repeat("a", 64), Bytes: 100}}, Accepted: true}, nil
	})
}

func TestCapabilitiesAdvertiseProtectedTextOnlyWhenUsable(t *testing.T) {
	for _, tc := range []struct {
		name        string
		protected   string
		attachments string
		service     *pii.Service
		resolver    attachments.Resolver
		target      string
		want        bool
	}{
		{name: "usable_v3", protected: "true", attachments: "true", service: gatewayProtectedService(t, true), resolver: protectedPrepareResolver(), target: "/api/v1/atp/v3/capabilities", want: true},
		{name: "usable_v2", protected: "true", attachments: "true", service: gatewayProtectedService(t, true), resolver: protectedPrepareResolver(), target: "/api/v1/capabilities", want: false},
		{name: "flag_off", protected: "false", attachments: "true", service: gatewayProtectedService(t, true), resolver: protectedPrepareResolver(), target: "/api/v1/atp/v3/capabilities", want: false},
		{name: "attachments_off", protected: "true", attachments: "false", service: gatewayProtectedService(t, true), resolver: protectedPrepareResolver(), target: "/api/v1/atp/v3/capabilities", want: false},
		{name: "no_file_analyzer", protected: "true", attachments: "true", service: gatewayProtectedService(t, false), resolver: protectedPrepareResolver(), target: "/api/v1/atp/v3/capabilities", want: false},
		{name: "no_service", protected: "true", attachments: "true", service: nil, resolver: protectedPrepareResolver(), target: "/api/v1/atp/v3/capabilities", want: false},
		{name: "no_resolver", protected: "true", attachments: "true", service: gatewayProtectedService(t, true), resolver: nil, target: "/api/v1/atp/v3/capabilities", want: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("CHAT_PROTECTED_TEXT_ATTACHMENTS_ENABLED", tc.protected)
			t.Setenv("CHAT_ATTACHMENTS_ENABLED", tc.attachments)
			current := &api{piiService: tc.service, attachments: tc.resolver}
			recorder := httptest.NewRecorder()
			current.capabilities(recorder, v3TestRequest(http.MethodGet, tc.target, nil))
			var response CapabilitiesResponse
			if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
				t.Fatal(err)
			}
			got := slices.Contains(response.Features, "chat_attachment_protected_text")
			if got != tc.want {
				t.Fatalf("protected advertised = %v, want %v: %+v", got, tc.want, response)
			}
		})
	}
}

func TestMessagesRejectProtectedWhenCapabilityOff(t *testing.T) {
	t.Setenv("CHAT_PROTECTED_TEXT_ATTACHMENTS_ENABLED", "false")
	t.Setenv("CHAT_ATTACHMENTS_ENABLED", "true")
	current, _, _ := newToolAPI(t, time.Hour)
	current.attachments = protectedPrepareResolver()
	current.piiService = gatewayProtectedService(t, true)
	router := chi.NewRouter()
	router.Post("/api/v1/atp/v3/chats/{chat_id}/messages", current.messagesChat)
	request := v3TestRequest(http.MethodPost, "/api/v1/atp/v3/chats/cht_1/messages", strings.NewReader(`{"message":"read","attachment_ids":["file"],"anonymize":true}`))
	request = request.WithContext(auth.WithIdentity(context.Background(), auth.Identity{ProjectID: "prj_test", KeyID: "key_test"}))
	request.Header.Set("Idempotency-Key", "stable")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusUnprocessableEntity || !strings.Contains(response.Body.String(), "protected_text_attachments_unavailable") {
		t.Fatalf("status=%d body=%s, want protected unavailable", response.Code, response.Body.String())
	}
}

func TestMessagesRejectProtectedWithoutAnonymizeWhenUsable(t *testing.T) {
	t.Setenv("CHAT_PROTECTED_TEXT_ATTACHMENTS_ENABLED", "true")
	t.Setenv("CHAT_ATTACHMENTS_ENABLED", "true")
	current, _, _ := newToolAPI(t, time.Hour)
	current.attachments = protectedPrepareResolver()
	current.piiService = gatewayProtectedService(t, true)
	router := chi.NewRouter()
	router.Post("/api/v1/atp/v3/chats/{chat_id}/messages", current.messagesChat)
	request := v3TestRequest(http.MethodPost, "/api/v1/atp/v3/chats/cht_1/messages", strings.NewReader(`{"message":"read","attachment_ids":["file"]}`))
	request = request.WithContext(auth.WithIdentity(context.Background(), auth.Identity{ProjectID: "prj_test", KeyID: "key_test"}))
	request.Header.Set("Idempotency-Key", "stable")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusUnprocessableEntity || !strings.Contains(response.Body.String(), "attachment_anonymization_unsupported") {
		t.Fatalf("status=%d body=%s, want requires anonymize", response.Code, response.Body.String())
	}
}

func TestMessagesAcceptProtectedReplayWhenUsable(t *testing.T) {
	t.Setenv("CHAT_PROTECTED_TEXT_ATTACHMENTS_ENABLED", "true")
	t.Setenv("CHAT_ATTACHMENTS_ENABLED", "true")
	current, _, _ := newToolAPI(t, time.Hour)
	current.attachments = protectedPrepareResolver()
	current.piiService = gatewayProtectedService(t, true)
	router := chi.NewRouter()
	router.Post("/api/v1/atp/v3/chats/{chat_id}/messages", current.messagesChat)
	request := v3TestRequest(http.MethodPost, "/api/v1/atp/v3/chats/cht_1/messages", strings.NewReader(`{"message":"read","attachment_ids":["file"],"anonymize":true}`))
	request = request.WithContext(auth.WithIdentity(context.Background(), auth.Identity{ProjectID: "prj_test", KeyID: "key_test"}))
	request.Header.Set("Idempotency-Key", "stable")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusAccepted || !strings.Contains(response.Body.String(), `"turn_id":"cmpl_protected"`) {
		t.Fatalf("status=%d body=%s, want accepted replay", response.Code, response.Body.String())
	}
}

func TestPIIServiceFromEnvWiresFileAnalyzerOnlyForInternalAuthorized(t *testing.T) {
	for _, name := range []string{"PII_API_URL", "PII_API_TOKEN", "PII_DICTIONARY_KEK", "PII_DICTIONARY_KEY_ID", "PII_DICTIONARY_PREVIOUS_KEYS", "PII_DICTIONARY_RETENTION_DAYS", "PII_ANALYSIS_TIMEOUT", "CHAT_PROTECTED_TEXT_ATTACHMENTS_ENABLED", "PII_PROTECTED_FILE_IP"} {
		t.Setenv(name, "")
	}
	t.Setenv("PII_API_URL", "http://pii:5005")
	t.Setenv("PII_API_TOKEN", "fixture-secret")
	t.Setenv("PII_DICTIONARY_KEK", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	t.Setenv("CHAT_PROTECTED_TEXT_ATTACHMENTS_ENABLED", "true")
	t.Setenv("PII_PROTECTED_FILE_IP", "10.0.0.5")
	service, err := piiServiceFromEnv(&pgxpool.Pool{})
	if err != nil || service == nil || !service.HasFileAnalyzer() {
		t.Fatalf("internal authorized service=%v err=%v hasFiles=%v", service, err, service != nil && service.HasFileAnalyzer())
	}
	for _, tc := range []struct {
		name      string
		baseURL   string
		pin       string
		protected string
	}{
		{name: "external", baseURL: "https://api.example.com", pin: "10.0.0.5", protected: "true"},
		{name: "internal_suffix", baseURL: "http://pii.internal:5005", pin: "10.0.0.5", protected: "true"},
		{name: "pin_mismatch", baseURL: "http://10.0.0.6:5005", pin: "10.0.0.5", protected: "true"},
		{name: "public_pin", baseURL: "http://pii:5005", pin: "8.8.8.8", protected: "true"},
		{name: "missing_pin", baseURL: "http://pii:5005", pin: "", protected: "true"},
		{name: "protected_off", baseURL: "http://pii:5005", pin: "10.0.0.5", protected: "false"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("PII_API_URL", tc.baseURL)
			t.Setenv("PII_PROTECTED_FILE_IP", tc.pin)
			t.Setenv("CHAT_PROTECTED_TEXT_ATTACHMENTS_ENABLED", tc.protected)
			service, err := piiServiceFromEnv(&pgxpool.Pool{})
			if err != nil || service == nil || service.HasFileAnalyzer() {
				t.Fatalf("service=%v err=%v hasFiles=%v, want fallback without file analyzer", service, err, service != nil && service.HasFileAnalyzer())
			}
		})
	}
}

func TestPIIServiceFromEnvPinsTextAnalyzerIndependentOfUploadFlag(t *testing.T) {
	for _, name := range []string{"PII_API_URL", "PII_API_TOKEN", "PII_DICTIONARY_KEK", "PII_DICTIONARY_KEY_ID", "PII_DICTIONARY_PREVIOUS_KEYS", "PII_DICTIONARY_RETENTION_DAYS", "PII_ANALYSIS_TIMEOUT", "CHAT_PROTECTED_TEXT_ATTACHMENTS_ENABLED", "PII_PROTECTED_FILE_IP"} {
		t.Setenv(name, "")
	}
	t.Setenv("PII_API_URL", "http://pii:5005")
	t.Setenv("PII_API_TOKEN", "fixture-secret")
	t.Setenv("PII_DICTIONARY_KEK", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	t.Setenv("PII_PROTECTED_FILE_IP", "10.0.0.5")
	t.Setenv("CHAT_PROTECTED_TEXT_ATTACHMENTS_ENABLED", "false")
	service, err := piiServiceFromEnv(&pgxpool.Pool{})
	if err != nil || service == nil || !service.HasPinnedAnalyzer() {
		t.Fatalf("service=%v err=%v pinned=%v, want pinned text analyzer without upload flag", service, err, service != nil && service.HasPinnedAnalyzer())
	}
	if service.HasFileAnalyzer() {
		t.Fatal("file analyzer present without upload flag, want gated")
	}
	t.Setenv("CHAT_PROTECTED_TEXT_ATTACHMENTS_ENABLED", "true")
	service, err = piiServiceFromEnv(&pgxpool.Pool{})
	if err != nil || service == nil || !service.HasPinnedAnalyzer() || !service.HasFileAnalyzer() {
		t.Fatalf("service=%v err=%v pinned=%v files=%v, want pinned text and file analyzers", service, err, service != nil && service.HasPinnedAnalyzer(), service != nil && service.HasFileAnalyzer())
	}
	t.Setenv("PII_PROTECTED_FILE_IP", "")
	service, err = piiServiceFromEnv(&pgxpool.Pool{})
	if err != nil || service == nil || service.HasPinnedAnalyzer() {
		t.Fatalf("service=%v err=%v pinned=%v, want legacy text analyzer without pin", service, err, service != nil && service.HasPinnedAnalyzer())
	}
}

func TestMessagesMapTypedProtectedPolicyError(t *testing.T) {
	t.Setenv("CHAT_PROTECTED_TEXT_ATTACHMENTS_ENABLED", "true")
	t.Setenv("CHAT_ATTACHMENTS_ENABLED", "true")
	current, _, _ := newToolAPI(t, time.Hour)
	current.attachments = attachmentPrepareFunc(func(_ context.Context, _ attachments.Request) (attachments.Prepared, error) {
		return attachments.Prepared{}, &attachments.Error{Status: 422, Code: "attachment_anonymization_unsupported"}
	})
	current.piiService = gatewayProtectedService(t, true)
	router := chi.NewRouter()
	router.Post("/api/v1/atp/v3/chats/{chat_id}/messages", current.messagesChat)
	request := v3TestRequest(http.MethodPost, "/api/v1/atp/v3/chats/cht_1/messages", strings.NewReader(`{"message":"read","attachment_ids":["file"]}`))
	request = request.WithContext(auth.WithIdentity(context.Background(), auth.Identity{ProjectID: "prj_test", KeyID: "key_test"}))
	request.Header.Set("Idempotency-Key", "stable")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	body := response.Body.String()
	if response.Code != http.StatusUnprocessableEntity || !strings.Contains(body, "validation_error") || !strings.Contains(body, "attachment_anonymization_unsupported") {
		t.Fatalf("status=%d body=%s, want typed 422 validation error", response.Code, body)
	}
}

func (gatewayFakePIIStore) CheckContextFreshness(context.Context, pii.Scope, string) error {
	return nil
}
