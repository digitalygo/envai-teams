package gateway

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/protocol"
)

func TestAgentSetChatTitlePermissionCapability(t *testing.T) {
	const feature = "agent_set_chat_title_permission"
	if slices.Contains(Capabilities().Features, feature) || slices.Contains(CapabilitiesFor(2).Features, feature) {
		t.Fatal("legacy v2 advertises the v3 title permission capability")
	}
	for _, tc := range []struct {
		version int
		path    string
		native  bool
	}{
		{2, "/api/v1/capabilities", false},
		{2, "/api/v1/capabilities", true},
		{3, "/api/v1/atp/v3/capabilities", false},
		{3, "/api/v1/atp/v3/capabilities", true},
	} {
		if got := slices.Contains(CapabilitiesWithExtensions(tc.version, tc.native).Features, feature); got != (tc.version == 3) {
			t.Fatalf("v%d native=%v feature=%v", tc.version, tc.native, got)
		}
		req := v3TestRequest(http.MethodGet, tc.path, nil)
		if tc.native {
			req.Header.Set(protocol.ExtensionsHeader, protocol.NativeTasksExtension)
		}
		recorder := httptest.NewRecorder()
		(&api{}).capabilities(recorder, req)
		if recorder.Code != http.StatusOK {
			t.Fatalf("status %d: %s", recorder.Code, recorder.Body.String())
		}
		var response CapabilitiesResponse
		if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		if got := slices.Contains(response.Features, feature); got != (tc.version == 3) {
			t.Fatalf("HTTP v%d native=%v feature=%v", tc.version, tc.native, got)
		}
		if !slices.Contains(response.Features, "chat_title") {
			t.Fatal("existing chat_title capability was removed")
		}
	}
}
