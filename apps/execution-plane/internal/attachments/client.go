package attachments

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

var safeErrorCode = regexp.MustCompile(`^[a-z][a-z0-9_]{0,119}$`)

const maxPrepareResponseBytes = 1 << 20

const maxContentResponseBytes = 32 << 20

type Manifest struct {
	ID         string         `json:"attachment_id"`
	Name       string         `json:"original_name"`
	MIME       string         `json:"mime_type,omitempty"`
	Mode       string         `json:"mode,omitempty"`
	Revision   int64          `json:"revision"`
	SHA256     string         `json:"sha256"`
	Bytes      int64          `json:"bytes"`
	Conversion map[string]any `json:"conversion"`
}

type NativeFile struct {
	UserID       string `json:"user_id"`
	WorkspaceID  string `json:"workspace_id"`
	ChatID       string `json:"chat_id"`
	InputID      string `json:"input_id"`
	AttachmentID string `json:"attachment_id"`
	Name         string `json:"original_name"`
	MIME         string `json:"mime_type"`
	SHA256       string `json:"sha256"`
	Revision     int64  `json:"revision"`
	Bytes        int64  `json:"bytes"`
}

type Prepared struct {
	NativeTasks bool       `json:"native_tasks"`
	StrictModel bool       `json:"strict_model"`
	InputID     string     `json:"input_id"`
	TurnID      string     `json:"turn_id"`
	Message     string     `json:"message"`
	Input       string     `json:"prepared_input"`
	Manifest    []Manifest `json:"manifest"`
	Accepted    bool       `json:"accepted"`
}

type Request struct {
	NativeTasks bool     `json:"native_tasks,omitempty"`
	StrictModel bool     `json:"strict_model,omitempty"`
	UserID      string   `json:"user_id"`
	WorkspaceID string   `json:"workspace_id"`
	ChatID      string   `json:"chat_id"`
	Message     string   `json:"message"`
	IDs         []string `json:"attachment_ids"`
	Key         string   `json:"idempotency_key"`
}

type ContentRequest struct {
	UserID       string `json:"user_id"`
	WorkspaceID  string `json:"workspace_id"`
	ChatID       string `json:"chat_id"`
	InputID      string `json:"input_id"`
	AttachmentID string `json:"attachment_id"`
	Revision     int64  `json:"revision"`
	SHA256       string `json:"sha256"`
	Bytes        int64  `json:"bytes"`
}

type Content struct {
	InputID      string
	AttachmentID string
	Name         string
	MIME         string
	Revision     int64
	SHA256       string
	Bytes        int64
	Data         []byte
}

type Resolver interface {
	Prepare(context.Context, Request) (Prepared, error)
}

type Error struct {
	Status int
	Code   string
}

func (e *Error) Error() string { return e.Code }

type Client struct {
	Endpoint string
	Token    string
	HTTP     *http.Client
}

func NewClient(base, token string) *Client {
	return &Client{Endpoint: strings.TrimRight(base, "/") + "/api/v1/internal/chat-attachments/resolve", Token: token, HTTP: &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

func NativeFiles(userID, workspaceID, chatID, inputID string, manifest []Manifest) []NativeFile {
	out := make([]NativeFile, 0, len(manifest))
	for _, file := range manifest {
		if file.Mode != "native" {
			continue
		}
		out = append(out, NativeFile{UserID: userID, WorkspaceID: workspaceID, ChatID: chatID, InputID: inputID, AttachmentID: file.ID, Name: file.Name, MIME: file.MIME, SHA256: file.SHA256, Revision: file.Revision, Bytes: file.Bytes})
	}
	return out
}

func (c *Client) Prepare(ctx context.Context, request Request) (Prepared, error) {
	var result Prepared
	if c.Token == "" {
		return result, &Error{Status: 503, Code: "attachment_service_unavailable"}
	}
	body, err := json.Marshal(request)
	if err != nil {
		return result, err
	}
	data, status, err := c.post(ctx, body, maxPrepareResponseBytes)
	if err != nil {
		return result, err
	}
	var envelope struct {
		Data  Prepared `json:"data"`
		Error struct {
			Code string `json:"code"`
			Type string `json:"type"`
		} `json:"error"`
	}
	if json.Unmarshal(data, &envelope) != nil {
		return result, &Error{Status: 503, Code: "attachment_response_invalid"}
	}
	if status != http.StatusOK {
		return result, responseError(status, envelope.Error.Code, envelope.Error.Type)
	}
	result = envelope.Data
	if result.NativeTasks != request.NativeTasks {
		return Prepared{}, errors.New("attachment_execution_policy_mismatch")
	}
	if result.StrictModel != request.StrictModel {
		return Prepared{}, errors.New("attachment_model_policy_mismatch")
	}
	if result.InputID == "" || result.TurnID == "" || strings.TrimSpace(result.Input) == "" || result.Message != request.Message || len(result.Manifest) != len(request.IDs) {
		return Prepared{}, errors.New("attachment_response_invalid")
	}
	for i, m := range result.Manifest {
		if _, err := hex.DecodeString(m.SHA256); err != nil || m.ID != request.IDs[i] || len(m.SHA256) != 64 || m.Revision < 1 || m.Bytes < 0 {
			return Prepared{}, errors.New("attachment_manifest_invalid")
		}
	}
	return result, nil
}

func (c *Client) Content(ctx context.Context, request ContentRequest) (Content, error) {
	var result Content
	if c.Token == "" {
		return result, &Error{Status: 503, Code: "attachment_service_unavailable"}
	}
	payload, err := json.Marshal(map[string]any{"user_id": request.UserID, "workspace_id": request.WorkspaceID, "chat_id": request.ChatID, "content": map[string]any{"input_id": request.InputID, "attachment_id": request.AttachmentID, "revision": request.Revision, "sha256": request.SHA256, "bytes": request.Bytes}})
	if err != nil {
		return result, err
	}
	data, status, err := c.post(ctx, payload, maxContentResponseBytes)
	if err != nil {
		return result, err
	}
	var envelope struct {
		Data struct {
			InputID      string `json:"input_id"`
			AttachmentID string `json:"attachment_id"`
			OriginalName string `json:"original_name"`
			MIME         string `json:"mime_type"`
			Revision     int64  `json:"revision"`
			SHA256       string `json:"sha256"`
			Bytes        int64  `json:"bytes"`
			DataBase64   string `json:"data_base64"`
		} `json:"data"`
		Error struct {
			Code string `json:"code"`
			Type string `json:"type"`
		} `json:"error"`
	}
	if json.Unmarshal(data, &envelope) != nil {
		return result, &Error{Status: 503, Code: "attachment_response_invalid"}
	}
	if status != http.StatusOK {
		return result, responseError(status, envelope.Error.Code, envelope.Error.Type)
	}
	raw, err := base64.StdEncoding.DecodeString(envelope.Data.DataBase64)
	if err != nil {
		return result, &Error{Status: 503, Code: "attachment_response_invalid"}
	}
	sum := sha256.Sum256(raw)
	if envelope.Data.InputID != request.InputID || envelope.Data.AttachmentID != request.AttachmentID || envelope.Data.Revision != request.Revision || envelope.Data.SHA256 != request.SHA256 || envelope.Data.Bytes != request.Bytes || int64(len(raw)) != request.Bytes || hex.EncodeToString(sum[:]) != request.SHA256 {
		return result, &Error{Status: 503, Code: "attachment_checksum_mismatch"}
	}
	return Content{InputID: envelope.Data.InputID, AttachmentID: envelope.Data.AttachmentID, Name: envelope.Data.OriginalName, MIME: envelope.Data.MIME, Revision: envelope.Data.Revision, SHA256: envelope.Data.SHA256, Bytes: envelope.Data.Bytes, Data: raw}, nil
}

func (c *Client) Resolve(ctx context.Context, file NativeFile) ([]byte, error) {
	if file.UserID == "" || file.WorkspaceID == "" || file.ChatID == "" || file.InputID == "" {
		return nil, &Error{Status: 503, Code: "attachment_reference_invalid"}
	}
	content, err := c.Content(ctx, ContentRequest{UserID: file.UserID, WorkspaceID: file.WorkspaceID, ChatID: file.ChatID, InputID: file.InputID, AttachmentID: file.AttachmentID, Revision: file.Revision, SHA256: file.SHA256, Bytes: file.Bytes})
	if err != nil {
		return nil, err
	}
	return content.Data, nil
}

func (c *Client) post(ctx context.Context, payload []byte, limit int64) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.Endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	response, err := c.HTTP.Do(req)
	if err != nil {
		return nil, 0, &Error{Status: 503, Code: "attachment_service_unavailable"}
	}
	defer func() { _ = response.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, 0, &Error{Status: 503, Code: "attachment_response_incomplete"}
	}
	return data, response.StatusCode, nil
}

func responseError(status int, code, typ string) *Error {
	if code == "" {
		code = typ
	}
	if !safeErrorCode.MatchString(code) {
		code = "attachment_service_unavailable"
	}
	if status >= 500 || status < 400 {
		status = 503
	}
	return &Error{Status: status, Code: code}
}
