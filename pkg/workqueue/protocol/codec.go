package protocol

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"reflect"
	"strconv"
	"unicode/utf8"
)

// InputError is a validation failure without a protocol code.
type InputError struct{ Message string }

func (e *InputError) Error() string { return e.Message }

func PlainError(message string) error { return &InputError{Message: message} }

// ProtocolError preserves a stable rejection code without requiring message matching.
type ProtocolError struct {
	Code    string
	Message string
}

func (e *ProtocolError) Error() string {
	return e.Code + ": " + e.Message
}

func QueueError(code, message string, args ...any) error {
	return &ProtocolError{Code: code, Message: fmt.Sprintf(message, args...)}
}

// ErrorCode returns the protocol code of err, or "" when err is not a ProtocolError.
func ErrorCode(err error) string {
	var protocol *ProtocolError
	if errors.As(err, &protocol) {
		return protocol.Code
	}
	return ""
}

func readValue(decoder *json.Decoder, depth int) (any, error) {
	if depth > 64 {
		return nil, QueueError("resource_limit", "JSON nesting exceeds 64")
	}
	token, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	switch value := token.(type) {
	case json.Delim:
		switch value {
		case '{':
			return readObject(decoder, depth)
		case '[':
			result := []any{}
			for decoder.More() {
				if len(result) >= 16384 {
					return nil, QueueError("resource_limit", "JSON array exceeds 16384 members")
				}
				child, err := readValue(decoder, depth+1)
				if err != nil {
					return nil, err
				}
				result = append(result, child)
			}
			if _, err := decoder.Token(); err != nil {
				return nil, err
			}
			return result, nil
		}
		return nil, errors.New("unexpected JSON delimiter")
	case json.Number:
		n, err := strconv.ParseInt(string(value), 10, 64)
		if err != nil || n < -MaxSafeInteger || n > MaxSafeInteger || strconv.FormatInt(n, 10) != string(value) {
			return nil, QueueError("noncanonical_number", "use safe integer numbers or canonical decimal strings")
		}
		return value, nil
	default:
		return value, nil
	}
}

func readObject(decoder *json.Decoder, depth int) (any, error) {
	result := map[string]any{}
	for decoder.More() {
		key, err := decoder.Token()
		if err != nil {
			return nil, err
		}
		name, ok := key.(string)
		if !ok {
			return nil, errors.New("JSON object key must be a string")
		}
		if _, exists := result[name]; exists {
			return nil, QueueError("duplicate_key", "%q", name)
		}
		child, err := readValue(decoder, depth+1)
		if err != nil {
			return nil, err
		}
		result[name] = child
	}
	if _, err := decoder.Token(); err != nil {
		return nil, err
	}
	return result, nil
}

// DecodeStrict parses one JSON value under the integer-only, duplicate-free profile.
func DecodeStrict(data []byte) (any, error) {
	if !utf8.Valid(data) {
		return nil, QueueError("invalid_utf8", "JSON must be valid UTF-8")
	}
	// encoding/json replaces lone surrogate escapes; reject them instead.
	skipUntil := 0
	for i, char := range data {
		if i < skipUntil || char != '\\' || i+1 >= len(data) {
			continue
		}
		if bytes.HasPrefix(data[i:], []byte(`\\`)) {
			skipUntil = i + 2
			continue
		}
		if !bytes.HasPrefix(data[i:], []byte(`\u`)) || i+6 > len(data) {
			continue
		}
		unit, err := strconv.ParseUint(string(data[i+2:i+6]), 16, 16)
		if err != nil {
			continue
		}
		if unit >= 0xdc00 && unit <= 0xdfff {
			return nil, QueueError("invalid_unicode", "unpaired surrogate escape")
		}
		if unit >= 0xd800 && unit <= 0xdbff {
			if i+12 > len(data) || string(data[i+6:i+8]) != `\u` {
				return nil, QueueError("invalid_unicode", "unpaired surrogate escape")
			}
			low, err := strconv.ParseUint(string(data[i+8:i+12]), 16, 16)
			if err != nil || low < 0xdc00 || low > 0xdfff {
				return nil, QueueError("invalid_unicode", "unpaired surrogate escape")
			}
			skipUntil = i + 12
		}
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	value, err := readValue(decoder, 0)
	if err != nil {
		if ErrorCode(err) == "" {
			return nil, QueueError("codec_invalid", "invalid JSON: %v", err)
		}
		return nil, err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, QueueError("codec_invalid", "trailing JSON content")
	}
	return value, nil
}

// MarshalJSON encodes value as compact JSON without HTML escaping; map keys are
// sorted bytewise. encoding/json always escapes U+2028 and U+2029, which the
// Canonical profile (spec §2.1) writes raw, so those escapes are restored.
func MarshalJSON(value any) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	data := buffer.Bytes()
	return unescapeLineSeparators(data[:len(data)-1]), nil
}

// unescapeLineSeparators replaces each \u2028 and \u2029 escape (one whose
// backslash is not itself escaped) with the raw character.
func unescapeLineSeparators(data []byte) []byte {
	escape := []byte(`\u202`)
	if !bytes.Contains(data, escape) {
		return data
	}
	var out []byte
	start := 0
	for offset := 0; ; {
		index := bytes.Index(data[offset:], escape)
		if index < 0 {
			break
		}
		index += offset
		offset = index + 1
		if index+len(escape) >= len(data) {
			break
		}
		last := data[index+len(escape)]
		if last != '8' && last != '9' {
			continue
		}
		backslashes := 0
		for back := index - 1; back >= 0 && data[back] == '\\'; back-- {
			backslashes++
		}
		if backslashes%2 == 1 {
			continue
		}
		out = append(out, data[start:index]...)
		out = utf8.AppendRune(out, 0x2020+rune(last-'0'))
		start = index + len(escape) + 1
		offset = start
	}
	return append(out, data[start:]...)
}

// CanonicalGeneric is the canonical encoding of a JSON value.
func CanonicalGeneric(value any) ([]byte, error) {
	if err := validateTypedValue(reflect.ValueOf(value), 0); err != nil {
		return nil, err
	}
	return MarshalJSON(value)
}

// Canonical uses the contract's integer-only JSON profile and UTF-8 key order.
func Canonical(data []byte) ([]byte, error) {
	value, err := DecodeStrict(data)
	if err != nil {
		return nil, err
	}
	return CanonicalGeneric(value)
}

// CanonicalValue encodes typed JSON without repairing strings or losing numeric values.
func CanonicalValue(value any) ([]byte, error) {
	if err := validateTypedValue(reflect.ValueOf(value), 0); err != nil {
		return nil, err
	}
	data, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	return Canonical(data)
}

// unwrapTypedValue follows interfaces and pointers; ok is false for nil or invalid values.
func unwrapTypedValue(value reflect.Value) (reflect.Value, bool, error) {
	for wrappers := 0; value.IsValid() &&
		(value.Kind() == reflect.Interface || value.Kind() == reflect.Pointer); wrappers++ {
		if value.IsNil() {
			return value, false, nil
		}
		if wrappers > 64 {
			return value, false, QueueError("resource_limit", "cyclic or excessive typed JSON indirection")
		}
		value = value.Elem()
	}
	return value, value.IsValid(), nil
}

func validateTypedValue(value reflect.Value, depth int) error {
	value, ok, err := unwrapTypedValue(value)
	if err != nil || !ok {
		return err
	}
	if depth > 64 {
		return QueueError("resource_limit", "typed JSON nesting exceeds 64")
	}
	switch value.Kind() {
	case reflect.String:
		if !utf8.ValidString(value.String()) {
			return QueueError("invalid_utf8", "JSON must be valid UTF-8")
		}
	case reflect.Float32, reflect.Float64:
		number := value.Float()
		if math.IsNaN(number) || math.IsInf(number, 0) || math.Abs(number) > float64(MaxSafeInteger) ||
			number != math.Trunc(number) || number == 0 && math.Signbit(number) {
			return QueueError("noncanonical_number", "typed numbers must be finite safe integers without negative zero")
		}
	case reflect.Map:
		for entries := value.MapRange(); entries.Next(); {
			key := entries.Key()
			if key.Kind() == reflect.String && !utf8.ValidString(key.String()) {
				return QueueError("invalid_utf8", "JSON must be valid UTF-8")
			}
			if err := validateTypedValue(entries.Value(), depth+1); err != nil {
				return err
			}
		}
	case reflect.Slice, reflect.Array:
		if value.Type().Elem().Kind() == reflect.Uint8 {
			return nil
		}
		if value.Len() > 16384 {
			return QueueError("resource_limit", "JSON array exceeds 16384 members")
		}
		for index := range value.Len() {
			if err := validateTypedValue(value.Index(index), depth+1); err != nil {
				return err
			}
		}
	case reflect.Struct:
		for index := range value.NumField() {
			field := value.Type().Field(index)
			if field.PkgPath != "" || field.Tag.Get("json") == "-" {
				continue
			}
			if err := validateTypedValue(value.Field(index), depth+1); err != nil {
				return err
			}
		}
	}
	return nil
}

// GenericValue converts typed JSON into the strict generic representation.
func GenericValue(value any) (any, error) {
	data, err := CanonicalValue(value)
	if err != nil {
		return nil, err
	}
	return DecodeStrict(data)
}

func HashBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func Sha256Text(text string) string {
	return HashBytes([]byte(text))
}

// NodeID binds a Work identity to its graph and node key.
func NodeID(graphID, nodeKey string) string {
	data, _ := MarshalJSON(map[string]string{"graph_id": graphID, "node_key": nodeKey}) // strings cannot fail to encode
	return HashBytes(data)
}
