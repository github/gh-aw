// This file provides focused MCP property and schema-shaping validation helpers.
//
// # MCP Property Validation
//
//   - validateStringProperty() - Validates required MCP string properties
//   - validateMCPRequirements() - Validates type-specific MCP requirements
//   - buildSchemaMCPConfig() - Projects tool config to schema-compatible MCP fields
//
// This file contains validation details used by entry points in
// mcp_config_validation.go.

package mcpconfig

import (
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
)

var mcpPropertyValidationLog = logger.New("workflow:mcp_property_validation")

// validateStringProperty validates that a property is a string and returns appropriate error message
func validateStringProperty(toolName, propertyName string, value any, exists bool) error {
	field := fmt.Sprintf("mcp-servers.%s.%s", toolName, propertyName)
	if !exists {
		return newValidationError(
			field,
			"",
			fmt.Sprintf("missing required property '%s'; expected this field in MCP configuration", propertyName),
			fmt.Sprintf("Example:\n\ntools:\n  %s:\n    %s: \"value\"\n\nSee: %s", toolName, propertyName, constants.DocsToolsURL),
		)
	}
	if _, ok := value.(string); !ok {
		return newValidationError(
			field,
			fmt.Sprintf("%v", value),
			fmt.Sprintf("'%s' must be a string, got %T", propertyName, value),
			fmt.Sprintf("Example:\n\ntools:\n  %s:\n    %s: \"my-value\"\n\nSee: %s", toolName, propertyName, constants.DocsToolsURL),
		)
	}
	return nil
}

// validateMCPRequirements validates the specific requirements for MCP configuration
func validateMCPRequirements(toolName string, toolConfig map[string]any) error {
	mcpPropertyValidationLog.Printf("Validating MCP requirements for tool: %s", toolName)

	// Validate 'type' property - allow inference from other fields
	mcpType, hasType := toolConfig["type"]
	var typeStr string

	if hasType {
		// Explicit type provided - validate it's a string
		var ok bool
		typeStr, ok = mcpType.(string)
		if !ok {
			return newValidationError(
				fmt.Sprintf("mcp-servers.%s.type", toolName),
				fmt.Sprintf("%v", mcpType),
				fmt.Sprintf("'type' must be a string, got %T. Valid types per MCP Gateway Specification: stdio, http. Note: 'local' is accepted for backward compatibility and treated as 'stdio'", mcpType),
				fmt.Sprintf("Example:\n\ntools:\n  %s:\n    type: \"stdio\"\n    command: \"node server.js\"\n\nSee: %s", toolName, constants.DocsToolsURL),
			)
		}
		mcpPropertyValidationLog.Printf("Tool %s: explicit MCP type=%s", toolName, typeStr)
	} else {
		// Infer type from presence of fields
		typeStr = inferMCPType(toolConfig)
		if typeStr == "" {
			return newValidationError(
				"mcp-servers."+toolName,
				"",
				"unable to determine MCP type: expected 'type' or one of 'url', 'command', 'container'",
				fmt.Sprintf("Must specify one of: type, url, command, or container.\n\nExample:\n\ntools:\n  %s:\n    type: stdio\n    command: \"node server.js\"\n    args: [\"--port\", \"3000\"]\n\nSee: %s", toolName, constants.DocsToolsURL),
			)
		}
		mcpPropertyValidationLog.Printf("Tool %s: inferred MCP type=%s", toolName, typeStr)
	}

	// Normalize type: trim whitespace and convert to lowercase so "Stdio", "HTTP",
	// and "Local" are accepted the same as their canonical lowercase forms.
	typeStr = strings.ToLower(strings.TrimSpace(typeStr))
	// Normalize "local" to "stdio" for validation
	if typeStr == "local" {
		typeStr = "stdio"
	}

	// Validate type is one of the supported types
	if !parser.IsMCPType(typeStr) {
		return newValidationError(
			fmt.Sprintf("mcp-servers.%s.type", toolName),
			typeStr,
			"'type' must be one of: stdio, http. Note: 'local' is accepted for backward compatibility and treated as 'stdio'",
			fmt.Sprintf("Example:\n\ntools:\n  %s:\n    type: stdio\n    command: \"node server.js\"\n\nSee: %s", toolName, constants.DocsToolsURL),
		)
	}

	// Validate type-specific requirements
	if _, err := parser.ParseMCPCACertFile(toolConfig, typeStr, toolName); err != nil {
		return err
	}
	switch typeStr {
	case "http":
		// HTTP type requires 'url' property
		url, hasURL := toolConfig["url"]

		// HTTP type cannot use container field
		if _, hasContainer := toolConfig["container"]; hasContainer {
			return newValidationError(
				fmt.Sprintf("mcp-servers.%s.container", toolName),
				"container",
				"HTTP MCP configuration cannot use 'container'; expected URL-based HTTP configuration",
				fmt.Sprintf("Example:\n\ntools:\n  %s:\n    type: http\n    url: \"https://api.example.com/mcp\"\n    headers:\n      Authorization: \"Bearer ${{ secrets.API_KEY }}\"\n\nSee: %s", toolName, constants.DocsToolsURL),
			)
		}

		// HTTP type cannot use mounts field (MCP Gateway v0.1.5+)
		if _, hasMounts := toolConfig["mounts"]; hasMounts {
			return newValidationError(
				fmt.Sprintf("mcp-servers.%s.mounts", toolName),
				"mounts",
				"expected HTTP MCP configuration without mounts",
				fmt.Sprintf("Example:\n\ntools:\n  %s:\n    type: http\n    url: \"https://api.example.com/mcp\"\n\nSee: %s", toolName, constants.DocsToolsURL),
			)
		}

		// Validate auth if present: must have a valid type field
		if authRaw, hasAuth := toolConfig["auth"]; hasAuth {
			authMap, ok := authRaw.(map[string]any)
			if !ok {
				return newValidationError(
					fmt.Sprintf("mcp-servers.%s.auth", toolName),
					fmt.Sprintf("%v", authRaw),
					"expected 'auth' to be an object",
					fmt.Sprintf("Example:\n\ntools:\n  %s:\n    type: http\n    url: \"https://api.example.com/mcp\"\n    auth:\n      type: github-oidc\n\nSee: %s", toolName, constants.DocsToolsURL),
				)
			}
			authType, hasAuthType := authMap["type"]
			if !hasAuthType {
				return newValidationError(
					fmt.Sprintf("mcp-servers.%s.auth.type", toolName),
					"",
					"'auth.type' is required for HTTP auth configuration",
					fmt.Sprintf("Example:\n\ntools:\n  %s:\n    type: http\n    url: \"https://api.example.com/mcp\"\n    auth:\n      type: github-oidc\n\nSee: %s", toolName, constants.DocsToolsURL),
				)
			}
			authTypeStr, ok := authType.(string)
			if !ok || authTypeStr == "" {
				return newValidationError(
					fmt.Sprintf("mcp-servers.%s.auth.type", toolName),
					fmt.Sprintf("%v", authType),
					"'auth.type' must be a non-empty string",
					fmt.Sprintf("Example:\n\ntools:\n  %s:\n    type: http\n    url: \"https://api.example.com/mcp\"\n    auth:\n      type: github-oidc\n\nSee: %s", toolName, constants.DocsToolsURL),
				)
			}
			if authTypeStr != "github-oidc" {
				return newValidationError(
					fmt.Sprintf("mcp-servers.%s.auth.type", toolName),
					authTypeStr,
					fmt.Sprintf("'auth.type' value %q is not supported; expected 'github-oidc'", authTypeStr),
					fmt.Sprintf("Example:\n\ntools:\n  %s:\n    type: http\n    url: \"https://api.example.com/mcp\"\n    auth:\n      type: github-oidc\n\nSee: %s", toolName, constants.DocsToolsURL),
				)
			}
			if _, err := parser.ParseMCPAuthConfig(authRaw, toolName); err != nil {
				return err
			}
		}

		return validateStringProperty(toolName, "url", url, hasURL)

	case "stdio":
		// stdio type does not support auth (auth is only valid for HTTP servers)
		if _, hasAuth := toolConfig["auth"]; hasAuth {
			return newValidationError(
				fmt.Sprintf("mcp-servers.%s.auth", toolName),
				"auth",
				"'auth' is only supported for HTTP servers (type: 'http')",
				fmt.Sprintf("Example:\n\ntools:\n  %s:\n    type: http\n    url: \"https://api.example.com/mcp\"\n    auth:\n      type: github-oidc\n\nSee: %s", toolName, constants.DocsToolsURL),
			)
		}

		// stdio type requires either 'command' or 'container' property (but not both)
		command, hasCommand := toolConfig["command"]
		container, hasContainer := toolConfig["container"]

		if hasCommand && hasContainer {
			return newValidationError(
				"mcp-servers."+toolName,
				"command + container",
				"cannot specify both 'container' and 'command'; expected exactly one of them for stdio MCP servers",
				fmt.Sprintf("Choose one.\n\nExample with command:\n\ntools:\n  %s:\n    command: \"node server.js\"\n\nExample with container:\n\ntools:\n  %s:\n    container: \"my-registry/my-tool\"\n    version: \"latest\"\n\nSee: %s", toolName, toolName, constants.DocsToolsURL),
			)
		}

		if hasCommand {
			if err := validateStringProperty(toolName, "command", command, true); err != nil {
				return err
			}
		} else if hasContainer {
			if err := validateStringProperty(toolName, "container", container, true); err != nil {
				return err
			}
		} else {
			return newValidationError(
				"mcp-servers."+toolName,
				"",
				"must specify either 'command' or 'container' for stdio MCP servers",
				fmt.Sprintf("Example with command:\n\ntools:\n  %s:\n    command: \"node server.js\"\n    args: [\"--port\", \"3000\"]\n\nExample with container:\n\ntools:\n  %s:\n    container: \"my-registry/my-tool\"\n    version: \"latest\"\n\nSee: %s", toolName, toolName, constants.DocsToolsURL),
			)
		}

		// Validate mount syntax if mounts are specified (MCP Gateway v0.1.5+ requires explicit mode)
		if mountsRaw, hasMounts := toolConfig["mounts"]; hasMounts {
			if err := validateMCPMountsSyntax(toolName, mountsRaw); err != nil {
				return err
			}
		}
	}

	return nil
}

// mcpSchemaTopLevelFields is the set of properties defined at the top level of
// mcp_config_schema.json. Only these fields should be passed to
// parser.ValidateMCPConfigWithSchema; the schema uses additionalProperties: false
// so any extra field would cause a spurious validation failure.
//
// WARNING: This map must be kept in sync with the properties defined in
// pkg/parser/schemas/mcp_config_schema.json. If you add or remove a property
// from that schema, update this map accordingly.
var mcpSchemaTopLevelFields = map[string]bool{
	"type":           true,
	"registry":       true,
	"url":            true,
	"command":        true,
	"container":      true,
	"args":           true,
	"entrypoint":     true,
	"entrypointArgs": true,
	"mounts":         true,
	"env":            true,
	"headers":        true,
	"ca-cert-file":   true,
	"network":        true,
	"allowed":        true,
	"version":        true,
	"required":       true,
}

// buildSchemaMCPConfig extracts only the fields defined in mcp_config_schema.json
// from a full tool config map. Tool-specific fields that are not part of the MCP
// schema (e.g. auth, proxy-args, mode, github-token) are excluded so that schema
// validation does not fail on fields unknown to the schema.
//
// If the 'type' field is absent but can be inferred from other fields (url → http,
// command/container → stdio), the inferred type is injected. This is necessary because
// the schema's if/then conditions use properties-based matching which is vacuously true
// when 'type' is absent, causing contradictory constraints to fire for valid configs
// that rely on type inference.
func buildSchemaMCPConfig(toolConfig map[string]any) map[string]any {
	result := make(map[string]any, len(mcpSchemaTopLevelFields))
	for field := range mcpSchemaTopLevelFields {
		if value, exists := toolConfig[field]; exists {
			result[field] = value
		}
	}
	if _, hasType := result["type"]; !hasType {
		if inferred := inferMCPType(result); inferred != "" {
			result["type"] = inferred
		}
	}
	return result
}
