package workflow

import (
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

var (
	conditionalOTLPMetricsArtifactPath        = buildConditionalOTLPMetricsArtifactPath(false)
	conditionalArcDindOTLPMetricsArtifactPath = buildConditionalOTLPMetricsArtifactPath(true)
)

func buildConditionalOTLPMetricsArtifactPath(arcDind bool) string {
	metricsPath := "'" + constants.TmpGhAwDirSlash + constants.OtelMetricsJsonlFilename.String() + "'"
	if arcDind {
		metricsPath = fmt.Sprintf("format('{0}/gh-aw/%s', runner.temp)", constants.OtelMetricsJsonlFilename)
	}
	return "${{ env.GH_AW_OTEL_METRICS == 'true' && " + metricsPath + " || '' }}"
}

func buildConditionalAWFReflectArtifactPath(arcDind bool) string {
	reflectPath := "'" + constants.AWFReflectFilePath.String() + "'"
	if arcDind {
		reflectPath = "format('{0}/gh-aw/sandbox/firewall/awf-reflect.json', runner.temp)"
	}
	return "${{ steps.awf_reflect_summary.outputs.artifact_ready == 'true' && " + reflectPath + " || '' }}"
}

type postAgentOutputs struct {
	artifactPaths []string
	summaryStep   actions.Step
}

// collectPostAgentOutputs gathers paths for the unified upload and the associated summary.
// It starts from the initial paths already accumulated by generateAgentRunSteps and appends
// engine-declared output paths, log directories, observability files, safe-outputs files,
// patch/bundle paths, and firewall audit paths.
func (c *compilation) collectPostAgentOutputs(data *WorkflowData, engine CodingAgentEngine, logFileFull string, initialPaths []string) postAgentOutputs { //nolint:largefunc // Existing artifact policy remains explicit and ordered.
	paths := initialPaths
	paths = append(paths, agentExecutionEvidencePath, agentExecutionExitCodePath,
		constants.TmpGhAwDirSlash+"agent-session.jsonl", constants.TmpGhAwDirSlash+"agent-errors.jsonl",
		constants.TmpGhAwDirSlash+"aw-prompts/user.txt", constants.TmpGhAwDirSlash+"aw-prompts/system.txt")
	if data != nil && data.SandboxedAgentStepCount > 0 {
		paths = append(paths, sandboxedRunStepEventArtifact)
	}
	if data.Plugins.Enabled() {
		paths = append(paths, pluginInstallationsPath)
	}
	if data.Engine != nil && data.Engine.Durable != nil {
		paths = append(paths, constants.TmpGhAwDirSlash+"agent/durable-session.jsonl")
	}
	if hasSkillInventory(data, c.settings.effectiveUseSamples(data)) {
		paths = append(paths, constants.TmpGhAwDirSlash+"skill_inventory.json")
	}

	// Merge engine-declared output files into the unified artifact instead of creating a
	// separate agent_outputs artifact.
	paths = append(paths, getEngineArtifactPaths(engine)...)

	// Collect MCP logs.
	paths = append(paths, constants.TmpMcpLogsDir)

	// Collect DIFC proxy logs (proxy-tls certs + container stderr) when proxy was injected
	paths = append(paths, difcProxyLogPaths(data)...)

	scripts := buildMCPScriptsPostAgentOutputs(data.MCPScripts, c.getCachedActionPin)
	paths = append(paths, scripts.artifactPaths...)

	// Include the aggregated agent_usage.json in the agent artifact so third-party
	// tools can consume structured token data without parsing the step summary.
	// Requires AWF v0.25.8+
	if workflowFirewallEnabled(data) || engine.GetID() == string(constants.CopilotEngine) {
		paths = append(paths, constants.TmpGhAwDirSlash+constants.TokenUsageFilename.String())
	}
	if isModelRoutingEnabled(data) {
		// The post-run parser patches this runner-side copy with the AWF selection.
		// Keep it in the agent artifact; activation's separate "info" artifact remains
		// the compile-time snapshot for compatibility with existing downloads.
		paths = append(paths, constants.TmpGhAwDirSlash+"agent/aw_info.json")
		paths = append(paths, constants.TmpGhAwDirSlash+"agent/awf-routing-outcome.json")
	}
	if isModelRoutingEnabled(data) || engine.GetID() == string(constants.CopilotEngine) {
		paths = append(paths, constants.TmpGhAwDirSlash+"runtime/aw_info.json")
	}
	if engine.GetID() == string(constants.CopilotEngine) {
		paths = append(paths,
			constants.TmpGhAwDirSlash+"agent_usage.jsonl",
			constants.TmpGhAwDirSlash+"agent/model-endpoint-mismatch.json",
		)
	}
	if engineRunsSharedModelResolution(engine.GetID()) || engineUsesDeclarativeTierSelector(engine.GetID()) {
		// Configured and resolved model recorded by the shared "resolve configured model"
		// step in resolve_model_alias.cjs (or declarative tier selection in awf_model_routing.cjs);
		// unified_session.cjs projects it into aw_session.jsonl.
		paths = append(paths, constants.TmpGhAwDirSlash+modelResolutionRecordPath)
	}

	// Collect agent stdio logs path for unified upload
	paths = append(paths, logFileFull)
	paths = append(paths, constants.TmpGhAwDirSlash+"agent/harness_retry.json")

	// Include the pre-agent audit file (file listing of agent-related directories captured
	// before agent execution) so it is available in the agent artifact for post-run inspection.
	paths = append(paths, constants.PreAgentAuditFilePath.String())

	// Collect GitHub API rate-limit log for observability.
	// Written by github_rate_limit_logger.cjs during REST API calls.
	paths = append(paths, constants.TmpGhAwDirSlash+constants.GithubRateLimitsFilename.String())

	// Collect OTLP mirrors — enables post-hoc telemetry inspection without a live collector.
	// Each line contains a full OTLP/HTTP JSON payload for its signal.
	// Included when local telemetry is enabled, including with remote export disabled.
	if isOTLPLocalTelemetryEnabled(data) {
		paths = append(paths, constants.TmpGhAwDirSlash+constants.OtelJsonlFilename.String())
		paths = append(paths, conditionalOTLPMetricsArtifactPath)
		paths = append(paths, constants.TmpGhAwDirSlash+constants.OtlpExportErrorsFilename.String())
	}

	// Collect safe outputs and agent output paths for the unified artifact.
	// These were previously uploaded as separate safe-output and agent-output artifacts.
	if data.SafeOutputs != nil {
		// Raw safe-output NDJSON (copied to /tmp/gh-aw/ by generateOutputCollectionStep)
		paths = append(paths, constants.TmpGhAwDirSlash+constants.SafeOutputsFilename.String())
		// Processed agent output JSON produced by collect_ndjson_output.cjs
		paths = append(paths, constants.TmpGhAwDirSlash+constants.AgentOutputFilename.String())
		if data.EffectiveTools().Memory.Comment != nil {
			paths = append(paths, constants.TmpCommentMemoryDir)
		}
		// Custom safe-outputs jobs can declare additional agent-job filesystem paths
		// (via safe-outputs.jobs.*.artifacts) that their steps depend on. Persist them
		// in the unified agent artifact so they survive into the downstream job.
		paths = append(paths, collectSafeJobArtifactPaths(data.SafeOutputs.Jobs)...)
	}
	if isWorkQueueParticipant(data) {
		paths = append(paths, constants.WorkQueueFinishIntentPath)
		paths = append(paths, constants.WorkQueueIntentPath)
		for _, extension := range secretRedactionScannedExtensions {
			paths = append(paths, constants.WorkQueueClaimArtifactsPath+"/**/*"+extension)
		}
		if usesPatchesAndCheckouts(data.SafeOutputs) {
			paths = append(paths, constants.WorkQueueClaimArtifactsPath+"/*/aw-*.bundle")
		}
	}

	// Collect git patch path if safe-outputs with PR operations is configured.
	// NOTE: Git patch generation has been moved to the safe-outputs MCP server.
	// The patch is now generated when create_pull_request or push_to_pull_request_branch
	// tools are called, providing immediate error feedback if no changes are present.
	// Include patches in the artifact when:
	// 1. Safe outputs needs them for checkout (non-staged create_pull_request/push_to_pull_request_branch)
	// 2. Threat detection is enabled (detection job needs patches for security analysis, even when the
	//    safe-output handler is staged and doesn't need checkout itself)
	threatDetectionNeedsPatches := IsDetectionJobEnabled(data.SafeOutputs)
	if usesPatchesAndCheckouts(data.SafeOutputs) || threatDetectionNeedsPatches {
		paths = append(paths, constants.TmpAwPatchGlob)
		// Ordinary bundles preserve merge topology; incomplete local checkouts can
		// instead upload a versioned object-pack recovery envelope at the same path.
		// Binary transports are not text-scanned directly. Ordinary .patch files
		// cover the commit diff; recovery .patch files preview every packed object,
		// and the publisher verifies that preview before fetching or importing
		// (see isKnownUnscannedButAllowedForUpload in step_order_validation.go). The
		// artifact upload step already sets if-no-files-found: ignore, so including
		// the bundle glob here is safe even when no bundle files exist.
		paths = append(paths, constants.TmpAwBundleGlob)
	}

	// Include firewall audit/observability logs in the unified agent artifact
	// so all agent job outputs ship as a single artifact (AWF v0.25.0+).
	if workflowFirewallEnabled(data) {
		if isArcDindTopology(data) {
			// On ARC/DinD, logs are under ${{ runner.temp }}/gh-aw (daemon-visible path).
			// Use ${{ runner.temp }} because `with:` blocks expand Actions expressions, not shell vars.
			paths = append(paths, constants.AWFConfigFilePathExpr)
			paths = append(paths, constants.AWFResolvedConfigFilePathExpr)
			paths = append(paths, constants.AWFProxyLogsDirExpr+"/")
			paths = append(paths, constants.AWFAuditDirExpr+"/")
		} else {
			paths = append(paths, constants.AWFConfigFilePath.String())
			paths = append(paths, constants.AWFResolvedConfigFilePath.String())
			paths = append(paths, constants.AWFProxyLogsDir.String()+"/")
			paths = append(paths, constants.AWFAuditDir.String()+"/")
		}
		paths = append(paths, buildConditionalAWFReflectArtifactPath(isArcDindTopology(data)))
	}

	// For ARC/DinD, rewrite all /tmp/gh-aw/ paths to ${{ runner.temp }}/gh-aw/ so
	// the artifact upload has a single root. A consolidation step (emitted before upload)
	// copies the files from /tmp/gh-aw/ to the runner.temp location. See gh-aw#34896 Bug B.
	if isArcDindTopology(data) {
		paths = rewriteTmpGhAwPathsForArcDind(paths)
	}

	compilerYamlLog.Printf("Collected %d artifact path(s) for unified agent upload", len(paths))
	return postAgentOutputs{artifactPaths: paths, summaryStep: scripts.summaryStep}
}

// generateSummarySteps emits all GITHUB_STEP_SUMMARY log-parsing steps for the agent job.
// It covers agent log parsing, MCP scripts, MCP gateway, firewall logs, token usage,
// AWF reflect summary, and observability summary.
func (c *compilation) generateSummarySteps(yaml *strings.Builder, result *agentResult, engine CodingAgentEngine, scriptsSummary actions.Step) {
	data := result.data
	// Parse agent logs for GITHUB_STEP_SUMMARY
	if protectedSessionCaptureParserID(engine) == "" {
		c.generateLogParsing(yaml, data, engine, nil)
	}

	if scriptsSummary != nil {
		result.insert(yaml, "mcp-scripts-summary", scriptsSummary)
	}

	// Parse MCP gateway logs for GITHUB_STEP_SUMMARY.
	// The MCP gateway is always enabled, even when agent sandbox is disabled.
	c.generateMCPGatewayLogParsing(yaml, data)

	// Add firewall log parsing for all firewall-enabled engines.
	// This replaces the previous per-engine blocks (Copilot, Codex, Claude) and extends
	// support to all engines (including Gemini) so every agentic workflow uploads audit logs.
	if workflowFirewallEnabled(data) {
		result.insert(yaml, "firewall-logs", generateFirewallLogParsingStep(data.Sandbox.Agent, isArcDindTopology(data), data.Enclaves.HasCloudHypervisor()))
	}

	// Parse token usage and append to the step summary. Copilot can fall back to
	// its session usage checkpoint when the firewall proxy is unavailable.
	if workflowFirewallEnabled(data) || engine.GetID() == string(constants.CopilotEngine) {
		c.generateTokenUsageSummary(yaml, data)
	}

	// Append AWF API proxy reflection data (available endpoints and models) to step summary.
	// This data is fetched from the /reflect endpoint by copilot_harness.cjs before the
	// agent exits and persisted to /tmp/gh-aw/awf-reflect.json.
	if workflowFirewallEnabled(data) {
		c.generateAWFReflectSummary(yaml, data)
	}

	// Synthesize a compact observability section from runtime artifacts when OTLP is enabled.
	c.generateObservabilitySummary(yaml, data)
}

func (c *compilation) generateOTLPMetricsConclusionStep(yaml *strings.Builder, data *WorkflowData) {
	if !isOTLPLocalTelemetryEnabled(data) {
		return
	}
	yaml.WriteString("      - name: Emit OTLP job conclusion before artifacts\n")
	yaml.WriteString("        if: always() && env.GH_AW_OTEL_METRICS == 'true'\n")
	yaml.WriteString("        continue-on-error: true\n")
	yaml.WriteString("        run: node \"${RUNNER_TEMP}/gh-aw/actions/action_conclusion_otlp.cjs\"\n")
	yaml.WriteString("        env:\n")
	yaml.WriteString("          INPUT_JOB_NAME: ${{ github.job }}\n")
	yaml.WriteString("          GH_AW_JOB_RESULT: ${{ job.status }}\n")
	yaml.WriteString("          GH_AW_OTEL_CONCLUSION_PREUPLOAD: 'true'\n")
}

// generatePostAgentCollectionAndUpload orchestrates the post-agent phase:
// engine output cleanup, artifact path accumulation via collectPostAgentOutputs,
// step-summary generation via generateSummarySteps, safe-outputs/memory/staging artifact uploads,
// post-steps, the unified artifact upload, token invalidation, dev-mode actions restore,
// and step-order validation.
func (c *compilation) generatePostAgentCollectionAndUpload(order *StepOrderTracker, yaml *strings.Builder, result *agentResult, engine CodingAgentEngine, artifactPaths []string, logFileFull string, checkoutMgr *CheckoutManager) (bool, error) { //nolint:largefunc // Existing post-agent orchestration preserves generated step order.
	data := result.data
	compilerYamlLog.Print("Generating post-agent collection and upload steps")
	if enclaveDiagnosticsEnabled(data) {
		result.insert(yaml, "collect-diagnostics", generateEnclaveDiagnosticsCollect())
		result.insert(yaml, "upload-diagnostics", enclaveDiagnosticsUploadStep())
	}

	// Generate engine output cleanup step so workspace files are removed after collection.
	// The engine-declared output paths are gathered by collectPostAgentOutputs below.
	if cleanup, ok := generateCleanupStep(engine.GetDeclaredOutputFiles()); ok {
		installation{engineScriptStep(cleanup)}.emit(result, yaml)
	}

	// Collect all artifact paths for the unified upload.
	outputs := c.collectPostAgentOutputs(data, engine, logFileFull, artifactPaths)
	artifactPaths = outputs.artifactPaths

	// Emit all GITHUB_STEP_SUMMARY log-parsing steps.
	c.generateSummarySteps(yaml, result, engine, outputs.summaryStep)

	// Write a minimal agent_output.json placeholder when the engine fails before
	// producing any safe outputs, so downstream safe_outputs and conclusion jobs
	// receive a valid (empty) JSON file instead of an ENOENT error.
	// The placeholder is only written if the engine did not already write the file.
	if data.SafeOutputs != nil {
		c.generateAgentOutputPlaceholderStep(yaml, data)
	}

	// Add repo-memory artifact upload to save state for push job
	stores := data.EffectiveTools().Memory
	uploads := memoryUploads{
		prefix: artifactPrefixExprForDownstreamJob(data), redaction: secretRedactionSuccessCondition(data), pin: c.getActionPin,
		add: func(step actions.Step) { result.addGenerated(yaml, []actions.Step{step}) },
		recovery: func(id, target, dir string) {
			generateRecoveryEnvelopeValidationStep(yaml, id, target, data, c.getActionPin, dir)
		},
	}
	uploads.repo(stores.Repo)

	// Add cache-memory validation (after agent execution)
	// This filters and validates files before they are committed, saved, or uploaded.
	result.addGenerated(yaml, cacheValidationSteps(stores.Cache, func(repo string) string {
		return getCachedActionPinWithPins(repo, data, c.pinServices())
	}))

	// Commit validated cache-memory changes to the current integrity branch.
	result.addGenerated(yaml, cacheCommitSteps(stores.Cache))

	// Add cache-memory artifact upload (after agent execution)
	// This ensures artifacts are uploaded after the agent has finished modifying the cache
	uploads.cache(stores.Cache, IsDetectionJobEnabled(data.SafeOutputs))

	// Commit and validate drive-memory changes, then either publish them directly or
	// stage them for the post-detection update job.
	drives := driveEntries(stores.Drive)
	result.addGenerated(yaml, driveGitCommits(drives))
	result.addGenerated(yaml, driveValidations(drives, func(repo string) string { return getCachedActionPinWithPins(repo, data, c.pinServices()) }))
	commitsDrive := uploads.drive(drives, IsDetectionJobEnabled(data.SafeOutputs))

	// Add safe-outputs assets artifact upload (after agent execution)
	// This creates a separate artifact for assets that will be downloaded by upload_assets job
	if upload := generateSafeOutputsAssetsArtifactUpload(data, c.getActionPin); upload != nil {
		result.insert(yaml, "assets-staging", upload)
	}

	// Add safe-outputs upload-artifact staging upload (after agent execution)
	// This creates a separate artifact for files the model staged for artifact upload,
	// to be downloaded and processed by the upload_artifact job
	if upload := generateSafeOutputsArtifactStagingUpload(data, c.getActionPin); upload != nil {
		result.insert(yaml, "artifacts-staging", upload)
	}

	// Add safe-outputs upload-code-coverage staging upload (after agent execution)
	// This creates a separate artifact for the coverage report file the model staged,
	// to be downloaded and processed by the upload_code_coverage job
	if upload := generateSafeOutputsCodeCoverageStagingUpload(data, c.getActionPin); upload != nil {
		result.insert(yaml, "code_coverage-staging", upload)
	}

	// Add post-steps (if any) after AI execution
	if err := result.writeAgentSection(yaml, data, "post-steps", data.PostSteps); err != nil {
		return false, err
	}
	c.generateSandboxedRunStepActivityCollector(yaml, data)

	// Write the metrics mirror before ARC/DinD copies files out of /tmp/gh-aw/.
	c.generateOTLPMetricsConclusionStep(yaml, data)

	// For ARC/DinD, consolidate all artifact files under ${{ runner.temp }}/gh-aw/
	// before upload. Without this, upload-artifact receives paths from two roots
	// (/tmp/gh-aw/ and ${{ runner.temp }}/gh-aw/), computes "/" as the common ancestor,
	// and creates a nested directory layout that breaks downstream artifact downloads.
	// See gh-aw#34896 Bug B.
	if isArcDindTopology(data) {
		result.insert(yaml, "arc-consolidate", generateArcDindArtifactConsolidationStep(arcDindArtifactCopy{
			sourcePath: "sandbox/agent/harness_retry.json",
			targetPath: "agent/harness_retry.json",
		}))
	}

	generateFirewallLogOwnershipRecovery(yaml, data, "Prepare firewall logs for artifact upload")

	generateRecoveryEnvelopeValidationStep(yaml, "validate_final_recovery_envelopes", "final agent uploads", data, c.getActionPin, recoveryArtifactScanRoots(artifactPaths)...)

	// Generate single unified artifact upload with all collected paths.
	// In workflow_call context, apply the per-invocation prefix to avoid name clashes.
	agentArtifactPrefix := artifactPrefixExprForDownstreamJob(data)
	compilerYamlLog.Printf("Emitting unified agent artifact upload with %d path(s)", len(artifactPaths))
	behaviorEngine, protectedSessionCapture := engine.(*BehaviorDefinedEngine)
	protectedSessionCapture = protectedSessionCapture && behaviorEngine.protectedSessionCaptureEnabled()
	if data.SafeOutputs != nil && safeoutputs.IsRoutedRequestContinuation(data.SafeOutputs) {
		result.insert(yaml, "continuation-evidence", generateContinuationEvidenceStep(c.getActionPin("actions/github-script"), secretRedactionSuccessCondition(data), isArcDindTopology(data), protectedSessionCapture))
	}
	upload := agentUpload{order: order, pin: c.getActionPin("actions/upload-artifact"), prefix: agentArtifactPrefix, condition: agentUploadCondition(secretRedactionSuccessCondition(data), protectedSessionCapture)}
	if (data.SafeOutputs != nil && !data.SafeOutputs.AutoInjectedCreateIssue) || c.adaptiveRoutingActive(data) {
		result.insert(yaml, "fallback-upload", upload.fallback(workflowFirewallEnabled(data), isArcDindTopology(data)))
	}
	if len(artifactPaths) != 0 {
		result.insert(yaml, "agent-upload", upload.step("Upload agent artifacts", "agent", artifactPaths))
	}

	// In dev mode the setup action is referenced via a local path (./actions/setup), so its files
	// live in the workspace. When a checkout: entry targets an external repository without a path
	// (e.g. "checkout: [{repository: owner/other-repo}]"), actions/checkout replaces the workspace
	// root with the external repository content, removing the actions/setup directory.
	// Without restoring it, the runner's post-step for Setup Scripts would fail with
	// "Can't find 'action.yml', 'action.yaml' or 'Dockerfile' under .../actions/setup".
	// We add a restore checkout step (if: always()) as the final step so the post-step
	// can always find action.yml and complete its /tmp/gh-aw cleanup.
	if c.settings.GetActionMode().IsDev() && checkoutMgr.HasExternalRootCheckout() {
		result.insert(yaml, "restore-actions", c.generateRestoreActionsSetupStep())
		compilerYamlLog.Print("Added restore actions folder step to agent job (dev mode with external root checkout)")
	}

	// Validate step ordering - this is a compiler check to ensure security
	if err := order.ValidateStepOrdering(); err != nil {
		// This is a compiler bug if validation fails
		return false, fmt.Errorf("step ordering validation failed: %w", err)
	}
	return commitsDrive, nil
}

func generateFirewallLogOwnershipRecovery(yaml *strings.Builder, data *WorkflowData, name string) {
	if isCloudHypervisorRuntime(data) || hasCloudHypervisorEnclaves(data) {
		fmt.Fprintf(yaml, `      - name: %s
        if: always()
        run: |
          for dir in %s %s; do
            if [[ -d "$dir" && ! -L "$dir" ]]; then
              sudo -n chown -hR --from=root "$(id -u)" "$dir" || echo "::warning::Could not reclaim firewall logs in $dir"
            fi
          done
`, name, constants.AWFProxyLogsDir, constants.AWFAuditDir)
	}
}

func (c *compilation) generateSandboxedRunStepActivityCollector(yaml *strings.Builder, data *WorkflowData) {
	if data == nil || data.SandboxedAgentStepCount == 0 {
		return
	}
	yaml.WriteString("      - name: Collect sandboxed run-step activity\n")
	yaml.WriteString("        if: always()\n")
	yaml.WriteString("        continue-on-error: true\n")
	yaml.WriteString("        shell: /bin/bash --noprofile --norc -pe -o pipefail {0}\n")
	yaml.WriteString("        env:\n")
	for _, name := range sandboxedRunStepHostStartupEnvVarNames {
		yaml.WriteString("          " + name + ": ''\n")
	}
	yaml.WriteString("        run: |\n")
	yaml.WriteString("          export PATH=" + sandboxedRunStepHostPath + "\n")
	yaml.WriteString("          event_dir=\"$RUNNER_TEMP/gh-aw-sandboxed-run-events\"\n")
	yaml.WriteString("          [[ -d \"$event_dir\" && ! -L \"$event_dir\" && -d /tmp/gh-aw && ! -L /tmp/gh-aw ]] || exit 0\n")
	yaml.WriteString("          shopt -s nullglob\n")
	yaml.WriteString("          events=(\"$event_dir\"/step-*.tsv)\n")
	yaml.WriteString("          ((${#events[@]} > 0)) || exit 0\n")
	yaml.WriteString("          output=$(mktemp /tmp/gh-aw/.sandboxed-run-steps.XXXXXX)\n")
	yaml.WriteString("          trap 'rm -f \"$output\"' EXIT\n")
	yaml.WriteString("          for event in \"${events[@]}\"; do\n")
	yaml.WriteString("            IFS=$'\\t' read -r exit_code duration_ms < \"$event\"\n")
	yaml.WriteString("            [[ \"$exit_code\" =~ ^[0-9]{1,3}$ && \"$duration_ms\" =~ ^[0-9]{1,12}$ ]] || continue\n")
	yaml.WriteString("            outcome=success\n")
	yaml.WriteString("            [[ \"$exit_code\" -eq 0 ]] || outcome=failure\n")
	yaml.WriteString("            printf '{\"outcome\":\"%s\",\"exitCode\":%s,\"durationMs\":%s}\\n' \"$outcome\" \"$exit_code\" \"$duration_ms\" >> \"$output\"\n")
	yaml.WriteString("          done\n")
	yaml.WriteString("          if [[ -s \"$output\" ]]; then mv -fT \"$output\" /tmp/gh-aw/sandboxed-run-steps.jsonl; else rm -f \"$output\"; fi\n")
	yaml.WriteString("          trap - EXIT\n")
}
