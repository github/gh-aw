// This file provides tool configuration parsing for agentic workflows.
//
// This file handles parsing of tool configurations from the frontmatter tools section.
// It extracts and validates tool configurations for all supported tools, converting
// YAML-parsed maps into strongly-typed Go structs.
//
// # Organization Rationale
//
// All tool parsing functions are grouped in this file because they:
//   - Share a common purpose (tool configuration parsing)
//   - Follow similar parsing patterns (map[string]any -> struct)
//   - Are called together during workflow compilation
//   - Provide a single source of truth for tool configuration
//
// This follows established patterns where domain-specific parsing is grouped by
// functionality rather than scattered across files. See skills/developer/SKILL.md
// for code organization principles.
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
	"fmt"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/setutil"
	"github.com/github/gh-aw/pkg/workflow/feature/memory"
)

var toolsParserLog = logger.New("workflow:tools_parser")

// parseCommaSeparatedOrNewlineList splits a string by commas and/or newlines,
// trims surrounding whitespace from each item, and discards empty items.
func parseCommaSeparatedOrNewlineList(s string) []string {
	// Normalize newlines to commas, then split on comma.
	normalized := strings.ReplaceAll(s, "\n", ",")
	parts := strings.Split(normalized, ",")
	result := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			result = append(result, p)
		}
	}
	return result
}

// toAnySlice converts a []string to []any for storage in a map[string]any.
func toAnySlice(ss []string) []any {
	out := make([]any, 0, len(ss))
	for _, s := range ss {
		out = append(out, s)
	}
	return out
}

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
		Custom:      make(map[string]MCPServerConfig),
		disabled:    collectExplicitlyDisabledTools(toolsMap),
		passThrough: make(map[string]any),
	}

	// Extract and parse known tools
	if val, exists := toolsMap["github"]; exists && !tools.isDisabled("github") {
		tools.GitHub = parseGitHubTool(val)
	}
	if val, exists := toolsMap["bash"]; exists {
		tools.Bash = parseBashTool(val)
		// Check if parsing returned nil - this indicates invalid configuration
		if tools.Bash == nil {
			tools.invalidBash = true
			toolsParserLog.Print("Warning: bash tool configuration is invalid (nil/anonymous syntax not supported)")
		}
	}
	if val, exists := toolsMap["web-fetch"]; exists && !tools.isDisabled("web-fetch") {
		tools.WebFetch = parseWebFetchTool(val)
	}
	if val, exists := toolsMap["web-search"]; exists && !tools.isDisabled("web-search") {
		tools.WebSearch = parseWebSearchTool(val)
	}
	if val, exists := toolsMap["edit"]; exists {
		tools.Edit = parseEditTool(val)
	}
	if val, exists := toolsMap["playwright"]; exists && !tools.isDisabled("playwright") {
		tools.Playwright = parsePlaywrightTool(val)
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
			tools.ledgerParseErr = err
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
		switch name {
		case "work-queue", "ledger", "safety-prompt":
			tools.passThrough[name] = config
		case "cli-proxy":
			if enabled, ok := config.(bool); ok {
				tools.CLIProxy = enabled
				continue
			}
			if server, ok := config.(map[string]any); ok {
				if mcp, _ := hasMCPConfig(server); mcp {
					tools.passThrough[name] = server
					continue
				}
			}
			toolsParserLog.Printf("Warning: cli-proxy must be a boolean (true/false), ignoring value: %v", config)
		case "edit", "web-fetch", "web-search", "playwright", "agentic-workflows":
			// Servers shadowing built-in names have never opted into custom
			// runtime discovery. Preserve their payload without adding setup steps.
			if server, ok := config.(map[string]any); ok {
				if mcp, _ := hasMCPConfig(server); mcp {
					tools.passThrough[name] = server
				}
			}
		}
		if !setutil.Contains(knownTools, name) {
			if _, ok := config.(map[string]any); !ok {
				tools.passThrough[name] = config
				continue
			}
			tools.Custom[name] = parseMCPServerConfig(config)
		}
	}

	toolsParserLog.Printf("Parsed tools: github=%v, bash=%v, playwright=%v, custom=%d", tools.GitHub != nil, tools.Bash != nil, tools.Playwright != nil, len(tools.Custom))
	return tools
}

// parseGitHubTool converts raw github tool configuration to GitHubToolConfig
func parseGitHubTool(val any) *GitHubToolConfig { //nolint:largefunc // Existing GitHub tool parsing remains centralized.
	if val == nil {
		toolsParserLog.Print("GitHub tool enabled with default configuration")
		return &GitHubToolConfig{
			ReadOnly: true, // default to read-only for security
		}
	}

	// Handle string type (simple enable)
	if _, ok := val.(string); ok {
		toolsParserLog.Print("GitHub tool enabled with string configuration")
		return &GitHubToolConfig{
			ReadOnly: true, // default to read-only for security
		}
	}

	// Handle map type (detailed configuration)
	if configMap, ok := val.(map[string]any); ok {
		toolsParserLog.Print("Parsing GitHub tool detailed configuration")
		config := &GitHubToolConfig{
			ReadOnly: true, // default to read-only for security
		}
		// An imported MCP server named github can shadow a built-in declaration.
		for key, value := range configMap {
			switch key {
			case "allowed", "mode", "type", "version", "args", "read-only", "lockdown", "integrity-proxy",
				"github-token", "token-broker", "toolsets", "toolset", "mounts", "allowed-repos", "repos",
				"min-integrity", "blocked-users", "trusted-users", "approval-labels", "endorsement-reactions",
				"disapproval-reactions", "disapproval-integrity", "endorser-min-integrity", "github-app",
				"private-to-public-flows", "features":
				continue
			}
			if config.extensions == nil {
				config.extensions = make(map[string]any)
			}
			config.extensions[key] = value
		}

		for _, field := range []string{"roles", "private-repos"} {
			if _, ok := configMap[field]; ok {
				config.unsupportedAccessControlFields = append(config.unsupportedAccessControlFields, field)
			}
		}

		if allowedSetting, ok := configMap["allowed"]; ok {
			allowedTools, limits := parseGitHubAllowedToolsAndLimits(allowedSetting)
			config.toolCallLimits = limits
			config.Allowed = make(GitHubAllowedTools, 0, len(allowedTools))
			for _, toolName := range allowedTools {
				config.Allowed = append(config.Allowed, GitHubToolName(toolName))
			}
		}

		if mode, ok := configMap["mode"].(string); ok {
			config.Mode = GitHubMCPMode(mode)
		}
		if mcpType, ok := configMap["type"].(string); ok {
			config.Type = mcpType
		}

		if version := configMap["version"]; version != nil {
			config.Version = fmt.Sprint(version)
		}
		config.Args = parseStringSliceAny(configMap["args"], toolsParserLog)
		config.Mounts = parseStringSliceAny(configMap["mounts"], toolsParserLog)
		if features, ok := configMap["features"].(string); ok {
			config.Features = &features
		}
		if proxy, ok := configMap["integrity-proxy"].(bool); ok {
			config.IntegrityProxy = &proxy
		}

		if readOnly, ok := configMap["read-only"].(bool); ok {
			config.ReadOnly = readOnly
		} else if mcp, _ := hasMCPConfig(configMap); mcp {
			// A custom server shadowing GitHub must not inherit built-in properties.
			config.omitReadOnly = true
		}
		// else: defaults to true (set above)

		if token, ok := configMap["github-token"].(string); ok {
			config.GitHubToken = token
		}

		// Check for both "toolset" and "toolsets" (plural is more common in user configs).
		// Both fields accept either a single string (coerced to a one-element slice) or an
		// array of strings, so that users can write either `toolsets: "default"` or
		// `toolsets: [default]`.
		toolsets, plural := configMap["toolsets"]
		if !plural {
			toolsets, config.singularToolset = configMap["toolset"]
		}
		if name, ok := toolsets.(string); ok {
			config.Toolset = GitHubToolsets{GitHubToolset(name)}
		} else if names := parseStringSliceAny(toolsets, toolsParserLog); names != nil {
			config.Toolset = make(GitHubToolsets, 0, len(names))
			for _, name := range names {
				config.Toolset = append(config.Toolset, GitHubToolset(name))
			}
		}
		if lockdown, ok := configMap["lockdown"].(bool); ok {
			config.Lockdown = lockdown
			config.lockdownSet = true
		}

		// Parse app configuration for GitHub App token minting
		config.TokenBroker = sectionTokenBrokerEnabled(configMap)
		if rawApp, exists := configMap["github-app"]; exists {
			if appMap, ok := rawApp.(map[string]any); ok {
				config.GitHubApp = parseAppConfig(appMap)
			}
		}

		// Parse guard policy fields directly under github.
		if _, ok := configMap["repos"]; ok {
			config.reposParseErr = parser.ErrRemovedGitHubRepos
		} else if allowedRepos, ok := configMap["allowed-repos"]; ok {
			if _, scalar := allowedRepos.(string); scalar {
				config.scalarRepos = true
			}
			config.AllowedRepos, config.reposParseErr = parseGitHubReposScope(allowedRepos)
			if config.reposParseErr != nil {
				config.reposParseErr = fmt.Errorf("github.allowed-repos: %w", config.reposParseErr)
			}
		}

		if integrity, ok := configMap["min-integrity"].(string); ok {
			config.MinIntegrity = GitHubIntegrityLevel(integrity)
		}
		if blockedUsers, ok := configMap["blocked-users"].([]any); ok {
			config.BlockedUsers = make([]string, 0, len(blockedUsers))
			for _, item := range blockedUsers {
				if str, ok := item.(string); ok {
					config.BlockedUsers = append(config.BlockedUsers, str)
				}
			}
		} else if blockedUsers, ok := configMap["blocked-users"].([]string); ok {
			config.BlockedUsers = blockedUsers
		} else if blockedUsersStr, ok := configMap["blocked-users"].(string); ok {
			if hasExpressionMarker(blockedUsersStr) {
				config.BlockedUsersExpr = blockedUsersStr
			} else {
				// Static comma/newline-separated string: parse at compile time.
				config.BlockedUsers = parseCommaSeparatedOrNewlineList(blockedUsersStr)
			}
		}
		if approvalLabels, ok := configMap["approval-labels"].([]any); ok {
			config.ApprovalLabels = make([]string, 0, len(approvalLabels))
			for _, item := range approvalLabels {
				if str, ok := item.(string); ok {
					config.ApprovalLabels = append(config.ApprovalLabels, str)
				}
			}
		} else if approvalLabels, ok := configMap["approval-labels"].([]string); ok {
			config.ApprovalLabels = approvalLabels
		} else if approvalLabelsStr, ok := configMap["approval-labels"].(string); ok {
			if hasExpressionMarker(approvalLabelsStr) {
				config.ApprovalLabelsExpr = approvalLabelsStr
			} else {
				// Static comma/newline-separated string: parse at compile time.
				config.ApprovalLabels = parseCommaSeparatedOrNewlineList(approvalLabelsStr)
			}
		}
		if trustedUsers, ok := configMap["trusted-users"].([]any); ok {
			config.TrustedUsers = make([]string, 0, len(trustedUsers))
			for _, item := range trustedUsers {
				if str, ok := item.(string); ok {
					config.TrustedUsers = append(config.TrustedUsers, str)
				}
			}
		} else if trustedUsers, ok := configMap["trusted-users"].([]string); ok {
			config.TrustedUsers = trustedUsers
		} else if trustedUsersStr, ok := configMap["trusted-users"].(string); ok {
			if hasExpressionMarker(trustedUsersStr) {
				config.TrustedUsersExpr = trustedUsersStr
			} else {
				// Static comma/newline-separated string: parse at compile time.
				config.TrustedUsers = parseCommaSeparatedOrNewlineList(trustedUsersStr)
			}
		}

		// Parse reaction-based integrity fields (requires integrity-reactions feature flag + MCPG >= v0.2.18)
		if endorsementReactions, ok := configMap["endorsement-reactions"].([]any); ok {
			config.EndorsementReactions = make([]string, 0, len(endorsementReactions))
			for _, item := range endorsementReactions {
				if str, ok := item.(string); ok {
					config.EndorsementReactions = append(config.EndorsementReactions, str)
				}
			}
		} else if endorsementReactions, ok := configMap["endorsement-reactions"].([]string); ok {
			config.EndorsementReactions = endorsementReactions
		}
		if disapprovalReactions, ok := configMap["disapproval-reactions"].([]any); ok {
			config.DisapprovalReactions = make([]string, 0, len(disapprovalReactions))
			for _, item := range disapprovalReactions {
				if str, ok := item.(string); ok {
					config.DisapprovalReactions = append(config.DisapprovalReactions, str)
				}
			}
		} else if disapprovalReactions, ok := configMap["disapproval-reactions"].([]string); ok {
			config.DisapprovalReactions = disapprovalReactions
		}
		if disapprovalIntegrity, ok := configMap["disapproval-integrity"].(string); ok {
			config.DisapprovalIntegrity = GitHubIntegrityLevel(disapprovalIntegrity)
		}
		if endorserMinIntegrity, ok := configMap["endorser-min-integrity"].(string); ok {
			config.EndorserMinIntegrity = GitHubIntegrityLevel(endorserMinIntegrity)
		}

		// Parse private-to-public-flows: accepts "allow" (string) or []string of server IDs.
		if rawPtP, ok := configMap["private-to-public-flows"]; ok {
			switch v := rawPtP.(type) {
			case string:
				// "allow" is the only valid string value
				config.PrivateToPublicFlows = v
			case []any:
				// Array of server ID strings
				servers := make([]string, 0, len(v))
				for _, item := range v {
					if s, ok := item.(string); ok {
						servers = append(servers, s)
					}
				}
				config.PrivateToPublicFlows = servers
			case []string:
				config.PrivateToPublicFlows = v
			default:
				toolsParserLog.Printf("Warning: private-to-public-flows has unsupported type %T (expected string \"allow\" or array of server IDs), ignoring", rawPtP)
			}
		}

		return config
	}

	return &GitHubToolConfig{
		ReadOnly: true, // default to read-only for security
	}
}

func parseBashTool(val any) *BashToolConfig {
	if val == nil {
		// nil is no longer supported - return nil to indicate invalid configuration
		// The compiler will handle this as a validation error
		toolsParserLog.Print("Bash tool configured with nil value (unsupported)")
		return nil
	}

	// Handle boolean values
	if boolVal, ok := val.(bool); ok {
		if boolVal {
			// bash: true means all commands allowed
			toolsParserLog.Print("Bash tool enabled with all commands allowed")
			return &BashToolConfig{}
		}
		// bash: false means explicitly disabled
		toolsParserLog.Print("Bash tool explicitly disabled")
		return &BashToolConfig{
			AllowedCommands: []string{}, // Empty slice indicates explicitly disabled
		}
	}

	// Handle array of allowed commands
	if cmdArray, ok := val.([]any); ok {
		config := &BashToolConfig{
			AllowedCommands: make([]string, 0, len(cmdArray)),
		}
		for _, item := range cmdArray {
			if str, ok := item.(string); ok {
				config.AllowedCommands = append(config.AllowedCommands, str)
			}
		}
		return config
	}

	// Invalid configuration
	return nil
}

// parsePlaywrightTool converts raw playwright tool configuration to PlaywrightToolConfig
func parsePlaywrightTool(val any) *PlaywrightToolConfig {
	if val == nil {
		toolsParserLog.Print("Playwright tool enabled with default configuration")
		return &PlaywrightToolConfig{}
	}
	toolsParserLog.Print("Parsing playwright tool configuration")

	if configMap, ok := val.(map[string]any); ok {
		// A custom mcp-servers.playwright entry (command, url, container, or type) is
		// merged into the same tools map under the "playwright" key. Don't misclassify
		// it as the built-in CLI tool: leave tools.Playwright nil so it is handled as a
		// regular custom MCP server instead.
		if hasMcp, _ := hasMCPConfig(configMap); hasMcp {
			toolsParserLog.Print("Playwright configuration has custom MCP fields; not treating as built-in CLI tool")
			return nil
		}

		config := &PlaywrightToolConfig{}

		// Handle version field - can be string or number
		switch versionNum := configMap["version"].(type) {
		case string:
			config.Version = versionNum
		case int:
			config.Version = strconv.Itoa(versionNum)
		case int64:
			config.Version = strconv.FormatInt(versionNum, 10)
		case uint:
			config.Version = strconv.FormatUint(uint64(versionNum), 10)
		case uint64:
			config.Version = strconv.FormatUint(versionNum, 10)
		case float64:
			config.Version = fmt.Sprintf("%g", versionNum)
		}

		// Handle mode field
		if mode, ok := configMap["mode"].(string); ok {
			config.Mode = mode
		}
		config.Args = parseStringSliceAny(configMap["args"], toolsParserLog)
		browsers := configMap["browsers"]
		if entries, ok := browsers.([]any); ok {
			for _, entry := range entries {
				name, ok := entry.(string)
				if !ok || normalizePlaywrightBrowser(name) == "" {
					config.browserListError = invalidPlaywrightBrowser(fmt.Sprint(entry))
					break
				}
			}
		}
		config.Browsers = parseStringSliceAny(browsers, toolsParserLog)

		return config
	}

	return &PlaywrightToolConfig{}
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
	return &EditToolConfig{explicitTrue: val == true, object: object}
}

// parseAgenticWorkflowsTool converts raw agentic-workflows tool configuration
func parseAgenticWorkflowsTool(val any) *AgenticWorkflowsToolConfig {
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
		if !isExpression(v) {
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

// parseMCPServerConfig converts raw MCP server configuration to MCPServerConfig
func parseMCPServerConfig(val any) MCPServerConfig { //nolint:largefunc // Existing custom MCP parsing remains centralized.
	config := MCPServerConfig{
		CustomFields: make(map[string]any),
	}

	// If val is nil, return empty config
	if val == nil {
		return config
	}

	// If it's not a map, store it as a custom field
	configMap, ok := val.(map[string]any)
	if !ok {
		config.CustomFields["value"] = val
		return config
	}

	fields := MapToolConfig(configMap)
	config.Command, _ = fields.GetString("command")
	config.Mode, _ = fields.GetString("mode")
	config.Type, _ = fields.GetString("type")
	config.URL, _ = fields.GetString("url")
	config.CACertFile, _ = fields.GetString("ca-cert-file")
	config.Container, _ = fields.GetString("container")
	config.Entrypoint, _ = fields.GetString("entrypoint")
	config.Env, _ = fields.GetStringMap("env")
	config.Headers, _ = fields.GetStringMap("headers")
	switch version := configMap["version"].(type) {
	case string:
		config.Version = version
	case int, int64, uint, uint64:
		config.Version = fmt.Sprint(version)
	case float64:
		config.Version = fmt.Sprintf("%.0f", version)
	}

	// Preserve extensions and non-string payloads the typed descriptor cannot represent.
	lists := map[string]*[]string{
		"args": &config.Args, "toolsets": &config.Toolsets,
		"entrypointArgs": &config.EntrypointArgs, "mounts": &config.Mounts,
	}
	for key, value := range configMap {
		if target, found := lists[key]; found {
			*target, _ = fields.GetStringArray(key)
			if items, ok := value.([]any); ok && len(items) == len(*target) {
				continue
			}
		}
		switch key {
		case "command", "mode", "type", "version", "url", "ca-cert-file", "container", "entrypoint":
			if s, ok := value.(string); ok && s != "" {
				continue
			}
		case "env":
			if env, ok := value.(map[string]any); ok && len(env) == len(config.Env) {
				continue
			}
		case "headers":
			if headers, ok := value.(map[string]any); ok && len(headers) == len(config.Headers) {
				continue
			}
		}
		config.CustomFields[key] = value
	}

	return config
}
