//go:build !integration

package cli

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/github/gh-aw/pkg/workflow"
	"github.com/stretchr/testify/require"
)

func TestGenerateWorkQueueEventWorkflowSkipsRepoConfigWhenIssueMirroringIsUnused(t *testing.T) {
	t.Parallel()

	repoRoot := t.TempDir()
	workflowDir := filepath.Join(repoRoot, ".github", "workflows")
	require.NoError(t, os.MkdirAll(workflowDir, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(workflowDir, "aw.json"), []byte("{"), 0o600))

	generatedPath := filepath.Join(workflowDir, "agentic-workqueue.yml")
	require.NoError(t, os.WriteFile(generatedPath, []byte("stale"), 0o600))

	err := generateWorkQueueEventWorkflowWrapper(context.Background(), workflow.NewCompiler(), []*workflow.WorkflowData{{
		Tools: workflow.NewTools(map[string]any{"work-queue": true}),
	}}, workflowDir, repoRoot, true, false)

	require.NoError(t, err)
	_, err = os.Stat(generatedPath)
	require.ErrorIs(t, err, os.ErrNotExist)
}

func TestGenerateWorkQueueWorkersNeedNoEventWorkflow(t *testing.T) {
	t.Parallel()

	repoRoot := t.TempDir()
	workflowDir := filepath.Join(repoRoot, ".github", "workflows")
	require.NoError(t, os.MkdirAll(workflowDir, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(workflowDir, "aw.json"), []byte("{"), 0o600))

	err := generateWorkQueueEventWorkflowWrapper(context.Background(), workflow.NewCompiler(), []*workflow.WorkflowData{{
		Name:  "Queue worker",
		Tools: workflow.NewTools(map[string]any{"work-queue": map[string]any{"worker": true}}),
	}}, workflowDir, repoRoot, true, false)

	require.NoError(t, err)
	_, err = os.Stat(filepath.Join(workflowDir, "agentic-workqueue.yml"))
	require.ErrorIs(t, err, os.ErrNotExist)
}

func TestEnsureMaintenanceWorkflowUsesCompilerCachedActionPins(t *testing.T) {
	repoRoot := t.TempDir()
	cmd := exec.Command("git", "init")
	cmd.Dir = repoRoot
	require.NoError(t, cmd.Run())

	workflowDir := filepath.Join(repoRoot, ".github", "workflows")
	require.NoError(t, os.MkdirAll(workflowDir, 0o700))

	const version = "v1.2.3"
	const setupSHA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	const setupCLISHA = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"

	cache := workflow.NewActionCache(repoRoot)
	require.True(t, cache.Set("github/gh-aw/actions/setup", version, setupSHA))
	require.True(t, cache.Set("github/gh-aw-actions/setup-cli", version, setupCLISHA))
	require.NoError(t, cache.Save())

	wfContent := "---\non: workflow_dispatch\nsafe-outputs:\n  create-issue:\n    expires: 2d\n---\n\nCreate an issue.\n"
	require.NoError(t, os.WriteFile(filepath.Join(workflowDir, "sample.md"), []byte(wfContent), 0o600))

	prevVersion := GetVersion()
	prevIsRelease := workflow.IsRelease()
	t.Cleanup(func() {
		SetVersionInfo(prevVersion)
		workflow.SetIsRelease(prevIsRelease)
	})
	SetVersionInfo(version)
	workflow.SetIsRelease(true)
	t.Setenv("GH_AW_ACTION_MODE", "release")
	t.Chdir(repoRoot)

	require.NoError(t, ensureMaintenanceWorkflow(context.Background(), false))

	content, err := os.ReadFile(filepath.Join(workflowDir, "agentics-maintenance.yml"))
	require.NoError(t, err)
	text := string(content)
	require.Contains(t, text, "github/gh-aw/actions/setup@"+setupSHA+" # "+version)
	require.Contains(t, text, "github/gh-aw-actions/setup-cli@"+setupCLISHA+" # "+version)
}
