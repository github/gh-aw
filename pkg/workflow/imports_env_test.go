//go:build !integration

package workflow

import (
	"testing"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMergeEnvWithNoImports(t *testing.T) {
	topEnv := map[string]any{
		"KEY1": "value1",
		"KEY2": "value2",
	}

	result, err := mergeEnv(topEnv, nil)
	require.NoError(t, err, "mergeEnv should not error with empty imports")
	assert.Equal(t, topEnv, result, "Should return top-level env unchanged when no imports")
}

func TestMergeEnvWithImportedEnvVars(t *testing.T) {
	topEnv := map[string]any{}

	frontmatters := []parser.ImportedFrontmatter{
		{
			Path: "shared/target.md",
			Frontmatter: map[string]any{
				"env": map[string]any{
					"TARGET_REPOSITORY": "owner/repo",
					"SHARED_VAR":        "shared-value",
				},
			},
		},
	}

	result, err := mergeEnv(topEnv, frontmatters)
	require.NoError(t, err, "mergeEnv should not error with valid imports")
	assert.Equal(t, "owner/repo", result["TARGET_REPOSITORY"], "Should contain imported TARGET_REPOSITORY")
	assert.Equal(t, "shared-value", result["SHARED_VAR"], "Should contain imported SHARED_VAR")
}

func TestMergeEnvTopLevelTakesPrecedence(t *testing.T) {
	topEnv := map[string]any{
		"SHARED_KEY": "main-value",
		"MAIN_ONLY":  "main",
	}

	frontmatters := []parser.ImportedFrontmatter{
		{
			Path: "shared/env.md",
			Frontmatter: map[string]any{
				"env": map[string]any{
					"SHARED_KEY":  "import-value",
					"IMPORT_ONLY": "imported",
				},
			},
		},
	}

	result, err := mergeEnv(topEnv, frontmatters)
	require.NoError(t, err, "mergeEnv should not error")
	assert.Equal(t, "main-value", result["SHARED_KEY"], "Main workflow env var should override imported")
	assert.Equal(t, "main", result["MAIN_ONLY"], "Main-only var should be present")
	assert.Equal(t, "imported", result["IMPORT_ONLY"], "Import-only var should be merged in")
}

func TestMergeEnvWithMultipleImports(t *testing.T) {
	topEnv := map[string]any{}

	// Two imports with distinct keys — import-to-import conflicts are caught earlier at the
	// shared import boundary before mergeEnv is called (see TestEnvFieldConflictBetweenImports in
	// pkg/parser/import_field_extractor_test.go).
	frontmatters := []parser.ImportedFrontmatter{
		{
			Path: "shared/first.md",
			Frontmatter: map[string]any{
				"env": map[string]any{"KEY1": "val1", "KEY2": "val2"},
			},
		},
		{
			Path: "shared/second.md",
			Frontmatter: map[string]any{
				"env": map[string]any{"KEY3": "val3", "KEY4": "val4"},
			},
		},
	}

	result, err := mergeEnv(topEnv, frontmatters)
	require.NoError(t, err, "mergeEnv should not error with multiple imports")
	assert.Equal(t, "val1", result["KEY1"], "KEY1 from first import should be present")
	assert.Equal(t, "val2", result["KEY2"], "KEY2 from first import should be present")
	assert.Equal(t, "val3", result["KEY3"], "KEY3 from second import should be present")
	assert.Equal(t, "val4", result["KEY4"], "KEY4 from second import should be present")
}

func TestMergeEnvWithNilTopLevel(t *testing.T) {
	frontmatters := []parser.ImportedFrontmatter{
		{
			Path: "shared/env.md",
			Frontmatter: map[string]any{
				"env": map[string]any{"IMPORTED_VAR": "imported-value"},
			},
		},
	}

	result, err := mergeEnv(nil, frontmatters)
	require.NoError(t, err, "mergeEnv should not error with nil top-level")
	assert.Equal(t, "imported-value", result["IMPORTED_VAR"], "Imported var should be present")
}

func TestMergeEnvSkipsNonMapImportedEnv(t *testing.T) {
	topEnv := map[string]any{"KEY": "value"}
	frontmatters := []parser.ImportedFrontmatter{
		{Path: "shared/non-map.md", Frontmatter: map[string]any{"env": "${{ inputs.env }}"}},
		{Path: "shared/nil.md", Frontmatter: map[string]any{"env": nil}},
		{Path: "shared/empty.md", Frontmatter: map[string]any{"env": map[string]any{}}},
	}

	result, err := mergeEnv(topEnv, frontmatters)
	require.NoError(t, err, "mergeEnv should skip non-map or empty imported env sections")
	assert.Equal(t, topEnv, result)
	assert.Nil(t, collectImportedEnvSources(frontmatters))
}

func TestCollectImportedEnvSources(t *testing.T) {
	frontmatters := []parser.ImportedFrontmatter{
		{Path: "shared/no-env.md", Frontmatter: map[string]any{}},
		{Path: "shared/first.md", Frontmatter: map[string]any{"env": map[string]any{"A": "1"}}},
		{Path: "shared/second.md", Frontmatter: map[string]any{"env": map[string]any{"B": "2"}}},
	}

	assert.Equal(t, map[string]string{
		"A": "shared/first.md",
		"B": "shared/second.md",
	}, collectImportedEnvSources(frontmatters))
}

func TestMergeEnvNormalizesImportedWorkflowEnvReferences(t *testing.T) {
	frontmatters := []parser.ImportedFrontmatter{
		{
			Path: "shared/control.md",
			Frontmatter: map[string]any{
				"env": map[string]any{
					"CENTRAL_AGENTIC_OPS_MODE": "${{ vars.CENTRAL_AGENTIC_OPS_MODE || '' }}",
					"GH_AW_SAFE_OUTPUT_MODE":   "${{ github.event.inputs.safe_output_mode || vars.CENTRAL_AGENTIC_OPS_MODE || 'preview' }}",
					"REVIEW_OUTPUT_REPO":       "${{ github.event.inputs.safe_output_repo || vars.CENTRAL_AGENTIC_OPS_REVIEW_REPO || '' }}",
					"SAFE_OUTPUT_REPO":         "${{ (github.event.inputs.safe_output_mode || vars.CENTRAL_AGENTIC_OPS_MODE || 'preview') == 'review' && env.REVIEW_OUTPUT_REPO || '' }}",
				},
			},
		},
	}

	result, err := mergeEnv(nil, frontmatters)
	require.NoError(t, err, "mergeEnv should inline references to other merged workflow env vars")
	assert.Equal(
		t,
		"${{ (github.event.inputs.safe_output_mode || vars.CENTRAL_AGENTIC_OPS_MODE || 'preview') == 'review' && (github.event.inputs.safe_output_repo || vars.CENTRAL_AGENTIC_OPS_REVIEW_REPO || '') || '' }}",
		result["SAFE_OUTPUT_REPO"],
	)
	assert.NotContains(t, result["SAFE_OUTPUT_REPO"], "env.REVIEW_OUTPUT_REPO")
}
