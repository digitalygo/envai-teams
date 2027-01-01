package pii

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

const defaultAnalysisTimeout = 90 * time.Second

type ClientConfig struct {
	BaseURL    string
	Token      string
	Timeout    time.Duration
	HTTPClient *http.Client
	PinnedIP   string
}

type Client struct {
	endpoint   *url.URL
	token      string
	timeout    time.Duration
	httpClient *http.Client
	pinned     bool
}

type analysisRequest struct {
	Text       string            `json:"text"`
	Dictionary map[string]string `json:"dictionary"`
	Categories []string          `json:"categories"`
}

// analysisCategories is the explicit Teams-wide allocation policy for fresh
// PII detections. CanonicalCategories remains the independent validation
// vocabulary, including older signed tokens and dictionary entries.
func analysisCategories() []string {
	return []string{
		"BUILDINGNUM", "CATASTO", "CF", "CREDITCARDNUMBER", "EMAIL",
		"FULLNAME", "IBAN", "ID_DOC", "ORG", "PIVA", "STREET", "TARGA",
		"TELEPHONENUM", "ZIPCODE",
	}
}

func validateAnalysisDeltaCategories(delta map[string]string) error {
	categories := analysisCategories()
	for token := range delta {
		label, _, ok := parsePlaceholder(token)
		if !ok || !slices.Contains(categories, label) {
			return ErrPlaceholder
		}
	}
	return nil
}

type analysisStatistics struct {
	PlaceholderCount int `json:"placeholder_count"`
}

type analysisResult struct {
	InputID        string              `json:"input_id"`
	AnonymizedText string              `json:"anonymized_text"`
	Statistics     *analysisStatistics `json:"statistics"`
}

type analysisResponse struct {
	Results         []analysisResult  `json:"results"`
	DictionaryDelta map[string]string `json:"dictionary_delta"`
}

func NewClient(config ClientConfig) (*Client, error) {
	if config.Token == "" || strings.TrimSpace(config.Token) != config.Token || strings.ContainsAny(config.Token, "\r\n") {
		return nil, ErrInvalidConfig
	}
	base, err := url.Parse(config.BaseURL)
	if err != nil || base.Scheme == "" || base.Host == "" || base.Opaque != "" || base.User != nil || base.RawQuery != "" || base.Fragment != "" {
		return nil, ErrInvalidConfig
	}
	if base.Scheme != "http" && base.Scheme != "https" {
		return nil, ErrInvalidConfig
	}
	timeout := config.Timeout
	if timeout == 0 {
		timeout = defaultAnalysisTimeout
	}
	if timeout < 0 {
		return nil, ErrInvalidConfig
	}
	var pin net.IP
	if strings.TrimSpace(config.PinnedIP) != "" {
		parsed, parseErr := parsePinnedIP(config.PinnedIP)
		if parseErr != nil || !isPinnedPIIHostname(base.Hostname(), parsed) {
			return nil, ErrInvalidConfig
		}
		pin = parsed
	}
	var httpClient *http.Client
	if pin != nil {
		httpClient = pinnedHTTPClient(base, pin, timeout)
	} else if config.HTTPClient == nil {
		httpClient = &http.Client{}
	} else {
		copied := *config.HTTPClient
		httpClient = &copied
	}
	httpClient.Timeout = timeout
	httpClient.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	path := strings.TrimRight(base.Path, "/") + "/api/v1/analyses"
	endpoint := *base
	endpoint.Path = path
	endpoint.RawPath = ""
	return &Client{endpoint: &endpoint, token: config.Token, timeout: timeout, httpClient: httpClient, pinned: pin != nil}, nil
}

func (c *Client) IsPinned() bool {
	return c != nil && c.pinned
}

func (c *Client) RouteTag() string {
	if c == nil || c.endpoint == nil {
		return "other"
	}
	return routeTagForHost(c.endpoint.Hostname())
}

func routeTagForHost(host string) string {
	normalized := strings.ToLower(strings.TrimSpace(host))
	if normalized == "pii" || normalized == "localhost" {
		return "local"
	}
	if ip := net.ParseIP(normalized); ip != nil && (ip.IsLoopback() || ip.IsPrivate()) {
		return "local"
	}
	if normalized == "datacrunch.io" || strings.HasSuffix(normalized, ".datacrunch.io") || strings.Contains(normalized, "verda") {
		return "verda"
	}
	return "other"
}

func (c *Client) Analyze(ctx context.Context, text string, dictionary map[string]string) (string, map[string]string, error) {
	if !utf8.ValidString(text) || !hasNonSpace(text) {
		return "", nil, ErrInvalidText
	}
	if err := validateMapping(dictionary); err != nil {
		return "", nil, err
	}
	payload, err := json.Marshal(analysisRequest{Text: text, Dictionary: copyMapping(dictionary), Categories: analysisCategories()})
	if err != nil {
		return "", nil, ErrInvalidResponse
	}
	if len(payload) > MaxRequestBytes {
		return "", nil, ErrRequestTooLarge
	}
	requestContext, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	request, err := http.NewRequestWithContext(requestContext, http.MethodPost, c.endpoint.String(), bytes.NewReader(payload))
	if err != nil {
		return "", nil, ErrTransport
	}
	request.Header.Set("Authorization", "Bearer "+c.token)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	response, err := c.httpClient.Do(request)
	if err != nil {
		if requestContext.Err() != nil {
			return "", nil, fmt.Errorf("%w: %w", ErrTransport, requestContext.Err())
		}
		return "", nil, fmt.Errorf("%w: request failed", ErrTransport)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return "", nil, readHTTPError(response)
	}
	if response.ContentLength > MaxResponseBytes {
		return "", nil, ErrResponseTooLarge
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, MaxResponseBytes+1))
	if err != nil {
		return "", nil, fmt.Errorf("%w: response read failed", ErrTransport)
	}
	if len(body) > MaxResponseBytes {
		return "", nil, ErrResponseTooLarge
	}
	if !utf8.Valid(body) {
		return "", nil, ErrInvalidResponse
	}
	var decoded analysisResponse
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&decoded); err != nil {
		return "", nil, ErrInvalidResponse
	}
	var trailing any
	if err = decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return "", nil, ErrInvalidResponse
	}
	if len(decoded.Results) != 1 || decoded.Results[0].InputID != "text" || decoded.DictionaryDelta == nil {
		return "", nil, ErrInvalidResponse
	}
	if err := validateAnalysisDeltaCategories(decoded.DictionaryDelta); err != nil {
		return "", nil, fmt.Errorf("%w: %w", ErrInvalidResponse, err)
	}
	anonymized := decoded.Results[0].AnonymizedText
	if _, err = validateTurnMapping(copyMapping(dictionary), text, anonymized, decoded.DictionaryDelta); err != nil {
		return "", nil, fmt.Errorf("%w: %w", ErrInvalidResponse, err)
	}
	return anonymized, copyMapping(decoded.DictionaryDelta), nil
}

func readHTTPError(response *http.Response) error {
	body, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
	var decoded struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(body, &decoded)
	return &HTTPError{Status: response.StatusCode, Code: sanitizeCode(decoded.Code)}
}

func parsePinnedIP(raw string) (net.IP, error) {
	pin := net.ParseIP(strings.TrimSpace(raw))
	if pin == nil || (!pin.IsPrivate() && !pin.IsLoopback()) {
		return nil, ErrInvalidConfig
	}
	return pin, nil
}

func isPinnedPIIHostname(hostname string, pin net.IP) bool {
	host := strings.ToLower(strings.TrimSpace(hostname))
	if host == "" || pin == nil {
		return false
	}
	if host == "pii" || host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.Equal(pin)
}

func pinnedHTTPClient(base *url.URL, pin net.IP, timeout time.Duration) *http.Client {
	port := base.Port()
	if port == "" {
		port = "80"
		if base.Scheme == "https" {
			port = "443"
		}
	}
	address := net.JoinHostPort(pin.String(), port)
	transport := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			dialer := net.Dialer{}
			return dialer.DialContext(ctx, "tcp", address)
		},
		TLSHandshakeTimeout: 10 * time.Second,
		ForceAttemptHTTP2:   true,
	}
	if base.Scheme == "https" {
		transport.TLSClientConfig = &tls.Config{ServerName: base.Hostname()}
	}
	return &http.Client{
		Transport: transport,
		Timeout:   timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func sanitizeCode(code string) string {
	switch code {
	case "invalid_request", "invalid_seed", "seed_conflict", "allocation_exhausted", "payload_too_large", "unsupported_media_type", "unsupported_file_type", "empty_file", "unreadable_file", "no_extractable_text", "unauthorized", "busy", "unavailable", "deadline_exceeded", "internal_error":
		return code
	default:
		return ""
	}
}
