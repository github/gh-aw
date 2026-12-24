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
	"github.com/github/gh-aw/pkg/workflow/agentrun"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
)

// assembleDetectionSteps uses the build's engine binding, including any separate detector.
func (c *compilation) assembleDetectionSteps(slots *[]jobsteps.Slot, engines engineBinding, data *WorkflowData, prompt activationResult, hasSetup bool, precedingSteps ...string) []string { //nolint:largefunc // Detection step order remains intentionally explicit.
	threatLog.Print("Building threat detection steps for detection job")
	if data.SafeOutputs == nil || data.SafeOutputs.ThreatDetection == nil {
		return nil
	}

	var steps []string

	// Comment separator
	steps = append(steps, "      # --- Threat Detection ---\n")
	engineEnabled := !data.SafeOutputs.ThreatDetection.EngineDisabled
	engineID := engines.getThreatDetectionEngineID(data)
	steps = append(steps, buildResetDetectionResultsStep(data, hasSetup)...)
	*slots = append(*slots, generatedAt(len(precedingSteps)+len(steps), executionEvidenceStep("detection", detectionExecutionEvidencePath)))

	// Step 0: Remove agent state that must not be attributed to detection.
	steps = append(steps, c.buildClearInheritedCopilotSessionStateStep()...)

	// Step 1: Clean stale firewall files left by the agent artifact download.
	// The agent artifact can populate firewall log and audit paths used by Detection.
	steps = append(steps, c.buildCleanFirewallDirsStep()...)

	// Step 2: Pull AWF container images - the detection engine runs inside AWF (firewall),
	// so pre-pulling the containers speeds up execution and avoids on-demand pulls.
	//
	// Bundled detection does not call MCP setup, so emit the download step here.
	if engineEnabled {
		if step := c.buildPullAWFContainersStep(engines, data); step != nil {
			*slots = append(*slots, generatedAt(len(precedingSteps)+len(steps), step))
		}
	}

	// Step 2: Detection guard - determines whether detection should run
	steps = append(steps, c.buildDetectionGuardStep(hasSetup)...)

	// Step 3: Clear MCP configuration files so the detection engine runs without MCP servers
	if engineEnabled {
		steps = append(steps, c.buildClearMCPConfigStep()...)
	}

	// Step 4: Prepare files - copies agent output files to expected paths
	steps = append(steps, buildPrepareDetectionFilesStep(prompt)...)
	if engineEnabled && len(data.SafeOutputs.ThreatDetection.NpmLockfilePackages) > 0 {
		steps = append(steps, buildNpmLockfileMetadataStep(data))
	}

	// Step 5: Custom pre-steps if configured (run before engine execution)
	if len(data.SafeOutputs.ThreatDetection.Steps) > 0 {
		steps = append(steps, c.buildCustomThreatDetectionSteps(data.SafeOutputs.ThreatDetection.Steps)...)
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
		lines := c.installDetectorEngine(&install, engines, data, engineID)
		*slots = append(*slots, install.generatedSlots(len(precedingSteps)+len(steps))...)
		steps = append(steps, lines...)

		// Step 9: Prepare any engine-specific config files needed by threat-detect.
		if codex, ok := builtinEngine(engineID).(*CodexEngine); ok {
			run := bundledDetectorSetupWithPins(data, engineID, c.detectorSetupPins())
			config := codex.detectorConfigurationStep(run, useCodexDetectorAWFSandbox(data, engineID))
			*slots = append(*slots, generatedAt(len(precedingSteps)+len(steps), config))
		}

		// Step 11: Run threat-detect under AWF with a read-write mount for the result file
		request := jobsteps.Slot{Before: len(precedingSteps) + len(steps)}
		steps = append(steps, c.executeDetectorEngine(&request, engines, data, engineID)...)
		if len(request.Steps) > 0 {
			*slots = append(*slots, request)
		}

		// Collect staged results before post-steps, accounting, upload, and conclusion.
		if detectorUsesHostPublication(engineID) || useCodexDetectorAWFSandbox(data, engineID) {
			steps = append(steps, buildPublishDetectionCandidateStep(data)...)
		} else {
			steps = append(steps, buildCollectArcDindDetectionResultsStep(data)...)
		}
	}

	logData := detectionBaseOptions(data, "", c.detectorSetupPins())
	logData.CodexDetectorAWFSandbox = useCodexDetectorAWFSandbox(data, engineID)
	steps = append(steps, c.buildCopyDetectionFirewallLogsStep(agentrun.NewDetection(data, logData))...)
	if len(data.SafeOutputs.ThreatDetection.PostSteps) > 0 {
		steps = append(steps, c.buildCustomThreatDetectionSteps(data.SafeOutputs.ThreatDetection.PostSteps)...)
	}

	var publicationSteps []string

	if !engineEnabled {
		// Custom-only scanners retain their structured-result/log verdict contract.
		// They do not produce the paired reports required by an AI detector, and
		// their raw logs must not be uploaded as detection artifacts.
		publicationSteps = append(publicationSteps, c.buildDetectionConclusionStep(data)...)
	} else {
		publicationSteps = append(publicationSteps,
			"      - name: Validate threat detection verdict files\n",
			"        id: validate_detection_results\n",
			"        if: "+detectionArtifactsRedactedCondition+" && steps.detection_staging_reset.outcome == 'success'\n",
			"        env:\n",
			"          DETECTION_AGENTIC_EXECUTION_OUTCOME: ${{ steps.detection_agentic_execution.outcome }}\n",
			`        run: '"${GH_AW_NODE:-node}" "${RUNNER_TEMP}/gh-aw/actions/validate_threat_detection_results.cjs" `+constants.ThreatDetectionDir+`'`+"\n",
		)
		publicationSteps = append(publicationSteps, c.buildUploadDetectionArtifactStep(data)...)
		publicationSteps = append(publicationSteps, c.buildExternalDetectorConcludeStep(data)...)
	}
	publicationSteps = append(publicationSteps, c.buildUploadSkippedDetectionEvidenceStep(data)...)

	// Only forward secrets actually available to this job, including inherited
	// workflow env and setup steps, never unrelated agent or safe-output inputs.
	accountingSteps := c.buildDetectionTokenUsageSummaryStep(data)
	secretContext := data.Env.YAML + "\n" + strings.Join(precedingSteps, "") + strings.Join(steps, "") + strings.Join(accountingSteps, "") + strings.Join(publicationSteps, "")
	// Accounting renders log-derived fields, so sanitize its inputs first. Its new
	// result files then need their own redaction pass before publication.
	var typed jobsteps.List
	for _, slot := range *slots {
		typed.Append(generatedSteps(slot.Steps))
	}
	secrets := typed.Secrets(secretContext).Static
	steps = append(steps, c.buildDetectionSecretRedactionStep(secrets, "redact_detection_logs")...)
	steps = append(steps, accountingSteps...)
	steps = append(steps, c.buildDetectionSecretRedactionStep(secrets, "redact_detection_artifacts")...)
	steps = append(steps, publicationSteps...)

	threatLog.Printf("Generated %d detection job step lines", len(steps))
	return steps
}

const detectionSkippedCondition = "always() && steps.detection_guard.outputs.run_detection == 'false'"

func buildNpmLockfileMetadataStep(data *WorkflowData) string {
	const registry = "registry.npmjs.org"
	netCfg := data.Network
	allowed := slices.Contains(netCfg.Allowed, registry) || slices.Contains(netCfg.Allowed, "node")
	if len(customAWFArgs(data)) > 0 {
		allowed = false
	}
	if firewall := getFirewallConfig(data); firewall != nil && (firewall.SSLBump || len(firewall.AllowURLs) > 0) {
		allowed = false
	}
	for _, rule := range GetBlockedDomains(&netCfg) {
		suffix := strings.TrimPrefix(strings.ToLower(rule), "*.")
		// Treat unfamiliar rules as a denial rather than bypassing runner policy.
		if strings.ContainsAny(suffix, "*:/?$[]") || registry == suffix || strings.HasSuffix(registry, "."+suffix) {
			allowed = false
		}
	}
	return "      - name: Stage public npm metadata for lockfile verification\n" +
		"        if: " + detectionPreparedCondition + " && needs.agent.outputs.has_patch == 'true'\n" +
		"        continue-on-error: true\n" +
		"        env:\n" +
		"          NPM_LOCKFILE_PACKAGES: " + strconv.Quote(strings.Join(data.SafeOutputs.ThreatDetection.NpmLockfilePackages, " ")) + "\n" +
		"          NPM_METADATA_ALLOWED: '" + strconv.FormatBool(allowed) + "'\n" +
		"        run: '\"${GH_AW_NODE:-node}\" \"${RUNNER_TEMP}/gh-aw/actions/stage_npm_metadata.cjs\"'\n"
}

const detectionLogsRedactedCondition = detectionPreparedCondition + " && steps.redact_detection_logs.outcome == 'success'"
const detectionArtifactsRedactedCondition = detectionLogsRedactedCondition + " && steps.redact_detection_artifacts.outcome == 'success'"
const detectionConclusionCondition = detectionSkippedCondition + " || (" + detectionArtifactsRedactedCondition + ")"

func (c *compilation) buildDetectionSecretRedactionStep(secretReferences []string, id string) []string {
	var step strings.Builder
	step.WriteString("      - name: Redact secrets in detection " + strings.TrimPrefix(id, "redact_detection_") + "\n")
	step.WriteString("        id: " + id + "\n")
	step.WriteString("        if: " + detectionStepCondition + "\n")
	step.WriteString("        uses: " + c.getCachedActionPin("actions/github-script") + "\n")

	if len(secretReferences) > 0 {
		step.WriteString("        env:\n")
		step.WriteString("          GH_AW_SECRET_NAMES: '" + strings.Join(secretReferences, ",") + "'\n")
		for _, name := range secretReferences {
			step.WriteString("          SECRET_" + name + ": ${{ secrets." + name + " }}\n")
		}
	}
	step.WriteString("        with:\n")
	step.WriteString("          script: |\n")
	step.WriteString("            const { setupGlobals } = require('" + SetupActionDestination + "/setup_globals.cjs');\n")
	step.WriteString("            setupGlobals(core, github, context, exec, io, getOctokit);\n")
	step.WriteString("            const { main } = require('" + SetupActionDestination + "/redact_secrets.cjs');\n")
	step.WriteString("            const { persistDetectionMasks } = require('" + SetupActionDestination + "/detection_mask_state.cjs');\n")
	// Directory uploads include rotated/extensionless firewall logs as well as
	// files covered by the redactor's standard extension allowlist.
	step.WriteString("            await main({ additionalDirectories: [" + strconv.Quote(detectionFirewallLogsDir) + "], persistDetectionMasks });\n")
	return []string{step.String()}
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
func (c *compilation) buildDetectionGuardStep(hasSetup bool) []string {
	return []string{
		"      - name: Check if detection needed\n",
		"        id: detection_guard\n",
		"        if: " + detectionSetupCondition(hasSetup) + "\n",
		"        env:\n",
		"          OUTPUT_TYPES: ${{ needs.agent.outputs.output_types }}\n",
		"          HAS_PATCH: ${{ needs.agent.outputs.has_patch }}\n",
		"        run: |\n",
		"          if [[ -n \"$OUTPUT_TYPES\" || \"$HAS_PATCH\" == \"true\" ]]; then\n",
		"            echo \"run_detection=true\" >> \"$GITHUB_OUTPUT\"\n",
		"            echo \"Detection will run: output_types=$OUTPUT_TYPES, has_patch=$HAS_PATCH\"\n",
		"          else\n",
		"            echo \"run_detection=false\" >> \"$GITHUB_OUTPUT\"\n",
		"            echo \"Detection skipped: no agent outputs or patches to analyze\"\n",
		"          fi\n",
	}
}

// buildClearMCPConfigStep creates a step that removes MCP configuration files.
// This ensures the detection engine runs without any MCP servers.
func (c *compilation) buildClearMCPConfigStep() []string {
	return []string{
		"      - name: Clear MCP Config for detection\n",
		fmt.Sprintf("        if: %s\n", detectionStepCondition),
		"        run: |\n",
		"          rm -f \"${RUNNER_TEMP}/gh-aw/mcp-config/mcp-servers.json\"\n",
		// Use $HOME (not the literal /home/runner) so this works on self-hosted
		// or containerized runners where HOME differs from the GitHub-hosted default.
		"          rm -f \"$HOME/.copilot/mcp-config.json\"\n",
		"          rm -f \"$GITHUB_WORKSPACE/.gemini/settings.json\"\n",
	}
}

func (c *compilation) buildClearInheritedCopilotSessionStateStep() []string {
	return []string{
		"      - name: Clear inherited Copilot session state\n",
		"        run: rm -rf " + shellEscapeArg(constants.TmpSandboxAgentLogsDir+"copilot-session-state") + "\n",
	}
}

// buildCleanFirewallDirsStep removes inherited firewall logs before Detection so
// main-agent usage records cannot be attributed to the detector.
func (c *compilation) buildCleanFirewallDirsStep() []string {
	return []string{
		"      - name: Clean stale firewall files from agent artifact\n",
		"        run: |\n",
		fmt.Sprintf("          rm -rf %s\n", constants.AWFProxyLogsDir),
		fmt.Sprintf("          rm -rf %s\n", constants.AWFAuditDir),
		fmt.Sprintf("          rm -rf %s\n", constants.TmpGhAwDirSlash+"sandbox/firewall-audit-logs"),
	}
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
func (c *compilation) buildCopyDetectionFirewallLogsStep(data *EngineRun) []string {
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

	steps := []string{
		"      - name: Copy detection firewall logs\n",
		fmt.Sprintf("        if: %s\n", detectionStepCondition),
		"        continue-on-error: true\n",
		"        run: |\n",
		// The detection agent can write under /tmp/gh-aw/threat-detection, and the
		// ARC/DinD log sources live under the agent-writable /tmp/gh-aw: never
		// follow symlinks while copying.
		fmt.Sprintf("          bash %q tree %s %s/logs\n", safeCopyScriptPath, proxyLogsDir, detectionFirewallLogsDir),
		fmt.Sprintf("          bash %q tree %s %s/audit\n", safeCopyScriptPath, auditDir, detectionFirewallLogsDir),
	}
	if data.CodexDetectorAWFSandbox() {
		steps = append(steps, fmt.Sprintf("          bash %q file \"%s/detection_harness_retry.json\" /tmp/gh-aw/threat-detection/detection_harness_retry.json\n", safeCopyScriptPath, detectorCandidateDir))
	} else if isArcDindTopology(data) {
		steps = append(steps, fmt.Sprintf("          bash %q file \"${RUNNER_TEMP}/gh-aw/sandbox/agent/detection_harness_retry.json\" /tmp/gh-aw/threat-detection/detection_harness_retry.json\n", safeCopyScriptPath))
	}
	return steps
}

// buildPrepareDetectionFilesStep stages the activation prompt and agent outputs separately.
// It then verifies the staging contract, so a setup action that does not honour it
// (for example an older pinned revision) fails this step instead of passing silently.
// Deferred prompt values are staged from job outputs as separate untrusted evidence.
func buildPrepareDetectionFilesStep(prompt activationResult) []string {
	steps := []string{
		"      - name: Prepare threat detection files\n",
		"        id: detection_prepare\n",
		fmt.Sprintf("        if: %s\n", detectionStepCondition),
	}
	if prompt.hasActivation || len(prompt.bindings) > 0 {
		steps = append(steps, "        env:\n")
	}
	activationDir := "--no-activation"
	if prompt.hasActivation {
		activationDir = "\"${RUNNER_TEMP}" + detectionActivationArtifactDir + "\""
		steps = append(steps, "          ACTIVATION_DOWNLOAD_OUTCOME: ${{ steps."+detectionActivationDownloadID+".outcome }}\n")
	}
	var command strings.Builder
	command.WriteString("          bash \"${RUNNER_TEMP}/gh-aw/actions/prepare_detection_inputs.sh\" " + activationDir + " \"/tmp/gh-aw\"")
	for _, mapping := range prompt.bindings {
		steps = append(steps, fmt.Sprintf("          %s: ${{ %s }}\n", mapping.EnvVar, mapping.Content))
		command.WriteString(" ")
		command.WriteString(shellEscapeArg(mapping.EnvVar))
	}
	return append(steps, "        run: |\n", command.String()+"\n")
}

// resolveThreatDetectionContinueOnError determines the continue-on-error mode for
// threat-detection steps (default: true — detection failures produce warnings). When
// ContinueOnErrorExpr is set the value is resolved at runtime; compile-time we use true as
// a safe default so the step-level continue-on-error is included (permissive).
func resolveThreatDetectionContinueOnError(data *WorkflowData) (bool, *string) {
	continueOnError := true
	var continueOnErrorExpr *string
	if data.SafeOutputs != nil && data.SafeOutputs.ThreatDetection != nil {
		continueOnError = data.SafeOutputs.ThreatDetection.IsContinueOnError()
		continueOnErrorExpr = data.SafeOutputs.ThreatDetection.ContinueOnErrorExpr
	}
	return continueOnError, continueOnErrorExpr
}

// buildDetectionConclusionStep creates the combined parse-and-conclude step for threat detection.
// This single JS step consolidates what was previously two steps:
//  1. Parsing the detection log (parse_detection_results)
//  2. Setting the final job conclusion (detection_conclusion)
//
// It runs after successful redaction, even when detection execution failed,
// or without redaction when the guard explicitly reports no output to analyze.
// The RUN_DETECTION env var lets the script short-circuit with conclusion=skipped when
// the detection guard determined there was no output to analyze.
func (c *compilation) buildDetectionConclusionStep(data *WorkflowData) []string {
	// Determine continue-on-error mode (default: true — detection failures produce warnings).
	// When ContinueOnErrorExpr is set the value is resolved at runtime; compile-time we use
	// true as a safe default so the step-level continue-on-error is included (permissive).
	continueOnError, continueOnErrorExpr := resolveThreatDetectionContinueOnError(data)
	threatLog.Printf("Building detection conclusion step: continueOnError=%t, hasExpr=%t", continueOnError, continueOnErrorExpr != nil)

	steps := []string{
		"      - name: Parse and conclude threat detection\n",
		"        id: detection_conclusion\n",
		"        if: " + detectionConclusionCondition + "\n",
	}
	// In warn mode (continue-on-error: true), add continue-on-error to the parse step so that
	// an unexpected exception in the parse script never causes the detection job to fail. The
	// script already handles all expected error cases via setDetectionFailure(), but adding
	// continue-on-error here as a defence-in-depth measure prevents the detection job from
	// blocking safe_outputs due to an unanticipated runtime error in the parse step.
	// In strict mode (continue-on-error: false), we intentionally leave this off so that
	// a parse failure in strict mode keeps the detection job result as failure.
	// When the value is an expression, emit it unquoted; when the value is a literal, only
	// emit if true (permissive default). In either expression or literal-true case the step
	// is included, so the two paths are distinct.
	if continueOnErrorExpr != nil {
		// Expression form: GitHub Actions evaluates this at runtime.
		steps = append(steps, fmt.Sprintf("        continue-on-error: %s\n", *continueOnErrorExpr))
	} else if continueOnError {
		steps = append(steps, "        continue-on-error: true\n")
	}

	steps = append(steps, []string{
		fmt.Sprintf("        uses: %s\n", c.getCachedActionPin("actions/github-script")),
		"        env:\n",
		"          RUN_DETECTION: ${{ steps.detection_guard.outputs.run_detection }}\n",
		"          DETECTION_AGENTIC_EXECUTION_OUTCOME: ${{ steps.detection_agentic_execution.outcome }}\n",
		buildThreatDetectionContinueOnErrorEnvLine(continueOnError, continueOnErrorExpr),
		"        with:\n",
		"          script: |\n",
	}...)

	script := c.buildResultsParsingScriptRequire()
	formattedScript := FormatJavaScriptForYAML(script)
	steps = append(steps, formattedScript...)

	return steps
}

// buildDetectionTokenUsageSummaryStep creates a step that parses threat-detection
// firewall token usage, appends a separate table to the detection job summary,
// and exposes AI Credits for downstream jobs.
func (c *compilation) buildDetectionTokenUsageSummaryStep(data *WorkflowData) []string {
	return []string{
		"      - name: Parse threat detection token usage for step summary\n",
		"        id: parse_detection_token_usage\n",
		"        if: " + detectionLogsRedactedCondition + "\n",
		"        continue-on-error: true\n",
		fmt.Sprintf("        uses: %s\n", c.getCachedActionPin("actions/github-script")),
		"        env:\n",
		"          GH_AW_TOKEN_USAGE_SUMMARY_TITLE: Threat Detection Token Usage\n",
		"          GH_AW_PHASE: detection\n",
		"          GH_AW_AGENT_USAGE_PATH: " + constants.TmpGhAwDir + "/threat-detection/detection_usage.json\n",
		"          GH_AW_AGENT_USAGE_JSONL_PATH: " + constants.TmpGhAwDir + "/threat-detection/detection_usage.jsonl\n",
		"          GH_AW_WRITE_EMPTY_USAGE: \"true\"\n",
		"        with:\n",
		"          script: |\n",
		"            const { setupGlobals } = require('" + SetupActionDestination + "/setup_globals.cjs');\n",
		"            setupGlobals(core, github, context, exec, io, getOctokit);\n",
		"            const { main } = require('" + SetupActionDestination + "/parse_token_usage.cjs');\n",
		"            await main();\n",
	}
}

// buildWorkflowContextEnvVars creates environment variables for workflow context
func (c *compilation) buildWorkflowContextEnvVars(data *WorkflowData) []string {
	workflowName := data.DisplayName
	if workflowName == "" {
		workflowName = "Unnamed Workflow"
	}

	workflowDescription := data.Description
	if workflowDescription == "" {
		workflowDescription = "No description provided"
	}

	return []string{
		fmt.Sprintf("          WORKFLOW_NAME: %q\n", workflowName),
		fmt.Sprintf("          WORKFLOW_DESCRIPTION: %q\n", workflowDescription),
	}
}

func artifactDetectionEnv(data *WorkflowData) []string {
	if data.SafeOutputs != nil &&
		(data.SafeOutputs.CreateIssueArtifact != nil ||
			data.SafeOutputs.CreatePullRequestArtifact != nil ||
			(data.SafeOutputs.CreatePullRequests != nil && data.SafeOutputs.CreatePullRequests.EffectiveMaxArtifacts() > 0)) {
		return []string{"          GH_AW_DETECTION_REQUIRE_AGENT_OUTPUT: \"true\"\n"}
	}
	return nil
}

func (c *compilation) buildThreatDetectionContextEnvVars(data *WorkflowData, continueOnError bool, continueOnErrorExpr *string) []string {
	envVars := c.buildWorkflowContextEnvVars(data)
	envVars = append(envVars,
		"          HAS_PATCH: ${{ needs.agent.outputs.has_patch }}\n",
		buildThreatDetectionContinueOnErrorEnvLine(continueOnError, continueOnErrorExpr),
	)
	envVars = append(envVars, artifactDetectionEnv(data)...)

	if data.SafeOutputs != nil && data.SafeOutputs.ThreatDetection != nil && data.SafeOutputs.ThreatDetection.Prompt != "" {
		envVars = append(envVars, fmt.Sprintf("          CUSTOM_PROMPT: %q\n", data.SafeOutputs.ThreatDetection.Prompt))
	}

	return envVars
}

func buildThreatDetectionContinueOnErrorEnvLine(continueOnError bool, continueOnErrorExpr *string) string {
	if continueOnErrorExpr != nil {
		return fmt.Sprintf("          GH_AW_DETECTION_CONTINUE_ON_ERROR: %s\n", *continueOnErrorExpr)
	}
	return fmt.Sprintf("          GH_AW_DETECTION_CONTINUE_ON_ERROR: %q\n", strconv.FormatBool(continueOnError))
}

// buildResultsParsingScriptRequire creates the parsing script that requires the .cjs module.
// The generated code wraps the require() and main() calls in a try/catch so that module load
// failures (e.g. parse_threat_detection_results.cjs not found, setup_globals.cjs missing) still
// set the detection_* outputs to a safe "warning" state instead of leaving them unset.  Unset
// outputs would cause downstream conditions that reference steps.detection_conclusion.outputs.*
// to evaluate to empty strings and could silently bypass the detection gate.
func (c *compilation) buildResultsParsingScriptRequire() string {
	script := `try {
  const { setupGlobals } = require('` + SetupActionDestination + `/setup_globals.cjs');
  setupGlobals(core, github, context, exec, io, getOctokit);
  const { main } = require('` + SetupActionDestination + `/parse_threat_detection_results.cjs');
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

// buildCustomThreatDetectionSteps builds YAML steps from user-configured threat detection steps.
// It injects the detection guard and preparation-success condition into each step unless an
// explicit if: condition is already set, ensuring default custom steps only run when detection
// should proceed and its inputs were prepared. Explicit if: conditions are kept,
// but every custom step requires verified credential cleanup.
func (c *compilation) buildCustomThreatDetectionSteps(steps []any) []string {
	var result []string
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
			if stepYAML, err := ConvertStepToYAML(injected); err == nil {
				result = append(result, stepYAML)
			}
		}
	}
	threatLog.Printf("Built %d custom threat detection step(s)", len(result))
	return result
}

// No-output runs publish only compiler-generated execution evidence, never
// downloaded payloads or logs that did not pass redaction.
func (c *compilation) buildUploadSkippedDetectionEvidenceStep(data *WorkflowData) []string {
	return []string{
		"      - name: Upload skipped detection execution evidence\n",
		"        if: " + detectionSkippedCondition + "\n",
		"        uses: " + c.getActionPin("actions/upload-artifact") + "\n",
		"        with:\n",
		"          name: " + artifactPrefixExprForAgentDownstreamJob(data) + constants.DetectionArtifactName.String() + "\n",
		"          path: " + detectionExecutionEvidencePath + "\n",
		"          if-no-files-found: ignore\n",
	}
}
