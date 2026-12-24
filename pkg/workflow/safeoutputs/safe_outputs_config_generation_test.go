//go:build !integration

package safeoutputs

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSanitizeAgentSafeOutputsConfigJSONExpression(t *testing.T) {
	fields := map[string]any{
		"allowed_pull_requests": newTemplatableJSONExpression("${{ toJSON(needs.publish.outputs.ids) }}"),
	}
	SanitizeAgentConfig(map[string]any{"approve_workflow_run": fields}, []string{"publish"})
	assert.Equal(t, []any{}, fields["allowed_pull_requests"])
}

func TestSanitizeAgentConfigLeavesResolvableExpressions(t *testing.T) {
	tests := []struct {
		name  string
		value any
	}{
		{name: "expression referencing a resolvable job", value: "${{ needs.build.outputs.ids }}"},
		{name: "plain string", value: "publish"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fields := map[string]any{"allowed_pull_requests": tt.value}
			SanitizeAgentConfig(map[string]any{"approve_workflow_run": fields}, []string{"publish"})
			assert.Equal(t, tt.value, fields["allowed_pull_requests"])
		})
	}
}
