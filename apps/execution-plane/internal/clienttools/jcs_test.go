package clienttools

import (
	"encoding/json"
	"testing"
)

// TestCanonicalizeJSON exercises CanonicalizeJSON against the official
// fixtures of the reference implementation
// (github.com/cyberphone/json-canonicalization testdata/{input,output}),
// covering RFC 8785 recursive key sorting, ECMAScript number formatting,
// unicode handling and string escaping. Every expected output was verified
// byte-for-byte against the reference Transform output.
func TestCanonicalizeJSON(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "arrays",
			in:   `[56,{"d":true,"10":null,"1":[]}]`,
			want: `[56,{"1":[],"10":null,"d":true}]`,
		},
		{
			name: "french locale keys",
			in:   `{"peach":"This sorting order","péché":"is wrong according to French","pêche":"but canonicalization MUST","sin":"ignore locale"}`,
			want: `{"peach":"This sorting order","péché":"is wrong according to French","pêche":"but canonicalization MUST","sin":"ignore locale"}`,
		},
		{
			name: "recursive key sorting and number normalization",
			in:   `{"1":{"f":{"f":"hi","F":5},"\n":56.0},"10":{},"":"empty","a":{},"111":[{"e":"yes","E":"no"}],"A":{}}`,
			want: `{"":"empty","1":{"\n":56,"f":{"F":5,"f":"hi"}},"10":{},"111":[{"E":"no","e":"yes"}],"A":{},"a":{}}`,
		},
		{
			name: "unnormalized unicode",
			in:   `{"Unnormalized Unicode":"A\u030a"}`,
			want: `{"Unnormalized Unicode":"Å"}`,
		},
		{
			name: "numbers and string escaping",
			in:   `{"numbers":[333333333.33333329,1E30,4.50,2e-3,0.000000000000000000000000001],"string":"\u20ac$\u000F\u000aA'\u0042\u0022\u005c\\\"\/","literals":[null,true,false]}`,
			want: `{"literals":[null,true,false],"numbers":[333333333.3333333,1e+30,4.5,0.002,1e-27],"string":"€$\u000f\nA'B\"\\\\\"/"}`,
		},
		{
			name: "weird keys",
			in:   `{"\u20ac":"Euro Sign","\r":"Carriage Return","\u000a":"Newline","1":"One","\u0080":"Control\u007f","\ud83d\ude02":"Smiley","\u00f6":"Latin Small Letter O With Diaeresis","\ufb33":"Hebrew Letter Dalet With Dagesh","</script>":"Browser Challenge"}`,
			want: "{\"\\n\":\"Newline\",\"\\r\":\"Carriage Return\",\"1\":\"One\",\"</script>\":\"Browser Challenge\",\"\u0080\":\"Control\x7f\",\"ö\":\"Latin Small Letter O With Diaeresis\",\"€\":\"Euro Sign\",\"😂\":\"Smiley\",\"דּ\":\"Hebrew Letter Dalet With Dagesh\"}",
		},
		{
			name: "surrounding whitespace trimmed",
			in:   "  { \"b\" : 1 , \"a\" : 2 }  ",
			want: `{"a":2,"b":1}`,
		},
		{
			name: "already canonical",
			in:   `{"a":1,"b":[true,null,{"c":"d"}]}`,
			want: `{"a":1,"b":[true,null,{"c":"d"}]}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := CanonicalizeJSON(json.RawMessage(tt.in))
			if err != nil {
				t.Fatalf("CanonicalizeJSON(%q) error = %v", tt.in, err)
			}
			if string(got) != tt.want {
				t.Errorf("CanonicalizeJSON(%q) = %q, want %q", tt.in, got, tt.want)
			}

			// JCS output must be stable: canonicalizing the canonical form
			// is a no-op (the reference suite asserts this too).
			again, err := CanonicalizeJSON(got)
			if err != nil {
				t.Fatalf("CanonicalizeJSON(canonical) error = %v", err)
			}
			if string(again) != tt.want {
				t.Errorf("canonicalize(canonicalize(%q)) = %q, want %q", tt.in, again, tt.want)
			}
		})
	}
}

// TestCanonicalizeJSONInvalidInput verifies CanonicalizeJSON fails closed on
// malformed documents. The reference implementation requires an object or
// array root, so scalar roots are rejected even though they are valid JSON.
func TestCanonicalizeJSONInvalidInput(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		in   string
	}{
		{"empty", ""},
		{"whitespace only", "   "},
		{"unclosed object", `{"a":`},
		{"unclosed string", `{"a":"unterminated`},
		{"trailing garbage", `{"a":1} x`},
		{"duplicate documents", `{"a":1}{"b":2}`},
		{"scalar number root", `42`},
		{"scalar string root", `"str"`},
		{"scalar null root", `null`},
		{"scalar bool root", `true`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := CanonicalizeJSON(json.RawMessage(tt.in))
			if err == nil {
				t.Fatalf("CanonicalizeJSON(%q) = %q, want error", tt.in, got)
			}
		})
	}
}
