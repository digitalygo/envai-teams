package clienttools

// Resolve intersects the tools an agent is authorized for
// (agent_definition.tools, converted by the caller to AuthorizedTool) with
// the tools registered on the workspace, per the permission model of
// DRC-envai-aaas-client-tools.md:
//
//   - A tool is visible only when its name is in both sets.
//   - The result keeps the order of authorized and is deduplicated by name.
//   - Authorized names without a matching registration are dropped and
//     reported in warnings (ReasonNotRegistered), without sensitive data.
//   - Registered names absent from authorized stay invisible.
//   - The resolved Definition always carries the registry metadata: the
//     caller's AuthorizedTool carries only a name, so nothing (Extras or
//     otherwise) can override description, parameters or timeout.
func Resolve(authorized []AuthorizedTool, registered []Definition) ([]Definition, []Warning) {
	byName := make(map[string]Definition, len(registered))
	for _, def := range registered {
		if def.Name == "" {
			continue
		}
		byName[def.Name] = def
	}

	resolved := make([]Definition, 0, len(authorized))
	seen := make(map[string]struct{}, len(authorized))
	var warnings []Warning
	for _, tool := range authorized {
		if tool.Name == "" {
			continue
		}
		if _, dup := seen[tool.Name]; dup {
			continue
		}
		seen[tool.Name] = struct{}{}
		def, ok := byName[tool.Name]
		if !ok {
			warnings = append(warnings, Warning{Name: tool.Name, Reason: ReasonNotRegistered})
			continue
		}
		resolved = append(resolved, def)
	}
	return resolved, warnings
}
