package cli

import (
	"encoding/json"
	"errors"
	"math"
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
)

// Helpers reproducing the JavaScript semantics that invocation_evidence_graders.cjs
// applies to arbitrary decoded JSON values (json.Number, string, bool, nil, []any, map[string]any).

var jsDecimalLiteral = regexp.MustCompile(`^[+-]?(?:[0-9]+\.?[0-9]*|\.[0-9]+)(?:[eE][+-]?[0-9]+)?$`)

func jsWhitespace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', '\u2028', '\u2029', '\ufeff':
		return true
	default:
		return unicode.Is(unicode.Zs, r)
	}
}

func jsNumber(value any) (float64, bool) {
	number, ok := value.(json.Number)
	if !ok {
		return 0, false
	}
	// Overflow and underflow yield the same ±Inf and zero as JSON.parse.
	parsed, err := strconv.ParseFloat(string(number), 64)
	if err != nil && !errors.Is(err, strconv.ErrRange) {
		return 0, false
	}
	return parsed, true
}

func jsSafeInteger(value any) bool {
	number, ok := jsNumber(value)
	return ok && math.Trunc(number) == number && math.Abs(number) <= nativeMaxSafeCount
}

// jsStrictEqual is === for decoded JSON. Distinct decoded objects are never identical.
func jsStrictEqual(a, b any) bool {
	switch a := a.(type) {
	case nil:
		return b == nil
	case string:
		b, ok := b.(string)
		return ok && a == b
	case bool:
		b, ok := b.(bool)
		return ok && a == b
	case json.Number:
		x, _ := jsNumber(a)
		y, ok := jsNumber(b)
		return ok && x == y
	default:
		return false
	}
}

func jsNumberToString(number float64) string {
	switch {
	case math.IsNaN(number):
		return "NaN"
	case math.IsInf(number, 1):
		return "Infinity"
	case math.IsInf(number, -1):
		return "-Infinity"
	case number == 0:
		return "0"
	}
	if abs := math.Abs(number); abs >= 1e-6 && abs < 1e21 {
		return strconv.FormatFloat(number, 'f', -1, 64)
	}
	formatted := strconv.FormatFloat(number, 'e', -1, 64)
	mantissa, exponent, _ := strings.Cut(formatted, "e")
	sign, digits := exponent[:1], strings.TrimLeft(exponent[1:], "0")
	return mantissa + "e" + sign + digits
}

// jsToPrimitiveString returns the ToPrimitive string of an object or array.
func jsToPrimitiveString(value any) string {
	if items, ok := value.([]any); ok {
		parts := make([]string, len(items))
		for index, item := range items {
			if item != nil {
				parts[index] = jsToString(item)
			}
		}
		return strings.Join(parts, ",")
	}
	return "[object Object]"
}

func jsToString(value any) string {
	switch value := value.(type) {
	case nil:
		return "null"
	case string:
		return value
	case bool:
		return strconv.FormatBool(value)
	case json.Number:
		number, _ := jsNumber(value)
		return jsNumberToString(number)
	default:
		return jsToPrimitiveString(value)
	}
}

func jsStringToNumber(text string) float64 {
	text = strings.TrimFunc(text, jsWhitespace)
	if text == "" {
		return 0
	}
	switch text {
	case "Infinity", "+Infinity":
		return math.Inf(1)
	case "-Infinity":
		return math.Inf(-1)
	}
	if len(text) > 2 && text[0] == '0' {
		base := map[byte]int{'x': 16, 'X': 16, 'o': 8, 'O': 8, 'b': 2, 'B': 2}[text[1]]
		if base != 0 {
			integer, ok := new(big.Int).SetString(text[2:], base)
			if !ok || strings.ContainsAny(text[2:], "+-_") {
				return math.NaN()
			}
			number, _ := new(big.Float).SetInt(integer).Float64()
			return number
		}
	}
	if !jsDecimalLiteral.MatchString(text) {
		return math.NaN()
	}
	number, err := strconv.ParseFloat(text, 64)
	if err != nil && !errors.Is(err, strconv.ErrRange) {
		return math.NaN()
	}
	return number
}

// jsToNumber applies ToNumber to an absent (undefined) or decoded JSON value.
func jsToNumber(value any, present bool) float64 {
	if !present {
		return math.NaN()
	}
	switch value := value.(type) {
	case nil:
		return 0
	case bool:
		if value {
			return 1
		}
		return 0
	case json.Number:
		number, _ := jsNumber(value)
		return number
	case float64:
		return value
	case string:
		return jsStringToNumber(value)
	default:
		return jsStringToNumber(jsToPrimitiveString(value))
	}
}

// jsValue is a possibly-undefined JSON value, or a number computed by the grader.
type jsValue struct {
	value   any
	present bool
}

func jsPrimitive(v jsValue) (string, bool) {
	if !v.present {
		return "", false
	}
	switch value := v.value.(type) {
	case string:
		return value, true
	case []any, map[string]any:
		return jsToPrimitiveString(value), true
	}
	return "", false
}

func compareInvocationUTF16(a, b string) int {
	x, y := utf16.Encode([]rune(a)), utf16.Encode([]rune(b))
	for index := 0; index < len(x) && index < len(y); index++ {
		if x[index] != y[index] {
			if x[index] < y[index] {
				return -1
			}
			return 1
		}
	}
	return len(x) - len(y)
}

// jsLess is the abstract relational comparison a < b; ok is false when the result is undefined (NaN).
func jsLess(a, b jsValue) (less bool, ok bool) {
	if x, isString := jsPrimitive(a); isString {
		if y, isString := jsPrimitive(b); isString {
			return compareInvocationUTF16(x, y) < 0, true
		}
	}
	x, y := jsToNumberValue(a), jsToNumberValue(b)
	if math.IsNaN(x) || math.IsNaN(y) {
		return false, false
	}
	return x < y, true
}

func jsToNumberValue(v jsValue) float64 {
	if text, isPrimitiveString := jsPrimitive(v); isPrimitiveString {
		return jsStringToNumber(text)
	}
	return jsToNumber(v.value, v.present)
}

// jsMin is Math.min(a, b).
func jsMin(a, b jsValue) jsValue {
	x, y := jsToNumberValue(a), jsToNumberValue(b)
	switch {
	case math.IsNaN(x) || math.IsNaN(y):
		return jsValue{value: math.NaN(), present: true}
	case x == 0 && y == 0:
		if math.Signbit(x) {
			return jsValue{value: x, present: true}
		}
		return jsValue{value: y, present: true}
	}
	return jsValue{value: math.Min(x, y), present: true}
}

// jsSetKey identifies a value as a Set or Map key (SameValueZero). Objects
// are keyed by their unique occurrence so that they never alias another value.
func jsSetKey(value any, present bool, occurrence string) string {
	if !present {
		return "u"
	}
	switch value := value.(type) {
	case nil:
		return "n"
	case string:
		return "s" + value
	case bool:
		return "b" + strconv.FormatBool(value)
	case json.Number:
		number, _ := jsNumber(value)
		return "d" + jsNumberToString(number)
	default:
		return "o" + occurrence
	}
}

// jsJSONKey is an injective encoding of a decoded JSON value under JSON.stringify
// equality, except that object keys are sorted rather than kept in insertion order.
func jsJSONKey(value any) string {
	switch value := value.(type) {
	case json.Number:
		number, _ := jsNumber(value)
		if math.IsInf(number, 0) {
			return "null"
		}
		return jsNumberToString(number)
	case []any:
		parts := make([]string, len(value))
		for index, item := range value {
			parts[index] = jsJSONKey(item)
		}
		return "[" + strings.Join(parts, ",") + "]"
	case map[string]any:
		keys := make([]string, 0, len(value))
		for key := range value {
			keys = append(keys, key)
		}
		slices.Sort(keys)
		parts := make([]string, len(keys))
		for index, key := range keys {
			parts[index] = canonicalJSON(key) + ":" + jsJSONKey(value[key])
		}
		return "{" + strings.Join(parts, ",") + "}"
	default:
		return canonicalJSON(value)
	}
}
