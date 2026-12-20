//go:build !integration

package safeoutputs

import (
	"testing"

	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/stretchr/testify/require"
)

func TestSelectImport(t *testing.T) {
	keys := []string{"add-comment", "create-issue", "report-missing-tool"}
	main := Authored(NormalizeMissingReportKeys(map[string]any{"missing-tool": false}))
	seen := make(map[string]struct{})
	raw := map[string]any{"report-missing-tool": true, "create-issue": nil, "add-comment": false}
	first := NormalizeMissingReportKeys(raw)
	shadowed, err := SelectImport(first, keys, main.Keys, seen)
	require.NoError(t, err)
	require.Equal(t, map[string]any{"report-missing-tool": true}, shadowed)
	require.NotContains(t, first, "report-missing-tool")
	require.Contains(t, first, "create-issue")
	require.Contains(t, raw, "report-missing-tool")

	_, err = SelectImport(map[string]any{"missing-tool": true, "report-missing-tool": false}, keys, main.Keys, seen)
	require.NoError(t, err)
	_, err = SelectImport(first, keys, main.Keys, seen)
	require.ErrorContains(t, err, "'add-comment'")
}

func TestContinuationLimitIsStricter(t *testing.T) {
	max := "-1"
	config := &model.RequestContinuationConfig{}
	config.Max = &max
	require.NoError(t, CheckMaxField("add_comment", &max))
	require.ErrorContains(t, ValidateRequestContinuationMax(config), "positive integer")
	max = "${{ inputs.max }}"
	require.NoError(t, ValidateRequestContinuationMax(config))
}
