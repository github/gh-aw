package workqueue

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/github/gh-aw/pkg/workqueue/protocol"
	"slices"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

var (
	memorySchemaTypes    = []string{"object", "array", "string", "number", "integer", "boolean", "null"}
	memorySchemaOptional = []string{"description", "properties", "required", "additionalProperties", "items", "enum", "minimum", "maximum", "minLength", "maxLength", "minItems", "maxItems"}
)

// ValidateMemorySchema checks an encoded declarative memory schema.
func ValidateMemorySchema(data []byte) error {
	schema, err := protocol.DecodeStrict(data)
	if err != nil {
		return err
	}
	_, err = compileMemorySchema(schema)
	return err
}

// compileMemorySchema compiles a bounded object schema of the declarative
// JSON-schema subset of memory.
func compileMemorySchema(value any) (*jsonschema.Schema, error) {
	if err := validateMemorySchema(value, 0); err != nil {
		return nil, err
	}
	encoded, err := protocol.MarshalJSON(value)
	if err != nil {
		return nil, err
	}
	if schema, _ := value.(object); schema["type"] != "object" || len(encoded) > 16384 {
		return nil, protocol.PlainError("Memory requires a bounded object schema")
	}
	compiler := jsonschema.NewCompiler()
	compiler.DefaultDraft(jsonschema.Draft2020)
	if err := compiler.AddResource("inmem://memory.json", value); err != nil {
		return nil, protocol.PlainError("Memory schema is invalid: " + err.Error())
	}
	compiled, err := compiler.Compile("inmem://memory.json")
	if err != nil {
		return nil, protocol.PlainError("Memory schema is invalid: " + err.Error())
	}
	return compiled, nil
}

// validateMemorySchema checks the declarative JSON-schema subset of memory.
func validateMemorySchema(value any, depth int) error {
	if depth > 16 {
		return protocol.PlainError("Memory schema exceeds 16 nested schemas")
	}
	schema, err := protocol.Closed(value, []string{"type"}, memorySchemaOptional, "declarative memory schema", "ledger_invalid")
	if err != nil {
		return err
	}
	if kind, _ := schema["type"].(string); !slices.Contains(memorySchemaTypes, kind) {
		return protocol.PlainError("Memory schema requires one supported type")
	}
	if description, ok := schema["description"]; ok {
		if _, ok := description.(string); !ok {
			return protocol.PlainError("Memory schema description must be a string")
		}
	}
	if additional, ok := schema["additionalProperties"]; ok {
		if _, ok := additional.(bool); !ok {
			return protocol.PlainError("Memory additionalProperties must be boolean")
		}
	}
	if properties, ok := schema["properties"]; ok {
		record, ok := properties.(object)
		if !ok {
			return protocol.PlainError("Memory properties must be an object")
		}
		for _, key := range sliceutil.SortedKeys(record) {
			if err := validateMemorySchema(record[key], depth+1); err != nil {
				return err
			}
		}
	}
	if items, ok := schema["items"]; ok {
		if err := validateMemorySchema(items, depth+1); err != nil {
			return err
		}
	}
	if required, ok := schema["required"]; ok {
		list, ok := required.([]any)
		seen := []string{}
		for _, key := range list {
			text, isText := key.(string)
			if !isText || slices.Contains(seen, text) {
				ok = false
			}
			seen = append(seen, text)
		}
		if !ok {
			return protocol.PlainError("Memory required must contain unique property names")
		}
	}
	for _, key := range []string{"minLength", "maxLength", "minItems", "maxItems"} {
		if bound, ok := schema[key]; ok {
			number, isNumber := protocol.SafeInteger(bound)
			if !isNumber || number < 0 {
				return protocol.PlainError("Memory length bounds must be nonnegative integers")
			}
		}
	}
	for _, key := range []string{"minimum", "maximum"} {
		if bound, ok := schema[key]; ok {
			if _, isNumber := protocol.SafeInteger(bound); !isNumber {
				return protocol.PlainError("Memory numeric bounds must be safe integers")
			}
		}
	}
	if choices, ok := schema["enum"]; ok {
		list, ok := choices.([]any)
		if !ok || len(list) == 0 || slices.ContainsFunc(list, func(choice any) bool {
			switch choice.(type) {
			case nil, string, bool, json.Number:
				return false
			}
			return true
		}) {
			return protocol.PlainError("Memory enum requires scalar choices")
		}
		seen := []string{}
		for _, choice := range list {
			key := fmt.Sprintf("%T:%v", choice, choice)
			if number, ok := protocol.SafeInteger(choice); ok {
				key = "number:" + strconv.FormatInt(number, 10)
			}
			if slices.Contains(seen, key) {
				return protocol.PlainError("Memory enum choices must be unique")
			}
			seen = append(seen, key)
		}
	}
	return nil
}

// validateMemoryValue checks memory against its compiled schema. The error
// names the least failing location and keyword, never instance values.
func validateMemoryValue(value any, schema *jsonschema.Schema) error {
	err := schema.Validate(value)
	var validation *jsonschema.ValidationError
	if !errors.As(err, &validation) {
		return err
	}
	return protocol.PlainError(memoryViolation(validation))
}

func memoryViolation(err *jsonschema.ValidationError) string {
	if len(err.Causes) == 0 {
		keyword := "schema"
		if path := err.ErrorKind.KeywordPath(); len(path) > 0 {
			keyword = path[0]
		}
		return strings.Join(append([]string{"memory"}, err.InstanceLocation...), "/") + ": violates " + keyword
	}
	least := ""
	for _, cause := range err.Causes {
		if message := memoryViolation(cause); least == "" || message < least {
			least = message
		}
	}
	return least
}
