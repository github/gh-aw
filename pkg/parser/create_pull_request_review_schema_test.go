package parser

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCreatePullRequestReviewSchema(t *testing.T) {
	app := map[string]any{"client-id": "${{ vars.APP_ID }}", "private-key": "${{ secrets.APP_KEY }}"}
	for _, tc := range []struct {
		name   string
		review any
		valid  bool
	}{
		{"token", map[string]any{"github-token": "${{ secrets.REVIEW_TOKEN }}"}, true},
		{"step token", map[string]any{"github-token": "${{ steps.mint.outputs.token }}"}, true},
		{"app", map[string]any{"github-app": app}, true},
		{"conflict", map[string]any{"github-token": "${{ secrets.REVIEW_TOKEN }}", "github-app": app}, false},
		{"empty", map[string]any{}, false},
		{"typo", map[string]any{"github-tokne": "${{ secrets.REVIEW_TOKEN }}"}, false},
		{"string", "token", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateMainWorkflowFrontmatterWithSchemaAndLocation(map[string]any{
				"on":           "workflow_dispatch",
				"safe-outputs": map[string]any{"create-pull-request": map[string]any{"review": tc.review}},
			}, "workflow.md")
			if tc.valid {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
			}
		})
	}
}
