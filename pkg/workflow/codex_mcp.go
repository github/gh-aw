package workflow

import (
	"net"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
)

var codexMCPLog = logger.New("workflow:codex_mcp")

const (
	codexOpenAIProxyProviderID   = "openai-proxy"
	codexOpenAIProxyProviderName = "OpenAI AWF proxy"
	codexRunBlockIndent          = "          "
)

// RenderMCPConfig generates MCP server configuration for Codex
func (e *CodexEngine) RenderMCPConfig(yaml *strings.Builder, tools map[string]any, mcpTools []string, workflowData *WorkflowData) error {
	return e.renderMCPConfig(yaml, tools, mcpTools, workflowData, actionPinServices{})
}

func (e *CodexEngine) renderMCPConfig(yaml *strings.Builder, tools map[string]any, mcpTools []string, workflowData *WorkflowData, pins actionPinServices) error {
	return renderCodexGatewayConfig(yaml, tools, mcpTools, workflowData, buildMCPGatewayConfig(workflowData), pins)
}

func renderCodexGatewayConfig(yaml *strings.Builder, tools map[string]any, mcpTools []string, workflowData *WorkflowData, gateway *MCPGatewayRuntimeConfig, pins actionPinServices) error {
	if codexMCPLog.Enabled() {
		codexMCPLog.Printf("Rendering MCP config for Codex: mcp_tools=%v, tool_count=%d", mcpTools, len(tools))
	}

	yaml.WriteString(codexRunBlockIndent + "export GH_AW_CODEX_CONFIG=\"${RUNNER_TEMP}/gh-aw/mcp-config/codex-config.json\"\n")
	yaml.WriteString(codexRunBlockIndent + "\n")
	yaml.WriteString(codexRunBlockIndent + "# Generate JSON config for MCP gateway\n")
	createRenderer := buildMCPRendererFactory(workflowData, "json", false, false, pins)
	if err := RenderJSONMCPConfig(yaml, tools, mcpTools, workflowData, JSONMCPConfigOptions{
		diagnosticSink: pins.diagnosticSink,
		ConfigPath:     constants.ShellMcpServersJsonPath, GatewayConfig: gateway,
		Renderers: buildStandardJSONMCPRenderers(workflowData, createRenderer, func(yaml *strings.Builder, toolName string, toolConfig map[string]any, isLast bool) error {
			return NewCodexEngine().renderCodexJSONMCPConfigWithContext(yaml, toolName, toolConfig, isLast, workflowData, pins)
		}),
	}); err != nil {
		return err
	}

	yaml.WriteString(codexRunBlockIndent + "\n")
	yaml.WriteString(codexRunBlockIndent + "# Sync converter output to writable CODEX_HOME for Codex\n")
	yaml.WriteString(codexRunBlockIndent + `"$(command -v node)" "${RUNNER_TEMP}/gh-aw/actions/convert_gateway_config_codex.cjs" --copy-config` + "\n")

	return nil
}

func (e *CodexEngine) getOpenAIProxyProviderBaseURL(input engineInput) string {
	workflowData := engineSettings(input)
	// AWF exposes each provider on its own gateway port. GitHub-hosted inference
	// (copilot/ models) is only served on the Copilot port (10002); the shared
	// OpenAI/Responses gateway port (10000) answers with a 404 "OpenAI proxy not
	// configured" error when no OpenAI credentials are present.
	port := constants.CodexLLMGatewayPort
	if e.ResolveLLMProvider(workflowData) == LLMProviderGitHub {
		port = constants.CopilotLLMGatewayPort
	}
	return "http://" + net.JoinHostPort(constants.AWFAPIProxyContainerIP, strconv.Itoa(port))
}

// renderCodexJSONMCPConfigWithContext generates custom MCP server configuration in JSON format for gateway
// This is used to generate the JSON config file that the MCP gateway reads
func (e *CodexEngine) renderCodexJSONMCPConfigWithContext(yaml *strings.Builder, toolName string, toolConfig map[string]any, isLast bool, workflowData *WorkflowData, pins actionPinServices) error {
	// Determine if localhost URLs should be rewritten to host.docker.internal
	rewriteLocalhost := shouldRewriteLocalhostToDocker(workflowData)
	codexMCPLog.Printf("Rendering JSON MCP config for gateway tool: %s (isLast=%v, rewrite_localhost=%v)", toolName, isLast, rewriteLocalhost)

	// Use the shared renderer with JSON format for gateway
	renderer := MCPConfigRenderer{
		Format:                   "json",
		IndentLevel:              "              ",
		RewriteLocalhostToDocker: rewriteLocalhost,
		GuardPolicies:            deriveWriteSinkGuardPolicyFromWorkflow(workflowData),
		ContainerPinMappings:     workflowData.getContainerPinMappings(),
		actionPins:               pins,
	}

	yaml.WriteString("              \"" + toolName + "\": {\n")

	err := renderSharedMCPConfig(yaml, toolName, toolConfig, renderer)
	if err != nil {
		codexMCPLog.Printf("Failed to render JSON MCP config for tool %s: %v", toolName, err)
		return err
	}

	if isLast {
		yaml.WriteString("              }\n")
	} else {
		yaml.WriteString("              },\n")
	}

	return nil
}
