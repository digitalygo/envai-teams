package pii

import "testing"

func TestIsBase64Payload(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name  string
		value string
		want  bool
	}{
		{name: "standard alphabet", value: "AAECAw==", want: true},
		{name: "URL-safe alphabet", value: "___-", want: true},
		{name: "invalid character", value: "AAECAw=!"},
		{name: "unicode character", value: "é"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			if got := IsBase64Payload(test.value); got != test.want {
				t.Fatalf("IsBase64Payload(%q) = %v, want %v", test.value, got, test.want)
			}
		})
	}
}

func TestContainsDataURI(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name  string
		value string
		want  bool
	}{
		{name: "embedded image", value: "screenshot: data:image/png;base64,AAECAw==", want: true},
		{name: "uppercase scheme", value: "DATA:IMAGE/PNG;BASE64,AAECAw==", want: true},
		{name: "non-base64 payload", value: "data:text/plain,hello", want: true},
		{name: "metadata field", value: "metadata:image/png;base64,AAECAw=="},
		{name: "ordinary text", value: "data: is not available"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			if got := ContainsDataURI(test.value); got != test.want {
				t.Fatalf("ContainsDataURI(%q) = %v, want %v", test.value, got, test.want)
			}
		})
	}
}

func TestHasPlaceholderReferences(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name  string
		value string
		want  bool
	}{
		{name: "plain text", value: "no placeholder"},
		{name: "canonical token", value: "contact [EMAIL_1]", want: true},
		{name: "unknown category token", value: "contact [UNKNOWN_1]"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			if got := HasPlaceholderReferences(test.value); got != test.want {
				t.Fatalf("HasPlaceholderReferences(%q) = %v, want %v", test.value, got, test.want)
			}
		})
	}
}
