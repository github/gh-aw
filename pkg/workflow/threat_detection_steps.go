// Package workflow - step builders for the bundled and custom-only threat detection flows.
package workflow

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/typeutil"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/agentrun"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
)

type detectionCustomSteps struct {
	pre, post jobsteps.List
}

func (custom detectionCustomSteps) fill(list *jobsteps.List) error {
	if custom.pre.Len() > 0 {
		if err := list.Fill("detection", "pre-detection", custom.pre); err != nil {
			return err
		}
	}
	if custom.post.Len() > 0 {
		return list.Fill("detection", "post-detection", custom.post)
	}
	return nil
}

// assembleDetectionSteps uses the build's engine binding, including any separate detector.
func (c *compilation) assembleDetectionSteps(slots *[]jobsteps.Slot, engines engineBinding, data *WorkflowData, detector preparedDetector, prompt activationResult, hasSetup bool, precedingSteps ...string) ([]string, detectionCustomSteps) { //nolint:largefunc // Detection step order remains intentionally explicit.
	threatLog.Print("Building threat detection steps for detection job")
	if data.SafeOutputs == nil || data.SafeOutputs.ThreatDetection == nil {
		return nil, detectionCustomSteps{}
	}

	config := data.SafeOutputs.ThreatDetection
	custom := detectionCustomSteps{pre: buildCustomThreatDetectionSteps(config.Steps), post: buildCustomThreatDetectionSteps(config.PostSteps)}
	var steps []string
	add := func(items ...actions.Step) {
		*slots = append(*slots, generatedAt(len(precedingSteps)+len(steps), items...))
	}
	engineEnabled := !config.EngineDisabled
	engineID := engines.getThreatDetectionEngineID(data)
	add(buildResetDetectionResultsStep(data.Runner.IsArcDind(), hasSetup),
		executionEvidenceStep("detection", detectionExecutionEvidencePath),
		buildClearInheritedCopilotSessionStateStep(), buildCleanFirewallDirsStep())

	// Step 2: Pull AWF container images - the detection engine runs inside AWF (firewall),
	// so pre-pulling the containers speeds up execution and avoids on-demand pulls.
	//
	// Bundled detection does not call MCP setup, so emit the download step here.
	if engineEnabled {
		if step := c.buildPullAWFContainersStep(engines, data); step != nil {
			add(step)
		}
	}

	// Step 2: Detection guard - determines whether detection should run
	add(buildDetectionGuardStep(hasSetup))

	// Step 3: Clear MCP configuration files so the detection engine runs without MCP servers
	if engineEnabled {
		add(buildClearMCPConfigStep())
	}

	// Step 4: Prepare files - copies agent output files to expected paths
	add(buildPrepareDetectionFilesStep(prompt, len(pullRequestArtifactImageStagingTypes(data.SafeOutputs)) > 0, engineEnabled))
	if engineEnabled && len(data.SafeOutputs.ThreatDetection.NpmLockfilePackages) > 0 {
		add(buildNpmLockfileMetadataStep(data.Network, effectiveFirewallConfig(data.Sandbox, data.Network), len(customAWFArgs(data.Sandbox, data.Network)) > 0, config.NpmLockfilePackages))
	}

	// Step 5: Custom pre-steps if configured (run before engine execution)
	if custom.pre.Len() > 0 {
		*slots = append(*slots, jobsteps.Slot{Name: "pre-detection", Before: len(precedingSteps) + len(steps)})
	}

	if engineEnabled {
		// Bundled detector execution

		// Step 7: Install AWF binary (required for the detection AWF invocation)
		if awf := c.buildInstallAWFForExternalDetectorStep(data); awf != nil {
			var setup agentResult
			var text strings.Builder
			awf.emit(&setup, &text)
			*slots = append(*slots, setup.generatedSlots(len(precedingSteps)+len(steps))...)
			steps = append(steps, text.String())
		}

		// Step 8: Install the selected agentic engine binary for threat-detect execution
		var install agentResult
		lines := c.installDetectorEngine(&install, engines, data, engineID, detector.setup)
		*slots = append(*slots, install.generatedSlots(len(precedingSteps)+len(steps))...)
		steps = append(steps, lines...)

		// Step 9: Prepare any engine-specific config files needed by threat-detect.
		if codex, ok := builtinEngine(engineID).(*CodexEngine); ok {
			run := detector.setup
			config := codex.detectorConfigurationStep(run, useCodexDetectorAWFSandbox(data, engineID))
			add(config)
		}

		// Step 11: Run threat-detect under AWF with a read-write mount for the result file
		add(c.executeDetectorEngine(engines, data, engineID, detector.execution)...)

		// Collect staged results before post-steps, accounting, upload, and conclusion.
		if detectorUsesHostPublication(engineID) || useCodexDetectorAWFSandbox(data, engineID) {
			add(buildPublishDetectionCandidateStep(data.SafeOutputs))
		} else if data.Runner.IsArcDind() {
			add(buildCollectArcDindDetectionResultsStep())
		}
	}

	logData := detectionBaseOptions(data, "", c.detectorSetupPins())
	logData.CodexDetectorAWFSandbox = useCodexDetectorAWFSandbox(data, engineID)
	if copyLogs := buildCopyDetectionFirewallLogsStep(agentrun.DetectionSettings(data, logData)); copyLogs != nil {
		add(copyLogs)
	}
	if custom.post.Len() > 0 {
		*slots = append(*slots, jobsteps.Slot{Name: "post-detection", Before: len(precedingSteps) + len(steps)})
	}

	scriptRef := c.getCachedActionPin("actions/github-script")
	uploadRef := c.getActionPin("actions/upload-artifact")
	artifact := artifactPrefixExprForAgentDownstreamJob(data.Triggers.YAML) + constants.DetectionArtifactName.String()
	var publication []actions.Step
	if !engineEnabled {
		// Custom-only scanners must not publish raw logs.
		publication = append(publication, buildDetectionConclusionStep(config, scriptRef))
	} else {
		validate := actions.RunStep{Run: `"${GH_AW_NODE:-node}" "${RUNNER_TEMP}/gh-aw/actions/validate_threat_detection_results.cjs" ` + constants.ThreatDetectionDir}
		validate.Name = "Validate threat detection verdict files"
		validate.ID = "validate_detection_results"
		validate.If = actions.Context(detectionArtifactsRedactedCondition + " && steps.detection_staging_reset.outcome == 'success'")
		validate.SetEnv("DETECTION_AGENTIC_EXECUTION_OUTCOME", actions.Literal("${{ steps.detection_agentic_execution.outcome }}"))
		publication = append(publication, validate, buildUploadDetectionArtifactStep(uploadRef, artifact, workflowFirewallEnabled(data)), buildExternalDetectorConcludeStep(config, data.Runner.IsArcDind(), c.hasExternalDetectorAWFInstallStep(data)))
	}
	publication = append(publication, buildUploadSkippedDetectionEvidenceStep(uploadRef, artifact))
	accounting := buildDetectionTokenUsageSummaryStep(scriptRef)
	// Scan only the detector job, including setup and the remaining installation scripts.
	var typed jobsteps.List
	for _, slot := range *slots {
		typed.Append(generatedSteps(slot.Steps))
	}
	typed.Append(custom.pre)
	typed.Append(custom.post)
	typed.Append(generatedSteps(publication))
	typed.Append(jobsteps.Generated(accounting, nil))
	secrets := typed.Secrets(data.Env.YAML, strings.Join(precedingSteps, ""), strings.Join(steps, "")).Static
	// Accounting reads logs and creates new artifacts. Redact both before use.
	add(buildDetectionSecretRedactionStep(scriptRef, secrets, "redact_detection_logs"), accounting, buildDetectionSecretRedactionStep(scriptRef, secrets, "redact_detection_artifacts"))
	add(publication...)
	return steps, custom
}

const detectionSkippedCondition = "always() && steps.detection_guard.outputs.run_detection == 'false'"

func buildNpmLockfileMetadataStep(netCfg NetworkPermissions, firewall *FirewallConfig, customArgs bool, packages []string) actions.RunStep {
	const registry = "registry.npmjs.org"
	restricted := firewall != nil && (firewall.SSLBump || len(firewall.AllowURLs) > 0)
	allowed := !customArgs && !restricted && (slices.Contains(netCfg.Allowed, registry) || slices.Contains(netCfg.Allowed, "node"))
	for _, rule := range GetBlockedDomains(&netCfg) {
		suffix := strings.TrimPrefix(strings.ToLower(rule), "*.")
		// Treat unfamiliar rules as a denial rather than bypassing runner policy.
		if strings.ContainsAny(suffix, "*:/?$[]") || registry == suffix || strings.HasSuffix(registry, "."+suffix) {
			allowed = false
		}
	}
	step := actions.RunStep{Run: `"${GH_AW_NODE:-node}" "${RUNNER_TEMP}/gh-aw/actions/stage_npm_metadata.cjs"`}
	step.Name = "Stage public npm metadata for lockfile verification"
	step.If = actions.Context(detectionPreparedCondition + " && needs.agent.outputs.has_patch == 'true'")
	step.ContinueOnError = actions.Boolean(true)
	step.SetEnv("NPM_LOCKFILE_PACKAGES", actions.Literal(strings.Join(packages, " ")))
	step.SetEnv("NPM_METADATA_ALLOWED", actions.Literal(strconv.FormatBool(allowed)))
	return step
}

const detectionLogsRedactedCondition = detectionPreparedCondition + " && steps.redact_detection_logs.outcome == 'success'"
const detectionArtifactsRedactedCondition = detectionLogsRedactedCondition + " && steps.redact_detection_artifacts.outcome == 'success'"
const detectionConclusionCondition = detectionSkippedCondition + " || (" + detectionArtifactsRedactedCondition + ")"

func buildDetectionSecretRedactionStep(ref string, secretReferences []string, id string) actions.ActionStep {
	// Include rotated and extensionless firewall logs in directory uploads.
	step := runnerTempScriptStep(ref, `const { setupGlobals } = require('`+SetupActionDestination+`/setup_globals.cjs');
setupGlobals(core, github, context, exec, io, getOctokit);
const { main } = require('`+SetupActionDestination+`/redact_secrets.cjs');
const { persistDetectionMasks } = require('`+SetupActionDestination+`/detection_mask_state.cjs');
await main({ additionalDirectories: [`+strconv.Quote(detectionFirewallLogsDir)+`], persistDetectionMasks });
`)
	step.Name = "Redact secrets in detection " + strings.TrimPrefix(id, "redact_detection_")
	step.ID = actions.StepID(id)
	step.If = actions.Context(detectionStepCondition)
	if len(secretReferences) > 0 {
		step.SetEnv("GH_AW_SECRET_NAMES", actions.Literal(strings.Join(secretReferences, ",")))
		for _, name := range secretReferences {
			step.SetEnv("SECRET_"+name, actions.Literal("${{ secrets."+name+" }}"))
		}
	}
	return step
}

// Continue after failures other than setup, when the runtime scripts are available.
func detectionSetupCondition(hasSetup bool) string {
	if hasSetup {
		return "always() && steps.setup.outcome == 'success'"
	}
	return "always()"
}

// buildDetectionGuardStep checks the agent job's outputs even after failures.
// Skipping the guard leaves run_detection unset, disabling both downstream branches.
func buildDetectionGuardStep(hasSetup bool) actions.RunStep {
	step := actions.RunStep{Run: `if [[ -n "$OUTPUT_TYPES" || "$HAS_PATCH" == "true" ]]; then
  echo "run_detection=true" >> "$GITHUB_OUTPUT"
  echo "Detection will run: output_types=$OUTPUT_TYPES, has_patch=$HAS_PATCH"
else
  echo "run_detection=false" >> "$GITHUB_OUTPUT"
  echo "Detection skipped: no agent outputs or patches to analyze"
fi
`}
	step.Name = "Check if detection needed"
	step.ID = "detection_guard"
	step.If = actions.Context(detectionSetupCondition(hasSetup))
	step.SetEnv("OUTPUT_TYPES", actions.Literal("${{ needs.agent.outputs.output_types }}"))
	step.SetEnv("HAS_PATCH", actions.Literal("${{ needs.agent.outputs.has_patch }}"))
	return step
}

// buildClearMCPConfigStep creates a step that removes MCP configuration files.
// This ensures the detection engine runs without any MCP servers.
func buildClearMCPConfigStep() actions.RunStep {
	step := actions.RunStep{Run: `rm -f "${RUNNER_TEMP}/gh-aw/mcp-config/mcp-servers.json"
rm -f "$HOME/.copilot/mcp-config.json"
rm -f "$GITHUB_WORKSPACE/.gemini/settings.json"
`}
	step.Name = "Clear MCP Config for detection"
	step.If = actions.Context(detectionStepCondition)
	return step
}

func buildClearInheritedCopilotSessionStateStep() actions.RunStep {
	step := actions.RunStep{Run: "rm -rf " + shellEscapeArg(constants.TmpSandboxAgentLogsDir+"copilot-session-state")}
	step.Name = "Clear inherited Copilot session state"
	return step
}

// buildCleanFirewallDirsStep removes inherited firewall logs before Detection so
// main-agent usage records cannot be attributed to the detector.
func buildCleanFirewallDirsStep() actions.RunStep {
	step := actions.RunStep{Run: fmt.Sprintf("rm -rf %s\nrm -rf %s\nrm -rf %s\n", constants.AWFProxyLogsDir, constants.AWFAuditDir, constants.TmpGhAwDirSlash+"sandbox/firewall-audit-logs")}
	step.Name = "Clean stale firewall files from agent artifact"
	return step
}

// detectionFirewallLogsDir is the directory (relative to ThreatDetectionDir) where the
// detection job's own AWF firewall proxy/audit logs are copied before upload. Namespacing
// them under threat-detection/ (rather than uploading the raw AWFProxyLogsDir/AWFAuditDir
// paths directly) avoids colliding with the agent job's identically-named firewall log
// files when both artifacts are extracted into the same /tmp/gh-aw/ root in the conclusion
// job — and matches the layout collect_usage_artifact_files.sh expects for detection usage.
const detectionFirewallLogsDir = constants.ThreatDetectionDir + "/sandbox/firewall"

// buildCopyDetectionFirewallLogsStep creates a step that copies the detection AWF run's
// own proxy/audit logs (written to the same well-known AWFProxyLogsDir/AWFAuditDir paths
// the agent job uses) into the threat-detection working directory. Without this, the
// detection job's firewall/api-proxy token-usage data never leaves its ephemeral runner:
// it is not part of any uploaded artifact, so the usage artifact and the AI-credits budget
// cap have nothing to observe for the detection phase (see gh-aw#54047/#54046).
func buildCopyDetectionFirewallLogsStep(data *EngineRun) actions.Step {
	if !runFirewallEnabled(data) {
		threatLog.Print("Firewall disabled, skipping detection firewall log copy step")
		return nil
	}

	proxyLogsDir := constants.AWFProxyLogsDir.String()
	auditDir := constants.AWFAuditDir.String()
	if isArcDindTopology(data) {
		proxyLogsDir = rewriteArcDindPath(proxyLogsDir)
		auditDir = rewriteArcDindPath(auditDir)
	}

	lines := []string{
		// The detection agent can write under /tmp/gh-aw/threat-detection, and the
		// ARC/DinD log sources live under the agent-writable /tmp/gh-aw: never
		// follow symlinks while copying.
		fmt.Sprintf("bash %q tree %s %s/logs\n", safeCopyScriptPath, proxyLogsDir, detectionFirewallLogsDir),
		fmt.Sprintf("bash %q tree %s %s/audit\n", safeCopyScriptPath, auditDir, detectionFirewallLogsDir),
	}
	if data.CodexDetectorAWFSandbox() {
		lines = append(lines, fmt.Sprintf("bash %q file \"%s/detection_harness_retry.json\" /tmp/gh-aw/threat-detection/detection_harness_retry.json\n", safeCopyScriptPath, detectorCandidateDir))
	} else if isArcDindTopology(data) {
		lines = append(lines, fmt.Sprintf("bash %q file \"${RUNNER_TEMP}/gh-aw/sandbox/agent/detection_harness_retry.json\" /tmp/gh-aw/threat-detection/detection_harness_retry.json\n", safeCopyScriptPath))
	}
	step := actions.RunStep{Run: strings.Join(lines, "")}
	step.Name = "Copy detection firewall logs"
	step.If = actions.Context(detectionStepCondition)
	step.ContinueOnError = actions.Boolean(true)
	return step
}

// buildPrepareDetectionFilesStep stages the activation prompt and agent outputs separately.
// It then verifies the staging contract, so a setup action that does not honour it
// (for example an older pinned revision) fails this step instead of passing silently.
// Deferred prompt values are staged from job outputs as separate untrusted evidence.
func buildPrepareDetectionFilesStep(prompt activationResult, imageArtifacts, engineEnabled bool) actions.RunStep {
	var step actions.RunStep
	step.Name = "Prepare threat detection files"
	step.ID = "detection_prepare"
	step.If = actions.Context(detectionStepCondition)
	activationDir := "--no-activation"
	if prompt.hasActivation {
		activationDir = "\"${RUNNER_TEMP}" + detectionActivationArtifactDir + "\""
		step.SetEnv("ACTIVATION_DOWNLOAD_OUTCOME", actions.Literal("${{ steps."+detectionActivationDownloadID+".outcome }}"))
	}
	var command strings.Builder
	command.WriteString("bash \"${RUNNER_TEMP}/gh-aw/actions/prepare_detection_inputs.sh\" " + activationDir + " \"/tmp/gh-aw\"")
	for _, mapping := range prompt.bindings {
		step.SetEnv(mapping.EnvVar, actions.Literal("${{ "+mapping.Content+" }}"))
		command.WriteString(" ")
		command.WriteString(shellEscapeArg(mapping.EnvVar))
	}
	step.Run = command.String() + "\n"
	if imageArtifacts {
		step.SetEnv("GH_AW_DETECTION_PR_IMAGES_REQUESTED", actions.Literal("${{ needs.agent.outputs.pr_artifact_images_requested }}"))
		if !engineEnabled {
			step.Run += `if [[ "$GH_AW_DETECTION_PR_IMAGES_REQUESTED" == "true" ]]; then
  echo "::error::PR artifact images require a multimodal AI threat detector."
  exit 1
fi
`
			return step
		}
		step.Run += `
if [[ "$GH_AW_DETECTION_PR_IMAGES_REQUESTED" == "true" ]]; then
  "${GH_AW_NODE:-node}" "${RUNNER_TEMP}/gh-aw/actions/stage_detection_images.cjs" "/tmp/gh-aw/agent_output.json" "${RUNNER_TEMP}/gh-aw/safeoutputs/pr-artifact-images" "/tmp/gh-aw/threat-detection-inputs/pr-artifact-images"
fi
`
	}
	return step
}

func detectionContinueOnError(config *ThreatDetectionConfig) actions.Literal {
	if config.ContinueOnErrorExpr != nil {
		return actions.Literal(*config.ContinueOnErrorExpr)
	}
	return actions.Literal(strconv.FormatBool(config.IsContinueOnError()))
}

func buildDetectionConclusionStep(config *ThreatDetectionConfig, ref string) actions.ActionStep {
	step := actions.GitHubScript(ref, buildResultsParsingScriptRequire()+"\n")
	step.Name = "Parse and conclude threat detection"
	step.ID = "detection_conclusion"
	step.If = actions.Context(detectionConclusionCondition)
	// Only warn mode may swallow failures in the parser itself.
	if config.ContinueOnErrorExpr != nil {
		step.ContinueOnError = actions.Literal(*config.ContinueOnErrorExpr)
	} else if config.IsContinueOnError() {
		step.ContinueOnError = actions.Boolean(true)
	}
	step.SetEnv("RUN_DETECTION", actions.Literal("${{ steps.detection_guard.outputs.run_detection }}"))
	step.SetEnv("DETECTION_AGENTIC_EXECUTION_OUTCOME", actions.Literal("${{ steps.detection_agentic_execution.outcome }}"))
	step.SetEnv("GH_AW_DETECTION_CONTINUE_ON_ERROR", detectionContinueOnError(config))
	return step
}

func buildDetectionTokenUsageSummaryStep(ref string) actions.ActionStep {
	step := runnerTempScriptStep(ref, `const { setupGlobals } = require('`+SetupActionDestination+`/setup_globals.cjs');
setupGlobals(core, github, context, exec, io, getOctokit);
const { main } = require('`+SetupActionDestination+`/parse_token_usage.cjs');
await main();
`)
	step.Name = "Parse threat detection token usage for step summary"
	step.ID = "parse_detection_token_usage"
	step.If = actions.Context(detectionLogsRedactedCondition)
	step.ContinueOnError = actions.Boolean(true)
	step.SetEnv("GH_AW_TOKEN_USAGE_SUMMARY_TITLE", actions.Literal("Threat Detection Token Usage"))
	step.SetEnv("GH_AW_PHASE", actions.Literal("detection"))
	step.SetEnv("GH_AW_AGENT_USAGE_PATH", actions.Literal(constants.TmpGhAwDir+"/threat-detection/detection_usage.json"))
	step.SetEnv("GH_AW_AGENT_USAGE_JSONL_PATH", actions.Literal(constants.TmpGhAwDir+"/threat-detection/detection_usage.jsonl"))
	step.SetEnv("GH_AW_WRITE_EMPTY_USAGE", actions.Literal("true"))
	return step
}

func setArtifactDetectionEnv(step *actions.RunStep, outputs *SafeOutputsConfig) {
	if outputs != nil && (outputs.CreateIssues != nil || outputs.UpdateIssues != nil || outputs.CreateIssueArtifact != nil ||
		outputs.CreatePullRequests != nil || outputs.CreatePullRequestArtifact != nil) {
		step.SetEnv("GH_AW_DETECTION_REQUIRE_AGENT_OUTPUT", actions.Literal("true"))
	}
}

func setDetectionContext(step *actions.RunStep, name, description string, outputs *SafeOutputsConfig) {
	if name == "" {
		name = "Unnamed Workflow"
	}
	if description == "" {
		description = "No description provided"
	}
	step.SetEnv("WORKFLOW_NAME", actions.Literal(name))
	step.SetEnv("WORKFLOW_DESCRIPTION", actions.Literal(description))
	step.SetEnv("HAS_PATCH", actions.Literal("${{ needs.agent.outputs.has_patch }}"))
	config := outputs.ThreatDetection
	step.SetEnv("GH_AW_DETECTION_CONTINUE_ON_ERROR", detectionContinueOnError(config))
	setArtifactDetectionEnv(step, outputs)
	if config.Prompt != "" {
		step.SetEnv("CUSTOM_PROMPT", actions.Literal(config.Prompt))
	}
}

// buildResultsParsingScriptRequire creates the parsing script that requires the .cjs module.
// The generated code wraps the require() and main() calls in a try/catch so that module load
// failures (e.g. parse_threat_detection_results.cjs not found, setup_globals.cjs missing) still
// set the detection_* outputs to a safe "warning" state instead of leaving them unset.  Unset
// outputs would cause downstream conditions that reference steps.detection_conclusion.outputs.*
// to evaluate to empty strings and could silently bypass the detection gate.
func buildResultsParsingScriptRequire() string {
	// Keep the prelude indented inside try; the shared rewriter emits it at column zero.
	script := `try {
  const path = require('path');
  const actionsDir = path.join(process.env.RUNNER_TEMP, 'gh-aw', 'actions');
  const { setupGlobals } = require(path.join(actionsDir, 'setup_globals.cjs'));
  setupGlobals(core, github, context, exec, io, getOctokit);
  const { main } = require(path.join(actionsDir, 'parse_threat_detection_results.cjs'));
  await main();
} catch (loadErr) {
  const continueOnError = process.env.GH_AW_DETECTION_CONTINUE_ON_ERROR !== 'false';
  const msg = 'ERR_SYSTEM: \u274C Unexpected error loading threat detection module: ' + (loadErr && loadErr.message ? loadErr.message : String(loadErr));
  core.error(msg);
  core.setOutput('reason', 'parse_error');
  if (continueOnError) {
    core.warning('\u26A0\uFE0F ' + msg);
    core.setOutput('conclusion', 'warning');
    core.setOutput('success', 'false');
  } else {
    core.setOutput('conclusion', 'failure');
    core.setOutput('success', 'false');
    core.setFailed(msg);
  }
}`

	return script
}

// buildCustomThreatDetectionSteps builds steps from user-configured threat detection steps.
// It injects the detection guard and preparation-success condition into each step unless an
// explicit if: condition is already set, ensuring default custom steps only run when detection
// should proceed and its inputs were prepared. Explicit if: conditions are kept,
// but every custom step requires verified credential cleanup.
func buildCustomThreatDetectionSteps(steps []any) jobsteps.List {
	var result jobsteps.List
	for _, step := range steps {
		if stepMap, ok := step.(map[string]any); ok {
			// Combine conditions as data before YAML serialization. This covers
			// block scalars, wrapped expressions, booleans and an initial - if: key.
			injected := make(map[string]any, typeutil.SafeAllocationCapacity(len(stepMap), 1))
			maps.Copy(injected, stepMap)
			injected["if"] = detectionPreparedCondition
			if original, hasIf := stepMap["if"]; hasIf {
				condition := conditions.StripExpressionWrapper(fmt.Sprint(original))
				injected["if"] = detectionCredentialsCondition + " && (" + condition + ")"
			}
			result.Append(jobsteps.Authored(injected))
		}
	}
	threatLog.Printf("Built %d custom threat detection step(s)", result.Len())
	return result
}

// No-output runs publish only compiler-generated execution evidence, never
// downloaded payloads or logs that did not pass redaction.
func buildUploadSkippedDetectionEvidenceStep(ref, artifact string) actions.ActionStep {
	step := actions.ActionStep{Uses: ref}
	step.Name = "Upload skipped detection execution evidence"
	step.If = actions.Context(detectionSkippedCondition)
	step.SetWith("name", actions.Literal(artifact))
	step.SetWith("path", actions.Literal(detectionExecutionEvidencePath))
	step.SetWith("if-no-files-found", actions.Literal("ignore"))
	return step
}
