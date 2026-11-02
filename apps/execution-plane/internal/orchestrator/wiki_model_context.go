package orchestrator

import (
	"bytes"
	"encoding/json"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/wiki"
)

func marshalWikiModelResult(value any) (string, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.UseNumber()
	var decoded any
	if err = decoder.Decode(&decoded); err != nil {
		return "", err
	}
	projected, err := json.Marshal(projectWikiModelValue(decoded))
	if err != nil {
		return "", err
	}

	return string(projected), nil
}

func projectWikiModelValue(value any) any {
	switch current := value.(type) {
	case string:
		return wiki.ProjectModelText(current)
	case []any:
		for index := range current {
			current[index] = projectWikiModelValue(current[index])
		}
		return current
	case map[string]any:
		for key, entry := range current {
			current[key] = projectWikiModelValue(entry)
		}
		return current
	default:
		return current
	}
}
