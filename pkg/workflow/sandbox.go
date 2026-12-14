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
	"github.com/github/gh-aw/pkg/workflow/feature/modelpolicy"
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

// SandboxConfig is the top-level sandbox configuration owned by the sandbox slice.
type SandboxConfig = sandbox.Config

// AgentRuntime represents the container runtime to use for the agent container.
type AgentRuntime = sandbox.AgentRuntime

const (
	AgentRuntimeDocker             = sandbox.AgentRuntimeDocker
	AgentRuntimeDockerSudoIptables = sandbox.AgentRuntimeDockerSudoIptables
	AgentRuntimeCloudHypervisor    = sandbox.AgentRuntimeCloudHypervisor
	AgentRuntimeNVX                = sandbox.AgentRuntimeNVX
)

// AgentSandboxConfig is the agent sandbox configuration owned by the sandbox slice.
type AgentSandboxConfig = sandbox.AgentConfig

// AgentNVXConfig contains optional overrides for AWF's NVX preview runtime defaults.
type AgentNVXConfig = sandbox.AgentNVXConfig

// AiCreditsPricingConfig holds per-token pricing rates ($/1M tokens) used as a fallback
// for models not in the AWF built-in pricing table. Maps to apiProxy.defaultAiCreditsPricing
// in the AWF config file. Required when maxAiCredits is active and the model is unrecognized.
type AiCreditsPricingConfig = modelpolicy.PricingConfig

// AgentAPIProxyTargetConfig configures a single LLM provider's API proxy target.
type AgentAPIProxyTargetConfig = sandbox.AgentAPIProxyTargetConfig

// SandboxRuntimeConfig represents the Anthropic Sandbox Runtime configuration.
type SandboxRuntimeConfig = sandbox.RuntimeConfig

// SRTNetworkConfig represents network configuration for SRT.
type SRTNetworkConfig = sandbox.SRTNetworkConfig

// SRTFilesystemConfig represents filesystem configuration for SRT.
type SRTFilesystemConfig = sandbox.SRTFilesystemConfig

// isSupportedSandboxType checks if a sandbox type is valid/supported
func isSupportedSandboxType(sandboxType SandboxType) bool {
	return sandbox.IsSupportedType(sandboxType)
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
	if sandboxConfig != nil && sandboxConfig.AgentDisabled() {
		return false
	}

	// Check if sandbox.agent is explicitly configured with a type
	if sandboxConfig != nil && sandboxConfig.Agent != nil {
		if isSupportedSandboxType(sandboxConfig.Agent.EffectiveType()) {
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
