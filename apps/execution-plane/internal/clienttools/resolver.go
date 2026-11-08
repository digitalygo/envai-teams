package clienttools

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
