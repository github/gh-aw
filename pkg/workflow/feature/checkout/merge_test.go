//go:build !integration

package checkout

import (
	"testing"

	"github.com/github/gh-aw/pkg/workflow/githubapp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWorkspace(t *testing.T) {
	empty := Merge(nil)
	assert.Nil(t, empty.Default())
	assert.Equal(t, Workspace{RootRepository: "${{ github.repository }}"}, empty.Workspace())

	merged := Merge([]*Entry{
		{Wiki: true}, {}, {Repository: "org/first", Path: "."},
		{Repository: "org/docs.wiki", Wiki: true, Path: "./src"},
		{Repository: "org/docs", Wiki: true, Path: "./src", Current: true},
		{Repository: "org/last", Path: "."},
	})
	assert.Same(t, merged.Ordered[1], merged.Default())
	assert.Equal(t, Workspace{
		HasCurrent: true, CurrentRepository: "org/docs.wiki", CurrentPath: "src",
		HasExternalRoot: true, RootRepository: "org/last",
	}, merged.Workspace())

	root := Merge([]*Entry{{Current: true, Path: "."}})
	assert.Equal(t, Workspace{HasCurrent: true, RootRepository: "${{ github.repository }}"}, root.Workspace())
	wiki := Merge([]*Entry{{Current: true, Wiki: true}})
	assert.Equal(t, "${{ github.repository }}.wiki", wiki.Workspace().CurrentRepository)
	assert.Equal(t, "${{ github.repository }}.wiki", wiki.Workspace().RootRepository)
	explicit := Resolved{SkipDefault: true, Entries: []*Entry{{Repository: "org/other", Path: "./src", Current: true}}}.Merge()
	assert.Nil(t, explicit.Default())
	assert.Equal(t, Workspace{
		HasCurrent: true, CurrentPath: "src", CurrentRepository: "org/other",
		RootRepository: "${{ github.repository }}",
	}, explicit.Workspace())
}

// TestDeeperFetchDepth tests the fetch-depth comparison logic.
func TestDeeperFetchDepth(t *testing.T) {
	ptr := func(n int) *int { return &n }

	tests := []struct {
		name     string
		a, b     *int
		expected *int
	}{
		{"both nil returns nil", nil, nil, nil},
		{"a nil returns b", nil, ptr(5), ptr(5)},
		{"b nil returns a", ptr(5), nil, ptr(5)},
		{"0 beats positive", ptr(0), ptr(5), ptr(0)},
		{"positive beats 0 (reversed)", ptr(5), ptr(0), ptr(0)},
		{"larger positive wins", ptr(3), ptr(10), ptr(10)},
		{"smaller positive loses", ptr(10), ptr(3), ptr(10)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := deeperFetchDepth(tt.a, tt.b)
			if tt.expected == nil {
				assert.Nil(t, result, "should be nil")
			} else {
				require.NotNil(t, result, "should not be nil")
				assert.Equal(t, *tt.expected, *result, "should return correct value")
			}
		})
	}
}

func TestMergeTargets(t *testing.T) {
	entries := []*Entry{nil, {Repository: "org/docs.wiki", Wiki: true}, {Wiki: true, Path: "."},
		{Repository: "org/docs", Wiki: true}, {Repository: "org/docs"}, {Repository: "org/docs", Multi: true},
		{Repository: "org/docs", Path: "nested"}, {Path: "."}, {}}
	assert.Equal(t, -1, Merge(entries[:2]).DefaultIndex)
	assert.Equal(t, 1, Merge(entries[:3]).DefaultIndex)
	got := Merge(entries)
	assert.Equal(t, 5, got.DefaultIndex)
	var targets []Target
	for _, e := range got.Ordered {
		targets = append(targets, e.Target)
	}
	assert.Equal(t, []Target{{Repository: "org/docs", Wiki: true}, {Wiki: true}, {Repository: "org/docs"},
		{Repository: "org/docs", Multi: true}, {Repository: "org/docs", Path: "nested"}, {}}, targets)
	assert.Equal(t, "org/docs.wiki", entries[1].Repository)
	assert.Equal(t, ".", entries[2].Path)
}

func TestMergeSettings(t *testing.T) {
	write, detect := &githubapp.Config{}, &githubapp.Config{}
	got := Merge([]*Entry{
		{Ref: "main", GitHubToken: "read", DetectionGitHubApp: detect, SparseCheckout: " a\nb", Fetch: []string{" main ", "main"}},
		{Ref: "other", GitHubApp: write, SafeOutputGitHubApp: write, DetectionGitHubToken: "later", SparseCheckout: "b\n\nc", Fetch: []string{"main", "next"}},
		{SafeOutputGitHubApp: detect},
	})
	require.Len(t, got.Ordered, 1)
	e := got.Ordered[0]
	assert.Equal(t, "main", e.Ref)
	assert.Equal(t, "read", e.Token)
	assert.Nil(t, e.GitHubApp)
	assert.Same(t, write, e.SafeOutputApp)
	assert.Same(t, detect, e.DetectionApp)
	assert.Empty(t, e.DetectionToken)
	assert.Equal(t, []string{"a", "b", "c"}, e.SparsePatterns)
	assert.Equal(t, []string{"main", "next"}, e.FetchRefs)
}

func TestMergeRepositoryList(t *testing.T) {
	yes, limit := true, 20
	got := Merge([]*Entry{
		{Multi: true, AllowedRepos: []string{"org/docs"}, MaxRepos: &limit, DataOnly: true, AllowPrivateRepos: &yes},
		{Multi: true, AllowedRepos: []string{"org/*"}},
	})
	require.Len(t, got.Ordered, 1)
	e := got.Ordered[0]
	assert.Equal(t, []string{"org/docs"}, e.AllowedRepos)
	assert.Equal(t, 10, e.MaxRepos)
	assert.False(t, e.DataOnly)
	assert.False(t, e.AllowPrivateRepos)
	assert.Equal(t, -1, got.DefaultIndex)
}
