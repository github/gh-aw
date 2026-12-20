package safeoutputs

import (
	"github.com/stretchr/testify/assert"
	"testing"
)

func TestNativePeripheralWholeExpressionBoundaries(t *testing.T) {
	assert.True(t, isGitHubExpression("${{ format('}}', inputs.value) }}"))
	assert.False(t, isGitHubExpression("${{ inputs.one }}-${{ inputs.two }}"))
	assert.False(t, isGitHubExpression("${{ inputs.one }}literal"))
	assert.False(t, isGitHubExpression("${{ }}"))
	job, ok := extractNeedsJobFromOutputExpression("${{ needs['build'].outputs['value'] }}")
	assert.True(t, ok)
	assert.Equal(t, "build", job)
	_, ok = extractNeedsJobFromOutputExpression("${{ needs.build.result.value }}")
	assert.False(t, ok)
	assert.Equal(t, "${{ toJSON (needs['build'].outputs.value) }}", WrapExpressionWithToJSON("${{ toJSON (needs['build'].outputs.value) }}"))
}
