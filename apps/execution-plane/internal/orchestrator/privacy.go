package orchestrator

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

var ErrPrivacyBoundary = pii.ErrPrivacyBoundary

type rewrittenNumericToolArgument struct {
	toolName string
	cause    error
}

func (e *rewrittenNumericToolArgument) Error() string { return e.cause.Error() }
func (e *rewrittenNumericToolArgument) Unwrap() error { return e.cause }

// A fresh, provenance-verified, exact offered lexical schema rejected the
// proposal before any argument traversal or tool execution. Keep this distinct
// from generic unsupported JSON, real PII failures and historical validation.
type rejectedLiveNumericShape struct{ toolName string }

func (e *rejectedLiveNumericShape) Error() string { return pii.ErrUnsupportedJSON.Error() }
func (e *rejectedLiveNumericShape) Unwrap() error { return pii.ErrUnsupportedJSON }

func (st *turnState) failPrivacy() {
	st.lifecycle.latchIntent(turnOutcome{status: StatusFailed, reason: FinishError, code: "pii_protection_failed", message: "privacy protection failed"})
	st.cancel()
}

func PrivacyBoundaryError(err error) error {
	return fmt.Errorf("%w: %w", ErrPrivacyBoundary, err)
}

type privacyProvider struct {
	provider Provider
	turn     *pii.Turn
}

type privacyStreamingProvider struct {
	*privacyProvider
	stream StreamingProvider
}

func wrapPrivacyProvider(provider Provider, turn *pii.Turn) Provider {
	protected := &privacyProvider{provider: provider, turn: turn}
	if streaming, ok := provider.(StreamingProvider); ok {
		return &privacyStreamingProvider{privacyProvider: protected, stream: streaming}
	}
	return protected
}

func (p *privacyProvider) Chat(ctx context.Context, model string, messages []Message, tools []Tool) (ProviderResponse, error) {
	requestStart := time.Now()
	protectedMessages, protectedTools, err := p.protectRequest(ctx, messages, tools)
	if err != nil {
		logPrivacyProtectionRequestFailure(ctx, p.turn, err, time.Since(requestStart))
		return ProviderResponse{}, PrivacyBoundaryError(err)
	}
	logPrivacyProtectionRequestSuccess(ctx, p.turn, time.Since(requestStart))
	executionStart := time.Now()
	result, err := p.provider.Chat(ctx, model, protectedMessages, protectedTools)
	if err != nil {
		logPrivacyProviderExecutionFailure(ctx, p.turn, err, time.Since(executionStart))
		result.Message = AssistantMessage{}
		return result, privacyProviderError(ctx, err)
	}
	logPrivacyProviderExecutionSuccess(ctx, p.turn, time.Since(executionStart))
	protectionStart := time.Now()
	protectedMessage, rejection, err := p.finishAssistantMessageDetailed(ctx, approvedOfferedToolNames(tools), tools, result.Message)
	rejection.turnCorrelation = privacyTurnCorrelation(ctx, p.turn)
	rejection.durationMS = time.Since(protectionStart).Milliseconds()
	result.Message = protectedMessage
	if err != nil {
		logAssistantProtectionFailure(err, rejection)
		result.Message = AssistantMessage{}
		return result, PrivacyBoundaryError(err)
	}
	logAssistantProtectionSuccess(rejection)
	return result, nil
}

func (p *privacyStreamingProvider) ChatStream(ctx context.Context, model string, messages []Message, tools []Tool, onDelta func(string) error) (ProviderResponse, error) {
	requestStart := time.Now()
	protectedMessages, protectedTools, err := p.protectRequest(ctx, messages, tools)
	if err != nil {
		logPrivacyProtectionRequestFailure(ctx, p.turn, err, time.Since(requestStart))
		return ProviderResponse{}, PrivacyBoundaryError(err)
	}
	logPrivacyProtectionRequestSuccess(ctx, p.turn, time.Since(requestStart))
	executionStart := time.Now()
	var filter *displayDeltaBuffer
	streamDelta := onDelta
	if onDelta != nil {
		filter = newDisplayDeltaFilter(onDelta)
		streamDelta = func(delta string) error {
			return filter.push(delta)
		}
	}
	result, err := p.stream.ChatStream(ctx, model, protectedMessages, protectedTools, streamDelta)
	if filter != nil && filter.validationErr != nil {
		rejection := newPrivacyRejection(len(result.Message.ToolCalls))
		rejection.field = "content"
		rejection.detail = displayContentRejectionDetail(filter.joined())
		rejection.turnCorrelation = privacyTurnCorrelation(ctx, p.turn)
		logAssistantProtectionFailure(filter.validationErr, rejection)
		result.Message = AssistantMessage{}
		return result, PrivacyBoundaryError(filter.validationErr)
	}
	if err != nil {
		logPrivacyProviderExecutionFailure(ctx, p.turn, err, time.Since(executionStart))
		result.Message = AssistantMessage{}
		return result, privacyProviderError(ctx, err)
	}
	logPrivacyProviderExecutionSuccess(ctx, p.turn, time.Since(executionStart))
	protectionStart := time.Now()
	protectedMessage, rejection, err := p.finishAssistantMessageDetailed(ctx, approvedOfferedToolNames(tools), tools, result.Message)
	rejection.turnCorrelation = privacyTurnCorrelation(ctx, p.turn)
	rejection.durationMS = time.Since(protectionStart).Milliseconds()
	result.Message = protectedMessage
	if err == nil && filter != nil {
		if flushErr := filter.flush(); flushErr != nil {
			if filter.validationErr != nil {
				flushRejection := newPrivacyRejection(len(result.Message.ToolCalls))
				flushRejection.field = "content"
				flushRejection.detail = displayContentRejectionDetail(filter.joined())
				flushRejection.turnCorrelation = privacyTurnCorrelation(ctx, p.turn)
				flushRejection.durationMS = rejection.durationMS
				logAssistantProtectionFailure(filter.validationErr, flushRejection)
				result.Message = AssistantMessage{}
				return result, PrivacyBoundaryError(filter.validationErr)
			}
			result.Message = AssistantMessage{}
			return result, flushErr
		}
	}
	if err != nil {
		logAssistantProtectionFailure(err, rejection)
		result.Message = AssistantMessage{}
		return result, PrivacyBoundaryError(err)
	}
	logAssistantProtectionSuccess(rejection)
	return result, nil
}

func privacyProviderError(ctx context.Context, err error) error {
	switch {
	case errors.Is(err, context.Canceled) || errors.Is(ctx.Err(), context.Canceled):
		return fmt.Errorf("provider request failed: %w", context.Canceled)
	case errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded):
		return fmt.Errorf("provider request failed: %w", context.DeadlineExceeded)
	default:
		return errors.New("provider request failed")
	}
}

func (p *privacyProvider) protectRequest(ctx context.Context, messages []Message, tools []Tool) ([]Message, []Tool, error) {
	protectedMessages := make([]Message, len(messages))
	for index, message := range messages {
		protected, rejection, err := protectMessageDetailed(ctx, p.turn, message, tools, true)
		if err != nil {
			logPrivacyRequestMessageFailure(ctx, p.turn, message.Role, rejection)
			return nil, nil, err
		}
		protectedMessages[index] = protected
	}
	for _, tool := range tools {
		if !utf8.ValidString(tool.Name) || !utf8.ValidString(tool.Description) {
			return nil, nil, pii.ErrInvalidText
		}
		if tool.Parameters != nil {
			if _, err := protectSchema(ctx, nil, tool.Parameters); err != nil {
				return nil, nil, err
			}
		}
	}
	// Registered tool definitions are protocol metadata; do not rewrite them.
	requestBytes, err := json.Marshal(struct {
		Messages []Message `json:"messages"`
		Tools    []Tool    `json:"tools"`
	}{protectedMessages, tools})
	if err != nil {
		return nil, nil, pii.ErrUnsupportedJSON
	}
	if len(requestBytes) > pii.MaxRequestBytes {
		return nil, nil, pii.ErrRequestTooLarge
	}
	return protectedMessages, tools, nil
}

func ProtectMessage(ctx context.Context, turn *pii.Turn, message Message) (Message, error) {
	protected, _, err := protectMessageDetailed(ctx, turn, message, nil, false)
	return protected, err
}

func protectMessageContent(ctx context.Context, turn *pii.Turn, message Message) (string, string, error) {
	if message.piiPrepared || (message.Role == "tool" && message.PIIPreparedToolResult) {
		return message.Content, "", nil
	}
	if message.Attachment && message.PIIPreparedTail > 0 && message.PIIPreparedTail <= len(message.Content) {
		offset := len(message.Content) - message.PIIPreparedTail
		text, detail, err := protectTextDetailed(ctx, turn, message.Content[:offset])
		if err != nil {
			return "", detail, err
		}
		return text + message.Content[offset:], "", nil
	}
	return protectTextDetailed(ctx, turn, message.Content)
}

func protectMessageDetailed(ctx context.Context, turn *pii.Turn, message Message, offeredTools []Tool, collectDiagnostic bool) (Message, privacyRejection, error) {
	rejection := newPrivacyRejection(len(message.ToolCalls))
	if message.protectedHistory {
		return message, rejection, nil
	}
	if len(message.Files) > 0 {
		rejection.detail = "unsupported_json"
		return Message{}, rejection, pii.ErrUnsupportedJSON
	}
	content, detail, err := protectMessageContent(ctx, turn, message)
	if err != nil {
		rejection.field = "content"
		rejection.detail = detail
		return Message{}, rejection, err
	}
	if (message.Role == "tool" && message.wikiCorrelationID != "" && message.ToolCallID == message.wikiCorrelationID) || approvedResultProvenanceValid(ctx, turn, message) {
		if detail, err = validateOpaqueCorrelationToken(message.ToolCallID); err != nil {
			rejection.field = "tool_call_id"
			rejection.detail = detail
			return Message{}, rejection, err
		}
	} else if message.Role != "tool" || !message.clientCorrelation.valid(turn, message.ToolCallID) {
		if detail, err = validateSchemaTextDetailed(ctx, turn, message.ToolCallID); err != nil {
			rejection.field = "tool_call_id"
			rejection.detail = detail
			return Message{}, rejection, err
		}
	}
	message.Content = content
	message.ToolCalls = append([]ToolCall(nil), message.ToolCalls...)
	seenCallIDs := make(map[string]struct{}, len(message.ToolCalls))
	for index, call := range message.ToolCalls {
		rejection.rejectedCallIndex = index
		rejection.toolName, rejection.toolCategory = classifyPrivacyToolCall(call.Name, offeredTools)
		if call.ID != "" {
			if _, duplicate := seenCallIDs[call.ID]; duplicate {
				rejection.field = "tool_call_id"
				rejection.detail = "duplicate_tool_call_id"
				return Message{}, rejection, pii.ErrUnsupportedJSON
			}
			seenCallIDs[call.ID] = struct{}{}
		}
		if (call.wikiCorrelationID != "" && call.ID == call.wikiCorrelationID && isReadOnlyWikiTool(call.Name)) || approvedCallProvenanceValid(ctx, turn, call) {
			if detail, err = validateOpaqueCorrelationToken(call.ID); err != nil {
				rejection.field = "tool_call_id"
				rejection.detail = detail
				return Message{}, rejection, err
			}
		} else {
			if !call.clientCorrelation.valid(turn, call.ID) || call.clientCorrelation.toolName != call.Name {
				if detail, err = validateSchemaTextDetailed(ctx, turn, call.ID); err != nil {
					rejection.field = "tool_call_id"
					rejection.detail = detail
					return Message{}, rejection, err
				}
			}
			if detail, err = validateSchemaTextDetailed(ctx, turn, call.Name); err != nil {
				rejection.field = "tool_call_name"
				rejection.detail = detail
				return Message{}, rejection, err
			}
		}
		var diagnostic *privacyArgumentsDiagnostic
		if collectDiagnostic {
			diagnostic = newPrivacyArgumentsDiagnostic()
		}
		protected, argumentDetail, err := protectToolCallArgumentsDetailed(ctx, turn, call, diagnostic)
		if err != nil {
			rejection.field = "tool_call_arguments"
			rejection.detail = argumentDetail
			if diagnostic != nil {
				rejection.numericKind = diagnostic.numericKind
				rejection.numericShape = diagnostic.numericShape
				rejection.digitBucket = diagnostic.digitBucket
				rejection.preorderPosition = diagnostic.rejectedPosition
				rejection.preorderDepth = diagnostic.rejectedDepth
				rejection.topLevelArgCount = diagnostic.topLevelArgCount
			}
			return Message{}, rejection, err
		}
		message.ToolCalls[index] = protected
	}
	return message, newPrivacyRejection(len(message.ToolCalls)), nil
}

func PrivacyProtectionFailureReason(err error) string {
	return privacyProtectionFailureReason(err)
}

// Provider responses are presentation data. Only requests we assemble for
// a provider (or an external tool) go through the PII analyzer.
func (p *privacyProvider) finishAssistantMessageDetailed(ctx context.Context, offeredApproved map[string]struct{}, offeredTools []Tool, message AssistantMessage) (AssistantMessage, privacyRejection, error) {
	return validateAssistantMessageForDisplayDetailed(ctx, p.turn, offeredApproved, offeredTools, message)
}

func validateAssistantMessageForDisplayDetailed(ctx context.Context, turn *pii.Turn, offeredApproved map[string]struct{}, offeredTools []Tool, message AssistantMessage) (AssistantMessage, privacyRejection, error) {
	rejection := newPrivacyRejection(len(message.ToolCalls))
	if err := validateAssistantDisplayText(message.Content); err != nil {
		rejection.field = "content"
		rejection.detail = displayContentRejectionDetail(message.Content)
		return AssistantMessage{}, rejection, err
	}
	validatedCalls := append([]ToolCall(nil), message.ToolCalls...)
	binding, bindingApproved := approvedToolBinding(ctx, turn)
	seenCallIDs := make(map[string]struct{}, len(message.ToolCalls))
	for index, call := range message.ToolCalls {
		rejection.rejectedCallIndex = index
		rejection.toolName, rejection.toolCategory = classifyPrivacyToolCall(call.Name, offeredTools)
		if call.ID != "" {
			if _, duplicate := seenCallIDs[call.ID]; duplicate {
				rejection.field = "tool_call_id"
				rejection.detail = "duplicate_tool_call_id"
				return AssistantMessage{}, rejection, pii.ErrUnsupportedJSON
			}
			seenCallIDs[call.ID] = struct{}{}
		}
		_, approvedOffered := offeredApproved[call.Name]
		if bindingApproved && approvedOffered {
			if detail, err := validateSupportedProviderToolCallID(call.ID); err != nil {
				rejection.field = "tool_call_id"
				rejection.detail = detail
				return AssistantMessage{}, rejection, err
			}
			if turn == nil || turn.Claim().TurnID == "" {
				rejection.field = "tool_call_id"
				rejection.detail = "malformed_tool_call_id"
				return AssistantMessage{}, rejection, pii.ErrUnsupportedJSON
			}
			if topLevelArgCount, err := validateApprovedToolArgumentsDetailed(turn, call.Name, call.Arguments); err != nil {
				rejection.field = "tool_call_arguments"
				rejection.topLevelArgCount = topLevelArgCount
				if errors.Is(err, pii.ErrUnsupportedJSON) {
					rejection.detail = "unsupported_json"
				}
				return AssistantMessage{}, rejection, err
			}
			correlationID, err := mintApprovedCorrelationToken()
			if err != nil {
				rejection.field = "tool_call_id"
				rejection.detail = "malformed_tool_call_id"
				return AssistantMessage{}, rejection, pii.ErrUnsupportedJSON
			}
			call.ID = correlationID
			call.approvedMark = newApprovedToolCallMark(binding.projectID, turn.Claim().TurnID, correlationID, call.Name, call.Arguments)
			validatedCalls[index] = call
			continue
		}
		for _, field := range []struct{ name, value string }{{"tool_call_id", call.ID}, {"tool_call_name", call.Name}} {
			if err := validateAssistantDisplayText(field.value); err != nil {
				rejection.field = field.name
				rejection.detail = displayContentRejectionDetail(field.value)
				return AssistantMessage{}, rejection, err
			}
		}
		if strings.TrimSpace(call.Arguments) == "" {
			rejection.field = "tool_call_arguments"
			rejection.detail = "empty_arguments"
			return AssistantMessage{}, rejection, pii.ErrUnsupportedJSON
		}
		if len(call.Arguments) > pii.MaxRequestBytes || !utf8.ValidString(call.Arguments) {
			rejection.field = "tool_call_arguments"
			rejection.detail = "json_decode_or_validation_failed"
			return AssistantMessage{}, rejection, pii.ErrUnsupportedJSON
		}
		arguments, err := decodeJSONValue(call.Arguments)
		if err != nil {
			rejection.field = "tool_call_arguments"
			rejection.detail = "json_decode_or_validation_failed"
			return AssistantMessage{}, rejection, pii.ErrUnsupportedJSON
		}
		if _, ok := arguments.(map[string]any); !ok {
			rejection.field = "tool_call_arguments"
			rejection.detail = "json_not_object"
			return AssistantMessage{}, rejection, pii.ErrUnsupportedJSON
		}
		if turn != nil && isOfferedReadOnlyWikiTool(call.Name, offeredTools) {
			correlation, err := mintApprovedCorrelationToken()
			if err != nil {
				rejection.field = "tool_call_id"
				rejection.detail = "malformed_tool_call_id"
				return AssistantMessage{}, rejection, err
			}
			call.ID = correlation
			call.wikiCorrelationID = correlation
			validatedCalls[index] = call
		} else if turn != nil && (isOfferedClientTool(call.Name, offeredTools) || isOfferedDelegationTool(call.Name, offeredTools)) {
			if strings.TrimSpace(call.ID) == "" || (call.Name == "delegate_task" && !delegationProviderCallIDPattern.MatchString(call.ID)) {
				rejection.field = "tool_call_id"
				rejection.detail = "malformed_tool_call_id"
				return AssistantMessage{}, rejection, pii.ErrUnsupportedJSON
			}
			correlation, err := mintApprovedCorrelationToken()
			if err != nil {
				rejection.field = "tool_call_id"
				rejection.detail = "malformed_tool_call_id"
				return AssistantMessage{}, rejection, pii.ErrUnsupportedJSON
			}
			call.ID = correlation
			call.clientCorrelation = newClientToolCorrelation(turn, correlation, call.Name)
			call.protectedPaging = offeredProtectedPaging(call.Name, offeredTools)
			call.numericSchema = offeredNumericProfile(call.Name, offeredTools)
			call.protectedLexicalNumeric = liveLexicalNumericTool(call.Name, call.numericSchema)
			validatedCalls[index] = call
		}
	}
	message.ToolCalls = validatedCalls
	return message, newPrivacyRejection(len(message.ToolCalls)), nil
}

func displayContentRejectionDetail(value string) string {
	if pii.ContainsDataURI(value) {
		return "data_uri"
	}
	if len(value) >= 128 && isBase64Value(value) {
		return "base64_like_text"
	}
	return ""
}

// prepareToolDispatch validates the whole outbound batch before any tool can
// have side effects. The model's original proposals remain unchanged.
func prepareToolDispatch(ctx context.Context, turn *pii.Turn, calls []ToolCall) ([]ToolCall, error) {
	for _, call := range calls {
		if call.historicalNumeric {
			return nil, PrivacyBoundaryError(pii.ErrUnsupportedJSON)
		}
	}
	if turn == nil {
		return calls, nil
	}
	outbound := append([]ToolCall(nil), calls...)
	for i, call := range calls {
		if call.Name == setChatTitleToolName {
			continue // presentation on this chat, not a tool egress
		}
		protected, err := protectExternalToolCall(ctx, turn, call)
		if err != nil {
			return nil, err
		}
		outbound[i] = protected
	}
	return outbound, nil
}

// protectExternalToolCall prepares the separate request dispatched across a tool
// boundary. It never mutates the provider's original message or arguments.
func protectExternalToolCall(ctx context.Context, turn *pii.Turn, call ToolCall) (ToolCall, error) {
	if call.historicalNumeric {
		return ToolCall{}, PrivacyBoundaryError(pii.ErrUnsupportedJSON)
	}
	if turn == nil || approvedCallProvenanceValid(ctx, turn, call) {
		return call, nil
	}
	startedAt := time.Now()
	diagnostic := newPrivacyArgumentsDiagnostic()
	outbound, detail, err := protectToolCallArgumentsAtBoundary(ctx, turn, call, diagnostic, true)
	if err != nil {
		logToolDispatchProtectionFailure(ctx, turn, call.Name, err, detail, diagnostic, time.Since(startedAt))
		boundaryErr := PrivacyBoundaryError(err)
		if diagnostic.numericKind == "rewritten_numeric" {
			return ToolCall{}, &rewrittenNumericToolArgument{toolName: call.Name, cause: boundaryErr}
		}
		return ToolCall{}, boundaryErr
	}
	return outbound, nil
}

func isNativeFilePath(name, key string) bool {
	switch name {
	case "read", "list", "stat", "wiki_read_source":
		return key == "path"
	}
	return false
}

func hasNativeFilePath(name string) bool {
	return isNativeFilePath(name, "path")
}

func protectToolCallArguments(ctx context.Context, turn *pii.Turn, call ToolCall) (ToolCall, error) {
	protected, _, err := protectToolCallArgumentsDetailed(ctx, turn, call, nil)
	return protected, err
}

func protectToolCallArgumentsDetailed(ctx context.Context, turn *pii.Turn, call ToolCall, diagnostic *privacyArgumentsDiagnostic) (ToolCall, string, error) {
	return protectToolCallArgumentsAtBoundary(ctx, turn, call, diagnostic, false)
}

func protectToolCallArgumentsAtBoundary(ctx context.Context, turn *pii.Turn, call ToolCall, diagnostic *privacyArgumentsDiagnostic, localDispatch bool) (ToolCall, string, error) {
	if strings.TrimSpace(call.Arguments) == "" {
		return ToolCall{}, "empty_arguments", pii.ErrUnsupportedJSON
	}
	value, err := decodeJSONValue(call.Arguments)
	if err != nil {
		return ToolCall{}, "json_decode_or_validation_failed", pii.ErrUnsupportedJSON
	}
	object, ok := value.(map[string]any)
	if !ok {
		return ToolCall{}, "json_not_object", pii.ErrUnsupportedJSON
	}
	if diagnostic != nil {
		diagnostic.topLevelArgCount = len(object)
	}
	var protected any
	approvedBinding, approved := approvedToolBinding(ctx, turn)
	useApprovedMark := approved && foregroundPrivacyApproval(ctx, turn) && call.approvedMark != nil && call.approvedMark.projectID == approvedBinding.projectID && call.approvedMark.turnID != "" && call.approvedMark.turnID == turn.Claim().TurnID && call.approvedMark.correlationID == call.ID && call.approvedMark.toolName == call.Name && call.approvedMark.argumentsDigest == approvedArgumentsDigest(call.Arguments) && approvedShapeIsValid(call.Name, object)
	if useApprovedMark {
		if _, err := validateOpaqueCorrelationToken(call.ID); err != nil {
			useApprovedMark = false
		}
	}
	usePagingMark := call.protectedPaging && protectedPagingFields(call.Name) != nil && call.clientCorrelation.valid(turn, call.ID) && call.clientCorrelation.toolName == call.Name
	useHistoricalNumeric := !localDispatch && call.historicalNumeric && call.clientCorrelation.valid(turn, call.ID) && call.clientCorrelation.toolName == call.Name && historicalNumericShape(turn, call.Name, call.numericSchema, object, true)
	useLiveNumeric := call.protectedLexicalNumeric && call.clientCorrelation.valid(turn, call.ID) && call.clientCorrelation.toolName == call.Name && liveLexicalNumericTool(call.Name, call.numericSchema)
	if call.protectedLexicalNumeric {
		if !useLiveNumeric {
			return ToolCall{}, "unsupported_json", pii.ErrUnsupportedJSON
		}
		if !historicalNumericShape(turn, call.Name, call.numericSchema, object, false) {
			if localDispatch && liveShapeReplanSafe(object, turn.Dictionary()) {
				return ToolCall{}, "unsupported_json", &rejectedLiveNumericShape{toolName: call.Name}
			}
			return ToolCall{}, "unsupported_json", pii.ErrUnsupportedJSON
		}
	}
	if useHistoricalNumeric || useLiveNumeric {
		var detail string
		spec, _ := numericSpec(call.Name, call.numericSchema)
		protected, detail, err = protectHistoricalNumericObject(ctx, turn, spec, object, 0, diagnostic, useHistoricalNumeric)
		if err != nil {
			return ToolCall{}, detail, err
		}
	} else if useApprovedMark || usePagingMark || hasNativeFilePath(call.Name) || hasWikiCatalogControlFields(call.Name) {
		privacyNextPosition(diagnostic)
		protectedObject := make(map[string]any, len(object))
		keys := make([]string, 0, len(object))
		for key := range object {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			keyPosition := privacyNextPosition(diagnostic)
			if isWikiCatalogTypeField(call.Name, key) {
				valuePosition := privacyNextPosition(diagnostic)
				if !validWikiCatalogType(object[key]) {
					markPrivacyRejection(diagnostic, valuePosition, 1)
					return ToolCall{}, "unsupported_json", pii.ErrUnsupportedJSON
				}
				protectedObject[key] = object[key]
				continue
			}
			if minimum, control := wikiCatalogControlMinimum(call.Name, key); control {
				valuePosition := privacyNextPosition(diagnostic)
				number, ok := object[key].(json.Number)
				value, err := number.Int64()
				if !ok || err != nil || value < minimum || value > 1<<53-1 {
					markPrivacyRejection(diagnostic, valuePosition, 1)
					return ToolCall{}, "unsupported_json", pii.ErrUnsupportedJSON
				}
				if localDispatch {
					protectedObject[key] = number
				}
				continue
			}
			if (useApprovedMark && isApprovedPagingField(call.Name, key)) || isNativeFilePath(call.Name, key) {
				if isNativeFilePath(call.Name, key) {
					path, ok := object[key].(string)
					if !ok {
						return ToolCall{}, "unsupported_json", pii.ErrUnsupportedJSON
					}
					if hasReference := pii.HasPlaceholderReferences(path); hasReference && turn != nil {
						if err := pii.ValidatePlaceholderReferences(path, turn.Dictionary()); err != nil {
							return ToolCall{}, "placeholder_conflict", err
						}
					}
				}
				privacyNextPosition(diagnostic)
				protectedObject[key] = object[key]
				continue
			}
			protectedKey := key
			if !useApprovedMark {
				var detail string
				protectedKey, detail, err = protectTextDetailed(ctx, turn, key)
				if err != nil {
					markPrivacyRejection(diagnostic, keyPosition, 1)
					return ToolCall{}, detail, err
				}
				_, catalogControl := wikiCatalogControlMinimum(call.Name, protectedKey)
				pagingControl := usePagingMark && (protectedKey == "limit" || protectedKey == "offset")
				if _, exists := protectedObject[protectedKey]; exists || (protectedKey != key && (isNativeFilePath(call.Name, protectedKey) || catalogControl || isWikiCatalogTypeField(call.Name, protectedKey) || pagingControl)) {
					return ToolCall{}, "normalized_key_collision", pii.ErrUnsupportedJSON
				}
			}
			if usePagingMark && (key == "limit" || key == "offset") {
				position := privacyNextPosition(diagnostic)
				if protectedKey != key {
					markPrivacyRejection(diagnostic, position, 1)
					return ToolCall{}, "unsupported_json", pii.ErrUnsupportedJSON
				}
				protectedValue, detail, protectErr := protectVerifiedPagingValue(ctx, turn, key, object[key])
				if protectErr != nil {
					markPrivacyRejection(diagnostic, position, 1)
					if detail == "rejected_numeric_value" {
						markPrivacyNumericDiagnostic(diagnostic, privacyNumericDiagnostic{kind: "rewritten_numeric"})
					}
					return ToolCall{}, detail, protectErr
				}
				protectedObject[key] = protectedValue
				continue
			}
			protectedValue, detail, protectErr := protectDataValueDetailed(ctx, turn, object[key], 1, diagnostic)
			if protectErr != nil {
				return ToolCall{}, detail, protectErr
			}
			protectedObject[protectedKey] = protectedValue
		}
		protected = protectedObject
	} else {
		var detail string
		protected, detail, err = protectDataValueDetailed(ctx, turn, object, 0, diagnostic)
		if err != nil {
			return ToolCall{}, detail, err
		}
	}
	encoded, err := json.Marshal(protected)
	if err != nil {
		return ToolCall{}, "", pii.ErrUnsupportedJSON
	}
	call.Arguments = string(encoded)
	if useApprovedMark {
		call.approvedMark = newApprovedToolCallMark(approvedBinding.projectID, call.approvedMark.turnID, call.approvedMark.correlationID, call.Name, call.Arguments)
	}
	return call, "", nil
}

// A rejected proposal is discarded, never repaired or emitted. Avoid even a
// schema replan when the invalid object carries a structurally unsafe string
// or an unrecognized placeholder. All valid future proposals still undergo
// the existing complete privacy boundary.
func liveShapeReplanSafe(value any, dictionary map[string]string) bool {
	switch typed := value.(type) {
	case string:
		return validateAssistantDisplayText(typed) == nil && pii.ValidateKnownPlaceholders(typed, dictionary) == nil
	case json.Number:
		return !longDigitSequence(typed.String())
	case map[string]any:
		for key, item := range typed {
			if !liveShapeReplanSafe(key, dictionary) || !liveShapeReplanSafe(item, dictionary) {
				return false
			}
		}
	case []any:
		for _, item := range typed {
			if !liveShapeReplanSafe(item, dictionary) {
				return false
			}
		}
	case bool, nil:
		return true
	default:
		return false
	}
	return true
}

func resolveLocalToolReferences(turn *pii.Turn, call ToolCall) (ToolCall, error) {
	fields, ok := map[string][]string{
		"read":                      {"path"},
		"list":                      {"path"},
		"stat":                      {"path"},
		"write":                     {"path"},
		deleteWorkspaceFileToolName: {"path"},
		"skill_read":                {"title", "name"},
		"wiki_get_category_index":   {"category_id"},
		"wiki_query_category_index": {"category_id"},
		"wiki_read_artifact":        {"artifact_id"},
		"wiki_read_source":          {"file_id", "path"},
		"wiki_confirm_inbox_file":   {"path"},
	}[call.Name]
	if !ok {
		return call, nil
	}
	value, err := decodeJSONValue(call.Arguments)
	if err != nil {
		return ToolCall{}, pii.ErrUnsupportedJSON
	}
	arguments, ok := value.(map[string]any)
	if !ok {
		return ToolCall{}, pii.ErrUnsupportedJSON
	}
	for _, field := range fields {
		text, ok := arguments[field].(string)
		if !ok || isExternalURL(text) {
			continue
		}
		resolved, err := turn.ResolveLocal(text)
		if err != nil {
			return ToolCall{}, err
		}
		arguments[field] = resolved
	}
	encoded, err := json.Marshal(arguments)
	if err != nil {
		return ToolCall{}, pii.ErrUnsupportedJSON
	}
	call.Arguments = string(encoded)
	return call, nil
}

func isExternalURL(value string) bool {
	parsed, err := url.Parse(value)
	if err != nil || !parsed.IsAbs() {
		return false
	}
	return parsed.Host != "" || strings.EqualFold(parsed.Scheme, "mailto") || strings.EqualFold(parsed.Scheme, "data")
}

func decodeJSONValue(raw string) (any, error) {
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	value, err := decodeJSONToken(decoder)
	if err != nil {
		return nil, pii.ErrUnsupportedJSON
	}
	var trailing any
	if err = decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return nil, pii.ErrUnsupportedJSON
	}
	return value, nil
}

func decodeJSONToken(decoder *json.Decoder) (any, error) {
	token, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	delimiter, isDelimiter := token.(json.Delim)
	if !isDelimiter {
		return token, nil
	}
	switch delimiter {
	case '{':
		object := map[string]any{}
		for decoder.More() {
			keyToken, err := decoder.Token()
			if err != nil {
				return nil, err
			}
			key, ok := keyToken.(string)
			if !ok {
				return nil, pii.ErrUnsupportedJSON
			}
			if _, exists := object[key]; exists {
				return nil, pii.ErrUnsupportedJSON
			}
			value, err := decodeJSONToken(decoder)
			if err != nil {
				return nil, err
			}
			object[key] = value
		}
		if _, err = decoder.Token(); err != nil {
			return nil, err
		}
		return object, nil
	case '[':
		array := []any{}
		for decoder.More() {
			value, err := decodeJSONToken(decoder)
			if err != nil {
				return nil, err
			}
			array = append(array, value)
		}
		if _, err = decoder.Token(); err != nil {
			return nil, err
		}
		return array, nil
	default:
		return nil, pii.ErrUnsupportedJSON
	}
}

func protectText(ctx context.Context, turn *pii.Turn, value string) (string, error) {
	protected, _, err := protectTextDetailed(ctx, turn, value)
	return protected, err
}

func protectTextDetailed(ctx context.Context, turn *pii.Turn, value string) (string, string, error) {
	return protectTextForPurpose(ctx, turn, value, false)
}

func protectTextForPurpose(ctx context.Context, turn *pii.Turn, value string, eventAgentName bool) (string, string, error) {
	if !utf8.ValidString(value) {
		return "", "", pii.ErrInvalidText
	}
	if turn == nil {
		return value, "", nil // schema checks only, no analyzer
	}
	if strings.TrimSpace(value) == "" {
		return value, "", nil
	}
	if pii.ContainsDataURI(value) {
		return "", "data_uri", pii.ErrUnsupportedJSON
	}
	if len(value) >= 128 && isBase64Value(value) {
		return "", "base64_like_text", pii.ErrUnsupportedJSON
	}
	if eventAgentName {
		protected, err := turn.TextForEventAgentName(ctx, value)
		return protected, "", err
	}
	protected, err := turn.Text(ctx, value)
	return protected, "", err
}

func isBase64Value(value string) bool {
	for _, r := range value {
		if (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '+' || r == '/' || r == '-' || r == '_' || r == '=' {
			continue
		}
		return false
	}
	return true
}

func protectDataValue(ctx context.Context, turn *pii.Turn, value any) (any, error) {
	protected, _, err := protectDataValueDetailed(ctx, turn, value, 0, nil)
	return protected, err
}

func protectDataValueDetailed(ctx context.Context, turn *pii.Turn, value any, depth int, diagnostic *privacyArgumentsDiagnostic) (any, string, error) {
	position := -1
	if diagnostic != nil {
		position = diagnostic.nextPosition
		diagnostic.nextPosition++
	}
	protected, detail, err := protectDataValueAt(ctx, turn, value, depth, diagnostic)
	if err != nil {
		markPrivacyRejection(diagnostic, position, depth)
	}
	return protected, detail, err
}

func protectDataValueAt(ctx context.Context, turn *pii.Turn, value any, depth int, diagnostic *privacyArgumentsDiagnostic) (any, string, error) {
	switch typed := value.(type) {
	case nil, bool:
		return value, "", nil
	case string:
		return protectTextDetailed(ctx, turn, typed)
	case json.Number:
		numeric, detail, err := protectNumberDetailed(ctx, turn, typed.String())
		if err != nil {
			markPrivacyNumericDiagnostic(diagnostic, numeric)
			return nil, detail, err
		}
		return typed, "", nil
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, float32, float64:
		raw, err := marshalJSONNumber(value)
		if err != nil {
			return nil, "", err
		}
		numeric, detail, err := protectNumberDetailed(ctx, turn, raw)
		if err != nil {
			markPrivacyNumericDiagnostic(diagnostic, numeric)
			return nil, detail, err
		}
		return value, "", nil
	case []any:
		result := make([]any, len(typed))
		for index, item := range typed {
			protected, detail, err := protectDataValueDetailed(ctx, turn, item, depth+1, diagnostic)
			if err != nil {
				return nil, detail, err
			}
			result[index] = protected
		}
		return result, "", nil
	case map[string]any:
		result := make(map[string]any, len(typed))
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			keyPosition := privacyNextPosition(diagnostic)
			protectedKey, detail, err := protectTextDetailed(ctx, turn, key)
			if err != nil {
				markPrivacyRejection(diagnostic, keyPosition, depth+1)
				return nil, detail, err
			}
			if _, exists := result[protectedKey]; exists {
				markPrivacyRejection(diagnostic, keyPosition, depth+1)
				return nil, "normalized_key_collision", pii.ErrUnsupportedJSON
			}
			protectedValue, detail, err := protectDataValueDetailed(ctx, turn, typed[key], depth+1, diagnostic)
			if err != nil {
				return nil, detail, err
			}
			result[protectedKey] = protectedValue
		}
		return result, "", nil
	case map[string]string:
		result := make(map[string]string, len(typed))
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			keyPosition := privacyNextPosition(diagnostic)
			protectedKey, detail, err := protectTextDetailed(ctx, turn, key)
			if err != nil {
				markPrivacyRejection(diagnostic, keyPosition, depth+1)
				return nil, detail, err
			}
			if _, exists := result[protectedKey]; exists {
				markPrivacyRejection(diagnostic, keyPosition, depth+1)
				return nil, "normalized_key_collision", pii.ErrUnsupportedJSON
			}
			valuePosition := privacyNextPosition(diagnostic)
			protectedValue, detail, err := protectTextDetailed(ctx, turn, typed[key])
			if err != nil {
				markPrivacyRejection(diagnostic, valuePosition, depth+1)
				return nil, detail, err
			}
			result[protectedKey] = protectedValue
		}
		return result, "", nil
	case []string:
		result := make([]string, len(typed))
		for index, item := range typed {
			elementPosition := privacyNextPosition(diagnostic)
			protected, detail, err := protectTextDetailed(ctx, turn, item)
			if err != nil {
				markPrivacyRejection(diagnostic, elementPosition, depth+1)
				return nil, detail, err
			}
			result[index] = protected
		}
		return result, "", nil
	default:
		return nil, "", pii.ErrUnsupportedJSON
	}
}

func protectNumber(ctx context.Context, turn *pii.Turn, number string) error {
	_, _, err := protectNumberDetailed(ctx, turn, number)
	return err
}

func protectNumberDetailed(ctx context.Context, turn *pii.Turn, number string) (privacyNumericDiagnostic, string, error) {
	if turn == nil {
		return privacyNumericDiagnostic{}, "", nil // numeric shape is checked separately
	}
	if longDigitSequence(number) {
		return privacyNumericDiagnostic{kind: "long_digit_sequence", shape: privacyNumericShape(number), bucket: privacyDigitBucket(number)}, "rejected_numeric_value", pii.ErrUnsupportedJSON
	}
	protected, detail, err := protectTextDetailed(ctx, turn, number)
	if err != nil {
		return privacyNumericDiagnostic{}, detail, err
	}
	if protected != number {
		return privacyNumericDiagnostic{kind: "rewritten_numeric", shape: privacyNumericShape(number), bucket: privacyDigitBucket(number)}, "rejected_numeric_value", pii.ErrUnsupportedJSON
	}
	return privacyNumericDiagnostic{}, "", nil
}

func marshalJSONNumber(value any) (string, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", pii.ErrUnsupportedJSON
	}
	return string(encoded), nil
}

func protectSchema(ctx context.Context, turn *pii.Turn, schema map[string]any) (map[string]any, error) {
	result := make(map[string]any, len(schema))
	keys := make([]string, 0, len(schema))
	for key := range schema {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		value := schema[key]
		switch key {
		case "properties", "$defs", "definitions", "patternProperties", "dependentSchemas":
			definitions, ok := value.(map[string]any)
			if !ok {
				return nil, pii.ErrUnsupportedJSON
			}
			protectedDefinitions := make(map[string]any, len(definitions))
			for _, name := range sortedSchemaKeys(definitions) {
				if err := validateSchemaText(ctx, turn, name); err != nil {
					return nil, err
				}
				protectedChild, err := protectSchemaEntry(ctx, turn, definitions[name])
				if err != nil {
					return nil, err
				}
				protectedDefinitions[name] = protectedChild
			}
			result[key] = protectedDefinitions
		case "required":
			switch items := value.(type) {
			case []string:
				for _, name := range items {
					if err := validateSchemaText(ctx, turn, name); err != nil {
						return nil, err
					}
				}
				result[key] = append([]string(nil), items...)
			case []any:
				protectedItems := make([]any, len(items))
				for index, item := range items {
					name, ok := item.(string)
					if !ok {
						return nil, pii.ErrUnsupportedJSON
					}
					if err := validateSchemaText(ctx, turn, name); err != nil {
						return nil, err
					}
					protectedItems[index] = name
				}
				result[key] = protectedItems
			default:
				return nil, pii.ErrUnsupportedJSON
			}
		case "items", "prefixItems", "additionalItems", "contains", "not", "if", "then", "else", "allOf", "anyOf", "oneOf", "propertyNames", "additionalProperties", "unevaluatedItems", "unevaluatedProperties", "contentSchema":
			protected, err := protectSchemaValue(ctx, turn, value)
			if err != nil {
				return nil, err
			}
			result[key] = protected
		case "enum", "const", "default", "examples", "example":
			protected, err := protectDataValue(ctx, turn, value)
			if err != nil {
				return nil, err
			}
			result[key] = protected
		case "title", "description", "$comment":
			text, ok := value.(string)
			if !ok {
				return nil, pii.ErrUnsupportedJSON
			}
			protected, err := protectText(ctx, turn, text)
			if err != nil {
				return nil, err
			}
			result[key] = protected
		case "type":
			if err := validateJSONSchemaType(value); err != nil {
				return nil, err
			}
			result[key] = cloneSchemaStructure(value)
		case "minimum", "maximum", "exclusiveMinimum", "exclusiveMaximum", "multipleOf":
			protected, err := protectSchemaNumber(ctx, turn, value)
			if err != nil {
				return nil, err
			}
			result[key] = protected
		case "minLength", "maxLength", "minItems", "maxItems", "minContains", "maxContains", "minProperties", "maxProperties":
			protected, err := protectSchemaInteger(ctx, turn, value)
			if err != nil {
				return nil, err
			}
			result[key] = protected
		case "uniqueItems", "readOnly", "writeOnly", "deprecated":
			flag, ok := value.(bool)
			if !ok {
				return nil, pii.ErrUnsupportedJSON
			}
			result[key] = flag
		case "dependentRequired", "dependencies":
			protected, err := protectSchemaStructure(ctx, turn, value)
			if err != nil {
				return nil, err
			}
			result[key] = protected
		case "$schema", "$id", "$ref", "$anchor", "$dynamicAnchor", "$dynamicRef", "pattern", "format", "contentEncoding", "contentMediaType", "$vocabulary":
			protected, err := protectSchemaStructure(ctx, turn, value)
			if err != nil {
				return nil, err
			}
			result[key] = protected
		default:
			if err := validateSchemaText(ctx, turn, key); err != nil {
				return nil, err
			}
			protected, err := protectSchemaStructure(ctx, turn, value)
			if err != nil {
				return nil, err
			}
			result[key] = protected
		}
	}
	return result, nil
}

func protectSchemaEntry(ctx context.Context, turn *pii.Turn, value any) (any, error) {
	switch typed := value.(type) {
	case map[string]any:
		return protectSchema(ctx, turn, typed)
	case map[string]string:
		converted := make(map[string]any, len(typed))
		for key, item := range typed {
			converted[key] = item
		}
		return protectSchema(ctx, turn, converted)
	case bool:
		return typed, nil
	default:
		return nil, pii.ErrUnsupportedJSON
	}
}

func sortedSchemaKeys(schema map[string]any) []string {
	keys := make([]string, 0, len(schema))
	for key := range schema {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// Delegation IDs are untrusted provider correlation metadata, not content.
var delegationProviderCallIDPattern = regexp.MustCompile(`\A[A-Za-z0-9_-]{1,128}\z`)

func isOfferedDelegationTool(name string, tools []Tool) bool {
	if name != "delegate_task" {
		return false
	}
	for _, tool := range tools {
		if tool.Name == name && tool.Kind == ToolKindServer {
			return true
		}
	}
	return false
}

var supportedProviderToolCallIDPattern = regexp.MustCompile(`\A(?:call|toolu)_[A-Za-z0-9]{8,64}\z`)

var opaqueCorrelationTokenPattern = regexp.MustCompile(`\Actok_[A-Za-z0-9_-]{22}\z`)

func validateSupportedProviderToolCallID(id string) (string, error) {
	if !utf8.ValidString(id) {
		return "malformed_tool_call_id", pii.ErrInvalidText
	}
	if !supportedProviderToolCallIDPattern.MatchString(id) {
		return "malformed_tool_call_id", pii.ErrUnsupportedJSON
	}
	return "", nil
}

func validateOpaqueCorrelationToken(id string) (string, error) {
	if !utf8.ValidString(id) {
		return "malformed_tool_call_id", pii.ErrInvalidText
	}
	if !opaqueCorrelationTokenPattern.MatchString(id) {
		return "malformed_tool_call_id", pii.ErrUnsupportedJSON
	}
	return "", nil
}

func mintApprovedCorrelationToken() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return "ctok_" + base64.RawURLEncoding.EncodeToString(raw[:]), nil
}

func approvedArgumentsDigest(arguments string) [32]byte {
	return sha256.Sum256([]byte(arguments))
}

func newApprovedToolCallMark(projectID string, turnID string, correlationID string, toolName string, arguments string) *approvedToolCallMark {
	return &approvedToolCallMark{projectID: projectID, turnID: turnID, correlationID: correlationID, toolName: toolName, argumentsDigest: approvedArgumentsDigest(arguments)}
}

func approvedCallProvenanceValid(ctx context.Context, turn *pii.Turn, call ToolCall) bool {
	binding, approved := approvedToolBinding(ctx, turn)
	if !approved || !foregroundPrivacyApproval(ctx, turn) || call.approvedMark == nil || turn == nil {
		return false
	}
	mark := call.approvedMark
	turnID := turn.Claim().TurnID
	if turnID == "" || mark.projectID != binding.projectID || mark.turnID != turnID || mark.correlationID != call.ID || mark.toolName != call.Name {
		return false
	}
	if _, ok := approvedBudgetMindTools[call.Name]; !ok {
		return false
	}
	if _, err := validateOpaqueCorrelationToken(call.ID); err != nil {
		return false
	}
	if mark.argumentsDigest != approvedArgumentsDigest(call.Arguments) {
		return false
	}
	value, err := decodeJSONValue(call.Arguments)
	if err != nil {
		return false
	}
	object, ok := value.(map[string]any)
	return ok && approvedShapeIsValid(call.Name, object)
}

func approvedResultProvenanceValid(ctx context.Context, turn *pii.Turn, message Message) bool {
	if message.Role != "tool" || message.approvedResultMark == nil || turn == nil {
		return false
	}
	binding, approved := approvedToolBinding(ctx, turn)
	if !approved || !foregroundPrivacyApproval(ctx, turn) {
		return false
	}
	mark := message.approvedResultMark
	turnID := turn.Claim().TurnID
	if turnID == "" || mark.projectID != binding.projectID || mark.turnID != turnID || mark.correlationID != message.ToolCallID {
		return false
	}
	if _, ok := approvedBudgetMindTools[mark.toolName]; !ok {
		return false
	}
	_, err := validateOpaqueCorrelationToken(message.ToolCallID)
	return err == nil
}

func approvedToolResultMessage(call ToolCall, content string) Message {
	message := Message{Role: "tool", Content: content, ToolCallID: call.ID}
	if call.clientCorrelation != nil && call.clientCorrelation.correlationID == call.ID && call.clientCorrelation.toolName == call.Name {
		message.clientCorrelation = call.clientCorrelation
	}
	if call.wikiCorrelationID != "" && call.wikiCorrelationID == call.ID && isReadOnlyWikiTool(call.Name) {
		message.wikiCorrelationID = call.ID
	}
	if call.approvedMark != nil {
		message.approvedResultMark = &approvedToolResultMark{projectID: call.approvedMark.projectID, turnID: call.approvedMark.turnID, correlationID: call.approvedMark.correlationID, toolName: call.approvedMark.toolName}
	}
	return message
}

func validateSchemaText(ctx context.Context, turn *pii.Turn, text string) error {
	_, err := validateSchemaTextDetailed(ctx, turn, text)
	return err
}

func validateSchemaTextDetailed(ctx context.Context, turn *pii.Turn, text string) (string, error) {
	protected, detail, err := protectTextDetailed(ctx, turn, text)
	if err != nil {
		return detail, err
	}
	if protected != text {
		return "schema_text_rewritten", pii.ErrUnsupportedJSON
	}
	return "", nil
}

func protectSchemaNumber(ctx context.Context, turn *pii.Turn, value any) (any, error) {
	var raw string
	switch typed := value.(type) {
	case json.Number:
		parsed, err := typed.Float64()
		if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) {
			return nil, pii.ErrUnsupportedJSON
		}
		encoded, err := marshalJSONNumber(value)
		if err != nil {
			return nil, err
		}
		raw = encoded
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		encoded, err := marshalJSONNumber(value)
		if err != nil {
			return nil, err
		}
		raw = encoded
	case float32:
		parsed := float64(typed)
		if math.IsNaN(parsed) || math.IsInf(parsed, 0) {
			return nil, pii.ErrUnsupportedJSON
		}
		encoded, err := marshalJSONNumber(value)
		if err != nil {
			return nil, err
		}
		raw = encoded
	case float64:
		if math.IsNaN(typed) || math.IsInf(typed, 0) {
			return nil, pii.ErrUnsupportedJSON
		}
		encoded, err := marshalJSONNumber(value)
		if err != nil {
			return nil, err
		}
		raw = encoded
	default:
		return nil, pii.ErrUnsupportedJSON
	}
	if err := protectNumber(ctx, turn, raw); err != nil {
		return nil, err
	}
	return value, nil
}

func protectSchemaInteger(ctx context.Context, turn *pii.Turn, value any) (any, error) {
	var raw string
	switch typed := value.(type) {
	case json.Number:
		parsed, err := typed.Int64()
		if err != nil || parsed < 0 {
			return nil, pii.ErrUnsupportedJSON
		}
		encoded, err := marshalJSONNumber(value)
		if err != nil {
			return nil, err
		}
		raw = encoded
	case int:
		if typed < 0 {
			return nil, pii.ErrUnsupportedJSON
		}
		encoded, err := marshalJSONNumber(value)
		if err != nil {
			return nil, err
		}
		raw = encoded
	case int8:
		if typed < 0 {
			return nil, pii.ErrUnsupportedJSON
		}
		encoded, err := marshalJSONNumber(value)
		if err != nil {
			return nil, err
		}
		raw = encoded
	case int16:
		if typed < 0 {
			return nil, pii.ErrUnsupportedJSON
		}
		encoded, err := marshalJSONNumber(value)
		if err != nil {
			return nil, err
		}
		raw = encoded
	case int32:
		if typed < 0 {
			return nil, pii.ErrUnsupportedJSON
		}
		encoded, err := marshalJSONNumber(value)
		if err != nil {
			return nil, err
		}
		raw = encoded
	case int64:
		if typed < 0 {
			return nil, pii.ErrUnsupportedJSON
		}
		encoded, err := marshalJSONNumber(value)
		if err != nil {
			return nil, err
		}
		raw = encoded
	case uint, uint8, uint16, uint32, uint64:
		encoded, err := marshalJSONNumber(value)
		if err != nil {
			return nil, err
		}
		raw = encoded
	case float32:
		parsed := float64(typed)
		if math.IsNaN(parsed) || math.IsInf(parsed, 0) || parsed < 0 || math.Trunc(parsed) != parsed {
			return nil, pii.ErrUnsupportedJSON
		}
		encoded, err := marshalJSONNumber(value)
		if err != nil {
			return nil, err
		}
		raw = encoded
	case float64:
		if math.IsNaN(typed) || math.IsInf(typed, 0) || typed < 0 || math.Trunc(typed) != typed {
			return nil, pii.ErrUnsupportedJSON
		}
		encoded, err := marshalJSONNumber(value)
		if err != nil {
			return nil, err
		}
		raw = encoded
	default:
		return nil, pii.ErrUnsupportedJSON
	}
	if err := protectNumber(ctx, turn, raw); err != nil {
		return nil, err
	}
	return value, nil
}

func cloneSchemaStructure(value any) any {
	switch typed := value.(type) {
	case []string:
		return append([]string(nil), typed...)
	case []any:
		result := make([]any, len(typed))
		for index, item := range typed {
			result[index] = cloneSchemaStructure(item)
		}
		return result
	default:
		return value
	}
}

func validateJSONSchemaType(value any) error {
	valid := func(name string) bool {
		switch name {
		case "null", "boolean", "object", "array", "number", "integer", "string":
			return true
		default:
			return false
		}
	}
	switch typed := value.(type) {
	case string:
		if valid(typed) {
			return nil
		}
	case []string:
		if len(typed) > 0 {
			for _, item := range typed {
				if !valid(item) {
					return pii.ErrUnsupportedJSON
				}
			}
			return nil
		}
	case []any:
		if len(typed) > 0 {
			for _, item := range typed {
				name, ok := item.(string)
				if !ok || !valid(name) {
					return pii.ErrUnsupportedJSON
				}
			}
			return nil
		}
	}
	return pii.ErrUnsupportedJSON
}

func protectSchemaStructure(ctx context.Context, turn *pii.Turn, value any) (any, error) {
	switch typed := value.(type) {
	case string:
		if err := validateSchemaText(ctx, turn, typed); err != nil {
			return nil, err
		}
		return typed, nil
	case json.Number:
		if err := protectNumber(ctx, turn, typed.String()); err != nil {
			return nil, err
		}
		return typed, nil
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, float32, float64:
		raw, err := marshalJSONNumber(value)
		if err != nil {
			return nil, err
		}
		if err := protectNumber(ctx, turn, raw); err != nil {
			return nil, err
		}
		return value, nil
	case bool, nil:
		return value, nil
	case map[string]any:
		result := make(map[string]any, len(typed))
		for _, key := range sortedSchemaKeys(typed) {
			if err := validateSchemaText(ctx, turn, key); err != nil {
				return nil, err
			}
			protected, err := protectSchemaStructure(ctx, turn, typed[key])
			if err != nil {
				return nil, err
			}
			result[key] = protected
		}
		return result, nil
	case map[string]string:
		result := make(map[string]string, len(typed))
		for key, item := range typed {
			if err := validateSchemaText(ctx, turn, key); err != nil {
				return nil, err
			}
			if err := validateSchemaText(ctx, turn, item); err != nil {
				return nil, err
			}
			result[key] = item
		}
		return result, nil
	case []any:
		result := make([]any, len(typed))
		for index, item := range typed {
			protected, err := protectSchemaStructure(ctx, turn, item)
			if err != nil {
				return nil, err
			}
			result[index] = protected
		}
		return result, nil
	case []string:
		for _, item := range typed {
			if err := validateSchemaText(ctx, turn, item); err != nil {
				return nil, err
			}
		}
		return append([]string(nil), typed...), nil
	default:
		return nil, pii.ErrUnsupportedJSON
	}
}

func protectSchemaValue(ctx context.Context, turn *pii.Turn, value any) (any, error) {
	switch typed := value.(type) {
	case bool:
		return typed, nil
	case map[string]any:
		return protectSchema(ctx, turn, typed)
	case map[string]string:
		converted := make(map[string]any, len(typed))
		for key, item := range typed {
			converted[key] = item
		}
		return protectSchema(ctx, turn, converted)
	case []any:
		result := make([]any, len(typed))
		for index, item := range typed {
			protected, err := protectSchemaEntry(ctx, turn, item)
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

func ProtectEvent(ctx context.Context, turn *pii.Turn, event Event) (Event, error) {
	result := event
	if event.Agent != nil {
		agent := *event.Agent
		result.Agent = &agent
	}
	result.TurnID = cloneTurnID(event.TurnID)
	result.Payload = copyEventPayload(event.Payload)
	keys := make([]string, 0, len(event.Payload))
	for key := range event.Payload {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		value := event.Payload[key]
		if (event.Type == EventAgentToolRequest && key == "args") || key == "signature" ||
			(event.providerOutput && event.Type == EventAgentToolStart && event.Payload["tool_name"] == setChatTitleToolName && key == "args") ||
			(event.preparedToolMetadata && event.Type == EventAgentToolComplete && key == "result") {
			continue
		}
		if event.Type == EventAgentToolStart && key == "args" {
			name, _ := event.Payload["tool_name"].(string)
			if args, ok := value.(map[string]any); ok && (hasNativeFilePath(name) || hasWikiCatalogControlFields(name)) {
				out := make(map[string]any, len(args))
				for _, k := range sortedSchemaKeys(args) {
					if _, control := wikiCatalogControlMinimum(name, k); control {
						continue
					}
					v := args[k]
					if isWikiCatalogTypeField(name, k) {
						if !validWikiCatalogType(v) {
							return Event{}, pii.ErrUnsupportedJSON
						}
						out[k] = v
						continue
					}
					if isNativeFilePath(name, k) {
						if _, ok := v.(string); !ok {
							return Event{}, pii.ErrUnsupportedJSON
						}
						out[k] = v
						continue
					}
					protectedKey, err := protectText(ctx, turn, k)
					if err != nil {
						return Event{}, err
					}
					_, catalogControl := wikiCatalogControlMinimum(name, protectedKey)
					if _, exists := out[protectedKey]; exists || isNativeFilePath(name, protectedKey) || catalogControl || isWikiCatalogTypeField(name, protectedKey) {
						return Event{}, pii.ErrUnsupportedJSON
					}
					protected, err := protectDataValue(ctx, turn, v)
					if err != nil {
						return Event{}, err
					}
					out[protectedKey] = protected
				}
				result.Payload[key] = out
				continue
			}
		}
		// Output cap is numeric server-owned policy, not provider text.
		if (key == "max_output_tokens" && (event.Type == EventTurnStarted || event.Type == EventAgentStarted || event.Type == EventTurnCompleted || event.Type == EventTurnFailed || event.Type == EventTurnCancelled)) || (key == "requested_max_output_tokens" && event.Type == EventAgentDone) {
			limit, ok := value.(int)
			if !ok || limit <= 0 {
				return Event{}, pii.ErrUnsupportedJSON
			}
			continue
		}
		// Reasoning effort is validated server-owned turn policy, not provider text.
		if (key == "reasoning_effort" && (event.Type == EventTurnStarted || event.Type == EventAgentStarted || event.Type == EventTurnCompleted || event.Type == EventTurnFailed || event.Type == EventTurnCancelled)) || (key == "requested_reasoning_effort" && event.Type == EventAgentDone) {
			effort, ok := value.(string)
			if !ok || effort == "" {
				return Event{}, pii.ErrUnsupportedJSON
			}
			if _, err := usage.WithReasoningEffort(ctx, effort); err != nil {
				return Event{}, pii.ErrUnsupportedJSON
			}
			continue
		}
		if key == "turn_id" || key == "dictionary_revision" || key == "anonymize" || key == "usage" || key == "cost" || key == "chat_usage" || key == "chat_cost" || key == "finish_reason" || key == "status" || key == "code" || key == "reason" || key == "call_id" || key == "tool_name" || key == "kind" || key == "is_error" || key == "duration_ms" || key == "context_tokens" || key == "threshold_tokens" || key == "window_tokens" || key == "threshold" || key == "size" || key == "parent_id" || key == "instance_id" || key == "child_instance_id" {
			result.Payload[key] = value
			continue
		}
		textField := (event.Type == EventAgentTextDelta && key == "delta") ||
			(event.Type == EventAgentTextDone && key == "text")
		providerField := textField || (event.Type == EventChatTitleUpdated && key == "title") ||
			(event.Type == EventAgentDone && key == "summary") ||
			(event.Type == EventAgentContextCompacted && key == "new_context") ||
			(event.Type == EventAgentToolComplete && key == "result")
		if (event.providerOutput && providerField) ||
			(event.displayTextProvenance && foregroundPrivacyApproval(ctx, turn) && textField) {
			text, ok := value.(string)
			if !ok {
				return Event{}, pii.ErrUnsupportedJSON
			}
			if err := validateDisplayFragment(text); err != nil {
				return Event{}, err
			}
			result.Payload[key] = text
			continue
		}
		protected, err := protectDataValue(ctx, turn, value)
		if err != nil {
			return Event{}, err
		}
		result.Payload[key] = protected
	}
	if result.Agent != nil {
		name, _, err := protectTextForPurpose(ctx, turn, result.Agent.Name, true)
		if err != nil {
			return Event{}, err
		}
		result.Agent.Name = name
	}
	return result, nil
}
