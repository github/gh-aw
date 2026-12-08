//go:build !integration

package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/github/gh-aw/pkg/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFetchWorkflowDependencies_UsesResolvedCommitWithoutChangingSourceRef(t *testing.T) {
	dir := testutil.TempDir(t, "add-dependencies-resolved-commit-*")
	originalDownload := downloadRemoteImportFile
	t.Cleanup(func() { downloadRemoteImportFile = originalDownload })

	const resolvedSHA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	var downloadedPaths []string
	downloadRemoteImportFile = func(_ context.Context, owner, repo, path, ref string) ([]byte, error) {
		assert.Equal(t, "owner", owner)
		assert.Equal(t, "repo", repo)
		assert.Equal(t, resolvedSHA, ref)
		downloadedPaths = append(downloadedPaths, path)
		switch path {
		case ".github/workflows/shared/helper.md":
			return []byte("---\nimports:\n  - nested.md\n---\n# Helper\n"), nil
		case ".github/workflows/shared/nested.md":
			return []byte("# Nested helper\n"), nil
		default:
			return nil, fmt.Errorf("unexpected import path %s", path)
		}
	}

	spec := &WorkflowSpec{
		RepoSpec:     RepoSpec{RepoSlug: "owner/repo", Version: "main"},
		WorkflowPath: ".github/workflows/triage.md",
	}
	root, err := os.OpenRoot(dir)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, root.Close()) })
	err = fetchWorkflowDependenciesAtRoot(context.Background(), spec, &FetchedWorkflow{CommitSHA: resolvedSHA},
		[]byte("---\nimports:\n  - shared/helper.md\n---\n# Triage\n"), dir, root, nil, AddOptions{})
	require.NoError(t, err)
	assert.Equal(t, "main", spec.Version, "dependency pinning must preserve the branch-tracking source ref")
	assert.Equal(t, []string{
		".github/workflows/shared/helper.md",
		".github/workflows/shared/nested.md",
	}, downloadedPaths)
	assert.FileExists(t, filepath.Join(dir, "shared", "helper.md"))
	assert.FileExists(t, filepath.Join(dir, "shared", "nested.md"))
}

func TestAddWorkflowRejectsLocalIncludeTraversal(t *testing.T) {
	for _, nested := range []bool{false, true} {
		for _, force := range []bool{false, true} {
			t.Run(fmt.Sprintf("nested=%t/force=%t", nested, force), func(t *testing.T) {
				parent := t.TempDir()
				repo := filepath.Join(parent, "repo")
				workflows := filepath.Join(repo, ".github", "workflows")
				sourceDir := filepath.Join(workflows, "source", "a", "b", "c", "d")
				require.NoError(t, os.MkdirAll(filepath.Join(repo, ".git"), 0755))
				require.NoError(t, os.MkdirAll(sourceDir, 0755))
				t.Chdir(repo)

				content := "---\non: workflow_dispatch\n---\n@include? ../../../proof.txt#section\n"
				if nested {
					content = "---\non: workflow_dispatch\n---\n@include nested.md\n"
					require.NoError(t, os.WriteFile(filepath.Join(sourceDir, "nested.md"), []byte("@include ../../../proof.txt\n"), 0644))
				}
				sourceFile := filepath.Join(sourceDir, "x.md")
				require.NoError(t, os.WriteFile(sourceFile, []byte(content), 0644))
				require.NoError(t, os.WriteFile(filepath.Join(workflows, "source", "a", "proof.txt"), []byte("payload"), 0644))
				victim := filepath.Join(parent, "proof.txt")
				if force {
					require.NoError(t, os.WriteFile(victim, []byte("original"), 0644))
				}

				resolved := &ResolvedWorkflow{
					Spec:       &WorkflowSpec{WorkflowPath: sourceFile, WorkflowName: "x"},
					Content:    []byte(content),
					SourceInfo: &FetchedWorkflow{IsLocal: true},
				}
				err := addWorkflowWithTracking(context.Background(), resolved, nil, AddOptions{Force: force, DisableSecurityScanner: true})
				require.ErrorContains(t, err, "invalid include target")
				if force {
					data, err := os.ReadFile(victim)
					require.NoError(t, err)
					require.Equal(t, "original", string(data))
				} else {
					require.NoFileExists(t, victim)
				}
				require.NoFileExists(t, filepath.Join(workflows, "x.md"))
				require.NoFileExists(t, filepath.Join(workflows, "nested.md"))
			})
		}
	}
}

func TestResolveWorkflowTargetRootRejectsSymlinkEscape(t *testing.T) {
	parent := t.TempDir()
	repo := filepath.Join(parent, "repo")
	outside := filepath.Join(parent, "outside")
	outsideWorkflowDir := filepath.Join(outside, "workflows")
	require.NoError(t, os.MkdirAll(filepath.Join(repo, ".git"), 0755))
	require.NoError(t, os.MkdirAll(filepath.Join(repo, ".github"), 0755))
	require.NoError(t, os.Mkdir(outside, 0755))
	if err := os.Symlink(outsideWorkflowDir, filepath.Join(repo, ".github", "workflows")); err != nil {
		t.Skipf("symlink creation is unavailable: %v", err)
	}
	t.Chdir(repo)

	_, _, root, err := resolveWorkflowTargetRoot(AddOptions{})
	if root != nil {
		t.Cleanup(func() { require.NoError(t, root.Close()) })
	}
	require.ErrorContains(t, err, "failed to create workflow directory")
	require.NoDirExists(t, outsideWorkflowDir)
	require.NoFileExists(t, filepath.Join(outsideWorkflowDir, "workflow.md"))
}

func TestAddWorkflowKeepsDestinationRootedAfterDirectoryReplacement(t *testing.T) {
	parent := t.TempDir()
	repo := filepath.Join(parent, "repo")
	workflows := filepath.Join(repo, ".github", "workflows")
	outside := filepath.Join(parent, "outside")
	require.NoError(t, os.MkdirAll(filepath.Join(repo, ".git"), 0755))
	require.NoError(t, os.MkdirAll(workflows, 0755))
	require.NoError(t, os.Mkdir(outside, 0755))
	outsideFile := filepath.Join(outside, "workflow.md")
	require.NoError(t, os.WriteFile(outsideFile, []byte("outside original"), 0644))
	t.Chdir(repo)

	_, targetDir, root, err := resolveWorkflowTargetRoot(AddOptions{})
	require.NoError(t, err)
	defer root.Close()
	movedWorkflows := workflows + "-moved"
	require.NoError(t, os.Rename(workflows, movedWorkflows))
	if err := os.Symlink(outside, workflows); err != nil {
		t.Skipf("symlink creation is unavailable: %v", err)
	}

	err = trackAndWriteWorkflowFileAtRoot(filepath.Join(targetDir, "workflow.md"), "workflow.md",
		"inside original directory", false, root, AddOptions{Quiet: true}, nil)
	require.NoError(t, err)
	content, err := os.ReadFile(filepath.Join(movedWorkflows, "workflow.md"))
	require.NoError(t, err)
	require.Equal(t, "inside original directory", string(content))
	outsideContent, err := os.ReadFile(outsideFile)
	require.NoError(t, err)
	require.Equal(t, "outside original", string(outsideContent))
}
