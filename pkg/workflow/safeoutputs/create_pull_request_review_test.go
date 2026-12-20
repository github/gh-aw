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

func TestCreatePullRequestReviewTokenJSONEncoding(t *testing.T) {
	cfg := &model.SafeOutputsConfig{CreatePullRequests: &model.CreatePullRequestsConfig{
		Review: &model.CreatePullRequestReviewConfig{GitHubToken: "${{ secrets.REVIEW_TOKEN }}"},
	}}
	raw, err := MarshalSafeOutputsConfig(map[string]any{"create_pull_request": runtimeSafeOutputBuilder("create_pull_request")(cfg)})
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
