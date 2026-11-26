package cron

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
)

const defaultControlPlaneURL = "http://control-plane"

var remoteCodePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

type Config struct {
	ControlPlaneURL string
	ServiceSecret   string
}

type Client struct {
	baseURL *url.URL
	auth    *Authenticator
	http    *http.Client
}

type ToolCaller interface {
	CallTool(context.Context, ToolRequest) (json.RawMessage, error)
}

type OccurrenceCaller interface {
	ResolveOccurrence(context.Context, string, string) (Occurrence, error)
	AdmitOccurrence(context.Context, string, string, string, string, string) (Admission, error)
}

func ConfigFromEnv() Config {
	endpoint := os.Getenv("CRON_CONTROL_PLANE_URL")
	if endpoint == "" {
		endpoint = defaultControlPlaneURL
	}
	return Config{ControlPlaneURL: endpoint, ServiceSecret: os.Getenv("ENVAI_CRON_SERVICE_SECRET")}
}

func NewClient(config Config) (*Client, error) {
	base, err := parseBaseURL(config.ControlPlaneURL)
	if err != nil {
		return nil, err
	}
	return &Client{
		baseURL: base,
		auth:    NewAuthenticator(config.ServiceSecret),
		http: &http.Client{
			Timeout: 5 * time.Second,
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

func parseBaseURL(raw string) (*url.URL, error) {
	parsed, err := url.Parse(raw)
	if err != nil || parsed == nil || parsed.Opaque != "" || parsed.User != nil || parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" || parsed.RawFragment != "" || strings.Contains(raw, "#") || strings.Contains(raw, "?") || (parsed.Path != "" && parsed.Path != "/") || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" || parsed.Port() == "" && strings.HasSuffix(parsed.Host, ":") {
		return nil, ErrInvalidURL
	}
	parsed.Path = ""
	parsed.RawPath = ""
	return parsed, nil
}

func (c *Client) Configured() bool {
	return c != nil && c.auth != nil && c.auth.Configured()
}

func (c *Client) CallTool(ctx context.Context, request ToolRequest) (json.RawMessage, error) {
	if !ValidID(request.ProjectID, "prj") || !ValidID(request.APIKeyID, "key") || !ValidID(request.ClaimToken, "claim") || request.Fence < 1 || !ValidID(request.WorkspaceID, "wsp") || !ValidID(request.OriginChatID, "cht") || !ValidID(request.AgentID, "agt") || !ValidID(request.TurnID, "cmpl") || !ValidID(request.CallID, "tc") || len(request.Args) == 0 || !json.Valid(request.Args) {
		return nil, errors.New("invalid cron tool request")
	}
	body, err := json.Marshal(request)
	if err != nil {
		return nil, errors.New("invalid cron tool request")
	}
	var envelope dataEnvelope
	if err := c.post(ctx, "/internal/v1/crons/tool", body, &envelope, func(ctx context.Context) error {
		if auth.HasKeyReauthorization(ctx) {
			return auth.ReauthorizeKey(ctx, request.ProjectID, request.APIKeyID)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	if len(envelope.Data) == 0 || !json.Valid(envelope.Data) {
		return nil, errors.New("invalid cron tool response")
	}
	return envelope.Data, nil
}

func (c *Client) ResolveOccurrence(ctx context.Context, occurrenceID, leaseToken string) (Occurrence, error) {
	if !ValidID(occurrenceID, "occ") || !ValidLeaseToken(leaseToken) {
		return Occurrence{}, errors.New("invalid cron occurrence request")
	}
	body, _ := json.Marshal(DeliveryRequest{LeaseToken: leaseToken})
	var envelope struct {
		Data Occurrence `json:"data"`
	}
	if err := c.post(ctx, "/internal/v1/crons/occurrences/"+occurrenceID+"/resolve", body, &envelope, func(ctx context.Context) error {
		if auth.HasReauthorization(ctx) {
			return auth.Reauthorize(ctx)
		}
		return nil
	}); err != nil {
		return Occurrence{}, err
	}
	if err := envelope.Data.Validate(occurrenceID); err != nil {
		return Occurrence{}, errors.New("invalid cron occurrence response")
	}
	if _, err := time.Parse(time.RFC3339, envelope.Data.ScheduledAt); err != nil {
		return Occurrence{}, errors.New("invalid cron occurrence response")
	}
	return envelope.Data, nil
}

func (c *Client) AdmitOccurrence(ctx context.Context, occurrenceID, leaseToken, executionAPIKeyID, turnID, dispatchMode string) (Admission, error) {
	if !ValidID(occurrenceID, "occ") || !ValidLeaseToken(leaseToken) || !ValidID(executionAPIKeyID, "key") || !ValidID(turnID, "cmpl") || !validDispatchMode(dispatchMode) {
		return Admission{}, errors.New("invalid cron admission request")
	}
	body, _ := json.Marshal(struct {
		LeaseToken        string `json:"lease_token"`
		TurnID            string `json:"turn_id"`
		DispatchMode      string `json:"dispatch_mode"`
		ExecutionAPIKeyID string `json:"execution_api_key_id"`
	}{LeaseToken: leaseToken, TurnID: turnID, DispatchMode: dispatchMode, ExecutionAPIKeyID: executionAPIKeyID})
	var envelope struct {
		Data Admission `json:"data"`
	}
	if err := c.post(ctx, "/internal/v1/crons/occurrences/"+occurrenceID+"/admit", body, &envelope, func(ctx context.Context) error {
		if auth.HasReauthorization(ctx) {
			if err := auth.Reauthorize(ctx); err != nil {
				return err
			}
		}
		if auth.HasKeyReauthorization(ctx) {
			identity, ok := auth.IdentityFromContext(ctx)
			if !ok {
				return auth.ErrInvalidClaims
			}
			return auth.ReauthorizeKey(ctx, identity.ProjectID, executionAPIKeyID)
		}
		return nil
	}); err != nil {
		return Admission{}, err
	}
	if err := envelope.Data.Validate(occurrenceID); err != nil || (envelope.Data.Outcome != "admitted" && envelope.Data.Outcome != "already_admitted") || envelope.Data.ExecutionAPIKeyID == nil {
		return Admission{}, errors.New("invalid cron admission response")
	}
	return envelope.Data, nil
}

func (c *Client) post(ctx context.Context, path string, body []byte, target any, beforeAttempt func(context.Context) error) error {
	if c == nil || c.baseURL == nil || c.auth == nil || !c.auth.Configured() {
		return ErrNotConfigured
	}
	if len(body) > MaxBodyBytes {
		return ErrBodyTooLarge
	}
	bounded, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var response *http.Response
	for attempt := 0; attempt < 2; attempt++ {
		if err := bounded.Err(); err != nil {
			return errors.New("cron control-plane request failed")
		}
		if beforeAttempt != nil {
			if err := beforeAttempt(bounded); err != nil {
				return err
			}
		}
		requestURL := *c.baseURL
		requestURL.Path = path
		request, err := http.NewRequestWithContext(bounded, http.MethodPost, requestURL.String(), bytes.NewReader(body))
		if err != nil {
			return errors.New("cron request failed")
		}
		request.Header.Set("Content-Type", "application/json")
		headers, err := c.auth.Headers(AudienceControlPlane, request.Method, request.URL.EscapedPath(), body)
		if err != nil {
			return err
		}
		for key, values := range headers {
			for _, value := range values {
				request.Header.Add(key, value)
			}
		}
		response, err = c.http.Do(request)
		if err == nil {
			break
		}
		if attempt == 1 || bounded.Err() != nil {
			return errors.New("cron control-plane request failed")
		}
	}
	defer func() { _ = response.Body.Close() }()
	payload, err := io.ReadAll(io.LimitReader(response.Body, MaxBodyBytes+1))
	if err != nil || len(payload) > MaxBodyBytes {
		return errors.New("invalid cron control-plane response")
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return remoteError(response.StatusCode, payload)
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return errors.New("invalid cron control-plane response")
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return errors.New("invalid cron control-plane response")
	}
	return nil
}

func remoteError(status int, body []byte) error {
	var response struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &response) != nil || !remoteCodePattern.MatchString(response.Error.Code) {
		return &Error{Status: status}
	}
	return &Error{Status: status, Code: response.Error.Code}
}

func ValidateDeliveryReceipt(receipt DeliveryReceipt) error {
	if receipt.Status != "accepted" || !ValidID(receipt.OccurrenceID, "occ") || !ValidID(receipt.ChatID, "cht") || !ValidID(receipt.TurnID, "cmpl") || (receipt.DispatchMode != "turn_started" && receipt.DispatchMode != "turn_injected") {
		return fmt.Errorf("invalid cron delivery receipt")
	}
	return nil
}
