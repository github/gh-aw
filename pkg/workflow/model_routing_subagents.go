// This file implements compiler-side eligibility, provider resolution, and AWF
// router-sidecar wiring for inline sub-agents that declare explicit router
// values (`router`, `router/economy`, `router/balanced`, `router/robust`).

package workflow

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/parser"
)

const (
	maxRoutedSubAgentRoles      = 16
	maxRoutedSubAgentRoleLength = 128
)

var routedSubAgentRolePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:/-]*$`)

type inlineSubAgentRoutingInfo struct {
	name        string
	role        string
	model       string
	description string
	body        string
}

// inlineSubAgentRoutingMetadata includes pinned agents so validation can detect
// role collisions with agents that use the router.
func inlineSubAgentRoutingMetadata(data *WorkflowData) []inlineSubAgentRoutingInfo {
	if data == nil || data.IsDetectionRun || data.IsEvalsRun || len(data.SubAgents) == 0 {
		return nil
	}
	agents := make([]inlineSubAgentRoutingInfo, 0, len(data.SubAgents))
	for _, agent := range data.SubAgents {
		parsed, err := parser.ExtractFrontmatterFromContent(agent.Content)
		if err != nil {
			continue
		}
		rawModel, _ := parsed.Frontmatter["model"].(string)
		role := agent.Name
		if data.EngineConfig == nil || !strings.EqualFold(data.EngineConfig.ID, string(constants.CodexEngine)) {
			if explicitName, ok := parsed.Frontmatter["name"].(string); ok && strings.TrimSpace(explicitName) != "" {
				role = strings.TrimSpace(explicitName)
			}
		}
		description, _ := parsed.Frontmatter["description"].(string)
		agents = append(agents, inlineSubAgentRoutingInfo{
			name:        agent.Name,
			role:        role,
			model:       strings.TrimSpace(rawModel),
			description: strings.TrimSpace(description),
			body:        strings.TrimSpace(parsed.Markdown),
		})
	}
	return agents
}

// hasRoutedInlineSubAgents reports whether any inline sub-agent declares a
// router model value.
func hasRoutedInlineSubAgents(data *WorkflowData) bool {
	for _, agent := range inlineSubAgentRoutingMetadata(data) {
		if isReservedRouterModelName(agent.model) {
			return true
		}
	}
	return false
}

// hasAWFRouterSidecar reports whether the workflow needs the AWF router
// sidecar and its closed router image pin (either for the main agent or for
// routed inline sub-agents).
func hasAWFRouterSidecar(data *WorkflowData) bool {
	return isModelRoutingEnabled(data) || hasRoutedInlineSubAgents(data)
}

func inlineSubAgentNames(data *WorkflowData) map[string]struct{} {
	if data == nil || len(data.SubAgents) == 0 {
		return nil
	}
	names := make(map[string]struct{}, len(data.SubAgents))
	for _, agent := range data.SubAgents {
		names[agent.Name] = struct{}{}
	}
	return names
}

// apiProxySupportsSubagentModelRouting reports whether the effective AWF release
// and any configured api-proxy image support host-staged sub-agent routing
// (AWF v0.29.25+).
func apiProxySupportsSubagentModelRouting(data *WorkflowData) bool {
	return apiProxySupportsVersion(data, constants.AWFSubagentModelRoutingMinVersion, apiProxyCheckOptionalImage)
}

// subagentRoutingProvider returns the canonical AWF provider ("copilot",
// "openai", or "anthropic") for routed inline sub-agents on a built-in engine,
// rejecting unsupported providers, Copilot BYOK overrides, and custom native targets.
func subagentRoutingProvider(data *WorkflowData, engineName string) (string, error) {
	engineID := strings.ToLower(engineName)
	var provider string
	switch engineID {
	case string(constants.CopilotEngine):
		if !isCopilotSDKMode(data) {
			if p := resolveEngineLLMProvider(data, LLMProviderGitHub); p != LLMProviderGitHub {
				return "", NewValidationError("engine.model-provider", string(p),
					fmt.Sprintf("sub-agent model routing for Copilot CLI requires GitHub Copilot inference, but the workflow resolves to %q", p),
					"Set engine.model-provider: github, use engine.copilot-sdk: true, or pin concrete sub-agent models.")
			}
			provider = "copilot"
		} else {
			p := resolveEngineLLMProviderFromModel(data, LLMProviderGitHub)
			switch p {
			case LLMProviderGitHub:
				provider = "copilot"
			case LLMProviderOpenAI, LLMProviderAnthropic:
				provider = string(p)
			default:
				return "", NewValidationError("engine.model-provider", string(p),
					fmt.Sprintf("sub-agent model routing supports copilot, openai, and anthropic providers, but the %s engine resolves to %q", engineID, p),
					"Use GitHub Copilot, OpenAI, or Anthropic inference, or pin concrete sub-agent models.")
			}
		}

	case string(constants.ClaudeEngine):
		p := resolveEngineLLMProviderFromModel(data, LLMProviderAnthropic)
		switch p {
		case LLMProviderGitHub:
			provider = "copilot"
		case LLMProviderAnthropic:
			provider = "anthropic"
		default:
			return "", NewValidationError("engine.model-provider", string(p),
				fmt.Sprintf("sub-agent model routing for Claude supports GitHub Copilot and native Anthropic inference, but the engine resolves to %q", p),
				"Set engine.model-provider: anthropic or github, or pin concrete sub-agent models.")
		}

	case string(constants.CodexEngine):
		p := resolveEngineLLMProviderFromModel(data, LLMProviderOpenAI)
		switch p {
		case LLMProviderGitHub:
			provider = "copilot"
		case LLMProviderOpenAI:
			provider = "openai"
		default:
			return "", NewValidationError("engine.model-provider", string(p),
				fmt.Sprintf("sub-agent model routing for Codex supports GitHub Copilot and native OpenAI inference, but the engine resolves to %q", p),
				"Set engine.model-provider: openai or github, or pin concrete sub-agent models.")
		}

	case string(constants.PiEngine):
		p := piSubagentProvider(piExecutionProvider(data))
		if data.Model == "" && len(data.ModelMappings[""]) > 0 {
			p = piSubagentProvider(piReflectProviderName(resolvePiBackend(data)))
		}
		switch p {
		case "copilot", "openai", "anthropic":
			provider = p
		default:
			return "", NewValidationError("engine.model-provider", p,
				fmt.Sprintf("sub-agent model routing supports copilot, openai, and anthropic providers, but Pi resolves to %q", p),
				"Use GitHub Copilot, OpenAI, or Anthropic inference with Pi, or pin concrete sub-agent models.")
		}

	default:
		return "", NewValidationError("engine", engineName,
			"sub-agent model routing is supported only by the built-in Copilot, Claude, Codex, and Pi engines",
			"Use copilot, claude, codex, or pi, or pin concrete sub-agent models.")
	}

	if override := effectiveSubagentEnv(data, nil, "GH_AW_LLM_PROVIDER"); override != "" {
		expected := LLMProvider(provider)
		if provider == "copilot" {
			expected = LLMProviderGitHub
		}
		if normalizeLLMProvider(override) != expected {
			return "", NewValidationError("GH_AW_LLM_PROVIDER", override,
				fmt.Sprintf("sub-agent model routing stages roles for %q, but GH_AW_LLM_PROVIDER overrides the provider", provider),
				"Remove the provider override or configure engine.model-provider to match.")
		}
	}
	if provider == "copilot" {
		if isCopilotCustomConfig(data) ||
			effectiveSubagentEnv(data, nil, constants.CopilotProviderBaseURL) != "" ||
			effectiveSubagentEnv(data, nil, "COPILOT_PROVIDER_TYPE") != "" ||
			extractCopilotTargetConfig(data) != nil {
			return "", NewValidationError("engine", engineName,
				"sub-agent model routing on GitHub Copilot does not support custom Copilot targets or BYOK overrides",
				"Remove custom Copilot target or BYOK overrides (such as COPILOT_PROVIDER_BASE_URL, COPILOT_PROVIDER_TYPE, engine.api-target, or sandbox.agent.targets.copilot), or pin concrete sub-agent models.")
		}
		return provider, nil
	}

	native := LLMProvider(provider)
	if source, value := modelRoutingCustomNativeTarget(data, native); source != "" {
		target := modelRoutingNativeTargets[native]
		return "", NewValidationError(source, value,
			fmt.Sprintf("sub-agent model routing on the native %q provider requires its native HTTPS endpoint (https://%s), but %s sets a custom target", provider, target.host, source),
			fmt.Sprintf("Remove %s so inference uses https://%s, use GitHub Copilot inference, or pin concrete sub-agent models.", source, target.host))
	}
	return provider, nil
}

func effectiveSubagentEnv(data *WorkflowData, workflowEnv map[string]any, key string) string {
	if agent := getAgentConfig(data); agent != nil {
		if value, ok := agent.Env[key]; ok {
			return strings.TrimSpace(value)
		}
	}
	if data != nil && data.EngineConfig != nil {
		if value, ok := data.EngineConfig.Env[key]; ok {
			return strings.TrimSpace(value)
		}
	}
	if value := workflowEnv[key]; value != nil {
		return strings.TrimSpace(fmt.Sprint(value))
	}
	return ""
}

func validateSubagentRoutingEnv(data *WorkflowData, workflowEnv map[string]any) error {
	if !hasRoutedInlineSubAgents(data) {
		return nil
	}
	provider, err := subagentRoutingProvider(data, data.EngineConfig.ID)
	if err != nil {
		return err
	}
	effective := func(key string) string { return effectiveSubagentEnv(data, workflowEnv, key) }
	const wireModel = "COPILOT_PROVIDER_WIRE_MODEL"
	if effective(wireModel) != "" {
		return NewValidationError(wireModel, "", "sub-agent model routing cannot be combined with COPILOT_PROVIDER_WIRE_MODEL overrides",
			"Remove the wire-model override, or pin concrete sub-agent models.")
	}
	if effective("GH_AW_MODEL_CATALOG") == "false" {
		return NewValidationError("GH_AW_MODEL_CATALOG", "false", "sub-agent model routing requires the live model catalogue",
			"Enable the model catalogue, or pin concrete sub-agent models.")
	}
	if provider == "copilot" {
		if effective(constants.CopilotProviderBaseURL) != "" || effective("COPILOT_PROVIDER_TYPE") != "" {
			return NewValidationError("env", "", "sub-agent model routing does not support custom Copilot targets or BYOK overrides",
				"Remove the Copilot provider override, or pin concrete sub-agent models.")
		}
	} else if target := modelRoutingNativeTargets[LLMProvider(provider)]; target.baseURLEnv != "" {
		if value := effective(target.baseURLEnv); value != "" && !isModelRoutingNativeBaseURL(value, target.host) {
			return NewValidationError(target.baseURLEnv, value, "sub-agent model routing requires the native HTTPS endpoint",
				"Remove the endpoint override, or pin concrete sub-agent models.")
		}
	}
	return nil
}

// validateSubagentModelRouting enforces the single compiler-side eligibility
// contract for inline sub-agents that declare `router` or `router/*`.
func validateSubagentModelRouting(data *WorkflowData, engineName string) error {
	agents := inlineSubAgentRoutingMetadata(data)
	var routed []inlineSubAgentRoutingInfo
	roleCounts := make(map[string]int, len(agents))
	for _, agent := range agents {
		roleCounts[agent.role]++
		if isReservedRouterModelName(agent.model) {
			routed = append(routed, agent)
		}
		for name, variants := range data.Experiments {
			if slices.ContainsFunc(variants, isReservedRouterModelName) &&
				RewriteExperimentsReferenceForDownstreamJobs(agent.model, map[string][]string{name: variants}) != agent.model {
				return NewValidationError("sub-agent model", agent.model, "router values are not supported as sub-agent experiment variants",
					"Declare a literal router value or use concrete model variants.")
			}
		}
	}
	if len(routed) == 0 {
		return nil
	}
	if data.EngineConfig == nil {
		return NewValidationError("engine", "", "sub-agent model routing requires a built-in engine configuration",
			"Set engine to copilot, claude, codex, or pi, or pin concrete sub-agent models.")
	}
	if engineName == "" {
		engineName = data.EngineConfig.ID
	}
	engineID := strings.ToLower(engineName)
	switch engineID {
	case string(constants.CopilotEngine), string(constants.ClaudeEngine), string(constants.CodexEngine), string(constants.PiEngine):
	default:
		return NewValidationError("engine", engineName,
			"sub-agent model routing is supported only by the built-in Copilot, Claude, Codex, and Pi engines",
			"Use copilot, claude, codex, or pi, or pin concrete sub-agent models.")
	}
	if !isFirewallEnabled(data) {
		return NewValidationError("sandbox.agent", "",
			"sub-agent model routing requires the AWF firewall",
			"Enable the AWF sandbox, or pin concrete sub-agent models.")
	}
	if data.EngineConfig.ModelCatalogDisabled {
		return NewValidationError("engine.model-catalog", "false",
			"sub-agent model routing requires the live model catalogue, which engine.model-catalog: false disables",
			"Remove engine.model-catalog: false, or pin concrete sub-agent models.")
	}
	if !apiProxySupportsSubagentModelRouting(data) {
		version := getAWFImageTag(getFirewallConfig(data))
		return NewValidationError("sandbox.agent.version", version,
			fmt.Sprintf("sub-agent model routing requires AWF and an apiProxy image at %s or newer", constants.AWFSubagentModelRoutingMinVersion),
			fmt.Sprintf("Use AWF %s or newer (and a matching apiProxy image pin in sandbox.agent.images if configured), or pin concrete sub-agent models.", constants.AWFSubagentModelRoutingMinVersion))
	}
	if agent := getAgentConfig(data); agent != nil {
		if agent.Command != "" {
			return NewValidationError("sandbox.agent.command", agent.Command,
				"sub-agent model routing requires the managed AWF launcher",
				"Remove sandbox.agent.command, or pin concrete sub-agent models.")
		}
		if _, ok := agent.Images[awfImageRoleRouter]; len(agent.Images) > 0 && !ok {
			return NewValidationError("sandbox.agent.images", awfImageRoleRouter,
				"sub-agent model routing requires a router entry when sandbox.agent.images is configured",
				"Add a digest-pinned sandbox.agent.images.router entry, or remove sandbox.agent.images to use the default pinned AWF images.")
		}
	}
	if conflict := modelRoutingRuntimeCompatibility(data); conflict != nil {
		return NewValidationError(conflict.Field, conflict.Value, conflict.Reason,
			fmt.Sprintf("%s Sub-agent model routing supports the default Docker (runc) runtime and cloud-hypervisor with AWF %s or newer, on a Linux host without Docker-in-Docker or agent Docker socket access. Pin concrete sub-agent models otherwise.",
				conflict.Detail, constants.AWFCloudHypervisorModelRoutingMinVersion))
	}
	if usesTokenBrokerInference(data) {
		return NewValidationError("sandbox.agent", "copilot-token-broker",
			"sub-agent model routing cannot be combined with Copilot token-broker authentication",
			"AWF rejects experimental.modelRouting with Copilot token-broker authentication. Pin concrete sub-agent models or use standard Copilot authentication.")
	}
	if usesConnectorInference(data) {
		return NewValidationError("engine.env.COPILOT_PROVIDER_WIRE_MODEL", "",
			"sub-agent model routing cannot be combined with connector inference or COPILOT_PROVIDER_WIRE_MODEL overrides",
			"Remove the wire-model override or connector inference, or pin concrete sub-agent models.")
	}
	args := customAWFArgs(data)
	if hasEnabledAWFArg(args, "--enable-dind") || slices.ContainsFunc(args, func(arg string) bool {
		name, _, _ := strings.Cut(arg, "=")
		return name == "--container-runtime"
	}) {
		return NewValidationError("sandbox.agent.args", "", "sub-agent model routing does not support custom runtime or Docker-in-Docker arguments",
			"Use sandbox.agent.runtime to select a supported runtime, or pin concrete sub-agent models.")
	}
	config := data.EngineConfig
	if config.IsInlineDefinition || config.InlineProviderID != "" || config.InlineProviderAuth != nil || config.InlineProviderRequest != nil ||
		config.Command != "" || config.HarnessScript != "" || config.InlineDriver != nil {
		return NewValidationError("engine", engineName,
			"sub-agent model routing requires the built-in engine launcher",
			"Remove custom engine commands, harnesses, inline providers, or drivers, or pin concrete sub-agent models.")
	}
	if config.Driver != "" && (engineID != string(constants.PiEngine) ||
		(config.Driver != "pi_agent_core_driver.cjs" && config.Driver != "pi_rpc_driver.cjs")) {
		return NewValidationError("engine.driver", config.Driver,
			"sub-agent model routing requires a built-in engine driver",
			"Remove engine.driver (or use Pi's built-in CLI, SDK, or RPC driver), or pin concrete sub-agent models.")
	}
	if _, err := subagentRoutingProvider(data, engineID); err != nil {
		return err
	}
	if len(routed) > maxRoutedSubAgentRoles {
		return NewValidationError("sub-agents", strconv.Itoa(len(routed)),
			fmt.Sprintf("sub-agent model routing supports at most %d routed inline sub-agents", maxRoutedSubAgentRoles),
			fmt.Sprintf("Reduce routed inline sub-agents to %d or fewer, or pin concrete models on some sub-agents.", maxRoutedSubAgentRoles))
	}
	for _, agent := range routed {
		field := fmt.Sprintf("sub-agent %q model", agent.name)
		if _, err := routerModelMode(field, agent.model); err != nil {
			return err
		}
		if strings.EqualFold(agent.role, "main") {
			return NewValidationError(fmt.Sprintf("sub-agent %q", agent.name), agent.role,
				"the sub-agent role name 'main' is reserved for the main agent",
				"Rename the inline sub-agent to a name other than 'main'.")
		}
		if len(agent.role) > maxRoutedSubAgentRoleLength || !routedSubAgentRolePattern.MatchString(agent.role) {
			return NewValidationError(fmt.Sprintf("sub-agent %q", agent.name), agent.role,
				"invalid routed sub-agent role name",
				fmt.Sprintf("Use a role name of 1 to %d characters starting with a letter or digit and matching [A-Za-z0-9_.:/-].", maxRoutedSubAgentRoleLength))
		}
		if roleCounts[agent.role] > 1 {
			return NewValidationError(fmt.Sprintf("sub-agent %q", agent.name), agent.role,
				fmt.Sprintf("duplicate routed sub-agent role name %q", agent.role),
				"Give each routed inline sub-agent a distinct name.")
		}
		// Activation replaces the description on Copilot and Claude; Codex requires a body at launch.
		needsBody := engineID != string(constants.PiEngine)
		if agent.body == "" && (needsBody || agent.description == "") {
			return NewValidationError(fmt.Sprintf("sub-agent %q", agent.name), agent.model,
				"routed inline sub-agents require non-empty instructions for startup classification",
				"Add instructions after the sub-agent's frontmatter, or pin a concrete model.")
		}
	}
	return nil
}
