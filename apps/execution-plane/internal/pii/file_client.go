package pii

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"strings"
	"unicode/utf8"
)

type FileClient struct {
	endpoint   *url.URL
	token      string
	httpClient *http.Client
}

func placeholderOccurrences(text string) int {
	count := 0
	for _, token := range placeholderTokenPattern.FindAllString(text, -1) {
		if _, _, ok := parsePlaceholder(token); ok {
			count++
		}
	}
	return count
}

func NewFileClient(config ClientConfig) (*FileClient, error) {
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
	pin, pinErr := parsePinnedIP(config.PinnedIP)
	if pinErr != nil || !isPinnedPIIHostname(base.Hostname(), pin) {
		return nil, ErrInvalidConfig
	}
	timeout := config.Timeout
	if timeout == 0 {
		timeout = defaultAnalysisTimeout
	}
	if timeout < 0 {
		return nil, ErrInvalidConfig
	}
	httpClient := pinnedHTTPClient(base, pin, timeout)
	httpClient.Timeout = timeout
	httpClient.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	path := strings.TrimRight(base.Path, "/") + "/api/v1/analyses"
	endpoint := *base
	endpoint.Path = path
	endpoint.RawPath = ""
	return &FileClient{endpoint: &endpoint, token: config.Token, httpClient: httpClient}, nil
}

func validateFileInputs(files []FileInput) error {
	if len(files) == 0 {
		return ErrInvalidFile
	}
	total := int64(0)
	for _, file := range files {
		if len(file.Data) == 0 {
			return ErrInvalidFile
		}
		if len(file.Data) > MaxFileBytes {
			return ErrFileTooLarge
		}
		total += int64(len(file.Data))
		if total > MaxMultipartBytes {
			return ErrFileTooLarge
		}
	}
	return nil
}

func validateFileResultInputs(dictionary map[string]string, text string, files []FileInput) error {
	if err := validateMapping(dictionary); err != nil {
		return err
	}
	if text != "" {
		if !utf8.ValidString(text) || !hasNonSpace(text) {
			return ErrInvalidText
		}
	}
	return validateFileInputs(files)
}

func (c *FileClient) IsPinned() bool {
	return c != nil && c.httpClient != nil
}

func (c *FileClient) AnalyzeFiles(ctx context.Context, files []FileInput, text string, dictionary map[string]string) (FileResult, error) {
	if c == nil || c.endpoint == nil || c.token == "" || c.httpClient == nil {
		return FileResult{}, ErrInvalidConfig
	}
	if err := validateFileResultInputs(dictionary, text, files); err != nil {
		return FileResult{}, err
	}
	seed := copyMapping(dictionary)
	seedJSON, err := json.Marshal(seed)
	if err != nil {
		return FileResult{}, ErrInvalidResponse
	}
	categoriesJSON, err := json.Marshal(analysisCategories())
	if err != nil {
		return FileResult{}, ErrInvalidResponse
	}
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for index, file := range files {
		name := fmt.Sprintf("file_%d.pdf", index+1)
		header := make(textproto.MIMEHeader)
		header.Set("Content-Disposition", fmt.Sprintf(`form-data; name="files"; filename="%s"`, name))
		if file.MIME != "" {
			header.Set("Content-Type", file.MIME)
		} else {
			header.Set("Content-Type", "application/octet-stream")
		}
		part, err := writer.CreatePart(header)
		if err != nil {
			return FileResult{}, ErrTransport
		}
		if _, err := part.Write(file.Data); err != nil {
			return FileResult{}, ErrTransport
		}
	}
	if text != "" {
		if err := writer.WriteField("text", text); err != nil {
			return FileResult{}, ErrTransport
		}
	}
	if err := writer.WriteField("dictionary", string(seedJSON)); err != nil {
		return FileResult{}, ErrTransport
	}
	if err := writer.WriteField("categories", string(categoriesJSON)); err != nil {
		return FileResult{}, ErrTransport
	}
	if err := writer.Close(); err != nil {
		return FileResult{}, ErrTransport
	}
	if int64(body.Len()) > MaxMultipartBytes {
		return FileResult{}, ErrFileTooLarge
	}
	timeout := c.httpClient.Timeout
	if timeout == 0 {
		timeout = defaultAnalysisTimeout
	}
	requestContext, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	request, err := http.NewRequestWithContext(requestContext, http.MethodPost, c.endpoint.String(), bytes.NewReader(body.Bytes()))
	if err != nil {
		return FileResult{}, ErrTransport
	}
	request.Header.Set("Authorization", "Bearer "+c.token)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	request.Header.Set("Accept", "application/json")
	response, err := c.httpClient.Do(request)
	if err != nil {
		if requestContext.Err() != nil {
			return FileResult{}, fmt.Errorf("%w: %w", ErrTransport, requestContext.Err())
		}
		return FileResult{}, fmt.Errorf("%w: request failed", ErrTransport)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return FileResult{}, readHTTPError(response)
	}
	if response.ContentLength > MaxResponseBytes {
		return FileResult{}, ErrResponseTooLarge
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, MaxResponseBytes+1))
	if err != nil {
		return FileResult{}, fmt.Errorf("%w: response read failed", ErrTransport)
	}
	if len(raw) > MaxResponseBytes {
		return FileResult{}, ErrResponseTooLarge
	}
	if !utf8.Valid(raw) {
		return FileResult{}, ErrInvalidResponse
	}
	var decoded analysisResponse
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&decoded); err != nil {
		return FileResult{}, ErrInvalidResponse
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return FileResult{}, ErrInvalidResponse
	}
	if decoded.DictionaryDelta == nil {
		return FileResult{}, ErrInvalidResponse
	}
	if err := validateAnalysisDeltaCategories(decoded.DictionaryDelta); err != nil {
		return FileResult{}, fmt.Errorf("%w: %w", ErrInvalidResponse, err)
	}
	wantResults := len(files)
	hasText := text != ""
	if hasText {
		wantResults++
	}
	if len(decoded.Results) != wantResults {
		return FileResult{}, ErrInvalidResponse
	}
	for index := range files {
		if decoded.Results[index].InputID != fmt.Sprintf("file_%d", index+1) {
			return FileResult{}, ErrInvalidResponse
		}
	}
	textIndex := -1
	if hasText {
		textIndex = len(files)
		if decoded.Results[textIndex].InputID != "text" {
			return FileResult{}, ErrInvalidResponse
		}
	}
	outputs := make([]string, len(decoded.Results))
	aggregate := 0
	for index, entry := range decoded.Results {
		if entry.Statistics == nil || entry.Statistics.PlaceholderCount < 0 {
			return FileResult{}, ErrInvalidResponse
		}
		if !utf8.ValidString(entry.AnonymizedText) || !hasNonSpace(entry.AnonymizedText) {
			return FileResult{}, ErrInvalidResponse
		}
		if entry.Statistics.PlaceholderCount != placeholderOccurrences(entry.AnonymizedText) {
			return FileResult{}, ErrInvalidResponse
		}
		aggregate += utf8.RuneCountInString(entry.AnonymizedText)
		if aggregate > MaxAggregateChars {
			return FileResult{}, ErrResponseTooLarge
		}
		outputs[index] = entry.AnonymizedText
	}
	next, err := mergeMappings(seed, decoded.DictionaryDelta)
	if err != nil {
		return FileResult{}, fmt.Errorf("%w: %w", ErrInvalidResponse, err)
	}
	if err := validateAdvancingDelta(seed, decoded.DictionaryDelta, text); err != nil {
		return FileResult{}, fmt.Errorf("%w: %w", ErrInvalidResponse, err)
	}
	if err := validateDelta(seed, decoded.DictionaryDelta); err != nil {
		return FileResult{}, fmt.Errorf("%w: %w", ErrInvalidResponse, err)
	}
	for _, output := range outputs {
		if err := ValidatePlaceholderReferences(output, next); err != nil {
			return FileResult{}, fmt.Errorf("%w: %w", ErrInvalidResponse, err)
		}
	}
	for key := range decoded.DictionaryDelta {
		found := false
		for _, output := range outputs {
			if strings.Contains(output, key) {
				found = true
				break
			}
		}
		if !found {
			return FileResult{}, ErrInvalidResponse
		}
	}
	result := FileResult{Files: append([]string(nil), outputs[:len(files)]...), Delta: copyMapping(decoded.DictionaryDelta), HasText: hasText}
	if textIndex >= 0 {
		result.Text = outputs[textIndex]
	}
	return result, nil
}
