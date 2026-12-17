//go:build !integration

package checkout

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDetectionAuthentication(t *testing.T) {
	app := map[string]any{"client-id": "${{ vars.APP }}", "private-key": "${{ secrets.KEY }}"}
	for _, tc := range []struct {
		name      string
		entry     map[string]any
		wantError string
	}{
		{"token replaces agent app", map[string]any{"github-app": app, "detection-github-token": "${{ secrets.READ }}"}, ""},
		{"app replaces agent token", map[string]any{"github-token": "${{ steps.mint.outputs.token }}", "detection-github-app": app}, ""},
		{"both", map[string]any{"detection-github-token": "x", "detection-github-app": app}, "mutually exclusive"},
		{"empty token", map[string]any{"detection-github-token": " "}, "non-empty string"},
		{"token type", map[string]any{"detection-github-token": true}, "non-empty string"},
		{"app type", map[string]any{"detection-github-app": true}, "must be an object"},
		{"runtime unscoped app", map[string]any{"multi": true, "repository": "${{ inputs.repos }}", "path": "targets", "allowed-repos": []any{"org/*"}, "detection-github-app": app}, "requires explicit owner and repositories"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := Decode(tc.entry)
			if tc.wantError != "" {
				require.ErrorContains(t, err, tc.wantError)
				return
			}
			require.NoError(t, err)
			require.Len(t, cfg.Entries, 1)
			if _, ok := tc.entry["detection-github-app"]; ok {
				require.NotNil(t, cfg.Entries[0].DetectionGitHubApp)
			} else {
				require.Equal(t, "${{ secrets.READ }}", cfg.Entries[0].DetectionGitHubToken)
			}
		})
	}
}
