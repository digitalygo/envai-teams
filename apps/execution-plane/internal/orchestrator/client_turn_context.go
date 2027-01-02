package orchestrator

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
)

const ClientTurnContextConfigKey = "client_turn_context_v1"

var ErrClientTurnContext = errors.New("invalid or unauthorized client turn context")
var clientTurnToolName = regexp.MustCompile("^[A-Za-z0-9_-]{1,64}$")

type ClientTurnTool struct {
	Name           string          `json:"name"`
	Description    string          `json:"description"`
	Parameters     json.RawMessage `json:"parameters"`
	TimeoutSeconds *int            `json:"timeout_seconds,omitempty"`
}

type ClientTurnContext struct {
	SystemPrompt string           `json:"system_prompt"`
	Tools        []ClientTurnTool `json:"tools"`
	digest       string
}

func (c *ClientTurnContext) Digest() string {
	if c == nil {
		return ""
	}
	return c.digest
}

func DecodeClientTurnContext(raw []byte) (*ClientTurnContext, error) {
	if len(raw) == 0 || len(raw) > 768<<10 {
		return nil, ErrClientTurnContext
	}
	canonical, err := clienttools.CanonicalizeJSON(raw)
	if err != nil {
		return nil, ErrClientTurnContext
	}
	var value ClientTurnContext
	d := json.NewDecoder(bytes.NewReader(canonical))
	d.DisallowUnknownFields()
	if err := d.Decode(&value); err != nil || value.Tools == nil || len(value.Tools) > 128 || len(value.SystemPrompt) > 512<<10 {
		return nil, ErrClientTurnContext
	}
	normalized, err := json.Marshal(value)
	if err != nil {
		return nil, ErrClientTurnContext
	}
	normalized, err = clienttools.CanonicalizeJSON(normalized)
	if err != nil || !bytes.Equal(normalized, canonical) {
		return nil, ErrClientTurnContext
	}
	seen := make(map[string]bool)
	for _, tool := range value.Tools {
		if !clientTurnToolName.MatchString(tool.Name) || reservedTool(tool.Name) || seen[tool.Name] || len(tool.Description) > 16384 || len(tool.Parameters) > 128<<10 || tool.TimeoutSeconds != nil && (*tool.TimeoutSeconds < 1 || *tool.TimeoutSeconds > 600) {
			return nil, ErrClientTurnContext
		}
		seen[tool.Name] = true
		var schema map[string]any
		if json.Unmarshal(tool.Parameters, &schema) != nil || schema["type"] != "object" {
			return nil, ErrClientTurnContext
		}
	}
	sum := sha256.Sum256(canonical)
	value.digest = hex.EncodeToString(sum[:])
	return &value, nil
}

func (c *ClientTurnContext) definitions() []clienttools.Definition {
	defs := make([]clienttools.Definition, 0, len(c.Tools))
	for _, tool := range c.Tools {
		t := clienttools.DefaultTimeout
		if tool.TimeoutSeconds != nil {
			t = clienttools.TimeoutFromSeconds(*tool.TimeoutSeconds)
		}
		defs = append(defs, clienttools.Definition{Name: tool.Name, Description: tool.Description, Parameters: bytes.Clone(tool.Parameters), Timeout: t})
	}
	return defs
}

type clientTurnContextKey struct{}

func WithClientTurnContext(ctx context.Context, value *ClientTurnContext) context.Context {
	if value == nil {
		return ctx
	}
	return context.WithValue(ctx, clientTurnContextKey{}, value)
}

func ClientTurnContextFromContext(ctx context.Context) *ClientTurnContext {
	value, _ := ctx.Value(clientTurnContextKey{}).(*ClientTurnContext)
	return value
}

func ValidateClientTurnContext(team TeamDefinition, value *ClientTurnContext) error {
	root := team.Orchestrator
	marker, present := root.Config[ClientTurnContextConfigKey]
	if !present && value == nil {
		return nil
	}
	if marker != true || len(root.Config) != 1 || value == nil || value.Digest() == "" || root.SystemPrompt != "" || root.Model != "" || len(root.ExternalToolsEnabled) != 0 || !SupportsClientContextImport(team) {
		return ErrClientTurnContext
	}
	return nil
}
