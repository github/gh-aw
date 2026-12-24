//go:build !integration

package workflow

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// snapshotWorkflowData builds a canonical deep structural snapshot of every
// exported and unexported field reachable from data so emission tests detect
// any mutation, including writes inside nested structs, slices, or maps.
func snapshotWorkflowData(data *WorkflowData) string {
	var b strings.Builder
	writeReflectSnapshot(&b, "root", reflect.ValueOf(data), map[uintptr]string{})
	return b.String()
}

func writeReflectSnapshot(b *strings.Builder, path string, v reflect.Value, seen map[uintptr]string) {
	if !v.IsValid() {
		fmt.Fprintf(b, "%s=<invalid>\n", path)
		return
	}
	switch v.Kind() {
	case reflect.Pointer:
		if v.IsNil() {
			fmt.Fprintf(b, "%s=<nil>\n", path)
			return
		}
		ptr := v.Pointer()
		if prev, ok := seen[ptr]; ok {
			fmt.Fprintf(b, "%s=<cycle:%s>\n", path, prev)
			return
		}
		seen[ptr] = path
		writeReflectSnapshot(b, path, v.Elem(), seen)
	case reflect.Interface:
		if v.IsNil() {
			fmt.Fprintf(b, "%s=<nil-iface>\n", path)
			return
		}
		fmt.Fprintf(b, "%s.<type>=%s\n", path, v.Elem().Type())
		writeReflectSnapshot(b, path, v.Elem(), seen)
	case reflect.Struct:
		t := v.Type()
		for i := range v.NumField() {
			writeReflectSnapshot(b, path+"."+t.Field(i).Name, v.Field(i), seen)
		}
	case reflect.Slice:
		if v.IsNil() {
			fmt.Fprintf(b, "%s=<nil-slice>\n", path)
			return
		}
		fmt.Fprintf(b, "%s.<len>=%d\n", path, v.Len())
		for i := range v.Len() {
			writeReflectSnapshot(b, fmt.Sprintf("%s[%d]", path, i), v.Index(i), seen)
		}
	case reflect.Array:
		for i := range v.Len() {
			writeReflectSnapshot(b, fmt.Sprintf("%s[%d]", path, i), v.Index(i), seen)
		}
	case reflect.Map:
		if v.IsNil() {
			fmt.Fprintf(b, "%s=<nil-map>\n", path)
			return
		}
		type mapEntry struct {
			key string
			val reflect.Value
		}
		entries := make([]mapEntry, 0, v.Len())
		iter := v.MapRange()
		for iter.Next() {
			var kb strings.Builder
			writeReflectSnapshot(&kb, "k", iter.Key(), map[uintptr]string{})
			entries = append(entries, mapEntry{key: strings.TrimSpace(kb.String()), val: iter.Value()})
		}
		slices.SortFunc(entries, func(a, b mapEntry) int { return strings.Compare(a.key, b.key) })
		fmt.Fprintf(b, "%s.<len>=%d\n", path, len(entries))
		for _, entry := range entries {
			writeReflectSnapshot(b, fmt.Sprintf("%s{%s}", path, entry.key), entry.val, seen)
		}
	case reflect.Bool:
		fmt.Fprintf(b, "%s=%t\n", path, v.Bool())
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		fmt.Fprintf(b, "%s=%d\n", path, v.Int())
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		fmt.Fprintf(b, "%s=%d\n", path, v.Uint())
	case reflect.Float32, reflect.Float64:
		fmt.Fprintf(b, "%s=%g\n", path, v.Float())
	case reflect.String:
		fmt.Fprintf(b, "%s=%q\n", path, v.String())
	case reflect.Func:
		fmt.Fprintf(b, "%s=<func:%t>\n", path, !v.IsNil())
	default:
		fmt.Fprintf(b, "%s=<%s>\n", path, v.Kind())
	}
}

func TestCompileWorkflowDataIsReadOnlyAcrossDryRun(t *testing.T) {
	t.Chdir(t.TempDir())
	const path = "workflow.md"
	writeWorkflowFile(t, ".", "shared.md", `---
env:
  REGION: imported
  OTEL_EXPORTER_OTLP_ENDPOINT: https://traces.example.com
  OTEL_SERVICE_NAME: imported-service
  ZONE: east
---
`)
	writeWorkflowFile(t, ".", path, `---
on: workflow_dispatch
permissions:
  contents: read
engine: copilot
imports: [shared.md]
env:
  REGION: local
  PATH: custom
tools:
  lsp:
    languages: [typescript]
    agent: false
    structural-diffs: true
safe-outputs:
  create-issue:
    max: 1
---
Review the repository for ${{ env.REGION }} and report an issue.
`)
	compiler := newHostContractCompiler(t, "file", path)
	data, err := compiler.ParseWorkflowFile(path)
	require.NoError(t, err)

	compile := func(dryRun bool) ([]byte, []CompilerDiagnostic) {
		t.Helper()
		compiler.dryRun = dryRun
		start := len(compiler.BatchReport().Diagnostics)
		before := snapshotWorkflowData(data)
		_, err := compiler.CompileWorkflowDataWithResult(data, path)
		assert.Equal(t, before, snapshotWorkflowData(data))
		require.NoError(t, err)
		lock, err := os.ReadFile("workflow.lock.yml")
		require.NoError(t, err)
		return lock, compiler.BatchReport().Diagnostics[start:]
	}
	first, firstDiagnostics := compile(false)
	dry, _ := compile(true)
	last, lastDiagnostics := compile(false)
	assert.NotEqual(t, first, dry, "dry run must render a different lock")
	assert.Contains(t, string(first), "#   - OTEL_EXPORTER_OTLP_ENDPOINT: shared.md")
	assert.NotContains(t, string(dry), "#   - OTEL_EXPORTER_OTLP_ENDPOINT:")
	assert.Contains(t, string(first), "#   - OTEL_SERVICE_NAME: shared.md")
	assert.NotContains(t, string(dry), "#   - OTEL_SERVICE_NAME:")
	assert.Contains(t, string(first), "  OTEL_EXPORTER_OTLP_PROTOCOL: ${{ vars.OTEL_EXPORTER_OTLP_PROTOCOL }}")
	assert.NotContains(t, string(first), "#   - OTEL_EXPORTER_OTLP_PROTOCOL:")
	assert.NotContains(t, string(dry), "  OTEL_EXPORTER_OTLP_PROTOCOL:")
	for _, lock := range []string{string(first), string(dry)} {
		assert.Contains(t, lock, "#   - REGION: (main workflow)")
		assert.Contains(t, lock, "#   - ZONE: shared.md")
		assert.Contains(t, lock, "  REGION: local")
		assert.Contains(t, extractWorkflowStepByName(t, lock, "Print prompt"), `REGION: ""`)
		analysis := extractJobSection(lock, structuralDiffsJobName)
		assert.Contains(t, analysis, "REGION: ''")
		assert.Contains(t, analysis, "PATH: /usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin")
	}
	assert.Contains(t, extractJobSection(string(first), structuralDiffsJobName), "OTEL_EXPORTER_OTLP_ENDPOINT: ''")
	assert.NotContains(t, extractJobSection(string(dry), structuralDiffsJobName), "OTEL_EXPORTER_OTLP_ENDPOINT:")
	for _, step := range []string{"Validate prompt placeholders", "Print prompt"} {
		assert.Contains(t, extractWorkflowStepByName(t, string(first), step), `OTEL_EXPORTER_OTLP_ENDPOINT: ""`)
		assert.NotContains(t, extractWorkflowStepByName(t, string(dry), step), "OTEL_EXPORTER_OTLP_ENDPOINT:")
	}
	assert.Equal(t, first, last)
	assert.Equal(t, firstDiagnostics, lastDiagnostics)
}

func TestCompileWorkflowDataValidationFailureLeavesInputAndRetryIntact(t *testing.T) {
	t.Chdir(t.TempDir())
	const path = "workflow.md"
	newData := func() *WorkflowData {
		return &WorkflowData{
			DisplayName: "Workflow",
			Triggers:    TriggerSummary{YAML: "on:\n  workflow_dispatch:"},
			Engine:      &EngineConfig{ID: "copilot"},
			RunsOn:      "ubuntu-24.04",
			Document:    WorkflowDocument{RawMarkdown: "Review the repository.\n", FrontmatterYAML: "on: workflow_dispatch"},
		}
	}
	data := newData()
	data.Sandbox.Agent = &AgentSandboxConfig{Disabled: true}
	compiler := newHostContractCompiler(t, "file", path)
	data.EngineDefinitions.DeclaredRuntimes = []*EngineDefinition{{ID: "broken"}}
	before := snapshotWorkflowData(data)
	_, err := compiler.CompileWorkflowDataWithResult(data, path)
	require.ErrorContains(t, err, `engine definition "broken" is missing behaviors`)
	_, err = compiler.CompileToYAML(data, path)
	require.ErrorContains(t, err, `engine definition "broken" is missing behaviors`)
	assert.Equal(t, before, snapshotWorkflowData(data))
	require.NoFileExists(t, "workflow.lock.yml")

	data.EngineDefinitions.DeclaredRuntimes = nil
	before = snapshotWorkflowData(data)
	_, err = compiler.CompileWorkflowDataWithResult(data, path)
	assert.Equal(t, before, snapshotWorkflowData(data))
	require.ErrorContains(t, err, "sandbox.agent: false")
	require.NoFileExists(t, "workflow.lock.yml")

	compile := func(c *Compiler, data *WorkflowData) ([]byte, []CompilerDiagnostic) {
		t.Helper()
		start := len(c.BatchReport().Diagnostics)
		before := snapshotWorkflowData(data)
		_, err := c.CompileWorkflowDataWithResult(data, path)
		assert.Equal(t, before, snapshotWorkflowData(data))
		require.NoError(t, err)
		lock, err := os.ReadFile("workflow.lock.yml")
		require.NoError(t, err)
		return lock, c.BatchReport().Diagnostics[start:]
	}
	data.Sandbox.Agent = nil
	retry, retryDiagnostics := compile(compiler, data)
	fresh, freshDiagnostics := compile(newHostContractCompiler(t, "file", path), newData())
	assert.Equal(t, fresh, retry)
	assert.Equal(t, freshDiagnostics, retryDiagnostics)
}

func TestCompileCheckoutPathIsPrivateOnFailureAndRetry(t *testing.T) {
	for _, host := range []string{"file", "string"} {
		t.Run(host, func(t *testing.T) {
			t.Chdir(t.TempDir())
			const path = "workflow.md"
			c := newHostContractCompiler(t, host, path)
			data, err := c.ParseWorkflowString("---\non: workflow_dispatch\nengine: copilot\n---\nReview the repository.\n", path)
			require.NoError(t, err)
			entry := &CheckoutConfig{Repository: "owner/side-repo"}
			data.Checkout.Entries = []*CheckoutConfig{entry}
			var diagnostics strings.Builder
			c.report.Writer = &diagnostics
			for _, fail := range []bool{true, false} {
				c.requireSelfHosted = fail
				diagnostics.Reset()
				var output string
				if host == "string" {
					output, err = c.CompileToYAML(data, path)
				} else {
					err = c.CompileWorkflowData(data, path)
				}
				assert.Same(t, entry, data.Checkout.Entries[0])
				assert.Empty(t, entry.Path)
				assert.Contains(t, diagnostics.String(), `auto-derived path: "side-repo"`)
				if fail {
					require.ErrorContains(t, err, "self-hosted")
					continue
				}
				require.NoError(t, err)
				if host == "file" {
					lock, err := os.ReadFile("workflow.lock.yml")
					require.NoError(t, err)
					output = string(lock)
				}
				require.Contains(t, output, "path: side-repo")
			}
		})
	}
}

func TestCompileWorkQueuePreparedEnvironmentEdits(t *testing.T) {
	t.Chdir(t.TempDir())
	const path = "worker.md"
	writeWorkflowFile(t, ".", "shared.md", "---\nenv: {REGION: imported, ZONE: east}\n---\n")
	writeWorkflowFile(t, ".", path, `---
on: workflow_dispatch
engine: copilot
permissions: {contents: read}
imports: [shared.md]
env: {REGION: local}
tools:
  work-queue: {worker: true}
safe-outputs:
  jobs:
    custom:
      steps: [{run: echo prepare}]
  claim-adapters:
    custom:
      mode: prepared
      effect-type: update_issue
      target-repo: owner/repo
      field-map: {body: content}
      expected: {item_number: 42}
---
Prepare work.
`)
	compiler := newHostContractCompiler(t, "file", path)
	data, err := compiler.ParseWorkflowFile(path)
	require.NoError(t, err)
	prepare := func() string {
		t.Helper()
		before := snapshotWorkflowData(data)
		lock, err := compiler.CompileToYAML(data, path)
		require.NoError(t, err)
		require.Equal(t, before, snapshotWorkflowData(data))
		job := extractJobSection(lock, workQueuePreparedJobName("custom"))
		require.Contains(t, job, `GH_AW_WORK_QUEUE_ENABLED: "true"`)
		require.Contains(t, job, fmt.Sprintf("GH_AW_WORK_QUEUE_SNAPSHOT: %q", constants.WorkQueueSnapshotPath))
		return job
	}
	original := prepare()
	assert.Contains(t, original, `REGION: ""`)
	assert.Contains(t, original, `ZONE: ""`)
	data.Env = WorkflowEnv{YAML: "env:\n  NEW_NAME: added\n  GH_AW_WORK_QUEUE_ENABLED: false\n"}
	edited := prepare()
	assert.Contains(t, edited, `NEW_NAME: ""`)
	assert.NotContains(t, edited, "REGION:")
	assert.NotContains(t, edited, "ZONE:")
	data.Env = WorkflowEnv{}
	assert.NotContains(t, prepare(), "NEW_NAME:")
}

func TestDeferredPromptRetryIsolation(t *testing.T) {
	t.Chdir(t.TempDir())
	const path = "release.md"
	const header = `---
on: workflow_dispatch
strict: false
engine:
  id: copilot
  cooldown: 0
`
	const source = header + `safe-outputs:
  create-issue:
jobs:
  release:
    needs: activation
    runs-on: ubuntu-latest
    steps:
      - run: echo release
---
Release: ${{ needs.release.result }}
`
	reused := newHostContractCompiler(t, "string", path)
	for _, tc := range []struct{ name, source string }{
		{"failed", source},
		{"corrected", source},
		{"ordinary", header + "---\nReview the repository.\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fresh := newHostContractCompiler(t, "string", path)
			data, err := fresh.ParseWorkflowString(tc.source, path)
			require.NoError(t, err)
			if tc.name == "failed" {
				// Fail during prompt construction, not source validation.
				data.Prompt.PromptMarkdown = data.Prompt.MainWorkflowMarkdown + "\n{{#if experiments.reasoning_depth iterative}}\nRetry\n{{/if}}\n"
			}
			before := snapshotWorkflowData(data)
			start := len(reused.BatchReport().Diagnostics)
			got, err := reused.CompileToYAML(data, path)
			require.Equal(t, before, snapshotWorkflowData(data))
			freshStart := len(fresh.BatchReport().Diagnostics)
			want, wantErr := fresh.CompileToYAML(data, path)
			require.Equal(t, before, snapshotWorkflowData(data))
			if tc.name == "failed" {
				require.ErrorContains(t, wantErr, "prompt expressions")
				require.EqualError(t, err, wantErr.Error())
			} else {
				require.NoError(t, wantErr)
				require.NoError(t, err)
				assert.Equal(t, tc.name == "corrected", strings.Contains(got, "GH_AW_DEFERRED_PLACEHOLDERS"))
			}
			assert.Equal(t, want, got)
			assert.Equal(t, fresh.BatchReport().Diagnostics[freshStart:], reused.BatchReport().Diagnostics[start:])
		})
	}
}

func TestCompileWorkQueueMemoryLeavesInputUnchanged(t *testing.T) {
	for _, host := range []string{"file", "string"} {
		t.Run(host, func(t *testing.T) {
			t.Chdir(t.TempDir())
			const path = "worker.md"
			compiler := newHostContractCompiler(t, "file", path)
			data := memoryWorker(workQueueMemoryFixture())
			data.DisplayName = "Worker"
			data.Engine = &EngineConfig{ID: "copilot"}
			data.Triggers = TriggerSummary{YAML: "on:\n  workflow_dispatch:"}
			data.Document = WorkflowDocument{RawMarkdown: "Process work.\n", FrontmatterYAML: "on: workflow_dispatch"}
			data.SafeOutputs = &SafeOutputsConfig{
				Scripts:       map[string]*SafeScriptConfig{},
				ClaimAdapters: map[string]*WorkQueueClaimAdapter{},
			}
			compile := func() error {
				t.Helper()
				before := snapshotWorkflowData(data)
				var err error
				if host == "file" {
					err = compiler.CompileWorkflowData(data, path)
				} else {
					_, err = compiler.CompileToYAML(data, path)
				}
				assert.Equal(t, before, snapshotWorkflowData(data))
				return err
			}
			data.Sandbox.Agent = &AgentSandboxConfig{Disabled: true}
			require.ErrorContains(t, compile(), "sandbox.agent")
			data.Sandbox.Agent = nil
			require.NoError(t, compile())
		})
	}
}

func TestWorkerWithoutSafeOutputsSkipsOutputJobs(t *testing.T) {
	t.Chdir(t.TempDir())
	const path = "worker.md"
	compiler := newHostContractCompiler(t, "string", path)
	data, err := compiler.ParseWorkflowString("---\non: workflow_dispatch\nengine: copilot\n---\nProcess work.\n", path)
	require.NoError(t, err)
	data.Tools = &ToolsConfig{WorkQueue: workQueueWorkerSlice(), GitHub: &GitHubToolConfig{Mode: "remote"}}
	data.SafeOutputs = nil
	lock, err := compiler.CompileToYAML(data, path)
	require.NoError(t, err)
	jobs := lockJobs(t, lock)
	require.NotContains(t, jobs, "safe_outputs")
	require.NotContains(t, jobs, "conclusion")
	require.Nil(t, data.SafeOutputs)
}

func TestWorkflowChecksAreReadOnly(t *testing.T) {
	t.Chdir(t.TempDir())
	const path = "worker.md"
	compiler := newHostContractCompiler(t, "string", path)
	data, err := compiler.ParseWorkflowString("---\non: workflow_dispatch\nengine: copilot\n---\nProcess work.\n", path)
	require.NoError(t, err)
	data.Tools = &ToolsConfig{WorkQueue: workQueueWorkerSlice()}
	data.Checkout.Entries = []*CheckoutConfig{{Repository: "owner/side-repo"}}
	const plugin = "octo-org/agent-plugin@" + testPluginSHA
	data.Plugins = testPlugins(plugin, plugin)
	before := snapshotWorkflowData(data)
	build := compiler.testBuild(t, data, compiler.inputsFor(compiler.split, path))
	working, err := bindWorkflow(build, data, path, buildBinding)
	require.NoError(t, err)
	require.Equal(t, workQueueWorkerRunName, working.RunName)
	require.Equal(t, "side-repo", working.Checkout.Entries[0].Path)
	require.Equal(t, []string{plugin}, working.Plugins.Strings())
	prepared := snapshotWorkflowData(working)
	for range 2 {
		require.NoError(t, build.validateWorkflowData(build.engines, working, path))
		require.Equal(t, prepared, snapshotWorkflowData(working))
	}
	compile := func(skip bool) string {
		t.Helper()
		c := newHostContractCompiler(t, "string", path, WithSkipValidation(skip))
		lock, err := c.CompileToYAML(data, path)
		require.NoError(t, err)
		require.Equal(t, before, snapshotWorkflowData(data))
		return lock
	}
	require.Equal(t, compile(false), compile(true))
}

func TestCompileToYAMLLeavesInputUnchanged(t *testing.T) {
	t.Chdir(t.TempDir())
	const path = "workflow.md"
	compiler := newHostContractCompiler(t, "string", path)
	data, err := compiler.ParseWorkflowString("---\non: workflow_dispatch\nengine: copilot\n---\nReview the repository.\n", path)
	require.NoError(t, err)

	data.Triggers.YAML = "on:\n  pull_request_target:"
	before := snapshotWorkflowData(data)
	_, err = compiler.CompileToYAML(data, path)
	assert.Equal(t, before, snapshotWorkflowData(data))
	require.ErrorContains(t, err, "pull_request_target changed after parsing")

	data.Triggers.YAML = "on:\n  workflow_dispatch:"
	before = snapshotWorkflowData(data)
	_, err = compiler.CompileToYAML(data, path)
	assert.Equal(t, before, snapshotWorkflowData(data))
	require.NoError(t, err)
}

func TestGenerateAndValidateYAML_WorkflowCallSinglePassAndImmutable(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "reusable.md")
	source := `---
name: Reusable Secret Workflow
strict: false
on:
  workflow_call:
    inputs:
      env_name:
        type: string
        required: false
permissions:
  contents: read
env:
  WORKFLOW_ENV_ONLY_SECRET: ${{ secrets.ENV_ONLY_SECRET }}
engine: copilot
steps:
  - name: Setup Go
    uses: actions/setup-go@v5
    with:
      go-version: '1.25'
  - name: Run check
    env:
      JOB_SECRET: ${{ secrets.JOB_STEP_SECRET }}
    run: go version
safe-outputs:
  create-issue:
    max: 1
---

Inspect the repository and report findings.
`
	require.NoError(t, os.WriteFile(path, []byte(source), 0o600))

	compiler := NewCompiler(WithNoEmit(true), WithSkipValidation(true))
	data, err := compiler.ParseWorkflowFile(path)
	require.NoError(t, err)
	run := compiler.testBuild(t, data, compiler.inputsFor(compiler.split, path))

	require.NoError(t, run.validateWorkflowData(run.engines, data, path))

	before := snapshotWorkflowData(data)
	var out memoryWorkflowOutput
	yamlContent, secrets, _, err := run.generateAndValidateYAML(data, jobInputs{engineBinding: run.engines, markdownPath: path}, strings.TrimSuffix(path, ".md")+".lock.yml", &out)
	require.NoError(t, err)
	after := snapshotWorkflowData(data)

	assert.Equal(t, before, after, "YAML emission must not mutate WorkflowData")
	assert.Equal(t, 1, run.compileState.jobBodyRenderCount, "reusable workflow job body must render once without regeneration")

	// Both workflow-level env secret and job step secret must be discovered and declared.
	assert.Contains(t, secrets, "ENV_ONLY_SECRET")
	assert.Contains(t, secrets, "JOB_STEP_SECRET")
	assert.Contains(t, yamlContent, "ENV_ONLY_SECRET:\n        required: false")
	assert.Contains(t, yamlContent, "JOB_STEP_SECRET:\n        required: false")
	assert.Contains(t, yamlContent, "#   - ENV_ONLY_SECRET")
	assert.Contains(t, yamlContent, "#   - JOB_STEP_SECRET")
	assert.NotContains(t, data.Triggers.YAML, "ENV_ONLY_SECRET", "inferred workflow_call secrets must not mutate input Triggers.YAML")
}

func TestGenerateAndValidateYAML_WorkflowCallComputedSecretValidationAndImmutable(t *testing.T) {
	t.Run("rejects unbounded computed secret without mutating input", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "unbounded.md")
		source := `---
name: Unbounded Computed Secret
strict: false
on:
  workflow_call:
    inputs:
      secret_name:
        type: string
        required: true
permissions:
  contents: read
env:
  DYNAMIC_TOKEN: ${{ secrets[inputs.secret_name] }}
engine: copilot
---

Check dynamic secret handling.
`
		require.NoError(t, os.WriteFile(path, []byte(source), 0o600))
		compiler := NewCompiler(WithNoEmit(true), WithSkipValidation(true))
		data, err := compiler.ParseWorkflowFile(path)
		require.NoError(t, err)
		run := compiler.testBuild(t, data, compiler.inputsFor(compiler.split, path))

		before := snapshotWorkflowData(data)
		var out memoryWorkflowOutput
		_, _, _, err = run.generateAndValidateYAML(data, jobInputs{engineBinding: run.engines, markdownPath: path}, strings.TrimSuffix(path, ".md")+".lock.yml", &out)
		require.ErrorContains(t, err, "explicitly declared on.workflow_call.secrets")
		assert.Equal(t, before, snapshotWorkflowData(data), "failed YAML emission must not mutate WorkflowData")
	})

	t.Run("accepts bounded computed secret in single pass without mutating input", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "bounded.md")
		source := `---
name: Bounded Computed Secret
strict: false
on:
  workflow_call:
    inputs:
      secret_name:
        type: string
        required: true
    secrets:
      ALLOWED_SECRET:
        required: false
permissions:
  contents: read
env:
  DYNAMIC_TOKEN: ${{ secrets[inputs.secret_name] }}
engine: copilot
---

Check dynamic secret handling.
`
		require.NoError(t, os.WriteFile(path, []byte(source), 0o600))
		compiler := NewCompiler(WithNoEmit(true), WithSkipValidation(true))
		data, err := compiler.ParseWorkflowFile(path)
		require.NoError(t, err)
		run := compiler.testBuild(t, data, compiler.inputsFor(compiler.split, path))

		before := snapshotWorkflowData(data)
		var out memoryWorkflowOutput
		yamlContent, secrets, _, err := run.generateAndValidateYAML(data, jobInputs{engineBinding: run.engines, markdownPath: path}, strings.TrimSuffix(path, ".md")+".lock.yml", &out)
		require.NoError(t, err)
		assert.Equal(t, before, snapshotWorkflowData(data), "YAML emission must not mutate WorkflowData")
		assert.Equal(t, 1, run.compileState.jobBodyRenderCount)
		assert.Contains(t, secrets, "ALLOWED_SECRET")
		assert.Contains(t, yamlContent, "ALLOWED_SECRET:")
	})
}

func TestGenerateAndValidateYAML_ZeroWritesAcrossRenderPathsAndFailures(t *testing.T) {
	t.Run("custom steps, checkout provenance, max-stack, safe-output actions, and input forwarding", func(t *testing.T) {
		dir := t.TempDir()
		workflowsDir := filepath.Join(dir, ".github", "workflows")
		require.NoError(t, os.MkdirAll(workflowsDir, 0o755))
		actionDir := filepath.Join(workflowsDir, "local-action")
		require.NoError(t, os.MkdirAll(actionDir, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(actionDir, "action.yml"), []byte("name: Local\ndescription: Local test action\ninputs:\n  msg:\n    description: Message\n    required: true\n"), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(workflowsDir, "worker.yml"), []byte("on:\n  workflow_dispatch:\n    inputs:\n      aw_context:\n        type: string\n  workflow_call:\n    inputs:\n      task:\n        type: string\njobs:\n  run:\n    runs-on: ubuntu-latest\n    steps:\n      - run: echo ok\n"), 0o600))

		path := filepath.Join(workflowsDir, "complex.md")
		source := `---
name: Complex Immutable Render
on:
  pull_request:
    types: [opened]
    max-stack: 3
  workflow_dispatch:
    inputs:
      owner:
        type: string
      repo:
        type: string
permissions:
  contents: read
engine: copilot
jobs:
  pre_only_for_safe_outputs:
    runs-on: ubuntu-latest
    steps:
      - run: echo hi
steps:
  - name: Authored checkout
    uses: actions/checkout@v5
    with:
      persist-credentials: false
  - name: Setup Go
    uses: actions/setup-go@v5
    with:
      go-version: '1.25'
  - name: Run check
    run: go version
safe-outputs:
  needs: [pre_only_for_safe_outputs]
  create-pull-request:
    max: 1
    target-repo: ${{ inputs.owner }}/${{ inputs.repo }}
  dispatch-workflow:
    workflows: [worker]
  call-workflow:
    workflows: [worker]
  actions:
    notify:
      uses: ./local-action
---

Run checks and open a pull request.
`
		require.NoError(t, os.WriteFile(path, []byte(source), 0o600))

		for _, tc := range []struct {
			name   string
			opts   CompilerOptions
			expect string
		}{
			{name: "standard", opts: CompilerOptions{NoEmit: true}, expect: copilotExecutionStepName},
			{name: "samples-replay", opts: CompilerOptions{NoEmit: true, UseSamples: true}, expect: "Replay safe-outputs samples (deterministic)"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				compiler := NewFileCompiler(tc.opts)
				data, err := compiler.ParseWorkflowFile(path)
				require.NoError(t, err)
				run := compiler.testBuild(t, data, compiler.inputsFor(compiler.split, path))

				require.NoError(t, run.validateWorkflowData(run.engines, data, path))

				before := snapshotWorkflowData(data)
				var out memoryWorkflowOutput
				yamlContent, _, _, err := run.generateAndValidateYAML(data, jobInputs{engineBinding: run.engines, markdownPath: path}, strings.TrimSuffix(path, ".md")+".lock.yml", &out)
				require.NoError(t, err)
				assert.Equal(t, before, snapshotWorkflowData(data), "YAML emission must not mutate WorkflowData in %s mode", tc.name)
				assert.Equal(t, 1, run.compileState.jobBodyRenderCount)
				assert.Contains(t, yamlContent, "Stack position gate (max-stack: 3)")
				for _, name := range []string{"Start MCP Gateway", tc.expect} {
					step := extractWorkflowStepByName(t, yamlContent, name)
					assert.Contains(t, step, "GH_AW_INPUT_OWNER: ${{ inputs.owner }}\n          GH_AW_INPUT_REPO: ${{ inputs.repo }}")
				}
			})
		}

		t.Run("dry-run rejection leaves WorkflowData unchanged", func(t *testing.T) {
			compiler := NewFileCompiler(CompilerOptions{NoEmit: true, DryRun: true})
			data, err := compiler.ParseWorkflowFile(path)
			require.NoError(t, err)
			run := compiler.testBuild(t, data, compiler.inputsFor(compiler.split, path))

			before := snapshotWorkflowData(data)
			var out memoryWorkflowOutput
			_, _, _, err = run.generateAndValidateYAML(data, jobInputs{engineBinding: run.engines, markdownPath: path}, strings.TrimSuffix(path, ".md")+".lock.yml", &out)
			require.Error(t, err)
			assert.Equal(t, before, snapshotWorkflowData(data))
		})
	})

	t.Run("dry-run emission without workflow env preserves opt-out prefix and immutability", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "dry-run.md")
		source := `---
name: Dry Run Immutable
on:
  workflow_call:
permissions:
  contents: read
engine: copilot
safe-outputs:
  create-issue:
    max: 1
---

Diagnose issue.
`
		require.NoError(t, os.WriteFile(path, []byte(source), 0o600))
		compiler := NewFileCompiler(CompilerOptions{NoEmit: true, DryRun: true})
		data, err := compiler.ParseWorkflowFile(path)
		require.NoError(t, err)
		data.Env.YAML = ""
		run := compiler.testBuild(t, data, compiler.inputsFor(compiler.split, path))

		require.NoError(t, run.validateWorkflowData(run.engines, data, path))

		before := snapshotWorkflowData(data)
		var out memoryWorkflowOutput
		yamlContent, _, _, err := run.generateAndValidateYAML(data, jobInputs{engineBinding: run.engines, markdownPath: path}, strings.TrimSuffix(path, ".md")+".lock.yml", &out)
		require.NoError(t, err)
		assert.Equal(t, before, snapshotWorkflowData(data))
		assert.Equal(t, 1, run.compileState.jobBodyRenderCount)
		assert.Contains(t, yamlContent, "DO_NOT_TRACK:")
		assert.Less(t, strings.Index(yamlContent, "DO_NOT_TRACK:"), strings.Index(yamlContent, "name: \"Dry Run Immutable\""))
	})

	t.Run("durable workflow forwards safe-outputs inputs to the gateway without changing cached execution", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "durable.md")
		source := `---
name: Durable Input Forwarding
on:
  workflow_dispatch:
    inputs:
      owner:
        type: string
      repo:
        type: string
permissions:
  contents: read
engine:
  id: copilot
  durable:
    retention-days: 7
safe-outputs:
  create-pull-request:
    max: 1
    target-repo: ${{ inputs.owner }}/${{ inputs.repo }}
---

Update repository and create a pull request.
`
		require.NoError(t, os.WriteFile(path, []byte(source), 0o600))
		compiler := NewFileCompiler(CompilerOptions{NoEmit: true})
		data, err := compiler.ParseWorkflowFile(path)
		require.NoError(t, err)
		run := compiler.testBuild(t, data, compiler.inputsFor(compiler.split, path))

		require.NoError(t, run.validateWorkflowData(run.engines, data, path))

		before := snapshotWorkflowData(data)
		var out memoryWorkflowOutput
		yamlContent, _, _, err := run.generateAndValidateYAML(data, jobInputs{engineBinding: run.engines, markdownPath: path}, strings.TrimSuffix(path, ".md")+".lock.yml", &out)
		require.NoError(t, err)
		assert.Equal(t, before, snapshotWorkflowData(data))
		assert.Equal(t, 1, run.compileState.jobBodyRenderCount)
		_, gatewayTail, found := strings.Cut(yamlContent, "id: start-mcp-gateway")
		require.True(t, found)
		gateway, _, _ := strings.Cut(gatewayTail, "\n      - ")
		assert.Contains(t, gateway, "GH_AW_INPUT_OWNER: ${{ inputs.owner }}")
		assert.Contains(t, gateway, "GH_AW_INPUT_REPO: ${{ inputs.repo }}")
		_, execTail, found := strings.Cut(yamlContent, "id: agentic_execution")
		require.True(t, found)
		exec, _, _ := strings.Cut(execTail, "\n      - ")
		assert.NotContains(t, exec, "GH_AW_INPUT_")
	})

	t.Run("failed emission leaves WorkflowData unchanged", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "broken-jobs.md")
		source := `---
name: Broken Jobs
on: workflow_dispatch
permissions:
  contents: read
engine: copilot
jobs:
  a:
    runs-on: ubuntu-latest
    needs: [missing_job]
    steps:
      - run: echo broken
---

Test failure immutability.
`
		require.NoError(t, os.WriteFile(path, []byte(source), 0o600))
		compiler := NewCompiler(WithNoEmit(true), WithSkipValidation(true))
		data, err := compiler.ParseWorkflowFile(path)
		require.NoError(t, err)

		t.Run("missing dependency", func(t *testing.T) {

			run := compiler.testBuild(t, data, compiler.inputsFor(compiler.split, path))

			before := snapshotWorkflowData(data)
			var out memoryWorkflowOutput
			_, _, _, err := run.generateAndValidateYAML(data, jobInputs{engineBinding: run.engines, markdownPath: path}, strings.TrimSuffix(path, ".md")+".lock.yml", &out)
			require.ErrorContains(t, err, "job 'a' depends on non-existent job 'missing_job'")
			assert.Equal(t, before, snapshotWorkflowData(data), "failed job build during emission must not mutate WorkflowData")
		})

		delete(data.Jobs, "a")
		got, err := compiler.CompileToYAML(data, path)
		require.NoError(t, err)
		fresh := NewCompiler(WithNoEmit(true), WithSkipValidation(true))
		want, err := fresh.CompileToYAML(data, path)
		require.NoError(t, err)
		assert.Equal(t, want, got)
	})

	t.Run("direct generateYAML hash failure leaves WorkflowData unchanged", func(t *testing.T) {
		compiler := NewCompiler(WithVersion("1.0.0"))
		data := &WorkflowData{DisplayName: "missing-source"}
		before := snapshotWorkflowData(data)
		_, _, _, err := compiler.generateYAML(data, filepath.Join(t.TempDir(), "missing.md"))
		require.Error(t, err)
		assert.Equal(t, before, snapshotWorkflowData(data))
	})
}
