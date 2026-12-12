// Package secretmasking owns decoding and ordered import merging for workflow
// secret-masking custom redaction steps.
package secretmasking

import (
	"fmt"
	"slices"
	"strings"
)

// Config holds custom secret-masking steps decoded from a workflow's
// secret-masking section or resolved across main and ordered imports.
// Its zero value means no steps are configured.
type Config struct {
	Steps []map[string]any
}

// Decode decodes a workflow's secret-masking section into a Config.
func Decode(section any) (Config, error) {
	if section == nil {
		return Config{}, nil
	}
	maskingMap, ok := section.(map[string]any)
	if !ok {
		return Config{}, fmt.Errorf("secret-masking must be an object, got %T", section)
	}
	// Legacy imports decoded JSON into a struct, matching keys case-insensitively
	// and applying them in sorted key order.
	var stepsKey string
	for key := range maskingMap {
		if key > stepsKey && strings.EqualFold(key, "steps") {
			stepsKey = key
		}
	}
	stepsRaw := maskingMap[stepsKey]
	if stepsKey == "" || stepsRaw == nil {
		return Config{}, nil
	}
	switch steps := stepsRaw.(type) {
	case []map[string]any:
		if len(steps) == 0 {
			return Config{}, nil
		}
		for i, step := range steps {
			if step == nil {
				return Config{}, fmt.Errorf("secret-masking.steps[%d] must be an object, got <nil>", i)
			}
		}
		return Config{Steps: slices.Clone(steps)}, nil
	case []any:
		if len(steps) == 0 {
			return Config{}, nil
		}
		decoded := make([]map[string]any, 0, len(steps))
		for i, item := range steps {
			stepMap, ok := item.(map[string]any)
			if !ok || stepMap == nil {
				return Config{}, fmt.Errorf("secret-masking.steps[%d] must be an object, got %T", i, item)
			}
			decoded = append(decoded, stepMap)
		}
		return Config{Steps: decoded}, nil
	default:
		return Config{}, fmt.Errorf("secret-masking.steps must be a list of objects, got %T", stepsRaw)
	}
}

// Resolve merges main and imported secret-masking configs in execution order
// (main steps first, then each import's steps in import order).
func Resolve(main Config, imports []Config) Config {
	total := len(main.Steps)
	for _, imp := range imports {
		total += len(imp.Steps)
	}
	if total == 0 {
		return Config{}
	}

	steps := make([]map[string]any, 0, total)
	steps = append(steps, main.Steps...)
	for _, imp := range imports {
		steps = append(steps, imp.Steps...)
	}
	return Config{Steps: steps}
}
