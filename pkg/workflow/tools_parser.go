// This file provides tool configuration parsing for agentic workflows.
//
// This file handles parsing of tool configurations from the frontmatter tools section.
// It extracts and validates tool configurations for all supported tools, converting
// YAML-parsed maps into strongly-typed Go structs.
//
// # Supported Tools
//
// Built-in Tools:
//   - github: GitHub API and repository operations
//   - bash: Shell command execution
//   - web-fetch: HTTP content fetching
//   - web-search: Web search capabilities
//   - edit: File editing operations
//   - playwright: Browser automation
//   - agentic-workflows: Nested workflow execution
//   - cache-memory: In-workflow memory caching
//   - repo-memory: Repository-backed persistent memory
//
// Configuration Tools:
//   - safety-prompt: Safety prompt injection
//   - timeout: Agent timeout configuration
//   - startup-timeout: Agent startup timeout
//
// Custom Tools:
//   - MCP servers and other custom tool configurations
//
// # Parse Function Pattern
//
// Each parse function follows the pattern:
//  1. Accept any type to handle various YAML representations
//  2. Type-assert to expected structure (bool, string, map, array)
//  3. Extract and validate configuration values
//  4. Return strongly-typed configuration struct
//
// This provides type safety while accommodating flexible YAML syntax.

package workflow

import (
	"github.com/github/gh-aw/pkg/workflow/toolconfig"
	"strconv"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/setutil"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/feature/memory"
	"github.com/github/gh-aw/pkg/workflow/mcpconfig"
	"github.com/github/gh-aw/pkg/workflow/model"
)

var toolsParserLog = logger.New("workflow:tools_parser")

func toAnySlice(ss []string) []any { return model.ToAnySlice(ss) }

// NewTools creates a new Tools instance from a map
// knownTools is the set of built-in tool names that NewTools handles explicitly.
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

func NewTools(toolsMap map[string]any) *Tools { //nolint:largefunc // Existing tool parsing remains centralized.
	toolsParserLog.Printf("Creating tools configuration from map with %d entries", len(toolsMap))
	tools := &Tools{
		Custom:   make(map[string]MCPServerConfig),
		Disabled: collectExplicitlyDisabledTools(toolsMap),
	}

	// Extract and parse known tools
	if val, exists := toolsMap["github"]; exists && !tools.IsDisabled("github") {
		tools.GitHub = toolconfig.GitHub(val)
	}
	if val, exists := toolsMap["bash"]; exists {
		tools.Bash = toolconfig.Bash(val)
		// Check if parsing returned nil - this indicates invalid configuration
		if tools.Bash == nil {
			tools.InvalidBash = true
			toolsParserLog.Print("Warning: bash tool configuration is invalid (nil/anonymous syntax not supported)")
		}
	}
	if val, exists := toolsMap["web-fetch"]; exists && !tools.IsDisabled("web-fetch") {
		tools.WebFetch = parseWebFetchTool(val)
	}
	if val, exists := toolsMap["web-search"]; exists && !tools.IsDisabled("web-search") {
		tools.WebSearch = parseWebSearchTool(val)
	}
	if val, exists := toolsMap["edit"]; exists {
		tools.Edit = parseEditTool(val)
	}
	if val, exists := toolsMap["playwright"]; exists && !tools.IsDisabled("playwright") {
		tools.Playwright = toolconfig.Playwright(val)
	}
	if val, exists := toolsMap["agentic-workflows"]; exists {
		tools.AgenticWorkflows = parseAgenticWorkflowsTool(val)
	}
	if val, exists := toolsMap["cache-memory"]; exists {
		tools.CacheMemory = parseCacheMemoryTool(val)
	}
	if val, exists := toolsMap["drive-memory"]; exists {
		tools.DriveMemory = parseDriveMemoryTool(val)
	}
	if val, exists := toolsMap["comment-memory"]; exists {
		tools.CommentMemory = parseCommentMemoryTool(val)
	}
	if val, exists := toolsMap["repo-memory"]; exists {
		tools.RepoMemory = parseRepoMemoryTool(val)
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
		tools.Timeout = parseTimeoutTool(val)
	}
	if val, exists := toolsMap["startup-timeout"]; exists {
		tools.StartupTimeout = parseStartupTimeoutTool(val)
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
			if mcp, _ := hasMCPConfig(server); mcp {
				addShadowedMCPServer(tools, name, server)
			} else if name == "cli-proxy" {
				toolsParserLog.Printf("Warning: cli-proxy must be a boolean (true/false), ignoring value: %v", config)
			}
		}
	}

	toolsParserLog.Printf("Parsed tools: github=%v, bash=%v, playwright=%v, custom=%d", tools.GitHub != nil, tools.Bash != nil, tools.Playwright != nil, len(tools.Custom))
	return tools
}

func addShadowedMCPServer(t *ToolsConfig, name string, server map[string]any) {
	if t.ShadowedMCPServers == nil {
		t.ShadowedMCPServers = make(map[string]MCPServerConfig)
	}
	t.ShadowedMCPServers[name] = mcpconfig.ReadDeclaration(server)
}

// parseWebFetchTool converts raw web-fetch tool configuration
func parseWebFetchTool(val any) *WebFetchToolConfig {
	// web-fetch is either nil or an empty object
	return &WebFetchToolConfig{}
}

// parseWebSearchTool converts raw web-search tool configuration
func parseWebSearchTool(val any) *WebSearchToolConfig {
	// web-search is either nil or an empty object
	return &WebSearchToolConfig{}
}

// parseEditTool converts raw edit tool configuration
func parseEditTool(val any) *EditToolConfig {
	if boolVal, ok := val.(bool); ok && !boolVal {
		return nil
	}
	_, object := val.(map[string]any)
	return &EditToolConfig{ExplicitTrue: val == true, Object: object}
}

func parseAgenticWorkflowsTool(val any) *AgenticWorkflowsToolConfig {
	return model.ParseAgenticWorkflowsTool(val)
}

// parseCacheMemoryTool converts raw cache-memory tool configuration
func parseCacheMemoryTool(val any) *CacheMemoryToolConfig {
	// cache-memory can be boolean, object, or array - store raw value
	return &CacheMemoryToolConfig{Raw: val}
}

// parseDriveMemoryTool converts raw drive-memory tool configuration.
func parseDriveMemoryTool(val any) *DriveMemoryToolConfig {
	return &DriveMemoryToolConfig{Raw: val}
}

// parseCommentMemoryTool converts raw comment-memory tool configuration
func parseCommentMemoryTool(val any) *CommentMemoryToolConfig {
	// comment-memory can be boolean, object, or null - store raw value
	return &CommentMemoryToolConfig{Raw: val}
}

// parseRepoMemoryTool converts raw repo-memory tool configuration
func parseRepoMemoryTool(val any) *RepoMemoryToolConfig {
	// repo-memory can be boolean, object, or array - store raw value
	return &RepoMemoryToolConfig{Raw: val}
}

// parseTemplatableInt32Tool converts a raw tool configuration value to a TemplatableInt32.
// Accepts integers and GitHub Actions expressions (e.g. "${{ inputs.tool-timeout }}");
// non-expression strings and unsupported types yield nil.
func parseTemplatableInt32Tool(val any) *TemplatableInt32 {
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
	t := TemplatableInt32(s)
	return &t
}

// parseTimeoutTool converts raw timeout tool configuration to a TemplatableInt32 value.
// Accepts integers and GitHub Actions expressions (e.g. "${{ inputs.tool-timeout }}").
func parseTimeoutTool(val any) *TemplatableInt32 {
	return parseTemplatableInt32Tool(val)
}

// parseStartupTimeoutTool converts raw startup-timeout tool configuration to a TemplatableInt32 value.
// Accepts integers and GitHub Actions expressions (e.g. "${{ inputs.startup-timeout }}").
func parseStartupTimeoutTool(val any) *TemplatableInt32 {
	return parseTemplatableInt32Tool(val)
}
