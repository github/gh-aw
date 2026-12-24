package workflow

import (
	"errors"
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/semverutil"
	"github.com/github/gh-aw/pkg/workflow/conditions"
)

func hasCloudHypervisorEnclaves(workflowData *EngineRun) bool {
	return workflowData != nil && workflowData.Enclaves().HasCloudHypervisor()
}

const selfHostedEnclaveRequirement = "self-hosted cloud-hypervisor enclaves require sandbox.agent.runtime: cloud-hypervisor and a verified AWF release newer than v0.29.30 that supports self-hosted enclaves; omit sandbox.agent.command and pin sandbox.agent.version, or use a GitHub-hosted Ubuntu x86_64 KVM runner"

// AWF through v0.29.30 rejects enclaves on its self-hosted profile. For newer
// pins, require AWF itself to accept the profile rather than assuming support.
func canAttemptSelfHostedEnclaves(data *EngineRun) bool {
	return hasCloudHypervisorEnclaves(data) && isCloudHypervisorRuntime(getAgentConfig(data)) && supportsSelfHostedMicroVM(data) &&
		semverutil.Compare(getAWFImageTag(getFirewallConfig(data)), "v0.29.30") > 0
}

func validateCloudHypervisorEnclavePrimaryRuntime(workflowData *WorkflowData) error {
	if isCloudHypervisorRuntime(workflowData.Sandbox.Agent) && workflowData.Enclaves.Server() != nil {
		return validateCloudHypervisorEnclaveVersion(effectiveFirewallConfig(workflowData.Sandbox, workflowData.Network), constants.AWFEnclaveBackendMatchMinVersion)
	}
	if !workflowData.Enclaves.HasCloudHypervisor() {
		return nil
	}
	agent := workflowData.Sandbox.Agent
	if agent != nil {
		switch agent.Runtime {
		case AgentRuntimeDockerSudoIptables, "sbx", "nvx":
			return fmt.Errorf("enclaves cloud-hypervisor runtime is incompatible with sandbox.agent.runtime: %s", agent.Runtime)
		}
	}
	if !isCloudHypervisorRuntime(workflowData.Sandbox.Agent) && awfVersionAtLeast(effectiveFirewallConfig(workflowData.Sandbox, workflowData.Network), constants.AWFEnclaveBackendMatchMinVersion) {
		return errors.New("cloud-hypervisor enclaves require sandbox.agent.runtime: cloud-hypervisor; for a Docker primary, select docker on every enclave, including server.runtime")
	}
	return nil
}

func validateCloudHypervisorEnclaves(workflowData *WorkflowData) error {
	if !workflowData.Enclaves.HasCloudHypervisor() && (!workflowData.Enclaves.Enabled() || !isCloudHypervisorRuntime(workflowData.Sandbox.Agent)) {
		return nil
	}
	if workflowData.Runner.IsArcDind() {
		return errors.New("enclaves cloud-hypervisor runtime is incompatible with runner.topology: arc-dind; run directly on an Ubuntu x86_64 KVM host")
	}
	if workflowData.Container != nil {
		return errors.New("enclaves cloud-hypervisor runtime requires running directly on the host without container")
	}
	if explicitlySelfHostedRunner(workflowData.RunsOn) && !canAttemptSelfHostedEnclaves(workflowEngineSettings(workflowData)) {
		return errors.New(selfHostedEnclaveRequirement)
	}
	if isCliProxyNeeded(workflowEngineSettings(workflowData)) {
		return errors.New("enclaves cloud-hypervisor runtime is incompatible with tools.github.mode: gh-proxy and integrity-reactions; remove those settings")
	}
	args := customAWFArgs(workflowData.Sandbox, workflowData.Network)
	primaryRuntime := string(AgentRuntimeDocker)
	if isCloudHypervisorRuntime(workflowData.Sandbox.Agent) {
		primaryRuntime = string(AgentRuntimeCloudHypervisor)
	}
	if err := validateCloudHypervisorEnclaveAWFArgs(args, primaryRuntime); err != nil {
		return err
	}
	for i, enclave := range workflowData.Enclaves.Entries {
		if !enclave.IsCloudHypervisor() {
			return errors.New("enclaves cloud-hypervisor runtime cannot be mixed with Docker or default enclave runtimes; set runtime: cloud-hypervisor on every enclave entry")
		}
		if isCloudHypervisorRuntime(workflowData.Sandbox.Agent) && enclave.Agent != nil {
			if err := validateCloudHypervisorAgentAcceptance(workflowData, enclave); err != nil {
				return fmt.Errorf("enclaves[%d] agent runtime: cloud-hypervisor is not supported with a cloud-hypervisor primary outside the experimental acceptance fixture; use a static script enclave: %w", i, err)
			}
		}
		if enclave.Image != "" {
			return fmt.Errorf("enclaves[%d].image is incompatible with runtime: cloud-hypervisor; remove the image override to use release-attested enclave artifacts", i)
		}
		if enclave.Dynamic != nil {
			return fmt.Errorf("enclaves[%d].dynamic is incompatible with runtime: cloud-hypervisor; use static repos", i)
		}
		if enclave.Agent != nil {
			if strings.TrimSpace(enclave.Agent.Model) == "" {
				return fmt.Errorf("enclaves[%d].agent.model is required for runtime: cloud-hypervisor", i)
			}
			if enclave.Agent.Engine != "" && enclave.Agent.Engine != "copilot" {
				return fmt.Errorf("enclaves[%d].agent.engine %q is not implemented for runtime: cloud-hypervisor; use copilot", i, enclave.Agent.Engine)
			}
			if enclave.Agent.GitHub != nil || enclave.GitHubTools() != nil {
				return fmt.Errorf("enclaves[%d] cloud-hypervisor static GitHub tools require a scoped executor bearer handoff that is not yet supported; remove agent.github and agent.tools.github", i)
			}
			if hasEnabledAWFArg(args, "--no-enable-api-proxy") {
				return fmt.Errorf("enclaves[%d] cloud-hypervisor agent runtime requires the API proxy; remove --no-enable-api-proxy", i)
			}
			if !cloudHypervisorEnclaveCopilotRouteConfigured(workflowData) {
				return fmt.Errorf("enclaves[%d] cloud-hypervisor agent runtime requires a configured Copilot API proxy provider route (COPILOT_GITHUB_TOKEN or COPILOT_PROVIDER_API_KEY); use a GitHub-backed primary engine or configure Copilot BYOK credentials", i)
			}
		}
	}
	minVersion := constants.AWFEnclaveCloudHypervisorMinVersion
	if isCloudHypervisorRuntime(workflowData.Sandbox.Agent) {
		minVersion = constants.AWFCloudHypervisorPrimaryEnclaveMinVersion
	}
	return validateCloudHypervisorEnclaveVersion(effectiveFirewallConfig(workflowData.Sandbox, workflowData.Network), minVersion)
}

const (
	cloudHypervisorAgentAcceptanceFeature          = "cloud-hypervisor-agent-acceptance"
	cloudHypervisorAgentAcceptanceWorkflowID       = "smoke-enclave-cloud-hypervisor-copilot"
	cloudHypervisorAgentAcceptanceCondition        = "github.repository == 'github/gh-aw-firewall' && github.ref_type == 'branch'"
	cloudHypervisorAgentAcceptanceRepo             = "github/gh-aw-firewall"
	cloudHypervisorAgentAcceptanceEngine           = "copilot"
	cloudHypervisorAgentAcceptanceModel            = "claude-sonnet-5"
	cloudHypervisorAgentAcceptanceAWFVersion       = "v0.28.62"
	cloudHypervisorAgentAcceptanceTimeout          = 90
	cloudHypervisorAgentAcceptanceMaxOutputBytes   = 256
	cloudHypervisorAgentAcceptanceMaxInvocations   = 1
	cloudHypervisorAgentAcceptanceMaxTaskBytes     = 4096
	cloudHypervisorAgentAcceptanceMaxModelRequests = 8
	cloudHypervisorAgentAcceptanceMaxModelTokens   = 2048
)

func validateCloudHypervisorAgentAcceptance(data *WorkflowData, enclave *EnclaveConfig) error {
	// Require a checked-in boolean opt-in, not an ambient GH_AW_FEATURES override.
	if enabled, ok := data.WorkflowPolicy.Features[cloudHypervisorAgentAcceptanceFeature].(bool); !ok || !enabled {
		return fmt.Errorf("set features.%s: true only for the official acceptance fixture", cloudHypervisorAgentAcceptanceFeature)
	}
	if data.WorkflowID != cloudHypervisorAgentAcceptanceWorkflowID ||
		strings.TrimSpace(conditions.StripExpressionWrapper(data.If)) != cloudHypervisorAgentAcceptanceCondition {
		return fmt.Errorf("agent acceptance requires workflow %s and if: %s", cloudHypervisorAgentAcceptanceWorkflowID, cloudHypervisorAgentAcceptanceCondition)
	}
	if !data.Triggers.DispatchOnly {
		return errors.New("agent acceptance requires on: workflow_dispatch without other triggers")
	}
	if len(data.Enclaves.Entries) != 1 || len(enclave.Repos) != 1 {
		return fmt.Errorf("agent acceptance requires exactly one agent enclave with only the static public %s repository", cloudHypervisorAgentAcceptanceRepo)
	}
	for _, repo := range enclave.Repos {
		if repo == nil || repo.Repo != cloudHypervisorAgentAcceptanceRepo || repo.Sensitivity != "public" {
			return fmt.Errorf("agent acceptance requires only the static public %s repository", cloudHypervisorAgentAcceptanceRepo)
		}
	}
	if ResolveEngineID(data) != cloudHypervisorAgentAcceptanceEngine || enclave.Agent.Engine != cloudHypervisorAgentAcceptanceEngine ||
		enclave.Agent.Model != cloudHypervisorAgentAcceptanceModel || enclave.Agent.Profile != "" {
		return fmt.Errorf("agent acceptance requires a Copilot primary and agent.engine: %s, agent.model: %s without a profile override", cloudHypervisorAgentAcceptanceEngine, cloudHypervisorAgentAcceptanceModel)
	}
	if enclave.Timeout != cloudHypervisorAgentAcceptanceTimeout ||
		enclave.MaxOutputBytes != cloudHypervisorAgentAcceptanceMaxOutputBytes ||
		enclave.MaxInvocations != cloudHypervisorAgentAcceptanceMaxInvocations ||
		enclave.Agent.MaxTaskBytes != cloudHypervisorAgentAcceptanceMaxTaskBytes ||
		enclave.Agent.MaxModelRequests != cloudHypervisorAgentAcceptanceMaxModelRequests ||
		enclave.Agent.MaxModelTokens != cloudHypervisorAgentAcceptanceMaxModelTokens {
		return fmt.Errorf("agent acceptance requires timeout: %d, max-output-bytes: %d, max-invocations: %d, agent.max-task-bytes: %d, agent.max-model-requests: %d and agent.max-model-tokens: %d",
			cloudHypervisorAgentAcceptanceTimeout,
			cloudHypervisorAgentAcceptanceMaxOutputBytes,
			cloudHypervisorAgentAcceptanceMaxInvocations,
			cloudHypervisorAgentAcceptanceMaxTaskBytes,
			cloudHypervisorAgentAcceptanceMaxModelRequests,
			cloudHypervisorAgentAcceptanceMaxModelTokens)
	}
	if firewall := effectiveFirewallConfig(data.Sandbox, data.Network); firewall == nil || firewall.Version != cloudHypervisorAgentAcceptanceAWFVersion {
		return fmt.Errorf("agent acceptance requires sandbox.agent.version: %s and its release-attested guests; branch-built host acceptance is not a released runtime capability", cloudHypervisorAgentAcceptanceAWFVersion)
	}
	return nil
}

func validateCloudHypervisorEnclaveAWFArgs(args []string, primaryRuntime string) error {
	if hasEnabledAWFArg(args, "--enable-dind") {
		return errors.New("enclaves cloud-hypervisor runtime is incompatible with --enable-dind; remove DinD")
	}
	for index, arg := range args {
		if arg == "--docker-host-path-prefix" || strings.HasPrefix(arg, "--docker-host-path-prefix=") {
			return errors.New("enclaves cloud-hypervisor runtime is incompatible with --docker-host-path-prefix; remove the Docker host path prefix")
		}
		name, runtime, _ := strings.Cut(arg, "=")
		if name == "--container-runtime" {
			if nextIndex := index + 1; arg == name && nextIndex >= 0 && nextIndex < len(args) {
				runtime = args[nextIndex]
			}
			if runtime != primaryRuntime {
				return fmt.Errorf("enclaves cloud-hypervisor runtime requires --container-runtime %s to match sandbox.agent.runtime", primaryRuntime)
			}
		}
	}
	return nil
}

func validateCloudHypervisorEnclaveVersion(firewallConfig *FirewallConfig, minVersion constants.Version) error {
	if !awfVersionAtLeast(firewallConfig, minVersion) {
		effectiveVersion := string(constants.DefaultFirewallVersion)
		if firewallConfig != nil && firewallConfig.Version != "" {
			effectiveVersion = firewallConfig.Version
		}
		return fmt.Errorf("enclaves cloud-hypervisor runtime requires AWF %s or newer, but the effective version is %s; set sandbox.agent.version to %s or newer", minVersion, effectiveVersion, minVersion)
	}
	return nil
}

func cloudHypervisorEnclaveCopilotRouteConfigured(workflowData *WorkflowData) bool {
	env := make(map[string]string)
	run := workflowEngineSettings(workflowData)
	engine := run.ResolvedRuntime()
	if engine == nil && ResolveEngineID(run) == "" {
		engine = NewCopilotEngine()
	}
	if engine == nil {
		return false
	}
	if copilot, ok := engine.(*CopilotEngine); ok {
		env = copilot.buildCopilotBaseStepEnv(workflowData, copilot.ResolveLLMProvider(run), "", isCopilotBYOKMode(workflowData, true), hasCopilotRequestsWritePermission(workflowData))
	} else if resolver, ok := engine.(InferenceProviderResolver); ok && resolver.ResolveLLMProvider(run) == LLMProviderGitHub {
		env["COPILOT_GITHUB_TOKEN"] = llmProviderSecretExpression(LLMProviderGitHub, workflowData)
	}
	applyEngineAndAgentEnv(env, workflowData, enclavesLog)
	env = FilterEnvForSecrets(env, engine.GetRequiredSecretNames(run))
	// Provider routes are configured by credentials in the emitted step environment,
	// not by apiProxy.providers (pricing overlays) or a target hostname alone.
	return strings.TrimSpace(env["COPILOT_GITHUB_TOKEN"]) != "" || strings.TrimSpace(env["COPILOT_PROVIDER_API_KEY"]) != ""
}
