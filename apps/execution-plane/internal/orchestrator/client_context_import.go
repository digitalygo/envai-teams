package orchestrator

import "regexp"

var clientContextImportAlias = regexp.MustCompile(`^pi_[0-9a-f]{40}$`)

func SupportsClientContextImport(team TeamDefinition) bool {
	root := team.Orchestrator
	if len(team.Members) != 0 || root.Mode != ModePrimary || len(root.ToolsEnabled) != 0 || root.CanWriteKnowledge || root.CanWriteSkills {
		return false
	}
	for _, name := range []string{"read", "list", "stat", "write", "write_skills", "delete_file", "execute", "calculator", "websearch", "webfetch", "unit_converter", "generate_image", "register_artifact", "cron", "set_chat_title"} {
		value, ok := root.Permissions[name]
		if !ok || value {
			return false
		}
	}
	for _, allowed := range root.Permissions {
		if allowed {
			return false
		}
	}
	for _, spec := range root.ExternalToolsEnabled {
		if !clientContextImportAlias.MatchString(spec.Name) {
			return false
		}
	}
	return true
}
