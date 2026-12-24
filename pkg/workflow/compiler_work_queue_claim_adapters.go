package workflow

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/actions"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
	"github.com/github/gh-aw/pkg/workflow/permissions"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
)

// workQueuePreparedJobName names an adapter's sole preparer. The `_0` suffix is the
// published slot-zero identifier of the singleton Claim assignment.
func workQueuePreparedJobName(name string) string {
	return "work_queue_prepare_" + name + "_0"
}

func (c *compilation) buildWorkQueuePreparedAdapterJobs(in outputJobInputs, data *WorkflowData, threatDetectionEnabled bool) ([]string, error) {
	var names []string
	for _, name := range workQueuePreparedAdapterNames(data) {
		adapter := data.SafeOutputs.ClaimAdapters[name]
		configuration, err := json.Marshal(adapter)
		if err != nil {
			return nil, err
		}
		job, err := c.assembleWorkQueuePreparedAdapterJob(in, data, name, configuration, threatDetectionEnabled)
		if err != nil {
			return nil, err
		}
		if err := in.jobs.AddJob(job); err != nil {
			return nil, err
		}
		names = append(names, job.Name)
	}
	return names, nil
}

func (c *compilation) assembleWorkQueuePreparedAdapterJob(in outputJobInputs, data *WorkflowData, name string, configuration []byte, threatDetectionEnabled bool) (*Job, error) {
	access := workQueueAdapterAccess(c.formatFrameworkJobRunsOn(data), c.workflowEnvForJobs(data.Env).names)
	setup := c.buildWorkQueuePreparedAdapterSetup(in.engines, data, name, configuration)
	customSteps := workQueuePreparedCustomJobSteps(data.SafeOutputs, name, &access)
	if actionSteps := workQueuePreparedCustomActionSteps(data.SafeOutputs, name); actionSteps != nil {
		customSteps = actionSteps
	}
	if name == "raw_steps" {
		customSteps = data.SafeOutputs.Steps
	}
	scriptSteps, scriptSetup, err := c.buildWorkQueuePreparedCustomScriptSteps(data.SafeOutputs, name)
	if err != nil {
		return nil, err
	}
	if scriptSteps != nil {
		customSteps = scriptSteps
	}
	if len(customSteps) == 0 {
		return nil, fmt.Errorf("work-queue: prepared adapter %q has no matching custom job/action/raw-step executable", name)
	}
	authored, rendered, err := c.renderWorkQueuePreparedCustomSteps(data, name, customSteps)
	if err != nil {
		return nil, err
	}
	// Authorization covers the historical newline-terminated fragments, including
	// the indentation on empty script lines.
	var setupLines []string
	if scriptSetup != nil {
		for line := range strings.Lines(workflowyaml.SharedSteps(scriptSetup)) {
			if line == "\n" {
				line = "          \n"
			}
			setupLines = append(setupLines, line)
		}
	}
	implementation := map[string]any{"adapter": string(configuration), "setup": setupLines, "steps": rendered}
	gate, err := c.buildWorkQueuePreparedAuthorization(data, name, &access, implementation)
	if err != nil {
		return nil, err
	}
	job := c.newWorkQueuePreparedAdapterJob(in.order, data, name, threatDetectionEnabled, access, adapterSteps{setup: setup, scripts: scriptSetup, gate: gate, authored: authored})
	return job, nil
}

func workQueuePreparedAuthorizationConfig(so *SafeOutputsConfig, name string) (any, *TemplatableBool, error) {
	for rawName, config := range so.Scripts {
		if stringutil.NormalizeSafeOutputIdentifier(rawName) == name {
			return config, safeoutputs.SafeScriptAuthorizationStaged(config), nil
		}
	}
	for rawName, config := range so.Actions {
		if stringutil.NormalizeSafeOutputIdentifier(rawName) == name {
			return config, config.Staged, nil
		}
	}
	for rawName, config := range so.Jobs {
		if stringutil.NormalizeSafeOutputIdentifier(rawName) == name {
			if so.AuthorizationRequirements[name] != nil && (config.Permissions["id-token"] == "none" || config.RawPermissions == "read-all") && !safeoutputs.IsHandlerStaged(safeoutputs.TemplatableBoolIsTrue(so.Staged), config.Staged) {
				return nil, nil, fmt.Errorf("safe-output job %q authorization requires id-token: write", name)
			}
			return config, config.Staged, nil
		}
	}
	return nil, nil, fmt.Errorf("safe-output %q has no configured Claim adapter executor", name)
}

func (c *compilation) buildWorkQueuePreparedAuthorization(data *WorkflowData, name string, access *adapterAccess, implementation map[string]any) (actions.Step, error) {
	if value := resolveSafeOutputsStagedValue(c.settings.trialMode, data.SafeOutputs.Staged); value != nil {
		access.env["GH_AW_SAFE_OUTPUTS_STAGED"] = fmt.Sprintf("%q", *value)
	}
	configuration, staged, err := workQueuePreparedAuthorizationConfig(data.SafeOutputs, name)
	if err != nil {
		if name == "raw_steps" && len(data.SafeOutputs.Steps) > 0 && data.SafeOutputs.AuthorizationRequirements[name] == nil {
			return nil, nil
		}
		return nil, err
	}
	if staged != nil || data.SafeOutputs.AuthorizationRequirements[name] != nil {
		access.env["GH_AW_CLAIM_ADAPTER_STAGED"] = fmt.Sprintf("%q", fmt.Sprint(safeoutputs.AuthorizationStagedValue(staged)))
	}
	if data.SafeOutputs.AuthorizationRequirements[name] == nil {
		return nil, nil
	}
	implementation["configuration"] = configuration
	if !safeoutputs.IsHandlerStaged(safeoutputs.TemplatableBoolIsTrue(data.SafeOutputs.Staged), staged) {
		access.permissions.Set(PermissionIdToken, PermissionWrite)
	}
	return c.buildAuthorizationGateStep(data, name, "job", implementation, staged, authorizationGateOptions{
		OutputPath: "${{ steps.setup-agent-output-env.outputs.GH_AW_AGENT_OUTPUT }}",
		Condition:  "steps.claim_adapter_context.outputs.active == 'true'",
		Phase:      "prepare_claim_adapter",
	})
}

type adapterAccess struct {
	runsOn      any
	env         map[string]string
	permissions *Permissions
}

func workQueueAdapterAccess(runsOn any, names []string) adapterAccess {
	access := adapterAccess{runsOn: runsOn,
		permissions: permissions.NewFromMap(map[PermissionScope]PermissionLevel{PermissionContents: PermissionRead, PermissionActions: PermissionRead}),
		env: map[string]string{
			"GH_AW_WORK_QUEUE_ENABLED":  `"true"`,
			"GH_AW_WORK_QUEUE_SNAPSHOT": fmt.Sprintf("%q", constants.WorkQueueSnapshotPath),
		},
	}
	for _, key := range names {
		if (!strings.HasPrefix(key, "GITHUB_") || key == "GITHUB_TOKEN") && key != "GH_AW_WORK_QUEUE_ENABLED" && key != "GH_AW_WORK_QUEUE_SNAPSHOT" {
			access.env[key] = `""`
		}
	}

	return access
}

type adapterSteps struct {
	setup    setupResult
	scripts  actions.Step
	gate     actions.Step
	authored jobsteps.List
}

func workQueueAdapterJob(name string, access adapterAccess, threatDetectionEnabled, secretMasking bool) *Job {
	job := &Job{
		Name: workQueuePreparedJobName(name), RunsOn: access.runsOn,
		Needs:       []string{string(constants.AgentJobName), string(constants.ActivationJobName)},
		If:          "always() && needs.agent.result == 'success' && needs.activation.result == 'success'",
		Permissions: access.permissions, permissionLayout: contentsFirstPermissions,
		TimeoutMinutes: 10, Env: access.env,
		hasSecretMaskingSteps: secretMasking,
	}
	if threatDetectionEnabled {
		job.Needs = append(job.Needs, string(constants.DetectionJobName))
		job.If += " && (needs.detection.result == 'success' || needs.detection.result == 'skipped')"
	}
	job.Outputs = map[string]string{"artifact_id": "${{ steps.claim_adapter_artifact.outputs.artifact-id }}"}
	return job
}

func (c *compilation) newWorkQueuePreparedAdapterJob(order *StepOrderTracker, data *WorkflowData, name string, threatDetectionEnabled bool, access adapterAccess, parts adapterSteps) *Job {
	job := workQueueAdapterJob(name, access, threatDetectionEnabled, len(data.SecretMasking.Steps) > 0)
	job.setup = parts.setup.requirements
	job.steps.Reserve(parts.setup.stepSlots...)
	legacy := func(lines []string) jobsteps.List { return jobsteps.LegacyText(lines, nil) }
	if parts.scripts != nil {
		job.steps.Append(jobsteps.Generated(parts.scripts, nil))
	}
	if parts.gate != nil {
		job.steps.Append(jobsteps.Generated(parts.gate, nil))
	}
	job.steps.Append(parts.authored)
	var redaction strings.Builder
	sources := job.stepsForInspection()
	c.writeTrackedSecretRedactionStep(order, &redaction, sources.Secrets(), data, nil)
	job.steps.Append(legacy([]string{redaction.String()}))
	job.steps.Append(jobsteps.Generated(c.workQueueAdapterUploadStep(name, secretRedactionSuccessCondition(data)), nil))
	if parts.gate != nil {
		job.steps.Append(jobsteps.Generated(c.buildAuthorizationEvidenceUploadStep(data, job.Name), nil))
	}
	return job
}

func (c *compilation) buildWorkQueuePreparedAdapterSetup(engines engineBinding, data *WorkflowData, name string, configuration []byte) setupResult {
	setup := c.workflowSetup(engines, data, jobSetup{jobName: "safe_outputs", traceFrom: constants.ActivationJobName,
		enableArtifactClient: data.SafeOutputs != nil && data.SafeOutputs.UploadArtifact != nil, suppressTelemetry: true})
	setup.stepSlots = setup.preStepSlots()
	downloads := buildAgentOutputDownloadSteps(artifactPrefixExprForAgentDownstreamJob(data.Triggers.YAML), c.getActionPin)
	downloads = append(downloads, buildArtifactDownloadSteps(ArtifactDownloadConfig{
		ArtifactName: artifactPrefixExprForActivationJob(data.Triggers.YAML) + constants.ActivationArtifactName.String(),
		DownloadPath: constants.TmpGhAwDirSlash, StepName: "Download immutable Claim adapter snapshot",
	}, c.getActionPin)...)
	setup.stepSlots = append(setup.stepSlots, generatedAt(0, downloads...))
	env := []workQueueEnv{
		{Key: "GH_AW_AGENT_OUTPUT", Value: "${{ steps.setup-agent-output-env.outputs.GH_AW_AGENT_OUTPUT }}"},
		{Key: "GH_AW_CLAIM_ADAPTER_TYPE", Value: name},
		{Key: "GH_AW_CLAIM_ADAPTER_CONFIG", Value: string(configuration)},
		{Key: "GH_AW_CLAIM_ADAPTER_INDEX", Value: "0"},
	}
	if data.EffectiveTools().WorkQueue.HasPolicy() && c.compileState.features.queue.PolicyJSON != "" {
		env = append(env, workflowyaml.WorkQueuePolicyJSONEnvironment(c.compileState.features.queue.PolicyJSON)...)
	}
	step := workQueueStep{
		Name:  "Prepare isolated Claim adapter context",
		ID:    "claim_adapter_context",
		Uses:  c.getCachedActionPin("actions/github-script"),
		Token: workQueueDefaultToken,
		Env:   env,
		Step:  "prepare-claim-adapter",
	}.Action()
	setup.stepSlots = append(setup.stepSlots, generatedAt(0, step))
	return setup
}

func workQueuePreparedCustomJobSteps(so *SafeOutputsConfig, name string, access *adapterAccess) []any {
	var customSteps []any
	for rawName, config := range so.Jobs {
		if stringutil.NormalizeSafeOutputIdentifier(rawName) == name {
			customSteps = config.Steps
			for key, value := range config.Env {
				access.env[key] = fmt.Sprintf("%q", value)
			}
			if !isEmptyRunsOnValue(config.RunsOn) {
				access.runsOn = config.RunsOn
			}
			break
		}
	}
	return customSteps
}

func workQueuePreparedCustomActionSteps(so *SafeOutputsConfig, name string) []any {
	var customSteps []any
	for rawName, config := range so.Actions {
		if stringutil.NormalizeSafeOutputIdentifier(rawName) != name {
			continue
		}
		uses := config.ResolvedRef
		if uses == "" {
			uses = config.Uses
		}
		custom := map[string]any{"uses": uses, "env": config.Env}
		inputs := make(map[string]any)
		for input, definition := range config.Inputs {
			if !isGitHubExpressionDefault(definition) {
				inputs[input] = fmt.Sprintf("${{ fromJSON(steps.claim_adapter_context.outputs.payload).%s }}", input)
			} else {
				inputs[input] = definition.Default
			}
		}
		if len(inputs) == 0 {
			inputs["payload"] = "${{ steps.claim_adapter_context.outputs.payload }}"
		}
		custom["with"] = inputs
		customSteps = []any{custom}
	}
	return customSteps
}

func (c *compilation) buildWorkQueuePreparedCustomScriptSteps(so *SafeOutputsConfig, name string) ([]any, actions.Step, error) {
	var customSteps []any
	var steps actions.Step
	for rawName, config := range so.Scripts {
		if stringutil.NormalizeSafeOutputIdentifier(rawName) != name {
			continue
		}
		scriptSteps, err := buildCustomScriptFilesStep(map[string]*SafeScriptConfig{rawName: config})
		if err != nil {
			return nil, nil, err
		}
		steps = scriptSteps
		customSteps = []any{map[string]any{
			"name": "Prepare Claim script payload without write credentials",
			"uses": c.getActionPin("actions/github-script"),
			"env":  map[string]any{"GH_AW_CLAIM_SCRIPT_FILENAME": safeOutputScriptFilename(name)},
			"with": map[string]any{"script": "const { main } = require(`${process.env.RUNNER_TEMP}/gh-aw/actions/claim_script_runner.cjs`);\nawait main();"},
		}}
	}
	return customSteps, steps, nil
}

func (c *compilation) renderWorkQueuePreparedCustomSteps(data *WorkflowData, name string, customSteps []any) (jobsteps.List, []string, error) {
	var steps jobsteps.List
	var fragments []string
	for _, value := range customSteps {
		step, ok := value.(map[string]any)
		if !ok {
			return jobsteps.List{}, nil, fmt.Errorf("work-queue: prepared adapter %q contains a non-object step", name)
		}
		if err := validateSequentialStep(step); err != nil {
			return jobsteps.List{}, nil, fmt.Errorf("work-queue: prepared adapter %q: %w", name, err)
		}
		step = shallowCopyMap(step)
		condition := "steps.claim_adapter_context.outputs.active == 'true'"
		if data.SafeOutputs.AuthorizationRequirements[name] != nil {
			condition += fmt.Sprintf(" && steps.authorize_%s.outputs.authorized == 'true'", name)
		}
		if existing, ok := step["if"].(string); ok && existing != "" {
			condition = fmt.Sprintf("%s && (%s)", condition, extractExpressionFromIfString(existing))
		}
		step["if"] = condition
		typed, err := MapToStep(step)
		if err != nil {
			return jobsteps.List{}, nil, err
		}
		pinned, err := c.applyActionPinToTypedStep(typed, data)
		if err != nil {
			return jobsteps.List{}, nil, err
		}
		fields := pinned.ToMap()
		steps.Append(authoredStep(fields))
		if data.SafeOutputs.AuthorizationRequirements[name] == nil {
			continue
		}
		rendered, err := authorizationStepFragment(fields)
		if err != nil {
			return jobsteps.List{}, nil, err
		}
		fragments = append(fragments, rendered)
	}
	return steps, fragments, nil
}

func (c *compilation) workQueueAdapterUploadStep(name, redacted string) actions.Step {
	step := actions.ActionStep{Uses: c.getActionPin("actions/upload-artifact")}
	step.Name, step.ID = "Upload isolated Claim adapter preparation", "claim_adapter_artifact"
	step.If = actions.Context("always() && steps.claim_adapter_context.outputs.active == 'true' && " + redacted)
	step.SetWith("name", actions.Literal("work-queue-claim-adapter-"+name+"-0"))
	step.SetWith("path", actions.Literal(string(constants.TmpGhAwDir)+"/claims/"))
	step.SetWith("if-no-files-found", actions.Literal("error"))
	return step
}

func shallowCopyMap(value map[string]any) map[string]any {
	result := make(map[string]any, len(value))
	maps.Copy(result, value)
	return result
}

func addWorkQueuePreparedAdapterNeeds(job *Job, names []string) {
	if len(names) == 0 {
		return
	}
	job.Needs = slices.Concat(job.Needs, names)
	condition := conditions.StripExpressionWrapper(job.If)
	job.If = "always() && (" + strings.TrimSpace(condition) + ")"
}
