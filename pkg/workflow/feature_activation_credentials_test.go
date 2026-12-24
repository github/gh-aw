//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResolveActivationCredentialsImportPrecedence(t *testing.T) {
	t.Parallel()

	t.Run("first import wins when main omits credentials", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "import-a.md"), []byte("---\non:\n  github-token: ${{ secrets.TOKEN_A }}\n  github-app:\n    client-id: ${{ vars.APP_A }}\n    private-key: ${{ secrets.KEY_A }}\n---\nImport A\n"), 0600))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "import-b.md"), []byte("---\non:\n  github-token: ${{ secrets.TOKEN_B }}\n  github-app:\n    client-id: ${{ vars.APP_B }}\n    private-key: ${{ secrets.KEY_B }}\n---\nImport B\n"), 0600))
		mainPath := filepath.Join(dir, "main.md")
		require.NoError(t, os.WriteFile(mainPath, []byte("---\non:\n  issues:\n    types: [opened]\n  reaction: eyes\nimports:\n  - ./import-a.md\n  - ./import-b.md\nengine: copilot\n---\nMain\n"), 0600))

		data, err := NewCompiler().ParseWorkflowFile(mainPath)
		require.NoError(t, err)
		assert.Equal(t, "${{ secrets.TOKEN_A }}", data.Triggers.ActivationCredentials.GitHubToken)
		require.NotNil(t, data.Triggers.ActivationCredentials.GitHubApp)
		assert.Equal(t, "${{ vars.APP_A }}", data.Triggers.ActivationCredentials.GitHubApp.AppID)
		assert.Equal(t, "${{ secrets.KEY_A }}", data.Triggers.ActivationCredentials.GitHubApp.PrivateKey)
	})

	t.Run("main workflow token overrides imports", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "import-a.md"), []byte("---\non:\n  github-token: ${{ secrets.TOKEN_A }}\n---\nImport A\n"), 0600))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "import-b.md"), []byte("---\non:\n  github-token: ${{ secrets.TOKEN_B }}\n---\nImport B\n"), 0600))
		mainPath := filepath.Join(dir, "main.md")
		require.NoError(t, os.WriteFile(mainPath, []byte("---\non:\n  issues:\n    types: [opened]\n  github-token: ${{ secrets.TOKEN_MAIN }}\n  reaction: eyes\nimports:\n  - ./import-a.md\n  - ./import-b.md\nengine: copilot\n---\nMain\n"), 0600))

		data, err := NewCompiler().ParseWorkflowFile(mainPath)
		require.NoError(t, err)
		assert.Equal(t, "${{ secrets.TOKEN_MAIN }}", data.Triggers.ActivationCredentials.GitHubToken)
		assert.Nil(t, data.Triggers.ActivationCredentials.GitHubApp)
	})

	t.Run("non-mapping on metadata in imports is ignored", func(t *testing.T) {
		t.Parallel()

		data := &WorkflowData{}
		importsResult := &parser.ImportsResult{
			Frontmatters: []parser.ImportedFrontmatter{
				{Path: "doc.md", Frontmatter: map[string]any{"on": true}},
				{Path: "creds.md", Frontmatter: map[string]any{"on": map[string]any{"github-token": "${{ secrets.TOKEN_A }}"}}},
			},
		}
		var err error
		data.Triggers.ActivationCredentials, err = resolveActivationCredentials(map[string]any{"on": "issues"}, importsResult)
		require.NoError(t, err)
		assert.Equal(t, "${{ secrets.TOKEN_A }}", data.Triggers.ActivationCredentials.GitHubToken)
	})
}
