package pii

import "strings"

func ContainsDataURI(value string) bool {
	lower := strings.ToLower(value)
	for offset := 0; offset < len(lower); {
		match := strings.Index(lower[offset:], "data:")
		if match < 0 {
			return false
		}
		start := offset + match
		if start > 0 && isDataURIPrefixCharacter(lower[start-1]) {
			offset = start + len("data:")
			continue
		}
		headerStart := start + len("data:")
		comma := strings.IndexByte(lower[headerStart:], ',')
		if comma >= 0 {
			header := lower[headerStart : headerStart+comma]
			if !strings.ContainsAny(header, " \t\r\n\"'<>") && (header == "" || strings.Contains(header, "/") || strings.HasPrefix(header, ";")) {
				return true
			}
		}
		offset = headerStart
	}
	return false
}

func HasPlaceholderReferences(value string) bool {
	for _, token := range placeholderCandidate.FindAllString(value, -1) {
		if _, _, ok := parsePlaceholder(token); ok {
			return true
		}
	}
	return false
}

func isDataURIPrefixCharacter(value byte) bool {
	return value == '_' || value >= '0' && value <= '9' || value >= 'a' && value <= 'z' || value == '+' || value == '-' || value == '.'
}
