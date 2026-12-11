package pii

import (
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/cases"
)

var (
	placeholderPattern      = regexp.MustCompile(`^\[([A-Za-z0-9_]+)_([1-9][0-9]{0,8})\]$`)
	placeholderTokenPattern = regexp.MustCompile(`\[([A-Za-z0-9_]+)_([1-9][0-9]{0,8})\]`)
	placeholderCandidate    = regexp.MustCompile(`\[[A-Za-z0-9_]+_[1-9][0-9]{0,8}\]`)
)

var categoryLabels = [...]string{
	"AGE",
	"AMOUNT",
	"BUILDINGNUM",
	"CATASTO",
	"CF",
	"CITY",
	"CREDITCARDNUMBER",
	"DATE",
	"DOCID",
	"EMAIL",
	"FULLNAME",
	"GENDER",
	"IBAN",
	"ID_DOC",
	"IPADDR",
	"ORG",
	"PIVA",
	"PROVINCE",
	"STREET",
	"TARGA",
	"TELEPHONENUM",
	"TIME",
	"URL",
	"ZIPCODE",
}

func CanonicalCategories() []string {
	return append([]string(nil), categoryLabels[:]...)
}

func ValidateDictionary(dictionary map[string]string) error {
	return validateMapping(dictionary)
}

func ValidatePlaceholderReferences(text string, dictionary map[string]string) error {
	if !utf8.ValidString(text) {
		return ErrInvalidText
	}
	if err := validateMapping(dictionary); err != nil {
		return err
	}
	for _, token := range placeholderCandidate.FindAllString(text, -1) {
		if _, _, ok := parsePlaceholder(token); !ok {
			return ErrPlaceholder
		}
		if _, ok := dictionary[token]; !ok {
			return ErrPlaceholder
		}
	}
	return nil
}

var bracketTokenPattern = regexp.MustCompile(`\[([A-Za-z0-9_]+)\]`)

func ValidateKnownPlaceholders(text string, dictionary map[string]string) error {
	if !utf8.ValidString(text) {
		return ErrInvalidText
	}
	for _, token := range placeholderCandidate.FindAllString(text, -1) {
		if _, _, ok := parsePlaceholder(token); !ok {
			return ErrPlaceholder
		}
		if _, ok := dictionary[token]; !ok {
			return ErrPlaceholder
		}
	}
	for _, match := range bracketTokenPattern.FindAllStringSubmatch(text, -1) {
		if !isKnownLabelReference(match[1]) {
			continue
		}
		if _, _, ok := parsePlaceholder(match[0]); !ok {
			return ErrPlaceholder
		}
		if _, ok := dictionary[match[0]]; !ok {
			return ErrPlaceholder
		}
	}
	for index := 0; index < len(text); index++ {
		if text[index] != '[' {
			continue
		}
		end := index + 1
		for end < len(text) && isBracketInnerByte(text[end]) {
			end++
		}
		if end < len(text) && text[end] == ']' {
			index = end
			continue
		}
		if isKnownLabelReference(text[index+1 : end]) {
			return ErrPlaceholder
		}
	}
	return nil
}

func isKnownLabelReference(inner string) bool {
	for _, canonical := range categoryLabels {
		if inner == canonical || strings.HasPrefix(inner, canonical+"_") {
			return true
		}
	}
	separator := strings.Index(inner, "_")
	if separator < 0 {
		return false
	}
	label := inner[:separator]
	rest := inner[separator+1:]
	return isCanonicalCategory(label) || (rest != "" && isAllDigits(rest))
}

func isBracketInnerByte(value byte) bool {
	return (value >= 'A' && value <= 'Z') || (value >= 'a' && value <= 'z') || (value >= '0' && value <= '9') || value == '_'
}

func PartialPlaceholderSuffixLength(text string) int {
	start := strings.LastIndex(text, "[")
	if start < 0 {
		return 0
	}
	suffix := text[start:]
	if strings.Contains(suffix, "]") {
		return 0
	}
	if !isPartialPlaceholderInner(suffix[1:]) {
		return 0
	}
	return len(suffix)
}

func isPartialPlaceholderInner(inner string) bool {
	for _, canonical := range categoryLabels {
		if strings.HasPrefix(canonical, inner) {
			return true
		}
		if strings.HasPrefix(inner, canonical+"_") && isAllDigits(inner[len(canonical)+1:]) {
			return true
		}
	}
	label := inner
	rest := ""
	hasSeparator := false
	if separator := strings.Index(inner, "_"); separator >= 0 {
		label = inner[:separator]
		rest = inner[separator+1:]
		hasSeparator = true
	}
	for _, r := range label {
		if (r < 'A' || r > 'Z') && (r < '0' || r > '9') {
			return false
		}
	}
	if !isAllDigits(rest) {
		return false
	}
	if label == "" {
		return !hasSeparator || rest != ""
	}
	for _, canonical := range categoryLabels {
		if strings.HasPrefix(canonical, label) {
			return true
		}
	}
	return false
}

func isAllDigits(value string) bool {
	for _, r := range value {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func isCanonicalCategory(label string) bool {
	return slices.Contains(categoryLabels[:], label)
}

func parsePlaceholder(key string) (string, int64, bool) {
	match := placeholderPattern.FindStringSubmatch(key)
	if match == nil {
		return "", 0, false
	}
	label := match[1]
	if !isCanonicalCategory(label) {
		return "", 0, false
	}
	index, err := strconv.ParseInt(match[2], 10, 64)
	if err != nil || index < 1 || index > 999999999 {
		return "", 0, false
	}
	return label, index, true
}

func pySpace(r rune) bool {
	return unicode.IsSpace(r) || (r >= 0x1c && r <= 0x1f)
}

func normalizeOriginal(value string) string {
	if value == "" {
		return ""
	}
	tokens := make([]string, 0, 8)
	start := -1
	for offset, r := range value {
		if pySpace(r) {
			if start >= 0 {
				tokens = append(tokens, value[start:offset])
				start = -1
			}
			continue
		}
		if start < 0 {
			start = offset
		}
	}
	if start >= 0 {
		tokens = append(tokens, value[start:])
	}
	if len(tokens) == 0 {
		return ""
	}
	return cases.Fold().String(strings.Join(tokens, " "))
}

func hasNonSpace(value string) bool {
	for _, r := range value {
		if !pySpace(r) {
			return true
		}
	}
	return false
}

func validateMapping(dictionary map[string]string) error {
	if len(dictionary) > MaxEntries {
		return ErrDictionaryLimit
	}
	normalized := make(map[string]string, len(dictionary))
	aggregate := 0
	for key, value := range dictionary {
		if _, _, ok := parsePlaceholder(key); !ok {
			return ErrInvalidDictionary
		}
		if !utf8.ValidString(value) || !hasNonSpace(value) {
			return ErrInvalidDictionary
		}
		length := utf8.RuneCountInString(value)
		if length > MaxOriginalRunes {
			return ErrDictionaryLimit
		}
		aggregate += length
		if aggregate > MaxAggregateRunes {
			return ErrDictionaryLimit
		}
		identity := normalizeOriginal(value)
		if identity == "" {
			return ErrInvalidDictionary
		}
		if existing, found := normalized[identity]; found && existing != key {
			return ErrDictionaryConflict
		}
		normalized[identity] = key
	}
	return nil
}

func mergeMappings(base, overlay map[string]string) (map[string]string, error) {
	if err := validateMapping(base); err != nil {
		return nil, err
	}
	if err := validateMapping(overlay); err != nil {
		return nil, err
	}
	merged := copyMapping(base)
	normalized := make(map[string]string, len(base)+len(overlay))
	for key, value := range base {
		normalized[normalizeOriginal(value)] = key
	}
	keys := make([]string, 0, len(overlay))
	for key := range overlay {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		value := overlay[key]
		if existing, found := merged[key]; found {
			if existing != value {
				return nil, ErrDictionaryConflict
			}
			continue
		}
		identity := normalizeOriginal(value)
		if existing, found := normalized[identity]; found && existing != key {
			return nil, ErrDictionaryConflict
		}
		merged[key] = value
		normalized[identity] = key
	}
	if err := validateMapping(merged); err != nil {
		return nil, err
	}
	return merged, nil
}

func seedCompatible(seed, overlay map[string]string) error {
	if err := validateMapping(overlay); err != nil {
		return err
	}
	for key, value := range overlay {
		existing, found := seed[key]
		if !found || existing != value {
			return ErrDictionaryConflict
		}
	}
	return nil
}

func validateDelta(current, delta map[string]string) error {
	if err := validateMapping(current); err != nil {
		return err
	}
	if err := validateMapping(delta); err != nil {
		return err
	}
	known := make(map[string]string, len(current))
	for key, value := range current {
		known[key] = value
	}
	identities := make(map[string]string, len(current))
	for _, value := range current {
		identities[normalizeOriginal(value)] = value
	}
	for key, value := range delta {
		if _, found := known[key]; found {
			return ErrDictionaryConflict
		}
		if _, found := identities[normalizeOriginal(value)]; found {
			return ErrDictionaryConflict
		}
	}
	return nil
}

func validateAdvancingDelta(current map[string]string, delta map[string]string, inputs ...string) error {
	maximum := make(map[string]int64, len(categoryLabels))
	consider := func(key string) {
		if _, excluded := delta[key]; excluded {
			return
		}
		label, index, ok := parsePlaceholder(key)
		if ok && index > maximum[label] {
			maximum[label] = index
		}
	}
	for key := range current {
		consider(key)
	}
	for _, input := range inputs {
		for token := range placeholderSet(input) {
			consider(token)
		}
	}
	for key := range delta {
		label, index, ok := parsePlaceholder(key)
		if !ok {
			return ErrInvalidDictionary
		}
		if index <= maximum[label] {
			return ErrPlaceholder
		}
	}
	return nil
}

func placeholderSet(text string) map[string]struct{} {
	result := make(map[string]struct{})
	for _, token := range placeholderTokenPattern.FindAllString(text, -1) {
		if _, _, ok := parsePlaceholder(token); ok {
			result[token] = struct{}{}
		}
	}
	return result
}

func maximumPlaceholderIndexes(dictionary map[string]string, text string, excluded map[string]string) map[string]int64 {
	result := make(map[string]int64, len(categoryLabels))
	consider := func(key string) {
		if _, found := excluded[key]; found {
			return
		}
		label, index, ok := parsePlaceholder(key)
		if ok && index > result[label] {
			result[label] = index
		}
	}
	for key := range dictionary {
		consider(key)
	}
	for token := range placeholderSet(text) {
		consider(token)
	}
	return result
}

func validateTurnMapping(current map[string]string, input, anonymized string, delta map[string]string) (map[string]string, error) {
	if !utf8.ValidString(input) || !utf8.ValidString(anonymized) {
		return nil, ErrInvalidResponse
	}
	next, err := mergeMappings(current, delta)
	if err != nil {
		return nil, err
	}
	if err = validateDelta(current, delta); err != nil {
		return nil, err
	}
	inputTokens := placeholderSet(input)
	for key := range delta {
		if _, present := inputTokens[key]; present {
			return nil, ErrPlaceholder
		}
	}
	maximum := maximumPlaceholderIndexes(current, input, delta)
	for key := range delta {
		label, index, ok := parsePlaceholder(key)
		if !ok {
			return nil, ErrInvalidDictionary
		}
		if index <= maximum[label] {
			return nil, ErrPlaceholder
		}
	}
	outputTokens := placeholderSet(anonymized)
	for key := range delta {
		if _, present := outputTokens[key]; !present {
			return nil, ErrPlaceholder
		}
	}
	for token := range outputTokens {
		if _, known := next[token]; known {
			continue
		}
		if _, present := inputTokens[token]; !present {
			return nil, ErrPlaceholder
		}
	}
	for token := range inputTokens {
		if _, preserved := outputTokens[token]; !preserved {
			return nil, ErrPlaceholder
		}
	}
	return next, nil
}
