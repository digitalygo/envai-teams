package chat

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
)

func TestForegroundScopedProofBindsEnvelope(t *testing.T) {
	t.Parallel()
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	provider := &scriptedProvider{parent: []orchestrator.ProviderResponse{
		toolCallResponse("call_1", "send_email", `{"to":"synthetic@example.test","subject":"hello"}`),
		textResponse("sent"),
	}}
	mgr := managerWithClientTools(t, provider, []clienttools.Definition{sendEmailDef(time.Hour)})
	signer := clienttools.NewSigner(chatPrivacySigningKey{kid: "sig_test", privateKey: privateKey})
	mgr.cfg.RequestSigner = signer
	currentChat := getTestChat(t, mgr)
	if err := currentChat.StartTurn(testAuthContext(), "send the requested message"); err != nil {
		t.Fatal(err)
	}
	event := waitForEventType(t, currentChat, orchestrator.EventAgentToolRequest)
	if event.ChatID != testChatID {
		t.Fatalf("envelope chat_id = %q, want %q", event.ChatID, testChatID)
	}
	if event.TurnID == nil || *event.TurnID == "" {
		t.Fatalf("envelope turn_id missing: %+v", event)
	}
	callID := event.Payload["call_id"].(string)
	toolName := event.Payload["tool_name"].(string)
	args := event.Payload["args"].(map[string]any)
	signature := event.Payload["signature"].(map[string]any)
	scoped := signature["scoped"].(map[string]any)
	if scoped["version"] != 1 || scoped["kid"] != "sig_test" {
		t.Fatalf("scoped = %v", scoped)
	}
	argsJSON, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	canonicalArgs, err := clienttools.CanonicalizeJSON(argsJSON)
	if err != nil {
		t.Fatal(err)
	}
	legacyPreimage := callID + "\n" + toolName + "\n" + string(canonicalArgs)
	legacySig, err := base64.RawURLEncoding.DecodeString(signature["sig"].(string))
	if err != nil {
		t.Fatal(err)
	}
	if !ed25519.Verify(publicKey, []byte(legacyPreimage), legacySig) {
		t.Error("legacy proof does not verify over emitted args")
	}
	scopedPreimage := "envai-teams:client-tool:scope:v1\n" + event.ChatID + "\n" + *event.TurnID + "\n" + callID + "\n" + toolName + "\n" + string(canonicalArgs)
	scopedSig, err := base64.RawURLEncoding.DecodeString(scoped["sig"].(string))
	if err != nil {
		t.Fatal(err)
	}
	if !ed25519.Verify(publicKey, []byte(scopedPreimage), scopedSig) {
		t.Error("scoped proof does not verify over envelope")
	}
	tamperedPreimage := "envai-teams:client-tool:scope:v1\n" + "cht_other" + "\n" + *event.TurnID + "\n" + callID + "\n" + toolName + "\n" + string(canonicalArgs)
	if ed25519.Verify(publicKey, []byte(tamperedPreimage), scopedSig) {
		t.Error("scoped proof verifies with rebound chat")
	}
	if err := currentChat.ResolveClientTool(callID, `{"sent":true}`, false, testAPIKeyID); err != nil {
		t.Fatal(err)
	}
	waitForEventType(t, currentChat, orchestrator.EventTurnCompleted)
}
