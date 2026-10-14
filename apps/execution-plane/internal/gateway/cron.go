package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"
	"unicode/utf8"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/chat"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/cron"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/go-chi/chi/v5"
)

type cronDeliveryBody struct {
	LeaseToken string `json:"lease_token"`
}

func (a *api) deliverCronOccurrence(w http.ResponseWriter, r *http.Request) {
	if a.cronAuth == nil {
		writeCronError(w, http.StatusServiceUnavailable, "configuration_error", "cron service is not configured")
		return
	}
	body, err := a.cronAuth.VerifyRequest(r, cron.AudienceExecutionPlane, r.Body)
	if err != nil {
		writeCronAuthError(w, err)
		return
	}
	occurrenceID := chi.URLParam(r, "occurrence_id")
	if !cron.ValidID(occurrenceID, "occ") {
		writeCronError(w, http.StatusNotFound, "not_found", "occurrence not found")
		return
	}
	var request cronDeliveryBody
	if err := decodeStrictJSON(body, &request); err != nil || !cron.ValidLeaseToken(request.LeaseToken) {
		writeCronError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	if a.cronClient == nil {
		writeCronError(w, http.StatusServiceUnavailable, "configuration_error", "cron service is not configured")
		return
	}
	occurrence, err := a.cronClient.ResolveOccurrence(r.Context(), occurrenceID, request.LeaseToken)
	if err != nil {
		writeCronRemoteError(w, err)
		return
	}
	if err := validateCronTarget(r.Context(), a.authDB, occurrence); err != nil {
		writeCronTargetError(w, err)
		return
	}
	if occurrence.Status == "admitted" || occurrence.Status == "delivered" {
		receipt := receiptFromOccurrence(occurrence)
		if cron.ValidateDeliveryReceipt(receipt) != nil {
			writeCronError(w, http.StatusBadGateway, "invalid_response", "invalid cron service response")
			return
		}
		writeCronReceipt(w, receipt)
		return
	}
	if occurrence.Status != "dispatching" {
		writeCronError(w, http.StatusConflict, "occurrence_not_deliverable", "occurrence is not deliverable")
		return
	}
	c, err := a.mgr.GetOrCreateForCron(r.Context(), occurrence.UserID, occurrence.WorkspaceID, occurrence.ChatID)
	if err != nil {
		writeCronError(w, http.StatusServiceUnavailable, "chat_context_unavailable", "chat context is unavailable")
		return
	}
	if c.UserID() != occurrence.UserID || c.WorkspaceID() != occurrence.WorkspaceID || c.ChatID() != occurrence.ChatID || c.TeamID() != occurrence.TeamID {
		writeCronError(w, http.StatusConflict, "occurrence_scope_mismatch", "occurrence target does not match the chat")
		return
	}
	deliveredAt := time.Now().UTC().Format(time.RFC3339Nano)
	dispatchMode := ""
	var duplicateReceipt cron.DeliveryReceipt
	wakeup := orchestrator.NewEvent(orchestrator.EventChatCronWakeup, nil, map[string]any{
		"cron_id":       occurrence.CronID,
		"occurrence_id": occurrence.OccurrenceID,
		"scheduled_at":  occurrence.ScheduledAt,
		"delivered_at":  deliveredAt,
		"prompt":        occurrence.Prompt,
		"target_mode":   occurrence.TargetMode,
	})
	turnID, injected, deliverErr := c.DeliverSynthetic(r.Context(), occurrence.Prompt, chat.DeliveryOptions{
		Event:  &wakeup,
		Source: "cron",
		Admission: func(ctx context.Context, turnID string, mode chat.DeliveryMode, event *orchestrator.Event) error {
			dispatchMode = cronDispatchMode(mode)
			admission, admitErr := a.cronClient.AdmitOccurrence(ctx, occurrence.OccurrenceID, request.LeaseToken, turnID, dispatchMode)
			if admitErr != nil {
				admission, admitErr = a.reconcileCronAdmission(ctx, occurrence, request.LeaseToken, turnID, dispatchMode)
			}
			if admitErr != nil {
				return admitErr
			}
			if !sameCronTarget(occurrence, admission.Occurrence) {
				return errors.New("cron admission scope mismatch")
			}
			if admission.Outcome == "already_admitted" {
				duplicateReceipt = receiptFromOccurrence(admission.Occurrence)
				return chat.ErrCronAlreadyAdmitted
			}
			if admission.Status != "admitted" && admission.Status != "delivered" || admission.TurnID != turnID || admission.DispatchMode != dispatchMode {
				return errors.New("cron admission receipt mismatch")
			}
			event.Payload["dispatch_mode"] = dispatchMode
			return nil
		},
	})
	if errors.Is(deliverErr, chat.ErrCronAlreadyAdmitted) {
		if cron.ValidateDeliveryReceipt(duplicateReceipt) != nil {
			writeCronError(w, http.StatusBadGateway, "invalid_response", "invalid cron service response")
			return
		}
		writeCronReceipt(w, duplicateReceipt)
		return
	}
	if deliverErr != nil {
		resolved, resolveErr := a.resolveCronForReconciliation(r.Context(), occurrence.OccurrenceID, request.LeaseToken)
		if resolveErr == nil && sameCronTarget(occurrence, resolved) && (resolved.Status == "admitted" || resolved.Status == "delivered") {
			receipt := receiptFromOccurrence(resolved)
			if cron.ValidateDeliveryReceipt(receipt) == nil {
				writeCronReceipt(w, receipt)
				return
			}
		}
		writeCronRemoteError(w, deliverErr)
		return
	}
	if dispatchMode == "" {
		if injected {
			dispatchMode = "turn_injected"
		} else {
			dispatchMode = "turn_started"
		}
	}
	receipt := cron.DeliveryReceipt{Status: "accepted", ChatID: occurrence.ChatID, TurnID: turnID, DispatchMode: dispatchMode}
	if cron.ValidateDeliveryReceipt(receipt) != nil {
		writeCronError(w, http.StatusBadGateway, "invalid_response", "invalid cron delivery result")
		return
	}
	writeCronReceipt(w, receipt)
}

func (a *api) reconcileCronAdmission(ctx context.Context, occurrence cron.Occurrence, leaseToken, turnID, dispatchMode string) (cron.Admission, error) {
	resolveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	resolved, err := a.cronClient.ResolveOccurrence(resolveCtx, occurrence.OccurrenceID, leaseToken)
	if err != nil {
		return cron.Admission{}, err
	}
	if !sameCronTarget(occurrence, resolved) {
		return cron.Admission{}, errors.New("cron admission reconciliation mismatch")
	}
	if resolved.Status == "admitted" || resolved.Status == "delivered" {
		outcome := "already_admitted"
		if resolved.TurnID == turnID && resolved.DispatchMode == dispatchMode {
			outcome = "admitted"
		}
		return cron.Admission{Occurrence: resolved, Outcome: outcome}, nil
	}
	if resolved.Status != "dispatching" || ctx.Err() != nil {
		return cron.Admission{}, errors.New("cron admission could not be confirmed")
	}
	return a.cronClient.AdmitOccurrence(resolveCtx, occurrence.OccurrenceID, leaseToken, turnID, dispatchMode)
}

func (a *api) resolveCronForReconciliation(ctx context.Context, occurrenceID, leaseToken string) (cron.Occurrence, error) {
	resolveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	return a.cronClient.ResolveOccurrence(resolveCtx, occurrenceID, leaseToken)
}

func validateCronTarget(ctx context.Context, resolver chatTargetResolver, occurrence cron.Occurrence) error {
	if resolver == nil || (occurrence.TargetMode == "same_chat" && occurrence.ChatID != occurrence.OriginChatID) || (occurrence.TargetMode == "new_chat" && occurrence.ChatID == occurrence.OriginChatID) {
		return auth.ErrChatNotFound
	}
	target, err := resolver.ResolveChatTarget(ctx, occurrence.ChatID, occurrence.UserID)
	if err != nil {
		return err
	}
	if target.ChatID != occurrence.ChatID || target.WorkspaceID != occurrence.WorkspaceID || target.TeamID != occurrence.TeamID {
		return auth.ErrChatNotFound
	}
	return nil
}

func sameCronTarget(expected, actual cron.Occurrence) bool {
	return expected.OccurrenceID == actual.OccurrenceID && expected.CronID == actual.CronID && expected.UserID == actual.UserID && expected.WorkspaceID == actual.WorkspaceID && expected.OriginChatID == actual.OriginChatID && expected.ChatID == actual.ChatID && expected.TeamID == actual.TeamID && expected.TargetMode == actual.TargetMode
}

func receiptFromOccurrence(occurrence cron.Occurrence) cron.DeliveryReceipt {
	return cron.DeliveryReceipt{Status: "accepted", ChatID: occurrence.ChatID, TurnID: occurrence.TurnID, DispatchMode: occurrence.DispatchMode}
}

func cronDispatchMode(mode chat.DeliveryMode) string {
	if mode == chat.DeliveryModeInjected {
		return "turn_injected"
	}
	return "turn_started"
}

func writeCronReceipt(w http.ResponseWriter, receipt cron.DeliveryReceipt) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(receipt)
}

func writeCronAuthError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, cron.ErrNotConfigured):
		writeCronError(w, http.StatusServiceUnavailable, "configuration_error", "cron service is not configured")
	case errors.Is(err, cron.ErrBodyTooLarge):
		writeCronError(w, http.StatusRequestEntityTooLarge, "invalid_request", "request body is too large")
	case errors.Is(err, cron.ErrReplay):
		writeCronError(w, http.StatusConflict, "replay_detected", "request has already been used")
	case errors.Is(err, cron.ErrNonceCapacity):
		writeCronError(w, http.StatusServiceUnavailable, "nonce_capacity", "cron authentication is temporarily unavailable")
	default:
		writeCronError(w, http.StatusUnauthorized, "invalid_signature", "invalid cron service authentication")
	}
}

func writeCronTargetError(w http.ResponseWriter, err error) {
	if errors.Is(err, auth.ErrDatabase) {
		writeCronError(w, http.StatusServiceUnavailable, "target_unavailable", "chat target could not be verified")
		return
	}
	writeCronError(w, http.StatusNotFound, "not_found", "chat target not found")
}

func writeCronRemoteError(w http.ResponseWriter, err error) {
	if errors.Is(err, chat.ErrDeliveryInboxFull) || errors.Is(err, chat.ErrDeliveryCancelled) || errors.Is(err, chat.ErrDraining) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		writeCronError(w, http.StatusServiceUnavailable, "delivery_unavailable", "cron delivery could not be admitted")
		return
	}
	if errors.Is(err, chat.ErrInvalidMessage) {
		writeCronError(w, http.StatusUnprocessableEntity, "validation_error", "cron prompt is invalid")
		return
	}
	var remote *cron.Error
	if errors.As(err, &remote) {
		switch remote.Status {
		case http.StatusServiceUnavailable:
			writeCronError(w, http.StatusServiceUnavailable, "cron_service_unavailable", "cron service is unavailable")
		case http.StatusNotFound:
			writeCronError(w, http.StatusNotFound, "occurrence_not_found", "occurrence not found")
		case http.StatusConflict:
			writeCronError(w, http.StatusConflict, "occurrence_conflict", "occurrence cannot be delivered")
		case http.StatusUnprocessableEntity:
			writeCronError(w, http.StatusUnprocessableEntity, "validation_error", "occurrence request was rejected")
		default:
			writeCronError(w, http.StatusBadGateway, "cron_service_error", "cron service request failed")
		}
		return
	}
	writeCronError(w, http.StatusBadGateway, "cron_service_error", "cron service request failed")
}

func writeCronError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": code, "message": message}})
}

func decodeStrictJSON(body []byte, target any) error {
	if err := validateUniqueJSONObject(body); err != nil {
		return err
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return errors.New("trailing JSON")
	}
	return nil
}

func validateUniqueJSONObject(body []byte) error {
	if !utf8.Valid(body) {
		return errors.New("invalid UTF-8")
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	opening, err := decoder.Token()
	if err != nil || opening != json.Delim('{') {
		return errors.New("invalid JSON object")
	}
	keys := make(map[string]struct{})
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return err
		}
		key, ok := token.(string)
		if !ok {
			return errors.New("invalid JSON key")
		}
		if _, exists := keys[key]; exists {
			return errors.New("duplicate JSON key")
		}
		keys[key] = struct{}{}
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return err
		}
	}
	closing, err := decoder.Token()
	if err != nil || closing != json.Delim('}') {
		return errors.New("invalid JSON object")
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return errors.New("trailing JSON")
	}
	return nil
}
