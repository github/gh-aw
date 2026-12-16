package workflow

import "github.com/github/gh-aw/pkg/workflow/model"

func isMCPServerConfig(value any) bool { return model.IsMCPServerConfig(value) }

// HasMCPServers reports whether engines need the MCP config path. This includes
// cache-only bootstrap and GitHub CLI mode, unlike the gateway backend list.
func HasMCPServers(input engineInput) bool {
	workflowData := engineSettings(input)
	if workflowData == nil {
		return false
	}
	if usesWebFetchMCP(workflowData) || workflowData.effectiveTools().LSP.MCPEnabled() || cacheMemoryNeedsMCPBootstrap(workflowData) ||
		workflowData.safeOutputsEnabled || workflowData.Slices.MCPScripts.Enabled() {
		return true
	}

	for name, value := range workflowData.effectiveTools().ToMap() {
		if value != false && (name == "github" || name == "agentic-workflows" || isMCPServerConfig(value)) {
			return true
		}
	}
	return false
}

func cacheMemoryNeedsMCPBootstrap(input engineInput) bool {
	data := engineSettings(input)
	return data != nil && data.Slices.Memory.Cache != nil && !data.Tools.IsDisabled("cache-memory")
}
