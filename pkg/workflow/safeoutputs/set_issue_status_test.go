//go:build !integration

package safeoutputs

import (
	"testing"

	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSetIssueStatusConfig(t *testing.T) {
	assert.Nil(t, new(safeOutputDecoder).parseSetIssueStatusConfig(map[string]any{}))
	config := new(safeOutputDecoder).parseSetIssueStatusConfig(map[string]any{"set-issue-status": nil})
	require.NotNil(t, config)
	assert.False(t, config.AllowClose)
	assert.False(t, config.AllowReopen)

	config = new(safeOutputDecoder).parseSetIssueStatusConfig(map[string]any{"set-issue-status": map[string]any{
		"allowed": []any{"In progress", 12}, "allow-close": true, "allow-reopen": true,
		"target": "*", "target-repo": "owner/repo", "allowed-repos": []any{"other/repo"},
		"required-labels": []any{"triaged"}, "required-title-prefix": "[work]", "max": 7,
	}})
	require.NotNil(t, config)
	assert.Equal(t, []any{"In progress", uint64(12)}, config.Allowed)
	assert.True(t, config.AllowClose)
	assert.True(t, config.AllowReopen)
	assert.Equal(t, "*", config.Target)
	assert.Equal(t, "owner/repo", config.TargetRepoSlug)
	assert.Equal(t, []string{"other/repo"}, config.AllowedRepos)
	assert.Equal(t, []string{"triaged"}, config.RequiredLabels)
	assert.Equal(t, "[work]", config.RequiredTitlePrefix)
	assert.Equal(t, "7", *config.Max)

	built := runtimeSafeOutputBuilder("set_issue_status")(&model.SafeOutputsConfig{SetIssueStatus: config})
	assert.Equal(t, true, built["allow_close"])
	assert.Equal(t, true, built["allow_reopen"])
	assert.Equal(t, config.Allowed, built["allowed"])
	assert.Equal(t, config.RequiredLabels, built["required_labels"])
	assert.Equal(t, config.AllowedRepos, built["allowed_repos"])
	assert.Equal(t, "owner/repo", built["target-repo"])
	assert.Nil(t, runtimeSafeOutputBuilder("set_issue_status")(&model.SafeOutputsConfig{}))
	defaults := runtimeSafeOutputBuilder("set_issue_status")(&model.SafeOutputsConfig{SetIssueStatus: &model.SetIssueStatusConfig{}})
	assert.Equal(t, false, defaults["allow_close"])
	assert.Equal(t, false, defaults["allow_reopen"])
	assert.NotContains(t, defaults, "allowed")
}
