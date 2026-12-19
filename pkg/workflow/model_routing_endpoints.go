package workflow

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/syncutil"
	"github.com/github/gh-aw/pkg/workflow/actioncache"
	"github.com/github/gh-aw/pkg/workflow/conditions"
)

//go:embed data/model_routing_engines.json
var builtinModelRoutingEnginesJSON []byte

type modelRoutingEnginesFile struct {
	Version          string                                 `json:"version"`
	Description      string                                 `json:"description"`
	ReasoningEfforts []string                               `json:"reasoning_efforts"`
	Endpoints        []string                               `json:"endpoints"`
	Engines          map[string]parser.EngineModelSelection `json:"engines"`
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

// getModelRoutingEngineCapability returns the static capability entry for an engine.
// Panics on invalid embedded model_routing_engines.json data.
func getModelRoutingEngineCapability(engineName string) (parser.EngineModelSelection, bool) {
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

// engineUsesDeclarativeTierSelector reports whether a declarative engine has
// opted into AWF's non-routed POST /select-model path in model_routing_engines.json.
func engineUsesDeclarativeTierSelector(engineName string) bool {
	cap, ok := getModelRoutingEngineCapability(engineName)
	return ok && len(cap.SelectorProviders) > 0
}

// piConfiguredModelEndpoint maps a static Pi engine.config.model.api value to its
// canonical AWF routing endpoint path, or returns "" when unset or unmapped.
func piConfiguredModelEndpoint(data *EngineRun) string {
	if data == nil || data.EngineConfig() == nil || data.EngineConfig().Config == "" {
		return ""
	}
	var parsed struct {
		Model struct {
			API string `json:"api"`
		} `json:"model"`
	}
	if err := decodeModelRoutingJSONDocument(data.EngineConfig().Config, &parsed); err != nil {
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

func copilotSDKRoutingEndpoint(data *EngineRun) string {
	if data != nil && isCopilotSDKMode(data) && data.EngineConfig() != nil && data.EngineConfig().LLMProvider == LLMProviderAnthropic {
		return "/v1/messages"
	}
	return ""
}

// modelRoutingEngineEndpointsForWorkflow returns the static AWF routing endpoints
// from data/model_routing_engines.json narrowed by workflow configuration (shared
// across routed and non-routed launches).
func modelRoutingEngineEndpointsForWorkflow(engineName string, data *EngineRun) []string {
	normalized := strings.ToLower(engineName)
	cap, ok := getModelRoutingEngineCapability(normalized)
	if !ok {
		return nil
	}
	if endpoint := builtinEnginePolicies[normalized].routing.configuredEndpoint; endpoint != nil {
		if ep := endpoint(data); ep != "" {
			return []string{ep}
		}
	}
	return slices.Clone(cap.Endpoints)
}

// modelRoutingEngineSupportedEffortsForWorkflow returns the AWF supported reasoning
// efforts from data/model_routing_engines.json narrowed by any version-gated subset
// configured for the workflow.
func modelRoutingEngineSupportedEffortsForWorkflow(engineName string, data *EngineRun) []string {
	cap, ok := getModelRoutingEngineCapability(engineName)
	if !ok {
		return nil
	}
	if len(cap.EffortMinVersions) == 0 || data == nil || data.EngineConfig() == nil {
		return slices.Clone(cap.SupportedEfforts)
	}
	version := strings.TrimSpace(data.EngineConfig().Version)
	if version == "" || strings.EqualFold(version, "latest") {
		return slices.Clone(cap.SupportedEfforts)
	}
	efforts := make([]string, 0, len(cap.SupportedEfforts))
	for _, effort := range cap.SupportedEfforts {
		if minVersion, gated := cap.EffortMinVersions[effort]; gated && (conditions.IsExpression(version) || !versionAtLeast(version, "", minVersion)) {
			continue
		}
		efforts = append(efforts, effort)
	}
	return efforts
}

type apiProxyFeatureCheck uint8

const (
	// apiProxyCheckOptionalImage checks the effective AWF release and any
	// custom sandbox.agent.images.api-proxy override, without requiring
	// ModelRouting to be enabled or a custom proxy image to be set.
	apiProxyCheckOptionalImage apiProxyFeatureCheck = iota
	// apiProxyCheckRoutedImage requires ModelRouting to be enabled and checks
	// both the effective AWF release and a readable, non-"latest" semver tag
	// on the resolved sandbox api-proxy image.
	apiProxyCheckRoutedImage
)

// apiProxySupportsVersion reports whether the workflow's effective AWF release
// and api-proxy image are at least minVersion (rejecting unpinned "latest").
func apiProxySupportsVersion(input engineInput, minVersion constants.Version, check apiProxyFeatureCheck) bool {
	data := engineSettings(input)
	return apiProxySupportsVersionWithCache(data, minVersion, check, nil)
}

func apiProxySupportsVersionWithCache(input engineInput, minVersion constants.Version, check apiProxyFeatureCheck, cache *actioncache.ActionCache) bool {
	data := engineSettings(input)
	if check == apiProxyCheckRoutedImage && !isModelRoutingEnabled(data) {
		return false
	}
	firewall := getFirewallConfig(data)
	if (firewall != nil && strings.EqualFold(strings.TrimSpace(firewall.Version), "latest")) ||
		!awfVersionAtLeast(firewall, minVersion) {
		return false
	}
	var image string
	if check == apiProxyCheckRoutedImage {
		image = getSandboxAgentImagesWithCache(data, cache)[awfImageRoleAPIProxy]
	} else if agentConfig := getAgentConfig(data); agentConfig != nil {
		image = agentConfig.Images[awfImageRoleAPIProxy]
	}
	if image == "" {
		return check == apiProxyCheckOptionalImage
	}
	tag, found := imageReferenceTag(image)
	return found && !strings.EqualFold(tag, "latest") &&
		versionAtLeast(tag, "", string(minVersion))
}

// apiProxySupportsModelSelector reports whether the workflow's effective AWF
// release and apiProxy image support the v0.29.22+ POST /select-model endpoint
// (and supportedEfforts), callable before or without ModelRouting enabled.
func apiProxySupportsModelSelector(input engineInput) bool {
	data := engineSettings(input)
	return apiProxySupportsVersion(data, constants.AWFRoutingSupportedEffortsMinVersion, apiProxyCheckOptionalImage)
}

func apiProxySupportsRoutingEfforts(data *WorkflowData) bool {
	return apiProxySupportsRoutingEffortsWithCache(data, nil)
}

func apiProxySupportsRoutingEffortsWithCache(input engineInput, cache *actioncache.ActionCache) bool {
	data := engineSettings(input)
	return apiProxySupportsVersionWithCache(data, constants.AWFRoutingSupportedEffortsMinVersion, apiProxyCheckRoutedImage, cache)
}

// apiProxySupportsRoutingFallback reports whether the workflow's effective AWF
// release and apiProxy image support router fallback (AWF v0.29.21+). Unlike
// apiProxySupportsRoutingEndpoints, it can be called before ModelRouting is
// enabled during implicit default and authored model: auto eligibility checks.
func apiProxySupportsRoutingFallback(data *WorkflowData) bool {
	return apiProxySupportsVersion(data, constants.AWFModelRoutingFallbackMinVersion, apiProxyCheckOptionalImage)
}

// apiProxySupportsRoutingEndpoints reports whether both the effective AWF release
// and its apiProxy image support apiProxy.routing.endpoints (AWF v0.29.21+).
func apiProxySupportsRoutingEndpoints(data *WorkflowData) bool {
	return apiProxySupportsRoutingEndpointsWithCache(data, nil)
}

func apiProxySupportsRoutingEndpointsWithCache(input engineInput, cache *actioncache.ActionCache) bool {
	data := engineSettings(input)
	return apiProxySupportsVersionWithCache(data, constants.AWFModelRoutingFallbackMinVersion, apiProxyCheckRoutedImage, cache)
}
