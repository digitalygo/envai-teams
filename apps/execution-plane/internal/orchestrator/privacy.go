package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/url"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
)

var ErrPrivacyBoundary = pii.ErrPrivacyBoundary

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
	protectedMessages, protectedTools, err := p.protectRequest(ctx, messages, tools)
	if err != nil {
		return ProviderResponse{}, PrivacyBoundaryError(err)
	}
	result, err := p.provider.Chat(ctx, model, protectedMessages, protectedTools)
	if err != nil {
		result.Message = AssistantMessage{}
		return result, privacyProviderError(ctx, err)
	}
	result.Message, err = protectAssistantMessage(ctx, p.turn, result.Message)
	if err != nil {
		logAssistantProtectionFailure(err)
		return result, PrivacyBoundaryError(err)
	}
	return result, nil
}

func (p *privacyStreamingProvider) ChatStream(ctx context.Context, model string, messages []Message, tools []Tool, onDelta func(string) error) (ProviderResponse, error) {
	protectedMessages, protectedTools, err := p.protectRequest(ctx, messages, tools)
	if err != nil {
		return ProviderResponse{}, PrivacyBoundaryError(err)
	}
	result, err := p.stream.ChatStream(ctx, model, protectedMessages, protectedTools, onDelta)
	if err != nil {
		result.Message = AssistantMessage{}
		return result, privacyProviderError(ctx, err)
	}
	result.Message, err = protectAssistantMessage(ctx, p.turn, result.Message)
	if err != nil {
		logAssistantProtectionFailure(err)
		return result, PrivacyBoundaryError(err)
	}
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
		protected, err := ProtectMessage(ctx, p.turn, message)
		if err != nil {
			return nil, nil, err
		}
		protectedMessages[index] = protected
	}
	protectedTools := make([]Tool, len(tools))
	for index, tool := range tools {
		protectedTools[index] = tool
		description, err := protectText(ctx, p.turn, tool.Description)
		if err != nil {
			return nil, nil, err
		}
		protectedTools[index].Description = description
		if tool.Parameters != nil {
			parameters, err := protectToolParameters(ctx, p.turn, tool)
			if err != nil {
				return nil, nil, err
			}
			protectedTools[index].Parameters = parameters
		}
	}
	requestBytes, err := json.Marshal(struct {
		Messages []Message `json:"messages"`
		Tools    []Tool    `json:"tools"`
	}{protectedMessages, protectedTools})
	if err != nil {
		return nil, nil, pii.ErrUnsupportedJSON
	}
	if len(requestBytes) > pii.MaxRequestBytes {
		return nil, nil, pii.ErrRequestTooLarge
	}
	return protectedMessages, protectedTools, nil
}

func ProtectMessage(ctx context.Context, turn *pii.Turn, message Message) (Message, error) {
	if len(message.Files) > 0 {
		return Message{}, pii.ErrUnsupportedJSON
	}
	content, err := protectText(ctx, turn, message.Content)
	if err != nil {
		return Message{}, err
	}
	if err := validateSchemaText(ctx, turn, message.ToolCallID); err != nil {
		return Message{}, err
	}
	message.Content = content
	message.ToolCalls = append([]ToolCall(nil), message.ToolCalls...)
	for index, call := range message.ToolCalls {
		if err := validateSchemaText(ctx, turn, call.ID); err != nil {
			return Message{}, err
		}
		if err := validateSchemaText(ctx, turn, call.Name); err != nil {
			return Message{}, err
		}
		protected, err := protectToolCallArguments(ctx, turn, call)
		if err != nil {
			return Message{}, err
		}
		message.ToolCalls[index] = protected
	}
	return message, nil
}

func protectAssistantMessage(ctx context.Context, turn *pii.Turn, message AssistantMessage) (AssistantMessage, error) {
	protected, err := ProtectMessage(ctx, turn, Message{Content: message.Content, ToolCalls: message.ToolCalls})
	if err != nil {
		return AssistantMessage{}, err
	}
	message.Content = protected.Content
	message.ToolCalls = protected.ToolCalls
	return message, nil
}

func logAssistantProtectionFailure(err error) {
	log.Printf("pii_protection_failed stage=assistant_response reason=%s", privacyProtectionFailureReason(err))
}

func privacyProtectionFailureReason(err error) string {
	switch {
	case errors.Is(err, pii.ErrPlaceholder):
		return "placeholder_conflict"
	case errors.Is(err, pii.ErrObserver):
		return "dictionary_observer"
	case errors.Is(err, pii.ErrClaim), errors.Is(err, pii.ErrInvalidClaim):
		return "dictionary_claim"
	case errors.Is(err, pii.ErrRevision), errors.Is(err, pii.ErrDictionaryConflict), errors.Is(err, pii.ErrForkConflict):
		return "dictionary_revision"
	case errors.Is(err, pii.ErrCorrupt), errors.Is(err, pii.ErrInvalidDictionary), errors.Is(err, pii.ErrInvalidKey), errors.Is(err, pii.ErrDictionaryLimit):
		return "dictionary_corrupt"
	case errors.Is(err, context.DeadlineExceeded):
		return "analyzer_timeout"
	case errors.Is(err, pii.ErrBusy):
		return "analyzer_busy"
	case errors.Is(err, pii.ErrUnavailable), errors.Is(err, pii.ErrTransport), errors.Is(err, pii.ErrStatus), errors.Is(err, pii.ErrUnauthorized), errors.Is(err, pii.ErrPinnedTransportRequired):
		return "analyzer_unavailable"
	case errors.Is(err, pii.ErrInvalidResponse), errors.Is(err, pii.ErrResponseTooLarge):
		return "invalid_response"
	case errors.Is(err, pii.ErrUnsupportedJSON):
		return "unsupported_json"
	case errors.Is(err, pii.ErrInvalidText):
		return "invalid_text"
	case errors.Is(err, pii.ErrRequestTooLarge):
		return "analyzer_request_too_large"
	default:
		return "unknown"
	}
}

func protectToolCallArguments(ctx context.Context, turn *pii.Turn, call ToolCall) (ToolCall, error) {
	if strings.TrimSpace(call.Arguments) == "" {
		return ToolCall{}, pii.ErrUnsupportedJSON
	}
	value, err := decodeJSONValue(call.Arguments)
	if err != nil {
		return ToolCall{}, pii.ErrUnsupportedJSON
	}
	object, ok := value.(map[string]any)
	if !ok {
		return ToolCall{}, pii.ErrUnsupportedJSON
	}
	protected, err := protectDataValue(ctx, turn, object)
	if err != nil {
		return ToolCall{}, err
	}
	encoded, err := json.Marshal(protected)
	if err != nil {
		return ToolCall{}, pii.ErrUnsupportedJSON
	}
	call.Arguments = string(encoded)
	return call, nil
}

func resolveLocalToolReferences(turn *pii.Turn, call ToolCall) (ToolCall, error) {
	fields, ok := map[string][]string{
		"read":                    {"path"},
		"list":                    {"path"},
		"stat":                    {"path"},
		"write":                   {"path"},
		"wiki_read":               {"page"},
		"wiki_write":              {"page"},
		"skill_read":              {"name"},
		"wiki_read_source":        {"file_id", "path"},
		"wiki_confirm_inbox_file": {"path"},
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
	if !utf8.ValidString(value) {
		return "", pii.ErrInvalidText
	}
	if strings.TrimSpace(value) == "" {
		return value, nil
	}
	if pii.ContainsDataURI(value) {
		return "", pii.ErrUnsupportedJSON
	}
	if len(value) >= 128 && isBase64Value(value) {
		return "", pii.ErrUnsupportedJSON
	}
	return turn.Text(ctx, value)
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
	switch typed := value.(type) {
	case nil, bool:
		return value, nil
	case string:
		return protectText(ctx, turn, typed)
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
	case []any:
		result := make([]any, len(typed))
		for index, item := range typed {
			protected, err := protectDataValue(ctx, turn, item)
			if err != nil {
				return nil, err
			}
			result[index] = protected
		}
		return result, nil
	case map[string]any:
		result := make(map[string]any, len(typed))
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			protectedKey, err := protectText(ctx, turn, key)
			if err != nil {
				return nil, err
			}
			if _, exists := result[protectedKey]; exists {
				return nil, pii.ErrUnsupportedJSON
			}
			protectedValue, err := protectDataValue(ctx, turn, typed[key])
			if err != nil {
				return nil, err
			}
			result[protectedKey] = protectedValue
		}
		return result, nil
	case map[string]string:
		result := make(map[string]string, len(typed))
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			protectedKey, err := protectText(ctx, turn, key)
			if err != nil {
				return nil, err
			}
			if _, exists := result[protectedKey]; exists {
				return nil, pii.ErrUnsupportedJSON
			}
			protectedValue, err := protectText(ctx, turn, typed[key])
			if err != nil {
				return nil, err
			}
			result[protectedKey] = protectedValue
		}
		return result, nil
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
	default:
		return nil, pii.ErrUnsupportedJSON
	}
}

func protectNumber(ctx context.Context, turn *pii.Turn, number string) error {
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

func marshalJSONNumber(value any) (string, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", pii.ErrUnsupportedJSON
	}
	return string(encoded), nil
}

func protectToolParameters(ctx context.Context, turn *pii.Turn, tool Tool) (map[string]any, error) {
	if isCanonicalSetChatTitleSchema(tool) {
		return protectCanonicalSetChatTitleSchema(ctx, turn, tool.Parameters)
	}
	return protectSchema(ctx, turn, tool.Parameters)
}

func isCanonicalSetChatTitleSchema(tool Tool) bool {
	if !tool.canonicalSetChatTitle || tool.Kind != ToolKindServer || tool.Name != setChatTitleToolName {
		return false
	}
	if len(tool.Parameters) != 4 {
		return false
	}
	if schemaType, ok := tool.Parameters["type"].(string); !ok || schemaType != "object" {
		return false
	}
	if additional, ok := tool.Parameters["additionalProperties"].(bool); !ok || additional {
		return false
	}
	required, ok := tool.Parameters["required"].([]string)
	if !ok || len(required) != 1 || required[0] != "title" {
		return false
	}
	props, ok := tool.Parameters["properties"].(map[string]any)
	if !ok || len(props) != 1 {
		return false
	}
	titleSchema, ok := props["title"].(map[string]any)
	if !ok || len(titleSchema) != 4 {
		return false
	}
	if titleType, ok := titleSchema["type"].(string); !ok || titleType != "string" {
		return false
	}
	if minLen, ok := titleSchema["minLength"].(int); !ok || minLen != 1 {
		return false
	}
	if maxLen, ok := titleSchema["maxLength"].(int); !ok || maxLen != maxChatTitleRunes {
		return false
	}
	if desc, ok := titleSchema["description"].(string); !ok || desc != setChatTitleTitleDesc {
		return false
	}
	return true
}

func protectCanonicalSetChatTitleSchema(ctx context.Context, turn *pii.Turn, schema map[string]any) (map[string]any, error) {
	if err := validateSchemaText(ctx, turn, "title"); err != nil {
		return nil, err
	}
	props := schema["properties"].(map[string]any)
	titleSchema := props["title"].(map[string]any)
	protectedDesc, err := protectText(ctx, turn, titleSchema["description"].(string))
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"type":                 "object",
		"required":             []string{"title"},
		"additionalProperties": false,
		"properties": map[string]any{
			"title": map[string]any{
				"type":        "string",
				"minLength":   1,
				"maxLength":   maxChatTitleRunes,
				"description": protectedDesc,
			},
		},
	}, nil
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

func validateSchemaText(ctx context.Context, turn *pii.Turn, text string) error {
	protected, err := protectText(ctx, turn, text)
	if err != nil {
		return err
	}
	if protected != text {
		return pii.ErrUnsupportedJSON
	}
	return nil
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
		if (event.Type == EventAgentToolRequest && key == "args") || key == "signature" {
			continue
		}
		if key == "turn_id" || key == "dictionary_revision" || key == "anonymize" || key == "usage" || key == "cost" || key == "chat_usage" || key == "chat_cost" || key == "finish_reason" || key == "status" || key == "code" || key == "reason" || key == "call_id" || key == "tool_name" || key == "kind" || key == "is_error" || key == "duration_ms" || key == "context_tokens" || key == "threshold_tokens" || key == "window_tokens" || key == "threshold" || key == "size" || key == "parent_id" || key == "instance_id" || key == "child_instance_id" {
			result.Payload[key] = value
			continue
		}
		protected, err := protectDataValue(ctx, turn, value)
		if err != nil {
			return Event{}, err
		}
		result.Payload[key] = protected
	}
	if result.Agent != nil {
		name, err := protectText(ctx, turn, result.Agent.Name)
		if err != nil {
			return Event{}, err
		}
		result.Agent.Name = name
	}
	return result, nil
}
