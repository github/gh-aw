package memory

import (
	"fmt"
	"math"
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/actionslanguageservice"
)

var validationLog = logger.New("workflow:memory_validation_config")

const (
	defaultValidationTimeoutMinutes = 1
	maxValidationTimeoutMinutes     = 5
)

// ValidationConfig configures optional custom JavaScript or JSON Schema
// validation for cache-memory, drive-memory, and repo-memory entries.
type ValidationConfig struct {
	Script         string             `yaml:"script,omitempty" json:"script,omitempty"`
	TimeoutMinutes int                `yaml:"timeout-minutes,omitempty" json:"timeout-minutes,omitempty"`
	JSONSchemas    []JSONSchemaConfig `yaml:"json-schemas,omitempty" json:"json-schemas,omitempty"`
}

// JSONSchemaConfig binds a JSON Schema to a file path or glob in memory.
type JSONSchemaConfig struct {
	File   string         `yaml:"file,omitempty" json:"file,omitempty"`
	Format string         `yaml:"format,omitempty" json:"format,omitempty"`
	Schema map[string]any `yaml:"schema" json:"schema"`
}

// IsValidCacheID reports whether id is a safe memory identifier matching
// ^[A-Za-z0-9_-]{1,64}$. This prevents path traversal when id is embedded in
// filesystem paths.
func IsValidCacheID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for _, c := range id {
		isLower := c >= 'a' && c <= 'z'
		isUpper := c >= 'A' && c <= 'Z'
		isDigit := c >= '0' && c <= '9'
		isAllowed := c == '_' || c == '-'
		if !isLower && !isUpper && !isDigit && !isAllowed {
			return false
		}
	}
	return true
}

// IsValidFileExtension reports whether s matches ^\.[A-Za-z0-9]+$ (e.g. ".json").
func IsValidFileExtension(s string) bool {
	if len(s) < 2 || s[0] != '.' {
		return false
	}
	for _, c := range s[1:] {
		isLower := c >= 'a' && c <= 'z'
		isUpper := c >= 'A' && c <= 'Z'
		isDigit := c >= '0' && c <= '9'
		if !isLower && !isUpper && !isDigit {
			return false
		}
	}
	return true
}

func validateNoDuplicateIDs[T any](items []T, idFunc func(T) string, onDuplicate func(string) error) error {
	seen := make(map[string]struct{}, len(items))
	for _, item := range items {
		id := idFunc(item)
		if _, duplicate := seen[id]; duplicate {
			return onDuplicate(id)
		}
		seen[id] = struct{}{}
	}
	return nil
}

func nestedYAMLExample(fieldName string, value any) string {
	parts := strings.Split(fieldName, ".")
	var b strings.Builder
	for i, part := range parts {
		indent := strings.Repeat("  ", i)
		if i == len(parts)-1 {
			fmt.Fprintf(&b, "%s%s: %v", indent, part, value)
		} else {
			fmt.Fprintf(&b, "%s%s:\n", indent, part)
		}
	}
	return b.String()
}

func validateIntRange(value, minVal, maxVal int, fieldName string) error {
	if value < minVal || value > maxVal {
		return fmt.Errorf("%s must be between %d and %d, got %d. Expected an integer in this inclusive range. Example:\n%s",
			fieldName, minVal, maxVal, value, nestedYAMLExample(fieldName, minVal))
	}
	return nil
}

func interpolationReferences(source string) [][]string {
	var paths [][]string
	spans, _ := actionslanguageservice.ExtractExpressions(source)
	for _, span := range spans {
		expression, err := actionslanguageservice.ParseSyntax(span.Content)
		if err == nil {
			paths = append(paths, actionslanguageservice.References(expression)...)
		}
	}
	return paths
}

func referenceHasPrefix(pathParts, prefix []string) bool {
	if len(pathParts) < len(prefix) {
		return false
	}
	for i, part := range prefix {
		if !strings.EqualFold(pathParts[i], part) {
			return false
		}
	}
	return true
}

// ParseAllowedExtensions parses and validates an allowed-extensions list.
func ParseAllowedExtensions(configMap map[string]any) ([]string, error) {
	raw, exists := configMap["allowed-extensions"]
	if !exists {
		return nil, nil
	}
	extensions, ok := raw.([]any)
	if !ok {
		return nil, nil
	}
	parsed := make([]string, 0, len(extensions))
	for _, rawExtension := range extensions {
		extension, ok := rawExtension.(string)
		if !ok {
			continue
		}
		if !IsValidFileExtension(extension) {
			return nil, fmt.Errorf("invalid allowed-extension %q: must start with '.' followed by alphanumeric characters only (e.g. .json). Example: json-schemas: [{file: \"data.json\", schema: {type: object}}]", extension)
		}
		parsed = append(parsed, extension)
	}
	return parsed, nil
}

// ParseValidationConfig parses and validates a memory validation block.
func ParseValidationConfig(configMap map[string]any, fieldPath string) (*ValidationConfig, error) {
	raw, ok := configMap["validation"]
	if !ok {
		if script, ok := configMap["validation-script"].(string); ok {
			validationLog.Printf("Using legacy validation-script field at %s", fieldPath)
			return normalizeValidationConfig(&ValidationConfig{Script: script}, fieldPath)
		}
		if script, ok := configMap["custom-validation"].(string); ok {
			validationLog.Printf("Using legacy custom-validation field at %s", fieldPath)
			return normalizeValidationConfig(&ValidationConfig{Script: script}, fieldPath)
		}
		return nil, nil
	}

	switch value := raw.(type) {
	case string:
		if value == "" {
			return nil, fmt.Errorf("%s.script must not be empty", fieldPath)
		}
		return normalizeValidationConfig(&ValidationConfig{Script: value}, fieldPath)
	case map[string]any:
		if _, exists := value["timeout"]; exists {
			validationLog.Printf("Rejecting deprecated timeout field at %s", fieldPath)
			return nil, fmt.Errorf("%s.timeout has been renamed to %s.timeout-minutes. Example:\n%s:\n  timeout-minutes: 1", fieldPath, fieldPath, fieldPath)
		}
		config := &ValidationConfig{}
		for key := range value {
			if key != "script" && key != "timeout-minutes" && key != "json-schemas" {
				return nil, fmt.Errorf("%s has unknown property %q (only script, timeout-minutes, and json-schemas are supported). Example: json-schemas: [{file: \"data.json\", schema: {type: object}}]", fieldPath, key)
			}
		}
		if scriptValue, exists := value["script"]; exists {
			script, ok := scriptValue.(string)
			if !ok || script == "" {
				return nil, fmt.Errorf("%s.script must be a non-empty string. Example: json-schemas: [{file: \"data.json\", schema: {type: object}}]", fieldPath)
			}
			config.Script = script
		}
		if timeout, exists := value["timeout-minutes"]; exists {
			parsed, err := parseValidationTimeoutMinutes(timeout, fieldPath+".timeout-minutes")
			if err != nil {
				return nil, err
			}
			config.TimeoutMinutes = parsed
		}
		if schemas, exists := value["json-schemas"]; exists {
			parsed, err := parseJSONSchemas(schemas, fieldPath+".json-schemas")
			if err != nil {
				return nil, err
			}
			config.JSONSchemas = parsed
		}
		return normalizeValidationConfig(config, fieldPath)
	default:
		return nil, fmt.Errorf("%s must be an object with script and optional timeout-minutes, or a script string. Example:\n%s:\n  script: \"throw new Error('invalid state')\"\n  timeout-minutes: 1", fieldPath, fieldPath)
	}
}

func parseValidationTimeoutMinutes(value any, fieldPath string) (int, error) {
	switch v := value.(type) {
	case int:
		return validateValidationTimeoutMinutes(v, fieldPath)
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) || v != math.Trunc(v) {
			return 0, fmt.Errorf("%s must be an integer number of minutes. Example: %s: 1", fieldPath, fieldPath)
		}
		if v < 1 || v > maxValidationTimeoutMinutes {
			return 0, fmt.Errorf("%s must be between 1 and %d minutes. Example: %s: 1", fieldPath, maxValidationTimeoutMinutes, fieldPath)
		}
		return validateValidationTimeoutMinutes(int(v), fieldPath)
	case uint64:
		if v > uint64(^uint(0)>>1) {
			return 0, fmt.Errorf("%s must be between 1 and %d minutes. Example: %s: 1", fieldPath, maxValidationTimeoutMinutes, fieldPath)
		}
		return validateValidationTimeoutMinutes(int(v), fieldPath)
	case string:
		parsed, err := strconv.Atoi(v)
		if err != nil {
			return 0, fmt.Errorf("%s must be an integer number of minutes. Example: %s: 1", fieldPath, fieldPath)
		}
		return validateValidationTimeoutMinutes(parsed, fieldPath)
	default:
		return 0, fmt.Errorf("%s must be an integer number of minutes. Example: %s: 1", fieldPath, fieldPath)
	}
}

func validateValidationTimeoutMinutes(timeout int, fieldPath string) (int, error) {
	if timeout < 1 || timeout > maxValidationTimeoutMinutes {
		return 0, fmt.Errorf("%s must be between 1 and %d minutes. Example: %s: 1", fieldPath, maxValidationTimeoutMinutes, fieldPath)
	}
	return timeout, nil
}

func normalizeValidationConfig(config *ValidationConfig, fieldPath string) (*ValidationConfig, error) {
	if config == nil {
		return nil, nil
	}
	if config.Script == "" && len(config.JSONSchemas) == 0 {
		return nil, fmt.Errorf("%s must configure script or a non-empty json-schemas list. Example: json-schemas: [{file: \"data.json\", schema: {type: object}}]", fieldPath)
	}
	if config.TimeoutMinutes == 0 {
		validationLog.Printf("Applying default timeout of %d minute(s) at %s", defaultValidationTimeoutMinutes, fieldPath)
		config.TimeoutMinutes = defaultValidationTimeoutMinutes
	}
	return config, nil
}

func parseJSONSchemas(raw any, fieldPath string) ([]JSONSchemaConfig, error) {
	entries, ok := raw.([]any)
	if !ok || len(entries) == 0 {
		return nil, fmt.Errorf("%s must be a non-empty list of file and schema declarations with optional format. Example: json-schemas: [{file: \"data.json\", schema: {type: object}}]", fieldPath)
	}
	schemas := make([]JSONSchemaConfig, 0, len(entries))
	seenFiles := make(map[string]struct{}, len(entries))
	for index, rawEntry := range entries {
		entryPath := fmt.Sprintf("%s[%d]", fieldPath, index)
		entry, ok := rawEntry.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("%s must be an object. Example: json-schemas: [{file: \"data.json\", schema: {type: object}}]", entryPath)
		}
		for key := range entry {
			if key != "file" && key != "format" && key != "schema" {
				return nil, fmt.Errorf("%s has unknown property %q (only file, format, and schema are supported). Example: json-schemas: [{file: \"data.json\", schema: {type: object}}]", entryPath, key)
			}
		}
		var file string
		if rawFile, exists := entry["file"]; exists {
			file, ok = rawFile.(string)
			if !ok || !validSchemaFilePath(file) {
				return nil, fmt.Errorf("%s.file must be a non-empty relative file path or glob without traversal. Example: json-schemas: [{file: \"data.json\", schema: {type: object}}]", entryPath)
			}
		} else if _, exists := entry["format"]; exists {
			return nil, fmt.Errorf("%s.format cannot be set when file is omitted; the format is inferred for each JSON or JSONL file. Example: json-schemas: [{file: \"data.json\", schema: {type: object}}]", entryPath)
		}
		if _, exists := seenFiles[file]; exists {
			return nil, fmt.Errorf("%s contains duplicate file target %q", fieldPath, file)
		}
		seenFiles[file] = struct{}{}
		var format string
		if rawFormat, exists := entry["format"]; exists {
			format, ok = rawFormat.(string)
			if !ok || (format != "json" && format != "jsonl") {
				return nil, fmt.Errorf("%s.format must be either json or jsonl. Example: json-schemas: [{file: \"data.json\", schema: {type: object}}]", entryPath)
			}
		}
		schema, ok := entry["schema"].(map[string]any)
		if !ok {
			return nil, fmt.Errorf("%s.schema must be an object. Example: json-schemas: [{file: \"data.json\", schema: {type: object}}]", entryPath)
		}
		if err := validateJSONSchema(schema, entryPath+".schema", 0); err != nil {
			return nil, err
		}
		schemas = append(schemas, JSONSchemaConfig{File: file, Format: format, Schema: schema})
	}
	return schemas, nil
}

func validSchemaFilePath(file string) bool {
	if file == "" || strings.ContainsAny(file, "\\?[]") || path.IsAbs(file) ||
		schemaDrivePattern.MatchString(file) || path.Clean(file) != file {
		return false
	}
	for segment := range strings.SplitSeq(file, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return false
		}
	}
	return true
}

var schemaDrivePattern = regexp.MustCompile(`^[A-Za-z]:`)

var supportedSchemaTypes = map[string]struct{}{
	"object": {}, "array": {}, "string": {}, "number": {}, "integer": {}, "boolean": {}, "null": {},
}

var supportedSchemaKeywords = map[string]struct{}{
	"type": {}, "enum": {}, "required": {}, "properties": {}, "additionalProperties": {}, "items": {}, "oneOf": {}, "anyOf": {},
}

func validateJSONSchema(schema map[string]any, fieldPath string, depth int) error {
	if depth > 32 {
		return fmt.Errorf("%s exceeds the maximum schema nesting depth of 32", fieldPath)
	}
	if _, hasOneOf := schema["oneOf"]; hasOneOf && len(schema) != 1 {
		return fmt.Errorf("%s cannot combine oneOf or anyOf with sibling constraints. Example: json-schemas: [{file: \"data.json\", schema: {type: object}}]", fieldPath)
	}
	if _, hasAnyOf := schema["anyOf"]; hasAnyOf && len(schema) != 1 {
		return fmt.Errorf("%s cannot combine oneOf or anyOf with sibling constraints. Example: json-schemas: [{file: \"data.json\", schema: {type: object}}]", fieldPath)
	}
	for key, value := range schema {
		if _, ok := supportedSchemaKeywords[key]; !ok {
			return fmt.Errorf("%s uses unsupported schema keyword %q. Example: json-schemas: [{file: \"data.json\", schema: {type: object}}]", fieldPath, key)
		}
		if err := validateJSONSchemaKeyword(key, value, fieldPath, depth); err != nil {
			return err
		}
	}
	return nil
}

func validateJSONSchemaKeyword(key string, value any, fieldPath string, depth int) error {
	switch key {
	case "type":
		return validateSchemaTypes(value, fieldPath)
	case "enum":
		return validateSchemaEnum(value, fieldPath)
	case "required":
		return validateSchemaRequired(value, fieldPath)
	case "additionalProperties":
		if value != false {
			return fmt.Errorf("%s supports only additionalProperties: false", fieldPath)
		}
	case "properties":
		return validateSchemaProperties(value, fieldPath, depth)
	case "items":
		child, ok := value.(map[string]any)
		if !ok {
			return fmt.Errorf("%s.items must be an object schema. Example: json-schemas: [{file: \"data.json\", schema: {type: object}}]", fieldPath)
		}
		return validateJSONSchema(child, fieldPath+".items", depth+1)
	case "oneOf", "anyOf":
		return validateSchemaAlternatives(value, key, fieldPath, depth)
	}
	return nil
}

func validateSchemaTypes(value any, fieldPath string) error {
	types, ok := value.([]any)
	if !ok {
		types = []any{value}
	}
	if len(types) == 0 {
		return fmt.Errorf("%s.type must be a supported type or a non-empty list of types. Example: json-schemas: [{file: \"data.json\", schema: {type: object}}]", fieldPath)
	}
	for _, rawType := range types {
		typeName, ok := rawType.(string)
		if !ok {
			return fmt.Errorf("%s.type must contain only supported type names. Example: json-schemas: [{file: \"data.json\", schema: {type: object}}]", fieldPath)
		}
		if _, ok := supportedSchemaTypes[typeName]; !ok {
			return fmt.Errorf("%s.type contains unsupported type %q. Example: json-schemas: [{file: \"data.json\", schema: {type: object}}]", fieldPath, typeName)
		}
	}
	return nil
}

func validateSchemaEnum(value any, fieldPath string) error {
	values, ok := value.([]any)
	if !ok || len(values) == 0 {
		return fmt.Errorf("%s.enum must be a non-empty list of primitive JSON values. Example: json-schemas: [{file: \"data.json\", schema: {type: object}}]", fieldPath)
	}
	for _, item := range values {
		switch typed := item.(type) {
		case nil, string, bool:
		case int:
			if int64(typed) > 1<<53-1 || int64(typed) < -(1<<53-1) {
				return fmt.Errorf("%s.enum integer values must be exactly representable. Example: json-schemas: [{file: \"data.json\", schema: {type: object}}]", fieldPath)
			}
		case int64:
			if typed > 1<<53-1 || typed < -(1<<53-1) {
				return fmt.Errorf("%s.enum integer values must be exactly representable. Example: json-schemas: [{file: \"data.json\", schema: {type: object}}]", fieldPath)
			}
		case uint:
			if uint64(typed) > 1<<53-1 {
				return fmt.Errorf("%s.enum integer values must be exactly representable. Example: json-schemas: [{file: \"data.json\", schema: {type: object}}]", fieldPath)
			}
		case uint64:
			if typed > 1<<53-1 {
				return fmt.Errorf("%s.enum integer values must be exactly representable. Example: json-schemas: [{file: \"data.json\", schema: {type: object}}]", fieldPath)
			}
		case float64:
			if math.IsNaN(typed) || math.IsInf(typed, 0) {
				return fmt.Errorf("%s.enum values must be finite JSON primitives. Example: json-schemas: [{file: \"data.json\", schema: {type: object}}]", fieldPath)
			}
			if math.Trunc(typed) == typed && math.Abs(typed) > 1<<53-1 {
				return fmt.Errorf("%s.enum integer values must be exactly representable. Example: json-schemas: [{file: \"data.json\", schema: {type: object}}]", fieldPath)
			}
		default:
			return fmt.Errorf("%s.enum must contain only primitive JSON values. Example: json-schemas: [{file: \"data.json\", schema: {type: object}}]", fieldPath)
		}
	}
	return nil
}

func validateSchemaRequired(value any, fieldPath string) error {
	fields, ok := value.([]any)
	if !ok {
		return fmt.Errorf("%s.required must be a list of strings. Example: json-schemas: [{file: \"data.json\", schema: {type: object}}]", fieldPath)
	}
	for _, field := range fields {
		if _, ok := field.(string); !ok {
			return fmt.Errorf("%s.required must contain only strings. Example: json-schemas: [{file: \"data.json\", schema: {type: object}}]", fieldPath)
		}
	}
	return nil
}

func validateSchemaProperties(value any, fieldPath string, depth int) error {
	properties, ok := value.(map[string]any)
	if !ok {
		return fmt.Errorf("%s.properties must be an object. Example: json-schemas: [{file: \"data.json\", schema: {type: object}}]", fieldPath)
	}
	for name, child := range properties {
		childSchema, ok := child.(map[string]any)
		if !ok {
			return fmt.Errorf("%s.properties.%s must be an object schema. Example: json-schemas: [{file: \"data.json\", schema: {type: object}}]", fieldPath, name)
		}
		if err := validateJSONSchema(childSchema, fieldPath+".properties."+name, depth+1); err != nil {
			return err
		}
	}
	return nil
}

func validateSchemaAlternatives(value any, key, fieldPath string, depth int) error {
	options, ok := value.([]any)
	if !ok || len(options) == 0 {
		return fmt.Errorf("%s.%s must be a non-empty list of schemas. Example: json-schemas: [{file: \"data.json\", schema: {type: object}}]", fieldPath, key)
	}
	for index, child := range options {
		childSchema, ok := child.(map[string]any)
		if !ok {
			return fmt.Errorf("%s.%s[%d] must be an object schema. Example: json-schemas: [{file: \"data.json\", schema: {type: object}}]", fieldPath, key, index)
		}
		if err := validateJSONSchema(childSchema, fmt.Sprintf("%s.%s[%d]", fieldPath, key, index), depth+1); err != nil {
			return err
		}
	}
	return nil
}

// ValidateSchemaTargets ensures declared json-schemas targets are not excluded
// by allowed-extensions or file-glob filters.
func ValidateSchemaTargets(config *ValidationConfig, allowedExtensions, fileGlobs []string, fieldPath string) error {
	if config == nil {
		return nil
	}
	for _, declaration := range config.JSONSchemas {
		if declaration.File == "" {
			continue
		}
		if len(allowedExtensions) > 0 {
			allowed := false
			for _, extension := range allowedExtensions {
				allowed = allowed || strings.EqualFold(path.Ext(declaration.File), extension)
			}
			if !allowed {
				return fmt.Errorf("%s.json-schemas target %q is excluded by allowed-extensions", fieldPath, declaration.File)
			}
		}
		if len(fileGlobs) > 0 {
			matched := false
			for _, glob := range fileGlobs {
				for pattern := range strings.FieldsSeq(glob) {
					matched = matched || schemaFileMatchesGlob(declaration.File, pattern)
				}
			}
			if !matched {
				return fmt.Errorf("%s.json-schemas target %q is excluded by file-glob", fieldPath, declaration.File)
			}
		}
	}
	return nil
}

func schemaFileMatchesGlob(file, glob string) bool {
	var pattern strings.Builder
	pattern.WriteString("^")
	for index := 0; index < len(glob); {
		switch {
		case strings.HasPrefix(glob[index:], "**/"):
			// Only a whole "**/" segment may match no directory.
			if index == 0 || glob[index-1] == '/' {
				pattern.WriteString(`(?:.*/)?`)
			} else {
				pattern.WriteString(`.*/`)
			}
			index += 3
		case strings.HasPrefix(glob[index:], "**"):
			pattern.WriteString(`.*`)
			index += 2
		case glob[index] == '*':
			pattern.WriteString(`[^/]*`)
			index++
		default:
			_, size := utf8.DecodeRuneInString(glob[index:])
			pattern.WriteString(regexp.QuoteMeta(glob[index : index+size]))
			index += size
		}
	}
	pattern.WriteString("$")
	matched, err := regexp.MatchString(pattern.String(), file)
	return err == nil && matched
}
