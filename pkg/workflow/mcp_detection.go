package workflow

import "github.com/github/gh-aw/pkg/workflow/model"

func isMCPServerConfig(value any) bool { return model.IsMCPServerConfig(value) }

// HasMCPServers reports whether engines need the MCP config path. This includes
// cache-only bootstrap and GitHub CLI mode, unlike the gateway backend list.
func HasMCPServers(input extensionSettings) bool {
	return hasRunMCPServers(extensionRun(input))
}

func hasRunMCPServers(workflowData *EngineRun) bool {
	if workflowData == nil {
		return false
	}
	if usesWebFetchMCP(workflowData) || workflowData.EffectiveTools().LSP.MCPEnabled() || cacheMemoryNeedsMCPBootstrap(workflowData) ||
		workflowData.SafeOutputsEnabled() || workflowData.MCPScripts().Enabled() {
		return true
	}

	for name, value := range workflowData.EffectiveTools().ToMap() {
		if value != false && (name == "github" || name == "agentic-workflows" || isMCPServerConfig(value)) {
			return true
		}
	}
	return false
}

func cacheMemoryNeedsMCPBootstrap(data *EngineRun) bool {
	return data != nil && data.Memory().Cache != nil && !data.Tools().IsDisabled("cache-memory")
}
