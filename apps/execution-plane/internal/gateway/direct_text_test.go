package gateway

import (
	"context"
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
)

type directPrepareResolver struct {
	captured *attachments.Request
}

func (r *directPrepareResolver) Prepare(_ context.Context, request attachments.Request) (attachments.Prepared, error) {
	if r.captured != nil {
		*r.captured = request
	}
	return attachments.Prepared{
		ProjectID: request.ProjectID, APIKeyID: request.APIKeyID, Anonymize: request.Anonymize,
		InputID: "input", TurnID: "cmpl_direct", Message: request.Message, Input: request.Message,
		Manifest: []attachments.Manifest{{ID: "file", Name: "protected.txt", MIME: "text/plain", Mode: attachments.ModeDirectText, Revision: 1, SHA256: strings.Repeat("a", 64), Bytes: 100}},
		Accepted: true,
	}, nil
}

func (r *directPrepareResolver) DirectContent(_ context.Context, request attachments.ContentRequest) (attachments.Content, error) {
	return attachments.Content{InputID: request.InputID, AttachmentID: request.AttachmentID, Mode: attachments.ModeDirectText, Revision: request.Revision, SHA256: request.SHA256, Bytes: request.Bytes, Data: []byte("hello")}, nil
}

func TestCapabilitiesAdvertiseDirectTextOnlyWhenUsable(t *testing.T) {
	for _, tc := range []struct {
		name        string
		flag        string
		attachments string
		service     *pii.Service
		resolver    attachments.Resolver
		target      string
		want        bool
	}{
		{name: "usable_v3", flag: "true", attachments: "true", service: gatewayProtectedService(t, false), resolver: &directPrepareResolver{}, target: "/api/v1/atp/v3/capabilities", want: true},
		{name: "usable_v2", flag: "true", attachments: "true", service: gatewayProtectedService(t, false), resolver: &directPrepareResolver{}, target: "/api/v1/capabilities", want: false},
		{name: "default_off", attachments: "true", service: gatewayProtectedService(t, false), resolver: &directPrepareResolver{}, target: "/api/v1/atp/v3/capabilities", want: false},
		{name: "flag_off", flag: "false", attachments: "true", service: gatewayProtectedService(t, false), resolver: &directPrepareResolver{}, target: "/api/v1/atp/v3/capabilities", want: false},
		{name: "attachments_off", flag: "true", attachments: "false", service: gatewayProtectedService(t, false), resolver: &directPrepareResolver{}, target: "/api/v1/atp/v3/capabilities", want: false},
		{name: "no_service", flag: "true", attachments: "true", service: nil, resolver: &directPrepareResolver{}, target: "/api/v1/atp/v3/capabilities", want: false},
		{name: "no_resolver", flag: "true", attachments: "true", service: gatewayProtectedService(t, false), resolver: nil, target: "/api/v1/atp/v3/capabilities", want: false},
		{name: "resolver_without_direct", flag: "true", attachments: "true", service: gatewayProtectedService(t, false), resolver: ocrPrepareResolver{}, target: "/api/v1/atp/v3/capabilities", want: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("CHAT_ATTACHMENTS_DIRECT_TEXT_ENABLED", tc.flag)
			t.Setenv("CHAT_ATTACHMENTS_ENABLED", tc.attachments)
			current := &api{piiService: tc.service, attachments: tc.resolver}
			recorder := httptest.NewRecorder()
			current.capabilities(recorder, v3TestRequest(http.MethodGet, tc.target, nil))
			var response CapabilitiesResponse
			if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
				t.Fatal(err)
			}
			if got := slices.Contains(response.Features, "chat_attachment_direct_text_pii"); got != tc.want {
				t.Fatalf("direct advertised = %v, want %v: %+v", got, tc.want, response)
			}
		})
	}
}

func TestMessagesDirectTextHintAndAcceptedReplay(t *testing.T) {
	t.Setenv("CHAT_ATTACHMENTS_DIRECT_TEXT_ENABLED", "true")
	t.Setenv("CHAT_ATTACHMENTS_ENABLED", "true")
	t.Setenv("CHAT_PROTECTED_OCR_ATTACHMENTS_ENABLED", "false")
	var captured attachments.Request
	current, _, _ := newToolAPI(t, time.Hour)
	current.attachments = &directPrepareResolver{captured: &captured}
	current.piiService = gatewayProtectedService(t, false)
	router := chi.NewRouter()
	router.Post("/api/v1/atp/v3/chats/{chat_id}/messages", current.messagesChat)
	request := v3TestRequest(http.MethodPost, "/api/v1/atp/v3/chats/cht_1/messages", strings.NewReader(`{"message":"read","attachment_ids":["file"],"anonymize":true}`))
	request = request.WithContext(auth.WithIdentity(context.Background(), auth.Identity{ProjectID: "prj_test", KeyID: "key_test"}))
	request.Header.Set("Idempotency-Key", "stable")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusAccepted {
		t.Fatalf("status=%d body=%s, want accepted replay", response.Code, response.Body.String())
	}
	if !captured.DirectTextSupported {
		t.Fatal("internal direct_text_supported hint was not sent")
	}
}

type unknownModePrepareResolver struct{}

func (r *unknownModePrepareResolver) Prepare(_ context.Context, request attachments.Request) (attachments.Prepared, error) {
	return attachments.Prepared{
		ProjectID: request.ProjectID, APIKeyID: request.APIKeyID, Anonymize: request.Anonymize,
		InputID: "input", TurnID: "cmpl_direct", Message: request.Message, Input: request.Message,
		Manifest: []attachments.Manifest{{ID: "file", Name: "protected.txt", MIME: "text/plain", Mode: "bogus", Revision: 1, SHA256: strings.Repeat("a", 64), Bytes: 100}},
		Accepted: true,
	}, nil
}

func TestMessagesRejectUnknownManifestModeDirectText(t *testing.T) {
	t.Setenv("CHAT_ATTACHMENTS_DIRECT_TEXT_ENABLED", "true")
	t.Setenv("CHAT_ATTACHMENTS_ENABLED", "true")
	t.Setenv("CHAT_PROTECTED_OCR_ATTACHMENTS_ENABLED", "false")
	current, _, _ := newToolAPI(t, time.Hour)
	current.attachments = &unknownModePrepareResolver{}
	current.piiService = gatewayProtectedService(t, false)
	router := chi.NewRouter()
	router.Post("/api/v1/atp/v3/chats/{chat_id}/messages", current.messagesChat)
	request := v3TestRequest(http.MethodPost, "/api/v1/atp/v3/chats/cht_1/messages", strings.NewReader(`{"message":"read","attachment_ids":["file"],"anonymize":true}`))
	request = request.WithContext(auth.WithIdentity(context.Background(), auth.Identity{ProjectID: "prj_test", KeyID: "key_test"}))
	request.Header.Set("Idempotency-Key", "stable")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusUnprocessableEntity || !strings.Contains(response.Body.String(), "attachment_manifest_invalid") {
		t.Fatalf("status=%d body=%s, want attachment manifest invalid", response.Code, response.Body.String())
	}
}

func TestMessagesUnknownManifestModeProtectedOCRPrecedence(t *testing.T) {
	t.Setenv("CHAT_PROTECTED_OCR_ATTACHMENTS_ENABLED", "true")
	t.Setenv("CHAT_ATTACHMENTS_ENABLED", "true")
	for _, tc := range []struct {
		name     string
		mode     string
		body     string
		wantCode string
	}{
		{name: "unknown", mode: "bogus", body: `{"message":"read","attachment_ids":["file"],"anonymize":true}`, wantCode: "protected_ocr_attachments_unavailable"},
		{name: "noncanonical_ocr", mode: "OCR_TEXT", body: `{"message":"read","attachment_ids":["file"],"anonymize":true}`, wantCode: "protected_ocr_attachments_unavailable"},
		{name: "not_anonymized", mode: "bogus", body: `{"message":"read","attachment_ids":["file"]}`, wantCode: "attachment_manifest_invalid"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			current, _, _ := newToolAPI(t, time.Hour)
			current.attachments = ocrPrepareResolver{mode: tc.mode}
			current.piiService = gatewayProtectedService(t, false)
			router := chi.NewRouter()
			router.Post("/api/v1/atp/v3/chats/{chat_id}/messages", current.messagesChat)
			request := v3TestRequest(http.MethodPost, "/api/v1/atp/v3/chats/cht_1/messages", strings.NewReader(tc.body))
			request = request.WithContext(auth.WithIdentity(context.Background(), auth.Identity{ProjectID: "prj_test", KeyID: "key_test"}))
			request.Header.Set("Idempotency-Key", "stable")
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			if response.Code != http.StatusUnprocessableEntity || !strings.Contains(response.Body.String(), `"code":"`+tc.wantCode+`"`) {
				t.Fatalf("status=%d body=%s, want 422 %s", response.Code, response.Body.String(), tc.wantCode)
			}
		})
	}
}

func TestMessagesRejectDirectTextWhenFlagOff(t *testing.T) {
	t.Setenv("CHAT_ATTACHMENTS_DIRECT_TEXT_ENABLED", "false")
	t.Setenv("CHAT_ATTACHMENTS_ENABLED", "true")
	t.Setenv("CHAT_PROTECTED_OCR_ATTACHMENTS_ENABLED", "false")
	current, _, _ := newToolAPI(t, time.Hour)
	current.attachments = &directPrepareResolver{}
	current.piiService = gatewayProtectedService(t, false)
	router := chi.NewRouter()
	router.Post("/api/v1/atp/v3/chats/{chat_id}/messages", current.messagesChat)
	request := v3TestRequest(http.MethodPost, "/api/v1/atp/v3/chats/cht_1/messages", strings.NewReader(`{"message":"read","attachment_ids":["file"],"anonymize":true}`))
	request = request.WithContext(auth.WithIdentity(context.Background(), auth.Identity{ProjectID: "prj_test", KeyID: "key_test"}))
	request.Header.Set("Idempotency-Key", "stable")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusUnprocessableEntity || !strings.Contains(response.Body.String(), "direct_text_attachments_unavailable") {
		t.Fatalf("status=%d body=%s, want direct unavailable", response.Code, response.Body.String())
	}
}
