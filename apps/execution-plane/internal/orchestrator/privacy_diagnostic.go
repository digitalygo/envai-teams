package orchestrator

import (
	"context"
	"errors"
	"log"
	"regexp"
	"strings"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
)

type privacyRejection struct {
	hasToolCalls      bool
	field             string
	detail            string
	turnCorrelation   string
	durationMS        int64
	proposedToolCalls int
	rejectedCallIndex int
	rejectedKind      string
	numericKind       string
	numericShape      string
	digitBucket       string
	preorderPosition  int
	preorderDepth     int
	topLevelArgCount  int
	toolName          string
	toolCategory      string
}

func newPrivacyRejection(proposedToolCalls int) privacyRejection {
	return privacyRejection{
		hasToolCalls:      proposedToolCalls > 0,
		turnCorrelation:   "unavailable",
		proposedToolCalls: proposedToolCalls,
		rejectedCallIndex: -1,
		numericShape:      "none",
		digitBucket:       "none",
		preorderPosition:  -1,
		preorderDepth:     -1,
		topLevelArgCount:  -1,
		toolName:          "unavailable",
		toolCategory:      "unknown",
	}
}

func logAssistantProtectionFailure(err error, rejection privacyRejection) {
	detail := rejection.detail
	if detail == "" {
		detail = "unspecified"
	}
	field := rejection.field
	if field == "" {
		field = "unspecified"
	}
	correlation := rejection.turnCorrelation
	if correlation == "" {
		correlation = "unavailable"
	}
	if correlation != "unavailable" && !privacyTurnCorrelationPattern.MatchString(correlation) {
		correlation = "unavailable"
	}
	kind := rejection.rejectedKind
	if kind == "" {
		kind = privacyRejectedKind(detail, rejection.numericKind)
	}
	switch kind {
	case "numeric_long_digit_sequence", "numeric_rewritten", "data_uri", "base64_like_text", "key_collision", "empty_arguments", "json_decode_failed", "json_not_object", "unsupported_json", "text_rewritten", "unspecified":
	default:
		kind = "unspecified"
	}
	shape := rejection.numericShape
	if shape == "" {
		shape = "none"
	}
	switch shape {
	case "none", "integer", "decimal", "exponent", "neg_integer", "neg_decimal", "neg_exponent":
	default:
		shape = "none"
	}
	bucket := rejection.digitBucket
	if bucket == "" {
		bucket = "none"
	}
	switch bucket {
	case "none", "lt7", "7_9", "10_15", "16_31", "32_plus":
	default:
		bucket = "none"
	}
	toolName := rejection.toolName
	if toolName == "" {
		toolName = "unavailable"
	}
	if toolName != "unavailable" && !fixedPrivacyToolAllowlist[toolName] {
		toolName = "unavailable"
	}
	toolCategory := rejection.toolCategory
	switch toolCategory {
	case ToolKindServer, ToolKindClient, ToolKindKnowledge, ToolKindCode:
	default:
		toolCategory = "unknown"
	}
	durationMS := capPrivacyDiagnosticDurationMS(rejection.durationMS)
	log.Printf("pii_protection_failed stage=assistant_response reason=%s has_tool_calls=%t rejected_field=%s detail=%s outcome=failed duration_ms=%d turn_correlation=%s proposed_tool_calls=%d rejected_call_index=%d rejected_kind=%s numeric_shape=%s digit_bucket=%s preorder_position=%d preorder_depth=%d top_level_arg_count=%d tool_name=%s tool_category=%s", privacyProtectionFailureReason(err), rejection.hasToolCalls, field, detail, durationMS, correlation, capPrivacyDiagnosticCount(rejection.proposedToolCalls), capPrivacyDiagnosticIndex(rejection.rejectedCallIndex), kind, shape, bucket, capPrivacyDiagnosticIndex(rejection.preorderPosition), capPrivacyDiagnosticDepth(rejection.preorderDepth), capPrivacyDiagnosticIndex(rejection.topLevelArgCount), toolName, toolCategory)
}

func capPrivacyDiagnosticCount(count int) int {
	if count < 0 {
		return 0
	}
	if count > 9999 {
		return 9999
	}
	return count
}

const privacyDiagnosticMaxDurationMS = 3600000

func capPrivacyDiagnosticDurationMS(durationMS int64) int64 {
	if durationMS < 0 {
		return 0
	}
	if durationMS > privacyDiagnosticMaxDurationMS {
		return privacyDiagnosticMaxDurationMS
	}
	return durationMS
}

func privacyDiagnosticDurationMS(duration time.Duration) int64 {
	return capPrivacyDiagnosticDurationMS(duration.Milliseconds())
}

func capPrivacyDiagnosticIndex(index int) int {
	if index < 0 {
		return -1
	}
	if index > 9999 {
		return 9999
	}
	return index
}

func capPrivacyDiagnosticDepth(depth int) int {
	if depth < 0 {
		return -1
	}
	if depth > 99 {
		return 99
	}
	return depth
}

func privacyRejectedKind(detail string, numericKind string) string {
	switch numericKind {
	case "long_digit_sequence":
		return "numeric_long_digit_sequence"
	case "rewritten_numeric":
		return "numeric_rewritten"
	}
	switch detail {
	case "data_uri":
		return "data_uri"
	case "base64_like_text":
		return "base64_like_text"
	case "normalized_key_collision":
		return "key_collision"
	case "empty_arguments":
		return "empty_arguments"
	case "json_decode_or_validation_failed":
		return "json_decode_failed"
	case "json_not_object":
		return "json_not_object"
	case "unsupported_json":
		return "unsupported_json"
	case "schema_text_rewritten":
		return "text_rewritten"
	default:
		return "unspecified"
	}
}

var privacyTurnCorrelationPattern = regexp.MustCompile(`^cmpl_[0-7][0-9A-HJKMNP-TV-Z]{25}$`)

func privacyTurnCorrelation(ctx context.Context, fallback *pii.Turn) string {
	turn, ok := pii.TurnFromContext(ctx)
	if !ok || turn == nil {
		turn = fallback
	}
	if turn == nil {
		return "unavailable"
	}
	turnID := turn.Claim().TurnID
	if !privacyTurnCorrelationPattern.MatchString(turnID) {
		return "unavailable"
	}
	return turnID
}

func logAssistantProtectionSuccess(rejection privacyRejection) {
	correlation := rejection.turnCorrelation
	if correlation == "" {
		correlation = "unavailable"
	}
	if correlation != "unavailable" && !privacyTurnCorrelationPattern.MatchString(correlation) {
		correlation = "unavailable"
	}
	log.Printf("pii_protection_succeeded stage=assistant_response outcome=succeeded duration_ms=%d turn_correlation=%s has_tool_calls=%t proposed_tool_calls=%d", capPrivacyDiagnosticDurationMS(rejection.durationMS), correlation, rejection.hasToolCalls, capPrivacyDiagnosticCount(rejection.proposedToolCalls))
}

func logToolDispatchProtectionFailure(ctx context.Context, turn *pii.Turn, toolName string, err error, detail string, diagnostic *privacyArgumentsDiagnostic, duration time.Duration) {
	if _, approved := approvedBudgetMindTools[toolName]; !approved && !fixedPrivacyToolAllowlist[toolName] {
		toolName = "unavailable"
	}
	kind := privacyRejectedKind(detail, diagnostic.numericKind)
	log.Printf("pii_protection_failed stage=tool_dispatch rejected_field=tool_call_arguments reason=%s rejected_kind=%s preorder_position=%d preorder_depth=%d top_level_arg_count=%d outcome=failed duration_ms=%d turn_correlation=%s tool_name=%s", privacyProtectionFailureReason(err), kind, capPrivacyDiagnosticIndex(diagnostic.rejectedPosition), capPrivacyDiagnosticDepth(diagnostic.rejectedDepth), capPrivacyDiagnosticIndex(diagnostic.topLevelArgCount), privacyDiagnosticDurationMS(duration), privacyTurnCorrelation(ctx, turn), toolName)
}

// Log only fixed diagnostic categories and vetted tool names. Never log the
// protected argument, resolved local data, the correlation token, or an error string.
func logBoundToolPrivacyFailure(ctx context.Context, turn *pii.Turn, toolName, boundary string, err error, duration time.Duration) {
	if _, approved := approvedBudgetMindTools[toolName]; !approved && !fixedPrivacyToolAllowlist[toolName] {
		toolName = "unavailable"
	}
	switch boundary {
	case "client_binding", "client_local_resolution", "delegate_description", "delegate_prompt", "delegate_type":
	default:
		boundary = "unknown"
	}
	log.Printf("pii_protection_failed stage=bound_tool_dispatch boundary=%s reason=%s outcome=failed duration_ms=%d turn_correlation=%s tool_name=%s", boundary, privacyProtectionFailureReason(err), privacyDiagnosticDurationMS(duration), privacyTurnCorrelation(ctx, turn), toolName)
}

func logWikiToolPrivacyFailure(ctx context.Context, turn *pii.Turn, toolName, boundary string, err error, duration time.Duration) {
	if !fixedPrivacyToolAllowlist[toolName] || !strings.HasPrefix(toolName, "wiki_") {
		toolName = "unavailable"
	}
	switch boundary {
	case "service", "decode", "projection", "encode":
	default:
		boundary = "unknown"
	}
	log.Printf("pii_protection_failed stage=wiki_tool boundary=%s reason=%s outcome=failed duration_ms=%d turn_correlation=%s tool_name=%s", boundary, privacyProtectionFailureReason(err), privacyDiagnosticDurationMS(duration), privacyTurnCorrelation(ctx, turn), toolName)
}

func protectParentToolHistoryMessage(ctx context.Context, turn *pii.Turn, message Message) (Message, error) {
	startedAt := time.Now()
	protected, rejection, err := protectMessageDetailed(ctx, turn, message, nil, false)
	if err != nil {
		record := "assistant_tool_call"
		if message.Role == "tool" {
			record = "tool_result"
		}
		field := "unspecified"
		switch rejection.field {
		case "content", "tool_call_id", "tool_call_name", "tool_call_arguments":
			field = rejection.field
		}
		log.Printf("pii_protection_failed stage=parent_tool_history record=%s rejected_field=%s reason=%s outcome=failed duration_ms=%d turn_correlation=%s", record, field, privacyProtectionFailureReason(err), privacyDiagnosticDurationMS(time.Since(startedAt)), privacyTurnCorrelation(ctx, turn))
	}
	if err == nil {
		protected.protectedHistory = true
	}
	return protected, err
}

func logPrivacyRequestMessageFailure(ctx context.Context, turn *pii.Turn, role string, rejection privacyRejection) {
	switch role {
	case "system", "user", "assistant", "tool":
	default:
		role = "unknown"
	}
	field := "unspecified"
	switch rejection.field {
	case "content", "tool_call_id", "tool_call_name", "tool_call_arguments":
		field = rejection.field
	}
	toolName := "unavailable"
	if fixedPrivacyToolAllowlist[rejection.toolName] {
		toolName = rejection.toolName
	}
	kind := privacyRejectedKind(rejection.detail, rejection.numericKind)
	log.Printf("pii_request_message_rejected role=%s rejected_field=%s rejected_kind=%s tool_name=%s turn_correlation=%s", role, field, kind, toolName, privacyTurnCorrelation(ctx, turn))
}

func logPrivacyProtectionRequestSuccess(ctx context.Context, turn *pii.Turn, duration time.Duration) {
	log.Printf("pii_protection_succeeded stage=request outcome=succeeded duration_ms=%d turn_correlation=%s", privacyDiagnosticDurationMS(duration), privacyTurnCorrelation(ctx, turn))
}

func logPrivacyProtectionRequestFailure(ctx context.Context, turn *pii.Turn, err error, duration time.Duration) {
	log.Printf("pii_protection_failed stage=request reason=%s outcome=failed duration_ms=%d turn_correlation=%s", privacyProtectionFailureReason(err), privacyDiagnosticDurationMS(duration), privacyTurnCorrelation(ctx, turn))
}

func logPrivacyProviderExecutionSuccess(ctx context.Context, turn *pii.Turn, duration time.Duration) {
	log.Printf("pii_provider_execution_succeeded stage=provider_execution outcome=succeeded duration_ms=%d turn_correlation=%s http_status=0", privacyDiagnosticDurationMS(duration), privacyTurnCorrelation(ctx, turn))
}

func logPrivacyProviderExecutionFailure(ctx context.Context, turn *pii.Turn, err error, duration time.Duration) {
	outcome := "failed"
	switch {
	case errors.Is(err, context.Canceled) || errors.Is(ctx.Err(), context.Canceled):
		outcome = "cancelled"
	case errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded):
		outcome = "timeout"
	}
	durationMS := privacyDiagnosticDurationMS(duration)
	log.Printf("pii_provider_execution_failed stage=provider_execution outcome=%s duration_ms=%d turn_correlation=%s http_status=%d", outcome, durationMS, privacyTurnCorrelation(ctx, turn), privacyProviderHTTPStatus(err))
}

func privacyProviderHTTPStatus(err error) int {
	var providerErr *ProviderError
	if errors.As(err, &providerErr) && providerErr.StatusCode >= 100 && providerErr.StatusCode <= 599 {
		return providerErr.StatusCode
	}
	var httpErr *pii.HTTPError
	if errors.As(err, &httpErr) && httpErr.Status >= 100 && httpErr.Status <= 599 {
		return httpErr.Status
	}
	return 0
}

var fixedPrivacyToolAllowlist = map[string]bool{
	"calculator":                      true,
	"convert_units":                   true,
	"cron":                            true,
	"delegate_task":                   true,
	"delete_artifact":                 true,
	"delete_file":                     true,
	"exa_contents":                    true,
	"exa_search":                      true,
	"execute":                         true,
	"generate_image":                  true,
	"list":                            true,
	"read":                            true,
	"register_artifact":               true,
	"set_chat_title":                  true,
	"skill_list":                      true,
	"skill_read":                      true,
	"skill_write":                     true,
	"stat":                            true,
	"wiki_confirm_inbox_file":         true,
	"wiki_confirm_outbox_file":        true,
	"wiki_create_artifact":            true,
	"wiki_create_category_with_raw":   true,
	"wiki_delete_artifact":            true,
	"wiki_get_category_index":         true,
	"wiki_list_categories":            true,
	"wiki_mutation_status":            true,
	"wiki_query_category_index":       true,
	"wiki_read_artifact":              true,
	"wiki_read_source":                true,
	"wiki_remove_artifact_reference":  true,
	"wiki_request_artifact_reference": true,
	"wiki_search_artifacts":           true,
	"wiki_update_artifact":            true,
	"wiki_upsert_raw_reference":       true,
	"write":                           true,
}

func classifyPrivacyToolCall(name string, offeredTools []Tool) (string, string) {
	for _, tool := range offeredTools {
		if tool.Name != name {
			continue
		}
		category := vettedPrivacyToolCategory(tool.Kind)
		if category == "unknown" {
			return "unavailable", "unknown"
		}
		if fixedPrivacyToolAllowlist[name] {
			return name, category
		}
		return "unavailable", category
	}
	return "unavailable", "unknown"
}

func vettedPrivacyToolCategory(kind string) string {
	switch kind {
	case ToolKindServer, ToolKindClient, ToolKindKnowledge, ToolKindCode:
		return kind
	default:
		return "unknown"
	}
}

func privacyProtectionFailureReason(err error) string {
	switch {
	case errors.Is(err, pii.ErrPlaceholder):
		return "placeholder_conflict"
	case errors.Is(err, pii.ErrObserver):
		return "dictionary_observer"
	case errors.Is(err, pii.ErrClaim), errors.Is(err, pii.ErrInvalidClaim):
		return "dictionary_claim"
	case errors.Is(err, pii.ErrRevision), errors.Is(err, pii.ErrDictionaryConflict), errors.Is(err, pii.ErrForkConflict):
		return "dictionary_revision"
	case errors.Is(err, pii.ErrCorrupt), errors.Is(err, pii.ErrInvalidDictionary), errors.Is(err, pii.ErrInvalidKey), errors.Is(err, pii.ErrDictionaryLimit):
		return "dictionary_corrupt"
	case errors.Is(err, context.DeadlineExceeded):
		return "analyzer_timeout"
	case errors.Is(err, pii.ErrBusy):
		return "analyzer_busy"
	case errors.Is(err, pii.ErrUnavailable), errors.Is(err, pii.ErrTransport), errors.Is(err, pii.ErrStatus), errors.Is(err, pii.ErrUnauthorized), errors.Is(err, pii.ErrPinnedTransportRequired):
		return "analyzer_unavailable"
	case errors.Is(err, pii.ErrInvalidResponse), errors.Is(err, pii.ErrResponseTooLarge):
		return "invalid_response"
	case errors.Is(err, pii.ErrUnsupportedJSON):
		return "unsupported_json"
	case errors.Is(err, pii.ErrInvalidText):
		return "invalid_text"
	case errors.Is(err, pii.ErrRequestTooLarge):
		return "analyzer_request_too_large"
	default:
		return "unknown"
	}
}

type privacyArgumentsDiagnostic struct {
	topLevelArgCount int
	nextPosition     int
	rejectedPosition int
	rejectedDepth    int
	rejectedSet      bool
	numericKind      string
	numericShape     string
	digitBucket      string
}

func newPrivacyArgumentsDiagnostic() *privacyArgumentsDiagnostic {
	return &privacyArgumentsDiagnostic{topLevelArgCount: -1, rejectedPosition: -1, rejectedDepth: -1, numericShape: "none", digitBucket: "none"}
}

func markPrivacyRejection(diagnostic *privacyArgumentsDiagnostic, position int, depth int) {
	if diagnostic == nil || diagnostic.rejectedSet || position < 0 {
		return
	}
	diagnostic.rejectedSet = true
	diagnostic.rejectedPosition = capPrivacyDiagnosticCount(position)
	diagnostic.rejectedDepth = depth
	if diagnostic.rejectedDepth > 99 {
		diagnostic.rejectedDepth = 99
	}
	if diagnostic.rejectedDepth < 0 {
		diagnostic.rejectedDepth = 0
	}
}

type privacyNumericDiagnostic struct {
	kind   string
	shape  string
	bucket string
}

func privacyNextPosition(diagnostic *privacyArgumentsDiagnostic) int {
	if diagnostic == nil {
		return -1
	}
	position := diagnostic.nextPosition
	diagnostic.nextPosition++
	return position
}

func markPrivacyNumericDiagnostic(diagnostic *privacyArgumentsDiagnostic, numeric privacyNumericDiagnostic) {
	if diagnostic == nil || numeric.kind == "" {
		return
	}
	diagnostic.numericKind = numeric.kind
	diagnostic.numericShape = numeric.shape
	diagnostic.digitBucket = numeric.bucket
}

func privacyNumericShape(number string) string {
	shape := "integer"
	switch {
	case strings.ContainsAny(number, "eE"):
		shape = "exponent"
	case strings.Contains(number, "."):
		shape = "decimal"
	}
	if strings.HasPrefix(number, "-") {
		return "neg_" + shape
	}
	return shape
}

func privacyDigitBucket(number string) string {
	digits := 0
	for _, r := range number {
		if r >= '0' && r <= '9' {
			digits++
		}
	}
	switch {
	case digits < 7:
		return "lt7"
	case digits <= 9:
		return "7_9"
	case digits <= 15:
		return "10_15"
	case digits <= 31:
		return "16_31"
	default:
		return "32_plus"
	}
}
