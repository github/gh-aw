//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCompileExcludedEnvMergedFromImportAndMain(t *testing.T) {
	dir := t.TempDir()
	sharedDir := filepath.Join(dir, "shared")
	require.NoError(t, os.MkdirAll(sharedDir, 0o755))

	sharedContent := `---
excluded-env:
  - WORKFLOW_PRIVATE_HEADER
---
Shared instructions.
`
	require.NoError(t, os.WriteFile(filepath.Join(sharedDir, "exclusions.md"), []byte(sharedContent), 0o600))

	mainPath := filepath.Join(dir, "main.md")
	mainContent := `---
on: workflow_dispatch
engine: copilot
imports:
  - shared/exclusions.md
excluded-env:
  - OTEL_EXPORTER_OTLP_HEADERS
---
Say hello.
`
	require.NoError(t, os.WriteFile(mainPath, []byte(mainContent), 0o600))

	c := NewCompiler()
	require.NoError(t, c.CompileWorkflow(mainPath))

	lockBytes, err := os.ReadFile(filepath.Join(dir, "main.lock.yml"))
	require.NoError(t, err)
	lock := string(lockBytes)
	assert.Contains(t, lock, "--exclude-env OTEL_EXPORTER_OTLP_HEADERS")
	assert.Contains(t, lock, "--exclude-env WORKFLOW_PRIVATE_HEADER")
}

func TestCompileExcludedEnvRejectsMalformedMarkdownImport(t *testing.T) {
	dir := t.TempDir()
	mainPath := filepath.Join(dir, "main.md")
	require.NoError(t, os.WriteFile(mainPath, []byte(`---
on: workflow_dispatch
engine: copilot
imports: [shared.md]
---
Say hello.
`), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "shared.md"), []byte(`---
excluded-env: HOST_ONLY
---
Shared instructions.
`), 0o600))

	err := NewCompiler().CompileWorkflow(mainPath)
	require.ErrorContains(t, err, `import "shared.md"`)
	require.ErrorContains(t, err, "excluded-env must be a list of strings")
}
