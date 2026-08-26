package clienttools

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/cyberphone/json-canonicalization/go/src/webpki.org/jsoncanonicalizer"
)

// CanonicalizeJSON serializes raw according to RFC 8785 (JSON
// Canonicalization Scheme): object keys are sorted lexicographically by
// UTF-16 code units (recursively), whitespace outside strings is dropped,
// numbers use the shortest ECMAScript representation, and only the JSON
// mandatory escapes are kept. The canonical form is what the tool request
// signature covers (DRC-envai-aaas-client-tools.md "Signature scheme").
//
// The input is validated as a JSON document and then passed as raw bytes to
// the reference implementation (github.com/cyberphone/json-canonicalization)
// without any intermediate float64 round-trip, so number precision is
// preserved exactly as the RFC requires. The reference implementation
// requires an object or array document root; scalar roots are rejected with
// an error, which matches the tool contract because arguments are always a
// JSON Schema object.
func CanonicalizeJSON(raw json.RawMessage) ([]byte, error) {
	if len(raw) == 0 {
		return nil, errors.New("clienttools: canonicalize json: empty input")
	}
	if !json.Valid(raw) {
		return nil, errors.New("clienttools: canonicalize json: invalid JSON document")
	}
	canonical, err := jsoncanonicalizer.Transform(raw)
	if err != nil {
		return nil, fmt.Errorf("clienttools: canonicalize json: %w", err)
	}
	return canonical, nil
}
