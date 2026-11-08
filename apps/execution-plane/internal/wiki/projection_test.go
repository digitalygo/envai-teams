package wiki

import (
	"strings"
	"testing"
)

func TestProjectModelTextPreservesTextAndOmitsInlineImagePayloads(t *testing.T) {
	marker := modelImageOmissionMarker
	longText := strings.Repeat("transcribed Unicode текст preserved.\n", 80)
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "no image is byte-for-byte unchanged",
			input: " \tPrefix Καλημέρα 世界🙂\n\nbase64 SGVsbG8+/== and data:text/plain;base64,SGVsbG8=\nFinal sentinel. \n",
			want:  " \tPrefix Καλημέρα 世界🙂\n\nbase64 SGVsbG8+/== and data:text/plain;base64,SGVsbG8=\nFinal sentinel. \n",
		},
		{
			name:  "jpeg alt text and caption",
			input: "Before ![scanned page](data:image/jpeg;base64,/9j/4AAQSkZJRg==) Caption: 重要 text after.",
			want:  "Before ![scanned page](" + marker + ") Caption: 重要 text after.",
		},
		{
			name:  "png mime case and parameters",
			input: "![diagram](DATA:IMAGE/PNG;charset=UTF-8;BASE64,iVBORw0KGgo=)",
			want:  "![diagram](" + marker + ")",
		},
		{
			name:  "webp adjacent payloads",
			input: "data:image/png;base64,AAAAdata:image/WEBP;base64,UklGRg==",
			want:  marker + marker,
		},
		{
			name:  "multiline payload retains surrounding whitespace and captions",
			input: "\n![chart label](data:image/png;base64,AAAA\n  BBBB\r\nCCCC)\n\nCaption: résumé.\n",
			want:  "\n![chart label](" + marker + ")\n\nCaption: résumé.\n",
		},
		{
			name:  "multiline payload with wrapped spacing",
			input: "![chart](data:image/png;base64,AAAA  \n\tBBBB\nCCCC) Caption remains.",
			want:  "![chart](" + marker + ") Caption remains.",
		},
		{
			name:  "external image URL remains untouched",
			input: "![remote caption](https://example.test/image.png) trailing text",
			want:  "![remote caption](https://example.test/image.png) trailing text",
		},
		{
			name:  "plain text after bare data URI remains untouched",
			input: "data:image/png;base64,AAAA\nTranscribed paragraph remains complete.",
			want:  "[image omitted: visual content was not analyzed]\nTranscribed paragraph remains complete.",
		},
		{
			name:  "bare URI preserves a one-word transcript before punctuation",
			input: "data:image/png;base64,AAAA\nTRANSCRIPT)",
			want:  marker + "\nTRANSCRIPT)",
		},
		{
			name:  "bare URI preserves spacing before a transcript line",
			input: "data:image/png;base64,AAAA  \nTRANSCRIPT)",
			want:  marker + "  \nTRANSCRIPT)",
		},
		{
			name:  "bare URI preserves a blank-line transcript and separate punctuation",
			input: "data:image/png;base64,AAAA\n\nTRANSCRIPT\n)",
			want:  marker + "\n\nTRANSCRIPT\n)",
		},
		{
			name:  "bare URI preserves a blank-line transcript before punctuation",
			input: "data:image/png;base64,AAAA\n\nTRANSCRIPT)",
			want:  marker + "\n\nTRANSCRIPT)",
		},
		{
			name:  "mismatched wrapper delimiter preserves transcript",
			input: "<data:image/png;base64,AAAA\nTRANSCRIPT)",
			want:  "<" + marker + "\nTRANSCRIPT)",
		},

		{
			name:  "image-only text discloses omission",
			input: "data:image/webp;base64,UklGRjA=",
			want:  marker,
		},
		{
			name:  "ordinary paragraph after multiline image survives",
			input: "![image](data:image/jpeg;base64,AAAA)\n\nTranscribed paragraph remains complete.",
			want:  "![image](" + marker + ")\n\nTranscribed paragraph remains complete.",
		},
		{
			name:  "unsupported data forms remain intact",
			input: "data:image/png,plain-text data:image/png;base64 data:text/html;base64,PGgxPg==",
			want:  "data:image/png,plain-text data:image/png;base64 data:text/html;base64,PGgxPg==",
		},
		{
			name:  "long source prefix and final sentinel are not truncated",
			input: "Prefix sentinel.\n" + longText + "data:image/png;base64," + strings.Repeat("A", 4096) + "\n" + longText + "Final sentinel.",
			want:  "Prefix sentinel.\n" + longText + marker + "\n" + longText + "Final sentinel.",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := ProjectModelText(test.input); got != test.want {
				t.Fatalf("projection mismatch\n got: %q\nwant: %q", got, test.want)
			}
		})
	}
}

func TestProjectModelTextReducesLargeImageDataBeforeReturning(t *testing.T) {
	payload := strings.Repeat("A", 8<<20)
	input := "prefix data:image/jpeg;base64," + payload + " suffix"
	projected := ProjectModelText(input)
	if projected != "prefix "+modelImageOmissionMarker+" suffix" || len(projected) >= 128 {
		t.Fatalf("large image projection length=%d text=%q", len(projected), projected)
	}
}
