package fakesystem

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"
)

type ManagedError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Status  int    `json:"-"`
}

func (e *ManagedError) Error() string { return "fakesystem: " + e.Code + ": " + e.Message }
func ManagedCode(err error) string {
	var e *ManagedError
	if errors.As(err, &e) {
		return e.Code
	}
	return "transient_failure"
}

type Document struct {
	Handle     string `json:"handle"`
	Path       string `json:"path"`
	Kind       string `json:"kind"`
	Revision   int64  `json:"revision"`
	Checksum   string `json:"checksum"`
	Content    string `json:"content"`
	Offset     int64  `json:"offset"`
	NextOffset *int64 `json:"next_offset"`
	IsComplete bool   `json:"is_complete"`
	TotalBytes int64  `json:"total_bytes"`
}

type Inventory struct {
	Entries       []Document `json:"entries"`
	Revision      int64      `json:"inventory_revision"`
	ExaminedCount int64      `json:"examined_count"`
	TotalCount    int64      `json:"total_count"`
	IsComplete    bool       `json:"is_complete"`
	NextCursor    *string    `json:"next_cursor"`
}

type LeaseGrant struct {
	RequestID   string    `json:"lease_request_id"`
	Resource    string    `json:"resource"`
	Holder      string    `json:"holder"`
	OperationID string    `json:"operation_id"`
	Fence       int64     `json:"fence"`
	ExpiresAt   time.Time `json:"expires_at"`
}

type LeaseRequest struct {
	ExpectedFence int64  `json:"expected_fence"`
	RequestID     string `json:"lease_request_id"`
	Resource      string `json:"resource"`
	Holder        string `json:"holder"`
	OperationID   string `json:"operation_id"`
	Priority      string `json:"priority"`
	TTLSeconds    int    `json:"ttl_seconds"`
}

type LeaseResult struct {
	Status string      `json:"status"`
	Grant  *LeaseGrant `json:"grant"`
}
type Mutation struct {
	ID               string     `json:"mutation_id"`
	Operation        string     `json:"operation"`
	Kind             string     `json:"kind"`
	Path             string     `json:"path,omitempty"`
	Handle           string     `json:"handle,omitempty"`
	ExpectedRevision int64      `json:"expected_revision,omitempty"`
	Content          string     `json:"content,omitempty"`
	Grant            LeaseGrant `json:"grant"`
}

type Receipt struct {
	ID       string `json:"mutation_id"`
	Status   string `json:"status"`
	Handle   string `json:"handle"`
	Path     string `json:"path"`
	Kind     string `json:"kind"`
	Revision int64  `json:"revision"`
	Checksum string `json:"checksum"`
	Deleted  bool   `json:"deleted"`
}

type ManagedClient struct {
	endpoint string
	token    string
	client   *http.Client
}

func NewManagedClient(workspaceID, baseURL, token string, client *http.Client) (*ManagedClient, error) {
	if workspaceID == "" || strings.ContainsAny(workspaceID, "/\\?#%") || workspaceID == "." || workspaceID == ".." {
		return nil, ErrInvalidPath
	}
	if baseURL == "" || token == "" {
		return nil, errors.New("fakesystem: managed service is not configured")
	}
	endpoint, err := url.Parse(strings.TrimRight(baseURL, "/"))
	if err != nil || endpoint.Host == "" || (endpoint.Scheme != "http" && endpoint.Scheme != "https") {
		return nil, ErrInvalidPath
	}
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	copyClient := *client
	copyClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &ManagedClient{endpoint: strings.TrimRight(baseURL, "/") + "/v1/managed/envai/" + workspaceID, token: token, client: &copyClient}, nil
}

func ManagedPath(p string) (string, error) {
	if p == "" || strings.HasPrefix(p, "/") || strings.ContainsAny(p, "\\\x00") {
		return "", ErrInvalidPath
	}
	for _, component := range strings.Split(p, "/") {
		if component == ".." || component == "." || component == "" {
			return "", ErrInvalidPath
		}
	}
	if path.Clean(p) != p {
		return "", ErrInvalidPath
	}
	return p, nil
}

func (c *ManagedClient) do(ctx context.Context, method, route string, input, output any) error {
	var body io.Reader
	if input != nil {
		data, err := json.Marshal(input)
		if err != nil {
			return err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.endpoint+route, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	res, err := c.client.Do(req)
	if err != nil {
		return &ManagedError{Code: "transient_failure", Message: "managed request outcome is unknown"}
	}
	defer func() { _ = res.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(res.Body, 16<<20+1))
	if err != nil || len(data) > 16<<20 {
		return &ManagedError{Code: "transient_failure", Message: "managed response incomplete"}
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		var e struct {
			Error ManagedError `json:"error"`
		}
		if json.Unmarshal(data, &e) != nil || e.Error.Code == "" {
			return &ManagedError{Code: "transient_failure", Message: "unrecognized managed response", Status: res.StatusCode}
		}
		e.Error.Status = res.StatusCode
		return &e.Error
	}
	if output != nil && json.Unmarshal(data, output) != nil {
		return &ManagedError{Code: "transient_failure", Message: "invalid managed response"}
	}
	return nil
}

func (c *ManagedClient) Read(ctx context.Context, handle string, offset int64) (Document, error) {
	if handle == "" || strings.ContainsAny(handle, "/\\?#%") || offset < 0 {
		return Document{}, ErrInvalidPath
	}
	var out Document
	err := c.do(ctx, http.MethodGet, "/documents/"+url.PathEscape(handle)+"?offset="+strconv.FormatInt(offset, 10)+"&limit=1048576", nil, &out)
	return out, err
}

func (c *ManagedClient) ReadAll(ctx context.Context, handle string) (Document, error) {
	var first Document
	var content strings.Builder
	offset := int64(0)
	for {
		page, err := c.Read(ctx, handle, offset)
		if err != nil {
			return Document{}, err
		}
		if offset == 0 {
			first = page
		}
		if page.Handle != handle || page.Revision <= 0 || page.Handle != first.Handle || page.Revision != first.Revision || page.Checksum != first.Checksum || page.Offset != offset || page.TotalBytes != first.TotalBytes {
			return Document{}, &ManagedError{Code: "revision_conflict", Message: "document changed during read"}
		}
		content.WriteString(page.Content)
		offset += int64(len(page.Content))
		if offset > page.TotalBytes {
			return Document{}, errors.New("fakesystem: invalid read length")
		}
		if page.IsComplete {
			if page.NextOffset != nil || offset != page.TotalBytes {
				return Document{}, errors.New("fakesystem: incomplete document")
			}
			break
		}
		if page.NextOffset == nil || *page.NextOffset != offset || len(page.Content) == 0 {
			return Document{}, errors.New("fakesystem: missing read continuation")
		}
	}
	first.Content = content.String()
	first.Offset = 0
	first.IsComplete = true
	first.NextOffset = nil
	digest := sha256.Sum256([]byte(first.Content))
	if hex.EncodeToString(digest[:]) != first.Checksum {
		return Document{}, errors.New("fakesystem: content checksum mismatch")
	}
	return first, nil
}

func (c *ManagedClient) Inventory(ctx context.Context, kind, query, cursor string) (Inventory, error) {
	if kind != "" && kind != "raw" && kind != "artifact" {
		return Inventory{}, ErrInvalidPath
	}
	values := url.Values{"kind": {kind}, "query": {query}, "limit": {"1000"}, "cursor": {cursor}}
	var out Inventory
	err := c.do(ctx, http.MethodGet, "/inventory?"+values.Encode(), nil, &out)
	return out, err
}

func (c *ManagedClient) AllArtifacts(ctx context.Context, query string) (Inventory, error) {
	var result Inventory
	cursor := ""
	seen := map[string]bool{}
	for {
		page, err := c.Inventory(ctx, "artifact", query, cursor)
		if err != nil {
			return Inventory{}, err
		}
		if cursor == "" {
			result = page
			result.Entries = nil
		} else if page.Revision != result.Revision || page.TotalCount != result.TotalCount {
			return Inventory{}, &ManagedError{Code: "revision_conflict", Message: "inventory changed"}
		}
		result.Entries = append(result.Entries, page.Entries...)
		if page.IsComplete {
			if int64(len(result.Entries)) != page.TotalCount {
				return Inventory{}, errors.New("fakesystem: incomplete inventory")
			}
			result.IsComplete = true
			result.NextCursor = nil
			return result, nil
		}
		if page.NextCursor == nil || *page.NextCursor == "" || seen[*page.NextCursor] {
			return Inventory{}, errors.New("fakesystem: invalid inventory continuation")
		}
		cursor = *page.NextCursor
		seen[cursor] = true
	}
}

func (c *ManagedClient) Acquire(ctx context.Context, request LeaseRequest) (LeaseResult, error) {
	var out LeaseResult
	err := c.do(ctx, http.MethodPost, "/leases/acquire", request, &out)
	return out, err
}
func (c *ManagedClient) Renew(ctx context.Context, grant LeaseGrant, ttl int) (LeaseResult, error) {
	var out LeaseResult
	err := c.do(ctx, http.MethodPost, "/leases/renew", map[string]any{"grant": grant, "ttl_seconds": ttl}, &out)
	return out, err
}
func (c *ManagedClient) Release(ctx context.Context, grant LeaseGrant) error {
	return c.do(ctx, http.MethodPost, "/leases/release", map[string]any{"grant": grant}, nil)
}
func (c *ManagedClient) Receipt(ctx context.Context, id string) (Receipt, error) {
	if id == "" || strings.ContainsAny(id, "/\\?#%") {
		return Receipt{}, ErrInvalidPath
	}
	var out Receipt
	err := c.do(ctx, http.MethodGet, "/mutations/"+url.PathEscape(id), nil, &out)
	return out, err
}
func (c *ManagedClient) Mutate(ctx context.Context, mutation Mutation) (Receipt, error) {
	if mutation.Path != "" {
		if _, err := ManagedPath(mutation.Path); err != nil {
			return Receipt{}, err
		}
	}
	var out Receipt
	err := c.do(ctx, http.MethodPost, "/mutations", mutation, &out)
	if err != nil && ManagedCode(err) == "transient_failure" {
		recovery, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		receipt, recoveryErr := c.Receipt(recovery, mutation.ID)
		if recoveryErr == nil {
			return receipt, nil
		}
		return Receipt{}, fmt.Errorf("fakesystem: reconcile mutation %s before retry: %w", mutation.ID, err)
	}
	if err == nil && (out.ID != mutation.ID || out.Status != "applied" || out.Handle == "" || out.Revision <= 0) {
		return Receipt{}, errors.New("fakesystem: invalid mutation receipt")
	}
	return out, err
}

func (c *ManagedClient) LeaseFence(ctx context.Context, resource string) (int64, error) {
	var result struct {
		Fence int64 `json:"fence"`
	}
	err := c.do(ctx, http.MethodGet, "/leases/resource?resource="+url.QueryEscape(resource), nil, &result)
	return result.Fence, err
}

func IsManagedNamespace(p string) bool {
	for _, root := range []string{"/wiki/inbox", "/wiki/raw", "/wiki/outbox", "/wiki/artifacts"} {
		if p == root || strings.HasPrefix(p, root+"/") {
			return true
		}
	}
	return false
}
