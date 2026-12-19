package workflow

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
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

		compatibilityWarnings, err := mcpconfig.ValidateServer(toolName, config)
		if err != nil {
			return nil, wrapMCPValidationError(err)
		}
		warnings = append(warnings, compatibilityWarnings...)
	}

	mcpValidationLog.Print("MCP configuration validation completed successfully")
	return warnings, nil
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

func wrapMCPValidationError(err error) error {
	var ve *mcpconfig.ValidationError
	if errors.As(err, &ve) {
		return NewValidationError(ve.Field, ve.Value, ve.Reason, ve.Suggestion)
	}
	return err
}
