//go:build !integration

package workflow

import (
	"bytes"
	"io"
	"os"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/modelpolicy"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWarnUnknownConfiguredModels(t *testing.T) {
	// This test redirects the process-wide stderr stream and cannot run in parallel.
	compiler := NewCompiler()
	compiler.configuredModelValidator = func(data *WorkflowData) []string {
		assert.Equal(t, "test", data.WorkflowID)
		return []string{"Model missing was not found in the active model inventory"}
	}

	oldStderr := os.Stderr
	reader, writer, err := os.Pipe()
	require.NoError(t, err)
	os.Stderr = writer
	defer func() {
		os.Stderr = oldStderr
	}()

	compiler.warnUnknownConfiguredModels(&WorkflowData{WorkflowID: "test"}, "test.md")
	require.NoError(t, writer.Close())
	output, err := io.ReadAll(reader)
	require.NoError(t, err)

	assert.Equal(t, 1, compiler.BatchReport().WarningCount)
	assert.Contains(t, string(bytes.TrimSpace(output)), "test.md: warning: Model missing")
}

func TestWarnUnknownConfiguredModelsWithoutInventory(t *testing.T) {
	t.Parallel()

	compiler := NewCompiler()
	compiler.warnUnknownConfiguredModels(&WorkflowData{}, "test.md")
	assert.Zero(t, compiler.BatchReport().WarningCount)
}

func TestWarnCopilotIntegrationModelAvailability(t *testing.T) {
	for _, tt := range []struct {
		name        string
		model       string
		engine      string
		env         map[string]string
		wantWarning bool
	}{
		{name: "Gemini", model: "gemini-3.8-flash", engine: "copilot", wantWarning: true},
		{name: "provider qualified with effort", model: "copilot/gemini-3.8-flash?effort=high", engine: "copilot", wantWarning: true},
		{name: "github-copilot prefix", model: "github-copilot/gemini-3.7-flash", engine: "copilot", wantWarning: true},
		{name: "engine-name meta-alias", model: "gemini", engine: "copilot"},
		{name: "engine-name meta-alias with effort", model: "gemini?effort=high", engine: "copilot"},
		{name: "runtime model", model: "${{ inputs.model }}", engine: "copilot"},
		{name: "other engine", model: "gemini-3.8-flash", engine: "pi"},
		{name: "Google provider", model: "google/gemini-3.8-flash", engine: "copilot"},
		{name: "explicit BYOK", model: "gemini-3.8-flash", engine: "copilot", env: map[string]string{"COPILOT_PROVIDER_BASE_URL": "https://example.com/v1"}},
		{name: "other model", model: "claude-sonnet-5", engine: "copilot"},
		{name: "no model", engine: "copilot"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			compiler := NewCompiler()
			oldStderr := os.Stderr
			reader, writer, err := os.Pipe()
			require.NoError(t, err)
			os.Stderr = writer
			defer func() { os.Stderr = oldStderr }()
			compiler.warnCopilotIntegrationModelAvailability(&WorkflowData{
				Model:        tt.model,
				EngineConfig: &EngineConfig{ID: tt.engine, Env: tt.env},
			}, "test.md")
			require.NoError(t, writer.Close())
			output, err := io.ReadAll(reader)
			require.NoError(t, err)
			if tt.wantWarning {
				assert.Equal(t, 1, compiler.BatchReport().WarningCount)
				assert.Contains(t, string(output), "agentic-workflows integration")
				assert.Contains(t, string(output), "available to the agentic-workflows integration")
			} else {
				assert.Zero(t, compiler.BatchReport().WarningCount)
				assert.Empty(t, output)
			}
		})
	}
}

func TestWarnCodexCopilotModelCompatibility(t *testing.T) {
	type testCase struct {
		name        string
		data        *WorkflowData
		wantWarning bool
	}
	tests := []testCase{
		{
			name: "general-purpose Copilot model",
			data: &WorkflowData{
				Model:        "copilot/mai-code-1.1-flash",
				EngineConfig: &EngineConfig{ID: "codex"},
			},
			wantWarning: true,
		},
		{
			name: "Copilot auto model",
			data: &WorkflowData{
				Model:        "copilot/auto",
				EngineConfig: &EngineConfig{ID: "codex"},
			},
		},
		{
			name: "bare auto with GitHub provider",
			data: &WorkflowData{
				Model:        "auto",
				EngineConfig: &EngineConfig{ID: "codex", LLMProvider: LLMProviderGitHub},
			},
		},
		{
			name: "explicit GitHub provider",
			data: &WorkflowData{
				Model: "gpt-5.4",
				EngineConfig: &EngineConfig{
					ID:          "codex",
					LLMProvider: LLMProviderGitHub,
				},
			},
			wantWarning: true,
		},
		{
			name: "Codex Copilot model",
			data: &WorkflowData{
				Model:        "copilot/gpt-5.3-codex?effort=high",
				EngineConfig: &EngineConfig{ID: "codex"},
			},
		},
		{
			name: "unknown GPT Copilot model",
			data: &WorkflowData{
				Model:        "copilot/gpt-6-unknown",
				EngineConfig: &EngineConfig{ID: "codex"},
			},
			wantWarning: true,
		},
		{
			name: "explicit GitHub provider with a modern Codex model",
			data: &WorkflowData{
				Model: "gpt-6-sol",
				EngineConfig: &EngineConfig{
					ID:          "codex",
					LLMProvider: LLMProviderGitHub,
				},
			},
		},
		{
			name: "modern Codex model with normalized prefix and effort",
			data: &WorkflowData{
				Model:        " Copilot/GPT-6.1-SOL?effort=high ",
				EngineConfig: &EngineConfig{ID: "codex"},
			},
		},
		{
			name: "runtime expression",
			data: &WorkflowData{
				Model:        "copilot/${{ inputs.model }}",
				EngineConfig: &EngineConfig{ID: "codex"},
			},
		},
		{
			name: "OpenAI model",
			data: &WorkflowData{
				Model:        "openai/gpt-5.4",
				EngineConfig: &EngineConfig{ID: "codex"},
			},
		},
		{
			name: "Copilot engine",
			data: &WorkflowData{
				Model:        "copilot/mai-code-1.1-flash",
				EngineConfig: &EngineConfig{ID: "copilot"},
			},
		},
	}

	for _, model := range []string{
		"gpt-6.1-sol", "gpt-6-sol", "gpt-6-luna", "gpt-6-astra",
		"gpt-5.6-sol", "gpt-5.6-terra", "gpt-5.6-luna",
	} {
		tests = append(tests, testCase{
			name: "modern Codex Copilot model " + model,
			data: &WorkflowData{
				Model:        "copilot/" + model,
				EngineConfig: &EngineConfig{ID: "codex"},
			},
		})
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			compiler := NewCompiler()
			oldStderr := os.Stderr
			reader, writer, err := os.Pipe()
			require.NoError(t, err)
			os.Stderr = writer
			defer func() {
				os.Stderr = oldStderr
			}()

			compiler.warnCodexCopilotModelCompatibility(tt.data, "test.md")
			require.NoError(t, writer.Close())
			output, err := io.ReadAll(reader)
			require.NoError(t, err)

			if tt.wantWarning {
				assert.Equal(t, 1, compiler.BatchReport().WarningCount)
				assert.Contains(t, string(output), "Select a supported Codex model such as copilot/gpt-6.1-sol")
			} else {
				assert.Zero(t, compiler.BatchReport().WarningCount)
				assert.Empty(t, output)
			}
		})
	}
}

func TestWarnsWhenEngineCannotResolveAlias(t *testing.T) {
	builtins := BuiltinModelAliases()
	shadowedAuto := BuiltinModelAliases()
	shadowedAuto["auto"] = []string{"copilot/claude-haiku-5.5"}
	for _, tt := range []struct {
		name            string
		engine          string
		model           string
		aliases         map[string][]string
		catalogOff      bool
		firewallVersion string
		wantWarning     bool
	}{
		{name: "gemini small", engine: "gemini", model: "small", wantWarning: true},
		{name: "gemini google/small", engine: "gemini", model: "google/small?effort=high", wantWarning: true},
		{name: "aider opus", engine: "aider", model: "opus", wantWarning: true},
		{name: "aider copilot/auto opted in", engine: "aider", model: "copilot/auto"},
		{name: "aider copilot/auto?effort=high opted in", engine: "aider", model: "copilot/auto?effort=high"},
		{name: "aider copilot/auto older AWF", engine: "aider", model: "copilot/auto", firewallVersion: "v0.29.21", wantWarning: true},
		{name: "aider openai/auto not opted in", engine: "aider", model: "openai/auto", wantWarning: true},
		{name: "aider shadowed models.auto", engine: "aider", model: "copilot/auto", aliases: shadowedAuto, wantWarning: true},
		{name: "aider copilot/auto catalog off", engine: "aider", model: "copilot/auto", catalogOff: true, wantWarning: true},
		{name: "goose opus", engine: "goose", model: "opus", wantWarning: true},
		{name: "goose copilot/auto opted in", engine: "goose", model: "copilot/auto"},
		{name: "goose copilot/auto older AWF", engine: "goose", model: "copilot/auto", firewallVersion: "v0.29.21", wantWarning: true},
		{name: "goose openai/auto not opted in", engine: "goose", model: "openai/auto", wantWarning: true},
		{name: "goose shadowed models.auto", engine: "goose", model: "copilot/auto", aliases: shadowedAuto, wantWarning: true},
		{name: "goose copilot/auto catalog off", engine: "goose", model: "copilot/auto", catalogOff: true, wantWarning: true},
		{name: "crush opus", engine: "crush", model: "opus", wantWarning: true},
		{name: "crush copilot/auto opted in", engine: "crush", model: "copilot/auto"},
		{name: "crush copilot/auto?effort=high opted in", engine: "crush", model: "copilot/auto?effort=high"},
		{name: "crush copilot/auto older AWF", engine: "crush", model: "copilot/auto", firewallVersion: "v0.29.21", wantWarning: true},
		{name: "crush openai/auto not opted in", engine: "crush", model: "openai/auto", wantWarning: true},
		{name: "crush shadowed models.auto", engine: "crush", model: "copilot/auto", aliases: shadowedAuto, wantWarning: true},
		{name: "crush copilot/auto catalog off", engine: "crush", model: "copilot/auto", catalogOff: true, wantWarning: true},
		{name: "deepseek-harness copilot/auto opted in", engine: "deepseek-harness", model: "copilot/auto"},
		{name: "deepseek-harness copilot/auto?effort=high opted in", engine: "deepseek-harness", model: "copilot/auto?effort=high"},
		{name: "deepseek-harness copilot/auto older AWF", engine: "deepseek-harness", model: "copilot/auto", firewallVersion: "v0.29.21", wantWarning: true},
		{name: "deepseek-harness openai/auto not opted in", engine: "deepseek-harness", model: "openai/auto", wantWarning: true},
		{name: "opencode opus", engine: "opencode", model: "opus", wantWarning: true},
		{name: "opencode copilot/auto opted in", engine: "opencode", model: "copilot/auto"},
		{name: "opencode copilot/auto?effort=high opted in", engine: "opencode", model: "copilot/auto?effort=high"},
		{name: "opencode copilot/auto older AWF", engine: "opencode", model: "copilot/auto", firewallVersion: "v0.29.21", wantWarning: true},
		{name: "opencode openai/auto not opted in", engine: "opencode", model: "openai/auto", wantWarning: true},
		{name: "opencode shadowed models.auto", engine: "opencode", model: "copilot/auto", aliases: shadowedAuto, wantWarning: true},
		{name: "opencode copilot/auto catalog off", engine: "opencode", model: "copilot/auto", catalogOff: true, wantWarning: true},
		{name: "gemini exact", engine: "gemini", model: "gemini-3.8-flash-exact"},
		{name: "gemini expr", engine: "gemini", model: "${{ inputs.model }}"},
		{name: "copilot opus", engine: "copilot", model: "opus"},
		{name: "claude copilot/opus", engine: "claude", model: "copilot/opus"},
		{name: "codex copilot/gpt-5.6", engine: "codex", model: "copilot/gpt-5.6"},
		{name: "pi copilot/opus", engine: "pi", model: "copilot/opus"},
		{name: "agy small", engine: "agy", model: "small"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			compiler := NewCompiler()
			oldStderr := os.Stderr
			reader, writer, err := os.Pipe()
			require.NoError(t, err)
			os.Stderr = writer
			defer func() { os.Stderr = oldStderr }()
			aliases := tt.aliases
			if aliases == nil {
				aliases = builtins
			}
			var network NetworkPermissions
			if tt.firewallVersion != "" {
				network = NetworkPermissions{Firewall: &FirewallConfig{Enabled: true, Version: tt.firewallVersion}}
			}
			compiler.warnEngineCannotResolveModelAlias(&WorkflowData{
				Model:        tt.model,
				EngineConfig: &EngineConfig{ID: tt.engine, ModelCatalogDisabled: tt.catalogOff},
				Slices:       FeatureSlices{Network: network, ModelPolicy: modelpolicy.Resolved{Aliases: aliases}},
			}, "test.md")
			require.NoError(t, writer.Close())
			output, err := io.ReadAll(reader)
			require.NoError(t, err)
			if tt.wantWarning {
				assert.Equal(t, 1, compiler.BatchReport().WarningCount)
				assert.Contains(t, string(output), `engine "`+tt.engine+`" does not resolve gh-aw model aliases`)
				assert.Contains(t, string(output), `uses alias "`)
			} else {
				assert.Zero(t, compiler.BatchReport().WarningCount)
				assert.Empty(t, output)
			}
		})
	}
}
