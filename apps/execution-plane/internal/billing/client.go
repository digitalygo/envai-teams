package billing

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
)

const defaultControlPlaneURL = "http://control-plane"

type Config struct {
	ControlPlaneURL string
	ServiceSecret   string
}

func ConfigFromEnv() Config {
	endpoint := os.Getenv("BILLING_CONTROL_PLANE_URL")
	if endpoint == "" {
		endpoint = defaultControlPlaneURL
	}
	return Config{ControlPlaneURL: endpoint, ServiceSecret: os.Getenv("ENVAI_BILLING_SERVICE_SECRET")}
}

func EnabledFromEnv() bool {
	return strings.EqualFold(os.Getenv("BILLING_ENABLED"), "true")
}

type AdmissionRequest struct {
	ProjectID   string `json:"project_id"`
	APIKeyID    string `json:"api_key_id"`
	WorkspaceID string `json:"workspace_id"`
	ChatID      string `json:"chat_id"`
}

type Admission struct {
	Allowed bool `json:"allowed"`
}

type ReservationRequest struct {
	InvocationID string `json:"invocation_id"`
	OwnerToken   string `json:"owner_token"`
	ProjectID    string `json:"project_id"`
	APIKeyID     string `json:"api_key_id"`
	WorkspaceID  string `json:"workspace_id"`
	ChatID       string `json:"chat_id,omitempty"`
	OriginType   string `json:"origin_type"`
	OriginID     string `json:"origin_id"`
	ClaimToken   string `json:"claim_token,omitempty"`
	ClaimFence   int64  `json:"claim_fence,omitempty"`
	Purpose      string `json:"purpose,omitempty"`
	Operation    string `json:"operation,omitempty"`
}

type MaxPrice struct {
	Prompt     DecimalRate `json:"prompt,omitempty"`
	Completion DecimalRate `json:"completion,omitempty"`
	Request    DecimalRate `json:"request,omitempty"`
	Image      DecimalRate `json:"image,omitempty"`
}

type ToolLimits struct {
	MaxPoweredMS   int64 `json:"max_powered_ms"`
	CleanupGraceMS int64 `json:"cleanup_grace_ms"`
}

func (l *ToolLimits) ExecutionWindow() (time.Duration, bool) {
	if l == nil || l.MaxPoweredMS <= 0 || l.CleanupGraceMS <= 0 || l.MaxPoweredMS <= l.CleanupGraceMS {
		return 0, false
	}
	return time.Duration(l.MaxPoweredMS-l.CleanupGraceMS) * time.Millisecond, true
}

type Reservation struct {
	ReservationID string      `json:"reservation_id"`
	MaxAmount     string      `json:"max_amount"`
	Currency      string      `json:"currency"`
	MaxTokens     int         `json:"max_tokens"`
	MaxPrice      MaxPrice    `json:"max_price"`
	ToolLimits    *ToolLimits `json:"tool_limits,omitempty"`
	Status        string      `json:"status"`
}

type SettlementRequest struct {
	InvocationID string `json:"invocation_id"`
	OwnerToken   string `json:"owner_token"`
	ProjectID    string `json:"project_id"`
	APIKeyID     string `json:"api_key_id"`
	WorkspaceID  string `json:"workspace_id"`
	ChatID       string `json:"chat_id,omitempty"`
	OriginType   string `json:"origin_type"`
	OriginID     string `json:"origin_id"`
	ClaimToken   string `json:"claim_token,omitempty"`
	ClaimFence   int64  `json:"claim_fence,omitempty"`
}

type Settlement struct {
	ReservationID string   `json:"reservation_id"`
	Status        string   `json:"status"`
	Notices       []Notice `json:"notices"`
}

type Notice struct {
	ID        string  `json:"id"`
	Type      string  `json:"type"`
	Reason    string  `json:"reason"`
	Scope     string  `json:"scope"`
	Currency  string  `json:"currency"`
	ResetAt   *string `json:"reset_at"`
	Amount    *string `json:"amount,omitempty"`
	Remaining *string `json:"remaining,omitempty"`
}

func (n Notice) Scoped() bool {
	return n.Scope == "project" || n.Scope == "api_key"
}

func (n Notice) MoneyValid() bool {
	if n.Remaining != nil && *n.Remaining != "" && !ValidDecimalAmount(*n.Remaining) {
		return false
	}
	if n.Amount != nil && *n.Amount != "" && !ValidDecimalAmount(*n.Amount) {
		return false
	}
	return true
}

type Error struct {
	Status int
	Code   string
}

func (e *Error) Error() string {
	return fmt.Sprintf("billing: control-plane status %d", e.Status)
}

type DenialError struct {
	Notice Notice
	Code   string
}

func (e *DenialError) Error() string {
	return fmt.Sprintf("billing: admission denied: %s", e.Code)
}

func (e *DenialError) IsLimitReached() bool {
	return e.Notice.Type == "billing.limit_reached"
}

var (
	ErrDisabled         = errors.New("billing is disabled")
	ErrInvalidResponse  = errors.New("invalid billing control-plane response")
	ErrUnavailable      = errors.New("billing control-plane unavailable")
	ErrQuoteUnavailable = errors.New("billing: quote unavailable for paid operation")
)

type dataEnvelope struct {
	Data json.RawMessage `json:"data"`
}

type errorEnvelope struct {
	Error struct {
		Type    string `json:"type"`
		Code    string `json:"code"`
		Details struct {
			Notice Notice `json:"notice"`
		} `json:"details"`
	} `json:"error"`
}

type Client struct {
	baseURL    *url.URL
	auth       *Authenticator
	httpClient *http.Client
}

func parseBaseURL(raw string) (*url.URL, error) {
	parsed, err := url.Parse(raw)
	if err != nil || parsed == nil || parsed.Opaque != "" || parsed.User != nil || parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" || parsed.RawFragment != "" || strings.Contains(raw, "#") || strings.Contains(raw, "?") || (parsed.Path != "" && parsed.Path != "/") || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" {
		return nil, ErrInvalidAuth
	}
	parsed.Path = ""
	parsed.RawPath = ""
	return parsed, nil
}

func NewClient(config Config) (*Client, error) {
	base, err := parseBaseURL(config.ControlPlaneURL)
	if err != nil {
		return nil, err
	}
	authenticator := NewAuthenticator(config.ServiceSecret)
	if !authenticator.Configured() {
		return nil, ErrNotConfigured
	}
	return &Client{
		baseURL:    base,
		auth:       authenticator,
		httpClient: &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}, nil
}

func (c *Client) Configured() bool {
	return c != nil && c.auth != nil && c.auth.Configured()
}

func (c *Client) CheckAdmission(ctx context.Context, request AdmissionRequest) (Admission, error) {
	if err := validateAdmission(request); err != nil {
		return Admission{}, err
	}
	body, err := json.Marshal(request)
	if err != nil {
		return Admission{}, ErrInvalidResponse
	}
	var admission Admission
	if err := c.post(ctx, "/internal/v1/billing/admissions/check", body, &admission, nil); err != nil {
		return Admission{}, err
	}
	if !admission.Allowed {
		return Admission{}, ErrInvalidResponse
	}
	return admission, nil
}

func (c *Client) Reserve(ctx context.Context, request ReservationRequest) (Reservation, error) {
	if err := validateReservation(request); err != nil {
		return Reservation{}, err
	}
	body, err := json.Marshal(request)
	if err != nil {
		return Reservation{}, ErrInvalidResponse
	}
	var reservation Reservation
	if err := c.post(ctx, "/internal/v1/billing/reservations", body, &reservation, nil); err != nil {
		return Reservation{}, err
	}
	if reservation.ReservationID == "" || reservation.Status != "held" || reservation.Currency != "EUR" || reservation.MaxAmount == "" {
		return Reservation{}, ErrInvalidResponse
	}
	return reservation, nil
}

func (c *Client) Settle(ctx context.Context, reservationID string, request SettlementRequest) (Settlement, error) {
	if !ValidReservationID(reservationID) {
		return Settlement{}, ErrInvalidResponse
	}
	if err := validateSettlement(request); err != nil {
		return Settlement{}, err
	}
	body, err := json.Marshal(request)
	if err != nil {
		return Settlement{}, ErrInvalidResponse
	}
	var settlement Settlement
	if err := c.post(ctx, "/internal/v1/billing/reservations/"+reservationID+"/settle", body, &settlement, nil); err != nil {
		return Settlement{}, err
	}
	if settlement.ReservationID != reservationID || settlement.Status == "" {
		return Settlement{}, ErrInvalidResponse
	}
	for _, notice := range settlement.Notices {
		if !notice.MoneyValid() {
			return Settlement{}, ErrInvalidResponse
		}
	}
	return settlement, nil
}

func (c *Client) Release(ctx context.Context, reservationID string, request SettlementRequest) (Settlement, error) {
	if !ValidReservationID(reservationID) {
		return Settlement{}, ErrInvalidResponse
	}
	if err := validateSettlement(request); err != nil {
		return Settlement{}, err
	}
	body, err := json.Marshal(request)
	if err != nil {
		return Settlement{}, ErrInvalidResponse
	}
	var settlement Settlement
	if err := c.post(ctx, "/internal/v1/billing/reservations/"+reservationID+"/release", body, &settlement, nil); err != nil {
		return Settlement{}, err
	}
	if settlement.ReservationID != reservationID || settlement.Status == "" {
		return Settlement{}, ErrInvalidResponse
	}
	for _, notice := range settlement.Notices {
		if !notice.MoneyValid() {
			return Settlement{}, ErrInvalidResponse
		}
	}
	return settlement, nil
}

func (c *Client) post(ctx context.Context, path string, body []byte, target any, beforeAttempt func(context.Context) error) error {
	if c == nil || c.baseURL == nil || !c.auth.Configured() {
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
			return ErrUnavailable
		}
		if beforeAttempt != nil {
			if err := beforeAttempt(bounded); err != nil {
				return err
			}
		}
		requestURL := *c.baseURL
		requestURL.Path = path
		request, err := http.NewRequestWithContext(bounded, http.MethodPost, requestURL.String(), strings.NewReader(string(body)))
		if err != nil {
			return ErrUnavailable
		}
		request.Header.Set("Content-Type", "application/json")
		headers, err := c.auth.Headers(http.MethodPost, path, body)
		if err != nil {
			return err
		}
		for key, values := range headers {
			for _, value := range values {
				request.Header.Add(key, value)
			}
		}
		response, err = c.httpClient.Do(request)
		if err == nil {
			break
		}
		if attempt == 1 || bounded.Err() != nil {
			return ErrUnavailable
		}
	}
	defer func() { _ = response.Body.Close() }()
	payload, err := io.ReadAll(io.LimitReader(response.Body, MaxBodyBytes+1))
	if err != nil || len(payload) > MaxBodyBytes {
		return ErrInvalidResponse
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return remoteError(response.StatusCode, payload)
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	var envelope dataEnvelope
	if err := decoder.Decode(&envelope); err != nil || len(envelope.Data) == 0 || !json.Valid(envelope.Data) {
		return ErrInvalidResponse
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return ErrInvalidResponse
	}
	strict := json.NewDecoder(bytes.NewReader(envelope.Data))
	strict.DisallowUnknownFields()
	if err := strict.Decode(target); err != nil {
		return ErrInvalidResponse
	}
	if err := strict.Decode(new(any)); err != io.EOF {
		return ErrInvalidResponse
	}
	return nil
}

func remoteError(status int, body []byte) error {
	if status == http.StatusPaymentRequired {
		var denial errorEnvelope
		if err := json.Unmarshal(body, &denial); err == nil && denial.Error.Type == "billing_error" && denial.Error.Details.Notice.ID != "" && denial.Error.Details.Notice.MoneyValid() {
			notice := denial.Error.Details.Notice
			code := denial.Error.Code
			if code == "" {
				code = notice.Type
			}
			return &DenialError{Notice: notice, Code: code}
		}
		return &Error{Status: status}
	}
	var envelope errorEnvelope
	if err := json.Unmarshal(body, &envelope); err == nil && remoteCodePattern.MatchString(envelope.Error.Code) {
		return &Error{Status: status, Code: envelope.Error.Code}
	}
	return &Error{Status: status}
}

var remoteCodePattern = regexp.MustCompile(`^[a-z][a-z0-9_.]{0,63}$`)

var externalIDPattern = regexp.MustCompile(`^[a-z]+_[0-7][0-9a-hjkmnp-tv-zA-HJKMNP-TV-Z]{25}$`)

var decimalAmountPattern = regexp.MustCompile(`^(?:0|[1-9][0-9]{0,17})(?:\.[0-9]{1,12})?$`)

func ValidDecimalAmount(value string) bool {
	return decimalAmountPattern.MatchString(value)
}

func ValidReservationID(value string) bool {
	return strings.HasPrefix(value, "bres_") && externalIDPattern.MatchString(value)
}

func ValidExternalID(value string) bool {
	return externalIDPattern.MatchString(value)
}

func validateAdmission(request AdmissionRequest) error {
	if !ValidExternalID(request.ProjectID) || !ValidExternalID(request.APIKeyID) || !ValidExternalID(request.WorkspaceID) || !ValidExternalID(request.ChatID) {
		return ErrInvalidResponse
	}
	return nil
}

func validateReservation(request ReservationRequest) error {
	if !ValidExternalID(request.InvocationID) || request.OwnerToken == "" || !ValidExternalID(request.ProjectID) || !ValidExternalID(request.APIKeyID) || !ValidExternalID(request.WorkspaceID) {
		return ErrInvalidResponse
	}
	if request.ChatID != "" && !ValidExternalID(request.ChatID) {
		return ErrInvalidResponse
	}
	switch request.OriginType {
	case "turn", "wiki_operation", "upload", "classification":
	default:
		return ErrInvalidResponse
	}
	if request.OriginID == "" || len(request.OriginID) > 80 || request.ClaimFence < 0 {
		return ErrInvalidResponse
	}
	if (request.ClaimToken == "") != (request.ClaimFence == 0) {
		return ErrInvalidResponse
	}
	if len(request.Purpose) > 120 || len(request.Operation) > 120 {
		return ErrInvalidResponse
	}
	return nil
}

func validateSettlement(request SettlementRequest) error {
	return validateReservation(ReservationRequest{
		InvocationID: request.InvocationID,
		OwnerToken:   request.OwnerToken,
		ProjectID:    request.ProjectID,
		APIKeyID:     request.APIKeyID,
		WorkspaceID:  request.WorkspaceID,
		ChatID:       request.ChatID,
		OriginType:   request.OriginType,
		OriginID:     request.OriginID,
		ClaimToken:   request.ClaimToken,
		ClaimFence:   request.ClaimFence,
	})
}
