// This file builds the AWF configuration file JSON from workflow data.
// See awf_config.go for the config file types, awf_config_schema.go for schema
// validation, and awf_config_policy.go for model policy and domain resolution.

package workflow

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/jsonutil"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/compilerenv"
)

var awfConfigLog = logger.New("workflow:awf_config")

// BuildAWFConfigJSON generates a compact JSON config file for AWF from the provided
// command configuration. The JSON is single-line (no indentation) for safe embedding
// in a shell printf command.
//
// The caller is responsible for writing the returned JSON to disk at the path expected
// by the AWF --config flag. See BuildAWFCommand for how this is wired together.
func BuildAWFConfigJSON(config AWFCommandConfig) (string, error) { //nolint:largefunc // Assembles the full AWF config by section.
	awfConfigLog.Printf("Building AWF config JSON: engine=%s, allowed_domains=%q", config.EngineName, config.AllowedDomains)

	// Resolve firewall config once — used for both the schema URL and the container image tag.
	firewallConfig := getFirewallConfig(config.WorkflowData)
	if err := validateHostGitHubTokenConfig(config.WorkflowData); err != nil {
		return "", err
	}
	if err := validateDefaultDockerEnclaveImagePins(config.WorkflowData); err != nil {
		return "", err
	}
	if err := validateModelRouting(config.WorkflowData, config.EngineName); err != nil {
		return "", err
	}
	if err := validateEngineFallbackModels(config.WorkflowData); err != nil {
		return "", err
	}

	awfConfig := AWFConfigFile{
		Schema: buildAWFConfigSchemaURL(firewallConfig),
	}
	if isModelRoutingEnabled(config.WorkflowData) {
		awfConfig.Experimental = &AWFExperimentalConfig{ModelRouting: true}
	}
	if config.WorkflowData != nil {
		awfConfig.Enclaves = buildAWFEnclavesConfig(config.WorkflowData.Enclaves)
		if err := validateEnclaveDiagnostics(config.WorkflowData); err != nil {
			return "", err
		}
		if len(awfConfig.Enclaves) > 0 && awfVersionAtLeast(firewallConfig, constants.AWFDockerEnclaveSetupMinVersion) {
			enabled := enclaveDiagnosticsEnabled(config.WorkflowData)
			awfConfig.EnclaveDebugPublic = &enabled
		}
	}

	// ── Runner section ──────────────────────────────────────────────────────
	if topology := getRunnerTopology(config.WorkflowData); topology != "" {
		awfConfig.Runner = &AWFRunnerConfig{Topology: string(topology)}
		awfConfigLog.Printf("Runner section: topology=%s", topology)
	}

	// ── Network section ──────────────────────────────────────────────────────
	if config.AllowedDomains != "" || (config.WorkflowData != nil && config.WorkflowData.NetworkPermissions != nil && config.WorkflowData.NetworkPermissions.ExplicitlyDefined) {
		allowList := buildAWFAllowDomains(splitDomainList(config.AllowedDomains))
		awfConfig.Network = &AWFNetworkConfig{
			AllowDomains: allowList,
		}
		awfConfigLog.Printf("Network section: %d allowed domains", len(allowList))
	}
	// Blocked domains (if configured in the workflow)
	if config.WorkflowData != nil {
		blockedDomainsStr := formatBlockedDomains(config.WorkflowData.NetworkPermissions)
		if blockedDomainsStr != "" {
			if awfConfig.Network == nil {
				awfConfig.Network = &AWFNetworkConfig{}
			}
			blockList := splitDomainList(blockedDomainsStr)
			awfConfig.Network.BlockDomains = blockList
			awfConfigLog.Printf("Network section: %d blocked domains", len(blockList))
		}
	}

	if isAWFNetworkIsolationEnabled(config.WorkflowData) {
		if awfConfig.Network == nil {
			awfConfig.Network = &AWFNetworkConfig{}
		}
		awfConfig.Network.Isolation = true
		awfConfig.Network.TopologyAttach = buildAWFTopologyAttachList(config.WorkflowData)
		awfConfigLog.Printf("Network section: isolation enabled with %d topology attachments", len(awfConfig.Network.TopologyAttach))
	}

	// ── Filesystem section ───────────────────────────────────────────────────
	if config.WorkflowData != nil && config.WorkflowData.codexDetectorAWFSandbox {
		awfConfig.Filesystem = &AWFFilesystemConfig{AllowWrite: []string{detectorCandidateDir}}
	} else if config.WorkflowData != nil &&
		config.WorkflowData.SandboxConfig != nil &&
		config.WorkflowData.SandboxConfig.Agent != nil &&
		config.WorkflowData.SandboxConfig.Agent.Config != nil &&
		config.WorkflowData.SandboxConfig.Agent.Config.Filesystem != nil &&
		config.WorkflowData.SandboxConfig.Agent.Config.Filesystem.AllowWrite != nil {
		allowWrite := config.WorkflowData.SandboxConfig.Agent.Config.Filesystem.AllowWrite
		if awfEmitsFilesystemAllowWrite(config.WorkflowData, firewallConfig) {
			awfConfig.Filesystem = &AWFFilesystemConfig{AllowWrite: allowWrite}
			awfConfigLog.Printf("Filesystem section: %d writable path(s)", len(allowWrite))
		} else if isCloudHypervisorRuntime(config.WorkflowData) {
			awfConfigLog.Printf("Skipping filesystem.allowWrite: AWF version %q requires at least %s for the cloud-hypervisor runtime",
				getAWFImageTag(firewallConfig), constants.AWFCloudHypervisorFilesystemAllowWriteMinVersion)
		} else {
			awfConfigLog.Print("Skipping filesystem.allowWrite: only the cloud-hypervisor runtime enforces it without breaking the agent container")
		}
	}

	if platformType := extractPlatformType(config.WorkflowData); platformType != "" {
		awfConfig.Platform = &AWFPlatformConfig{Type: platformType}
		awfConfigLog.Printf("Platform section: type=%s", platformType)
	}

	// ── API proxy section ─────────────────────────────────────────────────────
	// maxAICredits is taken from frontmatter/imports only; when unset (0) the
	// runtime value is resolved from vars.GH_AW_DEFAULT_MAX_AI_CREDITS via a
	// GitHub Actions expression injected directly into the JSON string in
	// BuildAWFCommand (see injectMaxAICreditsExpression in awf_helpers.go).
	maxAICredits := int64(0)
	maxRuns := constants.DefaultMaxRuns
	// GetMaxTurnCacheMisses handles nil receiver and env-var fallback, so pre-init
	// via the nil receiver avoids a redundant os.Getenv when EngineConfig is set.
	maxTurnCacheMisses := (*EngineConfig)(nil).GetMaxTurnCacheMisses()
	if config.WorkflowData != nil && config.WorkflowData.EngineConfig != nil {
		if config.WorkflowData.EngineConfig.MaxAICredits != 0 {
			maxAICredits = config.WorkflowData.EngineConfig.MaxAICredits
		}
		maxRuns = config.WorkflowData.EngineConfig.GetMaxRuns()
		maxTurnCacheMisses = config.WorkflowData.EngineConfig.GetMaxTurnCacheMisses()
	}

	// Token steering (AWF budget notices) is enabled by default. Setting
	// max-ai-credits to a negative value (-1) omits that budget and the
	// enableTokenSteering setting from the AWF config; AWF releases after v0.29.11
	// turn notices on by default, so only sandbox.agent.token-steering: false
	// turns them off. When maxAICredits is 0 (runtime default), token steering
	// stays enabled here.
	enableTokenSteering := maxAICredits >= 0
	if config.WorkflowData != nil && config.WorkflowData.SandboxConfig != nil && config.WorkflowData.SandboxConfig.Agent != nil && config.WorkflowData.SandboxConfig.Agent.TokenSteering != nil {
		enableTokenSteering = *config.WorkflowData.SandboxConfig.Agent.TokenSteering
	}
	tokenSteeringDisabledByBudget := maxAICredits < 0
	if tokenSteeringDisabledByBudget {
		// Negative signals "disabled" — omit the budget from the AWF config.
		maxAICredits = 0
	}
	var tokenSteeringEnabled *bool
	if awfSupportsTokenSteering(firewallConfig) && (enableTokenSteering || tokenSteeringDisabledByBudget || (config.WorkflowData != nil && config.WorkflowData.SandboxConfig != nil && config.WorkflowData.SandboxConfig.Agent != nil && config.WorkflowData.SandboxConfig.Agent.TokenSteering != nil)) {
		tokenSteeringEnabled = &enableTokenSteering
	}

	apiProxy := &AWFAPIProxyConfig{
		Enabled:             true,
		FallbackModels:      nativeAWFFallbackModels(config.WorkflowData),
		MaxRuns:             maxRuns,
		MaxTurnCacheMisses:  maxTurnCacheMisses,
		MaxAICredits:        maxAICredits,
		EnableTokenSteering: tokenSteeringEnabled,
	}
	if isModelRoutingEnabled(config.WorkflowData) {
		routing := config.WorkflowData.EngineConfig.ModelRouting
		var endpoints []string
		if apiProxySupportsRoutingEndpoints(config.WorkflowData) {
			endpoints = modelRoutingEngineEndpointsForWorkflow(config.EngineName, config.WorkflowData)
		}
		var supportedEfforts []string
		if apiProxySupportsRoutingEfforts(config.WorkflowData) {
			supportedEfforts = modelRoutingEngineSupportedEffortsForWorkflow(config.EngineName, config.WorkflowData)
		}
		var adaptiveSummaryFile string
		if shouldEmitRoutingLearningSummaryFile(config.WorkflowData) {
			adaptiveSummaryFile = awfRoutingLearningSummaryRuntimePathExpr
		}
		apiProxy.Routing = &AWFModelRoutingConfig{
			Provider:            modelRoutingNativeProvider(config.EngineName, config.WorkflowData),
			Objective:           AWFModelRoutingObjective{Goal: routing.Goal, Mode: routing.Mode},
			Task:                AWFModelRoutingTask{ConversationFile: modelRoutingConversationFile},
			Endpoints:           endpoints,
			SupportedEfforts:    supportedEfforts,
			AdaptiveSummaryFile: adaptiveSummaryFile,
		}
	}
	if hostedWeb := buildHostedWebConfig(config.EngineName, config.EngineRuntimeID, config.WorkflowData, firewallConfig); hostedWeb != nil {
		apiProxy.HostedWeb = hostedWeb
		awfConfigLog.Printf("API proxy: hosted web policy configured for %s", config.EngineName)
	}

	if !enableTokenSteering {
		awfConfigLog.Print("Disabling apiProxy.enableTokenSteering")
	} else if !awfSupportsTokenSteering(firewallConfig) {
		awfConfigLog.Printf("Skipping apiProxy.enableTokenSteering: AWF version %q requires at least %s", getAWFImageTag(firewallConfig), constants.AWFTokenSteeringMinVersion)
	}

	if usesConnectorInference(config.WorkflowData) || (config.WorkflowData != nil && config.WorkflowData.EngineConfig != nil && len(config.WorkflowData.EngineConfig.FallbackModels) > 0) {
		// An exact connector grant or explicit chain must not silently insert a catalog-selected model.
		disabled := TemplatableBool("false")
		apiProxy.ModelFallback = &AWFModelFallbackConfig{Enabled: &disabled}
	} else if mf := extractModelFallback(config.WorkflowData); mf != nil {
		apiProxy.ModelFallback = mf
		enabledDisplay := "<unset>"
		if mf.Enabled != nil {
			enabledDisplay = mf.Enabled.String()
		}
		awfConfigLog.Printf("API proxy: modelFallback configured: enabled=%s", enabledDisplay)
	} else if hasCustomLLMAPITarget(config.WorkflowData) {
		// Custom OpenAI/Anthropic-compatible providers (e.g. OpenRouter, internal LLM
		// routers, Azure OpenAI) expose model identifiers that are absent from the
		// built-in AWF model catalog. Letting AWF rewrite the requested model then
		// yields HTTP 404 model_not_found upstream, so pass the configured model
		// through verbatim unless the workflow explicitly opts back in.
		disabled := TemplatableBool("false")
		apiProxy.ModelFallback = &AWFModelFallbackConfig{Enabled: &disabled}
		awfConfigLog.Print("API proxy: modelFallback disabled by default: custom LLM API target configured")
	}

	if pricing := extractDefaultAiCreditsPricing(config.WorkflowData); pricing != nil {
		apiProxy.DefaultAiCreditsPricing = pricing
		awfConfigLog.Printf("API proxy: defaultAiCreditsPricing configured: input=%g, output=%g", pricing.Input, pricing.Output)
	}

	targets := map[string]*AWFAPITargetConfig{}

	openaiTarget := extractAPIProxyTargetHost(config.WorkflowData, "OPENAI_BASE_URL", firewallConfig)
	codexOpenAITarget := config.EngineName == "codex" && NewCodexEngine().ResolveLLMProvider(config.WorkflowData) == LLMProviderOpenAI
	if codexOpenAITarget && config.WorkflowData != nil && config.WorkflowData.EngineConfig != nil && config.WorkflowData.EngineConfig.APITarget != "" {
		openaiTarget = config.WorkflowData.EngineConfig.APITarget
	}
	if openaiTarget != "" {
		targets["openai"] = &AWFAPITargetConfig{Host: openaiTarget}
		awfConfigLog.Printf("API proxy: custom openai target=%s", openaiTarget)
	}
	if anthropicTarget := extractAPIProxyTargetHost(config.WorkflowData, "ANTHROPIC_BASE_URL", firewallConfig); anthropicTarget != "" {
		targets["anthropic"] = &AWFAPITargetConfig{Host: anthropicTarget}
		awfConfigLog.Printf("API proxy: custom anthropic target=%s", anthropicTarget)
	}

	// Apply authHeader overrides from sandbox.agent.targets frontmatter.
	// These are independent of the host/env-var settings: authHeader can be set
	// even when no custom host is configured.
	for _, provider := range []string{"openai", "anthropic"} {
		authHeader := extractAPITargetAuthHeader(config.WorkflowData, provider)
		target := extractAPITargetConfig(config.WorkflowData, provider)
		authScheme := ""
		if target != nil {
			authScheme = target.AuthScheme
		}
		if authHeader == "" && authScheme == "" {
			continue
		}
		if existing, ok := targets[provider]; ok {
			existing.AuthHeader = authHeader
			existing.AuthScheme = authScheme
		} else {
			targets[provider] = &AWFAPITargetConfig{AuthHeader: authHeader, AuthScheme: authScheme}
		}
		awfConfigLog.Printf("API proxy: custom %s authHeader=%s", provider, authHeader)
	}
	copilotTarget := resolveCopilotAPITarget(config.WorkflowData, awfSupportsHTTPAPITargets(firewallConfig))
	if codexOpenAITarget && config.WorkflowData != nil && config.WorkflowData.EngineConfig != nil && config.WorkflowData.EngineConfig.APITarget != "" {
		copilotTarget = ""
	}
	if copilotTarget != "" {
		targets["copilot"] = &AWFAPITargetConfig{Host: copilotTarget}
		awfConfigLog.Printf("API proxy: custom copilot target=%s", copilotTarget)
	}

	// Apply BYOK supplemental fields from sandbox.agent.targets.copilot frontmatter.
	// extraHeaders, extraBodyFields, and sessionId are Copilot-specific and map to
	// AWF_BYOK_EXTRA_HEADERS, AWF_BYOK_EXTRA_BODY_FIELDS, and AWF_PROVIDER_SESSION_ID.
	if copilotFrontmatter := extractCopilotTargetConfig(config.WorkflowData); copilotFrontmatter != nil {
		existing, ok := targets["copilot"]
		if !ok {
			existing = &AWFAPITargetConfig{}
			targets["copilot"] = existing
		}
		if copilotFrontmatter.AuthHeader != "" {
			existing.AuthHeader = copilotFrontmatter.AuthHeader
			awfConfigLog.Printf("API proxy: copilot authHeader=%s", copilotFrontmatter.AuthHeader)
		}
		if len(copilotFrontmatter.ExtraHeaders) > 0 {
			existing.ExtraHeaders = copilotFrontmatter.ExtraHeaders
			awfConfigLog.Printf("API proxy: copilot extraHeaders configured (%d header(s))", len(copilotFrontmatter.ExtraHeaders))
		}
		if len(copilotFrontmatter.ExtraBodyFields) > 0 {
			existing.ExtraBodyFields = copilotFrontmatter.ExtraBodyFields
			awfConfigLog.Printf("API proxy: copilot extraBodyFields configured (%d field(s))", len(copilotFrontmatter.ExtraBodyFields))
		}
		if copilotFrontmatter.SessionId != "" {
			existing.SessionId = copilotFrontmatter.SessionId
			awfConfigLog.Printf("API proxy: copilot sessionId configured")
		}
	}
	geminiTarget := extractAPIProxyTargetHost(config.WorkflowData, "GEMINI_API_BASE_URL", firewallConfig)
	if geminiTarget == "" {
		geminiTarget = GetGeminiAPITarget(config.WorkflowData, config.EngineName)
	}
	if geminiTarget != "" {
		awfConfigLog.Printf("API proxy: custom gemini target=%s", geminiTarget)
		targets["gemini"] = &AWFAPITargetConfig{Host: geminiTarget}
	}

	if len(targets) > 0 {
		apiProxy.Targets = targets
		awfConfigLog.Printf("API proxy: %d custom targets configured", len(targets))
	}

	if providers := extractModelCostProviders(config.WorkflowData); len(providers) > 0 {
		if awfSupportsAPIProxyProviders(firewallConfig) {
			apiProxy.Providers = providers
			awfConfigLog.Printf("API proxy: %d model-cost provider override(s) configured", len(providers))
		} else {
			awfConfigLog.Printf("Skipping apiProxy.providers: AWF version %q requires at least %s", getAWFImageTag(firewallConfig), constants.AWFAPIProxyProvidersMinVersion)
		}
	}

	// ── Models section (nested under apiProxy per AWF config schema) ──────────
	// Keep engine.model-catalog: false self-contained on gh-aw by omitting apiProxy.models.
	if config.WorkflowData != nil && len(config.WorkflowData.ModelMappings) > 0 &&
		(config.WorkflowData.EngineConfig == nil || !config.WorkflowData.EngineConfig.ModelCatalogDisabled) {
		apiProxy.Models = config.WorkflowData.ModelMappings
		awfConfigLog.Printf("Models section: %d alias entries", len(config.WorkflowData.ModelMappings))
	}
	allowedModels, disallowedModels := resolveModelPolicyForAWFConfig(config.WorkflowData)
	if isModelRoutingEnabled(config.WorkflowData) {
		candidates, err := modelRoutingAWFCandidates(config.WorkflowData, config.EngineName, allowedModels, disallowedModels)
		if err != nil {
			return "", err
		}
		if apiProxySupportsRoutingCandidateModels(config.WorkflowData) {
			// The model policy alone is the request policy; candidates only limit the router's pick.
			apiProxy.Routing.CandidateModels = candidates
		} else {
			// AWF before v0.28.33 has no routing.candidateModels: the allow list is the router's pool.
			allowedModels = candidates
		}
	}
	if len(allowedModels) > 0 {
		apiProxy.AllowedModels = allowedModels
		awfConfigLog.Printf("Models policy: %d allowed model pattern(s)", len(allowedModels))
	}
	if len(disallowedModels) > 0 {
		apiProxy.DisallowedModels = disallowedModels
		awfConfigLog.Printf("Models policy: %d disallowed model pattern(s)", len(disallowedModels))
	}

	if caCert := extractAPIProxyCACert(config.WorkflowData); caCert != "" {
		if awfSupportsAPIProxyCACert(firewallConfig) {
			apiProxy.CACert = caCert
			awfConfigLog.Printf("API proxy: caCert configured")
		} else {
			awfConfigLog.Printf("Skipping apiProxy.caCert: AWF version %q requires at least %s", getAWFImageTag(firewallConfig), constants.AWFAPIProxyCACertMinVersion)
		}
	}

	awfConfig.APIProxy = apiProxy

	// ── Container section ─────────────────────────────────────────────────────
	awfImageTag, containerImages := resolveAWFContainerImages(config.WorkflowData, firewallConfig)
	agentTimeout := resolveAWFAgentTimeoutMinutes(config.WorkflowData, firewallConfig)
	if awfImageTag != "" || isArcDindTopology(config.WorkflowData) || agentTimeout > 0 || len(containerImages) > 0 || isNVXRuntime(config.WorkflowData) {
		container := &AWFContainerConfig{
			ImageTag:     awfImageTag,
			AgentTimeout: agentTimeout,
			Images:       containerImages,
		}
		if isNVXRuntime(config.WorkflowData) {
			nvx := effectiveNVXConfig(getAgentConfig(config.WorkflowData).NVX)
			container.ContainerRuntime = string(AgentRuntimeNVX)
			container.ContainerWorkDir = nvx.ContainerWorkDir
		}
		// NOTE: dockerHostPathPrefix is intentionally NOT set for arc-dind topology.
		// With sysroot-stage active, the Docker daemon can access all needed paths:
		//  - Workspace & RUNNER_TEMP: on the shared work volume (/home/runner/_work/)
		//  - System binaries: provided by the sysroot named volume (not bind mounts)
		//  - Kernel VFS (/dev, /sys): daemon's own kernel
		// Setting a prefix would incorrectly translate the workspace mount source to
		// a non-existent path (e.g. /prefix/home/runner/_work/repo → empty dir),
		// causing the agent to see an empty workspace. See gh-aw#34896.
		awfConfig.Container = container
		if awfImageTag != "" {
			awfConfigLog.Printf("Container section: image_tag=%s", awfImageTag)
		}
		if agentTimeout > 0 {
			awfConfigLog.Printf("Container section: agentTimeout=%d", agentTimeout)
		}
		if len(containerImages) > 0 {
			awfConfigLog.Printf("Container section: custom image manifest with %d role(s)", len(containerImages))
		}
	}

	if isCloudHypervisorRuntime(config.WorkflowData) {
		awfConfig.CloudHypervisor = buildAWFCloudHypervisorConfig()
	} else if isNVXRuntime(config.WorkflowData) {
		agentConfig := getAgentConfig(config.WorkflowData)
		awfConfig.NVX = buildAWFNVXConfig(agentConfig.NVX)
	} else if hasCloudHypervisorEnclaves(config.WorkflowData) {
		if awfConfig.Container == nil {
			awfConfig.Container = &AWFContainerConfig{}
		}
		awfConfig.Container.ContainerRuntime = "docker"
		awfConfig.CloudHypervisor = &AWFCloudHypervisorConfig{
			PreviewEnabled:             true,
			MountPolicy:                "workspace-only",
			CloudHypervisorBinary:      "${GH_AW_CLOUD_HYPERVISOR_BINARY}",
			KernelPath:                 "${GH_AW_CLOUD_HYPERVISOR_KERNEL}",
			RootfsPath:                 "${GH_AW_CLOUD_HYPERVISOR_ROOTFS}",
			SupervisorPath:             "${GH_AW_CLOUD_HYPERVISOR_SUPERVISOR}",
			ArtifactManifestPath:       "${GH_AW_CLOUD_HYPERVISOR_ARTIFACT_MANIFEST}",
			ArtifactManifestBundlePath: "${GH_AW_CLOUD_HYPERVISOR_ARTIFACT_MANIFEST_BUNDLE}",
			ArtifactReleaseTag:         "${GH_AW_CLOUD_HYPERVISOR_ARTIFACT_RELEASE_TAG}",
		}
	}

	// ── Logging section ──────────────────────────────────────────────────────
	// Logging paths are set in config. For ARC/DinD, the config file is written at runtime,
	// so ${RUNNER_TEMP} can be preserved for shell expansion before AWF reads the JSON.
	awfConfig.Logging = &AWFLoggingConfig{
		ProxyLogsDir: string(constants.AWFProxyLogsDir),
		AuditDir:     string(constants.AWFAuditDir),
	}

	if isArcDindTopology(config.WorkflowData) {
		awfConfig.Logging.ProxyLogsDir = awfArcDindProxyLogsDirExpr
		awfConfig.Logging.AuditDir = awfArcDindAuditDirExpr
	}
	awfConfigLog.Printf("Logging section: proxyLogsDir=%s, auditDir=%s", awfConfig.Logging.ProxyLogsDir, awfConfig.Logging.AuditDir)

	return marshalAWFConfigJSON(&awfConfig, config.WorkflowData)
}

// buildAWFAllowDomains normalizes an allow list for network.allowDomains. An empty
// list is kept as [] so that AWF blocks all egress.
func buildAWFAllowDomains(domains []string) []string {
	// AWF's domain validator rejects the IPv6 loopback literal.
	allowList := slices.DeleteFunc(slices.Clone(domains), func(domain string) bool {
		return domain == "::1"
	})
	if len(allowList) == 0 {
		return []string{}
	}
	return allowList
}

// resolveAWFContainerImages returns the container image tag (with pinned digests)
// and the custom image manifest for the AWF container section.
func resolveAWFContainerImages(workflowData *WorkflowData, firewallConfig *FirewallConfig) (string, map[string]string) {
	// A custom image manifest (sandbox.agent.images) is a closed set of digest-pinned
	// references. AWF rejects it alongside imageTag, which would select a different
	// effective image, so the compiler-owned tag is suppressed when it is configured.
	containerImages := getSandboxAgentImages(workflowData)
	if len(containerImages) > 0 {
		return "", containerImages
	}
	return buildAWFImageTagWithDigests(getAWFImageTag(firewallConfig), workflowData), nil
}

// marshalAWFConfigJSON serializes an AWF config as compact JSON and, when the
// compiler validates AWF configs, checks it against the embedded schema.
func marshalAWFConfigJSON(awfConfig *AWFConfigFile, workflowData *WorkflowData) (string, error) {
	jsonStr, err := jsonutil.MarshalCompactNoHTMLEscape(awfConfig)
	if err != nil {
		return "", fmt.Errorf("invalid AWF config values: expected generated output to be JSON-serializable; encountered serialization error: %w. This indicates a compiler bug; please report it", err)
	}

	awfConfigLog.Printf("AWF config JSON generated: %d bytes", len(jsonStr))

	if workflowData != nil && workflowData.ValidateAWFConfig {
		if err := validateAWFConfigJSON(jsonStr); err != nil {
			return "", fmt.Errorf("invalid generated AWF config: expected awf-config JSON to satisfy the embedded schema; review the referenced field path and fix that workflow/frontmatter value: %w", err)
		}
	}

	return jsonStr, nil
}

func buildHostedWebConfig(engineName, engineRuntimeID string, workflowData *WorkflowData, firewallConfig *FirewallConfig) *AWFHostedWebConfig {
	if workflowData == nil || workflowData.NetworkPermissions == nil {
		return nil
	}
	runtimeID := hostedWebRuntimeID(engineName, engineRuntimeID)
	if runtimeID != "claude" && runtimeID != "codex" {
		return nil
	}
	if !awfSupportsHostedWeb(firewallConfig) {
		awfConfigLog.Printf("Skipping apiProxy.hostedWeb: AWF version %q requires at least %s", getAWFImageTag(firewallConfig), constants.AWFHostedWebMinVersion)
		return nil
	}

	policy := workflowData.NetworkPermissions.HostedWeb
	if policy == nil {
		if !workflowData.NetworkPermissions.ExplicitlyDefined {
			return nil
		}
		policy = &HostedWebPolicy{}
	}

	awfPolicy := &AWFHostedWebPolicy{
		Enabled:        policy.Enabled,
		AllowedDomains: policy.Allowed,
		BlockedDomains: policy.Blocked,
		MaxUses:        policy.MaxUses,
	}
	switch runtimeID {
	case "claude":
		return &AWFHostedWebConfig{Claude: awfPolicy}
	case "codex":
		return &AWFHostedWebConfig{Codex: awfPolicy}
	default:
		return nil
	}
}

func buildAWFCloudHypervisorConfig() *AWFCloudHypervisorConfig {
	return &AWFCloudHypervisorConfig{
		PreviewEnabled: true,
		MountPolicy:    "workspace-and-tool-cache",
		VCPUCount:      constants.DefaultCloudHypervisorVCPUs,
		MemoryMiB:      constants.DefaultCloudHypervisorMemoryMiB,
	}
}

// resolveAWFAgentTimeoutMinutes returns the container.agentTimeout value to emit,
// or 0 to omit it. Cloud Hypervisor and NVX always receive it. Other runtimes
// receive it only when the AWF version sends runtime steering notices, because
// AWF starts its runtime clock (and therefore its timeout notices) only when
// agentTimeout is set.
func resolveAWFAgentTimeoutMinutes(workflowData *WorkflowData, firewallConfig *FirewallConfig) int {
	if isCloudHypervisorRuntime(workflowData) || isNVXRuntime(workflowData) {
		return resolveAWFContainerAgentTimeoutMinutes(workflowData)
	}
	if !awfSupportsAgentTimeoutSteering(firewallConfig) {
		awfConfigLog.Printf("Skipping container.agentTimeout: AWF version %q requires at least %s", getAWFImageTag(firewallConfig), constants.AWFAgentTimeoutSteeringMinVersion)
		return 0
	}
	minutes := resolveAWFContainerAgentTimeoutMinutes(workflowData)
	if minutes <= 0 {
		return 0
	}
	// AWF stops the agent (exit code 124) once agentTimeout elapses, counted from
	// agent start. The agentic step timeout counts from step start, so an
	// agentTimeout of at least the step timeout can never fire before it. Omit
	// agentTimeout when the step timeout is not a compile-time integer, since the
	// two values could not be compared.
	stepMinutes, ok := literalStepTimeoutMinutes(workflowData)
	if !ok {
		awfConfigLog.Printf("Container section: step timeout %q is not a literal number; omitting agentTimeout so the step timeout governs", resolveStepTimeoutValue(workflowData))
		return 0
	}
	if stepMinutes > minutes {
		awfConfigLog.Printf("Container section: raising agentTimeout from %d to the %d-minute step timeout", minutes, stepMinutes)
		return stepMinutes
	}
	return minutes
}

// awfRuntimeAgentTimeoutExpression returns the step timeout expression to pass to
// AWF as --agent-timeout at run time, or "" when none applies. It covers the
// runtimes gated by awfSupportsAgentTimeoutSteering when the step timeout is a
// GitHub Actions expression (e.g. the vars.GH_AW_DEFAULT_TIMEOUT_MINUTES default),
// which integer-only container.agentTimeout cannot carry. Passing the resolved
// step timeout keeps agentTimeout at the step-timeout floor.
func awfRuntimeAgentTimeoutExpression(workflowData *WorkflowData) string {
	if workflowData == nil || !isFirewallEnabled(workflowData) || isCloudHypervisorRuntime(workflowData) || isNVXRuntime(workflowData) {
		return ""
	}
	firewallConfig := getFirewallConfig(workflowData)
	if !awfSupportsAgentTimeoutSteering(firewallConfig) || resolveAWFAgentTimeoutMinutes(workflowData, firewallConfig) > 0 {
		return ""
	}
	stepTimeout := strings.TrimSpace(resolveStepTimeoutValue(workflowData))
	if !isExpression(stepTimeout) {
		return ""
	}
	return stepTimeout
}

// applyAWFRuntimeAgentTimeoutEnvToMap exposes the runtime step timeout to the
// agent step's run: script, so AWF receives it via --agent-timeout without
// embedding ${{ }} expressions in the script.
func applyAWFRuntimeAgentTimeoutEnvToMap(env map[string]string, workflowData *WorkflowData) {
	if env == nil {
		return
	}
	if expr := awfRuntimeAgentTimeoutExpression(workflowData); expr != "" {
		env[awfRuntimeAgentTimeoutVarName] = expr
	}
}

func resolveAWFContainerAgentTimeoutMinutes(workflowData *WorkflowData) int {
	// Reuse the workflow-level default timeout so Cloud Hypervisor inherits the same
	// runtime ceiling when top-level timeout-minutes is omitted or non-numeric.
	defaultTimeout := compilerenv.ResolveDefaultTimeoutMinutes(int(constants.DefaultAgenticWorkflowTimeout / time.Minute))
	if workflowData == nil || workflowData.TimeoutMinutes == "" {
		return defaultTimeout
	}

	rawTimeout := strings.TrimSpace(workflowData.TimeoutMinutes)
	if after, ok := strings.CutPrefix(rawTimeout, "timeout-minutes:"); ok {
		rawTimeout = strings.TrimSpace(after)
	}

	timeoutMinutes, err := strconv.Atoi(rawTimeout)
	if err == nil && timeoutMinutes > 0 {
		return timeoutMinutes
	}

	if rawTimeout != "" {
		// agentTimeout is integer-only, so an expression-backed timeout (e.g. the
		// vars.GH_AW_DEFAULT_TIMEOUT_MINUTES default) cannot be emitted here.
		// Omitting it keeps the sandbox bounded by the step/job timeout instead of
		// terminating the agent earlier than the runtime value requests.
		awfConfigLog.Printf("Container section: non-numeric timeout-minutes %q (e.g. a GitHub Actions expression) cannot be emitted in integer-only agentTimeout; omitting agentTimeout so the step timeout governs", rawTimeout)
		return 0
	}
	return defaultTimeout
}

// buildAWFTopologyAttachList returns container names that AWF should attach to
// the internal awf-net network when network isolation mode is enabled.
// The list always includes the MCP gateway and conditionally includes the
// host-started CLI proxy sidecar when gh-proxy mode is active. Cloud Hypervisor
// omits the CLI proxy until its control peer supports the proxy's TCP port.
func buildAWFTopologyAttachList(workflowData *WorkflowData) []string {
	targets := []string{"awmg-mcpg"}
	if !isCloudHypervisorRuntime(workflowData) && isCliProxyNeeded(workflowData) {
		targets = append(targets, "awmg-cli-proxy")
	}
	return targets
}

// extractPlatformType returns sandbox.agent.platform only for enabled AWF sandbox
// agents, or an empty string to let AWF fall back to its default platform logic.
func extractPlatformType(workflowData *WorkflowData) string {
	if workflowData == nil || workflowData.SandboxConfig == nil || workflowData.SandboxConfig.Agent == nil {
		return ""
	}
	if workflowData.SandboxConfig.Agent.Disabled {
		return ""
	}
	if !isSupportedSandboxType(getAgentType(workflowData.SandboxConfig.Agent)) {
		return ""
	}
	return workflowData.SandboxConfig.Agent.Platform
}

// extractAPIProxyCACert returns sandbox.agent.ca-cert, the host path to an
// additional CA certificate for api-proxy upstream TLS verification, or an
// empty string when unset.
func extractAPIProxyCACert(workflowData *WorkflowData) string {
	if workflowData == nil || workflowData.SandboxConfig == nil || workflowData.SandboxConfig.Agent == nil {
		return ""
	}
	return workflowData.SandboxConfig.Agent.CACert
}

// extractModelFallback returns an AWFModelFallbackConfig if the workflow has configured
// sandbox.agent.model-fallback, or nil if the field is absent (letting AWF use its default).
func extractModelFallback(workflowData *WorkflowData) *AWFModelFallbackConfig {
	if workflowData == nil {
		return nil
	}
	if workflowData.SandboxConfig == nil {
		return nil
	}
	if workflowData.SandboxConfig.Agent == nil {
		return nil
	}
	mf := workflowData.SandboxConfig.Agent.ModelFallback
	if mf == nil {
		return nil
	}
	return &AWFModelFallbackConfig{
		Enabled: mf,
	}
}

// hasCustomLLMAPITarget reports whether the workflow routes the agentic engine to a
// custom OpenAI-compatible or Anthropic-compatible provider through an engine.env base
// URL (OPENAI_BASE_URL / ANTHROPIC_BASE_URL). Such providers (OpenRouter, internal LLM
// routers, Azure OpenAI deployments) use model identifiers that are not present in the
// AWF built-in model catalog.
func hasCustomLLMAPITarget(workflowData *WorkflowData) bool {
	for _, envVar := range []string{"OPENAI_BASE_URL", "ANTHROPIC_BASE_URL"} {
		if engineEnvHasNonEmptyValue(workflowData, envVar) {
			return true
		}
	}
	return false
}

// extractDefaultAiCreditsPricing returns an AiCreditsPricingConfig if the workflow has
// configured models.default-ai-credits-pricing, or nil if the field is absent.
// This fallback pricing is used when maxAiCredits is active and the requested model is not in
// the built-in pricing table, preventing HTTP 400 unknown_model_ai_credits for BYOK/self-hosted models.
func extractDefaultAiCreditsPricing(workflowData *WorkflowData) *AiCreditsPricingConfig {
	if workflowData == nil {
		return nil
	}
	p := workflowData.DefaultAiCreditsPricing
	if p == nil {
		return nil
	}
	return &AiCreditsPricingConfig{
		Input:       p.Input,
		Output:      p.Output,
		CachedInput: p.CachedInput,
		CacheWrite:  p.CacheWrite,
		Reasoning:   p.Reasoning,
	}
}

func extractModelCostProviders(workflowData *WorkflowData) map[string]any {
	if workflowData == nil || len(workflowData.ModelCostOverrides) == 0 {
		return nil
	}
	providers, ok := workflowData.ModelCostOverrides["providers"].(map[string]any)
	if !ok {
		awfConfigLog.Printf("API proxy: authored models.providers has unexpected type %T; skipping provider overlay", workflowData.ModelCostOverrides["providers"])
		return nil
	}
	if len(providers) == 0 {
		return nil
	}
	clone := make(map[string]any, len(providers))
	maps.Copy(clone, providers)
	return clone
}

// getRunnerTopology extracts the runner topology from WorkflowData.
// Returns an empty string when no topology is configured.
func getRunnerTopology(workflowData *WorkflowData) RunnerTopology {
	if workflowData == nil || workflowData.RunnerConfig == nil {
		return ""
	}
	return workflowData.RunnerConfig.Topology
}

// isArcDindTopology returns true when the workflow targets ARC/DinD runners.
func isArcDindTopology(workflowData *WorkflowData) bool {
	return getRunnerTopology(workflowData) == RunnerTopologyArcDind
}
