package workflow

import (
	"fmt"
	"strings"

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
func (in jobInputs) buildMainJob(c *compilation, order *StepOrderTracker, data *WorkflowData, activation activationResult) (*Job, *agentResult, error) {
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
	var setup setupResult
	var steps []string

	setupActionRef := c.resolveActionReference("./actions/setup", data)
	if setupActionRef != "" || c.settings.GetActionMode().IsScript() {
		compilerMainJobLog.Printf("Adding actions-folder checkout and setup steps (ref=%q, scriptMode=%v)", setupActionRef, c.settings.GetActionMode().IsScript())
		checkout := c.generateCheckoutActionsFolder(data)
		agentTraceID := fmt.Sprintf("${{ needs.%s.outputs.setup-trace-id }}", constants.ActivationJobName)
		agentParentSpanID := setupParentSpanNeedsExpr(constants.ActivationJobName)
		setup = c.generateBoundSetupStep(in.engineBinding, checkout, "agent", data, setupActionRef, SetupActionDestination, false, agentTraceID, agentParentSpanID, "")
		steps = append(steps, setup.steps...)
	}
	// Set runtime paths that depend on RUNNER_TEMP via $GITHUB_ENV.
	// These cannot be set in job-level env: because the runner context is not
	// available there (only in step-level env: and run: blocks).
	if data.SafeOutputs != nil {
		compilerMainJobLog.Print("Adding runtime-paths step for safe-outputs")
		steps = append(steps, c.generateSetRuntimePathsStep()...)
	}
	jobCondition := c.buildMainJobCondition(data, activation.hasActivation)
	depends, engineEnvContent := c.buildMainJobDependencies(data, activation.hasActivation)
	c.warnBuiltinJobEnvReferences(depends, engineEnvContent)

	// Build agent step content (checkout app tokens minted here to avoid masked-value drops).
	var stepBuilder strings.Builder
	var checkoutStarts []jobsteps.CheckoutStart
	c.compileState.agentTokenFields = nil
	result, err := c.generateMainJobSteps(&appTokens, in, order, &stepBuilder, data, depends, activation.bindings, &checkoutStarts)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to generate main job steps: %w", err)
	}
	data = result.data
	var slots []jobsteps.Slot
	fields := c.compileState.agentTokenFields
	for i := range fields {
		fields[i].Fragment = len(steps)
		if result.routingEnvStart > 0 && fields[i].Offset >= result.routingEnd {
			fields[i].Fragment += 2
			fields[i].Offset -= result.routingEnd
		}
	}
	if stepsContent := stepBuilder.String(); stepsContent != "" {
		for i := range checkoutStarts {
			checkoutStarts[i].Fragment = len(steps)
		}
		// Checkouts precede routing. Isolate the prepare step so earlier token
		// wiring cannot shift its late environment entry.
		if result.routingEnvStart > 0 {
			steps = append(steps, stepsContent[:result.routingStart])
			slots = append(slots, jobsteps.Slot{Name: prepareRoutingHistoryStepID, Before: len(steps), EnvStart: result.routingEnvStart})
			steps = append(steps, stepsContent[result.routingStart:result.routingEnd])
			stepsContent = stepsContent[result.routingEnd:]
		}
		steps = append(steps, stepsContent)
	}

	outputs := c.buildMainJobOutputs(in.engineBinding, data)
	env := c.buildMainJobEnv(data)
	agentConcurrency := GenerateJobConcurrencyConfig(data)
	permissions, err := c.buildMainJobPermissions(data, setup.requirements.actionsCheckout)
	if err != nil {
		return nil, nil, err
	}
	layout := standardPermissions
	if usesTokenBrokerGitHubTool(data) {
		permissions.Set(PermissionIdToken, PermissionWrite)
		layout = wideAgentPermissions
		steps = append(steps, c.buildBrokerInvalidationStep(data)...)
	}

	if c.settings.GetActionMode().IsScript() {
		compilerMainJobLog.Print("Adding script-mode cleanup step")
		steps = append(steps, c.generateScriptModeCleanupStep(data))
	}

	cacheMode := ""
	if !c.settings.ghesArtifactCompat && (c.settings.dryRunEffects().ReadOnlyCacheMode || (IsDetectionJobEnabled(data.SafeOutputs) && !hasDependencyCaches)) {
		// Restore-only actions alone do not restrict the job's scoped cache token.
		// Dependency caches use the runner's trigger-scoped default instead:
		// trusted events can save, while low-trust events retain read-only access.
		cacheMode = "read"
	}

	compilerMainJobLog.Printf("Built main job: steps=%d, needs=%v, outputs=%d", len(steps), depends, len(outputs))
	list := jobsteps.NewWithTokens(steps, fields, append(setup.preStepSlots(), slots...)...)
	list.MarkCheckouts(checkoutStarts)
	return &Job{
		appTokens:             appTokens,
		Name:                  string(constants.AgentJobName),
		If:                    jobCondition,
		RunsOn:                c.indentYAMLLines(data.RunsOn, "    "),
		Environment:           c.indentYAMLLines(data.Environment, "    "),
		Container:             c.indentYAMLLines(data.Container, "    "),
		Services:              c.indentYAMLLines(data.Services, "    "),
		Permissions:           permissions,
		permissionLayout:      layout,
		CacheMode:             cacheMode,
		Concurrency:           c.indentYAMLLines(agentConcurrency, "    "),
		Env:                   env,
		steps:                 list,
		setup:                 setup.requirements,
		storage:               result.storage,
		hasSecretMaskingSteps: hasSecretMaskingSteps(data),

		Needs:                    depends,
		Outputs:                  outputs,
		TimeoutMinutesExpression: resolveAgentJobTimeoutValue(data, c.settings.effectiveUseSamples(data)),
	}, result, nil
}
