package workflow

import (
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/feature/network"
)

var firewallLog = logger.New("workflow:firewall")

// FirewallConfig is an alias for network.FirewallConfig.
type FirewallConfig = network.FirewallConfig

// isFirewallDisabledBySandboxAgent checks if the firewall is disabled via sandbox.agent: false
func isFirewallDisabledBySandboxAgent(input engineInput) bool {
	workflowData := engineSettings(input)
	return workflowData != nil && workflowData.Sandbox().AgentDisabled()
}

func workflowFirewallEnabled(data *WorkflowData) bool {
	return data != nil && isFirewallEnabled(data.Sandbox, data.Network)
}

func runFirewallEnabled(run *EngineRun) bool {
	return run != nil && isFirewallEnabled(run.Sandbox(), run.Network())
}

// Engine defaults populate the network settings before this check. Here an
// explicit agent disable wins over the firewall choice, then sandbox defaults apply.
func isFirewallEnabled(sandbox SandboxConfig, net network.Config) bool {
	if sandbox.AgentDisabled() {
		firewallLog.Print("Firewall disabled via sandbox.agent: false")
		return false
	}

	// Check network.firewall configuration (deprecated)
	if net.Firewall != nil {
		enabled := net.Firewall.Enabled
		firewallLog.Printf("Firewall enabled check: %v", enabled)
		return enabled
	}

	// Check if sandbox is enabled (via sandbox.agent or legacy sandbox.type field)
	// When sandbox is enabled, the firewall is implicitly enabled
	if isSandboxEnabled(&sandbox, &net) {
		firewallLog.Print("Firewall implicitly enabled via sandbox configuration")
		return true
	}

	firewallLog.Print("Firewall not configured, returning false")
	return false
}

// Validation reads resolved workflow settings; rendering reads the selected
// role's settings. Neither needs to construct a main-agent run.
func firewallSettings(input engineInput) (SandboxConfig, network.Config) {
	switch data := input.(type) {
	case *WorkflowData:
		if data != nil {
			return data.Sandbox.Clone(), data.Network.Clone()
		}
	case *EngineRun:
		if data != nil {
			return data.Sandbox(), data.Network()
		}
	case nil:
	default:
		firewallLog.Printf("Cannot read firewall settings from unsupported input %T", input)
	}
	return SandboxConfig{}, network.Config{}
}

func getFirewallConfig(input engineInput) *FirewallConfig {
	return effectiveFirewallConfig(firewallSettings(input))
}

// sandbox.agent.version overrides only the version, never the network's
// enablement or arguments. Treat the returned settings as read-only.
func effectiveFirewallConfig(sandbox SandboxConfig, net network.Config) *FirewallConfig {
	config := net.Firewall
	agent := sandbox.Agent
	if agent == nil || agent.Version == "" {
		if config != nil && firewallLog.Enabled() {
			firewallLog.Printf("Retrieved firewall config: enabled=%v, version=%s, logLevel=%s",
				config.Enabled, config.Version, config.LogLevel)
		}
		return config
	}
	if config == nil {
		firewallLog.Printf("Using sandbox.agent.version override: %s", agent.Version)
		return &FirewallConfig{Enabled: isFirewallEnabled(sandbox, net), Version: agent.Version}
	}
	if config.Version == agent.Version {
		return config
	}
	override := *config
	override.Version = agent.Version
	if config.Version == "" {
		firewallLog.Printf("Using sandbox.agent.version %s for firewall version", agent.Version)
	} else {
		firewallLog.Printf("Overriding firewall version %s with sandbox.agent.version %s", config.Version, agent.Version)
	}
	return &override
}

// getAgentConfig returns the agent sandbox configuration from sandbox config
func getAgentConfig(input engineInput) *AgentSandboxConfig {
	if run, ok := input.(*EngineRun); ok && run != nil {
		return run.Sandbox().Agent
	}
	sandbox, _ := firewallSettings(input)
	return sandbox.Agent
}

// isCloudHypervisorRuntime returns true when the agent should run inside a Cloud
// Hypervisor microVM (preview).
func isCloudHypervisorRuntime(input engineInput) bool {
	workflowData := engineSettings(input)
	agentConfig := getAgentConfig(workflowData)
	if agentConfig == nil || agentConfig.Disabled {
		return false
	}
	return agentConfig.Runtime == AgentRuntimeCloudHypervisor
}

func isNVXRuntime(input engineInput) bool {
	workflowData := engineSettings(input)
	agentConfig := getAgentConfig(workflowData)
	if agentConfig == nil || agentConfig.Disabled {
		return false
	}
	return agentConfig.Runtime == AgentRuntimeNVX
}

// declaresIgnoredFilesystemAllowWrite returns true when a workflow declares
// sandbox.agent.config.filesystem.allow-write on a runtime where the compiler drops
// it (see awfEmitsFilesystemAllowWrite). Only explicit opt-ins are reported: the
// implicit defaults are seeded for the Cloud Hypervisor runtime alone.
func declaresIgnoredFilesystemAllowWrite(workflowData *WorkflowData) bool {
	if isCloudHypervisorRuntime(workflowData) {
		return false
	}
	agentConfig := getAgentConfig(workflowData)
	if agentConfig == nil || agentConfig.Disabled || agentConfig.Config == nil || agentConfig.Config.Filesystem == nil {
		return false
	}
	return agentConfig.Config.Filesystem.AllowWrite != nil
}

func isAWFNetworkIsolationEnabled(input engineInput) bool {
	workflowData := engineSettings(input)
	if isNVXRuntime(workflowData) {
		return true
	}
	// Threat detection and evals run a standalone AWF with no MCP sidecars, so
	// there is nothing to attach to the isolated topology.
	if workflowData != nil && (workflowRunPhase(workflowData) == runPhaseDetection || workflowRunPhase(workflowData) == runPhaseEvals) {
		return false
	}
	return isAWFAgentOnNetworkIsolationTopology(workflowData)
}

// isAWFAgentOnNetworkIsolationTopology reports whether AWF places the agent on its
// network-isolation topology, which depends only on the sandbox runtime profile.
// Unlike isAWFNetworkIsolationEnabled it does not exempt threat detection
// and evals: those runs attach no sidecars, but AWF still runs the agent on the
// isolated topology, so addresses the agent must reach (such as the LLM gateway on
// the api-proxy container) must follow it.
func isAWFAgentOnNetworkIsolationTopology(workflowData *EngineRun) bool {
	agentConfig := getAgentConfig(workflowData)
	if agentConfig == nil || agentConfig.Disabled {
		return false
	}
	if agentConfig.Runtime == AgentRuntimeNVX {
		return true
	}
	profile := resolveSandboxRuntimeProfile(agentConfig)
	return profile.NetworkIsolation && !profile.SupportsHostAccess
}

// enableFirewallByDefaultForCopilot enables firewall by default for copilot and codex engines
// when network restrictions are present but no explicit firewall configuration exists
// and no SRT sandbox is configured (SRT and AWF are mutually exclusive)
// and sandbox.agent is not explicitly set to false
//
// The firewall is enabled by default for copilot and codex UNLESS:
// - allowed contains "*" (unrestricted network access)
// - sandbox.agent is explicitly set to false
// - SRT sandbox is configured
func enableFirewallByDefaultForCopilot(engineID string, networkCfg network.Config, sandboxConfig *SandboxConfig) network.Config {
	// Only apply to copilot and codex engines
	if engineID != string(constants.CopilotEngine) && engineID != string(constants.CodexEngine) {
		return networkCfg
	}

	return enableFirewallByDefaultForEngine(engineID, networkCfg, sandboxConfig)
}

// enableFirewallByDefaultForClaude enables firewall by default for Claude engine
// when network restrictions are present but no explicit firewall configuration exists
// and sandbox.agent is not explicitly set to false
//
// The firewall is enabled by default for Claude UNLESS:
// - allowed contains "*" (unrestricted network access)
// - sandbox.agent is explicitly set to false
func enableFirewallByDefaultForClaude(engineID string, networkCfg network.Config, sandboxConfig *SandboxConfig) network.Config {
	// Only apply to claude engine
	if engineID != string(constants.ClaudeEngine) {
		return networkCfg
	}

	return enableFirewallByDefaultForEngine(engineID, networkCfg, sandboxConfig)
}

// enableFirewallByDefaultForPi enables firewall by default for Pi engine
// when network restrictions are present but no explicit firewall configuration exists
// and sandbox.agent is not explicitly set to false
//
// The firewall is enabled by default for Pi UNLESS:
// - allowed contains "*" (unrestricted network access)
// - sandbox.agent is explicitly set to false
func enableFirewallByDefaultForPi(engineID string, networkCfg network.Config, sandboxConfig *SandboxConfig) network.Config {
	// Only apply to pi engine
	if engineID != string(constants.PiEngine) {
		return networkCfg
	}

	return enableFirewallByDefaultForEngine(engineID, networkCfg, sandboxConfig)
}

// enableFirewallByDefaultForGemini enables firewall by default for Gemini engine
// when network restrictions are present but no explicit firewall configuration exists
// and sandbox.agent is not explicitly set to false
//
// The firewall is enabled by default for Gemini UNLESS:
// - allowed contains "*" (unrestricted network access)
// - sandbox.agent is explicitly set to false
func enableFirewallByDefaultForGemini(engineID string, networkCfg network.Config, sandboxConfig *SandboxConfig) network.Config {
	// Only apply to gemini engine
	if engineID != string(constants.GeminiEngine) {
		return networkCfg
	}

	return enableFirewallByDefaultForEngine(engineID, networkCfg, sandboxConfig)
}

// enableFirewallByDefaultForEngine enables firewall by default for a given engine
// when network restrictions are present but no explicit firewall configuration exists
// and no SRT sandbox is configured (SRT and AWF are mutually exclusive)
// and sandbox.agent is not explicitly set to false
//
// The firewall is enabled by default for the engine UNLESS:
// - allowed contains "*" (unrestricted network access)
// - sandbox.agent is explicitly set to false
// - SRT sandbox is configured (Copilot only)
func enableFirewallByDefaultForEngine(engineID string, networkCfg network.Config, sandboxConfig *SandboxConfig) network.Config {
	// Check if network permissions exist (zero-value config without explicit definition or defaults)
	if !networkCfg.ExplicitlyDefined && len(networkCfg.Allowed) == 0 {
		return networkCfg
	}

	// Check if sandbox.agent: false is set (disables firewall)
	// Use a minimal check here since we don't have WorkflowData
	if sandboxConfig != nil && sandboxConfig.Agent != nil && sandboxConfig.Agent.Disabled {
		firewallLog.Print("sandbox.agent: false is set, skipping AWF auto-enablement")
		return networkCfg
	}

	// Check if firewall is already configured
	if networkCfg.Firewall != nil {
		firewallLog.Print("Firewall already configured, skipping default enablement")
		return networkCfg
	}

	// Check if allowed contains "*" (unrestricted network access)
	// If it does, do NOT enable the firewall by default
	if slices.Contains(networkCfg.Allowed, "*") {
		firewallLog.Print("Wildcard '*' in allowed domains, skipping AWF auto-enablement")
		return networkCfg
	}

	// Enable firewall by default for the engine (copilot, claude, codex)
	// This applies to all cases EXCEPT when allowed = "*"
	firewallLog.Printf("Enabled firewall by default for %s engine", engineID)
	return networkCfg.WithFirewall(&FirewallConfig{
		Enabled: true,
	})
}

// getAWFImageTag returns the AWF Docker image tag to use for the --image-tag flag.
// This ensures the AWF binary pulls its matching Docker image version instead of latest.
// Returns the version from firewall config if specified, otherwise returns the default version.
// The version is returned without the 'v' prefix (e.g., "0.7.0" instead of "v0.7.0").
func getAWFImageTag(firewallConfig *FirewallConfig) string {
	var version string
	if firewallConfig != nil && firewallConfig.Version != "" {
		version = firewallConfig.Version
		firewallLog.Printf("Using custom AWF image tag: %s", version)
	} else {
		version = string(constants.DefaultFirewallVersion)
		firewallLog.Printf("Using default AWF image tag: %s", version)
	}
	// Strip the 'v' prefix if present (AWF expects version without 'v' prefix)
	return strings.TrimPrefix(version, "v")
}

// getSSLBumpArgs returns the AWF arguments for SSL Bump configuration.
// Returns arguments for --ssl-bump and --allow-urls flags if SSL Bump is enabled.
// SSL Bump enables HTTPS content inspection (v0.9.0+), allowing URL path filtering
// instead of domain-only filtering.
//
// Note: These features are specific to AWF (Agent Workflow Firewall) and do not
// apply to Sandbox Runtime (SRT) or other sandbox configurations.
func getSSLBumpArgs(firewallConfig *FirewallConfig) []string {
	if firewallConfig == nil || !firewallConfig.SSLBump {
		return nil
	}

	var args []string
	args = append(args, "--ssl-bump")
	firewallLog.Print("Added --ssl-bump for HTTPS content inspection")

	// Add allow-urls if specified (requires SSL Bump)
	if len(firewallConfig.AllowURLs) > 0 {
		allowURLs := strings.Join(firewallConfig.AllowURLs, ",")
		args = append(args, "--allow-urls", allowURLs)
		firewallLog.Printf("Added --allow-urls: %s", allowURLs)
	}

	return args
}
