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
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
)

const ModeProtectedText = "protected_text"

const PurposeProtectedText = "protected_text"

var safeErrorCode = regexp.MustCompile(`^[a-z][a-z0-9_]{0,119}$`)

const maxPrepareResponseBytes = 1 << 20
const maxClientTurnMessageBytes = 8 << 20
const clientTurnPrepareMetadataBytes = 64 << 10
const maxClientTurnPrepareResponseBytes = 6*maxClientTurnMessageBytes + clientTurnPrepareMetadataBytes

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
	ProjectID      string `json:"project_id"`
	OriginAPIKeyID string `json:"origin_api_key_id"`
	WorkspaceID    string `json:"workspace_id"`
	ChatID         string `json:"chat_id"`
	InputID        string `json:"input_id"`
	AttachmentID   string `json:"attachment_id"`
	Name           string `json:"original_name"`
	MIME           string `json:"mime_type"`
	SHA256         string `json:"sha256"`
	Revision       int64  `json:"revision"`
	Bytes          int64  `json:"bytes"`
}

type Prepared struct {
	ClientTurnContextDigest string     `json:"client_turn_context_digest,omitempty"`
	NativeTasks             bool       `json:"native_tasks"`
	StrictModel             bool       `json:"strict_model"`
	Model                   string     `json:"model,omitempty"`
	ReasoningEffort         string     `json:"reasoning_effort,omitempty"`
	ContextSummary          bool       `json:"context_summary,omitempty"`
	ContextDigest           string     `json:"context_digest,omitempty"`
	ProtectedContextDigest  string     `json:"protected_context_digest,omitempty"`
	MaxOutputTokens         int        `json:"max_output_tokens,omitempty"`
	ProjectID               string     `json:"project_id"`
	APIKeyID                string     `json:"api_key_id"`
	InputID                 string     `json:"input_id"`
	TurnID                  string     `json:"turn_id"`
	Message                 string     `json:"message"`
	Input                   string     `json:"prepared_input"`
	Manifest                []Manifest `json:"manifest"`
	Accepted                bool       `json:"accepted"`
	Anonymize               bool       `json:"anonymize"`
}

type Request struct {
	ClientTurnContextDigest string            `json:"client_turn_context_digest,omitempty"`
	NativeTasks             bool              `json:"native_tasks,omitempty"`
	StrictModel             bool              `json:"strict_model,omitempty"`
	Model                   *string           `json:"model,omitempty"`
	ReasoningEffort         string            `json:"reasoning_effort,omitempty"`
	ContextSummary          bool              `json:"context_summary,omitempty"`
	ContextDigest           string            `json:"context_digest,omitempty"`
	ToolPIIDigest           string            `json:"tool_pii_digest,omitempty"`
	ProtectedContextDigest  string            `json:"protected_context_digest,omitempty"`
	MaxOutputTokens         int               `json:"max_output_tokens,omitempty"`
	ReplayOnly              bool              `json:"replay_only,omitempty"`
	ProjectID               string            `json:"project_id"`
	APIKeyID                string            `json:"api_key_id"`
	WorkspaceID             string            `json:"workspace_id"`
	ChatID                  string            `json:"chat_id"`
	Message                 string            `json:"message"`
	IDs                     []string          `json:"attachment_ids"`
	Key                     string            `json:"idempotency_key"`
	Anonymize               bool              `json:"anonymize,omitempty"`
	DirectTextSupported     bool              `json:"direct_text_supported,omitempty"`
	Dictionary              map[string]string `json:"dictionary,omitempty"`
}

func (r Request) model() string {
	if r.Model == nil {
		return ""
	}
	return *r.Model
}

type ContentRequest struct {
	ProjectID    string
	APIKeyID     string
	WorkspaceID  string
	ChatID       string
	InputID      string
	AttachmentID string
	Revision     int64
	SHA256       string
	Bytes        int64
	Purpose      string
	TurnID       string
	ClaimToken   string
	Fence        int64
}

func IsProtectedTextMode(mode string) bool {
	return strings.EqualFold(strings.TrimSpace(mode), ModeProtectedText)
}

func HasProtectedText(manifest []Manifest) bool {
	for _, entry := range manifest {
		if IsProtectedTextMode(entry.Mode) {
			return true
		}
	}
	return false
}

func ValidManifestMode(mode string) bool {
	switch mode {
	case "", "native", ModeProtectedText, ModeOCRText, ModeDirectText:
		return true
	default:
		return false
	}
}

func canonicalManifestMode(mode string) bool {
	switch mode {
	case "native", ModeProtectedText, ModeOCRText, ModeDirectText:
		return true
	default:
		return false
	}
}

func ManifestModesValid(manifest []Manifest) bool {
	for _, entry := range manifest {
		if !ValidManifestMode(entry.Mode) {
			return false
		}
	}
	return true
}

func ProtectedTextEnabled() bool {
	return os.Getenv("CHAT_PROTECTED_TEXT_ATTACHMENTS_ENABLED") == "true"
}

type Content struct {
	InputID      string
	AttachmentID string
	Name         string
	MIME         string
	Mode         string
	Revision     int64
	SHA256       string
	Bytes        int64
	Data         []byte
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
	Endpoint       string
	ReplayEndpoint string
	Token          string
	HTTP           *http.Client
}

func NewClient(base, token string) *Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	root := strings.TrimRight(base, "/") + "/api/v1/internal/chat-attachments/"
	return &Client{Endpoint: root + "resolve", ReplayEndpoint: root + "replay", Token: token, HTTP: &http.Client{Timeout: 30 * time.Second, Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

func NativeFiles(projectID, originAPIKeyID, workspaceID, chatID, inputID string, manifest []Manifest) []NativeFile {
	out := make([]NativeFile, 0, len(manifest))
	for _, file := range manifest {
		if file.Mode != "native" {
			continue
		}
		out = append(out, NativeFile{ProjectID: projectID, OriginAPIKeyID: originAPIKeyID, WorkspaceID: workspaceID, ChatID: chatID, InputID: inputID, AttachmentID: file.ID, Name: file.Name, MIME: file.MIME, SHA256: file.SHA256, Revision: file.Revision, Bytes: file.Bytes})
	}
	return out
}

func prepareResponseLimit(request Request) int64 {
	if len(request.ClientTurnContextDigest) != 64 || request.Anonymize || request.NativeTasks || len(request.IDs) != 0 || request.Model == nil || *request.Model == "" {
		return maxPrepareResponseBytes
	}
	if _, err := hex.DecodeString(request.ClientTurnContextDigest); err != nil {
		return maxPrepareResponseBytes
	}
	if len(request.Message) > maxClientTurnMessageBytes {
		return maxClientTurnPrepareResponseBytes
	}
	encoded := int64(0)
	for _, r := range request.Message {
		switch {
		case r < 0x20:
			encoded += 6
		case r == '"' || r == '\\' || r == '/':
			encoded += 2
		case r < 0x80:
			encoded++
		case r <= 0xffff:
			encoded += 6
		default:
			encoded += 12
		}
	}
	return min(maxClientTurnPrepareResponseBytes, max(maxPrepareResponseBytes, 2*encoded+clientTurnPrepareMetadataBytes))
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
	endpoint := c.Endpoint
	if request.ReplayOnly {
		// Old control planes do not have this endpoint. Never fall back to
		// mutable resolve even if an old build ignores the body policy.
		endpoint = c.ReplayEndpoint
		if endpoint == "" {
			return result, &Error{Status: 503, Code: "reasoning_replay_unavailable"}
		}
	}
	data, status, err := c.postTo(ctx, endpoint, body, prepareResponseLimit(request))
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
		if request.ReplayOnly && status == http.StatusNotFound {
			return result, &Error{Status: 503, Code: "reasoning_replay_unavailable"}
		}
		return result, &Error{Status: 503, Code: "attachment_response_invalid"}
	}
	if request.ReplayOnly && status == http.StatusNotFound && envelope.Error.Code != "reasoning_replay_not_accepted" {
		return result, &Error{Status: 503, Code: "reasoning_replay_unavailable"}
	}
	if status != http.StatusOK {
		return result, responseError(status, envelope.Error.Code, envelope.Error.Type)
	}
	var manifestModePresence struct {
		Data struct {
			Manifest []struct {
				Mode json.RawMessage `json:"mode"`
			} `json:"manifest"`
		} `json:"data"`
	}
	if json.Unmarshal(data, &manifestModePresence) != nil {
		return result, &Error{Status: 503, Code: "attachment_response_invalid"}
	}
	result = envelope.Data
	if request.ReplayOnly && !result.Accepted {
		return Prepared{}, &Error{Status: 503, Code: "attachment_response_invalid"}
	}
	if result.NativeTasks != request.NativeTasks {
		return Prepared{}, &Error{Status: 503, Code: "attachment_execution_policy_mismatch"}
	}
	if result.StrictModel != request.StrictModel {
		return Prepared{}, &Error{Status: 503, Code: "attachment_model_policy_mismatch"}
	}
	if result.Model != request.model() || result.ReasoningEffort != request.ReasoningEffort || result.ContextSummary != request.ContextSummary || result.ContextDigest != request.ContextDigest || result.ProtectedContextDigest != request.ProtectedContextDigest || result.MaxOutputTokens != request.MaxOutputTokens || result.ClientTurnContextDigest != request.ClientTurnContextDigest {
		return Prepared{}, &Error{Status: 503, Code: "attachment_model_policy_mismatch"}
	}
	if result.Anonymize != request.Anonymize {
		return Prepared{}, &Error{Status: 503, Code: "attachment_privacy_policy_mismatch"}
	}
	if result.ProjectID != request.ProjectID || result.APIKeyID == "" {
		return Prepared{}, ErrAttributionMismatch
	}
	if result.InputID == "" || result.TurnID == "" || strings.TrimSpace(result.Input) == "" || result.Message != request.Message || request.ClientTurnContextDigest != "" && result.Input != request.Message || len(result.Manifest) != len(request.IDs) {
		return Prepared{}, &Error{Status: 503, Code: "attachment_response_invalid"}
	}
	requireOCROrDirectText := request.Anonymize && ProtectedOCREnabled()
	for i, m := range result.Manifest {
		if _, err := hex.DecodeString(m.SHA256); err != nil || m.ID != request.IDs[i] || len(m.SHA256) != 64 || m.Revision < 1 || m.Bytes < 0 {
			return Prepared{}, &Error{Status: 503, Code: "attachment_manifest_invalid"}
		}
		modePresent := i < len(manifestModePresence.Data.Manifest) && len(manifestModePresence.Data.Manifest[i].Mode) > 0
		if !ValidManifestMode(m.Mode) || (modePresent && !canonicalManifestMode(m.Mode)) {
			if requireOCROrDirectText {
				return Prepared{}, &Error{Status: 503, Code: "attachment_ocr_unavailable"}
			}
			return Prepared{}, &Error{Status: 503, Code: "attachment_manifest_invalid"}
		}
		if result.Anonymize && strings.EqualFold(strings.TrimSpace(m.Mode), "native") {
			return Prepared{}, &Error{Status: 422, Code: "attachment_native_anonymize_unsupported"}
		}
		if IsProtectedTextMode(m.Mode) && !request.Anonymize {
			return Prepared{}, &Error{Status: 422, Code: "attachment_anonymization_unsupported"}
		}
		if IsOCRTextMode(m.Mode) && !request.Anonymize {
			return Prepared{}, &Error{Status: 422, Code: "attachment_anonymization_unsupported"}
		}
		if IsOCRTextMode(m.Mode) && !OCRAttachmentsEnabled() {
			return Prepared{}, &Error{Status: 503, Code: "attachment_ocr_unavailable"}
		}
		if IsDirectTextMode(m.Mode) && !request.Anonymize {
			return Prepared{}, &Error{Status: 422, Code: "attachment_anonymization_unsupported"}
		}
		if IsDirectTextMode(m.Mode) && !DirectTextEnabled() {
			return Prepared{}, &Error{Status: 503, Code: "attachment_direct_text_unavailable"}
		}
		if IsDirectTextMode(m.Mode) && !request.DirectTextSupported {
			return Prepared{}, &Error{Status: 503, Code: "attachment_direct_text_unavailable"}
		}
		if IsProtectedTextMode(m.Mode) && ProtectedOCREnabled() {
			return Prepared{}, &Error{Status: 503, Code: "attachment_protected_text_unavailable"}
		}
	}
	if requireOCROrDirectText && !AllOCROrDirectText(result.Manifest) {
		return Prepared{}, &Error{Status: 503, Code: "attachment_ocr_unavailable"}
	}
	return result, nil
}

func (c *Client) Content(ctx context.Context, request ContentRequest) (Content, error) {
	var result Content
	if c.Token == "" {
		return result, &Error{Status: 503, Code: "attachment_service_unavailable"}
	}
	if request.ProjectID == "" || request.APIKeyID == "" || request.WorkspaceID == "" || request.ChatID == "" || request.InputID == "" || request.AttachmentID == "" || request.Revision < 1 || request.Bytes < 0 || len(request.SHA256) != 64 {
		return result, ErrAttributionMismatch
	}
	switch request.Purpose {
	case PurposeProtectedText, PurposeDirectText:
		if request.TurnID == "" || len(request.TurnID) > 80 || request.ClaimToken == "" || len(request.ClaimToken) > 80 || request.Fence < 1 {
			return result, &Error{Status: 422, Code: "attachment_protected_claim_invalid"}
		}
	case "":
		if request.TurnID != "" || request.ClaimToken != "" || request.Fence != 0 {
			return result, &Error{Status: 422, Code: "attachment_purpose_invalid"}
		}
	default:
		return result, &Error{Status: 422, Code: "attachment_purpose_invalid"}
	}
	payload, err := json.Marshal(struct {
		ProjectID   string `json:"project_id"`
		APIKeyID    string `json:"api_key_id"`
		WorkspaceID string `json:"workspace_id"`
		ChatID      string `json:"chat_id"`
		Content     struct {
			InputID      string `json:"input_id"`
			AttachmentID string `json:"attachment_id"`
			Revision     int64  `json:"revision"`
			SHA256       string `json:"sha256"`
			Bytes        int64  `json:"bytes"`
			Purpose      string `json:"purpose,omitempty"`
			TurnID       string `json:"turn_id,omitempty"`
			ClaimToken   string `json:"claim_token,omitempty"`
			Fence        int64  `json:"fence,omitempty"`
		} `json:"content"`
	}{
		ProjectID:   request.ProjectID,
		APIKeyID:    request.APIKeyID,
		WorkspaceID: request.WorkspaceID,
		ChatID:      request.ChatID,
		Content: struct {
			InputID      string `json:"input_id"`
			AttachmentID string `json:"attachment_id"`
			Revision     int64  `json:"revision"`
			SHA256       string `json:"sha256"`
			Bytes        int64  `json:"bytes"`
			Purpose      string `json:"purpose,omitempty"`
			TurnID       string `json:"turn_id,omitempty"`
			ClaimToken   string `json:"claim_token,omitempty"`
			Fence        int64  `json:"fence,omitempty"`
		}{InputID: request.InputID, AttachmentID: request.AttachmentID, Revision: request.Revision, SHA256: request.SHA256, Bytes: request.Bytes, Purpose: request.Purpose, TurnID: request.TurnID, ClaimToken: request.ClaimToken, Fence: request.Fence},
	})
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
			Mode         string `json:"mode"`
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
	var modePresence struct {
		Data struct {
			Mode json.RawMessage `json:"mode"`
		} `json:"data"`
	}
	if json.Unmarshal(data, &modePresence) != nil {
		return result, &Error{Status: 503, Code: "attachment_response_invalid"}
	}
	modePresent := len(modePresence.Data.Mode) > 0
	if request.Purpose == PurposeProtectedText {
		if !modePresent || envelope.Data.Mode != ModeProtectedText {
			return result, &Error{Status: 503, Code: "attachment_response_invalid"}
		}
	} else if request.Purpose == PurposeDirectText {
		if !modePresent || envelope.Data.Mode != ModeDirectText {
			return result, &Error{Status: 503, Code: "attachment_response_invalid"}
		}
	} else if modePresent {
		return result, &Error{Status: 503, Code: "attachment_response_invalid"}
	}
	raw, err := base64.StdEncoding.DecodeString(envelope.Data.DataBase64)
	if err != nil {
		return result, &Error{Status: 503, Code: "attachment_response_invalid"}
	}
	sum := sha256.Sum256(raw)
	if envelope.Data.InputID != request.InputID || envelope.Data.AttachmentID != request.AttachmentID || envelope.Data.Revision != request.Revision || envelope.Data.SHA256 != request.SHA256 || envelope.Data.Bytes != request.Bytes || int64(len(raw)) != request.Bytes || hex.EncodeToString(sum[:]) != request.SHA256 {
		return result, &Error{Status: 503, Code: "attachment_checksum_mismatch"}
	}
	return Content{InputID: envelope.Data.InputID, AttachmentID: envelope.Data.AttachmentID, Name: envelope.Data.OriginalName, MIME: envelope.Data.MIME, Mode: envelope.Data.Mode, Revision: envelope.Data.Revision, SHA256: envelope.Data.SHA256, Bytes: envelope.Data.Bytes, Data: raw}, nil
}

func (c *Client) ProtectedContent(ctx context.Context, request ContentRequest) (Content, error) {
	request.Purpose = PurposeProtectedText
	content, err := c.Content(ctx, request)
	if err != nil {
		return Content{}, err
	}
	if !IsProtectedTextMode(content.Mode) {
		return Content{}, &Error{Status: 503, Code: "attachment_response_invalid"}
	}
	return content, nil
}

func (c *Client) Resolve(ctx context.Context, file NativeFile) ([]byte, error) {
	identity, ok := auth.IdentityFromContext(ctx)
	if !ok || identity.ProjectID == "" || identity.KeyID == "" || file.ProjectID == "" || identity.ProjectID != file.ProjectID {
		return nil, ErrAttributionMismatch
	}
	if file.OriginAPIKeyID == "" || file.WorkspaceID == "" || file.ChatID == "" || file.InputID == "" || file.AttachmentID == "" || file.Revision < 1 || file.Bytes < 0 || len(file.SHA256) != 64 {
		return nil, &Error{Status: 503, Code: "attachment_reference_invalid"}
	}
	content, err := c.Content(ctx, ContentRequest{ProjectID: identity.ProjectID, APIKeyID: identity.KeyID, WorkspaceID: file.WorkspaceID, ChatID: file.ChatID, InputID: file.InputID, AttachmentID: file.AttachmentID, Revision: file.Revision, SHA256: file.SHA256, Bytes: file.Bytes})
	if err != nil {
		return nil, err
	}
	return content.Data, nil
}

func (c *Client) post(ctx context.Context, payload []byte, limit int64) ([]byte, int, error) {
	return c.postTo(ctx, c.Endpoint, payload, limit)
}

func (c *Client) postTo(ctx context.Context, endpoint string, payload []byte, limit int64) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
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
