//go:build !integration

package workflow

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestAddCommentGitHubTokenInHandlerConfig verifies that github-token is included in
// the handler manager config JSON for add-comment.
func TestAddCommentGitHubTokenInHandlerConfig(t *testing.T) {
	compiler := NewCompiler()

	workflowData := &WorkflowData{
		DisplayName: "Test",
		SafeOutputs: &SafeOutputsConfig{
			AddComments: &AddCommentsConfig{
				BaseSafeOutputConfig: BaseSafeOutputConfig{
					GitHubToken: "${{ secrets.TEMP_USER_PAT }}",
				},
				TargetRepoSlug: "githubnext/gh-aw-side-repo",
				AllowedRepos:   []string{"githubnext/gh-aw-side-repo"},
			},
		},
	}

	var steps []string
	compiler.standaloneSteps().addHandlerManagerConfigEnvVar(&steps, workflowData)

	require.NotEmpty(t, steps, "steps should not be empty")
	stepsContent := strings.Join(steps, "")

	// Extract and parse the handler config JSON
	handlerConfig := extractHandlerConfig(t, stepsContent)

	addComment, ok := handlerConfig["add_comment"]
	require.True(t, ok, "add_comment config should be present")

	assert.Equal(t, "${{ secrets.TEMP_USER_PAT }}", addComment["github-token"], "github-token should be in handler config")
	assert.Equal(t, "githubnext/gh-aw-side-repo", addComment["target-repo"], "target-repo should be in handler config")

	allowedRepos, ok := addComment["allowed_repos"]
	require.True(t, ok, "allowed_repos should be present")
	assert.Contains(t, allowedRepos, "githubnext/gh-aw-side-repo", "allowed_repos should contain the repo")
}

// TestCreateIssueGitHubTokenInHandlerConfig verifies that github-token is included in
// the handler manager config JSON for create-issue.
func TestCreateIssueGitHubTokenInHandlerConfig(t *testing.T) {
	compiler := NewCompiler()

	workflowData := &WorkflowData{
		DisplayName: "Test",
		SafeOutputs: &SafeOutputsConfig{
			CreateIssues: &CreateIssuesConfig{
				BaseSafeOutputConfig: BaseSafeOutputConfig{
					GitHubToken: "${{ secrets.TEMP_USER_PAT }}",
				},
				TargetRepoSlug: "githubnext/gh-aw-side-repo",
				AllowedRepos:   []string{"githubnext/gh-aw-side-repo"},
			},
		},
	}

	var steps []string
	compiler.standaloneSteps().addHandlerManagerConfigEnvVar(&steps, workflowData)

	require.NotEmpty(t, steps)
	handlerConfig := extractHandlerConfig(t, strings.Join(steps, ""))

	createIssue, ok := handlerConfig["create_issue"]
	require.True(t, ok, "create_issue config should be present")

	assert.Equal(t, "${{ secrets.TEMP_USER_PAT }}", createIssue["github-token"], "github-token should be in handler config")
	assert.Equal(t, "githubnext/gh-aw-side-repo", createIssue["target-repo"], "target-repo should be in handler config")
}

// TestCreateDiscussionGitHubTokenInHandlerConfig verifies that github-token is included in
// the handler manager config JSON for create-discussion.
func TestCreateDiscussionGitHubTokenInHandlerConfig(t *testing.T) {
	compiler := NewCompiler()

	workflowData := &WorkflowData{
		DisplayName: "Test",
		SafeOutputs: &SafeOutputsConfig{
			CreateDiscussions: &CreateDiscussionsConfig{
				BaseSafeOutputConfig: BaseSafeOutputConfig{
					GitHubToken: "${{ secrets.TEMP_USER_PAT }}",
				},
				TargetRepoSlug: "githubnext/gh-aw-side-repo",
				AllowedRepos:   []string{"githubnext/gh-aw-side-repo"},
			},
		},
	}

	var steps []string
	compiler.standaloneSteps().addHandlerManagerConfigEnvVar(&steps, workflowData)

	require.NotEmpty(t, steps)
	handlerConfig := extractHandlerConfig(t, strings.Join(steps, ""))

	createDiscussion, ok := handlerConfig["create_discussion"]
	require.True(t, ok, "create_discussion config should be present")

	assert.Equal(t, "${{ secrets.TEMP_USER_PAT }}", createDiscussion["github-token"], "github-token should be in handler config")
}

// TestCreateCodeScanningAlertCrossRepoInHandlerConfig verifies that target-repo, allowed-repos,
// and github-token are included in the handler manager config for create-code-scanning-alert.
func TestCreateCodeScanningAlertCrossRepoInHandlerConfig(t *testing.T) {
	compiler := NewCompiler()

	workflowData := &WorkflowData{
		DisplayName: "Test",
		SafeOutputs: &SafeOutputsConfig{
			CreateCodeScanningAlerts: &CreateCodeScanningAlertsConfig{
				BaseSafeOutputConfig: BaseSafeOutputConfig{
					GitHubToken: "${{ secrets.TEMP_USER_PAT }}",
				},
				TargetRepoSlug: "githubnext/gh-aw-side-repo",
				AllowedRepos:   []string{"githubnext/gh-aw-side-repo"},
				Driver:         "test-scanner",
			},
		},
	}

	var steps []string
	compiler.standaloneSteps().addHandlerManagerConfigEnvVar(&steps, workflowData)

	require.NotEmpty(t, steps)
	handlerConfig := extractHandlerConfig(t, strings.Join(steps, ""))

	alert, ok := handlerConfig["create_code_scanning_alert"]
	require.True(t, ok, "create_code_scanning_alert config should be present")

	assert.Equal(t, "${{ secrets.TEMP_USER_PAT }}", alert["github-token"], "github-token should be in handler config")
	assert.Equal(t, "githubnext/gh-aw-side-repo", alert["target-repo"], "target-repo should be in handler config")
	assert.Equal(t, "test-scanner", alert["driver"], "driver should be in handler config")

	allowedRepos, ok := alert["allowed_repos"]
	require.True(t, ok, "allowed_repos should be present")
	assert.Contains(t, allowedRepos, "githubnext/gh-aw-side-repo", "allowed_repos should contain the repo")
}

// TestUpdateIssueGitHubTokenInHandlerConfig verifies that github-token is included in
// the handler manager config JSON for update-issue.
func TestUpdateIssueGitHubTokenInHandlerConfig(t *testing.T) {
	compiler := NewCompiler()

	bodyVal := true
	workflowData := &WorkflowData{
		DisplayName: "Test",
		SafeOutputs: &SafeOutputsConfig{
			UpdateIssues: &UpdateIssuesConfig{
				UpdateEntityConfig: UpdateEntityConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{
						GitHubToken: "${{ secrets.TEMP_USER_PAT }}",
					},
					SafeOutputTargetConfig: SafeOutputTargetConfig{
						TargetRepoSlug: "githubnext/gh-aw-side-repo",
						AllowedRepos:   []string{"githubnext/gh-aw-side-repo"},
					},
				},
				Body: &bodyVal,
			},
		},
	}

	var steps []string
	compiler.standaloneSteps().addHandlerManagerConfigEnvVar(&steps, workflowData)

	require.NotEmpty(t, steps)
	handlerConfig := extractHandlerConfig(t, strings.Join(steps, ""))

	updateIssue, ok := handlerConfig["update_issue"]
	require.True(t, ok, "update_issue config should be present")

	assert.Equal(t, "${{ secrets.TEMP_USER_PAT }}", updateIssue["github-token"], "github-token should be in handler config")
	assert.Equal(t, "githubnext/gh-aw-side-repo", updateIssue["target-repo"], "target-repo should be in handler config")

	allowedRepos, ok := updateIssue["allowed_repos"]
	require.True(t, ok, "allowed_repos should be present")
	assert.Contains(t, allowedRepos, "githubnext/gh-aw-side-repo", "allowed_repos should contain the repo")
}

// TestMergePullRequestCrossRepoInHandlerConfig verifies that target-repo and allowed-repos
// are included in the handler manager config JSON for merge-pull-request.
func TestMergePullRequestCrossRepoInHandlerConfig(t *testing.T) {
	compiler := NewCompiler()

	workflowData := &WorkflowData{
		DisplayName: "Test",
		SafeOutputs: &SafeOutputsConfig{
			MergePullRequest: &MergePullRequestConfig{
				BaseSafeOutputConfig: BaseSafeOutputConfig{
					GitHubToken: "${{ secrets.TEMP_USER_PAT }}",
				},
				SafeOutputTargetConfig: SafeOutputTargetConfig{
					Target:         "*",
					TargetRepoSlug: "githubnext/gh-aw-side-repo",
					AllowedRepos:   []string{"githubnext/gh-aw-side-repo"},
				},
			},
		},
	}

	var steps []string
	compiler.standaloneSteps().addHandlerManagerConfigEnvVar(&steps, workflowData)

	require.NotEmpty(t, steps)
	handlerConfig := extractHandlerConfig(t, strings.Join(steps, ""))

	mergePR, ok := handlerConfig["merge_pull_request"]
	require.True(t, ok, "merge_pull_request config should be present")

	assert.Equal(t, "*", mergePR["target"], "target should be in handler config")

	assert.Equal(t, "githubnext/gh-aw-side-repo", mergePR["target-repo"], "target-repo should be in handler config")

	allowedRepos, ok := mergePR["allowed_repos"]
	require.True(t, ok, "allowed_repos should be present")
	assert.Contains(t, allowedRepos, "githubnext/gh-aw-side-repo", "allowed_repos should contain the repo")
}

// TestPushToPullRequestBranchCrossRepoInHandlerConfig verifies that target-repo and allowed-repos
// are included in the handler manager config JSON for push-to-pull-request-branch.
func TestPushToPullRequestBranchCrossRepoInHandlerConfig(t *testing.T) {
	compiler := NewCompiler()

	workflowData := &WorkflowData{
		DisplayName: "Test",
		SafeOutputs: &SafeOutputsConfig{
			PushToPullRequestBranch: &PushToPullRequestBranchConfig{
				BaseSafeOutputConfig: BaseSafeOutputConfig{
					GitHubToken: "${{ secrets.TEMP_USER_PAT }}",
				},
				TargetRepoSlug: "githubnext/gh-aw-side-repo",
				AllowedRepos:   []string{"githubnext/gh-aw-side-repo"},
			},
		},
	}

	var steps []string
	compiler.standaloneSteps().addHandlerManagerConfigEnvVar(&steps, workflowData)

	require.NotEmpty(t, steps)
	handlerConfig := extractHandlerConfig(t, strings.Join(steps, ""))

	pushBranch, ok := handlerConfig["push_to_pull_request_branch"]
	require.True(t, ok, "push_to_pull_request_branch config should be present")

	assert.Equal(t, "githubnext/gh-aw-side-repo", pushBranch["target-repo"], "target-repo should be in handler config")

	allowedRepos, ok := pushBranch["allowed_repos"]
	require.True(t, ok, "allowed_repos should be present")
	assert.Contains(t, allowedRepos, "githubnext/gh-aw-side-repo", "allowed_repos should contain the repo")
}

// TestDispatchWorkflowCrossRepoInHandlerConfig verifies that target-repo, allowed-repos,
// and github-token are included in the handler manager config JSON for dispatch-workflow.
func TestDispatchWorkflowCrossRepoInHandlerConfig(t *testing.T) {
	compiler := NewCompiler()

	workflowData := &WorkflowData{
		DisplayName: "Test",
		SafeOutputs: &SafeOutputsConfig{
			DispatchWorkflow: &DispatchWorkflowConfig{
				BaseSafeOutputConfig: BaseSafeOutputConfig{
					GitHubToken: "${{ secrets.TEMP_USER_PAT }}",
				},
				Workflows:      []string{"worker"},
				TargetRepoSlug: "githubnext/gh-aw-side-repo",
				AllowedRepos:   []string{"githubnext/gh-aw-side-repo"},
				AllowedRefs:    []string{"refs/heads/release/*"},
			},
		},
	}

	var steps []string
	compiler.standaloneSteps().addHandlerManagerConfigEnvVar(&steps, workflowData)

	require.NotEmpty(t, steps)
	handlerConfig := extractHandlerConfig(t, strings.Join(steps, ""))

	dispatchWorkflow, ok := handlerConfig["dispatch_workflow"]
	require.True(t, ok, "dispatch_workflow config should be present")

	assert.Equal(t, "${{ secrets.TEMP_USER_PAT }}", dispatchWorkflow["github-token"], "github-token should be in handler config")
	assert.Equal(t, "githubnext/gh-aw-side-repo", dispatchWorkflow["target-repo"], "target-repo should be in handler config")

	allowedRepos, ok := dispatchWorkflow["allowed_repos"]
	require.True(t, ok, "allowed_repos should be present")
	assert.Contains(t, allowedRepos, "githubnext/gh-aw-side-repo", "allowed_repos should contain the repo")

	allowedRefs, ok := dispatchWorkflow["allowed_refs"]
	require.True(t, ok, "allowed_refs should be present")
	assert.Contains(t, allowedRefs, "refs/heads/release/*", "allowed_refs should contain the ref glob")
}

func TestWorkflowCallDispatchRepoFallsBackWhenActivationOutputMissing(t *testing.T) {
	compiler := NewCompiler()
	data := &WorkflowData{
		Triggers: TriggerSummary{YAML: "on:\n  workflow_call:\n"},
		SafeOutputs: &SafeOutputsConfig{
			DispatchWorkflow: &DispatchWorkflowConfig{Workflows: []string{"worker"}},
		},
	}

	var steps []string
	compiler.standaloneSteps().addHandlerManagerConfigEnvVar(&steps, data)
	config := extractHandlerConfig(t, strings.Join(steps, ""))
	assert.Equal(t, "${{ needs.activation.outputs.target_repo || github.repository }}",
		config["dispatch_workflow"]["target-repo"])
}

// TestHandlerManagerStepPerOutputTokenInHandlerConfig verifies that per-output tokens
// (e.g., add-comment.github-token) are wired into the handler config JSON (GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG)
// but NOT used as the step-level with.github-token. The step-level token follows the same
// precedence as github_token.go: project token > global safe-outputs token > magic secrets.
func TestHandlerManagerStepPerOutputTokenInHandlerConfig(t *testing.T) {
	compiler := NewCompiler()

	tests := []struct {
		name                      string
		safeOutputs               *SafeOutputsConfig
		expectedInHandlerConfig   []string // tokens that should appear in handler config JSON
		expectedNotInWithToken    string   // token that should NOT be in with.github-token (per-output tokens)
		expectedStepLevelFallback string   // step-level token should use this instead
	}{
		{
			name: "add-comment token appears in handler config JSON, not step-level",
			safeOutputs: &SafeOutputsConfig{
				AddComments: &AddCommentsConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{
						GitHubToken: "${{ secrets.TEMP_USER_PAT }}",
					},
					TargetRepoSlug: "githubnext/gh-aw-side-repo",
					AllowedRepos:   []string{"githubnext/gh-aw-side-repo"},
				},
			},
			expectedInHandlerConfig:   []string{"TEMP_USER_PAT"},
			expectedNotInWithToken:    "github-token: ${{ secrets.TEMP_USER_PAT }}",
			expectedStepLevelFallback: "GH_AW_GITHUB_TOKEN",
		},
		{
			name: "create-issue token appears in handler config JSON, not step-level",
			safeOutputs: &SafeOutputsConfig{
				CreateIssues: &CreateIssuesConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{
						GitHubToken: "${{ secrets.TEMP_USER_PAT }}",
					},
					TargetRepoSlug: "githubnext/gh-aw-side-repo",
					AllowedRepos:   []string{"githubnext/gh-aw-side-repo"},
				},
			},
			expectedInHandlerConfig:   []string{"TEMP_USER_PAT"},
			expectedNotInWithToken:    "github-token: ${{ secrets.TEMP_USER_PAT }}",
			expectedStepLevelFallback: "GH_AW_GITHUB_TOKEN",
		},
		{
			name: "global safe-outputs token is used for step-level with.github-token",
			safeOutputs: &SafeOutputsConfig{
				GitHubToken: "${{ secrets.GLOBAL_PAT }}",
				AddComments: &AddCommentsConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{
						GitHubToken: "${{ secrets.PER_OUTPUT_PAT }}",
					},
				},
			},
			// Both tokens should appear in step content
			expectedInHandlerConfig: []string{"GLOBAL_PAT", "PER_OUTPUT_PAT"},
			// Step-level should use global, not per-output
			expectedNotInWithToken:    "github-token: ${{ secrets.PER_OUTPUT_PAT }}",
			expectedStepLevelFallback: "GLOBAL_PAT",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			workflowData := &WorkflowData{
				DisplayName: "Test",
				SafeOutputs: tt.safeOutputs,
			}

			steps, err := compiler.standaloneSteps().buildHandlerManagerStep(workflowData)
			require.NoError(t, err)
			stepsContent := strings.Join(steps, "")

			// Verify tokens appear somewhere in the step content (handler config JSON)
			for _, token := range tt.expectedInHandlerConfig {
				assert.Contains(t, stepsContent, token,
					"handler manager step should include token %q in step content", token)
			}

			// Verify per-output token is NOT used as the step-level with.github-token
			if tt.expectedNotInWithToken != "" {
				assert.NotContains(t, stepsContent, tt.expectedNotInWithToken,
					"per-output token should not be used directly as step-level with.github-token")
			}

			// Verify the step-level token uses the expected fallback
			if tt.expectedStepLevelFallback != "" {
				// Extract just the "with:" section to check step-level token
				withIdx := strings.Index(stepsContent, "        with:\n")
				if withIdx >= 0 {
					withSection := stepsContent[withIdx : withIdx+200]
					assert.Contains(t, withSection, tt.expectedStepLevelFallback,
						"step-level with.github-token should use %q", tt.expectedStepLevelFallback)
				}
			}
		})
	}
}

// TestParseAllowedRepos verifies the shared array parser for allowed-repos.
func TestParseAllowedRepos(t *testing.T) {
	tests := []struct {
		name     string
		input    map[string]any
		expected []string
	}{
		{
			name: "single repo as array",
			input: map[string]any{
				"allowed-repos": []any{"owner/repo"},
			},
			expected: []string{"owner/repo"},
		},
		{
			name: "multiple repos",
			input: map[string]any{
				"allowed-repos": []any{"owner/repo1", "owner/repo2", "other-owner/repo3"},
			},
			expected: []string{"owner/repo1", "owner/repo2", "other-owner/repo3"},
		},
		{
			name: "allowed-repos as []string",
			input: map[string]any{
				"allowed-repos": []string{"owner/repo1", "owner/repo2"},
			},
			expected: []string{"owner/repo1", "owner/repo2"},
		},
		{
			name:     "no allowed-repos key",
			input:    map[string]any{},
			expected: nil,
		},
		{
			name: "empty allowed-repos array",
			input: map[string]any{
				"allowed-repos": []any{},
			},
			expected: nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := safeoutputs.ParseStringArrayFromConfig(tt.input, "allowed-repos", nil)
			if tt.expected == nil {
				assert.Emptyf(t, result, "ParseStringArrayFromConfig should return nil or empty for: %s", tt.name)
			} else {
				assert.Equal(t, tt.expected, result, "ParseStringArrayFromConfig mismatch")
			}
		})
	}
}

// extractHandlerConfig is a helper that parses the GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG
// JSON from the rendered step strings.
func extractHandlerConfig(t *testing.T, stepsContent string) map[string]map[string]any {
	t.Helper()

	var configJSON string
	for line := range strings.SplitSeq(stepsContent, "\n") {
		if strings.Contains(line, "GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG") {
			parts := strings.SplitN(line, "GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG: ", 2)
			if len(parts) == 2 {
				configJSON = strings.TrimSpace(parts[1])
				configJSON = strings.Trim(configJSON, "\"")
				configJSON = strings.ReplaceAll(configJSON, "\\\"", "\"")
				break
			}
		}
	}

	require.NotEmpty(t, configJSON, "GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG env var not found in steps")

	var result map[string]map[string]any
	err := json.Unmarshal([]byte(configJSON), &result)
	require.NoError(t, err, "Handler config JSON should be valid: %s", configJSON)

	return result
}
