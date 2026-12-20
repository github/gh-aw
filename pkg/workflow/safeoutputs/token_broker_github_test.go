//go:build !integration

package safeoutputs

import (
	"github.com/stretchr/testify/assert"
	"testing"
)

func TestTokenBrokerGitHubCheckoutAndOverrides(t *testing.T) {
	data, output, jobs := compileGitHubBrokerTest(t, "safe-outputs:\n  token-broker: true\n  threat-detection: false\n  create-pull-request:\n  update-issue:\n    github-token: ${{ secrets.ISSUE_TOKEN }}\n")
	assertGitHubBrokerConsumer(t, jobs["safe_outputs"], "safe-outputs-app-token")
	assert.Contains(t, output, "token: ${{ steps.safe-outputs-app-token.outputs.token }}")
	assert.Equal(t, "${{ secrets.ISSUE_TOKEN }}", runtimeSafeOutputBuilder("update_issue")(data.SafeOutputs)["github-token"])
	token, custom := resolvePRCheckoutToken(data.SafeOutputs, nil)
	assert.True(t, custom)
	assert.Equal(t, "${{ steps.safe-outputs-app-token.outputs.token }}", token)
	data.SafeOutputs.CreatePullRequests.GitHubToken = "${{ secrets.PR_TOKEN }}"
	token, custom = resolvePRCheckoutToken(data.SafeOutputs, nil)
	assert.True(t, custom)
	assert.Equal(t, "${{ secrets.PR_TOKEN }}", token)
	assert.Equal(t, "${{ secrets.PR_TOKEN }}", resolveSafeOutputGitHubTokenForConfig(data, "${{ secrets.PR_TOKEN }}", resolveSafeOutputGitHubToken, true))
	assert.NotContains(t, resolveSafeOutputGitHubTokenForConfig(data, "", getEffectiveCopilotCodingAgentGitHubToken, false), "safe-outputs-app-token")
}
