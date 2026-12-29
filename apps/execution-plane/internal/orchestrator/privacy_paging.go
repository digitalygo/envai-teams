package orchestrator

import (
	"context"
	"encoding/json"
	"regexp"
	"strconv"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
)

const listContractsPagingPattern = `^(?:(?:0|[1-9][0-9]{0,12})|\[AMOUNT_[1-9][0-9]{0,8}\])$`

var listContractsAmountToken = regexp.MustCompile(`\A\[AMOUNT_[1-9][0-9]{0,8}\]\z`)

func protectedPagingFields(name string) map[string]string {
	switch name {
	case "list_contracts":
		return map[string]string{"code": "string", "title": "string", "status": "string", "counterparty_id": "string", "contract_type_id": "string", "include_archived": "boolean"}
	case "list_company_documents":
		return map[string]string{"query": "string", "counterparty_id": "string", "internal": "boolean"}
	default:
		return nil
	}
}

// Only these closed read-only BudgetMind list argument shapes can contain
// historical top-level numeric paging controls. The counterparties tool uses
// the integer-only schema for live requests, which is deliberately unchanged.
func historicalPagingFields(name string) map[string]string {
	if name == "list_company_counterparties" {
		return map[string]string{"query": "string"}
	}
	return protectedPagingFields(name)
}

// A historical call is not a new invocation. Its bounded paging number may
// become a verified dictionary token as the chat dictionary grows between
// turns, but unknown fields, malformed values and other numeric arguments
// retain the generic fail-closed protection path.
func historicalPagingShape(turn *pii.Turn, name string, object map[string]any) bool {
	fields := historicalPagingFields(name)
	if fields == nil || turn == nil {
		return false
	}
	for key, value := range object {
		if key == "limit" || key == "offset" {
			switch typed := value.(type) {
			case json.Number:
				if !validPagingInteger(key, typed.String()) {
					return false
				}
			case string:
				if listContractsAmountToken.MatchString(typed) {
					if !validPagingInteger(key, turn.Dictionary()[typed]) {
						return false
					}
				} else if !validPagingInteger(key, typed) {
					return false
				}
			default:
				return false
			}
			continue
		}
		switch fields[key] {
		case "string":
			if _, ok := value.(string); !ok {
				return false
			}
		case "boolean":
			if _, ok := value.(bool); !ok {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func hasProtectedPagingSchema(tool Tool) bool {
	fields := protectedPagingFields(tool.Name)
	if fields == nil || tool.Kind != ToolKindClient || tool.Parameters["type"] != "object" || tool.Parameters["additionalProperties"] != false {
		return false
	}
	properties, ok := tool.Parameters["properties"].(map[string]any)
	if !ok || len(properties) != len(fields)+2 {
		return false
	}
	for name, expected := range fields {
		field, ok := properties[name].(map[string]any)
		if !ok || field["type"] != expected {
			return false
		}
	}
	for _, name := range []string{"limit", "offset"} {
		field, ok := properties[name].(map[string]any)
		if !ok {
			return false
		}
		branches, ok := field["anyOf"].([]any)
		if !ok || len(branches) != 2 {
			return false
		}
		numeric, ok := branches[0].(map[string]any)
		if !ok || len(numeric) != 1 || numeric["type"] != "integer" {
			return false
		}
		lexical, ok := branches[1].(map[string]any)
		if !ok || len(lexical) != 2 || lexical["type"] != "string" || lexical["pattern"] != listContractsPagingPattern {
			return false
		}
	}
	return true
}

func offeredProtectedPaging(name string, tools []Tool) bool {
	if protectedPagingFields(name) == nil {
		return false
	}
	found := false
	for _, tool := range tools {
		if tool.Name != name {
			continue
		}
		if found || !hasProtectedPagingSchema(tool) {
			return false
		}
		found = true
	}
	return found
}

func validPagingInteger(field, raw string) bool {
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || strconv.FormatInt(n, 10) != raw {
		return false
	}
	switch field {
	case "limit":
		return n >= 1 && n <= 50
	case "offset":
		return n >= 0 && n <= 999999
	}
	return false
}

func protectVerifiedPagingValue(ctx context.Context, turn *pii.Turn, field string, value any) (any, string, error) {
	raw := ""
	switch typed := value.(type) {
	case json.Number:
		raw = typed.String()
	case string:
		raw = typed
	default:
		return nil, "unsupported_json", pii.ErrUnsupportedJSON
	}
	if listContractsAmountToken.MatchString(raw) {
		if !validPagingInteger(field, turn.Dictionary()[raw]) {
			return nil, "unsupported_json", pii.ErrUnsupportedJSON
		}
		checked, detail, err := protectTextDetailed(ctx, turn, raw)
		if err != nil {
			return nil, detail, err
		}
		if checked != raw {
			return nil, "unsupported_json", pii.ErrUnsupportedJSON
		}
		return raw, "", nil
	}
	if !validPagingInteger(field, raw) {
		return nil, "unsupported_json", pii.ErrUnsupportedJSON
	}
	checked, detail, err := protectTextDetailed(ctx, turn, raw)
	if err != nil {
		return nil, detail, err
	}
	if checked == raw {
		return value, "", nil
	}
	if !listContractsAmountToken.MatchString(checked) || turn.Dictionary()[checked] != raw {
		return nil, "rejected_numeric_value", pii.ErrUnsupportedJSON
	}
	return checked, "", nil
}
