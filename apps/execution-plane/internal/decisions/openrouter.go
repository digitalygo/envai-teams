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

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/billing"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/openrouter"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

type BillingLedger interface {
	Enabled() bool
	Reserve(ctx context.Context, intent usage.Intent, operation string) (billing.Reservation, error)
	Settle(ctx context.Context, intent usage.Intent, reservationID string) (billing.Settlement, []billing.Notice, error)
	Release(ctx context.Context, intent usage.Intent, reservationID string) error
}

type Client struct {
	HTTP     *http.Client
	Endpoint string
	APIKey   string
	Account  string
	Model    string
	Recorder usage.Recorder
	Billing  BillingLedger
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
	wire := decisionWireRequest{Model: c.Model, State: request.State, Questions: request.Questions, Provider: decisionProviderRouting{ProviderRouting: policy}}
	intent, err := usage.Prepare(ctx, c.Recorder, "openrouter", c.Account, c.Model, request.LogicalID)
	if err != nil {
		return Response{}, err
	}
	var reservation billing.Reservation
	if c.Billing != nil && c.Billing.Enabled() {
		reservation, err = c.Billing.Reserve(ctx, intent, usage.BillingOperation(intent.Scope))
		if err != nil {
			c.recordDeniedDecision(ctx, intent, err)
			return Response{}, err
		}
		if err := applyDecisionSpendBounds(&wire, reservation); err != nil {
			releaseErr := c.releaseNoCallDecision(ctx, intent, reservation)
			return Response{}, errors.Join(fmt.Errorf("decisions: %w", err), releaseErr)
		}
	}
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
	if reservation.ReservationID != "" {
		settleCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		if _, _, settleErr := c.Billing.Settle(settleCtx, intent, reservation.ReservationID); settleErr != nil {
			callErr = errors.Join(ErrOutcomeUnknown, callErr, settleErr)
		}
		cancel()
	}
	if observed.Status == "outcome_unknown" {
		return result, errors.Join(ErrOutcomeUnknown, callErr)
	}
	return result, callErr
}

func (c *Client) recordDeniedDecision(ctx context.Context, intent usage.Intent, resErr error) {
	if c.Recorder == nil || intent.ID == "" {
		return
	}
	finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	_ = usage.Complete(finishCtx, c.Recorder, intent, billing.DeniedObservation(resErr))
}

func (c *Client) releaseNoCallDecision(ctx context.Context, intent usage.Intent, reservation billing.Reservation) error {
	finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if err := usage.Complete(finishCtx, c.Recorder, intent, usage.NoCallObservation()); err != nil {
		return err
	}
	releaseCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	return c.Billing.Release(releaseCtx, intent, reservation.ReservationID)
}

type decisionWireRequest struct {
	Model     string                  `json:"model"`
	State     any                     `json:"state"`
	Questions map[string]Question     `json:"questions"`
	Provider  decisionProviderRouting `json:"provider"`
}

type decisionProviderRouting struct {
	openrouter.ProviderRouting
	MaxPrice *decisionProviderMaxPrice          `json:"max_price,omitempty"`
	Options  map[string]decisionProviderOptions `json:"options,omitempty"`
}

type decisionProviderMaxPrice struct {
	Prompt     string `json:"prompt,omitempty"`
	Completion string `json:"completion,omitempty"`
	Request    string `json:"request,omitempty"`
	Image      string `json:"image,omitempty"`
}

type decisionProviderOptions struct {
	MaxTokens int `json:"max_tokens"`
}

var errDecisionSpendBound = errors.New("invalid spend bound from billing reservation")

func applyDecisionSpendBounds(wire *decisionWireRequest, reservation billing.Reservation) error {
	if reservation.ReservationID == "" {
		return nil
	}
	if reservation.MaxTokens <= 0 {
		return errDecisionSpendBound
	}
	rates, err := reservation.MaxPrice.Rates()
	if err != nil {
		return errDecisionSpendBound
	}
	if !rates.Empty() && (rates.Prompt.Empty() || rates.Completion.Empty() || rates.Request.Empty()) {
		return errDecisionSpendBound
	}
	options := make(map[string]decisionProviderOptions, len(wire.Provider.Only))
	for _, provider := range wire.Provider.Only {
		options[provider] = decisionProviderOptions{MaxTokens: reservation.MaxTokens}
	}
	if rates.Empty() {
		wire.Provider.MaxPrice = nil
	} else {
		wire.Provider.MaxPrice = &decisionProviderMaxPrice{
			Prompt:     string(rates.Prompt),
			Completion: string(rates.Completion),
			Request:    string(rates.Request),
			Image:      string(rates.Image),
		}
	}
	require := true
	wire.Provider.RequireParameters = &require
	wire.Provider.Options = options
	return nil
}
