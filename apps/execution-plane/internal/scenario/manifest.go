package scenario

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

const (
	MaxManifestBytes     = 1 << 20
	PurposeOrchestrator  = "orchestrator"
	PurposeSubagent      = "subagent"
	PurposeTitle         = "title"
	PurposeCompaction    = "compaction"
	maxManifestTextBytes = 64 << 10
)

var (
	ErrInvalid         = errors.New("invalid scenario manifest")
	manifestIdentifier = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$`)
)

type Scenario struct {
	Version int    `json:"version"`
	Name    string `json:"name,omitempty"`
	Turns   []Turn `json:"turns"`
}

type Turn struct {
	Message string `json:"message"`
	Lanes   []Lane `json:"lanes"`
}

type Lane struct {
	ID      string `json:"id"`
	Purpose string `json:"purpose"`
	Agent   string `json:"agent,omitempty"`
	Prompt  string `json:"prompt,omitempty"`
	Steps   []Step `json:"steps"`
}

type Step struct {
	Expect    *Expectation `json:"expect,omitempty"`
	Chunks    []string     `json:"chunks,omitempty"`
	ToolCalls []ToolCall   `json:"tool_calls,omitempty"`
	Error     *ScriptError `json:"error,omitempty"`
	DelayMS   int          `json:"delay_ms,omitempty"`
	WaitFor   string       `json:"wait_for,omitempty"`
}

type Expectation struct {
	Model    string               `json:"model,omitempty"`
	Tools    []string             `json:"tools,omitempty"`
	Messages []MessageExpectation `json:"messages,omitempty"`
}

type MessageExpectation struct {
	Role       string  `json:"role,omitempty"`
	ToolCallID string  `json:"tool_call_id,omitempty"`
	Contains   *string `json:"contains,omitempty"`
	Equals     *string `json:"equals,omitempty"`
}

type ToolCall struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

type ScriptError struct {
	Status  int    `json:"status"`
	Message string `json:"message"`
}

func Parse(raw []byte) (Scenario, error) {
	if len(raw) == 0 || len(raw) > MaxManifestBytes || !utf8.Valid(raw) {
		return Scenario{}, invalidManifest("manifest", "must be nonempty UTF-8 and at most 1 MiB")
	}
	trimmed := bytes.TrimSpace(raw)
	isJSON := len(trimmed) > 0 && (trimmed[0] == '{' || trimmed[0] == '[')
	if isJSON && !json.Valid(trimmed) {
		return Scenario{}, invalidManifest("manifest", "malformed JSON")
	}
	value, err := decodeManifestDocument(raw)
	if err != nil {
		return Scenario{}, err
	}
	if isJSON {
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.UseNumber()
		if err := decoder.Decode(&value); err != nil {
			return Scenario{}, invalidManifest("manifest", "malformed JSON")
		}
	}
	if err := validateManifestShape(value, reflect.TypeFor[Scenario](), "manifest"); err != nil {
		return Scenario{}, err
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return Scenario{}, invalidManifest("manifest", "contains a non-JSON scalar")
	}
	var scenario Scenario
	if err := json.Unmarshal(encoded, &scenario); err != nil {
		return Scenario{}, invalidManifest("manifest", "cannot decode fields")
	}
	if err := Validate(scenario); err != nil {
		return Scenario{}, err
	}
	return scenario, nil
}

func decodeManifestDocument(raw []byte) (any, error) {
	decoder := yaml.NewDecoder(bytes.NewReader(raw))
	var document yaml.Node
	if err := decoder.Decode(&document); err != nil || len(document.Content) != 1 {
		return nil, invalidManifest("manifest", "malformed or empty document")
	}
	var trailing yaml.Node
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return nil, invalidManifest("manifest", "trailing content or multiple documents")
	}
	return manifestNodeValue(document.Content[0], 0)
}

func manifestNodeValue(node *yaml.Node, depth int) (any, error) {
	if depth > 64 || node.Anchor != "" || node.Kind == yaml.AliasNode || node.Style&yaml.TaggedStyle != 0 {
		return nil, invalidManifest("manifest", "aliases, anchors, explicit tags, or excessive nesting")
	}
	switch node.Kind {
	case yaml.MappingNode:
		object := make(map[string]any, len(node.Content)/2)
		for i := 0; i < len(node.Content); i += 2 {
			key := node.Content[i]
			if key.Kind != yaml.ScalarNode || key.Tag != "!!str" || key.Anchor != "" || key.Style&yaml.TaggedStyle != 0 {
				return nil, invalidManifest("manifest", "object keys must be strings")
			}
			if _, exists := object[key.Value]; exists {
				return nil, invalidManifest("manifest", "duplicate object key")
			}
			value, err := manifestNodeValue(node.Content[i+1], depth+1)
			if err != nil {
				return nil, err
			}
			object[key.Value] = value
		}
		return object, nil
	case yaml.SequenceNode:
		array := make([]any, len(node.Content))
		for i, child := range node.Content {
			value, err := manifestNodeValue(child, depth+1)
			if err != nil {
				return nil, err
			}
			array[i] = value
		}
		return array, nil
	case yaml.ScalarNode:
		switch node.Tag {
		case "!!str":
			return node.Value, nil
		case "!!null":
			return nil, nil
		case "!!bool":
			return strings.EqualFold(node.Value, "true"), nil
		case "!!int", "!!float":
			if !json.Valid([]byte(node.Value)) {
				return nil, invalidManifest("manifest", "numbers must use JSON decimal notation")
			}
			return json.Number(node.Value), nil
		}
	}
	return nil, invalidManifest("manifest", "unsupported YAML value")
}

func validateManifestShape(value any, expected reflect.Type, path string) error {
	if value == nil {
		return invalidManifest(path, "null is not allowed")
	}
	if expected.Kind() == reflect.Pointer {
		return validateManifestShape(value, expected.Elem(), path)
	}
	if expected == reflect.TypeFor[json.RawMessage]() {
		if _, ok := value.(map[string]any); !ok {
			return invalidManifest(path, "must be an object")
		}
		return nil
	}
	switch expected.Kind() {
	case reflect.Struct:
		object, ok := value.(map[string]any)
		if !ok {
			return invalidManifest(path, "must be an object")
		}
		fields := make(map[string]bool, expected.NumField())
		for i := 0; i < expected.NumField(); i++ {
			field := expected.Field(i)
			name, optional, _ := strings.Cut(field.Tag.Get("json"), ",")
			fields[name] = true
			child, exists := object[name]
			if !exists {
				if optional != "omitempty" {
					return invalidManifest(path+"."+name, "is required")
				}
				continue
			}
			if err := validateManifestShape(child, field.Type, path+"."+name); err != nil {
				return err
			}
		}
		for key := range object {
			if !fields[key] {
				return invalidManifest(path, "contains an unknown field")
			}
		}
	case reflect.Slice:
		array, ok := value.([]any)
		if !ok {
			return invalidManifest(path, "must be an array")
		}
		for i, child := range array {
			if err := validateManifestShape(child, expected.Elem(), fmt.Sprintf("%s[%d]", path, i)); err != nil {
				return err
			}
		}
	case reflect.String:
		if _, ok := value.(string); !ok {
			return invalidManifest(path, "must be a string")
		}
	case reflect.Int:
		number, ok := value.(json.Number)
		if !ok {
			return invalidManifest(path, "must be an integer")
		}
		if _, err := strconv.Atoi(number.String()); err != nil {
			return invalidManifest(path, "must be an integer in range")
		}
	}
	return nil
}

func Validate(scenario Scenario) error {
	if scenario.Version != 1 {
		return invalidManifest("version", "must be 1")
	}
	if err := validateManifestText("name", scenario.Name, 256, false); err != nil {
		return err
	}
	if len(scenario.Turns) == 0 || len(scenario.Turns) > 32 {
		return invalidManifest("turns", "must contain 1 to 32 turns")
	}
	steps, contentBytes := 0, len(scenario.Name)
	for turnIndex, turn := range scenario.Turns {
		path := fmt.Sprintf("turns[%d]", turnIndex)
		if err := validateManifestText(path+".message", turn.Message, maxManifestTextBytes, true); err != nil {
			return err
		}
		if len(turn.Lanes) == 0 || len(turn.Lanes) > 32 {
			return invalidManifest(path+".lanes", "must contain 1 to 32 lanes")
		}
		contentBytes += len(turn.Message)
		ids, toolIDs := make(map[string]bool), make(map[string]bool)
		parents := 0
		for laneIndex, lane := range turn.Lanes {
			lanePath := fmt.Sprintf("%s.lanes[%d]", path, laneIndex)
			if err := validateManifestLane(lane, lanePath); err != nil {
				return err
			}
			if ids[lane.ID] {
				return invalidManifest(lanePath+".id", "duplicate lane ID")
			}
			ids[lane.ID] = true
			contentBytes += len(lane.ID) + len(lane.Purpose) + len(lane.Agent) + len(lane.Prompt)
			if lane.Purpose == PurposeOrchestrator {
				parents++
			}
			for _, previous := range turn.Lanes[:laneIndex] {
				if lane.Purpose == previous.Purpose && manifestSelectorsOverlap(lane.Agent, previous.Agent) && manifestSelectorsOverlap(lane.Prompt, previous.Prompt) {
					return invalidManifest(lanePath, "lane selectors overlap")
				}
			}
			steps += len(lane.Steps)
			if steps > 1024 {
				return invalidManifest("turns", "must contain at most 1024 steps in total")
			}
			for stepIndex, step := range lane.Steps {
				if err := validateManifestStep(step, fmt.Sprintf("%s.steps[%d]", lanePath, stepIndex), toolIDs, &contentBytes); err != nil {
					return err
				}
			}
		}
		if parents != 1 {
			return invalidManifest(path+".lanes", "must contain exactly one orchestrator lane")
		}
	}
	encoded, err := json.Marshal(scenario)
	if err != nil || len(encoded) > MaxManifestBytes {
		return invalidManifest("manifest", "encoded manifest must be at most 1 MiB")
	}
	return nil
}

func validateManifestLane(lane Lane, path string) error {
	if !manifestIdentifier.MatchString(lane.ID) {
		return invalidManifest(path+".id", "must be a bounded identifier")
	}
	switch lane.Purpose {
	case PurposeOrchestrator, PurposeSubagent, PurposeTitle, PurposeCompaction:
	default:
		return invalidManifest(path+".purpose", "unsupported purpose")
	}
	if err := validateManifestText(path+".agent", lane.Agent, 128, false); err != nil {
		return err
	}
	if err := validateManifestText(path+".prompt", lane.Prompt, maxManifestTextBytes, false); err != nil {
		return err
	}
	if len(lane.Steps) == 0 || len(lane.Steps) > 128 {
		return invalidManifest(path+".steps", "must contain 1 to 128 steps")
	}
	return nil
}

func validateManifestStep(step Step, path string, toolIDs map[string]bool, contentBytes *int) error {
	if step.DelayMS < 0 || step.DelayMS > 60000 {
		return invalidManifest(path+".delay_ms", "must be between 0 and 60000")
	}
	if step.WaitFor != "" && !manifestIdentifier.MatchString(step.WaitFor) {
		return invalidManifest(path+".wait_for", "must be a bounded identifier")
	}
	if len(step.Chunks) > 128 || len(step.ToolCalls) > 128 {
		return invalidManifest(path, "must contain at most 128 chunks and 128 tool calls")
	}
	*contentBytes += len(step.WaitFor)
	for _, chunk := range step.Chunks {
		if err := validateManifestText(path+".chunks", chunk, maxManifestTextBytes, false); err != nil {
			return err
		}
		*contentBytes += len(chunk)
	}
	for _, call := range step.ToolCalls {
		if !manifestIdentifier.MatchString(call.ID) || !manifestIdentifier.MatchString(call.Name) {
			return invalidManifest(path+".tool_calls", "IDs and names must be bounded identifiers")
		}
		if toolIDs[call.ID] {
			return invalidManifest(path+".tool_calls", "duplicate tool call ID")
		}
		toolIDs[call.ID] = true
		if len(call.Arguments) > maxManifestTextBytes || !utf8.Valid(call.Arguments) || !json.Valid(call.Arguments) {
			return invalidManifest(path+".tool_calls.arguments", "must be a JSON object of at most 64 KiB")
		}
		arguments, err := decodeManifestDocument(call.Arguments)
		if err != nil {
			return err
		}
		if _, ok := arguments.(map[string]any); !ok {
			return invalidManifest(path+".tool_calls.arguments", "must be an object")
		}
		*contentBytes += len(call.Arguments) + len(call.ID) + len(call.Name)
	}
	if step.Error != nil {
		if step.Error.Status < 400 || step.Error.Status > 599 {
			return invalidManifest(path+".error.status", "must be between 400 and 599")
		}
		if err := validateManifestText(path+".error.message", step.Error.Message, 4096, true); err != nil {
			return err
		}
		*contentBytes += len(step.Error.Message)
	}
	if step.Expect != nil {
		if err := validateManifestExpectation(*step.Expect, path+".expect", contentBytes); err != nil {
			return err
		}
	}
	if *contentBytes > MaxManifestBytes {
		return invalidManifest("manifest", "aggregate text and output must be at most 1 MiB")
	}
	return nil
}

func validateManifestExpectation(expect Expectation, path string, contentBytes *int) error {
	if err := validateManifestText(path+".model", expect.Model, 256, false); err != nil {
		return err
	}
	if len(expect.Tools) > 128 || len(expect.Messages) > 128 {
		return invalidManifest(path, "must contain at most 128 tools and 128 messages")
	}
	*contentBytes += len(expect.Model)
	tools := make(map[string]bool)
	for _, tool := range expect.Tools {
		if !manifestIdentifier.MatchString(tool) || tools[tool] {
			return invalidManifest(path+".tools", "must contain unique bounded tool names")
		}
		tools[tool] = true
		*contentBytes += len(tool)
	}
	for _, message := range expect.Messages {
		switch message.Role {
		case "", "system", "user", "assistant", "tool":
		default:
			return invalidManifest(path+".messages.role", "unsupported message role")
		}
		if message.ToolCallID != "" && !manifestIdentifier.MatchString(message.ToolCallID) {
			return invalidManifest(path+".messages.tool_call_id", "must be a bounded identifier")
		}
		if message.Contains != nil && message.Equals != nil {
			return invalidManifest(path+".messages", "contains and equals are mutually exclusive")
		}
		if message.Role == "" && message.ToolCallID == "" && message.Contains == nil && message.Equals == nil {
			return invalidManifest(path+".messages", "must contain a matcher")
		}
		*contentBytes += len(message.Role) + len(message.ToolCallID)
		for _, content := range []*string{message.Contains, message.Equals} {
			if content != nil {
				if err := validateManifestText(path+".messages", *content, maxManifestTextBytes, false); err != nil {
					return err
				}
				*contentBytes += len(*content)
			}
		}
	}
	return nil
}

func validateManifestText(path, value string, limit int, required bool) error {
	if !utf8.ValidString(value) || len(value) > limit || strings.ContainsRune(value, '\x00') || (required && strings.TrimSpace(value) == "") {
		return invalidManifest(path, "text is empty, invalid, or too long")
	}
	return nil
}

func manifestSelectorsOverlap(first, second string) bool {
	return first == "" || second == "" || first == second
}

func invalidManifest(path, message string) error {
	return fmt.Errorf("%w: %s: %s", ErrInvalid, path, message)
}
