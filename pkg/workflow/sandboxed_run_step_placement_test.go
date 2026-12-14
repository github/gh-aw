//go:build !integration

package workflow

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/github/gh-aw/pkg/parser"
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

func TestUnsupportedSandboxedRunStepsRawValidation(t *testing.T) {
	tests := []struct {
		name string
		wrap func(any) map[string]any
	}{
		{"safe-outputs.steps", func(s any) map[string]any {
			return map[string]any{"safe-outputs": map[string]any{"steps": s}}
		}},
		{"safe-outputs.jobs.test.steps", func(s any) map[string]any {
			return map[string]any{"safe-outputs": map[string]any{"jobs": map[string]any{"test": map[string]any{"steps": s}}}}
		}},
		{"safe-outputs.threat-detection.steps", func(s any) map[string]any {
			return map[string]any{"safe-outputs": map[string]any{"threat-detection": map[string]any{"steps": s}}}
		}},
		{"safe-outputs.threat-detection.post-steps", func(s any) map[string]any {
			return map[string]any{"safe-outputs": map[string]any{"threat-detection": map[string]any{"post-steps": s}}}
		}},
	}
	for _, tt := range tests {
		for _, field := range []string{"network", "sandbox"} {
			for _, nested := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/%s/nested=%t", tt.name, field, nested), func(t *testing.T) {
					step := map[string]any{"run": "echo hi", field: map[string]any{}}
					if nested {
						step = map[string]any{"parallel": []any{step}}
					}
					err := validateUnsupportedSandboxedRunSteps(tt.wrap([]any{step}), nil)
					require.ErrorContains(t, err, tt.name+"[0]")
					require.ErrorContains(t, err, "would run without AWF")
				})
			}
		}
		require.NoError(t, validateUnsupportedSandboxedRunSteps(tt.wrap([]any{map[string]any{"run": "echo hi"}}), nil))
	}
}

func TestUnsupportedSandboxedRunStepsImportedRawValidation(t *testing.T) {
	for _, imports := range []*parser.ImportsResult{
		{Frontmatters: []parser.ImportedFrontmatter{{
			Path: "shared/jobs.md",
			Frontmatter: map[string]any{
				"safe-outputs": map[string]any{
					"jobs": map[string]any{
						"test": map[string]any{
							"steps": []any{map[string]any{"run": "echo hi", "sandbox": map[string]any{}}},
						},
					},
				},
			},
		}}},
		{Frontmatters: []parser.ImportedFrontmatter{{
			Path: "shared/threat.md",
			Frontmatter: map[string]any{
				"safe-outputs": map[string]any{
					"threat-detection": map[string]any{
						"post-steps": []any{map[string]any{"run": "echo hi", "network": map[string]any{}}},
					},
				},
			},
		}}},
	} {
		require.ErrorContains(t, validateUnsupportedSandboxedRunSteps(nil, imports), "would run without AWF")
	}
}

func TestUnsupportedSandboxedRunStepsSecretMaskingSlice(t *testing.T) {
	for _, field := range []string{"network", "sandbox"} {
		for _, nested := range []bool{false, true} {
			step := map[string]any{"run": "echo hi", field: map[string]any{}}
			if nested {
				step = map[string]any{"parallel": []any{step}}
			}
			t.Run(fmt.Sprintf("main/%s/nested=%t", field, nested), func(t *testing.T) {
				err := NewCompiler().resolveSecretMasking(
					map[string]any{"secret-masking": map[string]any{"steps": []any{step}}},
					&WorkflowData{},
					nil,
				)
				require.ErrorContains(t, err, "secret-masking.steps[0]")
				require.ErrorContains(t, err, "would run without AWF")
			})
			t.Run(fmt.Sprintf("import/%s/nested=%t", field, nested), func(t *testing.T) {
				err := NewCompiler().resolveSecretMasking(
					nil,
					&WorkflowData{},
					&parser.ImportsResult{
						Frontmatters: []parser.ImportedFrontmatter{
							{
								Path:        "shared/mask.md",
								Frontmatter: map[string]any{"secret-masking": map[string]any{"steps": []any{step}}},
							},
						},
					},
				)
				require.ErrorContains(t, err, "secret-masking.steps[0]")
				require.ErrorContains(t, err, "would run without AWF")
			})
		}
	}
	require.NoError(t, NewCompiler().resolveSecretMasking(
		map[string]any{"secret-masking": map[string]any{"steps": []any{map[string]any{"run": "echo hi"}}}},
		&WorkflowData{},
		nil,
	))
}

func TestUnsupportedSandboxedRunStepsCompileWithoutSchema(t *testing.T) {
	for _, section := range []struct{ path, yaml string }{
		{"safe-outputs.steps", "safe-outputs:\n  steps:\n    - run: echo hi\n      network: {}"},
		{"safe-outputs.jobs.test.steps", "safe-outputs:\n  jobs:\n    test:\n      steps:\n        - run: echo hi\n          sandbox: {}"},
		{"safe-outputs.threat-detection.steps", "safe-outputs:\n  threat-detection:\n    steps:\n      - run: echo hi\n        network: {}"},
		{"safe-outputs.threat-detection.post-steps", "safe-outputs:\n  threat-detection:\n    post-steps:\n      - run: echo hi\n        sandbox: {}"},
		{"secret-masking.steps", "secret-masking:\n  steps:\n    - run: echo hi\n      network: {}"},
	} {
		t.Run(section.path, func(t *testing.T) {
			dir := testutil.TempDir(t, "sandboxed-unsupported")
			file := filepath.Join(dir, "test.md")
			content := "---\non: workflow_dispatch\npermissions:\n  contents: read\nengine: claude\n" + section.yaml + "\n---\n\n# Test\n"
			require.NoError(t, os.WriteFile(file, []byte(content), 0644))
			compiler := NewCompiler()
			compiler.SetSkipValidation(true)
			require.Error(t, compiler.CompileWorkflow(file))
		})
	}
}

func TestUnsupportedSandboxedRunStepsRejectedBeforeExtraction(t *testing.T) {
	raw := map[string]any{"safe-outputs": map[string]any{"jobs": map[string]any{
		"test": map[string]any{"steps": []any{map[string]any{"run": "echo hi", "network": map[string]any{}}}},
	}}}
	compiler := NewCompiler()
	compiler.SetSkipValidation(true)
	_, err := compiler.resolveToolsAndConfig(&parser.FrontmatterResult{Frontmatter: raw}, "", &engineSetupResult{importsResult: &parser.ImportsResult{}})
	require.ErrorContains(t, err, "safe-outputs.jobs.test.steps[0]")
}
