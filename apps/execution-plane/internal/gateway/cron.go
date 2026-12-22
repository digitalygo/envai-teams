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

type cronKeyAuthorizer interface {
	AuthorizeAttributedKey(context.Context, string, string) error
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
	if occurrence.Status == "admitted" || occurrence.Status == "delivered" {
		a.writeConfirmedCronReceipt(w, occurrence)
		return
	}
	if occurrence.Status != "dispatching" {
		writeCronError(w, http.StatusConflict, "occurrence_not_deliverable", "occurrence is not deliverable")
		return
	}
	if err := validateCronTarget(r.Context(), a.authDB, occurrence); err != nil {
		writeCronTargetError(w, err)
		return
	}
	keyAuthorizer, ok := a.authDB.(cronKeyAuthorizer)
	if !ok {
		writeCronTargetError(w, auth.ErrDatabase)
		return
	}
	internalCtx, err := auth.WithInternalIdentity(r.Context(), auth.Identity{ProjectID: occurrence.ProjectID, KeyID: occurrence.APIKeyID}, func(ctx context.Context, projectID, keyID string) error {
		return keyAuthorizer.AuthorizeAttributedKey(ctx, keyID, projectID)
	})
	if err != nil {
		writeCronTargetError(w, auth.ErrChatNotFound)
		return
	}
	c, err := a.mgr.GetOrCreateForCron(internalCtx, occurrence.ProjectID, occurrence.WorkspaceID, occurrence.ChatID)
	if err != nil {
		writeCronError(w, http.StatusServiceUnavailable, "chat_context_unavailable", "chat context is unavailable")
		return
	}
	if c.ProjectID() != occurrence.ProjectID || c.WorkspaceID() != occurrence.WorkspaceID || c.ChatID() != occurrence.ChatID || c.TeamID() != occurrence.TeamID {
		writeCronError(w, http.StatusConflict, "occurrence_scope_mismatch", "occurrence target does not match the chat")
		return
	}
	deliveredAt := time.Now().UTC().Format(time.RFC3339Nano)
	dispatchMode := ""
	var duplicateOccurrence cron.Occurrence
	wakeup := orchestrator.NewEvent(orchestrator.EventChatCronWakeup, nil, map[string]any{
		"cron_id":       occurrence.CronID,
		"occurrence_id": occurrence.OccurrenceID,
		"scheduled_at":  occurrence.ScheduledAt,
		"delivered_at":  deliveredAt,
		"prompt":        occurrence.Prompt,
		"target_mode":   occurrence.TargetMode,
	})
	wakeup.ActorAPIKeyID = occurrence.APIKeyID
	turnID, injected, deliverErr := c.DeliverSynthetic(internalCtx, occurrence.Prompt, chat.DeliveryOptions{
		Event:        &wakeup,
		Source:       "cron",
		RequireFresh: occurrence.TargetMode == "new_chat",
		Admission: func(ctx context.Context, turnID string, mode chat.DeliveryMode, event *orchestrator.Event) error {
			dispatchMode = cronDispatchMode(mode)
			deliveryIdentity, ok := chat.DeliveryAdmissionFromContext(ctx)
			if !ok || deliveryIdentity.ProjectID != occurrence.ProjectID || !cron.ValidID(deliveryIdentity.ExecutionAPIKeyID, "key") || (mode == chat.DeliveryModeNewTurn && deliveryIdentity.ExecutionAPIKeyID != occurrence.APIKeyID) {
				return errors.New("cron execution key provenance is unavailable")
			}
			if err := auth.Reauthorize(ctx); err != nil {
				return err
			}
			if err := auth.ReauthorizeKey(ctx, deliveryIdentity.ProjectID, deliveryIdentity.ExecutionAPIKeyID); err != nil {
				return err
			}
			admission, admitErr := a.cronClient.AdmitOccurrence(ctx, occurrence.OccurrenceID, request.LeaseToken, deliveryIdentity.ExecutionAPIKeyID, turnID, dispatchMode)
			if admitErr != nil {
				admission, admitErr = a.reconcileCronAdmission(ctx, occurrence, request.LeaseToken, deliveryIdentity.ExecutionAPIKeyID, turnID, dispatchMode)
			}
			if admitErr != nil {
				return admitErr
			}
			if !sameCronTarget(occurrence, admission.Occurrence) {
				return errors.New("cron admission scope mismatch")
			}
			if admission.Outcome == "already_admitted" {
				duplicateOccurrence = admission.Occurrence
				return chat.ErrCronAlreadyAdmitted
			}
			if admission.Status != "admitted" && admission.Status != "delivered" || admission.TurnID != turnID || admission.DispatchMode != dispatchMode || admission.ExecutionAPIKeyID == nil || *admission.ExecutionAPIKeyID != deliveryIdentity.ExecutionAPIKeyID {
				return errors.New("cron admission receipt mismatch")
			}
			event.Payload["dispatch_mode"] = dispatchMode
			return nil
		},
	})
	if errors.Is(deliverErr, chat.ErrCronAlreadyAdmitted) {
		a.writeConfirmedCronReceipt(w, duplicateOccurrence)
		return
	}
	if deliverErr != nil {
		resolved, resolveErr := a.resolveCronForReconciliation(r.Context(), occurrence.OccurrenceID, request.LeaseToken)
		if resolveErr == nil && sameCronTarget(occurrence, resolved) && (resolved.Status == "admitted" || resolved.Status == "delivered") {
			a.writeConfirmedCronReceipt(w, resolved)
			return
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
	receipt := cron.DeliveryReceipt{OccurrenceID: occurrence.OccurrenceID, Status: "accepted", ChatID: occurrence.ChatID, TurnID: turnID, DispatchMode: dispatchMode}
	if cron.ValidateDeliveryReceipt(receipt) != nil {
		writeCronError(w, http.StatusBadGateway, "invalid_response", "invalid cron delivery result")
		return
	}
	writeCronReceipt(w, receipt)
}

func (a *api) reconcileCronAdmission(ctx context.Context, occurrence cron.Occurrence, leaseToken, executionAPIKeyID, turnID, dispatchMode string) (cron.Admission, error) {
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
		if resolved.TurnID == turnID && resolved.DispatchMode == dispatchMode && resolved.ExecutionAPIKeyID != nil && *resolved.ExecutionAPIKeyID == executionAPIKeyID {
			outcome = "admitted"
		}
		return cron.Admission{Occurrence: resolved, Outcome: outcome}, nil
	}
	if resolved.Status != "dispatching" || ctx.Err() != nil {
		return cron.Admission{}, errors.New("cron admission could not be confirmed")
	}
	return a.cronClient.AdmitOccurrence(resolveCtx, occurrence.OccurrenceID, leaseToken, executionAPIKeyID, turnID, dispatchMode)
}

func (a *api) resolveCronForReconciliation(ctx context.Context, occurrenceID, leaseToken string) (cron.Occurrence, error) {
	resolveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	return a.cronClient.ResolveOccurrence(resolveCtx, occurrenceID, leaseToken)
}

func validateCronTarget(ctx context.Context, resolver chatTargetResolver, occurrence cron.Occurrence) error {
	if resolver == nil || !cron.ValidID(occurrence.ProjectID, "prj") || !cron.ValidID(occurrence.APIKeyID, "key") || (occurrence.TargetMode == "same_chat" && occurrence.ChatID != occurrence.OriginChatID) || (occurrence.TargetMode == "new_chat" && occurrence.ChatID == occurrence.OriginChatID) {
		return auth.ErrChatNotFound
	}
	origin, err := resolver.ResolveChatTarget(ctx, occurrence.OriginChatID, occurrence.ProjectID)
	if err != nil {
		return err
	}
	if origin.ChatID != occurrence.OriginChatID || origin.ProjectID != occurrence.ProjectID || origin.WorkspaceID != occurrence.WorkspaceID || origin.TeamID != occurrence.TeamID {
		return auth.ErrChatNotFound
	}
	if occurrence.ChatID != occurrence.OriginChatID {
		target, err := resolver.ResolveChatTarget(ctx, occurrence.ChatID, occurrence.ProjectID)
		if err != nil {
			return err
		}
		if target.ChatID != occurrence.ChatID || target.ProjectID != occurrence.ProjectID || target.WorkspaceID != occurrence.WorkspaceID || target.TeamID != occurrence.TeamID {
			return auth.ErrChatNotFound
		}
	}
	keyAuthorizer, ok := resolver.(cronKeyAuthorizer)
	if !ok {
		return auth.ErrDatabase
	}
	return keyAuthorizer.AuthorizeAttributedKey(ctx, occurrence.APIKeyID, occurrence.ProjectID)
}

func sameCronTarget(expected, actual cron.Occurrence) bool {
	return expected.OccurrenceID == actual.OccurrenceID && expected.CronID == actual.CronID && expected.ProjectID == actual.ProjectID && expected.APIKeyID == actual.APIKeyID && expected.WorkspaceID == actual.WorkspaceID && expected.OriginChatID == actual.OriginChatID && expected.ChatID == actual.ChatID && expected.TeamID == actual.TeamID && expected.TargetMode == actual.TargetMode
}

func receiptFromOccurrence(occurrence cron.Occurrence) cron.DeliveryReceipt {
	return cron.DeliveryReceipt{OccurrenceID: occurrence.OccurrenceID, Status: "accepted", ChatID: occurrence.ChatID, TurnID: occurrence.TurnID, DispatchMode: occurrence.DispatchMode}
}

func cronDispatchMode(mode chat.DeliveryMode) string {
	if mode == chat.DeliveryModeInjected {
		return "turn_injected"
	}
	return "turn_started"
}

func (a *api) writeConfirmedCronReceipt(w http.ResponseWriter, occurrence cron.Occurrence) {
	receipt := receiptFromOccurrence(occurrence)
	if cron.ValidateDeliveryReceipt(receipt) != nil {
		writeCronError(w, http.StatusBadGateway, "invalid_response", "invalid cron service response")
		return
	}
	if occurrence.Status != "delivered" {
		live, ok := a.mgr.Get(occurrence.ChatID)
		if !ok || live.ProjectID() != occurrence.ProjectID || live.WorkspaceID() != occurrence.WorkspaceID || live.TeamID() != occurrence.TeamID || !live.HasAcceptedCronDelivery(occurrence.OccurrenceID, occurrence.TurnID, occurrence.DispatchMode) {
			writeCronError(w, http.StatusServiceUnavailable, "admission_unconfirmed", "cron reservation has no confirmed delivery")
			return
		}
	}
	writeCronReceipt(w, receipt)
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
	var denial *chat.BillingDenied
	if errors.As(err, &denial) {
		writeCronError(w, http.StatusPaymentRequired, denial.Denial.Code, "cron turn billing admission was denied")
		return
	}
	if errors.Is(err, chat.ErrBillingUnavailable) {
		writeCronError(w, http.StatusServiceUnavailable, "billing_unavailable", "cron turn billing admission is unavailable")
		return
	}
	if errors.Is(err, auth.ErrDatabase) {
		writeCronError(w, http.StatusServiceUnavailable, "target_unavailable", "chat target could not be verified")
		return
	}
	if errors.Is(err, auth.ErrKeyRevoked) || errors.Is(err, auth.ErrKeyExpired) || errors.Is(err, auth.ErrKeyNotFound) || errors.Is(err, auth.ErrKeyProjectMismatch) || errors.Is(err, auth.ErrProjectUnavailable) || errors.Is(err, auth.ErrInvalidClaims) {
		writeCronError(w, http.StatusForbidden, "cron_scope_denied", "occurrence execution key is not active")
		return
	}
	if errors.Is(err, chat.ErrCronTargetNotFresh) {
		writeCronError(w, http.StatusConflict, "occurrence_scope_mismatch", "new-chat target is not empty")
		return
	}
	if errors.Is(err, chat.ErrClientInferenceUnavailable) {
		writeCronError(w, http.StatusConflict, "occurrence_not_deliverable", "target turn is bound to client inference")
		return
	}
	if errors.Is(err, chat.ErrLocalDelegationUnavailable) {
		writeCronError(w, http.StatusConflict, "occurrence_not_deliverable", "target turn is bound to a local delegation socket")
		return
	}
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
