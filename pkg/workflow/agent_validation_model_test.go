//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestValidateUniversalLLMConsumerModel(t *testing.T) {
	compiler := NewCompiler()
	opencodeEngine, err := NewBehaviorDefinedEngine(&EngineDefinition{
		ID:          "opencode",
		DisplayName: "OpenCode",
		Behaviors: &EngineBehaviorDefinition{
			SecretStrategy: behaviorSecretStrategyUniversalLLMConsumer,
		},
	})
	require.NoError(t, err)

	t.Run("non universal engine skips validation", func(t *testing.T) {
		err := compiler.validateUniversalLLMConsumerModel(
			map[string]any{
				"engine": map[string]any{
					"id": "copilot",
				},
			},
			NewCopilotEngine(),
		)
		assert.NoError(t, err, "Non-universal engines should skip model validation")
	})

	t.Run("opencode requires model", func(t *testing.T) {
		err := compiler.validateUniversalLLMConsumerModel(
			map[string]any{
				"engine": map[string]any{
					"id": "opencode",
				},
			},
			opencodeEngine,
		)
		require.Error(t, err, "Missing model should fail for opencode")
		require.ErrorContains(t, err, "engine.model is required for engine 'opencode'")
	})

	t.Run("opencode requires provider/model format", func(t *testing.T) {
		err := compiler.validateUniversalLLMConsumerModel(
			map[string]any{
				"engine": map[string]any{
					"id":    "opencode",
					"model": "gpt-4.1",
				},
			},
			opencodeEngine,
		)
		require.Error(t, err, "Unqualified model should fail for opencode")
		require.ErrorContains(t, err, "provider/model format")
	})

	t.Run("unsupported provider fails", func(t *testing.T) {
		err := compiler.validateUniversalLLMConsumerModel(
			map[string]any{
				"engine": map[string]any{
					"id":    "opencode",
					"model": "groq/llama-4",
				},
			},
			opencodeEngine,
		)
		require.Error(t, err, "Unsupported provider should fail")
		require.ErrorContains(t, err, "unsupported provider")
	})

	t.Run("supported provider passes", func(t *testing.T) {
		err := compiler.validateUniversalLLMConsumerModel(
			map[string]any{
				"engine": map[string]any{
					"id":    "opencode",
					"model": "anthropic/claude-sonnet-4",
				},
			},
			opencodeEngine,
		)
		assert.NoError(t, err, "Supported provider/model should pass")
	})
}

func TestValidateContextWindowSupport(t *testing.T) {
	t.Run("missing context-window does not warn", func(t *testing.T) {
		compiler := NewCompiler()
		compiler.standaloneSteps().validateContextWindowSupport(&EngineConfig{}, NewCodexEngine())
		assert.Zero(t, compiler.BatchReport().WarningCount)
	})

	t.Run("nil engine config does not warn", func(t *testing.T) {
		compiler := NewCompiler()
		compiler.standaloneSteps().validateContextWindowSupport(nil, NewCodexEngine())
		assert.Zero(t, compiler.BatchReport().WarningCount)
	})

	engineConfig := &EngineConfig{ContextWindow: 1000000}

	t.Run("Pi supports context-window", func(t *testing.T) {
		compiler := NewCompiler()
		compiler.standaloneSteps().validateContextWindowSupport(engineConfig, NewPiEngine())
		assert.Zero(t, compiler.BatchReport().WarningCount)
	})

	for _, engine := range []CodingAgentEngine{
		NewClaudeEngine(),
		NewCodexEngine(),
		NewCopilotEngine(),
		NewGeminiEngine(),
	} {
		t.Run(engine.GetID()+" warns when context-window is unsupported", func(t *testing.T) {
			compiler := NewCompiler()
			compiler.standaloneSteps().validateContextWindowSupport(engineConfig, engine)
			assert.Equal(t, 1, compiler.BatchReport().WarningCount)
		})
	}
}

func TestEngineCapabilityWarnings(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, tc := range []struct {
		name, settings string
		want           int
	}{
		{"omitted", "gemini-experimental", 0},
		{"unsupported", "gemini-experimental\n  bare: true\n  context-window: 1000000\ntools:\n  web-search: {}", 3},
		{"supported tools", "claude\n  model-provider: anthropic\n  bare: true\ntools:\n  web-search: {}", 0},
		{"supported context", "pi\n  model: copilot/gpt-5\n  context-window: 1000000", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var sink strings.Builder
			c := newHostContractCompiler(t, "string", "example.md", WithDiagnosticSink(&sink))
			source := `---
on: workflow_dispatch
permissions:
  contents: read
  copilot-requests: none
engine:
  cooldown: 0
  id: ` + tc.settings + `
---
Run the task.
`
			_, err := compileContractHost(c, "string", "example.md", source)
			require.NoError(t, err)
			report := c.BatchReport()
			assert.Equal(t, tc.want, report.WarningCount)
			assert.Empty(t, report.Diagnostics)
			assert.Equal(t, tc.want, strings.Count(sink.String(), "' does not support"))
			if tc.want > 0 {
				assert.Regexp(t, `(?s)does not support the web-search tool.*does not support bare mode.*does not support context-window`, sink.String())
			}
		})
	}
}

func TestCompileWorkflowWarnsForImportedUnsupportedContextWindow(t *testing.T) {
	compileWithSharedEngine := func(t *testing.T, sharedEngine string) int {
		t.Helper()
		tmpDir := testutil.TempDir(t, "imported-context-window")
		require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "shared.md"), []byte("---\nengine:\n"+sharedEngine+"---\n\nShared engine configuration.\n"), 0o644))
		workflowPath := filepath.Join(tmpDir, "workflow.md")
		require.NoError(t, os.WriteFile(workflowPath, []byte(`---
on: workflow_dispatch
imports:
  - shared.md
---

Run the workflow.
`), 0o644))

		compiler := NewCompiler(WithVersion("dev"))
		require.NoError(t, compiler.CompileWorkflow(workflowPath))
		return compiler.BatchReport().WarningCount
	}

	baseline := compileWithSharedEngine(t, "  id: codex\n")
	withContextWindow := compileWithSharedEngine(t, "  id: codex\n  context-window: 1000000\n")
	assert.Equal(t, baseline+1, withContextWindow, "Imported context-window on an unsupported engine should warn")
}
