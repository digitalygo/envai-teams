package orchestrator

import (
	"regexp"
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
