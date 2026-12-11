package protocol

import (
	"net/http/httptest"
	"testing"
)

func TestNativeTasksNegotiation(t *testing.T) {
	for _, test := range []struct {
		header  string
		version int
		enabled bool
	}{
		{"", 3, false}, {"native-tasks-v1", 3, true}, {"unknown, native-tasks-v1", 3, true}, {"native-tasks-v1", 2, false}, {"unknown", 3, false},
	} {
		request := httptest.NewRequest("GET", "/", nil)
		request.Header.Set(ExtensionsHeader, test.header)
		got := NativeTasksRequested(request, test.version)
		if got != test.enabled {
			t.Fatalf("%+v got %v", test, got)
		}
		response := httptest.NewRecorder()
		AcknowledgeExtensions(response, got)
		if (response.Header().Get(ExtensionsHeader) == NativeTasksExtension) != got {
			t.Fatal("incorrect acknowledgment")
		}
		if response.Header().Get("Vary") != ExtensionsHeader {
			t.Fatal("missing cache variation")
		}
	}
}
