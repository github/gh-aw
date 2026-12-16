// Package graders owns decoding, import merging, defaults, and validation for
// the top-level graders frontmatter setting.
package graders

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strings"

	"github.com/github/gh-aw/actions/setup"
	"github.com/github/gh-aw/pkg/logger"
)

var log = logger.New("workflow:graders")

// FieldName is the top-level frontmatter key for deterministic graders.
const FieldName = "graders"

const maxScriptBytes = 256 * 1024

// BuiltinMeta describes a built-in deterministic grader with its default metadata.
type BuiltinMeta struct {
	ID          string
	Name        string
	Description string
	Unit        string
	Direction   string // "higher_is_better" | "lower_is_better"; empty when the measurement has no inherent direction
	Threshold   *float64
	Max         *float64
	Min         *float64
}

// BuiltinRegistry is the ordered list of all built-in grader definitions, in
// the order of the catalog the runtime graders load.
var BuiltinRegistry, builtinLoadErr = loadBuiltinRegistry(setup.BuiltinGraders)

func loadBuiltinRegistry(catalog []byte) ([]BuiltinMeta, error) {
	decoder := json.NewDecoder(bytes.NewReader(catalog))
	if token, err := decoder.Token(); err != nil || token != json.Delim('{') {
		return nil, errors.New("embedded grader catalog must be a JSON object")
	}
	var registry []BuiltinMeta
	seen := map[string]struct{}{}
	for decoder.More() {
		key, err := decoder.Token()
		if err != nil {
			return nil, fmt.Errorf("decode embedded grader catalog: %w", err)
		}
		id, ok := key.(string)
		if !ok {
			return nil, errors.New("embedded grader catalog must be a JSON object")
		}
		if _, duplicate := seen[id]; duplicate {
			return nil, fmt.Errorf("embedded grader catalog repeats %q", id)
		}
		seen[id] = struct{}{}
		var meta BuiltinMeta
		if err := decoder.Decode(&meta); err != nil {
			return nil, fmt.Errorf("decode embedded grader %q: %w", id, err)
		}
		meta.ID = id
		registry = append(registry, meta)
	}
	return registry, nil
}

// BuiltinIDs is the ordered list of built-in grader IDs (derived from BuiltinRegistry).
var BuiltinIDs = func() []string {
	ids := make([]string, 0, len(BuiltinRegistry))
	for _, m := range BuiltinRegistry {
		ids = append(ids, m.ID)
	}
	return ids
}()

var builtinMetaByID = func() map[string]*BuiltinMeta {
	m := make(map[string]*BuiltinMeta, len(BuiltinRegistry))
	for i := range BuiltinRegistry {
		m[BuiltinRegistry[i].ID] = &BuiltinRegistry[i]
	}
	return m
}()

// BuiltinMetaByID returns the built-in metadata for id, or nil if id is not a built-in grader.
func BuiltinMetaByID(id string) *BuiltinMeta {
	return builtinMetaByID[id]
}

// DefaultIDs is the ordered runtime allowlist. Graders requiring a reference
// or workflow-specific configuration remain opt-in.
var DefaultIDs, defaultLoadErr = loadDefaultIDs()

func loadDefaultIDs() ([]string, error) {
	if builtinLoadErr != nil {
		return nil, builtinLoadErr
	}
	var ids []string
	if err := json.Unmarshal(setup.DefaultGraders, &ids); err != nil {
		return nil, fmt.Errorf("decode embedded grader defaults: %w", err)
	}
	for _, id := range ids {
		if builtinMetaByID[id] == nil {
			return nil, fmt.Errorf("embedded grader defaults reference unknown built-in %q", id)
		}
	}
	return ids, nil
}

// LoadErr returns any startup error loading the embedded grader catalog or defaults.
func LoadErr() error {
	return defaultLoadErr
}

// graderIDPattern validates grader IDs: lowercase alphanumeric + hyphens, 1-64 chars.
var graderIDPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)

// Entry holds a partial grader declaration from a single workflow before import
// merging, defaults, and cross-field validation. Nil fields mean "not specified
// in this declaration" so higher-precedence declarations only override fields
// they explicitly supply.
type Entry struct {
	Enabled     *bool
	Name        *string
	Description *string
	Unit        *string
	Direction   *string
	Threshold   *float64
	Max         *float64
	Min         *float64
	Config      map[string]any
	Script      *string
}

// Config holds the decoded partial graders declaration for one workflow (main
// or imported). Its zero value means the graders field was absent or null.
type Config struct {
	// Entries maps normalized grader ID to its partial field overrides.
	// A nil *Entry represents an explicit YAML null (e.g. `loops:`), which
	// resets any earlier imported overrides for that grader back to defaults.
	Entries map[string]*Entry

	// rawIDs records the original map key whenever trimming whitespace changed
	// it, so Resolve can reject cross-file normalized ID collisions.
	rawIDs map[string]string
}

func (c Config) rawIDFor(id string) string {
	if raw, ok := c.rawIDs[id]; ok {
		return raw
	}
	return id
}

// Definition represents a single resolved grader entry in the graders map.
type Definition struct {
	ID          string         // grader identifier (must be unique)
	Explicit    bool           // declared in workflow frontmatter rather than implicitly enabled
	Enabled     *bool          // explicit enable/disable; nil means use default (true for built-ins)
	Name        string         // human-readable name (defaults from registry for built-ins)
	Description string         // description of the metric
	Unit        string         // e.g. "ratio", "count", "ms", "factor"
	Direction   string         // "higher_is_better" or "lower_is_better"
	Threshold   *float64       // quality threshold (pass/fail boundary)
	Max         *float64       // theoretical maximum
	Min         *float64       // theoretical minimum
	Config      map[string]any // arbitrary config passed to grader at runtime
	Script      string         // JavaScript executed only in the isolated graders job
}

// Resolved holds the merged, defaulted, and validated deterministic grader
// configuration. Built-ins run in conclusion; executable JavaScript runs in the
// downstream graders job.
type Resolved struct {
	// MainConfigured distinguishes an explicit graders: {} from defaults or imports alone.
	MainConfigured bool
	// Graders is the map of grader ID to definition.
	Graders map[string]*Definition
}

// HasGraders returns true when the config contains at least one enabled grader.
func (r *Resolved) HasGraders() bool {
	if r == nil {
		return false
	}
	for _, g := range r.Graders {
		if g.Enabled == nil || *g.Enabled {
			return true
		}
	}
	return false
}

// EnabledGraderIDs returns the sorted list of enabled grader IDs.
func (r *Resolved) EnabledGraderIDs() []string {
	if r == nil {
		return nil
	}
	enabledSet := make(map[string]struct{})
	for id, g := range r.Graders {
		if g.Enabled == nil || *g.Enabled {
			enabledSet[id] = struct{}{}
		}
	}
	// Stable canonical order: built-ins in catalog order, then sorted custom IDs.
	var result []string
	for _, bid := range BuiltinIDs {
		if _, ok := enabledSet[bid]; ok {
			result = append(result, bid)
		}
	}
	var custom []string
	for id := range enabledSet {
		if _, builtin := builtinMetaByID[id]; !builtin {
			custom = append(custom, id)
		}
	}
	slices.Sort(custom)
	result = append(result, custom...)
	return result
}

// CustomGraderIDs returns enabled custom graders in stable order.
func (r *Resolved) CustomGraderIDs() []string {
	var ids []string
	for _, id := range r.EnabledGraderIDs() {
		if _, builtin := builtinMetaByID[id]; !builtin {
			ids = append(ids, id)
		}
	}
	return ids
}

// Decode decodes a single workflow's graders section into a partial Config.
// Absent or null sections return the zero Config. Structural, key-name, and
// per-field type checks run here; completeness and cross-field validation run
// in Resolve after imported and main declarations are deep-merged.
func Decode(section any) (Config, error) {
	if section == nil {
		return Config{}, nil
	}

	m, ok := section.(map[string]any)
	if !ok {
		return Config{}, errors.New("graders must be a map of grader IDs to configuration objects (or {} for all built-in defaults). Example:\ngraders:\n  tool-success-rate:\n    enabled: true")
	}

	cfg := Config{
		Entries: make(map[string]*Entry, len(m)),
	}
	seenNormalizedIDs := make(map[string]string, len(m))
	for _, rawID := range slices.Sorted(maps.Keys(m)) {
		id := strings.TrimSpace(rawID)
		if existingRawID, exists := seenNormalizedIDs[id]; exists {
			return Config{}, fmt.Errorf("graders has duplicate id %q after normalization. Remove whitespace variants (for example %q and %q)", id, existingRawID, rawID)
		}
		seenNormalizedIDs[id] = rawID
		if !graderIDPattern.MatchString(id) {
			return Config{}, fmt.Errorf("graders has invalid id %q: must match %s", id, graderIDPattern.String())
		}
		if rawID != id {
			if cfg.rawIDs == nil {
				cfg.rawIDs = make(map[string]string)
			}
			cfg.rawIDs[id] = rawID
		}

		entryRaw := m[rawID]
		if entryRaw == nil {
			cfg.Entries[id] = nil
			continue
		}

		entryMap, ok := entryRaw.(map[string]any)
		if !ok {
			return Config{}, fmt.Errorf("graders.%s must be a map or null, got %T. Example:\ngraders:\n  %s:\n    enabled: true", id, entryRaw, id)
		}

		entry, err := decodeEntry(entryMap, id)
		if err != nil {
			return Config{}, err
		}
		cfg.Entries[id] = entry
	}

	return cfg, nil
}

func decodeEntry(raw map[string]any, id string) (*Entry, error) {
	for _, key := range slices.Sorted(maps.Keys(raw)) {
		if key == "run" {
			if id == "operational-value" {
				return nil, errors.New("graders.operational-value.run has been removed; use graders.operational-value.script with restricted JavaScript")
			}
			return nil, fmt.Errorf("graders.%s.run is unsupported; use graders.%s.script with restricted JavaScript", id, id)
		}
		switch key {
		case "enabled", "name", "description", "unit", "direction", "threshold", "max", "min", "config", "script":
		default:
			return nil, fmt.Errorf("graders.%s.%s is not supported; use data-only built-in configuration or an inline JavaScript script for a custom grader", id, key)
		}
	}

	entry := &Entry{}
	if v, exists := raw["script"]; exists {
		script, valid := v.(string)
		if !valid {
			return nil, fmt.Errorf("graders.%s.script must be nonempty JavaScript of at most 256 KiB", id)
		}
		entry.Script = &script
	}
	if v, ok := raw["enabled"]; ok {
		b, ok := v.(bool)
		if !ok {
			return nil, fmt.Errorf("graders.%s.enabled must be a boolean, got %T", id, v)
		}
		entry.Enabled = &b
	}
	if err := decodeOptionalString(raw, "name", id, &entry.Name); err != nil {
		return nil, err
	}
	if err := decodeOptionalString(raw, "description", id, &entry.Description); err != nil {
		return nil, err
	}
	if err := decodeOptionalString(raw, "unit", id, &entry.Unit); err != nil {
		return nil, err
	}
	if err := decodeOptionalString(raw, "direction", id, &entry.Direction); err != nil {
		return nil, err
	}
	if err := decodeOptionalFloat(raw, "threshold", id, &entry.Threshold); err != nil {
		return nil, err
	}
	if err := decodeOptionalFloat(raw, "max", id, &entry.Max); err != nil {
		return nil, err
	}
	if err := decodeOptionalFloat(raw, "min", id, &entry.Min); err != nil {
		return nil, err
	}
	if v, ok := raw["config"]; ok {
		m, ok := v.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("graders.%s.config must be an object, got %T", id, v)
		}
		entry.Config = cloneMap(m)
	}
	return entry, nil
}

// Resolve deep-merges partial grader declarations from imports (in order) and
// the main workflow (on top), applies built-in defaults, and validates the
// merged definitions once. Fast built-ins are enabled even when graders is
// absent.
func Resolve(main Config, imports []Config) (Resolved, error) {
	if defaultLoadErr != nil {
		return Resolved{}, defaultLoadErr
	}

	resolved := Resolved{
		MainConfigured: main.Entries != nil,
		Graders:        make(map[string]*Definition, len(DefaultIDs)),
	}
	for _, id := range DefaultIDs {
		resolved.Graders[id] = builtinDefFromMeta(builtinMetaByID[id])
	}

	explicitIDs := make(map[string]explicitFields)
	seenRawIDs := make(map[string]string)

	for _, imp := range imports {
		if err := applyConfig(&resolved, imp, explicitIDs, seenRawIDs); err != nil {
			return Resolved{}, err
		}
	}
	if err := applyConfig(&resolved, main, explicitIDs, seenRawIDs); err != nil {
		return Resolved{}, err
	}

	for _, id := range slices.Sorted(maps.Keys(explicitIDs)) {
		_, isBuiltin := builtinMetaByID[id]
		if err := validateResolvedDefinition(resolved.Graders[id], isBuiltin, explicitIDs[id]); err != nil {
			return Resolved{}, err
		}
	}

	log.Printf("Parsed %d grader definitions (%d enabled)", len(resolved.Graders), len(resolved.EnabledGraderIDs()))
	return resolved, nil
}

type explicitFields struct {
	script, direction bool
}

func applyConfig(
	resolved *Resolved,
	cfg Config,
	explicitIDs map[string]explicitFields,
	seenRawIDs map[string]string,
) error {
	for _, id := range slices.Sorted(maps.Keys(cfg.Entries)) {
		rawID := cfg.rawIDFor(id)
		if existingRawID, exists := seenRawIDs[id]; exists && existingRawID != rawID {
			return fmt.Errorf("graders has duplicate id %q after normalization. Remove whitespace variants (for example %q and %q)", id, existingRawID, rawID)
		}
		seenRawIDs[id] = rawID

		entry := cfg.Entries[id]
		if entry == nil {
			// Explicit null restores defaults and clears earlier imported overrides.
			resolved.Graders[id] = newExplicitDefinition(id)
			explicitIDs[id] = explicitFields{}
			continue
		}

		fields, seen := explicitIDs[id]
		if !seen {
			resolved.Graders[id] = newExplicitDefinition(id)
		}
		applyEntry(resolved.Graders[id], entry)
		fields.script = fields.script || entry.Script != nil
		fields.direction = fields.direction || entry.Direction != nil
		explicitIDs[id] = fields
	}
	return nil
}

func newExplicitDefinition(id string) *Definition {
	if meta, isBuiltin := builtinMetaByID[id]; isBuiltin {
		def := builtinDefFromMeta(meta)
		def.Explicit = true
		return def
	}
	def := &Definition{ID: id, Name: id, Explicit: true}
	if id == "operational-value" {
		def.Name = "Operational Value"
		def.Direction = "higher_is_better"
	}
	return def
}

func applyEntry(def *Definition, entry *Entry) {
	if entry.Script != nil {
		def.Script = *entry.Script
	}
	if entry.Enabled != nil {
		v := *entry.Enabled
		def.Enabled = &v
	}
	if entry.Name != nil {
		def.Name = *entry.Name
	}
	if entry.Description != nil {
		def.Description = *entry.Description
	}
	if entry.Unit != nil {
		def.Unit = *entry.Unit
	}
	if entry.Direction != nil {
		def.Direction = *entry.Direction
	}
	if entry.Threshold != nil {
		v := *entry.Threshold
		def.Threshold = &v
	}
	if entry.Max != nil {
		v := *entry.Max
		def.Max = &v
	}
	if entry.Min != nil {
		v := *entry.Min
		def.Min = &v
	}
	if entry.Config != nil {
		def.Config = mergeConfigInto(def.Config, entry.Config)
	}
}

func validateResolvedDefinition(def *Definition, isBuiltin bool, fields explicitFields) error {
	if fields.script {
		if isBuiltin {
			return fmt.Errorf("graders.%s.script cannot override a built-in grader; choose a custom grader ID", def.ID)
		}
		if strings.TrimSpace(def.Script) == "" || len(def.Script) > maxScriptBytes {
			return fmt.Errorf("graders.%s.script must be nonempty JavaScript of at most 256 KiB", def.ID)
		}
	}
	if fields.direction && def.Direction != "higher_is_better" && def.Direction != "lower_is_better" {
		return fmt.Errorf("graders.%s.direction must be 'higher_is_better' or 'lower_is_better', got %q", def.ID, def.Direction)
	}
	if def.Config != nil {
		if mode, found := def.Config["evidence-mode"]; found && def.Script == "" {
			if err := validateEvidenceMode(def, mode); err != nil {
				return err
			}
		}
		if def.ID == "post-compaction-repetition-rate" || def.ID == "post-compaction-recall-rate" {
			if raw, found := def.Config["action-window"]; found {
				n, valid := extractIntField(raw)
				if !valid || n < 1 || n > 1000 {
					return fmt.Errorf("graders.%s.config.action-window must be an integer from 1 to 1000", def.ID)
				}
			}
		}
	}
	if def.ID == "operational-value" && def.Script == "" {
		return errors.New("graders.operational-value requires script: restricted JavaScript over the unified session")
	}
	if !isBuiltin && def.ID != "operational-value" && def.Script == "" {
		return fmt.Errorf("graders.%s requires a JavaScript script over the in-memory session", def.ID)
	}
	if def.Threshold != nil && def.Direction == "" {
		return fmt.Errorf("graders.%s.direction is required when declaring a threshold without a default direction", def.ID)
	}
	return nil
}

func validateEvidenceMode(def *Definition, raw any) error {
	switch def.ID {
	case "peak-context-tokens", "mean-context-tokens", "p95-context-tokens", "context-depth-work", "output-weighted-context-depth", "context-window-utilization",
		"compaction-count", "compaction-failure-rate", "compaction-overhead-ratio", "compaction-retention-ratio", "compaction-tokens-reclaimed", "compaction-summary-tokens", "compaction-latency",
		"history-retrieval-count", "history-retrieval-hit-rate", "history-retrieval-failure-rate", "history-retrieval-tokens", "history-retrieval-latency", "history-retrieval-truncation-rate":
	default:
		return fmt.Errorf("graders.%s.config.evidence-mode is not supported by this grader", def.ID)
	}
	mode, ok := raw.(string)
	if !ok || mode != "observed" && mode != "whole-run" {
		return fmt.Errorf("graders.%s.config.evidence-mode must be observed or whole-run", def.ID)
	}
	if mode == "observed" && def.Threshold != nil {
		return fmt.Errorf("graders.%s.config.evidence-mode observed does not support a threshold", def.ID)
	}
	return nil
}

func builtinDefFromMeta(meta *BuiltinMeta) *Definition {
	def := &Definition{
		ID:          meta.ID,
		Name:        meta.Name,
		Description: meta.Description,
		Unit:        meta.Unit,
		Direction:   meta.Direction,
	}
	if meta.Threshold != nil {
		v := *meta.Threshold
		def.Threshold = &v
	}
	if meta.Max != nil {
		v := *meta.Max
		def.Max = &v
	}
	if meta.Min != nil {
		v := *meta.Min
		def.Min = &v
	}
	return def
}

func decodeOptionalString(m map[string]any, key, graderID string, target **string) error {
	v, ok := m[key]
	if !ok {
		return nil
	}
	s, ok := v.(string)
	if !ok {
		return fmt.Errorf("graders.%s.%s must be a string, got %T", graderID, key, v)
	}
	*target = &s
	return nil
}

func decodeOptionalFloat(m map[string]any, key, graderID string, target **float64) error {
	v, ok := m[key]
	if !ok {
		return nil
	}
	n, valid := extractFloat(v)
	if !valid {
		return fmt.Errorf("graders.%s.%s must be a number, got %T", graderID, key, v)
	}
	*target = &n
	return nil
}

func extractIntField(val any) (int, bool) {
	switch n := val.(type) {
	case int:
		if n < 0 {
			return 0, false
		}
		return n, true
	case int64:
		if n < 0 || n > math.MaxInt {
			return 0, false
		}
		return int(n), true
	case uint64:
		if n > uint64(math.MaxInt) {
			return 0, false
		}
		return int(n), true
	case float64:
		if n < 0 || n > float64(math.MaxInt) || n != math.Trunc(n) {
			return 0, false
		}
		return int(n), true
	}
	return 0, false
}

func extractFloat(raw any) (float64, bool) {
	var value float64
	switch number := raw.(type) {
	case float64:
		value = number
	case float32:
		value = float64(number)
	case int:
		value = float64(number)
	case int64:
		value = float64(number)
	case uint64:
		value = float64(number)
	default:
		return 0, false
	}
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, false
	}
	return value, true
}

func cloneMap(src map[string]any) map[string]any {
	if src == nil {
		return nil
	}
	out := make(map[string]any, len(src))
	for k, v := range src {
		if nested, ok := v.(map[string]any); ok {
			out[k] = cloneMap(nested)
			continue
		}
		out[k] = v
	}
	return out
}

// mergeConfigInto merges override into the resolver-owned dst map in place,
// cloning any incoming nested maps so decoded Config inputs are never mutated.
func mergeConfigInto(dst, override map[string]any) map[string]any {
	if dst == nil {
		return cloneMap(override)
	}
	for key, value := range override {
		if incomingMap, incomingIsMap := value.(map[string]any); incomingIsMap {
			if currentMap, currentIsMap := dst[key].(map[string]any); currentIsMap {
				dst[key] = mergeConfigInto(currentMap, incomingMap)
				continue
			}
			dst[key] = cloneMap(incomingMap)
			continue
		}
		dst[key] = value
	}
	return dst
}
