//go:build !integration

package safeoutputs

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestDispatchWorkflowConfigTargetRepo verifies that dispatch-workflow correctly parses
// target-repo and allowed-repos fields.
func TestDispatchWorkflowConfigTargetRepo(t *testing.T) {

	tests := []struct {
		name          string
		configMap     map[string]any
		expectedRepo  string
		expectedRepos []string
		expectedRefs  []string
		expectedToken string
	}{
		{
			name: "target-repo and allowed-repos configured",
			configMap: map[string]any{
				"dispatch-workflow": map[string]any{
					"workflows":     []any{"worker"},
					"target-repo":   "githubnext/gh-aw-side-repo",
					"allowed-repos": []any{"githubnext/gh-aw-side-repo"},
					"allowed-refs":  []any{"refs/heads/release/*"},
					"github-token":  "${{ secrets.TEMP_USER_PAT }}",
				},
			},
			expectedRepo:  "githubnext/gh-aw-side-repo",
			expectedRepos: []string{"githubnext/gh-aw-side-repo"},
			expectedRefs:  []string{"refs/heads/release/*"},
			expectedToken: "${{ secrets.TEMP_USER_PAT }}",
		},
		{
			name: "multiple allowed repos",
			configMap: map[string]any{
				"dispatch-workflow": map[string]any{
					"workflows":     []any{"worker"},
					"target-repo":   "org/primary-repo",
					"allowed-repos": []any{"org/primary-repo", "org/secondary-repo"},
				},
			},
			expectedRepo:  "org/primary-repo",
			expectedRepos: []string{"org/primary-repo", "org/secondary-repo"},
			expectedRefs:  []string{DefaultDispatchWorkflowAllowedRef},
			expectedToken: "",
		},
		{
			name: "allowed-repos as GitHub Actions expression",
			configMap: map[string]any{
				"dispatch-workflow": map[string]any{
					"workflows":     []any{"worker"},
					"target-repo":   "${{ inputs.target_repo }}",
					"allowed-repos": "${{ inputs['allowed-repos'] }}",
					"allowed-refs":  "${{ inputs['allowed-refs'] }}",
				},
			},
			expectedRepo:  "${{ inputs.target_repo }}",
			expectedRepos: []string{"${{ inputs['allowed-repos'] }}"},
			expectedRefs:  []string{"${{ inputs['allowed-refs'] }}"},
			expectedToken: "",
		},
		{
			name: "no cross-repo config",
			configMap: map[string]any{
				"dispatch-workflow": map[string]any{
					"workflows": []any{"worker"},
					"max":       2,
				},
			},
			expectedRepo:  "",
			expectedRepos: nil,
			expectedRefs:  []string{DefaultDispatchWorkflowAllowedRef},
			expectedToken: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := new(safeOutputDecoder).parseDispatchWorkflowConfig(tt.configMap)

			require.NotNil(t, cfg, "config should not be nil")
			assert.Equal(t, tt.expectedRepo, cfg.TargetRepoSlug, "TargetRepoSlug mismatch")
			assert.Equal(t, tt.expectedRepos, cfg.AllowedRepos, "AllowedRepos mismatch")
			assert.Equal(t, tt.expectedRefs, cfg.AllowedRefs, "AllowedRefs mismatch")
			assert.Equal(t, tt.expectedToken, cfg.GitHubToken, "GitHubToken mismatch")
		})
	}
}

func TestDispatchWorkflowConfigShorthandUsesDefaultBranchRef(t *testing.T) {

	cfg := new(safeOutputDecoder).parseDispatchWorkflowConfig(map[string]any{
		"dispatch-workflow": []any{"worker"},
	})

	require.NotNil(t, cfg)
	assert.Equal(t, []string{DefaultDispatchWorkflowAllowedRef}, cfg.AllowedRefs)
}

// TestCreateCodeScanningAlertConfigTargetRepo verifies that create-code-scanning-alert
// correctly parses target-repo and allowed-repos fields.
func TestCreateCodeScanningAlertConfigTargetRepo(t *testing.T) {

	tests := []struct {
		name           string
		configMap      map[string]any
		expectedRepo   string
		expectedRepos  []string
		expectedToken  string
		expectedDriver string
	}{
		{
			name: "target-repo and allowed-repos configured",
			configMap: map[string]any{
				"create-code-scanning-alert": map[string]any{
					"max":           10,
					"target-repo":   "githubnext/gh-aw-side-repo",
					"allowed-repos": []any{"githubnext/gh-aw-side-repo"},
					"github-token":  "${{ secrets.TEMP_USER_PAT }}",
				},
			},
			expectedRepo:   "githubnext/gh-aw-side-repo",
			expectedRepos:  []string{"githubnext/gh-aw-side-repo"},
			expectedToken:  "${{ secrets.TEMP_USER_PAT }}",
			expectedDriver: "",
		},
		{
			name: "driver and target-repo configured",
			configMap: map[string]any{
				"create-code-scanning-alert": map[string]any{
					"driver":      "My Scanner",
					"target-repo": "owner/other-repo",
				},
			},
			expectedRepo:   "owner/other-repo",
			expectedRepos:  nil,
			expectedToken:  "",
			expectedDriver: "My Scanner",
		},
		{
			name: "no cross-repo config",
			configMap: map[string]any{
				"create-code-scanning-alert": map[string]any{
					"max": 5,
				},
			},
			expectedRepo:  "",
			expectedRepos: nil,
			expectedToken: "",
		},
		{
			name: "nil config value",
			configMap: map[string]any{
				"create-code-scanning-alert": nil,
			},
			expectedRepo:  "",
			expectedRepos: nil,
			expectedToken: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := new(safeOutputDecoder).parseCodeScanningAlertsConfig(tt.configMap)

			require.NotNil(t, cfg, "config should not be nil")
			assert.Equal(t, tt.expectedRepo, cfg.TargetRepoSlug, "TargetRepoSlug mismatch")
			assert.Equal(t, tt.expectedRepos, cfg.AllowedRepos, "AllowedRepos mismatch")
			assert.Equal(t, tt.expectedToken, cfg.GitHubToken, "GitHubToken mismatch")
			if tt.expectedDriver != "" {
				assert.Equal(t, tt.expectedDriver, cfg.Driver, "Driver mismatch")
			}
		})
	}
}

// TestPushToPullRequestBranchConfigTargetRepo verifies that push-to-pull-request-branch
// correctly parses target-repo and allowed-repos fields.
func TestPushToPullRequestBranchConfigTargetRepo(t *testing.T) {

	tests := []struct {
		name          string
		configMap     map[string]any
		expectedRepo  string
		expectedRepos []string
		expectedToken string
	}{
		{
			name: "target-repo and allowed-repos configured",
			configMap: map[string]any{
				"push-to-pull-request-branch": map[string]any{
					"target-repo":   "githubnext/gh-aw-side-repo",
					"allowed-repos": []any{"githubnext/gh-aw-side-repo"},
					"github-token":  "${{ secrets.TEMP_USER_PAT }}",
				},
			},
			expectedRepo:  "githubnext/gh-aw-side-repo",
			expectedRepos: []string{"githubnext/gh-aw-side-repo"},
			expectedToken: "${{ secrets.TEMP_USER_PAT }}",
		},
		{
			name: "multiple allowed repos",
			configMap: map[string]any{
				"push-to-pull-request-branch": map[string]any{
					"target-repo":   "org/primary-repo",
					"allowed-repos": []any{"org/primary-repo", "org/secondary-repo"},
				},
			},
			expectedRepo:  "org/primary-repo",
			expectedRepos: []string{"org/primary-repo", "org/secondary-repo"},
			expectedToken: "",
		},
		{
			name: "no cross-repo config",
			configMap: map[string]any{
				"push-to-pull-request-branch": map[string]any{
					"target": "triggering",
				},
			},
			expectedRepo:  "",
			expectedRepos: nil,
			expectedToken: "",
		},
		{
			name: "nil push-to-pull-request-branch config",
			configMap: map[string]any{
				"push-to-pull-request-branch": nil,
			},
			expectedRepo:  "",
			expectedRepos: nil,
			expectedToken: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := new(safeOutputDecoder).parsePushToPullRequestBranchConfig(tt.configMap)

			require.NotNil(t, cfg, "config should not be nil")
			assert.Equal(t, tt.expectedRepo, cfg.TargetRepoSlug, "TargetRepoSlug mismatch")
			assert.Equal(t, tt.expectedRepos, cfg.AllowedRepos, "AllowedRepos mismatch")
			assert.Equal(t, tt.expectedToken, cfg.GitHubToken, "GitHubToken mismatch")
		})
	}
}

// TestMergePullRequestConfigTargetRepo verifies that merge-pull-request
// correctly parses target-repo and allowed-repos fields.
func TestMergePullRequestConfigTargetRepo(t *testing.T) {

	tests := []struct {
		name           string
		configMap      map[string]any
		expectedRepo   string
		expectedRepos  []string
		expectedToken  string
		expectedTarget string
	}{
		{
			name: "target, target-repo and allowed-repos configured",
			configMap: map[string]any{
				"merge-pull-request": map[string]any{
					"target":        "*",
					"target-repo":   "githubnext/gh-aw-side-repo",
					"allowed-repos": []any{"githubnext/gh-aw-side-repo", "github/docs"},
					"github-token":  "${{ secrets.TEMP_USER_PAT }}",
				},
			},
			expectedTarget: "*",
			expectedRepo:   "githubnext/gh-aw-side-repo",
			expectedRepos:  []string{"githubnext/gh-aw-side-repo", "github/docs"},
			expectedToken:  "${{ secrets.TEMP_USER_PAT }}",
		},
		{
			name: "no cross-repo config",
			configMap: map[string]any{
				"merge-pull-request": map[string]any{
					"required-labels": []any{"safe-to-merge"},
				},
			},
			expectedTarget: "",
			expectedRepo:   "",
			expectedRepos:  nil,
			expectedToken:  "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := new(safeOutputDecoder).parseMergePullRequestConfig(tt.configMap)

			require.NotNil(t, cfg, "config should not be nil")
			assert.Equal(t, tt.expectedTarget, cfg.Target, "Target mismatch")
			assert.Equal(t, tt.expectedRepo, cfg.TargetRepoSlug, "TargetRepoSlug mismatch")
			assert.Equal(t, tt.expectedRepos, cfg.AllowedRepos, "AllowedRepos mismatch")
			assert.Equal(t, tt.expectedToken, cfg.GitHubToken, "GitHubToken mismatch")
		})
	}
}

// TestUpdateIssueConfigGitHubToken verifies that update-issue correctly parses the github-token field.
func TestUpdateIssueConfigGitHubToken(t *testing.T) {

	tests := []struct {
		name          string
		configMap     map[string]any
		expectedToken string
		expectedRepo  string
		expectedRepos []string
	}{
		{
			name: "github-token and allowed-repos configured",
			configMap: map[string]any{
				"update-issue": map[string]any{
					"target-repo":   "githubnext/gh-aw-side-repo",
					"allowed-repos": []any{"githubnext/gh-aw-side-repo"},
					"github-token":  "${{ secrets.TEMP_USER_PAT }}",
				},
			},
			expectedToken: "${{ secrets.TEMP_USER_PAT }}",
			expectedRepo:  "githubnext/gh-aw-side-repo",
			expectedRepos: []string{"githubnext/gh-aw-side-repo"},
		},
		{
			name: "no token or cross-repo",
			configMap: map[string]any{
				"update-issue": map[string]any{
					"body": true,
				},
			},
			expectedToken: "",
			expectedRepo:  "",
			expectedRepos: nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := new(safeOutputDecoder).parseUpdateIssuesConfig(tt.configMap)

			require.NotNil(t, cfg, "config should not be nil")
			assert.Equal(t, tt.expectedToken, cfg.GitHubToken, "GitHubToken mismatch")
			assert.Equal(t, tt.expectedRepo, cfg.TargetRepoSlug, "TargetRepoSlug mismatch")
			assert.Equal(t, tt.expectedRepos, cfg.AllowedRepos, "AllowedRepos mismatch")
		})
	}
}

// TestLinkSubIssueConfigTargetRepo verifies that link-sub-issue correctly parses
// target-repo and allowed-repos fields, including GitHub Actions expressions for allowed-repos.
func TestLinkSubIssueConfigTargetRepo(t *testing.T) {

	tests := []struct {
		name          string
		configMap     map[string]any
		expectedRepo  string
		expectedRepos []string
		expectedToken string
	}{
		{
			name: "target-repo and allowed-repos configured",
			configMap: map[string]any{
				"link-sub-issue": map[string]any{
					"target-repo":   "githubnext/gh-aw-side-repo",
					"allowed-repos": []any{"githubnext/gh-aw-side-repo"},
					"github-token":  "${{ secrets.TEMP_USER_PAT }}",
				},
			},
			expectedRepo:  "githubnext/gh-aw-side-repo",
			expectedRepos: []string{"githubnext/gh-aw-side-repo"},
			expectedToken: "${{ secrets.TEMP_USER_PAT }}",
		},
		{
			name: "multiple allowed repos",
			configMap: map[string]any{
				"link-sub-issue": map[string]any{
					"target-repo":   "org/primary-repo",
					"allowed-repos": []any{"org/primary-repo", "org/secondary-repo"},
				},
			},
			expectedRepo:  "org/primary-repo",
			expectedRepos: []string{"org/primary-repo", "org/secondary-repo"},
			expectedToken: "",
		},
		{
			name: "allowed-repos as GitHub Actions expression",
			configMap: map[string]any{
				"link-sub-issue": map[string]any{
					"target-repo":   "${{ inputs.target_repo }}",
					"allowed-repos": "${{ inputs['allowed-repos'] }}",
				},
			},
			expectedRepo:  "${{ inputs.target_repo }}",
			expectedRepos: []string{"${{ inputs['allowed-repos'] }}"},
			expectedToken: "",
		},
		{
			name: "no cross-repo config",
			configMap: map[string]any{
				"link-sub-issue": map[string]any{
					"max": 5,
				},
			},
			expectedRepo:  "",
			expectedRepos: nil,
			expectedToken: "",
		},
		{
			name: "nil config value",
			configMap: map[string]any{
				"link-sub-issue": nil,
			},
			expectedRepo:  "",
			expectedRepos: nil,
			expectedToken: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := new(safeOutputDecoder).parseLinkSubIssueConfig(tt.configMap)

			require.NotNil(t, cfg, "config should not be nil")
			assert.Equal(t, tt.expectedRepo, cfg.TargetRepoSlug, "TargetRepoSlug mismatch")
			assert.Equal(t, tt.expectedRepos, cfg.AllowedRepos, "AllowedRepos mismatch")
			assert.Equal(t, tt.expectedToken, cfg.GitHubToken, "GitHubToken mismatch")
		})
	}
}
