package orchestrator

import (
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

const childSpriteExecutionDescription = "Runs code in an isolated Sprite sandbox that persists for this whole session: files written in one execute call (e.g. under /tmp) are visible in later execute calls of the same session, and the sandbox is destroyed when the task ends. The Sprite filesystem is NOT the workspace filesystem: to read or write the wiki, skills or MEMORY.md use the workspace tools or managed Wiki tools when available, not execute."
const parentSpriteExecutionDescription = "Runs code in a fresh isolated Sprite sandbox for this call only. Files are discarded when the call finishes and do not appear in the workspace; use workspace filesystem tools for workspace files."

func sandboxExecutionTool(description string) Tool {
	return Tool{
		Kind:        ToolKindCode,
		Name:        "execute",
		Description: description,
		Parameters: map[string]any{
			"type":     "object",
			"required": []string{"code", "language"},
			"properties": map[string]any{
				"code":     map[string]any{"type": "string", "description": "Source code to run"},
				"language": map[string]any{"type": "string", "description": "Runtime: python, javascript, bash or go"},
				"timeout":  map[string]any{"type": "integer", "description": "Optional timeout in seconds"},
			},
		},
	}
}

func serverUtilityTools(allowed func(string) bool) []Tool {
	var tools []Tool
	if allowed("websearch") {
		tools = append(tools, Tool{
			Kind:        ToolKindServer,
			Name:        "exa_search",
			Description: "Searches for current or external information on the web via the Exa search API (paid). Supports filters by category, publication date and domains, per-result highlights, full text and summaries. Default: 10 results with relevance highlights. Output is truncated when it exceeds 40,000 bytes. Requires a configured Exa API key.",
			Parameters:  exaSearchToolParams,
		})
	}
	if allowed("webfetch") {
		tools = append(tools, Tool{
			Kind:        ToolKindServer,
			Name:        "exa_contents",
			Description: "Fetches the text and highlights of 1-10 HTTPS URLs via the Exa Contents API (paid). Output is truncated when it exceeds 40,000 bytes. Requires a configured Exa API key.",
			Parameters:  exaContentsToolParams,
		})
	}
	if allowed("calculator") {
		tools = append(tools, Tool{
			Kind:        ToolKindServer,
			Name:        "calculator",
			Description: "Reliably evaluates math expressions: arithmetic (+ - * / % ^), parentheses, unary signs, the constants pi and e, and the functions abs, sqrt, cbrt, exp, ln, log10, log, sin, cos, tan, asin, acos, atan, floor, ceil, round, min, max, pow. Results use IEEE 754 double precision and may show floating-point rounding: do not use it for exact financial calculations.",
			Parameters:  calculatorToolParams,
		})
	}
	if allowed("unit_converter") {
		tools = append(tools, Tool{
			Kind:        ToolKindServer,
			Name:        "convert_units",
			Description: "Converts a value between units of measure: data size, length, mass, temperature, volume, area, time, speed, data-transfer rate, energy, power, pressure and angle.",
			Parameters:  convertUnitsToolParams,
		})
	}

	return tools
}

func (st *turnState) parentUtilityPermission(name string) bool {
	allowed, explicit := st.perms[name]
	return !explicit || allowed
}

func (st *turnState) parentUtilityTools() []Tool {
	var tools []Tool
	if st.parentUtilityPermission("execute") {
		tools = append(tools, sandboxExecutionTool(parentSpriteExecutionDescription))
	}
	return append(tools, serverUtilityTools(st.parentUtilityPermission)...)
}

func utilityPermissionName(tool string) string {
	switch tool {
	case "execute", "calculator":
		return tool
	case "exa_search":
		return "websearch"
	case "exa_contents":
		return "webfetch"
	case "convert_units":
		return "unit_converter"
	default:
		return ""
	}
}

func (rt *Runtime) executeParentUtilityTool(st *turnState, call ToolCall) (toolResult, error) {
	if st.ctx.Err() != nil || st.lifecycle.isClosed() {
		return toolResult{}, errTurnCancelled
	}
	ref := orchestratorRef(st.team, st.parentInstanceID)
	callID := NewCallID()
	if err := st.emit(EventAgentToolStart, ref, map[string]any{
		"call_id":   callID,
		"tool_name": call.Name,
		"kind":      kindForTool(call.Name),
		"args":      parsedArgsOrEmpty(call.Arguments),
	}); err != nil {
		return toolResult{}, err
	}
	started := time.Now()
	result := toolResult{}
	var extra map[string]any
	var costs providerCostState
	if permission := utilityPermissionName(call.Name); permission == "" || !st.parentUtilityPermission(permission) {
		result.content = StructuredToolError("permission_denied", "tool is not permitted for this agent")
		result.isError = true
	} else {
		toolCtx := usage.AddCostObserver(st.ctx, &costs)
		var executor CodeExecutor
		if call.Name == "execute" {
			executor = rt.CodeExecutor()
		}
		result.content, _, result.isError, extra = rt.executeAgentTool(toolCtx, nil, executor, call, false)
	}
	if st.ctx.Err() != nil || st.lifecycle.isClosed() {
		return toolResult{}, errTurnCancelled
	}
	if extra == nil {
		extra = make(map[string]any)
	}
	cost, unknown, _ := costs.freeze()
	extra["cost_usd"] = cost
	if unknown {
		extra["cost_usd"] = nil
	}
	spriteMS, _ := extra["sprite_ms"].(int64)
	spriteRAMGBMS, _ := extra["sprite_ram_gb_ms"].(int64)
	st.lifecycle.addRootSpriteUsage(spriteMS, spriteRAMGBMS)
	st.lifecycle.addRootToolCall()
	result.content, result.isError = projectServerToolOutput(st.ctx, st, call, result.content, result.isError)
	err := st.emit(EventAgentToolComplete, ref, map[string]any{
		"call_id":  callID,
		"result":   result.content,
		"is_error": result.isError,
		"usage":    toolCompleteUsage(extra, time.Since(started)),
	})
	return result, err
}

func (f *turnLifecycle) addRootSpriteUsage(spriteMS, spriteRAMGBMS int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return
	}
	f.rootUsage.SpriteCPUMs += spriteMS
	f.rootUsage.SpriteRAMGBMs += spriteRAMGBMS
	f.totalUsage.SpriteCPUMs += spriteMS
	f.totalUsage.SpriteRAMGBMs += spriteRAMGBMS
}
