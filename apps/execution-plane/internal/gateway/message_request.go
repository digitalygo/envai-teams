package gateway

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"unicode/utf8"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
)

type v3MessageRequest struct {
	Message     string
	Attachments []string
	Anonymize   bool
	Dictionary  map[string]string
}

var errInvalidAnonymize = errors.New("invalid anonymize")
var errInvalidDictionary = errors.New("invalid dictionary")

func decodeV3MessageRequest(raw []byte) (v3MessageRequest, error) {
	var result v3MessageRequest
	if !utf8.Valid(raw) || !json.Valid(raw) {
		return result, errors.New("invalid request")
	}
	if err := rejectDuplicatePrivacyFields(raw); err != nil {
		return result, err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
		return result, errors.New("invalid request")
	}
	if field, exists := fields["message"]; exists {
		if err := json.Unmarshal(field, &result.Message); err != nil {
			return result, errors.New("invalid request")
		}
	}
	if field, exists := fields["attachment_ids"]; exists {
		if err := json.Unmarshal(field, &result.Attachments); err != nil {
			return result, errors.New("invalid request")
		}
	}
	if result.Attachments == nil {
		result.Attachments = []string{}
	}
	if field, exists := fields["anonymize"]; exists {
		if !bytes.Equal(field, []byte("true")) && !bytes.Equal(field, []byte("false")) {
			return result, errInvalidAnonymize
		}
		result.Anonymize = bytes.Equal(field, []byte("true"))
	}
	if field, exists := fields["dictionary"]; exists {
		mapping, err := decodeStringMapNoDuplicates(field)
		if err != nil {
			return result, errInvalidDictionary
		}
		if err = pii.ValidateDictionary(mapping); err != nil {
			return result, errInvalidDictionary
		}
		result.Dictionary = mapping
	}
	if !result.Anonymize && len(result.Dictionary) > 0 {
		return result, errInvalidDictionary
	}
	return result, nil
}

func rejectDuplicatePrivacyFields(raw []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	token, err := decoder.Token()
	if err != nil || token != json.Delim('{') {
		return nil
	}
	seen := map[string]struct{}{}
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return nil
		}
		key, ok := token.(string)
		if !ok {
			return nil
		}
		var value json.RawMessage
		if err = decoder.Decode(&value); err != nil {
			return nil
		}
		if key != "anonymize" && key != "dictionary" {
			continue
		}
		if _, exists := seen[key]; exists {
			if key == "anonymize" {
				return errInvalidAnonymize
			}
			return errInvalidDictionary
		}
		seen[key] = struct{}{}
	}
	return nil
}

func decodeStringMapNoDuplicates(raw []byte) (map[string]string, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	token, err := decoder.Token()
	if err != nil || token != json.Delim('{') {
		return nil, errInvalidDictionary
	}
	result := map[string]string{}
	for decoder.More() {
		keyToken, err := decoder.Token()
		if err != nil {
			return nil, errInvalidDictionary
		}
		key, ok := keyToken.(string)
		if !ok {
			return nil, errInvalidDictionary
		}
		if _, exists := result[key]; exists {
			return nil, errInvalidDictionary
		}
		var value any
		if err = decoder.Decode(&value); err != nil {
			return nil, errInvalidDictionary
		}
		stringValue, ok := value.(string)
		if !ok {
			return nil, errInvalidDictionary
		}
		result[key] = stringValue
	}
	if _, err = decoder.Token(); err != nil {
		return nil, errInvalidDictionary
	}
	var trailing any
	if err = decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return nil, errInvalidDictionary
	}
	return result, nil
}
