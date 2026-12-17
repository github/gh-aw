package workflow

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/nodejs"
	"github.com/github/gh-aw/pkg/nodejs/nodejstest"
	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/workflow/feature/lsp"
	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStructuralDiffJobEligibility(t *testing.T) {
	data := &WorkflowData{
		Tools:       &ToolsConfig{LSP: lsp.Resolved{StructuralDiffs: true}},
		SafeOutputs: &SafeOutputsConfig{},
	}
	const message = "structural diff capture requires a workflow with activation and unified-session publication"
	require.EqualError(t, newJobBuilderCompiler().addStructuralDiffJob(NewJobManager(), data, false), message)

	jobs := NewJobManager()
	require.NoError(t, newJobBuilderCompiler().addStructuralDiffJob(jobs, data, true))
	job, ok := jobs.GetJob(structuralDiffsJobName)
	require.True(t, ok)
	assert.Equal(t, []string{"activation", "agent"}, job.Needs)
	assert.Equal(t, "always() && !cancelled() && needs.agent.result != 'skipped' && needs.agent.result != 'cancelled'", job.If)

	data.Tools.WorkQueue.Config.Enabled = true
	data.Tools.WorkQueue.Config.Worker = true
	require.EqualError(t, newJobBuilderCompiler().addStructuralDiffJob(NewJobManager(), data, true), message)
}

func TestStructuralDiffJobConsumers(t *testing.T) {
	for _, tc := range []struct {
		name, engine, tools string
		agent, analysis     bool
	}{
		{"neither", "copilot", "", false, false},
		{"agent only", "copilot", "    languages: [typescript, javascript]\n", true, false},
		{"analysis only", "claude", "    languages: [go, typescript, javascript, yaml]\n    agent: false\n    structural-diffs: true\n", false, true},
		{"empty filter config", "claude", "    languages: [typescript]\n    agent: false\n    structural-diff: {includes: [], excludes: []}\n", false, true},
		{"both", "copilot", "    languages: [typescript, javascript]\n    structural-diffs: true\n    servers:\n      java:\n        command: gh-aw-jdtls\n        fileExtensions:\n          '.java': java\n", true, true},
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
			assert.NotContains(t, lock, "GH_AW_LSP_DIFF_FILES")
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
			assert.Contains(t, analysis, isolatedLSPImage)
			assert.Less(t, strings.Index(analysis, "Install TypeScript LSP dependencies"), strings.Index(analysis, "Download structural diff snapshots"))
			assert.NotContains(t, analysis, "id-token: write")
			assert.NotContains(t, analysis, "lspServers")
			if tc.name == "both" {
				assert.Contains(t, agent, "Install Java LSP dependencies")
				assert.NotContains(t, analysis, "Install Java LSP dependencies")
				assert.NotContains(t, analysis, `"extension":".java"`)
			}
			assert.Contains(t, extractJobSection(lock, "conclusion"), structuralDiffsJobName)
		})
	}
}

func TestStructuralDiffFileFilters(t *testing.T) {
	workflow := `---
on: workflow_dispatch
strict: false
engine: copilot
tools:
  lsp:
    languages: [typescript]
    mcp: true
    structural-diff:
      includes: ['src/**/*.ts', 'other dir/index.ts']
      excludes: ['**/*.generated.ts']
---
Test structural capture.
`
	file := filepath.Join(t.TempDir(), "workflow.md")
	require.NoError(t, os.WriteFile(file, []byte(workflow), 0o600))
	require.NoError(t, NewCompiler(WithVersion("dev")).CompileWorkflow(file))
	raw, err := os.ReadFile(stringutil.MarkdownToLockFile(file))
	require.NoError(t, err)
	lock := string(raw)
	agent := extractJobSection(lock, "agent")
	const envKey = "GH_AW_LSP_DIFF_FILES"
	assert.Equal(t, 2, strings.Count(lock, envKey+":"))
	for _, phase := range []string{"before", "after"} {
		start := strings.Index(agent, "      - name: Capture structural diff snapshots ("+phase+")\n")
		require.NotEqual(t, -1, start)
		step, _, _ := strings.Cut(agent[start+1:], "\n      - ")
		_, env, ok := strings.Cut(step, envKey+": ")
		require.True(t, ok)
		line, _, _ := strings.Cut(env, "\n")
		value, err := strconv.Unquote(line)
		require.NoError(t, err)
		assert.JSONEq(t, `{"includes":["src/**/*.ts","other dir/index.ts"],"excludes":["**/*.generated.ts"]}`, value)
		assert.Contains(t, step, "filters: JSON.parse(process.env."+envKey+")")
	}
}

func TestStructuralDiffCrossRunFingerprints(t *testing.T) {
	for _, tc := range []struct {
		name, options string
		enabled       bool
	}{
		{"omitted", "structural-diffs: true", false},
		{"false", "structural-diff: {cross-run-fingerprints: false}", false},
		{"true", "structural-diff: {cross-run-fingerprints: true, includes: ['src/**']}", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lock, err := compileLSPMCPFixture(t, "---\non: workflow_dispatch\nstrict: false\ntools:\n  lsp:\n    languages: [typescript]\n    agent: false\n    "+tc.options+"\n---\nTest fingerprints.\n")
			require.NoError(t, err)
			analysis := extractJobSection(lock, structuralDiffsJobName)
			assert.Contains(t, analysis, "Analyze structural changes offline")
			assert.Equal(t, tc.enabled, strings.Contains(analysis, `/lsp_structural_analysis.cjs" --cross-run-fingerprints`))
			assert.Equal(t, tc.enabled, strings.Contains(extractJobSection(lock, "conclusion"), "crossRunFingerprints: true"))
			assert.NotContains(t, extractJobSection(lock, "agent"), "cross-run-fingerprints")
		})
	}
}

func TestStructuralDiffFileFilterValidation(t *testing.T) {
	for _, tc := range []struct {
		name, pattern, reason string
	}{
		{"absolute", "/src/**/*.ts", "checkout-relative"},
		{"parent traversal", "src/../*.ts", "checkout-relative"},
		{"repeated separator", "src//generated/*.ts", "checkout-relative"},
		{"windows", `C:\src\*.ts`, "unsupported"},
		{"negation", "!**/*.ts", "unsupported"},
		{"character class", "src/[ab].ts", "unsupported"},
		{"pathspec magic", ":(literal)src/*.ts", "unsupported"},
		{"expression", "${{ inputs.pattern }}", "unsupported"},
		{"malformed globstar", "src/**.ts", "whole path segment"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "workflow.md")
			source := fmt.Sprintf("---\non: workflow_dispatch\nstrict: false\ntools:\n  lsp:\n    languages: [typescript]\n    structural-diff:\n      excludes: [%q]\n---\nTest filters.\n", tc.pattern)
			require.NoError(t, os.WriteFile(file, []byte(source), 0o600))
			err := NewCompiler(WithVersion("dev")).CompileWorkflow(file)
			require.ErrorContains(t, err, tc.reason)
			assert.ErrorContains(t, err, "tools.lsp.structural-diff.excludes[0]")
		})
	}
	t.Run("rejects explicitly disabled capture", func(t *testing.T) {
		_, err := compileLSPMCPFixture(t, "---\non: workflow_dispatch\nstrict: false\ntools:\n  lsp:\n    languages: [typescript]\n    structural-diffs: false\n    structural-diff: {excludes: ['**/*.generated.ts']}\n---\nTest filters.\n")
		require.ErrorContains(t, err, "explicitly disabled by structural-diffs: false")
	})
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

func TestStructuralDiffRejectsBash(t *testing.T) {
	_, err := compileLSPMCPFixture(t, `---
on: workflow_dispatch
strict: false
engine: claude
tools:
  lsp:
    languages: [bash]
    agent: false
    structural-diffs: true
---
Review shell changes.
`)
	require.ErrorContains(t, err, `unknown language "bash"`)
}

func TestCustomBashLSPDoesNotInstallBuiltIn(t *testing.T) {
	lock, err := compileLSPMCPFixture(t, `---
on: workflow_dispatch
strict: false
engine: copilot
tools:
  lsp:
    servers:
      bash:
        command: custom-shell-server
        fileExtensions:
          ".sh": shellscript
---
Review shell changes.
`)
	require.NoError(t, err)
	agent := extractJobSection(lock, "agent")
	require.Contains(t, agent, `"bash":{"command":"custom-shell-server","fileExtensions":{".sh":"shellscript"}}`)
	require.NotContains(t, agent, "Install Bash LSP dependencies")
	require.NotContains(t, agent, "bash-language-server")
}

func TestPythonStructuralDiffJob(t *testing.T) {
	file := filepath.Join(t.TempDir(), "workflow.md")
	const source = `---
on: workflow_dispatch
engine: copilot
tools:
  lsp:
    languages: [python]
    structural-diffs: true
    servers:
      python:
        command: custom-python-server
        args: ["--project-config"]
        version: "1.1.398"
        fileExtensions:
          ".py": python
---
Inspect Python changes.
`
	require.NoError(t, os.WriteFile(file, []byte(source), 0o600))
	require.NoError(t, NewCompiler(WithVersion("dev")).CompileWorkflow(file))
	raw, err := os.ReadFile(stringutil.MarkdownToLockFile(file))
	require.NoError(t, err)
	agent := extractJobSection(string(raw), "agent")
	analysis := extractJobSection(string(raw), structuralDiffsJobName)
	require.Contains(t, agent, `npm install -g pyright@1.1.398`)
	require.Contains(t, agent, `"command":"custom-python-server"`)
	require.Contains(t, analysis, `npm install -g --prefix "${RUNNER_TEMP}/gh-aw/lsp-analysis" --omit=optional pyright@1.1.399`)
	require.Contains(t, analysis, "NPM_CONFIG_IGNORE_SCRIPTS: 'true'")
	require.Contains(t, analysis, "package-manager-cache: false")
	require.Contains(t, analysis, "persist-credentials: false")
	require.Less(t, strings.Index(analysis, "Install Python LSP dependencies"), strings.Index(analysis, "Download structural diff snapshots"))
	_, value, ok := strings.Cut(analysis, "GH_AW_LSP_LANGUAGES: ")
	require.True(t, ok)
	quoted, _, _ := strings.Cut(value, "\n")
	languages, err := strconv.Unquote(quoted)
	require.NoError(t, err)
	require.JSONEq(t, `[
		{"extension":".py","languageId":"python","command":"/usr/bin/env","args":["PATH=/nonexistent","/usr/local/bin/node","/tools/bin/pyright-langserver","--stdio"]},
		{"extension":".pyi","languageId":"python","command":"/usr/bin/env","args":["PATH=/nonexistent","/usr/local/bin/node","/tools/bin/pyright-langserver","--stdio"]}
	]`, languages)
	require.NotContains(t, analysis, "--project-config")
	require.NotContains(t, analysis, "1.1.398")
}

func TestCSharpStructuralDiffJob(t *testing.T) {
	file := filepath.Join(t.TempDir(), "workflow.md")
	const source = `---
on: workflow_dispatch
engine: copilot
tools:
  lsp:
    languages: [csharp, typescript]
    structural-diffs: true
---
Inspect C# changes.
`
	require.NoError(t, os.WriteFile(file, []byte(source), 0o600))
	require.NoError(t, NewCompiler(WithVersion("dev")).CompileWorkflow(file))
	raw, err := os.ReadFile(stringutil.MarkdownToLockFile(file))
	require.NoError(t, err)
	agent := extractJobSection(string(raw), "agent")
	analysis := extractJobSection(string(raw), structuralDiffsJobName)
	assert.NotContains(t, agent, "Roslyn", "the native agent must not receive a C# server")
	assert.NotContains(t, agent, `"csharp"`)
	assert.Contains(t, agent, "Install TypeScript LSP dependencies")
	require.Contains(t, analysis, "Install pinned Roslyn C# language server")
	assert.Contains(t, analysis, `root="${RUNNER_TEMP}/gh-aw/lsp-analysis/csharp"`)
	assert.Contains(t, analysis, roslynMCPVersion)
	assert.Less(t, strings.Index(analysis, "Install pinned Roslyn C# language server"), strings.Index(analysis, "Download structural diff snapshots"))
	_, value, ok := strings.Cut(analysis, "GH_AW_LSP_LANGUAGES: ")
	require.True(t, ok)
	quoted, _, _ := strings.Cut(value, "\n")
	var languages []struct {
		Extension, LanguageID, Command string
		Args                           []string
	}
	unquoted, err := strconv.Unquote(quoted)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal([]byte(unquoted), &languages))
	var csharp []string
	for _, language := range languages {
		if language.LanguageID == "csharp" {
			assert.Equal(t, ".cs", language.Extension)
			assert.Equal(t, "/usr/bin/env", language.Command)
			csharp = language.Args
		}
	}
	resolvedCSharp, err := lsp.ResolveToolConfig(LSPToolConfig{
		Languages:       []string{"csharp"},
		Agent:           new(false),
		StructuralDiffs: new(true),
	})
	require.NoError(t, err)
	require.Equal(t, resolvedCSharp.AnalysisServers["csharp"].Args, csharp)
	assert.Contains(t, csharp, "LD_LIBRARY_PATH=/tools/csharp/native")
	assert.NotContains(t, csharp, "--extension")
}

func TestCSharpRequiresIsolatedConsumer(t *testing.T) {
	assert.NotContains(t, lsp.SupportedLanguages(false), "csharp")
	assert.Contains(t, lsp.SupportedLanguages(true), "csharp")
	for _, tc := range []struct{ name, tools, message string }{
		{"agent", "    languages: [csharp]\n", `"csharp" has no native agent LSP server`},
		{"no consumer", "    languages: [csharp]\n    agent: false\n", `"csharp" has no native agent LSP server`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "workflow.md")
			source := "---\non: workflow_dispatch\nengine: copilot\ntools:\n  lsp:\n" + tc.tools + "---\nTest.\n"
			require.NoError(t, os.WriteFile(file, []byte(source), 0o600))
			err := NewCompiler(WithVersion("dev")).CompileWorkflow(file)
			require.ErrorContains(t, err, tc.message)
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

func TestStructuralDiffCaptureScriptsRunInGitHubScriptWrapper(t *testing.T) {
	if _, err := nodejs.Executable(); err != nil {
		t.Skip("node is required for compiler-to-runtime coverage")
	}
	runtimeDir, err := filepath.Abs("../../actions/setup/js")
	require.NoError(t, err)
	file := filepath.Join(t.TempDir(), "workflow.md")
	source := "---\non: workflow_dispatch\nstrict: false\nengine: copilot\ntools:\n  lsp:\n    languages: [go]\n    agent: false\n    structural-diffs: true\n---\nTest structural capture.\n"
	require.NoError(t, os.WriteFile(file, []byte(source), 0o600))
	require.NoError(t, NewCompiler(WithVersion("dev")).CompileWorkflow(file))
	raw, err := os.ReadFile(stringutil.MarkdownToLockFile(file))
	require.NoError(t, err)
	var lock struct {
		Jobs map[string]struct {
			Steps []struct {
				Name string            `yaml:"name"`
				Env  map[string]string `yaml:"env"`
				With struct {
					Script string `yaml:"script"`
				} `yaml:"with"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}
	require.NoError(t, yaml.Unmarshal(raw, &lock))
	type captureStep struct {
		Script string            `json:"script"`
		Env    map[string]string `json:"env"`
	}
	var steps []captureStep
	for _, phase := range []string{"before", "after"} {
		for _, step := range lock.Jobs["agent"].Steps {
			if step.Name == "Capture structural diff snapshots ("+phase+")" {
				steps = append(steps, captureStep{step.With.Script, step.Env})
			}
		}
	}
	require.Len(t, steps, 2)

	workspace := t.TempDir()
	runnerTemp := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(runnerTemp, "gh-aw"), 0o755))
	require.NoError(t, os.Symlink(runtimeDir, filepath.Join(runnerTemp, "gh-aw", "actions")))
	git := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Dir = workspace
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, string(out))
	}
	git("init", "-q")
	require.NoError(t, os.WriteFile(filepath.Join(workspace, "a.go"), []byte("package a\n"), 0o644))
	git("add", ".")
	git("commit", "-qm", "base")

	serialized, err := json.Marshal(steps)
	require.NoError(t, err)
	// Mirrors actions/github-script: the step body runs inside an AsyncFunction.
	command := nodejstest.Command(t, nodejstest.Fixture(t, "compiler_lsp_structural_diffs_structural_diff_capture_scripts_run_in_github_script_wrapper.cjs"), string(serialized))

	command.Env = append(os.Environ(), "RUNNER_TEMP="+runnerTemp, "GITHUB_WORKSPACE="+workspace)
	var stderr strings.Builder
	command.Stderr = &stderr
	output, err := command.Output()
	if runtime.GOOS != "linux" {
		// Guarded capture IO is Linux-only; elsewhere the compiled scripts must still parse and reach the runtime.
		require.Error(t, err)
		assert.Contains(t, stderr.String(), "Structural diff snapshot transfer could not be staged")
		return
	}
	require.NoError(t, err, stderr.String())
	var transfer struct {
		Status  string `json:"status"`
		Changes []struct {
			Extension string `json:"extension"`
		} `json:"changes"`
	}
	require.NoError(t, json.Unmarshal(output, &transfer), string(output))
	assert.Equal(t, "ready", transfer.Status)
	require.Len(t, transfer.Changes, 1)
	assert.Equal(t, ".go", transfer.Changes[0].Extension)
}
