//go:build !integration

package workflow

import (
	"testing"

	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBuildDetectionAcceptedCondition(t *testing.T) {
	condition := RenderCondition(buildDetectionAcceptedCondition())
	assert.Equal(t, "needs.detection.result == 'success' && needs.detection.outputs.detection_success == 'true'", condition)
	node, err := conditions.ParseExpression(condition)
	require.NoError(t, err)
	for _, result := range []string{"success", "failure", "cancelled", "skipped", ""} {
		for _, accepted := range []string{"true", "false", ""} {
			values := map[string]string{
				"needs.detection.result":                    result,
				"needs.detection.outputs.detection_success": accepted,
			}
			assert.Equal(t, result == "success" && accepted == "true", evaluateDetectionRedactionGate(t, node, values),
				"result=%q detection_success=%q", result, accepted)
		}
	}
}

func TestInjectStepConditionPreservesInlineFormatting(t *testing.T) {
	gate := &conditions.ExpressionNode{Expression: "first || second"}
	for _, tc := range []struct {
		name, existing, want string
	}{
		{"raw", "ready", "first || second && (ready)"},
		{"wrapped", "${{ ready }}", "${{ (first || second) && (ready) }}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			steps := injectStepCondition([]string{"      - name: Test\n        if: " + tc.existing + "\n"}, gate)
			require.Equal(t, []string{"      - name: Test\n        if: " + tc.want + "\n"}, steps)
		})
	}
}
