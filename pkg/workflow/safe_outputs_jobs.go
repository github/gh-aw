package workflow

import (
	"fmt"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

var safeOutputsJobsLog = logger.New("workflow:safe_outputs_jobs")

// ========================================
// Safe Output Job Configuration and Builder
// ========================================

// SafeOutputJobConfig holds configuration for building a safe output job
// This config struct extracts the common parameters across all safe output job builders
type SafeOutputJobConfig struct {
	// Job metadata
	JobName     string // e.g., "create_issue"
	StepName    string // e.g., "Create Output Issue"
	StepID      string // e.g., "create_issue"
	MainJobName string // Main workflow job name for dependencies

	// Custom environment variables specific to this safe output type
	CustomEnvVars []string

	// JavaScript script constant to include in the GitHub Script step
	Script string

	// Script name for looking up custom action path (optional)
	// If provided and action mode is custom, the compiler will use a custom action
	// instead of inline JavaScript. Example: "create_issue"
	ScriptName string

	// Job configuration
	Permissions                *Permissions             // Job permissions
	Outputs                    map[string]string        // Job outputs
	Condition                  conditions.ConditionNode // Job condition (if clause)
	Needs                      []string                 // Job dependencies
	PreSteps                   []string                 // Optional steps to run before the GitHub Script step
	PostSteps                  []string                 // Optional steps to run after the GitHub Script step
	Token                      string                   // GitHub token for this output type
	GitHubApp                  *GitHubAppConfig         // Optional per-handler installation credential
	UseCopilotRequestsToken    bool                     // Whether to use Copilot token preference chain
	UseCopilotCodingAgentToken bool                     // Whether to use agent token preference chain (config token > GH_AW_AGENT_TOKEN)
	TargetRepoSlug             string                   // Target repository for cross-repo operations
}

// buildSafeOutputJob creates a safe output job with common scaffolding
// This extracts the repeated pattern found across safe output job builders:
// 1. Validate configuration
// 2. Build custom environment variables
// 3. Invoke buildGitHubScriptStep
// 4. Create Job with standard metadata
func (c *compilation) buildSafeOutputJob(markdownPath string, data *WorkflowData, config SafeOutputJobConfig) (*Job, error) {
	safeOutputsJobsLog.Printf("Building safe output job: %s (actionMode=%s)", config.JobName, c.GetActionMode())
	var steps []string
	if config.JobName == "upload_assets" && data.SafeOutputs.AuthorizationRequirements["upload_asset"] != nil &&
		safeoutputs.IsSafeOutputHandlerEnabledAndUnstaged(data.SafeOutputs, "UploadAssets") {
		config.Permissions.Set(PermissionScope("id-token"), PermissionWrite)
	}

	// Add pre-steps if provided (e.g., checkout, git config for create-pull-request)
	if len(config.PreSteps) > 0 {
		safeOutputsJobsLog.Printf("Adding %d pre-steps to job", len(config.PreSteps))
		steps = append(steps, config.PreSteps...)
	}

	// Add GitHub App token minting step if app is configured.
	// This must run after setup/pre-steps so dynamic credentials can be prepared first.
	var app *GitHubAppConfig
	if data.SafeOutputs != nil {
		app = data.SafeOutputs.GitHubApp
	}
	if (usesTokenBrokerSafeOutputs(data) || config.JobName == "upload_assets") && config.GitHubApp != nil {
		app = config.GitHubApp
		config.Token = "${{ steps.safe-outputs-app-token.outputs.token }}"
		if config.JobName == "upload_assets" && app.ShouldIgnoreMissingKey() && !usesTokenBrokerSafeOutputs(data) {
			config.Token = combineTokenExpressions(config.Token, resolveSafeOutputGitHubToken(data.SafeOutputs.GitHubToken))
		}
	} else if config.JobName == "upload_assets" && config.Token != "" {
		app = nil
	}
	if app != nil {
		safeOutputsJobsLog.Print("Adding GitHub App token minting step with auto-computed permissions")
		// For workflow_call relay workflows, scope the token to the platform repo name only
		// (not the full slug) because actions/create-github-app-token expects repo names
		// without the owner prefix when `owner` is also set.
		var appTokenFallbackRepo string
		if hasWorkflowCallTrigger(data.Triggers.YAML) {
			appTokenFallbackRepo = activationTargetRepoNameExpr
		}
		steps = append(steps, c.buildGitHubAppTokenMintStepForRepository(
			config.JobName,
			app,
			config.Permissions,
			appTokenFallbackRepo,
			inferSingleCheckoutRepositoryForGitHubAppOwner(data),
		)...)
	}

	brokeredGitHub := usesTokenBrokerSafeOutputs(data) && config.Token == "" && !config.UseCopilotCodingAgentToken
	if brokeredGitHub {
		config.Permissions.Set(PermissionIdToken, PermissionWrite)
		if level, _ := config.Permissions.Get(PermissionContents); level == PermissionWrite {
			config.Permissions.Set(PermissionContents, PermissionRead)
		}
		steps = append(steps, c.buildGitHubBrokerTokenStep(data, "safe-outputs-app-token")...)
	}

	scriptData := data
	if config.JobName == "upload_assets" {
		// Verify both effective remote URLs and configure identity without storing
		// a credential. The publisher supplies its selected token to git only.
		gitSteps := c.generateGitConfigurationStepsWithToken("''", "")
		steps = append(steps, gitSteps[:len(gitSteps)-1]...)
		steps = append(steps, "          GIT_TOKEN: ''\n", gitSteps[len(gitSteps)-1])
		token := config.Token
		if token == "" && app != nil {
			token = "${{ steps.safe-outputs-app-token.outputs.token }}"
			if app.ShouldIgnoreMissingKey() {
				token = combineTokenExpressions(token, resolveSafeOutputGitHubToken(data.SafeOutputs.GitHubToken))
			}
		}
		if token == "" {
			token = resolveSafeOutputGitHubTokenForConfig(data, "", resolveSafeOutputGitHubToken, true)
		}
		config.Token = token
		dataCopy := *data
		safeOutputsCopy := *data.SafeOutputs
		safeOutputsCopy.GitHubApp = nil
		dataCopy.SafeOutputs = &safeOutputsCopy
		scriptData = &dataCopy
		helper := `!f() { protocol= host=; while IFS= read -r line && [ -n "$line" ]; do case "$line" in protocol=*) protocol=${line#protocol=} ;; host=*) host=${line#host=} ;; esac; done; server=${GITHUB_SERVER_URL#https://}; if [ "$server" != "$GITHUB_SERVER_URL" ] && [ "$protocol" = https ] && [ "$host" = "$server" ] && [ -n "$GH_AW_ASSET_GIT_TOKEN" ]; then printf 'username=x-access-token\npassword=%s\n' "$GH_AW_ASSET_GIT_TOKEN"; else printf 'quit=true\n'; fi; }; f`
		config.CustomEnvVars = append(config.CustomEnvVars,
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

	// Build the step based on action mode
	var scriptSteps []string
	if c.GetActionMode().UsesExternalActions() && config.ScriptName != "" {
		// Use custom action mode (dev or release) if enabled and script name is provided
		safeOutputsJobsLog.Printf("Using custom action mode (%s) for script: %s", c.GetActionMode(), config.ScriptName)
		scriptSteps = c.buildCustomActionStep(scriptData, GitHubScriptStepConfig{
			StepName:                   config.StepName,
			StepID:                     config.StepID,
			MainJobName:                config.MainJobName,
			CustomEnvVars:              config.CustomEnvVars,
			Script:                     config.Script,
			CustomToken:                config.Token,
			UseCopilotRequestsToken:    config.UseCopilotRequestsToken,
			UseCopilotCodingAgentToken: config.UseCopilotCodingAgentToken,
		}, config.ScriptName)
	} else {
		// Use inline mode (default behavior)
		// If ScriptName is provided, convert it to ScriptFile (.cjs extension)
		scriptFile := ""
		if config.ScriptName != "" {
			scriptFile = config.ScriptName + ".cjs"
			safeOutputsJobsLog.Printf("Using inline mode with external script: %s", scriptFile)
		} else {
			safeOutputsJobsLog.Printf("Using inline mode (actions/github-script)")
		}
		scriptSteps = c.buildGitHubScriptStep(scriptData, GitHubScriptStepConfig{
			StepName:                   config.StepName,
			StepID:                     config.StepID,
			MainJobName:                config.MainJobName,
			CustomEnvVars:              config.CustomEnvVars,
			Script:                     config.Script,
			ScriptFile:                 scriptFile,
			CustomToken:                config.Token,
			UseCopilotRequestsToken:    config.UseCopilotRequestsToken,
			UseCopilotCodingAgentToken: config.UseCopilotCodingAgentToken,
		})
	}
	steps = append(steps, scriptSteps...)

	// Add post-steps if provided (e.g., assignees, reviewers)
	if len(config.PostSteps) > 0 {
		steps = append(steps, config.PostSteps...)
	}
	if brokeredGitHub {
		steps = append(steps, c.buildBrokerInvalidationStep(data)...)
	}
	var jobEnv map[string]string
	if safeoutputs.SafeOutputAuthorizationEnabled(data.SafeOutputs) {
		jobEnv = c.buildJobLevelSafeOutputEnvVars(data, markdownPath)
		if config.JobName == "upload_assets" && data.SafeOutputs.AuthorizationRequirements["upload_asset"] != nil {
			steps = append(steps, c.buildAuthorizationEvidenceUploadStep(data, config.JobName)...)
		}
	}

	// Determine job condition
	jobCondition := config.Condition
	if jobCondition == nil {
		safeOutputsJobsLog.Printf("No custom condition provided, using default for job: %s", config.JobName)
		jobCondition = BuildSafeOutputType(config.JobName)
	}
	jobCondition = requireSafeOutputsAgentSuccess(jobCondition, data.SafeOutputs)

	// Determine job needs
	needs := config.Needs
	if len(needs) == 0 {
		needs = []string{config.MainJobName}
	}
	safeOutputsJobsLog.Printf("Job %s needs: %v", config.JobName, needs)

	// Create the job with standard configuration
	job := &Job{
		Name:           config.JobName,
		If:             RenderCondition(jobCondition),
		RunsOn:         c.formatFrameworkJobRunsOn(data),
		Environment:    c.indentYAMLLines(resolveSafeOutputsEnvironment(data), "    "),
		Permissions:    config.Permissions,
		TimeoutMinutes: 10, // 10-minute timeout as required for all safe output jobs
		steps:          jobsteps.New(steps),
		Outputs:        config.Outputs,
		Needs:          needs,
		Env:            jobEnv,
	}

	return job, nil
}
