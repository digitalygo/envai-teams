package orchestrator

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
)

type approvedToolFieldKind int

const (
	approvedFieldString approvedToolFieldKind = iota
	approvedFieldID
	approvedFieldEnum
	approvedFieldBool
	approvedFieldInteger
)

type approvedToolField struct {
	kind     approvedToolFieldKind
	maxRunes int
	minimum  int64
	maximum  int64
	enum     []string
	pattern  *regexp.Regexp
}

type approvedToolSpec struct {
	fields   map[string]approvedToolField
	selector []string
}

const approvedBudgetMindProjectEnv = "PRIVACY_APPROVED_BUDGETMIND_PROJECT_ID"

var approvedProjectIDPattern = regexp.MustCompile(`^prj_[0-7][0-9A-HJKMNP-TV-Z]{25}$`)

func parseApprovedBudgetMindProjectID(value string) (string, error) {
	if value == "" {
		return "", nil
	}
	if !approvedProjectIDPattern.MatchString(value) {
		return "", fmt.Errorf("orchestrator: %s must be empty or a single prj_<ulid> project id", approvedBudgetMindProjectEnv)
	}
	return value, nil
}

func approvedBudgetMindProjectFromEnv() (string, error) {
	return parseApprovedBudgetMindProjectID(strings.TrimSpace(os.Getenv(approvedBudgetMindProjectEnv)))
}

func ApprovedBudgetMindProjectFromEnv() (string, error) {
	return approvedBudgetMindProjectFromEnv()
}

var (
	approvedCounterpartyIDPattern = regexp.MustCompile(`^ctp_[0-7][0-9a-hjkmnp-tv-z]{25}$`)
	approvedContractTypeIDPattern = regexp.MustCompile(`^cty_[0-7][0-9a-hjkmnp-tv-z]{25}$`)
	approvedIntegerPattern        = regexp.MustCompile(`^-?[0-9]+$`)
)

func approvedPagingFields() (map[string]approvedToolField, map[string]approvedToolField) {
	limits := map[string]approvedToolField{
		"limit":         {kind: approvedFieldInteger, minimum: 1, maximum: 50},
		"history_limit": {kind: approvedFieldInteger, minimum: 1, maximum: 50},
	}
	offsets := map[string]approvedToolField{
		"offset":         {kind: approvedFieldInteger, minimum: 0, maximum: 999999},
		"history_offset": {kind: approvedFieldInteger, minimum: 0, maximum: 999999},
	}
	return limits, offsets
}

var approvedBudgetMindTools = buildApprovedBudgetMindTools()

func buildApprovedBudgetMindTools() map[string]approvedToolSpec {
	limits, offsets := approvedPagingFields()
	counterpartyID := approvedToolField{kind: approvedFieldID, pattern: approvedCounterpartyIDPattern}
	specs := map[string]approvedToolSpec{
		"get_counterparty_info": {
			fields: map[string]approvedToolField{
				"counterparty_id": counterpartyID,
				"name":            {kind: approvedFieldString, maxRunes: 255},
				"vat_number":      {kind: approvedFieldString, maxRunes: 32},
				"tax_code":        {kind: approvedFieldString, maxRunes: 32},
				"limit":           limits["limit"],
				"offset":          offsets["offset"],
				"history_limit":   limits["history_limit"],
				"history_offset":  offsets["history_offset"],
			},
			selector: []string{"counterparty_id", "name", "vat_number", "tax_code"},
		},
		"list_contracts": {
			fields: map[string]approvedToolField{
				"code":             {kind: approvedFieldString, maxRunes: 64},
				"title":            {kind: approvedFieldString, maxRunes: 255},
				"status":           {kind: approvedFieldEnum, enum: []string{"draft", "active", "terminated"}},
				"counterparty_id":  counterpartyID,
				"contract_type_id": {kind: approvedFieldID, pattern: approvedContractTypeIDPattern},
				"include_archived": {kind: approvedFieldBool},
				"limit":            limits["limit"],
				"offset":           offsets["offset"],
			},
		},
		"list_company_counterparties": {
			fields: map[string]approvedToolField{
				"query":  {kind: approvedFieldString, maxRunes: 255},
				"limit":  limits["limit"],
				"offset": offsets["offset"],
			},
		},
		"list_company_documents": {
			fields: map[string]approvedToolField{
				"query":           {kind: approvedFieldString, maxRunes: 255},
				"limit":           limits["limit"],
				"offset":          offsets["offset"],
				"counterparty_id": counterpartyID,
				"internal":        {kind: approvedFieldBool},
			},
		},
	}
	return specs
}

func approvedOfferedToolNames(tools []Tool) map[string]struct{} {
	names := make(map[string]struct{})
	for _, tool := range tools {
		if tool.Kind != ToolKindClient {
			continue
		}
		if _, ok := approvedBudgetMindTools[tool.Name]; ok {
			names[tool.Name] = struct{}{}
		}
	}
	return names
}

func validateApprovedToolArguments(turn *pii.Turn, name string, arguments string) error {
	_, err := validateApprovedToolArgumentsDetailed(turn, name, arguments)
	return err
}

func validateApprovedToolArgumentsDetailed(turn *pii.Turn, name string, arguments string) (int, error) {
	if !utf8.ValidString(arguments) {
		return -1, pii.ErrInvalidText
	}
	if len(arguments) > pii.MaxRequestBytes {
		return -1, pii.ErrRequestTooLarge
	}
	if strings.TrimSpace(arguments) == "" {
		return -1, pii.ErrUnsupportedJSON
	}
	value, err := decodeJSONValue(arguments)
	if err != nil {
		return -1, pii.ErrUnsupportedJSON
	}
	object, ok := value.(map[string]any)
	if !ok {
		return -1, pii.ErrUnsupportedJSON
	}
	return len(object), validateApprovedToolObject(turn, name, object)
}

func validateApprovedToolObject(turn *pii.Turn, name string, object map[string]any) error {
	spec, ok := approvedBudgetMindTools[name]
	if !ok {
		return pii.ErrUnsupportedJSON
	}
	for key, value := range object {
		field, known := spec.fields[key]
		if !known {
			return pii.ErrUnsupportedJSON
		}
		if err := validateApprovedField(turn, field, value); err != nil {
			return err
		}
	}
	if len(spec.selector) > 0 {
		present := 0
		for _, selector := range spec.selector {
			raw, exists := object[selector]
			if !exists {
				continue
			}
			present++
			text, isText := raw.(string)
			if !isText || strings.TrimSpace(text) == "" {
				return pii.ErrUnsupportedJSON
			}
		}
		if present != 1 {
			return pii.ErrUnsupportedJSON
		}
	}
	if name == "list_company_documents" {
		_, hasCounterparty := object["counterparty_id"]
		_, hasInternal := object["internal"]
		if hasCounterparty && hasInternal {
			return pii.ErrUnsupportedJSON
		}
	}
	return nil
}

func validateApprovedField(turn *pii.Turn, field approvedToolField, value any) error {
	switch field.kind {
	case approvedFieldString:
		text, ok := value.(string)
		if !ok || !utf8.ValidString(text) {
			return pii.ErrUnsupportedJSON
		}
		if utf8.RuneCountInString(text) > field.maxRunes {
			return pii.ErrUnsupportedJSON
		}
		for _, r := range text {
			if unicode.IsControl(r) {
				return pii.ErrUnsupportedJSON
			}
		}
		if turn != nil {
			if err := pii.ValidateKnownPlaceholders(text, turn.Dictionary()); err != nil {
				if err == pii.ErrPlaceholder {
					return displayPlaceholderError()
				}
				return err
			}
		}
		return nil
	case approvedFieldID:
		text, ok := value.(string)
		if !ok || !utf8.ValidString(text) || !field.pattern.MatchString(text) {
			return pii.ErrUnsupportedJSON
		}
		return nil
	case approvedFieldEnum:
		text, ok := value.(string)
		if !ok {
			return pii.ErrUnsupportedJSON
		}
		for _, allowed := range field.enum {
			if text == allowed {
				return nil
			}
		}
		return pii.ErrUnsupportedJSON
	case approvedFieldBool:
		if _, ok := value.(bool); !ok {
			return pii.ErrUnsupportedJSON
		}
		return nil
	case approvedFieldInteger:
		number, ok := value.(json.Number)
		if !ok || !approvedIntegerPattern.MatchString(number.String()) {
			return pii.ErrUnsupportedJSON
		}
		parsed, err := strconv.ParseInt(number.String(), 10, 64)
		if err != nil || parsed < field.minimum || parsed > field.maximum {
			return pii.ErrUnsupportedJSON
		}
		return nil
	default:
		return pii.ErrUnsupportedJSON
	}
}

func approvedShapeIsValid(name string, object map[string]any) bool {
	return validateApprovedToolObject(nil, name, object) == nil
}

func isApprovedPagingField(name string, key string) bool {
	spec, ok := approvedBudgetMindTools[name]
	if !ok {
		return false
	}
	field, known := spec.fields[key]
	return known && field.kind == approvedFieldInteger
}
