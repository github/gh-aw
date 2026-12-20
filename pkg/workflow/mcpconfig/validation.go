package mcpconfig

import (
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/setutil"
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/validationerror"
)

var mcpValidationLog = logger.New("workflow:mcp_config_validation")

// ValidationError identifies a field in an authored server declaration.
type ValidationError struct {
	validationerror.Payload
}

func (e *ValidationError) Error() string {
	return validationerror.FormatFieldError(e.Payload, true)
}

func newValidationError(field, value, reason, suggestion string) *ValidationError {
	return &ValidationError{Payload: validationerror.NewPayload(field, value, reason, suggestion)}
}

// ValidateServerNames rejects reserved keys before the compiler processes merged tools.
func ValidateServerNames(servers map[string]any) error {
	for _, name := range sliceutil.SortedKeys(servers) {
		if setutil.Contains(constants.DangerousPropertyNamesSet, name) {
			return newValidationError("mcp-servers."+name, name, "reserved JavaScript property name",
				"Rename the MCP server to a non-reserved name, such as 'my-server'.")
		}
	}
	return nil
}

// ValidateServer checks authored settings before connection normalization.
func ValidateServer(toolName string, config map[string]any) ([]string, error) {
	if err := validateProperties(config); err != nil {
		mcpValidationLog.Printf("Invalid MCP configuration for tool %s: %v", toolName, err)
		return nil, fmt.Errorf("tool '%s' has invalid MCP configuration: %w", toolName, err)
	}
	if !hasServerFields(config) {
		return nil, nil
	}
	mcpValidationLog.Printf("Validating MCP requirements for tool: %s", toolName)
	// Specific requirement errors precede catch-all schema validation.
	if err := validateMCPRequirements(toolName, config); err != nil {
		return nil, err
	}
	// Exclude tool-specific fields not defined in mcp_config_schema.json.
	if err := parser.ValidateMCPConfigWithSchema(buildSchemaMCPConfig(config)); err != nil {
		mcpValidationLog.Printf("JSON schema validation failed for tool %s: %v", toolName, err)
		return nil, fmt.Errorf("tool '%s' has invalid MCP configuration: %w", toolName, err)
	}
	return ExpressionDiagnostics("mcp-servers."+toolName, config)
}

// Arguments alone do not identify a custom server.
func hasServerFields(config map[string]any) bool {
	for _, field := range []string{"type", "url", "command", "container", "env", "headers"} {
		if _, ok := config[field]; ok {
			return true
		}
	}
	return false
}

func validateProperties(toolConfig map[string]any) error {
	knownToolFields := map[string]struct{}{
		"type":            {},
		"url":             {},
		"command":         {},
		"container":       {},
		"env":             {},
		"headers":         {},
		"auth":            {}, // upstream OIDC authentication (HTTP servers only)
		"ca-cert-file":    {},
		"version":         {},
		"args":            {},
		"entrypoint":      {},
		"entrypointArgs":  {},
		"mounts":          {},
		"proxy-args":      {},
		"registry":        {},
		"allowed":         {},
		"mode":            {}, // for github tool: prompt/runtime mode (cli) or legacy MCP transport (local/remote)
		"github-token":    {}, // for github tool
		"read-only":       {}, // for github tool
		"toolsets":        {}, // for github tool
		"integrity-proxy": {}, // for github tool
		"id":              {}, // for cache-memory (array notation)
		"key":             {}, // for cache-memory
		"description":     {}, // for cache-memory
		"retention-days":  {}, // for cache-memory
		"required":        {}, // startup connectivity criticality for MCP servers
	}

	// Check for unknown fields that might be typos or deprecated (like "network")
	for field := range toolConfig {
		if !setutil.Contains(knownToolFields, field) {
			// Build list of valid fields for the error message
			validFields := sliceutil.SortedKeys(knownToolFields)
			maxFields := min(10, len(validFields))
			return fmt.Errorf("unknown property '%s' in tool configuration. Valid properties include: %s.\n\nExample:\ntools:\n  my-tool:\n    command: \"node server.js\"\n    args: [\"--verbose\"]\n\nSee: %s", field, strings.Join(validFields[:maxFields], ", "), constants.DocsToolsURL)
		}
	}

	return nil
}

// inferMCPType infers the MCP connection type from the fields present in a config map.
// Returns "http" when a url field is present, "stdio" when command or container is present,
// and an empty string when the type cannot be determined. It does not validate the explicit
// 'type' field — that is done by the caller.
func inferMCPType(config map[string]any) string {
	if _, hasURL := config["url"]; hasURL {
		return "http"
	}
	if _, hasCommand := config["command"]; hasCommand {
		return "stdio"
	}
	if _, hasContainer := config["container"]; hasContainer {
		return "stdio"
	}
	return ""
}
