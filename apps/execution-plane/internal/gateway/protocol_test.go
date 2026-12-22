package gateway

import (
	"context"
	"encoding/json"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/go-chi/chi/v5"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/protocol"
)

func v3TestRequest(method, target string, body io.Reader) *http.Request {
	request := httptest.NewRequest(method, target, body)
	if strings.HasPrefix(request.URL.Path, protocol.V3Prefix) {
		request.Header.Set(protocol.Header, "3")
	}
	return request
}

func TestContractNegotiationRejectsBeforeAnyChatOrProviderEffects(t *testing.T) {
	a := &api{}
	mutations := []struct {
		name    string
		handler http.HandlerFunc
	}{
		{"jobs", a.startJob}, {"classify-choice", a.classifyChoice}, {"messages", a.messagesChat}, {"cancel", a.cancelChat}, {"steer", a.steerChat}, {"tool-output", a.toolOutputChat}, {"approval", a.approvalChat}, {"fork", a.forkChat}, {"restore", a.restoreChat}, {"local-operations", a.localOperationsChat},
	}
	for _, mutation := range mutations {
		for _, tc := range []struct {
			prefix, selector string
			status           int
			code             string
		}{
			{"/api/v1/chats/", "", 426, "contract_upgrade_required"},
			{"/api/v1/chats/", "3", 426, "contract_upgrade_required"},
			{"/api/v1/atp/v3/chats/", "", 426, "contract_upgrade_required"},
			{"/api/v1/atp/v3/chats/", "2", 426, "contract_upgrade_required"},
			{"/api/v1/atp/v3/chats/", "4", 400, "unsupported_contract_version"},
			{"/api/v1/atp/v3/chats/", "3,2", 400, "unsupported_contract_version"},
		} {
			t.Run(mutation.name+tc.prefix+tc.selector, func(t *testing.T) {
				request := httptest.NewRequest(http.MethodPost, tc.prefix+"chat/"+mutation.name, strings.NewReader(`{"message":"must not start"}`))
				if tc.selector != "" {
					request.Header.Set(protocol.Header, tc.selector)
				}
				response := httptest.NewRecorder()
				mutation.handler(response, request)
				var body struct {
					Error struct {
						Code string `json:"code"`
					} `json:"error"`
				}
				if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil || response.Code != tc.status || body.Error.Code != tc.code {
					t.Fatal(response.Code, response.Body.String(), err)
				}
				if tc.status == 426 && response.Header().Get(protocol.RequiredHeader) != "3" {
					t.Fatal(response.Header())
				}
			})
		}
	}
}

func TestV3CapabilitiesAndLegacyClosedShape(t *testing.T) {
	a := &api{}
	for _, version := range []int{2, 3} {
		path := "/api/v1/capabilities"
		if version == 3 {
			path = "/api/v1/atp/v3/capabilities"
		}
		request := v3TestRequest(http.MethodGet, path, nil)
		response := httptest.NewRecorder()
		a.capabilities(response, request)
		var body map[string]any
		if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if body["protocol_version"] != float64(version) || response.Header().Get(protocol.Header) != map[int]string{2: "2", 3: "3"}[version] {
			t.Fatal(body, response.Header())
		}
		if version == 2 {
			if _, exists := body["contract_version"]; exists || len(body) != 5 {
				t.Fatal("legacy shape changed", body)
			}
		} else {
			if body["contract_version"] != float64(3) || body["legacy_v2_mode"] != "historical_reads_replay_only" || len(body["supported_contract_versions"].([]any)) != 2 {
				t.Fatal(body)
			}
		}
	}
	for _, path := range []string{"/api/v1/atp/v3/capabilities", "/api/v1/atp/v3/chats/chat/events"} {
		request := httptest.NewRequest(http.MethodGet, path, nil)
		response := httptest.NewRecorder()
		if strings.HasSuffix(path, "events") {
			a.eventsChat(response, request)
		} else {
			a.capabilities(response, request)
		}
		if response.Code != 426 {
			t.Fatal(response.Code)
		}
	}
}

func TestLegacyEventsRejectCurrentTailBeforeSSEAndV3Acknowledges(t *testing.T) {
	a, manager, _ := newToolAPI(t, time.Hour)
	router := chi.NewRouter()
	router.Get("/api/v1/chats/{chat_id}/events", a.eventsChat)
	router.Get("/api/v1/atp/v3/chats/{chat_id}/events", a.eventsChat)
	serve := func(target string, current bool) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodGet, target, nil)
		if current {
			request.Header.Set(protocol.Header, "3")
		}
		ctx, cancel := context.WithCancel(auth.WithIdentity(context.Background(), auth.Identity{ProjectID: "prj_test", KeyID: "key_test"}))
		cancel()
		request = request.WithContext(ctx)
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		return response
	}
	legacy := serve("/api/v1/chats/cht_1/events", false)
	if legacy.Code != 200 || legacy.Header().Get(protocol.Header) != "2" || legacy.Body.Len() != 0 {
		t.Fatal(legacy.Code, legacy.Body.String())
	}
	openToolTurn(t, a, manager)
	legacy = serve("/api/v1/chats/cht_1/events", false)
	if legacy.Code != 426 || legacy.Flushed || strings.Contains(legacy.Body.String(), "data: ") || !strings.Contains(legacy.Body.String(), "contract_upgrade_required") {
		t.Fatal(legacy.Code, legacy.Body.String())
	}
	current := serve("/api/v1/atp/v3/chats/cht_1/events", true)
	if current.Code != 200 || current.Header().Get(protocol.Header) != "3" || !strings.Contains(current.Body.String(), `"v":3`) {
		t.Fatal(current.Code, current.Body.String())
	}
	invalid := serve("/api/v1/atp/v3/chats/cht_1/events?after=-1", true)
	if invalid.Code != 400 {
		t.Fatal(invalid.Code)
	}
}
