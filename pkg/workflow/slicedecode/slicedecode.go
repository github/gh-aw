// Package slicedecode provides pure YAML frontmatter decoding primitives shared
// by isolated compiler feature slices under pkg/workflow/feature/.
package slicedecode

import (
	"fmt"
	"math"
	"slices"
)

// maxExactFloatInt is the largest integer magnitude (2^53) that IEEE-754
// float64 can represent without precision loss.
const maxExactFloatInt = float64(1 << 53)

// StringList decodes a YAML list of strings ([]string or []any of strings).
// Nil and typed-nil slices return (nil, nil); an explicit empty list returns a
// non-nil empty slice so callers can distinguish omitted fields from empty lists.
func StringList(raw any, field string) ([]string, error) {
	switch v := raw.(type) {
	case nil:
		return nil, nil
	case []string:
		return slices.Clone(v), nil
	case []any:
		return decodeAnyStringList(v, field)
	default:
		return nil, fmt.Errorf("%s must be a list of strings, got %T", field, raw)
	}
}

// StringOrList decodes either a single string or a list of strings ([]string or
// []any of strings). Nil and typed-nil slices return (nil, nil); an explicit
// empty list returns a non-nil empty slice.
func StringOrList(raw any, field string) ([]string, error) {
	switch v := raw.(type) {
	case nil:
		return nil, nil
	case string:
		return []string{v}, nil
	case []string:
		return slices.Clone(v), nil
	case []any:
		return decodeAnyStringList(v, field)
	default:
		return nil, fmt.Errorf("%s must be a string or list of strings, got %T", field, raw)
	}
}

func decodeAnyStringList(items []any, field string) ([]string, error) {
	if items == nil {
		return nil, nil
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		s, ok := item.(string)
		if !ok {
			return nil, fmt.Errorf("%s list items must be strings, got %T", field, item)
		}
		out = append(out, s)
	}
	return out, nil
}

// Int strictly decodes a YAML numeric value (int, int64, uint64, or whole
// float64 within exact float64 integer precision and int range) into an int.
// Fractional floats, NaN/Inf, out-of-range values, nil, and non-numeric types
// return an error naming field.
func Int(raw any, field string) (int, error) {
	switch v := raw.(type) {
	case int:
		return v, nil
	case int64:
		if int64(int(v)) != v {
			return 0, fmt.Errorf("%s integer value %d is out of range", field, v)
		}
		return int(v), nil
	case uint64:
		if v > math.MaxInt {
			return 0, fmt.Errorf("%s integer value %d is out of range", field, v)
		}
		return int(v), nil
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return 0, fmt.Errorf("%s must be an integer, got %v", field, v)
		}
		if math.Trunc(v) != v {
			return 0, fmt.Errorf("%s must be an integer, got fractional number %v", field, v)
		}
		if v < -maxExactFloatInt || v > maxExactFloatInt || v < float64(math.MinInt) || v > float64(math.MaxInt) {
			return 0, fmt.Errorf("%s integer value %g is out of range", field, v)
		}
		return int(v), nil
	default:
		return 0, fmt.Errorf("%s must be an integer, got %T", field, raw)
	}
}

// OnMap unwraps a workflow's on: section into a trigger mapping when present.
// Absent/nil, scalar string, list ([]any, []string), and typed-nil map forms
// have no trigger-option keys and return (nil, false, nil). Any other type
// returns an error.
func OnMap(on any) (map[string]any, bool, error) {
	switch onVal := on.(type) {
	case nil, string, []any, []string:
		return nil, false, nil
	case map[string]any:
		if onVal == nil {
			return nil, false, nil
		}
		return onVal, true, nil
	default:
		return nil, false, fmt.Errorf("invalid on: section format, expected a string, list, or object, got %T", on)
	}
}
