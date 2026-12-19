//go:build !integration

package workflow

import (
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestComputePermissionsForSafeOutputs(t *testing.T) {
	tests := []struct {
		name        string
		safeOutputs *SafeOutputsConfig
		expected    map[PermissionScope]PermissionLevel
	}{
		{
			name:        "nil safe outputs returns empty permissions",
			safeOutputs: nil,
			expected:    map[PermissionScope]PermissionLevel{},
		},
		{
			name: "create-issue only - no discussions permission",
			safeOutputs: &SafeOutputsConfig{
				CreateIssues: &CreateIssuesConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("1")},
				},
			},
			expected: map[PermissionScope]PermissionLevel{
				PermissionIssues: PermissionWrite,
			},
		},
		{
			name: "create-discussion requires discussions permission",
			safeOutputs: &SafeOutputsConfig{
				CreateDiscussions: &CreateDiscussionsConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("1")},
				},
			},
			expected: map[PermissionScope]PermissionLevel{
				PermissionIssues:      PermissionWrite,
				PermissionDiscussions: PermissionWrite,
			},
		},
		{
			name: "close-discussion requires discussions permission",
			safeOutputs: &SafeOutputsConfig{
				CloseDiscussions: &CloseDiscussionsConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("1")},
				},
			},
			expected: map[PermissionScope]PermissionLevel{
				PermissionDiscussions: PermissionWrite,
			},
		},
		{
			name: "update-discussion requires discussions permission",
			safeOutputs: &SafeOutputsConfig{
				UpdateDiscussions: &UpdateDiscussionsConfig{
					UpdateEntityConfig: UpdateEntityConfig{
						BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("1")},
					},
				},
			},
			expected: map[PermissionScope]PermissionLevel{
				PermissionDiscussions: PermissionWrite,
			},
		},
		{
			name: "add-comment default - includes pull-requests, excludes discussions",
			safeOutputs: &SafeOutputsConfig{
				AddComments: &AddCommentsConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("1")},
				},
			},
			expected: map[PermissionScope]PermissionLevel{
				PermissionIssues:       PermissionWrite,
				PermissionPullRequests: PermissionWrite,
			},
		},
		{
			name: "add-comment with discussions:true - includes discussions permission",
			safeOutputs: &SafeOutputsConfig{
				AddComments: &AddCommentsConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("1")},
					Discussions:          new(true),
				},
			},
			expected: map[PermissionScope]PermissionLevel{
				PermissionIssues:       PermissionWrite,
				PermissionPullRequests: PermissionWrite,
				PermissionDiscussions:  PermissionWrite,
			},
		},
		{
			name: "add-comment with discussions:false - no discussions permission",
			safeOutputs: &SafeOutputsConfig{
				AddComments: &AddCommentsConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("1")},
					Discussions:          new(false),
				},
			},
			expected: map[PermissionScope]PermissionLevel{
				PermissionIssues:       PermissionWrite,
				PermissionPullRequests: PermissionWrite,
			},
		},
		{
			name: "add-comment with pull-requests:false - no pull-requests permission and no discussions by default",
			safeOutputs: &SafeOutputsConfig{
				AddComments: &AddCommentsConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("1")},
					PullRequests:         new(false),
				},
			},
			expected: map[PermissionScope]PermissionLevel{
				PermissionIssues: PermissionWrite,
			},
		},
		{
			name: "add-comment with issues:false - read permission for PR target author lookup",
			safeOutputs: &SafeOutputsConfig{
				AddComments: &AddCommentsConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("1")},
					Issues:               ptrBool(false),
				},
			},
			expected: map[PermissionScope]PermissionLevel{
				PermissionIssues:       PermissionRead,
				PermissionPullRequests: PermissionWrite,
			},
		},
		{
			name: "hide-comment default - excludes discussions permission",
			safeOutputs: &SafeOutputsConfig{
				HideComment: &HideCommentConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("1")},
				},
			},
			expected: map[PermissionScope]PermissionLevel{
				PermissionIssues: PermissionWrite,
			},
		},
		{
			name: "hide-comment with discussions:true - includes discussions permission",
			safeOutputs: &SafeOutputsConfig{
				HideComment: &HideCommentConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("1")},
					Discussions:          ptrBool(true),
				},
			},
			expected: map[PermissionScope]PermissionLevel{
				PermissionIssues:      PermissionWrite,
				PermissionDiscussions: PermissionWrite,
			},
		},
		{
			name: "hide-comment with discussions:false - no discussions permission",
			safeOutputs: &SafeOutputsConfig{
				HideComment: &HideCommentConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("1")},
					Discussions:          ptrBool(false),
				},
			},
			expected: map[PermissionScope]PermissionLevel{
				PermissionIssues: PermissionWrite,
			},
		},
		{
			name: "add-labels only - no discussions permission",
			safeOutputs: &SafeOutputsConfig{
				AddLabels: &AddLabelsConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("5")},
				},
			},
			expected: map[PermissionScope]PermissionLevel{
				PermissionIssues:       PermissionWrite,
				PermissionPullRequests: PermissionWrite,
			},
		},
		{
			name: "add-labels with pull-requests:false - no pull-requests permission",
			safeOutputs: &SafeOutputsConfig{
				AddLabels: &AddLabelsConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("5")},
					PullRequests:         ptrBool(false),
				},
			},
			expected: map[PermissionScope]PermissionLevel{
				PermissionIssues: PermissionWrite,
			},
		},
		{
			name: "add-labels with issues:false - no issues permission",
			safeOutputs: &SafeOutputsConfig{
				AddLabels: &AddLabelsConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("5")},
					Issues:               ptrBool(false),
				},
			},
			expected: map[PermissionScope]PermissionLevel{
				PermissionPullRequests: PermissionWrite,
			},
		},
		{
			name: "remove-labels only - no discussions permission",
			safeOutputs: &SafeOutputsConfig{
				RemoveLabels: &RemoveLabelsConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("2")},
				},
			},
			expected: map[PermissionScope]PermissionLevel{
				PermissionIssues:       PermissionWrite,
				PermissionPullRequests: PermissionWrite,
			},
		},
		{
			name: "remove-labels with pull-requests:false - no pull-requests permission",
			safeOutputs: &SafeOutputsConfig{
				RemoveLabels: &RemoveLabelsConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("2")},
					PullRequests:         ptrBool(false),
				},
			},
			expected: map[PermissionScope]PermissionLevel{
				PermissionIssues: PermissionWrite,
			},
		},
		{
			name: "remove-labels with issues:false - no issues permission",
			safeOutputs: &SafeOutputsConfig{
				RemoveLabels: &RemoveLabelsConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("2")},
					Issues:               ptrBool(false),
				},
			},
			expected: map[PermissionScope]PermissionLevel{
				PermissionPullRequests: PermissionWrite,
			},
		},
		{
			name: "close-issue only - no discussions permission",
			safeOutputs: &SafeOutputsConfig{
				CloseIssues: &CloseIssuesConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("1")},
				},
			},
			expected: map[PermissionScope]PermissionLevel{
				PermissionIssues: PermissionWrite,
			},
		},
		{
			name: "close-pull-request only - no discussions permission",
			safeOutputs: &SafeOutputsConfig{
				ClosePullRequests: &ClosePullRequestsConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("1")},
				},
			},
			expected: map[PermissionScope]PermissionLevel{
				PermissionPullRequests: PermissionWrite,
			},
		},
		{
			name: "update-pull-request without update-branch only requires pull-requests write",
			safeOutputs: &SafeOutputsConfig{
				UpdatePullRequests: &UpdatePullRequestsConfig{
					UpdateEntityConfig: UpdateEntityConfig{
						BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("1")},
					},
				},
			},
			expected: map[PermissionScope]PermissionLevel{
				PermissionPullRequests: PermissionWrite,
			},
		},
		{
			name: "update-pull-request with update-branch requires contents write",
			safeOutputs: &SafeOutputsConfig{
				UpdatePullRequests: &UpdatePullRequestsConfig{
					UpdateEntityConfig: UpdateEntityConfig{
						BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("1")},
					},
					UpdateBranch: boolPtr(true),
				},
			},
			expected: map[PermissionScope]PermissionLevel{
				PermissionContents:     PermissionWrite,
				PermissionPullRequests: PermissionWrite,
			},
		},
		{
			name: "create-pull-request with fallback-as-issue (default) - includes issues permission",
			safeOutputs: &SafeOutputsConfig{
				CreatePullRequests: &CreatePullRequestsConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("1")},
				},
			},
			expected: map[PermissionScope]PermissionLevel{
				PermissionContents:     PermissionWrite,
				PermissionIssues:       PermissionWrite,
				PermissionPullRequests: PermissionWrite,
			},
		},
		{
			name: "create-pull-request with fallback-as-issue false - no issues permission",
			safeOutputs: &SafeOutputsConfig{
				CreatePullRequests: &CreatePullRequestsConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("1")},
					FallbackAsIssue:      boolPtr(false),
				},
			},
			expected: map[PermissionScope]PermissionLevel{
				PermissionContents:     PermissionWrite,
				PermissionPullRequests: PermissionWrite,
			},
		},
		{
			name: "push-to-pull-request-branch default fallback - requires pull-requests write",
			safeOutputs: &SafeOutputsConfig{
				PushToPullRequestBranch: &PushToPullRequestBranchConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{},
				},
			},
			expected: map[PermissionScope]PermissionLevel{
				PermissionContents:     PermissionWrite,
				PermissionPullRequests: PermissionWrite,
			},
		},
		{
			name: "push-to-pull-request-branch with fallback-as-pull-request false - requires pull-requests read",
			safeOutputs: &SafeOutputsConfig{
				PushToPullRequestBranch: &PushToPullRequestBranchConfig{
					BaseSafeOutputConfig:  BaseSafeOutputConfig{},
					FallbackAsPullRequest: boolPtr(false),
				},
			},
			expected: map[PermissionScope]PermissionLevel{
				PermissionContents:     PermissionWrite,
				PermissionPullRequests: PermissionRead,
			},
		},
		{
			name: "push-to-pull-request-branch with check-branch-protection false - no administration permission",
			safeOutputs: &SafeOutputsConfig{
				PushToPullRequestBranch: &PushToPullRequestBranchConfig{
					BaseSafeOutputConfig:  BaseSafeOutputConfig{},
					CheckBranchProtection: boolPtr(false),
				},
			},
			expected: map[PermissionScope]PermissionLevel{
				PermissionContents:     PermissionWrite,
				PermissionPullRequests: PermissionWrite,
			},
		},
		{
			name: "push-to-pull-request-branch with check-branch-protection explicit true - no administration permission",
			safeOutputs: &SafeOutputsConfig{
				PushToPullRequestBranch: &PushToPullRequestBranchConfig{
					BaseSafeOutputConfig:  BaseSafeOutputConfig{},
					CheckBranchProtection: boolPtr(true),
				},
			},
			expected: map[PermissionScope]PermissionLevel{
				PermissionContents:     PermissionWrite,
				PermissionPullRequests: PermissionWrite,
			},
		},
		{
			name: "multiple safe outputs without discussions - no discussions permission",
			safeOutputs: &SafeOutputsConfig{
				CreateIssues: &CreateIssuesConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("1")},
				},
				AddLabels: &AddLabelsConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("5")},
				},
				AssignToUser: &AssignToUserConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("1")},
				},
			},
			expected: map[PermissionScope]PermissionLevel{
				PermissionIssues:       PermissionWrite,
				PermissionPullRequests: PermissionWrite,
			},
		},
		{
			name: "multiple safe outputs with one discussion - includes discussions permission",
			safeOutputs: &SafeOutputsConfig{
				CreateIssues: &CreateIssuesConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("1")},
				},
				CreateDiscussions: &CreateDiscussionsConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("1")},
				},
				AddLabels: &AddLabelsConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("5")},
				},
			},
			expected: map[PermissionScope]PermissionLevel{
				PermissionIssues:       PermissionWrite,
				PermissionPullRequests: PermissionWrite,
				PermissionDiscussions:  PermissionWrite,
			},
		},
		{
			name: "upload-asset requires no permissions in safe_outputs job",
			safeOutputs: &SafeOutputsConfig{
				UploadAssets: &UploadAssetsConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("1")},
				},
			},
			expected: map[PermissionScope]PermissionLevel{},
		},
		{
			name: "create-code-scanning-alert requires security-events write",
			safeOutputs: &SafeOutputsConfig{
				CreateCodeScanningAlerts: &CreateCodeScanningAlertsConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("1")},
				},
			},
			expected: map[PermissionScope]PermissionLevel{
				PermissionSecurityEvents: PermissionWrite,
			},
		},
		{
			name: "autofix-code-scanning-alert requires security-events and actions",
			safeOutputs: &SafeOutputsConfig{
				AutofixCodeScanningAlert: &AutofixCodeScanningAlertConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("1")},
				},
			},
			expected: map[PermissionScope]PermissionLevel{
				PermissionSecurityEvents: PermissionWrite,
				PermissionActions:        PermissionRead,
			},
		},
		{
			name: "dispatch-workflow requires actions write",
			safeOutputs: &SafeOutputsConfig{
				DispatchWorkflow: &DispatchWorkflowConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("1")},
				},
			},
			expected: map[PermissionScope]PermissionLevel{
				PermissionActions: PermissionWrite,
			},
		},
		{
			name: "approve-workflow-run with comment enabled requires actions write and pull-requests write",
			safeOutputs: &SafeOutputsConfig{
				ApproveWorkflowRun: &ApproveWorkflowRunConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("1")},
					Comment:              true,
				},
			},
			expected: map[PermissionScope]PermissionLevel{
				PermissionActions:      PermissionWrite,
				PermissionPullRequests: PermissionWrite,
			},
		},
		{
			name: "approve-workflow-run with comment disabled requires actions write and pull-requests read",
			safeOutputs: &SafeOutputsConfig{
				ApproveWorkflowRun: &ApproveWorkflowRunConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("1")},
					Comment:              false,
				},
			},
			expected: map[PermissionScope]PermissionLevel{
				PermissionActions:      PermissionWrite,
				PermissionPullRequests: PermissionRead,
			},
		},
		{
			name: "create-project requires organization-projects write and issues read",
			safeOutputs: &SafeOutputsConfig{
				CreateProjects: &CreateProjectsConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("1")},
				},
			},
			expected: map[PermissionScope]PermissionLevel{
				PermissionOrganizationProj: PermissionWrite,
				PermissionIssues:           PermissionRead,
			},
		},
		{
			name: "update-project requires organization-projects write and issues read",
			safeOutputs: &SafeOutputsConfig{
				UpdateProjects: &UpdateProjectConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("1")},
				},
			},
			expected: map[PermissionScope]PermissionLevel{
				PermissionOrganizationProj: PermissionWrite,
				PermissionIssues:           PermissionRead,
			},
		},
		{
			name: "update-project does not downgrade issues write required by comment and labels handlers",
			safeOutputs: &SafeOutputsConfig{
				AddComments: &AddCommentsConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("1")},
					Issues:               ptrBool(true),
					PullRequests:         ptrBool(false),
					Discussions:          ptrBool(false),
				},
				AddLabels: &AddLabelsConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("4")},
				},
				UpdateProjects: &UpdateProjectConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("1")},
				},
			},
			expected: map[PermissionScope]PermissionLevel{
				PermissionIssues:           PermissionWrite,
				PermissionPullRequests:     PermissionWrite,
				PermissionOrganizationProj: PermissionWrite,
			},
		},
		{
			name: "create-project-status-update requires only organization-projects write",
			safeOutputs: &SafeOutputsConfig{
				CreateProjectStatusUpdates: &CreateProjectStatusUpdateConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("1")},
				},
			},
			expected: map[PermissionScope]PermissionLevel{
				PermissionOrganizationProj: PermissionWrite,
			},
		},
		{
			name: "create-check-run without target requires only checks write",
			safeOutputs: &SafeOutputsConfig{
				CreateCheckRun: &CreateCheckRunConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("1")},
				},
			},
			expected: map[PermissionScope]PermissionLevel{
				PermissionChecks: PermissionWrite,
			},
		},
		{
			name: "create-check-run with target requires checks write and pull-requests read",
			safeOutputs: &SafeOutputsConfig{
				CreateCheckRun: &CreateCheckRunConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("1")},
					Target:               "triggering",
				},
			},
			expected: map[PermissionScope]PermissionLevel{
				PermissionChecks:       PermissionWrite,
				PermissionPullRequests: PermissionRead,
			},
		},
		{
			name: "merge-pull-request without configured checks requires checks read for branch policy",
			safeOutputs: &SafeOutputsConfig{
				MergePullRequest: &MergePullRequestConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("1")},
				},
			},
			expected: map[PermissionScope]PermissionLevel{
				PermissionContents:     PermissionWrite,
				PermissionPullRequests: PermissionWrite,
				PermissionChecks:       PermissionRead,
			},
		},
		{
			name: "update-release requires only contents write",
			safeOutputs: &SafeOutputsConfig{
				UpdateRelease: &UpdateReleaseConfig{
					UpdateEntityConfig: UpdateEntityConfig{
						BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("1")},
					},
				},
			},
			expected: map[PermissionScope]PermissionLevel{
				PermissionContents: PermissionWrite,
			},
		},
		{
			name: "create-agent-session requires only issues write",
			safeOutputs: &SafeOutputsConfig{
				CreateAgentSessions: &CreateAgentSessionConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("1")},
				},
			},
			expected: map[PermissionScope]PermissionLevel{
				PermissionIssues: PermissionWrite,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			permissions := ComputePermissionsForSafeOutputs(tt.safeOutputs)
			require.NotNil(t, permissions, "Permissions should not be nil")

			// Check that all expected permissions are present
			for scope, expectedLevel := range tt.expected {
				actualLevel, exists := permissions.Get(scope)
				assert.True(t, exists, "Permission scope %s should exist", scope)
				assert.Equal(t, expectedLevel, actualLevel, "Permission level for %s should match", scope)
			}

			// Check that no unexpected permissions are present
			for scope := range permissions.Permissions {
				_, expected := tt.expected[scope]
				assert.True(t, expected, "Unexpected permission scope: %s", scope)
			}
		})
	}
}

func TestCompileMergePullRequestCheckPermissions(t *testing.T) {
	for _, app := range []string{"", "global", "per-handler"} {
		for _, checks := range []string{"", "    required-checks: [ci/test]\n"} {
			policy := "branch-only"
			if checks != "" {
				policy = "configured-checks"
			}
			t.Run(app+"/"+policy, func(t *testing.T) {
				appConfig := "github-app:\n      app-id: ${{ vars.APP_ID }}\n      private-key: ${{ secrets.APP_PRIVATE_KEY }}\n"
				globalApp, handlerApp := "", ""
				switch app {
				case "global":
					globalApp = "  " + strings.ReplaceAll(appConfig, "\n      ", "\n    ")
				case "per-handler":
					handlerApp = "    " + appConfig
				}
				content := "---\non: issues\nengine: copilot\nsafe-outputs:\n" +
					globalApp + "  merge-pull-request:\n    allowed-base-branches: [agent-work/*]\n    max: 1\n" + checks + handlerApp + "---\n\nTest workflow.\n"
				testFile := filepath.Join(t.TempDir(), "merge-permissions.md")
				require.NoError(t, os.WriteFile(testFile, []byte(content), 0600))
				compiler := NewCompiler(WithVersion("1.0.0"))
				data, err := compiler.ParseWorkflowFile(testFile)
				require.NoError(t, err)
				compiled, _, _, err := compiler.generateYAML(data, testFile)
				require.NoError(t, err)
				job := extractJobSection(compiled, "safe_outputs")
				assert.Contains(t, job, "checks: read")
				assert.NotContains(t, job, "checks: write")
				if app != "" {
					stepID := "safe-outputs-app-token"
					if app == "per-handler" {
						stepID = "merge-pull-request-app-token"
					}
					step := compiledStepBlockForTest(job, stepID)
					require.NotEmpty(t, step)
					assert.Contains(t, step, "permission-checks: read")
					assert.NotContains(t, step, "permission-checks: write")
				}
				if app == "per-handler" {
					appPermissions := computePermissionsForSafeOutputs(data.SafeOutputs, true)
					assert.NotContains(t, appPermissions.Permissions, PermissionChecks)
				}
			})
		}
	}
}

func TestComputePermissionsForSafeOutputsExcludesPerHandlerAppsFromGlobalAppToken(t *testing.T) {
	safeOutputs := &SafeOutputsConfig{
		AddComments: &AddCommentsConfig{
			BaseSafeOutputConfig: BaseSafeOutputConfig{
				Max:       strPtr("1"),
				GitHubApp: &GitHubAppConfig{AppID: "issue-app", PrivateKey: "issue-key"},
			},
		},
		DispatchWorkflow: &DispatchWorkflowConfig{
			Workflows: []string{"downstream.yml"},
			BaseSafeOutputConfig: BaseSafeOutputConfig{
				Max: strPtr("1"),
			},
		},
	}

	perms := computePermissionsForSafeOutputs(safeOutputs, true)
	require.NotNil(t, perms)
	assert.Equal(t, PermissionWrite, perms.Permissions[PermissionActions])
	assert.Equal(t, PermissionRead, perms.Permissions[PermissionIssues])
}

func TestComputePermissionsForSafeOutputsExcludesHandlerTokensFromGlobalAppToken(t *testing.T) {
	safeOutputs := &SafeOutputsConfig{
		GitHubApp: &GitHubAppConfig{AppID: "global-app", PrivateKey: "global-key"},
		DispatchWorkflow: &DispatchWorkflowConfig{
			Workflows: []string{"downstream.yml"},
			BaseSafeOutputConfig: BaseSafeOutputConfig{
				Max:         strPtr("1"),
				GitHubToken: "${{ secrets.GITHUB_TOKEN }}",
			},
		},
	}

	appPermissions := computePermissionsForSafeOutputs(safeOutputs, true)
	require.NotNil(t, appPermissions)
	assert.NotContains(t, appPermissions.Permissions, PermissionActions)

	jobPermissions := computePermissionsForSafeOutputs(safeOutputs, false)
	require.NotNil(t, jobPermissions)
	assert.Equal(t, PermissionWrite, jobPermissions.Permissions[PermissionActions])
}

func TestComputePermissionsForSafeOutputsDispatchRepositoryAppSplit(t *testing.T) {
	safeOutputs := &SafeOutputsConfig{
		DispatchRepository: &DispatchRepositoryConfig{
			Tools: map[string]*DispatchRepositoryToolConfig{
				"with-app": {
					Workflow:   "ci.yml",
					EventType:  "ci_trigger",
					Repository: "github/gh-aw",
					GitHubApp:  &GitHubAppConfig{AppID: "dispatch-app", PrivateKey: "dispatch-key"},
				},
				"without-app": {
					Workflow:   "ci.yml",
					EventType:  "ci_trigger",
					Repository: "github/gh-aw",
				},
			},
		},
	}

	perms := computePermissionsForSafeOutputs(safeOutputs, true)
	require.NotNil(t, perms)
	assert.Equal(t, PermissionWrite, perms.Permissions[PermissionContents])
}

func TestComputePermissionsForSafeOutputsDispatchRepositoryGitHubTokenSplit(t *testing.T) {
	safeOutputs := &SafeOutputsConfig{
		DispatchRepository: &DispatchRepositoryConfig{
			Tools: map[string]*DispatchRepositoryToolConfig{
				"with-token": {
					Workflow:    "ci.yml",
					EventType:   "ci_trigger",
					Repository:  "github/gh-aw",
					GitHubToken: "${{ secrets.DISPATCH_PAT }}",
				},
			},
		},
	}

	// A per-tool github-token override means the handler authenticates with its own
	// credential at runtime (dispatch_repository.cjs), so it must not also contribute
	// contents: write to the global safe-outputs App mint.
	appPermissions := safeoutputs.DispatchPermissions(safeOutputs, safeoutputs.SharedApp)
	assert.Nil(t, appPermissions)

	jobPermissions := safeoutputs.DispatchPermissions(safeOutputs, safeoutputs.Job)
	require.NotNil(t, jobPermissions)
	assert.Equal(t, PermissionWrite, jobPermissions.Permissions[PermissionContents])
}

func TestComputePermissionsForSafeOutputsDispatchRepositoryMixedGitHubTokenConfig(t *testing.T) {
	safeOutputs := &SafeOutputsConfig{
		DispatchRepository: &DispatchRepositoryConfig{
			Tools: map[string]*DispatchRepositoryToolConfig{
				"with-token": {
					Workflow:    "ci.yml",
					EventType:   "ci_trigger",
					Repository:  "github/gh-aw",
					GitHubToken: "${{ secrets.DISPATCH_PAT }}",
				},
				"without-token": {
					Workflow:   "ci.yml",
					EventType:  "ci_trigger",
					Repository: "github/gh-aw",
				},
			},
		},
	}

	appPermissions := safeoutputs.DispatchPermissions(safeOutputs, safeoutputs.SharedApp)
	require.NotNil(t, appPermissions)
	assert.Equal(t, PermissionWrite, appPermissions.Permissions[PermissionContents])

	jobPermissions := safeoutputs.DispatchPermissions(safeOutputs, safeoutputs.Job)
	require.NotNil(t, jobPermissions)
	assert.Equal(t, PermissionWrite, jobPermissions.Permissions[PermissionContents])
}

func TestComputePermissionsForSafeOutputsExcludesParsedPerHandlerApps(t *testing.T) {
	compiler := NewCompiler(WithVersion("1.0.0"))
	tmpDir := t.TempDir()
	testFile := filepath.Join(tmpDir, "parsed-safe-outputs.md")
	content := `---
on: issues
safe-outputs:
  github-app:
    app-id: ${{ vars.GLOBAL_APP_ID }}
    private-key: ${{ secrets.GLOBAL_APP_PRIVATE_KEY }}
  add-comment:
    github-app:
      app-id: ${{ vars.ISSUE_APP_ID }}
      private-key: ${{ secrets.ISSUE_APP_PRIVATE_KEY }}
    pull-requests: false
  report-incomplete:
    github-app:
      app-id: ${{ vars.INCOMPLETE_APP_ID }}
      private-key: ${{ secrets.INCOMPLETE_APP_PRIVATE_KEY }}
  dispatch-repository:
    trigger-ci:
      workflow: ci.yml
      event_type: ci_trigger
      repository: github/gh-aw
---

Test workflow.
`
	require.NoError(t, os.WriteFile(testFile, []byte(content), 0600))

	workflowData, err := compiler.ParseWorkflowFile(testFile)
	require.NoError(t, err)
	require.NotNil(t, getHandlerGitHubApp(workflowData.SafeOutputs, "AddComments"))

	perms := computePermissionsForSafeOutputs(workflowData.SafeOutputs, true)
	require.NotNil(t, perms)
	assert.Equal(t, PermissionRead, perms.Permissions[PermissionIssues])
	assert.NotContains(t, perms.Permissions, PermissionPullRequests)
	assert.Equal(t, PermissionWrite, perms.Permissions[PermissionContents])
}

func TestMentionResolutionPermissionsIncludeIssuesReadForPullRequestOnlyComments(t *testing.T) {
	issues := false
	pullRequests := true
	safeOutputs := &SafeOutputsConfig{
		AddComments: &AddCommentsConfig{Issues: &issues, PullRequests: &pullRequests},
		Mentions:    &MentionsConfig{AllowedTeams: []string{"my-org/my-team"}},
	}

	jobPermissions := computePermissionsForSafeOutputs(safeOutputs, true)
	require.Equal(t, PermissionRead, jobPermissions.Permissions[PermissionIssues])
	assert.Equal(t, PermissionWrite, jobPermissions.Permissions[PermissionPullRequests])

	mentionTokenPermissions := buildMentionResolutionPermissions(safeOutputs)
	assert.Equal(t, PermissionRead, mentionTokenPermissions.Permissions[PermissionIssues])
	assert.Equal(t, PermissionRead, mentionTokenPermissions.Permissions[PermissionPullRequests])
	assert.Equal(t, PermissionRead, mentionTokenPermissions.Permissions[PermissionMembers])
}

func TestBuildPreambleTokenStepsExcludesParsedPerHandlerApps(t *testing.T) {
	compiler := NewCompiler(WithVersion("1.0.0"))
	tmpDir := t.TempDir()
	testFile := filepath.Join(tmpDir, "parsed-safe-outputs.md")
	content := `---
on: issues
safe-outputs:
  github-app:
    app-id: ${{ vars.GLOBAL_APP_ID }}
    private-key: ${{ secrets.GLOBAL_APP_PRIVATE_KEY }}
  add-comment:
    github-app:
      app-id: ${{ vars.ISSUE_APP_ID }}
      private-key: ${{ secrets.ISSUE_APP_PRIVATE_KEY }}
    pull-requests: false
  report-incomplete:
    github-app:
      app-id: ${{ vars.INCOMPLETE_APP_ID }}
      private-key: ${{ secrets.INCOMPLETE_APP_PRIVATE_KEY }}
  dispatch-repository:
    trigger-ci:
      workflow: ci.yml
      event_type: ci_trigger
      repository: github/gh-aw
---

Test workflow.
`
	require.NoError(t, os.WriteFile(testFile, []byte(content), 0600))

	workflowData, err := compiler.ParseWorkflowFile(testFile)
	require.NoError(t, err)

	steps := compiler.standaloneSteps().buildPreambleTokenSteps(workflowData, map[string]string{})
	joined := strings.Join(steps, "")
	assert.Contains(t, joined, "permission-contents: write")
	assert.NotContains(t, joined, "permission-issues: write")
	assert.NotContains(t, joined, "permission-pull-requests: write")
}

func TestGenerateYAMLDoesNotReintroduceParsedPerHandlerPermissions(t *testing.T) {
	compiler := NewCompiler(WithVersion("1.0.0"))
	tmpDir := t.TempDir()
	testFile := filepath.Join(tmpDir, "parsed-safe-outputs.md")
	content := `---
on: issues
safe-outputs:
  github-app:
    app-id: ${{ vars.GLOBAL_APP_ID }}
    private-key: ${{ secrets.GLOBAL_APP_PRIVATE_KEY }}
  add-comment:
    github-app:
      app-id: ${{ vars.ISSUE_APP_ID }}
      private-key: ${{ secrets.ISSUE_APP_PRIVATE_KEY }}
    pull-requests: false
  report-incomplete:
    github-app:
      app-id: ${{ vars.INCOMPLETE_APP_ID }}
      private-key: ${{ secrets.INCOMPLETE_APP_PRIVATE_KEY }}
  dispatch-repository:
    trigger-ci:
      workflow: ci.yml
      event_type: ci_trigger
      repository: github/gh-aw
engine: copilot
---

Test workflow.
`
	require.NoError(t, os.WriteFile(testFile, []byte(content), 0600))

	workflowData, err := compiler.ParseWorkflowFile(testFile)
	require.NoError(t, err)

	yamlContent, _, _, err := compiler.generateYAML(workflowData, testFile)
	require.NoError(t, err)
	require.NotNil(t, workflowData.SafeOutputs.AddComments)
	require.NotNil(t, workflowData.SafeOutputs.AddComments.GitHubApp)
	require.Equal(t, "${{ vars.ISSUE_APP_ID }}", workflowData.SafeOutputs.AddComments.GitHubApp.AppID)
	require.NotNil(t, workflowData.SafeOutputs.ReportIncomplete)
	require.NotNil(t, workflowData.SafeOutputs.ReportIncomplete.GitHubApp)
	require.Equal(t, "${{ vars.INCOMPLETE_APP_ID }}", workflowData.SafeOutputs.ReportIncomplete.GitHubApp.AppID)
	globalStep := compiledLastStepBlockForTest(yamlContent, "safe-outputs-app-token")
	require.NotEmpty(t, globalStep)
	assert.Contains(t, globalStep, "permission-contents: write")
	assert.NotContains(t, globalStep, "permission-issues: write")
	assert.NotContains(t, globalStep, "permission-pull-requests: write")

	steps := compiler.standaloneSteps().buildPreambleTokenSteps(workflowData, map[string]string{})
	joined := strings.Join(steps, "")
	assert.Contains(t, joined, "permission-contents: write")
	assert.NotContains(t, joined, "permission-issues: write")
	assert.NotContains(t, joined, "permission-pull-requests: write")
}

func compiledStepBlockForTest(compiled, stepID string) string {
	marker := "id: " + stepID
	start := strings.Index(compiled, marker)
	if start == -1 {
		return ""
	}
	rest := compiled[start:]
	next := strings.Index(rest[len(marker):], "\n      - name: ")
	if next == -1 {
		return rest
	}
	return rest[:len(marker)+next]
}

func compiledLastStepBlockForTest(compiled, stepID string) string {
	marker := "id: " + stepID
	start := strings.LastIndex(compiled, marker)
	if start == -1 {
		return ""
	}
	return compiledStepBlockForTest(compiled[start:], stepID)
}

func TestComputePermissionsForSafeOutputs_NoOpAndMissingTool(t *testing.T) {
	// NoOp and MissingTool don't add any permissions on their own
	// They rely on add-comment permissions if comments are needed
	safeOutputs := &SafeOutputsConfig{
		NoOp: &NoOpConfig{
			BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("5")},
		},
		MissingTool: &MissingToolConfig{
			BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("3")},
		},
	}

	permissions := ComputePermissionsForSafeOutputs(safeOutputs)
	require.NotNil(t, permissions, "Permissions should not be nil")

	// NoOp and MissingTool alone don't require any permissions
	// The conclusion job will handle commenting through add-comment if configured
	assert.Empty(t, permissions.Permissions, "NoOp and MissingTool alone should not add permissions")
}

func TestComputePermissionsForSafeOutputsBrokeredGrant(t *testing.T) {
	config := SafeOutputsConfigFromKeys([]string{"create-issue"})
	config.TokenBroker = true
	require.True(t, ComputePermissionsForSafeOutputs(config).IsExplicitEmpty())
	config.CreateIssues.GitHubToken = "${{ github.token }}"
	require.Equal(t, PermissionWrite, ComputePermissionsForSafeOutputs(config).Permissions[PermissionIssues])
	require.True(t, computePermissionsForSafeOutputs(config, true).IsExplicitEmpty())

	config.CreateIssues.GitHubToken = ""
	config.CreateIssues.GitHubApp = &GitHubAppConfig{AppID: "publisher"}
	require.True(t, ComputePermissionsForSafeOutputs(config).IsExplicitEmpty())
	require.True(t, computePermissionsForSafeOutputs(config, true).IsExplicitEmpty())
	grants := slices.Collect(handlerGrants(config, safeoutputs.HandlerApp))
	require.Len(t, grants, 1)
	require.Equal(t, PermissionWrite, grants[0].permissions.Permissions[PermissionIssues])
}

func TestStepsRequireIDToken(t *testing.T) {
	tests := []struct {
		name     string
		steps    []any
		expected bool
	}{
		{
			name:     "nil steps",
			steps:    nil,
			expected: false,
		},
		{
			name:     "empty steps",
			steps:    []any{},
			expected: false,
		},
		{
			name: "no uses field",
			steps: []any{
				map[string]any{"name": "run something", "run": "echo hello"},
			},
			expected: false,
		},
		{
			name: "aws-actions/configure-aws-credentials with version",
			steps: []any{
				map[string]any{"uses": "aws-actions/configure-aws-credentials@v4"},
			},
			expected: true,
		},
		{
			name: "azure/login",
			steps: []any{
				map[string]any{"uses": "azure/login@v2"},
			},
			expected: true,
		},
		{
			name: "google-github-actions/auth",
			steps: []any{
				map[string]any{"uses": "google-github-actions/auth@v2"},
			},
			expected: true,
		},
		{
			name: "hashicorp/vault-action",
			steps: []any{
				map[string]any{"uses": "hashicorp/vault-action@v3"},
			},
			expected: true,
		},
		{
			name: "cyberark/conjur-action",
			steps: []any{
				map[string]any{"uses": "cyberark/conjur-action@v2"},
			},
			expected: true,
		},
		{
			name: "non-vault action",
			steps: []any{
				map[string]any{"uses": "actions/checkout@v4"},
			},
			expected: false,
		},
		{
			name: "mixed steps - vault action present",
			steps: []any{
				map[string]any{"uses": "actions/checkout@v4"},
				map[string]any{"uses": "aws-actions/configure-aws-credentials@v4"},
				map[string]any{"run": "echo hello"},
			},
			expected: true,
		},
		{
			name: "mixed steps - no vault action",
			steps: []any{
				map[string]any{"uses": "actions/checkout@v4"},
				map[string]any{"run": "echo hello"},
			},
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := stepsRequireIDToken(tt.steps)
			assert.Equal(t, tt.expected, result, "stepsRequireIDToken result")
		})
	}
}

func TestComputePermissionsForSafeOutputs_IDToken(t *testing.T) {
	writeStr := "write"
	noneStr := "none"

	tests := []struct {
		name          string
		safeOutputs   *SafeOutputsConfig
		expectIDToken bool
	}{
		{
			name: "no steps - no id-token permission",
			safeOutputs: &SafeOutputsConfig{
				CreateIssues: &CreateIssuesConfig{},
			},
			expectIDToken: false,
		},
		{
			name: "step with vault action - auto-detects id-token: write",
			safeOutputs: &SafeOutputsConfig{
				CreateIssues: &CreateIssuesConfig{},
				Steps: []any{
					map[string]any{"uses": "aws-actions/configure-aws-credentials@v4"},
				},
			},
			expectIDToken: true,
		},
		{
			name: "step with vault action but id-token: none overrides",
			safeOutputs: &SafeOutputsConfig{
				CreateIssues: &CreateIssuesConfig{},
				IDToken:      &noneStr,
				Steps: []any{
					map[string]any{"uses": "aws-actions/configure-aws-credentials@v4"},
				},
			},
			expectIDToken: false,
		},
		{
			name: "no vault action but id-token: write explicitly set",
			safeOutputs: &SafeOutputsConfig{
				CreateIssues: &CreateIssuesConfig{},
				IDToken:      &writeStr,
				Steps: []any{
					map[string]any{"uses": "actions/checkout@v4"},
				},
			},
			expectIDToken: true,
		},
		{
			name: "no steps with id-token: write explicitly set",
			safeOutputs: &SafeOutputsConfig{
				CreateIssues: &CreateIssuesConfig{},
				IDToken:      &writeStr,
			},
			expectIDToken: true,
		},
		{
			name: "id-token: none with no steps",
			safeOutputs: &SafeOutputsConfig{
				CreateIssues: &CreateIssuesConfig{},
				IDToken:      &noneStr,
			},
			expectIDToken: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			permissions := ComputePermissionsForSafeOutputs(tt.safeOutputs)
			require.NotNil(t, permissions, "Permissions should not be nil")

			level, exists := permissions.Get(PermissionIdToken)
			if tt.expectIDToken {
				assert.True(t, exists, "Expected id-token permission to be set")
				assert.Equal(t, PermissionWrite, level, "Expected id-token: write")
			} else {
				assert.False(t, exists, "Expected id-token permission NOT to be set")
			}
		})
	}
}

func TestComputePermissionsForSafeOutputs_Checkout(t *testing.T) {
	tests := []struct {
		name           string
		safeOutputs    *SafeOutputsConfig
		expectContents bool
	}{
		{
			name: "no steps - no contents permission",
			safeOutputs: &SafeOutputsConfig{
				CreateIssues: &CreateIssuesConfig{},
			},
			expectContents: false,
		},
		{
			name: "step with actions/checkout - auto-detects contents: read",
			safeOutputs: &SafeOutputsConfig{
				CreateIssues: &CreateIssuesConfig{},
				Steps: []any{
					map[string]any{"uses": "actions/checkout@v4"},
				},
			},
			expectContents: true,
		},
		{
			name: "step with actions/checkout versioned pin - auto-detects contents: read",
			safeOutputs: &SafeOutputsConfig{
				CreateIssues: &CreateIssuesConfig{},
				Steps: []any{
					map[string]any{"uses": "actions/checkout@11bd71901bbe5b1630ceea73d27597364c9af683"},
				},
			},
			expectContents: true,
		},
		{
			name: "step without checkout - no contents permission",
			safeOutputs: &SafeOutputsConfig{
				CreateIssues: &CreateIssuesConfig{},
				Steps: []any{
					map[string]any{"run": "echo hello"},
				},
			},
			expectContents: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			permissions := ComputePermissionsForSafeOutputs(tt.safeOutputs)
			require.NotNil(t, permissions, "Permissions should not be nil")

			level, exists := permissions.Get(PermissionContents)
			if tt.expectContents {
				assert.True(t, exists, "Expected contents permission to be set")
				assert.Equal(t, PermissionRead, level, "Expected contents: read")
			} else {
				assert.False(t, exists, "Expected contents permission NOT to be set")
			}
		})
	}
}

func TestComputePermissionsForSafeOutputs_CheckoutDoesNotDowngradeContentsWrite(t *testing.T) {
	// create-pull-request contributes contents: write; a checkout step in safe-outputs.steps
	// must not downgrade that to contents: read.
	safeOutputs := &SafeOutputsConfig{
		CreatePullRequests: &CreatePullRequestsConfig{},
		Steps: []any{
			map[string]any{
				"uses": "actions/checkout@v4",
				"with": map[string]any{"repository": "example/target"},
			},
		},
	}
	permissions := ComputePermissionsForSafeOutputs(safeOutputs)
	require.NotNil(t, permissions)

	level, exists := permissions.Get(PermissionContents)
	assert.True(t, exists, "Expected contents permission to be set")
	assert.Equal(t, PermissionWrite, level, "Checkout auto-detection must not downgrade contents: write to contents: read")
}

func TestComputePermissionsForSafeOutputs_Staged(t *testing.T) {
	tests := []struct {
		name        string
		safeOutputs *SafeOutputsConfig
		expected    map[PermissionScope]PermissionLevel
	}{
		{
			name: "global staged=true - issue status and discussion lookup permissions",
			safeOutputs: &SafeOutputsConfig{
				Staged:            templatableBoolPtr("true"),
				CreateIssues:      &CreateIssuesConfig{},
				CreateDiscussions: &CreateDiscussionsConfig{},
				AddLabels:         &AddLabelsConfig{},
			},
			expected: map[PermissionScope]PermissionLevel{
				PermissionIssues:      PermissionRead,
				PermissionDiscussions: PermissionRead,
			},
		},
		{
			name: "global staged create-issue grants status discovery read permission",
			safeOutputs: &SafeOutputsConfig{
				Staged:       templatableBoolPtr("true"),
				CreateIssues: &CreateIssuesConfig{},
			},
			expected: map[PermissionScope]PermissionLevel{PermissionIssues: PermissionRead},
		},
		{
			name: "per-handler staged create-issue grants status discovery read permission",
			safeOutputs: &SafeOutputsConfig{
				CreateIssues: &CreateIssuesConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Staged: templatableBoolPtr("true")},
				},
			},
			expected: map[PermissionScope]PermissionLevel{PermissionIssues: PermissionRead},
		},
		{
			name: "per-handler staged=true - create-issue status discovery read is preserved",
			safeOutputs: &SafeOutputsConfig{
				CreateIssues: &CreateIssuesConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Staged: templatableBoolPtr("true")},
				},
				AddLabels: &AddLabelsConfig{},
			},
			// Staged create-issue needs read access for agent-supplied planning status discovery; add-labels supplies write access.
			expected: map[PermissionScope]PermissionLevel{
				PermissionIssues:       PermissionWrite,
				PermissionPullRequests: PermissionWrite,
			},
		},
		{
			name: "all handlers per-handler staged - issue status and discussion lookup permissions",
			safeOutputs: &SafeOutputsConfig{
				CreateIssues: &CreateIssuesConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Staged: templatableBoolPtr("true")},
				},
				CreateDiscussions: &CreateDiscussionsConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Staged: templatableBoolPtr("true")},
				},
			},
			expected: map[PermissionScope]PermissionLevel{
				PermissionIssues:      PermissionRead,
				PermissionDiscussions: PermissionRead,
			},
		},
		{
			name: "global staged=true overrides per-handler staged=false",
			safeOutputs: &SafeOutputsConfig{
				Staged: templatableBoolPtr("true"),
				CreatePullRequests: &CreatePullRequestsConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Staged: templatableBoolPtr("false")},
				},
				DispatchWorkflow: &DispatchWorkflowConfig{},
			},
			expected: map[PermissionScope]PermissionLevel{},
		},
		{
			name: "global staged=false, one handler staged=true",
			safeOutputs: &SafeOutputsConfig{
				Staged: templatableBoolPtr("false"),
				CreatePullRequests: &CreatePullRequestsConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Staged: templatableBoolPtr("true")},
				},
				CloseIssues: &CloseIssuesConfig{},
			},
			// create-pull-request is staged; close-issue is not
			expected: map[PermissionScope]PermissionLevel{
				PermissionIssues: PermissionWrite,
			},
		},
		{
			name: "global staged=true - upload-asset staged, no contents:write",
			safeOutputs: &SafeOutputsConfig{
				Staged:       templatableBoolPtr("true"),
				UploadAssets: &UploadAssetsConfig{},
			},
			expected: map[PermissionScope]PermissionLevel{},
		},
		{
			name: "pr review operations - all staged via global flag",
			safeOutputs: &SafeOutputsConfig{
				Staged:                          templatableBoolPtr("true"),
				CreatePullRequestReviewComments: &CreatePullRequestReviewCommentsConfig{},
				SubmitPullRequestReview:         &SubmitPullRequestReviewConfig{},
			},
			expected: map[PermissionScope]PermissionLevel{PermissionPullRequests: PermissionRead},
		},
		{
			name: "pr review operations - one staged, one not",
			safeOutputs: &SafeOutputsConfig{
				CreatePullRequestReviewComments: &CreatePullRequestReviewCommentsConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Staged: templatableBoolPtr("true")},
				},
				SubmitPullRequestReview: &SubmitPullRequestReviewConfig{},
			},
			// submit-pull-request-review is not staged, so PR write permissions are added
			expected: map[PermissionScope]PermissionLevel{
				PermissionPullRequests: PermissionWrite,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			permissions := ComputePermissionsForSafeOutputs(tt.safeOutputs)
			require.NotNil(t, permissions, "Permissions should not be nil")

			// Check that all expected permissions are present
			for scope, expectedLevel := range tt.expected {
				actualLevel, exists := permissions.Get(scope)
				assert.True(t, exists, "Permission scope %s should exist", scope)
				assert.Equal(t, expectedLevel, actualLevel, "Permission level for %s should match", scope)
			}

			// Check that no unexpected permissions are present
			for scope := range permissions.Permissions {
				_, expected := tt.expected[scope]
				assert.True(t, expected, "Unexpected permission scope: %s", scope)
			}
		})
	}
}

func TestComputePermissionsForSafeOutputs_StagedReads(t *testing.T) {
	handlers := []struct {
		key         string
		unfiltered  map[PermissionScope]PermissionLevel
		filterScope PermissionScope
	}{
		{key: "add-labels", filterScope: PermissionIssues},
		{key: "remove-labels", filterScope: PermissionIssues},
		{key: "update-issue", filterScope: PermissionIssues},
		{key: "update-pull-request", filterScope: PermissionIssues},
		{key: "assign-to-agent", filterScope: PermissionIssues},
		{key: "assign-to-user", filterScope: PermissionIssues},
		{key: "unassign-from-user", filterScope: PermissionIssues},
		{key: "assign-milestone", unfiltered: map[PermissionScope]PermissionLevel{PermissionIssues: PermissionRead}},
		{key: "add-reviewer", filterScope: PermissionIssues},
		{key: "create-pull-request-review-comment", unfiltered: map[PermissionScope]PermissionLevel{PermissionPullRequests: PermissionRead}, filterScope: PermissionIssues},
		{key: "reply-to-pull-request-review-comment", filterScope: PermissionIssues},
		{key: "dismiss-pull-request-review", filterScope: PermissionIssues},
		{key: "submit-pull-request-review", unfiltered: map[PermissionScope]PermissionLevel{PermissionPullRequests: PermissionRead}, filterScope: PermissionIssues},
		{key: "set-issue-type", filterScope: PermissionIssues},
		{key: "set-issue-status", unfiltered: map[PermissionScope]PermissionLevel{PermissionIssues: PermissionRead}},
		{key: "set-issue-field", filterScope: PermissionIssues},
		{key: "close-issue", unfiltered: map[PermissionScope]PermissionLevel{PermissionIssues: PermissionRead}},
		{key: "link-sub-issue", unfiltered: map[PermissionScope]PermissionLevel{PermissionIssues: PermissionRead}},
		{key: "replace-label", unfiltered: map[PermissionScope]PermissionLevel{PermissionIssues: PermissionRead}},
		{key: "close-pull-request", unfiltered: map[PermissionScope]PermissionLevel{PermissionPullRequests: PermissionRead}},
		{key: "close-discussion", unfiltered: map[PermissionScope]PermissionLevel{PermissionDiscussions: PermissionRead}},
		{key: "create-discussion", unfiltered: map[PermissionScope]PermissionLevel{PermissionDiscussions: PermissionRead}},
		{key: "create-project-status-update", unfiltered: map[PermissionScope]PermissionLevel{PermissionOrganizationProj: PermissionRead}},
		{key: "add-comment", unfiltered: map[PermissionScope]PermissionLevel{PermissionIssues: PermissionRead}, filterScope: PermissionIssues},
		{key: "hide-comment", unfiltered: map[PermissionScope]PermissionLevel{PermissionIssues: PermissionRead, PermissionPullRequests: PermissionRead}},
		{key: "resolve-pull-request-review-thread", unfiltered: map[PermissionScope]PermissionLevel{PermissionPullRequests: PermissionRead}, filterScope: PermissionIssues},
		{key: "mark-pull-request-as-ready-for-review", unfiltered: map[PermissionScope]PermissionLevel{PermissionPullRequests: PermissionRead}, filterScope: PermissionIssues},
		{key: "approve-workflow-run"},
		{key: "merge-pull-request", unfiltered: map[PermissionScope]PermissionLevel{
			PermissionPullRequests: PermissionRead, PermissionContents: PermissionRead, PermissionChecks: PermissionRead, PermissionAdministration: PermissionRead,
		}},
	}
	filters := []struct {
		name   string
		config map[string]any
	}{
		{name: "no filters", config: map[string]any{}},
		{name: "required labels", config: map[string]any{"required-labels": []any{"needs-triage"}}},
		{name: "required title prefix", config: map[string]any{"required-title-prefix": "[triage]"}},
		{name: "required author", config: map[string]any{"required-author": "workflow-bot"}},
	}
	for _, handler := range handlers {
		for _, filter := range filters {
			for _, globalStaged := range []bool{true, false} {
				staging := "per-handler staged"
				if globalStaged {
					staging = "globally staged"
				}
				t.Run(handler.key+"/"+filter.name+"/"+staging, func(t *testing.T) {
					safeOutputs := SafeOutputsConfigFromKeys([]string{handler.key})
					descriptor, ok := getSafeOutputHandlerByKey(handler.key)
					require.True(t, ok)
					field := reflect.ValueOf(safeOutputs).Elem().FieldByName(descriptor.StructField)
					require.True(t, field.IsValid())
					require.False(t, field.IsNil())
					if globalStaged {
						safeOutputs.Staged = templatableBoolPtr("true")
					} else {
						field.Elem().FieldByName("Staged").Set(reflect.ValueOf(templatableBoolPtr("true")))
					}
					filterConfigured := false
					if labels := field.Elem().FieldByName("RequiredLabels"); labels.IsValid() && filter.config["required-labels"] != nil {
						labels.Set(reflect.ValueOf([]string{"needs-triage"}))
						filterConfigured = true
					}
					if title := field.Elem().FieldByName("RequiredTitlePrefix"); title.IsValid() && filter.config["required-title-prefix"] != nil {
						title.SetString("[triage]")
						filterConfigured = true
					}
					if author := field.Elem().FieldByName("RequiredAuthor"); author.IsValid() && filter.config["required-author"] != nil {
						author.SetString("workflow-bot")
						filterConfigured = true
					}
					expected := map[PermissionScope]PermissionLevel{}
					maps.Copy(expected, handler.unfiltered)
					if filterConfigured && handler.filterScope != "" {
						expected[handler.filterScope] = PermissionRead
					}
					permissions := ComputePermissionsForSafeOutputs(safeOutputs)
					assert.Equal(t, expected, permissions.Permissions)
					appPermissions := descriptor.PermissionBuilder(safeOutputs)
					if len(expected) == 0 {
						assert.Nil(t, appPermissions)
					} else {
						require.NotNil(t, appPermissions)
						assert.Equal(t, expected, appPermissions.Permissions)
					}
				})
			}
		}
	}
}

func TestComputePermissionsForSafeOutputs_StagedReadsPreserveWrite(t *testing.T) {
	safeOutputs := &SafeOutputsConfig{
		CreateIssues: &CreateIssuesConfig{},
		RemoveLabels: &RemoveLabelsConfig{
			BaseSafeOutputConfig:   BaseSafeOutputConfig{Staged: templatableBoolPtr("true")},
			SafeOutputFilterConfig: SafeOutputFilterConfig{RequiredLabels: []string{"needs-triage"}},
		},
	}
	assert.Equal(t, map[PermissionScope]PermissionLevel{PermissionIssues: PermissionWrite},
		ComputePermissionsForSafeOutputs(safeOutputs).Permissions)
}

func TestComputePermissionsForSafeOutputs_StagedAddCommentDiscussionOnly(t *testing.T) {
	for _, globalStaged := range []bool{true, false} {
		safeOutputs := &SafeOutputsConfig{
			AddComments: &AddCommentsConfig{
				SafeOutputFilterConfig: SafeOutputFilterConfig{
					RequiredLabels:      []string{"needs-triage"},
					RequiredTitlePrefix: "[triage]",
				},
				Issues:       ptrBool(false),
				PullRequests: ptrBool(false),
				Discussions:  ptrBool(true),
			},
		}
		if globalStaged {
			safeOutputs.Staged = templatableBoolPtr("true")
		} else {
			safeOutputs.AddComments.Staged = templatableBoolPtr("true")
		}
		assert.Empty(t, ComputePermissionsForSafeOutputs(safeOutputs).Permissions)
		handler, ok := getSafeOutputHandlerByKey("add-comment")
		require.True(t, ok)
		assert.Nil(t, handler.PermissionBuilder(safeOutputs))
	}
}

func TestCompileStagedHandlerReadPermissions(t *testing.T) {
	handlers := []struct {
		key    string
		config string
		scopes []PermissionScope
	}{
		{key: "remove-labels", config: "    allowed: [needs-triage]\n    required-labels: [needs-triage]\n", scopes: []PermissionScope{PermissionIssues}},
		{key: "set-issue-type", config: "    required-labels: [needs-triage]\n    required-title-prefix: '[triage]'\n", scopes: []PermissionScope{PermissionIssues}},
		{key: "set-issue-status", config: "    required-labels: [needs-triage]\n    required-title-prefix: '[triage]'\n", scopes: []PermissionScope{PermissionIssues}},
		{key: "set-issue-status", scopes: []PermissionScope{PermissionIssues}},
		{key: "add-comment", config: "    required-labels: [needs-triage]\n", scopes: []PermissionScope{PermissionIssues}},
		{key: "create-discussion", config: "    category: General\n", scopes: []PermissionScope{PermissionDiscussions}},
		{key: "create-project-status-update", config: "    project: https://github.com/orgs/test-org/projects/1\n", scopes: []PermissionScope{PermissionOrganizationProj}},
		{key: "create-pull-request-review-comment", scopes: []PermissionScope{PermissionPullRequests}},
		{key: "submit-pull-request-review", scopes: []PermissionScope{PermissionPullRequests}},
		{key: "hide-comment", scopes: []PermissionScope{PermissionIssues, PermissionPullRequests}},
		{key: "hide-comment", config: "    discussions: true\n", scopes: []PermissionScope{PermissionIssues, PermissionPullRequests, PermissionDiscussions}},
	}
	for _, handler := range handlers {
		for _, app := range []string{"", "global", "per-handler"} {
			if handler.key == "hide-comment" && app == "per-handler" {
				continue // hide-comment does not expose per-handler github-app configuration.
			}
			for _, globalStaged := range []bool{true, false} {
				staging := "per-handler"
				if globalStaged {
					staging = "global"
				}
				t.Run(handler.key+"/"+app+"/"+staging, func(t *testing.T) {
					appConfig := "github-app:\n      app-id: ${{ vars.APP_ID }}\n      private-key: ${{ secrets.APP_PRIVATE_KEY }}\n"
					globalApp, handlerApp := "", ""
					switch app {
					case "global":
						globalApp = "  " + strings.ReplaceAll(appConfig, "\n      ", "\n    ")
					case "per-handler":
						handlerApp = "    " + appConfig
					}
					globalFlag, handlerFlag := "", "    staged: true\n"
					if globalStaged {
						globalFlag, handlerFlag = "  staged: true\n", ""
					}
					content := "---\non: issues\nengine: copilot\nsafe-outputs:\n  missing-tool: false\n  missing-data: false\n  report-incomplete: false\n" + globalFlag +
						globalApp + "  " + handler.key + ":\n" + handler.config + handlerFlag +
						handlerApp + "---\n\nTest workflow.\n"
					testFile := filepath.Join(t.TempDir(), "staged-handler.md")
					require.NoError(t, os.WriteFile(testFile, []byte(content), 0600))
					compiler := NewCompiler(WithVersion("1.0.0"))
					data, err := compiler.ParseWorkflowFile(testFile)
					require.NoError(t, err)
					if app == "per-handler" {
						descriptor, ok := getSafeOutputHandlerByKey(handler.key)
						require.True(t, ok)
						require.NotNil(t, getHandlerGitHubApp(data.SafeOutputs, descriptor.StructField))
					}
					compiled, _, _, err := compiler.generateYAML(data, testFile)
					require.NoError(t, err)
					job := extractJobSection(compiled, "safe_outputs")
					assert.Contains(t, job, "id: process_safe_outputs")
					for _, scope := range handler.scopes {
						if scope != PermissionOrganizationProj {
							assert.Contains(t, job, string(scope)+": read")
						}
					}
					assert.NotContains(t, job, ": write")
					if handler.key == "set-issue-type" {
						config := extractHandlerConfig(t, compiled)["set_issue_type"]
						assert.Equal(t, []any{"needs-triage"}, config["required_labels"])
						assert.Equal(t, "[triage]", config["required_title_prefix"])
					}
					if app != "" {
						stepID := "safe-outputs-app-token"
						if app == "per-handler" {
							stepID = handler.key + "-app-token"
						}
						step := compiledStepBlockForTest(job, stepID)
						require.NotEmpty(t, step)
						for _, scope := range handler.scopes {
							assert.Contains(t, step, "permission-"+string(scope)+": read")
						}
						assert.NotContains(t, step, ": write")
					}
				})
			}
		}
	}
}

func TestCompileHideCommentRejectsUnsupportedFilters(t *testing.T) {
	for _, filter := range []string{"required-labels: [needs-triage]", "required-title-prefix: '[triage]'"} {
		testFile := filepath.Join(t.TempDir(), "hide-comment.md")
		content := "---\non: issues\nsafe-outputs:\n  hide-comment:\n    " + filter + "\n---\n\nTest workflow.\n"
		require.NoError(t, os.WriteFile(testFile, []byte(content), 0600))
		_, err := NewCompiler().ParseWorkflowFile(testFile)
		require.ErrorContains(t, err, "Unknown property")
	}
}

// TestComputePermissionsForSafeOutputs_StagedYAMLRendering validates that staged
// safe output configurations without reads produce explicit "permissions: {}" in YAML rendering,
// rather than an empty string that would cause the job to inherit workflow-level permissions.
func TestComputePermissionsForSafeOutputs_StagedYAMLRendering(t *testing.T) {
	tests := []struct {
		name             string
		safeOutputs      *SafeOutputsConfig
		expectedRendered string
	}{
		{
			name: "globally staged - renders permissions: {}",
			safeOutputs: &SafeOutputsConfig{
				Staged:       templatableBoolPtr("true"),
				CreateIssues: &CreateIssuesConfig{},
				AddLabels:    &AddLabelsConfig{},
			},
			expectedRendered: "permissions:\n      issues: read",
		},
		{
			name: "all per-handler staged - renders permissions: {}",
			safeOutputs: &SafeOutputsConfig{
				CreateIssues: &CreateIssuesConfig{BaseSafeOutputConfig: BaseSafeOutputConfig{Staged: templatableBoolPtr("true")}},
				AddLabels:    &AddLabelsConfig{BaseSafeOutputConfig: BaseSafeOutputConfig{Staged: templatableBoolPtr("true")}},
			},
			expectedRendered: "permissions:\n      issues: read",
		},
		{
			name: "staged PR handlers - renders permissions: {}",
			safeOutputs: &SafeOutputsConfig{
				Staged:             templatableBoolPtr("true"),
				CreatePullRequests: &CreatePullRequestsConfig{},
			},
			expectedRendered: "permissions: {}",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			permissions := ComputePermissionsForSafeOutputs(tt.safeOutputs)
			require.NotNil(t, permissions, "Permissions should not be nil")
			rendered := permissions.RenderToYAML()
			assert.Equal(t, tt.expectedRendered, rendered, "Fully-staged safe-outputs must render explicit empty permissions block")
		})
	}
}

func TestValidateAddLabelsPermissions(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		safeOutputs *SafeOutputsConfig
		wantErr     bool
	}{
		{
			name:        "nil config - no error",
			safeOutputs: nil,
			wantErr:     false,
		},
		{
			name: "add-labels not configured - no error",
			safeOutputs: &SafeOutputsConfig{
				CreateIssues: &CreateIssuesConfig{},
			},
			wantErr: false,
		},
		{
			name: "both nil (defaults) - no error",
			safeOutputs: &SafeOutputsConfig{
				AddLabels: &AddLabelsConfig{},
			},
			wantErr: false,
		},
		{
			name: "issues:false, pull-requests:true - no error",
			safeOutputs: &SafeOutputsConfig{
				AddLabels: &AddLabelsConfig{Issues: ptrBool(false), PullRequests: ptrBool(true)},
			},
			wantErr: false,
		},
		{
			name: "issues:true, pull-requests:false - no error",
			safeOutputs: &SafeOutputsConfig{
				AddLabels: &AddLabelsConfig{Issues: ptrBool(true), PullRequests: ptrBool(false)},
			},
			wantErr: false,
		},
		{
			name: "both issues:false and pull-requests:false - error",
			safeOutputs: &SafeOutputsConfig{
				AddLabels: &AddLabelsConfig{Issues: ptrBool(false), PullRequests: ptrBool(false)},
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := validateAddLabelsPermissions(tt.safeOutputs)
			if tt.wantErr {
				require.Error(t, err)
				assert.Contains(t, err.Error(), "at least one of 'issues' or 'pull-requests' must be enabled")
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func TestValidateRemoveLabelsPermissions(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		safeOutputs *SafeOutputsConfig
		wantErr     bool
	}{
		{name: "nil config - no error", safeOutputs: nil},
		{
			name:        "both nil (defaults) - no error",
			safeOutputs: &SafeOutputsConfig{RemoveLabels: &RemoveLabelsConfig{}},
		},
		{
			name:        "issues:false, pull-requests:true - no error",
			safeOutputs: &SafeOutputsConfig{RemoveLabels: &RemoveLabelsConfig{Issues: ptrBool(false), PullRequests: ptrBool(true)}},
		},
		{
			name:        "issues:true, pull-requests:false - no error",
			safeOutputs: &SafeOutputsConfig{RemoveLabels: &RemoveLabelsConfig{Issues: ptrBool(true), PullRequests: ptrBool(false)}},
		},
		{
			name:        "both issues:false and pull-requests:false - error",
			safeOutputs: &SafeOutputsConfig{RemoveLabels: &RemoveLabelsConfig{Issues: ptrBool(false), PullRequests: ptrBool(false)}},
			wantErr:     true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := validateRemoveLabelsPermissions(tt.safeOutputs)
			if tt.wantErr {
				require.ErrorContains(t, err, "safe-outputs.remove-labels: at least one of 'issues' or 'pull-requests' must be enabled")
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func TestCompileRemoveLabelsRejectsAllPermissionsDisabled(t *testing.T) {
	t.Parallel()
	testFile := filepath.Join(t.TempDir(), "test.md")
	content := `---
on: issues
strict: false
safe-outputs:
  remove-labels:
    issues: false
    pull-requests: false
---
Test workflow
`
	require.NoError(t, os.WriteFile(testFile, []byte(content), 0600))

	err := NewCompiler(WithVersion("1.0.0")).CompileWorkflow(testFile)
	require.ErrorContains(t, err, "safe-outputs.remove-labels: at least one of 'issues' or 'pull-requests' must be enabled")
}

func TestCompileRemoveLabelsRejectsMalformedPermissionsConfig(t *testing.T) {
	t.Parallel()
	testFile := filepath.Join(t.TempDir(), "test.md")
	content := `---
on: issues
strict: false
safe-outputs:
  remove-labels:
    pull-requests: nope
---
Test workflow
`
	require.NoError(t, os.WriteFile(testFile, []byte(content), 0600))

	err := NewCompiler(WithVersion("1.0.0")).CompileWorkflow(testFile)
	require.ErrorContains(t, err, "expected null or boolean")
}
