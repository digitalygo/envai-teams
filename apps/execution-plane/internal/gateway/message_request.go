package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/chat"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

var errMalformedMessageRequest = errors.New("malformed message request")
var errInvalidMessageModel = errors.New("invalid message model")
var errInvalidContextSummary = errors.New("invalid summary context")
var errInvalidContextDigest = errors.New("invalid context digest")
var errInvalidMaxOutputTokens = errors.New("invalid max_output_tokens")
var errInvalidReasoningEffort = errors.New("invalid reasoning effort")
var errInvalidAnonymize = errors.New("invalid anonymize")
var errInvalidDictionary = errors.New("invalid dictionary")

type messageRequest struct {
	Message           string
	Attachments       []string
	StrictModel       bool
	Model             string
	ModelSet          bool
	ReasoningEffort   string
	ContextSummary    bool
	ContextDigest     string
	MaxOutputTokens   int
	ToolPIIFields     map[string]clienttools.PIISelection
	ClientTurnContext *orchestrator.ClientTurnContext
}

type rawMessageRequest struct {
	Message         string          `json:"message"`
	Attachments     []string        `json:"attachment_ids"`
	StrictModel     json.RawMessage `json:"strict_model"`
	Model           json.RawMessage `json:"model"`
	ReasoningEffort json.RawMessage `json:"reasoning_effort"`
	ContextSummary  json.RawMessage `json:"context_summary"`
	ContextDigest   json.RawMessage `json:"context_digest"`
	MaxOutputTokens json.RawMessage `json:"max_output_tokens"`
}

type v3MessageRequest struct {
	Message           string
	Attachments       []string
	StrictModel       bool
	Model             string
	ModelSet          bool
	ReasoningEffort   string
	ContextSummary    bool
	ContextDigest     string
	MaxOutputTokens   int
	Anonymize         bool
	Dictionary        map[string]string
	ProtectedContext  *chat.ProtectedContext
	ResumeAfterSeq    *int64
	ToolPIIFields     map[string]clienttools.PIISelection
	ClientTurnContext *orchestrator.ClientTurnContext
}

func decodeMessageRequest(body io.Reader) (messageRequest, error) {
	decoder := json.NewDecoder(body)
	var raw rawMessageRequest
	if err := decoder.Decode(&raw); err != nil {
		return messageRequest{}, errMalformedMessageRequest
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return messageRequest{}, errMalformedMessageRequest
	}
	request := messageRequest{Message: raw.Message, Attachments: raw.Attachments}
	if len(raw.StrictModel) > 0 && string(raw.StrictModel) != "null" {
		if err := json.Unmarshal(raw.StrictModel, &request.StrictModel); err != nil {
			return messageRequest{}, errMalformedMessageRequest
		}
	}
	if len(raw.Model) > 0 {
		request.ModelSet = true
		if string(raw.Model) == "null" {
			return messageRequest{}, errInvalidMessageModel
		}
		if err := json.Unmarshal(raw.Model, &request.Model); err != nil || request.Model == "" || strings.TrimSpace(request.Model) != request.Model {
			return messageRequest{}, errInvalidMessageModel
		}
	}
	if len(raw.ReasoningEffort) > 0 {
		if !request.ModelSet || json.Unmarshal(raw.ReasoningEffort, &request.ReasoningEffort) != nil || request.ReasoningEffort == "" {
			return messageRequest{}, errInvalidReasoningEffort
		}
		if _, err := usage.WithReasoningEffort(context.Background(), request.ReasoningEffort); err != nil {
			return messageRequest{}, errInvalidReasoningEffort
		}
	}
	if len(raw.ContextSummary) > 0 {
		if !request.ModelSet || string(raw.ContextSummary) != "true" {
			return messageRequest{}, errInvalidContextSummary
		}
		request.ContextSummary = true
	}
	if len(raw.ContextDigest) > 0 {
		if !request.ModelSet || json.Unmarshal(raw.ContextDigest, &request.ContextDigest) != nil || !chat.ValidContextDigest(request.ContextDigest) {
			return messageRequest{}, errInvalidContextDigest
		}
	}
	if len(raw.MaxOutputTokens) > 0 {
		if !request.ModelSet || json.Unmarshal(raw.MaxOutputTokens, &request.MaxOutputTokens) != nil || request.MaxOutputTokens <= 0 {
			return messageRequest{}, errInvalidMaxOutputTokens
		}
	}
	return request, nil
}

func decodeV3MessageRequest(raw []byte) (v3MessageRequest, error) {
	var result v3MessageRequest
	if !utf8.Valid(raw) || !json.Valid(raw) {
		return result, errMalformedMessageRequest
	}
	if err := rejectDuplicatePrivacyFields(raw); err != nil {
		return result, err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
		return result, errMalformedMessageRequest
	}
	for _, key := range []string{"mode", "purpose"} {
		if _, exists := fields[key]; exists {
			return result, errMalformedMessageRequest
		}
	}
	base, err := decodeMessageRequest(bytes.NewReader(raw))
	if err != nil {
		return result, err
	}
	result.Message = base.Message
	result.Attachments = base.Attachments
	if result.Attachments == nil {
		result.Attachments = []string{}
	}
	result.StrictModel = base.StrictModel
	result.Model = base.Model
	result.ModelSet = base.ModelSet
	result.ReasoningEffort = base.ReasoningEffort
	result.ContextSummary = base.ContextSummary
	result.ContextDigest = base.ContextDigest
	result.MaxOutputTokens = base.MaxOutputTokens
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
	if field, exists := fields["client_turn_context"]; exists {
		result.ClientTurnContext, err = orchestrator.DecodeClientTurnContext(field)
		if err != nil {
			return result, err
		}
	}
	if field, exists := fields["tool_pii_fields"]; exists {
		result.ToolPIIFields, err = clienttools.DecodePIISelections(field)
		if err != nil || !result.Anonymize {
			return result, clienttools.ErrInvalidPIIPolicy
		}
	}
	if field, exists := fields["protected_context"]; exists {
		if !result.Anonymize || result.ContextDigest != "" || result.ContextSummary {
			return result, chat.ErrProtectedContext
		}
		if err := validateProtectedContextWire(field); err != nil {
			return result, chat.ErrProtectedContext
		}
		decoder := json.NewDecoder(bytes.NewReader(field))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&result.ProtectedContext); err != nil || result.ProtectedContext == nil || result.ProtectedContext.Dictionary == nil {
			return result, chat.ErrProtectedContext
		}
	}
	if rawCursor, exists := fields["resume_after_seq"]; exists {
		if !result.Anonymize || json.Unmarshal(rawCursor, &result.ResumeAfterSeq) != nil || result.ResumeAfterSeq == nil || *result.ResumeAfterSeq < 0 || *result.ResumeAfterSeq > chat.MaxResumeAfterSequence || result.ProtectedContext != nil && *result.ResumeAfterSeq < result.ProtectedContext.SourceSeq {
			return result, chat.ErrProtectedContext
		}
	}
	if result.ContextSummary && (result.Anonymize || len(result.Attachments) > 0 || len(result.Dictionary) > 0 || result.ContextDigest != "") {
		return result, errInvalidContextSummary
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
		if strings.EqualFold(key, "client_turn_context") {
			if _, exists := seen[key]; exists || key != "client_turn_context" {
				return orchestrator.ErrClientTurnContext
			}
			seen[key] = struct{}{}
			continue
		}
		if strings.EqualFold(key, "reasoning_effort") && key != "reasoning_effort" {
			return errInvalidReasoningEffort
		}
		if strings.EqualFold(key, "context_summary") && key != "context_summary" {
			return errInvalidContextSummary
		}
		if strings.EqualFold(key, "context_digest") && key != "context_digest" {
			return errInvalidContextDigest
		}
		if strings.EqualFold(key, "max_output_tokens") && key != "max_output_tokens" && key != "context_digest" {
			return errInvalidMaxOutputTokens
		}
		if strings.EqualFold(key, "tool_pii_fields") && key != "tool_pii_fields" {
			return clienttools.ErrInvalidPIIPolicy
		}
		if (strings.EqualFold(key, "resume_after_seq") && key != "resume_after_seq") || strings.EqualFold(key, "protected_context") && key != "protected_context" {
			return chat.ErrProtectedContext
		}
		if key != "tool_pii_fields" && key != "resume_after_seq" && key != "protected_context" && key != "anonymize" && key != "dictionary" && key != "reasoning_effort" && key != "max_output_tokens" && key != "context_digest" && key != "context_summary" {
			continue
		}
		if _, exists := seen[key]; exists {
			if key == "tool_pii_fields" {
				return clienttools.ErrInvalidPIIPolicy
			}
			if key == "protected_context" || key == "resume_after_seq" {
				return chat.ErrProtectedContext
			}
			if key == "anonymize" {
				return errInvalidAnonymize
			}
			if key == "reasoning_effort" {
				return errInvalidReasoningEffort
			}
			if key == "context_summary" {
				return errInvalidContextSummary
			}
			if key == "context_digest" {
				return errInvalidContextDigest
			}
			if key == "max_output_tokens" {
				return errInvalidMaxOutputTokens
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
