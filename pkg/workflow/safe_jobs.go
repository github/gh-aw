package workflow

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/workflow/actions"
	cond "github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/github/gh-aw/pkg/workflow/permissions"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
)

var safeJobsLog = logger.New("workflow:safe_jobs")

type SafeJobConfig = model.SafeJobConfig

// parseSafeJobsConfig parses safe-jobs configuration from a jobs map.
// This function expects a map of job configurations directly (from safe-outputs.jobs).
// The top-level "safe-jobs" key is NOT supported - only "safe-outputs.jobs" is valid.
func parseSafeJobsConfig(jobsMap map[string]any) map[string]*SafeJobConfig { //nolint:largefunc // Sequential field-by-field parsing of the safe-job config map; splitting would obscure the direct mapping to frontmatter keys.
	if jobsMap == nil {
		return nil
	}

	safeJobsLog.Printf("Parsing %d safe-jobs from jobs map", len(jobsMap))
	result := make(map[string]*SafeJobConfig)

	for jobName, jobValue := range jobsMap {
		jobConfig, ok := jobValue.(map[string]any)
		if !ok {
			continue
		}

		safeJob := &SafeJobConfig{}
		safeJob.Authorization = safeoutputs.ParseLocalAuthorization(jobConfig["authorization"])
		safeJob.Staged = parseAuthorizationStaged(jobConfig["staged"])

		// Parse name
		if name, exists := jobConfig["name"]; exists {
			if nameStr, ok := name.(string); ok {
				safeJob.Name = nameStr
			}
		}

		// Parse description
		if description, exists := jobConfig["description"]; exists {
			if descStr, ok := description.(string); ok {
				safeJob.Description = descStr
			}
		}

		// Parse runs-on using the shared custom-job parser.
		runsOnJob := &Job{}
		if err := extractCustomJobRunsOn(runsOnJob, jobName, jobConfig); err != nil {
			safeJob.RunsOnError = err
		} else if isEmptySafeJobRunsOn(jobConfig["runs-on"]) {
			safeJob.RunsOn = nil
		} else {
			safeJob.RunsOn = runsOnJob.RunsOn
		}

		// Parse if condition
		if ifCond, exists := jobConfig["if"]; exists {
			if ifStr, ok := ifCond.(string); ok {
				safeJob.If = extractExpressionFromIfString(ifStr)
			}
		}

		// Parse needs
		if needs, exists := jobConfig["needs"]; exists {
			if needsList, ok := needs.([]any); ok {
				for _, need := range needsList {
					if needStr, ok := need.(string); ok {
						safeJob.Needs = append(safeJob.Needs, needStr)
					}
				}
			} else if needStr, ok := needs.(string); ok {
				safeJob.Needs = append(safeJob.Needs, needStr)
			}
		}

		// Parse steps
		if steps, exists := jobConfig["steps"]; exists {
			if stepsList, ok := steps.([]any); ok {
				safeJob.Steps = stepsList
			}
		}

		// Parse env
		if env, exists := jobConfig["env"]; exists {
			if envMap, ok := env.(map[string]any); ok {
				safeJob.Env = make(map[string]string)
				for key, value := range envMap {
					if valueStr, ok := value.(string); ok {
						safeJob.Env[key] = valueStr
					}
				}
			}
		}

		outputsJob := &Job{}
		extractCustomJobOutputs(outputsJob, jobName, jobConfig)
		safeJob.Outputs = outputsJob.Outputs

		// Parse permissions
		if permissions, exists := jobConfig["permissions"]; exists {
			safeJob.RawPermissions = permissions
			if permMap, ok := permissions.(map[string]any); ok {
				safeJob.Permissions = make(map[string]string)
				for key, value := range permMap {
					if valueStr, ok := value.(string); ok {
						safeJob.Permissions[key] = valueStr
					}
				}
			}
		}

		if app, ok := jobConfig["github-app"].(map[string]any); ok {
			safeJob.GitHubApp = safeoutputs.ParseAppConfig(app)
		}

		// Parse github-token
		if token, exists := jobConfig["github-token"]; exists {
			if tokenStr, ok := token.(string); ok {
				safeJob.GitHubToken = tokenStr
			}
		}

		// Parse output (also accept "agent-output" as alias)
		if output, exists := jobConfig["output"]; exists {
			if outputStr, ok := output.(string); ok {
				safeJob.Output = outputStr
			}
		} else if agentOutput, exists := jobConfig["agent-output"]; exists {
			if agentOutputStr, ok := agentOutput.(string); ok {
				safeJob.Output = agentOutputStr
			}
		}

		// Parse inputs using the unified parsing function
		if inputs, exists := jobConfig["inputs"]; exists {
			if inputsMap, ok := inputs.(map[string]any); ok {
				safeJob.Inputs = ParseInputDefinitions(inputsMap)
			}
		}

		// Parse max (optional; controls how many times this output type may be emitted per run)
		if maxVal, exists := jobConfig["max"]; exists {
			maxInt := 0
			switch v := maxVal.(type) {
			case int:
				maxInt = v
			case int64:
				maxInt = int(v)
			case uint64:
				maxInt = int(v)
			case float64:
				if v != float64(int(v)) {
					safeJobsLog.Printf("Warning: ignoring non-integer max for safe-job %q: %v", jobName, v)
				} else {
					maxInt = int(v)
				}
			default:
				safeJobsLog.Printf("Warning: ignoring non-numeric max for safe-job %q: %T", jobName, maxVal)
			}
			if maxInt > 0 {
				safeJob.Max = maxInt
			}
		}

		// Parse artifacts: additional agent-job filesystem paths this job depends on.
		// Each entry must be rooted under /tmp/gh-aw/ so the compiler's secret redaction
		// step (which only scans that subtree) covers it before upload.
		if artifacts, exists := jobConfig["artifacts"]; exists {
			if artifactsList, ok := artifacts.([]any); ok {
				for _, artifact := range artifactsList {
					artifactStr, ok := artifact.(string)
					if !ok {
						safeJob.ArtifactsError = fmt.Errorf("safe-job %q: artifacts entries must be strings", jobName)
						break
					}
					if err := validateSafeJobArtifactPath(artifactStr); err != nil {
						safeJob.ArtifactsError = fmt.Errorf("safe-job %q: %w", jobName, err)
						break
					}
					safeJob.Artifacts = append(safeJob.Artifacts, artifactStr)
				}
			} else {
				safeJob.ArtifactsError = fmt.Errorf("safe-job %q: artifacts must be an array of strings", jobName)
			}
		}

		safeJobsLog.Printf("Parsed safe-job configuration: name=%s, has_steps=%v, has_inputs=%v, max=%d", jobName, len(safeJob.Steps) > 0, len(safeJob.Inputs) > 0, safeJob.Max)
		result[jobName] = safeJob
	}

	return result
}

// validateSafeJobArtifactPath validates a single safe-job "artifacts" entry.
//
// Two properties must hold before the path is trusted for inclusion in the unified
// agent artifact upload:
//  1. It must be rooted under /tmp/gh-aw/ so the compiler's secret-redaction step,
//     which only scans that subtree, covers it before upload. Path traversal segments
//     ("..") are rejected outright since they could otherwise be used to smuggle a
//     path that resolves outside /tmp/gh-aw/ past this prefix check.
//  2. It must not reference hidden files or directories (any path segment starting
//     with "."), because the unified "actions/upload-artifact" step does not set
//     include-hidden-files, whose default is false. A declared hidden path would
//     therefore pass validation but still be silently dropped from the artifact.
func validateSafeJobArtifactPath(path string) error {
	if strings.Contains(path, "${{") {
		return fmt.Errorf("artifact path %q must be literal and must not contain GitHub Actions expressions", path)
	}
	if strings.IndexFunc(path, unicode.IsControl) >= 0 {
		return fmt.Errorf("artifact path %q must not contain control characters", path)
	}
	if !strings.HasPrefix(path, constants.TmpGhAwDirSlash) {
		return fmt.Errorf("artifact path %q must be rooted under %q so it is covered by secret redaction", path, constants.TmpGhAwDirSlash)
	}
	for segment := range strings.SplitSeq(path, "/") {
		if segment == ".." {
			return fmt.Errorf("artifact path %q must not contain \"..\" path traversal segments", path)
		}
		if strings.HasPrefix(segment, ".") && segment != "" {
			return fmt.Errorf("artifact path %q must not reference hidden files or directories (segment %q starts with \".\"), which are silently dropped by the unified artifact upload", path, segment)
		}
	}
	if !isPathScannedBySecretRedaction(path) {
		return fmt.Errorf("artifact path %q must end with \"/\" for a directory or use a file extension covered by secret redaction", path)
	}
	return nil
}

// collectSafeJobArtifactPaths gathers all declared artifact paths from custom safe-outputs
// jobs, sorted by normalized job name for deterministic compiled output. Directory
// declarations are restricted to recursive globs for extensions covered by secret redaction.
func collectSafeJobArtifactPaths(jobs map[string]*SafeJobConfig) []string {
	if len(jobs) == 0 {
		return nil
	}

	names := make([]string, 0, len(jobs))
	for name := range jobs {
		names = append(names, name)
	}
	slices.Sort(names)

	var paths []string
	for _, name := range names {
		if job := jobs[name]; job != nil {
			for _, artifactPath := range job.Artifacts {
				if strings.HasSuffix(artifactPath, "/") {
					for _, ext := range secretRedactionScannedExtensions {
						paths = append(paths, artifactPath+"**/*"+ext)
					}
					continue
				}
				paths = append(paths, artifactPath)
			}
		}
	}
	return paths
}

func isEmptySafeJobRunsOn(value any) bool {
	if _, isObject := value.(map[string]any); isObject {
		return false
	}
	return isEmptyRunsOnValue(value)
}

type safeJobEntry struct {
	normalizedName string
	config         *SafeJobConfig
}

// buildSafeJobs creates custom safe-output jobs defined in SafeOutputs.Jobs
func (c *compilation) buildSafeJobs(in outputJobInputs, data *WorkflowData, threatDetectionEnabled bool) ([]string, error) {
	if data.SafeOutputs == nil || len(data.SafeOutputs.Jobs) == 0 {
		return nil, nil
	}

	safeJobsLog.Printf("Building %d safe-jobs, threatDetectionEnabled=%v", len(data.SafeOutputs.Jobs), threatDetectionEnabled)
	var safeJobNames []string

	// Collect normalized names and a config lookup map, then sort by normalized name.
	// Sorting on the normalized form (rather than the raw key) guarantees that the
	// returned safeJobNames slice and the conclusion job's needs: list are ordered
	// consistently with the names that appear in the compiled YAML, even when raw
	// names contain characters (e.g. '.', '-') that normalize differently from '_'.
	entries := make([]safeJobEntry, 0, len(data.SafeOutputs.Jobs))
	for rawName, cfg := range data.SafeOutputs.Jobs {
		entries = append(entries, safeJobEntry{stringutil.NormalizeSafeOutputIdentifier(rawName), cfg})
	}
	slices.SortFunc(entries, func(a, b safeJobEntry) int { return strings.Compare(a.normalizedName, b.normalizedName) })

	for _, entry := range entries {
		normalizedJobName := entry.normalizedName

		environment := resolveSafeOutputsEnvironment(data)
		env := c.settings.buildJobLevelSafeOutputEnvVars(c.settings.gitRoot, &c.settings.report, c.settings.effectiveTrial(), c.engines.installedVersion, data, in.markdownPath)
		prepared, err := c.prepareSafeJobSteps(in.engines, data, entry, threatDetectionEnabled)
		if err != nil {
			return nil, err
		}
		job, err := buildSafeJob(entry, data.SafeOutputs, threatDetectionEnabled, prepared)
		if err != nil {
			return nil, err
		}
		job.Environment, job.Env = environment, env
		// Add the job to the job manager
		if err := in.jobs.AddJob(job); err != nil {
			safeJobsLog.Printf("Failed to add safe-job %s: %v", normalizedJobName, err)
			return nil, fmt.Errorf("failed to add safe job %s: %w", normalizedJobName, err)
		}
		safeJobsLog.Printf("Created safe-job: %s with %d dependencies and %d steps", normalizedJobName, len(job.Needs), job.steps.Len())
		safeJobNames = append(safeJobNames, normalizedJobName)
	}

	safeJobsLog.Printf("Successfully built %d safe-jobs", len(safeJobNames))
	return safeJobNames, nil
}

func buildSafeJob(entry safeJobEntry, outputs *SafeOutputsConfig, threatDetectionEnabled bool, prepared safeJobSteps) (*Job, error) {
	normalizedJobName, jobConfig := entry.normalizedName, entry.config
	job := &Job{
		Name:                normalizedJobName,
		Outputs:             maps.Clone(jobConfig.Outputs),
		Permissions:         prepared.permissions,
		AuthoredPermissions: prepared.authored,
		setup:               prepared.setup,
		appTokens:           prepared.origins,
		steps:               prepared.steps,
	}

	// Set custom job name if specified
	if jobConfig.Name != "" {
		job.DisplayName = jobConfig.Name
	}

	// Safe-jobs depend on agent job
	job.Needs = append(job.Needs, string(constants.AgentJobName))

	// When threat detection is enabled, safe-jobs also depend on the detection job
	// so that the condition can gate on needs.detection.result == 'success'
	if threatDetectionEnabled {
		job.Needs = append(job.Needs, string(constants.DetectionJobName))
	}

	// Add any additional dependencies from the config
	for _, need := range jobConfig.Needs {
		job.Needs = append(job.Needs, stringutil.NormalizeSafeOutputIdentifier(need))
	}

	const defaultRunsOn = "ubuntu-latest"

	runsOn := jobConfig.RunsOn
	if isEmptyRunsOnValue(runsOn) {
		runsOn = defaultRunsOn
	}
	job.RunsOn = runsOn
	// Set if condition - combine safe output type check with user-provided condition
	// Custom safe jobs should only run if the agent output contains the job name (tool call)
	// Use normalized job name to match the underscore format in output_types
	safeOutputCondition := BuildSafeOutputType(normalizedJobName) // min=0 means check for the tool in output_types
	safeOutputCondition = requireSafeOutputsAgentSuccess(safeOutputCondition, outputs)

	// When detection is expression-controlled the detection job may be skipped at runtime.
	// Wrap the condition with always() + detection-passed so the safe-job still runs when
	// the caller disabled threat detection for this invocation via the expression.
	baseCondition := safeOutputCondition
	if IsConditionalDetection(outputs) {
		baseCondition = BuildAnd(
			BuildAnd(BuildFunctionCall("always"), safeOutputCondition),
			buildDetectionPassedCondition(),
		)
	} else if threatDetectionEnabled {
		baseCondition = BuildAnd(safeOutputCondition, buildDetectionSuccessCondition())
	}

	if jobConfig.If != "" {
		// If user provided a custom condition, combine it with the base condition
		userConditionStr := extractExpressionFromIfString(jobConfig.If)
		userCondition := &cond.ExpressionNode{Expression: userConditionStr}
		job.If = RenderCondition(BuildAnd(baseCondition, userCondition))
	} else {
		job.If = RenderCondition(baseCondition)
	}

	if outputs.AuthorizationRequirements[normalizedJobName] != nil && !safeoutputs.IsHandlerStaged(safeoutputs.TemplatableBoolIsTrue(outputs.Staged), jobConfig.Staged) {
		if jobConfig.Permissions["id-token"] == "none" || jobConfig.RawPermissions == "read-all" {
			return nil, fmt.Errorf("safe-output job %q authorization requires id-token: write; remove the conflicting permission restriction", normalizedJobName)
		}
		job.ensurePermissions().Set(PermissionIdToken, PermissionWrite)
	}

	return job, nil
}

type safeJobSteps struct {
	steps                 jobsteps.List
	setup                 setupRequirements
	permissions, authored *Permissions
	origins               appTokenOrigins
}

func (c *compilation) prepareSafeJobSteps(engines engineBinding, data *WorkflowData, entry safeJobEntry, threatDetectionEnabled bool) (safeJobSteps, error) {
	normalizedJobName, jobConfig := entry.normalizedName, entry.config
	var prepared safeJobSteps
	if jobConfig.RunsOnError != nil {
		return safeJobSteps{}, fmt.Errorf("invalid runs-on for safe-job '%s': %w", normalizedJobName, jobConfig.RunsOnError)
	}

	// Reject invalid artifacts declarations up front with a clear, actionable error
	// rather than letting them surface later as an opaque step-ordering compiler bug.
	if jobConfig.ArtifactsError != nil {
		return safeJobSteps{}, fmt.Errorf("invalid artifacts for safe-job '%s': %w", normalizedJobName, jobConfig.ArtifactsError)
	}

	if jobConfig.RawPermissions != nil {
		prepared.permissions = permissions.NewParserFromValue(jobConfig.RawPermissions).ToPermissions()
	} else if len(jobConfig.Permissions) > 0 {
		prepared.permissions = permissions.New()
		for perm, level := range jobConfig.Permissions {
			prepared.permissions.Set(PermissionScope(perm), PermissionLevel(level))
		}
	}
	if prepared.permissions != nil {
		prepared.authored = prepared.permissions.Clone()
	}

	// Add step to download agent output artifact using shared helper.
	// In workflow_call context, use the per-invocation prefix to avoid artifact name clashes.
	// Safe-jobs depend on the agent job, so the prefix comes from needs.agent.outputs.
	agentArtifactPrefix := artifactPrefixExprForAgentDownstreamJob(data.Triggers.YAML)
	downloadSteps := buildArtifactDownloadSteps(ArtifactDownloadConfig{
		ArtifactName:     agentArtifactPrefix + constants.AgentArtifactName.String(),
		FallbackArtifact: agentArtifactPrefix + constants.AgentOutputFallbackArtifactName.String(),
		DownloadPath:     SafeJobsDownloadDirExpr,
		SetupEnvStep:     false, // We'll handle env vars separately to add job-specific ones
		StepName:         "Download agent output artifact",
	}, c.getActionPin)
	prepared.steps = generatedSteps(downloadSteps)
	var authored jobsteps.List
	var implementationSteps []string
	authorizationRequired := data.SafeOutputs.AuthorizationRequirements[normalizedJobName] != nil
	if authorizationRequired {
		setup := c.buildSafeOutputsSetupSteps(engines, data)
		var initial jobsteps.List
		initial.Reserve(setup.preStepSlots()...)
		prepared.steps.Append(initial)
		prepared.steps.Append(generatedSteps(safeOutputsMasks(data)))
		prepared.setup = setup.requirements
	}
	preStepPosition := -1
	condition := safeJobUnstagedCondition(data.SafeOutputs.Staged, jobConfig.Staged)
	mintApp := jobConfig.GitHubApp != nil && condition != "false" && len(jobConfig.Steps) > 0
	if authorizationRequired {
		gate := fmt.Sprintf("steps.authorize_%s.outputs.authorized == 'true'", normalizedJobName)
		if condition != "" {
			gate = condition + " && (" + gate + ")"
		}
		condition = gate
	}
	var mint []actions.Step
	if mintApp {
		if !authorizationRequired {
			preStepPosition = 0
		}
		if jobConfig.GitHubToken != "" {
			return safeJobSteps{}, fmt.Errorf("safe-outputs.jobs.%s: configure only one of github-app or github-token", normalizedJobName)
		}
		if prepared.permissions == nil && jobConfig.RawPermissions == nil && data.Permissions != nil {
			prepared.permissions = data.Permissions.Clone()
		}
		mint = c.jobRefs().mint(&prepared.origins, normalizedJobName, jobConfig.GitHubApp, prepared.permissions, appTokenMintOptions{
			name: "Generate GitHub App token for safe job", id: "safe-job-app-token", conditions: []string{condition},
		})
	}

	// the download artifacts always creates a folder, then unpacks in that folder

	// Add custom steps from the job configuration, injecting env vars directly so
	// user steps can access GH_AW_AGENT_OUTPUT and all job-specific env vars.
	if len(jobConfig.Steps) > 0 {
		// GH_AW_AGENT_OUTPUT uses the runner.temp Actions expression so the path is
		// resolved by the runner without requiring a $GITHUB_OUTPUT write.
		setupEnvVars := map[string]string{
			"GH_AW_AGENT_OUTPUT": SafeJobsDownloadDirExpr + constants.AgentOutputFilename.String(),
		}
		if mintApp {
			token := safeoutputs.ResolveHandlerGitHubTokenWithStepID(jobConfig.GitHubApp, "safe-job-app-token", "")
			if jobConfig.GitHubApp.ShouldIgnoreMissingKey() {
				token = combineTokenExpressions(token, resolveSafeOutputGitHubToken(jobConfig.GitHubToken))
			}
			setupEnvVars["GH_TOKEN"] = token
		}
		if threatDetectionEnabled {
			setupEnvVars["GH_AW_DETECTION_CONCLUSION"] = fmt.Sprintf("${{ needs.%s.outputs.detection_conclusion }}", constants.DetectionJobName)
		}
		// All job-specific env vars (literal or expression-based) are injected with
		// their original values. Nothing goes through $GITHUB_OUTPUT.
		maps.Copy(setupEnvVars, jobConfig.Env)
		for i, step := range jobConfig.Steps {
			if stepMap, ok := step.(map[string]any); ok {
				if err := validateSequentialStep(stepMap); err != nil {
					return safeJobSteps{}, fmt.Errorf("safe-outputs.jobs.%s.steps[%d]: %w", normalizedJobName, i, err)
				}
				// Convert to typed step for action pinning
				typedStep, err := normalizeSourceStep(stepMap, false)
				if err != nil {
					return safeJobSteps{}, fmt.Errorf("failed to convert step to typed step for safe job %s: %w", normalizedJobName, err)
				}
				if _, expression := typedStep["env"].(string); expression {
					return safeJobSteps{}, fmt.Errorf("safe-outputs.jobs.%s.steps[%d].env must be a mapping to receive compiler-managed bindings", normalizedJobName, i)
				}

				// Inject setup env vars so user steps can access GH_AW_AGENT_OUTPUT
				// and job-specific env vars (previously available via GITHUB_ENV).
				env, _ := typedStep["env"].(map[string]string)
				if env == nil {
					env = make(map[string]string)
					typedStep["env"] = env
				}
				for k, v := range setupEnvVars {
					if _, exists := env[k]; !exists {
						env[k] = v
					}
				}
				env["GH_AW_JOB_CHECK_RUN_ID"] = "${{ job.check_run_id }}"
				if condition != "" {
					stepCondition := condition
					if stepCondition == "false" {
						// Keep staged steps and their IDs present, but never execute them.
						stepCondition = "always() && false"
					}
					if existing, _ := typedStep["if"].(string); existing != "" {
						stepCondition += " && (" + cond.StripExpressionWrapper(extractExpressionFromIfString(existing)) + ")"
					}
					typedStep["if"] = stepCondition
				}

				// Apply action pinning using type-safe version
				pinnedStep, err := c.applyActionPinToTypedStep(typedStep, data)
				if err != nil {
					return safeJobSteps{}, fmt.Errorf("failed to pin action for step in safe job %s: %w", normalizedJobName, err)
				}

				uses, _ := pinnedStep["uses"].(string)
				if !authorizationRequired && preStepPosition < 0 && (isCheckoutAction(uses) || strings.HasPrefix(strings.ToLower(uses), "actions/create-github-app-token@")) {
					preStepPosition = authored.Len()
				}
				fields := pinnedStep
				authored.Append(authoredStep(fields))
				if authorizationRequired {
					text, err := authorizationStepFragment(fields)
					if err != nil {
						return safeJobSteps{}, fmt.Errorf("failed to render authorization for safe job %s: %w", normalizedJobName, err)
					}
					implementationSteps = append(implementationSteps, text)
				}
			}
		}
	}

	if authorizationRequired {
		// The authorization digest includes the effective mint permissions as newline-terminated fragments.
		var mintLines []string
		for line := range strings.SplitAfterSeq(workflowyaml.SharedSteps(mint...), "\n") {
			if line != "" {
				mintLines = append(mintLines, line)
			}
		}
		implementation := map[string]any{"configuration": jobConfig, "steps": append(mintLines, implementationSteps...)}
		gate, err := c.buildAuthorizationGateStep(data, normalizedJobName, "job", implementation, jobConfig.Staged,
			authorizationGateOptions{OutputPath: SafeJobsDownloadDirExpr + constants.AgentOutputFilename.String()})
		if err != nil {
			return safeJobSteps{}, err
		}
		prepared.steps.Append(jobsteps.Generated(gate, nil))
	} else {
		if preStepPosition < 0 {
			preStepPosition = authored.Len()
		}
		prepared.steps.Reserve(preStepsAt(prepared.steps.Len() + preStepPosition)...)
	}
	prepared.steps.Append(generatedSteps(mint))
	prepared.steps.Append(authored)
	if authorizationRequired {
		prepared.steps.Append(jobsteps.Generated(c.buildAuthorizationEvidenceUploadStep(data, normalizedJobName), nil))
	}
	return prepared, nil
}

func safeJobUnstagedCondition(global, local *TemplatableBool) string {
	var conditions []string
	for _, staged := range []*TemplatableBool{global, local} {
		if safeoutputs.TemplatableBoolIsTrue(staged) {
			return "false"
		}
		if isTemplatableStagedExpression(staged) {
			conditions = append(conditions, "format('{0}', "+cond.StripExpressionWrapper(string(*staged))+") != 'true'")
		}
	}
	return strings.Join(conditions, " && ")
}

// mergeSafeJobs merges safe-jobs from multiple sources and detects name conflicts
func mergeSafeJobs(base map[string]*SafeJobConfig, additional map[string]*SafeJobConfig) (map[string]*SafeJobConfig, error) {
	if additional == nil {
		return base, nil
	}

	if base == nil {
		base = make(map[string]*SafeJobConfig)
	}

	result := make(map[string]*SafeJobConfig)

	// Copy base safe-jobs
	maps.Copy(result, base)

	// Add additional safe-jobs, checking for conflicts
	for name, config := range additional {
		if _, exists := result[name]; exists {
			return nil, fmt.Errorf("safe-job name conflict: '%s' is defined in both main workflow and included files", name)
		}
		result[name] = config
	}

	return result, nil
}
