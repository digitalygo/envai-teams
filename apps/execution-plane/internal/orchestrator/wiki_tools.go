package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"math"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/wiki"
)

const wikiTextProjectionNotice = "Model-facing wiki text replaces inline image payloads with an omission marker; visual contents were not analyzed. Any returned checksum remains bound to the canonical stored content, not this projected text."

func WikiTools(role string) []Tool {
	definitions := []struct {
		Name, Description string
		Required          []string
		Properties        map[string]any
	}{
		{"wiki_list_categories", "List current database catalog categories; no AI call.", nil, nil},
		{"wiki_get_category_index", "Get exact deterministic catalog entries. Use type raw or artifact; omit type to include both. Use all:true or inclusive 1-based from/to, never both. Supply catalog_revision when continuing; restart on revision change. No AI call.", []string{"category_id"}, map[string]any{"category_id": stringSchema(), "type": map[string]any{"type": "string", "enum": []string{"raw", "artifact"}}, "from": map[string]any{"type": "integer", "minimum": 1}, "to": map[string]any{"type": "integer", "minimum": 1}, "all": map[string]any{"type": "boolean"}, "catalog_revision": map[string]any{"type": "integer"}}},
		{"wiki_query_category_index", "Use Decisions to score relevance. Results are probabilistic and may be incomplete; GET remains available to inspect excluded entries.", []string{"category_id", "query"}, map[string]any{"category_id": stringSchema(), "query": stringSchema(), "type": map[string]any{"type": "string", "enum": []string{"raw", "artifact"}}, "catalog_revision": map[string]any{"type": "integer"}}},
		{"wiki_read_source", "Read complete immutable RAW after checking current lifecycle and ownership. Withdrawn sources cannot be reread by retrieval.", nil, map[string]any{"file_id": stringSchema(), "path": stringSchema()}},
		{"wiki_create_category_with_raw", "Create category and first RAW reference atomically; inbox only. entry_description must be the assignment summary_description verbatim.", []string{"file_id", "name", "description", "entry_description"}, stringsSchema("file_id", "name", "description", "entry_description")},
		{"wiki_upsert_raw_reference", "Add or update the assigned source's catalog reference; inbox only.", []string{"file_id", "category_id", "description"}, stringsSchema("file_id", "category_id", "description")},
		{"wiki_confirm_inbox_file", "Synchronously confirm original assigned path after catalog reference; processed only after durable FFS and DB confirmation.", []string{"path"}, stringsSchema("path")},
		{"wiki_confirm_outbox_file", "Confirm cleanup and delete the assigned source by file_id; success only after FFS and original S3 deletion verified.", []string{"file_id"}, stringsSchema("file_id")},
		{"wiki_search_artifacts", "Search all artifact content and paths for a literal substring. Empty query inventories all. Follow next_cursor until is_complete; restart on revision_conflict.", nil, stringsSchema("query", "cursor")},
		{"wiki_read_artifact", "Read current exact artifact Markdown and revision. Cite sources and distinguish inferences from documented facts.", []string{"artifact_id"}, stringsSchema("artifact_id")},
		{"wiki_create_artifact", "Optionally create an artifact under artifacts/ with create-if-absent. Supply unique mutation_id, then request catalog references separately.", []string{"mutation_id", "path", "content"}, stringsSchema("mutation_id", "path", "content")},
		{"wiki_update_artifact", "CAS update current artifact. On conflict reread and reevaluate; changed content needs new mutation_id. No blind merge or stale retry.", []string{"mutation_id", "artifact_id", "expected_revision", "content"}, revisionSchema("mutation_id", "artifact_id", "content")},
		{"wiki_delete_artifact", "Delete artifact and references synchronously with identity/revision CAS; outbox only.", []string{"mutation_id", "artifact_id", "expected_revision"}, revisionSchema("mutation_id", "artifact_id")},
		{"wiki_request_artifact_reference", "Request association to an existing category. Retrieval receives queued, not applied. Query mutation status for durable outcome.", []string{"mutation_id", "artifact_id", "category_id", "expected_revision", "description"}, revisionSchema("mutation_id", "artifact_id", "category_id", "description")},
		{"wiki_remove_artifact_reference", "Synchronously remove artifact reference; outbox only.", []string{"artifact_id", "category_id"}, stringsSchema("artifact_id", "category_id")},
		{"wiki_mutation_status", "Retrieve durable mutation status; reconcile uncertain outcomes before proposing another write.", []string{"mutation_id"}, stringsSchema("mutation_id")},
	}
	out := []Tool{}
	for _, definition := range definitions {
		if !wiki.Allowed(role, definition.Name) {
			continue
		}
		properties := definition.Properties
		if properties == nil {
			properties = map[string]any{}
		}
		parameters := map[string]any{"type": "object", "additionalProperties": false, "properties": properties}
		if len(definition.Required) > 0 {
			parameters["required"] = definition.Required
		}
		out = append(out, Tool{Name: definition.Name, Kind: ToolKindKnowledge, Description: definition.Description + " " + wikiTextProjectionNotice, Parameters: parameters})
	}
	return out
}
func hasWikiPIIAssignment(agent AgentDefinition, name string) bool {
	for _, tool := range agent.ToolsEnabled {
		if tool.Name == name {
			return true
		}
	}
	return false
}
func protectedWikiReads(agent AgentDefinition) bool {
	return hasWikiPIIAssignment(agent, "wiki_read_source_pii") || hasWikiPIIAssignment(agent, "wiki_read_artifact_pii")
}
func WikiToolsForAgent(role string, agent AgentDefinition) []Tool {
	var out []Tool
	protected := protectedWikiReads(agent)
	for _, tool := range WikiTools(role) {
		switch tool.Name {
		case "wiki_read_source", "wiki_read_artifact":
			if hasWikiPIIAssignment(agent, tool.Name+"_pii") {
				if !assignedNativeTool(agent, tool.Name+"_pii") {
					continue
				}
				tool.Name += "_pii"
				tool.Description += " File content is protected by PII before model use; requires an anonymized turn."
				tool.PII = wikiReadPIIPolicy(tool.Name)
			}
		}
		// Protected readers opt into each other managed tool explicitly, because
		// categories, index descriptions and search results can contain document prose.
		if protected && !hasWikiPIIAssignment(agent, tool.Name) {
			continue
		}
		out = append(out, tool)
	}
	return out
}
func blockedProtectedWikiPath(agent AgentDefinition, call ToolCall) bool {
	if call.Name != "read" || !protectedWikiReads(agent) {
		return false
	}
	args, err := ParseToolArguments(call.Arguments)
	if err != nil {
		return false
	}
	value, ok := args["path"].(string)
	if !ok {
		return false
	}
	canonical := path.Clean(value)
	return canonical == "/wiki/raw" || strings.HasPrefix(canonical, "/wiki/raw/") || canonical == "/wiki/artifacts" || strings.HasPrefix(canonical, "/wiki/artifacts/")
}
func wikiReadPIIPolicy(name string) clienttools.PIIPolicy {
	switch name {
	case "wiki_read_source_pii":
		return clienttools.PIIPolicy{Output: clienttools.PIIFields{"/content": clienttools.PIIRequired}}
	case "wiki_read_artifact_pii":
		return clienttools.PIIPolicy{Output: clienttools.PIIFields{"/document/content": clienttools.PIIRequired}}
	default:
		return clienttools.PIIPolicy{}
	}
}
func canonicalWikiTool(name string) string {
	switch name {
	case "wiki_read_source_pii":
		return "wiki_read_source"
	case "wiki_read_artifact_pii":
		return "wiki_read_artifact"
	default:
		return name
	}
}
func stringSchema() map[string]any { return map[string]any{"type": "string"} }
func stringsSchema(names ...string) map[string]any {
	properties := map[string]any{}
	for _, name := range names {
		properties[name] = stringSchema()
	}
	return properties
}
func revisionSchema(names ...string) map[string]any {
	properties := stringsSchema(names...)
	properties["expected_revision"] = map[string]any{"type": "integer", "minimum": 1}
	return properties
}

func (rt *Runtime) SetWiki(service *wiki.Service) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.wiki = service
}
func (rt *Runtime) wikiService() *wiki.Service { rt.mu.Lock(); defer rt.mu.Unlock(); return rt.wiki }
func (st *turnState) wikiActor() wiki.Actor {
	actor := wiki.Actor{ProjectID: st.req.ProjectID, APIKeyID: st.req.APIKeyID, WorkspaceID: st.req.WorkspaceID, ChatID: st.req.ChatID, TurnID: st.turnID}
	if st.req.Claim != nil {
		actor.ClaimToken = st.req.Claim.Token
		actor.Fence = st.req.Claim.Fence
	}
	return actor
}
func isNativeListing(name string) bool {
	switch name {
	case "list", "wiki_list_categories", "wiki_get_category_index":
		return true
	}
	return false
}

func isReadOnlyWikiTool(name string) bool {
	switch name {
	case "wiki_list_categories", "wiki_get_category_index", "wiki_query_category_index", "wiki_search_artifacts", "wiki_read_source", "wiki_read_artifact", "wiki_read_source_pii", "wiki_read_artifact_pii":
		return true
	default:
		return false
	}
}

func isOfferedReadOnlyWikiTool(name string, tools []Tool) bool {
	if !isReadOnlyWikiTool(name) {
		return false
	}
	for _, tool := range tools {
		if tool.Name == name && tool.Kind == ToolKindKnowledge {
			return true
		}
	}
	return false
}

func hasWikiCatalogControlFields(tool string) bool {
	return tool == "wiki_get_category_index" || tool == "wiki_query_category_index"
}

func isWikiCatalogTypeField(tool, field string) bool {
	return hasWikiCatalogControlFields(tool) && field == "type"
}

func validWikiCatalogType(value any) bool {
	text, ok := value.(string)
	return ok && (text == "raw" || text == "artifact")
}

func wikiCatalogControlMinimum(tool, field string) (int64, bool) {
	switch field {
	case "catalog_revision":
		return 0, hasWikiCatalogControlFields(tool)
	case "from", "to":
		return 1, tool == "wiki_get_category_index"
	default:
		return 0, false
	}
}

func isWikiRead(name string) bool {
	return canonicalWikiTool(name) == "wiki_read_source" || canonicalWikiTool(name) == "wiki_read_artifact"
}

func protectWikiReadResult(ctx context.Context, turn *pii.Turn, value any) (any, error) {
	row, ok := value.(map[string]any)
	if !ok {
		return nil, pii.ErrUnsupportedJSON
	}
	out := make(map[string]any, len(row))
	for _, k := range sortedSchemaKeys(row) {
		v := row[k]
		switch k {
		case "path", "handle":
			out[k] = v
			continue
		case "revision", "offset", "next_offset", "total_bytes":
			if k == "next_offset" && v == nil {
				out[k] = nil
				continue
			}
			number, ok := v.(json.Number)
			value, err := number.Int64()
			if !ok || err != nil || value < 0 {
				return nil, pii.ErrUnsupportedJSON
			}
			out[k] = number
			continue
		}
		var err error
		if k == "document" {
			out[k], err = protectWikiReadResult(ctx, turn, v)
		} else {
			out[k], err = protectDataValue(ctx, turn, v)
		}
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

func protectWikiCatalogText(ctx context.Context, turn *pii.Turn, value any) (any, error) {
	catalog, ok := value.(map[string]any)
	if !ok {
		return nil, pii.ErrUnsupportedJSON
	}
	entries, ok := catalog["entries"].([]any)
	if !ok {
		return nil, pii.ErrUnsupportedJSON
	}
	for _, item := range entries {
		entry, ok := item.(map[string]any)
		if !ok {
			return nil, pii.ErrUnsupportedJSON
		}
		for _, field := range []string{"description", "original_name"} {
			raw, exists := entry[field]
			if !exists {
				continue
			}
			text, ok := raw.(string)
			if !ok {
				return nil, pii.ErrUnsupportedJSON
			}
			protected, err := protectText(ctx, turn, text)
			if err != nil {
				return nil, err
			}
			entry[field] = protected
		}
	}
	return catalog, nil
}

// Only QueryResult values produced by the local classifier reach this projection.
// Its structural numeric metadata is not documentary data or a model-supplied argument.
func protectWikiQueryResult(ctx context.Context, turn *pii.Turn, value any) (any, error) {
	row, ok := value.(map[string]any)
	if !ok || len(row) != 8 {
		return nil, pii.ErrUnsupportedJSON
	}
	out := make(map[string]any, len(row))
	for _, key := range sortedSchemaKeys(row) {
		v := row[key]
		switch key {
		case "catalog_revision", "total_candidates", "evaluated_count":
			number, ok := v.(json.Number)
			n, err := number.Int64()
			if !ok || err != nil || n < 0 || n > 1<<53-1 || strconv.FormatInt(n, 10) != number.String() {
				return nil, pii.ErrUnsupportedJSON
			}
			out[key] = number
		case "entries":
			entries, ok := v.([]any)
			if !ok {
				return nil, pii.ErrUnsupportedJSON
			}
			projected := make([]any, len(entries))
			for i, entry := range entries {
				fields, ok := entry.(map[string]any)
				if !ok || len(fields) != 6 {
					return nil, pii.ErrUnsupportedJSON
				}
				item := make(map[string]any, len(fields))
				for _, field := range sortedSchemaKeys(fields) {
					raw := fields[field]
					switch field {
					case "score":
						if !validWikiProbability(raw) {
							return nil, pii.ErrUnsupportedJSON
						}
						item[field] = raw
					case "type":
						if !validWikiCatalogType(raw) {
							return nil, pii.ErrUnsupportedJSON
						}
						item[field] = raw
					case "entry_id", "target_id", "canonical_path", "description":
						text, ok := raw.(string)
						if !ok {
							return nil, pii.ErrUnsupportedJSON
						}
						protected, err := protectText(ctx, turn, text)
						if err != nil {
							return nil, err
						}
						item[field] = protected
					default:
						return nil, pii.ErrUnsupportedJSON
					}
				}
				if _, exists := item["score"]; !exists {
					return nil, pii.ErrUnsupportedJSON
				}
				projected[i] = item
			}
			out[key] = projected
		case "policy":
			policy, ok := v.(map[string]any)
			if !ok || len(policy) != 4 {
				return nil, pii.ErrUnsupportedJSON
			}
			projected := make(map[string]any, len(policy))
			for _, name := range sortedSchemaKeys(policy) {
				raw := policy[name]
				switch name {
				case "threshold":
					if !validWikiProbability(raw) {
						return nil, pii.ErrUnsupportedJSON
					}
					projected[name] = raw
				case "maximum_results":
					if raw != nil {
						return nil, pii.ErrUnsupportedJSON
					}
					projected[name] = nil
				case "get_available":
					flag, ok := raw.(bool)
					if !ok {
						return nil, pii.ErrUnsupportedJSON
					}
					projected[name] = flag
				case "ranking":
					if raw != "score_desc_entry_id_asc" {
						return nil, pii.ErrUnsupportedJSON
					}
					projected[name] = raw
				default:
					return nil, pii.ErrUnsupportedJSON
				}
			}
			out[key] = projected
		case "score_type":
			if v != "probability_of_relevance" {
				return nil, pii.ErrUnsupportedJSON
			}
			out[key] = v
		case "is_complete":
			flag, ok := v.(bool)
			if !ok {
				return nil, pii.ErrUnsupportedJSON
			}
			out[key] = flag
		case "errors":
			items, ok := v.([]any)
			if !ok {
				return nil, pii.ErrUnsupportedJSON
			}
			protected := make([]any, len(items))
			for i, item := range items {
				text, ok := item.(string)
				if !ok {
					return nil, pii.ErrUnsupportedJSON
				}
				var err error
				protected[i], err = protectText(ctx, turn, text)
				if err != nil {
					return nil, err
				}
			}
			out[key] = protected
		default:
			return nil, pii.ErrUnsupportedJSON
		}
	}
	total, _ := out["total_candidates"].(json.Number).Int64()
	evaluated, _ := out["evaluated_count"].(json.Number).Int64()
	if evaluated > total || int64(len(out["entries"].([]any))) > evaluated {
		return nil, pii.ErrUnsupportedJSON
	}
	return out, nil
}

func validWikiProbability(value any) bool {
	number, ok := value.(json.Number)
	if !ok {
		return false
	}
	n, err := number.Float64()
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) || n < 0 || n > 1 {
		return false
	}
	canonical, err := json.Marshal(n)
	return err == nil && string(canonical) == number.String()
}

// Only results from the managed inventory service are eligible. Text fields
// (including checksum and cursor) still pass through the normal analyzer.
func protectWikiArtifactSearchResult(ctx context.Context, turn *pii.Turn, value any) (any, error) {
	row, ok := value.(map[string]any)
	if !ok || len(row) != 6 {
		return nil, pii.ErrUnsupportedJSON
	}
	out := make(map[string]any, len(row))
	for _, key := range sortedSchemaKeys(row) {
		raw := row[key]
		switch key {
		case "inventory_revision", "examined_count", "total_count":
			if !validWikiInventoryInteger(raw) {
				return nil, pii.ErrUnsupportedJSON
			}
			out[key] = raw
		case "is_complete":
			flag, ok := raw.(bool)
			if !ok {
				return nil, pii.ErrUnsupportedJSON
			}
			out[key] = flag
		case "next_cursor":
			if raw == nil {
				out[key] = nil
				continue
			}
			text, ok := raw.(string)
			if !ok {
				return nil, pii.ErrUnsupportedJSON
			}
			protected, err := protectText(ctx, turn, text)
			if err != nil {
				return nil, err
			}
			out[key] = protected
		case "entries":
			entries, ok := raw.([]any)
			if !ok {
				return nil, pii.ErrUnsupportedJSON
			}
			items := make([]any, len(entries))
			for i, rawEntry := range entries {
				entry, ok := rawEntry.(map[string]any)
				if !ok || len(entry) != 4 {
					return nil, pii.ErrUnsupportedJSON
				}
				item := make(map[string]any, len(entry))
				for _, field := range sortedSchemaKeys(entry) {
					value := entry[field]
					switch field {
					case "revision":
						if !validWikiInventoryInteger(value) {
							return nil, pii.ErrUnsupportedJSON
						}
						item[field] = value
					case "artifact_id", "path", "checksum":
						text, ok := value.(string)
						if !ok {
							return nil, pii.ErrUnsupportedJSON
						}
						protected, err := protectText(ctx, turn, text)
						if err != nil {
							return nil, err
						}
						item[field] = protected
					default:
						return nil, pii.ErrUnsupportedJSON
					}
				}
				items[i] = item
			}
			out[key] = items
		default:
			return nil, pii.ErrUnsupportedJSON
		}
	}
	return out, nil
}

func validWikiInventoryInteger(value any) bool {
	number, ok := value.(json.Number)
	if !ok {
		return false
	}
	n, err := number.Int64()
	return err == nil && n >= 0 && n <= 1<<53-1 && strconv.FormatInt(n, 10) == number.String()
}

func (rt *Runtime) executeWikiTool(ctx context.Context, st *turnState, call ToolCall) (string, bool) {
	policy := wikiReadPIIPolicy(call.Name)
	if len(policy.Output) > 0 && st.req.PrivacyTurn == nil {
		return StructuredToolError("pii_unavailable", "protected wiki read requires anonymization"), true
	}
	args, err := ParseToolArguments(call.Arguments)
	if err != nil {
		return StructuredToolError("invalid_args", ErrInvalidArgsMessage), true
	}
	service := rt.wikiService()
	if service == nil {
		return StructuredToolError("not_configured", "wiki is not configured"), true
	}
	startedAt := time.Now()
	result, err := service.Execute(ctx, st.wikiActor(), canonicalWikiTool(call.Name), args)
	if err != nil {
		if errors.Is(err, ErrPrivacyBoundary) {
			logWikiToolPrivacyFailure(ctx, st.req.PrivacyTurn, call.Name, "service", err, time.Since(startedAt))
			st.failPrivacy()
			return StructuredToolError("pii_protection_failed", "privacy protection failed"), true
		}
		return StructuredToolError(wiki.ErrorCode(err), err.Error()), true
	}
	encoded, err := marshalWikiModelResult(result)
	if err != nil {
		return StructuredToolError("invalid_result", "wiki result could not be encoded"), true
	}

	if len(policy.Output) != 0 {
		value, err := decodeJSONValue(encoded)
		obj, ok := value.(map[string]any)
		if !ok || err != nil {
			st.failPrivacy()
			return StructuredToolError("pii_protection_failed", "invalid protected wiki read result"), true
		}
		if call.Name == "wiki_read_artifact_pii" {
			obj, ok = obj["document"].(map[string]any)
			if !ok {
				st.failPrivacy()
				return StructuredToolError("pii_protection_failed", "invalid protected wiki read result"), true
			}
		}
		if _, ok := obj["content"].(string); !ok {
			st.failPrivacy()
			return StructuredToolError("pii_protection_failed", "invalid protected wiki read result"), true
		}
		call.piiBinding = &toolPIIBinding{policy: policy}
	}
	return projectServerToolOutput(ctx, st, call, encoded, false)
}
func reservedTool(name string) bool {
	if name == setChatTitleToolName || name == "delegate_task" || name == "skill_list" || name == "skill_write" || strings.HasPrefix(name, "wiki_") {
		return true
	}
	_, ok := toolKindRegistry[name]
	return ok
}
