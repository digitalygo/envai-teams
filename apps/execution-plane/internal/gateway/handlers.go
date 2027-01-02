package gateway

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/chat"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/completions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/cron"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/protocol"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"github.com/go-chi/chi/v5"
)

// api carries the chat manager and the auth database into the HTTP handlers.
type api struct {
	classifier                  *phaseClassifier
	mgr                         *chat.Manager
	authDB                      chatTargetResolver
	modelCatalog                modelCatalogValidator
	cronClient                  *cron.Client
	cronAuth                    *cron.Authenticator
	attachments                 attachments.Resolver
	messageInputs               attachments.Resolver
	piiService                  *pii.Service
	clientToolSignerConfigured  bool
	messageBodyLimit            int64
	startLocalDelegation        localDelegationStarter
	clientInferencePingInterval time.Duration
}

type chatTargetResolver interface {
	ResolveChatTarget(ctx context.Context, chatID, projectID string) (auth.ChatTarget, error)
}

// writeError writes the JSON error contract body.
func writeError(w http.ResponseWriter, status int, typ, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"type": typ, "message": message}})
}

// writeErrorCode writes the JSON error contract body with a machine-readable
// code discriminator, used when several errors share one HTTP status.
func writeErrorCode(w http.ResponseWriter, status int, typ, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"type": typ, "code": code, "message": message}})
}

func decodeStrictJSONRequest(r *http.Request, destination any) error {
	if r.Body == nil {
		return errors.New("invalid request")
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return err
	}
	return decodeStrictJSON(body, destination)
}

func (a *api) authorizedTarget(w http.ResponseWriter, r *http.Request) (auth.Identity, auth.ChatTarget, bool) {
	identity, ok := auth.IdentityFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "missing bearer token")
		return auth.Identity{}, auth.ChatTarget{}, false
	}
	chatID := chi.URLParam(r, "chat_id")
	if auth.HasReauthorization(r.Context()) {
		if err := auth.Reauthorize(r.Context()); err != nil {
			if errors.Is(err, auth.ErrDatabase) {
				writeError(w, http.StatusServiceUnavailable, "unavailable", "authorization service unavailable")
			} else {
				writeError(w, http.StatusUnauthorized, "unauthenticated", "invalid token")
			}
			return auth.Identity{}, auth.ChatTarget{}, false
		}
	}
	target, err := a.authDB.ResolveChatTarget(r.Context(), chatID, identity.ProjectID)
	if errors.Is(err, auth.ErrDatabase) {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "authorization service unavailable")
		return auth.Identity{}, auth.ChatTarget{}, false
	}
	if err != nil || target.ProjectID != identity.ProjectID || target.TeamID == "" {
		writeError(w, http.StatusNotFound, "not_found", "chat not found")
		return auth.Identity{}, auth.ChatTarget{}, false
	}
	return identity, target, true
}

func (a *api) loadChat(w http.ResponseWriter, r *http.Request, target auth.ChatTarget, admission bool) (*chat.Chat, bool) {
	var c *chat.Chat
	var err error
	if admission {
		c, err = a.mgr.GetOrCreateForMessageAdmission(r.Context(), target.ProjectID, target.WorkspaceID, target.ChatID)
	} else {
		c, err = a.mgr.GetOrCreate(r.Context(), target.ProjectID, target.WorkspaceID, target.ChatID)
	}
	if err != nil {
		writeChatLoadError(w, err)
		return nil, false
	}
	return c, true
}

func invalidDictionaryError(err error) bool {
	return errors.Is(err, pii.ErrDictionaryConflict) || errors.Is(err, pii.ErrInvalidDictionary) || errors.Is(err, pii.ErrInvalidKey) || errors.Is(err, pii.ErrDictionaryLimit)
}

func protectedTextUsable(a *api) bool {
	if os.Getenv("CHAT_PROTECTED_TEXT_ATTACHMENTS_ENABLED") != "true" {
		return false
	}
	if attachments.ProtectedOCREnabled() {
		return false
	}
	if !attachments.Enabled() {
		return false
	}
	if a == nil || a.piiService == nil || !a.piiService.HasFileAnalyzer() {
		return false
	}
	if a.attachments == nil {
		return false
	}
	return true
}

func directTextUsable(a *api) bool {
	if !attachments.DirectTextEnabled() {
		return false
	}
	if a == nil || a.piiService == nil {
		return false
	}
	if a.attachments == nil {
		return false
	}
	if _, ok := a.attachments.(chat.DirectTextResolver); !ok {
		return false
	}
	return true
}

func (a *api) protectedOCRResolver() chat.ProtectedOCRResolver {
	if !attachments.OCRAttachmentsEnabled() || a.piiService == nil {
		return nil
	}
	resolver, _ := a.attachments.(chat.ProtectedOCRResolver)
	return resolver
}

func writeChatLoadError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, chat.ErrChatNotFound), errors.Is(err, chat.ErrWorkspaceMismatch):
		writeError(w, http.StatusNotFound, "not_found", "chat not found")
	case errors.Is(err, auth.ErrDatabase):
		writeError(w, http.StatusServiceUnavailable, "unavailable", "authorization service unavailable")
	default:
		writeError(w, http.StatusInternalServerError, "internal_error", "internal error")
	}
}

func (a *api) chatByRequest(w http.ResponseWriter, r *http.Request) (*chat.Chat, bool) {
	_, target, ok := a.authorizedTarget(w, r)
	if !ok {
		return nil, false
	}
	return a.loadChat(w, r, target, false)
}

func writeMessageAcceptedPolicy(w http.ResponseWriter, turnID string, attachmentIDs []string, anonymize bool, reasoningEffort, contextDigest string, contextSummary bool, clientTurnDigest string, maxOutputTokens ...int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	response := map[string]any{"status": "accepted", "turn_id": turnID, "attachment_ids": attachmentIDs}
	if anonymize {
		response["anonymize"] = true
	}
	if reasoningEffort != "" {
		response["reasoning_effort"] = reasoningEffort
	}
	if contextSummary {
		response["context_summary"] = true
	}
	if clientTurnDigest != "" {
		response["client_turn_context_digest"] = clientTurnDigest
	}
	if contextDigest != "" {
		response["context_digest"] = contextDigest
	}
	if len(maxOutputTokens) > 0 && maxOutputTokens[0] > 0 {
		response["max_output_tokens"] = maxOutputTokens[0]
	}
	_ = json.NewEncoder(w).Encode(response)
}

// parseAfter reads the SSE replay cursor; a missing value means 0, and any
// non-integer or negative value is rejected.
func parseAfter(r *http.Request) (int64, bool) {
	raw := r.URL.Query().Get("after")
	if raw == "" {
		return 0, true
	}
	after, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || after < 0 {
		return 0, false
	}
	return after, true
}

func (a *api) messagesChat(w http.ResponseWriter, r *http.Request) {
	a.messagesChatWithPolicy(w, r, false)
}

func (a *api) messagesWithModelChat(w http.ResponseWriter, r *http.Request) {
	a.messagesChatWithPolicy(w, r, true)
}

func (a *api) messagesChatWithPolicy(w http.ResponseWriter, r *http.Request, requireModel bool) {
	version, ok := negotiate(w, r, true)
	if !ok {
		return
	}
	nativeTasks := protocol.NativeTasksRequested(r, version)
	identity, target, ok := a.authorizedTarget(w, r)
	if !ok {
		return
	}
	c, ok := a.loadChat(w, r, target, true)
	if !ok {
		return
	}
	var req messageRequest
	anonymize := false
	var dictionary map[string]string
	var protectedContext *chat.ProtectedContext
	var protectedContextDigest string
	var resumeAfterSeq int64
	if strings.HasPrefix(r.URL.Path, protocol.V3Prefix) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			writeErrorCode(w, http.StatusBadRequest, "invalid_request", "invalid_request", "invalid request")
			return
		}
		decoded, err := decodeV3MessageRequest(raw)
		if err != nil {
			switch {
			case errors.Is(err, orchestrator.ErrClientTurnContext):
				writeErrorCode(w, 422, "validation_error", "invalid_client_turn_context", "invalid client turn context")
			case errors.Is(err, errInvalidMessageModel):
				writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "invalid_model", "model is invalid")
			case errors.Is(err, errInvalidContextSummary):
				writeErrorCode(w, 422, "validation_error", "invalid_context_summary", "context_summary requires one plain exact-model message")
			case errors.Is(err, errInvalidContextDigest):
				writeErrorCode(w, 422, "validation_error", "invalid_context_digest", "context_digest must be a SHA-256 digest and requires an exact model")
			case errors.Is(err, errInvalidMaxOutputTokens):
				writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "invalid_max_output_tokens", "max_output_tokens must be a positive integer and requires an exact model")
			case errors.Is(err, errInvalidReasoningEffort):
				writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "invalid_reasoning_effort", "reasoning_effort is invalid or requires an exact model")
			case errors.Is(err, errInvalidAnonymize):
				writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "invalid_anonymize", "anonymize must be a boolean")
			case errors.Is(err, clienttools.ErrInvalidPIIPolicy):
				writeError(w, 422, "validation_error", "invalid tool pii policy")
			case errors.Is(err, chat.ErrProtectedContext):
				writeErrorCode(w, 422, "validation_error", "invalid_protected_context", "protected context is invalid")
			case errors.Is(err, errInvalidDictionary):
				writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "invalid_dictionary", "dictionary must be a valid object and requires anonymize=true")
			default:
				writeErrorCode(w, http.StatusBadRequest, "invalid_request", "invalid_request", "invalid request")
			}
			return
		}
		req = messageRequest{
			Message:           decoded.Message,
			Attachments:       decoded.Attachments,
			StrictModel:       decoded.StrictModel,
			Model:             decoded.Model,
			ModelSet:          decoded.ModelSet,
			ReasoningEffort:   decoded.ReasoningEffort,
			ContextDigest:     decoded.ContextDigest,
			ContextSummary:    decoded.ContextSummary,
			MaxOutputTokens:   decoded.MaxOutputTokens,
			ToolPIIFields:     decoded.ToolPIIFields,
			ClientTurnContext: decoded.ClientTurnContext,
		}
		anonymize = decoded.Anonymize
		dictionary = decoded.Dictionary
		protectedContext = decoded.ProtectedContext
		if decoded.ResumeAfterSeq != nil {
			resumeAfterSeq = *decoded.ResumeAfterSeq
		}
		if protectedContext != nil || decoded.ResumeAfterSeq != nil {
			if r.Header.Get("Idempotency-Key") == "" {
				writeErrorCode(w, 422, "validation_error", "idempotency_key_required", "protected context requires Idempotency-Key")
				return
			}
			rawContext, _ := json.Marshal(struct {
				Context *chat.ProtectedContext
				Cursor  *int64
			}{protectedContext, decoded.ResumeAfterSeq})
			digest := sha256.Sum256(rawContext)
			protectedContextDigest = fmt.Sprintf("%x", digest)
		}
		limit := a.messageBodyLimit
		if limit <= 0 {
			limit = auth.DefaultCompletionBodyLimit
		}
		if decoded.ContextSummary {
			limit = chat.MaxContextImportBytes
		}
		if anonymize && (!requireModel || protectedContext != nil || decoded.ResumeAfterSeq != nil) {
			limit = pii.MaxRequestBytes
		}
		if int64(len(raw)) > limit {
			writeErrorCode(w, http.StatusBadRequest, "invalid_request", "invalid_request", "invalid request")
			return
		}
	} else {
		var err error
		req, err = decodeMessageRequest(r.Body)
		if err != nil {
			if errors.Is(err, errInvalidMessageModel) {
				writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "invalid_model", "model is invalid")
				return
			}
			if errors.Is(err, errInvalidContextDigest) {
				writeErrorCode(w, 422, "validation_error", "invalid_context_digest", "context_digest must be a SHA-256 digest and requires an exact model")
				return
			}
			if errors.Is(err, errInvalidMaxOutputTokens) {
				writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "invalid_max_output_tokens", "max_output_tokens must be a positive integer and requires an exact model")
				return
			}
			if errors.Is(err, errInvalidReasoningEffort) {
				writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "invalid_reasoning_effort", "reasoning_effort is invalid or requires an exact model")
				return
			}
			writeErrorCode(w, http.StatusBadRequest, "invalid_request", "invalid_request", "invalid request")
			return
		}
	}
	if requireModel && !req.ModelSet {
		writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "invalid_model", "model is required")
		return
	}
	if req.Attachments == nil {
		req.Attachments = []string{}
	}
	if anonymize && a.piiService == nil {
		writeErrorCode(w, http.StatusServiceUnavailable, "server_error", "pii_unavailable", "privacy protection is unavailable")
		return
	}
	if req.ClientTurnContext != nil {
		if strings.TrimSpace(req.Message) == "" {
			writeErrorCode(w, 422, "validation_error", "invalid_message", "message is required")
			return
		}
		if !requireModel || !req.ModelSet || r.Header.Get("Idempotency-Key") == "" || a.messageInputs == nil || a.mgr == nil || !a.mgr.ContextImportAvailable() || !a.clientToolSignerConfigured || anonymize || len(dictionary) > 0 || len(req.Attachments) > 0 || len(req.ToolPIIFields) > 0 || req.ContextSummary && len(req.ClientTurnContext.Tools) > 0 {
			writeErrorCode(w, 422, "validation_error", "invalid_client_turn_context", "client turn context requires signed exact-model plain message admission")
			return
		}
		nativeTasks = false
		r = r.WithContext(orchestrator.WithClientTurnContext(r.Context(), req.ClientTurnContext))
	}
	if req.ClientTurnContext != nil || a.mgr != nil && a.mgr.ContextImportAvailable() {
		if err := c.ValidateClientTurnContext(r.Context(), req.ClientTurnContext); err != nil {
			if errors.Is(err, orchestrator.ErrClientTurnContext) {
				writeErrorCode(w, 422, "validation_error", "invalid_client_turn_context", "client turn context policy unavailable")
			} else {
				writeErrorCode(w, 503, "server_error", "client_turn_context_unavailable", "team policy unavailable")
			}
			return
		}
	}
	// Validate explicit new model policies before preparing any attachment or
	// durable idempotency draft. A catalog failure may still be a matching accepted
	// replay: in that case the internal resolver must perform a read-only lookup.
	var reasoningErr error
	if req.ContextSummary && (r.Header.Get("Idempotency-Key") == "" || !strings.HasPrefix(r.URL.Path, protocol.V3Prefix) || !a.clientToolSignerConfigured) {
		writeErrorCode(w, 422, "validation_error", "invalid_context_summary", "context_summary requires ATP v3, signed capability and Idempotency-Key")
		return
	}
	if req.ContextDigest != "" && (r.Header.Get("Idempotency-Key") == "" || !strings.HasPrefix(r.URL.Path, protocol.V3Prefix)) {
		writeErrorCode(w, 422, "validation_error", "invalid_context_digest", "context_digest requires ATP v3 and Idempotency-Key")
		return
	}
	contextErr := c.ValidateClientContext(r.Context(), req.ContextDigest, identity.KeyID, anonymize, len(req.Attachments) > 0)
	if contextErr == nil && protectedContext != nil {
		_, _, contextErr = c.VerifyProtectedContext(r.Context(), protectedContext, dictionary)
	}
	if req.ContextSummary && contextErr == nil {
		contextErr = c.ValidateClientContextSummary(r.Context(), req.Model, req.Message, req.MaxOutputTokens)
	}
	if req.ReasoningEffort != "" || req.MaxOutputTokens > 0 || req.ContextSummary {
		reasoningErr = a.validateModelSelection(r.Context(), req.Model)
		if reasoningErr == nil && req.ReasoningEffort != "" {
			reasoningErr = c.ValidateReasoningSelection(r.Context(), req.Model, req.ReasoningEffort)
		}
		if reasoningErr == nil && req.MaxOutputTokens > 0 {
			reasoningErr = c.ValidateMaxOutputSelection(r.Context(), req.Model, req.MaxOutputTokens)
		}
	}
	replayOnly := reasoningErr != nil || contextErr != nil
	writePolicyError := func() {
		if contextErr != nil {
			if errors.Is(contextErr, chat.ErrProtectedContext) {
				writeErrorCode(w, 422, "validation_error", "invalid_protected_context", "protected context receipt invalid")
			} else {
				writeContextImportError(w, contextErr)
			}
			return
		}
		writeReasoningSelectionError(w, reasoningErr)
	}
	if replayOnly && r.Header.Get("Idempotency-Key") == "" {
		writePolicyError()
		return
	}
	var toolPIIDigest string
	if len(req.ToolPIIFields) > 0 {
		if r.Header.Get("Idempotency-Key") == "" {
			writeErrorCode(w, 422, "validation_error", "idempotency_key_required", "Idempotency-Key is required")
			return
		}
		if err := c.ValidateToolPIIFields(r.Context(), req.ToolPIIFields); err != nil {
			writeError(w, 422, "validation_error", "invalid tool pii policy")
			return
		}
		encoded, _ := json.Marshal(req.ToolPIIFields)
		toolPIIDigest = fmt.Sprintf("%x", sha256.Sum256(encoded))
		r = r.WithContext(orchestrator.WithToolPIIFields(r.Context(), req.ToolPIIFields))
	}
	var prepared *attachments.Prepared
	if len(req.Attachments) > 0 || r.Header.Get("Idempotency-Key") != "" {
		resolver := a.attachments
		if len(req.Attachments) == 0 && a.messageInputs != nil {
			resolver = a.messageInputs
		}
		if resolver == nil {
			if replayOnly {
				writePolicyError()
				return
			}
			if len(req.Attachments) > 0 {
				writeErrorCode(w, 426, "invalid_request", "chat_attachments_unavailable", "chat attachments are unavailable")
			} else {
				writeErrorCode(w, 503, "server_error", "message_idempotency_unavailable", "message preparation is unavailable")
			}
			return
		}
		if r.Header.Get("Idempotency-Key") == "" {
			writeErrorCode(w, 422, "validation_error", "idempotency_key_required", "Idempotency-Key is required")
			return
		}
		var exactModel *string
		if req.ModelSet {
			exactModel = &req.Model
		}
		value, err := resolver.Prepare(r.Context(), attachments.Request{
			NativeTasks:             nativeTasks,
			StrictModel:             req.StrictModel,
			Model:                   exactModel,
			ReasoningEffort:         req.ReasoningEffort,
			ContextDigest:           req.ContextDigest,
			ProtectedContextDigest:  protectedContextDigest,
			ToolPIIDigest:           toolPIIDigest,
			ClientTurnContextDigest: req.ClientTurnContext.Digest(),
			ContextSummary:          req.ContextSummary,
			MaxOutputTokens:         req.MaxOutputTokens,
			ReplayOnly:              replayOnly,
			ProjectID:               identity.ProjectID,
			APIKeyID:                identity.KeyID,
			WorkspaceID:             target.WorkspaceID,
			ChatID:                  target.ChatID,
			Message:                 req.Message,
			IDs:                     req.Attachments,
			Key:                     r.Header.Get("Idempotency-Key"),
			Anonymize:               anonymize,
			DirectTextSupported:     attachments.DirectTextEnabled() && anonymize,
			Dictionary:              dictionary,
		})
		if err != nil {
			var failure *attachments.Error
			if errors.As(err, &failure) {
				code := failure.Code
				if replayOnly && code == "reasoning_replay_not_accepted" {
					writePolicyError()
					return
				}
				if code == "attachment_native_anonymize_unsupported" {
					code = "attachment_anonymization_unsupported"
				}
				writeErrorCode(w, failure.Status, "validation_error", code, "attachment preparation failed")
			} else {
				writeErrorCode(w, 503, "server_error", "attachment_preparation_failed", "attachment preparation failed")
			}
			return
		}
		if replayOnly && !value.Accepted {
			// A resolver that does not honor the read-only contract cannot
			// authorize this previously rejected reasoning selection.
			writeErrorCode(w, http.StatusServiceUnavailable, "server_error", "attachment_preparation_failed", "reasoning replay verification failed")
			return
		}
		if anonymize && !value.Anonymize {
			writeErrorCode(w, http.StatusServiceUnavailable, "server_error", "privacy_preparation_unavailable", "privacy-protected message preparation is unavailable")
			return
		}
		if !anonymize && value.Anonymize {
			writeErrorCode(w, http.StatusConflict, "conflict", "idempotency_conflict", "anonymize differs from the prepared input policy")
			return
		}
		if value.NativeTasks != nativeTasks {
			writeErrorCode(w, http.StatusConflict, "conflict", "idempotency_conflict", "native task mode differs from the prepared input policy")
			return
		}
		if value.StrictModel != req.StrictModel {
			writeErrorCode(w, http.StatusConflict, "conflict", "idempotency_conflict", "strict_model differs from the prepared input policy")
			return
		}
		if value.Model != req.Model || value.ReasoningEffort != req.ReasoningEffort || value.MaxOutputTokens != req.MaxOutputTokens || value.ContextDigest != req.ContextDigest || value.ProtectedContextDigest != protectedContextDigest || value.ContextSummary != req.ContextSummary || value.ClientTurnContextDigest != req.ClientTurnContext.Digest() {
			writeErrorCode(w, http.StatusConflict, "conflict", "idempotency_conflict", "model, context_digest, context_summary, reasoning_effort, or max_output_tokens differs from the prepared input policy")
			return
		}
		if attachments.HasOCRText(value.Manifest) {
			if !anonymize {
				writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "attachment_anonymization_unsupported", "protected OCR attachments require anonymize=true")
				return
			}
			if a.protectedOCRResolver() == nil {
				writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "protected_ocr_attachments_unavailable", "protected OCR attachments are unavailable")
				return
			}
		}
		if attachments.HasProtectedText(value.Manifest) {
			if !anonymize {
				writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "attachment_anonymization_unsupported", "protected text attachments require anonymize=true")
				return
			}
			if !protectedTextUsable(a) {
				writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "protected_text_attachments_unavailable", "protected text attachments are unavailable")
				return
			}
		}
		if attachments.HasDirectText(value.Manifest) {
			if !anonymize {
				writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "attachment_anonymization_unsupported", "direct text attachments require anonymize=true")
				return
			}
			if !directTextUsable(a) {
				writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "direct_text_attachments_unavailable", "direct text attachments are unavailable")
				return
			}
		}
		validManifestModes := attachments.ManifestModesValid(value.Manifest)
		if anonymize && attachments.ProtectedOCREnabled() && (!validManifestModes || len(value.Manifest) != len(req.Attachments) || !attachments.AllOCROrDirectText(value.Manifest)) {
			writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "protected_ocr_attachments_unavailable", "protected OCR attachments are unavailable")
			return
		}
		if !validManifestModes {
			writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "attachment_manifest_invalid", "attachment manifest is invalid")
			return
		}
		prepared = &value
	}
	if anonymize && protectedContext == nil && (prepared == nil || !prepared.Accepted) {
		err := a.piiService.ValidateSeed(r.Context(), pii.Scope{ProjectID: identity.ProjectID, WorkspaceID: target.WorkspaceID, ChatID: target.ChatID}, dictionary)
		if err != nil {
			if invalidDictionaryError(err) {
				writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "invalid_dictionary", "dictionary is invalid or conflicts with existing chat state")
			} else {
				writeErrorCode(w, http.StatusServiceUnavailable, "server_error", "pii_unavailable", "privacy protection is unavailable")
			}
			return
		}
	}
	if prepared != nil && prepared.Accepted {
		writeMessageAcceptedPolicy(w, prepared.TurnID, req.Attachments, anonymize, req.ReasoningEffort, req.ContextDigest, req.ContextSummary, req.ClientTurnContext.Digest(), req.MaxOutputTokens)
		return
	}
	if req.ModelSet && req.ReasoningEffort == "" && req.MaxOutputTokens == 0 {
		if err := a.validateModelSelection(r.Context(), req.Model); err != nil {
			writeModelSelectionError(w, err)
			return
		}
	}
	var startErr error
	if anonymize {
		startErr = c.StartAnonymizedTurnWithProtectedContext(r.Context(), req.Message, dictionary, prepared, req.StrictModel, nativeTasks, req.Model, req.ReasoningEffort, req.MaxOutputTokens, protectedContext, resumeAfterSeq)
	} else if prepared != nil {
		startErr = c.StartPreparedTurnWithModelReasoningAndOutputSelection(r.Context(), *prepared, req.StrictModel, nativeTasks, req.Model, req.ReasoningEffort, req.MaxOutputTokens)
	} else {
		startErr = c.StartTurnWithModelReasoningAndOutputSelection(r.Context(), req.Message, req.StrictModel, nativeTasks, req.Model, req.ReasoningEffort, req.MaxOutputTokens)
	}
	if err := startErr; err != nil {
		switch {
		case errors.Is(err, orchestrator.ErrClientTurnContext):
			writeErrorCode(w, 422, "validation_error", "invalid_client_turn_context", "client turn context policy unavailable")
		case errors.Is(err, chat.ErrProtectedContext):
			writeErrorCode(w, 409, "conflict", "protected_context_conflict", "protected context conflicts")
		case errors.Is(err, chat.ErrContextImportConflict), errors.Is(err, chat.ErrContextImportPolicy), errors.Is(err, chat.ErrContextImportUnavailable), errors.Is(err, completions.ErrContextImportConflict):
			writeContextImportError(w, err)
		case errors.Is(err, chat.ErrExecutionPolicyConflict):
			writeErrorCode(w, http.StatusConflict, "conflict", "idempotency_conflict", "native task mode differs from the admitted turn policy")
		case errors.Is(err, chat.ErrModelPolicyConflict):
			writeErrorCode(w, http.StatusConflict, "conflict", "idempotency_conflict", "model policy differs from the admitted turn policy")
		case errors.Is(err, orchestrator.ErrInvalidMaxOutputTokens):
			writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "invalid_max_output_tokens", "max_output_tokens must be a positive integer and requires an exact model")
		case errors.Is(err, orchestrator.ErrMaxOutputTokensUnsupported):
			writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "unsupported_max_output_tokens", "max_output_tokens is unsupported by the selected model route or exceeds its known limit")
		case errors.Is(err, usage.ErrInvalidReasoningEffort):
			writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "invalid_reasoning_effort", "reasoning_effort is invalid or requires an exact model")
		case errors.Is(err, orchestrator.ErrReasoningEffortUnsupported):
			writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "unsupported_reasoning_effort", "reasoning_effort is unsupported by the selected model route")
		case errors.Is(err, orchestrator.ErrStrictModelUnavailable):
			writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "strict_model_unavailable", "configured model is unavailable for strict execution")
		case errors.Is(err, orchestrator.ErrModelCatalogUnavailable), errors.Is(err, orchestrator.ErrModelIncompatible), errors.Is(err, orchestrator.ErrUnknownModel), errors.Is(err, orchestrator.ErrModelUnavailable):
			writeModelSelectionError(w, err)
		case errors.Is(err, chat.ErrInvalidMessage):
			writeError(w, http.StatusUnprocessableEntity, "validation_error", "message is required")
		case errors.Is(err, chat.ErrTurnInProgress):
			writeErrorCode(w, http.StatusConflict, "conflict", "turn_in_progress", "turn already in progress")
		case errors.Is(err, auth.ErrKeyRevoked), errors.Is(err, auth.ErrKeyExpired), errors.Is(err, auth.ErrTokenExpired), errors.Is(err, auth.ErrProjectUnavailable), errors.Is(err, auth.ErrKeyNotFound), errors.Is(err, auth.ErrKeyHashMismatch), errors.Is(err, auth.ErrKeyProjectMismatch), errors.Is(err, auth.ErrInvalidClaims):
			writeError(w, http.StatusUnauthorized, "unauthenticated", "invalid token")
		case errors.Is(err, auth.ErrDatabase):
			writeError(w, http.StatusServiceUnavailable, "unavailable", "authorization service unavailable")
		case errors.Is(err, chat.ErrDraining):
			writeErrorCode(w, http.StatusServiceUnavailable, "server_error", "gateway_draining", "gateway draining")
		case errors.Is(err, chat.ErrAttachmentContext):
			writeErrorCode(w, 422, "validation_error", "attachment_context_limit_exceeded", "complete attachment context does not fit")
		case errors.Is(err, chat.ErrPrivacyNativeAttachment):
			writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "attachment_anonymization_unsupported", "native file attachments are incompatible with anonymize=true")
		case errors.Is(err, chat.ErrProtectedTextUnavailable):
			writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "protected_text_attachments_unavailable", "protected text attachments are unavailable")
		case errors.Is(err, chat.ErrProtectedTextRequiresAnonymize):
			writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "attachment_anonymization_unsupported", "protected text attachments require anonymize=true")
		case errors.Is(err, chat.ErrProtectedTextInvalid):
			writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "protected_text_invalid", "protected text input is invalid")
		case errors.Is(err, chat.ErrProtectedOCRUnavailable):
			writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "protected_ocr_attachments_unavailable", "protected OCR attachments are unavailable")
		case errors.Is(err, chat.ErrProtectedOCRRequiresAnonymize):
			writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "attachment_anonymization_unsupported", "protected OCR attachments require anonymize=true")
		case errors.Is(err, chat.ErrProtectedOCRInvalid):
			writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "protected_ocr_invalid", "protected OCR input is invalid")
		case errors.Is(err, chat.ErrDirectTextUnavailable):
			writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "direct_text_attachments_unavailable", "direct text attachments are unavailable")
		case errors.Is(err, chat.ErrDirectTextRequiresAnonymize):
			writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "attachment_anonymization_unsupported", "direct text attachments require anonymize=true")
		case errors.Is(err, chat.ErrDirectTextInvalid):
			writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "direct_text_invalid", "direct text input is invalid")
		case invalidDictionaryError(err):
			writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "invalid_dictionary", "dictionary is invalid or conflicts with existing chat state")
		case errors.Is(err, chat.ErrPrivacyUnavailable):
			writeErrorCode(w, http.StatusServiceUnavailable, "server_error", "pii_unavailable", "privacy protection is unavailable")
		case errors.Is(err, attachments.ErrAttributionMismatch):
			writeErrorCode(w, http.StatusConflict, "conflict", "message_attribution_mismatch", "message attribution does not match the persisted input")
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
		return
	}
	turnID := c.TurnID()
	if prepared != nil {
		turnID = prepared.TurnID
	}
	writeMessageAcceptedPolicy(w, turnID, req.Attachments, anonymize, req.ReasoningEffort, req.ContextDigest, req.ContextSummary, req.ClientTurnContext.Digest(), req.MaxOutputTokens)
}

// eventsChat serves the Agent Team Protocol SSE stream of one chat, replaying
// events with Seq greater than the after cursor.
func (a *api) dictionaryChat(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if _, ok := negotiate(w, r, false); !ok {
		return
	}
	identity, target, ok := a.authorizedTarget(w, r)
	if !ok {
		return
	}
	if a.piiService == nil {
		writeErrorCode(w, http.StatusServiceUnavailable, "server_error", "pii_unavailable", "privacy dictionary is unavailable")
		return
	}
	turnID := r.URL.Query().Get("turn_id")
	if len(turnID) > 80 {
		writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "invalid_turn_id", "turn_id is invalid")
		return
	}
	snapshot, err := a.piiService.Recover(r.Context(), pii.Scope{ProjectID: identity.ProjectID, WorkspaceID: target.WorkspaceID, ChatID: target.ChatID}, turnID)
	if err != nil {
		switch {
		case errors.Is(err, pii.ErrNotFound), errors.Is(err, pii.ErrInvalidScope):
			writeError(w, http.StatusNotFound, "not_found", "dictionary not found")
		case errors.Is(err, pii.ErrExpired), errors.Is(err, pii.ErrCorrupt):
			writeErrorCode(w, http.StatusServiceUnavailable, "server_error", "dictionary_unavailable", "privacy dictionary is unavailable")
		default:
			writeErrorCode(w, http.StatusServiceUnavailable, "server_error", "dictionary_unavailable", "privacy dictionary is unavailable")
		}
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if turnID == "" {
		_ = json.NewEncoder(w).Encode(map[string]any{"chat_id": target.ChatID, "dictionary": snapshot.Dictionary, "dictionary_revision": snapshot.Revision})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"chat_id": target.ChatID, "turn_id": turnID, "dictionary_delta": snapshot.Delta, "dictionary_revision": snapshot.Revision})
}

func (a *api) eventsChat(w http.ResponseWriter, r *http.Request) {
	version, ok := negotiate(w, r, false)
	if !ok {
		return
	}
	identity, target, ok := a.authorizedTarget(w, r)
	if !ok {
		return
	}
	after, ok := parseAfter(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid after cursor")
		return
	}
	c, err := a.mgr.GetOrCreateForEventStream(r.Context(), target.ProjectID, target.WorkspaceID, target.ChatID)
	if err != nil {
		writeChatLoadError(w, err)
		return
	}
	r = r.WithContext(chat.WithTargetReauthorization(r.Context(), func(ctx context.Context) error {
		_, err := a.authDB.ResolveChatTarget(ctx, c.ChatID(), identity.ProjectID)
		return err
	}))
	if err := c.StreamVersion(w, r, after, version); err != nil {
		if errors.Is(err, chat.ErrChatNotFound) {
			writeError(w, http.StatusNotFound, "not_found", "chat not found")
			return
		}
		upgradeRequired(w)
	}
}

// cancelChat cancels the in-flight turn of the chat.
func (a *api) cancelChat(w http.ResponseWriter, r *http.Request) {
	if _, ok := negotiate(w, r, true); !ok {
		return
	}
	c, ok := a.chatByRequest(w, r)
	if !ok {
		return
	}
	identity, _ := auth.IdentityFromContext(r.Context())
	if err := c.CancelTurn(identity.KeyID); err != nil {
		if errors.Is(err, chat.ErrNoTurnInProgress) {
			writeErrorCode(w, http.StatusConflict, "conflict", "no_turn_in_progress", "no turn in progress")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error", "internal error")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(map[string]any{"status": "accepted", "turn_id": c.TurnID()})
}

// steerChat emits a turn.steered event for the active turn of the chat.
func (a *api) steerChat(w http.ResponseWriter, r *http.Request) {
	if _, ok := negotiate(w, r, true); !ok {
		return
	}
	c, ok := a.chatByRequest(w, r)
	if !ok {
		return
	}

	var req struct {
		Text          string  `json:"text"`
		TargetAgentID *string `json:"target_agent_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	if req.Text == "" {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "text is required")
		return
	}
	targetAgentID := ""
	if req.TargetAgentID != nil {
		if !orchestrator.ValidInstanceID(*req.TargetAgentID) {
			writeError(w, http.StatusUnprocessableEntity, "validation_error", "invalid target_agent_id")
			return
		}
		targetAgentID = *req.TargetAgentID
	}

	identity, _ := auth.IdentityFromContext(r.Context())
	if err := c.SteerTurn(req.Text, targetAgentID, identity.KeyID); err != nil {
		switch {
		case errors.Is(err, chat.ErrClientInferenceUnavailable):
			writeErrorCode(w, http.StatusConflict, "conflict", "client_inference_unavailable", "steering is not allowed on a bound client inference turn")
		case errors.Is(err, chat.ErrLocalDelegationUnavailable):
			writeErrorCode(w, http.StatusConflict, "conflict", "local_delegation_unavailable", "steering is not allowed on a local delegation turn")
		case errors.Is(err, chat.ErrNoTurnInProgress):
			writeErrorCode(w, http.StatusConflict, "conflict", "no_turn_in_progress", "no turn in progress")
		default:
			writeError(w, http.StatusInternalServerError, "internal_error", "internal error")
		}
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(map[string]any{"status": "accepted", "turn_id": c.TurnID()})
}

// toolOutputChat resolves a pending client tool call of the active turn with
// the client output (POST /api/v1/chats/{chat_id}/tool-output): the body
// carries call_id and output (required; output is the double-encoded JSON
// string of the DRC contract) and is_error (optional, default false).
// Resolution is idempotent by call_id: an unknown call_id (or no active
// turn) answers 404 without leaking existence across chats, a duplicate
// 409 conflict tool_already_resolved and a late output 409 conflict
// tool_timed_out.
func (a *api) toolOutputChat(w http.ResponseWriter, r *http.Request) {
	if _, ok := negotiate(w, r, true); !ok {
		return
	}
	c, ok := a.chatByRequest(w, r)
	if !ok {
		return
	}

	var req struct {
		CallID    string   `json:"call_id"`
		Output    string   `json:"output"`
		IsError   bool     `json:"is_error"`
		PIIFields []string `json:"pii_fields"`
	}
	raw, readErr := io.ReadAll(r.Body)
	if readErr != nil || json.Unmarshal(raw, &req) != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	fields, err := clienttools.DecodePIIResultFields(raw)
	if err != nil {
		writeError(w, 422, "validation_error", "invalid tool pii policy")
		return
	}
	req.PIIFields = fields
	if req.CallID == "" {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "call_id is required")
		return
	}
	if len(req.CallID) > 64 {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "call_id too long")
		return
	}
	if req.Output == "" {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "output is required")
		return
	}
	if len(req.Output) > 131072 {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "output too large")
		return
	}

	identity, _ := auth.IdentityFromContext(r.Context())
	turnProof := ""
	if proofValues := r.Header.Values(localDelegationTurnProofHeader); len(proofValues) == 1 {
		turnProof = proofValues[0]
	}
	if len(turnProof) > localDelegationMaxProofBytes {
		turnProof = ""
	}
	if err := c.ResolveClientToolWithPII(req.CallID, req.Output, req.IsError, identity.KeyID, turnProof, req.PIIFields); err != nil {
		switch {
		case errors.Is(err, clienttools.ErrInvalidPIIPolicy):
			writeError(w, http.StatusUnprocessableEntity, "validation_error", "invalid tool pii policy")
		case errors.Is(err, chat.ErrClientInferenceUnavailable):
			writeErrorCode(w, http.StatusConflict, "conflict", "client_inference_unavailable", "client tool output is not allowed on a bound client inference turn")
		case errors.Is(err, chat.ErrLocalDelegationUnavailable):
			writeErrorCode(w, http.StatusConflict, "conflict", "local_delegation_unavailable", "client tool output is not bound to the initiating client")
		case errors.Is(err, chat.ErrClientToolNotFound):
			writeError(w, http.StatusNotFound, "not_found", "tool call not found")
		case errors.Is(err, chat.ErrClientToolAlreadyResolved):
			writeErrorCode(w, http.StatusConflict, "conflict", "tool_already_resolved", "tool call already resolved")
		case errors.Is(err, chat.ErrClientToolTimedOut):
			writeErrorCode(w, http.StatusConflict, "conflict", "tool_timed_out", "tool call timed out")
		default:
			writeError(w, http.StatusInternalServerError, "internal_error", "internal error")
		}
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// approvalChat is wired in a later slice; the endpoint stays registered and
// auth-protected.
func (a *api) approvalChat(w http.ResponseWriter, r *http.Request) {
	if _, ok := negotiate(w, r, true); !ok {
		return
	}
	if _, ok := a.chatByRequest(w, r); !ok {
		return
	}
	writeError(w, http.StatusConflict, "conflict", "not implemented")
}

func (a *api) forkChat(w http.ResponseWriter, r *http.Request) {
	if _, ok := negotiate(w, r, true); !ok {
		return
	}
	id, ok := auth.IdentityFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "missing bearer token")
		return
	}
	src, ok := a.chatByRequest(w, r)
	if !ok {
		return
	}

	var req struct {
		DestinationChatID string `json:"destination_chat_id"`
	}
	if err := decodeStrictJSONRequest(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	if req.DestinationChatID == "" {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "destination_chat_id is required")
		return
	}
	if req.DestinationChatID == src.ChatID() {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "invalid fork destination")
		return
	}
	if src.TurnInProgress() {
		writeError(w, http.StatusConflict, "conflict", "source chat busy")
		return
	}

	if err := a.mgr.Fork(r.Context(), id.ProjectID, src.WorkspaceID(), src.ChatID(), req.DestinationChatID); err != nil {
		switch {
		case errors.Is(err, chat.ErrTurnInProgress):
			writeErrorCode(w, http.StatusConflict, "conflict", "turn_in_progress", "source chat busy")
		case errors.Is(err, chat.ErrInvalidForkDestination), errors.Is(err, chat.ErrWorkspaceMismatch), errors.Is(err, chat.ErrChatNotFound):
			writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "invalid_fork_destination", "invalid fork destination")
		default:
			writeError(w, http.StatusInternalServerError, "internal_error", "internal error")
		}
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"source_chat_id":      src.ChatID(),
		"destination_chat_id": req.DestinationChatID,
	})
}

// restoreChat rebuilds the orchestrator from the client-held context: the
// body's orchestrator_context, the compacted context first followed by
// orchestrator assistant messages, replaces the chat history and the
// persisted context row. A malformed context answers 422 validation_error
// invalid orchestrator context; an active turn answers 409 turn_in_progress.
func (a *api) restoreChat(w http.ResponseWriter, r *http.Request) {
	if _, ok := negotiate(w, r, true); !ok {
		return
	}
	c, ok := a.chatByRequest(w, r)
	if !ok {
		return
	}

	var req struct {
		OrchestratorContext []struct {
			Kind      string `json:"kind"`
			TurnID    string `json:"turn_id"`
			Content   string `json:"content"`
			ToolCalls []struct {
				ID        string `json:"id"`
				Name      string `json:"name"`
				Arguments string `json:"arguments"`
			} `json:"tool_calls"`
		} `json:"orchestrator_context"`
	}
	if err := decodeStrictJSONRequest(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}

	entries := make([]chat.RestoreEntry, 0, len(req.OrchestratorContext))
	for _, e := range req.OrchestratorContext {
		toolCalls := make([]orchestrator.ToolCall, 0, len(e.ToolCalls))
		for _, call := range e.ToolCalls {
			toolCalls = append(toolCalls, orchestrator.ToolCall{ID: call.ID, Name: call.Name, Arguments: call.Arguments})
		}
		entries = append(entries, chat.RestoreEntry{Kind: e.Kind, TurnID: e.TurnID, Content: e.Content, ToolCalls: toolCalls})
	}

	if err := c.RestoreWithContext(r.Context(), entries); err != nil {
		switch {
		case errors.Is(err, chat.ErrTurnInProgress):
			writeErrorCode(w, http.StatusConflict, "conflict", "turn_in_progress", "turn already in progress")
		case errors.Is(err, chat.ErrInvalidRestoreContext):
			writeError(w, http.StatusUnprocessableEntity, "validation_error", "invalid orchestrator context")
		default:
			writeError(w, http.StatusInternalServerError, "internal_error", "internal error")
		}
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"status": "restored", "turn_id": nil})
}

// capabilities advertises the Agent Team Protocol surface served by this
// gateway.
func (a *api) capabilities(w http.ResponseWriter, r *http.Request) {
	version, ok := negotiate(w, r, false)
	if !ok {
		return
	}
	w.Header().Set("Content-Type", "application/json")
	nativeTasks := protocol.NativeTasksRequested(r, version)
	capabilities := CapabilitiesWithExtensions(version, nativeTasks)
	if version == 3 && a.piiService != nil {
		capabilities.EventTypes = append(capabilities.EventTypes, orchestrator.EventTurnDictionaryDelta, orchestrator.EventTurnAnonymizationStarted, orchestrator.EventTurnAnonymizationFinished)
		capabilities.Features = append(capabilities.Features, "pii_anonymization", "tool_pii_policy_v1")
		if a.piiService.SupportsProtectedClientContext() && a.messageInputs != nil {
			capabilities.Features = append(capabilities.Features, "protected_client_context_v1")
		}
	}
	if version == 3 && a.clientToolSignerConfigured {
		capabilities.Features = append(capabilities.Features, "client_tool_scope_signature_v1")
	}
	if version == 3 && a.messageInputs != nil {
		capabilities.Features = append(capabilities.Features, "message_idempotency")
		if a.mgr != nil && a.mgr.ContextImportAvailable() && a.clientToolSignerConfigured {
			capabilities.Features = append(capabilities.Features, "client_context_import_v1", "client_context_summary_v1", "client_turn_context_v1")
		}
	}
	if version == 3 && protectedTextUsable(a) {
		capabilities.Features = append(capabilities.Features, "chat_attachment_protected_text")
	}
	if version == 3 && a.protectedOCRResolver() != nil {
		capabilities.Features = append(capabilities.Features, "chat_attachment_ocr_pii")
	}
	if version == 3 && directTextUsable(a) {
		capabilities.Features = append(capabilities.Features, "chat_attachment_direct_text_pii")
	}
	if version == 3 && nativeTasks {
		capabilities.Features = append(capabilities.Features, "local_first_operations")
		capabilities.Features = append(capabilities.Features, "local_first_delegations")
	}
	if version == 3 {
		if _, ok := auth.IdentityFromContext(r.Context()); ok && liveClientInferenceEnabled() {
			capabilities.Features = append(capabilities.Features, "client_inference_relay")
		}
	}
	_ = json.NewEncoder(w).Encode(capabilities)
}
