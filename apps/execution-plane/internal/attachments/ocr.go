package attachments

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const ModeOCRText = "ocr_text"

const PurposeOCRText = "ocr_text"

const (
	MaxOCRSourceBytes   = 32 << 20
	MaxOCRTextBytes     = 8 << 20
	MaxOCRPollDuration  = 2 * time.Minute
	maxOCRResponseBytes = 32 << 20

	DefaultOCRPollInterval = 500 * time.Millisecond
	DefaultOCRPollAttempts = 120
	maxOCRPollInterval     = 30 * time.Second
	maxOCRPollAttempts     = 600
)

type OCRStatus string

const (
	OCRStatusPending OCRStatus = "pending"
	OCRStatusReady   OCRStatus = "ready"
	OCRStatusFailed  OCRStatus = "failed"
)

type OCRText struct {
	InputID      string
	AttachmentID string
	Revision     int64
	SHA256       string
	Bytes        int64
	TurnID       string
	Status       OCRStatus
	Text         string
}

type OCRPollPolicy struct {
	Interval    time.Duration
	MaxAttempts int
}

func DefaultOCRPollPolicy() OCRPollPolicy {
	policy := OCRPollPolicy{Interval: DefaultOCRPollInterval, MaxAttempts: DefaultOCRPollAttempts}
	if raw := strings.TrimSpace(os.Getenv("CHAT_PROTECTED_OCR_POLL_INTERVAL")); raw != "" {
		if interval, err := time.ParseDuration(raw); err == nil && interval > 0 && interval <= maxOCRPollInterval {
			policy.Interval = interval
		}
	}
	if raw := strings.TrimSpace(os.Getenv("CHAT_PROTECTED_OCR_POLL_ATTEMPTS")); raw != "" {
		if attempts, err := strconv.Atoi(raw); err == nil && attempts >= 1 && attempts <= maxOCRPollAttempts {
			policy.MaxAttempts = attempts
		}
	}
	return policy
}

func (p OCRPollPolicy) normalized() OCRPollPolicy {
	if p.Interval <= 0 || p.Interval > maxOCRPollInterval {
		p.Interval = DefaultOCRPollInterval
	}
	if p.MaxAttempts < 1 || p.MaxAttempts > maxOCRPollAttempts {
		p.MaxAttempts = DefaultOCRPollAttempts
	}
	return p
}

func IsOCRTextMode(mode string) bool {
	return strings.EqualFold(strings.TrimSpace(mode), ModeOCRText)
}

func HasOCRText(manifest []Manifest) bool {
	for _, entry := range manifest {
		if IsOCRTextMode(entry.Mode) {
			return true
		}
	}
	return false
}

func AllOCRText(manifest []Manifest) bool {
	for _, entry := range manifest {
		if !IsOCRTextMode(entry.Mode) {
			return false
		}
	}
	return true
}

func OCRAttachmentsEnabled() bool {
	return ProtectedOCREnabled() && os.Getenv("CHAT_ATTACHMENTS_ENABLED") == "true"
}

func ProtectedOCREnabled() bool {
	return os.Getenv("CHAT_PROTECTED_OCR_ATTACHMENTS_ENABLED") == "true"
}

type ocrContentPayload struct {
	InputID      string `json:"input_id"`
	AttachmentID string `json:"attachment_id"`
	Revision     int64  `json:"revision"`
	SHA256       string `json:"sha256"`
	Bytes        int64  `json:"bytes"`
	Purpose      string `json:"purpose"`
	TurnID       string `json:"turn_id"`
	ClaimToken   string `json:"claim_token"`
	Fence        int64  `json:"fence"`
}

type ocrResponseData struct {
	Status       string          `json:"status"`
	InputID      string          `json:"input_id"`
	AttachmentID string          `json:"attachment_id"`
	Revision     int64           `json:"revision"`
	SHA256       string          `json:"sha256"`
	Bytes        int64           `json:"bytes"`
	TurnID       string          `json:"turn_id"`
	Text         json.RawMessage `json:"text"`
}

func (c *Client) OCRContent(ctx context.Context, request ContentRequest) (OCRText, error) {
	var result OCRText
	if c.Token == "" {
		return result, &Error{Status: http.StatusServiceUnavailable, Code: "attachment_service_unavailable"}
	}
	if err := request.ValidateOCR(); err != nil {
		return result, err
	}
	payload, err := json.Marshal(struct {
		ProjectID   string            `json:"project_id"`
		APIKeyID    string            `json:"api_key_id"`
		WorkspaceID string            `json:"workspace_id"`
		ChatID      string            `json:"chat_id"`
		Content     ocrContentPayload `json:"content"`
	}{
		ProjectID:   request.ProjectID,
		APIKeyID:    request.APIKeyID,
		WorkspaceID: request.WorkspaceID,
		ChatID:      request.ChatID,
		Content: ocrContentPayload{
			InputID:      request.InputID,
			AttachmentID: request.AttachmentID,
			Revision:     request.Revision,
			SHA256:       request.SHA256,
			Bytes:        request.Bytes,
			Purpose:      PurposeOCRText,
			TurnID:       request.TurnID,
			ClaimToken:   request.ClaimToken,
			Fence:        request.Fence,
		},
	})
	if err != nil {
		return result, err
	}
	data, status, err := c.post(ctx, payload, maxOCRResponseBytes)
	if err != nil {
		return result, err
	}
	invalid := &Error{Status: http.StatusServiceUnavailable, Code: "attachment_response_invalid"}
	if !utf8.Valid(data) {
		return result, invalid
	}
	if status != http.StatusOK {
		var envelope struct {
			Error struct {
				Code string `json:"code"`
				Type string `json:"type"`
			} `json:"error"`
		}
		if json.Unmarshal(data, &envelope) != nil {
			return result, invalid
		}
		return result, responseError(status, envelope.Error.Code, envelope.Error.Type)
	}
	var raw json.RawMessage
	if !decodeOCRFields(data, map[string]any{"data": &raw}) || len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return result, invalid
	}
	decoded, err := decodeOCRData(raw)
	if err != nil {
		return result, err
	}
	return validateOCRData(request, decoded)
}

func (c *Client) ResolveOCRText(ctx context.Context, request ContentRequest, policy OCRPollPolicy) (OCRText, error) {
	policy = policy.normalized()
	ctx, cancel := context.WithTimeout(ctx, MaxOCRPollDuration)
	defer cancel()
	var result OCRText
	for attempt := 0; attempt < policy.MaxAttempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		current, err := c.OCRContent(ctx, request)
		if ctx.Err() != nil {
			return result, ctx.Err()
		}
		if err != nil {
			return result, err
		}
		switch current.Status {
		case OCRStatusReady:
			return current, nil
		case OCRStatusFailed:
			return result, &Error{Status: http.StatusServiceUnavailable, Code: "attachment_ocr_failed"}
		case OCRStatusPending:
		default:
			return result, &Error{Status: http.StatusServiceUnavailable, Code: "attachment_ocr_response_invalid"}
		}
		if attempt == policy.MaxAttempts-1 {
			break
		}
		if err := waitOCRPoll(ctx, policy.Interval); err != nil {
			return result, err
		}
	}
	return result, &Error{Status: http.StatusServiceUnavailable, Code: "attachment_ocr_pending_timeout"}
}

func waitOCRPoll(ctx context.Context, interval time.Duration) error {
	timer := time.NewTimer(interval)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (request ContentRequest) ValidateOCR() error {
	if request.ProjectID == "" || request.APIKeyID == "" || request.WorkspaceID == "" || request.ChatID == "" || request.InputID == "" || request.AttachmentID == "" || request.Revision < 1 || request.Bytes < 1 || request.Bytes > MaxOCRSourceBytes || len(request.SHA256) != 64 || strings.ToLower(request.SHA256) != request.SHA256 {
		return ErrAttributionMismatch
	}
	if _, err := hex.DecodeString(request.SHA256); err != nil {
		return ErrAttributionMismatch
	}
	if request.TurnID == "" || len(request.TurnID) > 80 || request.ClaimToken == "" || len(request.ClaimToken) > 80 || request.Fence < 1 {
		return &Error{Status: http.StatusUnprocessableEntity, Code: "attachment_ocr_claim_invalid"}
	}
	return nil
}

func decodeOCRData(raw json.RawMessage) (ocrResponseData, error) {
	var decoded ocrResponseData
	fields := map[string]any{
		"status": &decoded.Status, "input_id": &decoded.InputID, "attachment_id": &decoded.AttachmentID,
		"revision": &decoded.Revision, "sha256": &decoded.SHA256, "bytes": &decoded.Bytes,
		"turn_id": &decoded.TurnID, "text": &decoded.Text,
	}
	if !decodeOCRFields(raw, fields) {
		return decoded, &Error{Status: http.StatusServiceUnavailable, Code: "attachment_ocr_response_invalid"}
	}
	return decoded, nil
}

func decodeOCRFields(raw []byte, fields map[string]any) bool {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	if token, err := decoder.Token(); err != nil || token != json.Delim('{') {
		return false
	}
	for decoder.More() {
		token, err := decoder.Token()
		key, ok := token.(string)
		target, known := fields[key]
		if err != nil || !ok || !known || decoder.Decode(target) != nil {
			return false
		}
		delete(fields, key)
	}
	if token, err := decoder.Token(); err != nil || token != json.Delim('}') {
		return false
	}
	_, err := decoder.Token()
	return err == io.EOF
}

func validateOCRData(request ContentRequest, decoded ocrResponseData) (OCRText, error) {
	var result OCRText
	status := OCRStatus(decoded.Status)
	switch status {
	case OCRStatusPending, OCRStatusReady, OCRStatusFailed:
	default:
		return result, &Error{Status: http.StatusServiceUnavailable, Code: "attachment_ocr_response_invalid"}
	}
	resolved := OCRText{InputID: decoded.InputID, AttachmentID: decoded.AttachmentID, Revision: decoded.Revision, SHA256: decoded.SHA256, Bytes: decoded.Bytes, TurnID: decoded.TurnID, Status: status}
	if !resolved.matches(request) {
		return result, &Error{Status: http.StatusServiceUnavailable, Code: "attachment_ocr_identity_mismatch"}
	}
	if status == OCRStatusReady {
		if json.Unmarshal(decoded.Text, &resolved.Text) != nil || !resolved.validText() {
			return result, &Error{Status: http.StatusServiceUnavailable, Code: "attachment_ocr_response_invalid"}
		}
	} else if decoded.Text != nil {
		return result, &Error{Status: http.StatusServiceUnavailable, Code: "attachment_ocr_response_invalid"}
	}
	return resolved, nil
}

func (result OCRText) matches(request ContentRequest) bool {
	return result.InputID == request.InputID && result.AttachmentID == request.AttachmentID && result.Revision == request.Revision && result.SHA256 == request.SHA256 && result.Bytes == request.Bytes && result.TurnID == request.TurnID
}

func (result OCRText) validText() bool {
	return len(result.Text) <= MaxOCRTextBytes && utf8.ValidString(result.Text) && strings.TrimSpace(result.Text) != ""
}

func (result OCRText) ReadyFor(request ContentRequest) bool {
	return result.Status == OCRStatusReady && result.matches(request) && result.validText()
}
