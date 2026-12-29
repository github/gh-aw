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
func (e *CodexEngine) RenderMCPConfig(out *strings.Builder, tools map[string]any, mcpTools []string, workflowData *WorkflowData) error {
	return e.renderMCPConfig(out, tools, mcpTools, workflowData, mcpRenderInputs{})
}

func (e *CodexEngine) renderMCPConfig(out *strings.Builder, tools map[string]any, mcpTools []string, workflowData *WorkflowData, inputs mcpRenderInputs) error {
	return renderCodexGatewayConfig(out, tools, mcpTools, workflowData, buildMCPGatewayConfig(workflowData), inputs)
}

func renderCodexGatewayConfig(out *strings.Builder, tools map[string]any, mcpTools []string, workflowData *WorkflowData, gateway *MCPGatewayRuntimeConfig, inputs mcpRenderInputs) error {
	if codexMCPLog.Enabled() {
		codexMCPLog.Printf("Rendering MCP config for Codex: mcp_tools=%v, tool_count=%d", mcpTools, len(tools))
	}

	out.WriteString(codexRunBlockIndent + "export GH_AW_CODEX_CONFIG=\"${RUNNER_TEMP}/gh-aw/mcp-config/codex-config.json\"\n")
	out.WriteString(codexRunBlockIndent + "\n")
	out.WriteString(codexRunBlockIndent + "# Generate JSON config for MCP gateway\n")
	createRenderer := buildMCPRendererFactory(workflowData, "json", false, false, inputs)
	if err := RenderJSONMCPConfig(out, tools, mcpTools, workflowData, JSONMCPConfigOptions{
		diagnosticSink: inputs.pins.diagnosticSink,
		ConfigPath:     constants.ShellMcpServersJsonPath, GatewayConfig: gateway,
		Renderers: buildStandardJSONMCPRenderers(workflowData, createRenderer, func(out *strings.Builder, toolName string, toolConfig map[string]any, isLast bool) error {
			return NewCodexEngine().renderCodexJSONMCPConfigWithContext(out, toolName, toolConfig, isLast, workflowData, inputs.pins)
		}),
	}); err != nil {
		return err
	}

	out.WriteString(codexRunBlockIndent + "\n")
	out.WriteString(codexRunBlockIndent + "# Sync converter output to writable CODEX_HOME for Codex\n")
	out.WriteString(codexRunBlockIndent + `"$(command -v node)" "${RUNNER_TEMP}/gh-aw/actions/convert_gateway_config_codex.cjs" --copy-config` + "\n")

	return nil
}

func (e *CodexEngine) getOpenAIProxyProviderBaseURL(workflowData *EngineRun) string {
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
func (e *CodexEngine) renderCodexJSONMCPConfigWithContext(out *strings.Builder, toolName string, toolConfig map[string]any, isLast bool, workflowData *WorkflowData, pins actionPinServices) error {
	// Determine if localhost URLs should be rewritten to host.docker.internal
	rewriteLocalhost := shouldRewriteLocalhostToDocker(workflowData)
	codexMCPLog.Printf("Rendering JSON MCP config for gateway tool: %s (isLast=%v, rewrite_localhost=%v)", toolName, isLast, rewriteLocalhost)

	// Use the shared renderer with JSON format for gateway
	renderer := MCPConfigRenderer{
		Format:                   "json",
		IndentLevel:              "              ",
		RewriteLocalhostToDocker: rewriteLocalhost,
		GuardPolicies:            deriveWriteSinkGuardPolicyFromWorkflow(workflowData),
		ContainerPinMappings:     pins.containers,
		actionPins:               pins,
	}

	out.WriteString("              \"" + toolName + "\": {\n")

	err := renderSharedMCPConfig(out, toolName, toolConfig, renderer)
	if err != nil {
		codexMCPLog.Printf("Failed to render JSON MCP config for tool %s: %v", toolName, err)
		return err
	}

	if isLast {
		out.WriteString("              }\n")
	} else {
		out.WriteString("              },\n")
	}

	return nil
}
