package billing

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/openrouter"
)

var errInvalidRate = errors.New("billing: reservation carries an invalid decimal rate")

type DecimalRate string

func (r *DecimalRate) UnmarshalJSON(data []byte) error {
	literal, err := decodeRateLiteral(data)
	if err != nil {
		return err
	}
	*r = DecimalRate(literal)
	return nil
}

func (r DecimalRate) MarshalJSON() ([]byte, error) {
	if r.Empty() {
		return []byte("null"), nil
	}
	if _, ok := r.Decimal(); !ok {
		return nil, fmt.Errorf("billing: rate %q is not a non-negative decimal number", string(r))
	}
	return []byte(r), nil
}

func (r DecimalRate) Decimal() (*big.Rat, bool) {
	if r.Empty() {
		return nil, false
	}
	parsed, ok := new(big.Rat).SetString(string(r))
	if !ok || parsed.Sign() < 0 {
		return nil, false
	}
	return parsed, true
}

func (r DecimalRate) Empty() bool {
	return r == ""
}

func decodeRateLiteral(data []byte) (string, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return "", nil
	}
	if trimmed[0] == '"' {
		var quoted string
		if err := json.Unmarshal(trimmed, &quoted); err != nil {
			return "", err
		}
		trimmed = []byte(strings.TrimSpace(quoted))
		if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
			return "", nil
		}
	}
	var literal json.Number
	if err := json.Unmarshal(trimmed, &literal); err != nil {
		return "", fmt.Errorf("billing: rate %s is not a decimal number", trimmed)
	}
	text := literal.String()
	parsed, ok := new(big.Rat).SetString(text)
	if !ok || parsed.Sign() < 0 {
		return "", fmt.Errorf("billing: rate %s is not a non-negative decimal number", text)
	}
	return text, nil
}

type ProviderRates struct {
	Prompt     DecimalRate
	Completion DecimalRate
	Request    DecimalRate
	Image      DecimalRate
}

func (m MaxPrice) Rates() (ProviderRates, error) {
	rates := ProviderRates{Prompt: m.Prompt, Completion: m.Completion, Request: m.Request, Image: m.Image}
	for _, rate := range []DecimalRate{rates.Prompt, rates.Completion, rates.Request, rates.Image} {
		if !rate.Empty() {
			if _, ok := rate.Decimal(); !ok {
				return ProviderRates{}, errInvalidRate
			}
		}
	}
	return rates, nil
}

func (r ProviderRates) Empty() bool {
	return r.Prompt.Empty() && r.Completion.Empty() && r.Request.Empty() && r.Image.Empty()
}

func (r ProviderRates) ProviderMaxPrice() *openrouter.ProviderMaxPrice {
	return &openrouter.ProviderMaxPrice{
		Prompt:     json.Number(r.Prompt),
		Completion: json.Number(r.Completion),
		Request:    json.Number(r.Request),
		Image:      json.Number(r.Image),
	}
}
