package attachments

import (
	"bytes"
	"context"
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

type Manifest struct {
	ID         string         `json:"attachment_id"`
	Name       string         `json:"original_name"`
	Revision   int64          `json:"revision"`
	SHA256     string         `json:"sha256"`
	Bytes      int64          `json:"bytes"`
	Conversion map[string]any `json:"conversion"`
}

type Prepared struct {
	ProjectID string     `json:"project_id"`
	APIKeyID  string     `json:"api_key_id"`
	InputID   string     `json:"input_id"`
	TurnID    string     `json:"turn_id"`
	Message   string     `json:"message"`
	Input     string     `json:"prepared_input"`
	Manifest  []Manifest `json:"manifest"`
	Accepted  bool       `json:"accepted"`
}

type Request struct {
	ProjectID   string   `json:"project_id"`
	APIKeyID    string   `json:"api_key_id"`
	WorkspaceID string   `json:"workspace_id"`
	ChatID      string   `json:"chat_id"`
	Message     string   `json:"message"`
	IDs         []string `json:"attachment_ids"`
	Key         string   `json:"idempotency_key"`
}

type Resolver interface {
	Prepare(context.Context, Request) (Prepared, error)
}

var ErrAttributionMismatch = errors.New("attachment attribution mismatch")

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

func (c *Client) Prepare(ctx context.Context, request Request) (Prepared, error) {
	var result Prepared
	if c.Token == "" {
		return result, &Error{Status: 503, Code: "attachment_service_unavailable"}
	}
	if request.ProjectID == "" || request.APIKeyID == "" {
		return result, ErrAttributionMismatch
	}
	body, err := json.Marshal(request)
	if err != nil {
		return result, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.Endpoint, bytes.NewReader(body))
	if err != nil {
		return result, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	response, err := c.HTTP.Do(req)
	if err != nil {
		return result, &Error{Status: 503, Code: "attachment_service_unavailable"}
	}
	defer func() { _ = response.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(response.Body, 1<<20+1))
	if err != nil || len(data) > 1<<20 {
		return result, &Error{Status: 503, Code: "attachment_response_incomplete"}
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
	if response.StatusCode != 200 {
		code := envelope.Error.Code
		if code == "" {
			code = envelope.Error.Type
		}
		if !safeErrorCode.MatchString(code) {
			code = "attachment_service_unavailable"
		}
		status := response.StatusCode
		if status >= 500 || status < 400 {
			status = 503
		}
		return result, &Error{Status: status, Code: code}
	}
	result = envelope.Data
	if result.ProjectID != request.ProjectID || result.APIKeyID == "" {
		return Prepared{}, ErrAttributionMismatch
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
