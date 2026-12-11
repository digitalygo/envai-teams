package protocol

import (
	"net/http"
	"strings"
)

const ExtensionsHeader = "X-Envai-Extensions"
const NativeTasksExtension = "native-tasks-v1"

func NativeTasksRequested(r *http.Request, version int) bool {
	if version != Current {
		return false
	}
	for _, value := range r.Header.Values(ExtensionsHeader) {
		for _, token := range strings.Split(value, ",") {
			if strings.TrimSpace(token) == NativeTasksExtension {
				return true
			}
		}
	}
	return false
}

func AcknowledgeExtensions(w http.ResponseWriter, enabled bool) {
	w.Header().Add("Vary", ExtensionsHeader)
	if enabled {
		w.Header().Set(ExtensionsHeader, NativeTasksExtension)
	}
}
