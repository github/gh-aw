//go:build !integration

package cli

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAddResolvedWorkflowsAutoMerge(t *testing.T) {
	for _, tc := range []struct {
		name        string
		autoMerge   bool
		failCreate  bool
		failEnable  bool
		failRestore bool
	}{
		{name: "default"},
		{name: "enabled", autoMerge: true},
		{name: "enable failure preserves PR", autoMerge: true, failEnable: true},
		{name: "enable and restore failure preserves both errors", autoMerge: true, failEnable: true, failRestore: true},
		{name: "creation failure skips auto-merge", autoMerge: true, failCreate: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repoDir := initPRTransferRepo(t)
			chdirForTest(t, repoDir)
			prependFakeGH(t, "exit 0\n")
			originalCreatePR := createPRRunGHContextWithHost
			originalAutoMerge := autoMergeRunGH
			originalSwitch := switchAddWorkflowPRBranch
			t.Cleanup(func() {
				createPRRunGHContextWithHost = originalCreatePR
				autoMergeRunGH = originalAutoMerge
				switchAddWorkflowPRBranch = originalSwitch
			})
			const prURL = "https://github.com/octo/repo/pull/42"
			created := false
			createdBranch := ""
			createErr := errors.New("PR creation failed")
			enableErr := errors.New("auto-merge unavailable")
			restoreErr := errors.New("branch restore failed")
			if tc.failRestore {
				switchAddWorkflowPRBranch = func(branch string, verbose bool) error {
					_ = originalSwitch(branch, verbose)
					return restoreErr
				}
			}
			createPRRunGHContextWithHost = func(_ context.Context, _, _ string, args ...string) ([]byte, error) {
				require.Equal(t, []string{"pr", "create"}, args[:2])
				if tc.failCreate {
					return nil, createErr
				}
				created = true
				createdBranch = strings.TrimSpace(gitOutput(t, repoDir, "branch", "--show-current"))
				return []byte(prURL), nil
			}
			autoMergeCalls := 0
			autoMergeRunGH = func(_ context.Context, _ string, args ...string) ([]byte, error) {
				assert.True(t, created, "auto-merge must happen after PR creation")
				autoMergeCalls++
				if tc.failEnable {
					return nil, enableErr
				}
				if strings.Contains(strings.Join(args, " "), "enablePullRequestAutoMerge") {
					return []byte(`{"data":{"enablePullRequestAutoMerge":{"pullRequest":{"id":"PR_42"}}}}`), nil
				}
				assert.Contains(t, args, "owner=octo")
				assert.Contains(t, args, "name=repo")
				assert.Contains(t, args, "number=42")
				return []byte(`{"data":{"repository":{"autoMergeAllowed":true,"viewerDefaultMergeMethod":"SQUASH","squashMergeAllowed":true,"pullRequest":{"id":"PR_42"}}}}`), nil
			}
			resolved := &ResolvedWorkflows{Workflows: []*ResolvedWorkflow{{
				Spec:             &WorkflowSpec{WorkflowName: "test-workflow", WorkflowPath: "test-workflow.yml"},
				Content:          []byte("name: Test\non: workflow_dispatch\njobs: {}\n"),
				IsActionWorkflow: true,
			}}}
			result, err := AddResolvedWorkflows(context.Background(), []string{"test-workflow.yml"}, resolved, AddOptions{
				CreatePR:        true,
				AutoMerge:       tc.autoMerge,
				RepoSlug:        "octo/repo",
				NoGitattributes: true,
				Quiet:           true,
			})
			switch {
			case tc.failCreate:
				require.ErrorIs(t, err, createErr)
				assert.Nil(t, result)
				assert.Zero(t, autoMergeCalls)
			case tc.failEnable:
				require.ErrorIs(t, err, enableErr)
				require.ErrorContains(t, err, prURL)
				if tc.failRestore {
					require.ErrorIs(t, err, restoreErr)
				}
				require.NotNil(t, result, "a created PR must remain available after auto-merge failure")
				assert.Equal(t, 42, result.PRNumber)
				assert.Equal(t, prURL, result.PRURL)
				assert.Equal(t, 1, autoMergeCalls)
			default:
				require.NoError(t, err)
				require.NotNil(t, result)
				assert.Equal(t, 42, result.PRNumber)
				assert.Equal(t, prURL, result.PRURL)
				if tc.autoMerge {
					assert.Equal(t, 2, autoMergeCalls)
				} else {
					assert.Zero(t, autoMergeCalls)
				}
			}
			assert.Equal(t, "main", strings.TrimSpace(gitOutput(t, repoDir, "branch", "--show-current")), "original branch must be restored")
			assert.Empty(t, strings.TrimSpace(gitOutput(t, repoDir, "status", "--porcelain")))
			if created {
				assert.Contains(t, gitOutput(t, repoDir, "show", createdBranch+":.github/workflows/test-workflow.yml"), "name: Test")
				assert.Contains(t, gitOutput(t, repoDir, "show", "origin/"+createdBranch+":.github/workflows/test-workflow.yml"), "name: Test")
			}
		})
	}
}

func TestAddWizardStagesLegacyAgentRemoval(t *testing.T) {
	repoDir := initPRTransferRepo(t)
	chdirForTest(t, repoDir)
	prependFakeGH(t, "exit 0\n")
	t.Setenv("CI", "true")
	withMockAWMarkdownFileList(t, []string{"create-agentic-workflow.md"}, nil)

	require.NoError(t, InitRepository(InitOptions{Ctx: context.Background(), Engine: "claude", Skill: true, Quiet: true}))
	runGit(t, repoDir, "add", ".gitattributes", ".vscode", ".github/skills")
	runGit(t, repoDir, "commit", "-m", "Initialize")

	missing, err := missingBootstrapInitMarkers(context.Background(), repoDir, "claude")
	require.NoError(t, err)
	assert.Empty(t, missing)
	require.NoError(t, os.Remove(filepath.Join(repoDir, filepath.FromSlash(bootstrapAgenticSkillPath))))
	missing, err = missingBootstrapInitMarkers(context.Background(), repoDir, "claude")
	require.NoError(t, err)
	assert.Equal(t, []string{bootstrapAgenticSkillPath}, missing)
	require.NoError(t, InitRepository(InitOptions{Ctx: context.Background(), Engine: "claude", Skill: true, Quiet: true}))

	for _, path := range []string{legacyDispatcherAgentPath, legacyDispatcherAgentVariantPath} {
		fullPath := filepath.Join(repoDir, filepath.FromSlash(path))
		require.NoError(t, os.MkdirAll(filepath.Dir(fullPath), 0o755))
		require.NoError(t, os.WriteFile(fullPath, []byte(path+"\n"), 0o644))
	}
	runGit(t, repoDir, "add", legacyDispatcherAgentPath)
	runGit(t, repoDir, "commit", "-m", "Add legacy dispatcher")

	missing, err = missingBootstrapInitMarkers(context.Background(), repoDir, "claude")
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{legacyDispatcherAgentPath, legacyDispatcherAgentVariantPath}, missing)
	files, err := applyAddRepositoryInitialization(context.Background(), addRepositoryInitializationPlan{enabled: true, files: missing}, "claude", false, false)
	require.NoError(t, err)
	require.Len(t, files, 2)
	for _, file := range files {
		assert.True(t, file.wasExisting)
		assert.Equal(t, file.displayPath+"\n", string(file.originalContent))
		assert.NoFileExists(t, file.path)
	}

	originalCreatePR := createPRRunGHContextWithHost
	t.Cleanup(func() { createPRRunGHContextWithHost = originalCreatePR })
	var createdBranch string
	createPRRunGHContextWithHost = func(_ context.Context, _, _ string, _ ...string) ([]byte, error) {
		createdBranch = strings.TrimSpace(gitOutput(t, repoDir, "branch", "--show-current"))
		return []byte("https://github.com/octo/repo/pull/42"), nil
	}
	resolved := &ResolvedWorkflows{Workflows: []*ResolvedWorkflow{{
		Spec:             &WorkflowSpec{WorkflowName: "test-workflow", WorkflowPath: "test-workflow.yml"},
		Content:          []byte("name: Test\non: workflow_dispatch\njobs: {}\n"),
		IsActionWorkflow: true,
	}}}
	_, err = AddResolvedWorkflows(context.Background(), []string{"test-workflow.yml"}, resolved, AddOptions{
		CreatePR:        true,
		RepoSlug:        "octo/repo",
		NoGitattributes: true,
		Quiet:           true,
		addWizard:       &addWizardOptions{initializedFiles: files, workingTreePrevalidated: true},
	})
	require.NoError(t, err)
	require.NotEmpty(t, createdBranch)
	tree := gitOutput(t, repoDir, "ls-tree", "-r", "--name-only", createdBranch)
	assert.NotContains(t, tree, legacyDispatcherAgentPath)
	assert.NotContains(t, tree, legacyDispatcherAgentVariantPath)
	assert.Contains(t, tree, ".github/workflows/test-workflow.yml")
}

func TestRegularAddPRTracksInitialization(t *testing.T) {
	for _, tc := range []struct {
		name        string
		dirty       bool
		failAdd     bool
		failInit    bool
		failCommit  bool
		removeSkill bool
	}{
		{name: "stages deletion"},
		{name: "rejects dirty worktree", dirty: true},
		{name: "restores deletion on failure", failAdd: true},
		{name: "restores deletion on initialization failure", failInit: true},
		{name: "preserves staged recovery on commit failure", failCommit: true},
		{name: "restores deleted skill directory", failAdd: true, removeSkill: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repoDir := initPRTransferRepo(t)
			chdirForTest(t, repoDir)
			prependFakeGH(t, "exit 0\n")
			t.Setenv("CI", "true")
			withMockAWMarkdownFileList(t, []string{"create-agentic-workflow.md"}, nil)
			require.NoError(t, InitRepository(InitOptions{Ctx: context.Background(), Engine: "claude", Skill: true, Quiet: true}))
			runGit(t, repoDir, "add", ".gitattributes", ".vscode", ".github/skills")
			runGit(t, repoDir, "commit", "-m", "Initialize")
			agent := filepath.Join(repoDir, filepath.FromSlash(legacyDispatcherAgentPath))
			require.NoError(t, os.MkdirAll(filepath.Dir(agent), 0o755))
			require.NoError(t, os.WriteFile(agent, []byte("legacy agent\n"), 0o644))
			runGit(t, repoDir, "add", legacyDispatcherAgentPath)
			runGit(t, repoDir, "commit", "-m", "Add legacy agent")
			extraPaths := []string{
				".github/agents/setup-agentic-workflows.agent.md",
				".github/prompts/setup-agentic-workflows.prompt.md",
				".github/workflows/agentics-maintenance.yml",
			}
			if tc.removeSkill {
				extraPaths = append(extraPaths, ".github/skills/agentic-workflow-designer/nested/SKILL.md")
			}
			for _, name := range extraPaths {
				path := filepath.Join(repoDir, filepath.FromSlash(name))
				require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
				require.NoError(t, os.WriteFile(path, []byte("old content\n"), 0o644))
				if strings.Contains(name, "agentic-workflow-designer") {
					require.NoError(t, os.Chmod(path, 0o755))
				}
			}
			runGit(t, repoDir, append([]string{"add"}, extraPaths...)...)
			runGit(t, repoDir, "commit", "-m", "Add legacy initialization files")
			if tc.dirty {
				require.NoError(t, os.WriteFile(filepath.Join(repoDir, "README.md"), []byte("user change\n"), 0o644))
			}
			if tc.failInit {
				originalInit := addInitRepository
				t.Cleanup(func() { addInitRepository = originalInit })
				addInitRepository = func(InitOptions) error {
					require.NoError(t, os.Remove(agent))
					return errors.New("initialization failed")
				}
				if tc.removeSkill {
					originalInit := addInitRepository
					t.Cleanup(func() { addInitRepository = originalInit })
					addInitRepository = func(opts InitOptions) error {
						if err := originalInit(opts); err != nil {
							return err
						}
						return os.RemoveAll(filepath.Join(repoDir, ".github", "skills", "agentic-workflow-designer"))
					}
				}
			}
			if tc.failCommit {
				hook := filepath.Join(repoDir, ".git", "hooks", "pre-commit")
				require.NoError(t, os.WriteFile(hook, []byte("#!/bin/sh\nexit 1\n"), 0o755))
			}

			originalCreatePR := createPRRunGHContextWithHost
			t.Cleanup(func() { createPRRunGHContextWithHost = originalCreatePR })
			var createdBranch string
			createPRRunGHContextWithHost = func(_ context.Context, _, _ string, _ ...string) ([]byte, error) {
				createdBranch = strings.TrimSpace(gitOutput(t, repoDir, "branch", "--show-current"))
				return []byte("https://github.com/octo/repo/pull/42"), nil
			}
			resolved := &ResolvedWorkflows{Workflows: []*ResolvedWorkflow{{
				Spec:             &WorkflowSpec{WorkflowName: "test-workflow", WorkflowPath: "test-workflow.yml"},
				Content:          []byte("name: Test\non: workflow_dispatch\njobs: {}\n"),
				IsActionWorkflow: true,
			}}}
			opts := AddOptions{CreatePR: true, RepoSlug: "octo/repo", EngineOverride: "claude", NoGitattributes: true, Quiet: true}
			if tc.failAdd {
				opts.WorkflowDir = "README.md/subdir"
			}
			err := addResolvedWorkflowsWithInitialization(context.Background(), []string{"test-workflow.yml"}, resolved, opts)
			if tc.failCommit {
				require.ErrorContains(t, err, "failed to commit")
				assert.NoFileExists(t, agent)
				assert.Contains(t, gitOutput(t, repoDir, "status", "--porcelain"), "D  "+legacyDispatcherAgentPath)
			} else if tc.dirty || tc.failAdd || tc.failInit {
				require.Error(t, err)
				content, readErr := os.ReadFile(agent)
				require.NoError(t, readErr)
				assert.Equal(t, "legacy agent\n", string(content))
				assert.Empty(t, createdBranch)
				for _, name := range extraPaths {
					path := filepath.Join(repoDir, filepath.FromSlash(name))
					assert.FileExists(t, path)
					if strings.Contains(name, "agentic-workflow-designer") {
						info, statErr := os.Stat(path)
						require.NoError(t, statErr)
						assert.Equal(t, os.FileMode(0o755), info.Mode().Perm())
					}
				}
				if tc.dirty {
					assert.Contains(t, gitOutput(t, repoDir, "status", "--porcelain"), "README.md")
				} else {
					assert.Empty(t, strings.TrimSpace(gitOutput(t, repoDir, "status", "--porcelain")))
				}
			} else {
				require.NoError(t, err)
				require.NotEmpty(t, createdBranch)
				tree := gitOutput(t, repoDir, "ls-tree", "-r", "--name-only", createdBranch)
				assert.NotContains(t, tree, legacyDispatcherAgentPath)
				assert.Contains(t, tree, ".github/workflows/test-workflow.yml")
				for _, name := range extraPaths {
					assert.NotContains(t, tree, name)
					assert.FileExists(t, filepath.Join(repoDir, filepath.FromSlash(name)))
				}
				assert.Empty(t, strings.TrimSpace(gitOutput(t, repoDir, "status", "--porcelain")))
				assert.FileExists(t, agent)
			}
		})
	}
}

func TestRegularAddPRPreservesIgnoredInitFiles(t *testing.T) {
	repoDir := initPRTransferRepo(t)
	chdirForTest(t, repoDir)
	prependFakeGH(t, "exit 0\n")
	t.Setenv("CI", "true")
	withMockAWMarkdownFileList(t, []string{"create-agentic-workflow.md"}, nil)
	require.NoError(t, InitRepository(InitOptions{Ctx: context.Background(), Engine: "claude", Skill: true, Quiet: true}))
	runGit(t, repoDir, "add", ".gitattributes", ".vscode", ".github/skills")
	runGit(t, repoDir, "commit", "-m", "Initialize")
	agent := filepath.Join(repoDir, filepath.FromSlash(legacyDispatcherAgentPath))
	require.NoError(t, os.MkdirAll(filepath.Dir(agent), 0o755))
	require.NoError(t, os.WriteFile(agent, []byte("legacy\n"), 0o644))
	runGit(t, repoDir, "add", legacyDispatcherAgentPath)
	runGit(t, repoDir, "commit", "-m", "Add legacy agent")
	ignored := filepath.Join(repoDir, ".github", "prompts", "setup-agentic-workflows.prompt.md")
	require.NoError(t, os.MkdirAll(filepath.Dir(ignored), 0o755))
	require.NoError(t, os.WriteFile(ignored, []byte("ignored content\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(repoDir, ".git", "info", "exclude"), []byte(".github/prompts/setup-agentic-workflows.prompt.md\n"), 0o644))
	resolved := &ResolvedWorkflows{Workflows: []*ResolvedWorkflow{{
		Spec:    &WorkflowSpec{WorkflowName: "test-workflow", WorkflowPath: "test-workflow.yml"},
		Content: []byte("name: Test\non: workflow_dispatch\njobs: {}\n"), IsActionWorkflow: true,
	}}}
	err := addResolvedWorkflowsWithInitialization(context.Background(), []string{"test-workflow.yml"}, resolved,
		AddOptions{CreatePR: true, EngineOverride: "claude", NoGitattributes: true})
	require.ErrorContains(t, err, "ignored initialization files")
	assert.FileExists(t, agent)
	content, err := os.ReadFile(ignored)
	require.NoError(t, err)
	assert.Equal(t, "ignored content\n", string(content))
}

func TestAddWizardDefaultInitializationMarkers(t *testing.T) {
	repoDir := initPRTransferRepo(t)
	chdirForTest(t, repoDir)
	prependFakeGH(t, "exit 0\n")
	t.Setenv("CI", "true")
	withMockAWMarkdownFileList(t, []string{"create-agentic-workflow.md"}, nil)

	require.NoError(t, InitRepository(InitOptions{Ctx: context.Background(), Skill: true, MCP: true, Quiet: true}))
	assert.NoFileExists(t, bootstrapMCPConfigPath)
	assert.NoFileExists(t, bootstrapCopilotSetupPath)
	missing, err := missingBootstrapInitMarkers(context.Background(), repoDir, "")
	require.NoError(t, err)
	assert.Empty(t, missing)
}

func TestAddWizardDoesNotSnapshotLegacyAgentOutsideRepository(t *testing.T) {
	repoDir := initPRTransferRepo(t)
	chdirForTest(t, repoDir)
	prependFakeGH(t, "exit 0\n")
	t.Setenv("CI", "true")
	outside := filepath.Join(t.TempDir(), "outside.md")
	require.NoError(t, os.WriteFile(outside, []byte("outside content"), 0o600))
	legacy := filepath.Join(repoDir, filepath.FromSlash(legacyDispatcherAgentPath))
	require.NoError(t, os.MkdirAll(filepath.Dir(legacy), 0o755))
	require.NoError(t, os.Symlink(outside, legacy))

	files, err := applyAddRepositoryInitialization(context.Background(), addRepositoryInitializationPlan{
		enabled: true, files: []string{legacyDispatcherAgentPath},
	}, "", false, false)
	require.Error(t, err)
	assert.Empty(t, files, "outside content must not be captured for rollback")
	assert.FileExists(t, outside)
}

func TestSanitizeBranchName(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "simple workflow name",
			input:    "my-workflow",
			expected: "my-workflow",
		},
		{
			name:     "workflow with .md extension",
			input:    "my-workflow.md",
			expected: "my-workflow",
		},
		{
			name:     "full path",
			input:    ".github/workflows/my-workflow.md",
			expected: "my-workflow",
		},
		{
			name:     "path with spaces",
			input:    "my workflow.md",
			expected: "my-workflow",
		},
		{
			name:     "path with special chars",
			input:    "my:workflow?.md",
			expected: "my-workflow",
		},
		{
			name:     "path with dots",
			input:    "my..workflow.md",
			expected: "my-workflow",
		},
		{
			name:     "path with backslashes",
			input:    "path\\to\\workflow.md",
			expected: "path-to-workflow", // On Linux, backslashes are not path separators
		},
		{
			name:     "path with tilde",
			input:    "~my~workflow.md",
			expected: "my-workflow",
		},
		{
			name:     "path with caret",
			input:    "my^workflow.md",
			expected: "my-workflow",
		},
		{
			name:     "path with asterisk",
			input:    "my*workflow.md",
			expected: "my-workflow",
		},
		{
			name:     "path with brackets",
			input:    "my[workflow].md",
			expected: "my-workflow",
		},
		{
			name:     "path with at-brace",
			input:    "my@{workflow}.md",
			expected: "my-workflow",
		},
		{
			name:     "consecutive special chars",
			input:    "my---workflow.md",
			expected: "my-workflow",
		},
		{
			name:     "leading special chars",
			input:    "---my-workflow.md",
			expected: "my-workflow",
		},
		{
			name:     "trailing special chars",
			input:    "my-workflow---.md",
			expected: "my-workflow",
		},
		{
			name:     "empty after sanitization",
			input:    "....md",
			expected: "workflow",
		},
		{
			name:     "underscores preserved",
			input:    "my_workflow.md",
			expected: "my_workflow",
		},
		{
			name:     "numbers preserved",
			input:    "workflow123.md",
			expected: "workflow123",
		},
		{
			name:     "mixed case preserved",
			input:    "MyWorkflow.md",
			expected: "MyWorkflow",
		},
		{
			name:     "unicode characters replaced",
			input:    "workflow-日本語.md",
			expected: "workflow",
		},
		{
			name:     "emoji replaced",
			input:    "workflow-🚀-test.md",
			expected: "workflow-test",
		},
		{
			name:     "only special characters",
			input:    "!@#$%^&*()+=",
			expected: "workflow",
		},
		{
			name:     "only dots",
			input:    "...",
			expected: "workflow",
		},
		{
			name:     "only hyphens",
			input:    "---",
			expected: "workflow",
		},
		{
			name:     "very long string truncation behavior",
			input:    "this-is-a-very-long-workflow-name-that-exceeds-typical-branch-name-lengths.md",
			expected: "this-is-a-very-long-workflow-name-that-exceeds-typical-branch-name-lengths",
		},
		{
			name:     "spaces only",
			input:    "     ",
			expected: "workflow",
		},
		{
			name:     "control characters",
			input:    "work\tflow\nname",
			expected: "work-flow-name",
		},
		{
			name:     "null bytes",
			input:    "work\x00flow",
			expected: "work-flow",
		},
		{
			name:     "mixed unicode and ascii",
			input:    "test-αβγ-workflow.md",
			expected: "test-workflow",
		},
		{
			name:     "accented characters",
			input:    "café-workflow.md",
			expected: "caf-workflow",
		},
		{
			name:     "cyrillic characters",
			input:    "workflow-работа.md",
			expected: "workflow",
		},
		{
			name:     "chinese characters only",
			input:    "工作流程.md",
			expected: "workflow",
		},
		{
			name:     "path separators extracts basename",
			input:    "a/b\\c/d.md",
			expected: "d", // normalizeWorkflowID extracts base name
		},
		{
			name:     "question mark and asterisk",
			input:    "test?file*.md",
			expected: "test-file",
		},
		{
			name:     "colon for windows paths",
			input:    "C:\\Users\\test.md",
			expected: "C-Users-test",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			result := sanitizeBranchName(tt.input)
			assert.Equal(t, tt.expected, result, "sanitizeBranchName(%q) should return %q", tt.input, tt.expected)
		})
	}
}

func TestBuildAddWorkflowPRBody(t *testing.T) {
	originalVersion := GetVersion()
	SetVersionInfo("v1.2.3")
	t.Cleanup(func() { SetVersionInfo(originalVersion) })

	workflow := &ResolvedWorkflow{
		Spec: &WorkflowSpec{
			RepoSpec:     RepoSpec{RepoSlug: "githubnext/agentics", Version: "main"},
			WorkflowPath: "workflows/repo-assist.md",
			WorkflowName: "repo-assist",
		},
		Content:     []byte("---\ndescription: Helps maintain the repository\non:\n  schedule: weekly\n  workflow_dispatch:\n---\n"),
		SourceInfo:  &FetchedWorkflow{CommitSHA: "abc123", SourcePath: "workflows/repo-assist.md"},
		Description: "Helps maintain the repository",
	}
	opts := AddOptions{
		EngineOverride: "copilot",
		addWizard: &addWizardOptions{
			secretSource: secretSourceOrganizationSelected,
			initializedFiles: []addInitializedFile{
				{path: "/home/user/repo/.gitattributes", displayPath: ".gitattributes"},
				{path: "/home/user/repo/.github/aw/actions-lock.json", displayPath: ".github/aw/actions-lock.json"},
			},
			disableGitHubAppPermissionInference: true,
		},
	}

	body := buildAddWorkflowPRBody([]*ResolvedWorkflow{workflow}, opts)

	require.Contains(t, body, "[`gh aw add-wizard`](https://github.github.com/gh-aw/)")
	assert.Contains(t, body, "[GitHub Agentic Workflows](https://github.com/github/gh-aw), version `v1.2.3`")
	assert.Contains(t, body, "[githubnext/agentics/workflows/repo-assist.md@main](https://github.com/githubnext/agentics/blob/abc123/workflows/repo-assist.md)")
	assert.Contains(t, body, "Helps maintain the repository")
	assert.Contains(t, body, "`schedule` (`weekly`), `workflow_dispatch`")
	assert.Contains(t, body, "**Delivery:** pull request")
	assert.Contains(t, body, "existing `COPILOT_GITHUB_TOKEN` organization (selected repository) secret")
	assert.Contains(t, body, "**GitHub App permission and event inference:** disabled")
	assert.Contains(t, body, "`.gitattributes`, `.github/aw/actions-lock.json`")
	assert.NotContains(t, body, "/home/user/repo")
	assert.Contains(t, body, "## Review criteria")
	assert.Contains(t, body, "## Forward progress")
	assert.NotContains(t, body, "will configure `COPILOT_GITHUB_TOKEN`")
}

func TestBuildAddWorkflowPRBodyUsesLocalSourceAndSecretNextStep(t *testing.T) {
	workflow := &ResolvedWorkflow{
		Spec:       &WorkflowSpec{WorkflowPath: "./review.md", WorkflowName: "review"},
		Content:    []byte("---\non: issues\n---\n"),
		SourceInfo: &FetchedWorkflow{IsLocal: true, SourcePath: "./review.md"},
	}
	opts := AddOptions{EngineOverride: "copilot", addWizard: &addWizardOptions{}}

	body := buildAddWorkflowPRBody([]*ResolvedWorkflow{workflow}, opts)

	assert.Contains(t, body, "`./review.md` (local source)")
	assert.Contains(t, body, "**Triggers:** `issues`")
	assert.Contains(t, body, "After merge, the add wizard will configure `COPILOT_GITHUB_TOKEN` when needed")
	assert.Contains(t, body, "recompile it with `gh aw compile`")
}

func TestBuildAddWorkflowPRBodyOmitsEmptyEngine(t *testing.T) {
	workflow := &ResolvedWorkflow{
		Spec:       &WorkflowSpec{WorkflowPath: "./review.md", WorkflowName: "review"},
		Content:    []byte("---\non: issues\n---\n"),
		SourceInfo: &FetchedWorkflow{IsLocal: true, SourcePath: "./review.md"},
	}

	body := buildAddWorkflowPRBody([]*ResolvedWorkflow{workflow}, AddOptions{})

	assert.NotContains(t, body, "**Engine:**")
}

func TestBuildAddWorkflowPRBodyPreservesDescriptionMarkdown(t *testing.T) {
	content := `---
description: |
  A friendly repository assistant.

  - Labels and triages open issues
  - Creates draft pull requests with fixes
on: workflow_dispatch
---
`
	workflow := &ResolvedWorkflow{
		Spec:        &WorkflowSpec{WorkflowPath: "./repo-assist.md", WorkflowName: "repo-assist"},
		Content:     []byte(content),
		SourceInfo:  &FetchedWorkflow{IsLocal: true, SourcePath: "./repo-assist.md"},
		Description: ExtractWorkflowDescription(content),
	}

	body := buildAddWorkflowPRBody([]*ResolvedWorkflow{workflow}, AddOptions{EngineOverride: "copilot"})

	assert.Contains(t, body, "A friendly repository assistant.\n\n- Labels and triages open issues\n- Creates draft pull requests with fixes")
	assert.NotContains(t, body, "assistant. - Labels")
}
