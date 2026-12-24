// This file builds the AWF configuration file JSON from workflow data.
// See awf_config.go for the config file types, awf_config_schema.go for schema
// validation, and awf_config_policy.go for model policy and domain resolution.

package workflow

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/jsonutil"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/actioncache"
	"github.com/github/gh-aw/pkg/workflow/compilerenv"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/feature/runner"
)

var awfConfigLog = logger.New("workflow:awf_config")

func (config AWFCommandConfig) routingDecision() *inlineRouting {
	if config.actionPins.inlineRouting != nil {
		return config.actionPins.inlineRouting
	}
	routing := bindInlineRouting(config.Run, config.EngineName, config.actionPins.effectiveCache())
	return &routing
}

// BuildAWFConfigJSON generates a compact JSON config file for AWF from the provided
// command configuration. The JSON is single-line (no indentation) for safe embedding
// in a shell printf command.
//
// The caller is responsible for writing the returned JSON to disk at the path expected
// by the AWF --config flag. See BuildAWFCommand for how this is wired together.
func BuildAWFConfigJSON(config AWFCommandConfig) (string, error) { //nolint:largefunc // Assembles the full AWF config by section.
	awfConfigLog.Printf("Building AWF config JSON: engine=%s, allowed_domains=%q", config.EngineName, config.AllowedDomains)

	// Resolve firewall config once — used for both the schema URL and the container image tag.
	firewallConfig := getFirewallConfig(config.Run)
	actionCache := config.actionPins.effectiveCache()
	if err := validateHostGitHubTokenConfig(config.Run); err != nil {
		return "", err
	}
	if err := validateDefaultDockerEnclaveImagePinsWithCache(config.Run, actionCache); err != nil {
		return "", err
	}
	if err := validateModelRoutingWithCache(config.Run, config.EngineName, actionCache); err != nil {
		return "", err
	}
	inline := config.routingDecision()
	if inline.err != nil {
		return "", inline.err
	}
	if err := validateEngineFallbackModelsWithPins(config.Run, config.actionPins); err != nil {
		return "", err
	}

	awfConfig := AWFConfigFile{
		Schema: buildAWFConfigSchemaURL(firewallConfig),
	}
	if inline.Sidecar {
		awfConfig.Experimental = &AWFExperimentalConfig{ModelRouting: true}
	}
	if config.Run != nil {
		awfConfig.Enclaves = buildAWFEnclavesConfig(config.Run.Enclaves())
		if err := validateEnclaveDiagnosticsForSidecar(config.Run, inline.Sidecar); err != nil {
			return "", err
		}
		if len(awfConfig.Enclaves) > 0 && awfVersionAtLeast(firewallConfig, constants.AWFDockerEnclaveSetupMinVersion) {
			enabled := enclaveDiagnosticsEnabled(config.Run)
			awfConfig.EnclaveDebugPublic = &enabled
		}
	}

	// ── Runner section ──────────────────────────────────────────────────────
	if topology := getRunnerTopology(config.Run); topology != "" {
		awfConfig.Runner = &AWFRunnerConfig{Topology: string(topology)}
		awfConfigLog.Printf("Runner section: topology=%s", topology)
	}

	// ── Network section ──────────────────────────────────────────────────────
	if config.AllowedDomains != "" || (config.Run != nil && config.Run.Network().ExplicitlyDefined) {
		allowList := buildAWFAllowDomains(splitDomainList(config.AllowedDomains))
		awfConfig.Network = &AWFNetworkConfig{
			AllowDomains: allowList,
		}
		awfConfigLog.Printf("Network section: %d allowed domains", len(allowList))
	}
	// Blocked domains (if configured in the workflow)
	if config.Run != nil {
		blockedDomainsStr := formatBlockedDomains(new(config.Run.Network()))
		if blockedDomainsStr != "" {
			if awfConfig.Network == nil {
				awfConfig.Network = &AWFNetworkConfig{}
			}
			blockList := splitDomainList(blockedDomainsStr)
			awfConfig.Network.BlockDomains = blockList
			awfConfigLog.Printf("Network section: %d blocked domains", len(blockList))
		}
	}

	if isAWFNetworkIsolationEnabled(config.Run) {
		if awfConfig.Network == nil {
			awfConfig.Network = &AWFNetworkConfig{}
		}
		awfConfig.Network.Isolation = true
		awfConfig.Network.TopologyAttach = buildAWFTopologyAttachList(config.Run)
		awfConfigLog.Printf("Network section: isolation enabled with %d topology attachments", len(awfConfig.Network.TopologyAttach))
	}

	// ── Filesystem section ───────────────────────────────────────────────────
	if config.Run != nil && config.Run.CodexDetectorAWFSandbox() {
		awfConfig.Filesystem = &AWFFilesystemConfig{AllowWrite: []string{detectorCandidateDir}}
	} else if agent := getAgentConfig(config.Run); agent != nil &&
		agent.Config != nil &&
		agent.Config.Filesystem != nil &&
		agent.Config.Filesystem.AllowWrite != nil {
		allowWrite := agent.Config.Filesystem.AllowWrite
		if awfEmitsFilesystemAllowWrite(config.Run, firewallConfig) {
			awfConfig.Filesystem = &AWFFilesystemConfig{AllowWrite: allowWrite}
			awfConfigLog.Printf("Filesystem section: %d writable path(s)", len(allowWrite))
		} else if isCloudHypervisorRuntime(config.Run) {
			awfConfigLog.Printf("Skipping filesystem.allowWrite: AWF version %q requires at least %s for the cloud-hypervisor runtime",
				getAWFImageTag(firewallConfig), constants.AWFCloudHypervisorFilesystemAllowWriteMinVersion)
		} else {
			awfConfigLog.Print("Skipping filesystem.allowWrite: only the cloud-hypervisor runtime enforces it without breaking the agent container")
		}
	}

	if platformType := extractPlatformType(config.Run); platformType != "" {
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
	maxTurnCacheMisses := compilerenv.ResolveDefaultMaxTurnCacheMisses(constants.DefaultMaxTurnCacheMisses)
	if config.Run != nil {
		budgetCfg := config.Run.Budgets()
		if budgetCfg.MaxAICredits.Numeric != 0 {
			maxAICredits = budgetCfg.MaxAICredits.Numeric
		}
		if budgetCfg.MaxRuns > 0 {
			maxRuns = budgetCfg.MaxRuns
		}
		if budgetCfg.MaxTurnCacheMisses > 0 {
			maxTurnCacheMisses = budgetCfg.MaxTurnCacheMisses
		}
	}

	// Newer AWF versions can steer using the hard credit cap and the time
	// deadline even when the per-run credit budget is disabled.
	enableTokenSteering := maxAICredits >= 0 || awfVersionAtLeast(firewallConfig, constants.AWFSteeringWithoutBudgetMinVersion)
	if agent := getAgentConfig(config.Run); agent != nil && agent.TokenSteering != nil {
		enableTokenSteering = *agent.TokenSteering
	}
	if maxAICredits < 0 {
		// Negative signals "disabled" — omit the budget from the AWF config.
		maxAICredits = 0
	}
	var tokenSteeringEnabled *bool
	if awfSupportsTokenSteering(firewallConfig) {
		tokenSteeringEnabled = &enableTokenSteering
	}

	apiProxy := &AWFAPIProxyConfig{
		Enabled:             true,
		FallbackModels:      nativeAWFFallbackModels(config.Run),
		MaxRuns:             maxRuns,
		MaxTurnCacheMisses:  maxTurnCacheMisses,
		MaxAICredits:        maxAICredits,
		EnableTokenSteering: tokenSteeringEnabled,
	}
	if isModelRoutingEnabled(config.Run) {
		routing := config.Run.EngineConfig().ModelRouting
		var endpoints []string
		if apiProxySupportsRoutingEndpointsWithCache(config.Run, actionCache) {
			endpoints = modelRoutingEngineEndpointsForWorkflow(config.EngineName, config.Run)
		}
		var supportedEfforts []string
		if apiProxySupportsRoutingEffortsWithCache(config.Run, actionCache) {
			supportedEfforts = modelRoutingEngineSupportedEffortsForWorkflow(config.EngineName, config.Run)
		}
		var adaptiveSummaryFile string
		if config.Run != nil && config.Run.ModelPolicy().AdaptiveSetting.Enabled {
			adaptiveSummaryFile = awfAdaptiveRoutingSummaryRuntimePathExpr
		}
		apiProxy.Routing = &AWFModelRoutingConfig{
			Provider:            modelRoutingNativeProvider(config.EngineName, config.Run),
			Objective:           &AWFModelRoutingObjective{Goal: routing.Goal, Mode: routing.Mode},
			Task:                &AWFModelRoutingTask{ConversationFile: modelRoutingConversationFile},
			Endpoints:           endpoints,
			SupportedEfforts:    supportedEfforts,
			AdaptiveSummaryFile: adaptiveSummaryFile,
		}
	}
	if inline.Staged() {
		if apiProxy.Routing == nil {
			apiProxy.Routing = &AWFModelRoutingConfig{}
		}
		apiProxy.Routing.SubagentsFile = awfRoutingSubagentsRuntimePathExpr
	}
	if hostedWeb := buildHostedWebConfig(config.EngineName, config.EngineRuntimeID, config.Run, firewallConfig); hostedWeb != nil {
		apiProxy.HostedWeb = hostedWeb
		awfConfigLog.Printf("API proxy: hosted web policy configured for %s", config.EngineName)
	}

	if !enableTokenSteering {
		awfConfigLog.Print("Disabling apiProxy.enableTokenSteering")
	} else if !awfSupportsTokenSteering(firewallConfig) {
		awfConfigLog.Printf("Skipping apiProxy.enableTokenSteering: AWF version %q requires at least %s", getAWFImageTag(firewallConfig), constants.AWFTokenSteeringMinVersion)
	}

	if usesConnectorInference(config.Run) || (config.Run != nil && config.Run.EngineConfig() != nil && len(config.Run.EngineConfig().FallbackModels) > 0) {
		// An exact connector grant or explicit chain must not silently insert a catalog-selected model.
		disabled := TemplatableBool("false")
		apiProxy.ModelFallback = &AWFModelFallbackConfig{Enabled: &disabled}
	} else if mf := extractModelFallback(config.Run); mf != nil {
		apiProxy.ModelFallback = mf
		enabledDisplay := "<unset>"
		if mf.Enabled != nil {
			enabledDisplay = mf.Enabled.String()
		}
		awfConfigLog.Printf("API proxy: modelFallback configured: enabled=%s", enabledDisplay)
	} else if hasCustomLLMAPITarget(config.Run) {
		// Custom OpenAI/Anthropic-compatible providers (e.g. OpenRouter, internal LLM
		// routers, Azure OpenAI) expose model identifiers that are absent from the
		// built-in AWF model catalog. Letting AWF rewrite the requested model then
		// yields HTTP 404 model_not_found upstream, so pass the configured model
		// through verbatim unless the workflow explicitly opts back in.
		disabled := TemplatableBool("false")
		apiProxy.ModelFallback = &AWFModelFallbackConfig{Enabled: &disabled}
		awfConfigLog.Print("API proxy: modelFallback disabled by default: custom LLM API target configured")
	}

	if pricing := extractDefaultAiCreditsPricing(config.Run); pricing != nil {
		apiProxy.DefaultAiCreditsPricing = pricing
		awfConfigLog.Printf("API proxy: defaultAiCreditsPricing configured: input=%g, output=%g", pricing.Input, pricing.Output)
	}

	targets := map[string]*AWFAPITargetConfig{}

	openaiTarget := extractAPIProxyTargetHost(config.Run, "OPENAI_BASE_URL", firewallConfig)
	codexOpenAITarget := config.EngineName == "codex" && NewCodexEngine().ResolveLLMProvider(config.Run) == LLMProviderOpenAI
	if codexOpenAITarget && config.Run != nil && config.Run.EngineConfig() != nil && config.Run.EngineConfig().APITarget != "" {
		openaiTarget = config.Run.EngineConfig().APITarget
	}
	if openaiTarget != "" {
		targets["openai"] = &AWFAPITargetConfig{Host: openaiTarget}
		awfConfigLog.Printf("API proxy: custom openai target=%s", openaiTarget)
	}
	if anthropicTarget := extractAPIProxyTargetHost(config.Run, "ANTHROPIC_BASE_URL", firewallConfig); anthropicTarget != "" {
		targets["anthropic"] = &AWFAPITargetConfig{Host: anthropicTarget}
		awfConfigLog.Printf("API proxy: custom anthropic target=%s", anthropicTarget)
	}

	// Apply authHeader overrides from sandbox.agent.targets frontmatter.
	// These are independent of the host/env-var settings: authHeader can be set
	// even when no custom host is configured.
	for _, provider := range []string{"openai", "anthropic"} {
		authHeader := extractAPITargetAuthHeader(config.Run, provider)
		target := extractAPITargetConfig(config.Run, provider)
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
	copilotTarget := resolveCopilotAPITarget(config.Run, awfSupportsHTTPAPITargets(firewallConfig))
	if codexOpenAITarget && config.Run != nil && config.Run.EngineConfig() != nil && config.Run.EngineConfig().APITarget != "" {
		copilotTarget = ""
	}
	if copilotTarget != "" {
		targets["copilot"] = &AWFAPITargetConfig{Host: copilotTarget}
		awfConfigLog.Printf("API proxy: custom copilot target=%s", copilotTarget)
	}

	// Apply BYOK supplemental fields from sandbox.agent.targets.copilot frontmatter.
	// extraHeaders, extraBodyFields, and sessionId are Copilot-specific and map to
	// AWF_BYOK_EXTRA_HEADERS, AWF_BYOK_EXTRA_BODY_FIELDS, and AWF_PROVIDER_SESSION_ID.
	if copilotFrontmatter := extractCopilotTargetConfig(config.Run); copilotFrontmatter != nil {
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
	geminiTarget := extractAPIProxyTargetHost(config.Run, "GEMINI_API_BASE_URL", firewallConfig)
	if geminiTarget == "" {
		geminiTarget = GetGeminiAPITarget(config.Run, config.EngineName)
	}
	if geminiTarget != "" {
		awfConfigLog.Printf("API proxy: custom gemini target=%s", geminiTarget)
		targets["gemini"] = &AWFAPITargetConfig{Host: geminiTarget}
	}

	applyDetectionTargetConfigPlaceholders(targets, config.detectionTargetConfigBindings)
	if len(targets) > 0 {
		apiProxy.Targets = targets
		awfConfigLog.Printf("API proxy: %d custom targets configured", len(targets))
	}

	if providers := extractModelCostProviders(config.Run); len(providers) > 0 {
		if awfSupportsAPIProxyProviders(firewallConfig) {
			apiProxy.Providers = providers
			awfConfigLog.Printf("API proxy: %d model-cost provider override(s) configured", len(providers))
		} else {
			awfConfigLog.Printf("Skipping apiProxy.providers: AWF version %q requires at least %s", getAWFImageTag(firewallConfig), constants.AWFAPIProxyProvidersMinVersion)
		}
	}

	// ── Models section (nested under apiProxy per AWF config schema) ──────────
	// Keep engine.model-catalog: false self-contained on gh-aw by omitting apiProxy.models.
	if config.Run != nil && len(config.Run.ModelPolicy().Aliases) > 0 &&
		(config.Run.EngineConfig() == nil || !config.Run.EngineConfig().ModelCatalogDisabled) {
		apiProxy.Models = config.Run.ModelPolicy().Aliases
		awfConfigLog.Printf("Models section: %d alias entries", len(config.Run.ModelPolicy().Aliases))
	}
	allowedModels, disallowedModels := resolveModelPolicyForAWFConfig(config.Run)
	if isModelRoutingEnabled(config.Run) {
		candidates, err := modelRoutingAWFCandidatesWithCache(config.Run, config.EngineName, allowedModels, disallowedModels, actionCache)
		if err != nil {
			return "", err
		}
		if apiProxySupportsRoutingCandidateModelsWithCache(config.Run, actionCache) {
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

	if caCert := extractAPIProxyCACert(config.Run); caCert != "" {
		if awfSupportsAPIProxyCACert(firewallConfig) {
			apiProxy.CACert = caCert
			awfConfigLog.Printf("API proxy: caCert configured")
		} else {
			awfConfigLog.Printf("Skipping apiProxy.caCert: AWF version %q requires at least %s", getAWFImageTag(firewallConfig), constants.AWFAPIProxyCACertMinVersion)
		}
	}

	awfConfig.APIProxy = apiProxy

	// ── Container section ─────────────────────────────────────────────────────
	awfImageTag, containerImages := resolveAWFContainerImages(config.Run, firewallConfig, inline.Sidecar, actionCache)
	agentTimeout := resolveAWFAgentTimeoutMinutes(config.Run, firewallConfig)
	if awfImageTag != "" || isArcDindTopology(config.Run) || agentTimeout > 0 || len(containerImages) > 0 || isNVXRuntime(config.Run) {
		container := &AWFContainerConfig{
			ImageTag:     awfImageTag,
			AgentTimeout: agentTimeout,
			Images:       containerImages,
		}
		if isNVXRuntime(config.Run) {
			nvx := effectiveNVXConfig(getAgentConfig(config.Run).NVX)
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

	if isCloudHypervisorRuntime(config.Run) {
		awfConfig.CloudHypervisor = buildAWFCloudHypervisorConfig()
	} else if isNVXRuntime(config.Run) {
		agentConfig := getAgentConfig(config.Run)
		awfConfig.NVX = buildAWFNVXConfig(agentConfig.NVX)
	} else if hasCloudHypervisorEnclaves(config.Run) {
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

	if isArcDindTopology(config.Run) {
		awfConfig.Logging.ProxyLogsDir = awfArcDindProxyLogsDirExpr
		awfConfig.Logging.AuditDir = awfArcDindAuditDirExpr
	}
	awfConfigLog.Printf("Logging section: proxyLogsDir=%s, auditDir=%s", awfConfig.Logging.ProxyLogsDir, awfConfig.Logging.AuditDir)

	return marshalAWFConfigJSON(&awfConfig, config.Run)
}

func applyDetectionTargetConfigPlaceholders(targets map[string]*AWFAPITargetConfig, bindings []detectionTargetConfigBinding) {
	for _, binding := range bindings {
		target := targets[binding.Provider]
		if target == nil {
			target = &AWFAPITargetConfig{}
			targets[binding.Provider] = target
		}
		switch binding.Field {
		case "authHeader":
			target.AuthHeader = binding.Placeholder
		case "authScheme":
			target.AuthScheme = binding.Placeholder
		case "sessionId":
			target.SessionId = binding.Placeholder
		case "extraHeaders":
			target.ExtraHeaders = maps.Clone(target.ExtraHeaders)
			if target.ExtraHeaders == nil {
				target.ExtraHeaders = make(map[string]string)
			}
			target.ExtraHeaders[binding.Key] = binding.Placeholder
		case "extraBodyFields":
			target.ExtraBodyFields = maps.Clone(target.ExtraBodyFields)
			if target.ExtraBodyFields == nil {
				target.ExtraBodyFields = make(map[string]string)
			}
			target.ExtraBodyFields[binding.Key] = binding.Placeholder
		}
	}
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
func resolveAWFContainerImages(workflowData *EngineRun, firewallConfig *FirewallConfig, sidecar bool, cache *actioncache.ActionCache) (string, map[string]string) {
	// A custom image manifest (sandbox.agent.images) is a closed set of digest-pinned
	// references. AWF rejects it alongside imageTag, which would select a different
	// effective image, so the compiler-owned tag is suppressed when it is configured.
	containerImages := getSandboxAgentImagesForSidecarWithCache(workflowData, sidecar, cache)
	if len(containerImages) > 0 {
		return "", containerImages
	}
	return buildAWFImageTagWithDigestsWithCache(getAWFImageTag(firewallConfig), workflowData, cache), nil
}

// marshalAWFConfigJSON serializes an AWF config as compact JSON and, when the
// compiler validates AWF configs, checks it against the embedded schema.
func marshalAWFConfigJSON(awfConfig *AWFConfigFile, input engineInput) (string, error) {
	workflowData := engineSettings(input)
	jsonStr, err := jsonutil.MarshalCompactNoHTMLEscape(awfConfig)
	if err != nil {
		return "", fmt.Errorf("invalid AWF config values: expected generated output to be JSON-serializable; encountered serialization error: %w. This indicates a compiler bug; please report it", err)
	}

	awfConfigLog.Printf("AWF config JSON generated: %d bytes", len(jsonStr))

	if workflowData != nil && workflowData.ValidateAWFConfig() {
		if err := validateAWFConfigJSON(jsonStr); err != nil {
			return "", fmt.Errorf("invalid generated AWF config: expected awf-config JSON to satisfy the embedded schema; review the referenced field path and fix that workflow/frontmatter value: %w", err)
		}
	}

	return jsonStr, nil
}

func buildHostedWebConfig(engineName, engineRuntimeID string, workflowData *EngineRun, firewallConfig *FirewallConfig) *AWFHostedWebConfig {
	if workflowData == nil {
		return nil
	}
	networkCfg := workflowData.Network()
	if networkCfg.HostedWeb == nil && !networkCfg.ExplicitlyDefined {
		return nil
	}
	runtimeID := hostedWebRuntimeID(engineName, engineRuntimeID)
	policy := networkCfg.HostedWeb
	if policy == nil {
		policy = &HostedWebPolicy{}
	}

	awfPolicy := &AWFHostedWebPolicy{
		Enabled:        policy.Enabled,
		AllowedDomains: policy.Allowed,
		BlockedDomains: policy.Blocked,
		MaxUses:        policy.MaxUses,
	}
	config := &AWFHostedWebConfig{}
	switch runtimeID {
	case "claude":
		config.Claude = awfPolicy
	case "codex":
		config.Codex = awfPolicy
	default:
		return nil
	}
	if !awfSupportsHostedWeb(firewallConfig) {
		awfConfigLog.Printf("Skipping apiProxy.hostedWeb: AWF version %q requires at least %s", getAWFImageTag(firewallConfig), constants.AWFHostedWebMinVersion)
		return nil
	}
	return config
}

func buildAWFCloudHypervisorConfig() *AWFCloudHypervisorConfig {
	return &AWFCloudHypervisorConfig{
		PreviewEnabled: true,
		MountPolicy:    "workspace-and-tool-cache",
		VCPUCount:      constants.DefaultCloudHypervisorVCPUs,
		MemoryMiB:      constants.DefaultCloudHypervisorMemoryMiB,
	}
}

// resolveAWFAgentTimeoutMinutes returns the literal step timeout to emit as
// container.agentTimeout, or 0 when it must be passed at runtime or omitted.
// Cloud Hypervisor and NVX also receive it on older AWF versions.
func resolveAWFAgentTimeoutMinutes(workflowData *EngineRun, firewallConfig *FirewallConfig) int {
	if !isCloudHypervisorRuntime(workflowData) && !isNVXRuntime(workflowData) && !awfSupportsAgentTimeoutSteering(firewallConfig) {
		awfConfigLog.Printf("Skipping container.agentTimeout: AWF version %q requires at least %s", getAWFImageTag(firewallConfig), constants.AWFAgentTimeoutSteeringMinVersion)
		return 0
	}
	// AWF stops the agent (exit code 124) once agentTimeout elapses, counted from
	// container start. For non-detection agent steps, resolveExecutionStepTimeoutValue
	// adds teardown headroom to the Actions step timeout so AWF's timer fires first.
	stepMinutes, ok := literalStepTimeoutMinutes(workflowData)
	if !ok {
		awfConfigLog.Printf("Container section: step timeout %q is not a literal number; omitting integer agentTimeout", resolveStepTimeoutValue(workflowData))
		return 0
	}
	return stepMinutes
}

// awfRuntimeAgentTimeoutExpression returns the step timeout expression to pass to
// AWF as --agent-timeout at run time, or "" when none applies. The integer-only
// container.agentTimeout cannot carry a GitHub Actions expression. Passing the
// resolved step timeout keeps agentTimeout at the step-timeout floor.
func awfRuntimeAgentTimeoutExpression(workflowData *EngineRun) string {
	if workflowData == nil || !runFirewallEnabled(workflowData) {
		return ""
	}
	firewallConfig := getFirewallConfig(workflowData)
	if !isCloudHypervisorRuntime(workflowData) && !isNVXRuntime(workflowData) && !awfSupportsAgentTimeoutSteering(firewallConfig) {
		return ""
	}
	if resolveAWFAgentTimeoutMinutes(workflowData, firewallConfig) > 0 {
		return ""
	}
	stepTimeout := strings.TrimSpace(resolveStepTimeoutValue(workflowData))
	if !conditions.IsExpression(stepTimeout) {
		return ""
	}
	return stepTimeout
}

// applyAWFRuntimeAgentTimeoutEnvToMap exposes the runtime step timeout to the
// agent step's run: script, so AWF receives it via --agent-timeout without
// embedding ${{ }} expressions in the script.
func applyAWFRuntimeAgentTimeoutEnvToMap(env map[string]string, input engineInput) {
	workflowData := engineSettings(input)
	if env == nil {
		return
	}
	if expr := awfRuntimeAgentTimeoutExpression(workflowData); expr != "" {
		env[awfRuntimeAgentTimeoutVarName] = expr
	}
}

// buildAWFTopologyAttachList returns container names that AWF should attach to
// the internal awf-net network when network isolation mode is enabled.
// The list always includes the MCP gateway and conditionally includes the
// host-started CLI proxy sidecar when gh-proxy mode is active. Cloud Hypervisor
// omits the CLI proxy until its control peer supports the proxy's TCP port.
func buildAWFTopologyAttachList(workflowData *EngineRun) []string {
	targets := []string{"awmg-mcpg"}
	if !isCloudHypervisorRuntime(workflowData) && isCliProxyNeeded(workflowData) {
		targets = append(targets, "awmg-cli-proxy")
	}
	return targets
}

// extractPlatformType returns sandbox.agent.platform only for enabled AWF sandbox
// agents, or an empty string to let AWF fall back to its default platform logic.
func extractPlatformType(workflowData *EngineRun) string {
	agent := getAgentConfig(workflowData)
	if agent == nil || agent.Disabled || !isSupportedSandboxType(agent.EffectiveType()) {
		return ""
	}
	return agent.Platform
}

// extractAPIProxyCACert returns sandbox.agent.ca-cert, the host path to an
// additional CA certificate for api-proxy upstream TLS verification, or an
// empty string when unset.
func extractAPIProxyCACert(input engineInput) string {
	workflowData := engineSettings(input)
	agent := getAgentConfig(workflowData)
	if agent == nil {
		return ""
	}
	return agent.CACert
}

// extractModelFallback returns an AWFModelFallbackConfig if the workflow has configured
// sandbox.agent.model-fallback, or nil if the field is absent (letting AWF use its default).
func extractModelFallback(workflowData *EngineRun) *AWFModelFallbackConfig {
	agent := getAgentConfig(workflowData)
	if agent == nil || agent.ModelFallback == nil {
		return nil
	}
	enabled := TemplatableBool(*agent.ModelFallback)
	return &AWFModelFallbackConfig{
		Enabled: &enabled,
	}
}

// hasCustomLLMAPITarget reports whether the workflow routes the agentic engine to a
// custom OpenAI-compatible or Anthropic-compatible provider through an engine.env base
// URL (OPENAI_BASE_URL / ANTHROPIC_BASE_URL). Such providers (OpenRouter, internal LLM
// routers, Azure OpenAI deployments) use model identifiers that are not present in the
// AWF built-in model catalog.
func hasCustomLLMAPITarget(workflowData *EngineRun) bool {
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
func extractDefaultAiCreditsPricing(workflowData *EngineRun) *AiCreditsPricingConfig {
	if workflowData == nil {
		return nil
	}
	p := workflowData.ModelPolicy().DefaultPricing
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

func extractModelCostProviders(workflowData *EngineRun) map[string]any {
	if workflowData == nil || len(workflowData.ModelPolicy().Costs) == 0 {
		return nil
	}
	providers, ok := workflowData.ModelPolicy().Costs["providers"].(map[string]any)
	if !ok {
		awfConfigLog.Printf("API proxy: authored models.providers has unexpected type %T; skipping provider overlay", workflowData.ModelPolicy().Costs["providers"])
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
func getRunnerTopology(workflowData *EngineRun) runner.Topology {
	if workflowData == nil {
		return ""
	}
	return workflowData.Runner().Topology
}

// isArcDindTopology returns true when the workflow targets ARC/DinD runners.
func isArcDindTopology(input engineInput) bool {
	workflowData := engineSettings(input)
	return workflowData != nil && workflowData.Runner().IsArcDind()
}
