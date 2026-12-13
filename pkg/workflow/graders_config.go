// Package workflow - Deterministic graders configuration types and parser.
package workflow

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
	"github.com/github/gh-aw/pkg/jsonutil"
	"github.com/github/gh-aw/pkg/logger"
)

var gradersConfigLog = logger.New("workflow:graders_config")

// BuiltinGraderMeta describes a built-in deterministic grader with its default metadata.
type BuiltinGraderMeta struct {
	ID          string
	Name        string
	Description string
	Unit        string
	Direction   string // "higher_is_better" | "lower_is_better"; empty when the measurement has no inherent direction
	Threshold   *float64
	Max         *float64
	Min         *float64
}

// BuiltinGraderRegistry is the ordered list of all built-in grader
// definitions, in the order of the catalog the runtime graders load.
var BuiltinGraderRegistry, builtinGraderLoadErr = loadBuiltinGraderRegistry(setup.BuiltinGraders)

func loadBuiltinGraderRegistry(catalog []byte) ([]BuiltinGraderMeta, error) {
	decoder := json.NewDecoder(bytes.NewReader(catalog))
	if token, err := decoder.Token(); err != nil || token != json.Delim('{') {
		return nil, errors.New("embedded grader catalog must be a JSON object")
	}
	var registry []BuiltinGraderMeta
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
		var meta BuiltinGraderMeta
		if err := decoder.Decode(&meta); err != nil {
			return nil, fmt.Errorf("decode embedded grader %q: %w", id, err)
		}
		meta.ID = id
		registry = append(registry, meta)
	}
	return registry, nil
}

// BuiltinGraderIDs is the ordered list of built-in grader IDs (derived from registry).
var BuiltinGraderIDs = func() []string {
	ids := make([]string, 0, len(BuiltinGraderRegistry))
	for _, m := range BuiltinGraderRegistry {
		ids = append(ids, m.ID)
	}
	return ids
}()

// builtinGraderMetaByID is a lookup map for BuiltinGraderRegistry.
var builtinGraderMetaByID = func() map[string]*BuiltinGraderMeta {
	m := make(map[string]*BuiltinGraderMeta, len(BuiltinGraderRegistry))
	for i := range BuiltinGraderRegistry {
		m[BuiltinGraderRegistry[i].ID] = &BuiltinGraderRegistry[i]
	}
	return m
}()

// GraderDefinition represents a single grader entry in the graders map.
type GraderDefinition struct {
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

// GradersConfig holds deterministic grader configuration. Built-ins run in
// conclusion; executable JavaScript runs in the downstream graders job.
type GradersConfig struct {
	// Graders is the map of grader ID to definition.
	Graders map[string]*GraderDefinition
}

// HasGraders returns true when the config contains at least one enabled grader.
func (gc *GradersConfig) HasGraders() bool {
	if gc == nil {
		return false
	}
	for _, g := range gc.Graders {
		if g.Enabled == nil || *g.Enabled {
			return true
		}
	}
	return false
}

// EnabledGraderIDs returns the sorted list of enabled grader IDs.
func (gc *GradersConfig) EnabledGraderIDs() []string {
	if gc == nil {
		return nil
	}
	enabledSet := make(map[string]struct{})
	for id, g := range gc.Graders {
		if g.Enabled == nil || *g.Enabled {
			enabledSet[id] = struct{}{}
		}
	}
	// Stable canonical order.
	var result []string
	for _, bid := range BuiltinGraderIDs {
		if _, ok := enabledSet[bid]; ok {
			result = append(result, bid)
		}
	}
	var custom []string
	for id := range enabledSet {
		if _, builtin := builtinGraderMetaByID[id]; !builtin {
			custom = append(custom, id)
		}
	}
	slices.Sort(custom)
	result = append(result, custom...)
	return result
}

// CustomGraderIDs returns enabled custom graders in stable order.
func (gc *GradersConfig) CustomGraderIDs() []string {
	var ids []string
	for _, id := range gc.EnabledGraderIDs() {
		if _, builtin := builtinGraderMetaByID[id]; !builtin {
			ids = append(ids, id)
		}
	}
	return ids
}

// DefaultGraderIDs is the ordered runtime allowlist. Graders requiring a
// reference or workflow-specific configuration remain opt-in.
var DefaultGraderIDs, defaultGraderLoadErr = loadDefaultGraderIDs()

func loadDefaultGraderIDs() ([]string, error) {
	if builtinGraderLoadErr != nil {
		return nil, builtinGraderLoadErr
	}
	var ids []string

	if err := json.Unmarshal(setup.DefaultGraders, &ids); err != nil {
		return nil, fmt.Errorf("decode embedded grader defaults: %w", err)
	}
	for _, id := range ids {
		if builtinGraderMetaByID[id] == nil {
			return nil, fmt.Errorf("embedded grader defaults reference unknown built-in %q", id)
		}
	}
	return ids, nil
}

// graderIDPattern validates grader IDs: lowercase alphanumeric + hyphens, 1-64 chars.
var graderIDPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)

// parseGradersFromFrontmatter extracts and validates the graders configuration from the
// raw frontmatter map. Fast built-ins are enabled even when the field is absent.
//
// Supported forms:
//
//	# Zero-config: fast built-ins enabled
//	graders: {}
//
//	# Selective disable
//	graders:
//	  loops:
//	    enabled: false
//
//	# Built-in with threshold override
//	graders:
//	  tool-success-rate:
//	    threshold: 0.95
func (c *Compiler) parseGradersFromFrontmatter(frontmatter map[string]any) (*GradersConfig, error) { //nolint:largefunc
	if defaultGraderLoadErr != nil {
		return nil, defaultGraderLoadErr
	}
	raw := frontmatter["graders"]
	cfg := &GradersConfig{
		Graders: make(map[string]*GraderDefinition),
	}
	for _, id := range DefaultGraderIDs {
		cfg.Graders[id] = builtinDefFromMeta(builtinGraderMetaByID[id])
	}
	if raw == nil {
		return cfg, nil
	}

	m, ok := raw.(map[string]any)
	if !ok {
		return nil, errors.New("graders must be a map of grader IDs to configuration objects (or {} for all built-in defaults). Example:\ngraders:\n  tool-success-rate:\n    enabled: true")
	}

	if len(m) == 0 {
		return cfg, nil
	}

	// Parse explicit entries
	seenNormalizedIDs := make(map[string]string, len(m))
	for id, entryRaw := range m {
		rawID := id
		id = strings.TrimSpace(id)
		if existingRawID, exists := seenNormalizedIDs[id]; exists {
			return nil, fmt.Errorf("graders has duplicate id %q after normalization. Remove whitespace variants (for example %q and %q)", id, existingRawID, rawID)
		}
		seenNormalizedIDs[id] = rawID
		if !graderIDPattern.MatchString(id) {
			return nil, fmt.Errorf("graders has invalid id %q: must match %s", id, graderIDPattern.String())
		}

		meta, isBuiltin := builtinGraderMetaByID[id]
		def := &GraderDefinition{ID: id, Name: id}
		if isBuiltin {
			def = builtinDefFromMeta(meta)
		} else if id == "operational-value" {
			def.Name = "Operational Value"
			def.Direction = "higher_is_better"
		}
		def.Explicit = true
		if entryRaw == nil {
			if !isBuiltin {
				if id == "operational-value" {
					return nil, errors.New("graders.operational-value requires script: restricted JavaScript over the unified session")
				}
				return nil, fmt.Errorf("graders.%s requires a JavaScript script over the in-memory session", id)
			}
			cfg.Graders[id] = def
			continue
		}

		entry, ok := entryRaw.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("graders.%s must be a map or null, got %T. Example:\ngraders:\n  %s:\n    enabled: true", id, entryRaw, id)
		}

		if err := parseGraderEntryFields(def, entry, id); err != nil {
			return nil, err
		}
		if id == "operational-value" && def.Script == "" {
			return nil, errors.New("graders.operational-value requires script: restricted JavaScript over the unified session")
		}
		if !isBuiltin && id != "operational-value" && def.Script == "" {
			return nil, fmt.Errorf("graders.%s requires a JavaScript script over the in-memory session", id)
		}
		if def.Threshold != nil && def.Direction == "" {
			return nil, fmt.Errorf("graders.%s.direction is required when declaring a threshold without a default direction", id)
		}

		cfg.Graders[id] = def
	}

	enabledCount := len(cfg.EnabledGraderIDs())
	gradersConfigLog.Printf("Parsed %d grader definitions (%d enabled)", len(cfg.Graders), enabledCount)
	return cfg, nil
}

// builtinDefFromMeta creates a GraderDefinition from built-in metadata.
func builtinDefFromMeta(meta *BuiltinGraderMeta) *GraderDefinition {
	def := &GraderDefinition{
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

// parseGraderEntryFields parses individual fields from a grader entry map into the definition.
func parseGraderEntryFields(def *GraderDefinition, entry map[string]any, id string) error { //nolint:largefunc
	for key := range entry {
		if key == "run" {
			if id == "operational-value" {
				return errors.New("graders.operational-value.run has been removed; use graders.operational-value.script with restricted JavaScript")
			}
			return fmt.Errorf("graders.%s.run is unsupported; use graders.%s.script with restricted JavaScript", id, id)
		}
		switch key {
		case "enabled", "name", "description", "unit", "direction", "threshold", "max", "min", "config", "script":
		default:
			return fmt.Errorf("graders.%s.%s is not supported; use data-only built-in configuration or an inline JavaScript script for a custom grader", id, key)
		}
	}
	if raw, exists := entry["script"]; exists {
		if _, builtin := builtinGraderMetaByID[id]; builtin {
			return fmt.Errorf("graders.%s.script cannot override a built-in grader; choose a custom grader ID", id)
		}
		script, valid := raw.(string)
		if !valid || strings.TrimSpace(script) == "" || len(script) > 256*1024 {
			return fmt.Errorf("graders.%s.script must be nonempty JavaScript of at most 256 KiB", id)
		}
		def.Script = script
	}
	if v, ok := entry["enabled"]; ok {
		b, ok := v.(bool)
		if !ok {
			return fmt.Errorf("graders.%s.enabled must be a boolean, got %T", id, v)
		}
		def.Enabled = &b
	}

	if v, ok := entry["name"]; ok {
		s, ok := v.(string)
		if !ok {
			return fmt.Errorf("graders.%s.name must be a string, got %T", id, v)
		}
		def.Name = s
	}
	if v, ok := entry["description"]; ok {
		s, ok := v.(string)
		if !ok {
			return fmt.Errorf("graders.%s.description must be a string, got %T", id, v)
		}
		def.Description = s
	}
	if v, ok := entry["unit"]; ok {
		s, ok := v.(string)
		if !ok {
			return fmt.Errorf("graders.%s.unit must be a string, got %T", id, v)
		}
		def.Unit = s
	}
	if v, ok := entry["direction"]; ok {
		s, ok := v.(string)
		if !ok {
			return fmt.Errorf("graders.%s.direction must be a string, got %T", id, v)
		}
		if s != "higher_is_better" && s != "lower_is_better" {
			return fmt.Errorf("graders.%s.direction must be 'higher_is_better' or 'lower_is_better', got %q", id, s)
		}
		def.Direction = s
	}
	if err := parseOptionalFloat(entry, "threshold", id, &def.Threshold); err != nil {
		return err
	}
	if err := parseOptionalFloat(entry, "max", id, &def.Max); err != nil {
		return err
	}
	if err := parseOptionalFloat(entry, "min", id, &def.Min); err != nil {
		return err
	}

	if v, ok := entry["config"]; ok {
		m, ok := v.(map[string]any)
		if !ok {
			return fmt.Errorf("graders.%s.config must be an object, got %T", id, v)
		}
		def.Config = m
		if mode, found := m["evidence-mode"]; found && def.Script == "" {
			if err := validateGraderEvidenceMode(def, mode); err != nil {
				return err
			}
		}
		if id == "post-compaction-repetition-rate" || id == "post-compaction-recall-rate" {
			if raw, found := m["action-window"]; found {
				n, valid := extractIntField(raw)
				if !valid || n < 1 || n > 1000 {
					return fmt.Errorf("graders.%s.config.action-window must be an integer from 1 to 1000", id)
				}
			}
		}
	}

	return nil
}

func validateGraderEvidenceMode(def *GraderDefinition, raw any) error {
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

// parseOptionalFloat parses an optional float64 field from a map.
func parseOptionalFloat(m map[string]any, key string, graderID string, target **float64) error {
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

func deepMergeMaps(dst, src map[string]any) map[string]any {
	if dst == nil {
		dst = make(map[string]any)
	}
	for key, value := range src {
		if current, ok := dst[key]; ok {
			currentMap, currentIsMap := current.(map[string]any)
			incomingMap, incomingIsMap := value.(map[string]any)
			if currentIsMap && incomingIsMap {
				dst[key] = deepMergeMaps(currentMap, incomingMap)
				continue
			}
		}
		dst[key] = value
	}
	return dst
}

func mergeImportedGradersFrontmatter(frontmatter map[string]any, importedGraders string) (map[string]any, error) {
	if strings.TrimSpace(importedGraders) == "" {
		return frontmatter, nil
	}

	mergedGraders := make(map[string]any)
	for line := range strings.SplitSeq(importedGraders, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var imported map[string]any
		if err := jsonutil.UnmarshalString(line, &imported); err != nil {
			return nil, fmt.Errorf("imported graders configuration is not valid JSON: %w", err)
		}
		mergedGraders = deepMergeMaps(mergedGraders, imported)
	}

	if raw, ok := frontmatter["graders"].(map[string]any); ok {
		mergedGraders = deepMergeMaps(mergedGraders, raw)
	}
	if len(mergedGraders) == 0 {
		return frontmatter, nil
	}

	mergedFrontmatter := make(map[string]any, len(frontmatter)+1)
	maps.Copy(mergedFrontmatter, frontmatter)
	mergedFrontmatter["graders"] = mergedGraders
	return mergedFrontmatter, nil
}

// ParseGradersFromFrontmatter is a public standalone convenience wrapper.
func ParseGradersFromFrontmatter(frontmatter map[string]any) (*GradersConfig, error) {
	var c Compiler
	return c.parseGradersFromFrontmatter(frontmatter)
}
