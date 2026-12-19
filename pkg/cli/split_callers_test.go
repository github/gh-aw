//go:build !integration

package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow"
	"github.com/stretchr/testify/require"
)

const splitCallerDependency = "example/central/.github/workflows/check.lock.yml@v1"

func writeSplitCallerFixture(t *testing.T, dir string) string {
	t.Helper()
	require.NoError(t, os.MkdirAll(dir, 0o755))
	metadata := workflow.LockMetadata{
		SchemaVersion: workflow.LockSchemaV4,
		SplitMetadata: &workflow.SplitMetadata{
			CompilationMode: "split", SplitRole: "caller", SplitFormatVersion: 1,
			SplitSignature: "sha256:" + strings.Repeat("a", 64),
			Source:         splitCallerDependency,
			SplitCallee: &workflow.SplitLocation{
				Repository: "example/central", Path: ".github/workflows/check.lock.yml", Ref: "v1",
			},
			SplitEvents: []string{"push"},
		},
	}
	header, err := json.Marshal(metadata)
	require.NoError(t, err)
	path := filepath.Join(dir, "deployed.lock.yml")
	content := "# gh-aw-metadata: " + string(header) + "\non: push\njobs:\n  check:\n    uses: " + splitCallerDependency + "\n"
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	return path
}

func TestSplitCallerLifecycle(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, initTestGitRepo(root))
	t.Chdir(root)
	dir := filepath.Join(".github", "workflows")
	t.Setenv("GH_AW_WORKFLOWS_DIR", dir)
	path := writeSplitCallerFixture(t, dir)
	before, err := os.ReadFile(path)
	require.NoError(t, err)
	orphan := filepath.Join(dir, "obsolete.lock.yml")
	require.NoError(t, os.WriteFile(orphan, []byte("name: obsolete\n"), 0o644))

	for _, args := range [][]string{nil, {"deployed"}, {path}, {dir}} {
		workflows, err := CompileWorkflows(t.Context(), CompileConfig{MarkdownFiles: args, Purge: args == nil})
		require.NoError(t, err)
		require.Empty(t, workflows)
	}
	require.NoFileExists(t, orphan)
	handleFileDeleted(filepath.Join(dir, "deployed.md"), false)
	require.NoError(t, RunUpdateWorkflows(t.Context(), UpdateWorkflowsOptions{WorkflowNames: []string{"deployed"}}))
	withMockAWMarkdownFileList(t, []string{"create-agentic-workflow.md"}, nil)
	require.NoError(t, runUpgradeCommand(upgradeOptions{ctx: t.Context(), skipExtensionUpgrade: true, noActions: true}))
	require.FileExists(t, filepath.Join(".github", "skills", "agentic-workflows", "SKILL.md"))
	after, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, before, after)
	require.NoFileExists(t, filepath.Join(dir, "deployed.md"))
}

func TestSplitCallerRepositoryPinMaintenance(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, initTestGitRepo(root))
	t.Chdir(root)
	dir := filepath.Join(".github", "workflows")
	t.Setenv("GH_AW_WORKFLOWS_DIR", dir)
	writeSplitCallerFixture(t, dir)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "image.lock.yml"), []byte("run: bash download_docker_images.sh ghcr.io/example/agent:v1\n"), 0o644))
	lock := filepath.Join(".github", "aw", "actions-lock.json")
	require.NoError(t, os.MkdirAll(filepath.Dir(lock), 0o755))
	require.NoError(t, os.WriteFile(lock, []byte("invalid json"), 0o644))

	err := RunUpdateWorkflows(t.Context(), UpdateWorkflowsOptions{})
	require.ErrorContains(t, err, "failed to update actions-lock.json")
	require.ErrorContains(t, err, "failed to update container pins")
	err = runUpgradeCommand(upgradeOptions{ctx: t.Context(), skipExtensionUpgrade: true, noSkill: true})
	require.ErrorContains(t, err, "failed to update actions")
	require.ErrorContains(t, err, "failed to update container pins")
}

func TestSplitCallerStatus(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GH_AW_WORKFLOWS_DIR", dir)
	t.Setenv("PATH", dir)
	writeSplitCallerFixture(t, dir)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "ordinary.lock.yml"), []byte("name: ordinary\n"), 0o644))

	statuses, err := GetWorkflowStatuses(t.Context(), "", "", "", "")
	require.NoError(t, err)
	require.Len(t, statuses, 1)
	require.Equal(t, "deployed", statuses[0].Workflow)
	require.Equal(t, []string{splitCallerDependency}, statuses[0].Dependencies)
	require.Contains(t, renderWorkflowDependencyTree(statuses), splitCallerDependency)
	data, err := json.Marshal(statuses)
	require.NoError(t, err)
	require.Contains(t, string(data), `"compiled":"Split caller"`)
	require.Contains(t, string(data), `"source":"`+splitCallerDependency+`"`)
	require.Empty(t, matchingSplitCallers(dir, "other"))

	require.NoError(t, os.WriteFile(filepath.Join(dir, "local.md"), []byte("---\non: push\n---\n"), 0o644))
	require.False(t, onlySplitCallers(dir, nil))
	require.False(t, onlySplitCallers(dir, []string{"deployed", "missing"}))
	require.Equal(t, []string{"local"}, skipSplitCompileTargets([]string{"deployed", "local"}, dir))
}
