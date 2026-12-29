// This file provides sandbox validation functions for agentic workflow compilation.
//
// This file contains domain-specific validation functions for sandbox configuration:
//   - validateMountsSyntax() - Validates container mount syntax
//   - validateSandboxConfig() - Validates complete sandbox configuration
//
// These validation functions are organized in a dedicated file following the validation
// architecture pattern where domain-specific validation belongs in domain validation files.
// See validation.go for the complete validation architecture documentation.

package workflow

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/actioncache"
	"github.com/github/gh-aw/pkg/workflow/actionslanguageservice"
	"github.com/github/gh-aw/pkg/workflow/feature/sandbox"
)

var sandboxValidationLog = logger.New("workflow:sandbox_validation")

var githubActionsExpressionPattern = actionslanguageservice.Pattern{}
var mcpGatewayEnvNamePattern = sandbox.MCPGatewayEnvNamePattern

// validateMountsSyntax validates that mount strings follow the correct syntax
// Expected format: "source:destination:mode" where mode is either "ro" or "rw"
func validateMountsSyntax(mounts []string) error {
	return wrapSandboxValidationError(sandbox.ValidateMounts(mounts))
}

// validateSandboxConfig validates the sandbox configuration
// Returns an error if the configuration is invalid
func validateSandboxConfig(workflowData *WorkflowData) error {
	return validateSandboxConfigWithCache(workflowEngineSettings(workflowData), nil)
}

func validateSandboxConfigWithCache(run *EngineRun, cache *actioncache.ActionCache) error { //nolint:largefunc // Existing sandbox validation remains centralized.
	if run == nil {
		return nil
	}

	sandboxConfig := run.Sandbox()
	if !sandboxConfig.Configured() {
		return nil // No sandbox config is valid
	}

	if err := validateHostGitHubTokenConfig(run); err != nil {
		return err
	}
	sidecar := hasAWFRouterSidecarWithCache(run, cache)
	if err := validateEnclaveDiagnosticsForSidecar(run, sidecar); err != nil {
		return err
	}
	if err := validateDefaultDockerEnclaveImagePinsWithCache(run, cache); err != nil {
		return err
	}

	// Check if sandbox.agent: false was specified
	// This requires the "dangerously-disable-sandbox-agent" feature to be explicitly enabled.
	if sandboxConfig.Agent != nil && sandboxConfig.Agent.Disabled {
		flag := string(constants.DangerouslyDisableSandboxAgentFeatureFlag)
		value, found := getFeatureValueCaseInsensitive(run.Features(), flag)
		enabled, isBoolean := value.(bool)
		if !found || !isBoolean || !enabled {
			return NewValidationError(
				"sandbox.agent",
				"false",
				fmt.Sprintf("disabling the agent sandbox removes a trust boundary and requires 'features.%s: true'", flag),
				fmt.Sprintf("Explicitly enable the dangerous sandbox opt-out:\n\nfeatures:\n  %s: true\nsandbox:\n  agent: false\n\nSee: %s", flag, constants.DocsSandboxURL),
			)
		}
		sandboxValidationLog.Printf("sandbox.agent: false permitted by features.%s: true", flag)

		if runEngineID(run) == string(constants.CodexEngine) &&
			NewCodexEngine().ResolveLLMProvider(run) == LLMProviderGitHub {
			return NewValidationError(
				"sandbox.agent",
				"false",
				"Codex with a copilot/* model requires the agent sandbox for BYOK inference routing",
				"Enable the agent sandbox or select a non-Copilot model.",
			)
		}
		if runEngineID(run) == string(constants.ClaudeEngine) &&
			NewClaudeEngine().ResolveLLMProvider(run) == LLMProviderGitHub {
			return NewValidationError(
				"sandbox.agent",
				"false",
				"Claude with GitHub Copilot inference requires the agent sandbox for credential-isolated routing",
				"Enable the agent sandbox or select an Anthropic-hosted model.",
			)
		}
	}

	// Validate mounts syntax if specified in agent config
	agentConfig := sandboxConfig.Agent
	if agentConfig != nil && len(agentConfig.Mounts) > 0 {
		if err := validateMountsSyntax(agentConfig.Mounts); err != nil {
			return err
		}
	}

	// Validate memory format if specified in agent config
	if agentConfig != nil && agentConfig.Memory != "" {
		if err := validateAgentMemoryLimit(agentConfig.Memory); err != nil {
			return err
		}
	}

	if agentConfig != nil && len(agentConfig.AllowHostPorts) > 0 {
		if err := validateAllowHostPorts(agentConfig.AllowHostPorts); err != nil {
			return err
		}
	}

	// Validate the digest-pinned AWF infrastructure image manifest if configured.
	if err := validateSandboxAgentImagesForSidecarWithCache(run, sidecar, cache); err != nil {
		return err
	}

	// Validate the runtime profile and the properties that depend on it.
	if err := validateSandboxRuntimeProfile(run.ServicePortExpressions(), agentConfig); err != nil {
		return err
	}
	if err := validateNVXRuntimeConfig(run, agentConfig); err != nil {
		return err
	}
	if agentConfig != nil && agentConfig.Guest != nil {
		if err := validateGuestRuntime(run, agentConfig); err != nil {
			return err
		}
	}

	// Validate cloud-hypervisor runtime compatibility
	if agentConfig != nil && agentConfig.Runtime == AgentRuntimeCloudHypervisor {
		if err := validateMicroVMRunner(run, agentConfig.Runtime); err != nil {
			return err
		}

		firewallConfig := effectiveFirewallConfig(sandboxConfig, run.Network())
		var configuredVersion string
		if firewallConfig != nil {
			configuredVersion = firewallConfig.Version
		}
		if !versionAtLeast(configuredVersion, string(constants.DefaultFirewallVersion), string(constants.AWFCloudHypervisorMinVersion)) {
			effectiveVersion := configuredVersion
			if effectiveVersion == "" {
				effectiveVersion = string(constants.DefaultFirewallVersion)
			}
			return NewValidationError(
				"sandbox.agent.runtime",
				string(AgentRuntimeCloudHypervisor),
				fmt.Sprintf("cloud-hypervisor requires AWF %s or newer", constants.AWFCloudHypervisorMinVersion),
				fmt.Sprintf("cloud-hypervisor preview support is only available in AWF %s+.\n\nThe effective AWF version is %s. Set firewall.version or sandbox.agent.version to %s or newer.", constants.AWFCloudHypervisorMinVersion, effectiveVersion, constants.AWFCloudHypervisorMinVersion),
			)
		}

		// cloud-hypervisor rejects --difc-proxy-host: the CLI proxy sidecar (awmg-cli-proxy)
		// is intentionally not attached to the isolated topology, so gh-proxy mode
		// (and integrity-reactions, which implicitly enables it) has no route to the host.
		if isCliProxyNeeded(run) {
			return NewValidationError(
				"sandbox.agent.runtime",
				string(AgentRuntimeCloudHypervisor),
				"cloud-hypervisor is incompatible with tools.github.mode: gh-proxy",
				"cloud-hypervisor does not attach the CLI proxy sidecar, and the AWF runtime rejects "+
					"--difc-proxy-host for this runtime. Remove tools.github.mode: gh-proxy and the "+
					"integrity-reactions feature, or change sandbox.agent.runtime.",
			)
		}

		sandboxValidationLog.Print("cloud-hypervisor runtime configured -- topology, AWF version, and feature compatibility checks passed")
	}

	// Validate config structure if provided (deprecated - was only for SRT)
	if err := wrapSandboxValidationError(sandbox.ValidateDeprecatedConfig(sandboxConfig.Config)); err != nil {
		return err
	}

	// Validate MCP gateway port if configured
	if sandboxConfig.MCP != nil && sandboxConfig.MCP.Port != 0 {
		if err := wrapSandboxValidationError(sandbox.ValidateMCPPort(sandboxConfig.MCP.Port)); err != nil {
			return err
		}
		sandboxValidationLog.Printf("Validated MCP gateway port: %d", sandboxConfig.MCP.Port)
		// Dynamic enclave delegation derives a private control-plane port by adding
		// enclaveDelegationControlPortOffset to this data-plane port (see
		// buildMCPGatewayContainerCommand/writeMCPGatewayExports). Reject configured
		// ports that would push the derived control port past the valid TCP range,
		// rather than silently emitting an unusable MCP_GATEWAY_DELEGATION_CONTROL_LISTEN
		// value at runtime.
		if run.Enclaves().DynamicPolicyEnabled() &&
			sandboxConfig.MCP.Port+enclaveDelegationControlPortOffset > constants.MaxNetworkPort {
			return NewConfigurationError(
				"sandbox.mcp.port",
				strconv.Itoa(sandboxConfig.MCP.Port),
				fmt.Sprintf("port must leave room for the dynamic enclave delegation control port (port+%d) within the valid TCP range (%d-%d)",
					enclaveDelegationControlPortOffset, constants.MinNetworkPort, constants.MaxNetworkPort),
				fmt.Sprintf("Choose a sandbox.mcp.port no greater than %d, or remove the custom port to use the default.",
					constants.MaxNetworkPort-enclaveDelegationControlPortOffset),
			)
		}
	}

	if sandboxConfig.MCP != nil {
		if err := wrapSandboxValidationError(sandbox.ValidateMCPGatewayEnv(sandboxConfig.MCP.Env)); err != nil {
			return err
		}
	}

	// Validate that if agent sandbox is enabled, MCP gateway is always enabled.
	// The MCP gateway is enabled when MCP servers are configured (tools that use MCP).
	// Note: Even if agent sandbox is disabled (sandbox.agent: false), the MCP gateway
	// must still be enabled. Agent sandbox and MCP gateway are now independent.
	if sandboxConfig.Agent != nil && !sandboxConfig.Agent.Disabled {
		if !hasRunMCPServers(run) {
			return NewConfigurationError(
				"sandbox",
				"enabled without MCP servers",
				"agent sandbox requires MCP servers to be configured",
				"Add MCP tools to your workflow:\n\ntools:\n  github:\n    mode: remote\n  playwright: null\n\nOr disable the agent sandbox:\nsandbox:\n  agent: false",
			)
		}
		sandboxValidationLog.Print("Agent sandbox enabled with MCP gateway - validation passed")
	}

	return nil
}

func validateGuestRuntime(run *EngineRun, agent *AgentSandboxConfig) error {
	if run.Enclaves().Enabled() {
		return NewValidationError("sandbox.agent.guest", "", "custom rootfs is incompatible with enclaves",
			"Remove enclaves or omit sandbox.agent.guest to use the bundled image.")
	}
	if runsOn := run.RunsOn(); !isEmptyRunsOnValue(runsOn) {
		labels := extractRunnerLabels(runsOn)
		_, grouped := runsOn.(map[string]any)
		if grouped || len(labels) != 1 || !isGuestRunnerLabel(labels[0]) {
			return NewValidationError("runs-on", fmt.Sprint(runsOn), "sandbox.agent.guest requires a GitHub-hosted Ubuntu x86_64 KVM runner",
				"Use runs-on: ubuntu-24.04 or omit sandbox.agent.guest.")
		}
	}
	firewall := getFirewallConfig(run)
	minVersion := constants.AWFCloudHypervisorCustomRootfsMinVersion
	if agent.Command != "" || !pinnedReleaseVersionPattern.MatchString(getAWFImageTag(firewall)) || !awfVersionAtLeast(firewall, minVersion) {
		return NewValidationError("sandbox.agent.guest", "", fmt.Sprintf("sandbox.agent.guest requires AWF %s or newer", minVersion),
			"Use the built-in AWF installer and omit the version override or select a supported release.")
	}
	return nil
}

func isGuestRunnerLabel(label string) bool {
	switch strings.ToLower(label) {
	case "ubuntu-latest", "ubuntu-24.04", "ubuntu-22.04":
		return true
	default:
		return false
	}
}

// Custom commands skip the AWF installer, so their version cannot establish
// that the self-hosted runtime controls are present.
func supportsSelfHostedMicroVM(data *EngineRun) bool {
	if agent := getAgentConfig(data); agent == nil || agent.Command != "" {
		return false
	}
	config := getFirewallConfig(data)
	return pinnedReleaseVersionPattern.MatchString(getAWFImageTag(config)) &&
		awfVersionAtLeast(config, constants.AWFSelfHostedMicroVMMinVersion)
}

func explicitlySelfHostedRunner(runsOn any) bool {
	if group, ok := runsOn.(map[string]any); ok {
		// A group may contain GitHub-hosted larger runners. Only its labels
		// can establish self-hosting before the workflow runs.
		runsOn = group["labels"]
	}
	return usesSelfHostedRunner(runsOn)
}

const microVMRunnerRequirements = "Use a dedicated Ubuntu 24.04 x86_64 host with KVM and TUN, writable cgroup v2 cpu/memory/pids controllers, non-interactive sudo, and local rootful Docker with Compose sharing the runner filesystem. Cloud Hypervisor requires Landlock; NVX requires seccomp kill_process."

func validateMicroVMRunner(data *EngineRun, runtime AgentRuntime) error {
	if isArcDindTopology(data) {
		return NewValidationError("sandbox.agent.runtime", string(runtime), string(runtime)+" is incompatible with runner.topology: arc-dind",
			"Run the agent job directly on the host without ARC DinD. "+microVMRunnerRequirements)
	}
	if data != nil && data.Container() != nil {
		return NewValidationError("container", fmt.Sprint(data.Container()), string(runtime)+" cannot run inside a containerized workflow job",
			"Remove container and run the agent job directly on the host. "+microVMRunnerRequirements)
	}
	if data != nil && explicitlySelfHostedRunner(data.RunsOn()) && !supportsSelfHostedMicroVM(data) {
		return NewValidationError("sandbox.agent.runtime", string(runtime),
			fmt.Sprintf("%s on self-hosted runners requires a concrete AWF release %s or newer", runtime, constants.AWFSelfHostedMicroVMMinVersion),
			fmt.Sprintf("Use the built-in AWF installer: omit sandbox.agent.command and set sandbox.agent.version to %s or newer. %s", constants.AWFSelfHostedMicroVMMinVersion, microVMRunnerRequirements))
	}
	return nil
}

// validateAgentMemoryLimit checks that a sandbox.agent.memory string has the correct format.
func validateAgentMemoryLimit(memory string) error {
	return wrapSandboxValidationError(sandbox.ValidateMemoryLimit(memory))
}

func validateAllowHostPorts(ports []int) error {
	return wrapSandboxValidationError(sandbox.ValidateAllowHostPorts(ports))
}

// validateSandboxRuntimeProfile validates sandbox.agent.runtime and the properties
// whose behavior depends on the selected runtime profile.
func validateSandboxRuntimeProfile(servicePorts string, agentConfig *AgentSandboxConfig) error {
	if agentConfig == nil || agentConfig.Disabled {
		return nil
	}

	if err := wrapSandboxValidationError(sandbox.ValidateAgentRuntime(agentConfig.Runtime, agentConfig.AllowHostPorts)); err != nil {
		return err
	}

	profile := resolveSandboxRuntimeProfile(agentConfig)

	// Host access (explicit host ports and automatic GitHub Actions services:
	// connectivity) requires the privileged iptables profile.
	if profile.SupportsHostAccess {
		return nil
	}

	if servicePorts != "" {
		return NewValidationError(
			"services",
			servicePorts,
			fmt.Sprintf("GitHub Actions services: with published ports require sandbox.agent.runtime: %s (current runtime: %s)", AgentRuntimeDockerSudoIptables, profile.Runtime),
			fmt.Sprintf("The agent can only reach service containers in the %s runtime profile:\n\nsandbox:\n  agent:\n    runtime: %s\n\nOr remove the port mappings from services: if the agent does not need to reach them.\n\nSee: %s", AgentRuntimeDockerSudoIptables, AgentRuntimeDockerSudoIptables, constants.DocsSandboxURL),
		)
	}

	return nil
}

func getFeatureValueCaseInsensitive(features map[string]any, flagName string) (any, bool) {
	if value, exists := features[flagName]; exists {
		return value, true
	}
	for key, value := range features {
		if strings.EqualFold(key, flagName) {
			return value, true
		}
	}
	return nil, false
}
