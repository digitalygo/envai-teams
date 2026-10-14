package protocol

import (
	"encoding/json"
	"strings"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

var legacyOnce sync.Once
var legacySchema *jsonschema.Schema

func LegacyEvent(event any) bool {
	legacyOnce.Do(func() {
		document, err := jsonschema.UnmarshalJSON(strings.NewReader(legacySchemaJSON))
		if err != nil {
			return
		}
		compiler := jsonschema.NewCompiler()
		compiler.AssertFormat()
		if err = compiler.AddResource("atp://events-v2.json", document); err != nil {
			return
		}
		legacySchema, _ = compiler.Compile("atp://events-v2.json#/$defs/Event")
	})
	if legacySchema == nil {
		return false
	}
	raw, err := json.Marshal(event)
	if err != nil {
		return false
	}
	var value any
	if err = json.Unmarshal(raw, &value); err != nil {
		return false
	}
	return legacySchema.Validate(value) == nil
}
