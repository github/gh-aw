package constants

// AWFPrivateHostSocketDirsMinVersion is the first release that verifies private host socket isolation.
const AWFPrivateHostSocketDirsMinVersion Version = "v0.29.21"

// Version represents a software version string.
// This semantic type distinguishes version strings from arbitrary strings,
// enabling future validation logic (e.g., semver parsing) and making
// version requirements explicit in function signatures.
//
// Example usage:
//
//	const DefaultCopilotVersion Version = "1.0.103"
//	func InstallTool(name string, version Version) error { ... }
type Version string

// String returns the string representation of the version
func (v Version) String() string {
	return string(v)
}

// IsValid returns true if the version is non-empty
func (v Version) IsValid() bool {
	return v != ""
}

// ModelName represents an AI model name identifier.
// This semantic type distinguishes model names from arbitrary strings,
// making model selection explicit in function signatures.
//
// Example usage:
//
//	const DefaultCopilotDetectionModel ModelName = "gpt-5-mini"
//	func ExecuteWithModel(model ModelName) error { ... }
type ModelName string

// DefaultClaudeCodeVersion is the default version of the Claude Code CLI.
const DefaultClaudeCodeVersion Version = "2.1.358"

// DefaultCopilotVersion is the default version of the GitHub Copilot CLI.
//
// When unpinning or upgrading this version, verify:
//   - MCPs are not blocked from loading (tools.mcp configuration still works end-to-end)
//   - /models does not silently fail on PATs (check that model listing works with PAT auth)
const DefaultCopilotVersion Version = "1.0.115"

// DefaultCopilotChecksumsSHA256 authenticates DefaultCopilotVersion's SHA256SUMS.txt.
// Update both constants with scripts/update-copilot-version.sh after reviewing the release pin.
// Reviewed 2026-12-02 against GitHub API metadata for mutable release asset 787228237:
// https://api.github.com/repos/github/copilot-cli/releases/assets/787228237
const DefaultCopilotChecksumsSHA256 = "ed34c70ab8194027aae48a728f80952fc10889bf4d81f21313b359acc8a8d034"

// CopilotSessionIDMinVersion is the minimum Copilot CLI version that supports
// the exact session selector injected by the model-verification harness.
const CopilotSessionIDMinVersion Version = "1.0.35"

// DefaultCopilotSDKVersion is the default version of the non-npm Copilot SDK packages.
const DefaultCopilotSDKVersion Version = "1.0.16"

// DefaultCopilotSDKNPMVersion is the default version of the @microsoft/copilot-sdk package.
const DefaultCopilotSDKNPMVersion Version = "2.0.16"

// DefaultCopilotSDKNPMCLIVersion is the CLI release paired with the npm SDK's protocol v4.
// https://github.com/microsoft/copilot-sdk/blob/v2.0.16/nodejs/src/cliVersion.ts
const DefaultCopilotSDKNPMCLIVersion Version = "1.0.129"

// DefaultCopilotSDKNPMCLIChecksumsSHA256 authenticates the paired CLI's SHA256SUMS.txt.
// Reviewed 2026-12-26 against https://api.github.com/repos/github/copilot-cli/releases/assets/901934986.
const DefaultCopilotSDKNPMCLIChecksumsSHA256 = "9c6645bbda3dee56b9d0059a654de521f7a117ec08719c84f1f6652d4ed7a6c9"

// DefaultCodexVersion is the default version of the OpenAI Codex CLI
const DefaultCodexVersion Version = "0.180.0"

// DefaultGeminiVersion is the default version of the Google Gemini CLI
const DefaultGeminiVersion Version = "0.64.0"

const DefaultAgyVersion Version = "1.3.6"

const AgyDefaultModel = "gemini-3.8-flash-medium"

// DefaultPiVersion is the default version of the Pi CLI
const DefaultPiVersion Version = "1.12.0"

// DefaultGitHubMCPServerVersion is the default version of the GitHub MCP server Docker image
const DefaultGitHubMCPServerVersion Version = "v2.4.2"

// DefaultFirewallVersion is the default version of the gh-aw-firewall (AWF) binary
//
// ⚠️  IMPORTANT: When updating this version, you must run a full rebuild and recompile twice:
//
//	make build && make recompile && make recompile
//
// The first recompile regenerates all lock files using the new version; the second recompile
// refreshes the container SHA pins that were resolved during the first pass.
const DefaultFirewallVersion Version = "v0.30.6"

// AWFOpenAIWIFMinVersion is the first AWF release whose API proxy reports
// OIDC auth_type in /reflect and correctly refreshes short-lived OpenAI WIF tokens.
const AWFOpenAIWIFMinVersion Version = "v0.29.21"

// AWFCodexDaybreakBlueUnsupportedThroughVersion is the latest known AWF
// release that does not apply the Daybreak Blue proxy opt-in.
const AWFCodexDaybreakBlueUnsupportedThroughVersion Version = "v0.29.29"

// AWFDatabricksOIDCMinVersion is the first AWF release supporting Databricks OIDC and static auth schemes.
const AWFDatabricksOIDCMinVersion Version = "v0.29.21"

// AWFClaudeAzureOIDCMinVersion is the first AWF release supporting Claude Azure OIDC routing.
const AWFClaudeAzureOIDCMinVersion Version = "v0.29.26"

// AWFDockerEnclaveSetupMinVersion includes the sealed Copilot native runtime and
// the maintained public Docker enclave diagnostic collector.
const AWFDockerEnclaveSetupMinVersion Version = "v0.29.5"

// AWFProtectedCommandOutputMinVersion supports native, isolated command output capture.
const AWFProtectedCommandOutputMinVersion Version = "v0.28.67"

// AWFFallbackModelsMinVersion is the first AWF release with ordered request-level fallback.
const AWFFallbackModelsMinVersion Version = "v0.28.31"

// DefaultRouterVersion is the legacy gh-aw model router image version used with
// AWF releases that predate the router image being published by gh-aw-firewall.
const DefaultRouterVersion Version = "0.1.3"

// AWFModelRoutingMinVersion is the first AWF version that exposes task routing
// selections through /reflect and accepts apiProxy.routing.
const AWFModelRoutingMinVersion Version = "v0.28.29"

// AWFModelRoutingFallbackMinVersion is the first AWF release that supports
// deterministic eligible-model fallback and apiProxy.routing.endpoints filtering.
const AWFModelRoutingFallbackMinVersion Version = "v0.29.21"

// AWFRoutingSupportedEffortsMinVersion is the first AWF release that accepts
// apiProxy.routing.supportedEfforts and allowNoEffort.
const AWFRoutingSupportedEffortsMinVersion Version = "v0.29.22"

// AWFAdaptiveRoutingMinVersion is the first AWF release that runs the simplified
// adaptive selector with the last_ok incumbent guard and minimal v2 summaries.
const AWFAdaptiveRoutingMinVersion Version = "v0.29.24"

// AWFSubagentModelRoutingMinVersion is the first AWF release supporting host-staged
// sub-agent startup classification (apiProxy.routing.subagentsFile) and role-aware
// router-backed POST /select-model selection.
const AWFSubagentModelRoutingMinVersion Version = "v0.29.25"

// AWFCloudHypervisorModelRoutingMinVersion is the first AWF release whose
// primary-agent model routing supports the cloud-hypervisor runtime.
const AWFCloudHypervisorModelRoutingMinVersion Version = "v0.29.12"

// AWFRoutingCandidateModelsMinVersion separates router candidates from request policy.
const AWFRoutingCandidateModelsMinVersion Version = "v0.28.33"

// AWFExcludeEnvMinVersion is the minimum AWF version that supports the --exclude-env flag.
// Workflows pinning an older AWF version must not emit --exclude-env flags or the run will fail.
const AWFExcludeEnvMinVersion Version = "v0.25.3"

// AWFHomeMinVersion is the minimum AWF version that supports the --home flag,
// which sandboxed run steps use to replace the runner home with a fresh directory.
const AWFHomeMinVersion Version = "v0.29.15"

// AWFCopilotProviderHostAllowlistMinVersion is the minimum AWF version that derives the
// Copilot API target from the runtime COPILOT_PROVIDER_BASE_URL value and adds exactly that
// host to the firewall allow-list. Older versions require the host in network.allowed.
const AWFCopilotProviderHostAllowlistMinVersion Version = "v0.25.41"

// AWFSessionStateDirMinVersion is the minimum AWF version that supports the
// --session-state-dir flag used to persist Copilot session artifacts.
const AWFSessionStateDirMinVersion Version = "v0.25.15"

// AWFCliProxyMinVersion is the minimum supported AWF version for emitting the CLI proxy flags
// (--difc-proxy-host, --difc-proxy-ca-cert). Workflows pinning an older AWF version than
// v0.25.17 must not emit CLI proxy flags or the run will fail.
const AWFCliProxyMinVersion Version = "v0.25.17"

// AWFCliProxyGHListMinVersion is the minimum AWF version whose CLI proxy supports
// `gh issue list` and `gh pr list` without misclassifying github.com as GHES.
const AWFCliProxyGHListMinVersion Version = "v0.28.13"

// AWFAllowHostPortsMinVersion is the minimum AWF version that supports the
// --allow-host-ports flag. Workflows pinning an older AWF version must not emit
// --allow-host-ports or the run will fail at startup with an unknown flag error.
const AWFAllowHostPortsMinVersion Version = "v0.25.24"

// AWFDockerHostPathPrefixMinVersion is the minimum AWF version that supports the
// --docker-host-path-prefix flag used for ARC/DinD split runner/daemon filesystems.
// Workflows pinning an older AWF version must not emit this flag.
const AWFDockerHostPathPrefixMinVersion Version = "v0.25.43"

// AWFTokenSteeringMinVersion is the minimum AWF version that supports
// apiProxy.enableTokenSteering (mapped from frontmatter firewall.token-steering).
const AWFTokenSteeringMinVersion Version = "v0.25.44"

// AWFSteeringWithoutBudgetMinVersion is the first AWF release that enables
// credit and timeout notices by default when no per-run credit budget is set.
const AWFSteeringWithoutBudgetMinVersion Version = "v0.29.12"

// AWFAgentTimeoutSteeringMinVersion is the minimum AWF version whose API proxy
// sends runtime (timeout) steering notices when container.agentTimeout is set
// (gh-aw-firewall#9790). Below this version the compiler only emits
// container.agentTimeout for the Cloud Hypervisor and NVX runtimes.
//
// v0.28.51 is the first default-version release after v0.28.50 and is the
// earliest release with the runtime steering behavior this gate protects.
const AWFAgentTimeoutSteeringMinVersion Version = "v0.28.51"

// AWFChrootConfigMinVersion is the minimum AWF version that supports
// chroot.binariesSourcePath and chroot.identity.* in the config file.
// These fields let AWF handle binary staging and identity resolution natively
// for ARC/DinD split runner/daemon filesystem topologies, removing the need
// for bootstrap actions that manually copy binaries and pre-seed /etc/passwd.
const AWFChrootConfigMinVersion Version = "v0.27.1"

// AWFArcDindMinVersion is the minimum AWF version required for runner.topology=arc-dind.
// Earlier versions have known sysroot/chroot mount-handling bugs that can prevent
// the agent container from starting in split-filesystem ARC/DinD environments.
const AWFArcDindMinVersion Version = "v0.27.20"

// AWFCloudHypervisorMinVersion is the minimum AWF version that supports the
// cloud-hypervisor preview runtime and its release assets.
const AWFCloudHypervisorMinVersion Version = "v0.28.11"

// AWFCloudHypervisorCustomRootfsMinVersion is the first AWF release supporting
// an attested custom root filesystem for the primary Cloud Hypervisor guest.
const AWFCloudHypervisorCustomRootfsMinVersion Version = "v0.30.4"

// AWFSelfHostedMicroVMMinVersion is the first AWF release supporting primary
// Cloud Hypervisor and NVX agents on self-hosted KVM runners.
const AWFSelfHostedMicroVMMinVersion Version = "v0.29.26"

// AWFNVXMinVersion is the minimum AWF release with the fail-closed NVX runtime.
const AWFNVXMinVersion Version = "v0.28.49"

// AWFEnclaveCloudHypervisorMinVersion is the minimum AWF version supporting
// the release-attested Cloud Hypervisor enclave executor preview.
const AWFEnclaveCloudHypervisorMinVersion Version = "v0.28.47"

// AWFServerEnclaveMinVersion supports the HTTP server contract including binary bodies and raw paths.
const AWFServerEnclaveMinVersion Version = "v0.29.28"

// AWFBrowserEnclaveMinVersion is the first release supporting server.browser.
const AWFBrowserEnclaveMinVersion Version = "v0.29.33"

// AWFEnclaveBackendMatchMinVersion requires matching backends and supports a VM primary with a server enclave.
const AWFEnclaveBackendMatchMinVersion Version = "v0.29.29"

// AWFCloudHypervisorPrimaryEnclaveMinVersion is the minimum AWF version supporting
// the unified Cloud Hypervisor primary and static script enclave lifecycle.
const AWFCloudHypervisorPrimaryEnclaveMinVersion Version = "v0.28.51"

// AWFLegacySecurityMinVersion is the minimum AWF version that supports the
// --legacy-security flag and unconditional API proxy (gh-aw-firewall#6207).
// Workflows pinning an older AWF version must use the old --security-mode compat behavior.
const AWFLegacySecurityMinVersion Version = "v0.27.32"

// AWFDefaultAiCreditsPricingMinVersion is the minimum AWF version where
// apiProxy.defaultAiCreditsPricing survives config resolution and reaches the
// api-proxy container as AWF_DEFAULT_AI_CREDITS_PRICING.
const AWFDefaultAiCreditsPricingMinVersion Version = "v0.27.43"

// AWFAPIProxyProvidersMinVersion is the minimum AWF version that supports
// apiProxy.providers in awf-config.json.
// Workflows pinning an older AWF version must not emit this field because older
// AWF strict config validation rejects unknown apiProxy properties.
// v0.27.43 adds apiProxy.providers to awf-config-schema.json.
const AWFAPIProxyProvidersMinVersion Version = "v0.27.43"

// AWFContainerImagesMinVersion is the minimum AWF version that supports the
// container.images manifest in awf-config.json (mapped from frontmatter
// sandbox.agent.images). Older versions reject the unknown property.
const AWFContainerImagesMinVersion Version = "v0.28.4"

// AWFRouterImageRoleMinVersion is the minimum AWF version that supports the
// "router" role in the container.images manifest. Older versions reject the
// unknown role.
const AWFRouterImageRoleMinVersion Version = "v0.28.21"

// AWFRouterReleaseImageMinVersion is the first AWF release that publishes and
// defaults the router image in the gh-aw-firewall registry.
const AWFRouterReleaseImageMinVersion Version = "v0.28.62"

// AWFFilesystemAllowWriteMinVersion is the minimum AWF version that added
// filesystem.allowWrite to the AWF config file schema.
//
// Note: schema support is not the same as usable enforcement. The Docker
// runtimes enforce the policy by narrowing AWF's own writable
// bind mounts, including its internal /tmp/awf-init control-plane mount, so any
// policy that does not cover /tmp prevents the agent container from starting.
// The compiler therefore only emits the filesystem section for the Cloud
// Hypervisor runtime; see awfEmitsFilesystemAllowWrite.
const AWFFilesystemAllowWriteMinVersion Version = "v0.28.5"

// AWFCloudHypervisorFilesystemAllowWriteMinVersion is the minimum AWF version that
// supports filesystem.allowWrite for the Cloud Hypervisor microVM runtime.
//
// This is higher than AWFFilesystemAllowWriteMinVersion because selective allowWrite
// was broken on every real (systemd) host until v0.28.6: gh-aw-firewall#7672 fixed a
// mount-propagation defect where staged overlay mounts inherited their source's
// "shared" peer group instead of being private, tripping the planner's fail-closed
// propagation assertion. Versions v0.28.5 reliably fail Cloud Hypervisor allowWrite
// on GitHub-hosted (systemd) runners, so this constant must not be lowered to
// AWFFilesystemAllowWriteMinVersion.
const AWFCloudHypervisorFilesystemAllowWriteMinVersion Version = "v0.28.6"

// AWFEnclaveGitHubIssuesMinVersion is the first AWF version whose
// config schema accepts enclaves[].agent.github.cli = "issues-read-v1".
const AWFEnclaveGitHubIssuesMinVersion Version = "v0.28.9"

// AWFEnclaveAgentToolsMinVersion is the first AWF version whose
// config schema accepts enclaves[].agent.tools.github.
const AWFEnclaveAgentToolsMinVersion Version = "v0.28.20"

// AWFEnclaveTrustedSensitivityMinVersion is the first AWF version whose
// enclave response schema permits free-form string values for trusted repositories.
const AWFEnclaveTrustedSensitivityMinVersion Version = "v0.28.14"

// AWFDynamicRepositoryEnclaveMinVersion is the first AWF version that accepts
// dynamic agent enclave repository policy envelopes and sends per-invocation
// repository admission TTLs to MCPG's github-repository-delegation-v1
// controller as seconds.
//
// v0.28.14 includes the seconds-contract AWF implementation tracked by
// gh-aw-firewall#8292.
const AWFDynamicRepositoryEnclaveMinVersion Version = "v0.28.14"

// AWFAPIProxyCACertMinVersion is the minimum AWF version that supports
// apiProxy.caCert in awf-config.json (mapped from frontmatter
// sandbox.agent.ca-cert). Older AWF versions reject the unknown property
// under strict config validation.
const AWFAPIProxyCACertMinVersion Version = "v0.28.10"

// AWFHostedWebMinVersion is the minimum AWF version that supports
// apiProxy.hostedWeb in awf-config.json.
const AWFHostedWebMinVersion Version = "v0.28.25"

// AWFHTTPAPITargetMinVersion is the minimum AWF version that supports explicit
// http:// schemes in apiProxy target hosts.
const AWFHTTPAPITargetMinVersion Version = "v0.28.13"

// CopilotNoAskUserMinVersion is the minimum Copilot CLI version that supports the --no-ask-user
// flag, which enables fully autonomous agentic runs by suppressing interactive prompts.
// Workflows using an older Copilot CLI version must not emit --no-ask-user or the run will fail.
const CopilotNoAskUserMinVersion Version = "1.0.19"

// DefaultMCPGatewayVersion is the default version of the MCP Gateway (gh-aw-mcpg) Docker image
//
// ⚠️  IMPORTANT: When updating this version, you must run a full rebuild and recompile twice:
//
//	make build && make recompile && make recompile
//
// The first recompile regenerates all lock files using the new version; the second recompile
// refreshes the container SHA pins that were resolved during the first pass.
const DefaultMCPGatewayVersion Version = "v0.6.1"

// MCPGServerEnclaveMinVersion is the gateway baseline for standalone HTTP servers.
const MCPGServerEnclaveMinVersion Version = "v0.5.20"

// MCPGAzureOIDCMinVersion is the first MCPG release supporting Azure federation.
const MCPGAzureOIDCMinVersion Version = "v0.5.12"

// MCPGIntegrityReactionsMinVersion is the minimum MCPG version that supports
// endorsement-reactions and disapproval-reactions in the allow-only policy.
const MCPGIntegrityReactionsMinVersion Version = "v0.2.18"

// MCPGEnclaveGitHubIssuesMinVersion is the first MCPG version with
// concurrent per-agent isolation for the issues-read-v1 enclave capability.
const MCPGEnclaveGitHubIssuesMinVersion Version = "v0.4.15"

// MCPGEnclaveAgentToolsMinVersion is the first MCPG version whose distinct
// enclave identity supports agent.tools.github allowlists and guard policies.
// Currently identical to MCPGEnclaveGitHubIssuesMinVersion because both
// enclave GitHub shapes share the same distinct-identity implementation;
// kept as a separate constant so the two gates can diverge independently.
const MCPGEnclaveAgentToolsMinVersion Version = "v0.4.15"

// MCPGDynamicRepositoryDelegationMinVersion is the first MCPG version that
// advertises the github-repository-delegation-v1 dynamic repository delegation
// controller required by dynamic agent enclave admission and interprets TTL
// wire values as seconds.
//
// v0.4.16 advertised the controller but rejected the strict-stdin
// "delegationControllers" config field the compiler previously emitted, never
// started the real controller, and never handed AWF a private control
// endpoint (gh-aw-mcpg#12604). That contract is fixed by gh-aw-mcpg#12605,
// released in v0.4.17, but that release still interprets TTL wire values as
// nanoseconds. v0.4.18 adds the seconds-only TTL contract, and v0.4.19 fixes
// dynamic GitHub delegation guard/write-sink compatibility so workflows with
// tools.github: false compile to runnable lock files without manual edits.
// Dynamic enclave compilation/runtime setup therefore fails closed on older
// MCPG builds that lack the compatible owner-scoped envelope, bounded dynamic
// schema admission, transactional reconciliation, persisted TTL binding,
// durability, DIFC isolation, redaction behavior, and seconds-based TTL
// interpretation.
const MCPGDynamicRepositoryDelegationMinVersion Version = "v0.4.19"

// DefaultPlaywrightCLIVersion is the default version of the @playwright/cli package.
// Used when tools.playwright is enabled.
// Keep this version outside the default 3-day npm release-age cooldown window enforced by
// generated Playwright CLI install steps. See TestDefaultPlaywrightCLIVersionOutsideCooldownWindow.
const DefaultPlaywrightCLIVersion Version = "0.1.27"

// DefaultMCPSDKVersion is the default version of the @modelcontextprotocol/sdk package
const DefaultMCPSDKVersion Version = "1.30.0"

// DefaultGitHubScriptVersion is the default version of the actions/github-script action
const DefaultGitHubScriptVersion Version = "v9"

// GhSkillsMinVersion is the minimum gh CLI version required for frontmatter skill support
// (installing gh extensions via `gh extension install`). Workflows that install frontmatter
// skills must have at least this version of gh installed before running skill install steps.
const GhSkillsMinVersion Version = "2.90.0"

// DefaultBunVersion is the default version of Bun for runtime setup
const DefaultBunVersion Version = "1.1"

// DefaultNodeVersion is the default version of Node.js for runtime setup
const DefaultNodeVersion Version = "24"

// DefaultPythonVersion is the default version of Python for runtime setup
const DefaultPythonVersion Version = "3.12"

// DefaultRubyVersion is the default version of Ruby for runtime setup
const DefaultRubyVersion Version = "3.3"

// DefaultDotNetVersion is the default version of .NET for runtime setup
const DefaultDotNetVersion Version = "8.0"

// DefaultJavaVersion is the default version of Java for runtime setup
const DefaultJavaVersion Version = "21"

// DefaultElixirVersion is the default version of Elixir for runtime setup
const DefaultElixirVersion Version = "1.17"

// DefaultGoVersion is the default version of Go for runtime setup
const DefaultGoVersion Version = "1.27.5"

// DefaultHaskellVersion is the default version of GHC for runtime setup
const DefaultHaskellVersion Version = "9.10"

// DefaultDenoVersion is the default version of Deno for runtime setup
const DefaultDenoVersion Version = "2.x"
