package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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
		return ProviderResponse{}, errors.New("provider request failed")
	}
	result.Message, err = protectAssistantMessage(ctx, p.turn, result.Message)
	if err != nil {
		return ProviderResponse{}, PrivacyBoundaryError(err)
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
		return ProviderResponse{}, errors.New("provider request failed")
	}
	result.Message, err = protectAssistantMessage(ctx, p.turn, result.Message)
	if err != nil {
		return ProviderResponse{}, PrivacyBoundaryError(err)
	}
	return result, nil
}

func (p *privacyProvider) protectRequest(ctx context.Context, messages []Message, tools []Tool) ([]Message, []Tool, error) {
	protectedMessages := make([]Message, len(messages))
	for index, message := range messages {
		protectedMessages[index] = message
		content, err := protectText(ctx, p.turn, message.Content)
		if err != nil {
			return nil, nil, err
		}
		protectedMessages[index].Content = content
		if len(message.ToolCalls) > 0 {
			protectedMessages[index].ToolCalls = make([]ToolCall, len(message.ToolCalls))
			for callIndex, call := range message.ToolCalls {
				protected, err := protectToolCallArguments(ctx, p.turn, call)
				if err != nil {
					return nil, nil, err
				}
				protectedMessages[index].ToolCalls[callIndex] = protected
			}
		}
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
			parameters, err := protectSchema(ctx, p.turn, tool.Parameters)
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

func protectAssistantMessage(ctx context.Context, turn *pii.Turn, message AssistantMessage) (AssistantMessage, error) {
	content, err := protectText(ctx, turn, message.Content)
	if err != nil {
		return AssistantMessage{}, err
	}
	message.Content = content
	message.ToolCalls = append([]ToolCall(nil), message.ToolCalls...)
	for index, call := range message.ToolCalls {
		protected, err := protectToolCallArguments(ctx, turn, call)
		if err != nil {
			return AssistantMessage{}, err
		}
		message.ToolCalls[index] = protected
	}
	return message, nil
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
		"wiki_read_source":        {"path"},
		"wiki_confirm_inbox_file": {"path"},
		"wiki_search_artifacts":   {"query"},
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
		if !ok {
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
	lower := strings.ToLower(strings.TrimSpace(value))
	if strings.HasPrefix(lower, "data:") && strings.Contains(lower, ";base64,") {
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
		if err := protectNumber(ctx, turn, fmt.Sprint(typed)); err != nil {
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

func protectSchema(ctx context.Context, turn *pii.Turn, schema map[string]any) (map[string]any, error) {
	result := make(map[string]any, len(schema))
	propertyNames := map[string]string{}
	if properties, ok := schema["properties"].(map[string]any); ok {
		keys := make([]string, 0, len(properties))
		for key := range properties {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			protected, err := protectText(ctx, turn, key)
			if err != nil {
				return nil, err
			}
			if _, exists := propertyNames[protected]; exists {
				return nil, pii.ErrUnsupportedJSON
			}
			propertyNames[key] = protected
		}
	}
	keys := make([]string, 0, len(schema))
	for key := range schema {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		value := schema[key]
		switch key {
		case "properties":
			properties, ok := value.(map[string]any)
			if !ok {
				return nil, pii.ErrUnsupportedJSON
			}
			protectedProperties := make(map[string]any, len(properties))
			for name, raw := range properties {
				child, ok := raw.(map[string]any)
				if !ok {
					return nil, pii.ErrUnsupportedJSON
				}
				protectedChild, err := protectSchema(ctx, turn, child)
				if err != nil {
					return nil, err
				}
				protectedProperties[propertyNames[name]] = protectedChild
			}
			result[key] = protectedProperties
		case "required":
			items := []any{}
			switch raw := value.(type) {
			case []any:
				items = raw
			case []string:
				for _, item := range raw {
					items = append(items, item)
				}
			default:
				return nil, pii.ErrUnsupportedJSON
			}
			protectedItems := make([]any, len(items))
			for index, item := range items {
				name, ok := item.(string)
				if !ok {
					return nil, pii.ErrUnsupportedJSON
				}
				if protected, ok := propertyNames[name]; ok {
					protectedItems[index] = protected
					continue
				}
				protected, err := protectText(ctx, turn, name)
				if err != nil {
					return nil, err
				}
				protectedItems[index] = protected
			}
			result[key] = protectedItems
		case "items", "contains", "not", "if", "then", "else", "allOf", "anyOf", "oneOf":
			protected, err := protectSchemaValue(ctx, turn, value)
			if err != nil {
				return nil, err
			}
			result[key] = protected
		case "$defs", "definitions", "patternProperties", "dependentSchemas":
			definitions, ok := value.(map[string]any)
			if !ok {
				return nil, pii.ErrUnsupportedJSON
			}
			protectedDefinitions := make(map[string]any, len(definitions))
			for name, raw := range definitions {
				protectedName, err := protectText(ctx, turn, name)
				if err != nil || protectedName != name {
					return nil, pii.ErrUnsupportedJSON
				}
				child, ok := raw.(map[string]any)
				if !ok {
					return nil, pii.ErrUnsupportedJSON
				}
				protectedChild, err := protectSchema(ctx, turn, child)
				if err != nil {
					return nil, err
				}
				protectedDefinitions[name] = protectedChild
			}
			result[key] = protectedDefinitions
		case "type", "format", "$schema", "$id", "$ref", "pattern", "contentEncoding", "contentMediaType":
			result[key] = value
		default:
			protectedKey, err := protectText(ctx, turn, key)
			if err != nil {
				return nil, err
			}
			protectedValue, err := protectSchemaValue(ctx, turn, value)
			if err != nil {
				return nil, err
			}
			if _, exists := result[protectedKey]; exists {
				return nil, pii.ErrUnsupportedJSON
			}
			result[protectedKey] = protectedValue
		}
	}
	return result, nil
}

func protectSchemaValue(ctx context.Context, turn *pii.Turn, value any) (any, error) {
	switch typed := value.(type) {
	case map[string]any:
		return protectSchema(ctx, turn, typed)
	case map[string]string:
		converted := make(map[string]any, len(typed))
		for key, item := range typed {
			converted[key] = item
		}
		return protectSchema(ctx, turn, converted)
	case []string:
		items := make([]any, len(typed))
		for index, item := range typed {
			items[index] = item
		}
		return protectSchemaValue(ctx, turn, items)
	case []any:
		result := make([]any, len(typed))
		for index, item := range typed {
			protected, err := protectSchemaValue(ctx, turn, item)
			if err != nil {
				return nil, err
			}
			result[index] = protected
		}
		return result, nil
	case string:
		return protectText(ctx, turn, typed)
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, float32, float64, json.Number, bool, nil:
		return value, nil
	default:
		return nil, fmt.Errorf("%w: schema value", pii.ErrUnsupportedJSON)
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
		if key == "turn_id" || key == "dictionary_revision" || key == "anonymize" || key == "usage" || key == "cost" || key == "chat_usage" || key == "chat_cost" || key == "finish_reason" || key == "status" || key == "code" || key == "reason" || key == "call_id" || key == "tool_name" || key == "kind" || key == "is_error" || key == "duration_ms" || key == "context_tokens" || key == "threshold_tokens" || key == "window_tokens" || key == "threshold" || key == "size" || key == "parent_id" || key == "instance_id" || key == "child_instance_id" || key == "signature" {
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
