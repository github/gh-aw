//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/stretchr/testify/require"
)

func TestSharedSetupGo(t *testing.T) {
	content, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "shared", "setup-go.md"))
	require.NoError(t, err)
	frontmatter, err := parser.ExtractFrontmatterFromContent(string(content))
	require.NoError(t, err)
	require.Len(t, frontmatter.Frontmatter, 1)
	steps, ok := frontmatter.Frontmatter["steps"].([]any)
	require.True(t, ok)
	require.Len(t, steps, 1)
	step, ok := steps[0].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "actions/setup-go@b7ad1dad31e06c5925ef5d2fc7ad053ef454303e", step["uses"])
	require.Equal(t, map[string]any{"go-version-file": "go.mod", "cache": true}, step["with"])

	for _, imports := range []string{
		"  - shared/setup-go.md",
		"  - shared/consumer.md\n  - shared/setup-go.md",
	} {
		t.Run(imports, func(t *testing.T) {
			dir := t.TempDir()
			sharedDir := filepath.Join(dir, "shared")
			require.NoError(t, os.MkdirAll(sharedDir, 0755))
			require.NoError(t, os.WriteFile(filepath.Join(sharedDir, "setup-go.md"), content, 0600))
			require.NoError(t, os.WriteFile(filepath.Join(sharedDir, "consumer.md"), []byte(`---
imports:
  - setup-go.md
steps:
  - name: Imported Go build
    run: go version
---
`), 0600))
			workflow := filepath.Join(dir, "test.md")
			require.NoError(t, os.WriteFile(workflow, []byte(`---
on: workflow_dispatch
engine: copilot
permissions:
  contents: read
network:
  allowed: [defaults, go]
imports:
`+imports+`
steps:
  - name: Local Go build
    run: go version
---
Test shared Go setup.
`), 0600))
			require.NoError(t, NewCompiler().CompileWorkflow(workflow))
			compiled, err := os.ReadFile(filepath.Join(dir, "test.lock.yml"))
			require.NoError(t, err)
			output := string(compiled)
			require.Equal(t, 1, strings.Count(output, "uses: actions/setup-go@"))
			setupIndex := strings.Index(output, "name: Setup Go")
			require.NotEqual(t, -1, setupIndex)
			require.Greater(t, strings.Index(output, "name: Local Go build"), setupIndex)
			if strings.Contains(imports, "consumer.md") {
				importedIndex := strings.Index(output, "name: Imported Go build")
				require.Greater(t, importedIndex, setupIndex)
				require.Less(t, importedIndex, strings.Index(output, "name: Local Go build"))
			}
		})
	}
}
