//go:build !integration

package safeoutputs

import (
	"testing"

	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/stretchr/testify/require"
)

func TestRequestContinuationRouteParsing(t *testing.T) {
	parse := func(fields map[string]any) *model.RequestContinuationConfig {
		return new(safeOutputDecoder).parseRequestContinuationConfig(map[string]any{"request-continuation": fields})
	}
	for _, entry := range []struct {
		fields map[string]any
		route  string
		depth  int
	}{
		{map[string]any{"route": "workqueue"}, "workqueue", 1},
		{map[string]any{"route": "workqueue", "max-depth": 2, "max": 1}, "workqueue", 2},
		{map[string]any{"route": "issue"}, "issue", 0},
		{map[string]any{"route": "dispatch", "workflow": "summarize", "max-depth": float64(16)}, "dispatch", 16},
	} {
		config := parse(entry.fields)
		require.NoError(t, config.ParseError, "%v", entry.fields)
		require.Equal(t, entry.route, config.Route)
		require.Equal(t, entry.depth, config.MaxDepth)
		require.Equal(t, "1", *config.Max)
	}
	for _, entry := range []struct {
		fields map[string]any
		field  string
	}{
		{map[string]any{"route": "queue"}, "route"},
		{map[string]any{"route": "${{ inputs.route }}"}, "route"},
		{map[string]any{"route": true}, "route"},
		{map[string]any{"route": "workqueue", "max": 2}, "max"},
		{map[string]any{"route": "workqueue", "max": "${{ inputs.max }}"}, "max"},
		{map[string]any{"route": "workqueue", "max-depth": 0}, "max-depth"},
		{map[string]any{"route": "workqueue", "max-depth": 17}, "max-depth"},
		{map[string]any{"route": "workqueue", "max-depth": 1.5}, "max-depth"},
		{map[string]any{"route": "workqueue", "max-depth": "${{ inputs.depth }}"}, "max-depth"},
		{map[string]any{"route": "workqueue", "workflow": "summarize"}, "workflow"},
		{map[string]any{"route": "issue", "max-depth": 2}, "max-depth"},
		{map[string]any{"route": "dispatch"}, "workflow"},
		{map[string]any{"route": "dispatch", "workflow": "../summarize"}, "workflow"},
		{map[string]any{"route": "dispatch", "workflow": "summarize.md"}, "workflow"},
		{map[string]any{"route": "dispatch", "workflow": "${{ inputs.workflow }}"}, "workflow"},
		{map[string]any{"route": "dispatch", "workflow": "summarize", "github-token": "x"}, "github-token"},
		{map[string]any{"workflow": "summarize"}, "workflow"},
		{map[string]any{"max-depth": 2}, "max-depth"},
	} {
		config := parse(entry.fields)
		require.Error(t, config.ParseError, "%v", entry.fields)
		require.Contains(t, config.ParseError.Error(), "safe-outputs.request-continuation."+entry.field, "%v", entry.fields)
	}
	// Advisory forms keep PR behavior.
	for _, fields := range []map[string]any{{}, {"max": 3}, {"max": "${{ inputs.max }}"}} {
		config := parse(fields)
		require.NoError(t, config.ParseError)
		require.Empty(t, config.Route)
	}
}
