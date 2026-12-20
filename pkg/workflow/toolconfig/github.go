package toolconfig

import (
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/typeutil"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/githubapp"
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/github/gh-aw/pkg/workflow/slicedecode"
)

var toolsParserLog = logger.New("workflow:tools_parser")

func policyList(raw any) ([]string, string) {
	s, ok := raw.(string)
	if !ok {
		return slicedecode.ParseStringSliceAny(raw, toolsParserLog), ""
	}
	if conditions.HasExpressionMarker(s) {
		return nil, s
	}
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
	return result, ""
}

// GitHub converts raw github tool configuration to model.GitHubToolConfig
func GitHub(val any) *model.GitHubToolConfig { //nolint:largefunc // Existing GitHub tool parsing remains centralized.
	if val == nil {
		toolsParserLog.Print("GitHub tool enabled with default configuration")
		return &model.GitHubToolConfig{
			ReadOnly: true, // default to read-only for security
		}
	}

	// Handle string type (simple enable)
	if _, ok := val.(string); ok {
		toolsParserLog.Print("GitHub tool enabled with string configuration")
		return &model.GitHubToolConfig{
			ReadOnly: true, // default to read-only for security
		}
	}

	// Handle map type (detailed configuration)
	if configMap, ok := val.(map[string]any); ok {
		toolsParserLog.Print("Parsing GitHub tool detailed configuration")
		config := &model.GitHubToolConfig{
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
			if config.Extensions == nil {
				config.Extensions = make(map[string]any)
			}
			config.Extensions[key] = value
		}

		for _, field := range []string{"roles", "private-repos"} {
			if _, ok := configMap[field]; ok {
				config.UnsupportedAccessControlFields = append(config.UnsupportedAccessControlFields, field)
			}
		}

		if allowedSetting, ok := configMap["allowed"]; ok {
			allowedTools, limits := GitHubAllowedToolsAndLimits(allowedSetting)
			config.ToolCallLimits = limits
			config.Allowed = make(model.GitHubAllowedTools, 0, len(allowedTools))
			for _, toolName := range allowedTools {
				config.Allowed = append(config.Allowed, model.GitHubToolName(toolName))
			}
		}

		if mode, ok := configMap["mode"].(string); ok {
			config.Mode = model.GitHubMCPMode(mode)
		}
		if mcpType, ok := configMap["type"].(string); ok {
			config.Type = mcpType
		}

		if version := configMap["version"]; version != nil {
			config.Version = fmt.Sprint(version)
		}
		config.Args = slicedecode.ParseStringSliceAny(configMap["args"], toolsParserLog)
		config.Mounts = slicedecode.ParseStringSliceAny(configMap["mounts"], toolsParserLog)
		if features, ok := configMap["features"].(string); ok {
			config.Features = &features
		}
		if proxy, ok := configMap["integrity-proxy"].(bool); ok {
			config.IntegrityProxy = &proxy
		}

		if readOnly, ok := configMap["read-only"].(bool); ok {
			config.ReadOnly = readOnly
		} else if mcp, _ := model.HasMCPConfig(configMap); mcp {
			// A custom server shadowing GitHub must not inherit built-in properties.
			config.OmitReadOnly = true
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
			toolsets, config.SingularToolset = configMap["toolset"]
		}
		if name, ok := toolsets.(string); ok {
			config.Toolset = model.GitHubToolsets{model.GitHubToolset(name)}
		} else if names := slicedecode.ParseStringSliceAny(toolsets, toolsParserLog); names != nil {
			config.Toolset = make(model.GitHubToolsets, 0, len(names))
			for _, name := range names {
				config.Toolset = append(config.Toolset, model.GitHubToolset(name))
			}
		}
		if lockdown, ok := configMap["lockdown"].(bool); ok {
			config.Lockdown = lockdown
			config.LockdownSet = true
		}

		// Parse app configuration for GitHub App token minting
		config.TokenBroker = SectionTokenBrokerEnabled(configMap)
		if rawApp, exists := configMap["github-app"]; exists {
			if appMap, ok := rawApp.(map[string]any); ok {
				config.GitHubApp = githubapp.Parse(appMap)
			}
		}

		// Parse guard policy fields directly under github.
		if _, ok := configMap["repos"]; ok {
			config.ReposParseErr = parser.ErrRemovedGitHubRepos
		} else if allowedRepos, ok := configMap["allowed-repos"]; ok {
			if _, scalar := allowedRepos.(string); scalar {
				config.ScalarRepos = true
			}
			config.AllowedRepos, config.ReposParseErr = model.ParseGitHubReposScope(allowedRepos)
			if config.ReposParseErr != nil {
				config.ReposParseErr = fmt.Errorf("github.allowed-repos: %w", config.ReposParseErr)
			}
		}

		if integrity, ok := configMap["min-integrity"].(string); ok {
			config.MinIntegrity = model.GitHubIntegrityLevel(integrity)
		}
		config.BlockedUsers, config.BlockedUsersExpr = policyList(configMap["blocked-users"])
		config.ApprovalLabels, config.ApprovalLabelsExpr = policyList(configMap["approval-labels"])
		config.TrustedUsers, config.TrustedUsersExpr = policyList(configMap["trusted-users"])

		// Parse reaction-based integrity fields (requires integrity-reactions feature flag + MCPG >= v0.2.18)
		config.EndorsementReactions = slicedecode.ParseStringSliceAny(configMap["endorsement-reactions"], toolsParserLog)
		config.DisapprovalReactions = slicedecode.ParseStringSliceAny(configMap["disapproval-reactions"], toolsParserLog)
		if disapprovalIntegrity, ok := configMap["disapproval-integrity"].(string); ok {
			config.DisapprovalIntegrity = model.GitHubIntegrityLevel(disapprovalIntegrity)
		}
		if endorserMinIntegrity, ok := configMap["endorser-min-integrity"].(string); ok {
			config.EndorserMinIntegrity = model.GitHubIntegrityLevel(endorserMinIntegrity)
		}

		// Parse private-to-public-flows: accepts "allow" (string) or []string of server IDs.
		if rawPtP, ok := configMap["private-to-public-flows"]; ok {
			switch v := rawPtP.(type) {
			case string:
				// "allow" is the only valid string value
				config.PrivateToPublicFlows = v
			case []any, []string:
				config.PrivateToPublicFlows = slicedecode.ParseStringSliceAny(v, toolsParserLog)
			default:
				toolsParserLog.Printf("Warning: private-to-public-flows has unsupported type %T (expected string \"allow\" or array of server IDs), ignoring", rawPtP)
			}
		}

		return config
	}

	return &model.GitHubToolConfig{
		ReadOnly: true, // default to read-only for security
	}
}

// GitHubAllowedToolsAndLimits parses tools.github.allowed entries.
// Supports string entries and object entries:
// {name: "tool_name", max-calls: 1}.
func GitHubAllowedToolsAndLimits(allowedSetting any) ([]string, map[string]int) {
	allowedItems, ok := allowedSetting.([]any)
	if !ok {
		return slicedecode.ParseStringSliceAny(allowedSetting, nil), nil
	}

	allowedTools := make([]string, 0)
	toolCallLimits := make(map[string]int)

	for _, item := range allowedItems {
		switch entry := item.(type) {
		case string:
			toolName := strings.TrimSpace(entry)
			if toolName == "" {
				continue
			}
			allowedTools = append(allowedTools, toolName)
		case map[string]any:
			toolName, ok := entry["name"].(string)
			toolName = strings.TrimSpace(toolName)
			if !ok || toolName == "" {
				continue
			}
			allowedTools = append(allowedTools, toolName)
			if maxCalls, hasMax := entry["max-calls"]; hasMax {
				if max, ok := typeutil.ParseIntValue(maxCalls); ok && max > 0 {
					toolCallLimits[toolName] = max
				}
			}
		}
	}

	if len(toolCallLimits) == 0 {
		return allowedTools, nil
	}
	return allowedTools, toolCallLimits
}

// SectionTokenBrokerEnabled reports whether a section requests the token broker.
func SectionTokenBrokerEnabled(config map[string]any) bool {
	value, present := config["token-broker"]
	return present && (value == nil || value == true)
}
