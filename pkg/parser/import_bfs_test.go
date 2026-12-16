//go:build !integration

package parser

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/testutil"
)

func TestHandleAgentImportItemSubstitutesModelFromVirtualFile(t *testing.T) {
	const importedAgentPath = "/virtual/repository/.github/agents/imported.md"
	content := `---
import-schema:
  model:
    type: string
    default: claude-haiku-4.5
model: ${{ github.aw.import-inputs.model }}
---
Agent instructions.
`
	originalReadFile := readFileFunc
	readFileFunc = func(path string) ([]byte, error) {
		if path != importedAgentPath {
			return nil, fmt.Errorf("unexpected path %q", path)
		}
		return []byte(content), nil
	}
	t.Cleanup(func() {
		readFileFunc = originalReadFile
	})

	for _, test := range []struct {
		name      string
		inputs    map[string]any
		wantModel string
	}{
		{name: "input substitution", inputs: map[string]any{"model": "claude-sonnet-4.6"}, wantModel: "claude-sonnet-4.6"},
		{name: "schema default", wantModel: "claude-haiku-4.5"},
	} {
		t.Run(test.name, func(t *testing.T) {
			state := newImportBFSState()
			handled, err := handleAgentImportItem(importQueueItem{
				fullPath:   importedAgentPath,
				importPath: ".github/agents/imported.md",
				inputs:     test.inputs,
			}, state, nil)
			require.NoError(t, err)
			require.True(t, handled)
			require.Equal(t, []SubAgentModel{{Name: "imported.md", Model: test.wantModel}}, state.acc.subAgentModels)
		})
	}
}

func TestAgentImportNestedIncludeDiagnostics(t *testing.T) {
	root := t.TempDir()
	agentsDir := filepath.Join(root, ".github", "agents")
	workflowsDir := filepath.Join(root, ".github", "workflows")
	require.NoError(t, os.MkdirAll(agentsDir, 0755))
	require.NoError(t, os.MkdirAll(workflowsDir, 0755))
	require.NoError(t, os.WriteFile(filepath.Join(agentsDir, "review.agent.md"), []byte(`---
description: Review changes
import-schema:
  topic:
    type: string
---
@include? missing.md
Review changes.
`), 0644))

	frontmatter := map[string]any{"imports": []any{map[string]any{
		"path": "../agents/review.agent.md",
		"with": map[string]any{"topic": "docs"},
	}}}
	cache := NewImportCache(root)
	var diagnostics []string
	cache.SetDiagnosticSink(func(line string) {
		diagnostics = append(diagnostics, line)
	})
	stderr := testutil.CaptureStderr(t, func() {
		result, err := ProcessImportsFromFrontmatterWithSource(frontmatter, workflowsDir, cache, "", "")
		require.NoError(t, err)
		require.Contains(t, result.MergedMarkdown, "Review changes.")
	})
	require.Empty(t, stderr)
	require.Len(t, diagnostics, 2)
	require.Contains(t, diagnostics[0], "Deprecated syntax")
	require.Contains(t, diagnostics[1], "Optional include file not found: missing.md")
}

func TestCollectInlineSubAgentModelsHonorsImportedSection(t *testing.T) {
	content := `---
on: issues
---
# Chosen
## agent: ` + "`selected`" + `
---
model: claude-haiku-4.5
---
Selected instructions.

# Other
## agent: ` + "`excluded`" + `
---
model: claude-opus-4.6
---
Excluded instructions.
`
	parsed, err := ExtractFrontmatterFromContent(content)
	require.NoError(t, err)

	acc := newImportAccumulator()
	err = acc.collectInlineSubAgentWarnings(
		"shared.md#Chosen", "Chosen", content, parsed, nil,
	)
	require.NoError(t, err)
	require.Equal(t, []SubAgentModel{{Name: "selected", Model: "claude-haiku-4.5"}}, acc.subAgentModels)
}

func TestParseImportSpecsFromArray_RejectsIfField(t *testing.T) {
	_, err := parseImportSpecsFromArray([]any{
		map[string]any{
			"uses": "shared/workflow.md",
			"if":   "experiments.variant == 'a'",
		},
	})
	require.Error(t, err)
	require.ErrorContains(t, err, "import 'if' is no longer supported")
}

func TestParseImportSpecsFromObject(t *testing.T) {
	tests := []struct {
		name          string
		importsObject map[string]any
		wantSpecs     []ImportSpec
		wantErr       string
	}{
		{
			name:          "no aw key returns nil, nil",
			importsObject: map[string]any{},
			wantSpecs:     nil,
		},
		{
			name:          "aw key present but nil value falls to default case",
			importsObject: map[string]any{"aw": nil},
			wantErr:       "imports.aw must be an array of strings or objects",
		},
		{
			name: "aw as []any of strings",
			importsObject: map[string]any{
				"aw": []any{"shared/a.md", "shared/b.md"},
			},
			wantSpecs: []ImportSpec{{Path: "shared/a.md"}, {Path: "shared/b.md"}},
		},
		{
			name: "aw as []any of objects",
			importsObject: map[string]any{
				"aw": []any{
					map[string]any{"path": "shared/c.md"},
				},
			},
			wantSpecs: []ImportSpec{{Path: "shared/c.md"}},
		},
		{
			name: "aw as []any propagates array parse error",
			importsObject: map[string]any{
				"aw": []any{
					map[string]any{"nope": "shared/d.md"},
				},
			},
			wantErr: "imports.aw: import object must have a 'path' or 'uses' field",
		},
		{
			name: "aw as []string",
			importsObject: map[string]any{
				"aw": []string{"shared/e.md", "shared/f.md"},
			},
			wantSpecs: []ImportSpec{{Path: "shared/e.md"}, {Path: "shared/f.md"}},
		},
		{
			name: "aw as []string empty slice returns empty (non-nil) specs",
			importsObject: map[string]any{
				"aw": []string{},
			},
			wantSpecs: []ImportSpec{},
		},
		{
			name: "aw as unsupported type (string) returns error",
			importsObject: map[string]any{
				"aw": "shared/g.md",
			},
			wantErr: "imports.aw must be an array of strings or objects",
		},
		{
			name: "aw as unsupported type (map) returns error",
			importsObject: map[string]any{
				"aw": map[string]any{"path": "shared/h.md"},
			},
			wantErr: "imports.aw must be an array of strings or objects",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			specs, err := parseImportSpecsFromObject(tt.importsObject)
			if tt.wantErr != "" {
				require.Error(t, err)
				require.ErrorContains(t, err, tt.wantErr)
				require.Nil(t, specs)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.wantSpecs, specs)
		})
	}
}

func TestImportsResultFrontmattersBFSOrderAndSubstitution(t *testing.T) {
	tmpDir := t.TempDir()
	sharedDir := filepath.Join(tmpDir, "shared")
	require.NoError(t, os.MkdirAll(sharedDir, 0o755))

	require.NoError(t, os.WriteFile(filepath.Join(sharedDir, "parent.md"), []byte(`---
imports:
  - uses: ./nested.md
    with:
      prefix: "[nested]"
on:
  skip-roles: [admin]
---
Parent instructions.
`), 0o600))

	require.NoError(t, os.WriteFile(filepath.Join(sharedDir, "sibling.md"), []byte(`---
on:
  skip-if-match: "is:issue is:open label:sibling"
---
Sibling instructions.
`), 0o600))

	require.NoError(t, os.WriteFile(filepath.Join(sharedDir, "nested.md"), []byte(`---
import-schema:
  kind:
    type: string
    default: issue
  prefix:
    type: string
on:
  skip-if-match: 'is:${{ github.aw.import-inputs.kind }} is:open in:title "${{ github.aw.import-inputs.prefix }}"'
---
Nested instructions.
`), 0o600))

	frontmatter := map[string]any{
		"imports": []any{"shared/parent.md", "shared/sibling.md"},
	}
	result, err := ProcessImportsFromFrontmatterWithSource(frontmatter, tmpDir, nil, filepath.Join(tmpDir, "main.md"), "")
	require.NoError(t, err)

	// Breadth-first extraction order visits direct imports (parent, sibling)
	// before nested imports (nested), distinct from topological dependency order.
	require.Len(t, result.Frontmatters, 3)
	gotPaths := []string{
		result.Frontmatters[0].Path,
		result.Frontmatters[1].Path,
		result.Frontmatters[2].Path,
	}
	assert.Equal(t, []string{"shared/parent.md", "shared/sibling.md", "shared/nested.md"}, gotPaths)
	assert.Equal(t, []string{"shared/nested.md", "shared/parent.md", "shared/sibling.md"}, result.ImportedFiles)

	parentOn, ok := result.Frontmatters[0].Frontmatter["on"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, []any{"admin"}, parentOn["skip-roles"])

	siblingOn, ok := result.Frontmatters[1].Frontmatter["on"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "is:issue is:open label:sibling", siblingOn["skip-if-match"])

	nestedOn, ok := result.Frontmatters[2].Frontmatter["on"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, `is:issue is:open in:title "[nested]"`, nestedOn["skip-if-match"])
	assert.True(t, result.Frontmatters[2].RelaxedRuntimeValidation)
	assert.False(t, result.Frontmatters[2].RelaxedValidation, "runtime mode must not change MCP merge behavior")
}

func TestImportsResultPromptProjections(t *testing.T) {
	dir := t.TempDir()
	const agentPath = ".github/agents/imported.md"
	const input = "${{ github.aw.import-inputs.greeting }}"
	const schema = "---\nimport-schema:\n  greeting:\n    type: string\n    default: hello\n"
	require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(dir, agentPath)), 0o755))
	for path, content := range map[string]string{
		"runtime.md": "Runtime instructions.",
		"inline.md":  schema + "---\nSay " + input + ".\n",
		"empty.md":   schema + "name: " + input + "\n---\n",
		agentPath:    schema + "description: " + input + "\n---\nAgent instructions.\n",
		"tail.md":    "Repeat " + input + ".\n\n",
		"last.md":    "Last runtime instructions.",
	} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, path), []byte(content), 0o600))
	}

	withInput := func(path string) map[string]any {
		return map[string]any{"uses": path, "with": map[string]any{"greeting": "goodbye"}}
	}
	resolve := func(t *testing.T, imports ...any) *ImportsResult {
		t.Helper()
		result, err := ProcessImportsFromFrontmatterWithSource(
			map[string]any{"imports": imports}, dir, nil, filepath.Join(dir, "main.md"), "",
		)
		require.NoError(t, err)
		return result
	}

	for _, tt := range []struct {
		name        string
		agentImport any
		agentEntry  PromptImportEntry
		wantPaths   []string
		wantMerged  string
	}{
		{
			name:        "runtime agent",
			agentImport: agentPath,
			agentEntry:  PromptImportEntry{ImportPath: agentPath},
			wantPaths:   []string{"runtime.md", agentPath, "last.md"},
			wantMerged:  "Say hello.\n\nRepeat goodbye.\n\n",
		},
		{
			name:        "inline agent with inputs",
			agentImport: withInput(agentPath),
			agentEntry:  PromptImportEntry{Markdown: "Agent instructions.\n"},
			wantPaths:   []string{"runtime.md", "last.md"},
			wantMerged:  "Say hello.\n\nAgent instructions.\n\nRepeat goodbye.\n\n",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			result := resolve(t, "runtime.md", "inline.md", "empty.md", tt.agentImport, withInput("tail.md"), "last.md")
			assert.Equal(t, []PromptImportEntry{
				{ImportPath: "runtime.md"},
				{Markdown: "Say hello."},
				{},
				tt.agentEntry,
				{Markdown: "Repeat goodbye.\n\n"},
				{ImportPath: "last.md"},
			}, result.PromptImports)
			assert.Equal(t, tt.wantPaths, result.ImportPaths)
			assert.Equal(t, tt.wantMerged, result.MergedMarkdown)
		})
	}

	t.Run("empty inline import only", func(t *testing.T) {
		result := resolve(t, "empty.md")
		assert.Equal(t, []PromptImportEntry{{}}, result.PromptImports)
		assert.Nil(t, result.ImportPaths)
		assert.Empty(t, result.MergedMarkdown)
	})
}
