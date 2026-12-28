package workflow

import (
	"fmt"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"

	"github.com/github/gh-aw/pkg/workflow/jobsteps"
)

var compilerMainJobLog = logger.New("workflow:compiler_main_job")

func isBuiltinJobName(jobName string) bool {
	_, isBuiltIn := constants.KnownBuiltInJobNames[jobName]
	return isBuiltIn
}

// buildMainJob creates the main agent job that runs the AI agent with the configured engine and tools.
// This job depends on the activation job if it exists, and handles the main workflow logic.
// Later jobs, final checks and lock metadata use the returned post-installation
// settings. Activation and the caller's resolved workflow retain the declaration.
func (in jobInputs) buildMainJob(c *compilation, data *WorkflowData, activation activationResult) (*Job, *agentResult, error) {
	run := workflowEngineSettings(data)
	var appTokens appTokenOrigins
	workflowLog.Printf("Building main job for workflow: %s", data.DisplayName)
	hasDependencyCaches := false
	if data.Cache != "" {
		caches, err := parseCacheStepConfigs(data.Cache)
		if err != nil {
			return nil, nil, fmt.Errorf("failed to parse cache configuration: %w", err)
		}
		hasDependencyCaches = len(caches) > 0
	}
	setup := c.workflowSetup(in.engineBinding, data, jobSetup{jobName: "agent", traceFrom: constants.ActivationJobName})
	jobCondition := buildMainJobCondition(data, activation.hasActivation)
	depends, engineEnvContent := buildMainJobDependencies(data, activation.hasActivation)
	warnBuiltinJobEnvReferences(c.settings.report.Warning, depends, engineEnvContent)

	// Build agent step content (checkout app tokens minted here to avoid masked-value drops).
	result, err := c.generateMainJobSteps(&appTokens, in, data, depends, activation.bindings)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to generate main job steps: %w", err)
	}
	var list jobsteps.List
	list.Reserve(setup.preStepSlots()...)
	if data.SafeOutputs != nil {
		list.Append(jobsteps.Generated(runtimePathsStep(), nil))
	}
	list.Append(result.steps.AsFragment())

	outputs := c.buildMainJobOutputs(in.engineBinding, data)
	env := buildMainJobEnv(c.engines, getCompiledProjectUTCOffset(c.settings.loadRepoConfig(c.settings.gitRoot, &c.settings.report)), data)
	agentConcurrency := GenerateJobConcurrencyConfig(data)
	permissions, err := c.buildMainJobPermissions(data, setup.requirements.actionsCheckout)
	if err != nil {
		return nil, nil, err
	}
	layout := standardPermissions
	if usesTokenBrokerGitHubTool(run) {
		permissions.Set(PermissionIdToken, PermissionWrite)
		layout = wideAgentPermissions
		list.Append(generatedSteps(c.jobRefs().buildBrokerInvalidationStep(run)))
	}

	if c.settings.GetActionMode().IsScript() {
		compilerMainJobLog.Print("Adding script-mode cleanup step")
		list.Append(jobsteps.Generated(generateScriptModeCleanupStep(data), nil))
	}

	if err := validateAgentUploads(list); err != nil {
		return nil, nil, fmt.Errorf("failed to generate main job steps: step ordering validation failed: %w", err)
	}

	cacheMode := ""
	if !c.settings.ghesArtifactCompat && (c.settings.dryRunEffects().ReadOnlyCacheMode || (IsDetectionJobEnabled(data.SafeOutputs) && !hasDependencyCaches)) {
		// Restore-only actions alone do not restrict the job's scoped cache token.
		// Dependency caches use the runner's trigger-scoped default instead:
		// trusted events can save, while low-trust events retain read-only access.
		cacheMode = "read"
	}

	compilerMainJobLog.Printf("Built main job: steps=%d, needs=%v, outputs=%d", list.Len(), depends, len(outputs))
	runsOn := data.RunsOn
	if isEmptyRunsOnValue(runsOn) {
		runsOn = "ubuntu-latest"
	}
	return &Job{
		appTokens:             appTokens,
		Name:                  string(constants.AgentJobName),
		If:                    jobCondition,
		RunsOn:                runsOn,
		workflowRunner:        true,
		Environment:           data.Environment,
		Container:             data.Container,
		Services:              data.Services,
		Permissions:           permissions,
		permissionLayout:      layout,
		CacheMode:             cacheMode,
		Concurrency:           agentConcurrency,
		Env:                   env,
		steps:                 list,
		setup:                 setup.requirements,
		storage:               result.storage,
		hasSecretMaskingSteps: len(data.SecretMasking.Steps) > 0,

		Needs:                    depends,
		Outputs:                  outputs,
		TimeoutMinutesExpression: resolveAgentJobTimeoutValue(data, c.settings.effectiveUseSamples(data)),
	}, result, nil
}
