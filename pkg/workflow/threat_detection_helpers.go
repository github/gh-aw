// Package workflow - stateless predicates and utility helpers for threat detection.
package workflow

import (
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/jsonutil"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/compilerenv"
)

var threatLog = logger.New("workflow:threat_detection")

const defaultThreatDetectionMaxTurns = 50

// detectionStepCondition is the if condition applied to inline detection steps.
// Detection steps only run when the detection guard determines there's output to analyze.
const detectionCredentialsCondition = "steps.detection_checkout_credentials.outcome == 'success'"
const detectionStepCondition = "always() && steps.detection_guard.outputs.run_detection == 'true' && " + detectionCredentialsCondition
const detectionPreparedCondition = detectionStepCondition + " && steps.detection_prepare.outcome == 'success'"

// appendDeferredPromptProducers adds the jobs whose outputs resolve deferred prompt
// placeholders, so the detection job can stage the same values the agent received.
func appendDeferredPromptProducers(needs []string, mappings []*ExpressionMapping) []string {
	for _, mapping := range mappings {
		if producer, _, ok := deferredPromptOutputReference(mapping.Content); ok && !slices.Contains(needs, producer) {
			needs = append(needs, producer)
		}
	}
	return needs
}

// A successful setup step can still return early in warn mode without preparing a detector prompt.
const detectionExecutionCondition = detectionStepCondition + " && steps.detection_setup.outcome == 'success' && steps.detection_setup.outputs.ready == 'true'"

// stepEnvIndent is the indentation prefix used for env var lines in rendered step YAML.
const stepEnvIndent = "        "

// IsDetectionJobEnabled reports whether a detection job should be created for
// the given safe-outputs configuration. This is the single source of truth
// used by all codepaths that decide whether to create, depend on, or reference
// the detection job.
func IsDetectionJobEnabled(so *SafeOutputsConfig) bool {
	return so != nil && so.ThreatDetection != nil && so.ThreatDetection.HasRunnableDetection()
}

// IsConditionalDetection reports whether the safe-outputs configuration uses an expression
// to control threat detection at runtime. When true, the detection job is always compiled
// but may be skipped at runtime; downstream jobs must handle the skipped result.
func IsConditionalDetection(so *SafeOutputsConfig) bool {
	return so != nil && so.ThreatDetection != nil && so.ThreatDetection.IsConditional()
}

// isThreatDetectionExplicitlyDisabledInConfigs checks whether any of the provided
// safe-outputs config JSON strings has threat-detection explicitly set to disabled.
// Supports both the boolean form (threat-detection: false) and the object form
// (threat-detection: { enabled: false }), mirroring parseThreatDetectionConfig.
// This is used to determine whether the default detection should be applied when
// safe-outputs comes from imports/includes (i.e. no safe-outputs: section in the
// main workflow frontmatter).
func isThreatDetectionExplicitlyDisabledInConfigs(configs []string) bool {
	for _, configJSON := range configs {
		if configJSON == "" || configJSON == "{}" {
			continue
		}
		var config map[string]any
		if err := jsonutil.UnmarshalString(configJSON, &config); err != nil {
			continue
		}
		if tdVal, exists := config["threat-detection"]; exists {
			// Boolean form: threat-detection: false
			if tdBool, ok := tdVal.(bool); ok && !tdBool {
				threatLog.Print("Threat detection explicitly disabled (boolean form) in safe-outputs config")
				return true
			}
			// Object form: threat-detection: { enabled: false }
			if tdMap, ok := tdVal.(map[string]any); ok {
				if enabled, exists := tdMap["enabled"]; exists {
					if enabledBool, ok := enabled.(bool); ok && !enabledBool {
						threatLog.Print("Threat detection explicitly disabled (object form) in safe-outputs config")
						return true
					}
				}
			}
		}
	}
	return false
}

// threatDetectionAllowedDomains is the compiler's fixed detector policy. Inference,
// including custom endpoints, goes through the API proxy. Main-agent network,
// tool, runtime and provider settings never add detector egress permissions.
func threatDetectionAllowedDomains(engineID string, data *WorkflowData) string {
	switch engineID {
	case string(constants.CopilotEngine):
		if !isFeatureEnabled(constants.GHAWDetectionFeatureFlag, data) {
			return GetThreatDetectionAllowedDomains(nil)
		}
		return ""
	case string(constants.CodexEngine):
		if isFeatureEnabled(constants.GHAWDetectionFeatureFlag, data) {
			return mergeDomainsWithNetworkToolsAndRuntimes(CodexDefaultDomains, nil, nil, nil)
		}
		return ""
	default:
		return ""
	}
}

// mergeThreatDetectionEngineEnv composes detection engine env vars from the main
// engine env and detection-specific overrides, inheriting main engine settings
// only when both configurations resolve to the same engine ID.
//
// Detection values take precedence when keys overlap. For the same engine, when detectionEnv is empty,
// it still returns a copy of the main env map to avoid aliasing/mutation of the
// parent WorkflowData.EngineConfig.Env by downstream detection-specific updates.
func mergeThreatDetectionEngineEnv(data *WorkflowData, engineID string, detectionEnv map[string]string) map[string]string {
	if data == nil || data.EngineConfig == nil || len(data.EngineConfig.Env) == 0 {
		return detectionEnv
	}
	mainEnv := data.EngineConfig.Env
	if !sameThreatDetectionEngine(data, engineID) {
		return detectionEnv
	}
	if len(detectionEnv) == 0 {
		return maps.Clone(mainEnv)
	}

	merged := make(map[string]string, len(mainEnv)+len(detectionEnv))
	maps.Copy(merged, mainEnv)
	maps.Copy(merged, detectionEnv)
	return merged
}

func resolveWorkflowEngineProvider(data *WorkflowData, engineID string) (LLMProvider, bool) {
	if data == nil {
		return "", false
	}
	switch engineID {
	case "claude":
		return NewClaudeEngine().ResolveLLMProvider(data), true
	case "codex":
		return NewCodexEngine().ResolveLLMProvider(data), true
	case "copilot":
		return NewCopilotEngine().ResolveLLMProvider(data), true
	case "pi":
		return NewPiEngine().ResolveLLMProvider(data), true
	default:
		return "", false
	}
}

// buildExternalDetectorWorkflowData creates the base WorkflowData for an external
// detector step. It calls buildThreatDetectionWorkflowData and then applies the
// detection engine config, env, and APITarget inheritance that is shared by both
// the install step and the execution step. Callers add step-specific overrides
// (such as network permissions or mounts) on top of the returned value.
func buildExternalDetectorWorkflowData(data *WorkflowData, engineID string) *WorkflowData {
	return buildExternalDetectorWorkflowDataWithPins(data, engineID, actionPinServices{})
}

func buildExternalDetectorWorkflowDataWithPins(data *WorkflowData, engineID string, pins actionPinServices) *WorkflowData {
	engineID = normalizeThreatDetectionEngineID(data, engineID)
	d := buildThreatDetectionWorkflowDataWithPins(data, engineID, pins)
	// Preserve explicit policy only for bundled detection, alongside the shared
	// builder's OTLP exclusions, without aliasing the source workflow's slice.
	d.Slices.ExcludedEnv = d.Slices.ExcludedEnv.Prepend(data.Slices.ExcludedEnv.Names...)
	d.Tools = map[string]any{
		"bash": []any{"*"},
	}
	d.EngineConfig = resolveExternalDetectorEngineConfig(data, engineID)
	if d.EngineConfig.Auth == nil && data.EngineConfig != nil &&
		sameThreatDetectionEngine(data, engineID) && data.EngineConfig.Auth != nil {
		auth := *data.EngineConfig.Auth
		d.EngineConfig.Auth = &auth
	}
	// Keep the standard CLI for detection, even if the primary agent
	// runs a custom command.
	if (engineID == "copilot" || engineID == "gemini") && d.EngineConfig.Command != "" {
		threatLog.Printf("Ignoring custom %s command for detection; using the standard CLI", engineID)
		d.EngineConfig.Command = ""
	}
	if data.SafeOutputs != nil && data.SafeOutputs.ThreatDetection != nil && data.SafeOutputs.ThreatDetection.Model != "" {
		d.Model = data.SafeOutputs.ThreatDetection.Model
	} else if !isModelRoutingDynamic(data) {
		d.Model = inheritedDetectionModel(data, engineID)
	}
	d.EngineConfig.Env = mergeThreatDetectionEngineEnv(data, engineID, d.EngineConfig.Env)
	if d.EngineConfig.Env == nil {
		d.EngineConfig.Env = make(map[string]string)
	}
	if engineID == "pi" {
		configurePiDetection(d, data)
	}
	if engineID == "gemini" {
		d.Tools = map[string]any{"bash": []any{"threat_detection_result"}, "edit": map[string]any{}}
		d.EngineConfig.Env["GH_AW_GEMINI_BASE_CONFIG"] = NewGeminiEngine().geminiBaseConfigJSON(d)
		// Preserve the upstream API target while forcing the CLI through AWF.
		d.EngineConfig.Env["GH_AW_GEMINI_PROXY_URL"] = llmGatewayBaseURL(constants.GeminiLLMGatewayPort, d)
	}
	if !isThreatDetectionCapableEngineID(engineID) {
		home := path.Join(constants.GhAwRootDir, "agent", engineID+"-python-home")
		d.EngineConfig.Env["HOME"] = home
		// AWF can replace HOME in the sandbox; do not rely on it for pip --user.
		d.EngineConfig.Env["PYTHONUSERBASE"] = path.Join(home, ".local")
	}
	applyDetectorProxyLimit(data, d, engineID)
	if engineID == "codex" && d.EngineConfig.LLMProvider == "" &&
		(isOpenAIWIFWithAWF(d) || isAzureOIDCWithAWF(d) || NewCodexEngine().ResolveLLMProvider(d) != LLMProviderGitHub) {
		d.EngineConfig.LLMProvider = LLMProviderOpenAI
	}
	if d.EngineConfig.Auth == nil && isOpenAIWIFWithAWF(d) {
		d.EngineConfig.Auth = resolveOpenAIWIFAuth(d.EngineConfig)
	}
	explicitAPITarget := false
	if data.SafeOutputs != nil && data.SafeOutputs.ThreatDetection != nil {
		_, explicitAPITarget = data.SafeOutputs.ThreatDetection.engineFields["api-target"]
	}
	if d.EngineConfig.APITarget == "" && !explicitAPITarget && data.EngineConfig != nil && sameThreatDetectionEngine(data, engineID) {
		d.EngineConfig.APITarget = data.EngineConfig.APITarget
	}
	if data.SafeOutputs != nil && data.SafeOutputs.ThreatDetection != nil && data.SafeOutputs.ThreatDetection.MaxAICredits != 0 {
		d.EngineConfig.MaxAICredits = data.SafeOutputs.ThreatDetection.MaxAICredits
	}
	inheritDetectionTurnCacheMisses(data, d.EngineConfig)
	if d.EngineConfig.HarnessMaxRetries == "" {
		d.EngineConfig.HarnessMaxRetries = "0"
	}
	return d
}

func applyDetectorProxyLimit(data, d *WorkflowData, engineID string) {
	var maxTurns *int
	if data.SafeOutputs != nil && data.SafeOutputs.ThreatDetection != nil {
		maxTurns = data.SafeOutputs.ThreatDetection.MaxTurns
	}
	limit := defaultThreatDetectionMaxTurns
	if maxTurns != nil && *maxTurns > 0 {
		limit = *maxTurns
	} else if slices.Contains(declarableDetectionEngineIDs, engineID) {
		// Preserve the built-in proxy default unless a turn limit was requested.
		return
	}
	if d.EngineConfig.MaxRuns <= 0 || d.EngineConfig.MaxRuns > limit {
		d.EngineConfig.MaxRuns = limit
	}
}

// resolveExternalDetectorEngineConfig determines the EngineConfig used to install and
// execute the engine on both detector paths. Precedence:
//  1. An explicit safe-outputs.threat-detection.engine override — cloned with its ID
//     normalized to the resolved detection engine ID (handles cases like the pi->copilot
//     detection normalization where the override's declared ID differs from the engine
//     actually used). Bundled same-engine overrides inherit omitted provider and
//     runtime settings from the main configuration.
//  2. No override configured and the resolved detection engine matches the main
//     engine — inherit Version/Config/Args/HarnessScript/Driver from the main engine
//     config. This mirrors the inline detection path (buildDetectionEngineExecutionStep)
//     and ensures behavior-defined engines (e.g. a pinned npm package version declared
//     via a shared engine definition's default Version) install the same version in the
//     detection job as in the main agent job, instead of silently falling back to the
//     package's "latest" version.
//  3. Otherwise, a minimal config containing only the resolved engine ID.
func resolveExternalDetectorEngineConfig(data *WorkflowData, engineID string) *EngineConfig {
	engineID = normalizeThreatDetectionEngineID(data, engineID)
	hasThreatDetectionEngineOverride := data.SafeOutputs != nil &&
		data.SafeOutputs.ThreatDetection != nil &&
		data.SafeOutputs.ThreatDetection.EngineConfig != nil
	if hasThreatDetectionEngineOverride {
		config := cloneThreatDetectionEngineConfig(data, engineID, data.SafeOutputs.ThreatDetection.EngineConfig)
		if isFeatureEnabled(constants.GHAWDetectionFeatureFlag, data) && data.EngineConfig != nil && sameThreatDetectionEngine(data, engineID) {
			inheritDetectionEngineRuntime(config, data.EngineConfig, data.SafeOutputs.ThreatDetection.engineFields)
		}
		return config
	}
	if data.EngineConfig != nil && sameThreatDetectionEngine(data, engineID) {
		config := cloneThreatDetectionEngineConfig(data, engineID, data.EngineConfig)
		resetDetectionEngineTaskSettings(config)
		return config
	}

	config := &EngineConfig{ID: engineID}
	if data.EngineConfig != nil {
		config.ModelCatalogDisabled = data.EngineConfig.ModelCatalogDisabled
	}
	if data.EngineConfig != nil && data.EngineConfig.Cooldown != nil {
		cooldown := *data.EngineConfig.Cooldown
		config.Cooldown = &cooldown
	}
	return config
}

func resetDetectionEngineTaskSettings(config *EngineConfig) {
	config.Agent = ""
	config.MaxTurns = ""
	config.MaxRuns = 0
	config.MaxAICredits = 0
	config.MaxContinuations = 0
	config.MaxToolCalls = ""
	config.MaxToolDenials = ""
	config.Cwd = ""
	config.Concurrency = ""
	config.CopilotSDK = false
	config.CopilotSDKPin = nil
	config.ModelRouting = nil
}

// cloneThreatDetectionEngineConfig returns a shallow copy of source with engine ID
// normalized to the provided detection engineID. Runtime-specific settings cannot
// cross engine identities; provider and detection policy settings remain available.
// If source is nil, it returns a minimal config containing only the ID.
func cloneThreatDetectionEngineConfig(data *WorkflowData, engineID string, source *EngineConfig) *EngineConfig {
	if source == nil {
		return &EngineConfig{ID: engineID}
	}
	cloned := *source
	cloned.ID = engineID
	cloned.ModelRouting = nil
	cloned.Durable = nil
	cloned.durableError = nil
	if source.ID != "" && normalizeThreatDetectionEngineID(data, source.ID) != engineID {
		threatLog.Printf("Resetting runtime settings when normalizing %q to detection engine %q", source.ID, engineID)
		cloned.Version = ""
		cloned.ChecksumsSHA256 = ""
		cloned.Command = ""
		cloned.Config = ""
		cloned.Args = nil
		cloned.HarnessScript = ""
		cloned.Driver = ""
		cloned.InlineDriver = nil
		cloned.Extensions = nil
	}
	return &cloned
}

// inheritDetectionTurnCacheMisses propagates the workflow's top-level
// max-turn-cache-misses guardrail (AWF apiProxy.maxCacheMisses) into the detection
// engine config. The guardrail describes a property of the configured LLM provider
// (how reliably it reports prompt-cache reads), so it must apply to every job that
// talks to that provider. Without this the detection job silently falls back to the
// compile-time default and fails closed with max_cache_misses_exceeded on providers
// that report cache reads only intermittently, even when the workflow raised the limit.
//
// Unlike max-turns, this is not a budget: detection keeps its own invocation cap
// (like max-ai-credits) so a tightly capped agent job cannot starve detection.
func inheritDetectionTurnCacheMisses(data *WorkflowData, detectionConfig *EngineConfig) {
	if data == nil || data.EngineConfig == nil || detectionConfig == nil {
		return
	}
	if detectionConfig.MaxTurnCacheMisses <= 0 {
		detectionConfig.MaxTurnCacheMisses = data.EngineConfig.MaxTurnCacheMisses
	}
}

// engineCoreSecretVarNames returns the secret-backed env var names for the given engine ID
// that must be excluded from the AWF container via --exclude-env. These are the credentials
// that AWF's API proxy intercepts, so the container itself does not need them.
func engineCoreSecretVarNames(engineID string) []string {
	switch engineID {
	case "copilot":
		return []string{"COPILOT_GITHUB_TOKEN"}
	case "claude":
		return []string{"ANTHROPIC_API_KEY"}
	case "codex":
		return []string{"OPENAI_API_KEY", "CODEX_API_KEY", "COPILOT_GITHUB_TOKEN"}
	case "gemini", "agy":
		return []string{"GEMINI_API_KEY"}
	case "pi":
		return NewPiEngine().GetSupportedEnvVarKeys()
	default:
		return []string{}
	}
}

// resolveThreatDetectionModel returns the explicit or inherited model when configured,
// otherwise the enterprise override or runtime-aware engine detection default.
func resolveThreatDetectionModel(data *WorkflowData, engineID string, engine CodingAgentEngine) string {
	model := inheritedDetectionModel(data, engineID)
	explicit := data != nil && data.SafeOutputs != nil && data.SafeOutputs.ThreatDetection != nil && data.SafeOutputs.ThreatDetection.Model != ""
	if explicit {
		model = data.SafeOutputs.ThreatDetection.Model
	}
	defaultModel := func() string {
		if engine != nil {
			return defaultDetectionModel(engine, data != nil && resolveExternalDetectorEngineConfig(data, engineID).ModelCatalogDisabled)
		}
		if defaultModel := compilerenv.ResolveDefaultDetectionModel(""); defaultModel != "" {
			return defaultModel
		}
		return "detection"
	}
	if model == "" {
		return defaultModel()
	}
	if !explicit && isModelRoutingDynamic(data) {
		return guardDynamicRoutingDetectionModel(model, defaultModel())
	}
	return model
}

// inheritedDetectionModel returns the main workflow model when the detection engine can
// interpret it. Workflows using a custom engine run detection on a built-in engine that
// does not understand the custom engine's model IDs, so their model is not inherited and
// the detection engine's own default model is used instead.
func inheritedDetectionModel(data *WorkflowData, detectionEngineID string) string {
	if data == nil {
		return ""
	}
	engineID := normalizeThreatDetectionEngineID(data, ResolveEngineID(data))
	detectionEngineID = normalizeThreatDetectionEngineID(data, detectionEngineID)
	// Cross-engine detection uses built-in aliases, not the main engine's alias definitions.
	if engineID != detectionEngineID && len(data.Slices.ModelPolicy.Aliases[data.Model]) > 0 {
		return ""
	}
	if engineID == detectionEngineID || (isThreatDetectionCapableEngineID(detectionEngineID) &&
		(engineID == "" || engineID == "pi" || slices.Contains(declarableDetectionEngineIDs, engineID))) {
		return data.Model
	}
	return ""
}

// defaultDetectionModel preserves an explicit compiler override, but lets runtime
// organization/repository variables override the built-in detection default. The fallback
// was accidentally removed from inline detection in a93e36ea4; sharing it here keeps inline
// and external detection from diverging again.
//
// Without a live model catalogue (`engine.model-catalog: false`) the `detection` alias
// cannot resolve and would reach the provider verbatim, so the built-in fallback is the
// engine's main-agent default instead.
func defaultDetectionModel(engine CodingAgentEngine, catalogDisabled bool) string {
	if model := compilerenv.ResolveDefaultDetectionModel(""); model != "" {
		return model
	}
	suffix := strings.ToUpper(strings.ReplaceAll(engine.GetID(), "-", "_"))
	primaryVar := "GH_AW_MODEL_DETECTION_" + suffix
	enterpriseVar := "GH_AW_DEFAULT_MODEL_" + suffix
	return compilerenv.BuildModelOverrideExpression(primaryVar, enterpriseVar, builtinDetectionModel(engine, catalogDisabled))
}

func builtinDetectionModel(engine CodingAgentEngine, catalogDisabled bool) string {
	if engine.GetID() == "gemini" {
		// Gemini's shared shell harness uses the CLI's native default, not the
		// model-alias resolver used by the other bundled harnesses.
		return ""
	}
	if imported, ok := engine.(*BehaviorDefinedEngine); ok && !isThreatDetectionCapableEngineID(engine.GetID()) && imported.GetDefaultDetectionModel() != "" {
		return imported.GetDefaultDetectionModel()
	}
	if catalogDisabled {
		return catalogFreeDefaultModel(engine.GetID())
	}
	if model := engine.GetDefaultDetectionModel(); model != "" {
		return model
	}
	return "detection"
}

// catalogFreeDefaultModel returns the built-in default model the engine's main agent job
// uses when no model is configured, or "" when the engine chooses its own default.
func catalogFreeDefaultModel(engineID string) string {
	switch engineID {
	case string(constants.CopilotEngine):
		return constants.CopilotBYOKDefaultModel
	case string(constants.ClaudeEngine):
		return constants.SonnetDefaultModel
	case string(constants.AgyEngine):
		return constants.AgyDefaultModel
	default:
		return ""
	}
}
