package lockmanifest

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
)

type MarkdownMetadataRecord struct {
	SHA256     string            `json:"sha256"`
	Kind       string            `json:"kind"`
	Value      json.RawMessage   `json:"value"`
	References map[string]string `json:"references,omitempty"`
	Error      string            `json:"error,omitempty"`
}

type MarkdownMetadata struct {
	Version int                      `json:"version"`
	Records []MarkdownMetadataRecord `json:"records"`
}

// Catalog values retain only information absent from the two existing headers.
// References use JSON pointers so authored field names cannot collide with them.
func deduplicateMarkdownMetadata(header string, manifest *Manifest, records []MarkdownMetadataRecord) error {
	index := map[string]string{}
	for line := range strings.SplitSeq(header, "\n") {
		if source, found := strings.CutPrefix(line, "# gh-aw-metadata: "); found {
			var value any
			decoder := json.NewDecoder(strings.NewReader(source))
			if err := decoder.Decode(&value); err != nil {
				return err
			}
			var trailing any
			if err := decoder.Decode(&trailing); err != io.EOF {
				if err != nil {
					return fmt.Errorf("invalid trailing metadata header JSON: %w", err)
				}
				return errors.New("metadata header must contain exactly one JSON value")
			}
			indexMarkdownMetadataValues(index, value, "/metadata")
		}
	}
	if records == nil {
		return nil
	}
	encoded, err := json.Marshal(manifest)
	if err != nil {
		return err
	}
	var value map[string]any
	if err := json.Unmarshal(encoded, &value); err != nil {
		return err
	}
	delete(value, "markdown_metadata")
	for _, key := range []string{"agent_metadata", "metadata_refs", "metadata_errors"} {
		delete(value, key)
	}
	indexMarkdownMetadataValues(index, value, "/manifest")
	for i, record := range records {
		if record.Error != "" {
			continue
		}
		var value any
		if err := json.Unmarshal(record.Value, &value); err != nil {
			return err
		}
		record.References = map[string]string{}
		value = deduplicateMarkdownMetadataValue(value, "", index, record.References)
		record.Value, err = json.Marshal(value)
		if err != nil {
			return err
		}
		records[i] = record
	}
	return populateManifestMetadata(manifest, records)
}

func populateManifestMetadata(manifest *Manifest, records []MarkdownMetadataRecord) error {
	hashes, err := abbreviatedMetadataHashes(records)
	if err != nil {
		return err
	}
	manifest.AgentMetadata = map[string]json.RawMessage{}
	manifest.MetadataRefs = map[string]map[string]string{}
	manifest.MetadataErrors = map[string]string{}
	for _, record := range records {
		if record.Kind != "artifact" {
			return fmt.Errorf("invalid Markdown metadata kind: %q", record.Kind)
		}
		hash := hashes[record.SHA256]
		key := record.Kind + ":" + hash
		var value any
		if err := json.Unmarshal(record.Value, &value); err != nil {
			return err
		}
		object, mapping := value.(map[string]any)
		empty := value == nil || (mapping && len(object) == 0)
		if !empty {
			manifest.AgentMetadata[hash] = record.Value
		}
		if len(record.References) > 0 {
			manifest.MetadataRefs[key] = record.References
		}
		if record.Error != "" {
			manifest.MetadataErrors[key] = record.Error
		}
	}
	return nil
}

const metadataHashPrefixLength = 20

func abbreviatedMetadataHashes(records []MarkdownMetadataRecord) (map[string]string, error) {
	hashes := map[string]string{}
	for _, record := range records {
		digest, err := hex.DecodeString(record.SHA256)
		if err != nil || len(digest) != 32 || hex.EncodeToString(digest) != record.SHA256 {
			return nil, fmt.Errorf("invalid Markdown metadata SHA256: %q", record.SHA256)
		}
		hashes[record.SHA256] = ""
	}
	for hash := range hashes {
		for length := metadataHashPrefixLength; length <= len(hash); length++ {
			prefix := hash[:length]
			collision := false
			for other := range hashes {
				if other != hash && strings.HasPrefix(other, prefix) {
					collision = true
					break
				}
			}
			if !collision {
				hashes[hash] = prefix
				break
			}
		}
	}
	return hashes, nil
}

func metadataPointerPart(key string) string {
	return strings.ReplaceAll(strings.ReplaceAll(key, "~", "~0"), "/", "~1")
}

func appendMetadataPointer(pointer, key string) string {
	return pointer + "/" + metadataPointerPart(key) //nolint:manualpathconcat // JSON pointers must preserve empty and dot segments; path.Join would corrupt them.
}

func indexMarkdownMetadataValues(index map[string]string, value any, pointer string) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return
	}
	if pointer != "/metadata" && pointer != "/manifest" {
		if _, exists := index[string(encoded)]; !exists {
			index[string(encoded)] = pointer
		}
	}
	switch item := value.(type) {
	case map[string]any:
		for _, key := range sortedMetadataKeys(item) {
			indexMarkdownMetadataValues(index, item[key], appendMetadataPointer(pointer, key))
		}
	case []any:
		for i, child := range item {
			indexMarkdownMetadataValues(index, child, fmt.Sprintf("%s/%d", pointer, i))
		}
	}
}

func sortedMetadataKeys(value map[string]any) []string {
	keys := make([]string, 0, len(value))
	for key := range value {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

func deduplicateMarkdownMetadataValue(value any, pointer string, index, references map[string]string) any {
	encoded, err := json.Marshal(value)
	if err == nil {
		if source, exists := index[string(encoded)]; exists {
			references[pointer] = source
			return nil
		}
	}
	switch item := value.(type) {
	case map[string]any:
		for _, key := range sortedMetadataKeys(item) {
			child := appendMetadataPointer(pointer, key)
			item[key] = deduplicateMarkdownMetadataValue(item[key], child, index, references)
			if _, referenced := references[child]; referenced {
				delete(item, key)
			}
		}
	case []any:
		for i, child := range item {
			item[i] = deduplicateMarkdownMetadataValue(child, fmt.Sprintf("%s/%d", pointer, i), index, references)
		}
	}
	return value
}

// Header returns the manifest comment without changing the activation catalog.
// A nil catalog preserves extracted metadata; an empty catalog clears it.
func (m Manifest) Header(header string, records []MarkdownMetadataRecord) (string, error) {
	if err := deduplicateMarkdownMetadata(header, &m, slices.Clone(records)); err != nil {
		return "", fmt.Errorf("cannot deduplicate Markdown metadata: %w", err)
	}
	encoded, err := m.ToJSON()
	if err != nil {
		return "", err
	}
	// Header JSON is data, not an Actions expression-bearing YAML value.
	return "# gh-aw-manifest: " + strings.ReplaceAll(encoded, "${{", `\u0024{{`) + "\n", nil
}
