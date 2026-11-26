package wiki

import "strings"

const modelImageOmissionMarker = "[image omitted: visual content was not analyzed]"
const imageDataURIPrefix = "data:image/"

func ProjectModelText(text string) string {
	start := findImageDataURI(text, 0)
	if start < 0 {
		return text
	}

	var projected strings.Builder
	copiedThrough := 0
	for start >= 0 {
		end, ok := imageDataURIEnd(text, start)
		if !ok {
			start = findImageDataURI(text, start+1)
			continue
		}
		projected.WriteString(text[copiedThrough:start])
		projected.WriteString(modelImageOmissionMarker)
		copiedThrough = end
		start = findImageDataURI(text, end)
	}
	projected.WriteString(text[copiedThrough:])

	return projected.String()
}

func projectClassificationDocument(document ClassificationDocument) ClassificationDocument {
	document.Path = ProjectModelText(document.Path)
	document.Content = ProjectModelText(document.Content)

	return document
}

func projectCategories(categories []Category) []Category {
	if categories == nil {
		return nil
	}
	projected := append([]Category(nil), categories...)
	for index := range projected {
		projected[index] = projectCategory(projected[index])
	}

	return projected
}

func projectCategory(category Category) Category {
	category.Name = ProjectModelText(category.Name)
	category.Description = ProjectModelText(category.Description)

	return category
}

func projectEntries(entries []Entry) []Entry {
	if entries == nil {
		return nil
	}
	projected := append([]Entry(nil), entries...)
	for index := range projected {
		projected[index].Path = ProjectModelText(projected[index].Path)
		projected[index].Description = ProjectModelText(projected[index].Description)
	}

	return projected
}

func findImageDataURI(text string, from int) int {
	for index := from; index+len(imageDataURIPrefix) <= len(text); index++ {
		if (text[index] == 'd' || text[index] == 'D') && equalFoldASCII(text[index:index+len(imageDataURIPrefix)], imageDataURIPrefix) {
			return index
		}
	}

	return -1
}

func imageDataURIEnd(text string, start int) (int, bool) {
	if start < 0 || start+len(imageDataURIPrefix) > len(text) || !equalFoldASCII(text[start:start+len(imageDataURIPrefix)], imageDataURIPrefix) {
		return start, false
	}

	headerEnd := start + len(imageDataURIPrefix)
	for headerEnd < len(text) && text[headerEnd] != ',' {
		if (text[headerEnd] == 'd' || text[headerEnd] == 'D') && hasImageDataURIPrefix(text, headerEnd) {
			return start, false
		}
		if !validImageMIMEHeaderByte(text[headerEnd]) {
			return start, false
		}
		headerEnd++
	}
	if headerEnd == len(text) || !validImageBase64Header(text[start:headerEnd]) {
		return start, false
	}

	closingDelimiter := imageDataURIClosingDelimiter(text, start)
	payloadEnd := headerEnd + 1
	for payloadEnd < len(text) {
		current := text[payloadEnd]
		if (current == 'd' || current == 'D') && hasImageDataURIPrefix(text, payloadEnd) {
			break
		}
		if base64Byte(current) {
			payloadEnd++
			continue
		}
		if current == ' ' || current == '\t' {
			continued := nextBase64LineAfterWhitespace(text, payloadEnd, closingDelimiter)
			if continued > payloadEnd {
				payloadEnd = continued
				continue
			}
		}
		if current == '\r' || current == '\n' {
			continued := nextBase64Line(text, payloadEnd, closingDelimiter)
			if continued > payloadEnd {
				payloadEnd = continued
				continue
			}
		}
		break
	}

	return payloadEnd, true
}

func imageDataURIClosingDelimiter(text string, start int) byte {
	if start == 0 {
		return 0
	}

	switch text[start-1] {
	case '(':
		return ')'
	case '"', '\'':
		return text[start-1]
	case '<':
		return '>'
	default:
		return 0
	}
}

func validImageMIMEHeaderByte(value byte) bool {
	return value >= 'a' && value <= 'z' || value >= 'A' && value <= 'Z' || value >= '0' && value <= '9' || strings.ContainsRune("!#$&^_.+-=;/", rune(value))
}

func validImageBase64Header(header string) bool {
	const base64Parameter = ";base64"
	if len(header) <= len(imageDataURIPrefix)+len(base64Parameter) || !equalFoldASCII(header[len(header)-len(base64Parameter):], base64Parameter) {
		return false
	}
	media := header[len(imageDataURIPrefix) : len(header)-len(base64Parameter)]
	subtype := media
	if separator := strings.IndexByte(media, ';'); separator >= 0 {
		subtype = media[:separator]
	}
	return subtype != "" && !strings.ContainsRune(subtype, '/')
}

func nextBase64LineAfterWhitespace(text string, start int, closingDelimiter byte) int {
	if closingDelimiter == 0 {
		return start
	}
	index := start
	for index < len(text) && (text[index] == ' ' || text[index] == '\t') {
		index++
	}
	if index == start || index >= len(text) || (text[index] != '\r' && text[index] != '\n') {
		return start
	}

	return nextBase64Line(text, index, closingDelimiter)
}

func nextBase64Line(text string, start int, closingDelimiter byte) int {
	if closingDelimiter == 0 {
		return start
	}
	index := start
	for index < len(text) && (text[index] == '\r' || text[index] == '\n') {
		index++
	}
	for index < len(text) && (text[index] == ' ' || text[index] == '\t') {
		index++
	}

	for {
		if index >= len(text) || hasImageDataURIPrefix(text, index) {
			return start
		}
		lineStart := index
		for index < len(text) && base64Byte(text[index]) {
			index++
		}
		if index == lineStart || index == len(text) {
			return start
		}
		if text[index] == closingDelimiter {
			return index
		}
		if text[index] != '\r' && text[index] != '\n' {
			return start
		}
		for index < len(text) && (text[index] == '\r' || text[index] == '\n') {
			index++
		}
		for index < len(text) && (text[index] == ' ' || text[index] == '\t') {
			index++
		}
	}
}

func base64Byte(value byte) bool {
	return value >= 'a' && value <= 'z' || value >= 'A' && value <= 'Z' || value >= '0' && value <= '9' || value == '+' || value == '/' || value == '='
}

func hasImageDataURIPrefix(text string, start int) bool {
	return start+len(imageDataURIPrefix) <= len(text) && equalFoldASCII(text[start:start+len(imageDataURIPrefix)], imageDataURIPrefix)
}

func equalFoldASCII(left, right string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		value := left[index]
		if value >= 'A' && value <= 'Z' {
			value += 'a' - 'A'
		}
		expected := right[index]
		if expected >= 'A' && expected <= 'Z' {
			expected += 'a' - 'A'
		}
		if value != expected {
			return false
		}
	}

	return true
}
