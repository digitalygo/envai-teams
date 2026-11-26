package wiki

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/fakesystem"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

type Actor struct {
	ProjectID    string `json:"-"`
	APIKeyID     string `json:"-"`
	WorkspaceID  string `json:"-"`
	OperationID  string `json:"operation_id,omitempty"`
	ClaimToken   string `json:"claim_token,omitempty"`
	Fence        int64  `json:"fence,omitempty"`
	Phase        string `json:"phase,omitempty"`
	TurnID       string `json:"turn_id,omitempty"`
	ChatID       string `json:"chat_id,omitempty"`
	FileID       string `json:"file_id,omitempty"`
	AttemptID    string `json:"attempt_id,omitempty"`
	AttemptFence int64  `json:"attempt_fence,omitempty"`
}

func (a Actor) Role() string {
	if a.OperationID != "" && a.ClaimToken != "" && a.Fence > 0 && (a.Phase == "inbox" || a.Phase == "outbox") {
		return a.Phase
	}
	if a.OperationID == "" && a.TurnID != "" && a.ChatID != "" && a.ClaimToken != "" && a.Fence > 0 {
		return "retrieval"
	}
	return ""
}

func (a Actor) Scope(purpose string) usage.Scope {
	origin, id := "wiki_operation", a.OperationID
	if a.Role() == "retrieval" {
		origin, id = "turn", a.TurnID
	}
	scope := usage.Scope{ProjectID: a.ProjectID, APIKeyID: a.APIKeyID, WorkspaceID: a.WorkspaceID, ChatID: a.ChatID, OriginType: origin, OriginID: id, Phase: a.Phase, Purpose: purpose}
	scope.ClaimToken = a.ClaimToken
	scope.ClaimFence = a.Fence
	scope.FileID = a.FileID
	scope.FileAttemptID = a.AttemptID
	scope.AttemptFence = a.AttemptFence
	if a.FileID != "" {
		sum := sha256.Sum256([]byte(a.OperationID + "|" + a.Phase + "|" + a.FileID))
		scope.LogicalRequestID = fmt.Sprintf("wreq_%x", sum[:16])
	}
	return scope
}

type DomainError struct {
	Code    string `json:"code"`
	Type    string `json:"type,omitempty"`
	Message string `json:"message"`
}

func (e *DomainError) Error() string { return "wiki: " + e.Code + ": " + e.Message }
func ErrorCode(err error) string {
	var problem *ReportedProblem
	if errors.As(err, &problem) {
		return ReportedProblemCode
	}
	var e *DomainError
	if errors.As(err, &e) {
		return e.Code
	}
	var f *fakesystem.ManagedError
	if errors.As(err, &f) {
		return f.Code
	}
	return "internal_error"
}

type Domain interface {
	Call(context.Context, Actor, string, any, any) error
}
type DomainClient struct {
	Endpoint string
	Token    string
	HTTP     *http.Client
}

func NewDomainClient(baseURL, token string) *DomainClient {
	return &DomainClient{Endpoint: strings.TrimRight(baseURL, "/") + "/api/v1/internal/wiki/dispatch", Token: token, HTTP: &http.Client{Timeout: 120 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}
func (c *DomainClient) Call(ctx context.Context, actor Actor, action string, args, output any) error {
	read := action == "resolve_source" || action == "resolve_artifact" || action == "list_categories" || action == "get_category_index" || action == "mutation_status"
	for attempt := 0; ; attempt++ {
		err := c.callOnce(ctx, actor, action, args, output)
		if err == nil || !read || attempt >= 2 || ctx.Err() != nil {
			return err
		}
		code := ErrorCode(err)
		if code != "transient_failure" && code != "storage_unavailable" {
			return err
		}
		timer := time.NewTimer(time.Duration(25*(1<<attempt)) * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

func (c *DomainClient) callOnce(ctx context.Context, actor Actor, action string, args, output any) error {
	if c.Token == "" || actor.Role() == "" || actor.ProjectID == "" || actor.APIKeyID == "" || actor.WorkspaceID == "" {
		return &DomainError{Code: "forbidden", Message: "trusted wiki actor required"}
	}
	body, err := json.Marshal(map[string]any{"project_id": actor.ProjectID, "api_key_id": actor.APIKeyID, "workspace_id": actor.WorkspaceID, "actor": actor, "action": action, "arguments": args})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.Endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	res, err := c.HTTP.Do(req)
	if err != nil {
		return &DomainError{Code: "transient_failure", Message: "domain request outcome unknown"}
	}
	defer func() { _ = res.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(res.Body, 16<<20+1))
	if err != nil || len(data) > 16<<20 {
		return &DomainError{Code: "transient_failure", Message: "domain response incomplete"}
	}
	var envelope struct {
		Data  json.RawMessage `json:"data"`
		Error *DomainError    `json:"error"`
	}
	if json.Unmarshal(data, &envelope) != nil {
		return &DomainError{Code: "transient_failure", Message: "invalid domain response"}
	}
	if envelope.Error != nil {
		if envelope.Error.Code == "" {
			envelope.Error.Code = envelope.Error.Type
		}
		if envelope.Error.Code == "" {
			envelope.Error.Code = domainHTTPCode(res.StatusCode)
		}
		return envelope.Error
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return &DomainError{Code: domainHTTPCode(res.StatusCode), Message: "domain request failed"}
	}
	if output != nil {
		if len(envelope.Data) == 0 {
			return &DomainError{Code: "invalid_response", Message: "missing domain data"}
		}
		return json.Unmarshal(envelope.Data, output)
	}
	return nil
}

type Category struct {
	ID          string `json:"category_id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Revision    int64  `json:"revision"`
}
type Categories struct {
	Categories []Category `json:"categories"`
	Revision   int64      `json:"catalog_revision"`
}
type Entry struct {
	ID          string   `json:"entry_id"`
	Type        string   `json:"type"`
	TargetID    string   `json:"target_id"`
	Path        string   `json:"canonical_path"`
	Description string   `json:"description"`
	Score       *float64 `json:"score,omitempty"`
}
type Index struct {
	Entries       []Entry `json:"entries"`
	TotalCount    int     `json:"total_count"`
	ReturnedCount int     `json:"returned_count"`
	Revision      int64   `json:"catalog_revision"`
	IsComplete    bool    `json:"is_complete"`
}
type Source struct {
	ID             string `json:"file_id"`
	Path           string `json:"canonical_raw_path"`
	Handle         string `json:"ffs_handle"`
	Revision       int64  `json:"ffs_revision"`
	Checksum       string `json:"ffs_checksum"`
	SourceRevision int64  `json:"source_revision"`
	Lifecycle      string `json:"lifecycle"`
	HasReference   bool   `json:"has_reference"`
}
type Artifact struct {
	ID       string `json:"artifact_id"`
	Handle   string `json:"ffs_handle"`
	Path     string `json:"path"`
	Revision int64  `json:"revision"`
	Status   string `json:"status"`
}
type Outcome struct {
	Status string `json:"status"`
	FileID string `json:"file_id"`
}

func domainHTTPCode(status int) string {
	switch status {
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		return "invalid_request"
	case http.StatusUnauthorized:
		return "unauthenticated"
	case http.StatusForbidden:
		return "forbidden"
	case http.StatusNotFound:
		return "not_found"
	case http.StatusConflict:
		return "conflict"
	case http.StatusTooManyRequests:
		return "transient_failure"
	default:
		if status >= 500 {
			return "transient_failure"
		}
		return "request_failed"
	}
}
