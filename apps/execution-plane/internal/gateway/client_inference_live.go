package gateway

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
)

type liveClientInferenceBegin struct {
	Type        string   `json:"type"`
	Mode        string   `json:"mode"`
	Message     string   `json:"message"`
	RootSource  string   `json:"root_source"`
	RootModel   string   `json:"root_model"`
	TurnProof   string   `json:"turn_proof"`
	ClientTools []string `json:"client_tools,omitempty"`
}

func decodeLiveClientInferenceBegin(raw []byte) (message, rootModel, proof string, tools []string, ok bool) {
	if hasAmbiguousJSONKeys(raw) {
		return "", "", "", nil, false
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var begin liveClientInferenceBegin
	if err := decoder.Decode(&begin); err != nil {
		return "", "", "", nil, false
	}
	var extra json.RawMessage
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return "", "", "", nil, false
	}
	if begin.Type != "begin" || begin.Mode != "live" || begin.RootSource != orchestrator.ClientInferenceSourcePlan ||
		strings.TrimSpace(begin.Message) == "" || begin.RootModel == "" || strings.TrimSpace(begin.RootModel) != begin.RootModel ||
		!validLocalDelegationTurnProof(begin.TurnProof) || len(begin.ClientTools) > 64 {
		return "", "", "", nil, false
	}
	seen := make(map[string]bool, len(begin.ClientTools))
	for _, name := range begin.ClientTools {
		if name == "" || strings.TrimSpace(name) != name || len(name) > 128 || seen[name] {
			return "", "", "", nil, false
		}
		seen[name] = true
	}
	return begin.Message, begin.RootModel, begin.TurnProof, begin.ClientTools, true
}
