package model

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/types"
	"github.com/github/gh-aw/pkg/workflow/feature/lsp"
	"github.com/github/gh-aw/pkg/workflow/feature/memory"
	workqueueslice "github.com/github/gh-aw/pkg/workflow/feature/workqueue"
)

// deepCopyAny returns a fully independent copy of v for values produced by
// yaml.Unmarshal into interface{}. The possible concrete types are:
// nil, bool, int, float64, string, []any, and map[string]any.
func DeepCopyAny(v any) any {
	switch val := v.(type) {
	case map[string]any:
		cp := make(map[string]any, len(val))
		for k, elem := range val {
			cp[k] = DeepCopyAny(elem)
		}
		return cp
	case []any:
		cp := make([]any, 0, len(val))
		for _, elem := range val {
			cp = append(cp, DeepCopyAny(elem))
		}
		return cp
	default:
		// Scalars (nil, bool, int, float64, string) are immutable value types.
		return v
	}
}

// LedgerToolConfig is the normalized tools.ledger configuration.
type LedgerToolConfig = memory.LedgerToolConfig

// LSPToolConfig configures language servers and their consumers under tools.lsp.
type LSPToolConfig = lsp.ToolConfig

// hasMCPConfig checks if a tool configuration has MCP configuration
func HasMCPConfig(toolConfig map[string]any) (bool, string) {
	// Check for direct type field
	if mcpType, hasType := toolConfig["type"]; hasType {
		if typeStr, ok := mcpType.(string); ok && parser.IsMCPType(typeStr) {
			// Normalize "local" to "stdio" for consistency
			if typeStr == "local" {
				return true, "stdio"
			}
			return true, typeStr
		}
	}

	// Infer type from presence of fields (same logic as getMCPConfig)
	if _, hasURL := toolConfig["url"]; hasURL {
		return true, "http"
	} else if _, hasCommand := toolConfig["command"]; hasCommand {
		return true, "stdio"
	} else if _, hasContainer := toolConfig["container"]; hasContainer {
		return true, "stdio"
	}

	return false, ""
}

func IsMCPServerConfig(value any) bool {
	config, ok := value.(map[string]any)
	if !ok {
		return false
	}
	mcp, _ := HasMCPConfig(config)
	return mcp
}

// RepoMemoryToolConfig represents the configuration for repo-memory in tools.
type RepoMemoryToolConfig struct {
	// Can be boolean, object, or array - handled by pkg/workflow/feature/memory.
	Raw any `yaml:"-"`
}

func (config *ToolsConfig) EngineVisibleTools(workQueueEnabled bool) map[string]any {
	tools := config.ToMap()
	for name, value := range tools {
		switch name {
		case "bash", "edit", "web-fetch", "web-search", "playwright":
			continue
		case "github", "agentic-workflows", "qmd":
			if value != false {
				continue
			}
		case "work-queue":
			// The enabled work queue is projected from its feature slice below.
		default:
			if IsMCPServerConfig(value) {
				continue
			}
		}
		delete(tools, name)
	}
	if workQueueEnabled {
		tools["work-queue"] = true
	}
	if len(tools) == 0 {
		return nil
	}
	return tools
}

func (b *BashToolConfig) Restricted() bool {
	return b != nil && b.AllowedCommands != nil && !slices.Contains(b.AllowedCommands, "*") && !slices.Contains(b.AllowedCommands, ":*")
}

// toAnySlice converts a []string to []any for storage in a map[string]any.
func ToAnySlice(ss []string) []any {
	out := make([]any, 0, len(ss))
	for _, s := range ss {
		out = append(out, s)
	}
	return out
}

// parseAgenticWorkflowsTool converts raw agentic-workflows tool configuration
func ParseAgenticWorkflowsTool(val any) *AgenticWorkflowsToolConfig {
	config := &AgenticWorkflowsToolConfig{}

	if boolVal, ok := val.(bool); ok {
		config.Enabled = boolVal
	} else if val == nil {
		config.Enabled = true // nil means enabled
	} else if configMap, ok := val.(map[string]any); ok {
		config.Enabled = true
		if allowWriteTools, ok := configMap["allow-write-tools"].(bool); ok {
			config.AllowWriteTools = allowWriteTools
		}
	}

	return config
}

var toolsTypesLog = logger.New("workflow:tools_types")

// ToolsConfig represents the unified configuration for all tools in a workflow.
// This type provides a structured alternative to the pervasive map[string]any pattern.
// It includes strongly-typed fields for built-in tools and a flexible Custom map for
// MCP server configurations.
//
// # Migration Pattern
//
// This unified type helps eliminate unnecessary type assertions and runtime validation
// by replacing map[string]any with strongly-typed configuration structs.
//
// # Usage Examples
//
// Creating a ToolsConfig from a map[string]any:
//
//	toolsMap := map[string]any{
//	    "github": map[string]any{"allowed": []any{"issue_read"}},
//	    "bash":   []any{"echo", "ls"},
//	}
//	config, err := ParseToolsConfig(toolsMap)
//	if err != nil {
//	    // handle error
//	}
//
// Converting back to map[string]any for legacy code:
//
//	toolsMap := config.ToMap()
//
// # Backward Compatibility
//
// For functions that currently accept map[string]any, create wrapper functions
// that handle conversion:
//
//	// New signature using ToolsConfig
//	func processTools(config *ToolsConfig) error {
//	    if config.GitHub != nil {
//	        // Access strongly-typed GitHub config
//	    }
//	    return nil
//	}
//
//	// Backward compatibility wrapper
//	func processToolsFromMap(tools map[string]any) error {
//	    config, err := ParseToolsConfig(tools)
//	    if err != nil {
//	        return err
//	    }
//	    return processTools(config)
//	}
//
// # Design Notes
//
//   - Built-in tool fields use pointers to distinguish between "not configured" (nil)
//     and "configured with defaults" (non-nil but empty struct)
//   - The Custom map stores MCP server configurations that aren't built-in tools
//   - ToMap derives a fresh compatibility view from the effective settings
//   - Type alias Tools = ToolsConfig provides backward compatibility for existing code
type ToolsConfig struct {
	// Built-in tools - using pointers to distinguish between "not set" and "set to nil/empty"
	GitHub           *GitHubToolConfig           `yaml:"github,omitempty"`
	Bash             *BashToolConfig             `yaml:"bash,omitempty"`
	WebFetch         *WebFetchToolConfig         `yaml:"web-fetch,omitempty"`
	WebSearch        *WebSearchToolConfig        `yaml:"web-search,omitempty"`
	Edit             *EditToolConfig             `yaml:"edit,omitempty"`
	Playwright       *PlaywrightToolConfig       `yaml:"playwright,omitempty"`
	AgenticWorkflows *AgenticWorkflowsToolConfig `yaml:"agentic-workflows,omitempty" json:"agentic-workflows,omitempty"`
	CacheMemory      *CacheMemoryToolConfig      `yaml:"cache-memory,omitempty"`
	DriveMemory      *DriveMemoryToolConfig      `yaml:"drive-memory,omitempty"`
	CommentMemory    *CommentMemoryToolConfig    `yaml:"comment-memory,omitempty"`
	RepoMemory       *RepoMemoryToolConfig       `yaml:"repo-memory,omitempty"`
	Ledger           *LedgerToolConfig           `yaml:"ledger,omitempty"`
	LSPDeclaration   *LSPToolConfig              `yaml:"lsp,omitempty" json:"lsp,omitempty"`
	Timeout          *TemplatableInt32           `yaml:"timeout,omitempty"`
	StartupTimeout   *TemplatableInt32           `yaml:"startup-timeout,omitempty"`

	// Resolved settings are not tool declarations. A custom MCP server can also be named "lsp".
	LSP                    lsp.Resolved            `yaml:"-" json:"-"`
	Memory                 memory.Config           `yaml:"-" json:"-"`
	WorkQueue              workqueueslice.Resolved `yaml:"-" json:"-"`
	ResolvedTimeout        string                  `yaml:"-" json:"-"`
	ResolvedStartupTimeout string                  `yaml:"-" json:"-"`

	// Custom MCP tools (anything not in the above list)
	Custom map[string]MCPServerConfig `yaml:",inline"`

	// CLIProxy enables mounting MCP servers as standalone CLI tools on PATH.
	// When true, each user-facing MCP server gets a bash wrapper script placed in
	// a read-only directory added to PATH. The servers remain in the MCP gateway
	// config, but are filtered out of the agent's final MCP config so the agent
	// uses the CLI instead of the MCP protocol.
	// Default is false.
	CLIProxy bool `yaml:"cli-proxy,omitempty"`

	Disabled        map[string]struct{} `json:"-" yaml:"-"`
	InvalidBash     bool                `json:"-" yaml:"-"`
	DefaultsApplied bool                `json:"-" yaml:"-"`

	// Authored refusals survive defaults that can re-enable a built-in tool.
	ExplicitlyDisabledTools map[string]struct{}         `json:"-" yaml:"-"`
	BashDisabled            bool                        `json:"-" yaml:"-"`
	HasExplicitGitHubTool   bool                        `json:"-" yaml:"-"`
	ResolvedMCPServers      map[string]*MCPServerConfig `json:"-" yaml:"-"`

	// Preserve wire settings without treating a shadowed built-in as a custom
	// server for runtime discovery.
	ShadowedMCPServers map[string]MCPServerConfig `json:"-" yaml:"-"`
	LedgerParseErr     error                      `json:"-" yaml:"-"`
}

// UnmarshalJSON preserves the boolean, null, and object forms of agentic-workflows.
func (t *ToolsConfig) UnmarshalJSON(data []byte) error {
	type toolsConfigAlias ToolsConfig
	decoded := struct {
		*toolsConfigAlias
		AgenticWorkflows json.RawMessage `json:"agentic-workflows"`
	}{toolsConfigAlias: (*toolsConfigAlias)(t)}
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	if len(decoded.AgenticWorkflows) > 0 {
		var value any
		if err := json.Unmarshal(decoded.AgenticWorkflows, &value); err != nil {
			return err
		}
		t.AgenticWorkflows = ParseAgenticWorkflowsTool(value)
	}
	return nil
}

// Tools is a type alias for ToolsConfig for backward compatibility.
// New code should prefer using ToolsConfig to be explicit about the unified configuration pattern.
type Tools = ToolsConfig

func (t *ToolsConfig) ParseError() error {
	if t == nil {
		return nil
	}
	return t.LedgerParseErr
}

func stringMapValues(values map[string]string) map[string]any {
	result := make(map[string]any, len(values))
	for key, value := range values {
		result[key] = value
	}
	return result
}

func copyToolValues(dst, src map[string]any) {
	for key, value := range src {
		dst[key] = DeepCopyAny(value)
	}
}

// mcpServerConfigToMap restores the YAML value shapes expected by legacy readers.
func McpServerConfigToMap(config MCPServerConfig) map[string]any {
	result := make(map[string]any)

	// Add common fields if they're set
	if config.Command != "" {
		result["command"] = config.Command
	}
	if config.Args != nil {
		result["args"] = ToAnySlice(config.Args)
	}
	if config.Env != nil {
		result["env"] = stringMapValues(config.Env)
	}
	if config.Mode != "" {
		result["mode"] = config.Mode
	}
	if config.Type != "" {
		result["type"] = config.Type
	}
	if config.Version != "" {
		result["version"] = config.Version
	}
	if config.Toolsets != nil {
		result["toolsets"] = ToAnySlice(config.Toolsets)
	}

	// Add HTTP-specific fields
	if config.URL != "" {
		result["url"] = config.URL
	}
	if config.Headers != nil {
		result["headers"] = stringMapValues(config.Headers)
	}
	if config.Auth != nil {
		result["auth"] = config.Auth
	}
	if config.CACertFile != "" {
		result["ca-cert-file"] = config.CACertFile
	}

	// Add container-specific fields
	if config.Container != "" {
		result["container"] = config.Container
	}
	if config.Entrypoint != "" {
		result["entrypoint"] = config.Entrypoint
	}
	if config.EntrypointArgs != nil {
		result["entrypointArgs"] = ToAnySlice(config.EntrypointArgs)
	}
	if config.Mounts != nil {
		result["mounts"] = ToAnySlice(config.Mounts)
	}

	// Add guard policies if set
	if len(config.GuardPolicies) > 0 {
		result["guard-policies"] = config.GuardPolicies
	}

	// Add custom fields (these override standard fields if there are conflicts)
	copyToolValues(result, config.CustomFields)

	return result
}

// ToMap projects a fresh YAML-shaped declaration map for consumers that need
// authored value shapes. It is not a second source of tool policy.
func (t *ToolsConfig) ToMap() map[string]any { //nolint:largefunc // Existing conversion preserves backwards-compatible map shape.
	if t == nil {
		toolsTypesLog.Print("Converting nil ToolsConfig to empty map")
		return make(map[string]any)
	}

	toolsTypesLog.Print("Constructing map from ToolsConfig fields")
	result := make(map[string]any)
	for name := range t.Disabled {
		if t.DefaultsApplied && (name == "github" || name == "bash") {
			continue
		}
		result[name] = false
	}

	if t.GitHub != nil {
		result["github"] = t.GitHub.ToMap()
	}
	if t.InvalidBash {
		result["bash"] = nil
	} else if t.Bash != nil && !t.IsDisabled("bash") {
		result["bash"] = true
		if t.Bash.AllowedCommands != nil {
			result["bash"] = ToAnySlice(t.Bash.AllowedCommands)
		}
	}
	if t.WebFetch != nil {
		result["web-fetch"] = nil
	}
	if t.WebSearch != nil {
		result["web-search"] = nil
	}
	if t.Edit != nil {
		switch {
		case t.Edit.ExplicitTrue:
			result["edit"] = true
		case t.Edit.Object:
			result["edit"] = map[string]any{}
		default:
			result["edit"] = nil
		}
	}
	if t.Playwright != nil {
		playwright := make(map[string]any)
		if t.Playwright.Version != "" {
			playwright["version"] = t.Playwright.Version
		}
		if t.Playwright.Mode != "" {
			playwright["mode"] = t.Playwright.Mode
		}
		if t.Playwright.Browsers != nil {
			playwright["browsers"] = ToAnySlice(t.Playwright.Browsers)
		}
		if t.Playwright.Args != nil {
			playwright["args"] = ToAnySlice(t.Playwright.Args)
		}
		result["playwright"] = playwright
	}
	if t.CLIProxy {
		result["cli-proxy"] = true
	}
	if t.AgenticWorkflows != nil {
		result["agentic-workflows"] = t.AgenticWorkflows.Enabled
		if t.AgenticWorkflows.Enabled && t.AgenticWorkflows.AllowWriteTools {
			result["agentic-workflows"] = map[string]any{"allow-write-tools": true}
		}
	}
	if t.LSPDeclaration != nil {
		result["lsp"] = t.LSPDeclaration
	}
	if t.CacheMemory != nil {
		result["cache-memory"] = DeepCopyAny(t.CacheMemory.Raw)
	}
	if t.DriveMemory != nil {
		result["drive-memory"] = DeepCopyAny(t.DriveMemory.Raw)
	}
	if t.CommentMemory != nil {
		result["comment-memory"] = DeepCopyAny(t.CommentMemory.Raw)
	}
	if t.RepoMemory != nil {
		result["repo-memory"] = DeepCopyAny(t.RepoMemory.Raw)
	}
	if t.Timeout != nil {
		result["timeout"] = t.Timeout.ToValue()
	}
	if t.StartupTimeout != nil {
		result["startup-timeout"] = t.StartupTimeout.ToValue()
	}

	t.addMCPServerDeclarations(result)

	toolsTypesLog.Printf("Constructed map with %d entries from ToolsConfig", len(result))
	return result
}

func (t *ToolsConfig) addMCPServerDeclarations(result map[string]any) {
	for name, config := range t.Custom {
		result[name] = McpServerConfigToMap(config)
	}
	for name, config := range t.ShadowedMCPServers {
		result[name] = McpServerConfigToMap(config)
	}
}

// mcpConnectionTools projects connection declarations for domain, credential,
// image and mount inspection without serializing unrelated built-in tools.
func (t *ToolsConfig) McpConnectionTools() map[string]any {
	if t == nil {
		return nil
	}
	tools := make(map[string]any, len(t.Custom)+len(t.ShadowedMCPServers))
	if t.GitHub != nil {
		tools["github"] = t.GitHub.ToMap()
	}
	t.addMCPServerDeclarations(tools)
	return tools
}

func (t *ToolsConfig) IsDisabled(name string) bool {
	if t == nil {
		return false
	}
	_, disabled := t.Disabled[name]
	return disabled
}

func (t *ToolsConfig) McpServerDeclarations() map[string]any {
	if t == nil {
		return nil
	}
	servers := make(map[string]any, len(t.ResolvedMCPServers))
	for name, config := range t.ResolvedMCPServers {
		if config != nil {
			servers[name] = McpServerConfigToMap(*config)
		} else {
			servers[name] = nil
		}
	}
	return servers
}

// PlaywrightToolConfig represents the configuration for the Playwright tool
type PlaywrightToolConfig struct {
	Version string   `yaml:"version,omitempty"`
	Args    []string `yaml:"args,omitempty"`
	// Mode accepts "cli" for backward compatibility with explicit configurations.
	// CLI mode is also used when this field is omitted.
	Mode             string   `yaml:"mode,omitempty"`
	Browsers         []string `yaml:"browsers,omitempty"`
	BrowserListError error    `json:"-" yaml:"-"`
}

// IsCLIMode returns true when the Playwright tool uses the supported CLI mode.
func (p *PlaywrightToolConfig) IsCLIMode() bool {
	return p != nil && (p.Mode == "" || strings.EqualFold(p.Mode, "cli"))
}

// BashToolConfig represents the configuration for the Bash tool
// Can be nil (all commands allowed) or an array of allowed commands
type BashToolConfig struct {
	AllowedCommands []string `yaml:"-"` // List of allowed bash commands
}

// UnmarshalJSON accepts the schema's array shorthand for restricted commands.
func (b *BashToolConfig) UnmarshalJSON(data []byte) error {
	if strings.HasPrefix(strings.TrimSpace(string(data)), "[") {
		return json.Unmarshal(data, &b.AllowedCommands)
	}
	var config struct{}
	return json.Unmarshal(data, &config)
}

// WebFetchToolConfig represents the configuration for the web-fetch tool
type WebFetchToolConfig struct {
	// Currently an empty object or nil
}

// WebSearchToolConfig represents the configuration for the web-search tool
type WebSearchToolConfig struct {
	// Currently an empty object or nil
}

// EditToolConfig represents the configuration for the edit tool
type EditToolConfig struct {
	// Pi embeds the enabled declaration verbatim (true, {}, or null).
	ExplicitTrue bool `json:"-" yaml:"-"`
	Object       bool `json:"-" yaml:"-"`
}

// AgenticWorkflowsToolConfig represents the configuration for the agentic-workflows tool
type AgenticWorkflowsToolConfig struct {
	Enabled         bool `yaml:"-" json:"-"`
	AllowWriteTools bool `yaml:"allow-write-tools,omitempty" json:"allow-write-tools,omitempty"`
}

// CacheMemoryToolConfig represents the configuration for cache-memory
// This is handled separately by the existing CacheMemoryConfig in cache.go
type CacheMemoryToolConfig struct {
	// Can be boolean, object, or array - handled by cache.go
	Raw any `yaml:"-"`
}

// DriveMemoryToolConfig represents the configuration for drive-memory.
type DriveMemoryToolConfig struct {
	// Can be boolean, object, or array - handled by drive_memory_config.go.
	Raw any `yaml:"-"`
}

// CommentMemoryToolConfig represents the configuration for comment-memory.
// This is handled separately by comment_memory.go.
type CommentMemoryToolConfig struct {
	// Can be boolean, object, or null - handled by comment_memory.go
	Raw any `yaml:"-"`
}

// MCPServerConfig represents the configuration for a custom MCP server.
// It embeds BaseMCPServerConfig for common fields and adds workflow-specific fields.
// This provides partial type safety for common MCP configuration fields
// while maintaining flexibility for truly dynamic configurations.
type MCPServerConfig struct {
	types.BaseMCPServerConfig

	// Workflow-specific fields
	Mode     string   `yaml:"mode,omitempty"`     // MCP server mode (stdio, http, remote, local)
	Toolsets []string `yaml:"toolsets,omitempty"` // Toolsets to enable

	// Guard policies for access control at the MCP gateway level
	// This is a general field that can hold server-specific policy configurations
	// For GitHub: policies are represented via GitHubAllowOnlyPolicy on GitHubToolConfig
	// For Jira/WorkIQ: define similar server-specific policy types
	GuardPolicies map[string]any `yaml:"guard-policies,omitempty"`

	// For truly dynamic configuration (server-specific fields not covered above)
	CustomFields map[string]any `yaml:",inline"`
}

// HasTool checks if a tool is present in the configuration
func (t *Tools) HasTool(name string) bool {
	if t == nil {
		return false
	}

	toolsTypesLog.Printf("Checking if tool exists: name=%s", name)

	switch name {
	case "github":
		return t.GitHub != nil
	case "bash":
		return t.Bash != nil
	case "web-fetch":
		return t.WebFetch != nil
	case "web-search":
		return t.WebSearch != nil
	case "edit":
		return t.Edit != nil
	case "playwright":
		return t.Playwright != nil
	case "agentic-workflows":
		return t.AgenticWorkflows != nil
	case "cache-memory":
		return t.CacheMemory != nil
	case "drive-memory":
		return t.DriveMemory != nil
	case "comment-memory":
		return t.CommentMemory != nil
	case "repo-memory":
		return t.RepoMemory != nil
	case "timeout":
		return t.Timeout != nil
	case "startup-timeout":
		return t.StartupTimeout != nil
	default:
		_, exists := t.Custom[name]
		return exists
	}
}

// GetToolNames returns a list of all tool names configured
func (t *Tools) GetToolNames() []string {
	if t == nil {
		return []string{}
	}

	toolsTypesLog.Print("Collecting configured tool names")
	names := []string{}

	if t.GitHub != nil {
		names = append(names, "github")
	}
	if t.Bash != nil {
		names = append(names, "bash")
	}
	if t.WebFetch != nil {
		names = append(names, "web-fetch")
	}
	if t.WebSearch != nil {
		names = append(names, "web-search")
	}
	if t.Edit != nil {
		names = append(names, "edit")
	}
	if t.Playwright != nil {
		names = append(names, "playwright")
	}
	if t.AgenticWorkflows != nil {
		names = append(names, "agentic-workflows")
	}
	if t.CacheMemory != nil {
		names = append(names, "cache-memory")
	}
	if t.DriveMemory != nil {
		names = append(names, "drive-memory")
	}
	if t.CommentMemory != nil {
		names = append(names, "comment-memory")
	}
	if t.RepoMemory != nil {
		names = append(names, "repo-memory")
	}
	if t.Ledger != nil {
		names = append(names, "ledger")
	}
	if t.Timeout != nil {
		names = append(names, "timeout")
	}
	if t.StartupTimeout != nil {
		names = append(names, "startup-timeout")
	}

	// Add custom tools
	for name := range t.Custom {
		names = append(names, name)
	}

	toolsTypesLog.Printf("Found %d configured tools: %v", len(names), names)
	return names
}

func (t *ToolsConfig) BashRefused() bool {
	return t != nil && (t.IsDisabled("bash") || (t.Bash != nil && t.Bash.AllowedCommands != nil && len(t.Bash.AllowedCommands) == 0))
}
