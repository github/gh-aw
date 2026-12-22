//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/lockmanifest"

	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/testutil"
	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAwInfoExecutingWorkflowIdentity(t *testing.T) {
	for _, tt := range []struct {
		name      string
		ghes      bool
		workerOn  string
		directCtx string
	}{
		{name: "GitHub.com", workerOn: " workflow_call", directCtx: "job"},
		{name: "GHES", ghes: true, workerOn: " workflow_call", directCtx: "github"},
		{name: "GHES mixed triggers", ghes: true, workerOn: "\n  push: {branches: [main]}\n  workflow_call:", directCtx: "github"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root := testutil.TempDir(t, "aw-info-identity")
			workflowsDir := filepath.Join(root, ".github", "workflows")
			require.NoError(t, os.MkdirAll(workflowsDir, 0755))
			config := `{"admission":true}`
			if tt.ghes {
				config = `{"ghes":true,"admission":true}`
			}
			require.NoError(t, os.WriteFile(filepath.Join(root, RepoConfigFileName), []byte(config), 0600))

			compile := func(name, markdown string) string {
				path := filepath.Join(workflowsDir, name+".md")
				require.NoError(t, os.WriteFile(path, []byte(markdown), 0600))
				compiler := NewCompiler(WithVersion("1.0.0"))
				compiler.gitRoot = root
				require.NoError(t, compiler.CompileWorkflow(path))
				lock, err := os.ReadFile(stringutil.MarkdownToLockFile(path))
				require.NoError(t, err)
				return string(lock)
			}

			worker := compile("worker", `---
on:`+tt.workerOn+`
engine: copilot
permissions:
  contents: read
---
# Worker
Handle the caller's request.
`)
			caller := compile("caller", `---
on: push
engine: copilot
permissions:
  contents: read
safe-outputs:
  call-workflow: [worker]
---
# Caller
Call the worker.
`)
			assert.Contains(t, caller, "uses: ./.github/workflows/worker.lock.yml")

			assertAwInfoIdentityContext(t, caller, tt.directCtx)
			assertAwInfoIdentityContext(t, worker, "job")
		})
	}
}

func assertAwInfoIdentityContext(t *testing.T, lock, context string) {
	t.Helper()
	var workflow struct {
		Jobs map[string]struct {
			Steps []struct {
				ID   string            `yaml:"id"`
				Name string            `yaml:"name"`
				Env  map[string]string `yaml:"env"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}
	require.NoError(t, yaml.Unmarshal([]byte(lock), &workflow))
	found := false
	for _, step := range workflow.Jobs["activation"].Steps {
		if step.ID == "generate_aw_info" {
			assert.Equal(t, "${{ "+context+".workflow_ref }}", step.Env["GH_AW_INFO_WORKFLOW_ID"],
				"run metadata must use the executing workflow, not the caller of a reusable workflow")
			assert.Equal(t, "${{ "+context+".workflow_sha }}", step.Env["GH_AW_INFO_WORKFLOW_SHA"])
			found = true
		}
	}
	require.True(t, found, "generate_aw_info step not found")
	for job, name := range map[string]string{"activation": "Check workflow admission", "conclusion": "Report admission conclusion"} {
		found = false
		for _, step := range workflow.Jobs[job].Steps {
			if step.Name == name {
				assert.Equal(t, "${{ "+context+".workflow_ref }}", step.Env["GH_AW_INFO_WORKFLOW_ID"])
				found = true
			}
		}
		assert.True(t, found, "%s step not found", name)
	}
}

func TestExecutingWorkflowContextFailsClosed(t *testing.T) {
	compiler := NewCompiler()
	compiler.ghesArtifactCompat = true
	for _, tt := range []struct {
		name, triggers, want string
	}{
		{"direct", "on: push", "github"},
		{"direct list", "on: [push, workflow_dispatch]", "github"},
		{"callable", "on: [push, workflow_call]", "job"},
		{"malformed", "on: [push, workflow_call", "job"},
		{"missing on", "push: {}", "job"},
		{"invalid list", "on: [push, 42]", "job"},
		{"empty", "on: {}", "job"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			data := &WorkflowData{Triggers: TriggerSummary{YAML: tt.triggers}}
			assert.Equal(t, tt.want, compiler.standaloneSteps().executingWorkflowContext(data))
		})
	}
}

func TestAwInfoCheckedInLocalSetupMetadata(t *testing.T) {
	files, err := filepath.Glob(filepath.Join(workflowsDir, "*.lock.yml"))
	require.NoError(t, err)
	require.NotEmpty(t, files)

	checked := make(map[string]bool)
	for _, file := range files {
		t.Run(filepath.Base(file), func(t *testing.T) {
			content, err := os.ReadFile(file)
			require.NoError(t, err)
			var workflow struct {
				Jobs map[string]struct {
					Steps []struct {
						ID   string            `yaml:"id"`
						Uses string            `yaml:"uses"`
						Env  map[string]string `yaml:"env"`
					} `yaml:"steps"`
				} `yaml:"jobs"`
			}
			require.NoError(t, yaml.Unmarshal(content, &workflow))
			steps := workflow.Jobs["activation"].Steps
			localSetup := false
			for _, step := range steps {
				if step.Uses == "./actions/setup" {
					localSetup = true
				}
			}
			if !localSetup {
				return
			}
			checked[filepath.Base(file)] = true

			manifest, err := lockmanifest.Extract(string(content))
			require.NoError(t, err)
			require.NotNil(t, manifest, "local setup requires compiler metadata; recompile this workflow")
			assert.NotNil(t, manifest.AgentMetadata, "local setup requires compiler Markdown metadata; recompile this workflow")

			for _, step := range steps {
				if step.ID == "generate_aw_info" {
					assert.Equal(t, "${{ job.workflow_ref }}", step.Env["GH_AW_INFO_WORKFLOW_ID"],
						"metadata must identify the executing workflow, not its caller")
					assert.Equal(t, "${{ job.workflow_sha }}", step.Env["GH_AW_INFO_WORKFLOW_SHA"],
						"local setup requires the immutable executing revision; recompile this workflow")
					return
				}
			}
			t.Fatal("local setup requires a generate_aw_info step")
		})
	}
	require.True(t, checked["release.lock.yml"], "Release must be covered by the local setup metadata contract")
	t.Logf("Checked metadata for %d workflows using local setup", len(checked))
}
