//go:build !integration

package workflow

import (
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/workflowpolicy"
	"github.com/stretchr/testify/require"
)

func TestConsoleWarningPrefixes(t *testing.T) {
	tests := []struct {
		name     string
		validate func(*Compiler) error
		message  string
	}{
		{
			name: "serialized secrets",
			validate: func(c *Compiler) error {
				return validateSecretsSerializationExpressions(&c.report, false, false, &WorkflowData{
					Prompt:         PromptConfig{MarkdownContent: "${{ toJSON(secrets) }}"},
					WorkflowPolicy: workflowpolicy.Resolved{StrictDisabled: true},
				})
			},
			message: "secrets serialization expression(s) detected",
		},
		{
			name: "shell validation",
			validate: func(c *Compiler) error {
				return validateAgentSteps(&c.report, c.effectiveStrictMode(), map[string]any{
					"steps": []any{map[string]any{"name": "List issues", "run": "gh issue list"}},
				}, nil)
			},
			message: "shell script validation failed",
		},
		{
			name: "top-level secrets",
			validate: func(c *Compiler) error {
				return validateEnvSecretsSection(&c.report, c.effectiveStrictMode(), map[string]any{
					"env": map[string]any{"TOKEN": "${{ secrets.MY_TOKEN }}"},
				}, "env", nil)
			},
			message: "secrets detected in 'env'",
		},
		{
			name: "engine secrets",
			validate: func(c *Compiler) error {
				return validateEnvSecretsSection(&c.report, c.effectiveStrictMode(), map[string]any{
					"env": map[string]any{"TOKEN": "${{ secrets.MY_TOKEN }}"},
				}, "engine.env", nil)
			},
			message: "secrets detected in 'engine.env'",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			compiler := NewFileCompiler(CompilerOptions{StrictMode: false})
			var err error
			output := captureStderr(func() { err = tt.validate(compiler) })
			require.NoError(t, err)
			require.Contains(t, output, tt.message)
			require.Equal(t, 1, strings.Count(output, "⚠"))
			require.NotContains(t, output, "Warning:")
			require.Equal(t, 1, compiler.BatchReport().WarningCount)
		})
	}
}
