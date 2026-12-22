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
	if !slices.Contains(response.EventTypes, "turn.dictionary.delta") || !slices.Contains(response.EventTypes, "turn.anonymization.started") || !slices.Contains(response.EventTypes, "turn.anonymization.finished") || !slices.Contains(response.Features, "pii_anonymization") {
		t.Fatalf("privacy capability missing: %+v", response)
	}
}

func TestCapabilitiesPrivacyGating(t *testing.T) {
	t.Setenv("CHAT_ATTACHMENTS_ENABLED", "false")
	cases := []struct {
		name   string
		api    *api
		target string
		want   bool
	}{
		{name: "v3 configured", api: &api{piiService: &pii.Service{}}, target: "/api/v1/atp/v3/capabilities", want: true},
		{name: "v3 unconfigured", api: &api{}, target: "/api/v1/atp/v3/capabilities", want: false},
		{name: "v2 configured", api: &api{piiService: &pii.Service{}}, target: "/api/v1/capabilities", want: false},
		{name: "v2 unconfigured", api: &api{}, target: "/api/v1/capabilities", want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			tc.api.capabilities(recorder, v3TestRequest(http.MethodGet, tc.target, nil))
			var response CapabilitiesResponse
			if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
				t.Fatal(err)
			}
			gotDelta := slices.Contains(response.EventTypes, "turn.dictionary.delta")
			gotStarted := slices.Contains(response.EventTypes, "turn.anonymization.started")
			gotFinished := slices.Contains(response.EventTypes, "turn.anonymization.finished")
			gotFeature := slices.Contains(response.Features, "pii_anonymization")
			if gotDelta != tc.want || gotStarted != tc.want || gotFinished != tc.want || gotFeature != tc.want {
				t.Fatalf("gating delta=%v started=%v finished=%v feature=%v want %v: %+v", gotDelta, gotStarted, gotFinished, gotFeature, tc.want, response)
			}
		})
	}
}
