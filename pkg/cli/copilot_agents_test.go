//go:build !integration

package cli

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLegacyDispatcherCleanupPreservesReferencedAgents(t *testing.T) {
	for _, tt := range []struct {
		name     string
		workflow string
		content  string
		preserve bool
	}{
		{"engine mapping", "nested/workflow.md", "---\nengine:\n  id: copilot\n  agent: 'agentic-workflows'\n---\n", true},
		{"inline engine", "workflow.md", "---\nengine: {id: copilot, agent: agentic-workflows}\n---\n", true},
		{"agent import", "workflow.md", "---\nimports: [../agents/agentic-workflows.md]\n---\n", true},
		{"variant import", "workflow.md", "---\nimports: [../agents/agentic-workflows.agent.md]\n---\n", true},
		{"compiled workflow", "workflow.lock.yml", "run: copilot --agent agentic-workflows\n", true},
		{"compiled SDK workflow", "workflow.lock.yml", `args: '[\"--agent\",\"agentic-workflows\"]'` + "\n", true},
		{"unrelated agent timeout", "workflow.lock.yml", "run: awf --agent-timeout 5\nGITHUB_COPILOT_INTEGRATION_ID: agentic-workflows\n", false},
		{"malformed frontmatter", "workflow.md", "---\nengine: [agentic-workflows\n---\n", true},
		{"skill reference", "workflow.md", "---\nengine: copilot\n---\nUse the agentic-workflows skill.\n", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			chdirForTest(t, dir)
			require.NoError(t, exec.Command("git", "init", "--quiet").Run())
			for _, name := range []string{legacyDispatcherAgentPath, legacyDispatcherAgentVariantPath} {
				path := filepath.Join(dir, filepath.FromSlash(name))
				require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
				require.NoError(t, os.WriteFile(path, []byte("legacy\n"), 0o644))
			}
			path := filepath.Join(dir, ".github", "workflows", tt.workflow)
			require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
			require.NoError(t, os.WriteFile(path, []byte(tt.content), 0o644))
			require.NoError(t, deleteLegacyDispatcherAgents(false))
			for _, name := range []string{legacyDispatcherAgentPath, legacyDispatcherAgentVariantPath} {
				path := filepath.Join(dir, filepath.FromSlash(name))
				if tt.preserve {
					assert.FileExists(t, path)
				} else {
					assert.NoFileExists(t, path)
				}
			}
		})
	}
}

func TestInitAndFixPreserveReferencedDispatcher(t *testing.T) {
	for _, command := range []string{"init", "fix"} {
		t.Run(command, func(t *testing.T) {
			dir := t.TempDir()
			chdirForTest(t, dir)
			t.Setenv("CI", "true")
			t.Setenv("GH_AW_WORKFLOWS_DIR", ".github/workflows")
			withMockAWMarkdownFileList(t, []string{"create-agentic-workflow.md"}, nil)
			require.NoError(t, exec.Command("git", "init", "--quiet").Run())
			agent := filepath.Join(dir, filepath.FromSlash(legacyDispatcherAgentPath))
			require.NoError(t, os.MkdirAll(filepath.Dir(agent), 0o755))
			require.NoError(t, os.WriteFile(agent, []byte("legacy\n"), 0o644))
			workflow := filepath.Join(dir, ".github", "workflows", "test.md")
			require.NoError(t, os.MkdirAll(filepath.Dir(workflow), 0o755))
			require.NoError(t, os.WriteFile(workflow, []byte("---\non: workflow_dispatch\nengine:\n  id: copilot\n  agent: agentic-workflows\n---\n"), 0o644))
			run := func() error {
				if command == "init" {
					return InitRepository(InitOptions{Ctx: context.Background(), Quiet: true})
				}
				return RunFix(FixConfig{Ctx: context.Background(), Write: true})
			}
			_, stderr := captureOutput(t, run)
			assert.Contains(t, stderr, "Remove engine.agent: agentic-workflows")
			assert.FileExists(t, agent)
			require.NoError(t, os.Remove(workflow))
			require.NoError(t, run())
			assert.NoFileExists(t, agent)
		})
	}
}

func TestLegacyDispatcherCleanupChecksCustomWorkflowDirectory(t *testing.T) {
	for _, mode := range []string{"configured", "explicit", "configured from subdirectory"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			chdirForTest(t, dir)
			require.NoError(t, exec.Command("git", "init", "--quiet").Run())
			agent := filepath.Join(dir, filepath.FromSlash(legacyDispatcherAgentPath))
			require.NoError(t, os.MkdirAll(filepath.Dir(agent), 0o755))
			require.NoError(t, os.WriteFile(agent, []byte("legacy\n"), 0o644))
			custom := filepath.Join(dir, "custom")
			require.NoError(t, os.MkdirAll(custom, 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(custom, "test.md"), []byte("---\nengine: {agent: agentic-workflows}\n---\n"), 0o644))
			switch mode {
			case "configured from subdirectory":
				subdir := filepath.Join(dir, "subdir")
				require.NoError(t, os.MkdirAll(subdir, 0o755))
				chdirForTest(t, subdir)
				t.Setenv("GH_AW_WORKFLOWS_DIR", "custom")
				require.NoError(t, deleteLegacyDispatcherAgents(false))
			case "configured":
				t.Setenv("GH_AW_WORKFLOWS_DIR", custom)
				require.NoError(t, deleteLegacyDispatcherAgents(false))
			default:
				t.Setenv("GH_AW_WORKFLOWS_DIR", ".github/workflows")
				require.NoError(t, deleteLegacyDispatcherAgents(false, custom))
			}
			assert.FileExists(t, agent)
		})
	}
}

func TestLegacyDispatcherCleanupRejectsSymlinkedWorkflowDirectory(t *testing.T) {
	dir := t.TempDir()
	chdirForTest(t, dir)
	t.Setenv("GH_AW_WORKFLOWS_DIR", ".github/workflows")
	require.NoError(t, exec.Command("git", "init", "--quiet").Run())
	agent := filepath.Join(dir, filepath.FromSlash(legacyDispatcherAgentPath))
	require.NoError(t, os.MkdirAll(filepath.Dir(agent), 0o755))
	require.NoError(t, os.WriteFile(agent, []byte("legacy\n"), 0o644))
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "shared"), 0o755))
	require.NoError(t, os.Symlink("../shared", filepath.Join(dir, ".github", "workflows")))
	require.ErrorContains(t, deleteLegacyDispatcherAgents(false), "symlinked workflow directory")
	assert.FileExists(t, agent)
}

// TestDeleteLegacyAgentFiles tests deletion of old agent files.
func TestDeleteLegacyAgentFiles(t *testing.T) {
	tests := []struct {
		name            string
		filesToCreate   []string // Paths relative to git root
		expectedDeleted []string // Files that should be deleted
	}{
		{
			name: "deletes legacy agent files from .github/agents including dispatcher",
			filesToCreate: []string{
				".github/agents/agentic-workflows.agent.md",
				".github/agents/create-agentic-workflow.agent.md",
				".github/agents/debug-agentic-workflow.agent.md",
				".github/agents/create-shared-agentic-workflow.agent.md",
			},
			expectedDeleted: []string{
				".github/agents/agentic-workflows.agent.md",
				".github/agents/create-agentic-workflow.agent.md",
				".github/agents/debug-agentic-workflow.agent.md",
				".github/agents/create-shared-agentic-workflow.agent.md",
			},
		},
		{
			name: "deletes singular upgrade-agentic-workflow.md from .github/aw",
			filesToCreate: []string{
				".github/aw/upgrade-agentic-workflow.md",
			},
			expectedDeleted: []string{
				".github/aw/upgrade-agentic-workflow.md",
			},
		},
		{
			name: "deletes both agent and aw files",
			filesToCreate: []string{
				".github/agents/create-agentic-workflow.agent.md",
				".github/aw/upgrade-agentic-workflow.md",
			},
			expectedDeleted: []string{
				".github/agents/create-agentic-workflow.agent.md",
				".github/aw/upgrade-agentic-workflow.md",
			},
		},
		{
			name: "deletes old non-.agent.md files from .github/agents",
			filesToCreate: []string{
				".github/agents/create-agentic-workflow.md",
				".github/agents/create-shared-agentic-workflow.md",
				".github/agents/setup-agentic-workflows.md",
				".github/agents/update-agentic-workflows.md",
				".github/agents/upgrade-agentic-workflows.md",
			},
			expectedDeleted: []string{
				".github/agents/create-agentic-workflow.md",
				".github/agents/create-shared-agentic-workflow.md",
				".github/agents/setup-agentic-workflows.md",
				".github/agents/update-agentic-workflows.md",
				".github/agents/upgrade-agentic-workflows.md",
			},
		},
		{
			name: "deletes all old agent files together",
			filesToCreate: []string{
				".github/agents/create-agentic-workflow.agent.md",
				".github/agents/debug-agentic-workflow.agent.md",
				".github/agents/create-shared-agentic-workflow.agent.md",
				".github/agents/agentic-workflows.agent.md",
				".github/agents/create-agentic-workflow.md",
				".github/agents/create-shared-agentic-workflow.md",
				".github/agents/setup-agentic-workflows.md",
				".github/agents/update-agentic-workflows.md",
				".github/agents/upgrade-agentic-workflows.md",
				".github/aw/upgrade-agentic-workflow.md",
			},
			expectedDeleted: []string{
				".github/agents/create-agentic-workflow.agent.md",
				".github/agents/debug-agentic-workflow.agent.md",
				".github/agents/create-shared-agentic-workflow.agent.md",
				".github/agents/agentic-workflows.agent.md",
				".github/agents/create-agentic-workflow.md",
				".github/agents/create-shared-agentic-workflow.md",
				".github/agents/setup-agentic-workflows.md",
				".github/agents/update-agentic-workflows.md",
				".github/agents/upgrade-agentic-workflows.md",
				".github/aw/upgrade-agentic-workflow.md",
			},
		},
		{
			name:            "handles no files to delete",
			filesToCreate:   []string{},
			expectedDeleted: []string{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Create a temporary directory for testing
			tempDir := testutil.TempDir(t, "test-*")

			// Change to temp directory and initialize git repo
			oldWd, _ := os.Getwd()
			defer func() {
				_ = os.Chdir(oldWd)
			}()
			err := os.Chdir(tempDir)
			if err != nil {
				t.Fatalf("Failed to change directory: %v", err)
			}

			// Initialize git repo
			if err := exec.Command("git", "init").Run(); err != nil {
				t.Fatalf("Failed to init git repo: %v", err)
			}

			// Create test files
			for _, filePath := range tt.filesToCreate {
				fullPath := filepath.Join(tempDir, filePath)
				dir := filepath.Dir(fullPath)
				if err := os.MkdirAll(dir, 0755); err != nil {
					t.Fatalf("Failed to create directory %s: %v", dir, err)
				}
				if err := os.WriteFile(fullPath, []byte("test content"), 0644); err != nil {
					t.Fatalf("Failed to create file %s: %v", fullPath, err)
				}
			}

			// Call deleteLegacyAgentFiles
			err = deleteLegacyAgentFiles(false)
			if err != nil {
				t.Fatalf("deleteLegacyAgentFiles() returned error: %v", err)
			}

			// Verify expected files were deleted
			for _, filePath := range tt.expectedDeleted {
				fullPath := filepath.Join(tempDir, filePath)
				if _, err := os.Stat(fullPath); !os.IsNotExist(err) {
					t.Errorf("Expected file %s to be deleted, but it still exists", filePath)
				}
			}

			// Verify other files weren't affected (if any exist)
			// For example, the plural form should not be deleted
			pluralPath := filepath.Join(tempDir, ".github/aw/upgrade-agentic-workflows.md")
			if _, err := os.Stat(pluralPath); err == nil {
				// If it existed, it should still exist
				t.Logf("Correctly preserved .github/aw/upgrade-agentic-workflows.md (plural)")
			}
		})
	}
}

// TestDeleteOldTemplateFiles tests deletion of old template files
func TestDeleteOldTemplateFiles(t *testing.T) {
	tests := []struct {
		name             string
		filesToCreate    []string // Files to create in pkg/cli/templates/
		expectedDeleted  []string // Files that should be deleted
		expectDirRemoved bool     // Whether the templates directory should be removed
	}{
		{
			name: "deletes all old template files including agent file and removes directory",
			filesToCreate: []string{
				"agentic-workflows.agent.md",
				"create-agentic-workflow.md",
				"github-agentic-workflows.md",
			},
			expectedDeleted: []string{
				"agentic-workflows.agent.md",
				"create-agentic-workflow.md",
				"github-agentic-workflows.md",
			},
			expectDirRemoved: true,
		},
		{
			name: "deletes all template files",
			filesToCreate: []string{
				"agentic-workflows.agent.md",
				"create-agentic-workflow.md",
				"create-shared-agentic-workflow.md",
				"debug-agentic-workflow.md",
				"github-agentic-workflows.md",
				"serena-tool.md",
				"update-agentic-workflow.md",
				"upgrade-agentic-workflows.md",
			},
			expectedDeleted: []string{
				"agentic-workflows.agent.md",
				"create-agentic-workflow.md",
				"create-shared-agentic-workflow.md",
				"debug-agentic-workflow.md",
				"github-agentic-workflows.md",
				"serena-tool.md",
				"update-agentic-workflow.md",
				"upgrade-agentic-workflows.md",
			},
			expectDirRemoved: true,
		},
		{
			name:             "handles no files to delete",
			filesToCreate:    []string{},
			expectedDeleted:  []string{},
			expectDirRemoved: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Create a temporary directory for testing
			tempDir := testutil.TempDir(t, "test-*")

			// Change to temp directory and initialize git repo
			oldWd, _ := os.Getwd()
			defer func() {
				_ = os.Chdir(oldWd)
			}()
			err := os.Chdir(tempDir)
			if err != nil {
				t.Fatalf("Failed to change directory: %v", err)
			}

			// Initialize git repo
			if err := exec.Command("git", "init").Run(); err != nil {
				t.Fatalf("Failed to init git repo: %v", err)
			}

			// Create templates directory and files
			templatesDir := filepath.Join(tempDir, "pkg", "cli", "templates")
			if len(tt.filesToCreate) > 0 {
				if err := os.MkdirAll(templatesDir, 0755); err != nil {
					t.Fatalf("Failed to create templates directory: %v", err)
				}

				for _, file := range tt.filesToCreate {
					path := filepath.Join(templatesDir, file)
					if err := os.WriteFile(path, []byte("# Test template content"), 0644); err != nil {
						t.Fatalf("Failed to create file %s: %v", file, err)
					}
				}
			}

			// Call deleteOldTemplateFiles
			err = deleteOldTemplateFiles(false)
			if err != nil {
				t.Fatalf("deleteOldTemplateFiles() returned error: %v", err)
			}

			// Check that expected files were deleted
			for _, file := range tt.expectedDeleted {
				path := filepath.Join(templatesDir, file)
				if _, err := os.Stat(path); !os.IsNotExist(err) {
					t.Errorf("Expected file %s to be deleted, but it still exists", file)
				}
			}

			// Check if directory was removed
			if tt.expectDirRemoved {
				if _, err := os.Stat(templatesDir); !os.IsNotExist(err) {
					t.Errorf("Expected templates directory to be removed, but it still exists")
				}
			}
		})
	}
}

func TestBuildAgenticWorkflowsSkillContent(t *testing.T) {
	withMockAWMarkdownFileList(t, []string{"workflow-z.md", "workflow-a.md"}, nil)

	content, err := buildAgenticWorkflowsSkillContent(t.Context())
	if err != nil {
		t.Fatalf("buildAgenticWorkflowsSkillContent() returned error: %v", err)
	}

	expected := strings.Replace(
		agenticWorkflowsSkillTemplate,
		agenticWorkflowsSkillFileListPlaceholder,
		"- `.github/aw/workflow-a.md`\n- `.github/aw/workflow-z.md`\n",
		1,
	)
	if content != expected {
		t.Fatalf("Expected exact skill content:\n%s\ngot:\n%s", expected, content)
	}
	if strings.Contains(content, ".github/agents/agentic-workflows") {
		t.Fatalf("expected generated skill content to avoid agent cross-references:\n%s", content)
	}
	assert.Contains(t, content, "Design workflows from scratch via interview: `.github/aw/designer.md`")
	assert.Contains(t, content, "Diagnose, patch, audit, or actively debug workflows: `.github/aw/debug-agentic-workflow.md`")
	assert.Contains(t, content, "Analyze existing runs, logs, or recurring failures: `.github/aw/analyzing-runs.md`")
	assert.Contains(t, content, "General repository-wide debugging or optimization requests start here with failure clustering")
	assert.NotContains(t, content, "local-debug.md")
	assert.NotContains(t, content, "Debug, audit, or investigate workflows: `.github/aw/debug-agentic-workflow.md`")
	assert.Contains(t, content, agenticWorkflowsOTELSkillParagraph)
}

func TestEnsureAgenticWorkflowsDispatcherReturnsCancellationWithoutWriting(t *testing.T) {
	tempDir := t.TempDir()
	gitInit := exec.Command("git", "init")
	gitInit.Dir = tempDir
	require.NoError(t, gitInit.Run())
	chdirForTest(t, tempDir)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	contextWasPreserved := false
	originalList := listAgenticWorkflowsMarkdownFiles
	listAgenticWorkflowsMarkdownFiles = func(c context.Context) ([]string, error) {
		contextWasPreserved = c == ctx
		return nil, c.Err()
	}
	t.Cleanup(func() { listAgenticWorkflowsMarkdownFiles = originalList })

	err := ensureAgenticWorkflowsDispatcher(ctx, false, false, true)

	require.ErrorIs(t, err, context.Canceled)
	assert.True(t, contextWasPreserved)
	assert.NoFileExists(t, filepath.Join(tempDir, ".github", "skills", "agentic-workflows", "SKILL.md"))
}

func TestUnifiedDebuggingInstructions(t *testing.T) {
	t.Parallel()
	_, file, _, ok := runtime.Caller(0)
	require.True(t, ok, "failed to locate test file")
	awDir := filepath.Join(filepath.Dir(file), "..", "..", ".github", "aw")
	content, err := os.ReadFile(filepath.Join(awDir, "debug-agentic-workflow.md"))
	require.NoError(t, err)
	for _, section := range []string{
		"## Choose the Mode",
		"## Strategy",
		"## Live Debug Loop",
		"## 403 and Codespaces Credential Triage",
		"## Development Compilation",
		"## Collect Existing Evidence",
		"## Identify the First Failing Boundary",
		"## Fix and Report",
	} {
		assert.Contains(t, string(content), section)
	}
	assert.Contains(t, string(content), "gh aw mcp inspect WORKFLOW --server NAME")
	assert.Contains(t, string(content), "Explicit no-dispatch rules")
	for _, guide := range []struct {
		file     string
		contains []string
	}{
		{
			file: "debug-evidence-triage.md",
			contains: []string{
				"## Collect Existing Evidence",
				"## Identify the First Failing Boundary",
				"gh aw audit RUN_ID RUN_ID_2 RUN_ID_3 --repo HOST/OWNER/REPO --group --json",
			},
		},
		{
			file: "debug-live-testing.md",
			contains: []string{
				"## Live Debug Loop",
				"No automatic dispatch retries",
			},
		},
		{
			file: "debug-compilation.md",
			contains: []string{
				"## Development Compilation",
				"Docker-based scanners and `--validate-images` are opt-in",
				"gh aw validate WORKFLOW",
				"gh aw compile WORKFLOW --dry-run --zizmor --actionlint --poutine",
				"`validate` uses `--no-emit`, which skips zizmor, actionlint and poutine",
			},
		},
	} {
		t.Run(guide.file, func(t *testing.T) {
			assert.Contains(t, string(content), "]("+guide.file)
			guideContent, err := os.ReadFile(filepath.Join(awDir, guide.file))
			require.NoError(t, err)
			for _, expected := range guide.contains {
				assert.Contains(t, string(guideContent), expected)
			}
		})
	}
	_, err = os.Stat(filepath.Join(awDir, "local-debug.md"))
	assert.ErrorIs(t, err, os.ErrNotExist)
}

func TestBuildAgenticWorkflowsSkillContentEnsuresOTELParagraph(t *testing.T) {
	withMockAWMarkdownFileList(t, []string{"workflow-a.md"}, nil)

	originalTemplate := agenticWorkflowsSkillTemplate
	t.Cleanup(func() { agenticWorkflowsSkillTemplate = originalTemplate })
	agenticWorkflowsSkillTemplate = strings.ReplaceAll(agenticWorkflowsSkillTemplate, "\n"+agenticWorkflowsOTELSkillParagraph, "")

	content, err := buildAgenticWorkflowsSkillContent(t.Context())
	require.NoError(t, err)
	assert.Contains(t, content, agenticWorkflowsOTELSkillParagraph)
}

func TestBuildAgenticWorkflowsSkillContentWithoutAWDirectory(t *testing.T) {
	withMockAWMarkdownFileList(t, []string{"workflow-a.md"}, nil)

	content, err := buildAgenticWorkflowsSkillContent(t.Context())
	if err != nil {
		t.Fatalf("buildAgenticWorkflowsSkillContent() returned error: %v", err)
	}

	expected := strings.Replace(agenticWorkflowsSkillTemplate, agenticWorkflowsSkillFileListPlaceholder, "- `.github/aw/workflow-a.md`\n", 1)
	if content != expected {
		t.Fatalf("Expected exact skill content without .github/aw directory:\n%s\ngot:\n%s", expected, content)
	}
	if strings.Contains(content, agenticWorkflowsSkillFileListPlaceholder) {
		t.Fatalf("expected generated skill content to replace the file-list placeholder:\n%s", content)
	}
	if !strings.Contains(content, "- `.github/aw/workflow-a.md`") {
		t.Fatalf("expected generated skill content to include remotely sourced markdown files:\n%s", content)
	}
}

func TestBuildAgenticWorkflowsSkillContentFallsBackToEmbeddedFileList(t *testing.T) {
	withMockAWMarkdownFileList(t, nil, assert.AnError)

	content, err := buildAgenticWorkflowsSkillContent(t.Context())
	require.NoError(t, err, "buildAgenticWorkflowsSkillContent() returned error")

	assert.NotContains(t, content, agenticWorkflowsSkillFileListPlaceholder, "expected generated skill content to replace the file-list placeholder")
	assert.Contains(t, content, "- `.github/aw/create-agentic-workflow.md`\n", "expected embedded fallback markdown file list to be used")
	assert.Contains(t, content, "- `.github/aw/designer.md`\n", "expected generated skill content to include designer instruction file")
	assert.Contains(t, content, "- `.github/aw/doctor.md`\n", "expected doctor guidance to remain discoverable without remote access")
	assert.Contains(t, content, "- `.github/aw/debug-agentic-workflow.md`\n", "expected unified debugging to remain discoverable without remote access")
	assert.Contains(t, content, "- `.github/aw/debug-model-engine-misconfiguration.md`\n", "expected model and engine misconfiguration debugging to remain discoverable without remote access")
	assert.Contains(t, content, "- `.github/aw/analyzing-runs.md`\n", "expected run analysis to remain discoverable without remote access")
	assert.NotContains(t, content, "local-debug.md")
}

func TestCheckedInAgenticWorkflowsSkillMatchesGeneratedContent(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("Failed to locate test file")
	}

	gitRoot := filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
	awEntries, err := os.ReadDir(filepath.Join(gitRoot, ".github", "aw"))
	require.NoError(t, err, "failed to read .github/aw for test fixture")
	awFiles := make([]string, 0, len(awEntries))
	for _, entry := range awEntries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
			continue
		}
		awFiles = append(awFiles, entry.Name())
	}
	sort.Strings(awFiles)
	withMockAWMarkdownFileList(t, awFiles, nil)

	expected, err := buildAgenticWorkflowsSkillContent(t.Context())
	if err != nil {
		t.Fatalf("buildAgenticWorkflowsSkillContent() returned error: %v", err)
	}

	skillPath := filepath.Join(gitRoot, ".github", "skills", "agentic-workflows", "SKILL.md")
	actual, err := os.ReadFile(skillPath)
	if err != nil {
		t.Fatalf("Failed to read checked-in skill file: %v", err)
	}

	if strings.TrimSpace(string(actual)) != strings.TrimSpace(expected) {
		if writeErr := os.WriteFile(skillPath, []byte(strings.TrimRight(expected, "\n")+"\n"), 0644); writeErr != nil {
			t.Fatalf("Checked-in skill file is out of sync and auto-update failed (%v)\nexpected:\n%s\nactual:\n%s", writeErr, expected, string(actual))
		}
		t.Fatalf("Checked-in skill file was out of sync and has been regenerated; commit %s and re-run", skillPath)
	}
}

func TestCheckedInInteractiveAgentDesignerMentionsRepoOverlay(t *testing.T) {
	t.Parallel()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("Failed to locate test file")
	}

	gitRoot := filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
	actual, err := os.ReadFile(filepath.Join(gitRoot, ".github", "agents", "interactive-agent-designer.agent.md"))
	require.NoError(t, err, "Failed to read checked-in interactive agent designer file")

	content := string(actual)
	assert.Contains(t, content, ".github/aw/instructions.md")
	assert.Contains(t, content, "repository overlay instructions override defaults in this agent when they conflict")
}

// TestFallbackAWFilesMatchesLocalAWDirectory validates that the embedded fallback file list
// matches the .md files actually present in .github/aw/. This ensures that when files are
// added or removed from .github/aw/, the fallback list is kept in sync so that offline
// compilation still produces an accurate SKILL.md.
func TestFallbackAWFilesMatchesLocalAWDirectory(t *testing.T) {
	t.Parallel()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("Failed to locate test file")
	}

	gitRoot := filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
	awEntries, err := os.ReadDir(filepath.Join(gitRoot, ".github", "aw"))
	require.NoError(t, err, "failed to read .github/aw directory")

	localFiles := make([]string, 0, len(awEntries))
	for _, entry := range awEntries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
			continue
		}
		localFiles = append(localFiles, entry.Name())
	}
	sort.Strings(localFiles)

	fallbackFiles := embeddedFallbackAWMarkdownFiles()
	sort.Strings(fallbackFiles)

	if !assert.Equal(t, localFiles, fallbackFiles,
		"embedded fallback file list (pkg/cli/data/agentic_workflows_fallback_aw_files.json) is out of sync with .github/aw/*.md") {
		// Auto-update the fallback JSON so the developer only needs to commit the change.
		fallbackPath := filepath.Join(gitRoot, "pkg", "cli", "data", "agentic_workflows_fallback_aw_files.json")
		updated, encErr := json.MarshalIndent(localFiles, "", "  ")
		if encErr != nil {
			t.Logf("Auto-update failed (could not encode JSON): %v", encErr)
			return
		}
		if writeErr := os.WriteFile(fallbackPath, append(updated, '\n'), 0644); writeErr != nil {
			t.Logf("Auto-update failed (could not write file): %v", writeErr)
			return
		}
		t.Logf("Auto-updated %s; commit the file and re-run tests", fallbackPath)
	}
}

func withMockAWMarkdownFileList(t *testing.T, files []string, err error) {
	t.Helper()
	previous := listAgenticWorkflowsMarkdownFiles
	listAgenticWorkflowsMarkdownFiles = func(context.Context) ([]string, error) {
		// Return a copy so tests can't mutate shared backing arrays across invocations.
		return append([]string(nil), files...), err
	}
	t.Cleanup(func() {
		listAgenticWorkflowsMarkdownFiles = previous
	})
}
