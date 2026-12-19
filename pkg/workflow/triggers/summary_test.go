//go:build !integration

package triggers

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestDeclaredTriggers(t *testing.T) {
	assert.False(t, Summarize(nil).HasOn)
	manual := Summarize(map[string]any{"on": "workflow_dispatch"})
	assert.True(t, manual.DispatchOnly)
	assert.Equal(t, []string{"workflow_dispatch"}, manual.Names)

	list := []any{"workflow_run", "pull_request", nil, "pull_request"}
	assert.Equal(t, []string{"workflow_run", "pull_request", "pull_request"}, RawNames(list))
	events := Summarize(map[string]any{"on": list})
	assert.Equal(t, []string{"pull_request", "pull_request", "workflow_run"}, events.Names)
	assert.True(t, events.HasPullRequest)
	assert.False(t, events.WorkflowRun)
	assert.Empty(t, events.HeadSHAExpression)

	mapping := Summarize(map[string]any{"on": map[string]any{
		"workflow_dispatch": map[string]any{"inputs": map[string]any{"item_number": map[string]any{"required": true}}},
		"workflow_call":     map[string]any{"inputs": map[string]any{"topic": map[string]any{"required": true}}},
		"labels":            []any{"", 1, "triage"},
	}})
	assert.Equal(t, []string{"labels", "workflow_call", "workflow_dispatch"}, mapping.Names)
	assert.Equal(t, []string{"triage"}, mapping.LabelNames)
	assert.True(t, mapping.HasDispatchItemNumber)
	assert.True(t, mapping.DispatchInputs["item_number"].Required)
	assert.True(t, mapping.CallInputs["topic"].Required)
}

func TestDeclaredTargetPolicy(t *testing.T) {
	summary := Summarize(map[string]any{"on": map[string]any{
		"pull_request_target": map[string]any{
			"forks": []any{"org/*", "*"}, "acknowledge-risk": true,
			"allowed-checkouts": []any{map[string]any{"repository": "org/repo", "ref": "main"}},
		},
		"workflow_run": nil,
	}})
	assert.True(t, summary.Target.SupportedForks)
	assert.True(t, summary.Target.UnrestrictedForks)
	assert.True(t, summary.Target.Acknowledged)
	assert.Equal(t, "${{ github.event.workflow_run.head_sha }}", summary.HeadSHAExpression)
	if assert.Len(t, summary.Target.AllowedCheckouts, 1) {
		assert.Equal(t, "org/repo", summary.Target.AllowedCheckouts[0].Repository)
		assert.Equal(t, "main", summary.Target.AllowedCheckouts[0].Ref)
	}
}

func TestExtractLabelNames(t *testing.T) {

	tests := []struct {
		name        string
		frontmatter map[string]any
		expected    []string
	}{
		{
			name: "single label name as string",
			frontmatter: map[string]any{
				"on": map[string]any{
					"pull_request_target": map[string]any{
						"types": []any{"labeled"},
					},
					"labels": "panel-review",
				},
			},
			expected: []string{"panel-review"},
		},
		{
			name: "multiple label names as array",
			frontmatter: map[string]any{
				"on": map[string]any{
					"pull_request_target": map[string]any{
						"types": []any{"labeled"},
					},
					"labels": []any{"panel-review", "needs-triage"},
				},
			},
			expected: []string{"panel-review", "needs-triage"},
		},
		{
			name: "no labels field returns nil",
			frontmatter: map[string]any{
				"on": map[string]any{
					"pull_request_target": map[string]any{
						"types": []any{"labeled"},
					},
				},
			},
			expected: nil,
		},
		{
			name:        "no on section returns nil",
			frontmatter: map[string]any{},
			expected:    nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := Summarize(tt.frontmatter).LabelNames
			assert.Equal(t, tt.expected, result, "extractLabelNames should return expected label names")
		})
	}
}

func TestHasSupportedPullRequestTargetForksRejectsMalformedValues(t *testing.T) {
	for _, forks := range []any{nil, true, 1, []any{nil}, []any{true}, []any{"*", "trusted/repo*"}, map[string]any{"author-association": []any{"OWNER"}}} {
		assert.False(t, hasSupportedPullRequestTargetForks(map[string]any{"forks": forks}), "forks: %#v", forks)
	}
}
