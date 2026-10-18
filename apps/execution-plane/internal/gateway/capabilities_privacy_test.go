package gateway

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
)

func TestCapabilitiesAdvertiseConfiguredPrivacyEvent(t *testing.T) {
	t.Setenv("CHAT_ATTACHMENTS_ENABLED", "false")
	api := &api{piiService: &pii.Service{}}
	recorder := httptest.NewRecorder()
	api.capabilities(recorder, v3TestRequest(http.MethodGet, "/api/v1/atp/v3/capabilities", nil))
	var response CapabilitiesResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(response.EventTypes, "turn.dictionary.delta") || !slices.Contains(response.Features, "pii_anonymization") {
		t.Fatalf("privacy capability missing: %+v", response)
	}
}
