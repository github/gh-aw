// This file provides shared infrastructure for updating GitHub entities.
//
// This file contains shared utilities for building update entity jobs (issues,
// pull requests, discussions, releases). These helpers extract common patterns
// used across the four update entity implementations to reduce code duplication
// and ensure consistency in configuration parsing and job generation.
//
// # Organization Rationale
//
// These update entity helpers are grouped here because they:
//   - Provide generic update entity functionality used by 4 entity types
//   - Share common configuration patterns (target, max, field updates)
//   - Support two field parsing modes (key existence vs. bool value)
//   - Enable DRY principles for update operations
//
// Domain-specific configuration types and parsers live in dedicated files:
//   - update_issue.go       — UpdateIssuesConfig, parseUpdateIssuesConfig
//   - update_discussion.go  — UpdateDiscussionsConfig, parseUpdateDiscussionsConfig
//   - update_pull_request.go — UpdatePullRequestsConfig, parseUpdatePullRequestsConfig
//   - update_release.go             — UpdateReleaseConfig, parseUpdateReleaseConfig
//
// This follows the helper file conventions documented in the developer instructions.
// See skills/developer/SKILL.md#helper-file-conventions for details.
//
// # Key Functions
//
// Configuration Parsing:
//   - parseUpdateEntityConfig() - Generic update entity configuration parser
//   - parseUpdateEntityBase() - Parse base configuration (max, target, target-repo)
//   - parseUpdateEntityConfigWithFields() - Parse config with entity-specific fields
//   - parseUpdateEntityBoolField() - Generic boolean field parser with mode support
//
// Field Parsing Modes:
//   - FieldParsingKeyExistence - Field presence indicates it can be updated (issues, discussions)
//   - FieldParsingBoolValue - Field's boolean value determines update permission (pull requests)
//
// # Usage Patterns
//
// The update entity helpers support two parsing strategies:
//
//  1. **Key Existence Mode** (for issues and discussions):
//     Fields are enabled if the key exists in config, regardless of value:
//     ```yaml
//     update-issue:
//     title: null    # Can update title (key exists)
//     body: null     # Can update body (key exists)
//     ```
//
//  2. **Bool Value Mode** (for body/footer fields in all entities):
//     Fields are enabled based on explicit boolean values.
//     Special case: null values are treated as true for backward compatibility:
//     ```yaml
//     update-issue:
//       body: true     # Explicitly enable body updates
//       body: false    # Explicitly disable body updates
//       body: null     # Treated as true (backward compatibility)
//       body:          # Same as null, treated as true
//     update-pull-request:
//       title: true    # Can update title
//       body: false    # Cannot update body
//     ```
//
// # When to Use vs Alternatives
//
// Use these helpers when:
//   - Implementing update operations for GitHub entities
//   - Parsing update entity configurations from workflow YAML
//   - Building update entity jobs with consistent patterns
//
// For create/close operations, see:
//   - create_*.go files for entity creation logic
//   - close_entity_helpers.go for entity close logic

package workflow

import (
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

var updateEntityHelpersLog = logger.New("workflow:update_entity_helpers")

// UpdateEntityType represents the type of entity being updated
type UpdateEntityType string

const (
	UpdateEntityIssue       UpdateEntityType = "issue"
	UpdateEntityPullRequest UpdateEntityType = "pull_request"
	UpdateEntityDiscussion  UpdateEntityType = "discussion"
	UpdateEntityRelease     UpdateEntityType = "release"
)

type UpdateEntityConfig = model.UpdateEntityConfig

// updateEntityConfigSetter is implemented by every entity-specific update config
// through the promoted setUpdateEntityConfig method of the embedded UpdateEntityConfig.
type updateEntityConfigSetter interface {
	SetUpdateEntityConfig(UpdateEntityConfig)
}

// updateEntityFooterField returns the field spec for the "footer" field, which is
// parsed identically (as a templatable bool) by every update entity parser.
func updateEntityFooterField(dest **string) UpdateEntityFieldSpec {
	return UpdateEntityFieldSpec{Name: "footer", Mode: FieldParsingTemplatableBool, StringDest: dest}
}

// UpdateEntityJobParams holds the parameters needed to build an update entity job
type UpdateEntityJobParams struct {
	EntityType      UpdateEntityType
	ConfigKey       string // e.g., "update-issue", "update-pull-request"
	JobName         string // e.g., "update_issue", "update_pull_request"
	StepName        string // e.g., "Update Issue", "Update Pull Request"
	ScriptGetter    func() string
	PermissionsFunc func() *Permissions
	CustomEnvVars   []string                 // Type-specific environment variables
	Outputs         map[string]string        // Type-specific outputs
	Condition       conditions.ConditionNode // Job condition expression
}

// UpdateEntityJobBuilder encapsulates entity-specific configuration for building update jobs
type UpdateEntityJobBuilder struct {
	EntityType          UpdateEntityType
	ConfigKey           string
	JobName             string
	StepName            string
	ScriptGetter        func() string
	PermissionsFunc     func() *Permissions
	BuildCustomEnvVars  func(*UpdateEntityConfig) []string
	BuildOutputs        func() map[string]string
	BuildEventCondition func(string) conditions.ConditionNode // Optional: builds event condition if target is empty
}

// parseUpdateEntityConfig is a generic function to parse update entity configurations
func (c *safeOutputDecoder) parseUpdateEntityConfig(outputMap map[string]any, params UpdateEntityJobParams, logger *logger.Logger, parseSpecificFields func(map[string]any, *UpdateEntityConfig)) *UpdateEntityConfig {
	if configData, exists := outputMap[params.ConfigKey]; exists {
		logger.Printf("Parsing %s configuration", params.ConfigKey)
		config := &UpdateEntityConfig{}

		if configMap, ok := configData.(map[string]any); ok {
			// Parse target config (target, target-repo) with validation
			targetConfig, isInvalid := ParseTargetConfig(configMap)
			if isInvalid {
				logger.Printf("Invalid target-repo configuration for %s", params.ConfigKey)
				return nil
			}
			config.SafeOutputTargetConfig = targetConfig
			updateEntityHelpersLog.Printf("Parsed target config for %s: target=%s", params.ConfigKey, targetConfig.Target)

			// Parse type-specific fields if provided
			if parseSpecificFields != nil {
				parseSpecificFields(configMap, config)
			}

			// Parse common base fields with default max of 1
			safeoutputs.ParseBase(configMap, &config.BaseSafeOutputConfig, 1)
		} else {
			// If configData is nil or not a map, still set the default max
			config.Max = defaultIntStr(1)
		}

		return config
	}

	return nil
}

// parseUpdateEntityBase is a helper that reduces scaffolding duplication across update entity parsers.
// It handles the common pattern of:
//  1. Building UpdateEntityJobParams
//  2. Calling parseUpdateEntityConfig
//  3. Checking for nil result
//  4. Returning the base config and config map for entity-specific field parsing
//
// Returns:
//   - baseConfig: The parsed base configuration (nil if parsing failed)
//   - configMap: The entity-specific config map for additional field parsing (nil if not present)
//
// Callers should check if baseConfig is nil before proceeding with entity-specific parsing.
func (c *safeOutputDecoder) parseUpdateEntityBase(
	outputMap map[string]any,
	entityType UpdateEntityType,
	configKey string,
	logger *logger.Logger,
) (*UpdateEntityConfig, map[string]any) {
	// Build params for base config parsing
	params := UpdateEntityJobParams{
		EntityType: entityType,
		ConfigKey:  configKey,
	}

	// Parse the base config (common fields like max, target, target-repo)
	baseConfig := c.parseUpdateEntityConfig(outputMap, params, logger, nil)
	if baseConfig == nil {
		return nil, nil
	}

	// Extract the config map for entity-specific field parsing
	var configMap map[string]any
	if configData, exists := outputMap[configKey]; exists {
		if cm, ok := configData.(map[string]any); ok {
			configMap = cm
		}
	}

	return baseConfig, configMap
}

// FieldParsingMode determines how boolean fields are parsed from the config
type FieldParsingMode int

const (
	// FieldParsingKeyExistence mode: Field presence (even if nil) indicates it can be updated
	// Used by update-issue and update-discussion
	FieldParsingKeyExistence FieldParsingMode = iota
	// FieldParsingBoolValue mode: Field's boolean value determines if it can be updated.
	// Special case: nil values are treated as true for backward compatibility.
	// Used by body/footer fields in all update entities.
	FieldParsingBoolValue
	// FieldParsingTemplatableBool mode: Field accepts a literal boolean or a GitHub Actions
	// expression string (e.g. "${{ inputs.show-footer }}"). The parsed value is stored as a
	// *string in the StringDest field of UpdateEntityFieldSpec.
	FieldParsingTemplatableBool
)

// parseUpdateEntityBoolField is a generic helper that parses boolean fields from config maps
// based on the specified parsing mode.
//
// Parameters:
//   - configMap: The entity-specific configuration map
//   - fieldName: The name of the field to parse (e.g., "title", "body", "status")
//   - mode: The parsing mode (FieldParsingKeyExistence or FieldParsingBoolValue)
//
// Returns:
//   - *bool: A pointer to bool if the field should be enabled, nil if disabled
//
// Behavior by mode:
//   - FieldParsingKeyExistence: Returns new(bool) if key exists, nil otherwise
//   - FieldParsingBoolValue: Returns &boolValue if key exists and is bool.
//     Special case: if key exists with nil value (e.g., body: null), returns &true
//     for backward compatibility. Returns nil for other non-bool values (invalid config).
func parseUpdateEntityBoolField(configMap map[string]any, fieldName string, mode FieldParsingMode) *bool {
	if configMap == nil {
		return nil
	}

	val, exists := configMap[fieldName]
	if !exists {
		return nil
	}

	switch mode {
	case FieldParsingKeyExistence:
		// Key presence (even if nil) indicates field can be updated
		return new(bool) // Allocate a new bool pointer (defaults to false)

	case FieldParsingBoolValue:
		// Parse actual boolean value from config
		if boolVal, ok := val.(bool); ok {
			return &boolVal
		}
		// If value is explicitly nil (not a bool), treat as true (explicit enablement)
		// This maintains backward compatibility where body: null enables the field
		if val == nil {
			trueVal := true
			return &trueVal
		}
		// For other non-bool values (like strings), return nil (invalid config)
		return nil

	default:
		return nil
	}
}

// parseUpdateEntityStringBoolField parses a FieldParsingTemplatableBool field from a config map.
// It pre-processes the value to normalise literal booleans to strings, then returns the value
// as *string.  Returns nil when the field is absent.
func parseUpdateEntityStringBoolField(configMap map[string]any, fieldName string, debugLog *logger.Logger) *string {
	if configMap == nil {
		return nil
	}
	if _, exists := configMap[fieldName]; !exists {
		return nil
	}
	if err := preprocessBoolFieldAsString(configMap, fieldName, debugLog); err != nil {
		if debugLog != nil {
			debugLog.Printf("Invalid %s value: %v", fieldName, err)
		}
		return nil
	}
	if strVal, ok := configMap[fieldName].(string); ok {
		return &strVal
	}
	return nil
}

// UpdateEntityFieldSpec defines a boolean field to be parsed from config
type UpdateEntityFieldSpec struct {
	Name       string           // Field name in config (e.g., "title", "body", "status")
	Mode       FieldParsingMode // Parsing mode for this field
	Dest       **bool           // Pointer to the destination field (used with FieldParsingKeyExistence / FieldParsingBoolValue)
	StringDest **string         // Pointer to the destination string field (used with FieldParsingTemplatableBool)
}

// UpdateEntityParseOptions holds options for parsing entity-specific configuration
type UpdateEntityParseOptions struct {
	EntityType   UpdateEntityType        // Type of entity being parsed
	ConfigKey    string                  // Config key (e.g., "update-issue")
	Logger       *logger.Logger          // Logger for this entity type
	Fields       []UpdateEntityFieldSpec // Field specifications to parse
	CustomParser func(map[string]any)    // Optional custom field parser
	// AfterBaseParse is called with the parsed base config before entity-specific
	// fields are parsed. This lets callers copy the base config into their own
	// struct first, so field specs that point at promoted base fields (such as
	// Footer) are not overwritten afterwards.
	AfterBaseParse func(*UpdateEntityConfig)
}

// parseUpdateEntityConfigWithFields is a generic helper that reduces scaffolding duplication
// across update entity parsers by handling:
// 1. Calling parseUpdateEntityBase to get base config and config map
// 2. Parsing entity-specific bool fields according to field specs
// 3. Calling optional custom parser for special fields
//
// This eliminates the repetitive pattern of:
//
//	baseConfig, configMap := c.parseUpdateEntityBase(...)
//	if baseConfig == nil { return nil }
//	cfg := &SpecificConfig{UpdateEntityConfig: *baseConfig}
//	cfg.Field1 = parseUpdateEntityBoolField(configMap, "field1", mode)
//	cfg.Field2 = parseUpdateEntityBoolField(configMap, "field2", mode)
//	...
//
// Returns nil if parsing fails, otherwise parsing is done in-place via field specs.
func (c *safeOutputDecoder) parseUpdateEntityConfigWithFields(
	outputMap map[string]any,
	opts UpdateEntityParseOptions,
) (*UpdateEntityConfig, map[string]any) {
	updateEntityHelpersLog.Printf("Parsing update entity config with fields: entity=%s, config_key=%s, fields=%d", opts.EntityType, opts.ConfigKey, len(opts.Fields))

	// Parse base configuration using helper
	baseConfig, configMap := c.parseUpdateEntityBase(
		outputMap,
		opts.EntityType,
		opts.ConfigKey,
		opts.Logger,
	)
	if baseConfig == nil {
		return nil, nil
	}

	// Let the caller copy the base config before entity-specific fields are parsed,
	// so field specs writing to promoted base fields are not clobbered afterwards.
	if opts.AfterBaseParse != nil {
		opts.AfterBaseParse(baseConfig)
	}

	// Parse entity-specific bool fields according to specs
	for _, field := range opts.Fields {
		if field.Mode == FieldParsingTemplatableBool {
			if field.StringDest != nil {
				*field.StringDest = parseUpdateEntityStringBoolField(configMap, field.Name, opts.Logger)
			}
		} else {
			if field.Dest != nil {
				*field.Dest = parseUpdateEntityBoolField(configMap, field.Name, field.Mode)
			}
		}
	}

	// Call custom parser if provided (e.g., for AllowedLabels in discussions)
	if opts.CustomParser != nil && configMap != nil {
		opts.CustomParser(configMap)
	}

	updateEntityHelpersLog.Printf("Completed parsing update entity config: entity=%s", opts.EntityType)
	return baseConfig, configMap
}

// parseUpdateEntityConfigTyped is a generic helper that eliminates the final
// scaffolding duplication in update entity parsers.
//
// It handles the complete parsing flow:
//  1. Creates entity-specific config struct
//  2. Builds field specs with pointers to config fields
//  3. Calls parseUpdateEntityConfigWithFields, which copies the base config into
//     the entity-specific struct before parsing entity-specific fields
//  4. Checks for nil result (early return)
//  5. Returns typed config
//
// Type parameters:
//   - T: The entity-specific config type (must embed UpdateEntityConfig)
//   - PT: *T, inferred automatically; constrained to types that embed UpdateEntityConfig
//     so the base config can be assigned without enumerating entity types
//
// Parameters:
//   - c: safe-output decoder
//   - outputMap: The safe-outputs configuration map
//   - entityType: Type of entity (issue, pull request, discussion, release)
//   - configKey: Config key in YAML (e.g., "update-issue")
//   - logger: Logger for this entity type
//   - buildFields: Function that receives the config struct and returns field specs
//   - customParser: Optional custom parser for special fields (can be nil)
//
// Returns:
//   - *T: Pointer to the parsed and populated config struct, or nil if parsing failed
//
// Usage example:
//
//	func (c *safeOutputDecoder) parseUpdateIssuesConfig(outputMap map[string]any) *UpdateIssuesConfig {
//	    return parseUpdateEntityConfigTyped(c, outputMap,
//	        UpdateEntityIssue, "update-issue", updateIssueLog,
//	        func(cfg *UpdateIssuesConfig) []UpdateEntityFieldSpec {
//	            return []UpdateEntityFieldSpec{
//	                {Name: "status", Mode: FieldParsingKeyExistence, Dest: &cfg.Status},
//	                {Name: "title", Mode: FieldParsingKeyExistence, Dest: &cfg.Title},
//	                {Name: "body", Mode: FieldParsingKeyExistence, Dest: &cfg.Body},
//	            }
//	        }, nil)
//	}
func parseUpdateEntityConfigTyped[T any, PT interface {
	*T
	updateEntityConfigSetter
}](
	c *safeOutputDecoder,
	outputMap map[string]any,
	entityType UpdateEntityType,
	configKey string,
	logger *logger.Logger,
	buildFields func(*T) []UpdateEntityFieldSpec,
	customParser func(map[string]any, *T),
) *T {
	// Create entity-specific config struct
	cfg := new(T)

	// Build field specs with pointers to config fields
	fields := buildFields(cfg)

	// Build parsing options
	opts := UpdateEntityParseOptions{
		EntityType: entityType,
		ConfigKey:  configKey,
		Logger:     logger,
		Fields:     fields,
		// Assign the base config through the promoted setter on the embedded
		// UpdateEntityConfig before entity-specific fields are parsed, so field
		// specs targeting promoted base fields (e.g. Footer) survive.
		AfterBaseParse: func(baseConfig *UpdateEntityConfig) {
			PT(cfg).SetUpdateEntityConfig(*baseConfig)
		},
	}

	// Add custom parser wrapper if provided
	if customParser != nil {
		opts.CustomParser = func(cm map[string]any) {
			customParser(cm, cfg)
		}
	}

	// Parse base config and entity-specific fields; the base config is assigned to
	// cfg via AfterBaseParse before entity-specific fields are parsed.
	baseConfig, _ := c.parseUpdateEntityConfigWithFields(outputMap, opts)
	if baseConfig == nil {
		return nil
	}

	return cfg
}
