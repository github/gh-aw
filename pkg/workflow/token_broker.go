package workflow

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/feature/tokenbroker"
)

const tokenBrokerURLEnv = "GH_AW_TOKEN_BROKER_URL"
const tokenBrokerURLExpression = "${{ secrets.GH_AW_TOKEN_BROKER_URL }}"
const tokenBrokerCopilotRequestOutput = "${{ steps.token_broker_copilot_request.outputs.token }}"

var (
	errTokenBrokerInferenceRequiresRenewal  = errors.New("token-broker.copilot-request does not support Copilot inference in the main agent job: AWF requires a renewable credential provider, which is not supported by the current runtime")
	errTokenBrokerRequestPermissionConflict = errors.New("token-broker.copilot-request is incompatible with permissions.copilot-requests: write")
)

func (c *resolver) resolveTokenBroker(frontmatter map[string]any, workflowData *WorkflowData) error {
	cfg, err := decodeSection(frontmatter, "token-broker", tokenbroker.Decode)
	if err != nil {
		return err
	}
	workflowData.TokenBroker = tokenbroker.Resolve(
		cfg,
		usesTokenBrokerGitHubTool(workflowData),
		usesTokenBrokerSafeOutputs(workflowData),
	)
	return nil
}

func isTokenBrokerEnabled(data *EngineRun) bool {
	if data == nil {
		return false
	}
	return data.TokenBroker().WithExternalUsage(
		usesTokenBrokerGitHubTool(data),
		data.BrokerSafeOutputs(),
	).Enabled()
}

func usesTokenBrokerInference(input engineInput) bool {
	data := engineSettings(input)
	if !tokenBrokerRequestEnabled(data) {
		return false
	}
	if slices.Contains(fallbackModelProviders(data), LLMProviderGitHub) {
		return true
	}
	engineID := ResolveEngineID(data)
	if engineID == "copilot" && isCopilotBYOKMode(data, runFirewallEnabled(data)) {
		return false
	}
	if provider, known := resolveWorkflowEngineProvider(data, engineID); known {
		return provider == LLMProviderGitHub
	}
	if engineID == "copilot" {
		return true
	}
	return false
}

func tokenBrokerRequestEnabled(input engineInput) bool {
	data := engineSettings(input)
	return data != nil && data.TokenBroker().CopilotRequest
}

func usesTokenBrokerTasks(data *WorkflowData) bool {
	if data == nil || !data.TokenBroker.CopilotTask || data.SafeOutputs == nil {
		return false
	}
	outputs := data.SafeOutputs
	return outputs.AssignToAgent != nil || outputs.CreateAgentSessions != nil ||
		(outputs.CreateIssues != nil && hasCopilotAssignee(outputs.CreateIssues.Assignees)) ||
		(outputs.CreatePullRequests != nil && hasCopilotAssignee(outputs.CreatePullRequests.Assignees))
}

func usesTokenBrokerGitHubTool(input engineInput) bool {
	data := engineSettings(input)
	return data != nil && data.EffectiveTools().GitHub != nil && data.EffectiveTools().GitHub.TokenBroker
}

func usesTokenBrokerSafeOutputs(data *WorkflowData) bool {
	return data != nil && data.SafeOutputs != nil && data.SafeOutputs.TokenBroker
}

func validateTokenBrokerGitHubConfig(data *WorkflowData) error {
	if usesTokenBrokerGitHubTool(data) {
		config := data.Tools.GitHub
		if config.GitHubApp != nil || config.GitHubToken != "" {
			return errors.New("tools.github.token-broker: true is mutually exclusive with github-app and github-token; choose one credential source")
		}
		if !workflowFirewallEnabled(data) || !awfSupportsExcludeEnv(getFirewallConfig(data)) {
			return fmt.Errorf("tools.github.token-broker: true requires an enabled AWF sandbox at version %s or newer to keep Actions OIDC credentials out of the agent; enable sandbox.agent and update sandbox.agent.version", constants.AWFExcludeEnvMinVersion)
		}
	}
	if data == nil {
		return nil
	}
	return validateSafeOutputTokenBroker(data.SafeOutputs)
}

func validateSafeOutputTokenBroker(outputs *SafeOutputsConfig) error {
	if outputs != nil && outputs.TokenBroker && (outputs.GitHubApp != nil || outputs.GitHubToken != "") {
		return errors.New("safe-outputs.token-broker: true is mutually exclusive with github-app and github-token; choose one credential source")
	}
	return nil
}

// tokenBrokerSelfHostedJobs returns compiled jobs that exchange broker
// credentials on a self-hosted runner. A persistent runner can carry code
// planted by an earlier job, such as the agent job, into a credential job.
func tokenBrokerSelfHostedJobs(workflow map[string]any) []string {
	jobs, _ := workflow["jobs"].(map[string]any)
	var names []string
	for name, raw := range jobs {
		job, ok := raw.(map[string]any)
		if !ok || !usesSelfHostedRunner(job["runs-on"]) || !jobUsesTokenBroker(job) {
			continue
		}
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

func jobUsesTokenBroker(job map[string]any) bool {
	if env, ok := job["env"].(map[string]any); ok {
		if _, ok := env[tokenBrokerURLEnv]; ok {
			return true
		}
	}
	steps, _ := job["steps"].([]any)
	for _, raw := range steps {
		step, _ := raw.(map[string]any)
		if env, ok := step["env"].(map[string]any); ok {
			if _, ok := env[tokenBrokerURLEnv]; ok {
				return true
			}
		}
	}
	return false
}

func tokenBrokerSelfHostedWarning(jobs []string) string {
	return fmt.Sprintf("token-broker: jobs [%s] exchange broker credentials on self-hosted runners. Use only ephemeral runners that start clean for each job; a persistent runner lets code left by an earlier job, including the agent job, steal the job's credentials. The broker must also deny unenrolled runners.", strings.Join(jobs, ", "))
}

// The broker derives installation authority from backend policy, never caller permissions.
func (refs jobActionRefs) buildGitHubBrokerTokenStep(stepID string) []actions.Step {
	return renderGitHubBrokerTokenStep(refs.Pin("actions/github-script"), stepID)
}

func brokerStep(pin, name, id, condition, script string) []actions.Step {
	step := actions.GitHubScript(pin, `const path = require('path');
const actionsDir = path.join(process.env.RUNNER_TEMP, 'gh-aw', 'actions');
`+script)
	step.StepOptions = installHeader(name, condition)
	step.ID = actions.StepID(id)
	step.SetEnv(tokenBrokerURLEnv, actions.Literal(tokenBrokerURLExpression))
	return []actions.Step{step}
}

func renderGitHubBrokerTokenStep(pin, stepID string) []actions.Step {
	return brokerStep(pin, "Request brokered GitHub App credential", stepID, "",
		"const { getBrokerToken } = require(path.join(actionsDir, 'token_broker.cjs'));\n"+
			"core.setOutput('token', await getBrokerToken('github-app', { mask: token => core.setSecret(token) }));\n")
}

func (c *compilation) validateTokenBrokerInference(data *WorkflowData) error {
	if !tokenBrokerRequestEnabled(data) {
		return nil
	}
	if usesTokenBrokerInference(data) {
		return errTokenBrokerInferenceRequiresRenewal
	}
	return nil
}

func validateTokenBrokerRequestPermissions(data *WorkflowData, permissions *Permissions) error {
	if !tokenBrokerRequestEnabled(data) || permissions == nil {
		return nil
	}
	if level, exists := permissions.GetExplicit(PermissionCopilotRequests); exists && level == PermissionWrite {
		return errTokenBrokerRequestPermissionConflict
	}
	return nil
}

func (refs jobActionRefs) buildTokenBrokerRequestStep(input engineInput, condition string) []actions.Step {
	data := engineSettings(input)
	if !usesTokenBrokerInference(data) {
		return nil
	}
	return renderTokenBrokerRequestStep(refs.Pin("actions/github-script"), condition)
}

func renderTokenBrokerRequestStep(scriptPin, condition string) []actions.Step {
	return brokerStep(scriptPin, "Request brokered Copilot inference credential", "token_broker_copilot_request", condition,
		"const { getBrokerToken } = require(path.join(actionsDir, 'token_broker.cjs'));\n"+
			"core.setOutput('token', await getBrokerToken('copilot-request', { mask: token => core.setSecret(token) }, 'github'));\n")
}

func (refs jobActionRefs) buildTokenBrokerInvalidationStep(input engineInput) []actions.Step {
	data := engineSettings(input)
	if data == nil || (!usesTokenBrokerInference(data) && !data.BrokerTasks()) {
		return nil
	}
	return refs.buildBrokerInvalidationStep(data)
}

func (refs jobActionRefs) buildBrokerInvalidationStep(input engineInput) []actions.Step {
	data := engineSettings(input)
	return renderBrokerInvalidationStep(refs.Pin("actions/github-script"), usesTokenBrokerGitHubTool(data) || data.BrokerSafeOutputs())
}

func renderBrokerInvalidationStep(scriptPin string, includesGitHubApp bool) []actions.Step {
	name := "Invalidate brokered Copilot credentials"
	if includesGitHubApp {
		name = "Invalidate brokered credentials"
	}
	return brokerStep(scriptPin, name, "", "always()",
		"const { invalidateBrokerTokens } = require(path.join(actionsDir, 'token_broker.cjs'));\n"+
			"await invalidateBrokerTokens({ mask: token => core.setSecret(token) });\n")
}
