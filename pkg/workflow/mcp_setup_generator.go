// Package workflow provides GitHub Actions setup step generation for MCP servers.
//
// # MCP Setup Generator
//
// This file generates the complete setup sequence for MCP servers in GitHub Actions
// workflows. It orchestrates the initialization of all MCP tools including built-in
// servers (GitHub, safe-outputs, mcp-scripts) and custom HTTP/stdio
// MCP servers.
//
// Key responsibilities:
//   - Identifying and collecting MCP tools from workflow configuration
//   - Generating Docker image download steps
//   - Installing gh-aw extension for agentic-workflows tool
//   - Setting up safe-outputs MCP server runtime files and container config
//   - Setting up mcp-scripts MCP server (config, tool files, HTTP server)
//   - Starting the MCP gateway with proper environment variables
//   - Rendering MCP configuration for the selected AI engine
//
// Setup sequence:
//  1. Download required Docker images
//  2. Install gh-aw extension (if agentic-workflows enabled)
//  3. Write safe-outputs config.json (may contain template expressions; kept small)
//  4. Write safe-outputs tools.json and validation.json (large, no template expressions)
//  5. Prepare safe-outputs runtime files for containerized MCP execution
//  6. Setup mcp-scripts config and tool files (JavaScript, Python, Shell, Go)
//  7. Generate and start mcp-scripts HTTP server
//  8. Start MCP Gateway with all environment variables

// 10. Render engine-specific MCP configuration
//
// MCP tools supported:
//   - github: GitHub API access via MCP (local Docker or remote hosted)
//   - playwright: Browser automation with Playwright
//   - safe-outputs: Controlled output storage for AI agents
//   - mcp-scripts: Custom tool execution with secret passthrough
//   - agentic-workflows: Workflow execution via gh-aw
//   - Custom HTTP/stdio MCP servers
//
// Gateway modes:
//   - Enabled (default): MCP servers run through gateway proxy
//   - Disabled (sandbox: false): Direct MCP server communication
//
// Only inputs referenced by the sanitized safe-outputs config are forwarded.
// Setup gives the same bindings to the gateway and nested tool renderer, then
// returns them to the prepared agent for ordinary execution or sample replay.
// The earlier durable plan and the separate detection run do not receive them.
//
// Related files:
//   - mcp_setup_awf_install.go: Agentic-workflows gh-aw install step generation
//   - mcp_setup_safe_outputs.go: All safe-outputs YAML generation
//   - mcp_setup_scripts.go: mcp-scripts config and tool file generation
//   - mcp_setup_gateway.go: MCP gateway container command construction
//   - mcp_gateway_config.go: Gateway configuration management
//   - mcp_environment.go: Environment variable collection
//   - mcp_renderer.go: MCP configuration YAML rendering
//   - safe_outputs.go: Safe outputs server configuration
//   - mcp_scripts.go: MCP Scripts server configuration
//
// Example workflow setup:
//   - Download Docker images
//   - Write safe-outputs config to ${RUNNER_TEMP}/gh-aw/safeoutputs/
//   - Mount safe-outputs runtime files into the gh-aw node MCP container
//   - Write mcp-scripts config to ${RUNNER_TEMP}/gh-aw/mcp-scripts/
//   - Start mcp-scripts HTTP server on port 3000
//   - Start MCP Gateway (default port 8080)
//   - Render MCP config based on engine (copilot/claude/codex/custom)
package workflow

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/typeutil"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/toolconfig"
)

var mcpSetupGeneratorLog = logger.New("workflow:mcp_setup_generator")

// prepareSafeOutputsConfig resolves dispatch/call workflow targets and builds the
// sanitized safe-outputs config.
func (c *compilation) prepareSafeOutputsConfig(markdownPath string, workflowData *WorkflowData, agentJobNeeds []string) (string, error) {
	if err := populateDispatchWorkflowFiles(&c.settings.workflowReads, workflowData, markdownPath, c.settings.getSharedImportCache()); err != nil {
		return "", err
	}
	populateCallWorkflowFiles(&c.settings.workflowReads, workflowData, markdownPath)
	safeOutputConfig, err := generateSafeOutputsConfigIfEnabled(workflowData, c.protectedFileExclusions(), agentJobNeeds...)
	if err != nil {
		return "", fmt.Errorf("safe outputs setup preparation failed: %w", err)
	}
	return safeOutputConfig, nil
}

func (c *compilation) generateMCPSetup(result *agentResult, in jobInputs, yaml *strings.Builder, engine CodingAgentEngine, workflowData *WorkflowData, agentJobNeeds []string) (map[string]string, error) { //nolint:largefunc // Existing setup orchestration preserves step ordering.
	mcpSetupGeneratorLog.Print("Generating MCP server configuration setup")
	if workflowData == nil {
		return nil, nil
	}

	setup := gatewaySetupServers(workflowData)
	mcpTools := setup.names
	tools := toolsWithEnclaveGitHubIssues(setup.tools, workflowData)
	if settings := workflowData.EffectiveTools().LSP; settings.MCPEnabled() {
		step, err := lspMCPSnapshotStep(c.getActionPin("actions/github-script"), settings.MCPExtensions, workflowData.Checkout.Merge().Workspace().CurrentPath, engine, lspMCPMutationsAllowed(workflowData))
		if err != nil {
			return nil, err
		}
		result.insert(yaml, "lsp-snapshot", step)
	}

	safeOutputConfig, err := c.prepareSafeOutputsConfig(in.markdownPath, workflowData, agentJobNeeds)
	if err != nil {
		return nil, err
	}

	if mcpSetupGeneratorLog.Enabled() {
		mcpSetupGeneratorLog.Printf("Collected %d MCP tools: %v", len(mcpTools), mcpTools)
	}

	// Resolve MCP gateway defaults on a local EngineRun before collecting Docker images
	// without mutating workflowData.Slices.Sandbox.
	pins := c.pinServicesFor(in.engineBinding)
	dockerRun := pins.settings(workflowData).WithGatewaySandbox(resolvedMCPGatewaySandbox(workflowData))

	// Collect all Docker images that will be used and generate download step
	dockerImages := collectRunDockerImages(tools, dockerRun, workflowData, c.settings.GetActionMode(), pins)
	if len(dockerImages) > 0 {
		result.insert(yaml, "download-images", generateDownloadDockerImagesStep(dockerImages, string(workflowData.Sandbox.DockerImagePullPolicy), authoritativeMicroVMProbeImage(dockerRun, pins)))
	}

	// If no MCP tools, skip setup unless the engine still needs MCP gateway/config bootstrap.
	// Codex with AWF firewall enabled requires MCP config generation to set its OpenAI proxy
	// provider, even when the main workflow configures no MCP tools.
	// A cache share still triggers bootstrap, but is never a gateway backend.
	noServers := len(mcpTools) == 0 && !cacheMemoryNeedsMCPBootstrap(workflowData)
	needsSetupWithoutMCPTools := noServers && builtinEngineCapabilities(engine.GetID()).MCPBootstrapWithFirewall && workflowFirewallEnabled(workflowData)
	if codex, ok := engine.(*CodexEngine); ok {
		step, err := codex.renderConfigurationStep(pins.settings(workflowData), mcpTools, noServers && !needsSetupWithoutMCPTools)
		if err != nil {
			return nil, err
		}
		c.emitRuntimeSetupSteps(result, yaml, installation{step}, false)
	}
	if noServers && !needsSetupWithoutMCPTools && !usesWebFetchMCPForEngine(engine, workflowData) {
		mcpSetupGeneratorLog.Print("No MCP tools configured, skipping MCP setup")
		return nil, nil
	}

	hasAgenticWorkflows := slices.Contains(mcpTools, "agentic-workflows")
	if hasAgenticWorkflows {
		result.addGenerated(yaml, agenticWorkflowsInstallSteps(ghAwSetupStepConfig{
			actionMode: c.settings.GetActionMode(),
			cliVersion: resolveAgenticWorkflowsCLIVersion(c.settings.actionTag, getActionTagFromFeatures(workflowData), c.settings.version),
			actionRepo: GitHubActionsOrgRepo + "/setup-cli",
			pinContext: pins.pinContext(workflowData),
			withFields: map[string]actions.Expression{"github-token": actions.Literal(resolveGitHubToken(""))},
			actionPins: pins.actionReferences,
		}))
	}

	inputs, err := generateSafeOutputsSetup(c, in.markdownPath, yaml, safeOutputConfig, workflowData)
	if err != nil {
		return nil, err
	}
	if err := generateMCPScriptsSetup(yaml, workflowData); err != nil {
		return nil, fmt.Errorf("failed to generate mcp-scripts setup YAML: %w", err)
	}
	if err := c.compileState.agentTokenFields.generateMCPGatewaySetupWithPins(result, yaml, tools, mcpTools, engine, workflowData, hasAgenticWorkflows, inputs, pins); err != nil {
		return nil, err
	}
	return inputs, nil
}

func toolsWithEnclaveGitHubIssues(tools map[string]any, workflowData *WorkflowData) map[string]any {
	if !enclaveGitHubDelegationEnabled(workflowData) {
		return tools
	}
	updated := make(map[string]any, typeutil.SafeAllocationCapacity(len(tools), 1))
	maps.Copy(updated, tools)
	if githubToolRaw, hasGitHub := tools["github"]; hasGitHub && githubToolRaw == false {
		return updated
	}
	githubTool, ok := tools["github"].(map[string]any)
	if !ok {
		githubTool = nil
	}
	githubConfig := make(map[string]any, len(githubTool))
	maps.Copy(githubConfig, githubTool)
	if allowed, ok := githubConfig["allowed"].([]any); ok {
		names, _ := toolconfig.GitHubAllowedToolsAndLimits(allowed)
		allowed = slices.Clone(allowed)
		for _, tool := range []string{"list_issues", "issue_read"} {
			if !slices.Contains(names, tool) {
				allowed = append(allowed, tool)
			}
		}
		githubConfig["allowed"] = allowed
	} else if allowed, ok := githubConfig["allowed"].([]string); ok {
		allowed = slices.Clone(allowed)
		for _, tool := range []string{"list_issues", "issue_read"} {
			if !slices.Contains(allowed, tool) {
				allowed = append(allowed, tool)
			}
		}
		githubConfig["allowed"] = allowed
	} else if toolsets, ok := githubConfig["toolsets"].([]any); ok {
		if !slices.Contains(toolsets, "issues") {
			githubConfig["toolsets"] = append(toolsets, "issues")
		}
	} else if toolsets, ok := githubConfig["toolsets"].([]string); ok {
		if !slices.Contains(toolsets, "issues") {
			githubConfig["toolsets"] = append(toolsets, "issues")
		}
	} else if toolsets, ok := githubConfig["toolsets"].(string); ok {
		if !slices.Contains(strings.Split(toolsets, ","), "issues") {
			githubConfig["toolsets"] = toolsets + ",issues"
		}
	} else {
		githubConfig["toolsets"] = []any{"issues"}
	}
	updated["github"] = githubConfig
	return updated
}

type gatewayServers struct {
	names []string
	tools map[string]any
}

// gatewaySetupServers includes CLI-mounted backends. The mount step needs the
// complete server list before the runtime can filter the agent's MCP config.
func gatewaySetupServers(workflowData *WorkflowData) gatewayServers {
	tools := workflowData.EffectiveTools().ToMap()
	var mcpTools []string
	if workflowData.EffectiveTools().LSP.MCPEnabled() {
		mcpTools = append(mcpTools, lspMCPServerName)
	}
	for toolName, toolValue := range tools {
		if toolValue == false || toolName == "cache-memory" || toolName == "work-queue" {
			continue
		}
		if toolName == "github" && isGitHubCLIModeEnabled(workflowData) {
			mcpSetupGeneratorLog.Print("Skipping GitHub MCP server registration: tools.github.mode is gh-proxy")
			continue
		}
		if toolName == "github" || toolName == "agentic-workflows" || isMCPServerConfig(toolValue) {
			mcpTools = append(mcpTools, toolName)
		}
	}
	if isWorkQueueEnabled(workflowData) {
		mcpTools = append(mcpTools, "work-queue")
	}
	if HasSafeOutputsEnabled(workflowData.SafeOutputs) {
		mcpTools = append(mcpTools, "safe-outputs")
	}
	if workflowData.EffectiveTools().Memory.Repo.LedgerEntry() != nil {
		mcpTools = append(mcpTools, "ledger")
	}
	if workflowData.MCPScripts.Enabled() {
		mcpTools = append(mcpTools, "mcp-scripts")
	}
	if enclavesEnabled(workflowData) {
		mcpTools = append(mcpTools, enclaveMCPServerName)
	}
	if enclaveGitHubDelegationEnabled(workflowData) && !slices.Contains(mcpTools, "github") {
		mcpTools = append(mcpTools, "github")
	}
	slices.Sort(mcpTools)
	return gatewayServers{names: mcpTools, tools: tools}
}

func generateSafeOutputsConfigIfEnabled(workflowData *WorkflowData, exclusions []string, agentJobNeeds ...string) (string, error) {
	if !HasSafeOutputsEnabled(workflowData.SafeOutputs) {
		return "", nil
	}
	safeOutputConfig, err := generateSafeOutputsConfig(workflowData, exclusions, agentJobNeeds...)
	if err != nil {
		return "", fmt.Errorf("failed to generate safe outputs config: %w", err)
	}
	return safeOutputConfig, nil
}
