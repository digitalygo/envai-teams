package gateway

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/chat"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/protocol"
)

const maxLocalOperationBodyBytes = 80 << 10

func (a *api) localOperationsChat(w http.ResponseWriter, r *http.Request) {
	version, ok := negotiate(w, r, true)
	if !ok {
		return
	}
	if !protocol.NativeTasksRequested(r, version) {
		writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "native_tasks_required", "native-tasks-v1 extension is required")
		return
	}
	_, target, ok := a.authorizedTarget(w, r)
	if !ok {
		return
	}
	proofValues := r.Header.Values(localDelegationTurnProofHeader)
	if len(proofValues) != 1 || !validLocalDelegationTurnProof(proofValues[0]) {
		writeErrorCode(w, http.StatusUnauthorized, "unauthenticated", "invalid_turn_proof", "missing or invalid turn proof")
		return
	}
	turnProofHash := sha256.Sum256([]byte(proofValues[0]))
	op, ok := decodeLocalOperationRequest(w, r)
	if !ok {
		return
	}
	if op.Tool == "delegate_task" || op.Member != "" {
		if handled := a.localOperationPrecheck(w, r, target, op); handled {
			return
		}
	}
	c, ok := a.loadChat(w, r, target, true)
	if !ok {
		return
	}
	turnID, err := c.StartLocalOperationTurn(r.Context(), op, turnProofHash, true)
	if err != nil {
		if errors.Is(err, chat.ErrLocalClientAssignment) {
			writeErrorCode(w, http.StatusConflict, "conflict", "local_operation_conflict", "local operation expectation does not match the bound agent configuration")
			return
		}
		writeLocalOperationStartError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(map[string]any{"status": "accepted", "turn_id": turnID})
}

func decodeLocalOperationRequest(w http.ResponseWriter, r *http.Request) (orchestrator.LocalOperation, bool) {
	body, err := io.ReadAll(io.LimitReader(r.Body, maxLocalOperationBodyBytes+1))
	if err != nil || len(body) > maxLocalOperationBodyBytes {
		writeErrorCode(w, http.StatusBadRequest, "invalid_request", "invalid_request", "invalid request")
		return orchestrator.LocalOperation{}, false
	}
	op, err := parseLocalOperationBody(body)
	if err != nil {
		writeErrorCode(w, http.StatusBadRequest, "invalid_request", "invalid_request", "invalid request")
		return orchestrator.LocalOperation{}, false
	}
	normalized, err := orchestrator.NormalizeLocalOperation(op)
	if err != nil {
		writeLocalOperationValidationError(w, err)
		return orchestrator.LocalOperation{}, false
	}
	return normalized, true
}

func parseLocalOperationBody(body []byte) (orchestrator.LocalOperation, error) {
	decoder := json.NewDecoder(bytes.NewReader(body))
	token, err := decoder.Token()
	if err != nil {
		return orchestrator.LocalOperation{}, err
	}
	if delim, ok := token.(json.Delim); !ok || delim != '{' {
		return orchestrator.LocalOperation{}, errors.New("body must be a JSON object")
	}
	var op orchestrator.LocalOperation
	seen := make(map[string]bool)
	for decoder.More() {
		keyToken, err := decoder.Token()
		if err != nil {
			return orchestrator.LocalOperation{}, err
		}
		key, ok := keyToken.(string)
		if !ok {
			return orchestrator.LocalOperation{}, errors.New("body must be a JSON object")
		}
		if seen[key] {
			return orchestrator.LocalOperation{}, errors.New("duplicate field")
		}
		seen[key] = true
		switch key {
		case "tool":
			if err := decoder.Decode(&op.Tool); err != nil {
				return orchestrator.LocalOperation{}, err
			}
		case "arguments":
			if err := decoder.Decode(&op.Arguments); err != nil {
				return orchestrator.LocalOperation{}, err
			}
		case "expected_source":
			if err := decoder.Decode(&op.ExpectedSource); err != nil {
				return orchestrator.LocalOperation{}, err
			}
		case "expected_model":
			if err := decoder.Decode(&op.ExpectedModel); err != nil {
				return orchestrator.LocalOperation{}, err
			}
		case "member":
			if err := decoder.Decode(&op.Member); err != nil {
				return orchestrator.LocalOperation{}, err
			}
		default:
			return orchestrator.LocalOperation{}, errors.New("unknown field")
		}
	}
	if _, err := decoder.Token(); err != nil {
		return orchestrator.LocalOperation{}, err
	}
	var trailing json.RawMessage
	if err := decoder.Decode(&trailing); err != io.EOF {
		return orchestrator.LocalOperation{}, errors.New("body must be a single JSON object")
	}
	if op.Tool == "" || len(op.Arguments) == 0 {
		return orchestrator.LocalOperation{}, errors.New("tool and arguments are required")
	}
	return op, nil
}

func (a *api) localOperationPrecheck(w http.ResponseWriter, r *http.Request, target auth.ChatTarget, op orchestrator.LocalOperation) bool {
	team, err := a.boundTeam(r.Context(), target)
	if err != nil {
		writeErrorCode(w, http.StatusServiceUnavailable, "server_error", "local_operation_unavailable", "local operation is unavailable")
		return true
	}
	if op.Tool == "delegate_task" {
		member, source, model, err := orchestrator.ValidateDelegateExpectation(op, team)
		if err != nil {
			writeLocalOperationTeamError(w, err, localOperationTargetName(op))
			return true
		}
		if source == orchestrator.LocalSourceClient {
			writeClientAssignment(w, clientAssignment{Agent: member.Agent.Name, Model: model})
			return true
		}
		return false
	}
	if err := orchestrator.ValidateLocalOperationAgainstTeam(op, team); err != nil {
		writeLocalOperationTeamError(w, err, localOperationTargetName(op))
		return true
	}
	return false
}

func localOperationTargetName(op orchestrator.LocalOperation) string {
	if op.Tool == "delegate_task" {
		if args, err := parseLocalDelegateArgs(op); err == nil {
			return args.SubagentType
		}
	}
	return op.Member
}

func writeLocalOperationTeamError(w http.ResponseWriter, err error, targetName string) {
	switch {
	case errors.Is(err, orchestrator.ErrClientInferenceUnavailable):
		writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "client_inference_unavailable", "client inference unavailable: malformed "+orchestrator.PlanModelConfigKey)
	case errors.Is(err, orchestrator.ErrLocalUnknownMember):
		writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "unknown_agent", "unknown agent type: "+targetName)
	case errors.Is(err, orchestrator.ErrLocalExpectationMismatch):
		writeErrorCode(w, http.StatusConflict, "conflict", "local_operation_conflict", "local operation expectation does not match the bound agent configuration")
	default:
		writeLocalOperationValidationError(w, err)
	}
}

type clientAssignment struct {
	Agent string
	Model string
}

func writeClientAssignment(w http.ResponseWriter, assignment clientAssignment) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"status": "client_assignment",
		"agent":  assignment.Agent,
		"model":  assignment.Model,
	})
}

func (a *api) boundTeam(ctx context.Context, target auth.ChatTarget) (orchestrator.TeamDefinition, error) {
	if a.mgr == nil {
		return orchestrator.TeamDefinition{}, errors.New("chat manager is not configured")
	}
	return a.mgr.ResolveBoundTeam(ctx, target.ProjectID, target.WorkspaceID, target.ChatID)
}

type localDelegateArgs struct {
	SubagentType string
}

func parseLocalDelegateArgs(op orchestrator.LocalOperation) (localDelegateArgs, error) {
	var args struct {
		SubagentType string `json:"subagent_type"`
	}
	if err := json.Unmarshal(op.Arguments, &args); err != nil || args.SubagentType == "" {
		return localDelegateArgs{}, &orchestrator.LocalOperationError{Message: "subagent_type is required"}
	}
	return localDelegateArgs{SubagentType: args.SubagentType}, nil
}

func writeLocalOperationValidationError(w http.ResponseWriter, err error) {
	var invalid *orchestrator.LocalOperationError
	if errors.As(err, &invalid) {
		writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "invalid_local_operation", "local operation is invalid")
		return
	}
	writeErrorCode(w, http.StatusBadRequest, "invalid_request", "invalid_request", "invalid request")
}

func writeLocalOperationStartError(w http.ResponseWriter, err error) {
	var invalid *orchestrator.LocalOperationError
	switch {
	case errors.As(err, &invalid):
		writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "invalid_local_operation", "local operation is invalid")
	case errors.Is(err, orchestrator.ErrLocalExpectationMismatch):
		writeErrorCode(w, http.StatusConflict, "conflict", "local_operation_conflict", "local operation expectation does not match the bound agent configuration")
	case errors.Is(err, orchestrator.ErrLocalUnknownMember):
		writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "unknown_agent", "unknown agent type")
	case errors.Is(err, orchestrator.ErrClientInferenceUnavailable):
		writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "client_inference_unavailable", "client inference unavailable: malformed "+orchestrator.PlanModelConfigKey)
	case errors.Is(err, chat.ErrTurnInProgress):
		writeErrorCode(w, http.StatusConflict, "conflict", "turn_in_progress", "turn already in progress")
	case errors.Is(err, chat.ErrInvalidMessage):
		writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "invalid_local_operation", "local operation is invalid")
	case errors.Is(err, auth.ErrKeyRevoked), errors.Is(err, auth.ErrKeyExpired), errors.Is(err, auth.ErrTokenExpired), errors.Is(err, auth.ErrProjectUnavailable), errors.Is(err, auth.ErrKeyNotFound), errors.Is(err, auth.ErrKeyHashMismatch), errors.Is(err, auth.ErrKeyProjectMismatch), errors.Is(err, auth.ErrInvalidClaims):
		writeError(w, http.StatusUnauthorized, "unauthenticated", "invalid token")
	case errors.Is(err, auth.ErrDatabase):
		writeError(w, http.StatusServiceUnavailable, "unavailable", "authorization service unavailable")
	case errors.Is(err, chat.ErrDraining):
		writeErrorCode(w, http.StatusServiceUnavailable, "server_error", "gateway_draining", "gateway draining")
	case errors.Is(err, chat.ErrBillingUnavailable):
		writeErrorCode(w, http.StatusServiceUnavailable, "server_error", "billing_unavailable", "billing control-plane unavailable")
	default:
		var denial *chat.BillingDenied
		if errors.As(err, &denial) {
			writeBillingDenial(w, denial.Denial)
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error", "internal error")
	}
}
