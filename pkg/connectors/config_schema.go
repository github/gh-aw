package connectors

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"
)

const (
	// MaxTriggerConfigSchemaBytes bounds a trigger's serialized configSchema.
	MaxTriggerConfigSchemaBytes = 16384
	// MaxTriggerConfigBytes bounds a selected trigger configuration.
	MaxTriggerConfigBytes = 32768
	// MaxTriggerRemediationBytes bounds a trigger's remediation prompt.
	MaxTriggerRemediationBytes = 4096
	// MaxTriggerConfigViolations bounds diagnostics reported for one trigger.
	MaxTriggerConfigViolations = 32

	triggerConfigSchemaURL                = "https://aw.github.com/connector-trigger-config.schema.json"
	triggerConfigSchemaDialect            = "https://json-schema.org/draft/2020-12/schema"
	maxTriggerConfigSchemaNodes           = 512
	maxTriggerConfigSchemaDepth           = 64
	maxTriggerConfigBranches              = 64
	maxTriggerConfigBranchesPerApplicator = 16
	maxTriggerConfigValueNodes            = 1024
	maxTriggerConfigValueDepth            = 32
	maxTriggerConfigValidationWork        = 32768
)

// ConfigViolation describes one trigger configuration schema failure. It never
// carries the offending instance value, so it is safe to log and persist.
type ConfigViolation struct {
	// Path is the instance location relative to the trigger subtree.
	Path []string `json:"path"`
	// Keyword is the violated JSON Schema keyword, such as "required" or "type".
	Keyword string `json:"keyword"`
	// SchemaPath is the JSON Pointer to the violated keyword within configSchema.
	SchemaPath string `json:"schema_path"`
	// Message describes the constraint using schema-declared values only.
	Message string `json:"message"`
	// Properties lists rejected property names for additionalProperties.
	Properties []string `json:"properties,omitempty"`
}

type rejectingLoader struct{}

func (rejectingLoader) Load(url string) (any, error) {
	return nil, fmt.Errorf("configSchema references must be local; %q is not allowed", url)
}

func compileTriggerConfigSchema(schema map[string]any) (*jsonschema.Schema, int, error) {
	data, err := json.Marshal(schema)
	if err != nil {
		return nil, 0, fmt.Errorf("configSchema must be JSON-serializable: %w", err)
	}
	if len(data) > MaxTriggerConfigSchemaBytes {
		return nil, 0, fmt.Errorf("configSchema exceeds %d bytes", MaxTriggerConfigSchemaBytes)
	}
	document, err := decodeJSONValue(data)
	if err != nil {
		return nil, 0, err
	}
	schemaNodes, err := validateTriggerConfigSchemaComplexity(document)
	if err != nil {
		return nil, 0, err
	}
	compiler := jsonschema.NewCompiler()
	compiler.DefaultDraft(jsonschema.Draft2020)
	compiler.UseLoader(rejectingLoader{})
	if err := compiler.AddResource(triggerConfigSchemaURL, document); err != nil {
		return nil, 0, fmt.Errorf("configSchema is invalid: %w", err)
	}
	compiled, err := compiler.Compile(triggerConfigSchemaURL)
	if err != nil {
		return nil, 0, fmt.Errorf("configSchema is invalid: %w", err)
	}
	return compiled, schemaNodes, nil
}

func validateTriggerConfigSchemaComplexity(document any) (int, error) {
	nodes, branches := 0, 0
	var visit func(any, int) error
	visit = func(value any, depth int) error {
		nodes++
		if nodes > maxTriggerConfigSchemaNodes || depth > maxTriggerConfigSchemaDepth {
			return errors.New("configSchema exceeds its complexity limit")
		}
		switch value := value.(type) {
		case map[string]any:
			if dialect, exists := value["$schema"]; exists {
				if dialect != triggerConfigSchemaDialect {
					return errors.New("configSchema supports only JSON Schema draft 2020-12")
				}
			}
			for key, child := range value {
				if key == "allOf" || key == "anyOf" || key == "oneOf" {
					if alternatives, ok := child.([]any); ok {
						if len(alternatives) > maxTriggerConfigBranchesPerApplicator {
							return errors.New("configSchema exceeds its applicator branch limit")
						}
						branches += len(alternatives)
						if branches > maxTriggerConfigBranches {
							return errors.New("configSchema exceeds its applicator branch limit")
						}
					}
				}
				if err := visit(child, depth+1); err != nil {
					return err
				}
			}
		case []any:
			for _, child := range value {
				if err := visit(child, depth+1); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := visit(document, 0); err != nil {
		return 0, err
	}
	return nodes, nil
}

func validateTriggerConfigValueComplexity(value any) (int, error) {
	nodes := 0
	var visit func(any, int) error
	visit = func(value any, depth int) error {
		nodes++
		if nodes > maxTriggerConfigValueNodes || depth > maxTriggerConfigValueDepth {
			return errors.New("trigger configuration exceeds its complexity limit")
		}
		switch value := value.(type) {
		case map[string]any:
			for _, child := range value {
				if err := visit(child, depth+1); err != nil {
					return err
				}
			}
		case []any:
			for _, child := range value {
				if err := visit(child, depth+1); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := visit(value, 0); err != nil {
		return 0, err
	}
	return nodes, nil
}

func decodeJSONValue(data []byte) (any, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	return value, nil
}

// ValidateConfig validates the YAML subtree selected beneath the trigger name
// against the trigger's configSchema. Absent subtrees are validated as null.
// A trigger without configSchema accepts every subtree here; filter binding
// still enforces the legacy shape.
func (t Trigger) ValidateConfig(value any) ([]ConfigViolation, error) {
	if t.ConfigSchema == nil {
		return nil, nil
	}
	schema, schemaNodes, err := compileTriggerConfigSchema(t.ConfigSchema)
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(value)
	if err != nil {
		return nil, errors.New("trigger configuration must be JSON-compatible")
	}
	if len(data) > MaxTriggerConfigBytes {
		return nil, fmt.Errorf("trigger configuration exceeds %d bytes", MaxTriggerConfigBytes)
	}
	instance, err := decodeJSONValue(data)
	if err != nil {
		return nil, err
	}
	instanceNodes, err := validateTriggerConfigValueComplexity(instance)
	if err != nil {
		return nil, err
	}
	if schemaNodes*instanceNodes > maxTriggerConfigValidationWork {
		return nil, errors.New("trigger configuration exceeds its schema validation work limit")
	}
	err = schema.Validate(instance)
	if err == nil {
		return nil, nil
	}
	var validation *jsonschema.ValidationError
	if !errors.As(err, &validation) {
		return nil, err
	}
	var violations []ConfigViolation
	collectConfigViolations(validation, &violations)
	slices.SortStableFunc(violations, func(a, b ConfigViolation) int {
		return cmp.Or(
			strings.Compare(strings.Join(a.Path, "/"), strings.Join(b.Path, "/")),
			strings.Compare(a.SchemaPath, b.SchemaPath),
		)
	})
	if len(violations) > MaxTriggerConfigViolations {
		violations = violations[:MaxTriggerConfigViolations]
	}
	return violations, nil
}

func collectConfigViolations(err *jsonschema.ValidationError, out *[]ConfigViolation) {
	switch err.ErrorKind.(type) {
	case *kind.Group, *kind.Schema, *kind.Reference, *kind.AllOf:
		if len(err.Causes) != 0 {
			for _, cause := range err.Causes {
				collectConfigViolations(cause, out)
			}
			return
		}
	}
	keywordPath := err.ErrorKind.KeywordPath()
	keyword := "schema"
	if len(keywordPath) != 0 {
		keyword = keywordPath[0]
	}
	schemaPath := ""
	if _, fragment, ok := strings.Cut(err.SchemaURL, "#"); ok {
		schemaPath = fragment
	}
	if len(keywordPath) != 0 {
		schemaPath += "/" + strings.Join(keywordPath, "/")
	}
	violation := ConfigViolation{
		Path:       append([]string{}, err.InstanceLocation...),
		Keyword:    keyword,
		SchemaPath: schemaPath,
		Message:    configViolationMessage(err.ErrorKind, keyword),
	}
	if additional, ok := err.ErrorKind.(*kind.AdditionalProperties); ok {
		violation.Properties = append([]string{}, additional.Properties...)
		slices.Sort(violation.Properties)
	}
	*out = append(*out, violation)
}

// configViolationMessage renders only schema-declared values and instance
// shapes (types, counts, property names), never instance scalar values.
func configViolationMessage(errorKind jsonschema.ErrorKind, keyword string) string {
	switch k := errorKind.(type) {
	case *kind.Type:
		return fmt.Sprintf("must be %s, got %s", strings.Join(k.Want, " or "), k.Got)
	case *kind.Required:
		return "missing required properties: " + strings.Join(k.Missing, ", ")
	case *kind.AdditionalProperties:
		return "unknown properties are not allowed"
	case *kind.Enum:
		return "must be one of " + displaySchemaValues(k.Want)
	case *kind.Const:
		return "must equal " + displaySchemaValues([]any{k.Want})
	case *kind.Pattern:
		return "must match pattern " + k.Want
	case *kind.Format:
		return "must be a valid " + k.Want
	case *kind.MinLength:
		return fmt.Sprintf("must have at least %d characters", k.Want)
	case *kind.MaxLength:
		return fmt.Sprintf("must have at most %d characters", k.Want)
	case *kind.MinItems:
		return fmt.Sprintf("must have at least %d items", k.Want)
	case *kind.MaxItems:
		return fmt.Sprintf("must have at most %d items", k.Want)
	case *kind.MinProperties:
		return fmt.Sprintf("must have at least %d properties", k.Want)
	case *kind.MaxProperties:
		return fmt.Sprintf("must have at most %d properties", k.Want)
	case *kind.Minimum:
		return "must be >= " + k.Want.RatString()
	case *kind.Maximum:
		return "must be <= " + k.Want.RatString()
	case *kind.ExclusiveMinimum:
		return "must be > " + k.Want.RatString()
	case *kind.ExclusiveMaximum:
		return "must be < " + k.Want.RatString()
	case *kind.MultipleOf:
		return "must be a multiple of " + k.Want.RatString()
	case *kind.UniqueItems:
		return "items must be unique"
	case *kind.OneOf:
		return "must match exactly one allowed shape"
	case *kind.AnyOf:
		return "must match at least one allowed shape"
	case *kind.Not:
		return "matches a disallowed shape"
	case *kind.FalseSchema:
		return "is not allowed"
	case *kind.DependentRequired:
		return fmt.Sprintf("property %s requires: %s", k.Prop, strings.Join(k.Missing, ", "))
	default:
		return "violates " + keyword
	}
}

func displaySchemaValues(values []any) string {
	parts := make([]string, 0, len(values))
	for _, value := range values {
		data, err := json.Marshal(value)
		if err != nil {
			parts = append(parts, fmt.Sprint(value))
			continue
		}
		parts = append(parts, string(data))
	}
	return strings.Join(parts, ", ")
}

func validateTriggerConfigDeclaration(trigger Trigger) error {
	if trigger.Remediation != "" {
		if len(trigger.Remediation) > MaxTriggerRemediationBytes {
			return fmt.Errorf("remediation exceeds %d bytes", MaxTriggerRemediationBytes)
		}
		if strings.Contains(trigger.Remediation, "${{") {
			return errors.New("remediation must not contain GitHub Actions expressions")
		}
		if trigger.ConfigSchema == nil {
			return errors.New("remediation requires configSchema")
		}
	}
	if trigger.ConfigSchema == nil {
		if trigger.Config != nil {
			return errors.New("config requires configSchema")
		}
		return nil
	}
	if _, _, err := compileTriggerConfigSchema(trigger.ConfigSchema); err != nil {
		return err
	}
	// Config holds compiler-frozen selection keys, already validated with the
	// full subtree; only enforce that it remains literal data.
	if trigger.Config != nil {
		data, err := json.Marshal(trigger.Config)
		if err != nil {
			return errors.New("config must be JSON-serializable")
		}
		if bytes.Contains(data, []byte("${{")) {
			return errors.New("config values must be literals, not GitHub Actions expressions")
		}
	}
	return nil
}
