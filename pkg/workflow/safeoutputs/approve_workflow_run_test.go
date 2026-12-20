//go:build !integration

package safeoutputs

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestApproveWorkflowRunDefaultConfiguration(t *testing.T) {
	config := new(safeOutputDecoder).parseApproveWorkflowRunConfig(map[string]any{
		"approve-workflow-run": nil,
	})

	require.NotNil(t, config)
	assert.Equal(t, new("1"), config.Max)
	assert.Empty(t, config.AllowedRepos)
	assert.True(t, config.Comment)
}

func TestApproveWorkflowRunCommentDisabled(t *testing.T) {
	config := new(safeOutputDecoder).parseApproveWorkflowRunConfig(map[string]any{
		"approve-workflow-run": map[string]any{
			"comment": false,
		},
	})

	require.NotNil(t, config)
	assert.False(t, config.Comment)

	handlerConfig := runtimeSafeOutputBuilder("approve_workflow_run")(&model.SafeOutputsConfig{ApproveWorkflowRun: config})
	assert.Equal(t, false, handlerConfig["comment"])
}

func TestApproveWorkflowRunHandlerAuthentication(t *testing.T) {
	tests := []struct {
		name     string
		config   *model.SafeOutputsConfig
		expected string
	}{
		{
			name: "per-handler external token",
			config: &model.SafeOutputsConfig{
				ApproveWorkflowRun: &model.ApproveWorkflowRunConfig{
					BaseSafeOutputConfig: model.BaseSafeOutputConfig{GitHubToken: "${{ secrets.APPROVE_TOKEN }}"},
				},
			},
			expected: "${{ secrets.APPROVE_TOKEN }}",
		},
		{
			name: "per-handler GitHub App token",
			config: &model.SafeOutputsConfig{
				ApproveWorkflowRun: &model.ApproveWorkflowRunConfig{
					BaseSafeOutputConfig: model.BaseSafeOutputConfig{GitHubApp: &model.GitHubAppConfig{AppID: "app-id", PrivateKey: "private-key"}},
				},
			},
			expected: "${{ steps.approve-workflow-run-app-token.outputs.token }}",
		},
		{
			name: "safe-outputs external token",
			config: &model.SafeOutputsConfig{
				GitHubToken:        "${{ secrets.SAFE_OUTPUTS_TOKEN }}",
				ApproveWorkflowRun: &model.ApproveWorkflowRunConfig{},
			},
			expected: "${{ secrets.SAFE_OUTPUTS_TOKEN }}",
		},
		{
			name: "safe-outputs GitHub App token",
			config: &model.SafeOutputsConfig{
				GitHubApp:          &model.GitHubAppConfig{AppID: "app-id", PrivateKey: "private-key"},
				ApproveWorkflowRun: &model.ApproveWorkflowRunConfig{},
			},
			expected: "${{ steps.safe-outputs-app-token.outputs.token }}",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			handlerConfig := runtimeSafeOutputBuilder("approve_workflow_run")(tt.config)
			assert.Equal(t, tt.expected, handlerConfig["github-token"])
		})
	}
}

func TestApproveWorkflowRunAllowedPullRequests(t *testing.T) {
	config := new(safeOutputDecoder).parseApproveWorkflowRunConfig(map[string]any{
		"approve-workflow-run": map[string]any{
			"allowed-pull-requests": "${{ inputs.allowed-pull-requests }}",
		},
	})

	require.NotNil(t, config)
	assert.Equal(t, []string{"${{ inputs.allowed-pull-requests }}"}, config.AllowedPullRequests)

	handlerConfig := runtimeSafeOutputBuilder("approve_workflow_run")(&model.SafeOutputsConfig{ApproveWorkflowRun: config})
	expression, ok := handlerConfig["allowed_pull_requests"].(templatableJSONExpression)
	require.True(t, ok)
	assert.Equal(t, "${{ toJSON(inputs.allowed-pull-requests) }}", expression.expr)
}

func TestApproveWorkflowRunAllowedPullRequestsExpressionEmitsJSONArray(t *testing.T) {
	inputExpression := "${{ needs.approval_allowlist.outputs.eligible_pull_request_numbers }}"
	wrappedExpression := "${{ toJSON(needs.approval_allowlist.outputs.eligible_pull_request_numbers) }}"
	handlerConfig := runtimeSafeOutputBuilder("approve_workflow_run")(&model.SafeOutputsConfig{
		ApproveWorkflowRun: &model.ApproveWorkflowRunConfig{AllowedPullRequests: []string{inputExpression}},
	})

	configJSON, err := MarshalSafeOutputsConfig(map[string]any{"approve_workflow_run": handlerConfig})
	require.NoError(t, err)
	assert.Contains(t, string(configJSON), `"allowed_pull_requests":`+wrappedExpression)

	t.Run("multi-element array", func(t *testing.T) {
		runtimeConfig := strings.ReplaceAll(string(configJSON), wrappedExpression, `["123","456"]`)
		var config map[string]map[string]any
		require.NoError(t, json.Unmarshal([]byte(runtimeConfig), &config))
		assert.Equal(t, []any{"123", "456"}, config["approve_workflow_run"]["allowed_pull_requests"])
	})

	t.Run("numeric array", func(t *testing.T) {
		runtimeConfig := strings.ReplaceAll(string(configJSON), wrappedExpression, `[123,456]`)
		var config map[string]map[string]any
		require.NoError(t, json.Unmarshal([]byte(runtimeConfig), &config))
		assert.Equal(t, []any{float64(123), float64(456)}, config["approve_workflow_run"]["allowed_pull_requests"])
	})

	t.Run("empty string result stays valid JSON", func(t *testing.T) {
		// toJSON("") evaluates to `""` at runtime, which must remain valid JSON even
		// though it is spliced in unquoted (see wrapExpressionWithToJSON).
		runtimeConfig := strings.ReplaceAll(string(configJSON), wrappedExpression, `""`)
		var config map[string]map[string]any
		require.NoError(t, json.Unmarshal([]byte(runtimeConfig), &config))
		assert.Empty(t, config["approve_workflow_run"]["allowed_pull_requests"])
	})
}

func TestApproveWorkflowRunAllowedPullRequestsMixedLiteralsAndExpression(t *testing.T) {
	// A slice with more than one element (even if one element looks like an expression)
	// is not treated as a templatable JSON expression: it falls back to a plain JSON
	// array of strings, matching AddStringSlice behaviour.
	config := &model.ApproveWorkflowRunConfig{AllowedPullRequests: []string{"123", "456"}}
	handlerConfig := runtimeSafeOutputBuilder("approve_workflow_run")(&model.SafeOutputsConfig{ApproveWorkflowRun: config})
	assert.Equal(t, []string{"123", "456"}, handlerConfig["allowed_pull_requests"])

	configJSON, err := MarshalSafeOutputsConfig(map[string]any{"approve_workflow_run": handlerConfig})
	require.NoError(t, err)
	assert.Contains(t, string(configJSON), `"allowed_pull_requests":["123","456"]`)
}
