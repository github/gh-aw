//go:build !integration

package checkout_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/workflow/feature/checkout"
)

// TestSpec_PublicAPI_DecodeEntries derives from the README requirement that
// decoding retain duplicates for validation and trust checks.
func TestSpec_PublicAPI_DecodeEntries(t *testing.T) {
	t.Parallel()
	entries, err := checkout.DecodeEntries([]any{
		map[string]any{"repository": "example/content", "path": "content", "ref": "main"},
		map[string]any{"repository": "example/content", "path": "content", "ref": "imported"},
	})
	require.NoError(t, err, "duplicate checkout declarations should decode")
	require.Len(t, entries, 2, "decoding should preserve each declaration for validation")
	assert.Equal(t, "main", entries[0].Ref, "decoding should retain the first declaration")
	assert.Equal(t, "imported", entries[1].Ref, "decoding should retain the duplicate declaration")
}

// TestSpec_PublicAPI_Resolve derives from the README requirement that main
// workflow declarations precede imports without collapsing duplicates.
func TestSpec_PublicAPI_Resolve(t *testing.T) {
	t.Parallel()
	mainEntry := &checkout.Entry{Repository: "example/content", Path: "content", Ref: "main"}
	importEntry := &checkout.Entry{Repository: "example/content", Path: "content", Ref: "imported"}
	resolved := checkout.Resolve(
		checkout.Config{Present: true, Entries: []*checkout.Entry{mainEntry}},
		[]checkout.Config{{Present: true, Entries: []*checkout.Entry{importEntry}}},
		checkout.Options{},
	)
	require.Len(t, resolved.Entries, 2, "resolution should retain both declarations")
	assert.Equal(t, "main", resolved.Entries[0].Ref, "main declarations should precede imports")
	assert.Equal(t, "imported", resolved.Entries[1].Ref, "imports should follow main declarations")
}

// TestSpec_PublicAPI_Merge_Grouping derives from the four grouping dimensions
// explicitly listed in the README: repository, path, wiki and repository-list mode.
func TestSpec_PublicAPI_Merge_Grouping(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		second checkout.Entry
		count  int
	}{
		{name: "same target", second: checkout.Entry{Repository: "example/content", Path: "content"}, count: 1},
		{name: "different repository", second: checkout.Entry{Repository: "example/other", Path: "content"}, count: 2},
		{name: "different path", second: checkout.Entry{Repository: "example/content", Path: "other"}, count: 2},
		{name: "different wiki mode", second: checkout.Entry{Repository: "example/content", Path: "content", Wiki: true}, count: 2},
		{name: "different repository-list mode", second: checkout.Entry{Repository: "example/content", Path: "content", Multi: true}, count: 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			first := &checkout.Entry{Repository: "example/content", Path: "content"}
			merged := checkout.Merge([]*checkout.Entry{first, &tt.second})
			assert.Len(t, merged.Ordered, tt.count, "Merge should group only matching documented target dimensions")
		})
	}
}

// TestSpec_PublicAPI_Merge_FirstOccurrence derives from the README requirement
// to retain the first position, ref and declared credentials when merging imports.
func TestSpec_PublicAPI_Merge_FirstOccurrence(t *testing.T) {
	t.Parallel()
	// These strings are inert declaration references; no credentials are resolved.
	first := &checkout.Entry{
		Repository: "example/content", Path: "content", Ref: "main",
		GitHubToken: "${{ secrets.CONTENT_CHECKOUT }}",
	}
	other := &checkout.Entry{Repository: "example/other", Path: "other"}
	imported := &checkout.Entry{
		Repository: "example/content", Path: "content", Ref: "imported",
		GitHubToken: "${{ secrets.IMPORTED_CHECKOUT }}",
	}
	merged := checkout.Merge([]*checkout.Entry{first, other, imported})
	require.Len(t, merged.Ordered, 2, "matching imports should share the first target")
	assert.Equal(t, "example/content", merged.Ordered[0].Repository, "first occurrence should retain its position")
	assert.Equal(t, "example/other", merged.Ordered[1].Repository, "another target should retain its relative position")
	assert.Equal(t, first.Ref, merged.Ordered[0].Ref, "an import should not replace the first ref")
	assert.Equal(t, first.GitHubToken, merged.Ordered[0].Token, "an import should not replace the first declared credentials")
	// SPEC_AMBIGUITY: The README says imports can extend history but does not
	// specify the fetch-depth combination rule.
}

// TestSpec_PublicAPI_Merged_Default derives from the README requirement that a
// regular root take precedence over a wiki root regardless of order.
func TestSpec_PublicAPI_Merged_Default(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		wikiFirst bool
	}{
		{name: "wiki precedes regular root", wikiFirst: true},
		{name: "regular root precedes wiki"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			regular := &checkout.Entry{Ref: "regular-root", PathExplicit: true}
			wiki := &checkout.Entry{Ref: "wiki-root", Wiki: true, PathExplicit: true}
			entries := []*checkout.Entry{regular, wiki}
			if tt.wikiFirst {
				entries = []*checkout.Entry{wiki, regular}
			}
			selected := checkout.Merge(entries).Default()
			require.NotNil(t, selected, "Merged.Default should identify the default root override")
			assert.False(t, selected.Wiki, "the regular root should take precedence over the wiki root")
			assert.Equal(t, regular.Ref, selected.Ref, "the default override should retain the regular root ref")
		})
	}
}

// TestSpec_PublicAPI_Merged_Workspace derives from both explicit README examples:
// ./src remains current when the default step is skipped, and external . replaces root.
func TestSpec_PublicAPI_Merged_Workspace(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name         string
		raw          map[string]any
		skipDefault  bool
		currentPath  string
		currentRepo  string
		externalRoot string
	}{
		{
			name:        "explicit current path with skipped default",
			raw:         map[string]any{"path": "./src", "current": true},
			skipDefault: true, currentPath: "src",
		},
		{
			name:        "explicit external root",
			raw:         map[string]any{"repository": "example/content", "path": ".", "current": true},
			currentRepo: "example/content", externalRoot: "example/content",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			entry, err := checkout.DecodeEntry(tt.raw)
			require.NoError(t, err, "the documented checkout declaration should decode")
			resolved := checkout.Resolve(
				checkout.Config{Present: true, Entries: []*checkout.Entry{entry}}, nil,
				checkout.Options{ContentsIsNone: tt.skipDefault},
			)
			if tt.skipDefault {
				require.True(t, resolved.SkipDefault, "the fixture should exercise a skipped default step")
			}
			workspace := resolved.Merge().Workspace()
			assert.True(t, workspace.HasCurrent, "the explicit current checkout should remain selected")
			assert.Equal(t, tt.currentPath, workspace.CurrentPath, "Workspace should report the documented current path")
			assert.Equal(t, tt.currentRepo, workspace.CurrentRepository, "Workspace should report the current repository")
			if tt.externalRoot != "" {
				assert.True(t, workspace.HasExternalRoot, "an explicit external checkout at . should replace the root")
				assert.Equal(t, tt.externalRoot, workspace.RootRepository, "Workspace should report the external root repository")
			}
		})
	}
}

// TestSpec_PublicAPI_Merged_LastExternalRoot derives from the README statement
// that Workspace reports the last external root.
func TestSpec_PublicAPI_Merged_LastExternalRoot(t *testing.T) {
	t.Parallel()
	merged := checkout.Merge([]*checkout.Entry{
		{Repository: "example/first", PathExplicit: true},
		{Repository: "example/last", PathExplicit: true},
	})
	workspace := merged.Workspace()
	assert.True(t, workspace.HasExternalRoot, "external root declarations should be reported")
	assert.Equal(t, "example/last", workspace.RootRepository, "the last external root should replace earlier roots")
}
