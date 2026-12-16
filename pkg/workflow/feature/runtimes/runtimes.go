// Package runtimes owns decoding, validation, and import resolution for the
// workflow's runtimes setting.
package runtimes

import (
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"

	"github.com/github/gh-aw/pkg/logger"
)

var log = logger.New("workflow:runtimes")

// FieldName is the top-level frontmatter key for runtime overrides.
const FieldName = "runtimes"

// maxExactFloatInt is the largest integer magnitude (2^53) that IEEE-754
// float64 can represent without precision loss.
const maxExactFloatInt = float64(1 << 53)

var runtimeIDPattern = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// Entry holds the decoded settings for a single runtime (for example,
// runtimes.node or runtimes.python).
type Entry struct {
	Version           string
	If                string
	ActionRepo        string
	ActionVersion     string
	Cooldown          *bool
	RunInstallScripts *bool
}

// Config holds the decoded runtimes section for one workflow (main or
// imported). Its zero value means no runtimes were configured.
type Config struct {
	Entries map[string]Entry

	skippedNodeInstallScripts bool
}

// Enabled reports whether at least one runtime entry is configured.
func (c Config) Enabled() bool {
	return len(c.Entries) > 0
}

// Resolved holds resolved runtimes settings for a compiled workflow.
//
// Merged holds the combined main-and-imported entries (matching compiler
// precedence where imported entries replace earlier or main entries wholesale
// for the same runtime ID). Main holds only the main workflow's entries so
// main-only readers do not inherit imported runtime overrides.
// RunInstallScripts is true when the main workflow or any imported workflow
// sets runtimes.node.run-install-scripts: true.
type Resolved struct {
	Merged            map[string]Entry
	Main              map[string]Entry
	RunInstallScripts bool
}

// Decode decodes and validates a workflow's runtimes section.
// Absent, nil, or empty sections return the zero Config.
func Decode(section any) (Config, error) {
	if section == nil {
		return Config{}, nil
	}

	raw, ok := section.(map[string]any)
	if !ok {
		return Config{}, fmt.Errorf("runtimes must be an object, got %T", section)
	}
	if len(raw) == 0 {
		return Config{}, nil
	}

	entries := make(map[string]Entry, len(raw))
	for _, runtimeID := range slices.Sorted(maps.Keys(raw)) {
		if !runtimeIDPattern.MatchString(runtimeID) {
			return Config{}, fmt.Errorf("runtimes.%s: runtime ID must start with a lowercase letter and contain only lowercase letters, digits, or hyphens", runtimeID)
		}

		entryMap, ok := raw[runtimeID].(map[string]any)
		if !ok || entryMap == nil {
			return Config{}, fmt.Errorf("runtimes.%s must be an object, got %T", runtimeID, raw[runtimeID])
		}

		entry, err := decodeEntry(runtimeID, entryMap)
		if err != nil {
			return Config{}, err
		}
		entries[runtimeID] = entry
	}

	log.Printf("Decoded %d runtime entry(ies)", len(entries))
	return Config{Entries: entries}, nil
}

// DecodeRelaxed decodes runtime overrides in non-workflow Markdown imports.
// It ignores unrelated metadata without converting an invalid version into a
// versionless runtime setup.
func DecodeRelaxed(section any) Config {
	raw, ok := section.(map[string]any)
	if !ok || len(raw) == 0 {
		return Config{}
	}
	cfg := Config{}
	for id, value := range raw {
		fields, ok := value.(map[string]any)
		if !ok || fields == nil || !runtimeIDPattern.MatchString(id) {
			continue
		}
		var entry Entry
		var valid, invalidVersion bool
		for key, field := range fields {
			if key == "version" && field == nil {
				log.Printf("Ignoring null version in relaxed runtime %s", id)
				invalidVersion = true
				continue
			}
			if err := decodeEntryProperty(&entry, id, key, field); err != nil {
				log.Printf("Ignoring relaxed runtime property: %v", err)
				invalidVersion = invalidVersion || key == "version"
				continue
			}
			valid = true
		}
		if invalidVersion {
			if id == "node" && entry.RunInstallScripts != nil && *entry.RunInstallScripts {
				cfg.skippedNodeInstallScripts = true
			}
			continue
		}
		if !valid && len(fields) > 0 {
			continue
		}
		if cfg.Entries == nil {
			cfg.Entries = make(map[string]Entry)
		}
		cfg.Entries[id] = entry
	}
	return cfg
}

// DecodeVersion decodes a single runtime version value (string or finite
// number) to its canonical string form. Nil decodes to "".
func DecodeVersion(raw any) (string, error) {
	switch v := raw.(type) {
	case nil:
		return "", nil
	case string:
		return v, nil
	case int:
		return strconv.Itoa(v), nil
	case int64:
		return strconv.FormatInt(v, 10), nil
	case uint64:
		return strconv.FormatUint(v, 10), nil
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return "", fmt.Errorf("must be a finite number or string, got %v", v)
		}
		if math.Trunc(v) == v && v >= -maxExactFloatInt && v <= maxExactFloatInt {
			return strconv.FormatInt(int64(v), 10), nil
		}
		return strconv.FormatFloat(v, 'g', -1, 64), nil
	default:
		return "", fmt.Errorf("must be a string or number, got %T", raw)
	}
}

// Resolve merges decoded main and ordered imported runtime configurations
// without mutating any input.
//
// Precedence matches existing compiler behavior:
//   - Merged starts with main entries and applies each import in order, with
//     later imports replacing earlier or main entries wholesale per runtime ID.
//   - Main retains only the main workflow's entries.
//   - RunInstallScripts is enabled if main or any import sets
//     runtimes.node.run-install-scripts: true. Unlike the old merged-entry
//     check, an import replacing Node settings does not cancel the main opt-in.
func Resolve(main Config, imports []Config) Resolved {
	mainEntries := cloneEntries(main.Entries)
	merged := cloneEntries(main.Entries)
	runInstallScripts := hasNodeRunInstallScripts(main)

	for _, imp := range imports {
		if hasNodeRunInstallScripts(imp) {
			runInstallScripts = true
		}
		if len(imp.Entries) == 0 {
			continue
		}
		if merged == nil {
			merged = make(map[string]Entry, len(imp.Entries))
		}
		for _, runtimeID := range slices.Sorted(maps.Keys(imp.Entries)) {
			merged[runtimeID] = cloneEntry(imp.Entries[runtimeID])
		}
	}

	if len(merged) == 0 && len(mainEntries) == 0 && !runInstallScripts {
		return Resolved{}
	}

	log.Printf("Resolved runtimes: merged=%d, main=%d, runInstallScripts=%t", len(merged), len(mainEntries), runInstallScripts)
	return Resolved{
		Merged:            merged,
		Main:              mainEntries,
		RunInstallScripts: runInstallScripts,
	}
}

func decodeEntry(runtimeID string, raw map[string]any) (Entry, error) {
	var entry Entry
	for _, key := range slices.Sorted(maps.Keys(raw)) {
		if err := decodeEntryProperty(&entry, runtimeID, key, raw[key]); err != nil {
			return Entry{}, err
		}
	}
	return entry, nil
}

func decodeEntryProperty(entry *Entry, runtimeID, key string, val any) error {
	var err error
	switch key {
	case "version":
		entry.Version, err = DecodeVersion(val)
		if err != nil {
			return fmt.Errorf("runtimes.%s.version %w", runtimeID, err)
		}
	case "if":
		entry.If, err = decodeOptionalString(runtimeID, key, val)
	case "action-repo":
		entry.ActionRepo, err = decodeOptionalString(runtimeID, key, val)
	case "action-version":
		entry.ActionVersion, err = decodeOptionalString(runtimeID, key, val)
	case "cooldown":
		entry.Cooldown, err = decodeOptionalBool(runtimeID, key, val)
	case "run-install-scripts":
		entry.RunInstallScripts, err = decodeOptionalBool(runtimeID, key, val)
	default:
		return fmt.Errorf("runtimes.%s has unknown property %q", runtimeID, key)
	}
	return err
}

func decodeOptionalString(runtimeID, key string, val any) (string, error) {
	if val == nil {
		return "", nil
	}
	s, ok := val.(string)
	if !ok {
		return "", fmt.Errorf("runtimes.%s.%s must be a string, got %T", runtimeID, key, val)
	}
	return s, nil
}

func decodeOptionalBool(runtimeID, key string, val any) (*bool, error) {
	if val == nil {
		return nil, nil
	}
	b, ok := val.(bool)
	if !ok {
		return nil, fmt.Errorf("runtimes.%s.%s must be a boolean, got %T", runtimeID, key, val)
	}
	return &b, nil
}

func hasNodeRunInstallScripts(cfg Config) bool {
	if cfg.skippedNodeInstallScripts {
		return true
	}
	node, ok := cfg.Entries["node"]
	return ok && node.RunInstallScripts != nil && *node.RunInstallScripts
}

func cloneEntries(src map[string]Entry) map[string]Entry {
	if len(src) == 0 {
		return nil
	}
	dst := make(map[string]Entry, len(src))
	for id, entry := range src {
		dst[id] = cloneEntry(entry)
	}
	return dst
}

func cloneEntry(src Entry) Entry {
	dst := src
	if src.Cooldown != nil {
		v := *src.Cooldown
		dst.Cooldown = &v
	}
	if src.RunInstallScripts != nil {
		v := *src.RunInstallScripts
		dst.RunInstallScripts = &v
	}
	return dst
}
