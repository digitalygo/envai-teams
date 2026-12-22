package orchestrator

import (
	"encoding/json"
	"regexp"
	"strings"
)

// Only retain the provider label, never the full routing metadata or candidate list.
var servingProviderLabel = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 .&'()_-]{0,79}$`)

func selectedServingProvider(raw json.RawMessage) string {
	if len(raw) == 0 || len(raw) > 64<<10 {
		return ""
	}
	var routing struct {
		Endpoints struct {
			Available []struct {
				Provider string `json:"provider"`
				Selected bool   `json:"selected"`
			} `json:"available"`
		} `json:"endpoints"`
	}
	if json.Unmarshal(raw, &routing) != nil {
		return ""
	}
	var chosen string
	for _, endpoint := range routing.Endpoints.Available {
		if !endpoint.Selected {
			continue
		}
		name := strings.TrimSpace(endpoint.Provider)
		folded := strings.NewReplacer(" ", "", "-", "", "_", "", ".", "").Replace(strings.ToLower(name))
		if chosen != "" || !servingProviderLabel.MatchString(name) || strings.Contains(folded, "openrouter") {
			return ""
		}
		chosen = name
	}
	return chosen
}
