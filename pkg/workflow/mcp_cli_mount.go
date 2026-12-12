package workflow

import (
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/typeutil"
	workqueueslice "github.com/github/gh-aw/pkg/workflow/feature/workqueue"
)

var mcpCLIMountLog = logger.New("workflow:mcp_cli_mount")

var promptRepoIdentifierPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)

const (
	// Keep these aligned with gh-aw-firewall's finite disclosure charge constants.
	enclaveResultStatusBitCost = 1
	enclaveTimingBucketBits    = 4
	enclaveConfidentialRunBits = 8
)

// mcp_cli_mount.go generates a workflow step that mounts MCP servers as local CLI tools
// and produces the prompt section that informs the agent about these tools.
//
// After the MCP gateway is started, this step runs mount_mcp_as_cli.cjs via
// actions/github-script which:
//   - Reads the CLI manifest saved by start_mcp_gateway.cjs
//   - Queries each server for its tools/list via JSON-RPC
//   - Writes a standalone CLI wrapper script for each server to ${RUNNER_TEMP}/gh-aw/mcp-cli/bin/
//   - Locks the bin directory (chmod 555) so the agent cannot modify the scripts
//   - Adds the directory to PATH via core.addPath()

// internalMCPServerNames excludes specially handled servers from custom-server
// collection. Engine capabilities select GitHub CLI mounting separately.
var internalMCPServerNames = map[string]bool{
	constants.GitHubMCPServerID.String(): true,
}

// appendCustomMCPServerIfEligible returns a new slice with toolName appended if
// toolValue is a map-shaped MCP server configuration, the tool is not in
// internalMCPServerNames, and the tool is not already present in servers.
// Returns the original slice otherwise (no mutation).
// It is the shared implementation used by both the cli-proxy collection loop and
// the automatic augmentation sweep, ensuring a single source of truth for "is this
// tool a custom MCP server?" logic.
func appendCustomMCPServerIfEligible(servers []string, toolName string, toolValue any) []string {
	if internalMCPServerNames[toolName] {
		return servers
	}
	mcpConfig, ok := toolValue.(map[string]any)
	if !ok {
		return servers
	}
	if hasMcp, _ := hasMCPConfig(mcpConfig); hasMcp && !slices.Contains(servers, toolName) {
		servers = append(servers, toolName)
	}
	return servers
}

// getMCPCLIServerNames returns the sorted list of MCP server names that will be
// mounted as CLI tools.
//
// Infrastructure servers (safeoutputs, mcpscripts) are always CLI-mounted when
// configured, regardless of whether cli-proxy is enabled. This ensures that
// workflows using engine.command can call safeoutputs/mcpscripts as shell
// commands inside the AWF chroot without needing cli-proxy: true.
//
// User-facing MCP servers (playwright, custom, etc.) are only mounted as CLIs
// when tools.cli-proxy is true.
//
// Returns nil when no servers are eligible for mounting.
// Engine capabilities control GitHub CLI proxying and automatic mount augmentation.
func getMCPCLIServerNames(data *WorkflowData) []string { //nolint:largefunc // Existing CLI proxy selection handles all supported tool sources.
	if data == nil {
		return nil
	}

	var servers []string
	var capabilities EngineCapabilities
	if data.engineDefinition != nil && data.engineDefinition.Behaviors != nil {
		capabilities = data.engineDefinition.Behaviors.Capabilities.ToRuntimeCapabilities()
	} else if engineID := ResolveEngineID(data); engineID != "" {
		engine, err := GetGlobalEngineRegistry().GetEngine(engineID)
		if err != nil {
			mcpCLIMountLog.Printf("Cannot resolve CLI mount capabilities for engine %q: %v", engineID, err)
		} else {
			capabilities = engine.GetCapabilities()
		}
	}

	// User-facing MCP servers require cli-proxy: true.
	if data.ParsedTools != nil && data.ParsedTools.CLIProxy {
		mcpCLIMountLog.Print("cli-proxy enabled, collecting user-facing CLI server names")

		// Collect user-facing standard MCP tools from the raw Tools map
		for toolName, toolValue := range data.Tools {
			if toolValue == false {
				continue
			}
			// Only include tools that have MCP servers (skip bash, web-fetch, web-search, edit, cache-memory, etc.)
			// GitHub is collected separately according to engine capabilities and transport.
			switch toolName {
			case "playwright":
				// In CLI mode, playwright is installed as @playwright/cli via npm and is NOT
				// an MCP server, so it must not appear in the CLI-mounted servers list.
				if !isPlaywrightCLIMode(data.Tools) {
					servers = append(servers, toolName)
				}
			case "qmd":
				servers = append(servers, toolName)
			case "work-queue":
				// Handled via Slices.WorkQueue below so dry-run suppression applies consistently.
			case "agentic-workflows":
				// The gateway and manifest use "agenticworkflows" (no hyphen) as the server ID.
				// Using the gateway ID here ensures GH_AW_MCP_CLI_SERVERS matches the manifest entries.
				servers = append(servers, constants.AgenticWorkflowsMCPServerID.String())
			default:
				// Include custom MCP servers (not in the internal list)
				servers = appendCustomMCPServerIfEligible(servers, toolName, toolValue)
			}
		}

		// Also check ParsedTools.Custom for custom MCP servers
		for name := range data.ParsedTools.Custom {
			if !internalMCPServerNames[name] && !slices.Contains(servers, name) {
				servers = append(servers, name)
			}
		}
		if len(data.lspMCPExtensions) > 0 && !slices.Contains(servers, lspMCPServerName) {
			servers = append(servers, lspMCPServerName)
		}
		if isWorkQueueEnabled(data) && !slices.Contains(servers, workqueueslice.ToolName) {
			servers = append(servers, workqueueslice.ToolName)
		}
	}

	if data.ParsedTools != nil && data.ParsedTools.CLIProxy &&
		capabilities.GitHubCLIProxy &&
		data.Tools["github"] != false && hasGitHubTool(data.ParsedTools) && !isGitHubCLIModeEnabled(data) {
		servers = append(servers, constants.GitHubMCPServerID.String())
	}

	// Infrastructure servers (safeoutputs, mcpscripts) are always CLI-mounted when
	// configured. This allows workflows with engine.command to call safeoutputs or
	// mcpscripts as shell commands inside the AWF/Copilot chroot without requiring
	// cli-proxy: true. The PATH setup in GetMCPCLIPathSetup ensures the bin directory
	// is reachable inside the sandbox.
	if HasSafeOutputsEnabled(data.SafeOutputs) && !slices.Contains(servers, constants.SafeOutputsMCPServerID.String()) {
		servers = append(servers, constants.SafeOutputsMCPServerID.String())
	}
	if IsMCPScriptsEnabled(data.MCPScripts) && !slices.Contains(servers, constants.MCPScriptsMCPServerID.String()) {
		servers = append(servers, constants.MCPScriptsMCPServerID.String())
	}
	if enclavesEnabled(data) && !slices.Contains(servers, enclaveMCPServerName) {
		servers = append(servers, enclaveMCPServerName)
	}

	// When a CLI mount is active and the engine opts into automatic augmentation,
	// the mount script discovers all MCP servers from the gateway manifest (including
	// GitHub and custom servers such as azure-devops) and exposes wrappers on
	// PATH. Reflect that runtime reality in the generated CLI server list so
	// agents can call these wrappers deterministically instead of guessing
	// command names.
	//
	// Use cli-proxy as part of the activation condition because the initial
	// collection deliberately excludes GitHub: a workflow with cli-proxy: true
	// and only a GitHub MCP tool would have len(servers)==0 at this point,
	// causing the block to be skipped and `github` to never be advertised.
	isCLIMountActive := len(servers) > 0 || (data.ParsedTools != nil && data.ParsedTools.CLIProxy)
	if isCLIMountActive && capabilities.AutoMCPCLI {
		if hasGitHubTool(data.ParsedTools) && !isGitHubCLIModeEnabled(data) && !slices.Contains(servers, constants.GitHubMCPServerID.String()) {
			servers = append(servers, constants.GitHubMCPServerID.String())
		}
		if isWorkQueueEnabled(data) && !slices.Contains(servers, "work-queue") {
			servers = append(servers, "work-queue")
		}

		for toolName, toolValue := range data.Tools {
			servers = appendCustomMCPServerIfEligible(servers, toolName, toolValue)
		}
	}

	if len(servers) == 0 {
		mcpCLIMountLog.Print("No MCP CLI servers configured")
		return nil
	}

	slices.Sort(servers)
	mcpCLIMountLog.Printf("MCP CLI servers selected: %v", servers)
	return servers
}

func buildCLIWorkflowDataForMounts(workflowData *WorkflowData, tools map[string]any, safeOutputs *SafeOutputsConfig, mcpScripts *MCPScriptsConfig) *WorkflowData {
	synthetic := workflowData == nil
	if synthetic {
		workflowData = &WorkflowData{}
	}

	copied := *workflowData
	if copied.Tools == nil {
		copied.Tools = tools
	}
	if copied.SafeOutputs == nil {
		copied.SafeOutputs = safeOutputs
	}
	if copied.MCPScripts == nil {
		copied.MCPScripts = mcpScripts
	}
	if copied.ParsedTools == nil && copied.Tools != nil {
		copied.ParsedTools = NewTools(copied.Tools)
	}
	if synthetic && copied.Tools != nil {
		if cfg, err := workqueueslice.DecodeFromTools(copied.Tools); err == nil {
			copied.Slices.WorkQueue = workqueueslice.FromConfig(cfg, workqueueslice.ParseFacts{})
		}
	}

	return &copied
}

// hasBashRestrictedAllowlist reports true when tools contains an explicit, finite bash
// command allowlist (not a wildcard). Used to decide whether implicit commands must be
// injected for auto-allowed tools such as playwright-cli.
func hasBashRestrictedAllowlist(tools map[string]any) bool {
	if tools == nil {
		return false
	}
	bashConfig, hasBash := tools["bash"]
	if !hasBash {
		return false
	}
	bashCommands, ok := bashConfig.([]any)
	if !ok || len(bashCommands) == 0 {
		return false
	}
	for _, cmd := range bashCommands {
		if cmdStr, ok := cmd.(string); ok && (cmdStr == "*" || cmdStr == ":*") {
			return false
		}
	}
	return true
}

func getMountedCLIServerNamesIfBashRestricted(workflowData *WorkflowData, tools map[string]any, safeOutputs *SafeOutputsConfig, mcpScripts *MCPScriptsConfig) []string {
	if !hasBashRestrictedAllowlist(tools) {
		return nil
	}
	return getMCPCLIServerNames(buildCLIWorkflowDataForMounts(workflowData, tools, safeOutputs, mcpScripts))
}

func withMountedCLIShellCommandsInRestrictedBash(workflowData *WorkflowData) map[string]any { //nolint:largefunc // Existing shell wrapper logic preserves command rewriting order.
	if workflowData == nil {
		return nil
	}
	if workflowData.Tools == nil {
		return workflowData.Tools
	}

	hasRestrictedBash := hasBashRestrictedAllowlist(workflowData.Tools)
	servers := getMountedCLIServerNamesIfBashRestricted(workflowData, workflowData.Tools, workflowData.SafeOutputs, workflowData.MCPScripts)
	needsPlaywrightCLI := isPlaywrightCLIMode(workflowData.Tools) && hasRestrictedBash
	needsGitHubCLI := isGitHubCLIModeEnabled(workflowData) && hasRestrictedBash

	if len(servers) == 0 && !needsPlaywrightCLI && !needsGitHubCLI {
		return workflowData.Tools
	}

	bashCommands, ok := workflowData.Tools["bash"].([]any)
	if !ok || len(bashCommands) == 0 {
		return workflowData.Tools
	}

	copiedTools := make(map[string]any, len(workflowData.Tools))
	// A shallow copy is sufficient because we only replace the top-level "bash"
	// value with a newly allocated slice and do not mutate nested map/slice values.
	maps.Copy(copiedTools, workflowData.Tools)

	augmentedBash := append([]any(nil), bashCommands...)
	for _, server := range servers {
		command := server + ":*"
		exists := false
		for _, allowed := range augmentedBash {
			if allowedStr, ok := allowed.(string); ok && allowedStr == command {
				exists = true
				break
			}
		}
		if !exists {
			augmentedBash = append(augmentedBash, command)
		}
	}

	// When playwright is configured in CLI mode, playwright-cli must be executable.
	// Automatically add it to the restricted bash allowlist so the agent can invoke it.
	// This injection only applies when bash is restricted (explicit allowlist); when bash
	// is unrestricted (nil or wildcard), playwright-cli is already accessible without
	// explicit allowlisting.
	if needsPlaywrightCLI {
		const playwrightCLICommand = "playwright-cli:*"
		if !slices.ContainsFunc(augmentedBash, func(v any) bool {
			s, ok := v.(string)
			return ok && s == playwrightCLICommand
		}) {
			augmentedBash = append(augmentedBash, playwrightCLICommand)
		}
	}

	// When GitHub CLI mode is enabled (tools.github.mode: gh-proxy), GitHub access
	// happens through the pre-authenticated gh binary. Ensure restricted bash
	// allowlists can invoke it.
	if needsGitHubCLI {
		const ghCLICommand = "gh:*"
		if !slices.ContainsFunc(augmentedBash, func(v any) bool {
			s, ok := v.(string)
			return ok && s == ghCLICommand
		}) {
			augmentedBash = append(augmentedBash, ghCLICommand)
		}
	}

	copiedTools["bash"] = augmentedBash
	return copiedTools
}

// getMCPCLIExcludeFromAgentConfig returns the sorted list of MCP server names that
// should be excluded from the agent's MCP config (because they are CLI-only).
//
// Only explicit tools.cli-proxy excludes CLI-mounted servers. Infrastructure
// wrappers do not otherwise prevent native MCP access.
func getMCPCLIExcludeFromAgentConfig(data *WorkflowData) []string {
	if data == nil || data.ParsedTools == nil || !data.ParsedTools.CLIProxy {
		return nil
	}
	return getMCPCLIServerNames(data)
}

// generateMCPCLIMountStep generates the "Mount MCP servers as CLIs" workflow step.
// This step runs after the MCP gateway is started and creates executable CLI wrapper
// scripts for each MCP server in a read-only directory on $PATH.
func (c *Compiler) generateMCPCLIMountStep(yaml *strings.Builder, data *WorkflowData) {
	servers := getMCPCLIServerNames(data)
	if len(servers) == 0 {
		return
	}
	mcpCLIMountLog.Printf("Generating MCP CLI mount step for %d servers: %v", len(servers), servers)

	yaml.WriteString("      - name: Mount MCP servers as CLIs\n")
	yaml.WriteString("        id: mount-mcp-clis\n")
	yaml.WriteString("        continue-on-error: true\n")
	yaml.WriteString("        env:\n")
	mountServersJSON, _ := json.Marshal(servers) //nolint:jsonmarshalignoredeerror // Marshaling a string slice cannot fail.
	fmt.Fprintf(yaml, "          GH_AW_MCP_CLI_MOUNT_SERVERS: %s\n", quoteYAMLEnvValue(string(mountServersJSON)))
	if !enclavesEnabled(data) {
		yaml.WriteString("          MCP_GATEWAY_AGENT_ID: ${{ steps.start-mcp-gateway.outputs.gateway-agent-id }}\n")
	}
	yaml.WriteString("          MCP_GATEWAY_DOMAIN: ${{ steps.start-mcp-gateway.outputs.gateway-domain }}\n")
	yaml.WriteString("          MCP_GATEWAY_PORT: ${{ steps.start-mcp-gateway.outputs.gateway-port }}\n")
	yaml.WriteString("        uses: " + getActionPin("actions/github-script") + "\n")
	yaml.WriteString("        with:\n")
	yaml.WriteString("          script: |\n")
	yaml.WriteString("            const { setupGlobals } = require('" + SetupActionDestination + "/setup_globals.cjs');\n")
	yaml.WriteString("            setupGlobals(core, github, context, exec, io);\n")
	yaml.WriteString("            const { main } = require('" + SetupActionDestination + "/mount_mcp_as_cli.cjs');\n")
	yaml.WriteString("            await main();\n")
}

// GetMCPCLIPathSetup returns a shell command that adds the MCP CLI bin directory
// to PATH inside the AWF container. This ensures CLI-mounted MCP servers are
// accessible as shell commands even though sudo's secure_path may strip the
// core.addPath() additions from $GITHUB_PATH.
//
// Returns an empty string if no MCP CLIs are configured, so callers can safely
// chain it with && without introducing empty commands.
func GetMCPCLIPathSetup(data *WorkflowData) string {
	if getMCPCLIServerNames(data) == nil {
		return ""
	}
	return `export PATH="${RUNNER_TEMP}/gh-aw/mcp-cli/bin:$PATH"`
}

// buildMCPCLIPromptSection returns a PromptSection describing the CLI tools available
// to the agent, or nil if there are no servers to mount.
// The prompt is loaded from actions/setup/md/mcp_cli_tools_prompt.md at runtime,
// with the __GH_AW_MCP_CLI_SERVERS_LIST__ placeholder substituted by the substitution step.
//
// The server list is computed at compile time from the workflow configuration.
// Each entry uses the `--help` convention so agents can discover tool signatures at runtime.
//
// The section is omitted when shell execution is fully disabled (tools.bash: false or
// tools.bash: []): the agent has no way to invoke the CLI wrappers, so advertising them
// would steer the model towards an unusable tool path (for example telling it to call the
// safeoutputs CLI from bash when only the safeoutputs MCP tools are reachable).
func buildMCPCLIPromptSection(data *WorkflowData) *PromptSection {
	if data != nil && data.BashDisabled {
		mcpCLIMountLog.Print("Skipping MCP CLI tools prompt section: bash is fully disabled")
		return nil
	}

	servers := getMCPCLIServerNames(data)
	if len(servers) == 0 {
		return nil
	}

	// Build a static list of CLI server entries from the compile-time known server names.
	// Using step outputs (e.g. steps.mount-mcp-clis.outputs.mcp-cli-servers-list) here
	// would reference a step from the agent job in the activation job's env block, which
	// is out of scope and triggers actionlint errors.
	budgetLines := staticEnclaveInformationBudgetPromptLines(data)
	lines := make([]string, 0, typeutil.SafeAllocationCapacity(len(servers), len(budgetLines)))
	for _, server := range servers {
		lines = append(lines, fmt.Sprintf("- `%s` — run `%s --help` to see available tools", server, server))
	}
	if len(budgetLines) > 0 {
		lines = append(lines, budgetLines...)
	}

	promptFile := mcpCLIToolsPromptFile
	envVars := map[string]string{
		"GH_AW_MCP_CLI_SERVERS_LIST": strings.Join(lines, "\n"),
	}
	if slices.Contains(servers, constants.SafeOutputsMCPServerID.String()) {
		promptFile = mcpCLIToolsWithSafeOutputsPromptFile
	}

	return &PromptSection{
		Content: promptFile,
		IsFile:  true,
		EnvVars: envVars,
	}
}

func sanitizePromptRepoIdentifier(repo string) string {
	repo = strings.TrimSpace(repo)
	if repo == "" {
		return "[invalid-repo]"
	}
	if !promptRepoIdentifierPattern.MatchString(repo) {
		return "[invalid-repo]"
	}
	return repo
}

func staticEnclaveInformationBudgetPromptLines(data *WorkflowData) []string {
	if !enclavesEnabled(data) {
		return nil
	}
	var repoLines []string
	for _, enclave := range data.Slices.Enclaves.Entries {
		if enclave == nil || enclave.Agent == nil {
			continue
		}
		for _, repo := range enclave.Repos {
			if repo == nil {
				continue
			}
			switch repo.Sensitivity {
			case "public":
				safeRepo := sanitizePromptRepoIdentifier(repo.Repo)
				repoLines = append(repoLines, fmt.Sprintf("- `%s` (`public`) still requires a finite response schema; do not apply the confidential repository's 8-bit budget to this scope.", safeRepo))
			case "trusted":
				repoLines = append(repoLines, "- A trusted repository is unmetered and permits free-form strings inside a strict structured schema. Use only for content approved for unrestricted disclosure; never change sensitivity to bypass a confidential budget.")
			case "confidential":
				payloadBits := enclaveConfidentialRunBits - enclaveResultStatusBitCost - enclaveTimingBucketBits
				maxCardinality := 1 << payloadBits
				repoLines = append(repoLines, fmt.Sprintf("- A confidential repository has an %d-bit per-run budget, so response schema cardinality must be at most %d.", enclaveConfidentialRunBits, maxCardinality))
			case "internal":
				repoLines = append(repoLines, "- An internal repository has a finite per-run budget; keep response schema cardinality within the budget reported by `awf-enclave --help`.")
			case "sealed":
				repoLines = append(repoLines, "- A sealed repository has a 0-bit per-run budget and never launches an enclave; do not invoke `awf-enclave enclave_run_agent` for it.")
			}
		}
	}
	if len(repoLines) == 0 {
		return nil
	}
	lines := []string{
		"",
		"For `awf-enclave enclave_run_agent`, non-trusted response schemas are constrained by finite-disclosure information budgets, not just `max-output-bytes`.",
		// Keep these constants aligned with gh-aw-firewall's finite disclosure charge:
		// RESULT_STATUS_BIT_COST=1, TIMING_BUCKET_BITS=4, and
		// ENCLAVE_SENSITIVITY_RUN_BITS.confidential=8.
		"The finite-disclosure charge is 1 status bit + ceil(log2(response schema cardinality)) + 4 timing bits.",
	}
	lines = append(lines, repoLines...)
	lines = append(lines,
		"Use small enums and booleans for finite schemas; bound integers with `minimum`/`maximum`, strings with finite `enum` values, and arrays with `maxItems` and finite item schemas. For objects, use `additionalProperties: false`; the combined field cardinalities must fit the budget.",
		"For non-trusted scopes, do not return repository text through unrestricted strings or retry with a wider schema after `bit-budget-exhausted`. A response can be under `max-output-bytes` and still exceed its information budget.",
		"Respect the configured enclave timeout, task-byte limit, model request/token limits, invocation limit, and output-byte limit; the schema budget is an additional bound, not a replacement.",
	)
	return lines
}
