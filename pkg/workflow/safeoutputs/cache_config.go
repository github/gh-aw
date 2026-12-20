package safeoutputs

import (
	"math"
)

// parseOptionalInt safely converts YAML numeric values (int, float64, uint64) to *int.
//
// It returns nil when the input cannot be represented as an integer for the current
// architecture, including:
//   - NaN/Inf float64 values
//   - fractional float64 values
//   - float64 values outside the exact-integer range [-2^53, 2^53]
//   - float64 values outside the current architecture int range
//   - uint64 values larger than math.MaxInt
//   - unsupported types
func parseOptionalInt(value any) *int {
	// YAML unmarshaling can yield int, float64, or uint64 depending on parser/input.
	if intValue, ok := value.(int); ok {
		return &intValue
	}
	if floatValue, ok := value.(float64); ok {
		if math.IsNaN(floatValue) || math.IsInf(floatValue, 0) {
			return nil
		}
		if floatValue != math.Trunc(floatValue) {
			return nil
		}
		if floatValue < float64(math.MinInt) || floatValue > float64(math.MaxInt) {
			return nil
		}
		// float64 can exactly represent integers only in [-2^53, 2^53].
		const maxExactFloatInt = float64(1 << 53)
		if floatValue < -maxExactFloatInt || floatValue > maxExactFloatInt {
			return nil
		}
		intValue := int(floatValue)
		return &intValue
	}
	if uintValue, ok := value.(uint64); ok {
		// Guard int conversion on 32-bit/64-bit architectures.
		if uintValue > uint64(math.MaxInt) {
			return nil
		}
		intValue := int(uintValue)
		return &intValue
	}
	return nil
}
