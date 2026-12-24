// This file contains AWF version-gated capability helpers.

package workflow

import "github.com/github/gh-aw/pkg/constants"

// awfSupportsExcludeEnv returns true when the effective AWF version supports --exclude-env
// (introduced in AWF v0.25.3).
func awfSupportsExcludeEnv(firewallConfig *FirewallConfig) bool {
	return awfVersionAtLeast(firewallConfig, constants.AWFExcludeEnvMinVersion)
}

// awfSupportsHome returns true when the effective AWF version supports --home
// (introduced in AWF v0.29.15).
func awfSupportsHome(firewallConfig *FirewallConfig) bool {
	return awfVersionAtLeast(firewallConfig, constants.AWFHomeMinVersion)
}

// awfSupportsSessionStateDir returns true when the effective AWF version supports
// --session-state-dir (introduced in AWF v0.25.15).
func awfSupportsSessionStateDir(firewallConfig *FirewallConfig) bool {
	return awfVersionAtLeast(firewallConfig, constants.AWFSessionStateDirMinVersion)
}

// awfVersionAtLeast returns true when the effective AWF version is at or above minVersion.
//
// If firewallConfig has no version set, DefaultFirewallVersion is used. "latest" always
// returns true. Non-semver strings (e.g. branch names) return false (conservative).
func awfVersionAtLeast(firewallConfig *FirewallConfig, minVersion constants.Version) bool {
	var versionStr string
	if firewallConfig != nil && firewallConfig.Version != "" {
		versionStr = firewallConfig.Version
	}
	return versionAtLeast(versionStr, string(constants.DefaultFirewallVersion), string(minVersion))
}

// awfSupportsCliProxy returns true when the effective AWF version supports --difc-proxy-host
// and --difc-proxy-ca-cert (introduced in AWF v0.25.17).
func awfSupportsCliProxy(firewallConfig *FirewallConfig) bool {
	return awfVersionAtLeast(firewallConfig, constants.AWFCliProxyMinVersion)
}

// awfSupportsAllowHostPorts returns true when the effective AWF version supports
// --allow-host-ports.
func awfSupportsAllowHostPorts(firewallConfig *FirewallConfig) bool {
	return awfVersionAtLeast(firewallConfig, constants.AWFAllowHostPortsMinVersion)
}

// awfSupportsDockerHostPathPrefix returns true when the effective AWF version supports
// --docker-host-path-prefix.
func awfSupportsDockerHostPathPrefix(firewallConfig *FirewallConfig) bool {
	return awfVersionAtLeast(firewallConfig, constants.AWFDockerHostPathPrefixMinVersion)
}

// awfSupportsTokenSteering returns true when the effective AWF version supports
// apiProxy.enableTokenSteering.
func awfSupportsTokenSteering(firewallConfig *FirewallConfig) bool {
	return awfVersionAtLeast(firewallConfig, constants.AWFTokenSteeringMinVersion)
}

// awfSupportsAgentTimeoutSteering returns true when the effective AWF version
// sends runtime steering notices from container.agentTimeout, so the compiler
// can emit agentTimeout for every container runtime.
func awfSupportsAgentTimeoutSteering(firewallConfig *FirewallConfig) bool {
	return awfVersionAtLeast(firewallConfig, constants.AWFAgentTimeoutSteeringMinVersion)
}

// awfSupportsChrootConfig returns true when the effective AWF version supports
// chroot.binariesSourcePath and chroot.identity.* in the config file (AWF v0.27.1+).
func awfSupportsChrootConfig(firewallConfig *FirewallConfig) bool {
	return awfVersionAtLeast(firewallConfig, constants.AWFChrootConfigMinVersion)
}

// awfSupportsCloudHypervisor returns true when the effective AWF version supports
// the cloud-hypervisor preview runtime and its required CLI flags.
func awfSupportsCloudHypervisor(firewallConfig *FirewallConfig) bool {
	return awfVersionAtLeast(firewallConfig, constants.AWFCloudHypervisorMinVersion)
}

// awfSupportsLegacySecurity returns true when the effective AWF version supports the
// --legacy-security flag (v0.27.32+). Older versions default to legacy mode and do not
// recognize this flag.
func awfSupportsLegacySecurity(firewallConfig *FirewallConfig) bool {
	return awfVersionAtLeast(firewallConfig, constants.AWFLegacySecurityMinVersion)
}

// awfSupportsDefaultAiCreditsPricing returns true when apiProxy.defaultAiCreditsPricing
// survives AWF config resolution and reaches the api-proxy container.
func awfSupportsDefaultAiCreditsPricing(firewallConfig *FirewallConfig) bool {
	return awfVersionAtLeast(firewallConfig, constants.AWFDefaultAiCreditsPricingMinVersion)
}

// awfSupportsAPIProxyProviders returns true when the effective AWF version supports
// apiProxy.providers in awf-config.json.
func awfSupportsAPIProxyProviders(firewallConfig *FirewallConfig) bool {
	return awfVersionAtLeast(firewallConfig, constants.AWFAPIProxyProvidersMinVersion)
}

// awfSupportsContainerImages returns true when the effective AWF version supports
// the container.images manifest in awf-config.json.
func awfSupportsContainerImages(firewallConfig *FirewallConfig) bool {
	return awfVersionAtLeast(firewallConfig, constants.AWFContainerImagesMinVersion)
}

// awfSupportsRouterImageRole returns true when the effective AWF version
// supports the "router" role in the container.images manifest.
func awfSupportsRouterImageRole(firewallConfig *FirewallConfig) bool {
	return awfVersionAtLeast(firewallConfig, constants.AWFRouterImageRoleMinVersion)
}

// awfSupportsRouterReleaseImage returns true when AWF publishes its router image
// in the versioned gh-aw-firewall registry.
func awfSupportsRouterReleaseImage(firewallConfig *FirewallConfig) bool {
	return awfVersionAtLeast(firewallConfig, constants.AWFRouterReleaseImageMinVersion)
}

// awfSupportsCloudHypervisorFilesystemAllowWrite returns true when the effective
// AWF version supports filesystem.allowWrite for the Cloud Hypervisor microVM
// runtime (gh-aw-firewall v0.28.6+; see AWFCloudHypervisorFilesystemAllowWriteMinVersion).
func awfSupportsCloudHypervisorFilesystemAllowWrite(firewallConfig *FirewallConfig) bool {
	return awfVersionAtLeast(firewallConfig, constants.AWFCloudHypervisorFilesystemAllowWriteMinVersion)
}

// awfSupportsAPIProxyCACert returns true when the effective AWF version supports
// apiProxy.caCert in awf-config.json.
func awfSupportsAPIProxyCACert(firewallConfig *FirewallConfig) bool {
	return awfVersionAtLeast(firewallConfig, constants.AWFAPIProxyCACertMinVersion)
}

// awfSupportsHostedWeb returns true when the effective AWF version supports
// apiProxy.hostedWeb in awf-config.json.
func awfSupportsHostedWeb(firewallConfig *FirewallConfig) bool {
	return awfVersionAtLeast(firewallConfig, constants.AWFHostedWebMinVersion)
}

// awfSupportsHTTPAPITargets returns true when the effective AWF version supports
// explicit http:// schemes in apiProxy target hosts.
func awfSupportsHTTPAPITargets(firewallConfig *FirewallConfig) bool {
	return awfVersionAtLeast(firewallConfig, constants.AWFHTTPAPITargetMinVersion)
}

// awfEmitsFilesystemAllowWrite reports whether the compiler may emit the
// filesystem section of awf-config.json for this workflow.
//
// Only the Cloud Hypervisor runtime enforces filesystem.allowWrite in a way that
// leaves a working agent: it stages its own virtiofs exports (see
// AWFCloudHypervisorFilesystemAllowWriteMinVersion). Docker is excluded on purpose:
//
//   - Docker narrows AWF's own writable bind mounts to read-only, which
//     includes the internal /tmp/awf-init control-plane mount nested under the
//     narrowed /tmp bind. runc then cannot create that mountpoint and the agent
//     container never starts, so any policy that does not cover /tmp is fatal.
//
// emitGeneralToolWarnings warns when a workflow declares allowWrite on a runtime
// where it is dropped, so the opt-in is never silently ignored.
func awfEmitsFilesystemAllowWrite(workflowData *EngineRun, firewallConfig *FirewallConfig) bool {
	if !isCloudHypervisorRuntime(getAgentConfig(workflowData)) {
		return false
	}
	return awfSupportsCloudHypervisorFilesystemAllowWrite(firewallConfig)
}
