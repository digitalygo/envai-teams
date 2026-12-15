package pii

import (
	"errors"
	"testing"
)

func TestValidateKnownPlaceholders(t *testing.T) {
	t.Parallel()
	dictionary := map[string]string{"[EMAIL_1]": "alice@example.test", "[ORG_1]": "Din Din", "[ID_DOC_1]": "doc-1"}
	cases := []struct {
		name    string
		text    string
		wantErr bool
	}{
		{name: "plain text", text: "hello world"},
		{name: "known placeholders", text: "mail [EMAIL_1] org [ORG_1]"},
		{name: "unknown placeholder", text: "mail [EMAIL_2]", wantErr: true},
		{name: "unknown category", text: "mail [FOO_1]", wantErr: true},
		{name: "malformed known label", text: "mail [EMAIL_1x]", wantErr: true},
		{name: "leading zero index", text: "mail [EMAIL_01]", wantErr: true},
		{name: "canonical label without index", text: "mail [EMAIL_x]", wantErr: true},
		{name: "ordinary bracket token", text: "see [note] and [foo_bar]"},
		{name: "footnote", text: "claim [1] done"},
		{name: "known multiword placeholder", text: "doc [ID_DOC_1]"},
		{name: "unknown multiword placeholder", text: "doc [ID_DOC_9]", wantErr: true},
		{name: "malformed multiword index", text: "doc [ID_DOC_x]", wantErr: true},
		{name: "multiword leading zero index", text: "doc [ID_DOC_01]", wantErr: true},
		{name: "multiword without index", text: "doc [ID_DOC]", wantErr: true},
		{name: "canonical without index", text: "mail [EMAIL]", wantErr: true},
		{name: "unterminated known placeholder", text: "mail [EMAIL_1", wantErr: true},
		{name: "unterminated multiword placeholder", text: "doc [ID_DOC_1", wantErr: true},
		{name: "unterminated known placeholder before text", text: "mail [EMAIL_1 and more", wantErr: true},
		{name: "unterminated ordinary bracket", text: "see [note"},
		{name: "unterminated ordinary underscore bracket", text: "see [foo_bar"},
		{name: "unterminated footnote", text: "claim [1"},
		{name: "invalid utf8", text: string([]byte{0xff}), wantErr: true},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			err := ValidateKnownPlaceholders(test.text, dictionary)
			if test.wantErr && !errors.Is(err, ErrPlaceholder) && !errors.Is(err, ErrInvalidText) {
				t.Fatalf("error = %v, want placeholder or invalid text", err)
			}
			if !test.wantErr && err != nil {
				t.Fatalf("error = %v, want nil", err)
			}
		})
	}
}

func TestPartialPlaceholderSuffixLength(t *testing.T) {
	t.Parallel()
	cases := []struct {
		text string
		want int
	}{
		{text: "plain text", want: 0},
		{text: "mail [EMAIL_1]", want: 0},
		{text: "mail [", want: 1},
		{text: "mail [EM", want: 3},
		{text: "mail [EMAIL_", want: 7},
		{text: "mail [EMAIL_1", want: 8},
		{text: "mail [ORG_12", want: 7},
		{text: "mail [note", want: 0},
		{text: "mail [INFO", want: 0},
		{text: "mail [email_1", want: 0},
		{text: "doc [ID_DOC_1", want: 9},
		{text: "doc [ID_DO", want: 6},
		{text: "doc [ID_", want: 4},
		{text: "doc [ID_DOC_", want: 8},
		{text: "a [EMAIL_1] b [OR", want: 3},
	}
	for _, test := range cases {
		if got := PartialPlaceholderSuffixLength(test.text); got != test.want {
			t.Fatalf("PartialPlaceholderSuffixLength(%q) = %d, want %d", test.text, got, test.want)
		}
	}
}
