//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/feature/lsp"
)

func TestConclusionStructuralDiffEvidenceIntake(t *testing.T) {
	for _, tc := range []struct {
		name    string
		enabled bool
		on      string
		prefix  string
	}{
		{name: "disabled", on: "on: workflow_dispatch"},
		{name: "enabled", enabled: true, on: "on: workflow_dispatch"},
		{name: "reusable workflow", enabled: true, on: "on:\n  workflow_call:", prefix: "${{ needs.activation.outputs.artifact_prefix }}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := &WorkflowData{Engine: &EngineConfig{ID: "copilot"}, Triggers: TriggerSummary{YAML: tc.on}, SafeOutputs: &SafeOutputsConfig{}, Tools: &ToolsConfig{LSP: lsp.Resolved{StructuralDiffs: tc.enabled}}}
			job, err := newJobBuilderCompiler().buildConclusionJob(data, "agent", nil)
			require.NoError(t, err)
			require.NotNil(t, job)
			steps := strings.Join(job.stepFragments(), "")
			require.Contains(t, job.If, "always()")
			require.NotContains(t, job.If, "needs.structural_diffs.result")
			if !tc.enabled {
				require.NotContains(t, job.Needs, "structural_diffs")
				require.NotContains(t, steps, "GH_AW_STRUCTURAL_DIFFS_DIRECTORY")
				require.NotContains(t, steps, "Download structural diff evidence")
				return
			}
			require.Contains(t, job.Needs, "structural_diffs")
			require.Contains(t, steps, "Download structural diff evidence\n        id: download-structural-diffs\n        if: always() && needs.structural_diffs.result == 'success' && needs.structural_diffs.outputs.produced == 'true' && steps.prepare-structural-diff-download.outcome == 'success'\n        continue-on-error: true\n")
			require.Contains(t, steps, "          name: "+tc.prefix+"structural-diffs\n")
			require.Contains(t, steps, "          path: ${{ steps.prepare-structural-diff-download.outputs.directory }}\n")
			require.Contains(t, steps, "GH_AW_STRUCTURAL_DIFFS_DIRECTORY: ${{ steps.download-structural-diffs.outcome == 'success'")
			require.Contains(t, steps, "await main({ structuralDiffs: { directory: process.env.GH_AW_STRUCTURAL_DIFFS_DIRECTORY } });")
			require.Less(t, strings.Index(steps, "Download structural diff evidence"), strings.Index(steps, "Generate usage activity summary and unified session"))
		})
	}
}

func TestConclusionPublishesUnarchivedUnifiedSession(t *testing.T) {
	for _, tt := range []struct {
		name, trigger, artifactName string
		ghes                        bool
	}{
		{name: "standalone", trigger: "issues", artifactName: "uas.jsonl"},
		{name: "reusable", trigger: "workflow_call", artifactName: "${{ needs.activation.outputs.artifact_prefix }}uas.jsonl"},
		{name: "GHES", trigger: "issues", ghes: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			compiler := withTestJobs(NewFileCompiler(CompilerOptions{GHESCompat: tt.ghes}))

			compiler.settings.configureGHESCompatibility()
			job, err := compiler.buildConclusionJob(&WorkflowData{
				DisplayName: "Test workflow", Triggers: TriggerSummary{YAML: tt.trigger}, SafeOutputs: &SafeOutputsConfig{},
			}, string(constants.AgentJobName), nil)
			require.NoError(t, err)
			require.NotNil(t, job)
			steps := strings.Join(job.stepFragments(), "")
			usage := extractWorkflowStepByName(t, steps, "Upload usage artifact")
			assert.Contains(t, usage, "/tmp/gh-aw/usage/aw_session.jsonl")
			generate := extractWorkflowStepByName(t, steps, "Generate usage activity summary and unified session")
			assert.NotContains(t, steps, "Stage unified agentic session artifact")
			if tt.ghes {
				assert.NotContains(t, generate, "GH_AW_UAS_FILE_NAME")
				assert.NotContains(t, steps, "Upload unified agentic session artifact")
				return
			}
			upload := extractWorkflowStepByName(t, steps, "Upload unified agentic session artifact")
			assert.Contains(t, generate, "id: generate_usage\n")
			assert.Subset(t, parseGeneratedSteps(t, generate)[0]["env"], map[string]any{"GH_AW_UAS_FILE_NAME": tt.artifactName})
			assert.Contains(t, upload, "uses: "+compiler.getActionPin("actions/upload-artifact"))
			assert.Contains(t, upload, "name: "+tt.artifactName+"\n")
			assert.Contains(t, upload, "path: ${{ steps.generate_usage.outputs.uas_path }}\n")
			assert.Contains(t, upload, "archive: false\n")
			assert.Contains(t, upload, "overwrite: true\n")
			assert.Contains(t, upload, "if: always() && steps.generate_usage.outputs.uas_path != ''")
			assert.Less(t, strings.Index(steps, generate), strings.Index(steps, upload))
		})
	}
}

func TestUnifiedSessionAgentArtifactPaths(t *testing.T) {
	for _, id := range []string{"claude", "copilot", "codex", "gemini", "pi"} {
		t.Run(id, func(t *testing.T) {
			compiler := newJobBuilderCompiler()
			engine, err := compiler.engines.getAgenticEngine(id)
			require.NoError(t, err)
			data := &WorkflowData{Engine: &EngineConfig{ID: id}}
			paths := compiler.collectPostAgentOutputs(data, engine, constants.AgentStdioLogPath, nil).artifactPaths
			assert.Contains(t, paths, "/tmp/gh-aw/agent-session.jsonl")
			assert.Contains(t, paths, "/tmp/gh-aw/agent-errors.jsonl")
			if id == "copilot" {
				assert.Contains(t, paths, "/tmp/gh-aw/agent/model-endpoint-mismatch.json")
				assert.Contains(t, paths, "/tmp/gh-aw/runtime/aw_info.json")
			} else {
				assert.NotContains(t, paths, "/tmp/gh-aw/agent/model-endpoint-mismatch.json")
				assert.NotContains(t, paths, "/tmp/gh-aw/runtime/aw_info.json")
			}

			assert.Contains(t, paths, "/tmp/gh-aw/aw-prompts/user.txt")
			assert.Contains(t, paths, "/tmp/gh-aw/aw-prompts/system.txt")
			assert.Contains(t, paths, agentExecutionExitCodePath)
			assert.NotContains(t, paths, pluginInstallationsPath)
			data.Plugins = testPlugins("org/plugin@" + testPluginSHA)
			assert.Contains(t, compiler.collectPostAgentOutputs(data, engine, constants.AgentStdioLogPath, nil).artifactPaths, pluginInstallationsPath)
		})
	}
}

func TestUnifiedArtifactConditionallyIncludesOTLPMetricsMirror(t *testing.T) {
	for _, tt := range []struct {
		name        string
		env         string
		wantMetrics bool
	}{
		{name: "enabled by default", env: "env:\n  GH_AW_OTLP_ENDPOINTS: '[]'\n", wantMetrics: true},
		{name: "explicitly enabled", env: "env:\n  GH_AW_OTLP_ENDPOINTS: '[]'\n  GH_AW_OTEL_METRICS: 'true'\n", wantMetrics: true},
		{name: "runtime opt out", env: "env:\n  GH_AW_OTLP_ENDPOINTS: '[]'\n  GH_AW_OTEL_METRICS: 'false'\n", wantMetrics: true},
		{name: "not configured", env: ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			compiler := newJobBuilderCompiler()
			engine, err := compiler.engines.getAgenticEngine("copilot")
			require.NoError(t, err)
			data := &WorkflowData{Engine: &EngineConfig{ID: "copilot"}, Env: WorkflowEnv{YAML: tt.env}}

			paths := compiler.collectPostAgentOutputs(data, engine, constants.AgentStdioLogPath, nil).artifactPaths

			if tt.wantMetrics {
				assert.Contains(t, paths, conditionalOTLPMetricsArtifactPath)
				assert.NotContains(t, recoveryArtifactScanRoots(paths), constants.TmpGhAwDirSlash+constants.OtelMetricsJsonlFilename.String())
				assert.Contains(t, paths, constants.TmpGhAwDirSlash+constants.OtelJsonlFilename.String())
				assert.Contains(t, paths, constants.TmpGhAwDirSlash+constants.OtlpExportErrorsFilename.String())
			} else {
				assert.NotContains(t, paths, conditionalOTLPMetricsArtifactPath)
				assert.NotContains(t, paths, constants.TmpGhAwDirSlash+constants.OtelJsonlFilename.String())
				assert.NotContains(t, paths, constants.TmpGhAwDirSlash+constants.OtlpExportErrorsFilename.String())
			}
		})
	}
}

func TestOTLPMetricsConclusionRunsBeforeArtifactUploadWithRuntimeGuard(t *testing.T) {
	for _, tt := range []struct {
		name string
		env  string
		want bool
	}{
		{name: "enabled by default", env: "env:\n  GH_AW_OTLP_ENDPOINTS: '[]'\n", want: true},
		{name: "runtime opt out", env: "env:\n  GH_AW_OTLP_ENDPOINTS: '[]'\n  GH_AW_OTEL_METRICS: 'false'\n", want: true},
		{name: "not configured", env: ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			compiler := newJobBuilderCompiler()
			data := &WorkflowData{
				Env:    WorkflowEnv{YAML: tt.env},
				Engine: &EngineConfig{ID: "copilot"},
				Tools:  &ToolsConfig{},
			}
			var yaml strings.Builder
			built, err := compiler.generateMainJobSteps(new(appTokenOrigins), compiler.builderInputs(), compiler.stepOrderTracker, &yaml, data, nil, nil)
			require.NoError(t, err)
			output := renderAgentSteps(t, built, yaml.String())

			if tt.want {
				emit := strings.Index(output, "action_conclusion_otlp.cjs")
				require.GreaterOrEqual(t, emit, 0)
				assert.Less(t, emit, strings.Index(output, "Upload agent artifacts"))
				assert.Contains(t, output, "if: always() && env.GH_AW_OTEL_METRICS == 'true'")
				assert.Contains(t, output, "GH_AW_JOB_RESULT: ${{ job.status }}")
			} else {
				assert.NotContains(t, output, "action_conclusion_otlp.cjs")
			}
		})
	}
}

func TestOTLPMetricsDefaultWorkflowCompilesWithConclusionBeforeUpload(t *testing.T) {
	dir := filepath.Join(t.TempDir(), ".github", "workflows")
	require.NoError(t, os.MkdirAll(dir, 0755))
	path := filepath.Join(dir, "metrics.md")
	require.NoError(t, os.WriteFile(path, []byte(`---
on: workflow_dispatch
engine: copilot
observability:
  otlp:
    endpoint: https://otel.example.com
---
Test metrics.
`), 0600))
	compiler := NewCompiler()
	require.NoError(t, compiler.CompileWorkflow(path))
	content, err := os.ReadFile(filepath.Join(dir, "metrics.lock.yml"))
	require.NoError(t, err)
	compiled := string(content)

	assert.Contains(t, compiled, "GH_AW_OTEL_METRICS: ${{ vars.GH_AW_OTEL_METRICS || 'true' }}")
	assert.Contains(t, compiled, "if: always() && env.GH_AW_OTEL_METRICS == 'true'")
	emit := strings.Index(compiled, "Emit OTLP job conclusion before artifacts")
	upload := strings.Index(compiled, "Upload agent artifacts")
	require.NotEqual(t, -1, emit)
	require.NotEqual(t, -1, upload)
	assert.Less(t, emit, upload)
}

func TestOTLPMetricsArcDindAgentArtifactUsesSingleRoot(t *testing.T) {
	dir := filepath.Join(t.TempDir(), ".github", "workflows")
	require.NoError(t, os.MkdirAll(dir, 0755))
	path := filepath.Join(dir, "metrics.md")
	require.NoError(t, os.WriteFile(path, []byte(`---
on: workflow_dispatch
engine: copilot
permissions:
  contents: read
runner:
  topology: arc-dind
observability:
  otlp:
    endpoint: https://otel.example.com
safe-outputs:
  create-pull-request:
---
Test ARC/DinD metrics and patch upload.
`), 0600))
	require.NoError(t, NewCompiler().CompileWorkflow(path))
	content, err := os.ReadFile(filepath.Join(dir, "metrics.lock.yml"))
	require.NoError(t, err)
	compiled := string(content)

	upload := extractWorkflowStepByName(t, compiled, "Upload agent artifacts")
	assert.NotContains(t, upload, "/tmp/gh-aw/")
	assert.Contains(t, upload, "${{ env.GH_AW_OTEL_METRICS == 'true' && format('{0}/gh-aw/otel-metrics.jsonl', runner.temp) || '' }}")
	assert.Contains(t, upload, "${{ runner.temp }}/gh-aw/aw-*.patch")
	assert.Contains(t, upload, "${{ runner.temp }}/gh-aw/aw-*.bundle")

	emit := strings.Index(compiled, "Emit OTLP job conclusion before artifacts")
	consolidate := strings.Index(compiled, "Consolidate artifacts for ARC/DinD")
	validate := strings.Index(compiled, "id: validate_final_recovery_envelopes")
	uploadStart := strings.Index(compiled, "Upload agent artifacts")
	require.GreaterOrEqual(t, emit, 0)
	require.Greater(t, consolidate, emit)
	require.Greater(t, validate, consolidate)
	require.Greater(t, uploadStart, validate)
	assert.NotContains(t, compiled[validate:uploadStart], "otel-metrics.jsonl")
}

func TestRuntimeModelMetadataConclusionTransport(t *testing.T) {
	for _, id := range []string{"copilot", "claude", "pi"} {
		for _, routed := range []bool{false, true} {
			t.Run(id+"/"+strconv.FormatBool(routed), func(t *testing.T) {
				compiler := newJobBuilderCompiler()
				engine, err := compiler.engines.getAgenticEngine(id)
				require.NoError(t, err)
				data := &WorkflowData{
					Engine:      &EngineConfig{ID: id},
					SafeOutputs: &SafeOutputsConfig{},
				}
				if routed {
					data.Engine.ModelRouting = &CopilotModelRoutingConfig{Goal: "cost", Mode: "balanced"}
				}
				paths := compiler.collectPostAgentOutputs(data, engine, constants.AgentStdioLogPath, nil).artifactPaths
				steps := strings.Join(compiler.buildConclusionSetupSteps(new(appTokenOrigins), compiler.engines, data, compiler.settings.bindConnectorRoutes(data.Connectors.Resolved, data.SafeOutputs)).fragments(), "")
				if routed || id == "copilot" {
					assert.Contains(t, paths, "/tmp/gh-aw/runtime/aw_info.json")
					assert.Contains(t, steps, "if [ -f /tmp/gh-aw/runtime/aw_info.json ]; then cp /tmp/gh-aw/runtime/aw_info.json /tmp/gh-aw/aw_info.json; fi")
					download := strings.Index(steps, "Download agent output artifact")
					require.GreaterOrEqual(t, download, 0)
					assert.Contains(t, steps[download:strings.Index(steps, "Restore runtime model metadata")], "path: /tmp/gh-aw/")
					assert.Less(t, download, strings.Index(steps, "Restore runtime model metadata"))
					assert.Less(t, strings.Index(steps, "Download workflow metadata"), strings.Index(steps, "Restore runtime model metadata"))
				} else {
					assert.NotContains(t, paths, "/tmp/gh-aw/runtime/aw_info.json")
					assert.NotContains(t, steps, "Restore runtime model metadata")
				}
			})
		}
	}
}

func TestWorkflowMetadataConclusionTransport(t *testing.T) {
	for _, id := range []string{"copilot", "claude", "codex", "gemini", "pi", "kiro"} {
		for _, reusable := range []bool{false, true} {
			t.Run(id+"/"+strconv.FormatBool(reusable), func(t *testing.T) {
				for _, ghes := range []bool{false, true} {
					t.Run("ghes/"+strconv.FormatBool(ghes), func(t *testing.T) {
						compiler := withTestJobs(NewFileCompiler(CompilerOptions{GHESCompat: ghes}))
						compiler.settings.configureGHESCompatibility()
						data := &WorkflowData{
							Engine:      &EngineConfig{ID: id},
							SafeOutputs: &SafeOutputsConfig{},
							Triggers:    TriggerSummary{YAML: "workflow_dispatch:"},
						}
						if reusable {
							data.Triggers.YAML = "workflow_call:"
						}
						artifactName := "info"
						if reusable {
							artifactName = "${{ needs.activation.outputs.artifact_prefix }}info"
						}
						steps := strings.Join(compiler.buildConclusionSetupSteps(new(appTokenOrigins), compiler.engines, data, compiler.settings.bindConnectorRoutes(data.Connectors.Resolved, data.SafeOutputs)).fragments(), "")
						download := extractWorkflowStepByName(t, steps, "Download workflow metadata")
						assert.Contains(t, download, "if: always() && needs.activation.result != 'skipped'\n")
						assert.Contains(t, download, "continue-on-error: true")
						assert.Contains(t, download, "name: "+artifactName+"\n")
						assert.Contains(t, download, "path: /tmp/gh-aw/")
						assert.NotContains(t, download, "pattern:")
						assert.NotContains(t, download, "activation\n")
						assert.Contains(t, download, "uses: "+compiler.getActionPin("actions/download-artifact"))
						assert.Less(t, strings.Index(steps, "Download agent output artifact"), strings.Index(steps, "Download workflow metadata"))
					})
				}
			})
		}
	}
}
