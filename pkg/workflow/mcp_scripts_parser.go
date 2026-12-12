package workflow

import "github.com/github/gh-aw/pkg/workflow/feature/mcpscripts"

// MCPScriptsConfig holds the configuration for mcp-scripts custom tools.
type MCPScriptsConfig = mcpscripts.Config

// MCPScriptToolConfig holds the configuration for a single mcp-script tool.
type MCPScriptToolConfig = mcpscripts.ToolConfig

// MCPParamType represents a JSON schema type for an MCP script input parameter.
type MCPParamType = mcpscripts.ParamType

const (
	MCPParamTypeString  = mcpscripts.ParamTypeString
	MCPParamTypeNumber  = mcpscripts.ParamTypeNumber
	MCPParamTypeBoolean = mcpscripts.ParamTypeBoolean
	MCPParamTypeArray   = mcpscripts.ParamTypeArray
	MCPParamTypeObject  = mcpscripts.ParamTypeObject
)

// MCPScriptParam holds the configuration for a tool input parameter.
type MCPScriptParam = mcpscripts.Param

// MCPScriptParamItems constrains array elements to a JSON schema type.
type MCPScriptParamItems = mcpscripts.ParamItems

// MCPScriptsMode constants define the available transport modes.
const (
	MCPScriptsModeHTTP = mcpscripts.ModeHTTP
)

// MCPScriptsDirectory is the directory where mcp-scripts files are generated.
const MCPScriptsDirectory = GhAwMCPScriptsDir

// HasMCPScripts checks if mcp-scripts are configured.
func HasMCPScripts(mcpScripts *MCPScriptsConfig) bool {
	return mcpScripts != nil && mcpScripts.Enabled()
}

// IsMCPScriptsEnabled checks if mcp-scripts are configured.
// MCP Scripts are enabled by default when configured in the workflow.
func IsMCPScriptsEnabled(mcpScripts *MCPScriptsConfig) bool {
	return HasMCPScripts(mcpScripts)
}
