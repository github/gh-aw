//go:build !integration

package workflow

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReportedWorkflowToolPermissions(t *testing.T) {
	tests := []struct {
		workflow string
		grants   []string
	}{
		{"daily-graft-intelligence", []string{"shell(graft --help)", "shell(graft --dir=/tmp/gh-aw/graft map:*)", "shell(graft --dir=/tmp/gh-aw/graft ask:*)", "shell(graft --dir=/tmp/gh-aw/graft callers:*)", "shell(graft --dir=/tmp/gh-aw/graft skeleton:*)", "shell(graft --dir=/tmp/gh-aw/graft grep:*)", "shell(cat /tmp/gh-aw/agent/graft-changed-files.txt)", "shell(cat /tmp/gh-aw/agent/graft-recent-activity.txt)"}},
		{"daily-schema-audit-cursor", []string{"shell(find)", "shell(jq)", "shell(sort)", "shell(echo)"}},
		{"daily-regression-audit-kiro", []string{"shell(cd)", "shell(cut)", "shell(jq)"}},
		{"daily-compiler-quality", []string{"shell(cd)", "shell(test)", "shell([)", "shell(awk)"}},
		{"code-scanning-fixer-worker", []string{"shell(cut)", "shell(github:*)", "shell(safeoutputs:*)", "shell(work-queue:*)"}},
		{"tidy", []string{"shell(make:*)", "shell(git status)", "shell(safeoutputs:*)"}},
		{"smoke-copilot-aoai-apikey", []string{"shell", "safeoutputs"}},
		{"smoke-workflow-call", []string{"Bash(git status:*)", "Bash(git branch:*)", "Bash(git remote:*)", "Bash(git log:*)"}},
		{"sighthound-security-scan", nil},
	}

	for _, tt := range tests {
		t.Run(tt.workflow, func(t *testing.T) {
			path := filepath.Join("..", "..", ".github", "workflows", tt.workflow+".md")
			compiler := NewCompiler()
			compiler.SetWorkflowIdentifier(tt.workflow)
			data, err := compiler.ParseWorkflowFile(path)
			require.NoError(t, err)
			switch ResolveEngineID(data) {
			case "claude":
				assert.False(t, data.Tools.BashDisabled)
				allowed := NewClaudeEngine().computeAllowedClaudeToolsStringWithDynamicWorkflows(
					data.Tools.ToMap(), data.SafeOutputs != nil, data.EffectiveTools().Memory.Cache, data.EffectiveTools().Memory.Drive, &data.MCPScripts, &data.Sandbox, false)
				for _, grant := range tt.grants {
					assert.Contains(t, strings.Split(allowed, ","), grant)
				}
			case "copilot":
				assert.False(t, data.Tools.BashDisabled)
				args := NewCopilotEngine().computeCopilotToolArguments(NewMainEngineRun(data))
				for _, grant := range tt.grants {
					assert.Contains(t, args, grant)
				}
				if tt.workflow == "daily-graft-intelligence" {
					assert.NotContains(t, args, "shell(graft:*)")
					assert.NotContains(t, data.Tools.ToMap(), "graft")
				}
				if tt.workflow == "code-scanning-fixer-worker" {
					assert.NotContains(t, args, "shell")
					assert.NotContains(t, args, "shell(node:*)")
					assert.NotContains(t, args, "shell(make:*)")
					assert.NotContains(t, data.Prompt.MarkdownContent, "full bash access")
					require.NotEmpty(t, data.Document.ImportedFiles)
					for _, importedFile := range data.Document.ImportedFiles {
						importedPath := strings.SplitN(importedFile, "#", 2)[0]
						assert.NotEqual(t, "security-analysis-base.md", filepath.Base(importedPath),
							"restricted fixer must not import the full-Bash security prompt: %s", importedFile)
					}
					assert.Contains(t, data.Prompt.MarkdownContent, "Tests not run: test execution is not available in this workflow")
					assert.Contains(t, data.Prompt.MarkdownContent, "Do not call `github get_code_scanning_alert`")
					assert.Contains(t, data.Prompt.MarkdownContent, "work_queue_claim_finish")
					github, ok := data.Tools.ToMap()["github"].(map[string]any)
					require.True(t, ok)
					assert.Contains(t, github["toolsets"], "repos")
					assert.NotContains(t, github["toolsets"], "code_security",
						"the gateway filters code scanning alerts in public repositories; the trusted pre-agent step supplies alert details")
				}
				if tt.workflow == "tidy" {
					assert.NotContains(t, args, "shell(git status:*)")
					assert.NotContains(t, data.Prompt.MarkdownContent, "git status --porcelain")
					assert.Contains(t, data.Prompt.MarkdownContent, "git status` reports a clean working tree")
				}
				if tt.workflow == "smoke-copilot-aoai-apikey" {
					assert.Contains(t, getMCPCLIExcludeFromAgentConfig(workflowEngineSettings(data)), "safeoutputs")
					require.NotNil(t, data.SafeOutputs.UploadArtifact)
					require.NotNil(t, data.SafeOutputs.DispatchWorkflow)
				}
				if tt.workflow == "daily-compiler-quality" {
					assert.NotContains(t, getMCPCLIExcludeFromAgentConfig(workflowEngineSettings(data)), "serena")
					assert.NotContains(t, getMCPCLIExcludeFromAgentConfig(workflowEngineSettings(data)), "safeoutputs")
				}
			case "codex":
				assert.True(t, data.Tools.BashDisabled)
				require.True(t, data.MCPScripts.Enabled())
				assert.NotContains(t, getMCPCLIExcludeFromAgentConfig(workflowEngineSettings(data)), "mcpscripts")
				require.Contains(t, data.MCPScripts.Tools, "read-sighthound-findings")
				require.Contains(t, data.MCPScripts.Tools, "read-sighthound-summary")
				assert.Equal(t, "cat /tmp/gh-aw/agent/sighthound/summary.md", data.MCPScripts.Tools["read-sighthound-summary"].Run)
			default:
				t.Fatalf("unexpected engine: %s", ResolveEngineID(data))
			}
		})
	}
}

func TestSighthoundFindingsReader(t *testing.T) {
	if _, err := exec.LookPath("jq"); err != nil {
		t.Skip("jq is required to exercise the Sighthound findings reader")
	}
	compiler := NewCompiler()
	compiler.SetWorkflowIdentifier("sighthound-security-scan")
	data, err := compiler.ParseWorkflowFile(filepath.Join("..", "..", ".github", "workflows", "sighthound-security-scan.md"))
	require.NoError(t, err)
	command := data.MCPScripts.Tools["read-sighthound-findings"].Run
	const inputPath = "/tmp/gh-aw/agent/sighthound/actionable.json"
	require.Contains(t, command, inputPath)
	command = strings.ReplaceAll(command, inputPath, `"$1"`)

	run := func(t *testing.T, input any) ([]byte, error) {
		t.Helper()
		file := filepath.Join(t.TempDir(), "findings.json")
		content, err := json.Marshal(input)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(file, content, 0600))
		return exec.Command("bash", "-c", command, "reader", file).Output()
	}

	t.Run("large input is ranked and bounded", func(t *testing.T) {
		findings := []map[string]any{
			{"file": "low.go", "severity": "Low", "snippet": strings.Repeat("x", 11*1024*1024)},
			{"file": "high.go", "severity": "High"},
			{"file": "medium.go", "severity": "Medium"},
			{"file": "critical1.go", "severity": "Critical", "description": strings.Repeat("🧪", 3000)},
			{"file": "info.go", "severity": "Info"},
			{"file": "critical2.go", "severity": "critical", "snippet": strings.Repeat("🧪", 3000)},
			{"file": "high2.go", "severity": "HIGH"},
		}
		output, err := run(t, findings)
		require.NoError(t, err)
		require.Less(t, len(output), 100*1024)
		var result []map[string]any
		require.NoError(t, json.Unmarshal(output, &result))
		require.Len(t, result, 5)
		for i, file := range []string{"critical1.go", "critical2.go", "high.go", "high2.go", "medium.go"} {
			assert.Equal(t, file, result[i]["file"])
		}
		description, ok := result[0]["description"].(string)
		require.True(t, ok)
		assert.Len(t, description, 4096)
		assert.True(t, utf8.ValidString(description))
		snippet, ok := result[1]["snippet"].(string)
		require.True(t, ok)
		assert.Len(t, snippet, 2048)
		assert.True(t, utf8.ValidString(snippet))
	})
	t.Run("empty", func(t *testing.T) {
		output, err := run(t, []any{})
		require.NoError(t, err)
		assert.JSONEq(t, "[]", string(output))
	})
	t.Run("unknown severity fails", func(t *testing.T) {
		_, err := run(t, []map[string]any{{"severity": "unexpected"}})
		require.Error(t, err)
	})
}
