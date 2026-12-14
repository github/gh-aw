// Package workflow - step builders for the standard (inline) threat detection flow.
package workflow

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/typeutil"
)

// buildDetectionJobSteps builds the threat detection steps to be run in the separate detection job.
// These steps run after the agent job completes and analyze agent output for threats using the
// same agentic engine with sandbox.agent and fully blocked network.
// The detection job downloads the agent artifact to access the output files.
func (c *Compiler) buildDetectionJobSteps(data *WorkflowData, precedingSteps ...string) []string { //nolint:largefunc // Detection step order remains intentionally explicit.
	threatLog.Print("Building threat detection steps for detection job")
	if data.SafeOutputs == nil || data.SafeOutputs.ThreatDetection == nil {
		return nil
	}

	var steps []string

	// Comment separator
	steps = append(steps, "      # --- Threat Detection ---\n")
	usingExternalDetector := isFeatureEnabled(constants.GHAWDetectionFeatureFlag, data)
	engineEnabled := !data.SafeOutputs.ThreatDetection.EngineDisabled
	if usingExternalDetector {
		steps = append(steps, buildResetDetectionResultsStep(data)...)
	}
	steps = append(steps, generateComponentExecutionEvidenceStep("detection", "not_started", detectionExecutionEvidencePath, "")...)

	// Step 0: Remove agent state that must not be attributed to detection.
	steps = append(steps, c.buildClearInheritedCopilotSessionStateStep()...)

	// Step 1: Clean stale firewall files left by the agent artifact download.
	// The agent artifact can populate firewall log and audit paths used by Detection.
	steps = append(steps, c.buildCleanFirewallDirsStep()...)

	// Step 2: Pull AWF container images - the detection engine runs inside AWF (firewall),
	// so pre-pulling the containers speeds up execution and avoids on-demand pulls.
	//
	// Bundled detection does not call MCP setup, so emit the download step here.
	// The legacy inline Codex condition remains until the inline implementation is
	// removed; newly compiled workflows always use the bundled detector.
	if engineEnabled {
		engine := builtinEngine(c.getThreatDetectionEngineID(data))
		if usingExternalDetector || engine == nil || !engine.GetCapabilities().MCPBootstrapWithFirewall {
			steps = append(steps, c.buildPullAWFContainersStep(data)...)
		}
	}

	// Step 2: Detection guard - determines whether detection should run
	steps = append(steps, c.buildDetectionGuardStep()...)

	// Step 3: Clear MCP configuration files so the detection engine runs without MCP servers
	if engineEnabled {
		steps = append(steps, c.buildClearMCPConfigStep()...)
	}

	// Step 4: Prepare files - copies agent output files to expected paths
	steps = append(steps, c.buildPrepareDetectionFilesStep(data)...)
	if usingExternalDetector && !data.SafeOutputs.ThreatDetection.EngineDisabled && len(data.SafeOutputs.ThreatDetection.NpmLockfilePackages) > 0 {
		steps = append(steps, buildNpmLockfileMetadataStep(data))
	}

	// Step 5: Custom pre-steps if configured (run before engine execution)
	if len(data.SafeOutputs.ThreatDetection.Steps) > 0 {
		steps = append(steps, c.buildCustomThreatDetectionSteps(data.SafeOutputs.ThreatDetection.Steps)...)
	}

	if usingExternalDetector && engineEnabled {
		// External detector path (features: gh-aw-detection: true)

		// Step 7: Install AWF binary (required for the detection AWF invocation)
		steps = append(steps, c.buildInstallAWFForExternalDetectorStep(data)...)

		// Step 8: Install the selected agentic engine binary for threat-detect execution
		steps = append(steps, c.buildInstallDetectionEngineForExternalDetectorStep(data)...)

		// Step 9: Prepare any engine-specific config files needed by threat-detect.
		steps = append(steps, c.buildPrepareDetectionEngineConfigForExternalDetectorStep(data)...)

		// Step 11: Run threat-detect under AWF with a read-write mount for the result file
		steps = append(steps, c.buildExternalDetectorExecutionStep(data)...)

		// Collect staged results before post-steps, accounting, upload, and conclusion.
		engineID := c.getExternalThreatDetectionEngineID(data)
		if detectorUsesHostPublication(engineID) || useCodexDetectorAWFSandbox(data, engineID) {
			steps = append(steps, buildPublishDetectionCandidateStep()...)
		} else {
			steps = append(steps, buildCollectArcDindDetectionResultsStep(data)...)
		}
	} else if engineEnabled {
		// The legacy inline engine consumes a host-generated prompt.
		steps = append(steps, c.buildThreatDetectionAnalysisStep(data)...)

		// Step 7: Engine execution (AWF, no network)
		steps = append(steps, c.buildDetectionEngineExecutionStep(data)...)
	}

	logData := newDetectionBase(data, "", actionPinServices{})
	logData.codexDetectorAWFSandbox = usingExternalDetector && useCodexDetectorAWFSandbox(data, c.getExternalThreatDetectionEngineID(data))
	steps = append(steps, c.buildCopyDetectionFirewallLogsStep(logData)...)
	if len(data.SafeOutputs.ThreatDetection.PostSteps) > 0 {
		steps = append(steps, c.buildCustomThreatDetectionSteps(data.SafeOutputs.ThreatDetection.PostSteps)...)
	}

	var publicationSteps []string
	if !usingExternalDetector {
		publicationSteps = append(publicationSteps, c.buildDetectionStepSummaryEchoStep()...)
		publicationSteps = append(publicationSteps, c.buildRenderDetectionLogStep(data)...)
	}
	if !engineEnabled {
		// Custom-only scanners retain their structured-result/log verdict contract.
		// They do not produce the paired reports required by an AI detector, and
		// their raw logs must not be uploaded as detection artifacts.
		publicationSteps = append(publicationSteps, c.buildDetectionConclusionStep(data)...)
	} else if usingExternalDetector {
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
	} else {
		publicationSteps = append(publicationSteps, c.buildUploadDetectionLogStep(data)...)
		publicationSteps = append(publicationSteps, c.buildDetectionConclusionStep(data)...)
	}
	publicationSteps = append(publicationSteps, c.buildUploadSkippedDetectionEvidenceStep(data)...)

	// Only forward secrets actually available to this job, including inherited
	// workflow env and setup steps, never unrelated agent or safe-output inputs.
	accountingSteps := c.buildDetectionTokenUsageSummaryStep(data)
	secretContext := data.Env + "\n" + strings.Join(precedingSteps, "") + strings.Join(steps, "") + strings.Join(accountingSteps, "") + strings.Join(publicationSteps, "")
	// Accounting renders log-derived fields, so sanitize its inputs first. Its new
	// result files then need their own redaction pass before publication.
	steps = append(steps, c.buildDetectionSecretRedactionStep(data, secretContext, "redact_detection_logs")...)
	steps = append(steps, accountingSteps...)
	steps = append(steps, c.buildDetectionSecretRedactionStep(data, secretContext, "redact_detection_artifacts")...)
	steps = append(steps, publicationSteps...)

	threatLog.Printf("Generated %d detection job step lines", len(steps))
	return steps
}

const detectionSkippedCondition = "always() && steps.detection_guard.outputs.run_detection == 'false'"

func buildNpmLockfileMetadataStep(data *WorkflowData) string {
	const registry = "registry.npmjs.org"
	netCfg := data.Slices.Network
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

func (c *Compiler) buildDetectionSecretRedactionStep(data *WorkflowData, secretContext, id string) []string {
	var step strings.Builder
	step.WriteString("      - name: Redact secrets in detection " + strings.TrimPrefix(id, "redact_detection_") + "\n")
	step.WriteString("        id: " + id + "\n")
	step.WriteString("        if: " + detectionStepCondition + "\n")
	step.WriteString("        uses: " + c.getCachedActionPin("actions/github-script", data) + "\n")
	secretReferences := CollectSecretReferences(secretContext)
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

// buildDetectionGuardStep creates a guard step that checks if detection should run.
// Uses always() to run even if the agent job failed (detection still analyzes whatever output exists).
// In the separate detection job, output metadata is read from the agent job's outputs.
func (c *Compiler) buildDetectionGuardStep() []string {
	return []string{
		"      - name: Check if detection needed\n",
		"        id: detection_guard\n",
		"        if: always()\n",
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
func (c *Compiler) buildClearMCPConfigStep() []string {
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

func (c *Compiler) buildClearInheritedCopilotSessionStateStep() []string {
	return []string{
		"      - name: Clear inherited Copilot session state\n",
		"        run: rm -rf " + shellEscapeArg(constants.TmpSandboxAgentLogsDir+"copilot-session-state") + "\n",
	}
}

// buildCleanFirewallDirsStep removes inherited firewall logs before Detection so
// main-agent usage records cannot be attributed to the detector.
func (c *Compiler) buildCleanFirewallDirsStep() []string {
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
func (c *Compiler) buildCopyDetectionFirewallLogsStep(data *EngineRun) []string {
	if !isFirewallEnabled(data) {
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
	if data.codexDetectorAWFSandbox {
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
func (c *Compiler) buildPrepareDetectionFilesStep(data *WorkflowData) []string {
	steps := []string{
		"      - name: Prepare threat detection files\n",
		"        id: detection_prepare\n",
		fmt.Sprintf("        if: %s\n", detectionStepCondition),
	}
	if !data.activationJobOmitted {
		steps = append(steps,
			"        env:\n",
			"          ACTIVATION_DOWNLOAD_OUTCOME: ${{ steps."+detectionActivationDownloadID+".outcome }}\n",
		)
	} else if len(c.compileState.deferredPromptExpressions) > 0 {
		steps = append(steps, "        env:\n")
	}
	for _, mapping := range c.compileState.deferredPromptExpressions {
		steps = append(steps, fmt.Sprintf("          %s: ${{ %s }}\n", mapping.EnvVar, mapping.Content))
	}
	activationDir := "\"${RUNNER_TEMP}" + detectionActivationArtifactDir + "\""
	if data.activationJobOmitted {
		activationDir = "--no-activation"
	}
	var command strings.Builder
	command.WriteString("          bash \"${RUNNER_TEMP}/gh-aw/actions/prepare_detection_inputs.sh\" " + activationDir + " \"/tmp/gh-aw\"")
	for _, mapping := range c.compileState.deferredPromptExpressions {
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
func (c *Compiler) buildDetectionConclusionStep(data *WorkflowData) []string {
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
		fmt.Sprintf("        uses: %s\n", c.getCachedActionPin("actions/github-script", data)),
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
func (c *Compiler) buildDetectionTokenUsageSummaryStep(data *WorkflowData) []string {
	return []string{
		"      - name: Parse threat detection token usage for step summary\n",
		"        id: parse_detection_token_usage\n",
		"        if: " + detectionLogsRedactedCondition + "\n",
		"        continue-on-error: true\n",
		fmt.Sprintf("        uses: %s\n", c.getCachedActionPin("actions/github-script", data)),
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

// buildThreatDetectionAnalysisStep creates the main threat analysis step
func (c *Compiler) buildThreatDetectionAnalysisStep(data *WorkflowData) []string {
	var steps []string

	// Determine continue-on-error mode (same logic as buildDetectionConclusionStep).
	continueOnError, continueOnErrorExpr := resolveThreatDetectionContinueOnError(data)

	// Setup step
	steps = append(steps, []string{
		"      - name: Setup threat detection\n",
		"        id: detection_setup\n",
		fmt.Sprintf("        if: %s\n", detectionPreparedCondition),
		fmt.Sprintf("        uses: %s\n", c.getCachedActionPin("actions/github-script", data)),
		"        env:\n",
	}...)
	steps = append(steps, c.buildThreatDetectionContextEnvVars(data, continueOnError, continueOnErrorExpr)...)

	steps = append(steps, []string{
		"        with:\n",
		"          script: |\n",
	}...)

	// Require the setup_threat_detection.cjs module and call main with the template
	setupScript := c.buildSetupScriptRequire()
	formattedSetupScript := FormatJavaScriptForYAML(setupScript)
	steps = append(steps, formattedSetupScript...)

	// Only the legacy inline engine writes a sandboxed step summary.
	ensureSteps := []string{
		"      - name: Ensure threat-detection directory and log\n",
		fmt.Sprintf("        if: %s\n", detectionStepCondition),
		"        run: |\n",
		"          mkdir -p /tmp/gh-aw/threat-detection\n",
		"          touch /tmp/gh-aw/threat-detection/detection.log\n",
		fmt.Sprintf("          rm -f %s\n", constants.ThreatDetectionStepSummaryPath),
		fmt.Sprintf("          touch %s\n", constants.ThreatDetectionStepSummaryPath),
	}
	steps = append(steps, ensureSteps...)

	return steps
}

// buildSetupScriptRequire creates the setup script that requires the .cjs module
func (c *Compiler) buildSetupScriptRequire() string {
	// Build a simple require statement that calls the main function
	// The template is now read from file at runtime by the JavaScript module
	script := `const { setupGlobals } = require('` + SetupActionDestination + `/setup_globals.cjs');
setupGlobals(core, github, context, exec, io, getOctokit);
const { main } = require('` + SetupActionDestination + `/setup_threat_detection.cjs');
await main();`

	return script
}

// buildWorkflowContextEnvVars creates environment variables for workflow context
func (c *Compiler) buildWorkflowContextEnvVars(data *WorkflowData) []string {
	workflowName := data.Name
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

func (c *Compiler) buildThreatDetectionContextEnvVars(data *WorkflowData, continueOnError bool, continueOnErrorExpr *string) []string {
	envVars := c.buildWorkflowContextEnvVars(data)
	envVars = append(envVars,
		"          HAS_PATCH: ${{ needs.agent.outputs.has_patch }}\n",
		buildThreatDetectionContinueOnErrorEnvLine(continueOnError, continueOnErrorExpr),
	)
	if data.SafeOutputs != nil && data.SafeOutputs.CreateIssueArtifact != nil {
		envVars = append(envVars, "          GH_AW_DETECTION_REQUIRE_AGENT_OUTPUT: \"true\"\n")
	}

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
func (c *Compiler) buildResultsParsingScriptRequire() string {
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
func (c *Compiler) buildCustomThreatDetectionSteps(steps []any) []string {
	var result []string
	for _, step := range steps {
		if stepMap, ok := step.(map[string]any); ok {
			// Combine conditions as data before YAML serialization. This covers
			// block scalars, wrapped expressions, booleans and an initial - if: key.
			injected := make(map[string]any, typeutil.SafeAllocationCapacity(len(stepMap), 1))
			maps.Copy(injected, stepMap)
			injected["if"] = detectionPreparedCondition
			if original, hasIf := stepMap["if"]; hasIf {
				condition := stripExpressionWrapper(fmt.Sprint(original))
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

// buildUploadDetectionLogStep creates the step to upload the detection-artifact.
// In workflow_call context, the artifact name is prefixed to avoid name clashes when the
// same reusable workflow is called multiple times within a single workflow run.
// The prefix comes from the agent job output since the detection job depends on the agent job.
func (c *Compiler) buildUploadDetectionLogStep(data *WorkflowData) []string {
	detectionArtifactName := artifactPrefixExprForAgentDownstreamJob(data) + constants.DetectionArtifactName.String()
	threatLog.Printf("Building detection log upload step with artifact name %s", detectionArtifactName)
	steps := []string{
		"      - name: Upload threat detection log\n",
		"        if: " + detectionArtifactsRedactedCondition + "\n",
		fmt.Sprintf("        uses: %s\n", c.getActionPin("actions/upload-artifact")),
		"        with:\n",
		"          name: " + detectionArtifactName + "\n",
		"          path: |\n",
		"            /tmp/gh-aw/threat-detection/detection.log\n",
		"            " + detectionExecutionEvidencePath + "\n",
		"            " + constants.TmpGhAwDir + "/threat-detection/detection_usage.json\n",
		"            " + constants.TmpGhAwDir + "/threat-detection/detection_usage.jsonl\n",
		"            " + constants.TmpGhAwDir + "/threat-detection/detection_harness_retry.json\n",
	}
	if isFirewallEnabled(data) {
		threatLog.Print("Including firewall logs in detection log upload artifact")
		steps = append(steps,
			"            "+detectionFirewallLogsDir+"/logs/\n",
			"            "+detectionFirewallLogsDir+"/audit/\n",
		)
	}
	steps = append(steps, "          if-no-files-found: ignore\n")
	return steps
}

// No-output runs publish only compiler-generated execution evidence, never
// downloaded payloads or logs that did not pass redaction.
func (c *Compiler) buildUploadSkippedDetectionEvidenceStep(data *WorkflowData) []string {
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

// buildDetectionStepSummaryEchoStep creates a step that echoes the detection engine's
// sanitized step-summary file content. Runner console masking is only defence in depth.
//
// The detection engine execution step overrides $GITHUB_STEP_SUMMARY at the step level
// to ThreatDetectionStepSummaryPath so the AWF chroot can write to a reachable path.
// This step then echoes the file content; the runner will apply secret masking to the output.
func (c *Compiler) buildDetectionStepSummaryEchoStep() []string {
	summaryPath := constants.ThreatDetectionStepSummaryPath
	return []string{
		"      - name: Echo detection step summary\n",
		"        if: " + detectionArtifactsRedactedCondition + "\n",
		"        continue-on-error: true\n",
		"        run: |\n",
		fmt.Sprintf("          if [ -s %s ]; then\n", shellEscapeArg(summaryPath)),
		fmt.Sprintf("            cat %s\n", shellEscapeArg(summaryPath)),
		"          fi\n",
	}
}

// buildRenderDetectionLogStep creates a step that reads detection.log and pipes
// it to stdout wrapped in GitHub Actions group and stop-commands macros so that:
//   - the output is folded into a collapsible section in the Actions log UI, and
//   - any workflow-command-shaped lines in the log are not interpreted by the runner.
//
// Secret redaction (built-in patterns + MCP gateway tokens) is applied before
// the content is written, providing a defence-in-depth layer on top of the
// file-level redaction performed by redact_secrets.cjs.
func (c *Compiler) buildRenderDetectionLogStep(data *WorkflowData) []string {
	steps := []string{
		"      - name: Render detection log\n",
		"        if: " + detectionArtifactsRedactedCondition + "\n",
		"        continue-on-error: true\n",
		fmt.Sprintf("        uses: %s\n", c.getCachedActionPin("actions/github-script", data)),
		"        with:\n",
		"          script: |\n",
		"            const { setupGlobals } = require('" + SetupActionDestination + "/setup_globals.cjs');\n",
		"            setupGlobals(core, github, context, exec, io, getOctokit);\n",
		"            const { main } = require('" + SetupActionDestination + "/render_detection_log.cjs');\n",
		"            await main();\n",
	}
	return steps
}
