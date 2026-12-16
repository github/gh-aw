package model

import (
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/sliceutil"
	yaml "github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/ast"
	"github.com/goccy/go-yaml/token"
)

var yamlLog = logger.New("workflow:yaml")

// OrderMapFields converts a map to yaml.MapSlice with fields in a specific order.
//
// yaml.MapSlice is a slice of key-value pairs that preserves insertion order during
// YAML marshaling. This function creates a MapSlice from a regular Go map, ensuring
// fields appear in a deterministic order.
//
// The ordering strategy is:
//  1. Priority fields are added first, in the exact order specified
//  2. Remaining fields are added alphabetically
//
// This function is useful when you need the MapSlice structure directly (e.g., for
// nested structures or when you need to add more items to the slice). For simple
// marshaling to YAML bytes, use MarshalWithFieldOrder instead.
//
// Parameters:
//   - data: A map of field names to values to order
//   - priorityFields: Field names that should appear first, in order. If empty,
//     all fields are sorted alphabetically.
//
// Returns:
//   - A yaml.MapSlice with fields in the specified order
//
// Example use case - Ordering job step fields:
//
//	step := map[string]any{
//	    "env": map[string]string{"FOO": "bar"},
//	    "name": "Build project",
//	    "run": "make build",
//	}
//	// Order step fields: name, run, env (conventional GitHub Actions order)
//	orderedStep := OrderMapFields(step, []string{"name", "id", "if", "uses", "run", "with", "env"})
//	// orderedStep will have: name, run, env (only fields that exist)
//
// Example use case - Alphabetical ordering:
//
//	permissions := map[string]any{
//	    "issues": "write",
//	    "contents": "read",
//	    "pull-requests": "write",
//	}
//	// Order alphabetically by passing empty priority list
//	orderedPerms := OrderMapFields(permissions, []string{})
//	// orderedPerms will have: contents, issues, pull-requests
func OrderMapFields(data map[string]any, priorityFields []string) yaml.MapSlice {
	yamlLog.Printf("Ordering map fields: total=%d, priority=%d", len(data), len(priorityFields))

	var orderedData yaml.MapSlice

	// Phase 1: Add priority fields in the specified order
	// This ensures important fields like "name", "on", "jobs" appear first
	for _, fieldName := range priorityFields {
		if value, exists := data[fieldName]; exists {
			orderedData = append(orderedData, yaml.MapItem{Key: fieldName, Value: PrepareNestedMapValueForYAML(fieldName, value)})
		}
	}

	// Phase 2: Collect remaining fields (those not in priority list)
	var remainingKeys []string
	for key := range data {
		// Skip if it's already been added as a priority field
		isPriority := slices.Contains(priorityFields, key)
		if !isPriority {
			remainingKeys = append(remainingKeys, key)
		}
	}

	// Phase 3: Sort remaining keys alphabetically
	// This ensures deterministic ordering for fields not in the priority list
	slices.Sort(remainingKeys)

	// Phase 4: Add remaining fields to the ordered map
	for _, key := range remainingKeys {
		orderedData = append(orderedData, yaml.MapItem{Key: key, Value: PrepareNestedMapValueForYAML(key, data[key])})
	}

	return orderedData
}

func PrepareNestedMapValueForYAML(fieldName string, value any) any {
	switch v := value.(type) {
	case map[string]any:
		if fieldName == "with" || fieldName == "env" || fieldName == "secrets" {
			return recursivelyOrderYAMLValue(v)
		}
		copied := make(map[string]any, len(v))
		for key, childValue := range v {
			copied[key] = PrepareNestedMapValueForYAML(key, childValue)
		}
		return copied
	case map[string]string:
		if fieldName == "with" || fieldName == "env" || fieldName == "secrets" {
			return recursivelyOrderYAMLValue(v)
		}
		return value
	case []any:
		copied := make([]any, len(v))
		for i, childValue := range v {
			copied[i] = PrepareNestedMapValueForYAML("", childValue)
		}
		return copied
	case yaml.MapSlice:
		copied := make(yaml.MapSlice, 0, len(v))
		for _, item := range v {
			key, ok := item.Key.(string)
			if !ok {
				copied = append(copied, yaml.MapItem{Key: item.Key, Value: PrepareNestedMapValueForYAML("", item.Value)})
				continue
			}
			copied = append(copied, yaml.MapItem{Key: item.Key, Value: PrepareNestedMapValueForYAML(key, item.Value)})
		}
		return copied
	default:
		return value
	}
}

func recursivelyOrderYAMLValue(value any) any {
	switch v := value.(type) {
	case map[string]any:
		orderedData := make(yaml.MapSlice, 0, len(v))
		keys := sliceutil.SortedKeys(v)
		for _, key := range keys {
			orderedData = append(orderedData, yaml.MapItem{Key: key, Value: recursivelyOrderYAMLValue(v[key])})
		}
		return orderedData
	case map[string]string:
		orderedData := make(yaml.MapSlice, 0, len(v))
		for _, key := range sliceutil.SortedKeys(v) {
			orderedData = append(orderedData, yaml.MapItem{Key: key, Value: v[key]})
		}
		return orderedData
	case []any:
		copied := make([]any, len(v))
		for i, childValue := range v {
			copied[i] = recursivelyOrderYAMLValue(childValue)
		}
		return copied
	case yaml.MapSlice:
		copied := make(yaml.MapSlice, 0, len(v))
		for _, item := range v {
			copied = append(copied, yaml.MapItem{Key: item.Key, Value: recursivelyOrderYAMLValue(item.Value)})
		}
		return copied
	default:
		return value
	}
}

// marshalYAMLWithOptions preserves multiline values that bare literal blocks
// would misindent or normalize. Ordinary multiline strings retain literal style.
func MarshalYAMLWithOptions(value any, options ...yaml.EncodeOption) ([]byte, error) {
	return MarshalYAML(value, false, options...)
}

func MarshalYAML(value any, implicitMappingNulls bool, options ...yaml.EncodeOption) ([]byte, error) {
	node, err := yaml.NewEncoder(nil, options...).EncodeToNode(value)
	if err != nil {
		return nil, err
	}
	repaired := false
	if implicitMappingNulls {
		// Render only actual mapping nulls as empty values, never text inside
		// a block scalar or null entries in a sequence.
		flowEntries := make(map[*ast.MappingValueNode]bool)
		for _, candidate := range ast.Filter(ast.MappingType, node) {
			if mapping, ok := candidate.(*ast.MappingNode); ok && mapping.IsFlowStyle {
				for _, entry := range mapping.Values {
					flowEntries[entry] = true
				}
			}
		}
		for _, candidate := range ast.Filter(ast.MappingValueType, node) {
			entry, ok := candidate.(*ast.MappingValueNode)
			if !ok || entry.IsFlowStyle || flowEntries[entry] {
				continue
			}
			if nullNode, ok := entry.Value.(*ast.NullNode); ok {
				nullNode.Token.Type = token.ImplicitNullType
				repaired = true
			}
		}
	}
	for _, candidate := range ast.Filter(ast.StringType, node) {
		text, ok := candidate.(*ast.StringNode)
		if !ok {
			continue
		}
		boundaryWhitespace := strings.HasPrefix(text.Value, " ") || strings.HasPrefix(text.Value, "\t") ||
			strings.HasSuffix(text.Value, " ") || strings.HasSuffix(text.Value, "\t")
		multiline := strings.ContainsAny(text.Value, "\r\n")
		if !multiline && !boundaryWhitespace {
			continue
		}
		unsafe := boundaryWhitespace
		if multiline {
			firstContent := strings.TrimLeft(text.Value, "\n")
			unsafe = unsafe || firstContent == "" || strings.Contains(text.Value, "\r") ||
				strings.HasPrefix(firstContent, " ") || strings.HasPrefix(firstContent, "\t")
		}
		// Reparsing an AST literal can also strip its final whitespace.
		if unsafe || strings.HasSuffix(text.Value, "\n\n") {
			text.Token.Type = token.DoubleQuoteType
			repaired = true
		}
	}
	if !repaired {
		return yaml.MarshalWithOptions(value, options...)
	}
	return yaml.MarshalWithOptions(node, options...)
}
