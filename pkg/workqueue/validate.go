package workqueue

import (
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Generic validators over strictly decoded JSON (map[string]any, []any,
// string, json.Number, bool, nil). Each rejection carries a stable protocol error code
// that the frozen goldens pin.

var decimalPattern = regexp.MustCompile(`^[1-9][0-9]*$`)

type object = map[string]any

// closed requires value to be an object whose members are all of required and
// only required or optional ones; a violation names the missing, unknown and
// allowed members.
func closed(value any, required, optional []string, name, code string) (object, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, queueError(code, "%s must be an object", name)
	}
	valid := true
	for _, key := range required {
		if _, ok := record[key]; !ok {
			valid = false
			break
		}
	}
	for key := range record {
		if !valid {
			break
		}
		valid = slices.Contains(required, key) || slices.Contains(optional, key)
	}
	if valid {
		return record, nil
	}
	return nil, queueError(code, "%s has missing or unknown fields (%s)", name, closedViolation(record, required, optional))
}

// closedViolation lists the missing and unknown members of record (unknown as
// a JSON array of sorted keys, at most 512 bytes) and the allowed members.
func closedViolation(record object, required, optional []string) string {
	allowed := slices.Concat(required, optional)
	var details []string
	var missing []string
	for _, key := range required {
		if _, ok := record[key]; !ok {
			missing = append(missing, key)
		}
	}
	if len(missing) > 0 {
		details = append(details, "missing: "+strings.Join(missing, ", "))
	}
	var unknown []string
	for key := range record {
		if !slices.Contains(allowed, key) {
			unknown = append(unknown, key)
		}
	}
	if len(unknown) > 0 {
		slices.Sort(unknown)
		encoded, _ := marshalJSON(unknown)
		if len(encoded) > 512 {
			cut := 512
			for !utf8.RuneStart(encoded[cut]) {
				cut--
			}
			encoded = encoded[:cut]
		}
		details = append(details, "unknown: "+string(encoded))
	}
	return strings.Join(append(details, "allowed: "+strings.Join(allowed, ", ")), "; ")
}

func has(record object, key string) bool {
	_, ok := record[key]
	return ok
}

// memberBool reports whether record[key] is JSON true.
func memberBool(record object, key string) bool {
	return record[key] == true
}

// memberString is record[key] when it is a string, else "".
func memberString(record object, key string) string {
	text, _ := record[key].(string)
	return text
}

// memberInt is record[key] when it is a safe integer.
func memberInt(record object, key string) (int64, bool) {
	return safeInteger(record[key])
}

// safeInteger is value when it is a safe integer: a JSON number, or a Go
// integer or float of a tree built in this package.
func safeInteger(value any) (int64, bool) {
	switch value := value.(type) {
	case json.Number:
		parsed, err := value.Int64()
		if err != nil || parsed < -maxSafeInteger || parsed > maxSafeInteger {
			return 0, false
		}
		return parsed, true
	case int:
		return int64(value), true
	case int64:
		return value, value >= -maxSafeInteger && value <= maxSafeInteger
	case float64:
		if value != float64(int64(value)) || value < -float64(maxSafeInteger) || value > float64(maxSafeInteger) {
			return 0, false
		}
		return int64(value), true
	}
	return 0, false
}

// scalarText is a JSON string, or the decimal text of a safe integer; ""
// otherwise.
func scalarText(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	if number, ok := safeInteger(value); ok {
		return strconv.FormatInt(number, 10)
	}
	return ""
}

// parseSafeInteger parses a decimal safe integer.
func parseSafeInteger(text string) (int64, bool) {
	parsed, err := strconv.ParseInt(text, 10, 64)
	if err != nil || parsed < -maxSafeInteger || parsed > maxSafeInteger {
		return 0, false
	}
	return parsed, true
}

// isSpace reports whether r is white space or a line terminator (the
// ECMAScript \s class: Unicode White_Space without U+0085, plus U+FEFF).
func isSpace(r rune) bool {
	return r == 0xFEFF || r != 0x85 && unicode.IsSpace(r)
}

// isBlank reports whether s holds only white space.
func isBlank(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return !isSpace(r) }) < 0
}

func identity(value any, name string) (string, error) {
	text, ok := value.(string)
	if !ok {
		return "", queueError("invalid_unicode", "strings must contain valid Unicode scalar values")
	}
	if text == "" || len(text) > 256 || strings.ContainsFunc(text, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		return "", queueError("ledger_invalid", "invalid %s", name)
	}
	return text, nil
}

func integer(value any, minimum, maximum int64, name string) (int64, error) {
	number, ok := value.(json.Number)
	if !ok {
		return 0, queueError("ledger_invalid", "invalid %s", name)
	}
	parsed, err := strconv.ParseInt(string(number), 10, 64)
	if err != nil || parsed < minimum || parsed > maximum {
		return 0, queueError("ledger_invalid", "invalid %s", name)
	}
	return parsed, nil
}

func decimal(value any, name, code string) (string, error) {
	text, ok := value.(string)
	if !ok || !decimalPattern.MatchString(text) || len(text) > 256 {
		return "", queueError(code, "%s must be a positive decimal identity string", name)
	}
	return text, nil
}

func plainObject(value any) bool {
	_, ok := value.(map[string]any)
	return ok
}

func boundedBytes(value any, limit int, name string) error {
	data, err := canonicalGeneric(value)
	if err != nil {
		return err
	}
	if len(data) > limit {
		return queueError("resource_limit", "%s exceeds %d canonical bytes", name, limit)
	}
	return nil
}

func oneOf(value any, allowed []string, name string) (string, error) {
	text, ok := value.(string)
	if !ok || !slices.Contains(allowed, text) {
		return "", queueError("reason_invalid", "%s reason must be one of %s", name, strings.Join(allowed, ", "))
	}
	return text, nil
}

// decodeInto converts a validated generic record into its typed form.
func decodeInto(value any, target any) error {
	data, err := canonicalGeneric(value)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, target)
}

// Patterns shared across the package.
var (
	sha256HexPattern           = regexp.MustCompile(`^[a-f0-9]{64}$`)
	repositoryPattern          = regexp.MustCompile(`^[^/\s]+/[^/\s]+$`)
	canonicalRepositoryPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
	repositoryPartPattern      = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
	workerIDPattern            = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	forbiddenPathPattern       = regexp.MustCompile(`[\\\x00-\x1f\x7f]`)
	ansiPattern                = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]`)
	templateKeyPattern         = regexp.MustCompile(`\{(\w+)\}`)
)
