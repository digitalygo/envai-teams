package orchestrator

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/wiki"
)

const (
	maxLocalOperationArgumentsBytes = 64 << 10
	maxLocalOperationResultBytes    = 256 << 10
	localOperationTimeout           = 10 * time.Minute
	LocalSourceClient               = "client"
	LocalSourceProject              = "project"
	maxLocalExpectedModelBytes      = 512
	maxLocalMemberBytes             = 128
)

var ErrLocalClientAssignment = errors.New("orchestrator: local operation targets a client subagent")

var ErrLocalExpectationMismatch = errors.New("orchestrator: local operation expectation mismatch")

var ErrLocalUnknownMember = errors.New("orchestrator: local operation unknown member")

type LocalOperation struct {
	Tool           string          `json:"tool"`
	Arguments      json.RawMessage `json:"arguments"`
	ExpectedSource string          `json:"expected_source,omitempty"`
	ExpectedModel  string          `json:"expected_model,omitempty"`
	Member         string          `json:"member,omitempty"`
}

type LocalOperationError struct {
	Message string
}

func (e *LocalOperationError) Error() string {
	return e.Message
}

func localOperationError(message string) error {
	return &LocalOperationError{Message: message}
}

var localOperationPermissions = map[string]string{
	"wiki_ls":                 "list",
	"wiki_read":               "read",
	"wiki_list_categories":    "list",
	"wiki_get_category_index": "list",
	"wiki_search_artifacts":   "read",
	"wiki_read_artifact":      "read",
	"list":                    "list",
	"calculator":              "calculator",
	"exa_search":              "websearch",
}

func ClientPlanModel(agent AgentDefinition) (string, bool, bool) {
	return planModelSignal(agent)
}

func ParseLocalOperation(tool string, raw json.RawMessage) (LocalOperation, error) {
	_, known := localOperationPermissions[tool]
	if tool != "delegate_task" && !known {
		return LocalOperation{}, localOperationError("unsupported local operation tool: " + tool)
	}
	if len(raw) == 0 {
		return LocalOperation{}, localOperationError("arguments are required")
	}
	if len(raw) > maxLocalOperationArgumentsBytes {
		return LocalOperation{}, localOperationError("arguments are too large")
	}
	args, err := decodeLocalOperationArguments(raw)
	if err != nil {
		return LocalOperation{}, err
	}
	if err := validateLocalOperationArguments(tool, args); err != nil {
		return LocalOperation{}, err
	}
	return LocalOperation{Tool: tool, Arguments: append(json.RawMessage(nil), raw...)}, nil
}

func NormalizeLocalOperation(op LocalOperation) (LocalOperation, error) {
	parsed, err := ParseLocalOperation(op.Tool, op.Arguments)
	if err != nil {
		return LocalOperation{}, err
	}
	parsed.ExpectedSource = op.ExpectedSource
	parsed.ExpectedModel = op.ExpectedModel
	parsed.Member = op.Member
	if err := validateLocalOperationHeader(parsed); err != nil {
		return LocalOperation{}, err
	}
	return parsed, nil
}

func validateLocalOperationHeader(op LocalOperation) error {
	if op.Member != "" {
		if err := requireExactToken(op.Member, "member", maxLocalMemberBytes); err != nil {
			return err
		}
	}
	if op.Tool == "delegate_task" {
		if op.ExpectedSource != LocalSourceClient && op.ExpectedSource != LocalSourceProject {
			return localOperationError("expected_source must be client or project")
		}
		if err := requireExactToken(op.ExpectedModel, "expected_model", maxLocalExpectedModelBytes); err != nil {
			return err
		}
		if op.Member != "" {
			args, err := parseDelegateArgs(string(op.Arguments))
			if err != nil {
				return localOperationError(ErrInvalidArgsMessage)
			}
			if op.Member != args.SubagentType {
				return localOperationError("member must match subagent_type")
			}
		}
		return nil
	}
	if op.ExpectedSource != "" || op.ExpectedModel != "" {
		return localOperationError("expected_source and expected_model are only valid for delegate_task")
	}
	return nil
}

func requireExactToken(value, field string, maxBytes int) error {
	if value == "" || strings.TrimSpace(value) != value {
		return localOperationError(field + " is required")
	}
	if len(value) > maxBytes {
		return localOperationError(field + " is too large")
	}
	return nil
}

func authoritativeDelegateSource(member Member) (string, string, bool) {
	model, present, malformed := planModelSignal(member.Agent)
	if malformed {
		return LocalSourceClient, "", true
	}
	if present {
		return LocalSourceClient, model, false
	}
	return LocalSourceProject, member.Agent.Model, false
}

func ValidateDelegateExpectation(op LocalOperation, team TeamDefinition) (Member, string, string, error) {
	if err := validateLocalOperationHeader(op); err != nil {
		return Member{}, "", "", err
	}
	args, err := parseDelegateArgs(string(op.Arguments))
	if err != nil {
		return Member{}, "", "", localOperationError(ErrInvalidArgsMessage)
	}
	member, ok := subagentByName(team, args.SubagentType)
	if !ok {
		return Member{}, "", "", fmt.Errorf("%w: %s", ErrLocalUnknownMember, args.SubagentType)
	}
	source, model, malformed := authoritativeDelegateSource(member)
	if malformed {
		return member, source, model, fmt.Errorf("%w: malformed %s", ErrClientInferenceUnavailable, PlanModelConfigKey)
	}
	if source == LocalSourceProject && model == "" {
		return member, source, model, fmt.Errorf("%w: %s has no exact configured model", ErrLocalExpectationMismatch, member.Agent.Name)
	}
	if op.ExpectedSource != source || op.ExpectedModel != model {
		return member, source, model, fmt.Errorf("%w: %s", ErrLocalExpectationMismatch, member.Agent.Name)
	}
	return member, source, model, nil
}

func ValidateLocalOperationAgainstTeam(op LocalOperation, team TeamDefinition) error {
	if _, err := ParseLocalOperation(op.Tool, op.Arguments); err != nil {
		return err
	}
	if err := validateLocalOperationHeader(op); err != nil {
		return err
	}
	if op.Tool == "delegate_task" {
		_, _, _, err := ValidateDelegateExpectation(op, team)
		return err
	}
	if op.Member == "" {
		return nil
	}
	member, ok := subagentByName(team, op.Member)
	if !ok {
		return fmt.Errorf("%w: %s", ErrLocalUnknownMember, op.Member)
	}
	if _, _, malformed := planModelSignal(member.Agent); malformed {
		return fmt.Errorf("%w: malformed %s", ErrClientInferenceUnavailable, PlanModelConfigKey)
	}
	return nil
}

func decodeLocalOperationArguments(raw json.RawMessage) (map[string]any, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	token, err := decoder.Token()
	if err != nil {
		return nil, localOperationError("arguments must be a JSON object")
	}
	if delim, ok := token.(json.Delim); !ok || delim != '{' {
		return nil, localOperationError("arguments must be a JSON object")
	}
	args := make(map[string]any)
	for decoder.More() {
		keyToken, err := decoder.Token()
		if err != nil {
			return nil, localOperationError("arguments must be a JSON object")
		}
		key, ok := keyToken.(string)
		if !ok {
			return nil, localOperationError("arguments must be a JSON object")
		}
		if _, duplicate := args[key]; duplicate {
			return nil, localOperationError("arguments contain a duplicate field: " + key)
		}
		var value any
		if err := decoder.Decode(&value); err != nil {
			return nil, localOperationError("arguments must be a JSON object")
		}
		args[key] = value
	}
	if _, err := decoder.Token(); err != nil {
		return nil, localOperationError("arguments must be a JSON object")
	}
	if decoder.More() {
		return nil, localOperationError("arguments must be a single JSON object")
	}
	return args, nil
}

func validateLocalOperationArguments(tool string, args map[string]any) error {
	switch tool {
	case "wiki_ls", "wiki_list_categories":
		return requireOnlyFields(args)
	case "wiki_read":
		if err := requireOnlyFields(args, "page"); err != nil {
			return err
		}
		return requireStringArg(args, "page", true, 1024)
	case "wiki_get_category_index":
		if err := requireOnlyFields(args, "category_id", "type", "from", "to", "all", "catalog_revision"); err != nil {
			return err
		}
		if err := requireStringArg(args, "category_id", true, 256); err != nil {
			return err
		}
		if value, present := args["type"]; present {
			text, ok := value.(string)
			if !ok || (text != "raw" && text != "artifact") {
				return localOperationError("type must be raw or artifact")
			}
		}
		from, err := optionalIntArg(args, "from", 1)
		if err != nil {
			return err
		}
		to, err := optionalIntArg(args, "to", 1)
		if err != nil {
			return err
		}
		if from > 0 && to > 0 && from > to {
			return localOperationError("from must not exceed to")
		}
		if _, err := optionalIntArg(args, "catalog_revision", 0); err != nil {
			return err
		}
		if value, present := args["all"]; present {
			if _, ok := value.(bool); !ok {
				return localOperationError("all must be a boolean")
			}
		}
		return nil
	case "wiki_search_artifacts":
		if err := requireOnlyFields(args, "query", "cursor"); err != nil {
			return err
		}
		if err := requireStringArg(args, "query", false, 1024); err != nil {
			return err
		}
		return requireStringArg(args, "cursor", false, 2048)
	case "wiki_read_artifact":
		if err := requireOnlyFields(args, "artifact_id"); err != nil {
			return err
		}
		return requireStringArg(args, "artifact_id", true, 256)
	case "list":
		if err := requireOnlyFields(args, "path"); err != nil {
			return err
		}
		if err := requireStringArg(args, "path", true, 1024); err != nil {
			return err
		}
		cleaned := cleanWikiListPath(args["path"].(string))
		if cleaned != "/wiki" && !strings.HasPrefix(cleaned, "/wiki/") {
			return localOperationError("path must be /wiki or a directory under /wiki")
		}
		return nil
	case "calculator":
		if err := requireOnlyFields(args, "expression"); err != nil {
			return err
		}
		return requireStringArg(args, "expression", true, 512)
	case "exa_search":
		if err := requireOnlyFields(args, "query"); err != nil {
			return err
		}
		return requireStringArg(args, "query", true, 1024)
	case "delegate_task":
		return validateDelegateLocalOperationArguments(args)
	default:
		return localOperationError("unsupported local operation tool: " + tool)
	}
}

func cleanWikiListPath(value string) string {
	parts := strings.Split(value, "/")
	cleaned := make([]string, 0, len(parts))
	for _, part := range parts {
		switch part {
		case "", ".":
		case "..":
			if len(cleaned) > 0 {
				cleaned = cleaned[:len(cleaned)-1]
			}
		default:
			cleaned = append(cleaned, part)
		}
	}
	return "/" + strings.Join(cleaned, "/")
}

func validateDelegateLocalOperationArguments(args map[string]any) error {
	if err := requireOnlyFields(args, "description", "prompt", "subagent_type", "background", "task_id", "scheduling"); err != nil {
		return err
	}
	if err := requireStringArg(args, "description", false, 512); err != nil {
		return err
	}
	if err := requireStringArg(args, "prompt", true, 60000); err != nil {
		return err
	}
	if err := requireStringArg(args, "subagent_type", true, 128); err != nil {
		return err
	}
	if value, present := args["background"]; present {
		background, ok := value.(bool)
		if !ok {
			return localOperationError("background must be a boolean")
		}
		if background {
			return localOperationError("background delegation is not supported for local operations")
		}
	}
	if value, present := args["task_id"]; present {
		text, ok := value.(string)
		if !ok || text != "" {
			return localOperationError("task_id is not supported for local operations")
		}
	}
	if value, present := args["scheduling"]; present {
		text, ok := value.(string)
		if !ok || text != "" {
			return localOperationError("scheduling is not supported for local operations")
		}
	}
	return nil
}

func requireOnlyFields(args map[string]any, allowed ...string) error {
	set := make(map[string]bool, len(allowed))
	for _, name := range allowed {
		set[name] = true
	}
	for name := range args {
		if !set[name] {
			return localOperationError("unsupported argument field: " + name)
		}
	}
	return nil
}

func requireStringArg(args map[string]any, name string, required bool, maxBytes int) error {
	value, present := args[name]
	if !present {
		if required {
			return localOperationError(name + " is required")
		}
		return nil
	}
	text, ok := value.(string)
	if !ok {
		return localOperationError(name + " must be a string")
	}
	if required && strings.TrimSpace(text) == "" {
		return localOperationError(name + " is required")
	}
	if len(text) > maxBytes {
		return localOperationError(name + " is too large")
	}
	return nil
}

func optionalIntArg(args map[string]any, name string, minimum int64) (int64, error) {
	value, present := args[name]
	if !present {
		return 0, nil
	}
	number, ok := value.(json.Number)
	if !ok {
		return 0, localOperationError(name + " must be an integer")
	}
	parsed, err := number.Int64()
	if err != nil || parsed < minimum {
		return 0, localOperationError(fmt.Sprintf("%s must be an integer >= %d", name, minimum))
	}
	return parsed, nil
}

func LocalOperationBillable(op LocalOperation, team TeamDefinition) (bool, error) {
	if err := ValidateLocalOperationAgainstTeam(op, team); err != nil {
		return false, err
	}
	switch op.Tool {
	case "delegate_task":
		_, source, _, err := ValidateDelegateExpectation(op, team)
		if err != nil {
			return false, err
		}
		if source == LocalSourceClient {
			return false, ErrLocalClientAssignment
		}
		return true, nil
	case "exa_search":
		return true, nil
	default:
		return false, nil
	}
}

func subagentByName(team TeamDefinition, name string) (Member, bool) {
	for _, member := range team.Subagents() {
		if member.Agent.Name == name {
			return member, true
		}
	}
	return Member{}, false
}

func (rt *Runtime) executeLocalOperationTurn(st *turnState, team TeamDefinition) (Completion, error) {
	if st.req.ClientInference != nil {
		return rt.finish(st, &codedError{code: "client_inference_unavailable", err: ErrClientInferenceUnavailable})
	}
	op, err := NormalizeLocalOperation(*st.req.LocalOperation)
	if err != nil {
		return rt.finish(st, &codedError{code: "invalid_local_operation", err: err})
	}
	if op.Tool == "delegate_task" {
		if _, _, _, err := ValidateDelegateExpectation(op, team); err != nil {
			return rt.finish(st, localDelegateExpectationError(err))
		}
	} else if err := ValidateLocalOperationAgainstTeam(op, team); err != nil {
		return rt.finish(st, localDelegateExpectationError(err))
	}
	st.perms = rootPermissions(team.Orchestrator)
	st.history = cloneMessages(st.req.Messages)
	st.req.Messages = nil
	if err := st.reauthorizeAdmission(); err != nil {
		return rt.finish(st, &codedError{code: "authorization_revoked", err: err})
	}
	if err := rt.loadTurnClientTools(st); err != nil {
		return rt.finish(st, &codedError{code: "client_tools_resolution_failed", err: err})
	}
	ctx, cancel := context.WithTimeout(st.ctx, localOperationTimeout)
	defer cancel()
	st.ctx = ctx

	rootRef := orchestratorRef(team, st.parentInstanceID)
	admitted, err := st.lifecycle.startRoot(*rootRef, map[string]any{
		"name":      team.Orchestrator.Name,
		"role":      "orchestrator",
		"model":     team.Orchestrator.Model,
		"parent_id": nil,
	})
	if err != nil {
		return rt.finish(st, err)
	}
	if !admitted {
		return rt.finish(st, errTurnCancelled)
	}

	finalText, fatal, err := rt.executeLocalOperation(st, rootRef, op)
	if err != nil {
		return rt.finish(st, err)
	}
	if ctx.Err() != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return rt.finish(st, &codedError{code: "local_operation_timeout", err: ctx.Err()})
	}
	if fatal {
		return rt.finish(st, errToolLoop)
	}
	finalText = boundLocalOperationResult(finalText)
	st.finalText = finalText
	if finalText != "" {
		if err := st.emit(EventAgentTextDone, rootRef, map[string]any{"text": finalText}); err != nil {
			return rt.finish(st, err)
		}
	}
	return rt.finish(st, nil)
}

func localDelegateExpectationError(err error) error {
	switch {
	case errors.Is(err, ErrLocalExpectationMismatch):
		return &codedError{code: "local_operation_conflict", err: err}
	case errors.Is(err, ErrClientInferenceUnavailable):
		return &codedError{code: "client_inference_unavailable", err: err}
	default:
		return &codedError{code: "invalid_local_operation", err: err}
	}
}

func (rt *Runtime) executeLocalOperation(st *turnState, rootRef *AgentRef, op LocalOperation) (string, bool, error) {
	if op.Tool == "delegate_task" {
		return rt.executeLocalDelegateOperation(st, op)
	}
	return rt.executeLocalDirectOperation(st, rootRef, op)
}

func (rt *Runtime) executeLocalDelegateOperation(st *turnState, op LocalOperation) (string, bool, error) {
	args, err := parseDelegateArgs(string(op.Arguments))
	if err != nil {
		return StructuredToolError("invalid_args", ErrInvalidArgsMessage), false, nil
	}
	if args.Background || args.TaskID != "" || args.Scheduling != "" {
		return StructuredToolError("invalid_local_operation", "background or resumed delegation is not supported for local operations"), false, nil
	}
	member, source, model, err := ValidateDelegateExpectation(op, st.team)
	if err != nil {
		if errors.Is(err, ErrClientInferenceUnavailable) {
			return StructuredToolError("client_inference_unavailable", "client inference unavailable: malformed "+PlanModelConfigKey), false, nil
		}
		if errors.Is(err, ErrLocalUnknownMember) {
			return ForegroundErrorToolResult("", "failed", UnknownAgentError(args.SubagentType)), false, nil
		}
		return StructuredToolError("local_operation_conflict", "local operation expectation does not match the bound agent configuration"), false, nil
	}
	if source == LocalSourceClient {
		return StructuredToolError("client_inference_unavailable", ErrClientInferenceUnavailable.Error()), false, nil
	}
	if err := delegationDepthGuard(st.depth, rt.cfg.SubagentDepth); err != nil {
		return depthFailureResult(err, false).content, false, nil
	}
	if rt.resolver != nil {
		resolved, err := rt.resolver.ResolveMemberModel(st.ctx, member.Agent, "")
		if err != nil {
			return ForegroundErrorToolResult("", "failed", sanitizeError(err)), false, nil
		}
		if resolved != model {
			return StructuredToolError("local_operation_conflict", "local operation expectation does not match the bound agent configuration"), false, nil
		}
	}
	result := rt.executeForegroundDelegatePinned(st.ctx, st, args, model, true)
	return result.content, result.fatal, nil
}

func (rt *Runtime) executeLocalDirectOperation(st *turnState, rootRef *AgentRef, op LocalOperation) (string, bool, error) {
	call := ToolCall{ID: NewCallID(), Name: op.Tool, Arguments: string(op.Arguments)}
	if err := st.emit(EventAgentToolStart, rootRef, map[string]any{
		"call_id":   call.ID,
		"tool_name": call.Name,
		"kind":      kindForTool(call.Name),
		"args":      parsedArgsOrEmpty(call.Arguments),
	}); err != nil {
		return "", false, err
	}
	started := time.Now()
	var content string
	var isError bool
	usagePayload := map[string]any{}
	perms, memberError := localDirectPermissions(st, op)
	switch {
	case memberError != "":
		content = memberError
		isError = true
	case !perms[localOperationPermissions[call.Name]]:
		content = StructuredToolError("permission_denied", call.Name+" is not permitted for this agent")
		isError = true
	case st.reauthorizeAdmission() != nil:
		content = StructuredToolError("authorization_revoked", "project key is no longer active")
		isError = true
	default:
		toolCosts := &providerCostState{}
		toolCtx := usage.AddCostObserver(st.ctx, toolCosts)
		if rt.wikiService() != nil && wiki.Allowed("retrieval", call.Name) {
			content, isError = rt.executeWikiTool(toolCtx, st, call)
		} else {
			content, _, isError, _ = rt.executeSubagentTool(toolCtx, st.fs, nil, call)
		}
		cost, unknown, _ := toolCosts.freeze()
		if unknown {
			usagePayload["cost_usd"] = nil
		} else {
			usagePayload["cost_usd"] = cost
		}
	}
	content = boundLocalOperationResult(content)
	if err := st.emit(EventAgentToolComplete, rootRef, map[string]any{
		"call_id":  call.ID,
		"result":   content,
		"is_error": isError,
		"usage":    toolCompleteUsage(usagePayload, time.Since(started)),
	}); err != nil {
		return "", false, err
	}
	st.lifecycle.addRootToolCall()
	return content, false, nil
}

func localDirectPermissions(st *turnState, op LocalOperation) (PermissionSet, string) {
	if op.Member == "" {
		return st.perms, ""
	}
	member, ok := subagentByName(st.team, op.Member)
	if !ok {
		return nil, StructuredToolError("unknown_agent", "unknown agent type: "+op.Member)
	}
	if _, _, malformed := planModelSignal(member.Agent); malformed {
		return nil, StructuredToolError("client_inference_unavailable", "client inference unavailable: malformed "+PlanModelConfigKey)
	}
	return PermissionSet(st.derivePermissions(member)), ""
}

func boundLocalOperationResult(content string) string {
	if len(content) <= maxLocalOperationResultBytes {
		return content
	}
	const marker = "\n[truncated]"
	limit := maxLocalOperationResultBytes - len(marker)
	var builder strings.Builder
	builder.Grow(maxLocalOperationResultBytes)
	for pos := 0; pos < len(content); {
		r, size := utf8.DecodeRuneInString(content[pos:])
		width := utf8.RuneLen(r)
		if width < 0 {
			width = len(string(utf8.RuneError))
		}
		if builder.Len()+width > limit {
			break
		}
		builder.WriteRune(r)
		pos += size
	}
	builder.WriteString(marker)
	return builder.String()
}
