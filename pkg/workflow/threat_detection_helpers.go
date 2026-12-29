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
	"github.com/github/gh-aw/pkg/workflow/agentrun"
	"github.com/github/gh-aw/pkg/workflow/compilerenv"
	"github.com/github/gh-aw/pkg/workflow/feature/budgets"
)

var threatLog = logger.New("workflow:threat_detection")

const defaultThreatDetectionMaxTurns = 50

// detectionStepCondition is the if condition applied to detection steps.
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

func detectionConclusion(enabled, report bool, workflowEnv scriptEnv) conclusionReport {
	if !enabled {
		return conclusionReport{commentEnv: scriptEnv{
			{"GH_AW_DETECTION_ACCEPTED", "false"},
			{"GH_AW_DETECTION_CONCLUSION", ""},
		}}
	}
	envVars := detectionOutputEnv(true)
	// Acceptance can also be true for skipped scans; publication still requires an explicit clean conclusion.
	comment := scriptEnv{{"GH_AW_DETECTION_ACCEPTED", "${{ " + RenderCondition(buildDetectionAcceptedCondition()) + " }}"}}
	comment = append(comment, envVars...)
	comment.output("GH_AW_THREAT_DETECTION_AIC", "detection", "aic")
	result := conclusionReport{commentEnv: comment}
	if report {
		logEnv := append(slices.Clone(workflowEnv), scriptVar{"GH_AW_RUN_URL", workflowRunURL})
		result.step = &GitHubScriptStepConfig{
			StepName:      "Log detection run",
			StepID:        "detection_runs",
			CustomEnvVars: append(logEnv, envVars...),
			ScriptFile:    "handle_detection_runs.cjs",
		}
	}
	return result
}

func detectionOutputEnv(includeThreatKinds bool) scriptEnv {
	var env scriptEnv
	env.output("GH_AW_DETECTION_CONCLUSION", "detection", "detection_conclusion")
	env.output("GH_AW_DETECTION_REASON", "detection", "detection_reason")
	if includeThreatKinds {
		env.output("GH_AW_DETECTION_THREAT_KINDS", "detection", "detection_threat_kinds")
	}
	env.output("GH_AW_DETECTION_MODELS", "detection", "detection_models || '[]'")
	env.output("GH_AW_DETECTION_MODEL_NAMES_UNAVAILABLE", "detection", "detection_model_names_unavailable || 'false'")
	env.output("GH_AW_RUN_DETECTION", "detection", "run_detection")
	return env
}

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
func threatDetectionAllowedDomains(engineID string) string {
	if engineID == "codex" {
		return mergeDomainsWithNetworkToolsAndRuntimes(CodexDefaultDomains, nil, nil, nil)
	}
	return ""
}

// mergeThreatDetectionEngineEnv composes detection engine env vars from the main
// engine env and detection-specific overrides, inheriting main engine settings
// only when both configurations resolve to the same engine ID.
//
// Detector overrides win. Provider setup may add bindings, so never alias either input.
func mergeThreatDetectionEngineEnv(data *WorkflowData, engineID string, detectionEnv map[string]string) map[string]string {
	mainEnv := getEngineEnvOverrides(workflowEngineSettings(data))
	if len(mainEnv) == 0 || !sameThreatDetectionEngine(data, engineID) {
		return maps.Clone(detectionEnv)
	}
	merged := maps.Clone(mainEnv)
	maps.Copy(merged, detectionEnv)
	return merged
}

func resolveWorkflowEngineProvider(data *EngineRun, engineID string) (LLMProvider, bool) {
	if data == nil {
		return "", false
	}
	resolver, ok := builtinEngine(engineID).(InferenceProviderResolver)
	if !ok {
		return "", false
	}
	return resolver.ResolveLLMProvider(data), true
}

// Detector setup inherits container redirects without consulting the live pin
// cache. Mapping notices still belong to the worker.
func (c *compilation) detectorSetupPins() actionPinServices {
	pins := pinWarningServices(&c.settings.report, c.settings.pinWarning)
	pins.installedVersion = c.engines.installedVersion
	pins.ctx = c.settings.requestContext(c.settings.ctx)
	pins.containers = c.settings.repositoryPins.containers
	return pins
}

func bundledDetectorOptions(data *WorkflowData, engineID string, pins actionPinServices) detectorSettings {
	engineID = normalizeThreatDetectionEngineID(data, engineID)
	opts := newDetectorSetup(data, engineID, pins)
	configureBundledDetector(data, &opts)
	return opts
}

func bundledDetectorConfig(data *WorkflowData, id, installedVersion string) *EngineConfig {
	config := resolveExternalDetectorEngineConfig(data, id, installedVersion)
	// Bundled detection installs the standard CLI even when the main agent runs a custom command.
	if builtinEnginePolicies[config.ID].detection.standardCLI && config.Command != "" {
		threatLog.Printf("Ignoring custom %s command for detection; using the standard CLI", config.ID)
		config.Command = ""
	}
	return config
}

func (c *compilation) detectorAuthRun(data *WorkflowData, id string) *EngineRun {
	opts := bundledDetectorOptions(data, id, c.detectorSetupPins())
	if data.SafeOutputs.ThreatDetection.Model == "" {
		opts.Model = inheritedDetectionModel(data, id)
	}
	return agentrun.DetectionSettings(data, opts)
}

func configureBundledDetector(data *WorkflowData, d *detectorSettings) {
	engineID := d.EngineConfig.ID
	// Preserve explicit policy only for bundled detection, alongside the shared
	// builder's OTLP exclusions, without aliasing the source workflow's slice.
	d.ExcludedEnv = d.ExcludedEnv.Prepend(data.ExcludedEnv.Names...)
	if d.EngineConfig.Auth == nil && data.Engine != nil &&
		sameThreatDetectionEngine(data, engineID) && data.Engine.Auth != nil {
		auth := *data.Engine.Auth
		d.EngineConfig.Auth = &auth
	}
	if data.SafeOutputs != nil && data.SafeOutputs.ThreatDetection != nil && data.SafeOutputs.ThreatDetection.Model != "" {
		d.Model = data.SafeOutputs.ThreatDetection.Model
	} else if !isModelRoutingDynamic(workflowEngineSettings(data)) {
		d.Model = inheritedDetectionModel(data, engineID)
	}
	if d.EngineConfig.Env == nil {
		d.EngineConfig.Env = make(map[string]string)
	}
	if configure := builtinEnginePolicies[engineID].detection.configure; configure != nil {
		configure(d, data)
	}
	if !isThreatDetectionCapableEngineID(engineID) {
		home := path.Join(constants.GhAwRootDir, "agent", engineID+"-python-home")
		d.EngineConfig.Env["HOME"] = home
		// AWF can replace HOME in the sandbox; do not rely on it for pip --user.
		d.EngineConfig.Env["PYTHONUSERBASE"] = path.Join(home, ".local")
	}
	if d.EngineConfig.Auth == nil && isOpenAIWIFWithAWF(agentrun.DetectionSettings(data, *d)) {
		d.EngineConfig.Auth = resolveOpenAIWIFAuth(d.EngineConfig)
	}
	explicitAPITarget := false
	if data.SafeOutputs != nil && data.SafeOutputs.ThreatDetection != nil {
		_, explicitAPITarget = data.SafeOutputs.ThreatDetection.EngineFields["api-target"]
	}
	if d.EngineConfig.APITarget == "" && !explicitAPITarget && data.Engine != nil && sameThreatDetectionEngine(data, engineID) {
		d.EngineConfig.APITarget = data.Engine.APITarget
	}
}

func applyDetectorProxyLimit(data *WorkflowData, limits *budgets.Config, engineID string) {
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
	limits.MaxRuns = limit
}

// resolveExternalDetectorEngineConfig determines the EngineConfig used to install and
// execute the bundled detector. Precedence:
//  1. An explicit safe-outputs.threat-detection.engine override — cloned with its ID
//     normalized to the resolved detection engine ID. Same-engine overrides inherit omitted provider and
//     runtime settings from the main configuration.
//  2. No override configured and the resolved detection engine matches the main
//     engine — inherit Version/Config/Args/HarnessScript/Driver from the main engine
//     config. This ensures behavior-defined engines (e.g. a pinned npm package version declared
//     via a shared engine definition's default Version) install the same version in the
//     detection job as in the main agent job, instead of silently falling back to the
//     package's "latest" version.
//  3. Otherwise, a minimal config containing only the resolved engine ID.
//
// A `copilot/` main model also selects GitHub inference for Claude and Codex. The
// detector keeps that provider when the `detection` default replaces the model.
func resolveExternalDetectorEngineConfig(data *WorkflowData, engineID, installedVersion string) *EngineConfig {
	config := detectorEngineConfig(data, engineID, installedVersion)
	explicitModel := data.SafeOutputs != nil && data.SafeOutputs.ThreatDetection != nil && data.SafeOutputs.ThreatDetection.Model != ""
	if config.LLMProvider == "" && !explicitModel && usesCopilotDetectionDefault(data, engineID, compatibleMainModel(data, engineID)) {
		config.LLMProvider = LLMProviderGitHub
	}
	return config
}

func detectorEngineConfig(data *WorkflowData, engineID, installedVersion string) *EngineConfig {
	engineID = normalizeThreatDetectionEngineID(data, engineID)
	main := engineBinding{installedVersion: installedVersion}.installedConfig(data.Engine)
	hasThreatDetectionEngineOverride := data.SafeOutputs != nil &&
		data.SafeOutputs.ThreatDetection != nil &&
		data.SafeOutputs.ThreatDetection.EngineConfig != nil
	if hasThreatDetectionEngineOverride {
		config := cloneThreatDetectionEngineConfig(data, engineID, data.SafeOutputs.ThreatDetection.EngineConfig)
		if data.Engine != nil && sameThreatDetectionEngine(data, engineID) {
			inheritDetectionEngineRuntime(config, main, data.SafeOutputs.ThreatDetection.EngineFields)
		}
		return config
	}
	if data.Engine != nil && sameThreatDetectionEngine(data, engineID) {
		config := cloneThreatDetectionEngineConfig(data, engineID, main)
		resetDetectionEngineTaskSettings(config)
		return config
	}

	config := &EngineConfig{ID: engineID}
	if data.Engine != nil {
		config.ModelCatalogDisabled = data.Engine.ModelCatalogDisabled
	}
	if data.Engine != nil && data.Engine.Cooldown != nil {
		cooldown := *data.Engine.Cooldown
		config.Cooldown = &cooldown
	}
	return config
}

func resetDetectionEngineTaskSettings(config *EngineConfig) {
	config.Agent = ""
	config.DeprecatedMaxTurns = ""
	config.MaxContinuations = 0
	config.Cwd = ""
	config.Concurrency = JobConcurrency{}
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
	cloned.DurableError = nil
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

// buildDetectionBudgets constructs an isolated budgets.Config for a threat
// detection run containing only the detector's own max-ai-credits override and
// the workflow's max-turn-cache-misses guardrail (AWF apiProxy.maxCacheMisses).
//
// The cache-miss guardrail describes a property of the configured LLM provider
// (how reliably it reports prompt-cache reads), so it must apply to every job
// that talks to that provider. Unlike max-turns, this is not a budget: detection
// keeps its own invocation cap (like max-ai-credits) so a tightly capped agent
// job cannot starve detection.
func buildDetectionBudgets(data *WorkflowData) budgets.Config {
	if data == nil {
		return budgets.Config{}
	}
	cfg := budgets.Config{
		MaxTurnCacheMisses: data.Budgets.MaxTurnCacheMisses,
	}
	if data.SafeOutputs != nil && data.SafeOutputs.ThreatDetection != nil && data.SafeOutputs.ThreatDetection.MaxAICredits != 0 {
		cfg.MaxAICredits = budgets.CreditLimit{Numeric: data.SafeOutputs.ThreatDetection.MaxAICredits}
	}
	return cfg
}

// engineCoreSecretVarNames returns the secret-backed env var names for the given engine ID
// that must be excluded from the AWF container via --exclude-env. These are the credentials
// that AWF's API proxy intercepts, so the container itself does not need them.
func engineCoreSecretVarNames(engineID string) []string {
	return slices.Clone(builtinEnginePolicies[engineID].detection.coreSecrets)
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
			return defaultDetectionModel(engine, data != nil && resolveExternalDetectorEngineConfig(data, engineID, "").ModelCatalogDisabled)
		}
		if defaultModel := compilerenv.ResolveDefaultDetectionModel(""); defaultModel != "" {
			return defaultModel
		}
		return "detection"
	}
	if model == "" {
		return defaultModel()
	}
	if !explicit && isModelRoutingDynamic(workflowEngineSettings(data)) {
		return guardDynamicRoutingDetectionModel(model, defaultModel())
	}
	return model
}

// inheritedDetectionModel returns the main workflow model for detectors that cannot rely
// on the `detection` default. On GitHub Copilot inference it returns "", so a pinned
// main model does not set the cost of detection.
func inheritedDetectionModel(data *WorkflowData, detectionEngineID string) string {
	model := compatibleMainModel(data, detectionEngineID)
	if usesCopilotDetectionDefault(data, detectionEngineID, model) {
		return ""
	}
	return model
}

// usesCopilotDetectionDefault reports whether a detector that inherited model would run on
// GitHub Copilot inference with the model catalogue, where the `detection` alias resolves.
func usesCopilotDetectionDefault(data *WorkflowData, engineID, model string) bool {
	if model == "" {
		return false
	}
	config := detectorEngineConfig(data, engineID, "")
	config.Env = mergeThreatDetectionEngineEnv(data, engineID, config.Env)
	run := agentrun.ProviderSettings(agentrun.Host{}, config, nil, model, nil)
	provider, ok := resolveWorkflowEngineProvider(run, config.ID)
	// The harness reads this variable, so setting it directly also stops alias resolution.
	catalog := effectiveSubagentEnv(run, parseEnvYAMLSection(data.Env.YAML), modelCatalogEnvVar)
	catalogDisabled := config.ModelCatalogDisabled || catalog == "false" || strings.Contains(catalog, "${{")
	return ok && provider == LLMProviderGitHub && !catalogDisabled && !detectorUsesCustomInference(data, run)
}

// detectorUsesCustomInference reports an endpoint, credentials or model metadata chosen for
// the main model. The `detection` alias may not resolve there.
func detectorUsesCustomInference(data *WorkflowData, run *EngineRun) bool {
	config := run.EngineConfig()
	if config.IsInlineDefinition || config.Auth != nil || isCopilotCustomConfig(run) || hasCustomLLMAPITarget(run) {
		return true
	}
	if builtinEnginePolicies[config.ID].routing.modelConfig {
		var metadata map[string]any
		if jsonutil.UnmarshalString(config.Config, &metadata) == nil {
			if _, ok := metadata["model"]; ok {
				return true
			}
		}
	}
	// Workflow env reaches every job, so it can also redirect the detector.
	if effectiveSubagentEnv(run, parseEnvYAMLSection(data.Env.YAML), constants.CopilotProviderBaseURL) != "" {
		return true
	}
	agent := data.Sandbox.Agent
	return sameThreatDetectionEngine(data, config.ID) &&
		(data.Engine != nil && data.Engine.APITarget != "" || agent != nil && len(agent.Targets) > 0)
}

// compatibleMainModel returns the main workflow model when the detection engine can
// interpret it. Cross-engine detection does not use custom-engine model IDs
// or main-engine alias definitions that the selected detector cannot resolve.
func compatibleMainModel(data *WorkflowData, detectionEngineID string) string {
	if data == nil {
		return ""
	}
	engineID := normalizeThreatDetectionEngineID(data, engineConfigID(data.Engine))
	detectionEngineID = normalizeThreatDetectionEngineID(data, detectionEngineID)
	if engineID == detectionEngineID && data.Model == "" && isModelRoutingEnabled(workflowEngineSettings(data)) {
		return data.Engine.ModelRouting.SizeAlias
	}
	// Cross-engine detection uses built-in aliases, not the main engine's alias definitions.
	if engineID != detectionEngineID && len(data.ModelPolicy.Aliases[data.Model]) > 0 {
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
// is shared by detector configuration and execution.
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
	policy := builtinEnginePolicies[engine.GetID()]
	if policy.detection.cliModel {
		// Gemini's shared shell harness uses the CLI's native default, not the
		// model-alias resolver used by the other bundled harnesses.
		return ""
	}
	if imported, ok := engine.(*BehaviorDefinedEngine); ok && !isThreatDetectionCapableEngineID(engine.GetID()) && imported.GetDefaultDetectionModel() != "" {
		return imported.GetDefaultDetectionModel()
	}
	if catalogDisabled {
		return policy.catalogFree
	}
	if model := engine.GetDefaultDetectionModel(); model != "" {
		return model
	}
	return "detection"
}
