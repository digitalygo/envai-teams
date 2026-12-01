package gateway

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestCapabilitiesScopeSignatureGating(t *testing.T) {
	t.Setenv("CHAT_ATTACHMENTS_ENABLED", "false")
	cases := []struct {
		name   string
		api    *api
		target string
		want   bool
	}{
		{name: "v3 configured", api: &api{clientToolSignerConfigured: true}, target: "/api/v1/atp/v3/capabilities", want: true},
		{name: "v3 unconfigured", api: &api{}, target: "/api/v1/atp/v3/capabilities", want: false},
		{name: "v2 configured", api: &api{clientToolSignerConfigured: true}, target: "/api/v1/capabilities", want: false},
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
			got := slices.Contains(response.Features, "client_tool_scope_signature_v1")
			if got != tc.want {
				t.Fatalf("scope feature = %v, want %v: %+v", got, tc.want, response)
			}
			count := 0
			for _, feature := range response.Features {
				if feature == "client_tool_scope_signature_v1" {
					count++
				}
			}
			if tc.want && count != 1 {
				t.Fatalf("scope feature count = %d, want 1", count)
			}
		})
	}
}
