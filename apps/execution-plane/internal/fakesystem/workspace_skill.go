package fakesystem

import (
	"bytes"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

var ErrSkillDescriptionRequired = errors.New("skill files must start with YAML frontmatter containing a non-blank description")

func WorkspaceSkillTitle(p string) (string, bool) {
	clean, err := normalizePath(p)
	if err != nil {
		return "", false
	}
	relative, ok := strings.CutPrefix(clean, SkillsDir+"/")
	if !ok {
		return "", false
	}
	title, child, bundle := strings.Cut(relative, "/")
	return title, !bundle || child == "SKILL.md"
}

func ValidateWorkspaceSkillWrite(p string, data []byte) error {
	if _, isSkill := WorkspaceSkillTitle(p); !isSkill {
		return nil
	}
	if !utf8.Valid(data) || bytes.ContainsRune(data, 0) {
		return ErrSkillDescriptionRequired
	}
	header, ok := skillFrontmatter(data)
	if !ok {
		return ErrSkillDescriptionRequired
	}
	var document yaml.Node
	if yaml.Unmarshal(header, &document) != nil || len(document.Content) != 1 || !ordinarySkillYAML(document.Content[0]) {
		return ErrSkillDescriptionRequired
	}
	var metadata map[string]yaml.Node
	if document.Content[0].Kind != yaml.MappingNode || document.Decode(&metadata) != nil {
		return ErrSkillDescriptionRequired
	}
	description := metadata["description"]
	if description.Kind != yaml.ScalarNode || description.Tag != "!!str" || !ValidSkillDescription(description.Value) {
		return ErrSkillDescriptionRequired
	}
	return nil
}

func ValidSkillDescription(description string) bool {
	return utf8.ValidString(description) && !strings.ContainsRune(description, 0) &&
		utf8.RuneCountInString(description) <= 65535 &&
		strings.IndexFunc(description, func(r rune) bool {
			return !unicode.IsSpace(r) && !unicode.IsControl(r) && !unicode.Is(unicode.Cf, r)
		}) >= 0
}

func skillFrontmatter(data []byte) ([]byte, bool) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	first, rest, ended := bytes.Cut(data, []byte("\n"))
	if !ended || !frontmatterDelimiter(first) {
		return nil, false
	}

	header := rest
	offset := 0
	for len(rest) > 0 && offset <= 8192 {
		line, next, _ := bytes.Cut(rest, []byte("\n"))
		if frontmatterDelimiter(line) {
			return header[:offset], true
		}
		offset += len(line) + 1
		rest = next
	}
	return nil, false
}

func frontmatterDelimiter(line []byte) bool {
	return bytes.Equal(bytes.TrimRight(bytes.TrimSuffix(line, []byte("\r")), " \t"), []byte("---"))
}

func ordinarySkillYAML(node *yaml.Node) bool {
	if node.Kind == yaml.AliasNode || (node.Tag != "" && !strings.HasPrefix(node.Tag, "!!")) {
		return false
	}
	for _, child := range node.Content {
		if !ordinarySkillYAML(child) {
			return false
		}
	}
	return true
}
