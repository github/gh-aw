package workqueue

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"unicode/utf8"
)

// maxSafeInteger is the largest integer the canonical profile admits (2^53-1).
const maxSafeInteger int64 = 9007199254740991

// ProtocolError preserves a stable rejection code without requiring message matching.
type ProtocolError struct {
	Code    string
	Message string
}

func (e *ProtocolError) Error() string {
	return e.Code + ": " + e.Message
}

func queueError(code, message string, args ...any) error {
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
		return nil, queueError("resource_limit", "JSON nesting exceeds 64")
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
					return nil, queueError("resource_limit", "JSON array exceeds 16384 members")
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
		if err != nil || n < -maxSafeInteger || n > maxSafeInteger || strconv.FormatInt(n, 10) != string(value) {
			return nil, queueError("noncanonical_number", "use safe integer numbers or canonical decimal strings")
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
			return nil, queueError("duplicate_key", "%q", name)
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

// decodeStrict parses one JSON value under the integer-only, duplicate-free profile.
func decodeStrict(data []byte) (any, error) {
	if !utf8.Valid(data) {
		return nil, queueError("invalid_utf8", "JSON must be valid UTF-8")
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
			return nil, queueError("invalid_unicode", "unpaired surrogate escape")
		}
		if unit >= 0xd800 && unit <= 0xdbff {
			if i+12 > len(data) || string(data[i+6:i+8]) != `\u` {
				return nil, queueError("invalid_unicode", "unpaired surrogate escape")
			}
			low, err := strconv.ParseUint(string(data[i+8:i+12]), 16, 16)
			if err != nil || low < 0xdc00 || low > 0xdfff {
				return nil, queueError("invalid_unicode", "unpaired surrogate escape")
			}
			skipUntil = i + 12
		}
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	value, err := readValue(decoder, 0)
	if err != nil {
		return nil, err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, queueError("invalid_json", "trailing JSON content")
	}
	return value, nil
}
