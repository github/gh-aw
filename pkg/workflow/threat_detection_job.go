// Package workflow - top-level detection job assembler.
package workflow

import (
	"fmt"
	"slices"
	"strings"

	yamlparser "github.com/goccy/go-yaml"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
	"github.com/github/gh-aw/pkg/workflow/permissions"
)

// assembleDetectionJob creates a separate detection job that runs after the agent job.
// The job downloads the agent artifact to access output files, then runs all threat detection
// steps. It outputs detection_success and detection_conclusion for downstream jobs.
// Returns nil if threat detection is not configured.
func (c *compilation) assembleDetectionJob(engines engineBinding, data *WorkflowData, prompt activationResult, selected []detectionCheckout) (*Job, error) { //nolint:largefunc // Keep detection job assembly and its ordered setup steps together.
	threatLog.Print("Building separate detection job")
	if data.SafeOutputs == nil || data.SafeOutputs.ThreatDetection == nil {
		threatLog.Print("Threat detection not configured, skipping detection job")
		return nil, nil
	}

	// When the engine is explicitly disabled and there are no custom steps,
	// there is nothing to run in the detection job — skip it entirely.
	// No scanner could produce a verdict in this configuration.
	if !IsDetectionJobEnabled(data.SafeOutputs) {
		threatLog.Print("Threat detection engine disabled with no custom steps, skipping detection job")
		return nil, nil
	}
	if err := engines.validateBundledDetectionEngine(data); err != nil {
		return nil, err
	}
	checkouts, err := replayCheckouts(selected, c.workflowEnvForJobs(data.Env))
	if err != nil {
		return nil, err
	}
	detectionEngineID := engines.getThreatDetectionEngineID(data)
	engineEnabled := !data.SafeOutputs.ThreatDetection.EngineDisabled
	var detector preparedDetector
	if engineEnabled {
		engine, err := engines.getAgenticEngine(detectionEngineID)
		if err != nil {
			return nil, fmt.Errorf("resolving detection engine %q: %w", detectionEngineID, err)
		}
		detector = engines.newDetectionEngineRun(data, engine, c.pinServicesFor(engines))
	}
	needs := []string{string(constants.AgentJobName)}
	if prompt.hasActivation {
		needs = append(needs, string(constants.ActivationJobName))
	}
	needs = appendDeferredPromptProducers(needs, prompt.bindings)
	if !data.SafeOutputs.ThreatDetection.EngineDisabled && !isThreatDetectionCapableEngineID(detectionEngineID) {
		engine, err := engines.getAgenticEngine(detectionEngineID)
		if err != nil {
			return nil, fmt.Errorf("resolving imported detection engine %q: %w", detectionEngineID, err)
		}
		imported, ok := engine.(*BehaviorDefinedEngine)
		if !ok || imported.GetID() != detectionEngineID {
			return nil, fmt.Errorf("detection engine %q does not have a behavior-defined execution", detectionEngineID)
		}
		if _, exists := data.EnginePrerequisites[detectionEngineID]; !exists {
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
		if model == "" || (!conditions.IsExpression(model) && ((qualified && (provider == "" || name == "")) || (!qualified && providerPrefix == ""))) {
			return nil, fmt.Errorf("imported detection engine %q requires a provider-qualified model in safe-outputs.threat-detection.model or engine.models.default", detectionEngineID)
		}
		detectionData := detector.setup
		if imported.behavior() == nil || imported.behavior().Execution == nil || imported.behavior().Execution.CommandName == "" {
			return nil, fmt.Errorf("imported detection engine %q requires behaviors.execution.command-name", detectionEngineID)
		}
		prerequisiteJobs, err := detectorPrerequisiteJobs(data.EnginePrerequisites[detectionEngineID], detectionData.EngineConfig().Version, data.Jobs, needs)
		if err != nil {
			return nil, fmt.Errorf("imported detection engine %q prerequisites: %w", detectionEngineID, err)
		}
		needs = append(needs, prerequisiteJobs...)
	}

	traceSourceJob := constants.ActivationJobName
	if !prompt.hasActivation {
		traceSourceJob = constants.AgentJobName
	}
	setup := c.workflowSetup(engines, data, jobSetup{jobName: "detection", traceFrom: traceSourceJob})
	var steps []string
	hasSetup := len(setup.stepSlots) > 0
	slots := setup.preStepSlots()

	// Keep activation's prompt separate from the agent's diagnostic copy.
	// Without an activation job there is no trusted prompt; the agent copy is never a substitute.
	if prompt.hasActivation {
		slots = append(slots, generatedAt(len(steps), buildDetectionActivationArtifactDownloadSteps(artifactPrefixExprForDownstreamJob(data.Triggers.YAML), c.getActionPin)...))
	}

	// Download agent output artifact to access output files (agent_output.json, patches).
	// Use agent-downstream prefix since this job depends on the agent job.
	agentArtifactPrefix := artifactPrefixExprForAgentDownstreamJob(data.Triggers.YAML)
	slots = append(slots, generatedAt(len(steps), buildAgentOutputDownloadSteps(agentArtifactPrefix, c.getActionPin)...))
	if step := pullRequestArtifactImageStagingDownloadStep(data.SafeOutputs, agentArtifactPrefix, c.getActionPin); step != nil {
		slots = append(slots, generatedAt(len(steps), step))
	}
	// Do not attribute the agent's usage to detection, even when its scan is skipped.
	clear := actions.RunStep{Run: "rm -f /tmp/gh-aw/agent_usage.json"}
	clear.Name = "Clear agent token usage"
	clear.If = actions.Context("always()")
	slots = append(slots, generatedAt(len(steps), clear))
	if prompt.hasActivation {
		slots = append(slots, generatedAt(len(steps), buildDetectionActivationMetadataRestoreStep(hasSetup)))
		// Download experiment artifact so the detection agent can read the current variant assignments.
		// The experiment artifact is uploaded by the activation job.
		slots = append(slots, generatedAt(len(steps), buildExperimentArtifactDownloadSteps(data, c.getActionPin)...))
	}

	// Restore the agent's prepared repositories for offline bundle inspection.
	var appTokens appTokenOrigins
	checkoutSteps, checkoutNeeds := renderDetectionCheckouts(c.jobRefs(), c.getActionPin, &appTokens, data.Permissions, checkouts)
	slots = append(slots, generatedAt(len(steps), checkoutSteps...))

	// Add all threat detection steps
	detectionStepsContent, custom := c.assembleDetectionSteps(&slots, engines, data, detector, prompt, hasSetup, steps...)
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
	for _, envValue := range effectiveDetectionEnv {
		engineConfigBuilder.WriteByte('\n')
		engineConfigBuilder.WriteString(envValue)
	}
	if engineConfigID(data.Engine) == detectionEngineID {
		if agentConfig := data.Sandbox.Agent; agentConfig != nil {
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
	// Use the same parsed reference discovery as prompt dependencies so dotted
	// and bracket access are equivalent, and quoted data is not a dependency.
	references := append(checkoutNeeds, extractNeedsJobReferencesFromPrompt(engineConfigContent)...)
	slices.Sort(references)
	for _, jobName := range slices.Compact(references) {
		if slices.Contains(needs, jobName) {
			continue
		}
		if isBuiltinJobName(jobName) {
			warningMsg := fmt.Sprintf(
				"Detection engine configuration references built-in job '%s' in a detection-job needs expression. "+
					"Built-in jobs are managed by the compiler and cannot be added as direct detection dependencies; "+
					"this expression will silently evaluate to an empty string at runtime.", jobName)
			c.settings.report.Warning(console.FormatWarningMessage(warningMsg))
		} else if _, exists := data.Jobs[jobName]; exists {
			needs = append(needs, jobName)
			threatLog.Printf("Added custom job '%s' to detection needs because it's referenced in engine configuration", jobName)
		}
	}

	// Determine runs-on: use threat detection override if set, otherwise ubuntu-latest.
	// The detection job runs on a fresh runner separate from the agent job, so it does
	// not need the same custom runner as safe-outputs.
	runsOn := data.SafeOutputs.ThreatDetection.RunsOn
	if isEmptyRunsOnValue(runsOn) {
		runsOn = "ubuntu-latest"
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
		jobConditionNode = BuildAnd(jobConditionNode, &conditions.ExpressionNode{Expression: rawExpr})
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
	detectionAuthData := detector.setup
	if engineEnabled && data.SafeOutputs.ThreatDetection.Model == "" && isModelRoutingDynamic(workflowEngineSettings(data)) {
		detectionAuthData = detectionAuthData.WithModel(inheritedDetectionModel(data, detectionEngineID))
	}

	brokeredInference := engineEnabled && usesTokenBrokerInference(detectionAuthData)
	if engineEnabled {
		slots = append(slots, jobsteps.Slot{Before: len(steps), Steps: c.jobRefs().buildTokenBrokerInvalidationStep(detectionAuthData)})
	}
	copilotRequestsEnabled := engineEnabled && data.Permissions.HasCopilotRequestsWrite() && !brokeredInference
	perms := permissions.NewContentsRead()
	if copilotRequestsEnabled {
		perms.Set(PermissionCopilotRequests, PermissionWrite)
	}
	if brokeredInference {
		perms.Set(PermissionIdToken, PermissionWrite)
	}
	// Custom steps do not need engine-derived token-minting permission.
	if engineEnabled && detectionAuthData.EngineConfig() != nil &&
		detectionAuthData.EngineConfig().Auth != nil &&
		detectionAuthData.EngineConfig().Auth.Type == "github-oidc" {
		if !awfSupportsExcludeEnv(getFirewallConfig(detectionAuthData)) {
			return nil, fmt.Errorf(
				"safe-outputs.threat-detection.engine.auth.type: github-oidc requires AWF %s or newer to keep Actions OIDC credentials out of the agent container. Set sandbox.agent.version to %s or newer",
				constants.AWFExcludeEnvMinVersion,
				constants.AWFExcludeEnvMinVersion,
			)
		}
		perms.Set(PermissionIdToken, PermissionWrite)
	}

	// Determine environment: use threat detection override if set, otherwise inherit from
	// the top-level environment (matching the same unconditional fallback used by agent
	// and safe-output jobs so that environment-scoped secrets are accessible).
	environment := data.Environment
	if data.SafeOutputs.ThreatDetection.Environment != "" {
		environment = data.SafeOutputs.ThreatDetection.Environment
	}

	job := &Job{
		appTokens:   appTokens,
		Name:        string(constants.DetectionJobName),
		Needs:       needs,
		If:          jobCondition,
		RunsOn:      runsOn,
		Environment: environment,
		Permissions: perms,
		steps:       jobsteps.LegacyText(steps, &jobsteps.Legacy{Slots: slots}),
		setup:       setup.requirements,

		Outputs:                  outputs,
		TimeoutMinutesExpression: resolveDetectionJobTimeoutValue(data.Jobs),
	}

	if err := custom.fill(&job.steps); err != nil {
		return nil, err
	}
	threatLog.Printf("Built detection job with %d steps, depends on: %v", job.steps.Len(), needs)
	return job, nil
}

const detectionActivationArtifactDir = "/gh-aw-detection-activation"
const detectionActivationDownloadID = "download-detection-activation"

func buildDetectionActivationArtifactDownloadSteps(prefix string, pinAction func(string) string) []actions.Step {
	return buildArtifactDownloadSteps(ArtifactDownloadConfig{
		ArtifactName: prefix + constants.ActivationArtifactName.String(),
		DownloadPath: "${{ runner.temp }}" + detectionActivationArtifactDir,
		StepName:     "Download activation artifact",
		StepID:       detectionActivationDownloadID,
	}, pinAction)
}

// Restore activation metadata after the agent download so agent-artifact copies never win.
// Runs even when detection is skipped because later steps read these paths.
func buildDetectionActivationMetadataRestoreStep(hasSetup bool) actions.RunStep {
	step := actions.RunStep{Run: `bash "${RUNNER_TEMP}/gh-aw/actions/restore_detection_activation_metadata.sh" "${RUNNER_TEMP}` + detectionActivationArtifactDir + `" "/tmp/gh-aw"` + "\n"}
	step.Name = "Restore activation metadata"
	step.If = actions.Context(detectionSetupCondition(hasSetup))
	return step
}

// Inspect Actions expressions, not YAML source text: ordinary script text is
// not a dependency, and a bare step condition is already an expression.
func detectorPrerequisiteJobs(prereqs enginePrerequisites, version string, jobs map[string]any, needs []string) ([]string, error) {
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
			for _, path := range conditions.InterpolationReferences(v) {
				if len(path) >= 2 {
					root := [2]string(path)
					if strings.EqualFold(root[0], "needs") {
						references[strings.ToLower(root[1])] = struct{}{}
					}
				}
			}
		}
	}
	for _, entry := range prereqs.Runtimes {
		inspect(entry.Version)
		inspect(entry.If)
		inspect(entry.ActionRepo)
		inspect(entry.ActionVersion)
	}
	inspect(version)
	for _, step := range section.Steps {
		if condition, ok := step["if"].(string); ok && !conditions.IsExpression(condition) {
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
