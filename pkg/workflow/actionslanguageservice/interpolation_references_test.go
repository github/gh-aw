package actionslanguageservice

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestInterpolationReferences(t *testing.T) {
	assert.Equal(t,
		[][]string{{"github", "ref"}, {"secrets", "TOKEN"}},
		InterpolationReferences("plain ${{ github.ref }} text ${{ format('{0}', secrets.TOKEN) }} ${{ 'github.sha' }}"))
	assert.Empty(t, InterpolationReferences("no expressions github.ref"))
	assert.Empty(t, InterpolationReferences("${{ github. }}"), "invalid expressions are skipped")
}

func TestReferenceHasPrefix(t *testing.T) {
	assert.True(t, ReferenceHasPrefix([]string{"GitHub", "event", "number"}, []string{"github", "event"}))
	assert.True(t, ReferenceHasPrefix([]string{"github"}, nil))
	assert.False(t, ReferenceHasPrefix([]string{"github"}, []string{"github", "event"}))
	assert.False(t, ReferenceHasPrefix([]string{"github", "ref"}, []string{"github", "event"}))
}
