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
	access := workQueueAdapterAccess(c.formatFrameworkJobRunsOn(data), c.workflowEnvForJobs(data).names)
	prepared := c.buildWorkQueuePreparedAdapterSetup(in.engines, data, name, configuration)
	steps := prepared.steps
	customSteps := workQueuePreparedCustomJobSteps(data, name, &access)
	if actionSteps := workQueuePreparedCustomActionSteps(data, name); actionSteps != nil {
		customSteps = actionSteps
	}
	if name == "raw_steps" {
		customSteps = data.SafeOutputs.Steps
	}
	scriptSteps, scriptSetup, err := c.buildWorkQueuePreparedCustomScriptSteps(data, name)
	if err != nil {
		return nil, err
	}
	steps = append(steps, scriptSetup...)
	if scriptSteps != nil {
		customSteps = scriptSteps
	}
	if len(customSteps) == 0 {
		return nil, fmt.Errorf("work-queue: prepared adapter %q has no matching custom job/action/raw-step executable", name)
	}
	rendered, err := c.renderWorkQueuePreparedCustomSteps(data, name, customSteps)
	if err != nil {
		return nil, err
	}
	implementation := map[string]any{"adapter": string(configuration), "setup": scriptSetup, "steps": rendered}
	gate, err := c.buildWorkQueuePreparedAuthorization(data, name, &access, implementation)
	if err != nil {
		return nil, err
	}
	if gate != nil {
		prepared.stepSlots = append(prepared.stepSlots, generatedAt(len(steps), gate))
	}
	steps = append(steps, rendered...)
	prepared.steps = c.finishWorkQueuePreparedAdapterSteps(in.order, data, name, steps, &prepared.stepSlots)
	if data.SafeOutputs.AuthorizationRequirements[name] != nil {
		prepared.stepSlots = append(prepared.stepSlots, generatedAt(len(prepared.steps), c.buildAuthorizationEvidenceUploadStep(data, workQueuePreparedJobName(name))))
	}
	return newWorkQueuePreparedAdapterJob(name, threatDetectionEnabled, access, prepared, hasSecretMaskingSteps(data)), nil
}

func workQueuePreparedAuthorizationConfig(data *WorkflowData, name string) (any, *TemplatableBool, error) {
	for rawName, config := range data.SafeOutputs.Scripts {
		if stringutil.NormalizeSafeOutputIdentifier(rawName) == name {
			return config, safeoutputs.SafeScriptAuthorizationStaged(config), nil
		}
	}
	for rawName, config := range data.SafeOutputs.Actions {
		if stringutil.NormalizeSafeOutputIdentifier(rawName) == name {
			return config, config.Staged, nil
		}
	}
	for rawName, config := range data.SafeOutputs.Jobs {
		if stringutil.NormalizeSafeOutputIdentifier(rawName) == name {
			if data.SafeOutputs.AuthorizationRequirements[name] != nil && (config.Permissions["id-token"] == "none" || config.RawPermissions == "read-all") && !safeoutputs.IsHandlerStaged(safeoutputs.TemplatableBoolIsTrue(data.SafeOutputs.Staged), config.Staged) {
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
	configuration, staged, err := workQueuePreparedAuthorizationConfig(data, name)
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
	runsOn      string
	env         map[string]string
	permissions *Permissions
}

func workQueueAdapterAccess(runsOn string, names []string) adapterAccess {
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

func newWorkQueuePreparedAdapterJob(name string, threatDetectionEnabled bool, access adapterAccess, prepared preparedJobSteps, masking bool) *Job {
	job := &Job{
		Name: workQueuePreparedJobName(name), RunsOn: access.runsOn,
		Needs:       []string{string(constants.AgentJobName), string(constants.ActivationJobName)},
		If:          "always() && needs.agent.result == 'success' && needs.activation.result == 'success'",
		Permissions: access.permissions, permissionLayout: contentsFirstPermissions,
		TimeoutMinutes: 10, Env: access.env,
		setup: prepared.setup, steps: jobsteps.LegacyText(prepared.steps, &jobsteps.Legacy{Slots: prepared.stepSlots}),
		hasSecretMaskingSteps: masking,
	}
	if threatDetectionEnabled {
		job.Needs = append(job.Needs, string(constants.DetectionJobName))
		job.If += " && (needs.detection.result == 'success' || needs.detection.result == 'skipped')"
	}
	job.Outputs = map[string]string{"artifact_id": "${{ steps.claim_adapter_artifact.outputs.artifact-id }}"}
	return job
}

func (c *compilation) buildWorkQueuePreparedAdapterSetup(engines engineBinding, data *WorkflowData, name string, configuration []byte) preparedJobSteps {
	setup := c.workflowSetup(engines, data, jobSetup{jobName: "safe_outputs", traceFrom: constants.ActivationJobName,
		enableArtifactClient: data.SafeOutputs != nil && data.SafeOutputs.UploadArtifact != nil, suppressTelemetry: true})
	steps, slots := setup.steps, setup.preStepSlots()
	downloads := buildAgentOutputDownloadSteps(artifactPrefixExprForAgentDownstreamJob(data), c.getActionPin)
	downloads = append(downloads, buildArtifactDownloadSteps(ArtifactDownloadConfig{
		ArtifactName: artifactPrefixExprForActivationJob(data) + constants.ActivationArtifactName.String(),
		DownloadPath: constants.TmpGhAwDirSlash, StepName: "Download immutable Claim adapter snapshot",
	}, c.getActionPin)...)
	slots = append(slots, generatedAt(len(steps), downloads...))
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
	return preparedJobSteps{steps: steps, setup: setup.requirements, stepSlots: append(slots, generatedAt(len(steps), step))}
}

func workQueuePreparedCustomJobSteps(data *WorkflowData, name string, access *adapterAccess) []any {
	var customSteps []any
	for rawName, config := range data.SafeOutputs.Jobs {
		if stringutil.NormalizeSafeOutputIdentifier(rawName) == name {
			customSteps = config.Steps
			for key, value := range config.Env {
				access.env[key] = fmt.Sprintf("%q", value)
			}
			if config.RunsOn != "" {
				access.runsOn = config.RunsOn
			}
			break
		}
	}
	return customSteps
}

func workQueuePreparedCustomActionSteps(data *WorkflowData, name string) []any {
	var customSteps []any
	for rawName, config := range data.SafeOutputs.Actions {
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

func (c *compilation) buildWorkQueuePreparedCustomScriptSteps(data *WorkflowData, name string) ([]any, []string, error) {
	var customSteps []any
	var steps []string
	for rawName, config := range data.SafeOutputs.Scripts {
		if stringutil.NormalizeSafeOutputIdentifier(rawName) != name {
			continue
		}
		scriptSteps, err := buildCustomScriptFilesStep(map[string]*SafeScriptConfig{rawName: config})
		if err != nil {
			return nil, nil, err
		}
		steps = append(steps, scriptSteps...)
		customSteps = []any{map[string]any{
			"name": "Prepare Claim script payload without write credentials",
			"uses": c.getActionPin("actions/github-script"),
			"env":  map[string]any{"GH_AW_CLAIM_SCRIPT_FILENAME": safeOutputScriptFilename(name)},
			"with": map[string]any{"script": "const { main } = require(`${process.env.RUNNER_TEMP}/gh-aw/actions/claim_script_runner.cjs`);\nawait main();"},
		}}
	}
	return customSteps, steps, nil
}

func (c *compilation) renderWorkQueuePreparedCustomSteps(data *WorkflowData, name string, customSteps []any) ([]string, error) {
	var steps []string
	for _, value := range customSteps {
		step, ok := value.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("work-queue: prepared adapter %q contains a non-object step", name)
		}
		if err := validateSequentialStep(step); err != nil {
			return nil, fmt.Errorf("work-queue: prepared adapter %q: %w", name, err)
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
			return nil, err
		}
		pinned, err := c.applyActionPinToTypedStep(typed, data)
		if err != nil {
			return nil, err
		}
		rendered, err := ConvertStepToYAML(pinned.ToMap())
		if err != nil {
			return nil, err
		}
		steps = append(steps, rendered)
	}
	return steps, nil
}

func (c *compilation) finishWorkQueuePreparedAdapterSteps(order *StepOrderTracker, data *WorkflowData, name string, steps []string, slots *[]jobsteps.Slot) []string {
	var sources jobsteps.List
	for _, slot := range *slots {
		for _, step := range slot.Steps {
			sources.Append(jobsteps.Generated(step, nil))
		}
	}
	var redaction strings.Builder
	c.writeTrackedSecretRedactionStep(order, &redaction, sources.Secrets(strings.Join(steps, "")), data, nil)
	steps = append(steps, redaction.String())
	steps = append(steps,
		"      - name: Upload isolated Claim adapter preparation\n",
		"        id: claim_adapter_artifact\n",
		"        if: always() && steps.claim_adapter_context.outputs.active == 'true' && "+secretRedactionSuccessCondition(data)+"\n",
		fmt.Sprintf("        uses: %s\n", c.getActionPin("actions/upload-artifact")),
		"        with:\n",
		fmt.Sprintf("          name: work-queue-claim-adapter-%s-0\n", name),
		fmt.Sprintf("          path: %s/claims/\n", constants.TmpGhAwDir),
		"          if-no-files-found: error\n",
	)
	return steps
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
