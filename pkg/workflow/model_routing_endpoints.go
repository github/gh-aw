package workflow

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/syncutil"
)

//go:embed data/model_routing_engines.json
var builtinModelRoutingEnginesJSON []byte

type modelRoutingEngineCapability struct {
	Endpoints             []string          `json:"endpoints"`
	AllowEndpointOverride bool              `json:"allow_endpoint_override"`
	CandidateModels       []string          `json:"candidate_models,omitempty"`
	SupportedEfforts      []string          `json:"supported_efforts"`
	EffortMinVersions     map[string]string `json:"effort_min_versions,omitempty"`
	EffortMap             map[string]string `json:"effort_map,omitempty"`
}

type modelRoutingEnginesFile struct {
	Version          string                                  `json:"version"`
	Description      string                                  `json:"description"`
	ReasoningEfforts []string                                `json:"reasoning_efforts"`
	Endpoints        []string                                `json:"endpoints"`
	Engines          map[string]modelRoutingEngineCapability `json:"engines"`
}

var builtinModelRoutingEnginesLoader syncutil.OnceLoader[*modelRoutingEnginesFile]

func loadModelRoutingEngines() (*modelRoutingEnginesFile, error) {
	return builtinModelRoutingEnginesLoader.Get(func() (*modelRoutingEnginesFile, error) {
		var data modelRoutingEnginesFile
		if err := json.Unmarshal(builtinModelRoutingEnginesJSON, &data); err != nil {
			return nil, fmt.Errorf("BUG: workflow: could not parse embedded model_routing_engines.json: %w (expected valid JSON matching the engine capability schema; run 'make build' to rebuild with the latest data)", err)
		}
		return &data, nil
	})
}

// getModelRoutingEngineCapability returns the static capability entry for a built-in engine.
// Panics on invalid embedded model_routing_engines.json data.
func getModelRoutingEngineCapability(engineName string) (modelRoutingEngineCapability, bool) {
	table, err := loadModelRoutingEngines()
	if err != nil {
		// Build-time invariant: model_routing_engines.json is embedded at compile time and
		// validated by TestModelRoutingEnginesTable; a real unmarshal failure here can only
		// follow a corrupted release build, never dynamic user input.
		panic(err)
	}
	cap, ok := table.Engines[strings.ToLower(engineName)]
	return cap, ok
}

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
	if err := json.Unmarshal([]byte(data.EngineConfig.Config), &parsed); err != nil { //nolint:jsonunmarshalbytesconversion // Small configuration requires whole-document validation.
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
// from data/model_routing_engines.json narrowed by workflow configuration (shared
// across routed and non-routed launches).
func modelRoutingEngineEndpointsForWorkflow(engineName string, data *WorkflowData) []string {
	normalized := strings.ToLower(engineName)
	cap, ok := getModelRoutingEngineCapability(normalized)
	if !ok {
		return nil
	}
	switch normalized {
	case "copilot":
		if data != nil && isCopilotSDKMode(data) && data.EngineConfig != nil && data.EngineConfig.LLMProvider == LLMProviderAnthropic {
			return []string{"/v1/messages"}
		}
	case "pi":
		if ep := piConfiguredModelEndpoint(data); ep != "" {
			return []string{ep}
		}
	}
	return slices.Clone(cap.Endpoints)
}

// modelRoutingEngineSupportedEffortsForWorkflow returns the AWF supported reasoning
// efforts from data/model_routing_engines.json narrowed by any version-gated subset
// configured for the workflow.
func modelRoutingEngineSupportedEffortsForWorkflow(engineName string, data *WorkflowData) []string {
	cap, ok := getModelRoutingEngineCapability(engineName)
	if !ok {
		return nil
	}
	if len(cap.EffortMinVersions) == 0 || data == nil || data.EngineConfig == nil {
		return slices.Clone(cap.SupportedEfforts)
	}
	version := strings.TrimSpace(data.EngineConfig.Version)
	if version == "" || strings.EqualFold(version, "latest") {
		return slices.Clone(cap.SupportedEfforts)
	}
	efforts := make([]string, 0, len(cap.SupportedEfforts))
	for _, effort := range cap.SupportedEfforts {
		if minVersion, gated := cap.EffortMinVersions[effort]; gated && (isExpression(version) || !versionAtLeast(version, "", minVersion)) {
			continue
		}
		efforts = append(efforts, effort)
	}
	return efforts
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
