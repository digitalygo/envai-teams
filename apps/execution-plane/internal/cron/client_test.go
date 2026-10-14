package cron

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	testUserID      = "usr_01J5ABCDEFGHJKMNPQRSTVWXYZ"
	testWorkspaceID = "wsp_01J5ABCDEFGHJKMNPQRSTVWXYZ"
	testOriginChat  = "cht_01J5ABCDEFGHJKMNPQRSTVWXYZ"
	testAgentID     = "agt_01J5ABCDEFGHJKMNPQRSTVWXYZ"
	testTeamID      = "team_01J5ABCDEFGHJKMNPQRSTVWXYZ"
	testCronID      = "cron_01J5ABCDEFGHJKMNPQRSTVWXYZ"
	testOccurrence  = "occ_01J5ABCDEFGHJKMNPQRSTVWXYZ"
	testTurnID      = "cmpl_01J5ABCDEFGHJKMNPQRSTVWXYZ"
	testCallID      = "tc_01J5ABCDEFGHJKMNPQRSTVWXYZ"
	testLeaseToken  = "0123456789abcdef0123456789abcdef"
	testSecret      = "envai-cron-vector-secret-0123456789abcdef"
)

func TestConfigFromEnvDefaults(t *testing.T) {
	t.Setenv("CRON_CONTROL_PLANE_URL", "")
	t.Setenv("ENVAI_CRON_SERVICE_SECRET", "")
	config := ConfigFromEnv()
	if config.ControlPlaneURL != defaultControlPlaneURL || config.ServiceSecret != "" {
		t.Fatalf("ConfigFromEnv() = %+v", config)
	}
}

func TestNewClientRejectsNonRootOrUntrustedURLs(t *testing.T) {
	for _, value := range []string{
		"",
		"control-plane",
		"ftp://control-plane",
		"http://user:pass@control-plane",
		"http://control-plane/path",
		"http://control-plane/?",
		"http://control-plane/#",
		"http://control-plane:bad",
	} {
		t.Run(value, func(t *testing.T) {
			if _, err := NewClient(Config{ControlPlaneURL: value, ServiceSecret: testSecret}); !errors.Is(err, ErrInvalidURL) {
				t.Fatalf("NewClient(%q) error = %v, want ErrInvalidURL", value, err)
			}
		})
	}
	if _, err := NewClient(Config{ControlPlaneURL: "https://control-plane:8443/", ServiceSecret: testSecret}); err != nil {
		t.Fatalf("valid root URL rejected: %v", err)
	}
}

func TestClientSignsToolResolveAndAdmitRequests(t *testing.T) {
	verifier := NewAuthenticator(testSecret)
	paths := []string{
		"/internal/v1/crons/tool",
		"/internal/v1/crons/occurrences/" + testOccurrence + "/resolve",
		"/internal/v1/crons/occurrences/" + testOccurrence + "/admit",
	}
	var requests int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if requests >= len(paths) || r.URL.Path != paths[requests] || r.Method != http.MethodPost {
			t.Errorf("request %d path/method = %s %s", requests, r.Method, r.URL.Path)
		}
		body, err := verifier.VerifyRequest(r, AudienceControlPlane, r.Body)
		if err != nil {
			t.Errorf("VerifyRequest() error = %v", err)
		}
		switch requests {
		case 0:
			var request ToolRequest
			if err := json.Unmarshal(body, &request); err != nil {
				t.Errorf("decode tool request: %v", err)
			}
			var args map[string]any
			if err := json.Unmarshal(request.Args, &args); err != nil || args["action"] != "list" {
				t.Errorf("tool args = %s, want action list", request.Args)
			}
			_, _ = io.WriteString(w, `{"data":[{"cron_id":"`+testCronID+`"}]}`)
		case 1:
			_, _ = io.WriteString(w, occurrenceResponse("dispatching", "", ""))
		default:
			_, _ = io.WriteString(w, admissionResponse("admitted", "admitted", testTurnID, "turn_started"))
		}
		requests++
	}))
	defer server.Close()
	client, err := NewClient(Config{ControlPlaneURL: server.URL, ServiceSecret: testSecret})
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	data, err := client.CallTool(context.Background(), ToolRequest{
		UserID: testUserID, WorkspaceID: testWorkspaceID, OriginChatID: testOriginChat,
		AgentID: testAgentID, TurnID: testTurnID, CallID: testCallID,
		Args: json.RawMessage(`{"action":"list"}`),
	})
	if err != nil || !json.Valid(data) {
		t.Fatalf("CallTool() = %s, %v", data, err)
	}
	occurrence, err := client.ResolveOccurrence(context.Background(), testOccurrence, testLeaseToken)
	if err != nil || occurrence.Status != "dispatching" || occurrence.ChatID != testOriginChat {
		t.Fatalf("ResolveOccurrence() = %+v, %v", occurrence, err)
	}
	admission, err := client.AdmitOccurrence(context.Background(), testOccurrence, testLeaseToken, testTurnID, "turn_started")
	if err != nil || admission.Outcome != "admitted" || admission.TurnID != testTurnID {
		t.Fatalf("AdmitOccurrence() = %+v, %v", admission, err)
	}
	if requests != 3 {
		t.Fatalf("request count = %d, want 3", requests)
	}
}

func TestClientRetriesWithSameToolCallIDAndFreshNonce(t *testing.T) {
	verifier := NewAuthenticator(testSecret)
	var mu sync.Mutex
	var bodies []string
	var nonces []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := verifier.VerifyRequest(r, AudienceControlPlane, r.Body)
		if err != nil {
			t.Errorf("VerifyRequest() error = %v", err)
			return
		}
		mu.Lock()
		bodies = append(bodies, string(body))
		nonces = append(nonces, r.Header.Get(HeaderNonce))
		count := len(bodies)
		mu.Unlock()
		if count == 1 {
			connection, _, err := w.(http.Hijacker).Hijack()
			if err != nil {
				t.Errorf("hijack first response: %v", err)
				return
			}
			_ = connection.Close()
			return
		}
		_, _ = io.WriteString(w, `{"data":[]}`)
	}))
	defer server.Close()
	client, err := NewClient(Config{ControlPlaneURL: server.URL, ServiceSecret: testSecret})
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	if _, err := client.CallTool(context.Background(), validToolRequest()); err != nil {
		t.Fatalf("CallTool() retry error = %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(bodies) != 2 || bodies[0] != bodies[1] {
		t.Fatalf("retried request bodies = %v", bodies)
	}
	var first, second ToolRequest
	if err := json.Unmarshal([]byte(bodies[0]), &first); err != nil {
		t.Fatalf("decode first request: %v", err)
	}
	if err := json.Unmarshal([]byte(bodies[1]), &second); err != nil {
		t.Fatalf("decode second request: %v", err)
	}
	if first.CallID != second.CallID || first.CallID != testCallID || len(nonces) != 2 || nonces[0] == nonces[1] {
		t.Fatalf("retry id/nonces = %q %v", first.CallID, nonces)
	}
}

func TestClientRejectsInvalidIDsAndResponseShapes(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"data":{},"extra":true}`)
	}))
	defer server.Close()
	client, err := NewClient(Config{ControlPlaneURL: server.URL, ServiceSecret: testSecret})
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	request := ToolRequest{
		UserID: testUserID, WorkspaceID: testWorkspaceID, OriginChatID: testOriginChat,
		AgentID: testAgentID, TurnID: testTurnID, CallID: testCallID, Args: json.RawMessage(`{"action":"list"}`),
	}
	request.AgentID = "agt_bad"
	if _, err := client.CallTool(context.Background(), request); err == nil {
		t.Fatal("CallTool accepted an invalid agent id")
	}
	request.AgentID = testAgentID
	if _, err := client.CallTool(context.Background(), request); err == nil || !strings.Contains(err.Error(), "invalid cron control-plane response") {
		t.Fatalf("CallTool invalid envelope error = %v", err)
	}
	if _, err := client.ResolveOccurrence(context.Background(), "occ_bad", testLeaseToken); err == nil {
		t.Fatal("ResolveOccurrence accepted an invalid occurrence id")
	}
	if _, err := client.ResolveOccurrence(context.Background(), testOccurrence, "bad"); err == nil {
		t.Fatal("ResolveOccurrence accepted an invalid lease token")
	}
	if ValidateDeliveryReceipt(DeliveryReceipt{Status: "accepted", ChatID: testOriginChat, TurnID: testTurnID, DispatchMode: "wrong"}) == nil {
		t.Fatal("ValidateDeliveryReceipt accepted an invalid dispatch mode")
	}
}

func TestClientDoesNotFollowRedirectsAndBoundsDuration(t *testing.T) {
	destinationCalls := 0
	destination := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { destinationCalls++ }))
	defer destination.Close()
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, destination.URL, http.StatusTemporaryRedirect)
	}))
	defer redirect.Close()
	client, err := NewClient(Config{ControlPlaneURL: redirect.URL, ServiceSecret: testSecret})
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	started := time.Now()
	_, err = client.CallTool(context.Background(), validToolRequest())
	var remote *Error
	if !errors.As(err, &remote) || remote.Status != http.StatusTemporaryRedirect {
		t.Fatalf("redirect error = %v, want status 307", err)
	}
	if destinationCalls != 0 || time.Since(started) > time.Second {
		t.Fatalf("redirect destination calls=%d elapsed=%s", destinationCalls, time.Since(started))
	}

	waiter := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		time.Sleep(5200 * time.Millisecond)
	}))
	defer waiter.Close()
	timeoutClient, err := NewClient(Config{ControlPlaneURL: waiter.URL, ServiceSecret: testSecret})
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	started = time.Now()
	_, err = timeoutClient.CallTool(context.Background(), validToolRequest())
	if err == nil || time.Since(started) > 6*time.Second {
		t.Fatalf("timeout call error=%v elapsed=%s", err, time.Since(started))
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := client.CallTool(ctx, validToolRequest()); err == nil {
		t.Fatal("CallTool ignored a cancelled context")
	}
}

func TestClientRejectsOversizedRequests(t *testing.T) {
	client, err := NewClient(Config{ControlPlaneURL: "http://control-plane", ServiceSecret: testSecret})
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	request := validToolRequest()
	request.Args = json.RawMessage(`"` + strings.Repeat("x", MaxBodyBytes) + `"`)
	if _, err := client.CallTool(context.Background(), request); !errors.Is(err, ErrBodyTooLarge) {
		t.Fatalf("oversized request error = %v, want ErrBodyTooLarge", err)
	}
}

func validToolRequest() ToolRequest {
	return ToolRequest{
		UserID: testUserID, WorkspaceID: testWorkspaceID, OriginChatID: testOriginChat,
		AgentID: testAgentID, TurnID: testTurnID, CallID: testCallID, Args: json.RawMessage(`{"action":"list"}`),
	}
}

func occurrenceResponse(status, turnID, dispatchMode string) string {
	return `{"data":{"occurrence_id":"` + testOccurrence + `","cron_id":"` + testCronID + `","user_id":"` + testUserID + `","workspace_id":"` + testWorkspaceID + `","origin_chat_id":"` + testOriginChat + `","chat_id":"` + testOriginChat + `","team_id":"` + testTeamID + `","prompt":"scheduled prompt","scheduled_at":"2030-01-01T10:00:00Z","target_mode":"same_chat","status":"` + status + `","turn_id":"` + turnID + `","dispatch_mode":"` + dispatchMode + `"}}`
}

func admissionResponse(status, outcome, turnID, dispatchMode string) string {
	return strings.TrimSuffix(occurrenceResponse(status, turnID, dispatchMode), "}}") + `,"outcome":"` + outcome + `"}}`
}
