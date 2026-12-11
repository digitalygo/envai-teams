package gateway

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
)

func TestImageNotificationIsStatelessAcknowledgement(t *testing.T) {
	for _, payload := range []string{`{"id":"forged","status":"succeeded","download_url":"http://attacker"}`, `invalid`, strings.Repeat("x", 3<<20)} {
		response := httptest.NewRecorder()
		acknowledgeImageNotification(response, httptest.NewRequest(http.MethodPost, imageNotificationPath, strings.NewReader(payload)))
		if response.Code != http.StatusNoContent || response.Body.Len() != 0 || response.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("notification retained or reflected payload")
		}
	}
}

func TestImageConfigurationCanRemainDisabled(t *testing.T) {
	runtime := orchestrator.NewRuntime(nil, nil, subagent.Config{})
	for _, values := range [][2]string{{"", ""}, {"http://control-plane", ""}, {"http://control-plane", "https://example.test" + imageNotificationPath}} {
		t.Setenv("IMAGE_GENERATION_CONTROL_URL", values[0])
		t.Setenv("IMAGE_GENERATION_WEBHOOK_URL", values[1])
		configureImageGeneration(runtime)
	}
}
