//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func compileEngineWorkflow(t *testing.T, engineLine string) error {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "wf.md")
	content := "---\non: workflow_dispatch\n" + engineLine + "\n---\n\n# Test\n\nDo something.\n"
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return NewCompiler().CompileWorkflow(path)
}

func TestEngineAllowlistPolicyCompile(t *testing.T) {
	t.Run("unset policy is unrestricted", func(t *testing.T) {
		t.Setenv("GHAW_POLICY_ENGINES_ALLOWED", "")
		require.NoError(t, compileEngineWorkflow(t, "engine: claude"))
	})

	t.Run("allowed engine compiles", func(t *testing.T) {
		t.Setenv("GHAW_POLICY_ENGINES_ALLOWED", "Copilot, claude")
		require.NoError(t, compileEngineWorkflow(t, "engine: claude"))
	})

	t.Run("engine outside allowlist fails compilation", func(t *testing.T) {
		t.Setenv("GHAW_POLICY_ENGINES_ALLOWED", "copilot")
		err := compileEngineWorkflow(t, "engine: claude")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "GHAW_POLICY_ENGINES_ALLOWED")
		assert.Contains(t, err.Error(), `"claude"`)
	})

	t.Run("object form engine outside allowlist fails compilation", func(t *testing.T) {
		t.Setenv("GHAW_POLICY_ENGINES_ALLOWED", "copilot")
		err := compileEngineWorkflow(t, "engine:\n  id: codex")
		require.Error(t, err)
		assert.Contains(t, err.Error(), `"codex"`)
	})

	t.Run("default engine is checked", func(t *testing.T) {
		t.Setenv("GHAW_POLICY_ENGINES_ALLOWED", "claude")
		err := compileEngineWorkflow(t, "")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "GHAW_POLICY_ENGINES_ALLOWED")
	})

	t.Run("malformed allowlist fails closed", func(t *testing.T) {
		t.Setenv("GHAW_POLICY_ENGINES_ALLOWED", "copilot claude")
		err := compileEngineWorkflow(t, "engine: copilot")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "invalid engine ID")
	})
}
