//go:build !integration

package workflow

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCopilotCLIBashWildcardWarnings(t *testing.T) {
	tests := []struct {
		name   string
		engine string
		bash   string
		warn   []string
	}{
		{
			name:   "Copilot CLI reports each unsupported pattern",
			engine: "engine: copilot",
			bash:   `["node scripts/x.mjs run:*", "node scripts/x.mjs:*", "node --test:*", "npm run test:file:*"]`,
			warn:   []string{"node scripts/x.mjs run:*", "node scripts/x.mjs:*", "node --test:*", "npm run test:file:*"},
		},
		{
			name: "default engine is Copilot CLI",
			bash: `["node --test:*"]`,
			warn: []string{"node --test:*"},
		},
		{
			name:   "supported wildcard and explicit command forms",
			engine: "engine: copilot",
			bash:   `["node:*", "git status:*", "npm test:*", "node scripts/x.mjs run foo", "node --test test/a.test.mjs"]`,
		},
		{
			name:   "first-level subcommand recognition is not verified",
			engine: "engine: copilot",
			bash:   `["npm frobnicate:*"]`,
		},
		{
			name:   "unrestricted Bash",
			engine: "engine: copilot",
			bash:   `[":*", "node --test:*"]`,
		},
		{
			name:   "Copilot SDK uses its own matcher",
			engine: "engine:\n  id: copilot\n  copilot-sdk: true",
			bash:   `["node --test:*"]`,
		},
		{
			name:   "another engine",
			engine: "engine: claude",
			bash:   `["node --test:*"]`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			compiler := NewCompiler()
			var diagnostics bytes.Buffer
			compiler.report.Writer = &diagnostics
			content := "---\non: push\nstrict: true\n" + tt.engine + "\ntools:\n  bash: " + tt.bash + "\n---\nTest shell permissions.\n"
			_, err := compiler.ParseWorkflowString(content, "bash-wildcards.md")
			require.NoError(t, err)

			const message = "tools.bash pattern"
			require.Equal(t, len(tt.warn), bytes.Count(diagnostics.Bytes(), []byte(message)), diagnostics.String())
			for _, pattern := range tt.warn {
				assert.Contains(t, diagnostics.String(), message+` "`+pattern+`"`)
			}
			if len(tt.warn) > 0 {
				assert.Contains(t, diagnostics.String(), "The compiler does not verify subcommand recognition")
			}
		})
	}
}

func TestCopilotCLIBashWildcardWarningsImportedEngine(t *testing.T) {
	for _, tt := range []struct {
		name string
		sdk  string
		warn bool
	}{
		{name: "SDK", sdk: "true"},
		{name: "CLI", sdk: "false", warn: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			shared := "---\nengine:\n  id: copilot\n  copilot-sdk: " + tt.sdk + "\n---\n"
			require.NoError(t, os.WriteFile(filepath.Join(dir, "shared.md"), []byte(shared), 0o600))
			content := "---\non: push\nstrict: true\nimports: [shared.md]\ntools:\n  bash: [\"node --test:*\"]\n---\nTest shell permissions.\n"
			compiler := NewCompiler()
			var diagnostics bytes.Buffer
			compiler.report.Writer = &diagnostics
			_, err := compiler.ParseWorkflowString(content, filepath.Join(dir, "main.md"))
			require.NoError(t, err)
			assert.Equal(t, tt.warn, bytes.Contains(diagnostics.Bytes(), []byte("tools.bash pattern")), diagnostics.String())
		})
	}
}

func TestValidateBashCommandAllowlistSupport(t *testing.T) {
	tests := []struct {
		name        string
		engineID    string
		tools       map[string]any
		shouldError bool
		errorMsg    string
	}{
		// Codex engine - restricted allowlist should error
		{
			name:        "codex with restricted bash allowlist should error",
			engineID:    "codex",
			tools:       map[string]any{"bash": []any{"git", "npm"}},
			shouldError: true,
			errorMsg:    "does not support bash command allow-listing",
		},
		{
			name:        "codex with single command allowlist should error",
			engineID:    "codex",
			tools:       map[string]any{"bash": []any{"git"}},
			shouldError: true,
			errorMsg:    "does not support bash command allow-listing",
		},
		// Codex engine - full refusal (bash: false, bash: []) is supported via BashDisable
		// (features.shell_tool=false), even though per-command allowlisting is not.
		{
			name:        "codex with bash: false should succeed",
			engineID:    "codex",
			tools:       map[string]any{"bash": false},
			shouldError: false,
		},
		{
			name:        "codex with empty bash list should succeed",
			engineID:    "codex",
			tools:       map[string]any{"bash": []any{}},
			shouldError: false,
		},
		// Codex engine - wildcard or absent should succeed
		{
			name:        "codex with wildcard bash should succeed",
			engineID:    "codex",
			tools:       map[string]any{"bash": []any{"*"}},
			shouldError: false,
		},
		{
			name:        "codex with namespace wildcard bash should succeed",
			engineID:    "codex",
			tools:       map[string]any{"bash": []any{":*"}},
			shouldError: false,
		},
		{
			name:        "codex with bash: true should succeed",
			engineID:    "codex",
			tools:       map[string]any{"bash": true},
			shouldError: false,
		},
		{
			name:        "codex with no bash should succeed",
			engineID:    "codex",
			tools:       map[string]any{"github": nil},
			shouldError: false,
		},
		{
			name:        "codex with nil tools should succeed",
			engineID:    "codex",
			tools:       nil,
			shouldError: false,
		},
		// Engines that support bash allowlists - restricted should succeed
		{
			name:        "claude with restricted bash allowlist should succeed",
			engineID:    "claude",
			tools:       map[string]any{"bash": []any{"git", "npm"}},
			shouldError: false,
		},
		{
			name:        "copilot with restricted bash allowlist should succeed",
			engineID:    "copilot",
			tools:       map[string]any{"bash": []any{"git"}},
			shouldError: false,
		},
		{
			name:        "gemini with restricted bash allowlist should succeed",
			engineID:    "gemini",
			tools:       map[string]any{"bash": []any{"make", "go"}},
			shouldError: false,
		},
		// Engines that support bash allowlists - deny configs should succeed (engine enforces them)
		{
			name:        "claude with bash: false should succeed",
			engineID:    "claude",
			tools:       map[string]any{"bash": false},
			shouldError: false,
		},
		{
			name:        "copilot with empty bash list should succeed",
			engineID:    "copilot",
			tools:       map[string]any{"bash": []any{}},
			shouldError: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			registry := GetGlobalEngineRegistry()
			engine, err := registry.GetEngine(tt.engineID)
			require.NoError(t, err, "failed to get engine %q", tt.engineID)

			compiler := NewCompiler()
			err = compiler.validateBashCommandAllowlistSupport(NewTools(tt.tools), engine)

			if tt.shouldError {
				require.Error(t, err)
				if tt.errorMsg != "" {
					assert.Contains(t, err.Error(), tt.errorMsg)
				}
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

func TestEngineBashCommandAllowlistCapability(t *testing.T) {
	tests := []struct {
		engineID  string
		supported bool
	}{
		{"claude", true},
		{"copilot", true},
		{"gemini", true},
		{"codex", false},
	}

	for _, tt := range tests {
		t.Run(tt.engineID, func(t *testing.T) {
			registry := GetGlobalEngineRegistry()
			engine, err := registry.GetEngine(tt.engineID)
			require.NoError(t, err)

			got := engine.GetCapabilities().BashCommandAllowlist
			assert.Equal(t, tt.supported, got,
				"engine %q BashCommandAllowlist capability mismatch", tt.engineID)
		})
	}
}

func TestEngineBashDisableCapability(t *testing.T) {
	tests := []struct {
		engineID  string
		supported bool
	}{
		{"claude", true},
		{"copilot", false},
		{"gemini", false},
		{"codex", true},
	}

	for _, tt := range tests {
		t.Run(tt.engineID, func(t *testing.T) {
			registry := GetGlobalEngineRegistry()
			engine, err := registry.GetEngine(tt.engineID)
			require.NoError(t, err)

			got := engine.GetCapabilities().BashDisable
			assert.Equal(t, tt.supported, got,
				"engine %q BashDisable capability mismatch", tt.engineID)
		})
	}
}
