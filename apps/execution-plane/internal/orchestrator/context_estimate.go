package orchestrator

import (
	"encoding/json"
	"unicode"
)

const (
	attachmentProviderReserveTokens  = 4096
	attachmentAdmissionReserveTokens = 16384
)

const (
	messageFramingTokens      = 4
	toolCallFramingTokens     = 4
	toolDefinitionFrameTokens = 4
	asciiLettersPerToken      = 4
	asciiDigitsPerToken       = 2
	nonASCIIRunesPerToken     = 2
	wideRuneNumerator         = 3
	wideRuneDenominator       = 2
)

func estimateTextTokens(text string) int {
	var letters, digits, symbols, wide, narrow int
	for _, r := range text {
		switch {
		case r < unicode.MaxASCII:
			switch {
			case r >= '0' && r <= '9':
				digits++
			case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r == ' ', r == '\t', r == '\n', r == '\r':
				letters++
			default:
				symbols++
			}
		case isWideRune(r):
			wide++
		case unicode.Is(unicode.So, r):
			symbols++
		default:
			narrow++
		}
	}
	return ceilDiv(letters, asciiLettersPerToken) +
		ceilDiv(digits, asciiDigitsPerToken) +
		symbols +
		ceilDiv(wide*wideRuneNumerator, wideRuneDenominator) +
		ceilDiv(narrow, nonASCIIRunesPerToken)
}

func isWideRune(r rune) bool {
	switch {
	case unicode.Is(unicode.Han, r), unicode.Is(unicode.Hiragana, r), unicode.Is(unicode.Katakana, r), unicode.Is(unicode.Hangul, r):
		return true
	case r >= 0xFF00 && r <= 0xFFEF:
		return true
	default:
		return false
	}
}

func ceilDiv(value, divisor int) int {
	if value <= 0 || divisor <= 0 {
		return 0
	}
	return (value + divisor - 1) / divisor
}

func estimateMessageTokens(messages []Message) int {
	total := 0
	for _, message := range messages {
		total += messageFramingTokens + estimateTextTokens(message.Role) + estimateTextTokens(message.Content)
		if message.ToolCallID != "" {
			total += messageFramingTokens + estimateTextTokens(message.ToolCallID)
		}
		for _, call := range message.ToolCalls {
			total += toolCallFramingTokens + estimateTextTokens(call.ID) + estimateTextTokens(call.Name) + estimateTextTokens(call.Arguments)
		}
	}
	return total
}

func estimateToolDefinitionTokens(tools []Tool) (int, error) {
	if len(tools) == 0 {
		return 0, nil
	}
	definitions := make([]wireToolDef, 0, len(tools))
	for _, tool := range tools {
		definitions = append(definitions, wireToolDef{
			Type: "function",
			Function: wireToolFunction{
				Name:        tool.Name,
				Description: tool.Description,
				Parameters:  tool.Parameters,
			},
		})
	}
	raw, err := json.Marshal(definitions)
	if err != nil {
		return 0, err
	}
	return estimateTextTokens(string(raw)) + len(tools)*toolDefinitionFrameTokens, nil
}

func estimateProviderInputTokens(messages []Message, tools []Tool) (int, error) {
	definitions, err := estimateToolDefinitionTokens(tools)
	if err != nil {
		return 0, err
	}
	return estimateMessageTokens(messages) + definitions, nil
}
