package orchestrator

import (
	"context"
	"encoding/json"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
)

const historicalYearPattern = `^(?:(?:0|[1-9][0-9]{0,12})|\[(?:AMOUNT|DATE|BUILDINGNUM)_[1-9][0-9]{0,8}\])$`
const expandedPagingPattern = `^(?:(?:0|[1-9][0-9]{0,12})|\[(?:AMOUNT|AGE)_[1-9][0-9]{0,8}\])$`
const expandedChartVersionPattern = `^(?:1|\[(?:AMOUNT|AGE)_[1-9][0-9]{0,8}\])$`
const historicalChartVersionPattern = `^(?:1|\[AMOUNT_[1-9][0-9]{0,8}\])$`
const historicalChartValuePattern = `^(?:-?(?:0|[1-9][0-9]{0,12})(?:\.[0-9]{1,30})?|\[(?:AMOUNT|AGE)_[1-9][0-9]{0,8}\])$`

var historicalYearToken = regexp.MustCompile(`\A\[(?:AMOUNT|DATE|BUILDINGNUM)_[1-9][0-9]{0,8}\]\z`)
var historicalChartToken = regexp.MustCompile(`\A\[(?:AMOUNT|AGE)_[1-9][0-9]{0,8}\]\z`)
var exactHistoricalToken = regexp.MustCompile(`\A\[[A-Z0-9_]+_[1-9][0-9]{0,8}\]\z`)
var historicalDecimal = regexp.MustCompile(`\A-?(?:0|[1-9][0-9]{0,12})(?:\.[0-9]{1,30})?\z`)

type historicalNumberPolicy struct {
	min, max       int64
	lexicalPattern string         // empty: the registered live field is integer-only
	token          *regexp.Regexp // exact scoped numeric token category, never an invocation authorization
	decimal        bool
}

type historicalField struct {
	kind   string
	number *historicalNumberPolicy
}

type historicalObjectSpec struct {
	fields   map[string]historicalField
	required []string
}

func historicalInteger(min, max int64, pattern string, token *regexp.Regexp) historicalField {
	return historicalField{number: &historicalNumberPolicy{min: min, max: max, lexicalPattern: pattern, token: token}}
}

func historicalPagingSpec(fields map[string]string, maxLimit, maxOffset int64, pattern string, required ...string) historicalObjectSpec {
	spec := historicalObjectSpec{fields: map[string]historicalField{}, required: required}
	for key, kind := range fields {
		spec.fields[key] = historicalField{kind: kind}
	}
	spec.fields["limit"] = historicalInteger(1, maxLimit, pattern, listContractsAmountToken)
	spec.fields["offset"] = historicalInteger(0, maxOffset, pattern, listContractsAmountToken)
	return spec
}

var historicalChartValue = historicalField{number: &historicalNumberPolicy{min: -1000000000000, max: 1000000000000, lexicalPattern: historicalChartValuePattern, token: historicalChartToken, decimal: true}}
var historicalChartDataset = historicalObjectSpec{fields: map[string]historicalField{"label": {kind: "string"}, "values": {kind: "values"}, "color": {kind: "string"}}, required: []string{"label", "values"}}

// Audited finite read-only/presentation schemas. The projected registry omits
// some business bounds, so match its actual property/union structure first and
// enforce the narrower bounds here. Do not infer policies from field names or
// from free-form schema descriptions. Other registered tools remain generic.
var historicalNumericSpecs = func() map[string]historicalObjectSpec {
	specs := map[string]historicalObjectSpec{
		"list_contracts":                     historicalPagingSpec(protectedPagingFields("list_contracts"), 50, 999999, listContractsPagingPattern),
		"list_company_documents":             historicalPagingSpec(protectedPagingFields("list_company_documents"), 50, 999999, listContractsPagingPattern),
		"list_company_counterparties":        historicalPagingSpec(map[string]string{"query": "string"}, 50, 999999, ""),
		"check_company_financial_statements": historicalPagingSpec(map[string]string{"statement_id": "string", "source_type": "string"}, 100, 200000, listContractsPagingPattern),
		"get_counterparty_info":              historicalPagingSpec(map[string]string{"counterparty_id": "string", "name": "string", "vat_number": "string", "tax_code": "string"}, 50, 999999, ""),
		"list_movements":                     historicalPagingSpec(map[string]string{"contract_id": "string", "date_from": "string", "date_to": "string"}, 50, 100000, "", "contract_id"),
		"find_contract_references":           historicalPagingSpec(map[string]string{"query": "string"}, 25, 100000, ""),
		"get_document_contract_context":      historicalPagingSpec(map[string]string{"query": "string"}, 25, 10000, ""),
		"render_chart": {fields: map[string]historicalField{
			"version": historicalInteger(1, 1, historicalChartVersionPattern, listContractsAmountToken), "type": {kind: "string"}, "title": {kind: "string"}, "unit": {kind: "string"}, "labels": {kind: "labels"}, "datasets": {kind: "datasets"},
		}, required: []string{"version", "type", "title", "labels", "datasets"}},
	}
	specs["check_company_financial_statements"].fields["fiscal_year"] = historicalInteger(1900, 2100, historicalYearPattern, historicalYearToken)
	specs["get_counterparty_info"].fields["history_limit"] = historicalInteger(1, 50, "", listContractsAmountToken)
	specs["get_counterparty_info"].fields["history_offset"] = historicalInteger(0, 999999, "", listContractsAmountToken)
	return specs
}()

func historicalSchemaKeys(schema map[string]any, allowed ...string) bool {
	for key := range schema {
		known := false
		for _, a := range allowed {
			if key == a {
				known = true
				break
			}
		}
		if !known {
			return false
		}
	}
	return true
}

func historicalSchemaRequired(raw any, required []string) bool {
	var values []string
	switch typed := raw.(type) {
	case nil:
	case []string:
		values = typed
	case []any:
		for _, item := range typed {
			s, ok := item.(string)
			if !ok {
				return false
			}
			values = append(values, s)
		}
	default:
		return false
	}
	if len(values) != len(required) {
		return false
	}
	seen := map[string]bool{}
	for _, key := range values {
		if seen[key] {
			return false
		}
		seen[key] = true
	}
	for _, key := range required {
		if !seen[key] {
			return false
		}
	}
	return true
}

func historicalSchemaNumericBound(schema map[string]any, key string, expected int64) bool {
	raw, present := schema[key]
	if !present {
		return true
	}
	switch value := raw.(type) {
	case float64:
		return value == float64(expected)
	case int:
		return int64(value) == expected
	case int64:
		return value == expected
	case json.Number:
		return value.String() == strconv.FormatInt(expected, 10)
	}
	return false
}

func (p historicalNumberPolicy) matchesSchema(schema map[string]any) bool {
	numericType := "integer"
	if p.decimal {
		numericType = "number"
	}
	numericMatches := func(numeric map[string]any) bool {
		return numeric["type"] == numericType && historicalSchemaKeys(numeric, "type", "minimum", "maximum", "const", "default", "description") && historicalSchemaNumericBound(numeric, "minimum", p.min) && historicalSchemaNumericBound(numeric, "maximum", p.max) && (!p.decimal || numeric["const"] == nil) && (numeric["const"] == nil || p.min == p.max && historicalSchemaNumericBound(numeric, "const", p.min))
	}
	if p.lexicalPattern == "" {
		return numericMatches(schema)
	}
	if !historicalSchemaKeys(schema, "anyOf", "description") {
		return false
	}
	branches, ok := schema["anyOf"].([]any)
	if !ok || len(branches) != 2 {
		return false
	}
	numeric, ok := branches[0].(map[string]any)
	if !ok || !numericMatches(numeric) {
		return false
	}
	lexical, ok := branches[1].(map[string]any)
	return ok && len(lexical) == 2 && lexical["type"] == "string" && lexical["pattern"] == p.lexicalPattern
}

func (field historicalField) matchesSchema(schema map[string]any) bool {
	if field.number != nil {
		return field.number.matchesSchema(schema)
	}
	switch field.kind {
	case "string":
		return schema["type"] == "string" && historicalSchemaKeys(schema, "type", "description", "pattern", "enum", "minLength", "maxLength", "default")
	case "boolean":
		return schema["type"] == "boolean" && historicalSchemaKeys(schema, "type", "description", "default")
	case "labels", "datasets", "values":
		if schema["type"] != "array" || !historicalSchemaKeys(schema, "type", "items", "minItems", "maxItems", "description") {
			return false
		}
		items, ok := schema["items"].(map[string]any)
		if !ok {
			return false
		}
		switch field.kind {
		case "labels":
			return historicalField{kind: "string"}.matchesSchema(items)
		case "datasets":
			return historicalChartDataset.matchesSchema(items)
		default:
			return historicalChartValue.matchesSchema(items)
		}
	}
	return false
}

func (spec historicalObjectSpec) matchesSchema(schema map[string]any) bool {
	if schema["type"] != "object" || schema["additionalProperties"] != false || !historicalSchemaKeys(schema, "type", "additionalProperties", "properties", "required", "description") || !historicalSchemaRequired(schema["required"], spec.required) {
		return false
	}
	properties, ok := schema["properties"].(map[string]any)
	if !ok || len(properties) != len(spec.fields) {
		return false
	}
	for key, field := range spec.fields {
		raw, ok := properties[key].(map[string]any)
		if !ok || !field.matchesSchema(raw) {
			return false
		}
	}
	return true
}

type numericSchemaProfile uint8

const (
	noNumericSchema numericSchemaProfile = iota
	legacyNumericSchema
	expandedNumericSchema
)

// These are exact known schema generations, not inference from arbitrary
// field names. The expanded profiles are accepted only when the currently
// offered client registration declares every new lexical union.
var expandedNumericSpecs = func() map[string]historicalObjectSpec {
	result := map[string]historicalObjectSpec{}
	for _, name := range []string{"list_contracts", "list_company_documents", "list_company_counterparties", "get_counterparty_info", "list_movements", "check_company_financial_statements", "render_chart"} {
		old := historicalNumericSpecs[name]
		spec := historicalObjectSpec{required: old.required, fields: make(map[string]historicalField, len(old.fields))}
		for key, field := range old.fields {
			if field.number != nil {
				policy := *field.number
				if name == "render_chart" && key == "version" {
					policy.lexicalPattern = expandedChartVersionPattern
					policy.token = historicalChartToken
				} else if policy.lexicalPattern == "" || policy.lexicalPattern == listContractsPagingPattern {
					policy.lexicalPattern = expandedPagingPattern
					policy.token = historicalChartToken
				}
				field.number = &policy
			}
			spec.fields[key] = field
		}
		result[name] = spec
	}
	return result
}()

func numericSpec(name string, profile numericSchemaProfile) (historicalObjectSpec, bool) {
	switch profile {
	case legacyNumericSchema:
		spec, known := historicalNumericSpecs[name]
		return spec, known
	case expandedNumericSchema:
		spec, known := expandedNumericSpecs[name]
		return spec, known
	default:
		return historicalObjectSpec{}, false
	}
}

func offeredNumericProfile(name string, tools []Tool) numericSchemaProfile {
	legacy, known := historicalNumericSpecs[name]
	if !known {
		return noNumericSchema
	}
	profile := noNumericSchema
	for _, tool := range tools {
		if tool.Name != name {
			continue
		}
		if profile != noNumericSchema || tool.Kind != ToolKindClient {
			return noNumericSchema
		}
		if legacy.matchesSchema(tool.Parameters) {
			profile = legacyNumericSchema
		} else if expanded, ok := expandedNumericSpecs[name]; ok && expanded.matchesSchema(tool.Parameters) {
			profile = expandedNumericSchema
		} else {
			return noNumericSchema
		}
	}
	return profile
}

func offeredHistoricalNumeric(name string, tools []Tool) bool {
	return offeredNumericProfile(name, tools) != noNumericSchema
}

// Only current client tools whose exact offered schema accepts protected lexical
// values at every audited numeric leaf are eligible. Integer-only controls
// remain generic and cannot silently turn into strings at dispatch. The first
// two list tools retain their legacy specialized paging projection only when
// that exact legacy schema is registered.
func liveLexicalNumericTool(name string, profile numericSchemaProfile) bool {
	if name == "check_company_financial_statements" || name == "render_chart" {
		_, known := numericSpec(name, profile)
		return known
	}
	if profile != expandedNumericSchema {
		return false
	}
	_, known := expandedNumericSpecs[name]
	return known
}

func offeredLiveLexicalNumeric(name string, tools []Tool) bool {
	return liveLexicalNumericTool(name, offeredNumericProfile(name, tools))
}

func (p historicalNumberPolicy) validRaw(raw string) bool {
	if !p.decimal {
		n, err := strconv.ParseInt(raw, 10, 64)
		return err == nil && strconv.FormatInt(n, 10) == raw && n >= p.min && n <= p.max
	}
	if !historicalDecimal.MatchString(raw) {
		return false
	}
	n, ok := new(big.Rat).SetString(raw)
	return ok && n.Cmp(big.NewRat(p.min, 1)) >= 0 && n.Cmp(big.NewRat(p.max, 1)) <= 0
}

// A closed server-owned history pair is evidence, not an invocation. A later
// dictionary may classify the same canonical number in a different category.
// Keep that exact authoritative token in history only; never reinterpret an
// unknown token or change the registered live field's category policy.
func (p historicalNumberPolicy) tokenOriginal(turn *pii.Turn, token string, closed bool) (string, bool) {
	if !p.token.MatchString(token) && (!closed || !exactHistoricalToken.MatchString(token)) {
		return "", false
	}
	dictionary := turn.Dictionary()
	original, exists := dictionary[token]
	if !exists || !p.validRaw(original) || pii.ValidateKnownPlaceholders(token, dictionary) != nil {
		return "", false
	}
	return original, true
}

func (p historicalNumberPolicy) validValue(turn *pii.Turn, value any, closed bool) bool {
	switch typed := value.(type) {
	case json.Number:
		return p.validRaw(typed.String())
	case string:
		if _, ok := p.tokenOriginal(turn, typed, closed); ok {
			return true
		}
		return p.validRaw(typed)
	}
	return false
}

func (p historicalNumberPolicy) protect(ctx context.Context, turn *pii.Turn, value any, diagnostic *privacyArgumentsDiagnostic, depth int, closed bool) (any, string, error) {
	position := privacyNextPosition(diagnostic)
	raw := ""
	switch typed := value.(type) {
	case json.Number:
		raw = typed.String()
	case string:
		raw = typed
	default:
		markPrivacyRejection(diagnostic, position, depth)
		return nil, "unsupported_json", pii.ErrUnsupportedJSON
	}
	if !p.validValue(turn, value, closed) {
		markPrivacyRejection(diagnostic, position, depth)
		return nil, "unsupported_json", pii.ErrUnsupportedJSON
	}
	checked, detail, err := protectTextDetailed(ctx, turn, raw)
	if err != nil {
		markPrivacyRejection(diagnostic, position, depth)
		return nil, detail, err
	}
	if checked == raw {
		return value, "", nil
	}
	_, rawToken := p.tokenOriginal(turn, raw, closed)
	original, exact := p.tokenOriginal(turn, checked, closed)
	if rawToken || !exact || original != raw {
		markPrivacyRejection(diagnostic, position, depth)
		markPrivacyNumericDiagnostic(diagnostic, privacyNumericDiagnostic{kind: "rewritten_numeric", shape: privacyNumericShape(raw), bucket: privacyDigitBucket(raw)})
		return nil, "rejected_numeric_value", pii.ErrUnsupportedJSON
	}
	return checked, "", nil
}

func historicalChartText(value any, max int) bool {
	s, ok := value.(string)
	return ok && utf8.ValidString(s) && strings.TrimSpace(s) != "" && utf8.RuneCountInString(s) <= max
}

func (spec historicalObjectSpec) valid(turn *pii.Turn, object map[string]any, closed bool) bool {
	for _, required := range spec.required {
		if _, ok := object[required]; !ok {
			return false
		}
	}
	for key, value := range object {
		field, ok := spec.fields[key]
		if !ok {
			return false
		}
		if field.number != nil {
			if !field.number.validValue(turn, value, closed) {
				return false
			}
			continue
		}
		switch field.kind {
		case "string":
			if _, ok := value.(string); !ok {
				return false
			}
		case "boolean":
			if _, ok := value.(bool); !ok {
				return false
			}
		case "labels", "datasets", "values":
			if _, ok := value.([]any); !ok {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func historicalNumericShape(turn *pii.Turn, name string, profile numericSchemaProfile, object map[string]any, closed bool) bool {
	spec, known := numericSpec(name, profile)
	if !known || turn == nil || !spec.valid(turn, object, closed) {
		return false
	}
	switch name {
	case "list_company_documents":
		_, cp := object["counterparty_id"]
		_, internal := object["internal"]
		return !cp || !internal
	case "get_counterparty_info":
		count := 0
		for _, key := range []string{"counterparty_id", "name", "vat_number", "tax_code"} {
			if s, ok := object[key].(string); ok {
				if strings.TrimSpace(s) == "" {
					return false
				}
				count++
			}
		}
		return count == 1
	case "render_chart":
		if !historicalChartText(object["title"], 80) {
			return false
		}
		if unit, ok := object["unit"]; ok && !historicalChartText(unit, 24) {
			return false
		}
		kind := object["type"].(string)
		if kind != "line" && kind != "bar" && kind != "radar" {
			return false
		}
		labels := object["labels"].([]any)
		count := len(labels)
		if count < 1 || count > 60 || kind == "radar" && count < 3 {
			return false
		}
		for _, label := range labels {
			if !historicalChartText(label, 80) {
				return false
			}
		}
		datasets := object["datasets"].([]any)
		if len(datasets) < 1 || len(datasets) > 4 {
			return false
		}
		for _, raw := range datasets {
			ds, ok := raw.(map[string]any)
			if !ok || !historicalChartDataset.valid(turn, ds, closed) || !historicalChartText(ds["label"], 80) {
				return false
			}
			if color, ok := ds["color"].(string); ok && color != "blue" && color != "teal" && color != "orange" && color != "violet" {
				return false
			}
			values := ds["values"].([]any)
			if len(values) != count {
				return false
			}
			for _, value := range values {
				if !historicalChartValue.number.validValue(turn, value, closed) {
					return false
				}
			}
		}
	}
	return true
}

// Protect the exact validated schema recursively. Only declared numeric leaves
// use the verified lexical policy. Keys, strings, IDs, labels and all other
// contents still pass the ordinary PII boundary; structural key rewrites fail.
func protectHistoricalNumericObject(ctx context.Context, turn *pii.Turn, spec historicalObjectSpec, object map[string]any, depth int, diagnostic *privacyArgumentsDiagnostic, closed bool) (map[string]any, string, error) {
	privacyNextPosition(diagnostic)
	result := make(map[string]any, len(object))
	for _, key := range sortedSchemaKeys(object) {
		position := privacyNextPosition(diagnostic)
		checked, detail, err := protectTextDetailed(ctx, turn, key)
		if err != nil || checked != key {
			markPrivacyRejection(diagnostic, position, depth+1)
			if err != nil {
				return nil, detail, err
			}
			return nil, "normalized_key_collision", pii.ErrUnsupportedJSON
		}
		field := spec.fields[key]
		value := object[key]
		var protected any
		switch {
		case field.number != nil:
			protected, detail, err = field.number.protect(ctx, turn, value, diagnostic, depth+1, closed)
		case field.kind == "datasets":
			privacyNextPosition(diagnostic)
			datasets := value.([]any)
			out := make([]any, len(datasets))
			for i, raw := range datasets {
				out[i], detail, err = protectHistoricalNumericObject(ctx, turn, historicalChartDataset, raw.(map[string]any), depth+2, diagnostic, closed)
				if err != nil {
					return nil, detail, err
				}
			}
			protected = out
		case field.kind == "values":
			privacyNextPosition(diagnostic)
			values := value.([]any)
			out := make([]any, len(values))
			for i, item := range values {
				out[i], detail, err = historicalChartValue.number.protect(ctx, turn, item, diagnostic, depth+2, closed)
				if err != nil {
					return nil, detail, err
				}
			}
			protected = out
		default:
			protected, detail, err = protectDataValueDetailed(ctx, turn, value, depth+1, diagnostic)
		}
		if err != nil {
			return nil, detail, err
		}
		result[key] = protected
	}
	return result, "", nil
}
