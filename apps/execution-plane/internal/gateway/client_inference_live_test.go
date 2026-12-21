package gateway

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDecodeLiveClientInferenceBegin(t *testing.T) {
	proof := strings.Repeat("X", 43)
	valid := `{"type":"begin","mode":"live","message":"review the workspace","root_source":"chatgpt_plan","root_model":"fixture","turn_proof":"` + proof + `","client_tools":["workspace_read"]}`
	message, model, gotProof, tools, ok := decodeLiveClientInferenceBegin([]byte(valid))
	if !ok || message != "review the workspace" || model != "fixture" || gotProof != proof || len(tools) != 1 || tools[0] != "workspace_read" {
		t.Fatalf("unexpected live begin parse: %q %q %t %v", message, model, ok, tools)
	}
	for name, payload := range map[string]string{
		"simulator":         strings.Replace(valid, `"live"`, `"simulation"`, 1),
		"project":           strings.Replace(valid, `"chatgpt_plan"`, `"project"`, 1),
		"absent-proof":      strings.Replace(valid, `"turn_proof":"`+proof+`",`, "", 1),
		"missing-model":     strings.Replace(valid, `"root_model":"fixture",`, "", 1),
		"duplicate proof":   strings.Replace(valid, `"turn_proof":`, `"TURN_PROOF":"`+proof+`","turn_proof":`, 1),
		"trailing junk":     valid + "!",
		"unsupported field": strings.Replace(valid, `"client_tools":`, `"attachments":[],"client_tools":`, 1),
		"duplicate tool":    strings.Replace(valid, `["workspace_read"]`, `["workspace_read","workspace_read"]`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			if _, _, _, _, ok := decodeLiveClientInferenceBegin([]byte(payload)); ok {
				t.Fatal("invalid live begin was accepted")
			}
		})
	}
	if _, _, _, _, ok := decodeClientInferenceBegin([]byte(valid)); ok {
		t.Fatal("simulator accepted a live begin")
	}
}

func TestLiveClientInferenceEnabledByDefault(t *testing.T) {
	t.Setenv("ENVAI_CLIENT_INFERENCE_RELAY_ENABLED", "")
	if !liveClientInferenceEnabled() {
		t.Fatal("live relay should be enabled by default")
	}
}

func TestLiveClientInferenceCanBeDisabled(t *testing.T) {
	t.Setenv("ENVAI_CLIENT_INFERENCE_RELAY_ENABLED", "false")
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/api/v1/atp/v3/chats/example/client-inference-live", nil)
	new(api).clientInferenceLiveChat(response, request)
	if response.Code != http.StatusNotFound {
		t.Fatalf("disabled route returned %d, want 404", response.Code)
	}
}
