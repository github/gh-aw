//go:build !integration

package cli

import (
	"context"
	"encoding/base64"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseHealthFeatureFilters(t *testing.T) {
	filters, err := parseHealthFeatureFilters([]string{"system-prompt=lazy", " copilot-requests "})
	require.NoError(t, err)
	assert.Equal(t, []healthFeatureFilter{
		{Name: "system-prompt", Value: "lazy", HasValue: true},
		{Name: "copilot-requests"},
	}, filters)

	for _, invalid := range []string{"", "=lazy", "system-prompt="} {
		_, err := parseHealthFeatureFilters([]string{invalid})
		require.Error(t, err, invalid)
	}
}

func TestHealthFeaturesMatch(t *testing.T) {
	frontmatter := map[string]any{"features": map[string]any{"system-prompt": "lazy", "flag": true}}
	tests := []struct {
		specs []string
		want  bool
	}{
		{[]string{"system-prompt=lazy"}, true},
		{[]string{"system-prompt=eager"}, false},
		{[]string{"system-prompt"}, true},
		{[]string{"flag=true"}, true},
		{[]string{"system-prompt=lazy", "missing"}, false},
	}
	for _, tt := range tests {
		filters, err := parseHealthFeatureFilters(tt.specs)
		require.NoError(t, err)
		assert.Equal(t, tt.want, healthFeaturesMatch(frontmatter, filters), tt.specs)
	}
	filters, _ := parseHealthFeatureFilters([]string{"system-prompt"})
	assert.False(t, healthFeaturesMatch(map[string]any{}, filters))
}

func TestApplyHealthFleetFeatureFilter(t *testing.T) {
	head := strings.Repeat("a", 40)
	lazySHA, eagerSHA := strings.Repeat("b", 40), strings.Repeat("c", 40)
	blobs := map[string]string{
		lazySHA:  "---\non: push\nfeatures:\n  system-prompt: lazy\n---\nBody\n",
		eagerSHA: "---\non: push\nfeatures:\n  system-prompt: eager\n---\nBody\n",
	}
	oldGH := healthRunGH
	t.Cleanup(func() { healthRunGH = oldGH })
	healthRunGH = func(_ context.Context, _ string, args ...string) ([]byte, error) {
		endpoint := args[3]
		if strings.Contains(endpoint, "/contents/") {
			return []byte(`[{"path":".github/workflows/lazy.md","sha":"` + lazySHA + `","type":"file"},` +
				`{"path":".github/workflows/eager.md","sha":"` + eagerSHA + `","type":"file"}]`), nil
		}
		for sha, content := range blobs {
			if strings.HasSuffix(endpoint, "/git/blobs/"+sha) {
				return []byte(base64.StdEncoding.EncodeToString([]byte(content)) + "\n"), nil
			}
		}
		t.Fatalf("unexpected endpoint %s", endpoint)
		return nil, nil
	}
	collection := &HealthCollection{ctx: context.Background(), Host: "github.com", repoOverride: "org/repo",
		scanBranch: "main", pinnedBranchSHA: head, fleetResponses: map[string][]byte{}}
	state := &healthFleetState{
		Scope:    healthFleetScope{Branch: "main", HeadSHA: head},
		Features: []string{"system-prompt=lazy"},
		Workflows: []GitHubWorkflow{
			{Path: ".github/workflows/lazy.lock.yml"},
			{Path: ".github/workflows/eager.lock.yml"},
			{Path: ".github/workflows/plain.lock.yml"},
		},
		Verified: map[string]healthFleetWorkflowEvidence{".github/workflows/eager.lock.yml": {}},
	}

	require.NoError(t, applyHealthFleetFeatureFilter(state, collection))
	require.Len(t, state.Workflows, 1)
	assert.Equal(t, ".github/workflows/lazy.lock.yml", state.Workflows[0].Path)
	assert.NotContains(t, state.Verified, ".github/workflows/eager.lock.yml")
	assert.Equal(t, 2, healthFeatureExcludedCount(state))
}
