package model

import (
	"encoding/json"

	"github.com/github/gh-aw/pkg/actionpins"
	"github.com/github/gh-aw/pkg/logger"
)

// ActionYAMLInput is defined in pkg/actionpins; aliased here so all files in
// pkg/workflow (action_cache.go, safe_outputs_actions.go, …) can reference
// the type without an explicit import.
type ActionYAMLInput = actionpins.ActionYAMLInput

// AddCommentsConfig holds configuration for creating GitHub issue/PR comments from agent output
type AddCommentsConfig struct {
	BaseSafeOutputConfig   `yaml:",inline"`
	SafeOutputFilterConfig `yaml:",inline"`
	MaxLinks               int      `yaml:"max-links,omitempty"`                 // Maximum URLs in agent content (default: 50); generated metadata is excluded
	CollapseData           *bool    `yaml:"collapse-data,omitempty"`             // Render structured data in a collapsed details block instead of visible JSON
	Target                 string   `yaml:"target,omitempty"`                    // Target for comments: "triggering" (default), "*" (any issue), or explicit issue number
	TargetRepoSlug         string   `yaml:"target-repo,omitempty"`               // Target repository in format "owner/repo" for cross-repository comments
	AllowedRepos           []string `yaml:"allowed-repos,omitempty"`             // List of additional repositories that comments can be added to (additionally to the target-repo)
	AllowedCommentIDs      []string `yaml:"allows-comment-ids,omitempty"`        // Trusted allowlist of issue/PR comment IDs the agent may update when target is "*"
	HideOlderComments      *string  `yaml:"hide-older-comments,omitempty"`       // When true, minimizes/hides all previous comments from the same workflow before creating the new comment
	ReplaceOlderComments   *string  `yaml:"replace-older-comments,omitempty"`    // When true, updates the newest matching issue or PR comment instead of creating one
	HideOlderCommentsMatch []string `yaml:"hide-older-comments-match,omitempty"` // Internal list populated from hide-older-comments.match and passed to the JS handler as exact workflow ID matches
	AllowedReasons         []string `yaml:"allowed-reasons,omitempty"`           // List of allowed reasons for hiding older comments (default: all reasons allowed)
	Issues                 *bool    `yaml:"issues,omitempty"`                    // When false, excludes issues:write permission and issues from event condition. Default (nil or true) includes issues:write.
	PullRequests           *bool    `yaml:"pull-requests,omitempty"`             // When false, excludes pull-requests:write permission and PRs from event condition. Default (nil or true) includes pull-requests:write.
	Discussions            *bool    `yaml:"discussions,omitempty"`               // When true, includes discussions:write permission. Default (nil or false) excludes discussions:write.
}

// AddLabelsConfig holds configuration for adding labels to issues/PRs from agent output
type AddLabelsConfig struct {
	BaseSafeOutputConfig       `yaml:",inline"`
	SafeOutputTargetConfig     `yaml:",inline"`
	SafeOutputFilterConfig     `yaml:",inline"`
	SafeOutputAllowBlockConfig `yaml:",inline"`
	MaxLabels                  *string        `yaml:"max-labels,omitempty"`        // Maximum labels per add_labels call (default: 10).
	Issues                     *bool          `yaml:"issues,omitempty"`            // When false, excludes issues:write permission. Default (nil or true) includes issues:write.
	PullRequests               *bool          `yaml:"pull-requests,omitempty"`     // When false, excludes pull-requests:write permission. Default (nil or true) includes pull-requests:write.
	CreateIfMissing            *bool          `yaml:"create-if-missing,omitempty"` // When true, automatically creates labels that don't already exist in the target repository. Default (nil or false) does not create missing labels.
	ItemSchema                 map[string]any `yaml:"item-schema,omitempty"`
}

// AddReviewerConfig holds configuration for adding reviewers to PRs from agent output
type AddReviewerConfig struct {
	BaseSafeOutputConfig   `yaml:",inline"`
	SafeOutputTargetConfig `yaml:",inline"`
	SafeOutputFilterConfig `yaml:",inline"`
	AllowedReviewers       []string `yaml:"allowed-reviewers,omitempty"`      // Allowed reviewer usernames (preferred)
	AllowedTeamReviewers   []string `yaml:"allowed-team-reviewers,omitempty"` // Allowed team reviewer slugs (preferred)
	Reviewers              []string `yaml:"reviewers,omitempty"`              // Deprecated: use allowed-reviewers
	TeamReviewers          []string `yaml:"team-reviewers,omitempty"`         // Deprecated: use allowed-team-reviewers
}

// AddSecurityAdvisoryCommentConfig enables comments on advisories in the workflow repository.
type AddSecurityAdvisoryCommentConfig struct {
	BaseSafeOutputConfig `yaml:",inline"`
}

// ApproveWorkflowRunConfig holds configuration for approving workflow runs awaiting required approval.
type ApproveWorkflowRunConfig struct {
	BaseSafeOutputConfig  `yaml:",inline"`
	AllowedRepos          []string `yaml:"allowed-repos,omitempty"`
	Comment               bool     `yaml:"comment,omitempty"`
	AllowedPullRequests   []string `yaml:"allowed-pull-requests,omitempty"`
	AllowedWorkflows      []string `yaml:"allowed-workflows,omitempty"`
	ProtectedFilesExclude []string `yaml:"-"`
}

// AssignMilestoneConfig holds configuration for assigning milestones to issues from agent output
type AssignMilestoneConfig struct {
	BaseSafeOutputConfig   `yaml:",inline"`
	SafeOutputTargetConfig `yaml:",inline"`
	SafeOutputFilterConfig `yaml:",inline"`
	Allowed                []string `yaml:"allowed,omitempty"`     // Optional list of allowed milestone titles or IDs
	AutoCreate             bool     `yaml:"auto_create,omitempty"` // If true, auto-create missing milestones found in the allowed list
}

// AssignToAgentConfig holds configuration for assigning agents to issues from agent output
type AssignToAgentConfig struct {
	BaseSafeOutputConfig      `yaml:",inline"`
	SafeOutputTargetConfig    `yaml:",inline"`
	DefaultAgent              string   `yaml:"name,omitempty"`                       // Default agent to assign (e.g., "copilot")
	DefaultModel              string   `yaml:"model,omitempty"`                      // Default AI model to use (e.g., "claude-sonnet-5")
	ReasoningEffort           string   `yaml:"reasoning-effort,omitempty"`           // Optional reasoning effort
	DefaultCustomAgent        string   `yaml:"custom-agent,omitempty"`               // Default custom agent ID for custom agents
	DefaultCustomInstructions string   `yaml:"custom-instructions,omitempty"`        // Default custom instructions for the agent
	Allowed                   []string `yaml:"allowed,omitempty"`                    // Optional list of allowed agent names. If omitted, any agents are allowed.
	RequiredLabels            []string `yaml:"required-labels,omitempty"`            // Required labels that must ALL be present on the target issue or pull request
	IgnoreIfError             bool     `yaml:"ignore-if-error,omitempty"`            // If true, workflow continues when agent assignment fails
	PullRequestRepoSlug       string   `yaml:"pull-request-repo,omitempty"`          // Target repository for PR creation in format "owner/repo" (where the issue lives may differ)
	AllowedPullRequestRepos   []string `yaml:"allowed-pull-request-repos,omitempty"` // List of additional repositories that PRs can be created in (beyond pull-request-repo which is automatically allowed)
	BaseBranch                string   `yaml:"base-branch,omitempty"`                // Base branch for PR creation in target repo (defaults to target repo's default branch)
}

// AssignToUserConfig holds configuration for assigning users to issues from agent output
type AssignToUserConfig struct {
	BaseSafeOutputConfig       `yaml:",inline"`
	SafeOutputTargetConfig     `yaml:",inline"`
	SafeOutputFilterConfig     `yaml:",inline"`
	SafeOutputAllowBlockConfig `yaml:",inline"`
	UnassignFirst              *string `yaml:"unassign-first,omitempty"` // If true, unassign all current assignees before assigning new ones
}

// AutofixCodeScanningAlertConfig holds configuration for adding autofixes to code scanning alerts
type AutofixCodeScanningAlertConfig struct {
	BaseSafeOutputConfig `yaml:",inline"`
}

// CallWorkflowConfig holds configuration for calling workflows via workflow_call chaining.
// Unlike dispatch-workflow (which uses the GitHub Actions API at runtime), call-workflow
// generates static conditional `uses:` jobs at compile time. The agent selects which
// worker to activate at runtime; the compiler validates and wires up all fan-out jobs.
type CallWorkflowConfig struct {
	BaseSafeOutputConfig `yaml:",inline"`
	Workflows            []string          `yaml:"workflows,omitempty"`      // List of workflow names (without .md extension) to allow calling
	WorkflowFiles        map[string]string `yaml:"workflow_files,omitempty"` // Map of workflow name to file path (relative, e.g. ./.github/workflows/x.lock.yml) - populated at compile time
}

// CloseEntityConfig holds the configuration for a close entity operation
type CloseEntityConfig struct {
	BaseSafeOutputConfig             `yaml:",inline"`
	SafeOutputTargetConfig           `yaml:",inline"`
	SafeOutputFilterConfig           `yaml:",inline"`
	SafeOutputDiscussionFilterConfig `yaml:",inline"` // Only used for discussions
	StateReason                      string           `yaml:"state-reason,omitempty"`         // Only used for issues. Scalar: fixed reason. Mutually exclusive with AllowedStateReason.
	AllowedStateReason               []string         `yaml:"allowed-state-reason,omitempty"` // Only used for issues. List: agent selects from this subset.
	AllowBody                        *bool            `yaml:"allow-body,omitempty"`           // If false, any body provided by the agent is dropped with a warning; close proceeds without a comment
}

// Type aliases for backward compatibility
type CloseIssuesConfig = CloseEntityConfig

type ClosePullRequestsConfig = CloseEntityConfig

type CloseDiscussionsConfig = CloseEntityConfig

// CreateAgentSessionConfig holds configuration for creating GitHub Copilot coding agent sessions from agent output
type CreateAgentSessionConfig struct {
	BaseSafeOutputConfig `yaml:",inline"`
	Base                 string   `yaml:"base,omitempty"`          // Base branch for the pull request
	TargetRepoSlug       string   `yaml:"target-repo,omitempty"`   // Target repository in format "owner/repo" for cross-repository agent sessions
	AllowedRepos         []string `yaml:"allowed-repos,omitempty"` // List of additional repositories that agent sessions can be created in (additionally to the target-repo)
}

// CreateCheckRunOutputConfig holds optional static defaults for the check run output fields
type CreateCheckRunOutputConfig struct {
	Title   string `yaml:"title,omitempty"`   // Optional fallback title (max 256 chars)
	Summary string `yaml:"summary,omitempty"` // Optional fallback summary (max 65535 chars)
}

// CreatePullRequestArtifactConfig limits publication to pull requests in this repository.
type CreatePullRequestArtifactConfig struct {
	BaseSafeOutputConfig   `yaml:",inline"`
	Target                 string   `yaml:"target,omitempty"`
	AllowedTypes           []string `yaml:"allowed-types,omitempty"`
	AllowedExtensions      []string `yaml:"allowed-extensions,omitempty"`
	MaxSize                int      `yaml:"max-size,omitempty"`
	MaxAttachments         int      `yaml:"max-attachments"`
	MaxAttachmentsSize     int      `yaml:"max-attachments-size,omitempty"`
	ArtifactSizeParseError error    `json:"-" yaml:"-"`
}

// CreateCheckRunConfig holds configuration for creating GitHub Check Runs from agent output
type CreateCheckRunConfig struct {
	BaseSafeOutputConfig `yaml:",inline"`
	Target               string                      `yaml:"target,omitempty"` // Target pull request for check run attachment: "triggering", "*", or explicit PR number
	Name                 string                      `yaml:"name,omitempty"`   // Check run name shown in the GitHub Checks UI
	Output               *CreateCheckRunOutputConfig `yaml:"output,omitempty"` // Optional static output defaults
}

// CreateCodeScanningAlertsConfig holds configuration for creating repository security advisories (SARIF format) from agent output
type CreateCodeScanningAlertsConfig struct {
	BaseSafeOutputConfig `yaml:",inline"`
	Driver               string   `yaml:"driver,omitempty"`        // Driver name for SARIF tool.driver.name field (default: "GitHub Agentic Workflows Security Scanner")
	TargetRef            string   `yaml:"target-ref,omitempty"`    // Trusted queue SARIF reference, independently resolved to the immutable worker revision
	TargetRepoSlug       string   `yaml:"target-repo,omitempty"`   // Target repository in format "owner/repo" for cross-repository code scanning alert creation
	AllowedRepos         []string `yaml:"allowed-repos,omitempty"` // List of additional repositories in format "owner/repo" that code scanning alerts can be created in
}

// CreateDiscussionsConfig holds configuration for creating GitHub discussions from agent output
type CreateDiscussionsConfig struct {
	BaseSafeOutputConfig          `yaml:",inline"`
	SafeOutputAllowedLabelsConfig `yaml:",inline"`
	TitlePrefix                   string           `yaml:"title-prefix,omitempty"`
	Category                      string           `yaml:"category,omitempty"`        // Discussion category ID or name
	MinBodyLength                 int              `yaml:"min-body-length,omitempty"` // Minimum required discussion body length before footer/markers
	Labels                        []string         `yaml:"labels,omitempty"`          // Labels to attach to discussions and match when closing older ones
	TargetRepoSlug                string           `yaml:"target-repo,omitempty"`     // Target repository in format "owner/repo" for cross-repository discussions
	AllowedRepos                  []string         `yaml:"allowed-repos,omitempty"`   // List of additional repositories that discussions can be created in
	CloseOlderConfig              `yaml:",inline"` // Shared close-older settings; Enabled is sourced from close-older-discussions.
	RequiredCategory              string           `yaml:"required-category,omitempty"` // Required category for matching when close-older-discussions is enabled
	Expires                       int              `yaml:"expires,omitempty"`           // Hours until the discussion expires and should be automatically closed
	FallbackToIssue               *bool            `yaml:"fallback-to-issue,omitempty"` // When true (default), fallback to create-issue if discussion creation fails due to permissions.
}

// CloseOlderConfig holds shared close-older settings across create entity handlers.
type CloseOlderConfig struct {
	// Enabled is intentionally not a YAML field (yaml:"-"): it must not be settable
	// directly from workflow frontmatter. It is populated after unmarshaling via
	// closeOlderEnabledFromConfigData, keeping each entity's canonical key
	// (e.g. close-older-issues) as the sole public YAML surface.
	Enabled *string `yaml:"-"`
	Key     string  `yaml:"close-older-key,omitempty"` // Optional explicit deduplication key for close-older matching. When set, uses gh-aw-close-key marker instead of workflow-id markers.
}

const defaultMaxIssueArtifacts = 10

// DefaultMaxCreatePullRequestArtifacts disables inline pull request artifacts
// unless create-pull-request explicitly opts in.
const DefaultMaxCreatePullRequestArtifacts = 0

const DefaultMaxIssueArtifactSize = 1024 * 1024

// CreateIssuesConfig holds configuration for creating GitHub issues from agent output
type CreateIssuesConfig struct {
	BaseSafeOutputConfig          `yaml:",inline"`
	SafeOutputAllowedLabelsConfig `yaml:",inline"`
	TitlePrefix                   string                `yaml:"title-prefix,omitempty"`
	RequireTemporaryID            bool                  `yaml:"require-temporary-id,omitempty"` // When true, create_issue tool calls must include temporary_id.
	Labels                        []string              `yaml:"labels,omitempty"`
	Draft                         *bool                 `yaml:"draft,omitempty"`
	PlanningStatus                any                   `yaml:"planning-status,omitempty"`
	AllowedStatuses               []any                 `yaml:"allowed-statuses,omitempty"`
	AllowedFields                 []string              `yaml:"allowed-fields,omitempty"`          // Optional list of allowed issue field names. If omitted or empty, any issue fields are allowed. Use ["*"] to explicitly allow all.
	MaxIssueArtifacts             *int                  `yaml:"max-issue-artifacts,omitempty"`     // Maximum artifacts per issue; non-positive values disable attachments.
	MaxIssueArtifactSize          *int                  `yaml:"max-issue-artifact-size,omitempty"` // Maximum UTF-8 bytes per artifact body.
	Assignees                     []string              `yaml:"assignees,omitempty"`               // List of users/bots to assign the issue to
	DeduplicateByTitle            *TemplatableBoolOrInt `yaml:"deduplicate-by-title,omitempty"`    // When true or 0, deduplicate by exact title match. When set to a positive integer N, also allow fuzzy matches up to edit distance N. When false or omitted, disable title-based deduplication. Accepts GitHub Actions expressions.
	DeduplicateByLabels           []string              `yaml:"deduplicate-by-labels,omitempty"`
	TargetRepoSlug                string                `yaml:"target-repo,omitempty"`   // Target repository in format "owner/repo" for cross-repository issues
	AllowedRepos                  []string              `yaml:"allowed-repos,omitempty"` // List of additional repositories that issues can be created in
	CloseOlderConfig              `yaml:",inline"`      // Shared close-older settings; Enabled is sourced from close-older-issues.
	GroupByDay                    *string               `yaml:"group-by-day,omitempty"` // When true, if an open issue was already created today (UTC), post new content as a comment on it instead of creating a duplicate. Works best with close-older-issues: true.
	Expires                       int                   `yaml:"expires,omitempty"`      // Hours until the issue expires and should be automatically closed
	Group                         *string               `yaml:"group,omitempty"`        // If true, group issues as sub-issues under a parent issue (workflow ID is used as group identifier)
	ArtifactSizeParseError        error                 `json:"-" yaml:"-"`
}

// EffectiveMaxArtifacts returns the per-pull-request artifact limit; 0 disables artifacts.
func (c *CreatePullRequestsConfig) EffectiveMaxArtifacts() int {
	if c == nil || c.MaxArtifacts == nil {
		return DefaultMaxCreatePullRequestArtifacts
	}
	return max(*c.MaxArtifacts, 0)
}

func (c *CreateIssuesConfig) EffectiveMaxIssueArtifacts() int {
	if c.MaxIssueArtifacts == nil {
		return defaultMaxIssueArtifacts
	}
	return *c.MaxIssueArtifacts
}

func (c *CreateIssuesConfig) EffectiveMaxIssueArtifactSize() int {
	if c.MaxIssueArtifactSize == nil {
		return DefaultMaxIssueArtifactSize
	}
	return *c.MaxIssueArtifactSize
}

// CreateIssueArtifactConfig configures attaching a new artifact to an existing issue.
type CreateIssueArtifactConfig struct {
	BaseSafeOutputConfig   `yaml:",inline"`
	SafeOutputTargetConfig `yaml:",inline"`
	MaxSize                int      `yaml:"max-size,omitempty"`
	AllowedTypes           []string `yaml:"allowed-types,omitempty"`
	ArtifactSizeParseError error    `json:"-" yaml:"-"`
}

// CreatePullRequestReviewCommentsConfig holds configuration for creating GitHub pull request review comments from agent output
type CreatePullRequestReviewCommentsConfig struct {
	BaseSafeOutputConfig   `yaml:",inline"`
	SafeOutputFilterConfig `yaml:",inline"`
	Side                   string   `yaml:"side,omitempty"`          // Side of the diff: "LEFT" or "RIGHT" (default: "RIGHT")
	Target                 string   `yaml:"target,omitempty"`        // Target for comments: "triggering" (default), "*" (any PR), or explicit PR number
	TargetRepoSlug         string   `yaml:"target-repo,omitempty"`   // Target repository in format "owner/repo" for cross-repository PR review comments
	AllowedRepos           []string `yaml:"allowed-repos,omitempty"` // List of additional repositories that PR review comments can be added to (additionally to the target-repo)
	CommitId               string   `yaml:"commit-id,omitempty"`     // When set, pins the review to this commit SHA instead of the current PR head.
	RequireFreshSnapshot   bool     `yaml:"require-fresh-snapshot,omitempty"`
}

// CreateProjectsConfig holds configuration for creating GitHub Projects V2
type CreateProjectsConfig struct {
	BaseSafeOutputConfig `yaml:",inline"`
	TargetOwner          string                   `yaml:"target-owner,omitempty"`      // Default target owner (org/user) for the new project
	TitlePrefix          string                   `yaml:"title-prefix,omitempty"`      // Default prefix for auto-generated project titles
	Views                []ProjectView            `yaml:"views,omitempty"`             // Project views to create automatically after project creation
	FieldDefinitions     []ProjectFieldDefinition `yaml:"field-definitions,omitempty"` // Project field definitions to create automatically after project creation
}

// CreateProjectStatusUpdateConfig holds configuration for creating GitHub project status updates
type CreateProjectStatusUpdateConfig struct {
	BaseSafeOutputConfig `yaml:",inline"`
	Project              string `yaml:"project,omitempty"` // Required by the schema; used for project/token setup, not as a handler fallback.
}

// CreatePullRequestReviewConfig supplies credentials only for automated caution reviews.
type CreatePullRequestReviewConfig struct {
	GitHubToken string           `yaml:"github-token,omitempty"`
	GitHubApp   *GitHubAppConfig `yaml:"-"`
}

// CreatePullRequestsConfig holds configuration for creating GitHub pull requests from agent output
type CreatePullRequestsConfig struct {
	BaseSafeOutputConfig           `yaml:",inline"`
	SafeOutputAllowedLabelsConfig  `yaml:",inline"`
	BranchPrefix                   string           `yaml:"branch-prefix,omitempty"` // Optional prefix for the pull request branch name (e.g. "signed/"). Applied before the agent-specified or auto-generated branch name.
	TitlePrefix                    string           `yaml:"title-prefix,omitempty"`
	RequireTemporaryID             bool             `yaml:"require-temporary-id,omitempty"` // When true, create_pull_request tool calls must include temporary_id.
	Labels                         []string         `yaml:"labels,omitempty"`
	Reviewers                      []string         `yaml:"reviewers,omitempty"`                           // List of users/bots to assign as reviewers to the pull request. Accepts a static list or a single GitHub Actions expression.
	TeamReviewers                  []string         `yaml:"team-reviewers,omitempty"`                      // List of team slugs to assign as team reviewers to the pull request. Accepts a static list or a single GitHub Actions expression.
	Assignees                      []string         `yaml:"assignees,omitempty"`                           // List of users to assign to the created pull request and any fallback issue. Accepts a static list or a single GitHub Actions expression.
	FallbackLabels                 []string         `yaml:"fallback-labels,omitempty"`                     // List of labels to apply to fallback issues created when PR creation cannot proceed. If omitted, fallback issues reuse PR labels.
	Draft                          *string          `yaml:"draft,omitempty"`                               // Pointer to distinguish between unset (nil), literal bool, and expression values
	IfNoChanges                    string           `yaml:"if-no-changes,omitempty"`                       // Behavior when no changes to push: "warn" (default), "error", or "ignore"
	AllowEmpty                     *string          `yaml:"allow-empty,omitempty"`                         // Allow creating PR without patch file or with empty patch (useful for preparing feature branches)
	TargetRepoSlug                 string           `yaml:"target-repo,omitempty"`                         // Target repository in format "owner/repo" for cross-repository pull requests
	HeadRepoSlug                   string           `yaml:"head-repo,omitempty"`                           // Head repository in format "owner/repo" for fork-backed pull requests; defaults to target-repo when unset
	HeadGitHubToken                string           `yaml:"head-github-token,omitempty"`                   // GitHub token used for branch writes to the head repository when it differs from the target repo
	HeadGitHubApp                  *GitHubAppConfig `yaml:"-"`                                             // GitHub App used to mint the head token for fork branch writes; parsed manually to support app-id alias
	AllowedRepos                   []string         `yaml:"allowed-repos,omitempty"`                       // List of additional repositories that pull requests can be created in (additionally to the target-repo)
	AllowedBaseBranches            []string         `yaml:"allowed-base-branches,omitempty"`               // List of allowed base branch globs (e.g. "release/*"). Enables agent-provided `base` override when configured.
	AllowedBranches                []string         `yaml:"allowed-branches,omitempty"`                    // List of allowed source branch globs (e.g. "feature/*"). Branch in create_pull_request payload must match when configured.
	Stacked                        *bool            `yaml:"stacked,omitempty"`                             // When false, rejects any pull request whose base branch is not the default base branch. Defaults to true; set to false on GitHub Enterprise Server instances without stacked pull request support.
	MaxPatchSize                   int              `yaml:"max-patch-size,omitempty"`                      // Maximum allowed patch size in KB for create-pull-request only. Overrides safe-outputs.max-patch-size when set.
	MaxPatchFiles                  int              `yaml:"max-patch-files,omitempty"`                     // Maximum allowed unique files in create-pull-request patch only. Overrides safe-outputs.max-patch-files when set.
	MaxArtifacts                   *int             `yaml:"max-artifacts,omitempty"`                       // Maximum pull request artifacts per created pull request (default: 0); positive values opt in.
	Expires                        int              `yaml:"expires,omitempty"`                             // Hours until the pull request expires and should be automatically closed (only for same-repo PRs)
	AutoMerge                      *string          `yaml:"auto-merge,omitempty"`                          // Enable auto-merge for the pull request; accepts true/false or merge method strings squash|merge|rebase
	BaseBranch                     string           `yaml:"base-branch,omitempty"`                         // Base branch for the pull request (defaults to github.ref_name if not specified)
	FallbackAsIssue                *bool            `yaml:"fallback-as-issue,omitempty"`                   // When true (default), creates an issue if PR creation fails. When false, no fallback occurs and issues: write permission is not requested.
	AutoCloseIssue                 *string          `yaml:"auto-close-issue,omitempty"`                    // Auto-add "Fixes #N" closing keyword when triggered from an issue (default: true). Set to false to prevent auto-closing the triggering issue on PR merge. Accepts a boolean or a GitHub Actions expression.
	GithubTokenForExtraEmptyCommit string           `yaml:"github-token-for-extra-empty-commit,omitempty"` // Token used to push an empty commit to trigger CI events. Use a PAT, "app" for GitHub App auth, or "none" to disable the extra empty commit.
	ManifestFilesPolicy            *string          `yaml:"protected-files,omitempty"`                     // Controls protected-file protection: "request_review" (default) creates a PR and submits a REQUEST_CHANGES review, "blocked" hard-blocks, "allowed" permits all changes, and "fallback-to-issue" creates a review issue instead of a PR.
	ProtectedFilesExclude          []string         `yaml:"-"`                                             // Files/prefixes to exclude from the default protected list (from object-form protected-files.exclude). Not sourced from YAML directly; populated during pre-processing.
	AllowedFiles                   []string         `yaml:"allowed-files,omitempty"`                       // Strict allowlist of glob patterns for files eligible for create. Checked independently of protected-files; both checks must pass.
	ExcludedFiles                  []string         `yaml:"excluded-files,omitempty"`                      // List of glob patterns for files to exclude from the patch using git :(exclude) pathspecs. Matching files are stripped by git at generation time and will not appear in the commit or be subject to allowed-files or protected-files checks.
	ExcludeLockYml                 bool             `yaml:"exclude-lock-yml,omitempty"`                    // Exclude compiled .github/workflows/*.lock.yml files from branch writes.
	PreserveBranchName             bool             `yaml:"preserve-branch-name,omitempty"`                // When true, skips the random salt suffix on agent-specified branch names. Invalid characters are still replaced for security; casing is always preserved. Useful when CI enforces branch naming conventions (e.g. Jira keys in uppercase).
	RecreateRef                    bool             `yaml:"recreate-ref,omitempty"`                        // When preserve-branch-name is true, replace the existing remote branch in place only if its head has not changed.
	PatchFormat                    string           `yaml:"patch-format,omitempty"`                        // Transport format for packaging changes: "bundle" (default, uses git bundle and preserves merge topology/per-commit metadata) or "am" (uses git format-patch).
	SignedCommits                  *bool            `yaml:"signed-commits,omitempty"`                      // When false, skips GitHub GraphQL signed commits and pushes the local git history directly. Default is true.
	InitialCommit                  string           `yaml:"initial-commit,omitempty"`                      // Initial signed commit API: "graphql" (default) or "rest" (commit before branch ref).
	AllowFullHistoryFetch          bool             `yaml:"allow-full-history-fetch,omitempty"`            // Explicit opt-in to unbounded bundle prerequisite downloads (default: false).
	AllowWorkflows                 bool             `yaml:"allow-workflows,omitempty"`                     // When true, adds workflows: write to the GitHub App token. Requires safe-outputs.github-app to be configured.
	CloseOlderConfig               `yaml:",inline"` // Shared close-older settings; Enabled is sourced from close-older-pull-requests.

	Review *CreatePullRequestReviewConfig `yaml:"review,omitempty"`
}

// CreateSecurityAdvisoryConfig enables draft advisories in the workflow repository.
type CreateSecurityAdvisoryConfig struct {
	BaseSafeOutputConfig `yaml:",inline"`
}

// DismissPullRequestReviewConfig holds configuration for dismissing pull request reviews.
type DismissPullRequestReviewConfig struct {
	BaseSafeOutputConfig   `yaml:",inline"`
	SafeOutputTargetConfig `yaml:",inline"`
	SafeOutputFilterConfig `yaml:",inline"`
}

// DispatchRepositoryToolConfig defines a single repository dispatch tool within dispatch_repository
type DispatchRepositoryToolConfig struct {
	Authorization       *SafeOutputAuthorization `yaml:"authorization,omitempty"`
	Description         string                   `yaml:"description,omitempty"`          // Human-readable description
	Workflow            string                   `yaml:"workflow"`                       // Target workflow name (for traceability and payload)
	EventType           string                   `yaml:"event_type"`                     // repository_dispatch event_type
	Repository          string                   `yaml:"repository,omitempty"`           // Single target repository (owner/repo)
	AllowedRepositories []string                 `yaml:"allowed_repositories,omitempty"` // Multiple allowed target repositories
	Inputs              map[string]any           `yaml:"inputs,omitempty"`               // Input schema (similar to workflow_dispatch inputs)
	Max                 *string                  `yaml:"max,omitempty"`                  // Max dispatch executions (templatable int)
	GitHubToken         string                   `yaml:"github-token,omitempty"`         // Optional override token
	GitHubApp           *GitHubAppConfig         `yaml:"github-app,omitempty"`           // Optional per-tool GitHub App override
	Staged              *TemplatableBool         `yaml:"staged,omitempty"`               // Templatable preview-only mode
}

// DispatchRepositoryConfig holds configuration for dispatching repository_dispatch events
// Uses a map-of-tools pattern where each key defines a named dispatch tool
type DispatchRepositoryConfig struct {
	Authorization *SafeOutputAuthorization                 `yaml:"authorization,omitempty"`
	Tools         map[string]*DispatchRepositoryToolConfig // Map of tool name to tool config
}

// DispatchWorkflowConfig holds configuration for dispatching workflows from agent output
type DispatchWorkflowConfig struct {
	BaseSafeOutputConfig `yaml:",inline"`
	Workflows            []string          `yaml:"workflows,omitempty"`            // List of workflow names (without .md extension) to allow dispatching
	WorkflowFiles        map[string]string `yaml:"workflow_files,omitempty"`       // Map of workflow name to file extension (.lock.yml or .yml) - populated at compile time
	AwContextWorkflows   []string          `yaml:"aw_context_workflows,omitempty"` // Compiler-managed workflows that accept caller context - populated at compile time
	WorkQueueWorkflows   []string          `yaml:"work_queue_workflows,omitempty"` // Explicit queue workers that accept work_queue_claim - populated at compile time
	TargetRepoSlug       string            `yaml:"target-repo,omitempty"`          // Target repository for cross-repo dispatch (owner/repo or GitHub Actions expression)
	AllowedRepos         []string          `yaml:"allowed-repos,omitempty"`        // Allowlist for cross-repository dispatch targets
	AllowedRefs          []string          `yaml:"allowed-refs,omitempty"`         // Allowlist of ref globs for per-call message.ref overrides
	TargetRef            string            `yaml:"target-ref,omitempty"`           // Target ref for cross-repo dispatch; overrides the caller's GITHUB_REF
}

// HideCommentConfig holds configuration for hiding comments from agent output
type HideCommentConfig struct {
	BaseSafeOutputConfig   `yaml:",inline"`
	SafeOutputTargetConfig `yaml:",inline"`
	AllowedReasons         []string `yaml:"allowed-reasons,omitempty"` // List of allowed reasons for hiding comments (default: all reasons allowed)
	Discussions            *bool    `yaml:"discussions,omitempty"`     // When true, includes discussions:write permission. Default (nil or false) excludes discussions:write.
}

type SafeOutputMergePresence struct {
	Keys      map[string]struct{} `json:"-" yaml:"-"`
	PRExpires bool                `json:"-" yaml:"-"`
	PRDraft   bool                `json:"-" yaml:"-"`
}

// LinkSubIssueConfig holds configuration for linking issues as sub-issues from agent output
type LinkSubIssueConfig struct {
	BaseSafeOutputConfig   `yaml:",inline"`
	SafeOutputTargetConfig `yaml:",inline"`
	ParentRequiredLabels   []string `yaml:"parent-required-labels,omitempty"` // Required labels the parent issue must have
	ParentTitlePrefix      string   `yaml:"parent-title-prefix,omitempty"`    // Required title prefix for parent issue
	SubRequiredLabels      []string `yaml:"sub-required-labels,omitempty"`    // Required labels the sub-issue must have
	SubTitlePrefix         string   `yaml:"sub-title-prefix,omitempty"`       // Required title prefix for sub-issue
}

// MarkPullRequestAsReadyForReviewConfig holds configuration for marking draft PRs as ready for review
type MarkPullRequestAsReadyForReviewConfig struct {
	BaseSafeOutputConfig   `yaml:",inline"`
	SafeOutputTargetConfig `yaml:",inline"`
	SafeOutputFilterConfig `yaml:",inline"`
}

// MergePullRequestConfig holds configuration for merging pull requests with policy checks.
type MergePullRequestConfig struct {
	BaseSafeOutputConfig          `yaml:",inline"`
	SafeOutputTargetConfig        `yaml:",inline"`
	SafeOutputAllowedLabelsConfig `yaml:",inline"` // Deprecated: allowed-labels is migrated to required-labels
	RequiredLabels                []string         `yaml:"required-labels,omitempty"`       // Labels that must ALL be present on the PR
	AllowedBranches               []string         `yaml:"allowed-branches,omitempty"`      // Glob patterns for source branch names; PR branch must match one
	AllowedBaseBranches           []string         `yaml:"allowed-base-branches,omitempty"` // Owner-declared non-consequential destinations; required and scoped
	RequiredTitlePrefix           string           `yaml:"required-title-prefix,omitempty"` // Title prefix the PR must have
	RequiredChecks                []string         `yaml:"required-checks,omitempty"`       // Exact check-run names required on the evaluated head
	RequiredCheckApps             map[string]int64 `yaml:"required-check-apps,omitempty"`   // Expected GitHub App IDs by required check name
	RequiredApprovers             []string         `yaml:"required-approvers,omitempty"`    // At least one independent human from this allowlist must approve the head
	ProtectedFilesPolicy          string           `yaml:"protected-files,omitempty"`       // blocked (default) or allowed
	ProtectedFilesExclude         []string         `yaml:"-"`
}

// IssueReportingConfig holds configuration shared by safe-output types that create GitHub issues
// (missing-data and missing-tool). Both types have identical fields; the yaml tags on the
// parent struct fields give them their distinct YAML keys.
type IssueReportingConfig struct {
	BaseSafeOutputConfig `yaml:",inline"`
	CreateIssue          *string  `yaml:"create-issue,omitempty"`      // Whether to create/update issues. Defaults to false for missing-tool/missing-data (treated as agent failures), true for report-incomplete. Supports literal bool or GitHub Actions expression.
	ReportAsFailure      *string  `yaml:"report-as-failure,omitempty"` // Whether to surface these signals as agent failures (default: true). Set to false to revert to old behavior. Supports literal bool or GitHub Actions expression.
	TitlePrefix          string   `yaml:"title-prefix,omitempty"`      // Prefix for issue titles
	Labels               []string `yaml:"labels,omitempty"`            // Labels to add to created issues
	Implicit             bool     `yaml:"-"`                           // True when this config was auto-defaulted rather than authored by the user; recomputed after import merges (e.g. for report-incomplete's create-issue default)
}

// Type aliases so existing code (compiler_types.go, tests, etc.) continues to compile unchanged.
// Both resolve to IssueReportingConfig; the distinct names preserve semantic clarity at usage sites.
type MissingDataConfig = IssueReportingConfig

type MissingToolConfig = IssueReportingConfig

// ReportIncompleteConfig holds configuration for the report_incomplete safe output.
// report_incomplete is a structured signal that the agent could not complete its
// assigned task due to an infrastructure or tool failure (e.g., MCP server crash,
// missing authentication, inaccessible repository).
//
// When an agent emits report_incomplete, gh-aw activates failure handling even
// when the agent process exits 0 and other safe outputs were also emitted.
// This prevents semantically-empty outputs (e.g., a comment describing tool
// failures) from being classified as a successful result.
//
// ReportIncompleteConfig is a type alias for IssueReportingConfig so that it
// supports the same create-issue, title-prefix, and labels configuration fields
// as missing-tool and missing-data.
type ReportIncompleteConfig = IssueReportingConfig

// NoOpConfig holds configuration for no-op safe output (logging only)
type NoOpConfig struct {
	BaseSafeOutputConfig `yaml:",inline"`
	ReportAsIssue        *string `yaml:"report-as-issue,omitempty"` // Controls whether noop runs are reported as issue comments (default: true)
	// Implicit is true when this configuration was injected by default because
	// `safe-outputs` was present but no `noop` entry was authored. Implicit noop
	// configurations do not require the agentics-maintenance workflow, so that
	// compilation stays lazy and does not add maintenance files to repositories
	// that never opted into expiring safe outputs.
	Implicit bool `yaml:"-"`
}

// ArtifactFiltersConfig holds include/exclude glob patterns for artifact file selection.
type ArtifactFiltersConfig struct {
	Include []string `yaml:"include,omitempty"` // Glob patterns for files to include
	Exclude []string `yaml:"exclude,omitempty"` // Glob patterns for files to exclude
}

// ArtifactDefaultsConfig holds default request settings applied when the model does not
// specify a value explicitly.
type ArtifactDefaultsConfig struct {
	IfNoFiles string `yaml:"if-no-files,omitempty"` // Behavior when no files match: "error" or "ignore"
}

// UploadArtifactConfig holds configuration for the upload-artifact safe output type.
type UploadArtifactConfig struct {
	BaseSafeOutputConfig `yaml:",inline"`
	MaxUploads           int                     `yaml:"max-uploads,omitempty"`    // Max upload_artifact tool calls allowed (default: 1)
	RetentionDays        *string                 `yaml:"retention-days,omitempty"` // Fixed retention period in days (templatable int; agent cannot override)
	SkipArchive          *string                 `yaml:"skip-archive,omitempty"`   // Fixed skip-archive flag (templatable bool; agent cannot override)
	MaxSizeBytes         int64                   `yaml:"max-size-bytes,omitempty"` // Max total bytes per upload (default: 100 MB)
	AllowedPaths         []string                `yaml:"allowed-paths,omitempty"`  // Glob patterns restricting which paths the model may upload
	Filters              *ArtifactFiltersConfig  `yaml:"filters,omitempty"`        // Default include/exclude filters applied on top of allowed-paths
	Defaults             *ArtifactDefaultsConfig `yaml:"defaults,omitempty"`       // Default values injected when the model omits a field
}

// UploadAssetsConfig holds configuration for publishing assets to an orphaned git branch
type UploadAssetsConfig struct {
	BaseSafeOutputConfig `yaml:",inline"`
	BranchName           string   `yaml:"branch,omitempty"`       // Branch name (default: "assets/${{ github.workflow }}")
	MaxSizeKB            int      `yaml:"max-size,omitempty"`     // Maximum file size in KB (default: 10240 = 10MB)
	AllowedExts          []string `yaml:"allowed-exts,omitempty"` // Allowed file extensions (default: common non-executable types)
}

// UploadCodeCoverageConfig holds configuration for uploading a code coverage report via
// actions/upload-code-coverage from agent output.
type UploadCodeCoverageConfig struct {
	BaseSafeOutputConfig     `yaml:",inline"`
	FailOnError              *bool  `yaml:"fail-on-error,omitempty"`               // Fixed fail-on-error input for actions/upload-code-coverage (default: true); agent cannot override
	WaitForProcessingTimeout int    `yaml:"wait-for-processing-timeout,omitempty"` // Fixed wait-for-processing-timeout in seconds (default: 160); agent cannot override
	TargetRef                string `yaml:"target-ref,omitempty"`
}

// PushToPullRequestBranchConfig holds configuration for pushing changes to a specific branch from agent output
type PushToPullRequestBranchConfig struct {
	BaseSafeOutputConfig           `yaml:",inline"`
	Target                         string           `yaml:"target,omitempty"`                              // Target for push-to-pull-request-branch: like add-comment but for pull requests
	TitlePrefix                    string           `yaml:"title-prefix,omitempty"`                        // Required title prefix for pull request validation
	RequiredLabels                 []string         `yaml:"required-labels,omitempty"`                     // Required labels for pull request validation
	RequiredAuthor                 string           `yaml:"required-author,omitempty"`                     // Required pull request author login
	Labels                         []string         `yaml:"labels,omitempty"`                              // Deprecated alias for required-labels
	IfNoChanges                    string           `yaml:"if-no-changes,omitempty"`                       // Behavior when no changes to push: "warn", "error", or "ignore" (default: "warn")
	IgnoreMissingBranchFailure     bool             `yaml:"ignore-missing-branch-failure,omitempty"`       // When true, missing/deleted target branches are treated as skipped instead of hard failures.
	CommitTitleSuffix              string           `yaml:"commit-title-suffix,omitempty"`                 // Optional suffix to append to generated commit titles
	GithubTokenForExtraEmptyCommit string           `yaml:"github-token-for-extra-empty-commit,omitempty"` // Token used to push an empty commit to trigger CI events. Use a PAT, "app" for GitHub App auth, or "none" to disable the extra empty commit.
	TargetRepoSlug                 string           `yaml:"target-repo,omitempty"`                         // Target repository in format "owner/repo" for cross-repository push to pull request branch
	HeadRepoSlug                   string           `yaml:"head-repo,omitempty"`                           // Head repository in format "owner/repo" for allowed fork-backed pull request updates
	HeadGitHubToken                string           `yaml:"head-github-token,omitempty"`                   // GitHub token used for branch writes to the head repository when it differs from the target repo
	HeadGitHubApp                  *GitHubAppConfig `yaml:"-"`                                             // GitHub App used to mint the head token for fork branch writes; parsed manually to support app-id alias
	BaseBranch                     string           `yaml:"base-branch,omitempty"`                         // Base branch of the target repository for incremental patch computation. When unset, the runtime resolves it from the local checkout or the repo's default branch.
	AllowedRepos                   []string         `yaml:"allowed-repos,omitempty"`                       // List of additional repositories in format "owner/repo" that push to pull request branch can target
	ManifestFilesPolicy            *string          `yaml:"protected-files,omitempty"`                     // Controls protected-file protection: "blocked" (default) hard-blocks, "allowed" permits all changes, "fallback-to-issue" creates a review issue instead of pushing.
	ProtectedFilesExclude          []string         `yaml:"-"`                                             // Files/prefixes to exclude from the default protected list (from object-form protected-files.exclude). Not sourced from YAML directly; populated during parsing.
	AllowedFiles                   []string         `yaml:"allowed-files,omitempty"`                       // Strict allowlist of glob patterns for files eligible for push. Checked independently of protected-files; both checks must pass.
	ExcludedFiles                  []string         `yaml:"excluded-files,omitempty"`                      // List of glob patterns for files to exclude from the patch using git :(exclude) pathspecs. Matching files are stripped by git at generation time and will not appear in the commit or be subject to allowed-files or protected-files checks.
	ExcludeLockYml                 bool             `yaml:"exclude-lock-yml,omitempty"`                    // Exclude compiled .github/workflows/*.lock.yml files from branch writes.
	MaxPatchSize                   int              `yaml:"max-patch-size,omitempty"`                      // Maximum allowed patch size in KB for push-to-pull-request-branch only. Overrides safe-outputs.max-patch-size when set.
	PatchFormat                    string           `yaml:"patch-format,omitempty"`                        // Transport format for packaging changes: "bundle" (default, uses git bundle and preserves merge topology/per-commit metadata) or "am" (uses git format-patch).
	FallbackAsPullRequest          *bool            `yaml:"fallback-as-pull-request,omitempty"`            // When true (default), creates a fallback pull request if direct push fails due to diverged/non-fast-forward branch. When false, fallback is disabled and pull-requests: write is not requested.
	SignedCommits                  *bool            `yaml:"signed-commits,omitempty"`                      // When false, skips GitHub GraphQL signed commits and pushes the local git history directly. Default is true.
	AllowFullHistoryFetch          bool             `yaml:"allow-full-history-fetch,omitempty"`            // Explicit opt-in to unbounded bundle prerequisite downloads (default: false).
	AllowMergedBaseBaseline        bool             `yaml:"allow-merged-base-baseline,omitempty"`          // Enables bounded discovery of older merged base ancestors for unsigned bundle size validation.
	AllowWorkflows                 bool             `yaml:"allow-workflows,omitempty"`                     // When true, adds workflows: write to the GitHub App token. Requires safe-outputs.github-app to be configured.
	CheckBranchProtection          *bool            `yaml:"check-branch-protection,omitempty"`             // When false, skips the branch protection API pre-flight check. Default is true (check enabled). Set to false to avoid needing administration: read permission.
}

// RemoveLabelsConfig holds configuration for removing labels from issues/PRs from agent output
type RemoveLabelsConfig struct {
	BaseSafeOutputConfig       `yaml:",inline"`
	SafeOutputTargetConfig     `yaml:",inline"`
	SafeOutputFilterConfig     `yaml:",inline"`
	SafeOutputAllowBlockConfig `yaml:",inline"`
	Issues                     *bool `yaml:"issues,omitempty"`        // When false, excludes issues:write permission. Default (nil or true) includes issues:write.
	PullRequests               *bool `yaml:"pull-requests,omitempty"` // When false, excludes pull-requests:write permission. Default (nil or true) includes pull-requests:write.
}

// LabelTransition represents an allowed label state transition.
// When allowed-transitions is configured, only listed (from → to) pairs are permitted.
type LabelTransition struct {
	From string `yaml:"from"` // Label that must be present and will be removed
	To   string `yaml:"to"`   // Label that will be added
}

// ReplaceLabelConfig holds configuration for replacing one label with another on issues/PRs from agent output.
// It combines the capabilities of add-labels and remove-labels into a single GraphQL request,
// enabling clear state transitions (e.g. "in-progress" → "done").
type ReplaceLabelConfig struct {
	BaseSafeOutputConfig   `yaml:",inline"`
	SafeOutputTargetConfig `yaml:",inline"`
	SafeOutputFilterConfig `yaml:",inline"`
	AllowedAdd             []string          `yaml:"allowed-add,omitempty"`         // Optional list of allowed label patterns that can be added (supports glob patterns like "state-*"). If omitted, any labels are allowed.
	AllowedRemove          []string          `yaml:"allowed-remove,omitempty"`      // Optional list of allowed label patterns that can be removed (supports glob patterns like "state-*"). If omitted, any labels can be removed.
	Blocked                []string          `yaml:"blocked,omitempty"`             // Optional list of blocked label patterns (supports glob patterns like "~*", "*[bot]"). Applied to both add and remove labels.
	AllowedTransitions     []LabelTransition `yaml:"allowed-transitions,omitempty"` // Optional list of allowed (from → to) label transitions. When specified, only these exact pairs are permitted regardless of allowed-add/allowed-remove.
}

// ReplyToPullRequestReviewCommentConfig holds configuration for replying to PR review comments.
// Uses the GitHub REST API to create reply comments on existing review comment threads.
type ReplyToPullRequestReviewCommentConfig struct {
	BaseSafeOutputConfig   `yaml:",inline"`
	SafeOutputTargetConfig `yaml:",inline"`
	SafeOutputFilterConfig `yaml:",inline"`
}

// RequestContinuationConfig records a follow-up request. With Route set, Process Safe
// Outputs hands an accepted request to a trusted queue, issue-gated queue or
// workflow_dispatch successor; without it the request is metadata only.
type RequestContinuationConfig struct {
	BaseSafeOutputConfig `yaml:",inline"`
	Route                string `yaml:"route,omitempty"`     // workqueue, issue or dispatch
	Workflow             string `yaml:"workflow,omitempty"`  // dispatch target workflow ID
	MaxDepth             int    `yaml:"max-depth,omitempty"` // automatic hop budget (workqueue/dispatch)

	ParseError   error  `json:"-" yaml:"-"` // malformed authoring input, reported during validation
	WorkflowFile string `json:"-" yaml:"-"` // resolved dispatch target file (e.g. summarize.lock.yml)
	AWContext    bool   `json:"-" yaml:"-"` // dispatch target accepts the compiler-managed aw_context input
}

// ResolvePullRequestReviewThreadConfig holds configuration for resolving PR review threads.
// By default, resolution is scoped to the triggering PR only. When target, target-repo,
// or allowed-repos are specified, cross-repository thread resolution is supported.
type ResolvePullRequestReviewThreadConfig struct {
	BaseSafeOutputConfig   `yaml:",inline"`
	SafeOutputTargetConfig `yaml:",inline"`
	SafeOutputFilterConfig `yaml:",inline"`
}

var runsOnUnmarshalLog = logger.New("workflow:runs_on_unmarshal")

// UnmarshalJSON supports string/array/object forms for safe-outputs.runs-on while
// storing a normalized runs-on YAML snippet for downstream rendering.
func (c *SafeOutputsConfig) UnmarshalJSON(data []byte) error {
	type alias SafeOutputsConfig
	aux := &struct {
		RunsOn any `json:"runs-on,omitempty"`
		*alias
	}{
		alias: (*alias)(c),
	}

	if err := json.Unmarshal(data, aux); err != nil {
		runsOnUnmarshalLog.Printf("Failed to unmarshal SafeOutputsConfig: %v", err)
		return err
	}

	c.RunsOn = RenderRunsOnSnippet(aux.RunsOn)
	runsOnUnmarshalLog.Printf("Unmarshaled SafeOutputsConfig with runs-on snippet (%d bytes)", len(c.RunsOn))
	return nil
}

func (c *BaseSafeOutputConfig) SafeOutputBase() *BaseSafeOutputConfig { return c }

func (c *SafeOutputTargetConfig) RepoTarget() *SafeOutputTargetConfig { return c }

func (c *SafeOutputFilterConfig) HasIssueFilters() bool {
	return len(c.RequiredLabels) > 0 || c.RequiredTitlePrefix != ""
}

// SafeOutputActionConfig holds configuration for a single custom safe output action.
// Each configured action is resolved at compile time to get its inputs from action.yml,
// and is mounted as an MCP tool that the AI agent can call once per workflow run.
type SafeOutputActionConfig struct {
	Authorization *SafeOutputAuthorization `yaml:"authorization,omitempty"`
	Staged        *TemplatableBool         `yaml:"staged,omitempty"`
	Uses          string                   `yaml:"uses"`
	Description   string                   `yaml:"description,omitempty"` // optional override of the action's description
	Env           map[string]string        `yaml:"env,omitempty"`         // additional environment variables for the injected step

	// Computed at compile time (not from frontmatter):
	ResolvedRef       string                      `yaml:"-"` // Pinned action reference (e.g., "owner/repo@sha # v1")
	Inputs            map[string]*ActionYAMLInput `yaml:"-"` // Inputs parsed from action.yml
	ActionDescription string                      `yaml:"-"` // Description from action.yml
	ExactPinMapping   bool                        `json:"-" yaml:"-"`
}

// SafeOutputAuthorization is a required, fail-closed authority binding.
// Source is compiler-owned and is never accepted from workflow configuration.
type SafeOutputAuthorization struct {
	Endpoint        string `yaml:"endpoint" json:"endpoint,omitempty"`
	Audience        string `yaml:"audience" json:"audience,omitempty"`
	Source          string `yaml:"-" json:"source,omitempty"`
	FromEnvironment bool   `yaml:"-" json:"from_environment,omitempty"`
	ParseError      error  `json:"-" yaml:"-"`
}

// BaseSafeOutputConfig holds common configuration fields for all safe output types
type BaseSafeOutputConfig struct {
	Authorization            *SafeOutputAuthorization `yaml:"authorization,omitempty"`
	Max                      *string                  `yaml:"max,omitempty"`                        // Maximum number of items to create (supports integer or GitHub Actions expression)
	GitHubToken              string                   `yaml:"github-token,omitempty"`               // GitHub token for this specific output type
	GitHubApp                *GitHubAppConfig         `yaml:"github-app,omitempty"`                 // GitHub App credentials for minting a per-handler installation access token
	Staged                   *TemplatableBool         `yaml:"staged,omitempty"`                     // Templatable preview-only mode for this specific output type
	Footer                   *string                  `yaml:"footer,omitempty"`                     // Controls AI-generated footer behavior. Values vary by handler; false omits the visible footer but keeps XML markers.
	BodyFooter               string                   `yaml:"body-footer,omitempty"`                // Deterministic template appended after agent-generated body content by supported handlers.
	IssueIntent              *bool                    `yaml:"issue-intent,omitempty"`               // When true, enable issue-intent rationale/confidence guidance and schema requirements for this output type.
	NormalizeClosingKeywords *bool                    `yaml:"normalize-closing-keywords,omitempty"` // When true for this output type, strip backticks from recognized issue-closing keywords in body fields.
	// Samples carries deterministic replay samples for the hidden
	// `gh aw compile --use-samples` flag. Each entry is the JSON object
	// passed to the corresponding MCP tool's `tools/call` arguments.
	// Sample-only sidecar fields (for example `patch` for
	// create_pull_request) are stripped before the call and used by the
	// replay driver.
	Samples []map[string]any `yaml:"samples,omitempty"`
}

// SafeOutputsConfig holds configuration for automatic output routes
type SafeOutputsConfig struct {
	Authored                               SafeOutputMergePresence                `json:"-" yaml:"-"`
	AllowDraftIssueStatus                  bool                                   `json:"-" yaml:"-"`
	Authorization                          *SafeOutputAuthorization               `yaml:"authorization,omitempty"`
	AuthorizationParseError                error                                  `json:"-" yaml:"-"`
	ImportedCustomAuthorizations           map[string]*SafeOutputAuthorization    `json:"-" yaml:"-"`
	AuthorizationRequirements              map[string]*SafeOutputAuthorization    `yaml:"-"`
	AuthorizationCoverage                  map[string]string                      `yaml:"-"`
	Steer                                  bool                                   `yaml:"steer,omitempty"` // Experimental. Create an issue and steer the agent from issue comments.
	CreateIssues                           *CreateIssuesConfig                    `yaml:"create-issue,omitempty"`
	CreateIssueArtifact                    *CreateIssueArtifactConfig             `yaml:"create-issue-artifact,omitempty"`
	CreatePullRequestArtifact              *CreatePullRequestArtifactConfig       `yaml:"create-pull-request-artifact,omitempty"`
	CreateSecurityAdvisory                 *CreateSecurityAdvisoryConfig          `yaml:"create-security-advisory,omitempty"`
	AddSecurityAdvisoryComment             *AddSecurityAdvisoryCommentConfig      `yaml:"add-security-advisory-comment,omitempty"`
	CreateDiscussions                      *CreateDiscussionsConfig               `yaml:"create-discussion,omitempty"`
	UpdateDiscussions                      *UpdateDiscussionsConfig               `yaml:"update-discussion,omitempty"`
	CloseDiscussions                       *CloseDiscussionsConfig                `yaml:"close-discussion,omitempty"`
	CloseIssues                            *CloseIssuesConfig                     `yaml:"close-issue,omitempty"`
	ClosePullRequests                      *ClosePullRequestsConfig               `yaml:"close-pull-request,omitempty"`
	MarkPullRequestAsReadyForReview        *MarkPullRequestAsReadyForReviewConfig `yaml:"mark-pull-request-as-ready-for-review,omitempty"`
	ApproveWorkflowRun                     *ApproveWorkflowRunConfig              `yaml:"approve-workflow-run,omitempty"`        // Approve a pending workflow run awaiting required approval
	DismissPullRequestReview               *DismissPullRequestReviewConfig        `yaml:"dismiss-pull-request-review,omitempty"` // Dismiss a pull request review authored by the workflow actor
	AddComments                            *AddCommentsConfig                     `yaml:"add-comment,omitempty"`
	CreatePullRequests                     *CreatePullRequestsConfig              `yaml:"create-pull-request,omitempty"`
	CreatePullRequestReviewComments        *CreatePullRequestReviewCommentsConfig `yaml:"create-pull-request-review-comment,omitempty"`
	SubmitPullRequestReview                *SubmitPullRequestReviewConfig         `yaml:"submit-pull-request-review,omitempty"`           // Submit a PR review with status (APPROVE, REQUEST_CHANGES, COMMENT)
	ReplyToPullRequestReviewComment        *ReplyToPullRequestReviewCommentConfig `yaml:"reply-to-pull-request-review-comment,omitempty"` // Reply to existing review comments on PRs
	ResolvePullRequestReviewThread         *ResolvePullRequestReviewThreadConfig  `yaml:"resolve-pull-request-review-thread,omitempty"`   // Resolve a review thread on a pull request
	CreateCodeScanningAlerts               *CreateCodeScanningAlertsConfig        `yaml:"create-code-scanning-alert,omitempty"`
	AutofixCodeScanningAlert               *AutofixCodeScanningAlertConfig        `yaml:"autofix-code-scanning-alert,omitempty"`
	CreateCheckRun                         *CreateCheckRunConfig                  `yaml:"create-check-run,omitempty"` // Create GitHub Check Runs to report agent analysis results
	AddLabels                              *AddLabelsConfig                       `yaml:"add-labels,omitempty"`
	RemoveLabels                           *RemoveLabelsConfig                    `yaml:"remove-labels,omitempty"`
	ReplaceLabel                           *ReplaceLabelConfig                    `yaml:"replace-label,omitempty"` // Replace one label with another in a single atomic operation
	AddReviewer                            *AddReviewerConfig                     `yaml:"add-reviewer,omitempty"`
	AssignMilestone                        *AssignMilestoneConfig                 `yaml:"assign-milestone,omitempty"`
	AssignToAgent                          *AssignToAgentConfig                   `yaml:"assign-to-agent,omitempty"`
	AssignToUser                           *AssignToUserConfig                    `yaml:"assign-to-user,omitempty"`     // Assign users to issues
	UnassignFromUser                       *UnassignFromUserConfig                `yaml:"unassign-from-user,omitempty"` // Remove assignees from issues
	UpdateIssues                           *UpdateIssuesConfig                    `yaml:"update-issue,omitempty"`
	UpdatePullRequests                     *UpdatePullRequestsConfig              `yaml:"update-pull-request,omitempty"` // Update GitHub pull request title/body
	MergePullRequest                       *MergePullRequestConfig                `yaml:"merge-pull-request,omitempty"`  // Merge pull requests under constrained policy checks
	PushToPullRequestBranch                *PushToPullRequestBranchConfig         `yaml:"push-to-pull-request-branch,omitempty"`
	UploadAssets                           *UploadAssetsConfig                    `yaml:"upload-asset,omitempty"`
	UploadArtifact                         *UploadArtifactConfig                  `yaml:"upload-artifact,omitempty"`              // Upload files as run-scoped GitHub Actions artifacts
	UploadCodeCoverage                     *UploadCodeCoverageConfig              `yaml:"upload-code-coverage,omitempty"`         // Upload a code coverage report via actions/upload-code-coverage
	UpdateRelease                          *UpdateReleaseConfig                   `yaml:"update-release,omitempty"`               // Update GitHub release descriptions
	CreateAgentSessions                    *CreateAgentSessionConfig              `yaml:"create-agent-session,omitempty"`         // Create GitHub Copilot coding agent sessions
	UpdateProjects                         *UpdateProjectConfig                   `yaml:"update-project,omitempty"`               // Smart project board management (create/add/update)
	CreateProjects                         *CreateProjectsConfig                  `yaml:"create-project,omitempty"`               // Create GitHub Projects V2
	CreateProjectStatusUpdates             *CreateProjectStatusUpdateConfig       `yaml:"create-project-status-update,omitempty"` // Create GitHub project status updates
	LinkSubIssue                           *LinkSubIssueConfig                    `yaml:"link-sub-issue,omitempty"`               // Link issues as sub-issues
	HideComment                            *HideCommentConfig                     `yaml:"hide-comment,omitempty"`                 // Hide comments
	SetIssueType                           *SetIssueTypeConfig                    `yaml:"set-issue-type,omitempty"`               // Set the type of an issue (empty string clears the type)
	SetIssueStatus                         *SetIssueStatusConfig                  `yaml:"set-issue-status,omitempty"`             // Set native issue planning status
	SetIssueField                          *SetIssueFieldConfig                   `yaml:"set-issue-field,omitempty"`              // Set a single issue field value by name/value
	DispatchWorkflow                       *DispatchWorkflowConfig                `yaml:"dispatch-workflow,omitempty"`            // Dispatch workflow_dispatch events to other workflows
	WorkQueueEnabled                       bool                                   `yaml:"-"`                                      // Internal work-queue dispatcher flag
	DispatchRepository                     *DispatchRepositoryConfig              `yaml:"dispatch-repository,omitempty"`          // Dispatch repository_dispatch events to external repositories; the underscore alias remains supported via parseDispatchRepositoryConfig.
	CallWorkflow                           *CallWorkflowConfig                    `yaml:"call-workflow,omitempty"`                // Call reusable workflows via workflow_call fan-out
	MissingTool                            *MissingToolConfig                     `yaml:"report-missing-tool,omitempty"`          // Optional for reporting missing functionality
	MissingData                            *MissingDataConfig                     `yaml:"report-missing-data,omitempty"`          // Optional for reporting missing data required to achieve goals
	NoOp                                   *NoOpConfig                            `yaml:"noop,omitempty"`                         // No-op output for logging only (always available as fallback)
	ReportIncomplete                       *ReportIncompleteConfig                `yaml:"report-incomplete,omitempty"`            // Signal that the task could not be completed due to a tool or infrastructure failure
	RequestContinuation                    *RequestContinuationConfig             `yaml:"request-continuation,omitempty"`         // Follow-up request: metadata only, or routed to a queue/issue/dispatch successor
	ThreatDetection                        *ThreatDetectionConfig                 `yaml:"threat-detection,omitempty"`             // Threat detection configuration
	Jobs                                   map[string]*SafeJobConfig              `yaml:"jobs,omitempty"`                         // Safe-jobs configuration (moved from top-level)
	Scripts                                map[string]*SafeScriptConfig           `yaml:"scripts,omitempty"`                      // Custom inline handlers that run in the safe-output handler loop
	ClaimAdapters                          map[string]*WorkQueueClaimAdapter      `yaml:"claim-adapters,omitempty"`               // Trusted queue-only custom preparation and independent effect verification
	ClaimAdaptersParseError                error                                  `json:"-" yaml:"-"`
	WorkQueueApprovalReads                 bool                                   `json:"-" yaml:"-"`           // Compile-only dispatcher flag: a schedulable worker has an issue continuation route, so dependency refresh reads approval Issues
	GitHubApp                              *GitHubAppConfig                       `yaml:"github-app,omitempty"` // GitHub App credentials for token minting
	TokenBroker                            bool                                   `yaml:"token-broker,omitempty" json:"token-broker,omitempty"`
	URLs                                   SafeOutputsURLsPolicy                  `yaml:"urls,omitempty"`                      // URL sanitization policy: SafeOutputsURLsPolicyAllowedOnly (default) or SafeOutputsURLsPolicyAllowedOrCodeRegion
	Data                                   any                                    `yaml:"data,omitempty"`                      // Structured data mode for body-based safe outputs: false/omitted (disabled), true (allow any object), object (inline schema), or GitHub Actions expression string
	DataEnabled                            bool                                   `yaml:"-"`                                   // Internal flag controlling whether `data` is allowed for body-based safe outputs
	NormalizedDataSchema                   map[string]any                         `yaml:"-"`                                   // Internal normalized schema derived from inline `data` object schemas
	DataSchemaExpression                   string                                 `yaml:"-"`                                   // Internal runtime GitHub Actions expression used to provide `data` schema dynamically
	AllowedDomains                         []string                               `yaml:"allowed-domains,omitempty"`           // Allowed domains for URL redaction, unioned with network.allowed; supports ecosystem identifiers
	AllowGitHubReferences                  []string                               `yaml:"allowed-github-references,omitempty"` // Allowed repositories for GitHub references (e.g., ["repo", "org/repo2"])
	Staged                                 *TemplatableBool                       `yaml:"staged,omitempty"`                    // Templatable preview-only mode for all safe outputs
	RequireAgentSuccess                    bool                                   `yaml:"require-agent-success,omitempty"`     // Skip detection and safe output processing when the agent job is not successful
	Env                                    map[string]string                      `yaml:"env,omitempty"`                       // Environment variables to pass to safe output jobs
	GitHubToken                            string                                 `yaml:"github-token,omitempty"`              // GitHub token for safe output jobs
	MaximumPatchSize                       int                                    `yaml:"max-patch-size,omitempty"`            // Maximum allowed patch size in KB (defaults to 4096)
	MaximumPatchFiles                      int                                    `yaml:"max-patch-files,omitempty"`           // Maximum allowed unique files per create-pull-request patch (defaults to 100)
	RunsOn                                 string                                 `yaml:"runs-on,omitempty"`                   // Runner configuration for safe-outputs jobs
	Messages                               *SafeOutputMessagesConfig              `yaml:"messages,omitempty"`                  // Custom message templates for footer and notifications
	Mentions                               *MentionsConfig                        `yaml:"mentions,omitempty"`                  // Configuration for @mention filtering in safe outputs
	Footer                                 *bool                                  `yaml:"footer,omitempty"`                    // Global footer control - when false, omits visible footer from all safe outputs (XML markers still included)
	BodyFooter                             string                                 `yaml:"body-footer,omitempty"`               // Deterministic template appended to every body-producing safe output, in addition to handler-specific body footers.
	GroupReports                           bool                                   `yaml:"group-reports,omitempty"`             // If true, create parent "Failed runs" issue for agent failures (default: false)
	ReportIssues                           *bool                                  `yaml:"report-issues,omitempty"`             // Controls issue reporting in conclusion; false overrides reporting settings.
	ReportFailureAsIssue                   *TemplatableBool                       `yaml:"report-failure-as-issue,omitempty"`   // Controls failure issue creation: bool or templatable expression string. Default: true. Category arrays are parsed into ReportFailureAsIssueCategories/ExcludedCategories.
	ReportFailureAsIssueCategories         []string                               `yaml:"-"`                                   // Parsed failure categories for report-failure-as-issue (internal use only, included categories)
	ReportFailureAsIssueExcludedCategories []string                               `yaml:"-"`                                   // Parsed excluded failure categories for report-failure-as-issue (internal use only, categories starting with "!")
	ReportFailedJobs                       *TemplatableBool                       `yaml:"report-failed-jobs,omitempty"`        // Controls whether to report failed non-builtin jobs as issues (default: true). Supports boolean values and GitHub Actions expressions.
	FailureIssueRepo                       string                                 `yaml:"failure-issue-repo,omitempty"`        // Repository to create failure issues in (format: "owner/repo"), defaults to current repo
	MaxBotMentions                         *string                                `yaml:"max-bot-mentions,omitempty"`          // Maximum bot trigger references (e.g. 'fixes #123') allowed before filtering. Default: 10. Supports integer or GitHub Actions expression.
	Steps                                  []any                                  `yaml:"steps,omitempty"`                     // User-provided steps injected after setup/checkout and before safe-output code
	IDToken                                *string                                `yaml:"id-token,omitempty"`                  // Override id-token permission: "write" to force-add, "none" to disable auto-detection
	ConcurrencyGroup                       string                                 `yaml:"concurrency-group,omitempty"`         // Concurrency group for the safe-outputs job (cancel-in-progress is always false)
	Needs                                  []string                               `yaml:"needs,omitempty"`                     // Additional custom workflow jobs that safe_outputs should depend on
	Environment                            string                                 `yaml:"environment,omitempty"`               // Override the GitHub deployment environment for the safe-outputs job (defaults to the top-level environment: field)
	Actions                                map[string]*SafeOutputActionConfig     `yaml:"actions,omitempty"`                   // Custom GitHub Actions mounted as safe output tools (resolved at compile time)
	TimeoutMinutes                         int                                    `yaml:"timeout-minutes,omitempty"`           // Timeout for the safe_outputs job in minutes. Defaults to 45.
	AutoInjectedCreateIssue                bool                                   `yaml:"-"`                                   // Internal: true when create-issues was automatically injected by the compiler (not user-configured)
	CreateIssuesDisabled                   bool                                   `yaml:"-"`                                   // Internal: true when create-issue is explicitly disabled, preventing auto-injection
	FailureIssueOmitIncompleteReason       *bool                                  `yaml:"failure-issue-omit-incomplete-reason,omitempty"`
}

// SafeOutputMessagesConfig holds custom message templates for safe-output footer and notification messages
type SafeOutputMessagesConfig struct {
	Footer                         string `yaml:"footer,omitempty" json:"footer,omitempty"`                                                    // Custom footer message template
	FooterInstall                  string `yaml:"footer-install,omitempty" json:"footerInstall,omitempty"`                                     // Custom installation instructions template
	FooterWorkflowRecompile        string `yaml:"footer-workflow-recompile,omitempty" json:"footerWorkflowRecompile,omitempty"`                // Custom footer template for workflow recompile issues
	FooterWorkflowRecompileComment string `yaml:"footer-workflow-recompile-comment,omitempty" json:"footerWorkflowRecompileComment,omitempty"` // Custom footer template for comments on workflow recompile issues
	StagedTitle                    string `yaml:"staged-title,omitempty" json:"stagedTitle,omitempty"`                                         // Custom styled mode title template
	StagedDescription              string `yaml:"staged-description,omitempty" json:"stagedDescription,omitempty"`                             // Custom staged mode description template
	AppendOnlyComments             bool   `yaml:"append-only-comments,omitempty" json:"appendOnlyComments,omitempty"`                          // If true, post run status as new comments instead of updating the activation comment
	ActivationComments             string `yaml:"activation-comments,omitempty" json:"activationComments,omitempty"`                           // If "false", disable all activation/fallback comments entirely. Supports templatable boolean values (literal "true"/"false" or GitHub Actions expressions). Empty/unset preserves default enabled behavior.
	RunStarted                     string `yaml:"run-started,omitempty" json:"runStarted,omitempty"`                                           // Custom workflow activation message template
	RunSuccess                     string `yaml:"run-success,omitempty" json:"runSuccess,omitempty"`                                           // Custom workflow success message template
	RunFailure                     string `yaml:"run-failure,omitempty" json:"runFailure,omitempty"`                                           // Custom workflow failure message template
	DetectionFailure               string `yaml:"detection-failure,omitempty" json:"detectionFailure,omitempty"`                               // Custom detection job failure message template
	PullRequestCreated             string `yaml:"pull-request-created,omitempty" json:"pullRequestCreated,omitempty"`                          // Custom message template for pull request creation link. Placeholders: {item_number}, {item_url}
	IssueCreated                   string `yaml:"issue-created,omitempty" json:"issueCreated,omitempty"`                                       // Custom message template for issue creation link. Placeholders: {item_number}, {item_url}
	CommitPushed                   string `yaml:"commit-pushed,omitempty" json:"commitPushed,omitempty"`                                       // Custom message template for commit push link. Placeholders: {commit_sha}, {short_sha}, {commit_url}
	AgentFailureIssue              string `yaml:"agent-failure-issue,omitempty" json:"agentFailureIssue,omitempty"`                            // Custom footer template for agent failure tracking issues
	AgentFailureComment            string `yaml:"agent-failure-comment,omitempty" json:"agentFailureComment,omitempty"`                        // Custom footer template for comments on agent failure tracking issues
	BodyHeader                     string `yaml:"body-header,omitempty" json:"bodyHeader,omitempty"`                                           // Custom header text prepended to every message body (issues, comments, PRs, discussions). Placeholders: {workflow_name}, {run_url}
	DisclosureHeader               string `yaml:"disclosure-header,omitempty" json:"disclosureHeader,omitempty"`                               // AI authorship disclosure header prepended to every message body. Set to "true" for built-in default text, or provide a custom template string. Placeholders: {workflow_name}, {run_url}
}

// MentionsConfig holds configuration for @mention filtering in safe outputs
type MentionsConfig struct {
	// Enabled can be:
	//   true: mentions always allowed (error in strict mode)
	//   false: mentions always escaped
	//   nil: use default behavior with team members and context
	Enabled *bool `yaml:"enabled,omitempty" json:"enabled,omitempty"`

	// AllowedCollaborators determines if repository collaborators can be mentioned (default: true)
	AllowedCollaborators *bool `yaml:"allowed-collaborators,omitempty" json:"allowedCollaborators,omitempty"`

	// AllowContext determines if mentions from event context are allowed (default: true)
	AllowContext *bool `yaml:"allow-context,omitempty" json:"allowContext,omitempty"`

	GitHubToken string           `yaml:"github-token,omitempty" json:"-"`
	GitHubApp   *GitHubAppConfig `yaml:"github-app,omitempty" json:"-"`

	// Allowed is a list of user/bot names always allowed (bots not allowed by default)
	Allowed []string `yaml:"allowed,omitempty" json:"allowed,omitempty"`

	// AllowedTeams is a list of team slugs whose members are always allowed to be mentioned.
	// Accepts "team-slug" (resolved against the current org) or "org/team-slug" format.
	// Team membership is resolved in the trusted safe_outputs job and requires the mention
	// resolution token to have read:org scope (a fine-grained PAT, classic PAT with read:org,
	// or a GitHub App with the Members:Read permission). The default github.token does not
	// include read:org; team members will be skipped with a warning if no suitable token is set.
	AllowedTeams []string `yaml:"allowed-teams,omitempty" json:"allowedTeams,omitempty"`

	// Max is the maximum number of mentions per message (default: 50). Supports integer or GitHub Actions expression.
	Max *string `yaml:"max,omitempty" json:"max,omitempty"`
}

// SafeOutputTargetConfig contains common target-related fields for safe output configurations.
// Embed this in safe output config structs that support targeting specific items.
type SafeOutputTargetConfig struct {
	Target         string   `yaml:"target,omitempty"`        // Target for the operation: "triggering" (default), "*" (any item), or explicit number
	TargetRepoSlug string   `yaml:"target-repo,omitempty"`   // Target repository in format "owner/repo" for cross-repository operations
	AllowedRepos   []string `yaml:"allowed-repos,omitempty"` // List of additional repositories that operations can target (additionally to the target-repo)
}

// SafeOutputAllowedLabelsConfig contains the shared allowed-labels field for safe output configurations.
// Embed this in safe output config structs that restrict which labels may be used.
type SafeOutputAllowedLabelsConfig struct {
	AllowedLabels []string `yaml:"allowed-labels,omitempty"` // Optional list of allowed labels. If omitted, any labels are allowed (including creating new ones).
}

// SafeOutputFilterConfig contains common filtering fields for safe output configurations.
// Embed this in safe output config structs that support filtering by labels or title prefix.
type SafeOutputFilterConfig struct {
	SafeOutputAllowedLabelsConfig `yaml:",inline"`
	RequiredLabels                []string `yaml:"required-labels,omitempty"`       // Required labels for the operation (ALL must match)
	RequiredTitlePrefix           string   `yaml:"required-title-prefix,omitempty"` // Required title prefix for the operation
	TitlePrefix                   string   `yaml:"title-prefix,omitempty"`          // Deprecated alias for required-title-prefix
}

// SafeOutputDiscussionFilterConfig extends SafeOutputFilterConfig with discussion-specific fields.
type SafeOutputDiscussionFilterConfig struct {
	SafeOutputFilterConfig `yaml:",inline"`
	RequiredCategory       string `yaml:"required-category,omitempty"` // Required category for discussion operations
}

// SafeOutputAllowBlockConfig contains common allow/block lists for safe output configurations.
// Embed this in safe output config structs that support optional allowed/blocked value filters.
type SafeOutputAllowBlockConfig struct {
	Allowed []string `yaml:"allowed,omitempty"` // Optional list of allowed values
	Blocked []string `yaml:"blocked,omitempty"` // Optional list of blocked patterns (supports glob patterns)
}

type SafeOutputsURLsPolicy string

// SafeScriptConfig defines a custom safe output handler script that runs in the handler loop.
// Scripts run within the consolidated safe-outputs job as part of the handler manager,
// unlike SafeJobConfig which creates a separate GitHub Actions job.
type SafeScriptConfig struct {
	Authorization        *SafeOutputAuthorization    `yaml:"authorization,omitempty"`
	Staged               *TemplatableBool            `yaml:"staged,omitempty"`
	Name                 string                      `yaml:"name,omitempty"`
	Description          string                      `yaml:"description,omitempty"`
	Inputs               map[string]*InputDefinition `yaml:"inputs,omitempty"`
	Script               string                      `yaml:"script,omitempty"` // Inline JavaScript handler (must export a main factory function)
	MemorySchema         map[string]any              `yaml:"-"`
	MemoryDefinition     string                      `yaml:"-"`
	Max                  int                         `yaml:"-"`
	ConnectorInputSchema map[string]any              `json:"-" yaml:"-"`
	ConnectorOptions     *ConnectorOperationOptions  `json:"-" yaml:"-"`
	ConnectorDryRun      bool                        `json:"-" yaml:"-"`
}

// SetIssueFieldConfig holds configuration for setting a single issue field from agent output.
type SetIssueFieldConfig struct {
	BaseSafeOutputConfig   `yaml:",inline"`
	SafeOutputTargetConfig `yaml:",inline"`
	SafeOutputFilterConfig `yaml:",inline"`
	AllowedFields          []string `yaml:"allowed-fields,omitempty"` // Optional list of allowed issue field names. If omitted or empty, any field is allowed. Use ["*"] to explicitly allow all.
}

// SetIssueStatusConfig controls planning-status changes independently of legacy issue state.
type SetIssueStatusConfig struct {
	BaseSafeOutputConfig   `yaml:",inline"`
	SafeOutputTargetConfig `yaml:",inline"`
	SafeOutputFilterConfig `yaml:",inline"`
	Allowed                []any `yaml:"allowed,omitempty"`
	AllowClose             bool  `yaml:"allow-close,omitempty"`
	AllowReopen            bool  `yaml:"allow-reopen,omitempty"`
}

// SetIssueTypeConfig holds configuration for setting the type of an issue from agent output
type SetIssueTypeConfig struct {
	BaseSafeOutputConfig   `yaml:",inline"`
	SafeOutputTargetConfig `yaml:",inline"`
	SafeOutputFilterConfig `yaml:",inline"`
	Allowed                []string `yaml:"allowed,omitempty"` // Optional list of allowed issue type names. If omitted, any type is allowed (including clearing with "").
}

// SubmitPullRequestReviewConfig holds configuration for submitting a GitHub pull request review
// This works in conjunction with create-pull-request-review-comment: all review comments
// are collected and submitted as a single PR review with the configured event type.
// If this safe output type is not configured, review comments default to event: "COMMENT".
type SubmitPullRequestReviewConfig struct {
	BaseSafeOutputConfig   `yaml:",inline"`
	SafeOutputTargetConfig `yaml:",inline"`
	SafeOutputFilterConfig `yaml:",inline"`
	AllowedEvents          []string `yaml:"allowed-events,omitempty"`          // Optional list of allowed review event types: APPROVE, COMMENT, REQUEST_CHANGES. If omitted, all event types are allowed.
	SupersedeOlderReviews  bool     `yaml:"supersede-older-reviews,omitempty"` // When true, dismisses older same-workflow REQUEST_CHANGES reviews after a replacement review is posted.
	CommitId               string   `yaml:"commit-id,omitempty"`               // When set, pins the review to this commit SHA instead of the current PR head.
	RequireFreshSnapshot   bool     `yaml:"require-fresh-snapshot,omitempty"`
}

func (c *SafeOutputsConfig) RequiresFreshReviewSnapshot() bool {
	return (c.SubmitPullRequestReview != nil && c.SubmitPullRequestReview.RequireFreshSnapshot) ||
		(c.CreatePullRequestReviewComments != nil && c.CreatePullRequestReviewComments.RequireFreshSnapshot)
}

// UnassignFromUserConfig holds configuration for removing assignees from issues
type UnassignFromUserConfig struct {
	BaseSafeOutputConfig       `yaml:",inline"`
	SafeOutputTargetConfig     `yaml:",inline"`
	SafeOutputFilterConfig     `yaml:",inline"`
	SafeOutputAllowBlockConfig `yaml:",inline"`
}

// UpdateDiscussionsConfig holds configuration for updating GitHub discussions from agent output
type UpdateDiscussionsConfig struct {
	UpdateEntityConfig            `yaml:",inline"`
	SafeOutputAllowedLabelsConfig `yaml:",inline"`
	Title                         *bool `yaml:"title,omitempty"`  // Allow updating discussion title - presence indicates field can be updated
	Body                          *bool `yaml:"body,omitempty"`   // Allow updating discussion body - presence indicates field can be updated
	Labels                        *bool `yaml:"labels,omitempty"` // Allow updating discussion labels - presence indicates field can be updated
}

// UpdateEntityConfig holds the configuration for an update entity operation
type UpdateEntityConfig struct {
	BaseSafeOutputConfig   `yaml:",inline"`
	SafeOutputTargetConfig `yaml:",inline"`
	// Type-specific fields are stored in the concrete config structs
}

// setUpdateEntityConfig assigns the parsed base configuration. Because entity-specific
// config structs embed UpdateEntityConfig, this method is promoted to all of them,
// which lets parseUpdateEntityConfigTyped assign the base config generically without
// enumerating every entity type.
func (u *UpdateEntityConfig) SetUpdateEntityConfig(base UpdateEntityConfig) {
	*u = base
}

// UpdateIssuesConfig holds configuration for updating GitHub issues from agent output
type UpdateIssuesConfig struct {
	UpdateEntityConfig     `yaml:",inline"`
	Status                 *bool    `yaml:"status,omitempty"`                  // Allow updating issue status (open/closed) - presence indicates field can be updated
	Title                  *bool    `yaml:"title,omitempty"`                   // Allow updating issue title - presence indicates field can be updated
	Body                   *bool    `yaml:"body,omitempty"`                    // Allow updating issue body - boolean value controls permission (defaults to true)
	Operation              *string  `yaml:"operation,omitempty"`               // Default body operation when omitted by the agent (defaults to "append")
	TitlePrefix            string   `yaml:"title-prefix,omitempty"`            // Required title prefix for issue validation - only issues with this prefix can be updated (deprecated: use required-title-prefix)
	RequiredTitlePrefix    string   `yaml:"required-title-prefix,omitempty"`   // Title prefix the issue must have (preferred over title-prefix)
	RequiredLabels         []string `yaml:"required-labels,omitempty"`         // Labels that must ALL be present on the issue
	MaxIssueArtifacts      *int     `yaml:"max-issue-artifacts,omitempty"`     // Maximum artifacts per issue; non-positive values disable attachments.
	MaxIssueArtifactSize   *int     `yaml:"max-issue-artifact-size,omitempty"` // Maximum UTF-8 bytes per artifact body.
	ArtifactSizeParseError error    `json:"-" yaml:"-"`
}

func (c *UpdateIssuesConfig) EffectiveMaxIssueArtifacts() int {
	if c.MaxIssueArtifacts == nil {
		return defaultMaxIssueArtifacts
	}
	return *c.MaxIssueArtifacts
}

func (c *UpdateIssuesConfig) EffectiveMaxIssueArtifactSize() int {
	if c.MaxIssueArtifactSize == nil {
		return DefaultMaxIssueArtifactSize
	}
	return *c.MaxIssueArtifactSize
}

// ProjectView defines a project view configuration
type ProjectView struct {
	Name          string `yaml:"name" json:"name"`
	Layout        string `yaml:"layout" json:"layout"`
	Filter        string `yaml:"filter,omitempty" json:"filter,omitempty"`
	VisibleFields []int  `yaml:"visible-fields,omitempty" json:"visible_fields,omitempty"`
	Description   string `yaml:"description,omitempty" json:"description,omitempty"`
}

// ProjectFieldDefinition defines a project custom field configuration
// used by update_project operation=create_fields.
type ProjectFieldDefinition struct {
	Name     string   `yaml:"name" json:"name"`
	DataType string   `yaml:"data-type" json:"data_type"`
	Options  []string `yaml:"options,omitempty" json:"options,omitempty"`
}

// UpdateProjectConfig holds configuration for unified project board management
type UpdateProjectConfig struct {
	BaseSafeOutputConfig `yaml:",inline"`
	Project              string                   `yaml:"project,omitempty"`       // Default project URL for operations
	TargetRepoSlug       string                   `yaml:"target-repo,omitempty"`   // Default repository for cross-repo content resolution in "owner/repo" format
	AllowedRepos         []string                 `yaml:"allowed-repos,omitempty"` // List of additional repositories allowed for target_repo resolution
	Views                []ProjectView            `yaml:"views,omitempty"`
	FieldDefinitions     []ProjectFieldDefinition `yaml:"field-definitions,omitempty" json:"field_definitions,omitempty"`
}

// UpdatePullRequestsConfig holds configuration for updating GitHub pull requests from agent output
type UpdatePullRequestsConfig struct {
	UpdateEntityConfig     `yaml:",inline"`
	SafeOutputFilterConfig `yaml:",inline"`
	Title                  *bool   `yaml:"title,omitempty"`         // Allow updating PR title - defaults to true, set to false to disable
	Body                   *bool   `yaml:"body,omitempty"`          // Allow updating PR body - defaults to true, set to false to disable
	UpdateBranch           *bool   `yaml:"update-branch,omitempty"` // When true, update PR branch with latest base branch changes before applying other updates. Defaults to false.
	UpdateBranchStacks     *bool   `yaml:"sync-stack,omitempty"`    // When true, allow stacked-PR stack-sync fallback if update-branch endpoint is unsupported. Defaults to true.
	Operation              *string `yaml:"operation,omitempty"`     // Default operation for body updates: "append", "prepend", or "replace" (defaults to "replace")
	RequiredAuthor         string  `yaml:"required-author,omitempty"`
}

// UpdateReleaseConfig holds configuration for updating GitHub releases from agent output
type UpdateReleaseConfig struct {
	UpdateEntityConfig `yaml:",inline"`
}

// WorkQueueClaimAdapter binds custom output semantics to a trusted, independently
// verified effect. Delegated code prepares data; only the guarded handler applies it.
type WorkQueueClaimAdapter struct {
	Mode       string                 `json:"mode" yaml:"mode"`
	EffectType string                 `json:"effect-type" yaml:"effect-type"`
	TargetRepo string                 `json:"target-repo" yaml:"target-repo"`
	VerifierID string                 `json:"verifier-id,omitempty" yaml:"verifier-id,omitempty"`
	FieldMap   map[string]string      `json:"field-map,omitempty" yaml:"field-map,omitempty"`
	Expected   map[string]any         `json:"expected,omitempty" yaml:"expected,omitempty"`
	Request    *WorkQueueRestRequest  `json:"request,omitempty" yaml:"request,omitempty"`
	Verifier   *WorkQueueRestVerifier `json:"verifier,omitempty" yaml:"verifier,omitempty"`
	GitTree    *WorkQueueGitTree      `json:"git-tree,omitempty" yaml:"git-tree,omitempty"`
	GraphQL    *WorkQueueGraphQL      `json:"graphql,omitempty" yaml:"graphql,omitempty"`
}

type WorkQueueGraphQL struct {
	Mutation        string            `json:"mutation" yaml:"mutation"`
	InputType       string            `json:"input-type" yaml:"input-type"`
	ResponseField   string            `json:"response-field" yaml:"response-field"`
	ResourceType    string            `json:"resource-type" yaml:"resource-type"`
	ResourceKind    string            `json:"resource-kind" yaml:"resource-kind"`
	RepositoryField string            `json:"repository-field" yaml:"repository-field"`
	RepositoryInput string            `json:"repository-input" yaml:"repository-input"`
	Permission      string            `json:"permission" yaml:"permission"`
	Fields          map[string]string `json:"fields" yaml:"fields"`
	NumberField     string            `json:"number-field,omitempty" yaml:"number-field,omitempty"`
}

type WorkQueueGitTree struct {
	BaseRevision     string `json:"base-revision,omitempty" yaml:"base-revision,omitempty"`
	OrphanMemoryPath string `json:"orphan-memory-path,omitempty" yaml:"-"`
	BranchPrefix     string `json:"branch-prefix" yaml:"branch-prefix"`
	PullRequest      bool   `json:"pull-request,omitempty" yaml:"pull-request,omitempty"`
	BaseBranch       string `json:"base-branch,omitempty" yaml:"base-branch,omitempty"`
}

type WorkQueueRestRequest struct {
	Method     string `json:"method" yaml:"method"`
	Route      string `json:"route" yaml:"route"`
	Permission string `json:"permission" yaml:"permission"`
}

type WorkQueueRestVerifier struct {
	Route        string            `json:"route" yaml:"route"`
	Fields       map[string]string `json:"fields" yaml:"fields"`
	ResourceKind string            `json:"resource-kind" yaml:"resource-kind"`
	NumberField  string            `json:"number-field,omitempty" yaml:"number-field,omitempty"`
}
