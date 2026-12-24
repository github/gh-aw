package workflow

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/connectors"
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/workflow/engineconfig"
	"github.com/github/gh-aw/pkg/workflow/feature/modelpolicy"
	"github.com/github/gh-aw/pkg/workflow/model"
)

type ConnectorInferenceSelection = model.ConnectorInferenceSelection

type ResolvedConnectorInference = model.ResolvedConnectorInference

// connectorInferenceAllowedDomains returns firewall hosts required by selected connector inference profiles.
func connectorInferenceAllowedDomains(data *EngineRun) []string {
	if data == nil {
		return nil
	}
	return data.ConnectorDomains()
}

var connectorInferenceConflictFields = []string{
	"auth", "provider", "model-provider", "runtime", "api-target", "config",
	"args", "model-routing", "fallback-models", "driver", "command",
}

func consumeConnectorInferenceSelection(frontmatter, registrations map[string]any) error {
	for _, alias := range sliceutil.SortedKeys(registrations) {
		if registration, ok := registrations[alias].(map[string]any); ok {
			if _, authored := registration["selected-inference"]; authored {
				return fmt.Errorf("connectors.%s.selected-inference is internal; select inference with the main workflow's engine.inference", alias)
			}
		}
	}
	raw, selected := decodeConnectorInferenceSelection(frontmatter)
	if !selected {
		return nil
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		return err
	}
	var selection ConnectorInferenceSelection
	if err := connectors.Decode(encoded, &selection); err != nil {
		return fmt.Errorf("engine.inference: %w", err)
	}
	if !connectorNamePattern.MatchString(selection.Connector) || !connectorNamePattern.MatchString(selection.Profile) ||
		selection.Model == "" || len(selection.Model) > 256 || strings.ContainsAny(selection.Model, "*${}\r\n\t") || strings.TrimSpace(selection.Model) != selection.Model {
		return errors.New("engine.inference requires exact connector, profile and literal model names")
	}
	registration, ok := registrations[selection.Connector].(map[string]any)
	if !ok {
		return fmt.Errorf("engine.inference references unknown connector %q; import its declaration first", selection.Connector)
	}
	registration["selected-inference"] = raw
	return nil
}

func resolveConnectorInference(alias string, registration ConnectorRegistration) (*ResolvedConnectorInference, error) {
	if err := validateConnectorAzureOIDC(alias, registration); err != nil {
		return nil, err
	}
	if err := validateConnectorInferenceProfiles(registration); err != nil {
		return nil, err
	}
	selection := registration.Inference
	if selection == nil {
		return nil, nil
	}
	if registration.Spec == nil || selection.Connector != alias {
		return nil, errors.New("inference requires an inline declaration and matching connector selection")
	}
	profile, ok := registration.Spec.Inference[selection.Profile]
	if !ok {
		return nil, fmt.Errorf("unknown inference profile %q", selection.Profile)
	}
	if !slices.Contains(registration.Resources[profile.Models], selection.Model) {
		return nil, fmt.Errorf("inference model %q is outside approved resources %q", selection.Model, profile.Models)
	}
	if _, ok := registration.Credentials[profile.Credential]; !ok {
		return nil, errors.New("selected inference profile has no credential reference")
	}
	endpoint, err := url.Parse(registration.Spec.Endpoints[profile.Endpoint])
	if err != nil || endpoint.Hostname() == "" {
		return nil, errors.New("inference endpoint must reference a declared HTTPS origin")
	}
	// Selecting the profile approves egress to its endpoint; importing alone does not.
	result := &ResolvedConnectorInference{Selection: *selection, AllowedDomains: []string{endpoint.Hostname()}, Env: map[string]string{
		"COPILOT_PROVIDER_BASE_URL":   strings.TrimSuffix(endpoint.String(), "/") + profile.Path,
		"COPILOT_PROVIDER_TYPE":       "openai",
		"COPILOT_PROVIDER_WIRE_MODEL": selection.Model,
	}, ModelCatalogDisabled: profile.ModelCatalog != nil && !*profile.ModelCatalog}
	switch profile.Protocol {
	case "openai-responses":
		result.Env["COPILOT_PROVIDER_WIRE_API"] = "responses"
	case "openai-chat-completions":
		result.Env["COPILOT_PROVIDER_WIRE_API"] = "completions"
	default:
		return nil, fmt.Errorf("unsupported inference protocol %q", profile.Protocol)
	}
	if azure := registration.AzureOIDC[profile.Credential]; azure != nil {
		result.Auth = azure.EngineAuth()
		result.AllowedDomains = append(result.AllowedDomains, azure.LoginHost())
	} else {
		result.Env["COPILOT_PROVIDER_API_KEY"] = "${{ secrets." + registration.Credentials[profile.Credential].Secret + " }}"
	}
	return result, nil
}

func validateConnectorInferenceProfiles(registration ConnectorRegistration) error {
	if registration.Spec == nil {
		return nil
	}
	for _, name := range sliceutil.SortedKeys(registration.Spec.Inference) {
		profile := registration.Spec.Inference[name]
		if _, exists := registration.Resources[profile.Models]; !exists || len(registration.Resources[profile.Models]) == 0 {
			return fmt.Errorf("inference %q requires a nonempty model resource collection %q", name, profile.Models)
		}
		credential := profile.Credential
		if registration.GitHubApps[credential] != nil || registration.OIDCTokens[credential] != nil ||
			(registration.AzureOIDC[credential] == nil && registration.Credentials[credential].Secret == "") {
			return fmt.Errorf("inference %q requires a stored token or Azure OIDC credential", name)
		}
	}
	return nil
}

func applyWorkflowConnectorInference(
	mainEngine *engineconfig.Declaration,
	topLevelEnv any,
	mainModelPolicy modelpolicy.Config,
	configs map[string]*WorkflowConnector,
) error {
	for _, alias := range sliceutil.SortedKeys(configs) {
		config := configs[alias]
		if config != nil && config.Inference != nil {
			if err := applyConnectorInferenceToEngine(mainEngine, topLevelEnv, mainModelPolicy, config.Inference); err != nil {
				return err
			}
		}
	}
	return nil
}

func applyConnectorInferenceToEngine(
	mainEngine *engineconfig.Declaration,
	topLevelEnv any,
	mainModelPolicy modelpolicy.Config,
	inference *ResolvedConnectorInference,
) error {
	inference.AuthExpanded = false
	if mainEngine == nil || !mainEngine.HasObject || (mainEngine.Setting != "" && mainEngine.Setting != "copilot") {
		return errors.New("engine.inference currently supports only the copilot engine")
	}
	for _, field := range connectorInferenceConflictFields {
		if slices.Contains(mainEngine.Fields, field) {
			return fmt.Errorf("engine.%s conflicts with connector-owned inference configuration", field)
		}
	}
	if mainModelPolicy.RoutingDeclared {
		return errors.New("model-routing conflicts with connector inference model grants")
	}
	if mainEngine.Config != nil {
		for _, key := range sliceutil.SortedKeys(mainEngine.Config.Env) {
			if connectorInferenceEnvKey(key) {
				return fmt.Errorf("environment variable %s conflicts with connector-owned inference", key)
			}
		}
	}
	if env, ok := topLevelEnv.(map[string]any); ok {
		for _, key := range sliceutil.SortedKeys(env) {
			if connectorInferenceEnvKey(key) {
				return fmt.Errorf("environment variable %s conflicts with connector-owned inference", key)
			}
		}
	}
	if mainEngine.Config == nil {
		mainEngine.Config = &EngineConfig{}
	}
	if inference.ModelCatalogDisabled {
		if mainEngine.ModelCatalogExplicit != nil && *mainEngine.ModelCatalogExplicit {
			return errors.New("engine.model-catalog: true conflicts with a connector inference profile that has no model catalogue")
		}
		mainEngine.Config.ModelCatalogDisabled = true
	}
	if mainEngine.Config.Env == nil {
		mainEngine.Config.Env = make(map[string]string, len(inference.Env))
	}
	maps.Copy(mainEngine.Config.Env, inference.Env)
	if mainEngine.AuthoredEnv == nil {
		mainEngine.AuthoredEnv = make(map[string]string, len(inference.Env))
	}
	maps.Copy(mainEngine.AuthoredEnv, inference.Env)
	if inference.Auth != nil {
		authCopy := *inference.Auth
		mainEngine.Config.Auth = &authCopy
		engineconfig.ApplyAuthEnv(mainEngine.Config)
		inference.AuthExpanded = true
	}
	mainEngine.Setting = "copilot"
	mainEngine.Config.ID = "copilot"
	mainEngine.SelectsEngine = true
	mainEngine.CanPinGitHubProviderLocally = true
	return nil
}

func connectorInferenceEnvKey(key string) bool {
	return strings.HasPrefix(key, "COPILOT_PROVIDER_") || strings.HasPrefix(key, "AWF_AUTH_") ||
		strings.HasPrefix(key, "OPENAI_") || strings.HasPrefix(key, "ANTHROPIC_") ||
		key == "GITHUB_COPILOT_BASE_URL" || key == "COPILOT_MODEL"
}

func usesConnectorInference(input engineInput) bool {
	data := engineSettings(input)
	return data != nil && data.UsesConnectorInference()
}

type connectorInferenceAuthProvenance = model.ConnectorInferenceAuthProvenance

// Only the effective auth installed by the selected profile can generate a grant.
func usesConnectorInferenceOIDC(data *WorkflowData) bool {
	if data == nil || data.Engine == nil || data.Connectors.InferenceAuth == nil {
		return false
	}
	auth := data.Engine.Auth
	provenance := data.Connectors.InferenceAuth
	if auth == nil || auth != provenance.Auth || auth.Type != "github-oidc" || auth.Provider != "azure" {
		return false
	}
	inference := provenance.Inference
	connector := data.Connectors.Resolved[inference.Selection.Connector]
	return connector != nil && connector.Inference == inference && inference.Auth != nil && *inference.Auth == *auth
}

func (c *resolver) validateConnectorInferenceConsumers(data *WorkflowData) error {
	if !usesConnectorInference(data) {
		return nil
	}
	if usesConnectorInferenceOIDC(data) {
		if !workflowFirewallEnabled(data) || !awfSupportsExcludeEnv(effectiveFirewallConfig(data.Sandbox, data.Network)) {
			return fmt.Errorf("connector inference using Azure OIDC requires an enabled AWF sandbox at version %s or newer to exclude Actions OIDC credentials", constants.AWFExcludeEnvMinVersion)
		}
	}
	if agent := data.Sandbox.Agent; agent != nil {
		if agent.ModelFallback != nil && *agent.ModelFallback != "false" {
			return errors.New("sandbox.agent.model-fallback must be false for connector inference")
		}
		for _, key := range sliceutil.SortedKeys(agent.Env) {
			if connectorInferenceEnvKey(key) {
				return fmt.Errorf("sandbox.agent.env.%s conflicts with connector-owned inference", key)
			}
		}
		if target := agent.Targets["copilot"]; target != nil && (target.AuthHeader != "" || len(target.ExtraBodyFields) != 0) {
			return errors.New("sandbox.agent.targets.copilot auth-header and extra-body-fields overrides conflict with connector inference")
		}
	}
	if data.SafeOutputs == nil || data.SafeOutputs.ThreatDetection == nil || c.getThreatDetectionEngineID(data) != ResolveEngineID(data) {
		return nil
	}
	detector := data.SafeOutputs.ThreatDetection
	if detector.HasRunnableDetection() && (detector.Model != "" || detector.EngineConfig != nil) {
		return errors.New("safe-outputs.threat-detection cannot override an engine that inherits connector inference; use a different detector engine")
	}
	return nil
}

func resolveConnectorInferenceAuth(configs map[string]*WorkflowConnector, engine *EngineConfig, modelName string, importedEnvSources map[string]string) (*connectorInferenceAuthProvenance, error) {
	var selected *ResolvedConnectorInference
	for alias, config := range configs {
		inference := config.Inference
		if inference == nil {
			continue
		}
		for key, source := range importedEnvSources {
			if connectorInferenceEnvKey(key) {
				return nil, fmt.Errorf("environment variable %s from import %q conflicts with connector-owned inference", key, source)
			}
		}
		if engine == nil || engine.ID != "copilot" {
			return nil, errors.New("connector inference requires the copilot engine after import merging")
		}
		if engine.CopilotSDK {
			return nil, errors.New("engine.copilot-sdk cannot preserve the granted wire model for connector inference")
		}
		if engine.ModelRouting != nil || len(engine.FallbackModels) != 0 || engine.APITarget != "" || len(engine.Args) != 0 ||
			engine.Config != "" || engine.IsInlineDefinition || engine.LLMProvider != "" || engine.Driver != "" ||
			engine.InlineDriver != nil || engine.Command != "" || engine.HarnessScript != "" {
			return nil, errors.New("imported engine routing or provider overrides conflict with connector-owned inference")
		}
		if modelName == "" || strings.Contains(modelName, "${{") || isReservedRouterModelName(modelName) {
			return nil, errors.New("connector inference requires explicit literal engine.model metadata, not a router or expression")
		}
		expected := &EngineConfig{Env: map[string]string{}, Auth: inference.Auth}
		maps.Copy(expected.Env, inference.Env)
		engineconfig.ApplyAuthEnv(expected)
		for key, value := range engine.Env {
			if want, allowed := expected.Env[key]; connectorInferenceEnvKey(key) && (!allowed || want != value) {
				return nil, fmt.Errorf("imported engine environment %s conflicts with connector-owned inference", key)
			}
		}
		if (engine.Auth == nil) != (inference.Auth == nil) || (engine.Auth != nil && *engine.Auth != *inference.Auth) {
			return nil, errors.New("imported engine.auth conflicts with connector-owned inference")
		}
		if inference.Auth != nil && inference.AuthExpanded && inference.Selection.Connector == alias {
			selected = inference
		}
	}
	if selected != nil {
		return &connectorInferenceAuthProvenance{Inference: selected, Auth: engine.Auth}, nil
	}
	return nil, nil
}
