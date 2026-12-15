package pii

import (
	"errors"
	"maps"
	"strconv"
	"strings"
	"testing"
)

func TestNormalizeOriginalMatchesPythonCasefoldAndWhitespace(t *testing.T) {
	t.Parallel()
	cases := []struct {
		input string
		want  string
	}{
		{"  Mario   Rossi ", "mario rossi"},
		{"Straße", "strasse"},
		{"STRASSE", "strasse"},
		{"ẞ", "ss"},
		{"ﬀ", "ff"},
		{"Mario\u00a0Rossi", "mario rossi"},
		{"İstanbul", "i\u0307stanbul"},
		{"ΣΟΦΟΣ", "σοφοσ"},
		{"A\u001cB", "a b"},
		{"Ròssi", "ròssi"},
	}
	for _, testCase := range cases {
		if got := normalizeOriginal(testCase.input); got != testCase.want {
			t.Fatalf("normalizeOriginal(%q) = %q, want %q", testCase.input, got, testCase.want)
		}
	}
	if normalizeOriginal("Rossi") == normalizeOriginal("Ròssi") {
		t.Fatal("accent-insensitive normalization")
	}
}

func TestCanonicalCategoriesAndPlaceholders(t *testing.T) {
	t.Parallel()
	categories := CanonicalCategories()
	if len(categories) != 24 {
		t.Fatalf("categories = %d, want 24", len(categories))
	}
	seen := make(map[string]struct{}, len(categories))
	dictionary := make(map[string]string, len(categories))
	for index, label := range categories {
		if _, found := seen[label]; found {
			t.Fatalf("duplicate category %s", label)
		}
		seen[label] = struct{}{}
		placeholder := "[" + label + "_1]"
		dictionary[placeholder] = "value-" + strconv.Itoa(index)
	}
	if err := ValidateDictionary(dictionary); err != nil {
		t.Fatal(err)
	}
	categories[0] = "MUTATED"
	if CanonicalCategories()[0] == "MUTATED" {
		t.Fatal("canonical categories shared mutable slice")
	}
}

func TestStrictPlaceholderValidation(t *testing.T) {
	t.Parallel()
	invalid := []string{
		"",
		"EMAIL_1",
		"[EMAIL_1",
		"EMAIL_1]",
		"[[EMAIL_1]]",
		"[email_1]",
		"[UNKNOWN_1]",
		"[EMAIL_0]",
		"[EMAIL_01]",
		"[EMAIL_9999999999]",
		"[EMAIL_-1]",
		"[EMAIL_1_2]",
		"[ID_DOC_1]x",
	}
	for _, key := range invalid {
		if _, _, ok := parsePlaceholder(key); ok {
			t.Fatalf("accepted malformed placeholder %q", key)
		}
	}
	if label, index, ok := parsePlaceholder("[ID_DOC_42]"); !ok || label != "ID_DOC" || index != 42 {
		t.Fatal(label, index, ok)
	}
}

func TestValidateDictionaryLimitsAndConflicts(t *testing.T) {
	t.Parallel()
	if err := ValidateDictionary(nil); err != nil {
		t.Fatal(err)
	}
	if err := ValidateDictionary(map[string]string{"[EMAIL_1]": " \t\n\u00a0"}); !errors.Is(err, ErrInvalidDictionary) {
		t.Fatal(err)
	}
	if err := ValidateDictionary(map[string]string{"[EMAIL_1]": string([]byte{0xff})}); !errors.Is(err, ErrInvalidDictionary) {
		t.Fatal(err)
	}
	conflicts := map[string]string{
		"[EMAIL_1]": "Mario Rossi",
		"[CITY_1]":  "mario   rossi",
	}
	if err := ValidateDictionary(conflicts); !errors.Is(err, ErrDictionaryConflict) {
		t.Fatal(err)
	}
	accents := map[string]string{"[EMAIL_1]": "Rossi", "[CITY_1]": "Ròssi"}
	if err := ValidateDictionary(accents); err != nil {
		t.Fatal(err)
	}
	if err := ValidateDictionary(map[string]string{"[EMAIL_1]": strings.Repeat("a", MaxOriginalRunes+1)}); !errors.Is(err, ErrDictionaryLimit) {
		t.Fatal(err)
	}
	tooMany := make(map[string]string, MaxEntries+1)
	for index := 1; index <= MaxEntries+1; index++ {
		tooMany["[EMAIL_"+strconv.Itoa(index)+"]"] = "v" + strconv.Itoa(index)
	}
	if err := ValidateDictionary(tooMany); !errors.Is(err, ErrDictionaryLimit) {
		t.Fatal(err)
	}
	tooLarge := make(map[string]string, 257)
	for index := 0; index < 257; index++ {
		prefix := strconv.Itoa(index)
		tooLarge["[EMAIL_"+strconv.Itoa(index+1)+"]"] = prefix + strings.Repeat("a", MaxOriginalRunes-len(prefix))
	}
	if err := ValidateDictionary(tooLarge); !errors.Is(err, ErrDictionaryLimit) {
		t.Fatal(err)
	}
}

func TestMergeMappingsIsImmutableAndRejectsAliases(t *testing.T) {
	t.Parallel()
	base := map[string]string{"[EMAIL_1]": "Alice"}
	overlay := map[string]string{"[EMAIL_2]": "Bob"}
	merged, err := mergeMappings(base, overlay)
	if err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(merged, map[string]string{"[EMAIL_1]": "Alice", "[EMAIL_2]": "Bob"}) {
		t.Fatal(merged)
	}
	if !maps.Equal(base, map[string]string{"[EMAIL_1]": "Alice"}) || !maps.Equal(overlay, map[string]string{"[EMAIL_2]": "Bob"}) {
		t.Fatal("merge mutated an input")
	}
	merged["[EMAIL_3]"] = "Eve"
	if len(base) != 1 || len(overlay) != 1 {
		t.Fatal("merged map aliased an input")
	}
	if _, err = mergeMappings(base, map[string]string{"[EMAIL_1]": "Mallory"}); !errors.Is(err, ErrDictionaryConflict) {
		t.Fatal(err)
	}
	if _, err = mergeMappings(base, map[string]string{"[CITY_1]": "alice"}); !errors.Is(err, ErrDictionaryConflict) {
		t.Fatal(err)
	}
	if _, err = mergeMappings(base, map[string]string{"[EMAIL_1]": "Alice"}); err != nil {
		t.Fatal(err)
	}
}

func TestSeedCompatibilityDoesNotRebind(t *testing.T) {
	t.Parallel()
	seed := map[string]string{"[EMAIL_1]": "Alice", "[EMAIL_2]": "Bob"}
	if err := seedCompatible(seed, map[string]string{"[EMAIL_1]": "Alice"}); err != nil {
		t.Fatal(err)
	}
	if err := seedCompatible(seed, map[string]string{"[EMAIL_1]": "Mallory"}); !errors.Is(err, ErrDictionaryConflict) {
		t.Fatal(err)
	}
	if err := seedCompatible(seed, map[string]string{"[EMAIL_3]": "Eve"}); !errors.Is(err, ErrDictionaryConflict) {
		t.Fatal(err)
	}
}

func TestDeltaValidationRejectsEchoAndAliases(t *testing.T) {
	t.Parallel()
	current := map[string]string{"[EMAIL_1]": "Alice"}
	if err := validateDelta(current, map[string]string{"[EMAIL_2]": "Bob"}); err != nil {
		t.Fatal(err)
	}
	if err := validateDelta(current, map[string]string{"[EMAIL_1]": "Alice"}); !errors.Is(err, ErrDictionaryConflict) {
		t.Fatal(err)
	}
	if err := validateDelta(current, map[string]string{"[EMAIL_2]": "alice"}); !errors.Is(err, ErrDictionaryConflict) {
		t.Fatal(err)
	}
	if err := validateDelta(current, map[string]string{"[EMAIL_2]": "Bob", "[CITY_1]": "bob"}); !errors.Is(err, ErrDictionaryConflict) {
		t.Fatal(err)
	}
}

func TestTurnMappingRequiresKnownInputPlaceholdersInOutput(t *testing.T) {
	t.Parallel()
	current := map[string]string{"[EMAIL_1]": "Alice", "[CITY_1]": "Rome"}
	cases := []struct {
		name       string
		input      string
		anonymized string
		delta      map[string]string
	}{
		{"deanonymized", "[EMAIL_1]", "Alice", nil},
		{"dropped", "[EMAIL_1] and [CITY_1]", "[CITY_1]", nil},
		{"substituted", "[EMAIL_1]", "[CITY_1]", nil},
		{"dropped while allocating", "[EMAIL_1] and Bob", "Alice and [EMAIL_2]", map[string]string{"[EMAIL_2]": "Bob"}},
	}
	for _, testCase := range cases {
		if _, err := validateTurnMapping(current, testCase.input, testCase.anonymized, testCase.delta); !errors.Is(err, ErrPlaceholder) {
			t.Fatalf("%s: %v", testCase.name, err)
		}
	}
	next, err := validateTurnMapping(current, "[EMAIL_1] and [CITY_1]", "[EMAIL_1] and [CITY_1]", nil)
	if err != nil || len(next) != 2 {
		t.Fatal(next, err)
	}
	next, err = validateTurnMapping(current, "[EMAIL_1] and Bob", "[EMAIL_1] and [EMAIL_2]", map[string]string{"[EMAIL_2]": "Bob"})
	if err != nil || next["[EMAIL_2]"] != "Bob" {
		t.Fatal(next, err)
	}
}

func TestTurnMappingReservesUnknownPlaceholderIDs(t *testing.T) {
	t.Parallel()
	current := map[string]string{"[EMAIL_1]": "Alice"}
	next, err := validateTurnMapping(current, "Alice and Bob", "[EMAIL_1] and [EMAIL_2]", map[string]string{"[EMAIL_2]": "Bob"})
	if err != nil || next["[EMAIL_2]"] != "Bob" {
		t.Fatal(next, err)
	}
	if _, err = validateTurnMapping(current, "Bob", "[EMAIL_1]", map[string]string{"[EMAIL_1]": "Bob"}); !errors.Is(err, ErrDictionaryConflict) {
		t.Fatal(err)
	}
	if _, err = validateTurnMapping(map[string]string{}, "[EMAIL_5] Bob", "[EMAIL_5] [EMAIL_6]", map[string]string{"[EMAIL_5]": "Bob"}); !errors.Is(err, ErrPlaceholder) {
		t.Fatal(err)
	}
	if _, err = validateTurnMapping(map[string]string{}, "[EMAIL_9] Bob", "[EMAIL_9] [EMAIL_5]", map[string]string{"[EMAIL_5]": "Bob"}); !errors.Is(err, ErrPlaceholder) {
		t.Fatal(err)
	}
	if _, err = validateTurnMapping(map[string]string{}, "[EMAIL_9] Bob", "[EMAIL_9] [EMAIL_10]", map[string]string{"[EMAIL_10]": "Bob"}); err != nil {
		t.Fatal(err)
	}
	if _, err = validateTurnMapping(map[string]string{}, "Bob", "[EMAIL_7]", map[string]string{"[EMAIL_6]": "Bob"}); !errors.Is(err, ErrPlaceholder) {
		t.Fatal(err)
	}
	if _, err = validateTurnMapping(map[string]string{}, "[EMAIL_9] Bob", "Bob", map[string]string{"[EMAIL_10]": "Bob"}); !errors.Is(err, ErrPlaceholder) {
		t.Fatal(err)
	}
}
