//go:build !integration

package workflow

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/lockmanifest"

	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/testutil"
	"github.com/github/gh-aw/pkg/workflow/feature/budgets"
	"github.com/github/gh-aw/pkg/workflow/feature/rungating"
	"github.com/github/gh-aw/pkg/workflow/permissions"
)

func TestAdmissionCompilationSetting(t *testing.T) {
	var activationPermissions, conclusionPermissions any
	for _, repo := range []string{"", "{}", "false", "true"} {
		for _, workflow := range []string{"", "false", "true"} {
			t.Run("repo="+repo+"/workflow="+workflow, func(t *testing.T) {
				root := t.TempDir()
				require.NoError(t, os.MkdirAll(filepath.Join(root, ".github", "workflows"), 0o755))
				if repo != "" {
					config := repo
					if repo != "{}" {
						config = `{"admission":` + repo + `}`
					}
					require.NoError(t, os.WriteFile(filepath.Join(root, RepoConfigFileName), []byte(config), 0o600))
				}
				compiler := NewCompiler(WithNoEmit(true))
				compiler.gitRoot = root
				source := "---\non:\n  workflow_dispatch:\n"
				if workflow != "" {
					source += "  admission: " + workflow + "\n"
				}
				source += "---\nAdmission compilation setting\n"
				data, err := compiler.ParseWorkflowString(source, filepath.Join(root, "workflow.md"))
				require.NoError(t, err)
				enabled := repo == "true" || (repo != "false" && workflow == "true")
				require.Equal(t, workflow == "true", data.Triggers.RunGating.Admission)
				assert.Zero(t, compiler.BatchReport().WarningCount)
				run := compiler.testBuild(t, data, compiler.inputsFor(compiler.split, filepath.Join(root, "workflow.md")))
				output, err := run.compileToYAML(data)
				require.NoError(t, err)
				var header strings.Builder
				inventory := run.compileState.headerInventory(data.Document.UnresolvedActions, lockmanifest.MarkdownMetadata{})
				require.NoError(t, compiler.standaloneSteps().generateManifestHeader(&header, data, inventory))
				manifest, err := lockmanifest.Extract(header.String())
				require.NoError(t, err)
				require.NotNil(t, manifest)
				assert.Equal(t, enabled, manifest.Admission)
				manifestJSON, err := manifest.ToJSON()
				require.NoError(t, err)
				var manifestFields map[string]json.RawMessage
				require.NoError(t, json.Unmarshal([]byte(manifestJSON), &manifestFields))
				assert.Equal(t, strconv.FormatBool(enabled), string(manifestFields["admission"]))
				assert.Contains(t, manifestFields, "admission", "disabled admission must be recorded explicitly")
				roundtrip, err := lockmanifest.Extract("# gh-aw-manifest: " + manifestJSON + "\n")
				require.NoError(t, err)
				assert.Equal(t, manifest, roundtrip)
				emitted := lockJobs(t, output)
				_, admissionJob := emitted["admission"]
				assert.False(t, admissionJob)
				_, callbackJob := emitted["conclusion_admission"]
				assert.False(t, callbackJob)
				activation, exists := emitted["activation"]
				require.True(t, exists)
				conclusion, exists := emitted["conclusion"]
				require.True(t, exists)
				if activationPermissions == nil {
					activationPermissions, conclusionPermissions = activation["permissions"], conclusion["permissions"]
				}
				assert.Equal(t, activationPermissions, activation["permissions"], "admission controls code generation, not job permissions")
				assert.Equal(t, conclusionPermissions, conclusion["permissions"], "admission controls code generation, not job permissions")
				agent, exists := emitted["agent"]
				require.True(t, exists)
				assert.NotEqual(t, "write", agent["permissions"].(map[string]any)["id-token"])
				_, admissionOutput := activation["outputs"].(map[string]any)["admission-result"]
				assert.Equal(t, enabled, admissionOutput)
				assert.NotContains(t, ExtractMapField(conclusion, "outputs"), "admission_compact_session")
				assert.Equal(t, enabled, strings.Contains(extractJobSection(output, "conclusion"), "Report admission conclusion"))
				assert.Equal(t, "write", activation["permissions"].(map[string]any)["id-token"])
				assert.Equal(t, "write", conclusion["permissions"].(map[string]any)["id-token"])
				assert.Equal(t, enabled, strings.Contains(extractJobSection(output, "activation"), "activation_admission.cjs"))
				assert.NotContains(t, output, "needs.admission.")
				assert.Equal(t, enabled, strings.Contains(output, "needs.activation.outputs.admission-"))
				assert.NotContains(t, parseNeedsField(activation["needs"]), "admission")
				var rendered map[string]any
				require.NoError(t, yaml.Unmarshal([]byte(output), &rendered))
				require.IsType(t, map[string]any{}, rendered["on"])
				assert.NotContains(t, rendered["on"].(map[string]any), "admission")
			})
		}
	}
}

func TestAdmissionRejectsInvalidSetting(t *testing.T) {
	for _, value := range []string{`"true"`, "1", "{}", "[]"} {
		t.Run(value, func(t *testing.T) {
			source := "---\non:\n  workflow_dispatch:\n  admission: " + value + "\n---\nTest\n"
			_, err := NewCompiler().ParseWorkflowString(source, filepath.Join(t.TempDir(), "workflow.md"))
			require.Error(t, err)
			assertInvalidAWJSONWarning(t, `{"admission":`+value+`}`)
		})
	}
}

func TestAdmissionOutputGatingCompilesWithLint(t *testing.T) {
	t.Parallel()
	for _, admission := range []bool{false, true} {
		for _, dryRun := range []bool{false, true} {
			for _, variant := range []string{"admission-only", "detection-and-evals"} {
				t.Run("admission="+strconv.FormatBool(admission)+"/dry-run="+strconv.FormatBool(dryRun)+"/"+variant, func(t *testing.T) {
					t.Parallel()
					dir := t.TempDir()
					path := filepath.Join(dir, "admission.md")
					source := "---\non:\n  workflow_dispatch:\n  admission: " + strconv.FormatBool(admission) + "\ntools:\n  github: false\n"
					if variant != "admission-only" {
						source += "safe-outputs:\n  create-issue:\n  threat-detection: true\nevals:\n  - id: completed\n    question: Did the workflow complete?\n"
					}
					source += "---\nAdmission output gating\n"
					require.NoError(t, os.WriteFile(path, []byte(source), 0o600))
					compiler := NewCompiler(WithLint(true))
					compiler.gitRoot = dir
					compiler.readOnly = true
					compiler.skipValidation = true
					compiler.dryRun = dryRun
					require.NoError(t, compiler.CompileWorkflow(path))
					require.Zero(t, compiler.BatchReport().WarningCount)
					lock, err := os.ReadFile(filepath.Join(dir, "admission.lock.yml"))
					require.NoError(t, err)
					require.Equal(t, admission, strings.Contains(string(lock), "needs.activation.outputs.admission-"))

					emitted := lockJobs(t, string(lock))
					_, admissionJob := emitted["admission"]
					assert.False(t, admissionJob)
					_, callbackJob := emitted["conclusion_admission"]
					assert.False(t, callbackJob)
					activation, exists := emitted["activation"]
					require.True(t, exists)
					conclusion, exists := emitted["conclusion"]
					require.True(t, exists)
					assert.Contains(t, parseNeedsField(conclusion["needs"]), "activation")
					conclusionSteps := extractJobSection(string(lock), "conclusion")
					for env, output := range map[string]string{
						"GH_AW_ADMISSION_RESULT":                          "admission-result",
						"GH_AW_ADMISSION_MAX_AI_CREDITS":                  "admission-max-ai-credits",
						"GH_AW_ADMISSION_MAX_AI_CREDITS_THREAT_DETECTION": "admission-max-ai-credits-threat-detection",
						"GH_AW_ADMISSION_MAX_AI_CREDITS_EVALS":            "admission-max-ai-credits-evals",
					} {
						if admission {
							assert.Equal(t, "${{ steps.admission.outputs."+strings.TrimPrefix(output, "admission-")+" }}", activation["outputs"].(map[string]any)[output])
						} else {
							assert.NotContains(t, activation["outputs"], output)
						}
						assert.Equal(t, admission, strings.Contains(conclusionSteps, env+": ${{ needs.activation.outputs."+output+" }}"), env)
					}
					assert.Equal(t, admission, strings.Contains(conclusionSteps, "Report admission conclusion"))
					assert.NotContains(t, ExtractMapField(conclusion, "outputs"), "admission_compact_session")

					jobs := []string{"agent"}
					if variant != "admission-only" {
						jobs = append(jobs, "detection", "evals")
					}
					for _, name := range jobs {
						require.Contains(t, emitted, name)
						steps := extractJobSection(string(lock), name)
						assert.Equal(t, admission && !dryRun && name != "evals", strings.Contains(steps, "GH_AW_ADMISSION_RESULT: ${{ needs.activation.outputs.admission-result }}"), name)
						assert.Equal(t, admission && !dryRun && name != "evals", strings.Contains(steps, "GH_AW_ADMISSION_MAX_AI_CREDITS: ${{ needs.activation.outputs.admission-max-ai-credits"), name)
					}
				})
			}
		}
	}
}

func TestAdmissionRuntimeBudgetSelection(t *testing.T) {
	for _, tc := range []struct {
		name, result, allowance, expected string
		component, invalid                bool
		local                             int64
		evals                             bool
	}{
		{"approved overrides local", "admitted", "111", "111", false, false, 777, false},
		{"approved higher allowance", "admitted", "999", "999", false, false, 777, false},
		{"approved overrides unlimited", "admitted", "111", "111", false, false, -1, false},
		{"disabled retains local", "", "", "777", false, false, 777, false},
		{"disabled retains unlimited", "", "", "-1", false, false, -1, false},
		{"ignored ignores stale allowance", "ignored", "111", "777", false, false, 777, false},
		{"optional absent retains component", "admitted", "", "777", true, false, 777, false},
		{"primary absent blocks", "admitted", "", "", false, true, 777, false},
		{"invalid allowance blocks", "admitted", "12oops", "", false, true, 777, false},
		{"overflow blocks", "admitted", "2147483648", "", false, true, 777, false},
		{"shell payload blocks", "admitted", "$(echo unsafe)", "", false, true, 777, false},
		{"detection selects allowance", "admitted", "111", "111", true, false, 777, false},
		{"evals selects allowance", "admitted", "999", "999", false, false, 777, true},
		{"evals missing optional retains policy", "admitted", "", "777", false, false, 777, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := testRun(testRunPhase(tc.component, tc.evals), &WorkflowData{
				Budgets: budgets.Config{MaxAICredits: budgets.CreditLimit{Numeric: tc.local}},
			})
			script, config := buildMaxAICreditsExport(AWFCommandConfig{Run: data}, `{"apiProxy":{"maxRuns":1,"maxAiCredits":777}}`)
			assert.Equal(t, 1, strings.Count(config, `"maxAiCredits"`))
			assert.Contains(t, config, `"maxAiCredits":${GH_AW_MAX_AI_CREDITS}`)
			resultFile := filepath.Join(t.TempDir(), "budget")
			cmd := exec.Command("bash", "-c", script+"\nprintf '%s' "+buildAWFConfigPrintfArg(config, true)+" > \"$BUDGET_RESULT\"")
			cmd.Env = append(os.Environ(), "GH_AW_ADMISSION_RESULT="+tc.result, "GH_AW_ADMISSION_MAX_AI_CREDITS="+tc.allowance, "GH_AW_MAX_AI_CREDITS=222", "BUDGET_RESULT="+resultFile)
			output, err := cmd.CombinedOutput()
			if tc.invalid {
				require.Error(t, err)
				assert.Contains(t, string(output), "ERR_ADMISSION")
				return
			}
			require.NoError(t, err, "%s", output)
			value, err := os.ReadFile(resultFile)
			require.NoError(t, err)
			assert.JSONEq(t, `{"apiProxy":{"maxRuns":1,"maxAiCredits":`+tc.expected+`}}`, string(value))
			for _, withheld := range []string{"777", "111", "999", "222"} {
				assert.NotContains(t, string(output), withheld)
			}
		})
	}
}

func TestAdmissionComponentBudgetOutputs(t *testing.T) {
	for _, tc := range []struct {
		name, output     string
		detection, evals bool
	}{
		{"agent", "admission-max-ai-credits", false, false},
		{"detection", "admission-max-ai-credits-threat-detection", true, false},
		{"evals", "admission-max-ai-credits-evals", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := map[string]string{}
			applyDefaultMaxAICreditsEnvToMap(env, testRun(tc.name, &WorkflowData{
				Triggers: TriggerSummary{RunGating: rungating.Resolved{Admission: true}},
				Budgets:  budgets.Config{MaxAICredits: budgets.CreditLimit{Numeric: 777}},
			}))
			assert.Equal(t, "${{ needs.activation.outputs."+tc.output+" }}", env["GH_AW_ADMISSION_MAX_AI_CREDITS"])
			assert.Equal(t, "${{ needs.activation.outputs.admission-result }}", env["GH_AW_ADMISSION_RESULT"])
			for _, disabled := range []*EngineRun{
				testRun(tc.name, &WorkflowData{Budgets: budgets.Config{MaxAICredits: budgets.CreditLimit{Numeric: 777}}}),
				testRun(tc.name, &WorkflowData{Triggers: TriggerSummary{RunGating: rungating.Resolved{Admission: true}.DryRun()}}),
			} {
				env := map[string]string{}
				applyDefaultMaxAICreditsEnvToMap(env, workflowEngineSettings(disabled))
				assert.NotContains(t, env, "GH_AW_ADMISSION_RESULT")
				assert.NotContains(t, env, "GH_AW_ADMISSION_MAX_AI_CREDITS")
			}
		})
	}
}

func TestAdmissionSessionOutputs(t *testing.T) {
	for _, daily := range []bool{false, true} {
		activity := buildUsageActivityGenerationStep(func(action string) string { return action }, usageActivity{admission: true, daily: daily})
		step := parseGeneratedSteps(t, renderedSharedStep(activity))[0]
		for env, output := range map[string]string{
			"GH_AW_ADMISSION_RESULT":                          "admission-result",
			"GH_AW_ADMISSION_MAX_AI_CREDITS":                  "admission-max-ai-credits",
			"GH_AW_ADMISSION_MAX_AI_CREDITS_THREAT_DETECTION": "admission-max-ai-credits-threat-detection",
			"GH_AW_ADMISSION_MAX_AI_CREDITS_EVALS":            "admission-max-ai-credits-evals",
		} {
			assert.Subset(t, step["env"], map[string]any{env: "${{ needs.activation.outputs." + output + " }}"})
		}
	}
}

func TestAdmissionComponentExecutionWiring(t *testing.T) {
	for _, engine := range []string{"copilot", "claude", "codex", "pi"} {
		for _, dryRun := range []bool{false, true} {
			t.Run(engine+"/dry-run="+strconv.FormatBool(dryRun), func(t *testing.T) {
				runGating := rungating.Resolved{Admission: true}
				if dryRun {
					runGating = runGating.DryRun()
				}
				data := &WorkflowData{
					Triggers:    TriggerSummary{RunGating: runGating},
					Budgets:     budgets.Config{MaxAICredits: budgets.CreditLimit{Numeric: 777}},
					Engine:      &EngineConfig{ID: engine},
					SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}},
				}
				compiler := newJobBuilderCompiler()
				evals := strings.Join(evalsDecisionSteps(compiler, data), "")
				assert.NotContains(t, evals, "GH_AW_ADMISSION_MAX_AI_CREDITS")
				assert.NotContains(t, evals, "GH_AW_ADMISSION_RESULT")
				assert.NotContains(t, evals, "needs.activation.outputs.admission-max-ai-credits-threat-detection")
				assert.NotContains(t, evals, "GH_AW_MAX_AI_CREDITS")
				for _, external := range []bool{false, true} {
					data.WorkflowPolicy.Features = map[string]any{string(constants.GHAWDetectionFeatureFlag): external}
					detection := strings.Join(compiler.buildDetectionJobSteps(data, activationResult{hasActivation: true}), "")
					assert.Equal(t, !dryRun, strings.Contains(detection, "GH_AW_ADMISSION_MAX_AI_CREDITS: ${{ needs.activation.outputs.admission-max-ai-credits-threat-detection }}"))
					assert.Equal(t, !dryRun, strings.Contains(detection, "GH_AW_ADMISSION_RESULT: ${{ needs.activation.outputs.admission-result }}"))
					assert.NotContains(t, detection, "needs.activation.outputs.admission-max-ai-credits-evals")
					assert.Contains(t, detection, `GH_AW_MAX_AI_CREDITS="$GH_AW_ADMISSION_MAX_AI_CREDITS"`)
				}
			})
		}
	}
}

func TestAdmissionRuntimeWiring(t *testing.T) {
	t.Setenv("GH_AW_DEFAULT_ADMISSION_URL", "https://compiler-process.invalid/api/admission")
	t.Setenv("GH_AW_ADMISSION_WORKFLOW_HASH", "compiler-process-hash")
	dir := testutil.TempDir(t, "admission-runtime-*")
	file := filepath.Join(dir, "admission.md")
	require.NoError(t, os.WriteFile(file, []byte("---\non:\n  workflow_dispatch:\n  admission: true\n  stale-check: false\nsafe-outputs:\n  add-comment:\n    max: 1\n---\nAdmission runtime\n"), 0o644))
	compiler := NewCompiler()
	require.NoError(t, compiler.CompileWorkflow(file))
	content, err := os.ReadFile(stringutil.MarkdownToLockFile(file))
	require.NoError(t, err)
	yaml := string(content)
	for _, fragment := range []string{
		"id: admission", "id-token: write", "activation_admission.cjs",
		"vars.GH_AW_DEFAULT_ADMISSION_URL != ''",
		"GH_AW_DEFAULT_ADMISSION_URL: ${{ vars.GH_AW_DEFAULT_ADMISSION_URL }}",
		"GH_AW_DEFAULT_ADMISSION_AUDIENCE: ${{ vars.GH_AW_DEFAULT_ADMISSION_AUDIENCE }}",
		"GH_AW_DEFAULT_ADMISSION_ON_OUTAGE: ${{ vars.GH_AW_DEFAULT_ADMISSION_ON_OUTAGE }}",
		"GH_AW_INFO_WORKFLOW_ID: ${{ job.workflow_ref }}",
		"GITHUB_ACTOR: ${{ github.actor }}", "GITHUB_TRIGGERING_ACTOR: ${{ github.triggering_actor }}",
	} {
		assert.Contains(t, yaml, fragment)
	}

	assert.NotContains(t, yaml, "compiler-process.invalid")
	assert.NotContains(t, yaml, "compiler-process-hash")
	hashPattern := regexp.MustCompile(`GH_AW_ADMISSION_WORKFLOW_HASH: "([0-9a-f]{64}):([0-9a-f]{64})"`)
	hashes := hashPattern.FindStringSubmatch(yaml)
	require.Len(t, hashes, 3)
	assert.Contains(t, yaml, `"frontmatter_hash":"`+hashes[1]+`"`)
	assert.Contains(t, yaml, `"body_hash":"`+hashes[2]+`"`)
	assert.Contains(t, yaml, strings.Join([]string{
		"            await require(require('node:path').join(process.env.RUNNER_TEMP, 'gh-aw', 'actions', 'activation_admission.cjs')).main(core, github, context, exec, io, getOctokit);",
	}, "\n"))
	assert.Contains(t, yaml, conditions.StripExpressionWrapper(admissionDailyAICFallbackIfExpr))
	emitted := lockJobs(t, yaml)
	_, exists := emitted["admission"]
	require.False(t, exists)
	activation, exists := emitted["activation"]
	require.True(t, exists)
	assert.NotContains(t, parseNeedsField(activation["needs"]), "admission")
	assert.NotContains(t, yaml, "needs.admission.")
	assert.NotContains(t, activation["if"], "GH_AW_DEFAULT_ADMISSION_URL")
	assert.Equal(t, "write", activation["permissions"].(map[string]any)["id-token"])
	assert.NotContains(t, activation["env"], "GH_AW_ADMISSION_RESULT")
	_, activationSteps, found := strings.Cut(extractJobSection(yaml, "activation"), "\n    steps:\n")
	require.True(t, found)
	assert.Contains(t, activationSteps, "id: admission\n        if: vars.GH_AW_DEFAULT_ADMISSION_URL != ''")
	assert.Contains(t, activationSteps, "activation_admission.cjs")
	assert.Contains(t, activationSteps, "daily-ai-credits-workflow-guardrail")
	assert.Less(t, strings.Index(activationSteps, "activation_admission.cjs"), strings.Index(activationSteps, "daily-ai-credits-workflow-guardrail"))
	conclusion, exists := emitted["conclusion"]
	require.True(t, exists)
	assert.Equal(t, "write", conclusion["permissions"].(map[string]any)["id-token"])
	conclusionSteps := extractJobSection(yaml, "conclusion")
	assert.Contains(t, conclusionSteps, "conclusion_admission.cjs")
	assert.NotContains(t, conclusionSteps, "Prepare admission conclusion metadata")
	assert.NotContains(t, conclusionSteps, "GH_AW_ADMISSION_COMPACT_SESSION")
	assert.NotContains(t, conclusion["outputs"], "admission_compact_session")
	assert.NotContains(t, conclusion["outputs"], "usage_artifact_id")
	assert.NotContains(t, conclusion["outputs"], "usage_artifact_retry_id")
	assert.Less(t, strings.Index(conclusionSteps, "Generate usage activity summary and unified session"), strings.Index(conclusionSteps, "Upload usage artifact"))
	assert.Greater(t, strings.Index(conclusionSteps, "Retry upload usage artifact"), strings.Index(conclusionSteps, "Upload usage artifact"))
	assert.Less(t, strings.Index(conclusionSteps, "Retry upload usage artifact"), strings.Index(conclusionSteps, "Report admission conclusion"))
	assert.Contains(t, conclusionSteps, "GH_AW_USAGE_ARTIFACT_ID: ${{ steps.upload-usage-artifact.outputs.artifact-id }}")
	assert.Contains(t, conclusionSteps, "GH_AW_USAGE_ARTIFACT_RETRY_ID: ${{ steps.upload-usage-artifact-retry.outputs.artifact-id }}")
	assert.Contains(t, conclusionSteps, "GH_AW_ADMISSION_WORKFLOW_HASH: \""+hashes[1]+":"+hashes[2]+"\"")
	assert.Contains(t, conclusionSteps, "name: Report admission conclusion\n        if: always() && vars.GH_AW_DEFAULT_ADMISSION_URL != ''\n        continue-on-error: true\n        timeout-minutes: 2\n")
	_, exists = emitted[string(constants.ConclusionAdmissionJobName)]
	require.False(t, exists)
	for name, job := range emitted {
		if name == "activation" {
			assert.Equal(t, "${{ steps.admission.outputs.max-ai-credits }}", job["outputs"].(map[string]any)["admission-max-ai-credits"])
		}
		encoded, err := json.Marshal(job)
		require.NoError(t, err)
		for _, fragment := range []string{"admission-aic", "admission_budget.cjs"} {
			assert.NotContains(t, string(encoded), fragment, "job %s", name)
		}
		if name != "conclusion" && name != "activation" {
			assert.NotContains(t, string(encoded), "steps.admission.outputs", "job %s", name)
			assert.NotContains(t, string(encoded), "GH_AW_ADMISSION_WORKFLOW_HASH", "job %s", name)
		}
	}

	require.NoError(t, os.WriteFile(file, []byte("---\non:\n  workflow_dispatch:\n  admission: true\n  stale-check: false\nsafe-outputs:\n  add-comment:\n    max: 1\n---\nChanged admission prompt\n"), 0o644))
	require.NoError(t, NewCompiler().CompileWorkflow(file))
	changed, err := os.ReadFile(stringutil.MarkdownToLockFile(file))
	require.NoError(t, err)
	changedHashes := hashPattern.FindStringSubmatch(string(changed))
	require.Len(t, changedHashes, 3)
	assert.Equal(t, hashes[1], changedHashes[1])
	assert.NotEqual(t, hashes[2], changedHashes[2], "Prompt changes must invalidate workflow-content caches")
}

func TestAdmissionConclusionWorkQueueParticipant(t *testing.T) {
	compiler := newJobBuilderCompiler()
	compiler.compileState.features.admission = true
	data := &WorkflowData{
		Tools:       &ToolsConfig{WorkQueue: workQueueWorkerSlice()},
		Document:    WorkflowDocument{FrontmatterHash: strings.Repeat("a", 64), BodyHash: strings.Repeat("b", 64)},
		SafeOutputs: &SafeOutputsConfig{},
	}
	job, err := compiler.buildConclusionJob(data, "agent", []string{"safe_outputs"})
	require.NoError(t, err)
	require.NotNil(t, job)
	assert.Contains(t, job.Permissions.RenderToYAML(), "id-token: write")
	steps := strings.Join(job.stepFragments(), "")
	for _, name := range []string{"Generate usage activity summary and unified session", "Report admission conclusion", "Upload usage artifact"} {
		assert.Equal(t, 1, strings.Count(steps, "name: "+name+"\n"))
	}
	assert.Less(t, strings.Index(steps, `await main("terminate");`), strings.Index(steps, "Generate usage activity summary and unified session"))
	assert.Less(t, strings.Index(steps, "Generate usage activity summary and unified session"), strings.Index(steps, "Upload usage artifact"))
	assert.Greater(t, strings.Index(steps, "Retry upload usage artifact"), strings.Index(steps, "Upload usage artifact"))
	assert.Less(t, strings.Index(steps, "Retry upload usage artifact"), strings.Index(steps, "Report admission conclusion"))
}

func TestAdmissionConclusionUploadOrdering(t *testing.T) {
	for _, worker := range []bool{false, true} {
		data := &WorkflowData{SafeOutputs: &SafeOutputsConfig{}}
		if worker {
			data.Tools = &ToolsConfig{WorkQueue: workQueueWorkerSlice()}
		}
		job, err := newJobBuilderCompiler().buildConclusionJob(data, "agent", nil)
		require.NoError(t, err)
		require.NotNil(t, job)
		steps := strings.Join(job.stepFragments(), "")
		previous := -1
		for _, name := range []string{
			"Generate usage activity summary and unified session",
			"Upload usage artifact",
			"Wait before retrying usage artifact upload",
			"Retry upload usage artifact",
		} {
			index := strings.Index(steps, "      - name: "+name+"\n")
			require.Greater(t, index, previous, "%s must follow preceding publication steps", name)
			previous = index
		}
		assert.NotContains(t, steps, "Report admission conclusion")
	}
}

func TestConclusionAdmissionRequiresValidWorkflowHashes(t *testing.T) {
	for _, tc := range []struct {
		name            string
		frontmatterHash string
		bodyHash        string
	}{
		{name: "missing frontmatter hash", bodyHash: strings.Repeat("b", 64)},
		{name: "short body hash", frontmatterHash: strings.Repeat("a", 64), bodyHash: strings.Repeat("b", 63)},
		{name: "uppercase hash", frontmatterHash: strings.Repeat("A", 64), bodyHash: strings.Repeat("b", 64)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			compiler := newJobBuilderCompiler()
			compiler.compileState.features.admission = true
			_, err := compiler.buildConclusionJob(&WorkflowData{
				DisplayName: "test",
				SafeOutputs: &SafeOutputsConfig{},
				Document:    WorkflowDocument{FrontmatterHash: tc.frontmatterHash, BodyHash: tc.bodyHash},
			}, "agent", nil)
			require.EqualError(t, err, "admission requires 64-character lowercase SHA-256 workflow hashes")
		})
	}
}

func TestAdmissionJobCannotBeCustomized(t *testing.T) {
	for _, name := range []string{"admission", "conclusion_admission"} {
		for _, config := range []map[string]any{
			{}, {"if": "always()"}, {"needs": "agent"}, {"env": map[string]any{"UNTRUSTED": "value"}},
			{"permissions": map[string]any{"contents": "write"}}, {"continue-on-error": true},
			{"setup-steps": []any{map[string]any{"run": "echo unsafe"}}},
			{"pre-steps": []any{map[string]any{"run": "echo unsafe"}}},
			{"steps": []any{map[string]any{"run": "echo unsafe"}}},
		} {
			data := &WorkflowData{Jobs: map[string]any{name: config}}
			compiler := newJobBuilderCompiler()
			require.ErrorContains(t, compiler.applyBuiltinJobPreSteps(compiler.jobManager, data), "jobs."+name+" is compiler-owned")
			require.ErrorContains(t, compiler.applyBuiltinJobAugmentations(compiler.jobManager, data), "jobs."+name+" is compiler-owned")
		}
	}

}

func TestAdmissionActivationOrderingAndEligibility(t *testing.T) {
	for _, admission := range []bool{false, true} {
		t.Run(strconv.FormatBool(admission), func(t *testing.T) {
			compiler := NewCompiler(WithNoEmit(true))
			root := t.TempDir()
			compiler.gitRoot = root
			source := `---
on:
  admission: ` + strconv.FormatBool(admission) + `
  pull_request:
    types: [opened]
  roles: [triage]
jobs:
  activation:
    pre-steps:
      - name: Author pre-step
        run: echo author-pre-step
    steps:
      - name: Author step
        run: echo author-step
---
Admission ordering
`
			data, err := compiler.ParseWorkflowString(source, filepath.Join(root, "workflow.md"))
			require.NoError(t, err)
			output, err := compiler.CompileToYAML(data, filepath.Join(root, "workflow.md"))
			require.NoError(t, err)
			emitted := lockJobs(t, output)
			activation, exists := emitted["activation"]
			require.True(t, exists)
			assert.Equal(t, []string{"pre_activation"}, parseNeedsField(activation["needs"]))
			assert.Contains(t, activation["if"], "needs.pre_activation.outputs.activated == 'true'")
			assert.NotContains(t, activation["if"], "admission")
			assert.NotContains(t, activation["if"], "cancelled()")
			steps := extractJobSection(output, "activation")
			if admission {
				check := strings.Index(steps, "name: Check workflow admission")
				require.NotEqual(t, -1, check)
				assert.Less(t, strings.Index(steps, "id: setup"), check)
				for _, later := range []string{"name: Author pre-step", "name: Author step", "id: daily-ai-credits-workflow-guardrail"} {
					require.Contains(t, steps, later)
					assert.Less(t, check, strings.Index(steps, later), later)
				}
			} else {
				assert.NotContains(t, steps, "id: admission")
			}
			agent, exists := emitted["agent"]
			require.True(t, exists)
			assert.NotEqual(t, "write", agent["permissions"].(map[string]any)["id-token"])
		})
	}
}

func TestAdmissionRejectsFrontmatterHooks(t *testing.T) {
	for _, name := range []string{"admission", "conclusion_admission"} {
		for _, hook := range []string{"setup-steps", "pre-steps", "steps"} {
			t.Run(name+"/"+hook, func(t *testing.T) {
				file := filepath.Join(t.TempDir(), "workflow.md")
				source := "---\non: workflow_dispatch\njobs:\n  " + name + ":\n    " + hook + ":\n      - run: echo author-hook\n---\nTest\n"
				require.NoError(t, os.WriteFile(file, []byte(source), 0o644))
				require.ErrorContains(t, NewCompiler().CompileWorkflow(file), "jobs."+name+" is compiler-owned")
			})
		}
	}
}

func TestAdmissionRejectsCodeGenerationSwitch(t *testing.T) {
	file := filepath.Join(testutil.TempDir(t, "admission-unsupported-gate-*"), "workflow.md")
	for _, value := range []string{"false", "true"} {
		t.Run(value, func(t *testing.T) {
			source := "---\non: workflow_dispatch\nadmission-gate: " + value + "\n---\nTest workflow\n"
			require.NoError(t, os.WriteFile(file, []byte(source), 0o644))
			err := NewCompiler().CompileWorkflow(file)
			require.ErrorContains(t, err, "admission-gate", "admission-gate is unsupported")
		})
	}
}

func TestAdmissionRepositoryReusableCallerPermissions(t *testing.T) {
	files, err := filepath.Glob("../../.github/workflows/*.yml")
	require.NoError(t, err)
	callers := 0
	for _, file := range files {
		if strings.HasSuffix(file, ".lock.yml") {
			continue
		}
		workflow, err := readWorkflowYAML(file)
		require.NoError(t, err)
		jobs, ok := workflow["jobs"].(map[string]any)
		require.True(t, ok, file)
		for name, value := range jobs {
			job, ok := value.(map[string]any)
			require.True(t, ok, "%s/%s", file, name)
			uses, _ := job["uses"].(string)
			if !strings.HasPrefix(uses, "./.github/workflows/") || !strings.HasSuffix(uses, ".lock.yml") {
				continue
			}
			perms := permissions.NewParserFromValue(job["permissions"]).ToPermissions()
			level, exists := perms.Get(PermissionIdToken)
			assert.True(t, exists, "%s/%s must permit the callee's admission OIDC", file, name)
			assert.Equal(t, PermissionWrite, level, "%s/%s", file, name)
			callers++
		}
	}
	require.NotZero(t, callers, "must cover the repository's hand-authored reusable callers")
}

func TestAdmissionReusableCallerPermissionsWithStaleWorkerLock(t *testing.T) {
	t.Setenv("GH_AW_WORKFLOWS_DIR", "")
	dir := filepath.Join(testutil.TempDir(t, "admission-reusable-*"), ".github", "workflows")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	worker := filepath.Join(dir, "worker.md")
	require.NoError(t, os.WriteFile(worker, []byte("---\non:\n  workflow_call: {}\n---\nWorker\n"), 0o644))
	for _, staleLock := range []bool{false, true} {
		if staleLock {
			require.NoError(t, os.WriteFile(stringutil.MarkdownToLockFile(worker), []byte("on:\n  workflow_call: {}\njobs:\n  activation:\n    permissions:\n      contents: read\n    runs-on: ubuntu-latest\n    steps:\n      - run: echo old-worker\n"), 0o644))
		}
		imported, err := extractCallWorkflowPermissionImport(new(workflowReadRecorder), "worker", filepath.Join(dir, "caller.md"))
		require.NoError(t, err)
		require.NotNil(t, imported)
		assert.Contains(t, imported.permissions.RenderToYAML(), "id-token: write")
	}
}
