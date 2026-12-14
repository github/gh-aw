package workflow

import (
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/workflow/feature/memory"
)

func workQueueMCPToolNames(data *WorkflowData) []string {
	tools := []string{"work_queue_read"}
	if workQueueSubmitDisabled(data) {
		return append(tools, "work_queue_claim_finish")
	}
	if workQueueRuntimeRole(data) != "observer" {
		tools = append(tools, "work_queue_submit", "work_queue_dispatch_next", "work_queue_claim_finish")
	}
	return tools
}

// ToolInventory pairs normalized lock metadata with the resolved declarations
// needed by mcp inspect, which also needs connection details and imported servers.
type ToolInventory struct {
	Servers            []GHAWManifestMCPServer
	Tools              map[string]any
	ResolvedMCPServers map[string]any
}

func (data *WorkflowData) ManifestInventory() ToolInventory {
	if data == nil {
		return ToolInventory{Servers: []GHAWManifestMCPServer{}}
	}
	setup := data.gatewaySetupServers()
	servers := make(map[string]any, len(data.ResolvedMCPServers))
	copyToolValues(servers, data.ResolvedMCPServers)
	return ToolInventory{
		Servers:            collectMCPServersForManifest(data, setup),
		Tools:              setup.tools,
		ResolvedMCPServers: servers,
	}
}

func collectMCPServersForManifest(data *WorkflowData, setup gatewayServers) []GHAWManifestMCPServer {
	serversByName := make(map[string]GHAWManifestMCPServer)
	add := func(name string, tools []string) {
		name = strings.TrimSpace(name)
		if name == "" {
			return
		}
		serversByName[name] = GHAWManifestMCPServer{
			Name:  name,
			Tools: tools,
		}
	}

	if usesWebFetchMCP(data) {
		add(webFetchMCPServer, []string{"web_fetch"})
	}

	for _, toolName := range setup.names {
		switch toolName {
		case lspMCPServerName:
			if data.Slices.LSP.MCPEnabled() {
				add(toolName, lspMCPTools(data))
			} else if toolConfig, ok := setup.tools[toolName].(map[string]any); ok {
				add(toolName, collectGenericMCPManifestTools(toolConfig))
			}
		case "github":
			tools, source := collectGitHubMCPManifestTools(setup.tools["github"])
			serversByName[toolName] = GHAWManifestMCPServer{Name: toolName, Tools: tools, ToolsSource: source}
		case "agentic-workflows":
			add(constants.AgenticWorkflowsMCPServerID.String(), []string{"*"})
		case "safe-outputs":
			add(constants.SafeOutputsMCPServerID.String(), collectSafeOutputsManifestTools(data))
		case "ledger":
			add("ledger", []string{"ledger_append", "ledger_get", "ledger_query", "ledger_status"})
		case "work-queue":
			add(toolName, workQueueMCPToolNames(data))
		case "mcp-scripts":
			add(constants.MCPScriptsMCPServerID.String(), sliceutil.SortedKeys(data.Slices.MCPScripts.Tools))
		case enclaveMCPServerName:
			add(enclaveMCPServerName, []string{"*"})
		case "dispatch_workflow", "dispatch_repository", "call_workflow":
			// These descriptors configure dynamic safe-output tools. The actual
			// exposed tools are the normalized target names collected below.
			continue
		default:
			if toolConfig, ok := setup.tools[toolName].(map[string]any); ok {
				add(toolName, collectGenericMCPManifestTools(toolConfig))
			}
		}
	}

	names := sliceutil.SortedKeys(serversByName)
	servers := make([]GHAWManifestMCPServer, 0, len(names))
	for _, name := range names {
		server := serversByName[name]
		server.Tools = normalizeManifestToolNames(server.Tools)
		if len(server.Tools) == 0 {
			server.ToolsSource = ""
		}
		servers = append(servers, server)
	}
	return servers
}

func collectGitHubMCPManifestTools(toolValue any) ([]string, string) {
	githubConfig := parseGitHubTool(toolValue)
	if githubConfig != nil && len(githubConfig.Allowed) > 0 {
		return githubConfig.Allowed.ToStringSlice(), "allowed"
	}

	githubTool, ok := toolValue.(map[string]any)
	if !ok {
		githubTool = nil
	}
	defaultTools := constants.DefaultGitHubToolsLocal
	if getGitHubType(githubTool) == GitHubMCPModeRemote {
		defaultTools = constants.DefaultGitHubToolsRemote
	}
	enabledToolsets := ParseGitHubToolsets(getGitHubToolsets(githubTool))
	enabled := make(map[string]struct{}, len(enabledToolsets))
	for _, toolset := range enabledToolsets {
		enabled[toolset] = struct{}{}
	}
	toolToToolset, err := getGitHubToolToToolsetMap()
	if err != nil {
		return nil, ""
	}

	tools := make([]string, 0, len(defaultTools))
	for _, tool := range defaultTools {
		if toolset, ok := toolToToolset[tool]; ok {
			if _, enabled := enabled[toolset]; enabled {
				tools = append(tools, tool)
			}
		}
	}
	return tools, "toolsets-snapshot"
}

func collectGenericMCPManifestTools(toolConfig map[string]any) []string {
	allowed, ok := toolConfig["allowed"]
	if !ok {
		return []string{"*"}
	}
	return stringsFromAnySlice(allowed)
}

func collectLedgerSafeOutputToolNames(ledgerConfig *LedgerToolConfig) []string {
	tools := computeEnabledToolNames(&WorkflowData{Slices: FeatureSlices{Memory: memory.Config{Ledger: ledgerConfig}}})
	if ledgerConfig.Enabled() {
		for _, ledger := range ledgerConfig.Ledgers {
			switch ledger.Type {
			case "map":
				tools["ledger_map_put"] = struct{}{}
				tools["ledger_map_delete"] = struct{}{}
			case "notes":
				tools["ledger_note_add"] = struct{}{}
				tools["ledger_note_vote"] = struct{}{}
			}
		}
	}
	return sliceutil.SortedKeys(tools)
}

func collectSafeOutputsManifestTools(data *WorkflowData) []string {
	if data.Slices.WorkflowPolicy.UseSamples {
		return []string{"noop"}
	}

	tools := collectLedgerSafeOutputToolNames(data.Slices.Memory.Ledger)
	safeOutputs := data.SafeOutputs
	if safeOutputs == nil {
		return tools
	}

	for fieldName, toolName := range safeOutputFieldMapping {
		if hasSafeOutputFieldSet(safeOutputs, fieldName) {
			tools = append(tools, toolName)
		}
	}
	tools = append(tools, normalizedMapKeys(safeOutputs.Jobs)...)
	tools = append(tools, normalizedMapKeys(safeOutputs.Scripts)...)
	tools = append(tools, normalizedMapKeys(safeOutputs.Actions)...)

	if safeOutputs.DispatchWorkflow != nil {
		tools = append(tools, normalizedStrings(safeOutputs.DispatchWorkflow.Workflows)...)
	}
	if safeOutputs.DispatchRepository != nil {
		tools = append(tools, normalizedMapKeys(safeOutputs.DispatchRepository.Tools)...)
	}
	if safeOutputs.CallWorkflow != nil {
		tools = append(tools, normalizedStrings(safeOutputs.CallWorkflow.Workflows)...)
	}

	return tools
}

func anySliceToStrings(values []any) []string {
	result := make([]string, 0, len(values))
	for _, value := range values {
		if str, ok := value.(string); ok {
			result = append(result, str)
		}
	}
	return result
}

func stringsFromAnySlice(value any) []string {
	switch items := value.(type) {
	case []any:
		return anySliceToStrings(items)
	case []string:
		return append([]string(nil), items...)
	case string:
		if items != "" {
			return []string{items}
		}
		return []string{"*"}
	default:
		return []string{"*"}
	}
}

func normalizedMapKeys[V any](value map[string]V) []string {
	keys := make([]string, 0, len(value))
	for key := range value {
		keys = append(keys, stringutil.NormalizeSafeOutputIdentifier(key))
	}
	return keys
}

func normalizedStrings(values []string) []string {
	result := make([]string, 0, len(values))
	for _, value := range values {
		result = append(result, stringutil.NormalizeSafeOutputIdentifier(value))
	}
	return result
}

func normalizeManifestToolNames(tools []string) []string {
	seen := make(map[string]struct{}, len(tools))
	normalized := make([]string, 0, len(tools))
	for _, tool := range tools {
		tool = strings.TrimSpace(tool)
		if tool == "" {
			continue
		}
		if _, ok := seen[tool]; ok {
			continue
		}
		seen[tool] = struct{}{}
		normalized = append(normalized, tool)
	}
	slices.Sort(normalized)
	if len(normalized) == 0 {
		return nil
	}
	return normalized
}
