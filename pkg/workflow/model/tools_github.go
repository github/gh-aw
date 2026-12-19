package model

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/setutil"
	"github.com/github/gh-aw/pkg/workflow/githubapp"
)

// ActionFriendlyGitHubToolsets defines the default toolsets that work with GitHub Actions tokens.
// This excludes "users" toolset because GitHub Actions tokens do not support user operations.
// Use this when the workflow will run in GitHub Actions with GITHUB_TOKEN.
var ActionFriendlyGitHubToolsets = []string{"context", "repos", "issues", "pull_requests"}

var githubConfigLog = logger.New("workflow:mcp_github_config")

// ExpandDefaultToolset expands "default" and "action-friendly" keywords to individual toolsets.
// This ensures that "default" and "action-friendly" in the source expand to action-friendly toolsets
// (excluding "users" which GitHub Actions tokens don't support).
func ExpandDefaultToolset(toolsetsStr string) string {
	if toolsetsStr == "" {
		return strings.Join(ActionFriendlyGitHubToolsets, ",")
	}

	// Split by comma and check if "default" or "action-friendly" is present
	toolsets := strings.Split(toolsetsStr, ",")
	var result []string
	seenToolsets := make(map[string]struct {
	})

	for _, toolset := range toolsets {
		toolset = strings.TrimSpace(toolset)
		if toolset == "" {
			continue
		}

		if toolset == "default" || toolset == "action-friendly" {
			githubConfigLog.Printf("Expanding %q keyword to action-friendly toolsets", toolset)
			// Expand "default" or "action-friendly" to action-friendly toolsets (excludes "users")
			for _, dt := range ActionFriendlyGitHubToolsets {
				if !setutil.Contains(seenToolsets, dt) {
					result = append(result, dt)
					seenToolsets[dt] = struct {
					}{}
				}
			}
		} else {
			// Keep other toolsets as-is (including "all", individual toolsets, etc.)
			if !setutil.Contains(seenToolsets, toolset) {
				result = append(result, toolset)
				seenToolsets[toolset] = struct {
				}{}
			}
		}
	}

	return strings.Join(result, ",")
}

// GetToolsets implements ValidatableTool for GitHubToolConfig
func (g *GitHubToolConfig) GetToolsets() string {
	if g == nil {
		// Should not happen - ValidatePermissions checks for nil before calling this
		return ""
	}
	// Convert toolset array to comma-separated string
	// If empty, expandDefaultToolset will apply defaults
	toolsetsStr := strings.Join(g.Toolset.ToStringSlice(), ",")
	return ExpandDefaultToolset(toolsetsStr)
}

// IsReadOnly implements ValidatableTool for GitHubToolConfig.
// The GitHub MCP server always operates in read-only mode.
func (g *GitHubToolConfig) IsReadOnly() bool {
	return true
}

// GitHubAppConfig holds configuration for GitHub App-based token minting.
type GitHubAppConfig = githubapp.Config

func (g *GitHubToolConfig) EnsureIssueRead() {
	// An omitted list already exposes all read tools.
	if g.Allowed != nil && !slices.Contains(g.Allowed, "*") && !slices.Contains(g.Allowed, "issue_read") {
		g.Allowed = append(g.Allowed, "issue_read")
	}
	if g.Toolset == nil || g.SingularToolset {
		return
	}
	for _, name := range g.Toolset {
		switch name {
		case "issues", "all", "default", "action-friendly":
			return
		}
	}
	g.Toolset = append(g.Toolset, "issues")
}

// Legacy engine and gateway readers use YAML-shaped lists and distinguish
// omitted settings (notably lockdown and allowlists) from explicit zero values.
func (g *GitHubToolConfig) ToMap() map[string]any {
	if g == nil {
		return nil
	}
	result := make(map[string]any)
	if !g.OmitReadOnly {
		result["read-only"] = g.ReadOnly
	}
	copyToolValues(result, g.Extensions)
	for key, value := range map[string]string{
		"mode": string(g.Mode), "type": g.Type, "version": g.Version,
		"github-token": g.GitHubToken, "min-integrity": string(g.MinIntegrity),
		"disapproval-integrity": string(g.DisapprovalIntegrity), "endorser-min-integrity": string(g.EndorserMinIntegrity),
		"blocked-users": g.BlockedUsersExpr, "trusted-users": g.TrustedUsersExpr, "approval-labels": g.ApprovalLabelsExpr,
	} {
		if value != "" {
			result[key] = value
		}
	}
	for key, values := range map[string][]string{
		"args": g.Args, "mounts": g.Mounts, "blocked-users": g.BlockedUsers,
		"trusted-users": g.TrustedUsers, "approval-labels": g.ApprovalLabels,
		"endorsement-reactions": g.EndorsementReactions, "disapproval-reactions": g.DisapprovalReactions,
	} {
		if values != nil {
			result[key] = ToAnySlice(values)
		}
	}
	if g.Allowed != nil {
		allowed := make([]any, 0, len(g.Allowed))
		for _, tool := range g.Allowed {
			name := string(tool)
			if limit, ok := g.ToolCallLimits[name]; ok {
				allowed = append(allowed, map[string]any{"name": name, "max-calls": limit})
			} else {
				allowed = append(allowed, name)
			}
		}
		result["allowed"] = allowed
	}
	if g.Toolset != nil {
		key := "toolsets"
		if g.SingularToolset {
			key = "toolset"
		}
		result[key] = ToAnySlice(g.Toolset.ToStringSlice())
	}
	if g.Lockdown || g.LockdownSet {
		result["lockdown"] = g.Lockdown
	}
	if g.IntegrityProxy != nil {
		result["integrity-proxy"] = *g.IntegrityProxy
	}
	if g.Features != nil {
		result["features"] = *g.Features
	}
	if g.TokenBroker {
		result["token-broker"] = true
	}
	if g.GitHubApp != nil {
		result["github-app"] = githubAppMap(g.GitHubApp)
	}
	if g.AllowedRepos != nil {
		if g.ScalarRepos && len(g.AllowedRepos) == 1 {
			result["allowed-repos"] = g.AllowedRepos[0]
		} else {
			result["allowed-repos"] = ToAnySlice(g.AllowedRepos)
		}
	}
	if g.PrivateToPublicFlows != nil {
		result["private-to-public-flows"] = g.PrivateToPublicFlows
		if servers, ok := g.PrivateToPublicFlows.([]string); ok {
			result["private-to-public-flows"] = ToAnySlice(servers)
		}
	}
	return result
}

// GitHubToolName represents a GitHub tool name (e.g., "issue_read", "create_issue")
type GitHubToolName string

// GitHubAllowedTools is a slice of GitHub tool names
type GitHubAllowedTools []GitHubToolName

// ToStringSlice converts GitHubAllowedTools to []string
func (g GitHubAllowedTools) ToStringSlice() []string {
	result := make([]string, 0, len(g))
	for _, tool := range g {
		result = append(result, string(tool))
	}
	return result
}

// GitHubToolset represents a GitHub toolset name (e.g., "default", "repos", "issues")
type GitHubToolset string

// GitHubToolsets is a slice of GitHub toolset names
type GitHubToolsets []GitHubToolset

// ToStringSlice converts GitHubToolsets to []string
func (g GitHubToolsets) ToStringSlice() []string {
	result := make([]string, 0, len(g))
	for _, toolset := range g {
		result = append(result, string(toolset))
	}
	return result
}

// GitHubMCPMode represents the MCP transport/deployment mode for the GitHub tool.
type GitHubMCPMode string

// GitHubIntegrityLevel represents the minimum integrity level required for repository access
type GitHubIntegrityLevel string

// GitHubReposScope represents the repository scope for guard policy enforcement
// Can be one of: "all", "public", or an array of repository patterns
type GitHubReposScope []string

func ParseGitHubReposScope(value any) (GitHubReposScope, error) {
	switch repos := value.(type) {
	case string:
		return GitHubReposScope{repos}, nil
	case []string:
		return GitHubReposScope(repos), nil
	case []any:
		result := make(GitHubReposScope, 0, len(repos))
		for _, repo := range repos {
			value, ok := repo.(string)
			if !ok {
				return nil, fmt.Errorf("repository scope entries must be strings, got %T", repo)
			}
			result = append(result, value)
		}
		return result, nil
	default:
		return nil, fmt.Errorf("repository scope must be a string or array of strings, got %T. Example: allowed-repos: all", value)
	}
}

// UnmarshalYAML normalizes scalar and array repository scopes to a string slice.
func (s *GitHubReposScope) UnmarshalYAML(unmarshal func(any) error) error {
	var value any
	if err := unmarshal(&value); err != nil {
		return err
	}
	scope, err := ParseGitHubReposScope(value)
	if err != nil {
		return err
	}
	*s = scope
	return nil
}

// UnmarshalJSON normalizes scalar and array repository scopes to a string slice.
func (s *GitHubReposScope) UnmarshalJSON(data []byte) error {
	var value any
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	scope, err := ParseGitHubReposScope(value)
	if err != nil {
		return err
	}
	*s = scope
	return nil
}

// GitHubToolConfig represents the configuration for the GitHub tool
// Can be nil (enabled with defaults), string, or an object with specific settings
type GitHubToolConfig struct {
	Extensions      map[string]any     `json:"-" yaml:"-"`
	ToolCallLimits  map[string]int     `json:"-" yaml:"-"`
	OmitReadOnly    bool               `json:"-" yaml:"-"`
	Allowed         GitHubAllowedTools `yaml:"allowed,omitempty"`
	Mode            GitHubMCPMode      `yaml:"mode,omitempty"`
	Type            string             `yaml:"type,omitempty"`
	Version         string             `yaml:"version,omitempty"`
	Args            []string           `yaml:"args,omitempty"`
	ReadOnly        bool               `yaml:"read-only,omitempty"`
	GitHubToken     string             `yaml:"github-token,omitempty"`
	Toolset         GitHubToolsets     `yaml:"toolsets,omitempty"`
	Lockdown        bool               `yaml:"lockdown,omitempty"`
	LockdownSet     bool               `json:"-" yaml:"-"`
	SingularToolset bool               `json:"-" yaml:"-"`
	IntegrityProxy  *bool              `yaml:"integrity-proxy,omitempty"`
	Mounts          []string           `yaml:"mounts,omitempty"`
	Features        *string            `yaml:"features,omitempty"`
	GitHubApp       *GitHubAppConfig   `yaml:"github-app,omitempty"` // GitHub App configuration for token minting
	TokenBroker     bool               `yaml:"token-broker,omitempty" json:"token-broker,omitempty"`

	// Guard policy fields (flat syntax under github:)
	// AllowedRepos defines the access scope for policy enforcement.
	// Supports: "all", "public", or an array of patterns ["owner/repo", "owner/*"] (lowercase)
	AllowedRepos                   GitHubReposScope `yaml:"allowed-repos,omitempty"`
	ScalarRepos                    bool             `json:"-" yaml:"-"`
	ReposParseErr                  error            `json:"-" yaml:"-"`
	UnsupportedAccessControlFields []string         `json:"-" yaml:"-"`
	// MinIntegrity defines the minimum integrity level required: "none", "unapproved", "approved", "merged"
	MinIntegrity GitHubIntegrityLevel `yaml:"min-integrity,omitempty"`
	// BlockedUsers is an optional list of GitHub usernames whose content is unconditionally blocked.
	// Items from these users receive "blocked" integrity (below "none") and are always denied.
	BlockedUsers []string `yaml:"blocked-users,omitempty"`
	// BlockedUsersExpr holds a GitHub Actions expression (e.g. "${{ vars.BLOCKED_USERS }}") that
	// resolves at runtime to a comma- or newline-separated list of blocked usernames.
	// Set when the blocked-users field is a string expression rather than a literal array.
	BlockedUsersExpr string `yaml:"-"`
	// TrustedUsers is an optional list of GitHub usernames whose content is elevated to "approved"
	// integrity regardless of author_association. Takes precedence over min-integrity checks but
	// not over blocked-users. Requires min-integrity to be set.
	TrustedUsers []string `yaml:"trusted-users,omitempty"`
	// TrustedUsersExpr holds a GitHub Actions expression (e.g. "${{ vars.TRUSTED_USERS }}") that
	// resolves at runtime to a comma- or newline-separated list of trusted usernames.
	// Set when the trusted-users field is a string expression rather than a literal array.
	TrustedUsersExpr string `yaml:"-"`
	// ApprovalLabels is an optional list of GitHub label names that promote a content item's
	// effective integrity to "approved" when present. Does not override BlockedUsers.
	ApprovalLabels []string `yaml:"approval-labels,omitempty"`
	// ApprovalLabelsExpr holds a GitHub Actions expression (e.g. "${{ vars.APPROVAL_LABELS }}") that
	// resolves at runtime to a comma- or newline-separated list of approval label names.
	// Set when the approval-labels field is a string expression rather than a literal array.
	ApprovalLabelsExpr string `yaml:"-"`
	// EndorsementReactions is an optional list of GitHub reaction types that promote content
	// integrity to "approved" when added by maintainers. Only enforced in proxy mode (DIFC/CLI proxy);
	// ignored in MCP gateway mode. Requires integrity-reactions feature flag and MCPG >= v0.2.18.
	// When the feature flag is enabled and this field is not set, defaults to ["THUMBS_UP", "HEART"].
	// Valid values: THUMBS_UP, THUMBS_DOWN, HEART, HOORAY, CONFUSED, ROCKET, EYES, LAUGH
	EndorsementReactions []string `yaml:"endorsement-reactions,omitempty"`
	// DisapprovalReactions is an optional list of GitHub reaction types that demote content
	// integrity when added by maintainers. Only enforced in proxy mode (DIFC/CLI proxy);
	// ignored in MCP gateway mode. Requires integrity-reactions feature flag and MCPG >= v0.2.18.
	// When the feature flag is enabled and this field is not set, defaults to ["THUMBS_DOWN", "CONFUSED"].
	// Valid values: THUMBS_UP, THUMBS_DOWN, HEART, HOORAY, CONFUSED, ROCKET, EYES, LAUGH
	DisapprovalReactions []string `yaml:"disapproval-reactions,omitempty"`
	// DisapprovalIntegrity is the integrity level assigned when a disapproval reaction is present.
	// Optional, defaults to "none". Requires integrity-reactions feature flag and MCPG >= v0.2.18.
	// Valid values: "none", "unapproved", "approved", "merged"
	DisapprovalIntegrity GitHubIntegrityLevel `yaml:"disapproval-integrity,omitempty"`
	// EndorserMinIntegrity is the minimum integrity level required for an endorser (reactor) to
	// promote content. Optional, defaults to "approved". Requires integrity-reactions feature flag
	// and MCPG >= v0.2.18.
	// Valid values: "approved", "unapproved", "merged"
	EndorserMinIntegrity GitHubIntegrityLevel `yaml:"endorser-min-integrity,omitempty"`
	// PrivateToPublicFlows opts out of cross-visibility protections for private→public data flows.
	// Accepts either the string "allow" (blanket opt-out) or a []string of MCP server IDs
	// (selective exemption for those servers only).
	//   - "allow" → compiler emits gateway.forcePublicRepos: false; rejected in strict mode.
	//   - []string → compiler emits gateway.sinkVisibilityExemptServers with the listed IDs.
	// See MCP Gateway Specification Section 10.9.
	PrivateToPublicFlows any `yaml:"-"`
}

func githubAppMap(app *GitHubAppConfig) map[string]any {
	result := map[string]any{"client-id": app.AppID}
	if app.WorkloadFederation {
		result["workload-federation"] = true
	} else {
		result["private-key"] = app.PrivateKey
	}
	if app.IgnoreIfMissing {
		result["ignore-if-missing"] = true
	}
	if app.Owner != "" {
		result["owner"] = app.Owner
	}
	if len(app.Repositories) > 0 {
		result["repositories"] = ToAnySlice(app.Repositories)
	}
	if len(app.Permissions) > 0 {
		result["permissions"] = stringMapValues(app.Permissions)
	}
	return result
}
