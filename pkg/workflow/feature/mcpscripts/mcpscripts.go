// Package mcpscripts owns decoding, validation, and import resolution for the
// workflow's mcp-scripts setting.
package mcpscripts

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/github/gh-aw/pkg/logger"
)

var log = logger.New("workflow:mcp_scripts")

var toolNamePattern = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)

// FieldName is the top-level frontmatter key for MCP scripts.
const FieldName = "mcp-scripts"

// ModeHTTP is the only supported transport mode for mcp-scripts.
const ModeHTTP = "http"

// DefaultTimeout is the default execution timeout in seconds for a tool.
const DefaultTimeout = 60

// ParamType represents a JSON schema type for an MCP script input parameter.
type ParamType string

const (
	ParamTypeString  ParamType = "string"
	ParamTypeNumber  ParamType = "number"
	ParamTypeBoolean ParamType = "boolean"
	ParamTypeArray   ParamType = "array"
	ParamTypeObject  ParamType = "object"
)

// ParamItems constrains array elements to a JSON schema type.
type ParamItems struct {
	Type ParamType `json:"type"`
}

// Param holds the configuration for a single tool input parameter.
type Param struct {
	Type        ParamType   // JSON schema type (string, number, boolean, array, object)
	Items       *ParamItems // Optional element type for array parameters
	Description string      // Description of the parameter
	Required    bool        // Whether the parameter is required
	Default     any         // Default value
}

// ToolConfig holds the configuration for a single mcp-script tool.
type ToolConfig struct {
	Name         string            // Tool name (key from the config)
	Description  string            // Tool description
	Inputs       map[string]*Param // Optional: input parameters
	Script       string            // JavaScript implementation (mutually exclusive with Run, Py, and Go)
	Run          string            // Shell script implementation (mutually exclusive with Script, Py, and Go)
	Py           string            // Python script implementation (mutually exclusive with Script, Run, and Go)
	Go           string            // Go script implementation (mutually exclusive with Script, Run, and Py)
	Dependencies []string          // Optional runtime dependencies
	Env          map[string]string // Environment variables (typically for secrets)
	Timeout      int               // Timeout in seconds for tool execution (default: 60)
}

// Config holds the decoded or resolved configuration for mcp-scripts custom
// tools. Its zero value means no mcp-scripts are configured.
type Config struct {
	Mode  string // Transport mode: "http" (default)
	Tools map[string]*ToolConfig
}

// Enabled reports whether at least one mcp-script tool is configured.
func (c Config) Enabled() bool {
	return len(c.Tools) > 0
}

// Decode decodes and validates a workflow's mcp-scripts section.
// Absent, nil, empty, or mode-only sections return the zero Config.
func Decode(section any) (Config, error) {
	if section == nil {
		return Config{}, nil
	}

	raw, ok := section.(map[string]any)
	if !ok {
		return Config{}, fmt.Errorf("mcp-scripts must be an object, got %T", section)
	}

	tools := make(map[string]*ToolConfig)
	for _, toolName := range slices.Sorted(maps.Keys(raw)) {
		// Mode field is deprecated and ignored; only HTTP transport is supported.
		if toolName == "mode" {
			continue
		}
		if !toolNamePattern.MatchString(toolName) {
			return Config{}, fmt.Errorf("mcp-scripts tool name %q must start with a lowercase letter and contain only lowercase letters, digits, hyphens, or underscores", toolName)
		}

		toolMap, ok := raw[toolName].(map[string]any)
		if !ok {
			return Config{}, fmt.Errorf("mcp-scripts.%s must be an object, got %T", toolName, raw[toolName])
		}

		tool, err := decodeTool(toolName, toolMap)
		if err != nil {
			return Config{}, err
		}
		tools[toolName] = tool
	}

	if len(tools) == 0 {
		return Config{}, nil
	}

	log.Printf("Decoded %d mcp-script tool(s)", len(tools))
	return Config{
		Mode:  ModeHTTP,
		Tools: tools,
	}, nil
}

// Resolve merges mcp-scripts tools from main and ordered imports without
// mutating any input. Main tools take precedence over imported tools, and
// earlier imports take precedence over later imports on name conflicts.
func Resolve(main Config, imports []Config) Config {
	tools := make(map[string]*ToolConfig)

	for _, toolName := range slices.Sorted(maps.Keys(main.Tools)) {
		if tool := main.Tools[toolName]; tool != nil {
			tools[toolName] = cloneToolConfig(tool)
		}
	}

	for _, imp := range imports {
		for _, toolName := range slices.Sorted(maps.Keys(imp.Tools)) {
			tool := imp.Tools[toolName]
			if tool == nil {
				continue
			}
			if _, exists := tools[toolName]; exists {
				log.Printf("Skipping imported tool %q - already defined with higher precedence", toolName)
				continue
			}
			tools[toolName] = cloneToolConfig(tool)
			log.Printf("Merged imported mcp-script tool: %s", toolName)
		}
	}

	if len(tools) == 0 {
		return Config{}
	}

	return Config{
		Mode:  ModeHTTP,
		Tools: tools,
	}
}

func decodeTool(toolName string, toolMap map[string]any) (*ToolConfig, error) {
	inputs, err := decodeInputs(toolName, toolMap["inputs"])
	if err != nil {
		return nil, err
	}

	env, err := decodeEnv(toolName, toolMap["env"])
	if err != nil {
		return nil, err
	}

	dependencies, err := decodeDependencies(toolName, toolMap["dependencies"])
	if err != nil {
		return nil, err
	}

	tool := &ToolConfig{
		Name:         toolName,
		Inputs:       inputs,
		Dependencies: dependencies,
		Env:          env,
		Timeout:      parseTimeout(toolName, toolMap["timeout"]),
	}

	if tool.Description, err = decodeOptionalString(toolName, "description", toolMap["description"]); err != nil {
		return nil, err
	}
	var hasScript, hasRun, hasPy, hasGo bool
	if tool.Script, hasScript, err = decodeOptionalStringField(toolName, "script", toolMap); err != nil {
		return nil, err
	}
	if tool.Run, hasRun, err = decodeOptionalStringField(toolName, "run", toolMap); err != nil {
		return nil, err
	}
	if tool.Py, hasPy, err = decodeOptionalStringField(toolName, "py", toolMap); err != nil {
		return nil, err
	}
	if tool.Go, hasGo, err = decodeOptionalStringField(toolName, "go", toolMap); err != nil {
		return nil, err
	}

	implCount := 0
	for _, present := range []bool{hasScript, hasRun, hasPy, hasGo} {
		if present {
			implCount++
		}
	}
	if implCount == 0 {
		return nil, fmt.Errorf("mcp-scripts.%s must specify one of script, run, py, or go", toolName)
	}
	if implCount > 1 {
		return nil, fmt.Errorf("mcp-scripts.%s must specify only one of script, run, py, or go", toolName)
	}

	return tool, nil
}

func decodeOptionalString(toolName, fieldName string, value any) (string, error) {
	if value == nil {
		return "", nil
	}
	s, ok := value.(string)
	if !ok {
		return "", fmt.Errorf("mcp-scripts.%s.%s must be a string, got %T", toolName, fieldName, value)
	}
	return s, nil
}

func decodeOptionalStringField(toolName, fieldName string, toolMap map[string]any) (string, bool, error) {
	value, exists := toolMap[fieldName]
	if !exists || value == nil {
		return "", false, nil
	}
	s, ok := value.(string)
	if !ok {
		return "", false, fmt.Errorf("mcp-scripts.%s.%s must be a string, got %T", toolName, fieldName, value)
	}
	return s, true, nil
}

func decodeInputs(toolName string, inputs any) (map[string]*Param, error) {
	params := make(map[string]*Param)
	if inputs == nil {
		return params, nil
	}

	inputsMap, ok := inputs.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("mcp-scripts.%s.inputs must be an object, got %T", toolName, inputs)
	}

	for _, name := range slices.Sorted(maps.Keys(inputsMap)) {
		paramMap, ok := inputsMap[name].(map[string]any)
		if !ok {
			return nil, fmt.Errorf("mcp-scripts.%s.inputs.%s must be an object, got %T", toolName, name, inputsMap[name])
		}

		param := &Param{
			Type:    ParamTypeString,
			Default: paramMap["default"],
		}
		if param.Default != nil {
			if _, err := json.Marshal(param.Default); err != nil {
				return nil, fmt.Errorf("mcp-scripts.%s.inputs.%s.default must be JSON-serializable: %w", toolName, name, err)
			}
		}

		if typeRaw, exists := paramMap["type"]; exists && typeRaw != nil {
			paramType, err := decodeParamType(fmt.Sprintf("mcp-scripts.%s.inputs.%s.type", toolName, name), typeRaw)
			if err != nil {
				return nil, err
			}
			param.Type = paramType
		}

		if itemsRaw, exists := paramMap["items"]; exists && itemsRaw != nil {
			if param.Type != ParamTypeArray {
				return nil, fmt.Errorf("mcp-scripts.%s.inputs.%s.items requires type %q", toolName, name, ParamTypeArray)
			}
			itemsMap, ok := itemsRaw.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("mcp-scripts.%s.inputs.%s.items must be an object, got %T", toolName, name, itemsRaw)
			}
			itemType, err := decodeParamType(fmt.Sprintf("mcp-scripts.%s.inputs.%s.items.type", toolName, name), itemsMap["type"])
			if err != nil {
				return nil, err
			}
			param.Items = &ParamItems{Type: itemType}
		}

		if descRaw, exists := paramMap["description"]; exists && descRaw != nil {
			desc, ok := descRaw.(string)
			if !ok {
				return nil, fmt.Errorf("mcp-scripts.%s.inputs.%s.description must be a string, got %T", toolName, name, descRaw)
			}
			param.Description = desc
		}

		if reqRaw, exists := paramMap["required"]; exists && reqRaw != nil {
			req, ok := reqRaw.(bool)
			if !ok {
				return nil, fmt.Errorf("mcp-scripts.%s.inputs.%s.required must be a boolean, got %T", toolName, name, reqRaw)
			}
			param.Required = req
		}

		params[name] = param
	}

	return params, nil
}

func decodeParamType(fieldPath string, value any) (ParamType, error) {
	s, ok := value.(string)
	if !ok {
		return "", fmt.Errorf("%s must be a string, got %T", fieldPath, value)
	}
	switch pt := ParamType(s); pt {
	case ParamTypeString, ParamTypeNumber, ParamTypeBoolean, ParamTypeArray, ParamTypeObject:
		return pt, nil
	default:
		return "", fmt.Errorf("%s must be one of string, number, boolean, array, or object, got %q", fieldPath, s)
	}
}

func decodeEnv(toolName string, value any) (map[string]string, error) {
	env := make(map[string]string)
	if value == nil {
		return env, nil
	}

	envMap, ok := value.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("mcp-scripts.%s.env must be an object, got %T", toolName, value)
	}

	for _, envName := range slices.Sorted(maps.Keys(envMap)) {
		envStr, ok := envMap[envName].(string)
		if !ok {
			return nil, fmt.Errorf("mcp-scripts.%s.env.%s must be a string, got %T", toolName, envName, envMap[envName])
		}
		env[envName] = envStr
	}

	return env, nil
}

func decodeDependencies(toolName string, value any) ([]string, error) {
	if value == nil {
		return nil, nil
	}

	switch deps := value.(type) {
	case []string:
		if len(deps) == 0 {
			return nil, nil
		}
		return slices.Clone(deps), nil
	case []any:
		if len(deps) == 0 {
			return nil, nil
		}
		out := make([]string, 0, len(deps))
		for i, dep := range deps {
			depStr, ok := dep.(string)
			if !ok {
				return nil, fmt.Errorf("mcp-scripts.%s.dependencies[%d] must be a string, got %T", toolName, i, dep)
			}
			out = append(out, depStr)
		}
		return out, nil
	default:
		return nil, fmt.Errorf("mcp-scripts.%s.dependencies must be a list of strings, got %T", toolName, value)
	}
}

func parseTimeout(toolName string, timeout any) int {
	switch t := timeout.(type) {
	case int:
		if t < 0 {
			log.Printf("Warning: invalid timeout value %v for tool %q, keeping default timeout (%ds)", t, toolName, DefaultTimeout)
			return DefaultTimeout
		}
		return t
	case int64:
		if t < 0 || t > math.MaxInt {
			log.Printf("Warning: invalid timeout value %v for tool %q, keeping default timeout (%ds)", t, toolName, DefaultTimeout)
			return DefaultTimeout
		}
		return int(t)
	case uint64:
		if t > math.MaxInt {
			log.Printf("Warning: invalid timeout value %v for tool %q, keeping default timeout (%ds)", t, toolName, DefaultTimeout)
			return DefaultTimeout
		}
		return int(t)
	case float64:
		if math.IsNaN(t) || t < 0 || t > float64(math.MaxInt) {
			log.Printf("Warning: invalid timeout value %v for tool %q, keeping default timeout (%ds)", t, toolName, DefaultTimeout)
		} else {
			return int(t)
		}
	case string:
		trimmed := strings.TrimSpace(t)
		if trimmed != "" {
			if n, err := strconv.Atoi(trimmed); err == nil && n >= 0 {
				return n
			}
			if d, err := time.ParseDuration(trimmed); err == nil && d >= 0 {
				return int(d.Seconds())
			}
		}
		log.Printf("Warning: invalid timeout value %q for tool %q, keeping default timeout (%ds)", t, toolName, DefaultTimeout)
	}
	return DefaultTimeout
}

func cloneToolConfig(src *ToolConfig) *ToolConfig {
	dst := &ToolConfig{
		Name:         src.Name,
		Description:  src.Description,
		Inputs:       make(map[string]*Param, len(src.Inputs)),
		Script:       src.Script,
		Run:          src.Run,
		Py:           src.Py,
		Go:           src.Go,
		Dependencies: slices.Clone(src.Dependencies),
		Env:          maps.Clone(src.Env),
		Timeout:      src.Timeout,
	}
	if dst.Env == nil {
		dst.Env = make(map[string]string)
	}
	for k, p := range src.Inputs {
		if p == nil {
			continue
		}
		clonedParam := *p
		if p.Items != nil {
			clonedItems := *p.Items
			clonedParam.Items = &clonedItems
		}
		dst.Inputs[k] = &clonedParam
	}
	return dst
}
