package workflow

import (
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/actionrefs"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
)

var safeOutputsStepsLog = logger.New("workflow:safe_outputs_steps")

// ========================================
// Safe Output Step Builders
// ========================================

type scriptVar struct{ key, value string }
type scriptEnv []scriptVar

const workflowRunURL = "${{ github.server_url }}/${{ github.repository }}/actions/runs/${{ github.run_id }}"

func (env *scriptEnv) defaultTrue(key string, value *string) {
	if value == nil {
		value = new("true")
	}
	env.add(key, *value)
}

func (env *scriptEnv) add(key, value string) {
	*env = append(*env, scriptVar{key, value})
}

func (env *scriptEnv) optional(key string, value *string) {
	if value != nil {
		env.add(key, *value)
	}
}

func (env *scriptEnv) output(key, job, output string) {
	env.add(key, "${{ needs."+job+".outputs."+output+" }}")
}

func safeOutputAction(config GitHubScriptStepConfig, ref string, env scriptEnv) actions.ActionStep {
	step := actions.ActionStep{Uses: ref}
	step.Name = config.StepName
	step.ID = actions.StepID(config.StepID)
	if config.StepCondition != "" {
		step.If = actions.Context(config.StepCondition)
	}
	step.SetEnv("GH_AW_AGENT_OUTPUT", actions.Literal("${{ steps.setup-agent-output-env.outputs.GH_AW_AGENT_OUTPUT }}"))
	for _, entry := range config.CustomEnvVars {
		step.SetEnv(entry.key, actions.Literal(entry.value))
	}
	for _, entry := range env {
		if config.ProtectCustomEnvVars && step.Env[strings.ToUpper(entry.key)] != nil {
			continue
		}
		step.SetEnv(entry.key, actions.Literal(entry.value))
	}
	return step
}

// customActionGitHubToken selects the token input for a custom action.
// The token precedence depends on the tokenType flags:
// - UseCopilotCodingAgentToken: customToken > SafeOutputs.GitHubToken > GH_AW_AGENT_TOKEN || GH_AW_GITHUB_TOKEN || GITHUB_TOKEN
// - UseCopilotRequestsToken: customToken > SafeOutputs.GitHubToken > COPILOT_GITHUB_TOKEN
// - Default: customToken > SafeOutputs.GitHubToken > GH_AW_GITHUB_TOKEN || GITHUB_TOKEN
func customActionGitHubToken(so *SafeOutputsConfig, config GitHubScriptStepConfig) string {
	safeOutputsStepsLog.Printf("Selecting GitHub token for step: %s (copilotCodingAgent=%t, copilotRequests=%t)", config.StepName, config.UseCopilotCodingAgentToken, config.UseCopilotRequestsToken)
	var token string

	// Get safe-outputs level token
	var safeOutputsToken string
	if so != nil {
		safeOutputsToken = so.GitHubToken
	}

	// Choose the first non-empty custom token for precedence
	resolvedCustomToken := config.CustomToken
	if resolvedCustomToken == "" {
		resolvedCustomToken = safeOutputsToken
	}

	// Agent token mode: use full precedence chain for agent assignment
	if config.UseCopilotCodingAgentToken {
		token = getEffectiveCopilotCodingAgentGitHubToken(resolvedCustomToken)
	} else if so != nil && so.TokenBroker && resolvedCustomToken == "" {
		token = "${{ steps.safe-outputs-app-token.outputs.token }}"
	} else if config.UseCopilotRequestsToken {
		// Copilot mode: use getEffectiveCopilotRequestsToken with safe-outputs token precedence
		token = getEffectiveCopilotRequestsToken(resolvedCustomToken)
	} else {
		// Standard mode: use safe output token chain
		token = resolveSafeOutputGitHubToken(resolvedCustomToken)
	}

	return token
}

// GitHubScriptStepConfig holds configuration for building a GitHub Script step
type GitHubScriptStepConfig struct {
	// Step metadata
	StepName string // e.g., "Create Output Issue"
	StepID   string // e.g., "create_issue"

	// Main job reference for agent output
	MainJobName string

	// Environment variables specific to this safe output type
	// These are added after GH_AW_AGENT_OUTPUT
	CustomEnvVars scriptEnv
	// ProtectCustomEnvVars prevents safe-outputs.env from overriding compiler-owned step inputs.
	ProtectCustomEnvVars bool

	// JavaScript script constant to format and include (for inline mode)
	Script string

	// ScriptFile is the .cjs filename to require (e.g., "noop.cjs")
	// If empty, Script will be inlined instead
	ScriptFile string

	// CustomToken overrides the default token chain.
	CustomToken string

	// FallbackToGitHubToken keeps failure reporting available when App token minting fails.
	FallbackToGitHubToken bool

	// UseCopilotRequestsToken indicates whether to use the Copilot token preference chain
	// custom token > COPILOT_GITHUB_TOKEN
	// This should be true for Copilot-related operations like creating agent tasks,
	// assigning copilot to issues, or adding copilot as PR reviewer
	UseCopilotRequestsToken bool

	// UseCopilotCodingAgentToken indicates whether to use the agent token preference chain
	// (config token > GH_AW_AGENT_TOKEN)
	// This should be true for agent assignment operations (assign-to-agent)
	UseCopilotCodingAgentToken bool

	// StepCondition is an optional `if:` expression for the step.
	// When non-empty, `if: {StepCondition}` is inserted after the step ID so the
	// step runs only when the condition is true. Use "always()" to run even after
	// earlier steps in the same job have failed.
	StepCondition string
}

type assetAction struct {
	prefix, ref string
	env         scriptEnv
}

func buildGitHubScriptStep(refs actionrefs.References, asset assetAction, config GitHubScriptStepConfig) []actions.Step {
	// Asset jobs depend on the agent rather than activation.
	steps := buildAgentOutputDownloadSteps(asset.prefix, refs.StrictPin)
	if asset.ref != "" {
		step := safeOutputAction(config, asset.ref, asset.env)
		step.SetWith("token", actions.Literal(config.CustomToken))
		return append(steps, step)
	}
	return append(steps, githubScriptAction(refs.Pin("actions/github-script"), config, asset.env))
}

// buildGitHubScriptStepWithoutDownload creates a GitHub Script step without artifact download steps
// This is useful when multiple script steps are needed in the same job and artifact downloads
// should only happen once at the beginning
func (c *compilation) buildGitHubScriptStepWithoutDownload(data *WorkflowData, config GitHubScriptStepConfig) actions.ActionStep {
	safeOutputsStepsLog.Printf("Building GitHub Script step without download: %s", config.StepName)

	var token string
	if config.FallbackToGitHubToken && data.SafeOutputs != nil && data.SafeOutputs.GitHubApp != nil {
		token = resolveSafeOutputGitHubTokenForConfig(data, config.CustomToken, resolveSafeOutputGitHubToken, true)
		token = combineTokenExpressions(token, "${{ github.token }}")
	} else if config.UseCopilotCodingAgentToken {
		// The assignment API only accepts PATs, not GitHub App installation tokens.
		token = resolveSafeOutputGitHubTokenForConfig(data, config.CustomToken, getEffectiveCopilotCodingAgentGitHubToken, false)
	} else if config.UseCopilotRequestsToken {
		token = resolveSafeOutputGitHubTokenForConfig(data, config.CustomToken, getEffectiveCopilotRequestsToken, true)
	} else {
		token = resolveSafeOutputGitHubTokenForConfig(data, config.CustomToken, resolveSafeOutputGitHubToken, true)
	}
	config.CustomToken = token
	return githubScriptAction(c.references().generated.Pin("actions/github-script"), config, safeOutputEnv(data.SafeOutputs, data.Connectors.Resolved))
}

func githubScriptAction(ref string, config GitHubScriptStepConfig, env scriptEnv) actions.ActionStep {
	step := safeOutputAction(config, ref, env)
	step.SetWith("github-token", actions.Literal(config.CustomToken))
	script := strings.TrimSuffix(config.Script, "\n") + "\n"
	if config.ScriptFile != "" {
		script = workflowyaml.GitHubScriptSetupBody(false) +
			"const { main } = require('" + SetupActionDestination + "/" + config.ScriptFile + "');\nawait main();\n"
	}
	step.SetWith("script", actions.Literal(workflowyaml.RunnerTempScript(script)))
	return step
}

// buildAgentOutputDownloadSteps creates steps to download the agent output artifact
// and set the GH_AW_AGENT_OUTPUT environment variable for safe-output jobs.
// GH_AW_AGENT_OUTPUT is only set when the artifact was actually downloaded successfully.
// prefix is prepended to the artifact name; use empty string for non-workflow_call workflows.
// pinAction resolves the download-artifact action reference; pass refs.StrictPin from Compiler methods.
func buildAgentOutputDownloadSteps(prefix string, pinAction func(string) string) []actions.Step {
	safeOutputsStepsLog.Printf("Building agent output download steps with prefix: %q", prefix)
	return buildArtifactDownloadSteps(ArtifactDownloadConfig{
		ArtifactName:     prefix + constants.AgentArtifactName.String(),               // Unified agent artifact (prefixed in workflow_call)
		FallbackArtifact: prefix + constants.AgentOutputFallbackArtifactName.String(), // Tiny fallback copy of the agent output
		ArtifactFilename: constants.AgentOutputFilename.String(),                      // Filename inside the artifact directory
		DownloadPath:     constants.TmpGhAwDirSlash,
		SetupEnvStep:     true,
		EnvVarName:       "GH_AW_AGENT_OUTPUT",
		StepName:         "Download agent output artifact",
		StepID:           "download-agent-output",
	}, pinAction)
}

func buildWorkflowInfoDownloadSteps(prefix string, pinAction func(string) string) []actions.Step {
	return buildArtifactDownloadSteps(ArtifactDownloadConfig{
		ArtifactName: prefix + constants.InfoArtifactName.String(),
		DownloadPath: constants.TmpGhAwDirSlash,
		StepName:     "Download workflow metadata",
		IfCondition:  conclusionActivationRanCondition,
	}, pinAction)
}

// buildDetectionArtifactDownloadSteps creates a step to download the detection artifact
// into the threat-detection working directory so its firewall proxy/audit logs are
// available for collect_usage_artifact_files.sh in the conclusion job (see gh-aw#54047).
// prefix is prepended to the artifact name; use empty string for non-workflow_call workflows.
// pinAction resolves the download-artifact action reference; pass refs.StrictPin from Compiler methods.
func buildDetectionArtifactDownloadSteps(prefix string, pinAction func(string) string) []actions.Step {
	safeOutputsStepsLog.Printf("Building detection artifact download steps with prefix: %q", prefix)
	return buildArtifactDownloadSteps(ArtifactDownloadConfig{
		ArtifactName: prefix + constants.DetectionArtifactName.String(),
		DownloadPath: constants.ThreatDetectionDir + "/",
		StepName:     "Download detection artifact",
		StepID:       "download-detection-artifact",
	}, pinAction)
}
