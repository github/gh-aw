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

func TestMarkdownLSPCompilerProvisioning(t *testing.T) {
	for _, tc := range []struct {
		name, engine, settings string
		native, analysis       bool
	}{
		{"native only", "copilot", "", true, false},
		{"analysis only", "claude", "    agent: false\n    structural-diffs: true\n", false, true},
		{"both", "copilot", "    structural-diffs: true\n", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "workflow.md")
			source := "---\non: workflow_dispatch\nstrict: false\nengine: " + tc.engine +
				"\ntools:\n  lsp:\n    languages: [markdown]\n" + tc.settings + "---\nInspect Markdown.\n"
			require.NoError(t, os.WriteFile(file, []byte(source), 0o600))
			require.NoError(t, NewCompiler(WithVersion("dev")).CompileWorkflow(file))
			contents, err := os.ReadFile(stringutil.MarkdownToLockFile(file))
			require.NoError(t, err)
			agent := extractJobSection(string(contents), "agent")
			analysis := extractJobSection(string(contents), structuralDiffsJobName)
			const step = "- name: Install Markdown LSP dependencies"
			const native = `"markdown":{"command":"marksman","args":["server"],"fileExtensions":{".markdown":"markdown",".md":"markdown"}}`
			assert.Equal(t, tc.native, strings.Contains(agent, step))
			assert.Equal(t, tc.native, strings.Contains(agent, native))
			if tc.native {
				assert.Less(t, strings.Index(agent, step), strings.Index(agent, native))
				assert.Contains(t, agent, "${RUNNER_TEMP}/gh-aw/engine-cli/markdown-lsp/bin:$PATH")
			}
			if tc.analysis {
				assert.Less(t, strings.Index(analysis, step), strings.Index(analysis, "Download structural diff snapshots"))
				assert.Contains(t, analysis, `"${RUNNER_TEMP}/gh-aw/lsp-analysis/bin/marksman"`)
				for _, ext := range []string{".markdown", ".md"} {
					selector := `{\"extension\":\"` + ext + `\",\"languageId\":\"markdown\",\"command\":\"/tools/bin/marksman\",\"args\":[\"server\"]}`
					assert.Contains(t, agent, selector, "capture should select %s", ext)
					assert.Contains(t, analysis, selector, "analysis should select %s", ext)
				}
			} else {
				assert.Empty(t, analysis)
			}
			for _, job := range []string{agent, analysis} {
				if strings.Contains(job, step) {
					assert.Equal(t, 1, strings.Count(job, step))
					require.Contains(t, job, "marksman/releases/download/2026-02-08/$asset")
					verify := strings.Index(job, `if [[ "${actual%% *}" != "$digest" ]]; then`)
					require.NotEqual(t, -1, verify)
					assert.Less(t, verify, strings.Index(job, `install -m 0755 "$download"`))
				}
			}
		})
	}
}
