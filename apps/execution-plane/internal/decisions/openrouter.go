package decisions

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/openrouter"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

type Client struct {
	HTTP     *http.Client
	Endpoint string
	APIKey   string
	Account  string
	Model    string
	Recorder usage.Recorder
}

func NewClient(apiKey, endpoint, account, model string, recorder usage.Recorder) *Client {
	if endpoint == "" {
		endpoint = "https://openrouter.ai/api/alpha/decisions"
	}
	if model = strings.TrimSpace(model); model == "" {
		model = Model
	}
	return &Client{HTTP: &http.Client{Timeout: 120 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, Endpoint: endpoint, APIKey: apiKey, Account: account, Model: model, Recorder: recorder}
}

func (c *Client) Decide(ctx context.Context, request Request) (Response, error) {
	if err := request.Validate(); err != nil {
		return Response{}, err
	}
	if strings.TrimSpace(c.APIKey) == "" {
		return Response{}, errors.New("decisions: API key not configured")
	}
	if strings.TrimSpace(c.Model) == "" {
		return Response{}, errors.New("decisions: model not configured")
	}
	policy := openrouter.ProviderRouting{Only: openrouter.Policy().Only, AllowFallbacks: new(bool)}
	wire := struct {
		Model     string                     `json:"model"`
		State     any                        `json:"state"`
		Questions map[string]Question        `json:"questions"`
		Provider  openrouter.ProviderRouting `json:"provider"`
	}{c.Model, request.State, request.Questions, policy}
	body, err := json.Marshal(wire)
	if err != nil {
		return Response{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.Endpoint, bytes.NewReader(body))
	if err != nil {
		return Response{}, err
	}
	req.Header.Set("Authorization", "Bearer "+c.APIKey)
	req.Header.Set("Content-Type", "application/json")
	intent, err := usage.Prepare(ctx, c.Recorder, "openrouter", c.Account, c.Model, request.LogicalID)
	if err != nil {
		return Response{}, err
	}
	result := Response{InvocationID: intent.ID}
	observed := usage.Observation{Status: "outcome_unknown", ErrorCode: "transport_outcome_unknown"}
	response, callErr := c.HTTP.Do(req)
	if callErr == nil {
		defer func() { _ = response.Body.Close() }()
		data, readErr := io.ReadAll(io.LimitReader(response.Body, 8<<20+1))
		if readErr != nil || len(data) > 8<<20 {
			callErr = ErrOutcomeUnknown
		} else {
			parseErr := json.Unmarshal(data, &result)
			result.InvocationID = intent.ID
			observed.RequestID = result.ID
			observed.Model = result.Model
			observed.InputTokens = result.Usage.InputTokens
			observed.OutputTokens = result.Usage.OutputTokens
			if cost, err := usage.Decimal(result.Usage.Cost); err == nil {
				observed.Cost = cost
				if cost != nil {
					observed.Currency = "USD"
				}
			}
			if response.StatusCode < 200 || response.StatusCode >= 300 {
				callErr = &HTTPError{response.StatusCode}
				observed.Status = "failed"
				observed.ErrorCode = fmt.Sprintf("http_%d", response.StatusCode)
				if response.StatusCode >= 500 {
					observed.Status = "outcome_unknown"
				}
			} else if parseErr != nil || result.Validate(request) != nil {
				callErr = ErrInvalidResponse
				observed.Status = "failed"
				observed.ErrorCode = "invalid_response"
			} else {
				observed.Status = "completed"
				observed.ErrorCode = ""
			}
		}
	}
	if err := usage.Complete(ctx, c.Recorder, intent, observed); err != nil {
		return result, errors.Join(err, callErr)
	}
	if observed.Status == "outcome_unknown" {
		return result, errors.Join(ErrOutcomeUnknown, callErr)
	}
	return result, callErr
}
