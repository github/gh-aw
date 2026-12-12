// This file provides sandbox configuration for agentic workflows.
//
// This file handles:
//   - Sandbox type definitions (AWF, SRT)
//   - Sandbox configuration structures and parsing
//   - Sandbox runtime config generation
//
// # Validation Functions
//
// Domain-specific validation functions for sandbox configuration are located in
// sandbox_validation.go following the validation architecture pattern.
// See validation.go for the validation architecture documentation.

package workflow

import (
	"github.com/github/gh-aw/pkg/workflow/feature/sandbox"
)

// SandboxType represents the type of sandbox to use.
type SandboxType = sandbox.Type

const (
	SandboxTypeAWF     = sandbox.TypeAWF     // Uses AWF (Agent Workflow Firewall)
	SandboxTypeDefault = sandbox.TypeDefault // Alias for AWF (backward compat)
)

const (
	defaultAgentWorkspaceWritePath    = sandbox.DefaultAgentWorkspaceWritePath
	defaultAgentLogsWritePath         = sandbox.DefaultAgentLogsWritePath
	cloudHypervisorWorkspaceWritePath = sandbox.CloudHypervisorWorkspaceWritePath
	cloudHypervisorAwfHomeWritePath   = sandbox.CloudHypervisorAWFHomeWritePath
)

// SandboxConfig represents the top-level sandbox configuration compatibility
// layer on WorkflowData until downstream readers switch to WorkflowData.Slices.Sandbox.
type SandboxConfig struct {
	// New fields
	Agent *AgentSandboxConfig      `yaml:"agent,omitempty"` // Agent sandbox configuration
	MCP   *MCPGatewayRuntimeConfig `yaml:"mcp,omitempty"`   // MCP gateway configuration

	// Legacy fields (for backward compatibility)
	Type   SandboxType           `yaml:"type,omitempty"`   // Sandbox type: "default" or "sandbox-runtime"
	Config *SandboxRuntimeConfig `yaml:"config,omitempty"` // Custom SRT config (optional)
}

// AgentRuntime represents the container runtime to use for the agent container.
type AgentRuntime = sandbox.AgentRuntime

const (
	AgentRuntimeDocker             = sandbox.AgentRuntimeDocker
	AgentRuntimeDockerSudoIptables = sandbox.AgentRuntimeDockerSudoIptables
	AgentRuntimeCloudHypervisor    = sandbox.AgentRuntimeCloudHypervisor
	AgentRuntimeNVX                = sandbox.AgentRuntimeNVX
)

// AgentSandboxConfig represents the agent sandbox configuration
type AgentSandboxConfig struct {
	ID                 string                                `yaml:"id,omitempty"`                   // Agent ID: "awf" or "srt" (replaces Type in new object format)
	Type               SandboxType                           `yaml:"type,omitempty"`                 // Sandbox type: "awf" or "srt" (legacy, use ID instead)
	Version            string                                `yaml:"version,omitempty"`              // AWF version override used to install and run the matching firewall version
	ChecksumsSHA256    string                                `yaml:"checksums-sha256,omitempty"`     // Trusted digest of the AWF release's checksums.txt manifest
	EnclaveDebugPublic *bool                                 `yaml:"enclave-debug-public,omitempty"` // Opt-in public-only Docker enclave diagnostic lifecycle
	HostGitHubToken    string                                `yaml:"host-github-token,omitempty"`    // Secret expression for AWF host-only repository staging
	Platform           string                                `yaml:"platform,omitempty"`             // AWF platform.type override (github.com, ghes, ghec, ghec-self-hosted)
	Runtime            AgentRuntime                          `yaml:"runtime,omitempty"`              // Sandbox runtime profile for the agent container (see sandbox_runtime_profile.go)
	NVX                *AgentNVXConfig                       `yaml:"nvx,omitempty"`                  // Optional NVX settings; safe defaults apply when omitted
	AllowHostPorts     []int                                 `yaml:"-"`                              // Additional host TCP ports the agent may connect to (docker-sudo-iptables only).
	Disabled           bool                                  `yaml:"-"`                              // True when agent is explicitly set to false (disables firewall). This is a runtime flag, not serialized to YAML.
	Config             *SandboxRuntimeConfig                 `yaml:"config,omitempty"`               // Custom SRT config (optional)
	Command            string                                `yaml:"command,omitempty"`              // Custom command to replace AWF or SRT installation
	Args               []string                              `yaml:"args,omitempty"`                 // Additional arguments to append to the command
	Env                map[string]string                     `yaml:"env,omitempty"`                  // Environment variables to set on the step
	Mounts             []string                              `yaml:"mounts,omitempty"`               // Container mounts to add for AWF (format: "source:dest:mode")
	Memory             string                                `yaml:"memory,omitempty"`               // Memory limit for the AWF container (e.g., "4g", "8g")
	ModelFallback      *TemplatableBool                      `yaml:"model-fallback,omitempty"`       // AWF API proxy model fallback enable/disable flag (optional)
	TokenSteering      *bool                                 `yaml:"token-steering,omitempty"`       // AWF API proxy token steering enable/disable flag (optional)
	Targets            map[string]*AgentAPIProxyTargetConfig `yaml:"targets,omitempty"`              // Per-provider API proxy target overrides keyed by provider name (e.g. "openai", "anthropic")
	Images             map[string]string                     `yaml:"images,omitempty"`               // Digest-pinned AWF infrastructure images keyed by AWF image role (see sandbox_agent_images.go)
	CACert             string                                `yaml:"ca-cert,omitempty"`              // Host path to an additional CA certificate for API proxy upstream TLS verification (maps to apiProxy.caCert, AWF v0.28.10+)
}

// AgentNVXConfig contains optional overrides for AWF's NVX preview runtime defaults.
type AgentNVXConfig = sandbox.AgentNVXConfig

// AiCreditsPricingConfig holds per-token pricing rates ($/1M tokens) used as a fallback
// for models not in the AWF built-in pricing table. Maps to apiProxy.defaultAiCreditsPricing
// in the AWF config file. Required when maxAiCredits is active and the model is unrecognized.
type AiCreditsPricingConfig struct {
	// Input is the input token price per 1M tokens in dollars.
	Input float64 `yaml:"input" json:"input"`
	// Output is the output token price per 1M tokens in dollars.
	Output float64 `yaml:"output" json:"output"`
	// CachedInput is the cached-read token price per 1M tokens in dollars.
	CachedInput *float64 `yaml:"cache_read,omitempty" json:"cachedInput,omitempty"`
	// CacheWrite is the cache-write token price per 1M tokens in dollars.
	CacheWrite *float64 `yaml:"cache_write,omitempty" json:"cacheWrite,omitempty"`
	// Reasoning is the reasoning-token price per 1M tokens in dollars.
	Reasoning *float64 `yaml:"reasoning,omitempty" json:"reasoning,omitempty"`
}

// AgentAPIProxyTargetConfig configures a single LLM provider's API proxy target.
type AgentAPIProxyTargetConfig = sandbox.AgentAPIProxyTargetConfig

// SandboxRuntimeConfig represents the Anthropic Sandbox Runtime configuration.
type SandboxRuntimeConfig = sandbox.RuntimeConfig

// SRTNetworkConfig represents network configuration for SRT.
type SRTNetworkConfig = sandbox.SRTNetworkConfig

// SRTFilesystemConfig represents filesystem configuration for SRT.
type SRTFilesystemConfig = sandbox.SRTFilesystemConfig

// getAgentType returns the effective agent type from AgentSandboxConfig
// Prefers ID field (new format) over Type field (legacy)
func getAgentType(agent *AgentSandboxConfig) SandboxType {
	if agent == nil {
		return ""
	}
	// New format: use ID field if set
	if agent.ID != "" {
		return SandboxType(agent.ID)
	}
	// Legacy format: use Type field
	return agent.Type
}

// isSupportedSandboxType checks if a sandbox type is valid/supported
func isSupportedSandboxType(sandboxType SandboxType) bool {
	return sandbox.IsSupportedType(sandboxType)
}

// applySandboxDefaults delegates sandbox defaulting to the sandbox slice and
// returns the populated compatibility *SandboxConfig.
func applySandboxDefaults(sandboxConfig *SandboxConfig, engineConfig *EngineConfig) *SandboxConfig {
	var engineID string
	if engineConfig != nil {
		engineID = engineConfig.ID
	}
	return sandboxConfigFromSlice(sandboxSliceFromConfig(sandboxConfig).WithDefaults(engineID))
}

// isSandboxEnabled checks if the sandbox is enabled (either explicitly or auto-enabled)
// Returns true when:
// - sandbox.agent is explicitly set to awf
// - Firewall is auto-enabled (networkPermissions.Firewall is set and enabled)
// Returns false when:
// - sandbox.agent is false (explicitly disabled)
// - No sandbox configuration and no auto-enabled firewall
func isSandboxEnabled(sandboxConfig *SandboxConfig, networkPermissions *NetworkPermissions) bool {
	// Check if sandbox.agent is explicitly disabled
	if sandboxConfig != nil && sandboxConfig.Agent != nil && sandboxConfig.Agent.Disabled {
		return false
	}

	// Check if sandbox.agent is explicitly configured with a type
	if sandboxConfig != nil && sandboxConfig.Agent != nil {
		agentType := getAgentType(sandboxConfig.Agent)
		if isSupportedSandboxType(agentType) {
			return true
		}
	}

	// Check legacy top-level Type field (deprecated but still supported)
	if sandboxConfig != nil && isSupportedSandboxType(sandboxConfig.Type) {
		return true
	}

	// Check if firewall is auto-enabled (AWF)
	if networkPermissions != nil && networkPermissions.Firewall != nil && networkPermissions.Firewall.Enabled {
		return true
	}

	return false
}
