// Package workflow - top-level detection job assembler.
package workflow

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/sliceutil"
	yamlparser "github.com/goccy/go-yaml"
)

// buildDetectionJob creates a separate detection job that runs after the agent job.
// The job downloads the agent artifact to access output files, then runs all threat detection
// steps. It outputs detection_success and detection_conclusion for downstream jobs.
// Returns nil if threat detection is not configured.
func (c *Compiler) buildDetectionJob(data *WorkflowData) (*Job, error) { //nolint:largefunc // Keep detection job assembly and its ordered setup steps together.
	threatLog.Print("Building separate detection job")
	if data.SafeOutputs == nil || data.SafeOutputs.ThreatDetection == nil {
		threatLog.Print("Threat detection not configured, skipping detection job")
		return nil, nil
	}

	// When the engine is explicitly disabled and there are no custom steps,
	// there is nothing to run in the detection job — skip it entirely.
	// The detection job would only create an empty detection.log and the parser
	// would correctly fail with "No THREAT_DETECTION_RESULT found".
	if !IsDetectionJobEnabled(data.SafeOutputs) {
		threatLog.Print("Threat detection engine disabled with no custom steps, skipping detection job")
		return nil, nil
	}
	if err := c.validateBundledDetectionEngine(data); err != nil {
		return nil, err
	}
	if _, err := c.detectionCheckouts(data); err != nil {
		return nil, err
	}
	detectionEngineID := c.getThreatDetectionEngineID(data)
	needs := []string{string(constants.AgentJobName)}
	if !data.activationJobOmitted {
		needs = append(needs, string(constants.ActivationJobName))
	}
	needs = appendDeferredPromptProducers(needs, data.DeferredPromptExpressions)
	if !data.SafeOutputs.ThreatDetection.EngineDisabled && !isThreatDetectionCapableEngineID(detectionEngineID) {
		engine, err := c.getAgenticEngine(detectionEngineID)
		if err != nil {
			return nil, fmt.Errorf("resolving imported detection engine %q: %w", detectionEngineID, err)
		}
		imported, ok := engine.(*BehaviorDefinedEngine)
		if !ok || imported.GetID() != detectionEngineID {
			return nil, fmt.Errorf("detection engine %q does not have a behavior-defined execution", detectionEngineID)
		}
		if _, exists := data.enginePrerequisites[detectionEngineID]; !exists {
			return nil, fmt.Errorf("self-detecting imported engine %q has no captured runtime/setup prerequisites; import its definition instead of declaring it inline", detectionEngineID)
		}
		model := data.SafeOutputs.ThreatDetection.Model
		if model == "" {
			model = inheritedDetectionModel(data, detectionEngineID)
		}
		if model == "" {
			model = imported.GetDefaultDetectionModel()
		}
		providerPrefix := ""
		if behavior := imported.behavior(); behavior != nil && behavior.Execution != nil {
			providerPrefix = behavior.Execution.ModelEnvProviderPrefix
		}
		provider, name, qualified := strings.Cut(model, "/")
		if model == "" || (!isExpression(model) && ((qualified && (provider == "" || name == "")) || (!qualified && providerPrefix == ""))) {
			return nil, fmt.Errorf("imported detection engine %q requires a provider-qualified model in safe-outputs.threat-detection.model or engine.models.default", detectionEngineID)
		}
		if isFeatureEnabled(constants.GHAWDetectionFeatureFlag, data) {
			detectionData := c.externalDetectorSetupData(data, detectionEngineID)
			if imported.behavior() == nil || imported.behavior().Execution == nil || imported.behavior().Execution.CommandName == "" {
				return nil, fmt.Errorf("imported detection engine %q requires behaviors.execution.command-name", detectionEngineID)
			}
			prerequisiteJobs, err := detectorPrerequisiteJobs(data.enginePrerequisites[detectionEngineID], detectionData.EngineConfig.Version, data.Jobs, needs)
			if err != nil {
				return nil, fmt.Errorf("imported detection engine %q prerequisites: %w", detectionEngineID, err)
			}
			needs = append(needs, prerequisiteJobs...)
		}
	}

	var steps []string

	// Add setup action steps (same as agent job - installs the agentic engine)
	setupActionRef := c.resolveActionReference("./actions/setup", data)
	if setupActionRef != "" || c.actionMode.IsScript() {
		// For dev mode (local action path), checkout the actions folder first
		steps = append(steps, c.generateCheckoutActionsFolder(data)...)
		// Detection job depends on agent job; reuse the agent's trace ID so all jobs share one OTLP trace
		traceSourceJob := constants.ActivationJobName
		if data.activationJobOmitted {
			traceSourceJob = constants.AgentJobName
		}
		detectionTraceID := fmt.Sprintf("${{ needs.%s.outputs.setup-trace-id }}", traceSourceJob)
		detectionParentSpanID := setupParentSpanNeedsExpr(traceSourceJob)
		steps = append(steps, c.generateSetupStepForJob("detection", data, setupActionRef, SetupActionDestination, false, detectionTraceID, detectionParentSpanID, "")...)
	}

	// Keep activation's prompt separate from the agent's diagnostic copy.
	// Without an activation job there is no trusted prompt; the agent copy is never a substitute.
	if !data.activationJobOmitted {
		steps = append(steps, buildDetectionActivationArtifactDownloadSteps(data, c.getActionPin)...)
	}

	// Download agent output artifact to access output files (agent_output.json, patches).
	// Use agent-downstream prefix since this job depends on the agent job.
	agentArtifactPrefix := artifactPrefixExprForAgentDownstreamJob(data)
	steps = append(steps, buildAgentOutputDownloadSteps(agentArtifactPrefix, c.getActionPin)...)
	// Do not attribute the agent's usage to detection, even when its scan is skipped.
	steps = append(steps,
		"      - name: Clear agent token usage\n",
		"        if: always()\n",
		"        run: rm -f /tmp/gh-aw/agent_usage.json\n",
	)
	if !data.activationJobOmitted {
		steps = append(steps, buildDetectionActivationMetadataRestoreStep()...)
		// Download experiment artifact so the detection agent can read the current variant assignments.
		// The experiment artifact is uploaded by the activation job.
		steps = append(steps, buildExperimentArtifactDownloadSteps(data, c.getActionPin)...)
	}

	// Restore the agent's prepared repositories for offline bundle inspection.
	checkoutSteps := c.buildWorkspaceCheckoutForDetectionStep(data)
	steps = append(steps, checkoutSteps...)

	// Add all threat detection steps
	detectionStepsContent := c.buildDetectionJobSteps(data, steps...)
	steps = append(steps, detectionStepsContent...)

	// Build job outputs
	outputs := map[string]string{
		"detection_success":                 "${{ steps.detection_conclusion.outputs.success }}",
		"detection_conclusion":              "${{ steps.detection_conclusion.outputs.conclusion }}",
		"detection_reason":                  "${{ steps.detection_conclusion.outputs.reason }}",
		"detection_threat_kinds":            "${{ steps.detection_conclusion.outputs.threat_kinds }}",
		"detection_models":                  "${{ steps.parse_detection_token_usage.outputs.models }}",
		"detection_model_names_unavailable": "${{ steps.parse_detection_token_usage.outputs.model_names_unavailable }}",
		"run_detection":                     "${{ steps.detection_guard.outputs.run_detection }}",
		"aic":                               "${{ steps.parse_detection_token_usage.outputs.aic }}",
	}

	// Scan the effective detection engine config for needs.<customJob>.outputs.*
	// expressions and add the referenced custom jobs as direct dependencies of the
	// detection job. Use the effective env (same-engine inheritance + detection-specific overrides)
	// so expressions from the main engine.env are not missed when a detection engine config exists.
	var detectionSpecificEnv map[string]string
	if data.SafeOutputs != nil && data.SafeOutputs.ThreatDetection != nil && data.SafeOutputs.ThreatDetection.EngineConfig != nil {
		detectionSpecificEnv = data.SafeOutputs.ThreatDetection.EngineConfig.Env
	}
	effectiveDetectionEnv := mergeThreatDetectionEngineEnv(data, detectionEngineID, detectionSpecificEnv)
	var engineConfigBuilder strings.Builder
	engineConfigBuilder.WriteString(strings.Join(checkoutSteps, ""))
	for _, envValue := range effectiveDetectionEnv {
		engineConfigBuilder.WriteByte('\n')
		engineConfigBuilder.WriteString(envValue)
	}
	if ResolveEngineID(data) == detectionEngineID {
		if agentConfig := getAgentConfig(data); agentConfig != nil {
			for _, targetName := range sliceutil.SortedKeys(agentConfig.Targets) {
				target := agentConfig.Targets[targetName]
				if target == nil {
					continue
				}
				engineConfigBuilder.WriteByte('\n')
				engineConfigBuilder.WriteString(target.AuthHeader)
				engineConfigBuilder.WriteByte('\n')
				engineConfigBuilder.WriteString(target.SessionId)
				for _, key := range sliceutil.SortedKeys(target.ExtraHeaders) {
					engineConfigBuilder.WriteByte('\n')
					engineConfigBuilder.WriteString(target.ExtraHeaders[key])
				}
				for _, key := range sliceutil.SortedKeys(target.ExtraBodyFields) {
					engineConfigBuilder.WriteByte('\n')
					engineConfigBuilder.WriteString(target.ExtraBodyFields[key])
				}
			}
		}
	}
	engineConfigContent := engineConfigBuilder.String()
	if engineConfigContent != "" {
		hasNeedsReference := strings.Contains(engineConfigContent, "needs.")
		if len(data.Jobs) > 0 {
			engineConfigJobs := c.getReferencedCustomJobs(engineConfigContent, data.Jobs)
			for _, jobName := range engineConfigJobs {
				if isBuiltinJobName(jobName) {
					continue
				}
				if !slices.Contains(needs, jobName) {
					needs = append(needs, jobName)
					threatLog.Printf("Added custom job '%s' to detection needs because it's referenced in engine configuration", jobName)
				}
			}
		}
		if hasNeedsReference {
			for _, builtinJobName := range sliceutil.SortedKeys(constants.KnownBuiltInJobNames) {
				if slices.Contains(needs, builtinJobName) {
					continue
				}
				if strings.Contains(engineConfigContent, fmt.Sprintf("needs.%s.", builtinJobName)) {
					warningMsg := fmt.Sprintf(
						"Detection engine configuration references built-in job '%s' in a detection-job needs expression. "+
							"Built-in jobs are managed by the compiler and cannot be added as direct detection dependencies; "+
							"this expression will silently evaluate to an empty string at runtime.",
						builtinJobName,
					)
					fmt.Fprintln(os.Stderr, console.FormatWarningMessage(warningMsg))
					c.IncrementWarningCount()
				}
			}
		}
	}

	// Determine runs-on: use threat detection override if set, otherwise ubuntu-latest.
	// The detection job runs on a fresh runner separate from the agent job, so it does
	// not need the same custom runner as safe-outputs.
	runsOn := "runs-on: ubuntu-latest"
	if data.SafeOutputs.ThreatDetection.RunsOn != "" {
		runsOn = normalizeRunsOnSnippet(data.SafeOutputs.ThreatDetection.RunsOn)
	}

	// Detection job condition: always run whenever the agent job was not skipped,
	// regardless of whether the agent produced outputs (output_types) or a patch.
	// This ensures detection is never bypassed even when the agent calls noop/boop —
	// the detection_guard step inside the job handles the no-output case by setting
	// run_detection=false, and detection_conclusion short-circuits with conclusion=skipped,
	// success=true, so downstream jobs (safe_outputs, update_cache_memory) see
	// needs.detection.result == 'success' and behave correctly.
	alwaysFunc := BuildFunctionCall("always")
	agentNotSkipped := BuildNotEquals(
		BuildPropertyAccess(fmt.Sprintf("needs.%s.result", constants.AgentJobName)),
		BuildStringLiteral("skipped"),
	)
	jobConditionNode := BuildAnd(alwaysFunc, agentNotSkipped)
	jobConditionNode = requireSafeOutputsAgentSuccess(jobConditionNode, data.SafeOutputs)

	// When detection is expression-controlled, add the caller expression to the condition so
	// GitHub Actions skips the detection job at runtime when the expression evaluates to false.
	if data.SafeOutputs.ThreatDetection.EnabledExpr != nil {
		rawExpr := extractRawExpression(*data.SafeOutputs.ThreatDetection.EnabledExpr)
		jobConditionNode = BuildAnd(jobConditionNode, &ExpressionNode{Expression: rawExpr})
		threatLog.Printf("Detection job condition includes runtime expression: %s", rawExpr)
	}

	jobCondition := RenderCondition(jobConditionNode)

	// Determine permissions for the detection job.
	// - Always grant contents: read because the workspace checkout (for patch context)
	//   requires it, and contents: read is a minimal read-only permission.
	//   The checkout is conditional on has_patch at runtime, but permissions cannot
	//   be set conditionally in GitHub Actions.
	// - In dev/script mode, contents: read is also needed for the actions folder checkout.
	// - When permissions.copilot-requests is set to write, the detection job runs the Copilot CLI
	//   and requires copilot-requests: write for authentication.
	// - When the engine uses GitHub OIDC (WIF) auth, the detection job's api-proxy also needs
	//   to mint a GitHub OIDC token for the token exchange. Without id-token: write,
	//   ACTIONS_ID_TOKEN_REQUEST_URL/TOKEN are not set in the runner environment and the
	//   api-proxy returns HTTP 401 on every request (mirrors validateOIDCPermissions logic).
	// - When observability.otlp.github-app is configured without app-id/private-key
	//   credentials, id-token: write is also needed (mirrors validateOIDCPermissions).
	detectionAuthData := buildExternalDetectorWorkflowData(data, detectionEngineID)
	detectionAuthData.Model = inheritedDetectionModel(data, detectionEngineID)
	if model := data.SafeOutputs.ThreatDetection.Model; model != "" {
		detectionAuthData.Model = model
	}
	brokeredInference := usesTokenBrokerInference(detectionAuthData)
	steps = append(steps, c.buildTokenBrokerInvalidationStep(detectionAuthData)...)
	copilotRequestsEnabled := hasCopilotRequestsWritePermission(data) && !brokeredInference
	perms := NewPermissionsContentsRead()
	if copilotRequestsEnabled {
		perms.Set(PermissionCopilotRequests, PermissionWrite)
	}
	if brokeredInference {
		perms.Set(PermissionIdToken, PermissionWrite)
	}
	// A custom-steps-only detector does not execute the selected connector profile,
	// even though detectionAuthData contains the inherited engine configuration.
	connectorEngineDisabled := data.SafeOutputs.ThreatDetection.EngineDisabled && usesConnectorInferenceOIDC(data)
	if !connectorEngineDisabled && detectionAuthData.EngineConfig != nil &&
		detectionAuthData.EngineConfig.Auth != nil &&
		detectionAuthData.EngineConfig.Auth.Type == "github-oidc" {
		if !awfSupportsExcludeEnv(getFirewallConfig(detectionAuthData)) {
			return nil, fmt.Errorf(
				"safe-outputs.threat-detection.engine.auth.type: github-oidc requires AWF %s or newer to keep Actions OIDC credentials out of the agent container. Set sandbox.agent.version to %s or newer",
				constants.AWFExcludeEnvMinVersion,
				constants.AWFExcludeEnvMinVersion,
			)
		}
		perms.Set(PermissionIdToken, PermissionWrite)
	}
	if hasOTLPGitHubOIDCAuth(data.ParsedFrontmatter, data.RawFrontmatter) {
		perms.Set(PermissionIdToken, PermissionWrite)
	}
	permissions := perms.RenderToYAML()

	// Determine environment: use threat detection override if set, otherwise inherit from
	// the top-level environment (matching the same unconditional fallback used by agent
	// and safe-output jobs so that environment-scoped secrets are accessible).
	environment := data.Environment
	if data.SafeOutputs.ThreatDetection.Environment != "" {
		// ThreatDetectionConfig.Environment holds the raw environment name; normalize it to
		// a YAML field so Job.Environment renders as "environment: <name>" not just "<name>".
		environment = "environment: " + data.SafeOutputs.ThreatDetection.Environment
	}

	job := &Job{
		Name:                     string(constants.DetectionJobName),
		Needs:                    needs,
		If:                       jobCondition,
		RunsOn:                   c.indentYAMLLines(runsOn, "    "),
		Environment:              c.indentYAMLLines(environment, "    "),
		Permissions:              permissions,
		Steps:                    steps,
		Outputs:                  outputs,
		TimeoutMinutesExpression: resolveDetectionJobTimeoutValue(data),
	}

	threatLog.Printf("Built detection job with %d steps, depends on: %v", len(steps), needs)
	return job, nil
}

const detectionActivationArtifactDir = "/gh-aw-detection-activation"
const detectionActivationDownloadID = "download-detection-activation"

func buildDetectionActivationArtifactDownloadSteps(data *WorkflowData, pinAction func(string) string) []string {
	return buildArtifactDownloadSteps(ArtifactDownloadConfig{
		ArtifactName: artifactPrefixExprForDownstreamJob(data) + constants.ActivationArtifactName.String(),
		DownloadPath: "${{ runner.temp }}" + detectionActivationArtifactDir,
		StepName:     "Download activation artifact",
		StepID:       detectionActivationDownloadID,
	}, pinAction)
}

// Restore activation metadata after the agent download so agent-artifact copies never win.
// Runs even when detection is skipped because later steps read these paths.
func buildDetectionActivationMetadataRestoreStep() []string {
	return []string{
		"      - name: Restore activation metadata\n",
		"        if: always()\n",
		"        run: |\n",
		"          bash \"${RUNNER_TEMP}/gh-aw/actions/restore_detection_activation_metadata.sh\" \"${RUNNER_TEMP}" + detectionActivationArtifactDir + "\" \"/tmp/gh-aw\"\n",
	}
}

// Inspect Actions expressions, not YAML source text: ordinary script text is
// not a dependency, and a bare step condition is already an expression.
func detectorPrerequisiteJobs(prereqs parser.EnginePrerequisites, version string, jobs map[string]any, needs []string) ([]string, error) {
	var section struct {
		Steps []map[string]any `yaml:"pre-agent-steps"`
	}
	if err := yamlparser.Unmarshal([]byte(prereqs.PreAgentSteps), &section); err != nil {
		return nil, err
	}
	references := make(map[string]struct{})
	var inspect func(any)
	inspect = func(value any) {
		switch v := value.(type) {
		case map[string]any:
			for _, child := range v {
				inspect(child)
			}
		case []any:
			for _, child := range v {
				inspect(child)
			}
		case string:
			for _, path := range interpolationReferences(v) {
				if len(path) >= 2 {
					root := [2]string(path)
					if strings.EqualFold(root[0], "needs") {
						references[strings.ToLower(root[1])] = struct{}{}
					}
				}
			}
		}
	}
	inspect(prereqs.Runtimes)
	inspect(version)
	for _, step := range section.Steps {
		if condition, ok := step["if"].(string); ok && !isExpression(condition) {
			step["if"] = "${{ " + condition + " }}"
		}
		inspect(step)
	}
	var result []string
	for _, ref := range sliceutil.SortedKeys(references) {
		if slices.Contains(needs, ref) {
			continue
		}
		if isBuiltinJobName(ref) {
			return nil, fmt.Errorf("built-in job %q is not available to detection setup", ref)
		}
		name := ""
		for job := range jobs {
			if strings.EqualFold(job, ref) {
				name = job
				break
			}
		}
		if name == "" {
			return nil, fmt.Errorf("unknown job %q in detection setup needs expression", ref)
		}
		result = append(result, name)
	}
	return result, nil
}
