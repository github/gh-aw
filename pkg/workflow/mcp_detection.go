package workflow

func isMCPServerConfig(value any) bool {
	config, ok := value.(map[string]any)
	if !ok {
		return false
	}
	mcp, _ := hasMCPConfig(config)
	return mcp
}

// HasMCPServers reports whether engines need the MCP config path. This includes
// cache-only bootstrap and GitHub CLI mode, unlike the gateway backend list.
func HasMCPServers(workflowData *WorkflowData) bool {
	if workflowData == nil {
		return false
	}
	if usesWebFetchMCP(workflowData) || workflowData.Slices.LSP.MCPEnabled() || cacheMemoryNeedsMCPBootstrap(workflowData) ||
		HasSafeOutputsEnabled(workflowData.SafeOutputs) || workflowData.Slices.MCPScripts.Enabled() {
		return true
	}

	for name, value := range workflowData.effectiveTools().ToMap() {
		if value != false && (name == "github" || name == "agentic-workflows" || isMCPServerConfig(value)) {
			return true
		}
	}
	return false
}

func cacheMemoryNeedsMCPBootstrap(data *WorkflowData) bool {
	return data.Slices.Memory.Cache != nil && !data.Tools.isDisabled("cache-memory")
}
