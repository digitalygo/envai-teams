package gateway

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/chat"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/protocol"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
	"github.com/go-chi/chi/v5"
)

func TestLiveClientInferenceThroughStandardToolOutput(t *testing.T) {
	t.Setenv("ENVAI_CLIENT_INFERENCE_RELAY_ENABLED", "true")
	t.Setenv(clientInferenceSimulationEnv, "")
	const readTool = "workspace_read"
	const hiddenTool = "workspace_other"
	team := gwTeam()
	team.Orchestrator.ExternalToolsEnabled = []orchestrator.ToolSpec{{Name: readTool}, {Name: hiddenTool}}
	resolver := &gwFakeResolver{team: team, model: "fixture/project"}
	provider := &selectionProvider{}
	runtime := orchestrator.NewRuntime(resolver, provider, subagent.Config{SubagentDepth: 1})
	params := json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}},"required":["path"],"additionalProperties":false}`)
	runtime.SetClientToolsRegistry(&gwToolRegistry{defs: []clienttools.Definition{
		{Name: readTool, Parameters: params, Timeout: 5 * time.Second},
		{Name: hiddenTool, Parameters: params, Timeout: 5 * time.Second},
	}})
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	manager := chat.NewManager(runtime, resolver, chat.Config{RequestSigner: clienttools.NewSigner(&interopKeySource{kid: "relay_test", priv: private})})
	t.Cleanup(manager.Close)
	const chatID = "cht_01ARZ3NDEKTSV4RRFFQ69G5FAV"
	targets := newInteropTargetResolver()
	targets.register(auth.ChatTarget{ChatID: chatID, ProjectID: testSimulatorProjectID, WorkspaceID: "wsp_1", TeamID: "team_1"})
	a := &api{mgr: manager, authDB: targets}
	control := &simulatorReauthControl{}
	router := chi.NewRouter()
	router.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			key := testSimulatorKeyID
			if r.Header.Get("X-Fixture-Other-Key") == "true" {
				key = "key_01ARZ3NDEKTSV4RRFFQ69G5FAW"
			}
			ctx, err := auth.WithInternalIdentity(r.Context(), auth.Identity{ProjectID: testSimulatorProjectID, KeyID: key}, control.reauthorize)
			if err != nil {
				http.Error(w, "fixture identity", http.StatusInternalServerError)
				return
			}
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	})
	router.Get("/api/v1/atp/v3/chats/{chat_id}/client-inference-live", a.clientInferenceLiveChat)
	router.Get("/api/v1/atp/v3/chats/{chat_id}/events", a.eventsChat)
	router.Post("/api/v1/atp/v3/chats/{chat_id}/tool-output", a.toolOutputChat)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)

	prefix := "/api/v1/atp/v3/chats/" + chatID
	conn, _, err := dialClientInferenceRaw(t, server, prefix+"/client-inference-live", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if err := conn.SetReadDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatal(err)
	}
	proof := strings.Repeat("X", 43)
	writeClientInferenceFrame(t, conn, map[string]any{
		"type": "begin", "mode": "live", "message": "Read notes", "root_source": "chatgpt_plan",
		"root_model": "fixture/device", "turn_proof": proof, "client_tools": []string{readTool, "unregistered"},
	})
	var accepted clientInferenceAcceptedFrame
	if err := conn.ReadJSON(&accepted); err != nil || accepted.Type != "accepted" || accepted.TurnID == "" {
		t.Fatalf("accept: %+v, %v", accepted, err)
	}
	var infer clientInferenceInferFrame
	if err := conn.ReadJSON(&infer); err != nil || infer.Type != "infer" || infer.ID == "" || infer.Model != "fixture/device" {
		t.Fatalf("infer: %+v, %v", infer, err)
	}
	offered := map[string]bool{}
	for _, tool := range infer.Tools {
		offered[tool.Name] = true
	}
	if !offered[readTool] || offered[hiddenTool] || offered["unregistered"] {
		t.Fatalf("invalid tool intersection: %v", offered)
	}

	writeClientInferenceFrame(t, conn, map[string]any{
		"type": "result", "id": infer.ID, "input_tokens": 1, "output_tokens": 1,
		"tool_calls": []clientInferenceToolCall{{ID: "fixture_call", Name: readTool, Arguments: `{"path":"note.txt"}`}},
	})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	events, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+prefix+"/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	events.Header.Set(protocol.Header, "3")
	stream, err := http.DefaultClient.Do(events)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stream.Body.Close() }()
	if stream.StatusCode != http.StatusOK {
		t.Fatalf("events status %d", stream.StatusCode)
	}
	scanner := bufio.NewScanner(stream.Body)
	eventOfType := func(want string) orchestrator.Event {
		t.Helper()
		for scanner.Scan() {
			line := scanner.Text()
			if !strings.HasPrefix(line, "data: ") {
				continue
			}
			var event orchestrator.Event
			if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &event); err != nil {
				t.Fatal(err)
			}
			if event.Type == want && event.TurnID != nil && *event.TurnID == accepted.TurnID {
				return event
			}
		}
		t.Fatalf("events missing %s: %v", want, scanner.Err())
		return orchestrator.Event{}
	}
	request := eventOfType(orchestrator.EventAgentToolRequest)
	if request.Payload["tool_name"] != readTool || request.Payload["kind"] != "client" {
		t.Fatalf("unexpected tool request: %+v", request.Payload)
	}
	sig, _ := request.Payload["signature"].(map[string]any)
	if sig["alg"] != "EdDSA" || sig["kid"] != "relay_test" || sig["sig"] == "" {
		t.Fatalf("tool request not signed: %v", sig)
	}
	call, _ := request.Payload["call_id"].(string)
	if call == "" || call == "fixture_call" {
		t.Fatalf("missing server-generated call id: %q", call)
	}
	scoped, _ := sig["scoped"].(map[string]any)
	sigText, _ := scoped["sig"].(string)
	rawSig, err := base64.RawURLEncoding.DecodeString(sigText)
	preimage := "envai-teams:client-tool:scope:v1\n" + chatID + "\n" + accepted.TurnID + "\n" + call + "\n" + readTool + "\n" + `{"path":"note.txt"}`
	if err != nil || !ed25519.Verify(public, []byte(preimage), rawSig) {
		t.Fatalf("invalid signature binding to chat/turn/call: %v", err)
	}
	submit := func(candidate string, otherKey bool) int {
		t.Helper()
		body, err := json.Marshal(map[string]string{"call_id": call, "output": "fixture file contents"})
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL+prefix+"/tool-output", strings.NewReader(string(body)))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set(protocol.Header, "3")
		if candidate != "" {
			req.Header.Set(localDelegationTurnProofHeader, candidate)
		}
		if otherKey {
			req.Header.Set("X-Fixture-Other-Key", "true")
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		return res.StatusCode
	}
	for _, attempt := range []struct {
		proof string
		other bool
	}{{"", false}, {strings.Repeat("Y", 43), false}, {proof, true}} {
		if status := submit(attempt.proof, attempt.other); status != http.StatusConflict {
			t.Fatalf("unbound tool result status %d", status)
		}
	}
	if status := submit(proof, false); status != http.StatusNoContent {
		t.Fatalf("bound tool result status %d", status)
	}
	var next clientInferenceInferFrame
	if err := conn.ReadJSON(&next); err != nil || next.Type != "infer" || next.ID == "" || next.ID == infer.ID {
		t.Fatalf("continuation: %+v, %v", next, err)
	}
	found := false
	for _, msg := range next.Messages {
		if msg.Role == "tool" && msg.ToolCallID == "fixture_call" && msg.Content == "fixture file contents" {
			found = true
		}
	}
	if !found {
		t.Fatalf("tool result missing in continuation: %+v", next.Messages)
	}
	writeClientInferenceFrame(t, conn, map[string]any{"type": "delta", "id": next.ID, "delta": "Done"})
	writeClientInferenceFrame(t, conn, map[string]any{"type": "result", "id": next.ID, "text": "Done", "input_tokens": 2, "output_tokens": 1})
	delta := eventOfType(orchestrator.EventAgentTextDelta)
	if delta.Payload["delta"] != "Done" {
		t.Fatalf("unexpected canonical delta: %v", delta.Payload)
	}
	eventOfType(orchestrator.EventTurnCompleted)
	if len(provider.models()) != 0 {
		t.Fatalf("unexpected hosted fallback: %v", provider.models())
	}
}
