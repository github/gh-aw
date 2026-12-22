package memory

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/slicedecode"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

const (
	// MaxLedgerConfigBase64Bytes bounds ledger configuration passed through the environment.
	MaxLedgerConfigBase64Bytes = 96 * 1024

	// DefaultLedgerName is the name assigned to concise single-ledger configs.
	DefaultLedgerName = "default"
	// MaxLedgerSchemaBytes bounds inline and external ledger JSON schemas.
	MaxLedgerSchemaBytes = 1024 * 1024

	defaultLedgerRecordKB              = 32
	defaultLedgerSegmentKB             = 100
	defaultLedgerPatchKB               = 10
	defaultLedgerCompactionSchedule    = "daily"
	defaultLedgerCompactionMinSegments = 32
	defaultLedgerCompactionMaxSegments = 128
	maxLedgerCompactionSegments        = 256
)

var (
	ledgerCompactionSchedules = []string{"daily", "weekly", "manual"}
	ledgerNamePattern         = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)
	ledgerKeyPattern          = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,63}$`)
)

// LedgerConfig describes one standalone ledger.
type LedgerConfig struct {
	Name         string         `json:"name"`
	Storage      string         `json:"storage,omitempty"`
	Type         string         `json:"type,omitempty"`
	Key          string         `json:"key,omitempty"`
	Schema       map[string]any `json:"schema,omitempty"`
	SchemaPath   string         `json:"-"`
	MaxRecordKB  int            `json:"max_record_kb"`
	MaxSegmentKB int            `json:"max_segment_kb"`
	MaxPatchKB   int            `json:"max_patch_kb"`
	BranchName   string         `json:"branch_name"`
	// Compaction is the maintenance-owned compaction policy. It is never sent to
	// agent jobs. A nil value means compaction is disabled for this ledger.
	Compaction *LedgerCompactionConfig `json:"-"`
}

// LedgerCompactionConfig configures Agentic Maintenance compaction for one ledger.
type LedgerCompactionConfig struct {
	Schedule    string `json:"schedule"`
	MinSegments int    `json:"min_segments"`
	MaxSegments int    `json:"max_segments"`
}

// LedgerToolConfig is the normalized tools.ledger configuration.
type LedgerToolConfig struct {
	Ledgers []LedgerConfig
}

// Enabled reports whether at least one standalone ledger is configured.
func (c *LedgerToolConfig) Enabled() bool { return c != nil && len(c.Ledgers) > 0 }

// HasCommentStorage reports whether any configured ledger uses comment-memory
// storage.
func (c *LedgerToolConfig) HasCommentStorage() bool {
	return c != nil && slices.ContainsFunc(c.Ledgers, func(ledger LedgerConfig) bool {
		return ledger.Storage == "comment-memory"
	})
}

// HasGeneralAppendTool reports whether any configured ledger uses the general
// ledger_append safe-output tool (as opposed to map/notes specialized tools).
func (c *LedgerToolConfig) HasGeneralAppendTool() bool {
	if c == nil {
		return false
	}
	for _, ledger := range c.Ledgers {
		if ledger.Type != "map" && ledger.Type != "notes" {
			return true
		}
	}
	return false
}

// CompactionEnabledLedgers returns the ledgers that Agentic Maintenance should
// compact.
func (c *LedgerToolConfig) CompactionEnabledLedgers() []LedgerConfig {
	if c == nil {
		return nil
	}
	var ledgers []LedgerConfig
	for _, ledger := range c.Ledgers {
		if ledger.Compaction != nil {
			ledgers = append(ledgers, ledger)
		}
	}
	return ledgers
}

// LedgerBranchName returns the default git branch name for a named ledger.
func LedgerBranchName(name string) string { return "ledgers/" + name }

// DecodeLedger decodes and validates a raw tools.ledger configuration.
func DecodeLedger(raw any) (*LedgerToolConfig, error) {
	if raw == nil {
		raw = map[string]any{}
	}
	root, ok := raw.(map[string]any)
	if !ok {
		return nil, errors.New("tools.ledger must be an object")
	}
	result := &LedgerToolConfig{}
	// A schema/limit property identifies the concise single-ledger form. All
	// other properties are names, which keeps the two forms unambiguous. Keep
	// these discriminator keys synchronized with isSingleLedgerMap in pkg/parser/tools_merger.go.
	single := false
	for key := range root {
		switch key {
		case "schema", "max-record-kb", "max-segment-kb", "max-patch-kb":
			single = true
		case "type", "key", "storage":
			_, scalar := root[key].(string)
			single = single || scalar
		case "compaction":
			single = single || isLedgerCompactionValue(root[key])
		case "replay":
			if replay, ok := root[key].(map[string]any); ok {
				_, hasScript := replay["script"]
				_, hasConfig := replay["config"]
				if hasScript || hasConfig {
					return nil, errors.New("tools.ledger.replay is no longer supported; use a built-in type: log, set, map, table, counter, notes")
				}
			}
		}
	}
	if single || len(root) == 0 {
		cfg, err := parseLedgerConfig(DefaultLedgerName, root)
		if err != nil {
			return nil, err
		}
		result.Ledgers = []LedgerConfig{cfg}
		return result, nil
	}
	names := make([]string, 0, len(root))
	for name := range root {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		cfgMap, ok := root[name].(map[string]any)
		if !ok {
			return nil, fmt.Errorf("tools.ledger.%s must be an object", name)
		}
		cfg, err := parseLedgerConfig(name, cfgMap)
		if err != nil {
			return nil, err
		}
		result.Ledgers = append(result.Ledgers, cfg)
	}
	return result, nil
}

func parseLedgerConfig(name string, raw map[string]any) (LedgerConfig, error) {
	if !ledgerNamePattern.MatchString(name) {
		return LedgerConfig{}, fmt.Errorf("tools.ledger name %q must contain only letters, numbers, hyphens, and underscores", name)
	}
	cfg := LedgerConfig{
		Name:         name,
		BranchName:   LedgerBranchName(name),
		MaxRecordKB:  defaultLedgerRecordKB,
		MaxSegmentKB: defaultLedgerSegmentKB,
		MaxPatchKB:   defaultLedgerPatchKB,
		Compaction:   defaultLedgerCompactionConfig(),
	}
	for key, value := range raw {
		switch key {
		case "storage":
			storage, ok := value.(string)
			if !ok || (storage != "git" && storage != "comment-memory") {
				return LedgerConfig{}, fmt.Errorf("tools.ledger.%s.storage must be git or comment-memory", name)
			}
			cfg.Storage = storage
		case "type", "key":
			if err := setLedgerTypeField(&cfg, key, value); err != nil {
				return LedgerConfig{}, err
			}
		case "schema":
			if err := setLedgerSchema(&cfg, value); err != nil {
				return LedgerConfig{}, err
			}
		case "compaction":
			compaction, err := parseLedgerCompactionConfig(name, value)
			if err != nil {
				return LedgerConfig{}, err
			}
			cfg.Compaction = compaction
		case "replay":
			return LedgerConfig{}, fmt.Errorf("tools.ledger.%s.replay is no longer supported; use a built-in type: log, set, map, table, counter, notes", name)
		case "max-record-kb", "max-segment-kb", "max-patch-kb":
			number, ok := parseLedgerLimit(value)
			if !ok {
				return LedgerConfig{}, fmt.Errorf("tools.ledger.%s.%s must be a positive integer", name, key)
			}
			switch key {
			case "max-record-kb":
				if number > defaultLedgerRecordKB {
					return LedgerConfig{}, fmt.Errorf("tools.ledger.%s.max-record-kb cannot exceed %d", name, defaultLedgerRecordKB)
				}
				cfg.MaxRecordKB = number
			case "max-segment-kb":
				cfg.MaxSegmentKB = number
			default:
				cfg.MaxPatchKB = number
			}
		default:
			return LedgerConfig{}, fmt.Errorf("tools.ledger.%s has unsupported property %q", name, key)
		}
	}
	if cfg.Storage == "comment-memory" {
		if _, explicit := raw["compaction"]; explicit && cfg.Compaction != nil {
			return LedgerConfig{}, fmt.Errorf("tools.ledger.%s: comment-memory storage does not support compaction; omit compaction or set it to false", name)
		}
		cfg.Compaction = nil
		cfg.BranchName = ""
	}
	if err := validateLedgerTypeConfig(cfg); err != nil {
		return LedgerConfig{}, err
	}
	return cfg, nil
}

func setLedgerSchema(cfg *LedgerConfig, value any) error {
	switch schema := value.(type) {
	case string:
		if schema == "" || !filepath.IsLocal(schema) || strings.ContainsAny(schema, `\${{}`) {
			return fmt.Errorf("tools.ledger.%s.schema must be a repository-relative path without expressions or traversal", cfg.Name)
		}
		cfg.SchemaPath = schema
	case map[string]any:
		if err := ValidateLedgerSchema(schema); err != nil {
			return fmt.Errorf("tools.ledger.%s.schema: %w", cfg.Name, err)
		}
		cfg.Schema = schema
	default:
		return fmt.Errorf("tools.ledger.%s.schema must be a path or JSON Schema object", cfg.Name)
	}
	return nil
}

func setLedgerTypeField(cfg *LedgerConfig, field string, value any) error {
	text, ok := value.(string)
	if field == "type" {
		if !ok || !slices.Contains([]string{"log", "set", "map", "table", "counter", "notes"}, text) {
			return fmt.Errorf("tools.ledger.%s.type must be one of: log, set, map, table, counter, notes", cfg.Name)
		}
		cfg.Type = text
	} else {
		if !ok || !ledgerKeyPattern.MatchString(text) {
			return fmt.Errorf("tools.ledger.%s.key must be a valid primary key field", cfg.Name)
		}
		cfg.Key = text
	}
	return nil
}

func validateLedgerTypeConfig(cfg LedgerConfig) error {
	name := cfg.Name
	if cfg.MaxRecordKB > cfg.MaxSegmentKB {
		return fmt.Errorf("tools.ledger.%s.max-record-kb cannot exceed max-segment-kb", name)
	}
	if (cfg.Type == "table") != (cfg.Key != "") {
		return fmt.Errorf("tools.ledger.%s.key is required only for type: table", name)
	}
	if (cfg.Type == "counter" || cfg.Type == "notes") && (cfg.Schema != nil || cfg.SchemaPath != "") {
		return fmt.Errorf("tools.ledger.%s.%s does not accept a value schema", name, cfg.Type)
	}
	return nil
}

func defaultLedgerCompactionConfig() *LedgerCompactionConfig {
	return &LedgerCompactionConfig{
		Schedule:    defaultLedgerCompactionSchedule,
		MinSegments: defaultLedgerCompactionMinSegments,
		MaxSegments: defaultLedgerCompactionMaxSegments,
	}
}

// isLedgerCompactionValue reports whether value looks like a compaction policy
// rather than a named ledger definition. Keep synchronized with
// isSingleLedgerMap in pkg/parser/tools_merger.go.
func isLedgerCompactionValue(value any) bool {
	switch typed := value.(type) {
	case bool:
		return true
	case map[string]any:
		for key := range typed {
			switch key {
			case "schedule", "min-segments", "max-segments", "script":
				return true
			}
		}
	}
	return false
}

func parseLedgerCompactionConfig(name string, value any) (*LedgerCompactionConfig, error) {
	switch typed := value.(type) {
	case bool:
		if !typed {
			return nil, nil
		}
		return defaultLedgerCompactionConfig(), nil
	case map[string]any:
		cfg := defaultLedgerCompactionConfig()
		maxSet := false
		for key, raw := range typed {
			switch key {
			case "schedule":
				schedule, ok := raw.(string)
				if !ok || !slices.Contains(ledgerCompactionSchedules, schedule) {
					return nil, fmt.Errorf("tools.ledger.%s.compaction.schedule must be one of: %s", name, strings.Join(ledgerCompactionSchedules, ", "))
				}
				cfg.Schedule = schedule
			case "min-segments", "max-segments":
				number, ok := parseLedgerLimit(raw)
				if !ok || number < 2 || number > maxLedgerCompactionSegments {
					return nil, fmt.Errorf("tools.ledger.%s.compaction.%s must be an integer between 2 and %d", name, key, maxLedgerCompactionSegments)
				}
				if key == "min-segments" {
					cfg.MinSegments = number
				} else {
					cfg.MaxSegments = number
					maxSet = true
				}
			case "script":
				return nil, fmt.Errorf("tools.ledger.%s.compaction.script is no longer supported; use the built-in compaction policy", name)
			default:
				return nil, fmt.Errorf("tools.ledger.%s.compaction has unsupported property %q (supported: schedule, min-segments, max-segments)", name, key)
			}
		}
		if !maxSet && cfg.MaxSegments < cfg.MinSegments {
			cfg.MaxSegments = cfg.MinSegments
		}
		if cfg.MaxSegments < cfg.MinSegments {
			return nil, fmt.Errorf("tools.ledger.%s.compaction.max-segments cannot be smaller than min-segments", name)
		}
		return cfg, nil
	default:
		return nil, fmt.Errorf("tools.ledger.%s.compaction must be a boolean or an object", name)
	}
}

func parseLedgerLimit(value any) (int, bool) {
	number, err := slicedecode.Int(value, "")
	if err != nil || number < 1 || number > 10240 {
		return 0, false
	}
	return number, true
}

type disabledSchemaLoader struct{}

func (disabledSchemaLoader) Load(url string) (any, error) {
	return nil, fmt.Errorf("external schema reference %q is not allowed", url)
}

// ValidateLedgerSchema validates size, nesting depth, expression exclusion, and
// JSON Schema compilation for an inline or externally loaded ledger schema.
func ValidateLedgerSchema(value map[string]any) error {
	encoded, err := json.Marshal(value)
	if err != nil || len(encoded) > MaxLedgerSchemaBytes {
		return errors.New("schema exceeds the maximum size")
	}
	if err := validateLedgerSchemaTree(value, 0); err != nil {
		return err
	}
	if err := compileLedgerSchema(encoded); err != nil {
		return fmt.Errorf("invalid JSON Schema: %w", err)
	}
	return nil
}

func compileLedgerSchema(encoded []byte) error {
	const schemaURL = "https://github.com/github/gh-aw/ledger.schema.json"
	compiler := jsonschema.NewCompiler()
	// Prevent jsonschema/v6's default FileLoader from reading local files from
	// inside the isolated slice package.
	compiler.UseLoader(disabledSchemaLoader{})
	compiler.AssertFormat()

	var schemaDoc any
	if err := json.Unmarshal(encoded, &schemaDoc); err != nil {
		return fmt.Errorf("failed to parse schema JSON: %w", err)
	}
	if err := compiler.AddResource(schemaURL, schemaDoc); err != nil {
		return fmt.Errorf("failed to add schema resource: %w", err)
	}
	if _, err := compiler.Compile(schemaURL); err != nil {
		return fmt.Errorf("failed to compile schema: %w", err)
	}
	return nil
}

func validateLedgerSchemaTree(value any, depth int) error {
	if depth > 32 {
		return errors.New("schema is too deeply nested")
	}
	switch node := value.(type) {
	case string:
		if strings.Contains(node, "${{") {
			return errors.New("schema cannot contain GitHub expressions")
		}
	case []any:
		for _, child := range node {
			if err := validateLedgerSchemaTree(child, depth+1); err != nil {
				return err
			}
		}
	case map[string]any:
		for key, child := range node {
			if strings.Contains(key, "${{") {
				return errors.New("schema cannot contain GitHub expressions")
			}
			if err := validateLedgerSchemaTree(child, depth+1); err != nil {
				return err
			}
		}
	}
	return nil
}
