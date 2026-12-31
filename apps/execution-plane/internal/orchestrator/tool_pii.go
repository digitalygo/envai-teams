package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
	"github.com/santhosh-tekuri/jsonschema/v6"
	"regexp"
	"unicode/utf8"
)

type toolPIIKey struct{}

func WithToolPIIFields(ctx context.Context, fields map[string]clienttools.PIISelection) context.Context {
	return context.WithValue(ctx, toolPIIKey{}, fields)
}
func toolPIISelection(ctx context.Context, name string) clienttools.PIISelection {
	fields, _ := ctx.Value(toolPIIKey{}).(map[string]clienttools.PIISelection)
	return fields[name]
}

var toolPolicyNamePattern = regexp.MustCompile("^[a-zA-Z0-9_-]{1,255}$")

func validateToolPolicyName(name string) (string, error) {
	if !toolPolicyNamePattern.MatchString(name) {
		return "malformed_tool_name", pii.ErrUnsupportedJSON
	}
	return "", nil
}

type toolPIIBinding struct {
	policy                              clienttools.PIIPolicy
	selected                            clienttools.PIISelection
	dispatch                            string
	client                              bool
	projectID, turnID, callID, toolName string
	correlation                         *clientToolCorrelation
	digest                              [32]byte
}

func (c ToolCall) piiSelection() clienttools.PIISelection {
	if c.piiBinding != nil {
		return c.piiBinding.selected
	}
	return clienttools.PIISelection{}
}

func ToolPIIFieldsFromContext(ctx context.Context) map[string]clienttools.PIISelection {
	fields, _ := ctx.Value(toolPIIKey{}).(map[string]clienttools.PIISelection)
	return fields
}
func validateToolPIISelections(defs []clienttools.Definition, fields map[string]clienttools.PIISelection) error {
	for name, selected := range fields {
		found := false
		for _, def := range defs {
			if def.Name == name {
				found = true
				if err := def.PII.Input.ValidateSelection(selected.Input); err != nil {
					return err
				}
				if err := def.PII.Output.ValidateSelection(selected.Output); err != nil {
					return err
				}
				break
			}
		}
		if !found {
			return clienttools.ErrInvalidPIIPolicy
		}
	}
	return nil
}
func (rt *Runtime) ValidateToolPIIFields(ctx context.Context, project, workspace, chat string, fields map[string]clienttools.PIISelection) error {
	defs, err := rt.loadClientTools(ctx, project)
	if err != nil {
		return err
	}
	team, err := rt.resolver.ResolveTeam(ctx, project, workspace, chat)
	if err != nil {
		return err
	}
	visible, _ := resolveClientTools(team.Orchestrator.ExternalToolsEnabled, defs)
	for _, m := range team.Subagents() {
		delegated, _ := resolveClientTools(m.Agent.ExternalToolsEnabled, defs)
		visible = append(visible, delegated...)
	}
	return validateToolPIISelections(visible, fields)
}

func validateToolPolicyCorrelation(id string) (string, error) {
	if !utf8.ValidString(id) {
		return "malformed_tool_call_id", pii.ErrInvalidText
	}
	if !delegationProviderCallIDPattern.MatchString(id) {
		return "malformed_tool_call_id", pii.ErrUnsupportedJSON
	}
	return "", nil
}

func projectServerToolOutput(ctx context.Context, st *turnState, call ToolCall, content string, failed bool) (string, bool) {
	if st.req.PrivacyTurn == nil || call.piiBinding == nil || len(call.piiBinding.policy.Output) == 0 {
		return content, failed
	}
	output, err := call.piiBinding.policy.Output.Apply(content, call.piiBinding.selected.Output, func(value string) (string, error) { return protectText(ctx, st.req.PrivacyTurn, value) })
	if err != nil {
		st.failPrivacy()
		return StructuredToolError("pii_protection_failed", "privacy protection failed"), true
	}
	return output, failed
}

func validateToolPolicyArguments(tool Tool, value any) error {
	if len(tool.Parameters) == 0 {
		return nil
	}
	compiler := jsonschema.NewCompiler()
	compiler.UseLoader(denyToolSchemaLoader{})
	raw, err := json.Marshal(tool.Parameters)
	if err != nil {
		return pii.ErrUnsupportedJSON
	}
	var schema any
	if err = json.Unmarshal(raw, &schema); err != nil {
		return pii.ErrUnsupportedJSON
	}
	if err = compiler.AddResource("urn:envai:tool", schema); err != nil {
		return pii.ErrUnsupportedJSON
	}
	compiled, err := compiler.Compile("urn:envai:tool")
	if err != nil {
		return pii.ErrUnsupportedJSON
	}
	if err = compiled.Validate(value); err != nil {
		return pii.ErrUnsupportedJSON
	}
	return nil
}

type denyToolSchemaLoader struct{}

func (denyToolSchemaLoader) Load(string) (any, error) { return nil, pii.ErrUnsupportedJSON }

var errClientPIIBinding = errors.New("client PII dispatch binding rejected")

func (c ToolCall) authorizedClientPIIDispatch(turn *pii.Turn) (ToolCall, error) {
	binding := c.piiBinding
	if binding == nil || !binding.client || binding.dispatch == "" {
		return c, nil
	}
	if turn == nil || !binding.correlation.valid(turn, c.ID) || binding.correlation.toolName != c.Name || binding.projectID != turn.Scope().ProjectID || binding.turnID != turn.Claim().TurnID || binding.callID != c.ID || binding.toolName != c.Name || binding.digest != approvedArgumentsDigest(c.Arguments) {
		return ToolCall{}, errors.Join(errClientPIIBinding, pii.ErrUnsupportedJSON)
	}
	raw, err := binding.policy.Input.Apply(binding.dispatch, binding.selected.Input, turn.ResolveLocal)
	if err != nil {
		return ToolCall{}, err
	}
	c.Arguments = raw
	return c, nil
}

func bindClientToolPIIPolicy(def clienttools.Definition, call ToolCall, turn *pii.Turn) clienttools.Definition {
	def.PIISelected = call.piiSelection()
	if turn != nil {
		def.PIIProtect = func(ctx context.Context, value string) (string, error) { return protectText(ctx, turn, value) }
		def.PIIValidate = func(value string) error { return pii.ValidatePlaceholderReferences(value, turn.Dictionary()) }
	}
	return def
}
