package orchestrator

import (
	"reflect"
	"strings"
	"testing"
)

var automaticTokenBoundKeys = map[string]bool{
	"max_tokens":            true,
	"max_completion_tokens": true,
	"max_output_tokens":     true,
	"maxtokens":             true,
	"maxcompletiontokens":   true,
	"maxoutputtokens":       true,
}

func assertNoAutomaticTokenBounds(t *testing.T, wire map[string]any) {
	t.Helper()
	assertValueHasNoAutomaticTokenBounds(t, wire, "request")
	provider, ok := wire["provider"].(map[string]any)
	if !ok {
		return
	}
	if _, ok := provider["options"]; ok {
		t.Fatalf("provider.options must be absent: %v", provider["options"])
	}
}

func assertValueHasNoAutomaticTokenBounds(t *testing.T, value any, path string) {
	t.Helper()
	switch typed := value.(type) {
	case map[string]any:
		for key, nested := range typed {
			if automaticTokenBoundKeys[strings.ToLower(key)] {
				t.Fatalf("automatic token bound %s.%s = %v", path, key, nested)
			}
			assertValueHasNoAutomaticTokenBounds(t, nested, path+"."+key)
		}
	case []any:
		for index, nested := range typed {
			assertValueHasNoAutomaticTokenBounds(t, nested, path+"["+strconvItoa(index)+"]")
		}
	}
}

func strconvItoa(value int) string {
	if value == 0 {
		return "0"
	}
	digits := ""
	for value > 0 {
		digit := value % 10
		digits = string(rune('0'+digit)) + digits
		value /= 10
	}
	return digits
}

func assertWirePreservesExactMessagesAndTools(t *testing.T, wire map[string]any, messages []Message, tools []Tool) {
	t.Helper()
	encodedMessages, ok := wire["messages"].([]any)
	if !ok || len(encodedMessages) != len(messages) {
		t.Fatalf("wire messages = %v, want %d exact messages", wire["messages"], len(messages))
	}
	for index, want := range messages {
		got, ok := encodedMessages[index].(map[string]any)
		if !ok {
			t.Fatalf("wire message %d = %v", index, encodedMessages[index])
		}
		if got["role"] != want.Role || got["content"] != want.Content {
			t.Fatalf("wire message %d = %v, want role %q content %q", index, got, want.Role, want.Content)
		}
		if want.ToolCallID == "" {
			if _, ok := got["tool_call_id"]; ok {
				t.Fatalf("wire message %d carries tool_call_id %v", index, got["tool_call_id"])
			}
		} else if got["tool_call_id"] != want.ToolCallID {
			t.Fatalf("wire message %d tool_call_id = %v, want %q", index, got["tool_call_id"], want.ToolCallID)
		}
		if len(want.ToolCalls) == 0 {
			if _, ok := got["tool_calls"]; ok {
				t.Fatalf("wire message %d carries tool_calls %v", index, got["tool_calls"])
			}
			continue
		}
		encodedCalls, ok := got["tool_calls"].([]any)
		if !ok || len(encodedCalls) != len(want.ToolCalls) {
			t.Fatalf("wire message %d tool_calls = %v, want %d", index, got["tool_calls"], len(want.ToolCalls))
		}
		for callIndex, call := range want.ToolCalls {
			encodedCall, ok := encodedCalls[callIndex].(map[string]any)
			if !ok || encodedCall["id"] != call.ID || encodedCall["type"] != "function" {
				t.Fatalf("wire message %d tool_call %d = %v, want id %q and type function", index, callIndex, encodedCalls[callIndex], call.ID)
			}
			function, ok := encodedCall["function"].(map[string]any)
			if !ok || function["name"] != call.Name || function["arguments"] != call.Arguments {
				t.Fatalf("wire message %d tool_call %d function = %v, want name %q arguments %q", index, callIndex, encodedCall["function"], call.Name, call.Arguments)
			}
		}
	}
	if len(tools) == 0 {
		if _, ok := wire["tools"]; ok {
			t.Fatalf("wire tools = %v, want omitted", wire["tools"])
		}
		return
	}
	encodedTools, ok := wire["tools"].([]any)
	if !ok || len(encodedTools) != len(tools) {
		t.Fatalf("wire tools = %v, want %d exact tools", wire["tools"], len(tools))
	}
	for index, want := range tools {
		got, ok := encodedTools[index].(map[string]any)
		if !ok || got["type"] != "function" {
			t.Fatalf("wire tool %d = %v, want function", index, encodedTools[index])
		}
		function, ok := got["function"].(map[string]any)
		if !ok || function["name"] != want.Name {
			t.Fatalf("wire tool %d function = %v, want name %q", index, got["function"], want.Name)
		}
		if want.Description == "" {
			if _, ok := function["description"]; ok {
				t.Fatalf("wire tool %d carries description %v", index, function["description"])
			}
		} else if function["description"] != want.Description {
			t.Fatalf("wire tool %d description = %v, want %q", index, function["description"], want.Description)
		}
		if len(want.Parameters) == 0 {
			if _, ok := function["parameters"]; ok {
				t.Fatalf("wire tool %d carries parameters %v", index, function["parameters"])
			}
		} else if !reflect.DeepEqual(function["parameters"], want.Parameters) {
			t.Fatalf("wire tool %d parameters = %v, want %v", index, function["parameters"], want.Parameters)
		}
	}
}
