package gateway

import (
	"net/http"
	"strings"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/protocol"
)

func negotiate(w http.ResponseWriter, r *http.Request, mutation bool) (int, bool) {
	version, valid := protocol.Selected(r)
	if !valid {
		writeErrorCode(w, http.StatusBadRequest, "invalid_request", "unsupported_contract_version", "supported contract versions are 2 and 3")
		return 0, false
	}
	versioned := strings.HasPrefix(r.URL.Path, protocol.V3Prefix)
	if (versioned && version != protocol.Current) || (mutation && (!versioned || version != protocol.Current)) {
		upgradeRequired(w)
		return 0, false
	}
	protocol.Acknowledge(w, version)
	protocol.AcknowledgeExtensions(w, protocol.NativeTasksRequested(r, version))
	return version, true
}

func upgradeRequired(w http.ResponseWriter) {
	w.Header().Set(protocol.RequiredHeader, "3")
	w.Header().Add("Vary", protocol.Header)
	writeErrorCode(w, http.StatusUpgradeRequired, "compatibility_error", "contract_upgrade_required", "use contract version 3 and the /api/v1/atp/v3 route namespace")
}
