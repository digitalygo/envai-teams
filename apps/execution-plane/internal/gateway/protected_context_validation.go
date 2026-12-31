package gateway

import (
	"bytes"
	"encoding/json"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/chat"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"slices"
)

func exactContextObject(raw json.RawMessage, required, optional []string) (map[string]json.RawMessage, error) {
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || fields == nil {
		return nil, chat.ErrProtectedContext
	}
	for key, value := range fields {
		if !slices.Contains(required, key) && !slices.Contains(optional, key) || bytes.Equal(value, []byte("null")) {
			return nil, chat.ErrProtectedContext
		}
	}
	for _, key := range required {
		if _, ok := fields[key]; !ok {
			return nil, chat.ErrProtectedContext
		}
	}
	return fields, nil
}

func validateProtectedContextWire(raw json.RawMessage) error {
	if _, err := clienttools.CanonicalizeJSON(raw); err != nil {
		return chat.ErrProtectedContext
	}
	fields, err := exactContextObject(raw, []string{"source_seq", "turn_id", "messages", "dictionary_revision", "receipt", "dictionary"}, nil)
	if err != nil {
		return err
	}
	var messages []json.RawMessage
	if json.Unmarshal(fields["messages"], &messages) != nil || len(messages) == 0 || len(messages) > 8192 {
		return chat.ErrProtectedContext
	}
	for _, message := range messages {
		item, err := exactContextObject(message, []string{"role", "content"}, []string{"compact", "attachment", "tool_calls", "tool_call_id"})
		if err != nil {
			return err
		}
		if calls, ok := item["tool_calls"]; ok {
			var entries []json.RawMessage
			if json.Unmarshal(calls, &entries) != nil {
				return chat.ErrProtectedContext
			}
			for _, entry := range entries {
				if _, err = exactContextObject(entry, []string{"id", "name", "arguments"}, nil); err != nil {
					return err
				}
			}
		}
	}
	if _, err = decodeStringMapNoDuplicates(fields["dictionary"]); err != nil {
		return chat.ErrProtectedContext
	}
	return nil
}
