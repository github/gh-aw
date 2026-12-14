//go:build !integration

package workflow

import (
	"errors"
	"testing"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/feature/excludedenv"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResolveImportedSectionHelpers(t *testing.T) {
	t.Run("resolveImportedSectionValue merges main and ordered imports without mutating frontmatter", func(t *testing.T) {
		mainFM := map[string]any{
			"excluded-env": []any{"OTEL_EXPORTER_OTLP_HEADERS", "SHARED_TOKEN"},
		}
		imports := &parser.ImportsResult{
			Frontmatters: []parser.ImportedFrontmatter{
				{
					Path: "shared/a.md",
					Frontmatter: map[string]any{
						"excluded-env": []any{"WORKFLOW_PRIVATE_HEADER", "SHARED_TOKEN"},
					},
				},
				{
					Path:        "shared/empty.md",
					Frontmatter: map[string]any{"engine": "copilot"},
				},
			},
		}

		got, err := resolveImportedSectionValue(mainFM, imports, "excluded-env", excludedenv.Decode, excludedenv.Resolve)
		require.NoError(t, err)
		assert.Equal(t, []string{
			"OTEL_EXPORTER_OTLP_HEADERS",
			"SHARED_TOKEN",
			"WORKFLOW_PRIVATE_HEADER",
		}, got.Names)
		assert.Equal(t, []any{"OTEL_EXPORTER_OTLP_HEADERS", "SHARED_TOKEN"}, mainFM["excluded-env"])
	})

	t.Run("handles nil frontmatter and nil imports", func(t *testing.T) {
		got, err := resolveImportedSectionValue(nil, nil, "excluded-env", excludedenv.Decode, excludedenv.Resolve)
		require.NoError(t, err)
		assert.Nil(t, got.Names)
	})

	t.Run("returns decode error on malformed main section", func(t *testing.T) {
		_, err := resolveImportedSectionValue(
			map[string]any{"excluded-env": "NOT_A_LIST"},
			nil,
			"excluded-env",
			excludedenv.Decode,
			excludedenv.Resolve,
		)
		require.ErrorContains(t, err, "excluded-env must be a list of strings")
	})

	t.Run("wraps import path on malformed imported section", func(t *testing.T) {
		imports := &parser.ImportsResult{
			Frontmatters: []parser.ImportedFrontmatter{
				{
					Path: "shared/bad.md",
					Frontmatter: map[string]any{
						"excluded-env": []any{123},
					},
				},
			},
		}
		_, err := resolveImportedSectionValue(
			map[string]any{},
			imports,
			"excluded-env",
			excludedenv.Decode,
			excludedenv.Resolve,
		)
		require.ErrorContains(t, err, `import "shared/bad.md"`)
		require.ErrorContains(t, err, "excluded-env list items must be strings")
	})

	t.Run("resolveImportedSection propagates resolver errors", func(t *testing.T) {
		wantErr := errors.New("conflict in resolved feature")
		_, err := resolveImportedSection(
			map[string]any{"excluded-env": []any{"A"}},
			nil,
			"excluded-env",
			excludedenv.Decode,
			func(excludedenv.Config, []excludedenv.Config) (excludedenv.Config, error) {
				return excludedenv.Config{}, wantErr
			},
		)
		require.ErrorIs(t, err, wantErr)
	})
}

func TestDecodeImportedOnMappings(t *testing.T) {
	t.Run("handles nil and empty imports", func(t *testing.T) {
		for _, imports := range []*parser.ImportsResult{nil, {}} {
			called := false
			got, err := decodeImportedOnMappings(imports, func(map[string]any) (string, error) {
				called = true
				return "", nil
			})
			require.NoError(t, err)
			assert.Nil(t, got)
			assert.False(t, called)
		}
	})

	t.Run("skips non-mapping on values and decodes mapping entries in order", func(t *testing.T) {
		var nilOnMap map[string]any
		imports := &parser.ImportsResult{
			Frontmatters: []parser.ImportedFrontmatter{
				{Path: "docs/guide.md", Frontmatter: map[string]any{"on": true}},
				{Path: "shared/scalar.md", Frontmatter: map[string]any{"on": "push"}},
				{Path: "shared/list.md", Frontmatter: map[string]any{"on": []any{"push", "issues"}}},
				{Path: "shared/null.md", Frontmatter: map[string]any{"on": nil}},
				{Path: "shared/typed-nil.md", Frontmatter: map[string]any{"on": nilOnMap}},
				{Path: "shared/absent.md", Frontmatter: map[string]any{"engine": "copilot"}},
				{Path: "shared/nil-fm.md", Frontmatter: nil},
				{Path: "shared/first.md", Frontmatter: map[string]any{"on": map[string]any{"tag": "first"}}},
				{Path: "shared/second.md", Frontmatter: map[string]any{"on": map[string]any{"tag": "second"}}},
			},
		}

		got, err := decodeImportedOnMappings(imports, func(onMap map[string]any) (string, error) {
			tag, _ := onMap["tag"].(string)
			return tag, nil
		})
		require.NoError(t, err)
		assert.Equal(t, []string{"first", "second"}, got)
	})

	t.Run("wraps decode error with import path", func(t *testing.T) {
		wantErr := errors.New("bad on field")
		imports := &parser.ImportsResult{
			Frontmatters: []parser.ImportedFrontmatter{
				{Path: "docs/non-workflow.md", Frontmatter: map[string]any{"on": true}},
				{Path: "shared/broken.md", Frontmatter: map[string]any{"on": map[string]any{"bots": 123}}},
			},
		}

		_, err := decodeImportedOnMappings(imports, func(map[string]any) (string, error) {
			return "", wantErr
		})
		require.ErrorIs(t, err, wantErr)
		require.ErrorContains(t, err, `import "shared/broken.md"`)
	})
}
