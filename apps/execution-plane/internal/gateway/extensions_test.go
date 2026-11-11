package gateway

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/protocol"
)

func TestCapabilitiesExtensionNegotiation(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		request := v3TestRequest(http.MethodGet, "/api/v1/atp/v3/capabilities", nil)
		if enabled {
			request.Header.Set(protocol.ExtensionsHeader, protocol.NativeTasksExtension)
		}
		recorder := httptest.NewRecorder()
		(&api{}).capabilities(recorder, request)
		var response CapabilitiesResponse
		if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		if slices.Contains(response.Families, "task") != enabled || slices.Contains(response.Features, "strict_model") != enabled || slices.Contains(response.EventTypes, "task.event") != enabled {
			t.Fatal(response)
		}
		for _, feature := range []string{"finite_choice_classification", "independent_jobs", "originless_deliveries"} {
			if slices.Contains(response.Features, feature) != enabled {
				t.Fatalf("feature %s enabled=%v", feature, enabled)
			}
		}
		if !enabled && len(response.Families) != 3 {
			t.Fatal(response.Families)
		}
		if (recorder.Header().Get(protocol.ExtensionsHeader) == protocol.NativeTasksExtension) != enabled {
			t.Fatal("missing extension acknowledgment")
		}
	}
	if slices.Contains(CapabilitiesFor(3).Families, "task") {
		t.Fatal("default discovery is extended")
	}
}

func TestExtensionAcknowledgmentOnNegotiatedRoutes(t *testing.T) {
	for _, path := range []string{"messages", "events", "delegations", "deliveries", "tasks/task_1", "tasks/task_1/cancel", "classify-phase", "classify-choice", "jobs"} {
		for _, enabled := range []bool{false, true} {
			request := v3TestRequest(http.MethodPost, "/api/v1/atp/v3/chats/cht_1/"+path, nil)
			if enabled {
				request.Header.Add(protocol.ExtensionsHeader, "unknown")
				request.Header.Add(protocol.ExtensionsHeader, " other, native-tasks-v1 ")
			}
			recorder := httptest.NewRecorder()
			version, ok := negotiate(recorder, request, true)
			if !ok || version != 3 {
				t.Fatal("negotiation failed", path)
			}
			if (recorder.Header().Get(protocol.ExtensionsHeader) == protocol.NativeTasksExtension) != enabled {
				t.Fatal("incorrect acknowledgment", path)
			}
		}
	}
	for _, test := range []struct {
		version, token string
		mutation       bool
		status         int
	}{
		{"2", "native-tasks-v1", false, 200}, {"2", "native-tasks-v1", true, 426}, {"3", "NATIVE-TASKS-V1", false, 200}, {"4", "native-tasks-v1", false, 400},
	} {
		request := httptest.NewRequest("GET", "/api/v1/capabilities", nil)
		request.Header.Set(protocol.Header, test.version)
		request.Header.Set(protocol.ExtensionsHeader, test.token)
		recorder := httptest.NewRecorder()
		_, ok := negotiate(recorder, request, test.mutation)
		if ok != (test.status == 200) || recorder.Code != test.status {
			t.Fatal(test, recorder.Code)
		}
		if recorder.Header().Get(protocol.ExtensionsHeader) != "" {
			t.Fatal("unsupported extension was acknowledged")
		}
	}
}
