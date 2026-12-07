// This file provides Copilot engine tool permission and error pattern logic.
//
// This file handles three key responsibilities:
//
//  1. Tool Permission Arguments (computeCopilotToolArguments):
//     Converts workflow tool configurations into --allow-tool flags for Copilot CLI.
//     Handles bash/shell tools, edit tools, safe outputs, mcp-scripts, and MCP servers.
//     Supports granular permissions (e.g., "github(get_file)") and server-level wildcards.
//
//  2. Tool Argument Comments (generateCopilotToolArgumentsComment):
//     Generates human-readable comments documenting which tool permissions are granted.
//     Used in compiled workflows for transparency and debugging.
//
//  3. Error Patterns (GetErrorPatterns):
//     Defines regex patterns for extracting error messages from Copilot CLI logs.
//     Includes timestamped log formats, command failures, module errors, and permission issues.
//     Used by log parsers to detect and categorize errors.
//
// These functions are grouped together because they all relate to tool configuration
// and error handling in the Copilot engine.

package workflow

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/setutil"
)

var copilotEngineToolsLog = logger.New("workflow:copilot_engine_tools")

// sanitizeCopilotShellCommand truncates a bash tool command at the first single
// quote to produce a safe prefix for the Copilot CLI --allow-tool shell() argument.
//
// Copilot CLI uses prefix matching for shell() arguments, so shell(jq) matches any
// jq invocation including "jq '.filter' ...". Single quotes in the allow-tool argument
// cause the Copilot CLI to crash at startup because of quoting conflicts in the
// multi-level shell escaping required by the AWF entrypoint.
//
// Returns the sanitized command and whether sanitization was needed.
func sanitizeCopilotShellCommand(cmdStr string) (string, bool) {
	prefix, _, found := strings.Cut(cmdStr, "'")
	if !found {
		return cmdStr, false
	}
	// Trim trailing whitespace from the prefix.
	// shell(jq) prefix-matches any jq invocation, preserving full tool access.
	return strings.TrimRight(prefix, " "), true
}

func normalizeCopilotBashCommand(cmdStr string) string {
	cmdStr, _ = normalizeBashCommand(cmdStr)
	if !strings.HasSuffix(cmdStr, "*") || cmdStr == "*" ||
		strings.ContainsAny(cmdStr, " \t\r\n:") {
		return cmdStr
	}

	command := strings.TrimSuffix(cmdStr, "*")
	if command == "" || strings.ContainsAny(command, "*?[]") {
		return cmdStr
	}
	return command + ":*"
}

// computeCopilotToolArguments computes the --allow-tool arguments for Copilot CLI based on tool configurations.
// It handles bash/shell tools, edit tools, safe outputs, mcp-scripts, and MCP server tools.
// Returns a sorted list of arguments ready to be passed to the Copilot CLI.
func (e *CopilotEngine) computeCopilotToolArguments(tools map[string]any, safeOutputs *SafeOutputsConfig, mcpScripts *MCPScriptsConfig, workflowData *WorkflowData) []string { //nolint:largefunc // Existing engine permission mapping is intentionally centralized.
	copilotEngineToolsLog.Printf("Computing tool arguments: tools=%d", len(tools))
	if tools == nil {
		tools = make(map[string]any)
	}

	var args []string
	hasRestrictedBashAllowlist := false
	hasUnrestrictedBash := false
	bashDisabled := workflowData != nil && workflowData.BashDisabled

	// Check if bash has wildcard - if so, use --allow-all-tools in CLI mode.
	// SDK mode and restricted-network workflows must keep shell permission scoped
	// because --allow-all-tools would also authorize hosted web tools.
	if bashConfig, hasBash := tools["bash"]; hasBash && !bashDisabled {
		if bashCommands, ok := bashConfig.([]any); ok {
			// Check for :* or * wildcard - if present, allow all tools
			for _, cmd := range bashCommands {
				if cmdStr, ok := cmd.(string); ok {
					if cmdStr == ":*" || cmdStr == "*" {
						if isCopilotSDKMode(workflowData) ||
							(workflowData != nil && hasNetworkRestrictions(workflowData.NetworkPermissions)) {
							hasUnrestrictedBash = true
							break
						}
						// Use --allow-all-tools flag instead of individual tool permissions
						copilotEngineToolsLog.Print("Bash wildcard detected, using --allow-all-tools")
						return []string{"--allow-all-tools"}
					}
				}
			}
		}
	}

	// Handle bash/shell tools (when no wildcard)
	if !bashDisabled {
		if hasUnrestrictedBash {
			args = append(args, "--allow-tool", "shell")
		} else if bashConfig, hasBash := tools["bash"]; hasBash && isCopilotToolValueEnabled(tools, "bash") {
			if bashCommands, ok := bashConfig.([]any); ok {
				hasRestrictedBashAllowlist = len(bashCommands) > 0
				// Add specific shell commands
				for _, cmd := range bashCommands {
					if cmdStr, ok := cmd.(string); ok {
						// Normalize the documented command wildcard (e.g. "curl*") to
						// Copilot's command/argument form (shell(curl:*)). Also strip the
						// trailing " *" form (e.g. "jq *") to its canonical prefix form.
						cmdStr = normalizeCopilotBashCommand(cmdStr)
						// For stem commands (like dotnet, npm, cargo), Copilot CLI uses
						// subcommand matching. When the user specifies just the base command
						// (e.g., "dotnet"), append :* so "dotnet build", "dotnet test", etc.
						// are all permitted. Skip if the command already has a colon (explicit
						// matching) or a space (user already specified the subcommand).
						if !strings.Contains(cmdStr, ":") && !strings.Contains(cmdStr, " ") && constants.CopilotStemCommands[cmdStr] {
							args = append(args, "--allow-tool", fmt.Sprintf("shell(%s:*)", cmdStr))
						} else {
							sanitized, wasSanitized := sanitizeCopilotShellCommand(cmdStr)
							if wasSanitized {
								fmt.Fprintln(os.Stderr, console.FormatWarningMessage(
									fmt.Sprintf("bash tool %q contains single quotes that crash Copilot CLI; "+
										"truncated to safe prefix %q for shell() prefix-matching. "+
										"Use %q in your workflow to silence this warning.",
										cmdStr, sanitized, sanitized)))
							}
							args = append(args, "--allow-tool", fmt.Sprintf("shell(%s)", sanitized))
						}
					}
				}
			} else {
				// Bash with no specific commands or null value - allow all shell
				args = append(args, "--allow-tool", "shell")
			}
		}
	}

	// When MCP tools are mounted as CLI commands and bash uses a restricted allowlist,
	// ensure mounted MCP CLI commands are executable via shell(<server>:*).
	// This avoids Copilot CLI permission blocks for mounted commands such as safeoutputs.
	if hasRestrictedBashAllowlist {
		effectiveWorkflowData := buildCLIWorkflowDataForMounts(workflowData, tools, safeOutputs, mcpScripts)

		for _, serverName := range getMountedCLIServerNamesIfBashRestricted(effectiveWorkflowData, tools, safeOutputs, mcpScripts) {
			args = append(args, "--allow-tool", fmt.Sprintf("shell(%s:*)", serverName))
		}
		// When playwright is configured in CLI mode, playwright-cli must be executable.
		// Automatically add shell(playwright-cli:*) to the restricted bash allowlist.
		if isPlaywrightCLIMode(effectiveWorkflowData.Tools) {
			args = append(args, "--allow-tool", "shell(playwright-cli:*)")
		}
		// When GitHub CLI mode is enabled (tools.github.mode: gh-proxy), GitHub access
		// goes through the gh CLI, so allow shell(gh:*).
		if isGitHubCLIModeEnabled(effectiveWorkflowData) {
			args = append(args, "--allow-tool", "shell(gh:*)")
		}
	}

	// Handle edit tools requirement for file write access
	// Note: safe-outputs do not need write permission as they use MCP
	if isCopilotEditToolEnabled(tools, workflowData) {
		copilotEngineToolsLog.Print("Edit tool enabled, adding write permission")
		args = append(args, "--allow-tool", "write")
	}

	// Handle safe_outputs MCP server - allow all tools if safe outputs are enabled
	// This includes both safeOutputs config and safeOutputs.Jobs
	if HasSafeOutputsEnabled(safeOutputs) {
		copilotEngineToolsLog.Print("Safe-outputs enabled, adding MCP server permission")
		args = append(args, "--allow-tool", constants.SafeOutputsMCPServerID.String())
	}

	// Handle mcp_scripts MCP server - allow the server if mcp-scripts are configured and feature flag is enabled
	if IsMCPScriptsEnabled(mcpScripts) {
		args = append(args, "--allow-tool", constants.MCPScriptsMCPServerID.String())
	}

	if workflowData != nil && len(workflowData.lspMCPExtensions) > 0 {
		for _, tool := range lspMCPTools(workflowData) {
			args = append(args, "--allow-tool", fmt.Sprintf("%s(%s)", lspMCPServerName, tool))
		}
	}

	if isCopilotToolValueEnabled(tools, "web-fetch") && e.UsesWebFetchFallback(workflowData) {
		args = append(args, "--allow-tool", webFetchMCPServer)
	}

	// Built-in tool names that should be skipped when processing MCP servers
	// Note: GitHub is NOT included here because it needs MCP configuration in CLI mode
	// Note: native web-search is unavailable in offline BYOK mode
	builtInTools := map[string]struct {
	}{
		"bash":         {},
		"edit":         {},
		"web-fetch":    {},
		"web-search":   {},
		"playwright":   {},
		"cache-memory": {},
		"drive-memory": {},
	}

	// Handle MCP server tools
	for toolName, toolConfig := range tools {
		// Skip built-in tools we've already handled
		if setutil.Contains(builtInTools, toolName) {
			continue
		}

		// GitHub is a special case - it's an MCP server but doesn't have explicit MCP config in the workflow
		// It gets MCP configuration through the parser's processBuiltinMCPTool
		if toolName == "github" {
			if workflowData != nil {
				if _, explicitlyDisabled := workflowData.ExplicitlyDisabledTools["github"]; explicitlyDisabled {
					continue
				}
			}
			if toolConfigMap, ok := toolConfig.(map[string]any); ok {
				if allowed, hasAllowed := toolConfigMap["allowed"]; hasAllowed {
					if allowedList, ok := allowed.([]any); ok {
						// Process allowed list in a single pass
						hasWildcard := false
						for _, allowedTool := range allowedList {
							if toolStr, ok := allowedTool.(string); ok {
								if toolStr == "*" {
									// Wildcard means allow entire GitHub MCP server
									hasWildcard = true
								} else {
									// Add individual tool permission
									args = append(args, "--allow-tool", fmt.Sprintf("github(%s)", toolStr))
								}
							}
						}

						// Add server-level permission only if wildcard was present
						if hasWildcard {
							args = append(args, "--allow-tool", "github")
						}
					}
				} else {
					// No allowed field specified - allow entire GitHub MCP server
					args = append(args, "--allow-tool", "github")
				}
			} else {
				// GitHub tool exists but is not a map (e.g., github: null) - allow entire server
				args = append(args, "--allow-tool", "github")
			}
			continue
		}

		// The work-queue server is built in. A declared worker may stage its one
		// Claim outcome natively unless cli-proxy removes the native server; the
		// grant authorizes neither an assignment nor publication.
		if toolName == "work-queue" {
			data := workflowData
			if data == nil || data.Tools == nil || data.ParsedTools == nil {
				data = buildCLIWorkflowDataForMounts(workflowData, tools, safeOutputs, mcpScripts)
			}
			if isWorkQueueWorker(data) && !slices.Contains(getMCPCLIExcludeFromAgentConfig(data), toolName) {
				args = append(args, "--allow-tool", "work-queue(work_queue_claim_finish)")
			}
			continue
		}

		// Check if this is an MCP server configuration
		if toolConfigMap, ok := toolConfig.(map[string]any); ok {
			if hasMcp, _ := hasMCPConfig(toolConfigMap); hasMcp {
				copilotEngineToolsLog.Printf("Adding custom MCP server permission: %s", toolName)
				hasAllowedField := false
				allowWholeServer := true
				if allowed, hasAllowed := toolConfigMap["allowed"]; hasAllowed {
					hasAllowedField = true
					allowWholeServer = false
					if allowedList, ok := allowed.([]any); ok {
						for _, allowedTool := range allowedList {
							if toolStr, ok := allowedTool.(string); ok {
								if toolStr == "*" {
									allowWholeServer = true
									break
								}
								args = append(args, "--allow-tool", fmt.Sprintf("%s(%s)", toolName, toolStr))
							}
						}
					}
				}
				// SDK permission checks use individual entries when an MCP allowlist
				// exists. CLI mode retains the server-wide grant for compatibility.
				if !isCopilotSDKMode(workflowData) || !hasAllowedField || allowWholeServer {
					args = append(args, "--allow-tool", toolName)
				}
			}
		}
	}

	// Sort and deduplicate values, then rebuild args.
	// Deduplication is needed because sanitizeCopilotShellCommand can truncate
	// multiple different commands to the same safe prefix (e.g. several jq filters
	// all become "jq"), producing duplicate --allow-tool shell(jq) entries.
	if len(args) > 0 {
		var values []string
		expectValue := false
		for _, arg := range args {
			if expectValue {
				values = append(values, arg)
			}
			expectValue = !expectValue
		}
		slices.Sort(values)

		// Rebuild args with sorted, deduplicated values
		newArgs := make([]string, 0, len(args))
		prev := ""
		for _, value := range values {
			if value == prev {
				continue
			}
			newArgs = append(newArgs, "--allow-tool", value)
			prev = value
		}
		args = newArgs
	}

	copilotEngineToolsLog.Printf("Computed %d tool arguments", len(args)/2)
	return args
}

// generateCopilotToolArgumentsComment generates a multi-line comment showing each tool argument.
// This is used to document which tool permissions are being granted in the compiled workflow.
func (e *CopilotEngine) generateCopilotToolArgumentsComment(tools map[string]any, safeOutputs *SafeOutputsConfig, mcpScripts *MCPScriptsConfig, workflowData *WorkflowData, indent string) string {
	toolArgs := e.computeCopilotToolArguments(tools, safeOutputs, mcpScripts, workflowData)
	if len(toolArgs) == 0 {
		return ""
	}

	var comment strings.Builder
	comment.WriteString(indent + "# Copilot CLI tool arguments (sorted):\n")

	// Group flag-value pairs for better readability
	var flag string
	expectValue := false
	for _, arg := range toolArgs {
		if !expectValue {
			flag = arg
			expectValue = true
			continue
		}
		fmt.Fprintf(&comment, "%s# %s %s\n", indent, flag, arg) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
		expectValue = false
	}

	return comment.String()
}
