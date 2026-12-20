package toolconfig

import (
	"strconv"

	"github.com/github/gh-aw/pkg/setutil"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/feature/memory"
	"github.com/github/gh-aw/pkg/workflow/mcpconfig"
	"github.com/github/gh-aw/pkg/workflow/model"
)

// knownTools is the set of built-in tool names that Decode handles explicitly.
// It is a package-level variable to avoid re-allocating this map on every call.
var knownTools = map[string]struct{}{
	"github":            {},
	"bash":              {},
	"web-fetch":         {},
	"web-search":        {},
	"edit":              {},
	"playwright":        {},
	"agentic-workflows": {},
	"cache-memory":      {},
	"drive-memory":      {},
	"comment-memory":    {},
	"repo-memory":       {},
	"ledger":            {},
	"work-queue":        {},
	"safety-prompt":     {},
	"timeout":           {},
	"startup-timeout":   {},
	"cli-proxy":         {},
}

// Decode reads declarations without applying compiler defaults or engine adjustments.
func Decode(toolsMap map[string]any) *model.Tools { //nolint:largefunc // Existing tool parsing remains centralized.
	toolsParserLog.Printf("Creating tools configuration from map with %d entries", len(toolsMap))
	tools := &model.Tools{
		Custom:   make(map[string]model.MCPServerConfig),
		Disabled: Disabled(toolsMap),
	}

	// Extract and parse known tools
	if val, exists := toolsMap["github"]; exists && !tools.IsDisabled("github") {
		tools.GitHub = GitHub(val)
	}
	if val, exists := toolsMap["bash"]; exists {
		tools.Bash = Bash(val)
		// Check if parsing returned nil - this indicates invalid configuration
		if tools.Bash == nil {
			tools.InvalidBash = true
			toolsParserLog.Print("Warning: bash tool configuration is invalid (nil/anonymous syntax not supported)")
		}
	}
	if _, exists := toolsMap["web-fetch"]; exists && !tools.IsDisabled("web-fetch") {
		tools.WebFetch = &model.WebFetchToolConfig{}
	}
	if _, exists := toolsMap["web-search"]; exists && !tools.IsDisabled("web-search") {
		tools.WebSearch = &model.WebSearchToolConfig{}
	}
	if val, exists := toolsMap["edit"]; exists {
		tools.Edit = parseEditTool(val)
	}
	if val, exists := toolsMap["playwright"]; exists && !tools.IsDisabled("playwright") {
		tools.Playwright = Playwright(val)
	}
	if val, exists := toolsMap["agentic-workflows"]; exists {
		tools.AgenticWorkflows = model.ParseAgenticWorkflowsTool(val)
	}
	if val, exists := toolsMap["cache-memory"]; exists {
		tools.CacheMemory = &model.CacheMemoryToolConfig{Raw: val}
	}
	if val, exists := toolsMap["drive-memory"]; exists {
		tools.DriveMemory = &model.DriveMemoryToolConfig{Raw: val}
	}
	if val, exists := toolsMap["comment-memory"]; exists {
		tools.CommentMemory = &model.CommentMemoryToolConfig{Raw: val}
	}
	if val, exists := toolsMap["repo-memory"]; exists {
		tools.RepoMemory = &model.RepoMemoryToolConfig{Raw: val}
	}
	if val, exists := toolsMap["ledger"]; exists {
		ledger, err := memory.DecodeLedger(val)
		if err != nil {
			tools.LedgerParseErr = err
		} else {
			tools.Ledger = ledger
		}
	}
	if val, exists := toolsMap["timeout"]; exists {
		tools.Timeout = parseTemplatableInt32Tool(val)
	}
	if val, exists := toolsMap["startup-timeout"]; exists {
		tools.StartupTimeout = parseTemplatableInt32Tool(val)
	}

	// Extract custom MCP tools (anything not in the known list)
	for name, config := range toolsMap {
		if name == "cli-proxy" {
			if enabled, ok := config.(bool); ok {
				tools.CLIProxy = enabled
				continue
			}
		}
		server, object := config.(map[string]any)
		if !object {
			if name == "cli-proxy" {
				toolsParserLog.Printf("Warning: cli-proxy must be a boolean (true/false), ignoring value: %v", config)
			}
			continue
		}
		if !setutil.Contains(knownTools, name) {
			tools.Custom[name] = mcpconfig.ReadDeclaration(server)
			continue
		}
		switch name {
		case "cli-proxy", "edit", "web-fetch", "web-search", "playwright", "agentic-workflows", "safety-prompt":
			if mcp, _ := model.HasMCPConfig(server); mcp {
				AddShadowedMCPServer(tools, name, server)
			} else if name == "cli-proxy" {
				toolsParserLog.Printf("Warning: cli-proxy must be a boolean (true/false), ignoring value: %v", config)
			}
		}
	}

	toolsParserLog.Printf("Parsed tools: github=%v, bash=%v, playwright=%v, custom=%d", tools.GitHub != nil, tools.Bash != nil, tools.Playwright != nil, len(tools.Custom))
	return tools
}

// AddShadowedMCPServer retains a custom declaration that shares a built-in or feature name.
func AddShadowedMCPServer(t *model.ToolsConfig, name string, server map[string]any) {
	if t.ShadowedMCPServers == nil {
		t.ShadowedMCPServers = make(map[string]model.MCPServerConfig)
	}
	t.ShadowedMCPServers[name] = mcpconfig.ReadDeclaration(server)
}

// parseEditTool converts raw edit tool configuration
func parseEditTool(val any) *model.EditToolConfig {
	if boolVal, ok := val.(bool); ok && !boolVal {
		return nil
	}
	_, object := val.(map[string]any)
	return &model.EditToolConfig{ExplicitTrue: val == true, Object: object}
}

// parseTemplatableInt32Tool converts a raw tool configuration value to a model.TemplatableInt32.
// Accepts integers and GitHub Actions expressions (e.g. "${{ inputs.tool-timeout }}");
// non-expression strings and unsupported types yield nil.
func parseTemplatableInt32Tool(val any) *model.TemplatableInt32 {
	var s string
	switch v := val.(type) {
	case int:
		s = strconv.Itoa(v)
	case int64:
		s = strconv.FormatInt(v, 10)
	case uint:
		s = strconv.FormatUint(uint64(v), 10)
	case uint64:
		s = strconv.FormatUint(v, 10)
	case float64:
		s = strconv.Itoa(int(v))
	case string:
		if !conditions.IsExpression(v) {
			return nil // reject non-expression strings
		}
		s = v
	default:
		return nil
	}
	t := model.TemplatableInt32(s)
	return &t
}

// Disabled returns the names explicitly set to false in this set of declarations.
func Disabled(tools map[string]any) map[string]struct{} {
	disabled := make(map[string]struct{})
	for name, value := range tools {
		if enabled, ok := value.(bool); ok && !enabled {
			disabled[name] = struct{}{}
		}
	}
	return disabled
}
