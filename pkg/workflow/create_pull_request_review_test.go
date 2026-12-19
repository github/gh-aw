//go:build !integration

package workflow

import (
	"encoding/json"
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
			host := NewCompiler()
			compiler := withTestJobs(host)
			pr := new(safeOutputDecoder).parseCreatePullRequestsConfig(map[string]any{
				"create-pull-request": map[string]any{
					"github-token": "${{ secrets.AUTHOR_TOKEN }}", "target-repo": "upstream/project",
					"head-repo": "fork/project", "review": reviewMap,
				},
			})
			require.NotNil(t, pr.Review)
			cfg := &SafeOutputsConfig{CreatePullRequests: pr}
			require.NoError(t, validateCreatePullRequestReview(cfg))
			handler := runtimeSafeOutputBuilder("create_pull_request")(cfg)
			reviewToken := handler["review"].(map[string]any)["github-token"].(templatableJSONExpression)
			assert.Equal(t, wrapExpressionWithToJSON(expected), reviewToken.expr)
			assert.Equal(t, "${{ secrets.AUTHOR_TOKEN }}", handler["github-token"])
			checkoutToken, _ := resolvePRCheckoutToken(cfg, nil)
			assert.Equal(t, "${{ secrets.AUTHOR_TOKEN }}", checkoutToken)
			data := &WorkflowData{DisplayName: "Review test", SafeOutputs: cfg}
			agentConfig, err := generateSafeOutputsConfig(data, nil)
			require.NoError(t, err)
			assert.NotContains(t, agentConfig, expected)
			assert.NotContains(t, agentConfig, `"review"`)
			configJSON, err := marshalSafeOutputsConfig(map[string]any{"create_pull_request": handler})
			require.NoError(t, err)
			assert.Contains(t, string(configJSON), `"github-token":`+wrapExpressionWithToJSON(expected))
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
			assert.Contains(t, strings.Join(trustedSteps, ""), wrapExpressionWithToJSON(expected))
		})
	}
}

func TestCreatePullRequestReviewTokenJSONEncoding(t *testing.T) {
	cfg := &SafeOutputsConfig{CreatePullRequests: &CreatePullRequestsConfig{
		Review: &CreatePullRequestReviewConfig{GitHubToken: "${{ secrets.REVIEW_TOKEN }}"},
	}}
	raw, err := marshalSafeOutputsConfig(map[string]any{"create_pull_request": runtimeSafeOutputBuilder("create_pull_request")(cfg)})
	require.NoError(t, err)
	token := "quote\" slash\\ newline\n"
	encoded, err := json.Marshal(token)
	require.NoError(t, err)
	rendered := strings.ReplaceAll(string(raw), "${{ toJSON(secrets.REVIEW_TOKEN) }}", string(encoded))
	var decoded map[string]any
	require.NoError(t, json.Unmarshal([]byte(rendered), &decoded))
	review := decoded["create_pull_request"].(map[string]any)["review"].(map[string]any)
	assert.Equal(t, token, review["github-token"])
}

func TestCreatePullRequestReviewValidation(t *testing.T) {
	for _, tc := range []struct {
		name    string
		review  *CreatePullRequestReviewConfig
		target  string
		allowed []string
		valid   bool
	}{
		{"default", nil, "", nil, true},
		{"empty", &CreatePullRequestReviewConfig{}, "", nil, false},
		{"blank token", &CreatePullRequestReviewConfig{GitHubToken: " "}, "", nil, false},
		{"conflict", &CreatePullRequestReviewConfig{GitHubToken: "token", GitHubApp: &GitHubAppConfig{}}, "", nil, false},
		{"extra permissions", &CreatePullRequestReviewConfig{GitHubApp: &GitHubAppConfig{Permissions: map[string]string{"contents": "write"}}}, "", nil, false},
		{"read permission", &CreatePullRequestReviewConfig{GitHubApp: &GitHubAppConfig{Permissions: map[string]string{"pull-requests": "read"}}}, "", nil, false},
		{"wildcard repos", &CreatePullRequestReviewConfig{GitHubApp: &GitHubAppConfig{Repositories: []string{"*"}}}, "", nil, false},
		{"empty repo", &CreatePullRequestReviewConfig{GitHubApp: &GitHubAppConfig{Repositories: []string{""}}}, "", nil, false},
		{"expression repo", &CreatePullRequestReviewConfig{GitHubApp: &GitHubAppConfig{Repositories: []string{"${{ vars.REVIEW_REPO }}"}}}, "", nil, false},
		{"newline repo", &CreatePullRequestReviewConfig{GitHubApp: &GitHubAppConfig{Repositories: []string{"one\n*"}}}, "", nil, false},
		{"dynamic unscoped", &CreatePullRequestReviewConfig{GitHubApp: &GitHubAppConfig{}}, "*", nil, false},
		{"wildcard missing owner", &CreatePullRequestReviewConfig{GitHubApp: &GitHubAppConfig{Repositories: []string{"one"}}}, "*", nil, false},
		{"allowed unscoped", &CreatePullRequestReviewConfig{GitHubApp: &GitHubAppConfig{}}, "", []string{"upstream/other"}, false},
		{"allowed scoped", &CreatePullRequestReviewConfig{GitHubApp: &GitHubAppConfig{Repositories: []string{"other"}}}, "", []string{"upstream/other"}, true},
		{"multiple targets", &CreatePullRequestReviewConfig{GitHubApp: &GitHubAppConfig{Owner: "upstream", Repositories: []string{"one", "two"}}}, "*", nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := validateCreatePullRequestReview(&SafeOutputsConfig{CreatePullRequests: &CreatePullRequestsConfig{Review: tc.review, TargetRepoSlug: tc.target, AllowedRepos: tc.allowed}})
			if tc.valid {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, "safe-outputs.create-pull-request.review")
				require.ErrorContains(t, err, "Example:\n  safe-outputs:")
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
		{"reusable repo", "workflow_call:", &GitHubAppConfig{}, "${{ github.event.repository.name }}"},
		{"multiple repos", "workflow_dispatch", &GitHubAppConfig{Owner: "upstream", Repositories: []string{"one", "two"}, IgnoreIfMissing: true}, "repositories: |-\n            one\n            two"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.app.AppID = "${{ vars.REVIEW_APP_ID }}"
			tc.app.PrivateKey = "${{ secrets.REVIEW_APP_KEY }}"
			data := &WorkflowData{Triggers: TriggerSummary{YAML: tc.on}, SafeOutputs: &SafeOutputsConfig{CreatePullRequests: &CreatePullRequestsConfig{
				Review: &CreatePullRequestReviewConfig{GitHubApp: tc.app},
			}}}
			compiler := newJobBuilderCompiler()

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
			} else {
				assert.NotContains(t, reviewSteps, "        if:", "review App preparation is unconditional even without a caution")
			}
		})
	}
}
