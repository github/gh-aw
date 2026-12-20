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
