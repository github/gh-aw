//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/github/gh-aw/pkg/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestValidateNoSandboxedRunSteps(t *testing.T) {
	tests := []struct {
		name    string
		steps   []any
		wantErr string
	}{
		{name: "plain steps", steps: []any{map[string]any{"run": "echo hi"}}},
		{
			name:    "network",
			steps:   []any{map[string]any{"run": "echo hi"}, map[string]any{"run": "echo hi", "network": map[string]any{}}},
			wantErr: "on.steps[1]",
		},
		{
			name:    "sandbox",
			steps:   []any{map[string]any{"run": "echo hi", "sandbox": map[string]any{"memory": "1g"}}},
			wantErr: "on.steps[0]",
		},
		{
			name: "nested in parallel",
			steps: []any{map[string]any{"parallel": []any{
				map[string]any{"run": "echo hi", "network": map[string]any{}},
			}}},
			wantErr: "on.steps[0]",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateNoSandboxedRunSteps("on.steps", tt.steps)
			if tt.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantErr)
			assert.Contains(t, err.Error(), "would run without AWF")
		})
	}
}

func TestSandboxedRunStepsRejectedInUnsupportedSections(t *testing.T) {
	tests := []struct {
		name        string
		frontmatter string
		wantErr     string
	}{
		{
			name: "on.steps",
			frontmatter: `on:
  workflow_dispatch:
  steps:
    - run: echo hi
      network:
        allowed: [defaults]`,
			wantErr: "on.steps[0]",
		},
		{
			name: "jobs.activation.steps",
			frontmatter: `on: workflow_dispatch
jobs:
  activation:
    steps:
      - run: echo hi
        network:
          allowed: [defaults]`,
			wantErr: "jobs.activation.steps[0]",
		},
		{
			name: "jobs.pre-activation.steps",
			frontmatter: `on: workflow_dispatch
jobs:
  pre-activation:
    steps:
      - run: echo hi
        sandbox:
          memory: 1g`,
			wantErr: "steps[0]",
		},
		{
			name: "jobs.agent.pre-steps",
			frontmatter: `on: workflow_dispatch
jobs:
  agent:
    pre-steps:
      - run: echo hi
        network:
          allowed: [defaults]`,
			wantErr: "jobs.agent.pre-steps[0]",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tmpDir := testutil.TempDir(t, "sandboxed-run-placement")
			content := "---\n" + tt.frontmatter + "\npermissions:\n  contents: read\nengine: claude\n---\n\n# Placement\n"
			workflowFile := filepath.Join(tmpDir, "placement.md")
			require.NoError(t, os.WriteFile(workflowFile, []byte(content), 0644))

			err := NewCompiler().CompileWorkflow(workflowFile)
			require.Error(t, err, "sandboxed step in %s must fail closed", tt.name)
			assert.Contains(t, err.Error(), tt.wantErr)
			assert.Contains(t, err.Error(), "would run without AWF")
		})
	}
}
