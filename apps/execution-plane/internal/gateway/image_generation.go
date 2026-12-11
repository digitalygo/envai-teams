package gateway

import (
	"net/http"
	"os"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/imagegen"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
)

const imageNotificationPath = "/api/v1/atp/v3/image-generations/notifications"

func configureImageGeneration(runtime *orchestrator.Runtime) {
	base, webhook := os.Getenv("IMAGE_GENERATION_CONTROL_URL"), os.Getenv("IMAGE_GENERATION_WEBHOOK_URL")
	if base == "" || webhook == "" {
		return
	}
	runtime.SetImageGenerator(imagegen.NewClient(imagegen.Config{ControlPlaneBaseURL: base, WebhookURL: webhook}, nil))
}

func acknowledgeImageNotification(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}
