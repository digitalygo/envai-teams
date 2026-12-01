package gateway

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/protocol"
)

func TestTurnModelOverrideCapabilityOnlyAdvertisedForV3(t *testing.T) {
	for _, version := range []int{2, 3} {
		for _, nativeTasks := range []bool{false, true} {
			capabilities := CapabilitiesWithExtensions(version, nativeTasks)
			if got := slices.Contains(capabilities.Features, "turn_model_override"); got != (version == 3) {
				t.Fatalf("v%d native=%v turn_model_override = %v", version, nativeTasks, got)
			}
			if got := slices.Contains(capabilities.Features, "strict_model"); got != (version == 3 && nativeTasks) {
				t.Fatalf("v%d native=%v strict_model = %v", version, nativeTasks, got)
			}
		}
	}
	if slices.Contains(Capabilities().Features, "turn_model_override") {
		t.Fatal("legacy capabilities advertise turn_model_override")
	}
	if !slices.Contains(CapabilitiesFor(3).Features, "turn_model_override") {
		t.Fatal("v3 capabilities omit turn_model_override")
	}
	if slices.Contains(CapabilitiesFor(3).Features, "strict_model") {
		t.Fatal("v3 capabilities without native extension advertise strict_model")
	}
	if slices.Contains(CapabilitiesFor(2).Features, "turn_model_override") {
		t.Fatal("legacy capabilities advertise turn_model_override")
	}
}

func TestTurnModelOverrideCapabilityAdvertisedOverHTTP(t *testing.T) {
	for _, tc := range []struct {
		version int
		path    string
		native  bool
		want    bool
	}{
		{2, "/api/v1/capabilities", false, false},
		{2, "/api/v1/capabilities", true, false},
		{3, "/api/v1/atp/v3/capabilities", false, true},
		{3, "/api/v1/atp/v3/capabilities", true, true},
	} {
		request := v3TestRequest(http.MethodGet, tc.path, nil)
		if tc.native {
			request.Header.Set(protocol.ExtensionsHeader, protocol.NativeTasksExtension)
		}
		recorder := httptest.NewRecorder()
		(&api{}).capabilities(recorder, request)
		if recorder.Code != http.StatusOK {
			t.Fatalf("v%d native=%v status = %d, body %s", tc.version, tc.native, recorder.Code, recorder.Body.String())
		}
		var response CapabilitiesResponse
		if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
			t.Fatalf("v%d native=%v decode: %v", tc.version, tc.native, err)
		}
		if got := slices.Contains(response.Features, "turn_model_override"); got != tc.want {
			t.Fatalf("v%d native=%v turn_model_override = %v, want %v", tc.version, tc.native, got, tc.want)
		}
		if tc.version == 3 && !tc.native && slices.Contains(response.Features, "strict_model") {
			t.Fatalf("v%d without native extension advertises strict_model", tc.version)
		}
	}
}
