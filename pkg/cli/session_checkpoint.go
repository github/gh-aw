package cli

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

const maxSessionCheckpointCount = int64(9007199254740991)

// verifyUnifiedSessionCheckpoint verifies an optional checkpoint against the
// original JSONL bytes. A missing checkpoint is compatible with historical
// session artifacts and is reported as unverified, not invalid.
func verifyUnifiedSessionCheckpoint(content []byte) (bool, error) {
	checkpointStart := -1
	checkpointLine := []byte(nil)
	for start := 0; start < len(content); {
		newline := bytes.IndexByte(content[start:], '\n')
		lineEnd := len(content)
		terminated := newline >= 0
		if terminated {
			lineEnd = start + newline
		}
		line := content[start:lineEnd]
		var event struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal(line, &event); err != nil {
			if bytes.Contains(line, []byte(`"session.checkpoint"`)) {
				return false, fmt.Errorf("invalid unified session checkpoint JSON: %w", err)
			}
		} else {
			hasCheckpointType, duplicateType, err := checkpointTypeMembers(line)
			if err != nil {
				return false, fmt.Errorf("invalid unified session checkpoint JSON: %w", err)
			}
			if duplicateType {
				return false, errors.New("unified session checkpoint has duplicate type members")
			}
			if hasCheckpointType && event.Type != "session.checkpoint" {
				return false, errors.New("unified session checkpoint has an ambiguous type")
			}
			legacyAgyCheckpoint := event.Type == "session.checkpoint" && isLegacyAgyCheckpointLine(line)
			if event.Type == "session.checkpoint" && !legacyAgyCheckpoint {
				if checkpointStart >= 0 {
					return false, errors.New("unified session contains multiple checkpoints")
				}
				checkpointStart = start
				checkpointLine = line
				if !terminated || lineEnd+1 != len(content) {
					return false, errors.New("unified session checkpoint must be the final LF-terminated record")
				}
			}
		}
		if !terminated {
			break
		}
		start = lineEnd + 1
	}
	if checkpointStart < 0 {
		return false, nil
	}
	if !utf8.Valid(content) {
		return false, errors.New("unified session checkpoint input contains invalid UTF-8")
	}
	if err := rejectDuplicateJSONMembers(checkpointLine); err != nil {
		return false, fmt.Errorf("invalid unified session checkpoint: %w", err)
	}
	if err := validateUnifiedSessionCheckpoint(checkpointLine, content[:checkpointStart]); err != nil {
		return false, err
	}
	return true, nil
}

func validateUnifiedSessionCheckpoint(line, prefix []byte) error {
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(line, &envelope); err != nil {
		return fmt.Errorf("invalid unified session checkpoint JSON: %w", err)
	}
	if !hasExactJSONKeys(envelope, "type", "data", "provenance") {
		return errors.New("invalid unified session checkpoint envelope")
	}
	var event struct {
		Type       string          `json:"type"`
		Data       json.RawMessage `json:"data"`
		Provenance json.RawMessage `json:"provenance"`
	}
	if err := json.Unmarshal(line, &event); err != nil || event.Type != "session.checkpoint" {
		return errors.New("invalid unified session checkpoint type")
	}

	var data map[string]json.RawMessage
	if err := json.Unmarshal(event.Data, &data); err != nil || !hasExactJSONKeys(data, "algorithm", "digest", "eventCount", "version") {
		return errors.New("invalid unified session checkpoint data")
	}
	var checkpoint struct {
		Algorithm  string      `json:"algorithm"`
		Digest     string      `json:"digest"`
		EventCount json.Number `json:"eventCount"`
		Version    json.Number `json:"version"`
	}
	if err := decodeJSONNumbers(event.Data, &checkpoint); err != nil {
		return fmt.Errorf("invalid unified session checkpoint data: %w", err)
	}
	if checkpoint.Algorithm != "sha256" {
		return errors.New("unsupported unified session checkpoint algorithm")
	}
	if len(checkpoint.Digest) != sha256.Size*2 || checkpoint.Digest != strings.ToLower(checkpoint.Digest) {
		return errors.New("invalid unified session checkpoint digest")
	}
	if _, err := hex.DecodeString(checkpoint.Digest); err != nil {
		return errors.New("invalid unified session checkpoint digest")
	}
	version, err := checkpoint.Version.Int64()
	if err != nil || version != 1 {
		return errors.New("unsupported unified session checkpoint version")
	}
	eventCount, err := checkpoint.EventCount.Int64()
	if err != nil || eventCount < 0 || eventCount > maxSessionCheckpointCount {
		return errors.New("invalid unified session checkpoint event count")
	}

	var provenance map[string]json.RawMessage
	if err := json.Unmarshal(event.Provenance, &provenance); err != nil ||
		!hasExactJSONKeys(provenance, "component", "phase", "path", "index") {
		return errors.New("invalid unified session checkpoint provenance")
	}
	var source struct {
		Component string      `json:"component"`
		Phase     string      `json:"phase"`
		Path      string      `json:"path"`
		Index     json.Number `json:"index"`
	}
	if err := decodeJSONNumbers(event.Provenance, &source); err != nil {
		return fmt.Errorf("invalid unified session checkpoint provenance: %w", err)
	}
	index, err := source.Index.Int64()
	if err != nil || index < 0 || index > maxSessionCheckpointCount ||
		source.Component != "collector" || source.Phase != "conclusion" ||
		source.Path != "usage/aw_session.jsonl" || index != eventCount {
		return errors.New("invalid unified session checkpoint provenance")
	}

	if len(prefix) > 0 && prefix[len(prefix)-1] != '\n' {
		return errors.New("unified session checkpoint prefix is not LF-terminated")
	}
	count := int64(0)
	if len(prefix) > 0 {
		prefixLines := bytes.Split(prefix[:len(prefix)-1], []byte("\n"))
		for lineNumber, preceding := range prefixLines {
			if len(bytes.TrimSpace(preceding)) == 0 {
				return fmt.Errorf("blank line before unified session checkpoint at line %d", lineNumber+1)
			}
			var message struct {
				Type string          `json:"type"`
				Data json.RawMessage `json:"data"`
			}
			if err := json.Unmarshal(preceding, &message); err != nil ||
				message.Type == "" || !isJSONObject(message.Data) {
				return fmt.Errorf("invalid unified session checkpoint prefix record on line %d", lineNumber+1)
			}
			count++
		}
	}
	if count != eventCount {
		return errors.New("unified session checkpoint event count does not match the prefix")
	}
	digest := sha256.Sum256(prefix)
	if hex.EncodeToString(digest[:]) != checkpoint.Digest {
		return errors.New("unified session checkpoint digest does not match the original bytes")
	}
	return nil
}

func checkpointTypeMembers(line []byte) (hasCheckpointType, duplicateType bool, err error) {
	decoder := json.NewDecoder(bytes.NewReader(line))
	token, err := decoder.Token()
	if err != nil {
		return false, false, err
	}
	if delimiter, ok := token.(json.Delim); !ok || delimiter != '{' {
		return false, false, errors.New("session record is not an object")
	}
	typeSeen := false
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return false, false, err
		}
		key, ok := token.(string)
		if !ok {
			return false, false, errors.New("session record contains a non-string member")
		}
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return false, false, err
		}
		if key != "type" {
			continue
		}
		var valueType string
		if err := json.Unmarshal(value, &valueType); err != nil {
			continue
		}
		if typeSeen {
			duplicateType = true
		}
		typeSeen = true
		if valueType == "session.checkpoint" {
			hasCheckpointType = true
		}
	}
	if _, err := decoder.Token(); err != nil {
		return false, false, err
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return false, false, errors.New("session record contains trailing JSON")
	}
	return hasCheckpointType, duplicateType && hasCheckpointType, nil
}

func hasExactJSONKeys(value map[string]json.RawMessage, expected ...string) bool {
	if len(value) != len(expected) {
		return false
	}
	for _, key := range expected {
		if _, ok := value[key]; !ok {
			return false
		}
	}
	return true
}

func decodeJSONNumbers(data []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return errors.New("unexpected trailing JSON")
	}
	return nil
}

func isJSONObject(data []byte) bool {
	data = bytes.TrimSpace(data)
	return len(data) > 0 && data[0] == '{' && json.Valid(data)
}

func isLegacyAgyCheckpointLine(line []byte) bool {
	var event struct {
		Type       string          `json:"type"`
		Data       json.RawMessage `json:"data"`
		Provenance struct {
			Component string  `json:"component"`
			Phase     string  `json:"phase"`
			Path      *string `json:"path"`
		} `json:"provenance"`
	}
	if json.Unmarshal(line, &event) != nil ||
		event.Type != "session.checkpoint" ||
		event.Provenance.Component != "agent" ||
		event.Provenance.Phase != "agent" ||
		event.Provenance.Path == nil ||
		*event.Provenance.Path != "agent-stdio.log" ||
		!isJSONObject(event.Data) {
		return false
	}
	var data map[string]json.RawMessage
	if json.Unmarshal(event.Data, &data) != nil {
		return false
	}
	if len(data) == 0 {
		return true
	}
	var stepType string
	return json.Unmarshal(data["step_type"], &stepType) == nil && stepType == "checkpoint"
}

func isCollectorSessionCheckpointLine(line []byte) bool {
	var event struct {
		Type       string `json:"type"`
		Provenance struct {
			Component string `json:"component"`
			Phase     string `json:"phase"`
			Path      string `json:"path"`
		} `json:"provenance"`
	}
	return json.Unmarshal(line, &event) == nil &&
		event.Type == "session.checkpoint" &&
		event.Provenance.Component == "collector" &&
		event.Provenance.Phase == "conclusion" &&
		event.Provenance.Path == "usage/aw_session.jsonl"
}

func rejectDuplicateJSONMembers(data []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	if err := consumeJSONValue(decoder); err != nil {
		return err
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return errors.New("unexpected trailing JSON")
	}
	return nil
}

func consumeJSONValue(decoder *json.Decoder) error {
	token, err := decoder.Token()
	if err != nil {
		return err
	}
	delim, isDelim := token.(json.Delim)
	if !isDelim {
		return nil
	}
	switch delim {
	case '{':
		seen := make(map[string]struct{})
		for decoder.More() {
			keyToken, err := decoder.Token()
			if err != nil {
				return err
			}
			key, ok := keyToken.(string)
			if !ok {
				return errors.New("object member name is not a string")
			}
			if _, duplicate := seen[key]; duplicate {
				return fmt.Errorf("duplicate JSON member %q", key)
			}
			seen[key] = struct{}{}
			if err := consumeJSONValue(decoder); err != nil {
				return err
			}
		}
		_, err = decoder.Token()
		return err
	case '[':
		for decoder.More() {
			if err := consumeJSONValue(decoder); err != nil {
				return err
			}
		}
		_, err = decoder.Token()
		return err
	default:
		return errors.New("unexpected JSON delimiter")
	}
}

// sessionCheckpointPrefix returns the exact bytes before a checkpoint record.
// Callers must verify the content before using the returned prefix.
func sessionCheckpointPrefix(content []byte) ([]byte, bool) {
	start := 0
	for start < len(content) {
		newline := bytes.IndexByte(content[start:], '\n')
		if newline < 0 {
			return content, false
		}
		end := start + newline
		if isCollectorSessionCheckpointLine(content[start:end]) {
			return content[:start], true
		}
		start = end + 1
	}
	return content, false
}
