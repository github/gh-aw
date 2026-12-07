//go:build !integration

package cli

import (
	"context"
	"encoding/base64"
	"slices"
	"strconv"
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
	frontmatter := map[string]any{"features": map[string]any{"system-prompt": "lazy", "flag": true, "disabled": false}}
	tests := []struct {
		specs []string
		want  bool
	}{
		{[]string{"system-prompt=lazy"}, true},
		{[]string{"system-prompt=eager"}, false},
		{[]string{"system-prompt"}, true},
		{[]string{"flag=true"}, true},
		{[]string{"disabled"}, false},
		{[]string{"disabled=false"}, true},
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
			return []byte(`[{"path":".github/workflows/lazy.md","sha":"` + lazySHA + `","type":"file","size":` +
				strconv.Itoa(len(blobs[lazySHA])) + `},{"path":".github/workflows/eager.md","sha":"` + eagerSHA +
				`","type":"file","size":` + strconv.Itoa(len(blobs[eagerSHA])) + `}]`), nil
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
		scanBranch: "main", pinnedBranchSHA: head, fleetResponses: map[string][]byte{},
		APIRateLimit: &GitHubAPIRateLimitState{Remaining: 4000}}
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
	for key := range collection.fleetResponses {
		assert.NotContains(t, key, "/git/blobs/")
	}
}

func TestApplyHealthFleetFeatureFilterIsAtomicOnFrontmatterError(t *testing.T) {
	head := strings.Repeat("a", 40)
	matchedSHA, malformedSHA := strings.Repeat("b", 40), strings.Repeat("c", 40)
	blobs := map[string]string{
		matchedSHA:   "---\non: push\nfeatures:\n  system-prompt: lazy\n---\nBody\n",
		malformedSHA: "---\non: push\nfeatures:\n  system-prompt: lazy\n",
	}
	oldGH := healthRunGH
	t.Cleanup(func() { healthRunGH = oldGH })
	healthRunGH = func(_ context.Context, _ string, args ...string) ([]byte, error) {
		endpoint := args[3]
		if strings.Contains(endpoint, "/contents/") {
			return []byte(`[{"path":".github/workflows/matched.md","sha":"` + matchedSHA + `","type":"file","size":` +
				strconv.Itoa(len(blobs[matchedSHA])) + `},{"path":".github/workflows/malformed.md","sha":"` + malformedSHA +
				`","type":"file","size":` + strconv.Itoa(len(blobs[malformedSHA])) + `}]`), nil
		}
		for sha, content := range blobs {
			if strings.HasSuffix(endpoint, "/git/blobs/"+sha) {
				return []byte(base64.StdEncoding.EncodeToString([]byte(content)) + "\n"), nil
			}
		}

		t.Fatalf("unexpected endpoint %s", endpoint)
		return nil, nil
	}
	originalWorkflows := []GitHubWorkflow{
		{Path: ".github/workflows/matched.lock.yml"},
		{Path: ".github/workflows/malformed.lock.yml"},
	}
	collection := &HealthCollection{
		ctx: context.Background(), Host: "github.com", repoOverride: "org/repo",
		scanBranch: "main", pinnedBranchSHA: head, fleetResponses: map[string][]byte{},
		APIRateLimit: &GitHubAPIRateLimitState{Remaining: 4000},
	}
	state := &healthFleetState{
		Scope:     healthFleetScope{Branch: "main", HeadSHA: head},
		Features:  []string{"system-prompt=lazy"},
		Workflows: slices.Clone(originalWorkflows),
		Verified:  map[string]healthFleetWorkflowEvidence{originalWorkflows[0].Path: {}},
	}

	err := applyHealthFleetFeatureFilter(state, collection)
	require.ErrorContains(t, err, "cannot parse workflow source frontmatter")
	assert.Equal(t, originalWorkflows, state.Workflows)
	assert.Equal(t, map[string]healthFleetWorkflowEvidence{originalWorkflows[0].Path: {}}, state.Verified)
	assert.Empty(t, state.FeatureMatches)
	assert.Empty(t, collection.workflows)
	for key := range collection.fleetResponses {
		assert.NotContains(t, key, "/git/blobs/")
	}
}

func TestReadHealthWorkflowSourceEnforcesSizeLimitAndDropsCache(t *testing.T) {
	blobSHA := strings.Repeat("b", 40)
	oldGH := healthRunGH
	t.Cleanup(func() { healthRunGH = oldGH })
	healthRunGH = func(_ context.Context, _ string, _ ...string) ([]byte, error) {
		return []byte(base64.StdEncoding.EncodeToString(make([]byte, healthWorkflowSourceMaxBytes+1))), nil
	}
	collection := &HealthCollection{
		ctx: context.Background(), Host: "github.com", repoOverride: "org/repo",
		fleetResponses: map[string][]byte{},
		APIRateLimit:   &GitHubAPIRateLimitState{Remaining: 4000},
	}

	_, err := readHealthWorkflowSource(blobSHA, healthWorkflowSourceMaxBytes, collection)
	require.ErrorContains(t, err, "feature-filter limit")
	assert.Empty(t, collection.fleetResponses)
}

func TestApplyHealthFleetFeatureFilterRejectsOversizeBeforeReadingSources(t *testing.T) {
	head := strings.Repeat("a", 40)
	workflowCount := int(healthWorkflowSourcesMaxTotalBytes/healthWorkflowSourceMaxBytes) + 1
	entries := make([]string, workflowCount)
	workflows := make([]GitHubWorkflow, workflowCount)
	for i := range workflowCount {
		lockPath := ".github/workflows/workflow-" + strconv.Itoa(i) + ".lock.yml"
		sourcePath := healthWorkflowSourcePath(lockPath)
		sha := strings.Repeat("b", 40)
		entries[i] = `{"path":"` + sourcePath + `","sha":"` + sha + `","type":"file","size":` +
			strconv.Itoa(healthWorkflowSourceMaxBytes) + `}`
		workflows[i] = GitHubWorkflow{Path: lockPath}
	}
	oldGH := healthRunGH
	t.Cleanup(func() { healthRunGH = oldGH })
	healthRunGH = func(_ context.Context, _ string, args ...string) ([]byte, error) {
		if strings.Contains(args[3], "/git/blobs/") {
			t.Fatalf("oversized aggregate unexpectedly fetched source blob: %s", args[3])
		}
		return []byte("[" + strings.Join(entries, ",") + "]"), nil
	}
	collection := &HealthCollection{
		ctx: context.Background(), Host: "github.com", repoOverride: "org/repo",
		scanBranch: "main", pinnedBranchSHA: head, fleetResponses: map[string][]byte{},
		APIRateLimit: &GitHubAPIRateLimitState{Remaining: 4000},
	}
	state := &healthFleetState{
		Scope: healthFleetScope{Branch: "main", HeadSHA: head}, Features: []string{"system-prompt=lazy"},
		Workflows: workflows,
	}

	err := applyHealthFleetFeatureFilter(state, collection)
	require.ErrorContains(t, err, "workflow sources exceed")
	assert.Len(t, state.Workflows, workflowCount)
	assert.Empty(t, state.FeatureMatches)
}

func TestApplyHealthFleetFeatureFilterRejectsOversizeSourceBeforeReadingIt(t *testing.T) {
	head, blobSHA := strings.Repeat("a", 40), strings.Repeat("b", 40)
	oldGH := healthRunGH
	t.Cleanup(func() { healthRunGH = oldGH })
	healthRunGH = func(_ context.Context, _ string, args ...string) ([]byte, error) {
		if strings.Contains(args[3], "/git/blobs/") {
			t.Fatalf("oversized source unexpectedly fetched: %s", args[3])
		}
		return []byte(`[{"path":".github/workflows/large.md","sha":"` + blobSHA +
			`","type":"file","size":` + strconv.Itoa(healthWorkflowSourceMaxBytes+1) + `}]`), nil
	}
	collection := &HealthCollection{
		ctx: context.Background(), Host: "github.com", repoOverride: "org/repo",
		scanBranch: "main", pinnedBranchSHA: head, fleetResponses: map[string][]byte{},
		APIRateLimit: &GitHubAPIRateLimitState{Remaining: 4000},
	}
	state := &healthFleetState{
		Scope: healthFleetScope{Branch: "main", HeadSHA: head}, Features: []string{"system-prompt=lazy"},
		Workflows: []GitHubWorkflow{{Path: ".github/workflows/large.lock.yml"}},
	}

	err := applyHealthFleetFeatureFilter(state, collection)
	require.ErrorContains(t, err, "exceeds")
	require.Len(t, state.Workflows, 1)
	assert.Empty(t, state.FeatureMatches)
}
