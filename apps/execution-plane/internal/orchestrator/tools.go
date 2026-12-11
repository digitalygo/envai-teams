package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"path"
	"strings"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/fakesystem"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator/skills"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/sprites"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
)

// ATP tool kind discriminators (docs/agent-team-protocol.md §10): the family
// of one tool's execution, carried on agent.tool.start/complete payloads.
const (
	ToolKindServer    = "server"
	ToolKindClient    = "client"
	ToolKindKnowledge = "knowledge"
	ToolKindCode      = "code"
)

// CodeExecutor runs sandbox code for the execute tool. The production
// implementation is *sprites.Client, whose one-shot Exec allocates an
// ephemeral Sprite per call; session-scoped execution goes through a
// CodeSession opened by a SessionCodeExecutor. Tests substitute fakes.
// The context propagates cancellation and the per-call timeout.
type CodeExecutor interface {
	Exec(ctx context.Context, req sprites.ExecRequest) (sprites.ExecResult, error)
}

// CodeSession is a CodeExecutor whose Sprite sandbox persists for the
// whole lifetime of one subagent session: every Exec call reuses the same
// Sprite, so files written in one call are visible in the next, and Close
// destroys the sandbox when the session ends. The production implementation
// is *sprites.Session.
//
// PoweredMS reports the billed powered-on milliseconds of the session
// sandbox (wall time from create to Close); it is 0 before the first Exec.
type CodeSession interface {
	CodeExecutor
	PoweredMS() int64
	Close(ctx context.Context) error
}

// SessionCodeExecutor is implemented by executors able to open a
// session-scoped sandbox for one child loop (the production implementation
// is *sprites.Client). StartSession performs no network calls: the Sprite
// is created lazily on the first Exec.
type SessionCodeExecutor interface {
	StartSession(ctx context.Context) (CodeSession, error)
}

type readinessChecker interface {
	Ready() error
}

// toolKindRegistry maps the subagent tool names to their ATP kind. Unknown
// tools default to ToolKindServer.
var toolKindRegistry = map[string]string{
	"read":            ToolKindKnowledge,
	"list":            ToolKindKnowledge,
	"stat":            ToolKindKnowledge,
	"write":           ToolKindKnowledge,
	"execute":         ToolKindCode,
	"wiki_read":       ToolKindKnowledge,
	"wiki_ls":         ToolKindKnowledge,
	"wiki_write":      ToolKindKnowledge,
	skillReadToolName: ToolKindKnowledge,
	skillListToolName: ToolKindKnowledge,
	"skill_write":     ToolKindKnowledge,
	"cron":            ToolKindServer,
}

// kindForTool returns the ATP tool kind of a tool name, ToolKindServer for
// tools outside the subagent registry.
func kindForTool(name string) string {
	if strings.HasPrefix(name, "wiki_") {
		return ToolKindKnowledge
	}
	if kind, ok := toolKindRegistry[name]; ok {
		return kind
	}
	return ToolKindServer
}

// toolError is a structured tool failure carrying the ATP error code used in
// the agent.tool.complete payload.
type toolError struct {
	code    string
	message string
}

func (e *toolError) Error() string { return e.message }

// toolErr wraps message with the ATP error code of the tool failure.
func toolErr(code, message string) error {
	return &toolError{code: code, message: message}
}

// toolErrCode returns the ATP error code carried by err, or fallback when err
// is not a structured tool error.
func toolErrCode(err error, fallback string) string {
	var te *toolError
	if errors.As(err, &te) {
		return te.code
	}
	return fallback
}

// buildSubagentTools returns the tools offered to a subagent in stable
// order: read, list, stat, write and execute (generic workspace tools),
// then the dedicated wiki and skills tools, then the server tools (Exa
// search/fetch, calculator, unit converter) and finally the client tools
// the agent is authorized for (after all built-ins, in
// external_tools_enabled order). Every tool is included only when derived
// grants its permission; wiki_write and skill_write additionally require
// def.CanWriteKnowledge and def.CanWriteSkills. fs and ce may be nil, in
// which case the corresponding tools still execute and report "not
// configured" at call time.
func buildSubagentTools(fs fakesystem.Filesystem, ce CodeExecutor, derived subagent.PermissionSet, def AgentDefinition, clientTools []clienttools.Definition) []Tool {
	tools := make([]Tool, 0, 17)
	if derived.Allowed("generate_image") && assignedNativeTool(def, "generate_image") {
		tools = append(tools, generateImageTool())
	}
	if derived.Allowed("register_artifact") && assignedNativeTool(def, "register_artifact") {
		tools = append(tools, registerArtifactTool())
	}
	if derived.Allowed("read") {
		tools = append(tools, Tool{
			Kind:        ToolKindKnowledge,
			Name:        "read",
			Description: "Reads a file from the workspace filesystem.",
			Parameters: map[string]any{
				"type":     "object",
				"required": []string{"path"},
				"properties": map[string]any{
					"path": map[string]any{"type": "string", "description": "Absolute path of the file to read"},
				},
			},
		})
	}
	if derived.Allowed("list") {
		tools = append(tools, Tool{
			Kind:        ToolKindKnowledge,
			Name:        "list",
			Description: "Lists the files in a directory of the workspace filesystem.",
			Parameters: map[string]any{
				"type":     "object",
				"required": []string{"path"},
				"properties": map[string]any{
					"path": map[string]any{"type": "string", "description": "Absolute path of the directory to list"},
				},
			},
		})
	}
	if derived.Allowed("stat") {
		tools = append(tools, Tool{
			Kind:        ToolKindKnowledge,
			Name:        "stat",
			Description: "Shows information about a file or directory of the workspace filesystem.",
			Parameters: map[string]any{
				"type":     "object",
				"required": []string{"path"},
				"properties": map[string]any{
					"path": map[string]any{"type": "string", "description": "Absolute path of the file or directory"},
				},
			},
		})
	}
	if derived.Allowed("write") {
		tools = append(tools, Tool{
			Kind:        ToolKindKnowledge,
			Name:        "write",
			Description: "Writes a file to the workspace filesystem.",
			Parameters: map[string]any{
				"type":     "object",
				"required": []string{"path", "content"},
				"properties": map[string]any{
					"path":    map[string]any{"type": "string", "description": "Absolute path of the file to write"},
					"content": map[string]any{"type": "string", "description": "File content"},
				},
			},
		})
	}
	if deleteArtifactAllowed(derived, def) && !hasClientTool(clientTools, deleteArtifactToolName) {
		tools = append(tools, deleteArtifactTool())
	}
	if derived.Allowed("execute") {
		tools = append(tools, Tool{
			Kind:        ToolKindCode,
			Name:        "execute",
			Description: "Runs code in an isolated Sprite sandbox that persists for this whole session: files written in one execute call (e.g. under /tmp) are visible in later execute calls of the same session, and the sandbox is destroyed when the task ends. The Sprite filesystem is NOT the workspace filesystem: to read or write the wiki, skills or MEMORY.md use the wiki_*/skill_*/list/read tools, not execute.",
			Parameters: map[string]any{
				"type":     "object",
				"required": []string{"code", "language"},
				"properties": map[string]any{
					"code":     map[string]any{"type": "string", "description": "Source code to run"},
					"language": map[string]any{"type": "string", "description": "Runtime: python, javascript, bash or go"},
					"timeout":  map[string]any{"type": "integer", "description": "Optional timeout in seconds"},
				},
			},
		})
	}
	if derived.Allowed("read") {
		tools = append(tools, Tool{
			Kind:        ToolKindKnowledge,
			Name:        "wiki_read",
			Description: "Reads the content of the page /wiki/{page}. Use as page the exact name returned by wiki_ls.",
			Parameters: map[string]any{
				"type":     "object",
				"required": []string{"page"},
				"properties": map[string]any{
					"page": map[string]any{"type": "string", "description": "Name of the wiki page to read"},
				},
			},
		})
	}
	if derived.Allowed("list") {
		tools = append(tools, Tool{
			Kind:        ToolKindKnowledge,
			Name:        "wiki_ls",
			Description: "Lists the NAMES of the wiki pages in /wiki, one per line (like ls). Each name is the page identifier to use with wiki_read/wiki_write and may contain spaces or colons. If the directory does not exist it returns 'No such file or directory' (no pages yet).",
			Parameters: map[string]any{
				"type":       "object",
				"properties": map[string]any{},
			},
		})
	}
	if derived.Allowed("write") && def.CanWriteKnowledge {
		tools = append(tools, Tool{
			Kind:        ToolKindKnowledge,
			Name:        "wiki_write",
			Description: "Creates or overwrites a wiki page in /wiki. No need to explore first: pass page and content directly.",
			Parameters: map[string]any{
				"type":     "object",
				"required": []string{"page", "content"},
				"properties": map[string]any{
					"page":    map[string]any{"type": "string", "description": "Name of the wiki page to write"},
					"content": map[string]any{"type": "string", "description": "Markdown content of the page"},
				},
			},
		})
	}
	tools = append(tools, readOnlySkillTools(derived.Allowed("read"), derived.Allowed("list"))...)
	if derived.Allowed("write") && def.CanWriteSkills {
		tools = append(tools, Tool{
			Kind:        ToolKindKnowledge,
			Name:        "skill_write",
			Description: "Creates or updates a skill (/skills/{name}).",
			Parameters: map[string]any{
				"type":     "object",
				"required": []string{"name", "content"},
				"properties": map[string]any{
					"name":    map[string]any{"type": "string", "description": "Name of the skill to create or update"},
					"content": map[string]any{"type": "string", "description": "Markdown content of the skill"},
				},
			},
		})
	}
	if derived.Allowed("websearch") {
		tools = append(tools, Tool{
			Kind:        ToolKindServer,
			Name:        "exa_search",
			Description: "Searches for current or external information on the web via the Exa search API (paid). Supports filters by category, publication date and domains, per-result highlights, full text and summaries. Default: 10 results with relevance highlights. Output is truncated when it exceeds 40,000 bytes. Requires a configured Exa API key.",
			Parameters:  exaSearchToolParams,
		})
	}
	if derived.Allowed("webfetch") {
		tools = append(tools, Tool{
			Kind:        ToolKindServer,
			Name:        "exa_contents",
			Description: "Fetches the text and highlights of 1-10 HTTPS URLs via the Exa Contents API (paid). Output is truncated when it exceeds 40,000 bytes. Requires a configured Exa API key.",
			Parameters:  exaContentsToolParams,
		})
	}
	if derived.Allowed("calculator") {
		tools = append(tools, Tool{
			Kind:        ToolKindServer,
			Name:        "calculator",
			Description: "Reliably evaluates math expressions: arithmetic (+ - * / % ^), parentheses, unary signs, the constants pi and e, and the functions abs, sqrt, cbrt, exp, ln, log10, log, sin, cos, tan, asin, acos, atan, floor, ceil, round, min, max, pow. Results use IEEE 754 double precision and may show floating-point rounding: do not use it for exact financial calculations.",
			Parameters:  calculatorToolParams,
		})
	}
	if derived.Allowed("unit_converter") {
		tools = append(tools, Tool{
			Kind:        ToolKindServer,
			Name:        "convert_units",
			Description: "Converts a value between units of measure: data size, length, mass, temperature, volume, area, time, speed, data-transfer rate, energy, power, pressure and angle.",
			Parameters:  convertUnitsToolParams,
		})
	}
	if derived.Allowed(cronToolName) && nativeToolEnabled(def) {
		tools = append(tools, CronTool())
	}
	for _, def := range clientTools {
		tools = append(tools, clientToolToTool(def))
	}
	return tools
}

func clientToolToTool(def clienttools.Definition) Tool {
	var params map[string]any
	if len(def.Parameters) > 0 {
		if err := json.Unmarshal(def.Parameters, &params); err != nil || params == nil {
			params = map[string]any{}
		}
	}
	return Tool{
		Kind:        ToolKindClient,
		Name:        def.Name,
		Description: def.Description,
		Parameters:  params,
	}
}

// executeSubagentTool runs one subagent tool call against fs and ce,
// returning the tool result content, the ATP kind, the error flag and the
// optional usage payload (non-nil for code execution). fs and ce may be nil
// and then report a "not configured" error.
func (rt *Runtime) executeSubagentTool(ctx context.Context, fs fakesystem.Filesystem, ce CodeExecutor, tc ToolCall) (content string, kind string, isError bool, usage map[string]any) {
	args, err := ParseToolArguments(tc.Arguments)
	if err != nil {
		return StructuredToolError("invalid_args", ErrInvalidArgsMessage), kindForTool(tc.Name), true, nil
	}
	kind = kindForTool(tc.Name)
	switch tc.Name {
	case "read":
		path, ok := stringArg(args, "path")
		if !ok || path == "" {
			return StructuredToolError("invalid_args", "path is required"), kind, true, nil
		}
		if fs == nil {
			return StructuredToolError("filesystem_error", "filesystem not configured"), kind, true, nil
		}
		data, err := fs.Read(ctx, path)
		if err != nil {
			return readFileError(path, err), kind, true, nil
		}
		return string(data), kind, false, nil
	case "write":
		path, ok := stringArg(args, "path")
		if !ok || path == "" {
			return StructuredToolError("invalid_args", "path is required"), kind, true, nil
		}
		content, ok := stringArg(args, "content")
		if !ok {
			return StructuredToolError("invalid_args", "content is required"), kind, true, nil
		}
		if fs == nil {
			return StructuredToolError("filesystem_error", "filesystem not configured"), kind, true, nil
		}
		if err := fs.Write(ctx, path, []byte(content)); err != nil {
			return writeFileError(path, err), kind, true, nil
		}
		return "", kind, false, nil
	case "list":
		path, ok := stringArg(args, "path")
		if !ok || path == "" {
			return StructuredToolError("invalid_args", "path is required"), kind, true, nil
		}
		if fs == nil {
			return StructuredToolError("filesystem_error", "filesystem not configured"), kind, true, nil
		}
		entries, err := fs.List(ctx, path)
		if err != nil {
			return lsError(path, err), kind, true, nil
		}
		return joinEntries(entries), kind, false, nil
	case "stat":
		path, ok := stringArg(args, "path")
		if !ok || path == "" {
			return StructuredToolError("invalid_args", "path is required"), kind, true, nil
		}
		if fs == nil {
			return StructuredToolError("filesystem_error", "filesystem not configured"), kind, true, nil
		}
		info, err := fs.Stat(ctx, path)
		if err != nil {
			return statError(path, err), kind, true, nil
		}
		return statText(info), kind, false, nil
	case "wiki_read":
		page, ok := stringArg(args, "page")
		if !ok || page == "" {
			return StructuredToolError("invalid_args", "page is required"), kind, true, nil
		}
		if fs == nil {
			return StructuredToolError("filesystem_error", "filesystem not configured"), kind, true, nil
		}
		if _, err := fakesystem.ManagedPath(page); err != nil {
			return StructuredToolError("invalid_path", "wiki page must be a relative path without traversal"), kind, true, nil
		}
		pagePath := path.Join(fakesystem.WikiDir, page)
		data, err := fs.Read(ctx, pagePath)
		if err != nil {
			return readFileError(pagePath, err), kind, true, nil
		}
		return string(data), kind, false, nil
	case "wiki_ls":
		if fs == nil {
			return StructuredToolError("filesystem_error", "filesystem not configured"), kind, true, nil
		}
		entries, err := fs.List(ctx, fakesystem.WikiDir)
		if err != nil {
			return lsError(fakesystem.WikiDir, err), kind, true, nil
		}
		return joinEntries(entries), kind, false, nil
	case "wiki_write":
		page, ok := stringArg(args, "page")
		if !ok || page == "" {
			return StructuredToolError("invalid_args", "page is required"), kind, true, nil
		}
		content, ok := stringArg(args, "content")
		if !ok || content == "" {
			return StructuredToolError("invalid_args", "content is required"), kind, true, nil
		}
		if fs == nil {
			return StructuredToolError("filesystem_error", "filesystem not configured"), kind, true, nil
		}
		if _, err := fakesystem.ManagedPath(page); err != nil {
			return StructuredToolError("invalid_path", "wiki page must be a relative path without traversal"), kind, true, nil
		}
		pagePath := path.Join(fakesystem.WikiDir, page)
		if err := fs.Write(ctx, pagePath, []byte(content)); err != nil {
			return writeFileError(pagePath, err), kind, true, nil
		}
		return "", kind, false, nil
	case skillReadToolName:
		name, ok := stringArg(args, "name")
		if !ok || name == "" {
			return StructuredToolError("invalid_args", "name is required"), kind, true, nil
		}
		// Hardcoded skills are readable without the fake filesystem.
		if s, found := skills.Read(name); found {
			return s.Content, kind, false, nil
		}
		if fs == nil {
			return StructuredToolError("filesystem_error", "filesystem not configured"), kind, true, nil
		}
		if _, err := fakesystem.ManagedPath(name); err != nil {
			return StructuredToolError("invalid_path", "skill name must be relative without traversal"), kind, true, nil
		}
		data, err := fs.Read(ctx, path.Join(fakesystem.SkillsDir, name))
		if err != nil {
			return StructuredToolError(mapFsError(err), err.Error()), kind, true, nil
		}
		return string(data), kind, false, nil
	case skillListToolName:
		// Hardcoded skills first: they are readonly, defined in code and
		// always present, so the listing is never empty. Workspace skills
		// follow when the fake filesystem is configured; a missing skills
		// directory lists as no workspace entries.
		lines := make([]string, 0, 4)
		for _, s := range skills.List() {
			lines = append(lines, s.Name+" (readonly)")
		}
		if fs != nil {
			entries, err := fs.List(ctx, fakesystem.SkillsDir)
			if err != nil && !errors.Is(err, fakesystem.ErrNotFound) {
				return StructuredToolError(mapFsError(err), err.Error()), kind, true, nil
			}
			for _, e := range entries {
				if source, ok := fs.(interface{ IsProjectSkill(string) bool }); ok && source.IsProjectSkill(e.Name) {
					lines = append(lines, e.Name+" (readonly, project)")
					continue
				}
				lines = append(lines, e.Name)
			}
		}
		return strings.Join(lines, "\n"), kind, false, nil
	case "skill_write":
		name, ok := stringArg(args, "name")
		if !ok || name == "" {
			return StructuredToolError("invalid_args", "name is required"), kind, true, nil
		}
		content, ok := stringArg(args, "content")
		if !ok || content == "" {
			return StructuredToolError("invalid_args", "content is required"), kind, true, nil
		}
		// Hardcoded skills are readonly: reject overwrites in code.
		if _, found := skills.Read(name); found {
			return StructuredToolError("read_only", "skill read-only: "+name), kind, true, nil
		}
		if fs == nil {
			return StructuredToolError("filesystem_error", "filesystem not configured"), kind, true, nil
		}
		if _, err := fakesystem.ManagedPath(name); err != nil {
			return StructuredToolError("invalid_path", "skill name must be relative without traversal"), kind, true, nil
		}
		namePath := path.Join(fakesystem.SkillsDir, name)
		if err := fs.Write(ctx, namePath, []byte(content)); err != nil {
			return StructuredToolError(mapFsError(err), err.Error()), kind, true, nil
		}
		return "wrote " + namePath, kind, false, nil
	case "execute":
		code, ok := stringArg(args, "code")
		if !ok {
			return StructuredToolError("invalid_args", "code is required"), kind, true, nil
		}
		language, ok := stringArg(args, "language")
		if !ok || language == "" {
			return StructuredToolError("invalid_args", "language is required"), kind, true, nil
		}
		if ce == nil {
			return StructuredToolError("code_error", "code executor not configured"), kind, true, nil
		}
		if _, isSession := ce.(CodeSession); isSession {
			result, err := ce.Exec(ctx, sprites.ExecRequest{
				Code:     code,
				Language: language,
				Timeout:  execTimeout(args),
			})
			return finishExecuteTool(result, err)
		}
		result, err := rt.meterSpriteExec(ctx, ce, func(opCtx context.Context) (sprites.ExecResult, error) {
			return ce.Exec(opCtx, sprites.ExecRequest{
				Code:     code,
				Language: language,
				Timeout:  execTimeout(args),
			})
		})
		return finishExecuteTool(result, err)
	case "exa_search":
		content, err := rt.meterExa(ctx, "exa_search", func(opCtx context.Context) (string, error) {
			return executeExaSearch(opCtx, args)
		})
		if err != nil {
			return StructuredToolError(toolErrCode(err, "exa_error"), err.Error()), kind, true, nil
		}
		return content, kind, false, nil
	case "exa_contents":
		content, err := rt.meterExa(ctx, "exa_contents", func(opCtx context.Context) (string, error) {
			return executeExaContents(opCtx, args)
		})
		if err != nil {
			return StructuredToolError(toolErrCode(err, "exa_error"), err.Error()), kind, true, nil
		}
		return content, kind, false, nil
	case "calculator":
		content, err := executeCalculator(args)
		if err != nil {
			return StructuredToolError(toolErrCode(err, "calculator_error"), err.Error()), kind, true, nil
		}
		return content, kind, false, nil
	case "convert_units":
		content, err := executeConvertUnits(args)
		if err != nil {
			return StructuredToolError(toolErrCode(err, "conversion_error"), err.Error()), kind, true, nil
		}
		return content, kind, false, nil
	default:
		return StructuredToolError("unknown_tool", "unknown tool: "+tc.Name), ToolKindServer, true, nil
	}
}

func finishExecuteTool(result sprites.ExecResult, err error) (string, string, bool, map[string]any) {
	if err != nil {
		return StructuredToolError(execToolErrorCode(err), err.Error()), ToolKindCode, true, nil
	}
	out, _ := json.Marshal(map[string]any{
		"stdout":    result.Stdout,
		"stderr":    result.Stderr,
		"exit_code": result.ExitCode,
	})
	return string(out), ToolKindCode, false, map[string]any{"sprite_ms": result.CPUMs, "sprite_ram_gb_ms": result.RAMGBMs}
}

func execToolErrorCode(err error) string {
	if code := toolErrCode(err, ""); code != "" {
		return code
	}
	if errors.Is(err, sprites.ErrNotConfigured) {
		return BillingCodeSpriteUnconfigured
	}
	return "exec_failed"
}

// mapFsError maps a fakesystem sentinel error to the compact ATP error code
// of the agent.tool.complete payload.
func mapFsError(err error) string {
	switch {
	case errors.Is(err, fakesystem.ErrNotFound):
		return "not_found"
	case errors.Is(err, fakesystem.ErrNotADirectory):
		return "not_a_directory"
	case errors.Is(err, fakesystem.ErrInvalidPath):
		return "invalid_path"
	case errors.Is(err, fakesystem.ErrReadOnly):
		return "read_only"
	default:
		return "filesystem_error"
	}
}

// stringArg extracts a string argument by key; ok is false when the key is
// absent or holds a non-string value.
func stringArg(args map[string]any, key string) (string, bool) {
	v, ok := args[key]
	if !ok {
		return "", false
	}
	s, ok := v.(string)
	return s, ok
}

// stringSliceArg extracts a string-array argument by key; ok is false when
// the key is absent, holds a non-array, or any element is not a string.
func stringSliceArg(args map[string]any, key string) ([]string, bool) {
	v, ok := args[key]
	if !ok {
		return nil, false
	}
	raw, ok := v.([]any)
	if !ok {
		return nil, false
	}
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		s, ok := item.(string)
		if !ok {
			return nil, false
		}
		out = append(out, s)
	}
	return out, true
}

// boolArg extracts a boolean argument by key, returning def when the key is
// absent or holds a non-boolean value.
func boolArg(args map[string]any, key string, def bool) bool {
	v, ok := args[key]
	if !ok {
		return def
	}
	b, ok := v.(bool)
	if !ok {
		return def
	}
	return b
}

// numberArg extracts a numeric argument by key, accepting JSON numbers
// (float64) and integer literals; ok is false for non-numeric values.
func numberArg(args map[string]any, key string) (float64, bool) {
	v, ok := args[key]
	if !ok {
		return 0, false
	}
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	}
	return 0, false
}

// intArg extracts an integer argument by key; ok is false when the key is
// absent or holds a non-integral number.
func intArg(args map[string]any, key string) (int, bool) {
	f, ok := numberArg(args, key)
	if !ok || f != math.Trunc(f) {
		return 0, false
	}
	return int(f), true
}

// hasKey reports whether args contains the key.
func hasKey(args map[string]any, key string) bool {
	_, ok := args[key]
	return ok
}

// execTimeout converts the optional "timeout" seconds argument to a
// duration; absent, zero and negative values map to 0 (the executor
// default).
func execTimeout(args map[string]any) time.Duration {
	v, ok := args["timeout"].(float64)
	if !ok || v <= 0 {
		return 0
	}
	return time.Duration(v) * time.Second
}

// joinEntries renders a directory listing as newline-joined names with a
// trailing "/" on directories; an empty listing yields "".
func joinEntries(entries []fakesystem.Entry) string {
	var sb strings.Builder
	for i, e := range entries {
		if i > 0 {
			sb.WriteByte('\n')
		}
		sb.WriteString(e.Name)
	}
	return sb.String()
}

// statText renders a FileInfo in a POSIX stat-like form.
func statText(info fakesystem.FileInfo) string {
	kind := "file"
	if info.IsDir {
		kind = "directory"
	}
	return fmt.Sprintf("  File: %s\n  Size: %d\t Type: %s\n  Modified: %s",
		info.Path, info.Size, kind, info.ModifiedAt.Format("2006-01-02 15:04:05"))
}

// readFileError renders a read error in read_file's shell style.
func readFileError(path string, err error) string {
	switch {
	case errors.Is(err, fakesystem.ErrNotADirectory):
		return fmt.Sprintf("read_file: %s: Is a directory", path)
	case errors.Is(err, fakesystem.ErrNotFound):
		return fmt.Sprintf("read_file: %s: No such file or directory", path)
	default:
		return fmt.Sprintf("read_file: %s: %v", path, err)
	}
}

// writeFileError renders a write error in write_file's shell style.
func writeFileError(path string, err error) string {
	switch {
	case errors.Is(err, fakesystem.ErrReadOnly):
		return fmt.Sprintf("write_file: %s: Read-only file system", path)
	case errors.Is(err, fakesystem.ErrNotADirectory):
		return fmt.Sprintf("write_file: cannot create '%s': Not a directory", path)
	case errors.Is(err, fakesystem.ErrNotFound):
		return fmt.Sprintf("write_file: cannot create '%s': No such file or directory", path)
	default:
		return fmt.Sprintf("write_file: %s: %v", path, err)
	}
}

// lsError renders a list error in ls's shell style.
func lsError(path string, err error) string {
	switch {
	case errors.Is(err, fakesystem.ErrNotADirectory):
		return fmt.Sprintf("ls: cannot access '%s': Not a directory", path)
	case errors.Is(err, fakesystem.ErrNotFound):
		return fmt.Sprintf("ls: cannot access '%s': No such file or directory", path)
	default:
		return fmt.Sprintf("ls: cannot access '%s': %v", path, err)
	}
}

// statError renders a stat error in stat's shell style.
func statError(path string, err error) string {
	if errors.Is(err, fakesystem.ErrNotFound) {
		return fmt.Sprintf("stat: cannot stat '%s': No such file or directory", path)
	}
	return fmt.Sprintf("stat: cannot stat '%s': %v", path, err)
}

// parsedArgsOrEmpty parses tool call arguments for the agent.tool.start
// payload, returning an empty map on invalid JSON so the event never carries
// raw provider text.
func parsedArgsOrEmpty(raw string) map[string]any {
	args, err := ParseToolArguments(raw)
	if err != nil {
		return map[string]any{}
	}
	return args
}
