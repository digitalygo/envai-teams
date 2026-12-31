package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/cron"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

const cronToolName = "cron"

var dailyTimePattern = regexp.MustCompile(`^(?:[01][0-9]|2[0-3]):[0-5][0-9]$`)

func CronTool() Tool {
	return Tool{
		Kind:        ToolKindServer,
		Name:        cronToolName,
		Description: "Create, list, or cancel scheduled wakeups for this chat. Schedules must be finite, use either an interval in minutes or a daily time with an IANA timezone, and include repeat_count, until, or both.",
		Parameters: map[string]any{
			"type":                 "object",
			"required":             []string{"action"},
			"additionalProperties": false,
			"properties": map[string]any{
				"action":           map[string]any{"type": "string", "enum": []string{"create", "list", "cancel"}},
				"prompt":           map[string]any{"type": "string", "minLength": 1, "maxLength": 16000},
				"target_mode":      map[string]any{"type": "string", "enum": []string{"same_chat", "new_chat"}},
				"interval_minutes": map[string]any{"type": "integer", "minimum": 1},
				"daily_at":         map[string]any{"type": "string", "pattern": `^(?:[01][0-9]|2[0-3]):[0-5][0-9]$`},
				"timezone":         map[string]any{"type": "string"},
				"start_at":         map[string]any{"type": "string", "format": "date-time"},
				"repeat_count":     map[string]any{"type": "integer", "minimum": 1},
				"until":            map[string]any{"type": "string", "format": "date-time"},
				"cron_id":          map[string]any{"type": "string", "pattern": `^cron_[0-7][0-9a-hjkmnp-tv-zA-HJKMNP-TV-Z]{25}$`},
			},
		},
	}
}

func parseCronArguments(raw string) (map[string]any, error) {
	args, err := parseStrictCronObject(raw)
	if err != nil {
		return nil, errors.New("invalid_args")
	}
	action, ok := args["action"].(string)
	if !ok {
		return nil, errors.New("invalid_args")
	}
	allowed := map[string]map[string]bool{
		"create": {"action": true, "prompt": true, "target_mode": true, "interval_minutes": true, "daily_at": true, "timezone": true, "start_at": true, "repeat_count": true, "until": true},
		"list":   {"action": true},
		"cancel": {"action": true, "cron_id": true},
	}
	fields, known := allowed[action]
	if !known {
		return nil, errors.New("invalid_args")
	}
	for name := range args {
		if !fields[name] {
			return nil, errors.New("invalid_args")
		}
	}
	switch action {
	case "list":
	case "cancel":
		value, ok := args["cron_id"].(string)
		if !ok || !cron.ValidID(value, "cron") {
			return nil, errors.New("invalid_args")
		}
	case "create":
		if err := validateCronCreateArguments(args); err != nil {
			return nil, err
		}
	}
	return args, nil
}

func parseStrictCronObject(raw string) (map[string]any, error) {
	if !utf8.ValidString(raw) {
		return nil, errors.New("invalid JSON")
	}
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	opening, err := decoder.Token()
	if err != nil || opening != json.Delim('{') {
		return nil, errors.New("invalid JSON object")
	}
	args := make(map[string]any)
	for decoder.More() {
		keyToken, err := decoder.Token()
		if err != nil {
			return nil, err
		}
		key, ok := keyToken.(string)
		if !ok {
			return nil, errors.New("invalid JSON key")
		}
		if _, exists := args[key]; exists {
			return nil, errors.New("duplicate JSON key")
		}
		var decoded any
		if err := decoder.Decode(&decoded); err != nil {
			return nil, err
		}
		args[key] = decoded
	}
	closing, err := decoder.Token()
	if err != nil || closing != json.Delim('}') {
		return nil, errors.New("invalid JSON object")
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return nil, errors.New("trailing JSON")
	}
	return args, nil
}

func validateCronCreateArguments(args map[string]any) error {
	prompt, ok := args["prompt"].(string)
	if !ok || !utf8.ValidString(prompt) || strings.TrimSpace(prompt) == "" || utf8.RuneCountInString(prompt) > 16000 || len(prompt) > 64<<10 {
		return errors.New("invalid_args")
	}
	if mode, exists := args["target_mode"]; exists {
		value, ok := mode.(string)
		if !ok || (value != "same_chat" && value != "new_chat") {
			return errors.New("invalid_args")
		}
	}
	interval, hasInterval, err := optionalPositiveInt(args, "interval_minutes")
	if err != nil {
		return err
	}
	if hasInterval {
		args["interval_minutes"] = interval
	}
	daily, hasDaily, err := optionalString(args, "daily_at")
	if err != nil {
		return err
	}
	if hasInterval == hasDaily {
		return errors.New("invalid_args")
	}
	if hasInterval && hasKey(args, "timezone") {
		return errors.New("invalid_args")
	}
	if hasDaily {
		if !dailyTimePattern.MatchString(daily) {
			return errors.New("invalid_args")
		}
		zone, ok := args["timezone"].(string)
		if !ok || zone == "" {
			return errors.New("invalid_args")
		}
		if zone == "Local" {
			return errors.New("invalid_args")
		}
		if _, err := time.LoadLocation(zone); err != nil {
			return errors.New("invalid_args")
		}
	}
	repeatCount, hasRepeatCount, err := optionalPositiveInt(args, "repeat_count")
	if err != nil {
		return err
	}
	if hasRepeatCount {
		args["repeat_count"] = repeatCount
	}
	for _, key := range []string{"start_at", "until"} {
		if _, err := optionalTimestamp(args, key); err != nil {
			return err
		}
	}
	if _, exists := args["repeat_count"]; !exists || args["repeat_count"] == nil {
		if _, exists := args["until"]; !exists || args["until"] == nil {
			return errors.New("invalid_args")
		}
	}
	return nil
}

func optionalPositiveInt(args map[string]any, key string) (int, bool, error) {
	value, exists := args[key]
	if !exists || value == nil {
		return 0, false, nil
	}
	switch typed := value.(type) {
	case json.Number:
		integer, err := strconv.ParseInt(typed.String(), 10, strconv.IntSize)
		if err == nil && integer > 0 {
			return int(integer), true, nil
		}
		maxExactBits := 53
		if strconv.IntSize-1 < maxExactBits {
			maxExactBits = strconv.IntSize - 1
		}
		bounded, parseErr := strconv.ParseFloat(typed.String(), 64)
		if parseErr != nil || bounded < 1 || bounded >= math.Ldexp(1, maxExactBits) || math.Trunc(bounded) != bounded {
			return 0, false, errors.New("invalid_args")
		}
		return int(bounded), true, nil
	case int:
		if typed < 1 {
			return 0, false, errors.New("invalid_args")
		}
		return typed, true, nil
	default:
		return 0, false, errors.New("invalid_args")
	}
}

func optionalString(args map[string]any, key string) (string, bool, error) {
	value, exists := args[key]
	if !exists || value == nil {
		return "", false, nil
	}
	text, ok := value.(string)
	if !ok || text == "" {
		return "", false, errors.New("invalid_args")
	}
	return text, true, nil
}

func optionalTimestamp(args map[string]any, key string) (string, error) {
	value, exists := args[key]
	if !exists || value == nil {
		return "", nil
	}
	text, ok := value.(string)
	if !ok {
		return "", errors.New("invalid_args")
	}
	if _, err := time.Parse(time.RFC3339Nano, text); err != nil {
		return "", errors.New("invalid_args")
	}
	return text, nil
}

func nativeToolEnabled(agent AgentDefinition) bool {
	return assignedNativeTool(agent, cronToolName)
}

func assignedNativeTool(agent AgentDefinition, name string) bool {
	for _, tool := range agent.ToolsEnabled {
		if tool.Name == name {
			allowed, explicit := agent.Permissions[name]
			return !explicit || allowed
		}
	}
	return false
}

func rootPermissions(agent AgentDefinition) PermissionSet {
	permissions := make(PermissionSet, len(agent.Permissions)+1)
	for name, allowed := range agent.Permissions {
		permissions[name] = allowed
	}
	if nativeToolEnabled(agent) {
		permissions[cronToolName] = true
	} else {
		delete(permissions, cronToolName)
	}
	for _, name := range []string{"generate_image", "register_artifact"} {
		if assignedNativeTool(agent, name) {
			permissions[name] = true
		} else {
			delete(permissions, name)
		}
	}
	return permissions
}

func childPermissions(agent AgentDefinition) PermissionSet {
	permissions := make(PermissionSet, len(agent.Permissions)+1)
	for name, allowed := range agent.Permissions {
		permissions[name] = allowed
	}
	if nativeToolEnabled(agent) {
		permissions[cronToolName] = true
	} else {
		delete(permissions, cronToolName)
	}
	for _, name := range []string{"generate_image", "register_artifact"} {
		if assignedNativeTool(agent, name) {
			permissions[name] = true
		} else {
			delete(permissions, name)
		}
	}
	return permissions
}

func (rt *Runtime) executeCronTool(ctx context.Context, st *turnState, ref *AgentRef, agent AgentDefinition, permissions PermissionSet, tc ToolCall) toolResult {
	callID := "tc_" + newULID()
	args := parsedArgsOrEmpty(tc.Arguments)
	if err := st.emit(EventAgentToolStart, ref, map[string]any{
		"call_id":   callID,
		"tool_name": cronToolName,
		"kind":      ToolKindServer,
		"args":      args,
	}); err != nil {
		return toolResult{content: StructuredToolError("stream_error", sanitizeError(err)), isError: true}
	}
	started := time.Now()
	parsed, parseErr := parseCronArguments(tc.Arguments)
	result := ""
	isError := false
	if parseErr != nil {
		result = StructuredToolError("invalid_args", "cron arguments are invalid")
		isError = true
	} else if !nativeToolEnabled(agent) || !permissions[cronToolName] {
		result = StructuredToolError("permission_denied", "cron is not enabled for this agent")
		isError = true
	} else {
		caller := rt.cronToolCaller()
		if caller == nil {
			result = StructuredToolError("configuration_error", "cron service is not configured")
			isError = true
		} else {
			scope, hasScope := usage.FromContext(ctx)
			if !hasScope || scope.ProjectID != st.req.ProjectID || scope.APIKeyID != st.req.APIKeyID || scope.WorkspaceID != st.req.WorkspaceID || scope.ChatID != st.req.ChatID || scope.OriginType != "turn" || scope.OriginID != st.turnID || !cron.ValidID(scope.ClaimToken, "claim") || scope.ClaimFence < 1 {
				result = StructuredToolError("permission_denied", "cron turn provenance is unavailable")
				isError = true
			} else if authErr := st.reauthorizeAdmission(); authErr != nil {
				result = StructuredToolError("authorization_revoked", "cron turn authorization is no longer active")
				isError = true
			} else {
				argsJSON, marshalErr := json.Marshal(parsed)
				if marshalErr != nil {
					result = StructuredToolError("invalid_args", "cron arguments are invalid")
					isError = true
				} else {
					response, callErr := caller.CallTool(ctx, cron.ToolRequest{
						ProjectID:    scope.ProjectID,
						APIKeyID:     scope.APIKeyID,
						ClaimToken:   scope.ClaimToken,
						Fence:        scope.ClaimFence,
						WorkspaceID:  scope.WorkspaceID,
						OriginChatID: scope.ChatID,
						AgentID:      agent.ID,
						TurnID:       scope.OriginID,
						CallID:       callID,
						Args:         argsJSON,
					})
					if callErr != nil {
						code := "cron_service_error"
						var remote *cron.Error
						if errors.As(callErr, &remote) && remote.Code != "" {
							code = remote.Code
						} else if errors.Is(callErr, cron.ErrNotConfigured) {
							code = "configuration_error"
						}
						result = StructuredToolError(code, "cron operation failed")
						isError = true
					} else {
						result = string(response)
					}
				}
			}
		}
	}
	result, isError = projectServerToolOutput(ctx, st, tc, result, isError)
	if err := st.emit(EventAgentToolComplete, ref, map[string]any{
		"call_id":  callID,
		"result":   result,
		"is_error": isError,
		"usage":    toolCompleteUsage(nil, time.Since(started)),
	}); err != nil {
		return toolResult{content: StructuredToolError("stream_error", sanitizeError(err)), isError: true}
	}
	return toolResult{content: result, isError: isError}
}
