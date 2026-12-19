// This file contains MCP (Model Context Protocol) validation entry points.
//
// # MCP Validation Entry Points
//
//   - validateMCPConfigsWithWarnings() - Orchestrates MCP validation for merged tools map entries
//   - ValidateToolsSection() - Validates built-in tool names in tools:
//   - getRawMCPConfig() - Extracts raw MCP config fields and checks unknown properties
//   - inferMCPType() - Infers MCP type (http/stdio) from present fields
//
// Detailed property and mount validation helpers are intentionally split into:
//   - mcp_property_validation.go
//   - mcp_mount_validation.go

package workflow

import (
	"fmt"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/setutil"
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/workflow/mcpconfig"
)

var mcpValidationLog = logger.New("workflow:mcp_config_validation")

// builtInToolNames is the canonical set of recognized built-in tool names for the tools: section.
// Any key in tools: that is not in this set is a compile error.
// Custom MCP servers must be placed under mcp-servers: instead.
var builtInToolNames = map[string]bool{
	"github":            true,
	"playwright":        true,
	"agentic-workflows": true,
	"cache-memory":      true,
	"drive-memory":      true,
	"comment-memory":    true,
	"repo-memory":       true,
	"ledger":            true,
	"work-queue":        true,
	"bash":              true,
	"edit":              true,
	"web-fetch":         true,
	"web-search":        true,
	"safety-prompt":     true,
	"timeout":           true,
	"startup-timeout":   true,
	"cli-proxy":         true,
}

// builtInToolNamesForError is the sorted, comma-separated list of built-in tool names
// used in error messages, derived once from builtInToolNames.
var builtInToolNamesForError = func() string {
	names := append(sliceutil.SortedKeys(builtInToolNames), "lsp")
	slices.Sort(names)
	return strings.Join(names, ", ")
}()

func validateMCPServerNames(servers map[string]any) error {
	for _, name := range sliceutil.SortedKeys(servers) {
		if setutil.Contains(constants.DangerousPropertyNamesSet, name) {
			return NewValidationError("mcp-servers."+name, name, "reserved JavaScript property name",
				"Rename the MCP server to a non-reserved name, such as 'my-server'.")
		}
	}
	return nil
}

func validateMCPConfigsWithWarnings(tools map[string]any) ([]string, error) {
	mcpValidationLog.Printf("Validating MCP configurations for %d tools", len(tools))
	var warnings []string

	// Collect and sort tool names for deterministic error messages
	toolNames := sliceutil.SortedKeys(tools)

	for _, toolName := range toolNames {
		toolConfig := tools[toolName]

		// Skip built-in tools - they have their own schema validation
		if builtInToolNames[toolName] {
			compatibilityWarnings, err := builtinMCPExpressionDiagnostics(toolName, toolConfig)
			if err != nil {
				return nil, err
			}
			warnings = append(warnings, compatibilityWarnings...)
			mcpValidationLog.Printf("Skipping MCP validation for built-in tool: %s", toolName)
			continue
		}

		config, ok := toolConfig.(map[string]any)
		if !ok {
			// Non-map configs for custom MCP servers (from mcp-servers section) are skipped here
			continue
		}

		compatibilityWarnings, err := validateCustomMCPConfigWithWarnings(toolName, config)
		if err != nil {
			return nil, err
		}
		warnings = append(warnings, compatibilityWarnings...)
	}

	mcpValidationLog.Print("MCP configuration validation completed successfully")
	return warnings, nil
}

func validateCustomMCPConfigWithWarnings(toolName string, config map[string]any) ([]string, error) {
	mcpConfig, err := getRawMCPConfig(config)
	if err != nil {
		mcpValidationLog.Printf("Invalid MCP configuration for tool %s: %v", toolName, err)
		return nil, fmt.Errorf("tool '%s' has invalid MCP configuration: %w", toolName, err)
	}
	if len(mcpConfig) == 0 {
		return nil, nil
	}
	mcpValidationLog.Printf("Validating MCP requirements for tool: %s", toolName)
	// Specific requirement errors precede catch-all schema validation.
	if err := validateMCPRequirements(toolName, mcpConfig, config); err != nil {
		return nil, err
	}
	// Exclude tool-specific fields not defined in mcp_config_schema.json.
	if err := parser.ValidateMCPConfigWithSchema(buildSchemaMCPConfig(config)); err != nil {
		mcpValidationLog.Printf("JSON schema validation failed for tool %s: %v", toolName, err)
		return nil, fmt.Errorf("tool '%s' has invalid MCP configuration: %w", toolName, err)
	}
	return mcpconfig.ExpressionDiagnostics("mcp-servers."+toolName, config)
}

func builtinMCPExpressionDiagnostics(toolName string, toolConfig any) ([]string, error) {
	config, ok := toolConfig.(map[string]any)
	if !ok {
		return nil, nil
	}
	return mcpconfig.ExpressionDiagnostics("tools."+toolName, map[string]any{
		"mounts":         config["mounts"],
		"args":           config["args"],
		"entrypointArgs": config["entrypointArgs"],
	})
}

// ValidateToolsSection validates that all entries in the user-facing tools: frontmatter section
// are recognized built-in tool names. Custom MCP servers must be placed under mcp-servers: instead.
// This is called on topTools (before merging with mcp-servers) to give accurate user-facing errors.
func ValidateToolsSection(tools map[string]any) error {
	if len(tools) == 0 {
		return nil
	}

	// Collect and sort names for deterministic error messages
	toolNames := sliceutil.SortedKeys(tools)

	for _, toolName := range toolNames {
		if toolName != "lsp" && !builtInToolNames[toolName] {
			mcpValidationLog.Printf("Unknown tool in tools section: %s", toolName)
			return fmt.Errorf("tools.%s: unknown tool name. The 'tools' section only accepts built-in tool names.\n\nValid built-in tools: %s.\n\nIf '%s' is a custom MCP server, define it under 'mcp-servers' instead:\nmcp-servers:\n  %s:\n    command: \"node server.js\"\n    args: [\"--port\", \"3000\"]\n\nSee: %s", toolName, builtInToolNamesForError, toolName, toolName, constants.DocsToolsURL)
		}
	}

	return nil
}

// getRawMCPConfig extracts MCP configuration without any transformations for validation
func getRawMCPConfig(toolConfig map[string]any) (map[string]any, error) {
	result := make(map[string]any)

	// List of MCP fields that can be direct children of the tool config
	// Note: "args" is NOT included here because it's used for built-in tools (github, playwright)
	// to add custom arguments without triggering custom MCP tool processing logic. Including "args"
	// would incorrectly classify built-in tools as custom MCP tools, changing their processing behavior
	// and causing validation errors.
	mcpFields := []string{"type", "url", "command", "container", "env", "headers"}

	// List of all known tool config fields (not just MCP)
	knownToolFields := map[string]struct {
	}{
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
		"integrity-proxy": {   // for github tool
		},
		"id":             {}, // for cache-memory (array notation)
		"key":            {}, // for cache-memory
		"description":    {}, // for cache-memory
		"retention-days": {   // for cache-memory
		},
		"required": {}, // startup connectivity criticality for MCP servers
	}

	// Check new format: direct fields in tool config
	for _, field := range mcpFields {
		if value, exists := toolConfig[field]; exists {
			result[field] = value
		}
	}

	// Check for unknown fields that might be typos or deprecated (like "network")
	for field := range toolConfig {
		if !setutil.Contains(knownToolFields, field) {
			// Build list of valid fields for the error message
			validFields := sliceutil.SortedKeys(knownToolFields)
			maxFields := min(10, len(validFields))
			return nil, fmt.Errorf("unknown property '%s' in tool configuration. Valid properties include: %s.\n\nExample:\ntools:\n  my-tool:\n    command: \"node server.js\"\n    args: [\"--verbose\"]\n\nSee: %s", field, strings.Join(validFields[:maxFields], ", "), constants.DocsToolsURL)
		}
	}

	return result, nil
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
