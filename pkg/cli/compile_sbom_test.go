//go:build !integration

package cli

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/github/gh-aw/pkg/bom"
	"github.com/github/gh-aw/pkg/workflow"
	"github.com/stretchr/testify/require"
)

func TestCompileSBOMCompanion(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, initTestGitRepo(root))
	t.Chdir(root)
	dir := filepath.Join(root, ".github", "workflows")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	source := filepath.Join(dir, "test.md")
	require.NoError(t, os.WriteFile(source, []byte("---\non: workflow_dispatch\nengine: copilot\nstrict: false\n---\nTest.\n"), 0o644))
	config := CompileConfig{MarkdownFiles: []string{source}}
	_, err := CompileWorkflows(context.Background(), config)
	require.NoError(t, err)
	lockFile := filepath.Join(dir, "test.lock.yml")
	lock, err := os.ReadFile(lockFile)
	require.NoError(t, err)
	companion := compileSBOMPath(lockFile)
	_, err = os.Stat(companion)
	require.True(t, os.IsNotExist(err), "default compile must not emit SBOM")

	config.SBOM = true
	_, err = CompileWorkflows(context.Background(), config)
	require.NoError(t, err)
	lockWithSBOM, err := os.ReadFile(lockFile)
	require.NoError(t, err)
	require.Contains(t, string(lockWithSBOM), string(lock), "--sbom may prepend metadata but preserves generated YAML")
	exported, err := os.ReadFile(companion)
	require.NoError(t, err)
	expected, err := workflow.ExportSBOM(lockWithSBOM, filepath.Base(lockFile))
	require.NoError(t, err)
	require.Equal(t, expected, exported, "historical exact-lock regeneration must match")
	require.NoError(t, bom.Validate(exported))

	config.NoEmit = true
	require.NoError(t, os.Remove(companion))
	_, err = CompileWorkflows(context.Background(), config)
	require.NoError(t, err)
	_, err = os.Stat(companion)
	require.True(t, os.IsNotExist(err), "--no-emit --sbom must not create companion")
	require.NoError(t, os.WriteFile(companion, exported, 0o644))
	_, err = CompileWorkflows(context.Background(), config)
	require.NoError(t, err)
	unchanged, err := os.ReadFile(companion)
	require.NoError(t, err)
	require.Equal(t, exported, unchanged)

	require.NoError(t, os.WriteFile(lockFile, append(lockWithSBOM, '\n'), 0o644))
	config.SBOM = false
	config.Validate = true
	_, err = CompileWorkflows(context.Background(), config)
	require.Error(t, err, "validation must reject stale companion without --sbom")
	require.ErrorContains(t, validateCompileSBOM(lockFile), "stale workflow SBOM")

	config.NoEmit = false
	config.SBOM = true
	_, err = CompileWorkflows(context.Background(), config)
	require.NoError(t, err, "--sbom repairs stale companions")
	require.NoError(t, validateCompileSBOM(lockFile))

	config.NoEmit = true
	config.SBOM = false
	require.NoError(t, os.WriteFile(source, []byte("---\non: workflow_dispatch\nengine: copilot\nstrict: false\n---\nChanged body.\n"), 0o644))
	_, err = CompileWorkflows(context.Background(), config)
	require.Error(t, err, "no-emit validation must compare current source with companion body binding")
}

func TestCompileSBOMFinalLockBinding(t *testing.T) {
	root := t.TempDir()
	lockFile := filepath.Join(root, "workflow.lock.yml")
	original := []byte("name: workflow\njobs: {}\n")
	require.NoError(t, os.WriteFile(lockFile, original, 0o644))
	results := []ValidationResult{{Valid: true, CompiledFile: lockFile}}
	config := CompileConfig{SBOM: true}
	require.NoError(t, finishCompileSBOM(config, results))
	first, err := os.ReadFile(compileSBOMPath(lockFile))
	require.NoError(t, err)
	final := append(original, []byte("# actions-lock postprocessing\n")...)
	require.NoError(t, os.WriteFile(lockFile, final, 0o644))
	require.NoError(t, finishCompileSBOM(config, results))
	second, err := os.ReadFile(compileSBOMPath(lockFile))
	require.NoError(t, err)
	require.NotEqual(t, first, second)
	require.NoError(t, bom.CheckBinding(second, final, workflow.SBOMWorkflowHash(final)))

	require.Equal(t, filepath.Join(root, "workflow.lock.cdx.json"), compileSBOMPath(lockFile))
	require.NoError(t, os.Remove(compileSBOMPath(lockFile)))
	require.NoError(t, finishCompileSBOM(CompileConfig{SBOM: true, ReadOnly: true}, results))
	_, err = os.Stat(compileSBOMPath(lockFile))
	require.True(t, os.IsNotExist(err))

	if runtime.GOOS != "windows" {
		target := filepath.Join(root, "unrelated.json")
		require.NoError(t, os.WriteFile(target, []byte("preserve"), 0o644))
		require.NoError(t, os.Symlink(target, compileSBOMPath(lockFile)))
		require.NoError(t, finishCompileSBOM(CompileConfig{SBOM: true}, results))
		preserved, err := os.ReadFile(target)
		require.NoError(t, err)
		require.Equal(t, "preserve", string(preserved))
		info, err := os.Lstat(compileSBOMPath(lockFile))
		require.NoError(t, err)
		require.Zero(t, info.Mode()&os.ModeSymlink)
	}
}
