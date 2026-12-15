// Package workflow provides YAML rendering for MCP server configurations.
//
// # MCP Configuration Renderer Module
//
// The renderer subsystem is split across focused files for maintainability:
//
//   - mcp_renderer.go         — Factory (NewMCPConfigRenderer), custom-tool switch handler
//     (HandleCustomMCPToolInSwitch), top-level JSON orchestrator (RenderJSONMCPConfig).
//   - mcp_renderer_types.go   — All struct and func-type definitions (MCPRendererOptions,
//     MCPConfigRendererUnified, RenderCustomMCPToolConfigHandler, MCPToolRenderers,
//     JSONMCPConfigOptions, GitHubMCPDockerOptions, GitHubMCPRemoteOptions).
//   - mcp_renderer_github.go  — GitHub MCP rendering: RenderGitHubMCP, renderGitHubTOML,
//     RenderGitHubMCPDockerConfig, RenderGitHubMCPRemoteConfig.
//   - mcp_renderer_builtin.go — Built-in MCP server renderers: SafeOutputs,
//     MCPScripts, AgenticWorkflows (JSON + TOML for each).
//   - mcp_renderer_guard.go   — Guard / access-control policy rendering:
//     renderGuardPoliciesJSON, renderGuardPoliciesToml.
//
// All files belong to package workflow — no import path changes required.
//
// Renderer architecture:
// The renderer uses the MCPConfigRendererUnified struct with MCPRendererOptions
// to configure engine-specific behaviors:
//   - IncludeCopilotFields: Add "type" and "tools" fields for Copilot
//   - InlineArgs: Render args inline (Copilot) vs multi-line (Claude/Custom)
//   - Format: "json" for JSON-like or "toml" for TOML-like output
//   - IsLast: Control trailing commas in rendered configuration
//
// Engine-specific rendering:
//   - Copilot: JSON format with "type" and "tools" fields, inline args
//   - Claude: JSON format without Copilot fields, multi-line args
//   - Codex: TOML format for MCP configuration
//   - Custom: Same as Claude (JSON, multi-line args)
//
// Example usage:
//
//	renderer := NewMCPConfigRenderer(MCPRendererOptions{
//	   IncludeCopilotFields: true,
//	   InlineArgs: true,
//	   Format: "json",
//	   IsLast: false,
//	})
//
// renderer.RenderGitHubMCP(yaml, githubTool, workflowData)
package workflow

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/logger"
)

var mcpRendererLog = logger.New("workflow:mcp_renderer")

// safeMCPServerIDRE matches MCP server IDs that are safe to embed inside an unquoted bash heredoc.
// The pattern allows alphanumeric characters, hyphens, and underscores — the same characters used
// for built-in tool names and typical custom mcp-server keys.
var safeMCPServerIDRE = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// Trusted bot identities are emitted into the same unquoted heredoc as server IDs.
var safeMCPTrustedBotRE = regexp.MustCompile(`^[A-Za-z0-9_-]+(\[bot\])?$`)

// isSafeMCPServerID reports whether id can be safely embedded inside an unquoted bash heredoc
// without triggering shell expansion.
func isSafeMCPServerID(id string) bool {
	return id != "" && safeMCPServerIDRE.MatchString(id)
}

func durationStringToSeconds(durationValue string) (int, error) {
	parsedDuration, err := time.ParseDuration(durationValue)
	if err != nil {
		return 0, err
	}
	return int(parsedDuration.Round(time.Second) / time.Second), nil
}

// NewMCPConfigRenderer creates a new unified MCP config renderer with the specified options
func NewMCPConfigRenderer(opts MCPRendererOptions) *MCPConfigRendererUnified {
	mcpRendererLog.Printf("Creating MCP renderer: format=%s, copilot_fields=%t, inline_args=%t, is_last=%t",
		opts.Format, opts.IncludeCopilotFields, opts.InlineArgs, opts.IsLast)
	return &MCPConfigRendererUnified{
		options: opts,
	}
}

// HandleCustomMCPToolInSwitch processes custom MCP tools in the default case of a switch statement.
// This shared function extracts the common pattern used across all workflow engines.
//
// Parameters:
//   - yaml: The string builder for YAML output
//   - toolName: The name of the tool being processed
//   - tools: The tools map containing tool configurations (supports both expanded and non-expanded tools)
//   - isLast: Whether this is the last tool in the list
//   - renderFunc: Engine-specific function to render the MCP configuration
//
// Returns:
//   - bool: true if a custom MCP tool was handled, false otherwise
func HandleCustomMCPToolInSwitch(
	yaml *strings.Builder,
	toolName string,
	tools map[string]any,
	isLast bool,
	renderFunc RenderCustomMCPToolConfigHandler,
) bool {
	return diagnosticSink{}.handleCustomMCPTool(yaml, toolName, tools, isLast, renderFunc)
}

func (s diagnosticSink) handleCustomMCPTool(yaml *strings.Builder, toolName string, tools map[string]any, isLast bool, renderFunc RenderCustomMCPToolConfigHandler) bool {
	// Handle custom MCP tools (those with MCP-compatible type)
	if toolConfig, ok := tools[toolName].(map[string]any); ok {
		if hasMcp, _ := hasMCPConfig(toolConfig); hasMcp {
			if err := renderFunc(yaml, toolName, toolConfig, isLast); err != nil {
				s.emitDiagnostic(console.FormatErrorMessage(fmt.Sprintf("generating custom MCP configuration for %s: %v", toolName, err)))
			}
			return true
		}
	}
	return false
}

// RenderJSONMCPConfig renders MCP configuration in JSON format with the common mcpServers structure.
// This shared function extracts the duplicate pattern from Claude, Copilot, and Custom engines.
//
// Parameters:
//   - yaml: The string builder for YAML output
//   - tools: Map of tool configurations
//   - mcpTools: Ordered list of MCP tool names to render
//   - workflowData: Workflow configuration data
//   - options: JSON MCP config rendering options
func RenderJSONMCPConfig(
	yaml *strings.Builder,
	tools map[string]any,
	mcpTools []string,
	workflowData *WorkflowData,
	options JSONMCPConfigOptions,
) error {
	mcpRendererLog.Printf("Rendering JSON MCP config: %d tools", len(mcpTools))

	// Build the JSON configuration in a separate builder for validation
	var configBuilder strings.Builder
	configBuilder.WriteString("          {\n")
	configBuilder.WriteString("            \"mcpServers\": {\n")

	// Filter tools if needed (e.g., Copilot filters out cache-memory)
	var filteredTools []string
	for _, toolName := range mcpTools {
		if options.FilterTool != nil && !options.FilterTool(toolName) {
			mcpRendererLog.Printf("Filtering out MCP tool: %s", toolName)
			continue
		}
		filteredTools = append(filteredTools, toolName)
	}

	mcpRendererLog.Printf("Rendering %d MCP tools after filtering", len(filteredTools))

	// Process each MCP tool
	for i, toolName := range filteredTools {
		isLast := i == len(filteredTools)-1

		switch toolName {
		case lspMCPServerName:
			if workflowData.effectiveTools().LSP.MCPEnabled() {
				if err := renderLSPMCP(&configBuilder, workflowData, isLast); err != nil {
					return fmt.Errorf("render LSP MCP: %w", err)
				}
			} else {
				options.handleCustomMCPTool(&configBuilder, toolName, tools, isLast, options.Renderers.RenderCustomMCPConfig)
			}
		case "github":
			githubTool, ok := tools["github"].(map[string]any)
			if !ok {
				githubTool = nil
			}
			options.Renderers.RenderGitHub(&configBuilder, githubTool, isLast, workflowData)
		case "cache-memory":
			options.Renderers.RenderCacheMemory(&configBuilder, isLast, workflowData)
		case "agentic-workflows":
			options.Renderers.RenderAgenticWorkflows(&configBuilder, isLast)
		case "safe-outputs":
			options.Renderers.RenderSafeOutputs(&configBuilder, isLast, workflowData)
		case "ledger":
			if options.Renderers.RenderLedger != nil {
				options.Renderers.RenderLedger(&configBuilder, isLast, workflowData)
			}
		case "work-queue":
			if options.Renderers.RenderWorkQueue != nil {
				options.Renderers.RenderWorkQueue(&configBuilder, isLast, workflowData)
			}
		case "mcp-scripts":
			if options.Renderers.RenderMCPScripts != nil {
				options.Renderers.RenderMCPScripts(&configBuilder, &workflowData.Slices.MCPScripts, isLast)
			}
		case enclaveMCPServerName:
			if options.Renderers.RenderEnclave != nil {
				options.Renderers.RenderEnclave(&configBuilder, workflowData, isLast)
			}
		default:
			// Handle custom MCP tools using shared helper
			options.handleCustomMCPTool(&configBuilder, toolName, tools, isLast, options.Renderers.RenderCustomMCPConfig)
		}
	}

	configBuilder.WriteString("            }")
	if options.GatewayConfig != nil {
		if err := renderGatewayTemplate(&configBuilder, options.GatewayConfig); err != nil {
			return err
		}
	}
	configBuilder.WriteString("\n          }\n")

	// Get the generated configuration
	generatedConfig := configBuilder.String()

	delimiter := GenerateHeredocDelimiterFromContent("MCP_CONFIG", generatedConfig)
	// Resolve the node binary to its absolute path so the command is robust
	// against PATH modifications that may occur later in the workflow.
	yaml.WriteString("          GH_AW_NODE=$(which node 2>/dev/null || command -v node 2>/dev/null || echo node)\n")
	// Write the configuration to the YAML output
	yaml.WriteString("          cat << " + delimiter + " | \"$GH_AW_NODE\" \"${RUNNER_TEMP}/gh-aw/actions/start_mcp_gateway.cjs\"\n") //nolint:generatedyamlheredoc // Gateway stdin rendering remains to be migrated.
	yaml.WriteString(generatedConfig)
	yaml.WriteString("          " + delimiter + "\n")

	// Note: Post-EOF commands are no longer needed since we pipe directly to the gateway script
	return nil
}

// The port is a shell integer, not a JSON string. Keep the compact identity
// and policy lists inline because the lock-file delimiter hashes these bytes.
func renderGatewayTemplate(out *strings.Builder, config *MCPGatewayRuntimeConfig) error {
	const indent = "              "
	out.WriteString(",\n            \"gateway\": {\n")
	out.WriteString(indent + `"port": $MCP_GATEWAY_PORT,` + "\n")
	out.WriteString(indent + `"domain": ` + mustMarshalJSONString(config.Domain))
	if len(config.AgentIDs) == 0 {
		out.WriteString(",\n" + indent + `"agentId": ` + mustMarshalJSONString(config.AgentID))
	} else {
		ids, err := json.Marshal(config.AgentIDs)
		if err != nil {
			return fmt.Errorf("failed to marshal gateway agent IDs: %w", err)
		}
		out.WriteString(",\n" + indent + `"agentIds": ` + string(ids))
		if len(config.AgentPolicies) > 0 {
			policies, err := json.Marshal(config.AgentPolicies)
			if err != nil {
				return fmt.Errorf("failed to marshal gateway agent policies: %w", err)
			}
			out.WriteString(",\n" + indent + `"agentPolicies": ` + string(policies))
		}
	}
	if config.PayloadDir != "" {
		out.WriteString(",\n" + indent + `"payloadDir": ` + mustMarshalJSONString(config.PayloadDir))
	}
	if len(config.TrustedBots) > 0 {
		for _, bot := range config.TrustedBots {
			if !safeMCPTrustedBotRE.MatchString(bot) {
				return fmt.Errorf("sandbox.mcp.trusted-bots: invalid identity %q; use only ASCII letters, digits, hyphens, or underscores, optionally followed by [bot] (for example, github-actions[bot])", bot)
			}
		}
		out.WriteString(",\n" + indent + `"trustedBots": ["` + strings.Join(config.TrustedBots, `", "`) + `"]`)
	}
	options := struct {
		KeepaliveInterval int    `json:"keepaliveInterval,omitempty"`
		SessionTimeout    string `json:"sessionTimeout,omitempty"`
		ToolTimeout       *int   `json:"toolTimeout,omitempty"`
		StartupTimeout    int    `json:"startupTimeout,omitempty"`
		ForcePublicRepos  *bool  `json:"forcePublicRepos,omitempty"`
	}{
		KeepaliveInterval: config.KeepaliveInterval,
		SessionTimeout:    config.SessionTimeout,
		StartupTimeout:    max(config.StartupTimeout, 0),
	}
	if config.ToolTimeout != "" {
		seconds, err := durationStringToSeconds(config.ToolTimeout)
		if err != nil {
			return fmt.Errorf("failed to parse engine.mcp.tool-timeout %q for gateway.toolTimeout: %w", config.ToolTimeout, err)
		}
		options.ToolTimeout = &seconds
	}
	if config.ForcePublicRepos != nil && !*config.ForcePublicRepos {
		options.ForcePublicRepos = config.ForcePublicRepos
	}
	fields, err := marshalMCPFields(options, indent)
	if err != nil {
		return err
	}
	if fields != "" {
		out.WriteString(",\n" + fields)
	}
	if len(config.SinkVisibilityExemptServers) > 0 {
		for _, serverID := range config.SinkVisibilityExemptServers {
			if !isSafeMCPServerID(serverID) {
				return fmt.Errorf("private-to-public-flows: server ID %q contains characters that are unsafe for shell heredoc emission; IDs must match [A-Za-z0-9_-]+. Example:\n\nfirewall:\n  private-to-public-flows:\n    allowed-server-ids:\n      - my-safe-server", serverID)
			}
		}
		out.WriteString(",\n" + indent + `"sinkVisibilityExemptServers": ["` + strings.Join(config.SinkVisibilityExemptServers, `", "`) + `"]`)
	}
	if config.OTLPEndpoint != "" {
		// Credentials stay in the container environment, never gateway stdin.
		telemetry, err := json.MarshalIndent(struct {
			Endpoint string `json:"endpoint"`
			TraceID  string `json:"traceId"`
			SpanID   string `json:"spanId"`
		}{
			Endpoint: "${OTEL_EXPORTER_OTLP_ENDPOINT}",
			TraceID:  "${GITHUB_AW_OTEL_TRACE_ID}",
			SpanID:   "${GITHUB_AW_OTEL_PARENT_SPAN_ID}",
		}, indent, "  ")
		if err != nil {
			return fmt.Errorf("marshal gateway opentelemetry: %w", err)
		}
		out.WriteString(",\n" + indent + `"opentelemetry": ` + string(telemetry))
	}
	out.WriteString("\n            }")
	return nil
}
