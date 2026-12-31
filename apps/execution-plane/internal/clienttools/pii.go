package clienttools

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"unicode/utf8"
)

type PIIMode string

const (
	PIINone     PIIMode = "none"
	PIIRequired PIIMode = "required"
	PIIOptional PIIMode = "optional"
)

var ErrInvalidPIIPolicy = errors.New("invalid tool pii policy")

type PIIFields map[string]PIIMode

type PIIPolicy struct {
	Input  PIIFields `json:"input,omitempty"`
	Output PIIFields `json:"output,omitempty"`
}

type PIISelection struct {
	Input  []string `json:"input,omitempty"`
	Output []string `json:"output,omitempty"`
}

func pointerParts(path string) ([]string, error) {
	if !utf8.ValidString(path) || len(path) == 0 || len(path) > 512 || path[0] != '/' {
		return nil, ErrInvalidPIIPolicy
	}
	parts := strings.Split(path[1:], "/")
	if len(parts) > 32 {
		return nil, ErrInvalidPIIPolicy
	}
	for i, s := range parts {
		if s == "" {
			return nil, ErrInvalidPIIPolicy
		}
		for j := 0; j < len(s); j++ {
			if s[j] == '~' {
				if j+1 >= len(s) || (s[j+1] != '0' && s[j+1] != '1') {
					return nil, ErrInvalidPIIPolicy
				}
				j++
			}
		}
		parts[i] = strings.ReplaceAll(strings.ReplaceAll(s, "~1", "/"), "~0", "~")
	}
	return parts, nil
}

func (f PIIFields) Validate() error {
	if len(f) > 256 {
		return ErrInvalidPIIPolicy
	}
	for path, mode := range f {
		if _, err := pointerParts(path); err != nil {
			return err
		}
		if mode != PIINone && mode != PIIRequired && mode != PIIOptional {
			return ErrInvalidPIIPolicy
		}
		for other := range f {
			if path != other && (strings.HasPrefix(other, path+"/") || strings.HasPrefix(path, other+"/")) {
				return ErrInvalidPIIPolicy
			}
		}
	}
	return nil
}
func (p PIIPolicy) Validate() error {
	if err := p.Input.Validate(); err != nil {
		return err
	}
	return p.Output.Validate()
}
func (f PIIFields) ValidateSelection(selected []string) error {
	if err := f.Validate(); err != nil {
		return err
	}
	if len(selected) > 256 {
		return ErrInvalidPIIPolicy
	}
	seen := map[string]bool{}
	for _, p := range selected {
		if seen[p] || f[p] != PIIOptional {
			return ErrInvalidPIIPolicy
		}
		seen[p] = true
	}
	return nil
}

func (p PIIPolicy) RequiresProtection(selected PIISelection) bool {
	if len(selected.Input) != 0 || len(selected.Output) != 0 {
		return true
	}
	for _, fields := range []PIIFields{p.Input, p.Output} {
		for _, mode := range fields {
			if mode == PIIRequired {
				return true
			}
		}
	}
	return false
}

func (f PIIFields) Apply(raw string, selected []string, protect func(string) (string, error)) (string, error) {
	if err := f.ValidateSelection(selected); err != nil {
		return "", err
	}
	if len(f) == 0 {
		return raw, nil
	}
	if !utf8.ValidString(raw) {
		return "", ErrInvalidPIIPolicy
	}
	decoder := json.NewDecoder(bytes.NewBufferString(raw))
	decoder.UseNumber()
	value, err := decodeUnique(decoder, 0)
	if err != nil {
		return "", ErrInvalidPIIPolicy
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return "", ErrInvalidPIIPolicy
	}
	opt := map[string]bool{}
	for _, p := range selected {
		opt[p] = true
	}
	paths := make([]string, 0, len(f))
	for path := range f {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	for _, path := range paths {
		if f[path] != PIIRequired && (f[path] != PIIOptional || !opt[path]) {
			continue
		}
		parts, _ := pointerParts(path)
		if err := transformPath(value, parts, func(s string) (string, error) { return s, nil }); err != nil {
			return "", err
		}
	}
	for _, path := range paths {
		if f[path] != PIIRequired && (f[path] != PIIOptional || !opt[path]) {
			continue
		}
		parts, _ := pointerParts(path)
		if err := transformPath(value, parts, protect); err != nil {
			return "", err
		}
	}
	out, err := json.Marshal(value)
	if err != nil {
		return "", ErrInvalidPIIPolicy
	}
	return string(out), nil
}

func decodeUnique(d *json.Decoder, depth int) (any, error) {
	if depth > 64 {
		return nil, ErrInvalidPIIPolicy
	}
	token, err := d.Token()
	if err != nil {
		return nil, err
	}
	switch token {
	case json.Delim('{'):
		obj := map[string]any{}
		for d.More() {
			key, err := d.Token()
			if err != nil {
				return nil, err
			}
			k, ok := key.(string)
			if !ok {
				return nil, ErrInvalidPIIPolicy
			}
			if _, exists := obj[k]; exists {
				return nil, ErrInvalidPIIPolicy
			}
			v, err := decodeUnique(d, depth+1)
			if err != nil {
				return nil, err
			}
			obj[k] = v
		}
		end, err := d.Token()
		if err != nil || end != json.Delim('}') {
			return nil, ErrInvalidPIIPolicy
		}
		return obj, nil
	case json.Delim('['):
		var arr []any
		for d.More() {
			v, err := decodeUnique(d, depth+1)
			if err != nil {
				return nil, err
			}
			arr = append(arr, v)
		}
		end, err := d.Token()
		if err != nil || end != json.Delim(']') {
			return nil, ErrInvalidPIIPolicy
		}
		if arr == nil {
			arr = []any{}
		}
		return arr, nil
	default:
		return token, nil
	}
}

func transformPath(value any, parts []string, protect func(string) (string, error)) error {
	key := parts[0]
	if obj, ok := value.(map[string]any); ok {
		if key == "*" {
			return ErrInvalidPIIPolicy
		}
		v, exists := obj[key]
		if !exists {
			return nil
		}
		if len(parts) > 1 {
			return transformPath(v, parts[1:], protect)
		}
		transformed, err := transformValue(v, protect)
		if err != nil {
			return err
		}
		obj[key] = transformed
		return nil
	}
	if arr, ok := value.([]any); ok {
		if key != "*" {
			return ErrInvalidPIIPolicy
		}
		for i, v := range arr {
			if len(parts) > 1 {
				if err := transformPath(v, parts[1:], protect); err != nil {
					return err
				}
				continue
			}
			t, err := transformValue(v, protect)
			if err != nil {
				return err
			}
			arr[i] = t
		}
		return nil
	}
	if value == nil {
		return nil
	}
	return fmt.Errorf("%w: path does not match structured output", ErrInvalidPIIPolicy)
}

func transformValue(value any, protect func(string) (string, error)) (any, error) {
	switch v := value.(type) {
	case string:
		if strings.TrimSpace(v) == "" {
			return v, nil
		}
		return protect(v)
	case json.Number:
		protected, err := protect(v.String())
		if err != nil {
			return nil, err
		}
		if protected == v.String() {
			return v, nil
		}
		return protected, nil
	case bool:
		original := fmt.Sprint(v)
		protected, err := protect(original)
		if err != nil {
			return nil, err
		}
		if protected == original {
			return v, nil
		}
		return protected, nil
	case map[string]any:
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			t, err := transformValue(v[k], protect)
			if err != nil {
				return nil, err
			}
			v[k] = t
		}
		return v, nil
	case []any:
		for i, item := range v {
			t, err := transformValue(item, protect)
			if err != nil {
				return nil, err
			}
			v[i] = t
		}
		return v, nil
	default:
		return v, nil
	}
}

func DecodePIISelections(raw []byte) (map[string]PIISelection, error) {
	if !utf8.Valid(raw) {
		return nil, ErrInvalidPIIPolicy
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	v, err := decodeUnique(d, 0)
	if err != nil {
		return nil, ErrInvalidPIIPolicy
	}
	obj, ok := v.(map[string]any)
	if !ok || len(obj) > 256 {
		return nil, ErrInvalidPIIPolicy
	}
	out := map[string]PIISelection{}
	for name, rawSelection := range obj {
		selection, ok := rawSelection.(map[string]any)
		if !ok {
			return nil, ErrInvalidPIIPolicy
		}
		var entry PIISelection
		for side, rawPaths := range selection {
			paths, ok := rawPaths.([]any)
			if !ok || len(paths) > 256 {
				return nil, ErrInvalidPIIPolicy
			}
			seen := map[string]bool{}
			var list []string
			for _, p := range paths {
				str, ok := p.(string)
				if !ok || seen[str] {
					return nil, ErrInvalidPIIPolicy
				}
				if _, err := pointerParts(str); err != nil {
					return nil, err
				}
				seen[str] = true
				list = append(list, str)
			}
			sort.Strings(list)
			switch side {
			case "input":
				entry.Input = list
			case "output":
				entry.Output = list
			default:
				return nil, ErrInvalidPIIPolicy
			}
		}
		if len(entry.Input)+len(entry.Output) == 0 {
			return nil, ErrInvalidPIIPolicy
		}
		out[name] = entry
	}
	return out, nil
}

func DecodePIIResultFields(raw []byte) ([]string, error) {
	if !utf8.Valid(raw) {
		return nil, ErrInvalidPIIPolicy
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	v, err := decodeUnique(d, 0)
	if err != nil {
		return nil, ErrInvalidPIIPolicy
	}
	obj, ok := v.(map[string]any)
	if !ok {
		return nil, ErrInvalidPIIPolicy
	}
	if _, err := d.Token(); !errors.Is(err, io.EOF) {
		return nil, ErrInvalidPIIPolicy
	}
	for key := range obj {
		if strings.EqualFold(key, "pii_fields") && key != "pii_fields" {
			return nil, ErrInvalidPIIPolicy
		}
	}
	field, exists := obj["pii_fields"]
	if !exists {
		return nil, nil
	}
	paths, ok := field.([]any)
	if !ok || len(paths) > 256 {
		return nil, ErrInvalidPIIPolicy
	}
	var out []string
	seen := map[string]bool{}
	for _, p := range paths {
		v, ok := p.(string)
		if !ok || seen[v] {
			return nil, ErrInvalidPIIPolicy
		}
		if _, err := pointerParts(v); err != nil {
			return nil, err
		}
		seen[v] = true
		out = append(out, v)
	}
	return out, nil
}

func ValidatePIIReferences(raw string, visit func(string) error) error {
	if !utf8.ValidString(raw) {
		return ErrInvalidPIIPolicy
	}
	if !json.Valid([]byte(raw)) {
		return visit(raw)
	}
	d := json.NewDecoder(strings.NewReader(raw))
	d.UseNumber()
	value, err := decodeUnique(d, 0)
	if err != nil {
		return ErrInvalidPIIPolicy
	}
	return walkPIIReferences(value, visit)
}
func walkPIIReferences(value any, visit func(string) error) error {
	switch v := value.(type) {
	case string:
		return visit(v)
	case []any:
		for _, item := range v {
			if err := walkPIIReferences(item, visit); err != nil {
				return err
			}
		}
	case map[string]any:
		for key, item := range v {
			if err := visit(key); err != nil {
				return err
			}
			if err := walkPIIReferences(item, visit); err != nil {
				return err
			}
		}
	}
	return nil
}
