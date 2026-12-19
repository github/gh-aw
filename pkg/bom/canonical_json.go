package bom

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/github/gh-aw/pkg/logger"
)

var canonicalJSONLog = logger.New("bom:canonical_json")

func canonicalizeJSON(data []byte) ([]byte, error) {
	canonicalJSONLog.Printf("Canonicalizing JSON: size=%d bytes", len(data))
	if !utf8.Valid(data) {
		canonicalJSONLog.Print("Rejecting JSON: invalid UTF-8")
		return nil, errors.New("JSON must contain valid UTF-8")
	}
	if err := validateJSONSurrogatePairs(data); err != nil {
		canonicalJSONLog.Printf("Rejecting JSON: surrogate pair validation failed: %v", err)
		return nil, err
	}

	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	value, err := decodeCanonicalJSONValue(decoder)
	if err != nil {
		return nil, err
	}
	if _, err := decoder.Token(); err != io.EOF {
		if err == nil {
			return nil, errors.New("unexpected data after JSON value")
		}
		return nil, err
	}

	var canonical []byte
	canonical, err = appendCanonicalJSONValue(canonical, value)
	if err != nil {
		return nil, err
	}
	canonicalJSONLog.Printf("Canonicalized JSON: output_size=%d bytes", len(canonical))
	return canonical, nil
}

func decodeCanonicalJSONValue(decoder *json.Decoder) (any, error) {
	token, err := decoder.Token()
	if err != nil {
		return nil, err
	}

	switch value := token.(type) {
	case json.Delim:
		switch value {
		case '{':
			object := make(map[string]any)
			for decoder.More() {
				keyToken, err := decoder.Token()
				if err != nil {
					return nil, err
				}
				key, ok := keyToken.(string)
				if !ok {
					return nil, errors.New("JSON object key is not a string")
				}
				if _, exists := object[key]; exists {
					return nil, fmt.Errorf("duplicate JSON object key %q", key)
				}
				item, err := decodeCanonicalJSONValue(decoder)
				if err != nil {
					return nil, err
				}
				object[key] = item
			}
			end, err := decoder.Token()
			if err != nil {
				return nil, err
			}
			if end != json.Delim('}') {
				return nil, errors.New("unterminated JSON object")
			}
			return object, nil
		case '[':
			var array []any
			for decoder.More() {
				item, err := decodeCanonicalJSONValue(decoder)
				if err != nil {
					return nil, err
				}
				array = append(array, item)
			}
			end, err := decoder.Token()
			if err != nil {
				return nil, err
			}
			if end != json.Delim(']') {
				return nil, errors.New("unterminated JSON array")
			}
			return array, nil
		default:
			return nil, fmt.Errorf("unexpected JSON delimiter %q", value)
		}
	case json.Number, string, bool, nil:
		return value, nil
	default:
		return nil, fmt.Errorf("unsupported JSON token type %T", token)
	}
}

func appendCanonicalJSONValue(dst []byte, value any) ([]byte, error) {
	switch value := value.(type) {
	case map[string]any:
		keys := make([]string, 0, len(value))
		for key := range value {
			keys = append(keys, key)
		}
		slices.SortFunc(keys, compareUTF16)
		dst = append(dst, '{')
		for i, key := range keys {
			if i > 0 {
				dst = append(dst, ',')
			}
			dst = appendCanonicalJSONString(dst, key)
			dst = append(dst, ':')
			var err error
			dst, err = appendCanonicalJSONValue(dst, value[key])
			if err != nil {
				return nil, err
			}
		}
		return append(dst, '}'), nil
	case []any:
		dst = append(dst, '[')
		for i, item := range value {
			if i > 0 {
				dst = append(dst, ',')
			}
			var err error
			dst, err = appendCanonicalJSONValue(dst, item)
			if err != nil {
				return nil, err
			}
		}
		return append(dst, ']'), nil
	case string:
		return appendCanonicalJSONString(dst, value), nil
	case json.Number:
		number, err := canonicalJSONNumber(value)
		if err != nil {
			return nil, err
		}
		return append(dst, number...), nil
	case bool:
		return strconv.AppendBool(dst, value), nil
	case nil:
		return append(dst, "null"...), nil
	default:
		return nil, fmt.Errorf("unsupported JSON value type %T", value)
	}
}

func appendCanonicalJSONString(dst []byte, value string) []byte {
	const hex = "0123456789abcdef"
	dst = append(dst, '"')
	for _, character := range value {
		switch character {
		case '"', '\\':
			dst = append(dst, '\\', byte(character))
		case '\b':
			dst = append(dst, '\\', 'b')
		case '\t':
			dst = append(dst, '\\', 't')
		case '\n':
			dst = append(dst, '\\', 'n')
		case '\f':
			dst = append(dst, '\\', 'f')
		case '\r':
			dst = append(dst, '\\', 'r')
		default:
			if character < 0x20 {
				dst = append(dst, '\\', 'u', '0', '0', hex[character>>4], hex[character&0x0f])
			} else {
				dst = utf8.AppendRune(dst, character)
			}
		}
	}
	return append(dst, '"')
}

func canonicalJSONNumber(number json.Number) (string, error) {
	value, err := strconv.ParseFloat(number.String(), 64)
	if err != nil && (!errors.Is(err, strconv.ErrRange) || value != 0) {
		return "", fmt.Errorf("invalid JCS number %q: %w", number, err)
	}
	if math.IsInf(value, 0) || math.IsNaN(value) {
		return "", fmt.Errorf("JCS number %q is outside the finite IEEE 754 range", number)
	}
	if value == 0 {
		return "0", nil
	}

	sign := ""
	if math.Signbit(value) {
		sign = "-"
		value = math.Abs(value)
	}

	formatted := strconv.FormatFloat(value, 'e', -1, 64)
	parts := strings.SplitN(formatted, "e", 2)
	exponent, err := strconv.Atoi(parts[1])
	if err != nil {
		return "", fmt.Errorf("format JCS number %q: %w", number, err)
	}
	digits := strings.ReplaceAll(parts[0], ".", "")
	decimalPosition := exponent + 1

	// ECMAScript uses fixed notation for [1e-6, 1e21), unlike Go's formatter.
	if value >= 1e-6 && value < 1e21 {
		switch {
		case decimalPosition <= 0:
			return sign + "0." + strings.Repeat("0", -decimalPosition) + digits, nil
		case decimalPosition >= len(digits):
			return sign + digits + strings.Repeat("0", decimalPosition-len(digits)), nil
		default:
			return sign + digits[:decimalPosition] + "." + digits[decimalPosition:], nil
		}
	}

	scientific := digits[:1]
	if len(digits) > 1 {
		scientific += "." + digits[1:]
	}
	exponent = decimalPosition - 1
	exponentSign := ""
	if exponent >= 0 {
		exponentSign = "+"
	}
	return sign + scientific + "e" + exponentSign + strconv.Itoa(exponent), nil
}

func compareUTF16(left, right string) int {
	leftUnits := utf16.Encode([]rune(left))
	rightUnits := utf16.Encode([]rune(right))
	for i := 0; i < len(leftUnits) && i < len(rightUnits); i++ {
		if leftUnits[i] < rightUnits[i] {
			return -1
		}
		if leftUnits[i] > rightUnits[i] {
			return 1
		}
	}
	switch {
	case len(leftUnits) < len(rightUnits):
		return -1
	case len(leftUnits) > len(rightUnits):
		return 1
	default:
		return 0
	}
}

func validateJSONSurrogatePairs(data []byte) error {
	for i := 0; i < len(data); i++ {
		if data[i] != '"' {
			continue
		}
	stringLoop:
		for i++; i < len(data); i++ {
			switch data[i] {
			case '"':
				break stringLoop
			case '\\':
				if i+1 >= len(data) {
					return errors.New("incomplete JSON escape")
				}
				if data[i+1] != 'u' {
					i++
					continue
				}
				codeUnit, ok := parseJSONCodeUnit(data, i)
				if !ok {
					return errors.New("invalid JSON Unicode escape")
				}
				switch {
				case codeUnit >= 0xd800 && codeUnit <= 0xdbff:
					nextEscape := i + 6
					low, valid := parseJSONCodeUnit(data, nextEscape)
					if !valid || low < 0xdc00 || low > 0xdfff {
						return errors.New("unpaired high surrogate in JSON string")
					}
					i = nextEscape + 5
				case codeUnit >= 0xdc00 && codeUnit <= 0xdfff:
					return errors.New("unpaired low surrogate in JSON string")
				default:
					i += 5
				}
			}
		}
	}
	return nil
}

func parseJSONCodeUnit(data []byte, escapeStart int) (uint16, bool) {
	if escapeStart+6 > len(data) || data[escapeStart] != '\\' || data[escapeStart+1] != 'u' {
		return 0, false
	}
	value, err := strconv.ParseUint(string(data[escapeStart+2:escapeStart+6]), 16, 16)
	return uint16(value), err == nil
}
