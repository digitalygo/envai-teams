package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/completions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
)

var (
	ErrPrivacyUnavailable      = errors.New("chat: privacy service unavailable")
	ErrPrivacyNativeAttachment = errors.New("chat: native attachments are not supported with anonymization")
)

func (c *Chat) preparePrivacyTurn(
	turnCtx context.Context,
	req *orchestrator.CompletionRequest,
	history []orchestrator.Message,
	displayInput string,
	manifest []attachments.Manifest,
	dictionary map[string]string,
	identity auth.Identity,
	claim *completions.Claim,
	strict bool,
	exactModel bool,
	model string,
	providerDelivery ...bool,
) bool {
	start := time.Now()
	tracker := &privacyPreflightTracker{}
	result := c.preparePrivacyTurnInternal(tracker, turnCtx, req, history, displayInput, manifest, dictionary, identity, claim, strict, exactModel, model, len(providerDelivery) > 0 && providerDelivery[0])
	c.logPrivacyPreflightDiagnostic(start, turnCtx, req, result, tracker.current())
	return result
}

var privacyPreflightTurnPattern = regexp.MustCompile(`^cmpl_[0-7][0-9A-HJKMNP-TV-Z]{25}$`)

func (c *Chat) logPrivacyPreflightDiagnostic(start time.Time, turnCtx context.Context, req *orchestrator.CompletionRequest, result bool, step string) {
	if c == nil || req == nil {
		return
	}
	outcome := "succeeded"
	httpStatus := 0
	if req.PreflightError != nil || !result || (turnCtx != nil && turnCtx.Err() != nil) {
		outcome = "failed"
		if errors.Is(req.PreflightError, context.Canceled) || (turnCtx != nil && errors.Is(turnCtx.Err(), context.Canceled)) {
			outcome = "cancelled"
		}
		var httpErr *pii.HTTPError
		if errors.As(req.PreflightError, &httpErr) && httpErr.Status >= 100 && httpErr.Status <= 599 {
			httpStatus = httpErr.Status
		}
	}
	correlation := "unavailable"
	if privacyPreflightTurnPattern.MatchString(req.CompletionID) {
		correlation = req.CompletionID
	}
	routeTag := "other"
	if c.manager != nil && c.manager.cfg.PIIService != nil {
		routeTag = c.manager.cfg.PIIService.RouteTag()
	}
	durationMS := time.Since(start).Milliseconds()
	if durationMS < 0 {
		durationMS = 0
	}
	log.Printf("pii_preflight stage=initial outcome=%s duration_ms=%d turn_correlation=%s route_tag=%s http_status=%d step=%s reason=%s", outcome, durationMS, correlation, routeTag, httpStatus, safePrivacyPreflightStep(step), privacyPreflightReason(req.PreflightError, outcome))
}

func (c *Chat) preparePrivacyTurnInternal(
	tracker *privacyPreflightTracker,
	turnCtx context.Context,
	req *orchestrator.CompletionRequest,
	history []orchestrator.Message,
	displayInput string,
	manifest []attachments.Manifest,
	dictionary map[string]string,
	identity auth.Identity,
	claim *completions.Claim,
	strict bool,
	exactModel bool,
	model string,
	providerDelivery bool,
) bool {
	service := c.manager.cfg.PIIService
	var privacyTurn *pii.Turn
	tracker.enter(privacyPreflightStepAttachmentModes)
	preflightErr := c.validateProtectedAttachmentModes(manifest)
	if preflightErr == nil {
		tracker.enter(privacyPreflightStepDictionaryOpen)
	}

	switch {
	case preflightErr != nil:
	case service == nil:
		preflightErr = ErrPrivacyUnavailable
	case claim == nil:
		preflightErr = pii.ErrInvalidClaim
	default:
		privacyTurn, preflightErr = service.Begin(
			turnCtx,
			pii.Scope{ProjectID: c.projectID, WorkspaceID: c.workspaceID, ChatID: c.chatID},
			pii.Claim{TurnID: req.CompletionID, APIKeyID: identity.KeyID, Token: claim.Token, Fence: claim.Fence},
			dictionary,
		)
	}
	if preflightErr == nil {
		privacyTurn.SetObserver(c.privacyObserver(req.CompletionID))
	}

	var protectedHistory []orchestrator.Message
	var protectedDisplay string
	var protectedManifest []attachments.Manifest
	if preflightErr == nil {
		tracker.enter(privacyPreflightStepInitialReferences)
		preflightErr = validateInitialPrivacyReferences(privacyTurn, history, displayInput, manifest)
	}
	if preflightErr == nil && providerDelivery {
		// This flag is set only by trusted task-backed internal delivery.
		// Never infer provider provenance from a user-controlled role/source.
		if len(history) == 0 || len(manifest) != 0 || history[len(history)-1].Role != "user" || history[len(history)-1].Attachment || history[len(history)-1].Content != displayInput {
			preflightErr = pii.ErrUnsupportedJSON
		} else if err := orchestrator.ValidateProviderText(privacyTurn, displayInput); err != nil {
			preflightErr = err
		} else {
			orchestrator.MarkProtectedHistory(history[len(history)-1:])
		}
	}
	isOCR := attachments.HasOCRText(manifest)
	hasDirect := attachments.HasDirectText(manifest)
	var ocrFiles []attachments.OCRText
	var directFiles []directResolvedFile
	if preflightErr == nil && isOCR {
		tracker.enter(privacyPreflightStepOCRResolve)
		ocrFiles, preflightErr = c.resolveOCRFiles(turnCtx, privacyTurn, manifest, req.InputID, identity, claim)
	}
	if preflightErr == nil && hasDirect {
		tracker.enter(privacyPreflightStepDirectTextResolve)
		directFiles, preflightErr = c.resolveDirectTextFiles(turnCtx, privacyTurn, manifest, req.InputID, identity, claim)
	}
	if preflightErr == nil {
		tracker.enter(privacyPreflightStepHistory)
		c.emitTurnAnonymizationStarted(turnCtx, req.CompletionID)
		protectedHistory, preflightErr = protectHistory(turnCtx, privacyTurn, history, c.manager.rt)
	}
	if preflightErr == nil {
		tracker.enter(privacyPreflightStepDisplayText)
		if len(history) > 0 && len(protectedHistory) == len(history) && history[len(history)-1].Content == displayInput {
			protectedDisplay = protectedHistory[len(protectedHistory)-1].Content
		} else {
			protectedDisplay, preflightErr = protectText(turnCtx, privacyTurn, displayInput)
		}
	}
	if preflightErr == nil {
		tracker.enter(privacyPreflightStepManifest)
		protectedManifest, preflightErr = protectManifest(turnCtx, privacyTurn, manifest)
	}
	if preflightErr == nil {
		if isOCR || hasDirect {
			if hasDirect && !isOCR {
				tracker.enter(privacyPreflightStepDirectText)
			} else {
				tracker.enter(privacyPreflightStepOCRText)
			}
			protectedHistory, preflightErr = c.protectOrderedAttachmentFiles(turnCtx, privacyTurn, protectedHistory, manifest, ocrFiles, directFiles, req.InputID, identity, claim)
		} else {
			tracker.enter(privacyPreflightStepProtectedText)
			protectedHistory, preflightErr = c.protectProtectedFiles(turnCtx, privacyTurn, protectedHistory, protectedManifest, req.InputID, identity, claim)
		}
	}
	if preflightErr == nil {
		orchestrator.MarkProtectedHistory(protectedHistory)
	}
	if preflightErr == nil && strict {
		tracker.enter(privacyPreflightStepModelContext)
		if exactModel {
			preflightErr = c.manager.rt.ValidateSelectedModelAttachmentContext(turnCtx, c.projectID, c.workspaceID, c.chatID, model, protectedHistory)
		} else {
			preflightErr = c.manager.rt.ValidateAttachmentContext(turnCtx, c.projectID, c.workspaceID, c.chatID, model, protectedHistory)
		}
		if preflightErr != nil {
			preflightErr = fmt.Errorf("%w: %v", ErrAttachmentContext, preflightErr)
		}
	}
	if preflightErr == nil {
		if err := turnCtx.Err(); err != nil {
			preflightErr = err
		}
	}

	if preflightErr == nil {
		tracker.enter(privacyPreflightStepFinalization)
	}
	var snap contextSnapshot
	shouldPersist := false
	c.mu.Lock()
	if c.invalidated || c.currentTurnID != req.CompletionID || !c.turnInProgress {
		c.mu.Unlock()
		req.PrivacyTurn = privacyTurn
		if privacyTurn != nil {
			req.DictionaryRevision = privacyTurn.Revision()
		}
		req.Messages = nil
		req.DisplayInput = ""
		req.Attachments = nil
		req.ContextSnapshot = nil
		if preflightErr != nil {
			req.PreflightError = preflightErr
		}
		return false
	}
	c.privacyTurn = privacyTurn
	if privacyTurn != nil {
		c.privacyRevision = privacyTurn.Revision()
	}
	if preflightErr == nil {
		if c.turnCtx != nil && c.turnCtx.Err() != nil {
			preflightErr = c.turnCtx.Err()
		} else if turnCtx != nil && turnCtx.Err() != nil {
			preflightErr = turnCtx.Err()
		}
	}
	if preflightErr == nil {
		c.history = protectedHistory
		c.turnInput = protectedDisplay
		snap = c.snapshotContextLocked()
		shouldPersist = true
	}
	revision := c.privacyRevision
	c.mu.Unlock()

	if shouldPersist {
		c.persistContext(snap)
	}

	var snapshot json.RawMessage
	if preflightErr == nil {
		tracker.enter(privacyPreflightStepContextEncode)
		var err error
		snapshot, err = encodeContext(protectedHistory)
		if err != nil {
			preflightErr = err
		}
	}

	if preflightErr == nil {
		tracker.enter(privacyPreflightStepFinalization)
	}
	outcome, outcomeErr := c.capturePrivacyAnonymizationOutcome(req.CompletionID, turnCtx, preflightErr)
	req.PrivacyTurn = privacyTurn
	req.DictionaryRevision = revision
	if outcome != "succeeded" {
		if preflightErr == nil {
			preflightErr = outcomeErr
		}
		if preflightErr == nil {
			preflightErr = pii.ErrClaim
		}
		req.PreflightError = preflightErr
		req.Messages = nil
		req.DisplayInput = ""
		req.Attachments = nil
		req.ContextSnapshot = nil
		return true
	}
	req.Messages = protectedHistory
	req.DisplayInput = protectedDisplay
	orchestrator.MarkProtectedDisplayInput(req)
	req.Attachments = protectedManifest
	req.ContextSnapshot = snapshot
	return true
}

func privacyPreflightOutcome(parentCtx, childCtx context.Context, preflightErr error) string {
	if parentCtx != nil && errors.Is(parentCtx.Err(), context.Canceled) {
		return "cancelled"
	}
	if parentCtx != nil && parentCtx.Err() != nil {
		return "failed"
	}
	if childCtx != nil && childCtx.Err() != nil {
		return "failed"
	}
	if preflightErr != nil {
		return "failed"
	}
	return "succeeded"
}

func (c *Chat) capturePrivacyAnonymizationOutcome(turnID string, childCtx context.Context, preflightErr error) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.invalidated || c.currentTurnID != turnID || !c.turnInProgress || c.terminalDone || !c.privacyEnabled {
		return "", pii.ErrClaim
	}
	if c.privacyAnonymizationOutcomeCaptured {
		return c.privacyAnonymizationOutcome, nil
	}
	outcome := privacyPreflightOutcome(c.turnCtx, childCtx, preflightErr)
	c.privacyAnonymizationOutcome = outcome
	c.privacyAnonymizationOutcomeCaptured = true
	if outcome != "succeeded" && !c.turnStarted {
		c.turnInput = ""
	}
	var ctxErr error
	if c.turnCtx != nil && c.turnCtx.Err() != nil {
		ctxErr = c.turnCtx.Err()
	} else if childCtx != nil && childCtx.Err() != nil {
		ctxErr = childCtx.Err()
	}
	return outcome, ctxErr
}

func (c *Chat) emitTurnAnonymizationStarted(turnCtx context.Context, turnID string) {
	if turnCtx == nil || turnCtx.Err() != nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if turnCtx.Err() != nil {
		return
	}
	if c.invalidated || c.currentTurnID != turnID || !c.turnInProgress || c.terminalDone || !c.privacyEnabled || c.privacyAnonymizationStartedEmitted {
		return
	}
	if c.turnCtx != nil && c.turnCtx.Err() != nil {
		return
	}
	c.privacyAnonymizationStartedEmitted = true
	c.appendEventLocked(orchestrator.NewEvent(orchestrator.EventTurnAnonymizationStarted, nil, map[string]any{"turn_id": turnID}), turnID)
}

func (c *Chat) privacyObserver(turnID string) pii.Observer {
	return func(delta map[string]string, revision int64) error {
		c.mu.Lock()
		if c.invalidated || c.currentTurnID != turnID || !c.turnInProgress || c.terminalDone {
			c.mu.Unlock()
			return pii.ErrClaim
		}
		if !c.privacyInitialDeltaEmitted {
			for key, value := range delta {
				c.privacyDelta[key] = value
			}
			c.privacyRevision = revision
			c.mu.Unlock()
			return nil
		}
		c.mu.Unlock()
		return c.appendPrivacyDelta(turnID, delta, revision)
	}
}

func (c *Chat) appendPrivacyDelta(turnID string, delta map[string]string, revision int64) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.invalidated || c.currentTurnID != turnID || !c.turnInProgress || c.terminalDone || !c.privacyEnabled {
		return pii.ErrClaim
	}
	c.privacyRevision = revision
	c.appendEventLocked(orchestrator.NewEvent(orchestrator.EventTurnDictionaryDelta, nil, map[string]any{
		"turn_id":             turnID,
		"dictionary_delta":    cloneStringMap(delta),
		"dictionary_revision": revision,
	}), turnID)
	return nil
}

func validateToolCallArgumentsReferences(raw string, dictionary map[string]string) error {
	if err := pii.ValidatePlaceholderReferences(raw, dictionary); err != nil {
		return err
	}
	var validationErr error
	walkErr := walkDecodedJSONStringValues(raw, func(text string) bool {
		if err := pii.ValidatePlaceholderReferences(text, dictionary); err != nil {
			validationErr = err
			return false
		}
		return true
	})
	if walkErr != nil {
		return walkErr
	}
	return validationErr
}

func hasDecodedJSONReferences(raw string) (bool, error) {
	found := false
	err := walkDecodedJSONStringValues(raw, func(text string) bool {
		if pii.HasPlaceholderReferences(text) {
			found = true
			return false
		}
		return true
	})
	if err != nil {
		return false, err
	}
	return found, nil
}

func walkDecodedJSONStringValues(raw string, visit func(string) bool) error {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	depth := 0
	topLevelValues := 0
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("%w: %w", pii.ErrUnsupportedJSON, err)
		}
		if topLevelValues > 0 {
			return fmt.Errorf("%w: extra JSON value", pii.ErrUnsupportedJSON)
		}
		switch typed := token.(type) {
		case json.Delim:
			switch typed {
			case '{', '[':
				depth++
			case '}', ']':
				depth--
				if depth < 0 {
					return fmt.Errorf("%w: %w", pii.ErrUnsupportedJSON, io.ErrUnexpectedEOF)
				}
				if depth == 0 {
					topLevelValues++
				}
			default:
				return fmt.Errorf("%w: unexpected JSON delimiter", pii.ErrUnsupportedJSON)
			}
		case string:
			if depth == 0 {
				topLevelValues++
			}
			if !visit(typed) {
				return nil
			}
		default:
			if depth == 0 {
				topLevelValues++
			}
		}
	}
	if depth != 0 {
		return fmt.Errorf("%w: %w", pii.ErrUnsupportedJSON, io.ErrUnexpectedEOF)
	}
	if topLevelValues != 1 {
		return fmt.Errorf("%w: %w", pii.ErrUnsupportedJSON, io.ErrUnexpectedEOF)
	}
	return nil
}

func validateInitialPrivacyReferences(turn *pii.Turn, history []orchestrator.Message, displayInput string, manifest []attachments.Manifest) error {
	dictionary := turn.Dictionary()
	validate := func(text string) error {
		return pii.ValidatePlaceholderReferences(text, dictionary)
	}
	for _, message := range history {
		if !message.PIIPreparedToolResult {
			text := message.Content
			if message.Attachment && message.PIIPreparedTail > 0 && message.PIIPreparedTail <= len(text) {
				text = text[:len(text)-message.PIIPreparedTail]
			}
			if err := validate(text); err != nil {
				return err
			}
		}
		if err := validate(message.ToolCallID); err != nil {
			return err
		}
		for _, call := range message.ToolCalls {
			if err := validateToolCallArgumentsReferences(call.Arguments, dictionary); err != nil {
				return err
			}
			if err := validate(call.ID); err != nil {
				return err
			}
			if err := validate(call.Name); err != nil {
				return err
			}
		}
	}
	if err := validate(displayInput); err != nil {
		return err
	}
	for _, attachment := range manifest {
		if attachments.IsOCRTextMode(attachment.Mode) || attachments.IsDirectTextMode(attachment.Mode) {
			continue
		}
		if attachment.Conversion != nil {
			encoded, err := json.Marshal(attachment.Conversion)
			if err != nil {
				return pii.ErrUnsupportedJSON
			}
			if err = validate(string(encoded)); err != nil {
				return err
			}
		}
	}
	return nil
}

func protectHistory(ctx context.Context, turn *pii.Turn, history []orchestrator.Message, rt *orchestrator.Runtime) ([]orchestrator.Message, error) {
	split := 0
	for split < len(history) && orchestrator.IsProtectedHistory(history[split]) {
		split++
	}
	prefix := history[:split]
	suffix, err := rt.RekeyProtectedHistory(ctx, turn, history[split:])
	if err != nil {
		return nil, err
	}
	history = append(append([]orchestrator.Message{}, prefix...), suffix...)
	protected := make([]orchestrator.Message, len(history))
	for index, message := range history {
		protectedMessage, err := orchestrator.ProtectMessage(ctx, turn, message)
		if err != nil {
			return nil, err
		}
		protected[index] = protectedMessage
	}
	orchestrator.MarkProtectedHistory(protected)
	return protected, nil
}

func protectText(ctx context.Context, turn *pii.Turn, text string) (string, error) {
	if !utf8.ValidString(text) {
		return "", pii.ErrInvalidText
	}
	if strings.TrimSpace(text) == "" {
		return text, nil
	}
	if pii.ContainsDataURI(text) {
		return "", pii.ErrUnsupportedJSON
	}
	if len(text) >= 128 && pii.IsBase64Payload(text) {
		return "", pii.ErrUnsupportedJSON
	}
	return turn.Text(ctx, text)
}

func base64Payload(text string) bool {
	return pii.IsBase64Payload(text)
}

func protectManifest(ctx context.Context, turn *pii.Turn, manifest []attachments.Manifest) ([]attachments.Manifest, error) {
	protected := append([]attachments.Manifest(nil), manifest...)
	for index, item := range protected {
		if strings.EqualFold(strings.TrimSpace(item.Mode), "native") {
			return nil, ErrPrivacyNativeAttachment
		}
		if attachments.IsOCRTextMode(item.Mode) {
			protected[index] = attachments.Manifest{ID: item.ID, Name: item.Name, MIME: ocrNeutralMIME, Mode: attachments.ModeOCRText, Revision: item.Revision, SHA256: item.SHA256, Bytes: item.Bytes}
			continue
		}
		if attachments.IsDirectTextMode(item.Mode) {
			mime := item.MIME
			if mime == "" {
				mime = ocrNeutralMIME
			}
			protected[index] = attachments.Manifest{ID: item.ID, Name: item.Name, MIME: mime, Mode: attachments.ModeDirectText, Revision: item.Revision, SHA256: item.SHA256, Bytes: item.Bytes}
			continue
		}
		if item.MIME != "" {
			mime, err := protectText(ctx, turn, item.MIME)
			if err != nil {
				return nil, err
			}
			item.MIME = mime
		}
		if item.Conversion != nil {
			conversion, err := protectConversion(ctx, turn, item.Conversion)
			if err != nil {
				return nil, err
			}
			item.Conversion = conversion
		}
		protected[index] = item
	}
	return protected, nil
}

func (c *Chat) protectProtectedFiles(turnCtx context.Context, turn *pii.Turn, history []orchestrator.Message, manifest []attachments.Manifest, inputID string, identity auth.Identity, claim *completions.Claim) ([]orchestrator.Message, error) {
	if !attachments.HasProtectedText(manifest) {
		return history, nil
	}
	if !attachments.ProtectedTextEnabled() {
		return nil, ErrProtectedTextUnavailable
	}
	blocksByID, err := c.resolveProtectedTextBlocks(turnCtx, turn, manifest, inputID, identity, claim)
	if err != nil {
		return nil, err
	}
	var ids, names, blocks []string
	for _, entry := range manifest {
		if !attachments.IsProtectedTextMode(entry.Mode) {
			continue
		}
		block, ok := blocksByID[entry.ID]
		if !ok {
			return nil, ErrProtectedTextInvalid
		}
		ids, names, blocks = append(ids, entry.ID), append(names, entry.Name), append(blocks, block)
	}
	return appendAttachmentBlocks(history, ids, names, blocks)
}
func protectConversion(ctx context.Context, turn *pii.Turn, conversion map[string]any) (map[string]any, error) {
	if conversion == nil {
		return nil, nil
	}
	protected := make(map[string]any, len(conversion))
	keys := make([]string, 0, len(conversion))
	for key := range conversion {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		value, err := protectConversionField(ctx, turn, key, conversion[key])
		if err != nil {
			return nil, err
		}
		protected[key] = value
	}
	return protected, nil
}

func protectConversionField(ctx context.Context, turn *pii.Turn, key string, value any) (any, error) {
	switch key {
	case "converter", "status", "encoding", "newline_policy", "date_representation",
		"delimiter", "delimiter_source", "requested_model", "image_policy",
		"conversion_mode", "timeline_offset_seconds", "track_policy",
		"duration_provenance", "normalization", "media_type", "duration_seconds",
		"prepared_sha256", "speaker_scope", "extracted_text":
		return protectConversionString(ctx, turn, value, false)
	case "resolved_model", "language_code":
		return protectConversionString(ctx, turn, value, true)
	case "version":
		if _, ok := value.(string); ok {
			return protectConversionString(ctx, turn, value, false)
		}
		return protectConversionInt(ctx, turn, value)
	case "complete", "formula_execution", "external_fetch", "visual_analysis", "ragged_rows", "text_empty":
		typed, ok := value.(bool)
		if !ok {
			return nil, pii.ErrUnsupportedJSON
		}
		return typed, nil
	case "bom_removed_bytes", "sheet_count", "cell_count", "row_count", "pages",
		"images_embedded", "first_page_index", "audio_track_count", "prepared_bytes", "word_count":
		return protectConversionInt(ctx, turn, value)
	case "language_probability":
		if value == nil {
			return nil, nil
		}
		return protectConversionNumber(ctx, turn, value)
	case "column_counts":
		return protectConversionIntSlice(ctx, turn, value, false)
	case "source_audio_channels":
		return protectConversionIntSlice(ctx, turn, value, true)
	case "source_audio_codecs":
		return protectConversionStringSlice(ctx, turn, value)
	case "source_audio_start_times":
		return protectConversionStartTimes(ctx, turn, value)
	default:
		return nil, pii.ErrUnsupportedJSON
	}
}

func protectConversionString(ctx context.Context, turn *pii.Turn, value any, allowNil bool) (any, error) {
	if value == nil && allowNil {
		return nil, nil
	}
	text, ok := value.(string)
	if !ok {
		return nil, pii.ErrUnsupportedJSON
	}
	return protectText(ctx, turn, text)
}

func protectConversionStringSlice(ctx context.Context, turn *pii.Turn, value any) (any, error) {
	switch typed := value.(type) {
	case nil:
		return nil, nil
	case []string:
		result := make([]string, len(typed))
		for index, item := range typed {
			protected, err := protectText(ctx, turn, item)
			if err != nil {
				return nil, err
			}
			result[index] = protected
		}
		return result, nil
	case []any:
		result := make([]any, len(typed))
		for index, item := range typed {
			text, ok := item.(string)
			if !ok {
				return nil, pii.ErrUnsupportedJSON
			}
			protected, err := protectText(ctx, turn, text)
			if err != nil {
				return nil, err
			}
			result[index] = protected
		}
		return result, nil
	default:
		return nil, pii.ErrUnsupportedJSON
	}
}

func protectConversionIntSlice(ctx context.Context, turn *pii.Turn, value any, allowNilElements bool) (any, error) {
	switch typed := value.(type) {
	case nil:
		if allowNilElements {
			return nil, nil
		}
		return nil, pii.ErrUnsupportedJSON
	case []int:
		result := make([]int, len(typed))
		for index, item := range typed {
			if _, err := protectConversionInt(ctx, turn, item); err != nil {
				return nil, err
			}
			result[index] = item
		}
		return result, nil
	case []int64:
		result := make([]int64, len(typed))
		for index, item := range typed {
			if _, err := protectConversionInt(ctx, turn, item); err != nil {
				return nil, err
			}
			result[index] = item
		}
		return result, nil
	case []any:
		result := make([]any, len(typed))
		for index, item := range typed {
			if item == nil && allowNilElements {
				result[index] = nil
				continue
			}
			protected, err := protectConversionInt(ctx, turn, item)
			if err != nil {
				return nil, err
			}
			result[index] = protected
		}
		return result, nil
	default:
		return nil, pii.ErrUnsupportedJSON
	}
}

func protectConversionStartTimes(ctx context.Context, turn *pii.Turn, value any) (any, error) {
	switch typed := value.(type) {
	case nil:
		return nil, nil
	case []string:
		return protectConversionStringSlice(ctx, turn, typed)
	case []float64:
		result := make([]float64, len(typed))
		for index, item := range typed {
			if _, err := protectConversionNumber(ctx, turn, item); err != nil {
				return nil, err
			}
			result[index] = item
		}
		return result, nil
	case []any:
		result := make([]any, len(typed))
		for index, item := range typed {
			if text, ok := item.(string); ok {
				protected, err := protectText(ctx, turn, text)
				if err != nil {
					return nil, err
				}
				result[index] = protected
				continue
			}
			protected, err := protectConversionNumber(ctx, turn, item)
			if err != nil {
				return nil, err
			}
			result[index] = protected
		}
		return result, nil
	default:
		return nil, pii.ErrUnsupportedJSON
	}
}

func protectConversionNumber(ctx context.Context, turn *pii.Turn, value any) (any, error) {
	formatted, err := formatSafeJSONNumber(value, false)
	if err != nil {
		return nil, err
	}
	if err := protectNumberText(ctx, turn, formatted); err != nil {
		return nil, err
	}
	return value, nil
}

func protectConversionInt(ctx context.Context, turn *pii.Turn, value any) (any, error) {
	formatted, err := formatSafeJSONNumber(value, true)
	if err != nil {
		return nil, err
	}
	if err := protectNumberText(ctx, turn, formatted); err != nil {
		return nil, err
	}
	return value, nil
}

func formatSafeJSONNumber(value any, integerOnly bool) (string, error) {
	switch typed := value.(type) {
	case int:
		if integerOnly && typed < 0 {
			return "", pii.ErrUnsupportedJSON
		}
		return strconv.Itoa(typed), nil
	case int8:
		if integerOnly && typed < 0 {
			return "", pii.ErrUnsupportedJSON
		}
		return strconv.FormatInt(int64(typed), 10), nil
	case int16:
		if integerOnly && typed < 0 {
			return "", pii.ErrUnsupportedJSON
		}
		return strconv.FormatInt(int64(typed), 10), nil
	case int32:
		if integerOnly && typed < 0 {
			return "", pii.ErrUnsupportedJSON
		}
		return strconv.FormatInt(int64(typed), 10), nil
	case int64:
		if integerOnly && typed < 0 {
			return "", pii.ErrUnsupportedJSON
		}
		return strconv.FormatInt(typed, 10), nil
	case uint:
		return strconv.FormatUint(uint64(typed), 10), nil
	case uint8:
		return strconv.FormatUint(uint64(typed), 10), nil
	case uint16:
		return strconv.FormatUint(uint64(typed), 10), nil
	case uint32:
		return strconv.FormatUint(uint64(typed), 10), nil
	case uint64:
		return strconv.FormatUint(typed, 10), nil
	case float32:
		f := float64(typed)
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return "", pii.ErrUnsupportedJSON
		}
		if integerOnly && (f < 0 || math.Trunc(f) != f) {
			return "", pii.ErrUnsupportedJSON
		}
		return strconv.FormatFloat(f, 'f', -1, 32), nil
	case float64:
		if math.IsNaN(typed) || math.IsInf(typed, 0) {
			return "", pii.ErrUnsupportedJSON
		}
		if integerOnly && (typed < 0 || math.Trunc(typed) != typed) {
			return "", pii.ErrUnsupportedJSON
		}
		return strconv.FormatFloat(typed, 'f', -1, 64), nil
	case json.Number:
		f, err := typed.Float64()
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return "", pii.ErrUnsupportedJSON
		}
		if integerOnly && (f < 0 || math.Trunc(f) != f) {
			return "", pii.ErrUnsupportedJSON
		}
		return strconv.FormatFloat(f, 'f', -1, 64), nil
	default:
		return "", pii.ErrUnsupportedJSON
	}
}

func protectNumberText(ctx context.Context, turn *pii.Turn, number string) error {
	if longDigitSequence(number) {
		return pii.ErrUnsupportedJSON
	}
	protected, err := protectText(ctx, turn, number)
	if err != nil {
		return err
	}
	if protected != number {
		return pii.ErrUnsupportedJSON
	}
	return nil
}

func longDigitSequence(value string) bool {
	digits := 0
	for _, r := range value {
		if r >= '0' && r <= '9' {
			digits++
			if digits >= 7 {
				return true
			}
			continue
		}
		if r != '.' && r != '-' && r != '+' && r != 'e' && r != 'E' {
			return false
		}
	}
	return false
}

func cloneStringMap(source map[string]string) map[string]string {
	result := make(map[string]string, len(source))
	for key, value := range source {
		result[key] = value
	}
	return result
}

func (c *Chat) protectPrivacyEvent(event orchestrator.Event, turnID string) (orchestrator.Event, error) {
	c.mu.Lock()
	turn := c.privacyTurn
	ctx := c.turnCtx
	enabled := c.currentTurnID == turnID && c.privacyEnabled
	c.mu.Unlock()
	if !enabled || turn == nil || event.Type == orchestrator.EventTurnStarted || event.Type == orchestrator.EventTurnDictionaryDelta || event.Type == orchestrator.EventTurnAnonymizationStarted || event.Type == orchestrator.EventTurnAnonymizationFinished {
		return event, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return orchestrator.ProtectEvent(ctx, turn, event)
}

func (c *Chat) addPrivacyTerminalLocked(event *orchestrator.Event) {
	if !c.privacyEnabled {
		return
	}
	event.Payload["anonymize"] = true
	delta := map[string]string{}
	revision := c.privacyRevision
	if c.privacyTurn != nil {
		snapshot := c.privacyTurn.Snapshot()
		delta = snapshot.Delta
		revision = snapshot.Revision
	}
	event.Payload["dictionary_revision"] = revision
	event.Payload["dictionary_delta"] = delta
}

func (c *Chat) resetPrivacyLocked() {
	c.privacyEnabled = false
	c.privacyTurn = nil
	c.privacyDelta = nil
	c.privacyRevision = 0
	c.privacyInitialDeltaEmitted = false
	c.privacyAnonymizationStartedEmitted = false
	c.privacyAnonymizationOutcome = ""
	c.privacyAnonymizationOutcomeCaptured = false
	c.privacyAnonymizationFinishedEmitted = false
}
