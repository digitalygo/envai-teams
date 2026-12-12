package attachments

import (
	"bytes"
	"context"
	"os"
	"strings"
	"unicode"
	"unicode/utf8"
)

const ModeDirectText = "direct_text"

const PurposeDirectText = "direct_text"

const (
	MaxDirectTextRawBytes   = 400003
	MaxDirectTextUnicodeLen = 100000
)

func IsDirectTextMode(mode string) bool {
	return strings.EqualFold(strings.TrimSpace(mode), ModeDirectText)
}

func HasDirectText(manifest []Manifest) bool {
	for _, entry := range manifest {
		if IsDirectTextMode(entry.Mode) {
			return true
		}
	}
	return false
}

func AllOCROrDirectText(manifest []Manifest) bool {
	for _, entry := range manifest {
		if !IsOCRTextMode(entry.Mode) && !IsDirectTextMode(entry.Mode) {
			return false
		}
	}
	return true
}

func DirectTextEnabled() bool {
	return os.Getenv("CHAT_ATTACHMENTS_DIRECT_TEXT_ENABLED") == "true" && os.Getenv("CHAT_ATTACHMENTS_ENABLED") == "true"
}

func ValidateDirectText(data []byte) (string, error) {
	invalid := &Error{Status: 422, Code: "attachment_direct_text_invalid"}
	if len(data) == 0 || len(data) > MaxDirectTextRawBytes {
		return "", invalid
	}
	if bytes.Contains(data, []byte{0}) {
		return "", invalid
	}
	text := bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	if !utf8.Valid(text) {
		return "", invalid
	}
	for _, r := range string(text) {
		if (r < 0x20 && r != '\t' && r != '\n' && r != '\r') || r == 0x7f {
			return "", invalid
		}
	}
	normalized := strings.ReplaceAll(string(text), "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")
	if utf8.RuneCountInString(normalized) > MaxDirectTextUnicodeLen {
		return "", invalid
	}
	hasContent := false
	for _, r := range normalized {
		if !unicode.IsSpace(r) {
			hasContent = true
			break
		}
	}
	if !hasContent {
		return "", invalid
	}
	return normalized, nil
}

func (c *Client) DirectContent(ctx context.Context, request ContentRequest) (Content, error) {
	request.Purpose = PurposeDirectText
	content, err := c.Content(ctx, request)
	if err != nil {
		return Content{}, err
	}
	if !IsDirectTextMode(content.Mode) {
		return Content{}, &Error{Status: 503, Code: "attachment_response_invalid"}
	}
	return content, nil
}
