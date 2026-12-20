package safeoutputs

import (
	"testing"

	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/stretchr/testify/assert"
)

func TestGetSortedSafeOutputFieldNames_MatchesSortedKeys(t *testing.T) {
	t.Parallel()

	expected := sliceutil.SortedKeys(safeOutputFieldMapping)
	first := SortedFieldNames()
	second := SortedFieldNames()

	assert.Equal(t, expected, first)
	assert.Equal(t, expected, second)
	if assert.NotEmpty(t, first) && assert.NotEmpty(t, second) {
		assert.Equal(t, &first[0], &second[0], "expected cached field names to reuse the same backing slice")
	}
}
