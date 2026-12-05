package workflow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStructuralDiffJobConsumers(t *testing.T) {
	for _, tc := range []struct {
		name, engine, tools string
		agent, analysis     bool
	}{
		{"neither", "copilot", "", false, false},
		{"agent only", "copilot", "    languages: [typescript, javascript]\n", true, false},
		{"analysis only", "claude", "    languages: [go, typescript, javascript, yaml]\n    agent: false\n    structural-diffs: true\n", false, true},
		{"both", "copilot", "    languages: [typescript, javascript]\n    structural-diffs: true\n", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "workflow.md")
			source := "---\non: workflow_dispatch\nstrict: false\nengine: " + tc.engine + "\nenv:\n  NODE_OPTIONS: --trace-warnings\n"
			if tc.tools != "" {
				source += "tools:\n  lsp:\n" + tc.tools
			}
			require.NoError(t, os.WriteFile(file, []byte(source+"---\nTest changes.\n"), 0o600))
			c := NewCompiler(WithVersion("dev"))
			require.NoError(t, c.CompileWorkflow(file))
			raw, err := os.ReadFile(stringutil.MarkdownToLockFile(file))
			require.NoError(t, err)
			lock := string(raw)
			agent := extractJobSection(lock, "agent")
			analysis := extractJobSection(lock, structuralDiffsJobName)
			assert.Equal(t, tc.agent, strings.Contains(agent, "Install TypeScript LSP dependencies"))
			if !tc.analysis {
				assert.NotContains(t, lock, "Capture structural diff snapshots")
				assert.Empty(t, analysis)
				return
			}
			assert.Contains(t, agent, "Upload structural diff snapshots")
			assert.Contains(t, agent, "steps.capture_structural_snapshots.outcome == 'success' && steps.redact_secrets.outcome == 'success'")
			assert.Contains(t, agent, "          retention-days: 1\n")
			assert.Contains(t, analysis, "runs-on: ubuntu-24.04")
			assert.Contains(t, analysis, "NODE_OPTIONS: ''")
			assert.Contains(t, analysis, structuralAnalysisImage)
			assert.Less(t, strings.Index(analysis, "Install TypeScript LSP dependencies"), strings.Index(analysis, "Download structural diff snapshots"))
			assert.NotContains(t, analysis, "id-token: write")
			assert.NotContains(t, analysis, "lspServers")
			assert.Contains(t, extractJobSection(lock, "conclusion"), structuralDiffsJobName)
		})
	}
}

func TestStructuralDiffJobExcludesAgentPHPServer(t *testing.T) {
	file := filepath.Join(t.TempDir(), "workflow.md")
	const source = `---
on: workflow_dispatch
permissions:
  contents: read
engine: copilot
tools:
  lsp:
    languages: [yaml]
    structural-diffs: true
    servers:
      php:
        command: custom-php-server
        args: ["--stdio"]
        fileExtensions:
          ".php": php
          ".phtml": php
---
Inspect the code.
`
	require.NoError(t, os.WriteFile(file, []byte(source), 0o600))
	require.NoError(t, NewCompiler(WithVersion("dev")).CompileWorkflow(file))
	raw, err := os.ReadFile(stringutil.MarkdownToLockFile(file))
	require.NoError(t, err)

	agent := extractJobSection(string(raw), "agent")
	require.NotContains(t, agent, "intelephense")
	require.Contains(t, agent, `"php":{"command":"custom-php-server","args":["--stdio"],"fileExtensions":{".php":"php",".phtml":"php"}}`)

	analysis := extractJobSection(string(raw), structuralDiffsJobName)
	require.Contains(t, analysis, "Install YAML LSP dependencies")
	require.NotContains(t, analysis, "intelephense")
	require.NotContains(t, analysis, "custom-php-server")
	for _, job := range []string{agent, analysis} {
		require.Regexp(t, `GH_AW_LSP_LANGUAGES: [^\n]*\.yaml`, job)
		require.NotRegexp(t, `GH_AW_LSP_LANGUAGES: [^\n]*\.(php|phtml)`, job)
	}
}
