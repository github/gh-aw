package validationerror

import (
	"fmt"
	"strings"
)

// NestedYAMLExample renders a dotted field path (e.g. "sandbox.mcp.port") as a
// nested YAML mapping example with the given scalar value on the innermost key
// (e.g. "sandbox:\n  mcp:\n    port: 1"). Fields without dots are rendered as a
// single "field: value" line.
func NestedYAMLExample(fieldName string, value any) string {
	parts := strings.Split(fieldName, ".")
	var b strings.Builder
	for i, part := range parts {
		indent := strings.Repeat("  ", i)
		if i == len(parts)-1 {
			fmt.Fprintf(&b, "%s%s: %v", indent, part, value)
		} else {
			fmt.Fprintf(&b, "%s%s:\n", indent, part)
		}
	}
	return b.String()
}

// ValidateIntRange validates that value is within the inclusive range
// [minVal, maxVal]. It returns an error naming the field, the allowed range and
// the actual value, followed by a nested YAML example using minVal.
//
// Example:
//
//	err := validationerror.ValidateIntRange(port, 1, 65535, "port")
func ValidateIntRange(value, minVal, maxVal int, fieldName string) error {
	if value < minVal || value > maxVal {
		return fmt.Errorf("%s must be between %d and %d, got %d. Expected an integer in this inclusive range. Example:\n%s",
			fieldName, minVal, maxVal, value, NestedYAMLExample(fieldName, minVal))
	}
	return nil
}
