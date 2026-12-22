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

type ocrPrepareResolver struct {
	mode string
}

func (r ocrPrepareResolver) Prepare(_ context.Context, request attachments.Request) (attachments.Prepared, error) {
	mode := r.mode
	if mode == "" {
		mode = "ocr_text"
	}
	return attachments.Prepared{
		ProjectID: request.ProjectID,
		APIKeyID:  request.APIKeyID,
		Anonymize: request.Anonymize,
		InputID:   "input",
		TurnID:    "cmpl_ocr",
		Message:   request.Message,
		Input:     request.Message,
		Manifest:  []attachments.Manifest{{ID: "file", Name: "report.pdf", MIME: "application/pdf", Mode: mode, Revision: 1, SHA256: strings.Repeat("a", 64), Bytes: 100}},
		Accepted:  true,
	}, nil
}

func (r ocrPrepareResolver) ResolveOCRText(_ context.Context, request attachments.ContentRequest, _ attachments.OCRPollPolicy) (attachments.OCRText, error) {
	return attachments.OCRText{InputID: request.InputID, AttachmentID: request.AttachmentID, Revision: request.Revision, SHA256: request.SHA256, Bytes: request.Bytes, TurnID: request.TurnID, Status: attachments.OCRStatusReady, Text: "extracted"}, nil
}

func TestCapabilitiesAdvertiseProtectedOCROnlyWhenUsable(t *testing.T) {
	for _, tc := range []struct {
		name        string
		ocr         string
		attachments string
		service     *pii.Service
		resolver    attachments.Resolver
		target      string
		want        bool
	}{
		{name: "usable_v3", ocr: "true", attachments: "true", service: gatewayProtectedService(t, false), resolver: ocrPrepareResolver{}, target: "/api/v1/atp/v3/capabilities", want: true},
		{name: "usable_v2", ocr: "true", attachments: "true", service: gatewayProtectedService(t, false), resolver: ocrPrepareResolver{}, target: "/api/v1/capabilities", want: false},
		{name: "default_off", attachments: "true", service: gatewayProtectedService(t, false), resolver: ocrPrepareResolver{}, target: "/api/v1/atp/v3/capabilities", want: false},
		{name: "flag_off", ocr: "false", attachments: "true", service: gatewayProtectedService(t, false), resolver: ocrPrepareResolver{}, target: "/api/v1/atp/v3/capabilities", want: false},
		{name: "attachments_off", ocr: "true", attachments: "false", service: gatewayProtectedService(t, false), resolver: ocrPrepareResolver{}, target: "/api/v1/atp/v3/capabilities", want: false},
		{name: "no_service", ocr: "true", attachments: "true", service: nil, resolver: ocrPrepareResolver{}, target: "/api/v1/atp/v3/capabilities", want: false},
		{name: "no_resolver", ocr: "true", attachments: "true", service: gatewayProtectedService(t, false), resolver: nil, target: "/api/v1/atp/v3/capabilities", want: false},
		{name: "resolver_without_ocr", ocr: "true", attachments: "true", service: gatewayProtectedService(t, false), resolver: attachmentPrepareFunc(func(_ context.Context, request attachments.Request) (attachments.Prepared, error) {
			return ocrPrepareResolver{}.Prepare(context.Background(), request)
		}), target: "/api/v1/atp/v3/capabilities", want: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("CHAT_PROTECTED_OCR_ATTACHMENTS_ENABLED", tc.ocr)
			t.Setenv("CHAT_ATTACHMENTS_ENABLED", tc.attachments)
			current := &api{piiService: tc.service, attachments: tc.resolver}
			recorder := httptest.NewRecorder()
			current.capabilities(recorder, v3TestRequest(http.MethodGet, tc.target, nil))
			var response CapabilitiesResponse
			if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
				t.Fatal(err)
			}
			if got := slices.Contains(response.Features, "chat_attachment_ocr_pii"); got != tc.want {
				t.Fatalf("ocr advertised = %v, want %v: %+v", got, tc.want, response)
			}
		})
	}
}

func TestCapabilitiesHideDeprecatedProtectedTextWhileOCREnabled(t *testing.T) {
	t.Setenv("CHAT_PROTECTED_OCR_ATTACHMENTS_ENABLED", "true")
	t.Setenv("CHAT_PROTECTED_TEXT_ATTACHMENTS_ENABLED", "true")
	t.Setenv("CHAT_ATTACHMENTS_ENABLED", "true")
	current := &api{piiService: gatewayProtectedService(t, true), attachments: ocrPrepareResolver{}}
	recorder := httptest.NewRecorder()
	current.capabilities(recorder, v3TestRequest(http.MethodGet, "/api/v1/atp/v3/capabilities", nil))
	var response CapabilitiesResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(response.Features, "chat_attachment_protected_text") {
		t.Fatalf("deprecated protected text advertised while OCR enabled: %+v", response.Features)
	}
	if !slices.Contains(response.Features, "chat_attachment_ocr_pii") {
		t.Fatalf("ocr capability missing: %+v", response.Features)
	}
}

func TestMessagesRejectOCRWithoutAnonymize(t *testing.T) {
	t.Setenv("CHAT_PROTECTED_OCR_ATTACHMENTS_ENABLED", "true")
	t.Setenv("CHAT_ATTACHMENTS_ENABLED", "true")
	current, _, _ := newToolAPI(t, time.Hour)
	current.attachments = ocrPrepareResolver{}
	current.piiService = gatewayProtectedService(t, false)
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

func TestMessagesRejectOCRWhenCapabilityOff(t *testing.T) {
	t.Setenv("CHAT_PROTECTED_OCR_ATTACHMENTS_ENABLED", "false")
	t.Setenv("CHAT_ATTACHMENTS_ENABLED", "true")
	current, _, _ := newToolAPI(t, time.Hour)
	current.attachments = ocrPrepareResolver{}
	current.piiService = gatewayProtectedService(t, false)
	router := chi.NewRouter()
	router.Post("/api/v1/atp/v3/chats/{chat_id}/messages", current.messagesChat)
	request := v3TestRequest(http.MethodPost, "/api/v1/atp/v3/chats/cht_1/messages", strings.NewReader(`{"message":"read","attachment_ids":["file"],"anonymize":true}`))
	request = request.WithContext(auth.WithIdentity(context.Background(), auth.Identity{ProjectID: "prj_test", KeyID: "key_test"}))
	request.Header.Set("Idempotency-Key", "stable")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusUnprocessableEntity || !strings.Contains(response.Body.String(), "protected_ocr_attachments_unavailable") {
		t.Fatalf("status=%d body=%s, want ocr unavailable", response.Code, response.Body.String())
	}
}

func TestMessagesAcceptOCRReplayWhenUsable(t *testing.T) {
	t.Setenv("CHAT_PROTECTED_OCR_ATTACHMENTS_ENABLED", "true")
	t.Setenv("CHAT_ATTACHMENTS_ENABLED", "true")
	current, _, _ := newToolAPI(t, time.Hour)
	current.attachments = ocrPrepareResolver{}
	current.piiService = gatewayProtectedService(t, false)
	router := chi.NewRouter()
	router.Post("/api/v1/atp/v3/chats/{chat_id}/messages", current.messagesChat)
	request := v3TestRequest(http.MethodPost, "/api/v1/atp/v3/chats/cht_1/messages", strings.NewReader(`{"message":"read","attachment_ids":["file"],"anonymize":true}`))
	request = request.WithContext(auth.WithIdentity(context.Background(), auth.Identity{ProjectID: "prj_test", KeyID: "key_test"}))
	request.Header.Set("Idempotency-Key", "stable")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusAccepted || !strings.Contains(response.Body.String(), `"turn_id":"cmpl_ocr"`) {
		t.Fatalf("status=%d body=%s, want accepted replay", response.Code, response.Body.String())
	}
}

func TestMessagesRejectDeprecatedProtectedTextWhileOCREnabled(t *testing.T) {
	t.Setenv("CHAT_PROTECTED_OCR_ATTACHMENTS_ENABLED", "true")
	t.Setenv("CHAT_PROTECTED_TEXT_ATTACHMENTS_ENABLED", "true")
	t.Setenv("CHAT_ATTACHMENTS_ENABLED", "true")
	current, _, _ := newToolAPI(t, time.Hour)
	current.attachments = ocrPrepareResolver{mode: "protected_text"}
	current.piiService = gatewayProtectedService(t, true)
	router := chi.NewRouter()
	router.Post("/api/v1/atp/v3/chats/{chat_id}/messages", current.messagesChat)
	request := v3TestRequest(http.MethodPost, "/api/v1/atp/v3/chats/cht_1/messages", strings.NewReader(`{"message":"read","attachment_ids":["file"],"anonymize":true}`))
	request = request.WithContext(auth.WithIdentity(context.Background(), auth.Identity{ProjectID: "prj_test", KeyID: "key_test"}))
	request.Header.Set("Idempotency-Key", "stable")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusUnprocessableEntity || !strings.Contains(response.Body.String(), "protected_text_attachments_unavailable") {
		t.Fatalf("status=%d body=%s, want deprecated path closed", response.Code, response.Body.String())
	}
}

func TestMessagesRejectProjectedAttachmentFallbackWhileOCREnabled(t *testing.T) {
	t.Setenv("CHAT_PROTECTED_OCR_ATTACHMENTS_ENABLED", "true")
	t.Setenv("CHAT_ATTACHMENTS_ENABLED", "true")
	for _, manifestMode := range []string{"projected", ""} {
		t.Run(manifestMode, func(t *testing.T) {
			current, _, _ := newToolAPI(t, time.Hour)
			current.attachments = attachmentPrepareFunc(func(ctx context.Context, req attachments.Request) (attachments.Prepared, error) {
				prepared, err := (ocrPrepareResolver{}).Prepare(ctx, req)
				prepared.Manifest[0].Mode = manifestMode
				return prepared, err
			})
			current.piiService = gatewayProtectedService(t, false)
			router := chi.NewRouter()
			router.Post("/api/v1/atp/v3/chats/{chat_id}/messages", current.messagesChat)
			request := v3TestRequest(http.MethodPost, "/api/v1/atp/v3/chats/cht_1/messages", strings.NewReader(`{"message":"read","attachment_ids":["file"],"anonymize":true}`))
			request = request.WithContext(auth.WithIdentity(context.Background(), auth.Identity{ProjectID: "prj_test", KeyID: "key_test"}))
			request.Header.Set("Idempotency-Key", "stable")
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			if response.Code != http.StatusUnprocessableEntity || !strings.Contains(response.Body.String(), "protected_ocr_attachments_unavailable") {
				t.Fatalf("status=%d body=%s, want OCR validation failure", response.Code, response.Body.String())
			}
		})
	}
}

func TestAttachmentsClientSatisfiesProtectedOCRResolver(t *testing.T) {
	client := attachments.NewClient("http://control-plane", "fixture-token")
	if _, ok := any(client).(interface {
		ResolveOCRText(context.Context, attachments.ContentRequest, attachments.OCRPollPolicy) (attachments.OCRText, error)
	}); !ok {
		t.Fatal("attachments client does not implement the protected OCR resolver contract")
	}
}

func TestMessagesRejectClientSuppliedAttachmentMode(t *testing.T) {
	t.Setenv("CHAT_PROTECTED_OCR_ATTACHMENTS_ENABLED", "true")
	t.Setenv("CHAT_ATTACHMENTS_ENABLED", "true")
	for _, body := range []string{
		`{"message":"read","attachment_ids":["file"],"anonymize":true,"mode":"ocr_text"}`,
		`{"message":"read","attachment_ids":["file"],"anonymize":true,"purpose":"ocr_text"}`,
	} {
		current, _, _ := newToolAPI(t, time.Hour)
		current.attachments = ocrPrepareResolver{}
		current.piiService = gatewayProtectedService(t, false)
		router := chi.NewRouter()
		router.Post("/api/v1/atp/v3/chats/{chat_id}/messages", current.messagesChat)
		request := v3TestRequest(http.MethodPost, "/api/v1/atp/v3/chats/cht_1/messages", strings.NewReader(body))
		request = request.WithContext(auth.WithIdentity(context.Background(), auth.Identity{ProjectID: "prj_test", KeyID: "key_test"}))
		request.Header.Set("Idempotency-Key", "stable")
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "invalid_request") {
			t.Fatalf("body=%s status=%d response=%s, want client mode rejection", body, response.Code, response.Body.String())
		}
	}
}
