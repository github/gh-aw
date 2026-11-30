package workflow

import (
	"encoding/json"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
)

// piConfiguredModelEndpoint maps a static Pi engine.config.model.api value to its
// canonical AWF routing endpoint path, or returns "" when unset or unmapped.
func piConfiguredModelEndpoint(data *WorkflowData) string {
	if data == nil || data.EngineConfig == nil || data.EngineConfig.Config == "" {
		return ""
	}
	var parsed struct {
		Model struct {
			API string `json:"api"`
		} `json:"model"`
	}
	if err := json.Unmarshal([]byte(data.EngineConfig.Config), &parsed); err != nil {
		return ""
	}
	switch strings.TrimSpace(parsed.Model.API) {
	case "anthropic-messages":
		return "/v1/messages"
	case "openai-responses":
		return "/responses"
	case "openai-completions":
		return "/chat/completions"
	default:
		return ""
	}
}

// modelRoutingEngineEndpointsForWorkflow returns the static AWF routing endpoints
// for an engine and workflow configuration (shared across routed and non-routed launches).
func modelRoutingEngineEndpointsForWorkflow(engineName string, data *WorkflowData) []string {
	switch strings.ToLower(engineName) {
	case "copilot":
		if data != nil && isCopilotSDKMode(data) && data.EngineConfig != nil && data.EngineConfig.LLMProvider == LLMProviderAnthropic {
			return []string{"/v1/messages"}
		}
		return []string{"/responses", "/chat/completions"}
	case "claude":
		return []string{"/v1/messages"}
	case "codex":
		return []string{"/responses"}
	case "pi":
		if ep := piConfiguredModelEndpoint(data); ep != "" {
			return []string{ep}
		}
		return []string{"/v1/messages", "/responses", "/chat/completions"}
	default:
		return nil
	}
}

// modelRoutingEngineSupportedEfforts matches mapAWFRoutingEffort in awf_model_routing.cjs.
func modelRoutingEngineSupportedEfforts(engineName string) []string {
	return modelRoutingEngineSupportedEffortsForWorkflow(engineName, nil)
}

// modelRoutingEngineSupportedEffortsForWorkflow returns the static AWF supported
// reasoning efforts for an engine and workflow configuration (Pi 1.0 to 1.2 excludes max).
func modelRoutingEngineSupportedEffortsForWorkflow(engineName string, data *WorkflowData) []string {
	switch strings.ToLower(engineName) {
	case "claude":
		return []string{"low", "medium", "high", "xhigh", "max"}
	case "pi":
		if data != nil && data.EngineConfig != nil {
			version := strings.TrimSpace(data.EngineConfig.Version)
			if version != "" && !strings.EqualFold(version, "latest") &&
				(isExpression(version) || !versionAtLeast(version, string(constants.DefaultPiVersion), "1.3.0")) {
				return []string{"none", "minimal", "low", "medium", "high", "xhigh"}
			}
		}
		return []string{"none", "minimal", "low", "medium", "high", "xhigh", "max"}
	case "copilot", "codex":
		return []string{"none", "minimal", "low", "medium", "high", "xhigh", "max"}
	default:
		return nil
	}
}

// apiProxySupportsModelSelector reports whether the workflow's effective AWF
// release and apiProxy image support the v0.29.22+ POST /select-model endpoint
// (and supportedEfforts), callable before or without ModelRouting enabled.
func apiProxySupportsModelSelector(data *WorkflowData) bool {
	firewall := getFirewallConfig(data)
	if (firewall != nil && strings.EqualFold(strings.TrimSpace(firewall.Version), "latest")) ||
		!awfVersionAtLeast(firewall, constants.AWFRoutingSupportedEffortsMinVersion) {
		return false
	}
	if agentConfig := getAgentConfig(data); agentConfig != nil {
		if image := agentConfig.Images[awfImageRoleAPIProxy]; image != "" {
			tag, found := imageReferenceTag(image)
			return found && !strings.EqualFold(tag, "latest") &&
				versionAtLeast(tag, "", string(constants.AWFRoutingSupportedEffortsMinVersion))
		}
	}
	return true
}

func apiProxySupportsRoutingEfforts(data *WorkflowData) bool {
	if !apiProxySupportsRoutingEndpoints(data) ||
		!awfVersionAtLeast(getFirewallConfig(data), constants.AWFRoutingSupportedEffortsMinVersion) {
		return false
	}
	tag, found := imageReferenceTag(getSandboxAgentImages(data)[awfImageRoleAPIProxy])
	return found && versionAtLeast(tag, "", string(constants.AWFRoutingSupportedEffortsMinVersion))
}

// apiProxySupportsRoutingFallback reports whether the workflow's effective AWF
// release and apiProxy image support router fallback (AWF v0.29.21+). Unlike
// apiProxySupportsRoutingEndpoints, it can be called before ModelRouting is
// enabled during implicit default and authored model: auto eligibility checks.
func apiProxySupportsRoutingFallback(data *WorkflowData) bool {
	firewall := getFirewallConfig(data)
	if (firewall != nil && strings.EqualFold(strings.TrimSpace(firewall.Version), "latest")) ||
		!awfVersionAtLeast(firewall, constants.AWFModelRoutingFallbackMinVersion) {
		return false
	}
	if agentConfig := getAgentConfig(data); agentConfig != nil {
		if image := agentConfig.Images[awfImageRoleAPIProxy]; image != "" {
			tag, found := imageReferenceTag(image)
			return found && !strings.EqualFold(tag, "latest") &&
				versionAtLeast(tag, "", string(constants.AWFModelRoutingFallbackMinVersion))
		}
	}
	return true
}

// apiProxySupportsRoutingEndpoints reports whether both the effective AWF release
// and its apiProxy image support apiProxy.routing.endpoints (AWF v0.29.21+).
func apiProxySupportsRoutingEndpoints(data *WorkflowData) bool {
	if !isModelRoutingEnabled(data) {
		return false
	}
	firewall := getFirewallConfig(data)
	if (firewall != nil && strings.EqualFold(strings.TrimSpace(firewall.Version), "latest")) ||
		!awfVersionAtLeast(firewall, constants.AWFModelRoutingFallbackMinVersion) {
		return false
	}
	image := getSandboxAgentImages(data)[awfImageRoleAPIProxy]
	tag, found := imageReferenceTag(image)
	return found && !strings.EqualFold(tag, "latest") &&
		versionAtLeast(tag, "", string(constants.AWFModelRoutingFallbackMinVersion))
}
