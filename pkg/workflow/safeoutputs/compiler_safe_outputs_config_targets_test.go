//go:build !integration

package safeoutputs

import (
	"testing"

	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMarshalSafeOutputsConfigPreservesTemplatableExpressionOperators(t *testing.T) {
	builder := NewHandlerConfigBuilder()
	builder.AddTemplatableJSONSlice("items", []string{"${{ condition && value || fallback }}"})

	configJSON, err := MarshalSafeOutputsConfig(builder.config)

	require.NoError(t, err)
	assert.Contains(t, string(configJSON), "${{ toJSON(condition && value || fallback) }}")
	assert.NotContains(t, string(configJSON), `\u0026`)
}

func TestSetIssueStatusTargetExpressionIsSerializedAsOneJSONValue(t *testing.T) {
	config := runtimeSafeOutputBuilder("set_issue_status")(&model.SafeOutputsConfig{
		SetIssueStatus: &model.SetIssueStatusConfig{
			Target:     "${{ inputs.issue_target }}",
			AllowClose: true,
		},
	})
	configJSON, err := MarshalSafeOutputsConfig(map[string]any{"set_issue_status": config})
	require.NoError(t, err)
	assert.Contains(t, string(configJSON), `"target":${{ toJSON(inputs.issue_target) }}`)
	assert.Contains(t, string(configJSON), `"allow_close":true`)
}
