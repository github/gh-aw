//go:build !integration

package workflow

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCreatePullRequestReviewCredentials(t *testing.T) {
	for _, useApp := range []bool{false, true} {
		t.Run(map[bool]string{false: "token", true: "app"}[useApp], func(t *testing.T) {
			reviewMap := map[string]any{"github-token": "${{ secrets.REVIEW_TOKEN }}"}
			expected := "${{ secrets.REVIEW_TOKEN }}"
			if useApp {
				reviewMap = map[string]any{"github-app": map[string]any{
					"app-id": "${{ vars.REVIEW_APP_ID }}", "private-key": "${{ secrets.REVIEW_APP_KEY }}",
				}}
				expected = "${{ steps.create-pull-request-review-app-token.outputs.token }}"
			}
			compiler := NewCompiler()
			pr := compiler.parseCreatePullRequestsConfig(map[string]any{
				"create-pull-request": map[string]any{
					"github-token": "${{ secrets.AUTHOR_TOKEN }}", "target-repo": "upstream/project",
					"head-repo": "fork/project", "review": reviewMap,
				},
			})
			require.NotNil(t, pr.Review)
			cfg := &SafeOutputsConfig{CreatePullRequests: pr}
			require.NoError(t, validateCreatePullRequestReview(cfg))
			handler := buildCreatePullRequestHandlerConfig(cfg)
			assert.Equal(t, expected, handler["review"].(map[string]any)["github-token"])
			assert.Equal(t, "${{ secrets.AUTHOR_TOKEN }}", handler["github-token"])
			checkoutToken, _ := resolvePRCheckoutToken(cfg, nil)
			assert.Equal(t, "${{ secrets.AUTHOR_TOKEN }}", checkoutToken)
			data := &WorkflowData{Name: "Review test", SafeOutputs: cfg}
			agentConfig, err := generateSafeOutputsConfig(data)
			require.NoError(t, err)
			assert.NotContains(t, agentConfig, expected)
			assert.NotContains(t, agentConfig, `"review"`)
			assert.Equal(t, expected, buildCreatePullRequestHandlerConfig(cfg)["review"].(map[string]any)["github-token"])
			steps := strings.Join(compiler.buildPreambleTokenSteps(data, map[string]string{}), "")
			if useApp {
				assert.Contains(t, steps, "id: create-pull-request-review-app-token")
				assert.Contains(t, steps, "${{ vars.REVIEW_APP_ID }}")
				assert.Contains(t, steps, "${{ secrets.REVIEW_APP_KEY }}")
				assert.Contains(t, steps, "owner: upstream")
				assert.Contains(t, steps, "repositories: project")
				assert.Contains(t, steps, "permission-pull-requests: write")
				assert.NotContains(t, steps, "permission-contents:")
				assert.Contains(t, steps, "skip-token-revoke: false")
				assert.Equal(t, strings.Count(steps, stepNameLinePrefix), strings.Count(steps, "continue-on-error: true"), "all review-only preparation steps must be nonfatal")
			} else {
				assert.Empty(t, steps)
			}
			var trustedSteps []string
			compiler.addHandlerManagerConfigEnvVar(&trustedSteps, data)
			assert.Contains(t, strings.Join(trustedSteps, ""), expected)
		})
	}
}

func TestCreatePullRequestReviewValidation(t *testing.T) {
	for _, tc := range []struct {
		name   string
		review *CreatePullRequestReviewConfig
		target string
		valid  bool
	}{
		{"default", nil, "", true},
		{"empty", &CreatePullRequestReviewConfig{}, "", false},
		{"blank token", &CreatePullRequestReviewConfig{GitHubToken: " "}, "", false},
		{"conflict", &CreatePullRequestReviewConfig{GitHubToken: "token", GitHubApp: &GitHubAppConfig{}}, "", false},
		{"extra permissions", &CreatePullRequestReviewConfig{GitHubApp: &GitHubAppConfig{Permissions: map[string]string{"contents": "write"}}}, "", false},
		{"read permission", &CreatePullRequestReviewConfig{GitHubApp: &GitHubAppConfig{Permissions: map[string]string{"pull-requests": "read"}}}, "", false},
		{"wildcard repos", &CreatePullRequestReviewConfig{GitHubApp: &GitHubAppConfig{Repositories: []string{"*"}}}, "", false},
		{"dynamic unscoped", &CreatePullRequestReviewConfig{GitHubApp: &GitHubAppConfig{}}, "*", false},
		{"multiple targets", &CreatePullRequestReviewConfig{GitHubApp: &GitHubAppConfig{Owner: "upstream", Repositories: []string{"one", "two"}}}, "*", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := validateCreatePullRequestReview(&SafeOutputsConfig{CreatePullRequests: &CreatePullRequestsConfig{Review: tc.review, TargetRepoSlug: tc.target}})
			if tc.valid {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, "safe-outputs.create-pull-request.review")
			}

		})
	}
}

func TestCreatePullRequestReviewMintTargets(t *testing.T) {
	for _, tc := range []struct {
		name         string
		on           string
		app          *GitHubAppConfig
		expectedRepo string
	}{
		{"current repo", "workflow_dispatch", &GitHubAppConfig{}, "${{ github.event.repository.name }}"},
		{"reusable repo", "workflow_call:", &GitHubAppConfig{}, activationTargetRepoNameExpr},
		{"multiple repos", "workflow_dispatch", &GitHubAppConfig{Owner: "upstream", Repositories: []string{"one", "two"}, IgnoreIfMissing: true}, "repositories: |-\n            one\n            two"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.app.AppID = "${{ vars.REVIEW_APP_ID }}"
			tc.app.PrivateKey = "${{ secrets.REVIEW_APP_KEY }}"
			data := &WorkflowData{On: tc.on, SafeOutputs: &SafeOutputsConfig{CreatePullRequests: &CreatePullRequestsConfig{
				Review: &CreatePullRequestReviewConfig{GitHubApp: tc.app},
			}}}
			compiler := NewCompiler()
			compiler.jobManager = NewJobManager()
			job, _, err := compiler.buildConsolidatedSafeOutputsJob(data, "agent", "review-test.md")
			require.NoError(t, err)
			steps := strings.Join(job.Steps, "")
			assert.Contains(t, steps, tc.expectedRepo)
			assert.Contains(t, steps, "permission-pull-requests: write")
			assert.Contains(t, steps, "skip-token-revoke: false")
			assert.Contains(t, steps, "create-pull-request-review-app-token.outputs.token")
			reviewSteps := strings.Join(compiler.buildPreambleTokenSteps(data, map[string]string{}), "")
			assert.Equal(t, strings.Count(reviewSteps, stepNameLinePrefix), strings.Count(reviewSteps, "continue-on-error: true"), "all review-only preparation steps must be nonfatal")
			if tc.app.IgnoreIfMissing {
				assert.Contains(t, reviewSteps, "if:")
			}
		})
	}
}
