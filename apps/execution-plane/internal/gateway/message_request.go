package gateway

import (
	"encoding/json"
	"errors"
	"io"
	"strings"
)

var errMalformedMessageRequest = errors.New("malformed message request")
var errInvalidMessageModel = errors.New("invalid message model")

type messageRequest struct {
	Message     string
	Attachments []string
	StrictModel bool
	Model       string
	ModelSet    bool
}

type rawMessageRequest struct {
	Message     string          `json:"message"`
	Attachments []string        `json:"attachment_ids"`
	StrictModel json.RawMessage `json:"strict_model"`
	Model       json.RawMessage `json:"model"`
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
	return request, nil
}
