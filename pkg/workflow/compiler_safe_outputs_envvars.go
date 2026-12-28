package workflow

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/diagnostics"
	"github.com/github/gh-aw/pkg/workflow/feature/commands"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

var consolidatedSafeOutputsEnvvarsLog = logger.New("workflow:compiler_safe_outputs_envvars")

// buildJobLevelSafeOutputEnvVars builds environment variables that should be set at the job level
// for the consolidated safe_outputs job. These are variables that are common to all safe output steps.
func (services *compilerServices) buildJobLevelSafeOutputEnvVars(root string, report *diagnostics.Reporter, trial trialPolicy, installed string, data *WorkflowData, markdownPath string) map[string]string {
	config, configErr := services.loadRepoConfig(root, report)
	envVars := addIssueLabelEnv(make(map[string]string), config, configErr)
	addObjectPackLimitEnv(envVars)
	addJobLevelWorkQueueEnvVars(envVars, data)
	addJobLevelWorkflowMetadata(getCompiledProjectUTCOffset(config, configErr), envVars, data, markdownPath)
	addJobLevelEngineMetadata(envVars, data, installed)
	addJobLevelCommandMetadata(envVars, data.Triggers.Commands)
	addJobLevelSafeOutputConfig(trial, envVars, data)
	for _, entry := range data.Checkout.Entries {
		if entry != nil && entry.PullRequestFloatingHead {
			envVars["GH_AW_PULL_REQUEST_FLOATING_HEAD"] = `"true"`
			break
		}
	}
	if data.SafeOutputs != nil && data.SafeOutputs.RequiresFreshReviewSnapshot() {
		envVars["GH_AW_REVIEW_AGENT_RESULT"] = fmt.Sprintf("${{ needs.%s.result }}", constants.AgentJobName)
	}
	if data.SafeOutputs != nil && safeoutputs.SafeOutputAuthorizationEnabled(data.SafeOutputs) {
		maps.Copy(envVars, safeOutputAuthorizationDefaultEnv(data.SafeOutputs))
		envVars["GH_AW_AUTHORIZATION_WORKFLOW_HASH"] = fmt.Sprintf("%q", data.Document.FrontmatterHash+":"+data.Document.BodyHash)
		config := make(map[string]any)
		for name := range safeoutputs.RuntimeSettings(data.SafeOutputs) {
			config[name] = make(map[string]any)
		}
		if data.SafeOutputs.DispatchRepository != nil {
			tools := make(map[string]any)
			for name := range data.SafeOutputs.DispatchRepository.Tools {
				tools[name] = make(map[string]any)
			}
			config["dispatch_repository"] = map[string]any{"tools": tools}
		}
		safeoutputs.AddSafeOutputAuthorizationRuntimeConfig(config, data.SafeOutputs)
		if encoded, err := json.Marshal(config); err == nil {
			envVars["GH_AW_SAFE_OUTPUTS_AUTHORIZATION_CONFIG"] = fmt.Sprintf("%q", string(encoded))
		}
		if encoded, err := json.Marshal(data.SafeOutputs.AuthorizationCoverage); err == nil {
			envVars["GH_AW_SAFE_OUTPUTS_AUTHORIZATION_COVERAGE"] = fmt.Sprintf("%q", string(encoded))
		}
	}
	for _, alias := range sliceutil.SortedKeys(data.Connectors.Resolved) {
		if plan := data.Connectors.Resolved[alias].SafeOutputPlan; plan != "" {
			envVars[connectorEnvPrefix(alias)+"PLAN"] = "'" + escapeYAMLSingleQuoted(plan) + "'"
		}
	}
	return envVars
}

func addJobLevelWorkQueueEnvVars(envVars map[string]string, data *WorkflowData) {
	if data.EffectiveTools().WorkQueue.Enabled() {
		envVars["GH_AW_WORK_QUEUE_ENABLED"] = `"true"`
		envVars["GH_AW_WORK_QUEUE_ROLE"] = fmt.Sprintf("%q", workQueueRuntimeRole(data))
		envVars["GH_AW_WORK_QUEUE_SNAPSHOT"] = fmt.Sprintf("%q", constants.WorkQueueSnapshotPath)
	}
}

func addJobLevelWorkflowMetadata(utcOffset string, envVars map[string]string, data *WorkflowData, markdownPath string) {
	// Set GH_AW_WORKFLOW_ID to the workflow ID (filename without extension)
	// This is used for branch naming in create_pull_request and other operations
	workflowID := GetWorkflowIDFromPath(markdownPath)
	envVars["GH_AW_WORKFLOW_ID"] = fmt.Sprintf("%q", workflowID)

	// Set GH_AW_CALLER_WORKFLOW_ID to uniquely identify the calling workflow at runtime.
	// When a reusable workflow is called via workflow_call, multiple callers share the
	// same GH_AW_WORKFLOW_ID (derived from the reusable file). This separate value
	// combines the runtime repository (to identify the caller repo) with the compile-time
	// workflow ID (filename without extension), producing a stable "owner/repo/workflow-id"
	// form used for close-older-issues disambiguation.
	envVars["GH_AW_CALLER_WORKFLOW_ID"] = fmt.Sprintf(`"${{ github.repository }}/%s"`, workflowID)

	// Add workflow metadata that's common to all steps
	envVars["GH_AW_WORKFLOW_NAME"] = fmt.Sprintf("%q", data.DisplayName)

	if data.Emoji != "" {
		envVars["GH_AW_WORKFLOW_EMOJI"] = fmt.Sprintf("%q", data.Emoji)
	}

	if data.Source != "" {
		envVars["GH_AW_WORKFLOW_SOURCE"] = fmt.Sprintf("%q", data.Source)
		sourceURL := buildSourceURL(data.Source)
		if sourceURL != "" {
			envVars["GH_AW_WORKFLOW_SOURCE_URL"] = fmt.Sprintf("%q", sourceURL)
		}
	} else if localURL := buildLocalWorkflowSourceURL(markdownPath); localURL != "" {
		// For local workflows (no external source), point to the markdown file in the repo
		// so that failure issue links resolve to the workflow source rather than "#".
		envVars["GH_AW_WORKFLOW_SOURCE_URL"] = fmt.Sprintf("%q", localURL)
	}

	if data.TrackerID != "" {
		envVars["GH_AW_TRACKER_ID"] = fmt.Sprintf("%q", data.TrackerID)
	}

	// Bake the repository project UTC offset (from aw.json) into safe-outputs job env
	// so runtime JavaScript helpers do not need to read aw.json on the runner.
	if utcOffset != "" {
		envVars["GH_AW_PROJECT_UTC"] = fmt.Sprintf("%q", utcOffset)
	}
}

func addJobLevelEngineMetadata(envVars map[string]string, data *WorkflowData, installed string) {
	// Add engine metadata that's common to all steps
	if data.Engine != nil {
		if data.Engine.ID != "" {
			envVars["GH_AW_ENGINE_ID"] = fmt.Sprintf("%q", data.Engine.ID)
		}
		if version := cmp.Or(installed, data.Engine.Version); version != "" {
			envVars["GH_AW_ENGINE_VERSION"] = fmt.Sprintf("%q", version)
		}
		// Prefer explicit compile-time model; fall back to the runtime model captured by the
		// activation job so footers always show the actual model used for auditability.
		if data.Model != "" && data.Engine.ModelRouting == nil {
			envVars["GH_AW_ENGINE_MODEL"] = fmt.Sprintf("%q", data.Model)
		} else {
			envVars["GH_AW_ENGINE_MODEL"] = fmt.Sprintf("${{ needs.%s.outputs.model }}", constants.AgentJobName)
		}
		if data.Engine.ModelRouting != nil {
			envVars["GH_AW_ENGINE_MODEL_EFFORT"] = fmt.Sprintf("${{ needs.%s.outputs.model_effort }}", constants.AgentJobName)
			envVars["GH_AW_MODEL_ROUTING_STATUS"] = fmt.Sprintf("${{ needs.%s.outputs.model_routing_status }}", constants.AgentJobName)
		}
	}

	envVars["GH_AW_AIC"] = fmt.Sprintf("${{ needs.%s.outputs.aic }}", constants.AgentJobName)
	envVars["GH_AW_AMBIENT_CONTEXT"] = fmt.Sprintf("${{ needs.%s.outputs.ambient_context }}", constants.AgentJobName)
	envVars["GH_AW_AGENT_AIC"] = fmt.Sprintf("${{ needs.%s.outputs.aic }}", constants.AgentJobName)
}

func addJobLevelCommandMetadata(envVars map[string]string, commands commands.Config) {
	cmds := commands
	// Add slash command metadata so safe output handlers can render run-again footer hints.
	if cmds.Slash.Enabled() {
		if commandsJSON, err := json.Marshal(cmds.Slash.Names); err == nil {
			envVars["GH_AW_COMMANDS"] = fmt.Sprintf("%q", string(commandsJSON))
		}
		if cmds.Slash.Placeholder != "" {
			envVars["GH_AW_COMMAND_PLACEHOLDER"] = fmt.Sprintf("%q", cmds.Slash.Placeholder)
		}
	}
	// Add label command metadata so safe output handlers can render run-again footer hints.
	if cmds.Label.Enabled() {
		if labelCommandsJSON, err := json.Marshal(cmds.Label.Names); err == nil {
			envVars["GH_AW_LABEL_COMMANDS"] = fmt.Sprintf("%q", string(labelCommandsJSON))
		}
	}
}

func addJobLevelSafeOutputConfig(trial trialPolicy, envVars map[string]string, data *WorkflowData) {
	if addCommentHasKnownIssueTarget(data) {
		envVars["GH_AW_ISSUE_ONLY"] = `"true"`
	}
	// Add safe output job environment variables (staged/target repo)
	if data.SafeOutputs != nil {
		if value := resolveSafeOutputsStagedValue(trial.Enabled, data.SafeOutputs.Staged); value != nil {
			if conditions.IsExpression(*value) {
				envVars["GH_AW_SAFE_OUTPUTS_STAGED"] = *value
			} else {
				envVars["GH_AW_SAFE_OUTPUTS_STAGED"] = "\"true\""
			}
		}
	}

	// Set GH_AW_TARGET_REPO_SLUG - prefer trial target repo (applies to all steps)
	// Note: Individual steps with target-repo config will override this in their step-level env
	if trial.Enabled && trial.LogicalRepo != "" {
		envVars["GH_AW_TARGET_REPO_SLUG"] = fmt.Sprintf("%q", trial.LogicalRepo)
	}

	// Add messages config if present (applies to all steps)
	if data.SafeOutputs != nil && data.SafeOutputs.Messages != nil {
		messagesJSON, err := serializeMessagesConfig(data.SafeOutputs.Messages)
		if err != nil {
			consolidatedSafeOutputsEnvvarsLog.Printf("Warning: failed to serialize messages config: %v", err)
		} else if messagesJSON != "" {
			envVars["GH_AW_SAFE_OUTPUT_MESSAGES"] = fmt.Sprintf("%q", messagesJSON)
		}
	}

	// Note: GH_AW_CI_TRIGGER_TOKEN is added at the step level (in buildBoundHandlerManagerStep)
	// rather than job level, since only the Process Safe Outputs step needs it,
	// and only when create-pull-request or push-to-pull-request-branch is configured.

	// Note: Asset upload configuration is not needed here because upload_assets
	// is now handled as a separate job (see buildUploadAssetsJob)

	// Pass detection conclusion and reason to safe outputs when threat detection is enabled.
	// This allows handlers (e.g., push-to-pull-request-branch) to adjust behavior on warnings.
	// GH_AW_RUN_DETECTION lets the handler manager fail closed when detection was required
	// but no conclusion was reported.
	if IsDetectionJobEnabled(data.SafeOutputs) {
		envVars["GH_AW_DETECTION_CONCLUSION"] = fmt.Sprintf("${{ needs.%s.outputs.detection_conclusion }}", constants.DetectionJobName)
		envVars["GH_AW_DETECTION_REASON"] = fmt.Sprintf("${{ needs.%s.outputs.detection_reason }}", constants.DetectionJobName)
		envVars["GH_AW_DETECTION_THREAT_KINDS"] = fmt.Sprintf("${{ needs.%s.outputs.detection_threat_kinds }}", constants.DetectionJobName)
		envVars["GH_AW_DETECTION_MODELS"] = fmt.Sprintf("${{ needs.%s.outputs.detection_models || '[]' }}", constants.DetectionJobName)
		envVars["GH_AW_DETECTION_MODEL_NAMES_UNAVAILABLE"] = fmt.Sprintf("${{ needs.%s.outputs.detection_model_names_unavailable || 'false' }}", constants.DetectionJobName)
		envVars["GH_AW_RUN_DETECTION"] = fmt.Sprintf("${{ needs.%s.outputs.run_detection }}", constants.DetectionJobName)
		envVars["GH_AW_THREAT_DETECTION_AIC"] = fmt.Sprintf("${{ needs.%s.outputs.aic }}", constants.DetectionJobName)
	}

	// Automatically inject the PR head SHA captured at trigger time so that PR-review
	// handlers (submit_pull_request_review, create_pull_request_review_comment) pin their
	// reviews to the reviewed commit without requiring any user YAML configuration.
	// For workflow_run triggers this prevents attribution drift when a new commit lands
	// on the PR while the agent is running (the safe_outputs job runs after the agent job
	// and pulls.get() would otherwise return the new HEAD sha).
	if headSHAExpr := data.Triggers.HeadSHAExpression; headSHAExpr != "" {
		envVars["GH_AW_HEAD_SHA"] = headSHAExpr
	}
}
