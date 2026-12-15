package workflow

import (
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
)

var copilotMCPLog = logger.New("workflow:copilot_mcp")

// copilotMCPToolFilter returns true for MCP tools that should be included in the Copilot MCP config.
// File-backed memory tools are excluded because they are not MCP servers.
func copilotMCPToolFilter(toolName string) bool {
	return toolName != "cache-memory" && toolName != "drive-memory"
}

// RenderMCPConfig generates MCP server configuration for Copilot CLI
func (e *CopilotEngine) RenderMCPConfig(yaml *strings.Builder, tools map[string]any, mcpTools []string, workflowData *WorkflowData) error {
	return e.renderMCPConfig(yaml, tools, mcpTools, workflowData, actionPinServices{})
}

func (e *CopilotEngine) renderMCPConfig(yaml *strings.Builder, tools map[string]any, mcpTools []string, workflowData *WorkflowData, pins actionPinServices) error {
	copilotMCPLog.Printf("Rendering MCP config for Copilot engine: mcpTools=%d", len(mcpTools))

	// For ARC/DinD topology with firewall enabled, override HOME to the daemon-visible
	// writable path before creating the .copilot config directory. GitHub Actions steps
	// do not inherit step-local exports from preceding steps, so each step that uses
	// $HOME-based paths must set HOME independently.
	//
	// The condition mirrors buildCopilotAWFPathSetup in copilot_engine_execution.go, which
	// sets HOME only for arc-dind and is only called when the firewall is enabled. This
	// ensures the producer (MCP gateway step) and the consumer (Copilot execution step)
	// both resolve $HOME to ${RUNNER_TEMP}/gh-aw/home, so they write and read the MCP
	// config from the same path: ${RUNNER_TEMP}/gh-aw/home/.copilot/mcp-config.json.
	//
	// When the firewall is disabled, both steps use the runner's default HOME (/home/runner),
	// and no override is needed because they already agree on the path.
	if isArcDindTopology(workflowData) && isFirewallEnabled(workflowData) {
		fmt.Fprintf(yaml, "          export HOME=%s\n", awfArcDindHomePathExpr)
	}

	// Create the Copilot CLI config directory under the runtime $HOME. The Copilot CLI
	// resolves its config dir as ~/.copilot, which is /home/runner/.copilot on standard
	// GitHub-hosted runners but may differ on self-hosted or containerized runners.
	// HOME is a standard POSIX environment variable inherited from the runner's parent
	// process and passed through to shell steps; other generators (mcp_setup_generator.go,
	// copilot_engine.go session-state) rely on it the same way.
	yaml.WriteString("          mkdir -p \"$HOME/.copilot\"\n")

	// Copilot uses JSON format with type and tools fields, and inline args
	return renderStandardJSONMCPConfig(yaml, renderStandardJSONMCPConfigOptions{
		tools:                tools,
		mcpTools:             mcpTools,
		workflowData:         workflowData,
		configPath:           "$HOME/.copilot/mcp-config.json",
		includeCopilotFields: true,
		inlineArgs:           true,
		actionPins:           pins,
		renderCustom: func(yaml *strings.Builder, toolName string, toolConfig map[string]any, isLast bool) error {
			return e.renderCopilotMCPConfigWithContext(yaml, toolName, toolConfig, isLast, workflowData, pins)
		},
		filterTool: copilotMCPToolFilter,
	})
}

// renderCopilotMCPConfigWithContext generates custom MCP server configuration for Copilot CLI
// This version includes workflowData to determine if localhost URLs should be rewritten
func (e *CopilotEngine) renderCopilotMCPConfigWithContext(yaml *strings.Builder, toolName string, toolConfig map[string]any, isLast bool, workflowData *WorkflowData, pins actionPinServices) error {
	copilotMCPLog.Printf("Rendering custom MCP config for tool: %s", toolName)

	// Determine if localhost URLs should be rewritten to host.docker.internal
	// This is needed when firewall is enabled (agent is not disabled)
	rewriteLocalhost := shouldRewriteLocalhostToDocker(workflowData)
	copilotMCPLog.Printf("Localhost URL rewriting for tool %s: enabled=%t", toolName, rewriteLocalhost)

	// Use the shared renderer with copilot-specific requirements
	renderer := MCPConfigRenderer{
		Format:                   "json",
		IndentLevel:              "                ",
		RequiresCopilotFields:    true,
		RewriteLocalhostToDocker: rewriteLocalhost,
		GuardPolicies:            deriveWriteSinkGuardPolicyFromWorkflow(workflowData),
		ContainerPinMappings:     workflowData.getContainerPinMappings(),
		actionPins:               pins,
	}

	yaml.WriteString("              \"" + toolName + "\": {\n")

	// Use shared renderer for the server configuration
	if err := renderSharedMCPConfig(yaml, toolName, toolConfig, renderer); err != nil {
		return err
	}

	if isLast {
		yaml.WriteString("              }\n")
	} else {
		yaml.WriteString("              },\n")
	}

	return nil
}
