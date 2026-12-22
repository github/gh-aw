package workflow

import (
	"errors"
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/github/gh-aw/pkg/workflow/permissions"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

var publishAssetsLog = logger.New("workflow:publish_assets")

type UploadAssetsConfig = model.UploadAssetsConfig

func (c *compilation) assembleUploadAssetsJob(in outputJobInputs, data *WorkflowData, mainJobName string, threatDetectionEnabled bool) (*Job, error) {
	publishAssetsLog.Printf("Building upload_assets job: workflow=%s, main_job=%s, threat_detection=%v", data.DisplayName, mainJobName, threatDetectionEnabled)

	if data.SafeOutputs == nil || data.SafeOutputs.UploadAssets == nil {
		return nil, errors.New("safe-outputs.upload-asset configuration is required")
	}

	var setup setupResult
	// Add setup step to copy scripts
	setupActionRef := c.resolveActionReference("./actions/setup", data)
	if setupActionRef != "" || c.GetActionMode().IsScript() {
		checkout := c.generateCheckoutActionsFolder(data)

		// Publish assets job doesn't need project support
		// Publish assets job depends on the agent job; reuse its trace ID so all jobs share one OTLP trace
		publishTraceID := fmt.Sprintf("${{ needs.%s.outputs.setup-trace-id }}", constants.ActivationJobName)
		publishParentSpanID := setupParentSpanNeedsExpr(constants.ActivationJobName)
		setup = c.generateBoundSetupStep(in.engines, checkout, "upload_assets", data, setupActionRef, SetupActionDestination, false, publishTraceID, publishParentSpanID, "")
	}

	refs := c.jobRefs()
	trial := c.effectiveTrial()
	mode := c.GetActionMode()
	pre, env, err := prepareAssetSteps(refs, trial, in.markdownPath, data)
	if err != nil {
		return nil, err
	}
	// In dev mode the setup action is referenced via a local path (./actions/setup), so its
	// files live in the workspace. The upload_assets step does a git checkout to the assets
	// branch, which replaces the workspace content and removes the actions/setup directory.
	// Without restoring it, the runner's post-step for Setup Scripts would fail with
	// "Can't find 'action.yml', 'action.yaml' or 'Dockerfile' under .../actions/setup".
	// We add a restore checkout step (if: always()) after the main step so the post-step
	// can always find action.yml and complete its /tmp/gh-aw cleanup.
	var postSteps []string
	if mode.IsDev() {
		postSteps = append(postSteps, restoreActionsSetupStep(refs.StrictPin("actions/checkout")))
		publishAssetsLog.Print("Added restore actions folder step to upload_assets job (dev mode)")
	}

	config := assetJobConfig(data, mainJobName, threatDetectionEnabled)
	parts, token, brokered := prepareAssetCredentials(refs, data, trial, config.Permissions)
	parts.pre, parts.post = pre, postSteps
	var actionRef string
	if mode.UsesExternalActions() {
		if path := DefaultScriptRegistry.GetActionPath("upload_assets"); path != "" {
			actionRef = c.resolveActionReference(path, data)
		}
	}
	script := GitHubScriptStepConfig{
		StepName: "Push assets", StepID: "upload_assets", ScriptFile: "upload_assets.cjs",
		CustomEnvVars: assetGitEnv(env, token), CustomToken: token,
	}
	parts = prepareAssetPublishing(refs, data, parts, script, brokered, actionRef)
	job, origins := buildSafeOutputJob(setup, c.outputPlacement(data), config, parts, c.outputAuthorizationEnv(data, in.markdownPath))
	c.compileState.wildcardAppTokenSteps.merge(origins)
	return job, nil
}

func prepareAssetSteps(refs jobActionRefs, trial trialPolicy, markdownPath string, data *WorkflowData) ([]string, []string, error) {
	preSteps := []string{"      - name: Checkout repository\n", fmt.Sprintf("        uses: %s\n", refs.StrictPin("actions/checkout")), "        with:\n"}
	if trial.Enabled && trial.LogicalRepo != "" {
		preSteps = append(preSteps, fmt.Sprintf("          repository: %s\n", trial.LogicalRepo))
	}
	preSteps = append(preSteps, "          persist-credentials: false\n", "          fetch-depth: 0\n")
	if trial.Enabled {
		preSteps = append(preSteps, "          token: ${{ secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}\n")
	}
	// Step 2: Download assets artifact if it exists.
	// In workflow_call context, use the per-invocation prefix from the agent job to match the uploaded artifact name.
	assetsArtifactPrefix := artifactPrefixExprForAgentDownstreamJob(data)
	preSteps = append(preSteps, "      - name: Download assets\n")
	preSteps = append(preSteps, "        continue-on-error: true\n") // Continue if no assets were uploaded
	preSteps = append(preSteps, fmt.Sprintf("        uses: %s\n", refs.StrictPin("actions/download-artifact")))
	preSteps = append(preSteps, "        with:\n")
	preSteps = append(preSteps, fmt.Sprintf("          name: %ssafe-outputs-assets\n", assetsArtifactPrefix))
	preSteps = append(preSteps, fmt.Sprintf("          path: %s\n", constants.TmpGhAwAssetsDirSlash))

	// Step 4: List files
	preSteps = append(preSteps, "      - name: List downloaded asset files\n")
	preSteps = append(preSteps, "        continue-on-error: true\n") // Continue if no assets were uploaded
	preSteps = append(preSteps, "        run: |\n")
	preSteps = append(preSteps, "          echo \"Downloaded asset files:\"\n")
	preSteps = append(preSteps, fmt.Sprintf("          find %s -maxdepth 1 -ls\n", constants.TmpGhAwAssetsDirSlash))

	// Build custom environment variables specific to upload-assets
	var customEnvVars []string
	// Single source of truth for the staged-assets directory: the consumer script
	// reads exactly the directory the download step above wrote to.
	customEnvVars = append(customEnvVars, fmt.Sprintf("          GH_AW_ASSETS_DIR: %q\n", constants.TmpGhAwAssetsDir))
	customEnvVars = append(customEnvVars, fmt.Sprintf("          GH_AW_ASSETS_BRANCH: %q\n", data.SafeOutputs.UploadAssets.BranchName))
	customEnvVars = append(customEnvVars, fmt.Sprintf("          GH_AW_ASSETS_MAX_SIZE_KB: %d\n", data.SafeOutputs.UploadAssets.MaxSizeKB))
	customEnvVars = append(customEnvVars, fmt.Sprintf("          GH_AW_ASSETS_ALLOWED_EXTS: %q\n", strings.Join(data.SafeOutputs.UploadAssets.AllowedExts, ",")))
	if data.SafeOutputs.AuthorizationRequirements["upload_asset"] != nil {
		gateConfig, err := authorizationGateConfig(data.SafeOutputs, "upload_asset", "standalone", data.SafeOutputs.UploadAssets, data.SafeOutputs.UploadAssets.Staged, "")
		if err != nil {
			return nil, nil, err
		}
		customEnvVars = append(customEnvVars, fmt.Sprintf("          GH_AW_SAFE_OUTPUT_AUTHORIZATION_GATE: %q\n",
			gateConfig))
		customEnvVars = append(customEnvVars, fmt.Sprintf("          GH_AW_AUTHORIZATION_ARTIFACT_ROOT: %q\n", constants.TmpGhAwAssetsDir))
	}

	// Add standard environment variables (metadata + staged/target repo)
	customEnvVars = append(customEnvVars, buildStandardSafeOutputEnvVars(trial, markdownPath, data, "")...) // No target repo for upload assets

	return preSteps, customEnvVars, nil
}

func assetJobConfig(data *WorkflowData, mainJobName string, threatDetectionEnabled bool) SafeOutputJobConfig {
	// Create outputs for the job
	outputs := map[string]string{
		"published_count": "${{ steps.upload_assets.outputs.published_count }}",
		"branch_name":     "${{ steps.upload_assets.outputs.branch_name }}",
	}

	// Build the job condition using expression tree.
	jobCondition := BuildSafeOutputType("upload_asset")
	if threatDetectionEnabled {
		detectionGate := buildDetectionAcceptedCondition()
		if IsConditionalDetection(data.SafeOutputs) {
			// A skipped job is only acceptable when the author explicitly opted out at runtime.
			enabledExpr := extractRawExpression(*data.SafeOutputs.ThreatDetection.EnabledExpr)
			detectionGate = BuildOr(detectionGate, BuildAnd(
				BuildEquals(
					BuildPropertyAccess(fmt.Sprintf("needs.%s.result", constants.DetectionJobName)),
					BuildStringLiteral("skipped"),
				),
				&conditions.NotNode{Child: &conditions.ExpressionNode{Expression: enabledExpr}},
			))
		}
		jobCondition = BuildAnd(jobCondition, detectionGate)
	}
	jobCondition = requireSafeOutputsAgentSuccess(jobCondition, data.SafeOutputs)

	// Build job dependencies — always include activation job for OTLP trace ID correlation
	needs := []string{mainJobName, string(constants.ActivationJobName)}
	if threatDetectionEnabled {
		needs = append(needs, string(constants.DetectionJobName))
	}

	perms := permissions.NewContentsWrite()
	if data.SafeOutputs.AuthorizationRequirements["upload_asset"] != nil && safeoutputs.IsSafeOutputHandlerEnabledAndUnstaged(data.SafeOutputs, "UploadAssets") {
		perms.Set(PermissionIdToken, PermissionWrite)
	}
	// Preserve both the asset and single-output success guards in generated YAML.
	return SafeOutputJobConfig{
		JobName: "upload_assets", Permissions: perms, Outputs: outputs,
		Condition: requireSafeOutputsAgentSuccess(jobCondition, data.SafeOutputs), Needs: needs,
	}
}

func prepareAssetCredentials(refs jobActionRefs, data *WorkflowData, trial trialPolicy, perms *Permissions) (singleOutputSteps, string, bool) {
	var parts singleOutputSteps
	assets := data.SafeOutputs.UploadAssets
	app, token := data.SafeOutputs.GitHubApp, assets.GitHubToken
	if assets.GitHubApp != nil {
		app = assets.GitHubApp
		token = "${{ steps.safe-outputs-app-token.outputs.token }}"
		if app.ShouldIgnoreMissingKey() && !usesTokenBrokerSafeOutputs(data) {
			token = combineTokenExpressions(token, resolveSafeOutputGitHubToken(data.SafeOutputs.GitHubToken))
		}
	} else if token != "" {
		app = nil
	}
	if app != nil {
		opts := appTokenMintOptions{name: "Generate GitHub App token", id: "safe-outputs-app-token", ownerSourceRepository: inferSingleCheckoutRepositoryForGitHubAppOwner(data)}
		if hasWorkflowCallTrigger(data.Triggers.YAML) {
			opts.fallbackRepoExpr = activationTargetRepoNameExpr
		}
		parts.token = refs.mint(&parts.origins, "upload_assets", app, perms, opts)
	}
	brokered := usesTokenBrokerSafeOutputs(data) && token == ""
	if brokered {
		perms.Set(PermissionIdToken, PermissionWrite)
		perms.Set(PermissionContents, PermissionRead)
		parts.token = append(parts.token, renderGitHubBrokerTokenStep(refs.Pin("actions/github-script"), "safe-outputs-app-token")...)
	}
	if token == "" && app != nil {
		token = "${{ steps.safe-outputs-app-token.outputs.token }}"
		if app.ShouldIgnoreMissingKey() {
			token = combineTokenExpressions(token, resolveSafeOutputGitHubToken(data.SafeOutputs.GitHubToken))
		}
	}
	if token == "" {
		token = resolveSafeOutputGitHubTokenForConfig(data, "", resolveSafeOutputGitHubToken, true)
	}

	// Configure identity without storing credentials. Only the publisher receives the selected token.
	git := generateGitConfigurationStepsWithToken(trial, "''", "")
	parts.git = append(git[:len(git)-1], "          GIT_TOKEN: ''\n", git[len(git)-1])
	return parts, token, brokered
}

func prepareAssetPublishing(refs jobActionRefs, data *WorkflowData, parts singleOutputSteps, script GitHubScriptStepConfig, brokered bool, actionRef string) singleOutputSteps {
	scriptData := *data
	outputs := *data.SafeOutputs
	outputs.GitHubApp = nil
	scriptData.SafeOutputs = &outputs
	if actionRef != "" {
		parts.script = buildCustomActionStep(refs.References, &scriptData, script, actionRef)
	} else {
		parts.script = buildGitHubScriptStepCommon(refs.References, &scriptData, script, true)
	}
	if brokered {
		parts.post = append(parts.post, renderBrokerInvalidationStep(refs.Pin("actions/github-script"), usesTokenBrokerGitHubTool(data) || data.BrokerSafeOutputs())...)
	}
	if safeoutputs.SafeOutputAuthorizationEnabled(data.SafeOutputs) && data.SafeOutputs.AuthorizationRequirements["upload_asset"] != nil {
		parts.post = append(parts.post, renderAuthorizationEvidenceUploadStep(refs.StrictPin, data, "upload_assets")...)
	}
	return parts
}

func assetGitEnv(env []string, token string) []string {
	helper := `!f() { protocol= host=; while IFS= read -r line && [ -n "$line" ]; do case "$line" in protocol=*) protocol=${line#protocol=} ;; host=*) host=${line#host=} ;; esac; done; server=${GITHUB_SERVER_URL#https://}; if [ "$server" != "$GITHUB_SERVER_URL" ] && [ "$protocol" = https ] && [ "$host" = "$server" ] && [ -n "$GH_AW_ASSET_GIT_TOKEN" ]; then printf 'username=x-access-token\npassword=%s\n' "$GH_AW_ASSET_GIT_TOKEN"; else printf 'quit=true\n'; fi; }; f`
	return append(env,
		"          GH_AW_ASSET_GIT_AUTH_REQUIRED: 'true'\n",
		"          GH_AW_ASSET_GIT_TOKEN: "+token+"\n",
		"          GIT_CONFIG_COUNT: '7'\n",
		"          GIT_CONFIG_KEY_0: credential.helper\n",
		"          GIT_CONFIG_VALUE_0: ''\n",
		"          GIT_CONFIG_KEY_1: credential.helper\n",
		fmt.Sprintf("          GIT_CONFIG_VALUE_1: %q\n", helper),
		"          GIT_CONFIG_KEY_2: http.extraheader\n",
		"          GIT_CONFIG_VALUE_2: ''\n",
		"          GIT_CONFIG_KEY_3: http.${{ github.server_url }}/.extraheader\n",
		"          GIT_CONFIG_VALUE_3: ''\n",
		"          GIT_CONFIG_KEY_4: http.followRedirects\n",
		"          GIT_CONFIG_VALUE_4: 'false'\n",
		"          GIT_CONFIG_KEY_5: http.${{ github.server_url }}/${{ github.repository }}.extraheader\n",
		"          GIT_CONFIG_VALUE_5: ''\n",
		"          GIT_CONFIG_KEY_6: http.${{ github.server_url }}/${{ github.repository }}.git.extraheader\n",
		"          GIT_CONFIG_VALUE_6: ''\n",
		"          GIT_TERMINAL_PROMPT: '0'\n",
		"          GIT_ASKPASS: 'false'\n",
		"          GIT_SSH_COMMAND: 'false'\n",
		"          GIT_TRACE: '0'\n",
		"          GIT_TRACE_CURL: '0'\n",
		"          GIT_TRACE_PACKET: '0'\n",
		"          GIT_TRACE2: '0'\n",
		"          GIT_TRACE2_EVENT: '0'\n",
		"          GIT_TRACE2_PERF: '0'\n",
		"          GIT_CURL_VERBOSE: '0'\n",
	)
}

// generateSafeOutputsAssetsArtifactUpload generates a step to upload safe-outputs assets as a separate artifact.
// This artifact is then downloaded by the upload_assets job to publish files to orphaned branches.
// In workflow_call context, the artifact name is prefixed to avoid clashes.
// pinAction resolves the upload-artifact action reference; pass c.getActionPin from Compiler methods.
func generateSafeOutputsAssetsArtifactUpload(builder *strings.Builder, data *WorkflowData, pinAction func(string) string) {
	if data.SafeOutputs == nil || data.SafeOutputs.UploadAssets == nil {
		return
	}

	publishAssetsLog.Print("Generating safe-outputs assets artifact upload step")

	// In workflow_call context, apply the per-invocation prefix to avoid artifact name clashes.
	prefix := artifactPrefixExprForDownstreamJob(data)

	builder.WriteString("      # Upload safe-outputs assets for upload_assets job\n")
	builder.WriteString("      - name: Upload Safe Outputs Assets\n")
	builder.WriteString("        if: always() && " + secretRedactionSuccessCondition(data) + "\n")
	builder.WriteString("        uses: " + pinAction("actions/upload-artifact") + "\n")
	builder.WriteString("        with:\n")
	builder.WriteString("          name: " + prefix + "safe-outputs-assets\n")
	builder.WriteString("          path: ${{ runner.temp }}/gh-aw/safeoutputs/assets/\n")
	builder.WriteString("          retention-days: 1\n")
	builder.WriteString("          if-no-files-found: ignore\n")
}
