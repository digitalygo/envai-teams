package orchestrator

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Exa client for the exa_search and exa_contents subagent tools, ported from
// the pi exact_exa extension. The API is HTTP only and the response text is
// truncated by whole lines (no temp files: the execution plane persists no
// tool output).

const (
	// exaMaxOutputBytes caps the tool output text; it mirrors the extension
	// output cap at a size sensible for the runtime context.
	exaMaxOutputBytes = 40_000
	// exaMaxURLs is the maximum number of URLs accepted by exa_contents.
	exaMaxURLs = 10
)

// exaRequestTimeout bounds a single Exa API call; a var so tests can
// shorten it.
var exaRequestTimeout = 30 * time.Second

// exaBaseURL is the Exa API origin; overridden in tests to point at an
// httptest server.
var exaBaseURL = "https://api.exa.ai"

// exaAPIKeyNames are the environment variables holding the Exa API key, in
// lookup order.
var exaAPIKeyNames = []string{"EXA_API_KEY", "EXA_API_TOKEN"}

var (
	exaSearchTypes       = []string{"auto", "fast", "instant", "deep-lite", "deep", "deep-reasoning"}
	exaContentCategories = []string{"company", "publication", "news", "personal site", "financial report", "people"}
	exaUserLocationRe    = regexp.MustCompile(`^[A-Za-z]{2}$`)
)

// exaSearchToolParams is the JSON schema of the exa_search tool, mirroring
// the extension SearchParams.
var exaSearchToolParams = map[string]any{
	"type":     "object",
	"required": []string{"query"},
	"properties": map[string]any{
		"query":              map[string]any{"type": "string", "description": "Web search query."},
		"numResults":         map[string]any{"type": "integer", "description": "Number of results to return. Defaults to 10.", "minimum": 1, "maximum": 100},
		"type":               map[string]any{"type": "string", "enum": exaSearchTypes, "description": "Search type. Defaults to auto.", "default": "auto"},
		"category":           map[string]any{"type": "string", "enum": exaContentCategories, "description": "Restrict results to a content category."},
		"startPublishedDate": map[string]any{"type": "string", "description": "Only results published on or after this ISO 8601 date."},
		"endPublishedDate":   map[string]any{"type": "string", "description": "Only results published on or before this ISO 8601 date."},
		"includeDomains":     map[string]any{"type": "array", "items": map[string]any{"type": "string", "description": "Domain to include, for example example.com."}, "description": "Only results from these domains."},
		"excludeDomains":     map[string]any{"type": "array", "items": map[string]any{"type": "string", "description": "Domain to exclude, for example example.com."}, "description": "Exclude results from these domains."},
		"userLocation":       map[string]any{"type": "string", "description": "Two-letter ISO country code used to tailor results, for example US."},
		"text":               map[string]any{"type": "boolean", "description": "Include the full page text per result. Costs more.", "default": false},
		"highlights":         map[string]any{"type": "boolean", "description": "Include relevant text highlights per result. Cheaper than full text. Defaults to true.", "default": true},
		"summary":            map[string]any{"type": "boolean", "description": "Include an LLM-written summary per result. Costs more.", "default": false},
	},
}

// exaContentsToolParams is the JSON schema of the exa_contents tool,
// mirroring the extension ContentsParams.
var exaContentsToolParams = map[string]any{
	"type":     "object",
	"required": []string{"urls"},
	"properties": map[string]any{
		"urls":             map[string]any{"type": "array", "items": map[string]any{"type": "string", "description": "HTTPS page URL to fetch."}, "description": "One to ten HTTPS URLs.", "minItems": 1, "maxItems": exaMaxURLs},
		"text":             map[string]any{"type": "boolean", "description": "Include the page text. Defaults to true.", "default": true},
		"maxCharacters":    map[string]any{"type": "integer", "description": "Maximum characters of text to return per page. Only used when text is true.", "minimum": 1},
		"includeHtmlTags":  map[string]any{"type": "boolean", "description": "Keep HTML tags in the returned text. Defaults to false.", "default": false},
		"highlights":       map[string]any{"type": "boolean", "description": "Include relevant highlights per page. Defaults to false.", "default": false},
		"summary":          map[string]any{"type": "boolean", "description": "Include an LLM-written summary per page. Defaults to false.", "default": false},
		"maxAgeHours":      map[string]any{"type": "integer", "description": "Only fetch pages cached within this many hours.", "minimum": 1},
		"livecrawlTimeout": map[string]any{"type": "integer", "description": "Timeout in milliseconds for live crawling pages not in the cache.", "minimum": 1},
	},
}

// exaAPIKey returns the configured Exa API key from the environment, or a
// structured "not configured" error.
func exaAPIKey() (string, error) {
	for _, name := range exaAPIKeyNames {
		if v := strings.TrimSpace(os.Getenv(name)); v != "" {
			return v, nil
		}
	}
	return "", toolErr("exa_not_configured",
		"Exa API key not configured. Set EXA_API_KEY (or EXA_API_TOKEN). Create a key at https://dashboard.exa.ai/api-keys.")
}

// requestExa posts body to the given Exa API path and returns the parsed
// JSON object. It honors ctx for cancellation, applies the 30s timeout and
// maps HTTP, network and parse failures to structured errors.
func requestExa(ctx context.Context, path string, body map[string]any) (map[string]any, error) {
	apiKey, err := exaAPIKey()
	if err != nil {
		return nil, err
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, toolErr("exa_error", "Could not serialize the Exa API request: "+err.Error())
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, exaBaseURL+path, bytes.NewReader(payload))
	if err != nil {
		return nil, toolErr("exa_error", err.Error())
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "pi-exa-extension/1.0")
	req.Header.Set("x-api-key", apiKey)

	client := &http.Client{Timeout: exaRequestTimeout}
	resp, err := client.Do(req)
	if err != nil {
		switch {
		case errors.Is(err, context.Canceled):
			return nil, toolErr("exa_error", "Exa API request cancelled.")
		case errors.Is(err, context.DeadlineExceeded):
			return nil, toolErr("exa_error", fmt.Sprintf("Exa API request timed out after %d seconds.", int(exaRequestTimeout.Seconds())))
		default:
			return nil, toolErr("exa_error", "Could not reach the Exa API: "+err.Error())
		}
	}
	defer func() { _ = resp.Body.Close() }()
	responseText, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, toolErr("exa_error", "Could not read the Exa API response: "+err.Error())
	}

	var record map[string]any
	decoder := json.NewDecoder(bytes.NewReader(responseText))
	decoder.UseNumber()
	if err := decoder.Decode(&record); err != nil {
		record = nil
	}
	captureExaCost(ctx, record)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, exaHTTPError(resp.StatusCode, resp.Status, record, responseText)
	}
	if record == nil {
		return nil, toolErr("exa_error", "Exa API returned an unexpected non-JSON response.")
	}
	return record, nil
}

// exaHTTPError builds the structured error for a non-2xx Exa response,
// mirroring the extension message shape: HTTP status, the API message (from
// message/error fields or the raw body) and status-specific hints.
func exaHTTPError(statusCode int, status string, record map[string]any, responseText []byte) error {
	message := ""
	if record != nil {
		if m, ok := singleLine(record["message"]); ok {
			message = m
		} else if m, ok := singleLine(record["error"]); ok {
			message = m
		}
	}
	if message == "" {
		if m, ok := singleLine(string(responseText)); ok {
			message = m
		}
	}
	if message == "" {
		message = status
	}
	// Bound the body text so a large HTML error page never floods the model
	// context; the extension does not truncate here.
	if len(message) > 500 {
		message = message[:500] + "..."
	}
	hints := ""
	switch statusCode {
	case http.StatusUnauthorized:
		hints = " Check the configured Exa API key."
	case http.StatusTooManyRequests:
		hints = " Exa rate or usage limit reached."
	}
	return toolErr("exa_error", fmt.Sprintf("Exa API returned HTTP %d%s%s", statusCode, colonMessage(message), hints))
}

func colonMessage(message string) string {
	if message == "" {
		return ""
	}
	return ": " + message
}

// executeExaSearch implements the exa_search tool: validates the arguments,
// calls the Exa search API and formats the response as text.
func executeExaSearch(ctx context.Context, args map[string]any) (string, error) {
	query, ok := stringArg(args, "query")
	if !ok {
		return "", toolErr("invalid_args", "query is required")
	}
	query = strings.TrimSpace(query)
	if query == "" {
		return "", toolErr("invalid_args", "query must not be empty.")
	}

	numResults := 10
	if _, ok := args["numResults"]; ok {
		f, fok := numberArg(args, "numResults")
		if !fok || f != math.Trunc(f) || f < 1 || f > 100 {
			return "", toolErr("invalid_args", "numResults must be an integer between 1 and 100.")
		}
		numResults = int(f)
	}

	searchType := "auto"
	if v, ok := stringArg(args, "type"); ok && v != "" {
		searchType = v
		if !stringInSlice(exaSearchTypes, searchType) {
			return "", toolErr("invalid_args", "type must be one of: "+strings.Join(exaSearchTypes, ", ")+".")
		}
	}
	category := ""
	if v, ok := stringArg(args, "category"); ok && v != "" {
		category = v
		if !stringInSlice(exaContentCategories, category) {
			return "", toolErr("invalid_args", "category must be one of: "+strings.Join(exaContentCategories, ", ")+".")
		}
	}

	var userLocation string
	if v, ok := stringArg(args, "userLocation"); ok && v != "" {
		userLocation = strings.TrimSpace(v)
		if !exaUserLocationRe.MatchString(userLocation) {
			return "", toolErr("invalid_args", "userLocation must be a two-letter ISO country code.")
		}
		userLocation = strings.ToUpper(userLocation)
	}

	includeDomains, domainOK := stringSliceArg(args, "includeDomains")
	if !domainOK && hasKey(args, "includeDomains") {
		return "", toolErr("invalid_args", "includeDomains must be an array of strings.")
	}
	excludeDomains, excludeOK := stringSliceArg(args, "excludeDomains")
	if !excludeOK && hasKey(args, "excludeDomains") {
		return "", toolErr("invalid_args", "excludeDomains must be an array of strings.")
	}

	contents := map[string]any{}
	if boolArg(args, "text", false) {
		contents["text"] = true
	}
	if boolArg(args, "highlights", true) {
		contents["highlights"] = true
	}
	if boolArg(args, "summary", false) {
		contents["summary"] = true
	}
	body := map[string]any{
		"query":      query,
		"numResults": numResults,
		"type":       searchType,
		"contents":   contents,
	}
	if category != "" {
		body["category"] = category
	}
	if v, ok := stringArg(args, "startPublishedDate"); ok && v != "" {
		body["startPublishedDate"] = strings.TrimSpace(v)
	}
	if v, ok := stringArg(args, "endPublishedDate"); ok && v != "" {
		body["endPublishedDate"] = strings.TrimSpace(v)
	}
	if len(includeDomains) > 0 {
		body["includeDomains"] = trimAll(includeDomains)
	}
	if len(excludeDomains) > 0 {
		body["excludeDomains"] = trimAll(excludeDomains)
	}
	if userLocation != "" {
		body["userLocation"] = userLocation
	}

	payload, err := requestExa(ctx, "/search", body)
	if err != nil {
		return "", err
	}
	text := formatSearchResponse(payload, query, numResults)
	truncated, _ := truncateOutput(text, exaMaxOutputBytes)
	return truncated, nil
}

// executeExaContents implements the exa_contents tool: validates the HTTPS
// URLs, calls the Exa contents API and formats the pages as text.
func executeExaContents(ctx context.Context, args map[string]any) (string, error) {
	urls, urlsOK := stringSliceArg(args, "urls")
	if !urlsOK {
		return "", toolErr("invalid_args", "urls must be an array of strings.")
	}
	if len(urls) == 0 {
		return "", toolErr("invalid_args", "urls must contain at least one URL.")
	}
	if len(urls) > exaMaxURLs {
		return "", toolErr("invalid_args", fmt.Sprintf("urls must contain at most %d URLs.", exaMaxURLs))
	}
	validated, err := validateHTTPSURLs(urls)
	if err != nil {
		return "", err
	}

	text := boolArg(args, "text", true)
	var textField any = true
	switch {
	case !text:
		textField = false
	case hasKey(args, "maxCharacters") || boolArg(args, "includeHtmlTags", false):
		textOptions := map[string]any{}
		if maxChars, ok := intArg(args, "maxCharacters"); ok {
			if maxChars < 1 {
				return "", toolErr("invalid_args", "maxCharacters must be a positive integer.")
			}
			textOptions["maxCharacters"] = maxChars
		}
		if boolArg(args, "includeHtmlTags", false) {
			textOptions["includeHtmlTags"] = true
		}
		textField = textOptions
	}

	body := map[string]any{
		"urls":       validated,
		"text":       textField,
		"highlights": boolArg(args, "highlights", false),
		"summary":    boolArg(args, "summary", false),
	}
	if maxAgeHours, ok := intArg(args, "maxAgeHours"); ok {
		if maxAgeHours < 1 {
			return "", toolErr("invalid_args", "maxAgeHours must be a positive integer.")
		}
		body["maxAgeHours"] = maxAgeHours
	}
	if livecrawlTimeout, ok := intArg(args, "livecrawlTimeout"); ok {
		if livecrawlTimeout < 1 {
			return "", toolErr("invalid_args", "livecrawlTimeout must be a positive integer.")
		}
		body["livecrawlTimeout"] = livecrawlTimeout
	}

	payload, err := requestExa(ctx, "/contents", body)
	if err != nil {
		return "", err
	}
	textOut := formatContentsResponse(payload)
	truncated, _ := truncateOutput(textOut, exaMaxOutputBytes)
	return truncated, nil
}

// validateHTTPSURLs parses urls and requires each to be an absolute HTTPS
// URL, returning the normalized forms. Missing schemes or hosts are "not a
// valid URL" (JS new URL throws for them), while non-HTTPS schemes are
// rejected as such.
func validateHTTPSURLs(urls []string) ([]string, error) {
	out := make([]string, 0, len(urls))
	for i, raw := range urls {
		value := strings.TrimSpace(raw)
		parsed, err := url.Parse(value)
		if err != nil || parsed.Scheme == "" || parsed.Hostname() == "" {
			return nil, toolErr("invalid_args", fmt.Sprintf("urls[%d] is not a valid URL: %s", i, raw))
		}
		if parsed.Scheme != "https" {
			return nil, toolErr("invalid_args", fmt.Sprintf("urls[%d] must be an HTTPS URL: %s", i, raw))
		}
		out = append(out, parsed.String())
	}
	return out, nil
}

// truncateOutput cuts output to maxBytes by whole lines, appending a
// single-line notice when bytes were omitted. It always keeps at least the
// first line. It mirrors the extension truncateHead behavior minus the temp
// file: the execution plane has no file-system persistence for tool output.
func truncateOutput(output string, maxBytes int) (string, outputTruncation) {
	totalBytes := len(output)
	totalLines := strings.Count(output, "\n") + 1
	if totalBytes <= maxBytes {
		return output, outputTruncation{
			totalLines:  totalLines,
			outputLines: totalLines,
			totalBytes:  totalBytes,
			outputBytes: totalBytes,
		}
	}
	lines := strings.Split(output, "\n")
	kept := 0
	bytes := 0
	for i, line := range lines {
		size := len(line)
		if i < len(lines)-1 {
			size++ // the newline separator
		}
		if kept > 0 && bytes+size > maxBytes {
			break
		}
		bytes += size
		kept++
	}
	text := strings.Join(lines[:kept], "\n")
	notice := fmt.Sprintf("\n\n[Output truncated: showing %d of %d lines; %d lines (%d bytes) omitted]",
		kept, totalLines, totalLines-kept, totalBytes-bytes)
	return text + notice, outputTruncation{
		truncated:   true,
		totalLines:  totalLines,
		outputLines: kept,
		totalBytes:  totalBytes,
		outputBytes: bytes,
	}
}

// outputTruncation reports how truncateOutput cut the text.
type outputTruncation struct {
	truncated   bool
	totalLines  int
	outputLines int
	totalBytes  int
	outputBytes int
}

// formatSearchResponse renders the Exa search payload as text: numbered
// results, then a Request ID / Cost footer. The result count follows the
// numResults cap.
func formatSearchResponse(payload map[string]any, query string, numResults int) string {
	results, _ := payload["results"].([]any)
	var sections string
	if len(results) > 0 {
		selected := results
		if len(results) > numResults {
			selected = results[:numResults]
		}
		parts := make([]string, 0, len(selected))
		for i, raw := range selected {
			parts = append(parts, formatSearchResult(raw, i))
		}
		sections = strings.Join(parts, "\n\n")
	} else {
		raw, _ := json.MarshalIndent(payload, "", "  ")
		sections = "## Raw response\n\n" + string(raw)
	}

	footerParts := make([]string, 0, 2)
	if id, ok := asString(payload["requestId"]); ok {
		footerParts = append(footerParts, "Request ID: "+id)
	}
	if cost, ok := exaCostDollars(payload["costDollars"]); ok {
		footerParts = append(footerParts, "Cost: $"+cost)
	}
	footer := strings.Join(footerParts, " | ")

	text := "# Exa search: " + query + "\n\n" + sections
	if footer != "" {
		text += "\n\n" + footer
	}
	return text
}

// formatSearchResult renders one search result: numbered title, URL, date,
// author, score, highlights, full text and summary.
func exaCostDollars(value any) (string, bool) {
	return exaNumeric(value, 4)
}

func exaNumeric(value any, precision int) (string, bool) {
	switch number := value.(type) {
	case json.Number:
		if parsed, err := number.Float64(); err == nil {
			return strconv.FormatFloat(parsed, 'f', precision, 64), true
		}
	case float64:
		return strconv.FormatFloat(number, 'f', precision, 64), true
	}
	return "", false
}

func formatSearchResult(rawItem any, index int) string {
	item, ok := asRecord(rawItem)
	if !ok {
		return fmt.Sprintf("%d. %v", index+1, rawItem)
	}
	title, ok := singleLine(item["title"])
	if !ok {
		title = "Untitled result"
	}
	lines := []string{fmt.Sprintf("%d. %s", index+1, title)}
	if u, ok := asString(item["url"]); ok {
		lines = append(lines, "URL: "+u)
	}
	if d, ok := singleLine(item["publishedDate"]); ok {
		lines = append(lines, "Date: "+d)
	}
	if a, ok := singleLine(item["author"]); ok {
		lines = append(lines, "Author: "+a)
	}
	if score, ok := exaNumeric(item["score"], 3); ok {
		lines = append(lines, "Score: "+score)
	}
	if rawHighlights, ok := item["highlights"].([]any); ok {
		for _, raw := range rawHighlights {
			if hl, ok := singleLine(raw); ok {
				lines = append(lines, hl)
			}
		}
	}
	if text, ok := singleLine(item["text"]); ok {
		lines = append(lines, text)
	}
	if summary, ok := singleLine(item["summary"]); ok {
		lines = append(lines, "Summary: "+summary)
	}
	return strings.Join(lines, "\n")
}

// formatContentsResponse renders the Exa contents payload as text: one
// section per fetched page with its text (or a failure notice), then a
// Request ID / Failures footer.
func formatContentsResponse(payload map[string]any) string {
	results, _ := payload["results"].([]any)
	statuses, _ := payload["statuses"].([]any)
	sections := make([]string, 0, len(results))
	for i, raw := range results {
		item, ok := asRecord(raw)
		if !ok {
			rawJSON, _ := json.Marshal(raw)
			sections = append(sections, fmt.Sprintf("## Page %d\n\nUnexpected response: %s", i+1, rawJSON))
			continue
		}
		pageURL, urlOK := asString(item["url"])
		text, textOK := asString(item["text"])
		status := findStatus(statuses, item["id"])
		statusValue, statusOK := singleLine(status["status"])
		failed := statusOK && statusValue != "success"
		header := pageURL
		if !urlOK {
			header = fmt.Sprintf("Page %d", i+1)
		}
		if failed {
			sections = append(sections, fmt.Sprintf("## %s\n\nFetch failed: %s", header, statusValue))
			continue
		}
		if !textOK {
			text = "No text returned."
		}
		sections = append(sections, fmt.Sprintf("## %s\n\n%s", header, text))
	}

	footerParts := make([]string, 0, 2)
	if id, ok := asString(payload["requestId"]); ok {
		footerParts = append(footerParts, "Request ID: "+id)
	}
	if len(statuses) > 0 {
		failures := make([]string, 0)
		for _, entry := range statuses {
			st, ok := asRecord(entry)
			if !ok {
				continue
			}
			id, _ := singleLine(st["id"])
			value, valueOK := singleLine(st["status"])
			if valueOK && value != "success" {
				failures = append(failures, id+": "+value)
			}
		}
		if len(failures) > 0 {
			footerParts = append(footerParts, "Failures: "+strings.Join(failures, ", "))
		}
	}
	footer := strings.Join(footerParts, " | ")

	text := "# Exa Contents\n\n" + strings.Join(sections, "\n\n")
	if footer != "" {
		text += "\n\n" + footer
	}
	return text
}

// findStatus returns the first statuses entry whose id equals the result id,
// or nil.
func findStatus(statuses []any, id any) map[string]any {
	for _, entry := range statuses {
		rec, ok := asRecord(entry)
		if !ok {
			continue
		}
		if idsEqual(rec["id"], id) {
			return rec
		}
	}
	return nil
}

func idsEqual(a, b any) bool {
	if as, ok := a.(string); ok {
		if bs, ok := b.(string); ok {
			return as == bs
		}
		return false
	}
	if af, ok := a.(float64); ok {
		if bf, ok := b.(float64); ok {
			return af == bf
		}
	}
	return false
}

// asRecord converts v to a JSON object, ok=false for anything else.
func asRecord(v any) (map[string]any, bool) {
	rec, ok := v.(map[string]any)
	return rec, ok
}

// asString returns the trimmed non-empty string value of v.
func asString(v any) (string, bool) {
	s, ok := v.(string)
	if !ok {
		return "", false
	}
	s = strings.TrimSpace(s)
	if s == "" {
		return "", false
	}
	return s, true
}

// singleLine trims v and collapses every whitespace run to a single space.
func singleLine(v any) (string, bool) {
	s, ok := asString(v)
	if !ok {
		return "", false
	}
	return strings.Join(strings.Fields(s), " "), true
}

func stringInSlice(list []string, s string) bool {
	for _, item := range list {
		if item == s {
			return true
		}
	}
	return false
}

func trimAll(list []string) []string {
	out := make([]string, 0, len(list))
	for _, s := range list {
		out = append(out, strings.TrimSpace(s))
	}
	return out
}
