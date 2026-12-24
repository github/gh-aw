package workflow

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/feature/checkout"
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

	setup := c.workflowSetup(in.engines, data, jobSetup{jobName: "upload_assets", traceFrom: constants.ActivationJobName})

	refs := c.jobRefs()
	trial := c.settings.effectiveTrial()
	mode := c.settings.GetActionMode()
	pre, env, err := prepareAssetSteps(refs, trial, in.markdownPath, data, in.engines.installedVersion)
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
	var restore actions.Step
	if mode.IsDev() {
		restore = restoreActionsSetupStep(refs.StrictPin("actions/checkout"))
		publishAssetsLog.Print("Added restore actions folder step to upload_assets job (dev mode)")
	}

	config := assetJobConfig(data, mainJobName, threatDetectionEnabled)
	parts, token, brokered := prepareAssetCredentials(refs, data, trial, config.Permissions)
	parts.pre, parts.restore = pre, restore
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
	return buildSafeOutputJob(setup, c.outputPlacement(data), config, parts, c.outputAuthorizationEnv(data, in.markdownPath)), nil
}

func prepareAssetSteps(refs jobActionRefs, trial trialPolicy, markdownPath string, data *WorkflowData, installed string) ([]actions.Step, scriptEnv, error) {
	repo := actions.ActionStep{Uses: refs.StrictPin("actions/checkout")}
	repo.Name = "Checkout repository"
	if trial.Enabled && trial.LogicalRepo != "" {
		repo.SetWith("repository", actions.Literal(trial.LogicalRepo))
	}
	repo.SetWith("persist-credentials", actions.Boolean(false))
	repo.SetWith("fetch-depth", actions.Number(0))
	if trial.Enabled {
		repo.SetWith("token", actions.Literal("${{ secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}"))
	}
	preSteps := append([]actions.Step{repo}, buildArtifactDownloadSteps(ArtifactDownloadConfig{
		StepName:     "Download assets",
		ArtifactName: artifactPrefixExprForAgentDownstreamJob(data) + "safe-outputs-assets",
		DownloadPath: constants.TmpGhAwAssetsDirSlash,
	}, refs.StrictPin)...)
	list := actions.RunStep{Run: "echo \"Downloaded asset files:\"\nfind " + constants.TmpGhAwAssetsDirSlash + " -maxdepth 1 -ls\n"}
	list.Name = "List downloaded asset files"
	list.ContinueOnError = actions.Boolean(true)
	preSteps = append(preSteps, list)

	assets := data.SafeOutputs.UploadAssets
	customEnvVars := scriptEnv{
		{"GH_AW_ASSETS_DIR", constants.TmpGhAwAssetsDir},
		{"GH_AW_ASSETS_BRANCH", assets.BranchName},
		{"GH_AW_ASSETS_MAX_SIZE_KB", strconv.Itoa(assets.MaxSizeKB)},
		{"GH_AW_ASSETS_ALLOWED_EXTS", strings.Join(assets.AllowedExts, ",")},
	}
	if data.SafeOutputs.AuthorizationRequirements["upload_asset"] != nil {
		gateConfig, err := authorizationGateConfig(data.SafeOutputs, "upload_asset", "standalone", data.SafeOutputs.UploadAssets, data.SafeOutputs.UploadAssets.Staged, "")
		if err != nil {
			return nil, nil, err
		}
		customEnvVars.add("GH_AW_SAFE_OUTPUT_AUTHORIZATION_GATE", gateConfig)
		customEnvVars.add("GH_AW_AUTHORIZATION_ARTIFACT_ROOT", constants.TmpGhAwAssetsDir)
	}

	// Add standard environment variables (metadata + staged/target repo)
	customEnvVars = append(customEnvVars, buildStandardSafeOutputEnvVars(trial, markdownPath, data, "", installed)...) // No target repo for upload assets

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
	parts.git = gitConfigurationStep(trial, checkout.Resolved{})
	parts.git.SetEnv("GITHUB_TOKEN", actions.Literal(""))
	parts.git.SetEnv("GIT_TOKEN", actions.Literal(""))
	return parts, token, brokered
}

func prepareAssetPublishing(refs jobActionRefs, data *WorkflowData, parts singleOutputSteps, script GitHubScriptStepConfig, brokered bool, actionRef string) singleOutputSteps {
	asset := assetAction{
		prefix: artifactPrefixExprForAgentDownstreamJob(data), ref: actionRef,
		env: safeOutputEnv(data.SafeOutputs, data.Connectors.Resolved),
	}
	if actionRef != "" {
		script.CustomToken = customActionGitHubToken(data.SafeOutputs, script)
	}
	parts.script = buildGitHubScriptStep(refs.References, asset, script)
	if brokered {
		parts.cleanup = renderBrokerInvalidationStep(refs.Pin("actions/github-script"), true)
	}
	if safeoutputs.SafeOutputAuthorizationEnabled(data.SafeOutputs) && data.SafeOutputs.AuthorizationRequirements["upload_asset"] != nil {
		parts.evidence = renderAuthorizationEvidenceUploadStep(refs.StrictPin, data, "upload_assets")
	}
	return parts
}

func assetGitEnv(env scriptEnv, token string) scriptEnv {
	helper := `!f() { protocol= host=; while IFS= read -r line && [ -n "$line" ]; do case "$line" in protocol=*) protocol=${line#protocol=} ;; host=*) host=${line#host=} ;; esac; done; server=${GITHUB_SERVER_URL#https://}; if [ "$server" != "$GITHUB_SERVER_URL" ] && [ "$protocol" = https ] && [ "$host" = "$server" ] && [ -n "$GH_AW_ASSET_GIT_TOKEN" ]; then printf 'username=x-access-token\npassword=%s\n' "$GH_AW_ASSET_GIT_TOKEN"; else printf 'quit=true\n'; fi; }; f`
	env.add("GH_AW_ASSET_GIT_AUTH_REQUIRED", "true")
	env.add("GH_AW_ASSET_GIT_TOKEN", token)
	settings := []scriptVar{
		{"credential.helper", ""},
		{"credential.helper", helper},
		{"http.extraheader", ""},
		{"http.${{ github.server_url }}/.extraheader", ""},
		{"http.followRedirects", "false"},
		{"http.${{ github.server_url }}/${{ github.repository }}.extraheader", ""},
		{"http.${{ github.server_url }}/${{ github.repository }}.git.extraheader", ""},
	}
	env.add("GIT_CONFIG_COUNT", strconv.Itoa(len(settings)))
	for i, setting := range settings {
		env.add(fmt.Sprintf("GIT_CONFIG_KEY_%d", i), setting.key)
		env.add(fmt.Sprintf("GIT_CONFIG_VALUE_%d", i), setting.value)
	}
	env.add("GIT_TERMINAL_PROMPT", "0")
	env.add("GIT_ASKPASS", "false")
	env.add("GIT_SSH_COMMAND", "false")
	for _, key := range []string{"GIT_TRACE", "GIT_TRACE_CURL", "GIT_TRACE_PACKET", "GIT_TRACE2", "GIT_TRACE2_EVENT", "GIT_TRACE2_PERF", "GIT_CURL_VERBOSE"} {
		env.add(key, "0")
	}
	return env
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
