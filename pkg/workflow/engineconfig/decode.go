// Package engineconfig reads a single authored engine value without resolving or registering an engine.
package engineconfig

import (
	"fmt"
	"maps"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/typeutil"
	"github.com/github/gh-aw/pkg/workflow/feature/budgets"
	"github.com/github/gh-aw/pkg/workflow/model/engine"
)

var engineLog = logger.New("workflow:engine")

const InlineDriverDir = ".gh-aw/copilot-sdk"
const InlineDriverWrapperPath = InlineDriverDir + "/inline-driver"

// Decode returns the engine ID, authored settings and model choice. Field
// errors stay on the config until the caller's normal validation phase.
func Decode(value any, topLevelModel string) (string, *engine.EngineConfig, string) {
	switch v := value.(type) {
	case string:
		engineLog.Printf("Found engine in string format: %s", v)
		return v, &engine.EngineConfig{ID: v}, topLevelModel
	case map[string]any:
		return extractObjectEngineConfig(v, topLevelModel)
	}
	if topLevelModel != "" {
		return "", &engine.EngineConfig{}, topLevelModel
	}
	engineLog.Print("No engine configuration found in frontmatter")
	return "", nil, ""
}

func extractObjectEngineConfig(engineObj map[string]any, topLevelModel string) (string, *engine.EngineConfig, string) {
	engineLog.Print("Found engine in object format, parsing configuration")
	if pi, ok := engineObj["pi"].(map[string]any); ok {
		options := make(map[string]any, len(pi)+1)
		maps.Copy(options, pi)
		options["id"] = "pi"
		return extractReferencedEngineConfig(options, topLevelModel)
	}
	if runtime, hasRuntime := engineObj["runtime"]; hasRuntime {
		return extractInlineEngineConfig(runtime, engineObj, topLevelModel)
	}
	return extractReferencedEngineConfig(engineObj, topLevelModel)
}

func extractInlineEngineConfig(runtime any, engineObj map[string]any, topLevelModel string) (string, *engine.EngineConfig, string) {
	engineLog.Print("Found inline engine definition (engine.runtime sub-object)")
	config := &engine.EngineConfig{IsInlineDefinition: true}
	if runtimeObj, ok := runtime.(map[string]any); ok {
		if id, ok := runtimeObj["id"].(string); ok {
			config.ID = id
			engineLog.Printf("Inline engine runtime.id: %s", config.ID)
		}
		if version, hasVersion := runtimeObj["version"]; hasVersion {
			config.Version = stringutil.ParseVersionValue(version)
		}
	}
	resolvedModel := extractInlineProviderConfig(config, engineObj["provider"])
	applyInlineEngineFields(config, engineObj)
	resolvedModel = resolveEngineModel(engineObj, topLevelModel, resolvedModel)
	engineLog.Printf("Extracted inline engine definition: runtimeID=%s, providerID=%s", config.ID, config.InlineProviderID)
	return config.ID, config, resolvedModel
}

func extractInlineProviderConfig(config *engine.EngineConfig, provider any) string {
	switch providerTyped := provider.(type) {
	case string:
		config.InlineProviderID = string(normalizeEngineProvider(providerTyped))
	case map[string]any:
		if id, ok := providerTyped["id"].(string); ok {
			config.InlineProviderID = id
		}
		var model string
		if parsedModel, ok := providerTyped["model"].(string); ok {
			model = parsedModel
		}
		if authObj, ok := providerTyped["auth"].(map[string]any); ok {
			if authDef := parseNonEmptyAuthDefinition(authObj); authDef != nil {
				config.InlineProviderAuth = authDef
			}
		}
		if requestObj, ok := providerTyped["request"].(map[string]any); ok {
			config.InlineProviderRequest = parseRequestShape(requestObj)
		}
		return model
	}
	return ""
}

func parseNonEmptyAuthDefinition(authObj map[string]any) *engine.AuthDefinition {
	authDef := parseAuthDefinition(authObj)
	if authDef.Strategy != "" || authDef.Secret != "" || authDef.TokenURL != "" ||
		authDef.ClientIDRef != "" || authDef.ClientSecretRef != "" || authDef.HeaderName != "" ||
		authDef.TokenField != "" {
		return authDef
	}
	return nil
}

func applyInlineEngineFields(config *engine.EngineConfig, engineObj map[string]any) {
	applyEngineFeaturesField(config, engineObj)
	applyEngineDurableField(config, engineObj)
	applyEngineCooldownField(config, engineObj)
	applyEngineBareField(config, engineObj)
	applyEnginePermissionMode(config, engineObj)
	applyEngineContextWindowField(config, engineObj)
}

func extractReferencedEngineConfig(engineObj map[string]any, topLevelModel string) (string, *engine.EngineConfig, string) {
	config := &engine.EngineConfig{}
	if id, ok := engineObj["id"].(string); ok {
		config.ID = id
	}
	if version, hasVersion := engineObj["version"]; hasVersion {
		config.Version = stringutil.ParseVersionValue(version)
	}
	if digest, ok := engineObj["checksums-sha256"].(string); ok {
		config.ChecksumsSHA256 = digest
	}
	resolvedModel := resolveEngineModel(engineObj, topLevelModel, "")
	applyReferencedEngineFields(config, engineObj)
	engineLog.Printf("Extracted engine configuration: ID=%s", config.ID)
	return config.ID, config, resolvedModel
}

func applyReferencedEngineFields(config *engine.EngineConfig, engineObj map[string]any) {
	applyEngineFeaturesField(config, engineObj)
	applyEngineDurableField(config, engineObj)
	applyEngineCooldownField(config, engineObj)
	applyEngineProviderFields(config, engineObj)
	applyEnginePermissionMode(config, engineObj)
	applyEngineContextWindowField(config, engineObj)
	applyEngineModelRoutingField(config, engineObj)
	if models, ok := engineObj["fallback-models"].([]any); ok {
		for _, model := range models {
			if name, ok := model.(string); ok {
				config.FallbackModels = append(config.FallbackModels, name)
			}
		}
	}
	applyEngineTurnFields(config, engineObj)
	applyEngineConcurrencyField(config, engineObj)
	applyEngineStringFields(config, engineObj)
	applyEngineHarnessField(config, engineObj)
	applyEngineEnvField(config, engineObj)
	applyEngineAuthField(config, engineObj)
	applyEngineArgsField(config, engineObj)
	applyEngineMCPField(config, engineObj)
	applyEngineExtensionsField(config, engineObj)
	applyEngineBooleanFields(config, engineObj)
}

func applyEngineFeaturesField(config *engine.EngineConfig, engineObj map[string]any) {
	if value, exists := engineObj["features"]; exists {
		features, ok := value.(map[string]any)
		if !ok {
			config.FeaturesError = fmt.Errorf("engine.features must be an object, got %T", value)
			return
		}
		config.Features = maps.Clone(features)
	}
}

func applyEngineModelRoutingField(config *engine.EngineConfig, engineObj map[string]any) {
	if disabled, ok := engineObj["model-routing"].(bool); ok && !disabled {
		config.ModelRouting = nil
		config.ModelRoutingDisabled = true
		return
	}
	routing, ok := engineObj["model-routing"].(map[string]any)
	if !ok {
		return
	}
	modelRouting := &engine.CopilotModelRoutingConfig{}
	if goal, ok := routing["goal"].(string); ok {
		modelRouting.Goal = goal
	}
	if mode, ok := routing["mode"].(string); ok {
		modelRouting.Mode = mode
	}
	if models, ok := routing["allowed-models"].([]any); ok {
		modelRouting.AllowedModels = make([]string, 0, len(models))
		for _, model := range models {
			if modelName, ok := model.(string); ok {
				modelRouting.AllowedModels = append(modelRouting.AllowedModels, modelName)
			}
		}
	}
	config.ModelRouting = modelRouting
}

func resolveEngineModel(engineObj map[string]any, topLevelModel string, fallback string) string {
	if modelStr, ok := engineObj["model"].(string); ok && modelStr != "" {
		// engine.model is an explicit override for this engine instance and takes
		// precedence over the top-level model (e.g. threat-detection.engine.model
		// selecting a different model than the main agent engine).
		return modelStr
	}
	if topLevelModel != "" {
		return topLevelModel
	}
	return fallback
}

func applyEngineProviderFields(config *engine.EngineConfig, engineObj map[string]any) {
	if providerStr, ok := engineObj["model-provider"].(string); ok {
		config.LLMProvider = normalizeEngineProvider(providerStr)
	}
	if providerStr, ok := engineObj["provider"].(string); ok && !config.IsInlineDefinition {
		config.LLMProvider = normalizeEngineProvider(providerStr)
	}
}

func normalizeEngineProvider(provider string) engine.LLMProvider {
	return engine.LLMProvider(strings.ToLower(strings.TrimSpace(provider)))
}

func applyEnginePermissionMode(config *engine.EngineConfig, engineObj map[string]any) {
	if permissionMode, ok := engineObj["permission-mode"].(string); ok {
		config.PermissionMode = permissionMode
	}
}

func applyEngineContextWindowField(config *engine.EngineConfig, engineObj map[string]any) {
	if contextWindow, ok := engineObj["context-window"]; ok {
		config.ContextWindow = parsePositiveIntValue(contextWindow, "context-window")
	}
}

func applyEngineTurnFields(config *engine.EngineConfig, engineObj map[string]any) {
	if maxTurns, hasMaxTurns := engineObj["max-turns"]; hasMaxTurns {
		if parsed, err := budgets.DecodeMaxTurns(maxTurns); err == nil {
			config.DeprecatedMaxTurns = parsed
		}
	}
	if maxCont, hasMaxCont := engineObj["max-continuations"]; hasMaxCont {
		if val, ok := typeutil.ParseIntValue(maxCont); ok {
			config.MaxContinuations = val
		} else if maxContStr, ok := maxCont.(string); ok {
			if parsed, err := strconv.Atoi(maxContStr); err == nil {
				config.MaxContinuations = parsed
			}
		}
	}
}

func applyEngineConcurrencyField(config *engine.EngineConfig, engineObj map[string]any) {
	concurrency, hasConcurrency := engineObj["concurrency"]
	if !hasConcurrency {
		return
	}
	if concurrencyStr, ok := concurrency.(string); ok {
		config.Concurrency = fmt.Sprintf("concurrency:\n  group: \"%s\"", concurrencyStr)
		return
	}
	concurrencyObj, ok := concurrency.(map[string]any)
	if !ok {
		return
	}
	if groupStr, ok := concurrencyObj["group"].(string); ok {
		config.Concurrency = fmt.Sprintf("concurrency:\n  group: \"%s\"", groupStr)
	}
	if cancelBool, ok := concurrencyObj["cancel-in-progress"].(bool); ok && cancelBool && config.Concurrency != "" {
		config.Concurrency += "\n  cancel-in-progress: true"
	}
	if queueStr, ok := concurrencyObj["queue"].(string); ok && queueStr != "" && config.Concurrency != "" {
		config.Concurrency += "\n  queue: " + queueStr
	}
}

func applyEngineStringFields(config *engine.EngineConfig, engineObj map[string]any) {
	if userAgent, ok := engineObj["user-agent"].(string); ok {
		config.UserAgent = userAgent
	}
	if command, ok := engineObj["command"].(string); ok {
		config.Command = command
	}
	applyEngineDriverField(config, engineObj)
	if configStr, ok := engineObj["config"].(string); ok {
		config.Config = configStr
	}
	if agent, ok := engineObj["agent"].(string); ok {
		config.Agent = agent
		engineLog.Printf("Extracted agent identifier: %s", agent)
	}
	if apiTarget, ok := engineObj["api-target"].(string); ok && apiTarget != "" {
		config.APITarget = apiTarget
		engineLog.Printf("Extracted api-target: %s", config.APITarget)
	}
	if cwd, ok := engineObj["cwd"].(string); ok && cwd != "" {
		config.Cwd = cwd
		engineLog.Printf("Extracted engine.cwd: %s", config.Cwd)
	}
}

func applyEngineDriverField(config *engine.EngineConfig, engineObj map[string]any) {
	driverValue, exists := engineObj["driver"]
	if !exists {
		return
	}

	if driver, ok := driverValue.(string); ok {
		config.Driver = driver
		engineLog.Printf("Extracted engine.driver: %s", driver)
		return
	}

	driverMap, ok := driverValue.(map[string]any)
	if !ok {
		return
	}

	// Count how many runtime keys are present in the map. Multiple keys are
	// rejected via validateInlineEngineDriver; a single key is extracted.
	var matched []string
	for _, runtime := range []string{"node", "python", "go", "java"} {
		if _, ok := driverMap[runtime].(string); ok {
			matched = append(matched, runtime)
		}
	}

	if len(matched) == 0 {
		return
	}

	// Pick the first match. Validation will reject the map when len > 1.
	runtime := matched[0] //nolint:uncheckedsliceindex // The empty case returns above.
	source, ok := driverMap[runtime].(string)
	if !ok {
		return
	}
	// Preserve runtime even for empty source so validateInlineEngineDriver
	// can reject it with a clear error rather than silently bypassing checks.
	config.InlineDriver = &engine.InlineEngineDriver{
		Runtime:         runtime,
		Source:          source,
		MultipleRuntime: len(matched) > 1,
	}
	config.Driver = InlineDriverWrapperPath
	engineLog.Printf("Extracted inline engine.driver runtime: %s", runtime)
}

func applyEngineHarnessField(config *engine.EngineConfig, engineObj map[string]any) {
	harness, hasHarness := engineObj["harness"]
	if !hasHarness {
		return
	}
	switch h := harness.(type) {
	case string:
		config.HarnessScript = h
	case map[string]any:
		if use, ok := h["use"].(string); ok {
			config.HarnessScript = use
		}
		if v, ok := h["max-retries"]; ok {
			config.HarnessMaxRetries = parseHarnessMaxRetriesValue(v)
		}
		if v, ok := h["initial-delay-ms"]; ok {
			config.HarnessInitialDelayMs = parseIntOrExpressionValue(v, 1, "harness.initial-delay-ms")
		}
		if v, ok := h["backoff-multiplier"]; ok {
			config.HarnessBackoffMultiplier = parseIntOrExpressionValue(v, 1, "harness.backoff-multiplier")
		}
		if v, ok := h["max-delay-ms"]; ok {
			config.HarnessMaxDelayMs = parseIntOrExpressionValue(v, 1, "harness.max-delay-ms")
		}
		if v, ok := h["watchdog-timeout"]; ok {
			config.HarnessWatchdogTimeoutMs = parseHarnessWatchdogTimeoutValue(v)
		}
	}
}

// AuthoredEnv reads only explicit environment entries, before authentication defaults.
func AuthoredEnv(engineObj map[string]any) map[string]string {
	envMap, ok := engineObj["env"].(map[string]any)
	if !ok {
		return nil
	}
	env := make(map[string]string, len(envMap))
	for key, value := range envMap {
		if valueStr, ok := toEngineEnvValueString(value); ok {
			env[key] = valueStr
		}
	}
	return env
}

func applyEngineEnvField(config *engine.EngineConfig, engineObj map[string]any) {
	if env := AuthoredEnv(engineObj); env != nil {
		config.Env = env
	}
}

func applyEngineAuthField(config *engine.EngineConfig, engineObj map[string]any) {
	authObj, ok := engineObj["auth"].(map[string]any)
	if !ok {
		return
	}
	config.Auth = parseEngineAuthConfig(authObj)
	ApplyAuthEnv(config)
}

func applyEngineArgsField(config *engine.EngineConfig, engineObj map[string]any) {
	switch args := engineObj["args"].(type) {
	case []any:
		config.Args = make([]string, 0, len(args))
		for _, arg := range args {
			if argStr, ok := arg.(string); ok {
				config.Args = append(config.Args, argStr)
			}
		}
	case []string:
		config.Args = args
	}
}

func applyEngineMCPField(config *engine.EngineConfig, engineObj map[string]any) {
	mcpObj, ok := engineObj["mcp"].(map[string]any)
	if !ok {
		return
	}
	if sessionTimeout, ok := mcpObj["session-timeout"].(string); ok && sessionTimeout != "" {
		config.MCPSessionTimeout = sessionTimeout
		engineLog.Printf("Extracted engine.mcp.session-timeout: %s", config.MCPSessionTimeout)
	}
	if toolTimeout, ok := mcpObj["tool-timeout"].(string); ok && toolTimeout != "" {
		config.MCPToolTimeout = toolTimeout
		engineLog.Printf("Extracted engine.mcp.tool-timeout: %s", config.MCPToolTimeout)
	}
}

func applyEngineExtensionsField(config *engine.EngineConfig, engineObj map[string]any) {
	switch v := engineObj["extensions"].(type) {
	case []any:
		config.Extensions = make([]string, 0, len(v))
		for _, ext := range v {
			if extStr, ok := ext.(string); ok && extStr != "" {
				config.Extensions = append(config.Extensions, extStr)
			}
		}
	case []string:
		config.Extensions = make([]string, 0, len(v))
		for _, ext := range v {
			if ext != "" {
				config.Extensions = append(config.Extensions, ext)
			}
		}
	case nil:
		return
	default:
		engineLog.Printf("Unexpected type for engine.extensions: %T, ignoring", engineObj["extensions"])
		return
	}
	engineLog.Printf("Extracted engine.extensions: %v", config.Extensions)
}

func applyEngineBooleanFields(config *engine.EngineConfig, engineObj map[string]any) {
	applyEngineBareField(config, engineObj)
	applyEngineDynamicWorkflowsField(config, engineObj)
	if sdkVal, ok := engineObj["copilot-sdk"].(bool); ok {
		config.CopilotSDK = sdkVal
		engineLog.Printf("Extracted copilot-sdk: %v", config.CopilotSDK)
	}
	if sdk, ok := engineObj["copilot-sdk"].(map[string]any); ok {
		config.CopilotSDK = true
		pin := &engine.CopilotSDKNPMProjectPin{}
		if version, ok := sdk["version"].(string); ok {
			pin.Version = version
		}
		if digest, ok := sdk["sha256"].(string); ok {
			pin.SHA256 = digest
		}
		config.CopilotSDKPin = pin
	}
	if config.Driver != "" && config.ID == "copilot" && !config.CopilotSDK {
		config.CopilotSDK = true
		engineLog.Print("Enabled copilot-sdk because driver is configured for copilot engine")
	}
}

func applyEngineDynamicWorkflowsField(config *engine.EngineConfig, engineObj map[string]any) {
	if enabled, ok := engineObj["dynamic-workflows"].(bool); ok {
		config.DynamicWorkflows = &enabled
		engineLog.Printf("Extracted dynamic-workflows: %v", enabled)
	}
}

func applyEngineBareField(config *engine.EngineConfig, engineObj map[string]any) {
	if bare, ok := engineObj["bare"].(bool); ok {
		config.Bare = bare
		engineLog.Printf("Extracted bare mode: %v", config.Bare)
	}
	if catalog, ok := engineObj["model-catalog"].(bool); ok {
		config.ModelCatalogDisabled = !catalog
		engineLog.Printf("Extracted model-catalog: %v", catalog)
	}
}

func toEngineEnvValueString(value any) (string, bool) {
	switch v := value.(type) {
	case string:
		return v, true
	case float32:
		return strconv.FormatFloat(float64(v), 'f', -1, 32), true
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64), true
	case bool, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		return fmt.Sprintf("%v", v), true
	default:
		return "", false
	}
}

// ApplyAuthEnv populates config.Env with AWF_AUTH_* environment variables
// derived from config.Auth. Existing config.Env values take precedence so users
// can explicitly override auth-derived values via engine.env.
func ApplyAuthEnv(config *engine.EngineConfig) {
	if config == nil || config.Auth == nil {
		return
	}
	if config.Env == nil {
		config.Env = make(map[string]string)
	}
	setEngineAuthEnv(config.Env, "AWF_AUTH_TYPE", config.Auth.Type)
	setEngineAuthEnv(config.Env, "AWF_AUTH_OIDC_AUDIENCE", config.Auth.Audience)
	setEngineAuthEnv(config.Env, "AWF_AUTH_AZURE_TENANT_ID", config.Auth.AzureTenantID)
	setEngineAuthEnv(config.Env, "AWF_AUTH_AZURE_CLIENT_ID", config.Auth.AzureClientID)
	setEngineAuthEnv(config.Env, "AWF_AUTH_AZURE_SCOPE", config.Auth.AzureScope)
	setEngineAuthEnv(config.Env, "AWF_AUTH_AZURE_CLOUD", config.Auth.AzureCloud)
	setEngineAuthEnv(config.Env, "AWF_AUTH_PROVIDER", config.Auth.Provider)
	setEngineAuthEnv(config.Env, "AWF_AUTH_DATABRICKS_HOST", config.Auth.DatabricksHost)
	setEngineAuthEnv(config.Env, "AWF_AUTH_DATABRICKS_CLIENT_ID", config.Auth.DatabricksClientID)
	setEngineAuthEnv(config.Env, "AWF_AUTH_ANTHROPIC_FEDERATION_RULE_ID", config.Auth.AnthropicFederationRuleID)
	setEngineAuthEnv(config.Env, "AWF_AUTH_ANTHROPIC_ORGANIZATION_ID", config.Auth.AnthropicOrganizationID)
	if config.Auth.Provider == "openai" {
		setEngineAuthEnv(config.Env, "AWF_AUTH_OPENAI_IDENTITY_PROVIDER_ID", config.Auth.OpenAIIdentityProviderID)
		setEngineAuthEnv(config.Env, "AWF_AUTH_OPENAI_SERVICE_ACCOUNT_ID", config.Auth.ServiceAccountID)
	} else {
		setEngineAuthEnv(config.Env, "AWF_AUTH_ANTHROPIC_SERVICE_ACCOUNT_ID", config.Auth.ServiceAccountID)
	}
	setEngineAuthEnv(config.Env, "AWF_AUTH_ANTHROPIC_WORKSPACE_ID", config.Auth.AnthropicWorkspaceID)
	setEngineAuthEnv(config.Env, "AWF_AUTH_GCP_WORKLOAD_IDENTITY_PROVIDER", config.Auth.GoogleWorkloadIdentityProvider)
	setEngineAuthEnv(config.Env, "AWF_AUTH_GCP_SERVICE_ACCOUNT", config.Auth.GoogleServiceAccount)
}

func setEngineAuthEnv(env map[string]string, key, value string) {
	if value == "" {
		return
	}
	if _, exists := env[key]; !exists {
		env[key] = value
	}
}
