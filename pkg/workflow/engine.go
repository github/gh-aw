package workflow

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/typeutil"
	"github.com/github/gh-aw/pkg/workflow/compilerenv"
	"github.com/github/gh-aw/pkg/workflow/feature/budgets"
	"github.com/github/gh-aw/pkg/workflow/feature/modelpolicy"
	"github.com/github/gh-aw/pkg/workflow/feature/network"
)

var engineLog = logger.New("workflow:engine")

const WorkflowCallNetworkAllowedEnvVar = "GH_AW_WORKFLOW_CALL_NETWORK_ALLOWED"

func injectWorkflowCallNetworkAllowedEnv(env map[string]string, workflowData *WorkflowData) {
	if shouldUseWorkflowCallNetworkAllowedInput(workflowData) {
		env[WorkflowCallNetworkAllowedEnvVar] = fmt.Sprintf("${{ inputs.%s }}", NetworkAllowedInputName)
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

// EngineConfig represents the parsed engine configuration
type EngineConfig struct {
	ID                 string
	Version            string
	Cooldown           *int // Minimum release age in days; nil defaults to 3, zero disables it.
	cooldownError      error
	ChecksumsSHA256    string      // Trusted release checksum-manifest digest (Copilot CLI only)
	LLMProvider        LLMProvider // Inference provider override for this engine (engine.provider / engine.model-provider)
	ContextWindow      int         // Model context window metadata for engines that need explicit model catalog entries
	PermissionMode     string
	MaxTurns           string
	MaxToolDenials     string // Maximum repeated tool denials before stopping inference (copilot SDK mode only)
	MaxToolCalls       string // Maximum dispatched tool calls (Copilot SDK mode only)
	MaxRuns            int    // Maximum number of LLM invocations per run (AWF apiProxy.maxRuns)
	MaxTurnCacheMisses int    // Maximum number of consecutive cache misses per run (AWF apiProxy.maxCacheMisses)
	MaxContinuations   int    // Maximum number of continuations for autopilot mode (copilot engine only; > 1 enables --autopilot)
	MaxAICredits       int64  // Maximum allowed AI credits per run for AWF apiProxy firewall enforcement
	Concurrency        string // Agent job-level concurrency configuration (YAML format)
	UserAgent          string
	Command            string // Custom executable path (when set, skip installation steps)
	HarnessScript      string // Custom Node.js harness script filename (replaces engine default harness script when supported)
	Driver             string // Custom driver script filename or command. For the copilot engine (engine.driver), supports .js/.cjs/.mjs (Node.js), .py (Python), .ts/.mts (TypeScript), .rb (Ruby), or a bare command name. For the pi engine (engine.driver), supports .js/.cjs/.mjs or a bare basename resolved from the setup-action directory.
	InlineDriver       *InlineEngineDriver
	Env                map[string]string
	Auth               *EngineAuthConfig // Engine-level auth config (mapped to AWF_AUTH_* env vars for API proxy sidecar auth)
	Config             string
	Args               []string
	Agent              string // Agent identifier for copilot --agent flag (copilot engine only)
	APITarget          string // Custom API endpoint hostname (e.g., "api.acme.ghe.com" or "api.enterprise.githubcopilot.com")
	Bare               bool   // When true, disables automatic loading of context/instructions (copilot: --no-custom-instructions, claude: --bare, codex: --no-system-prompt, gemini: GEMINI_SYSTEM_MD=/dev/null)
	DynamicWorkflows   *bool  // When false, disables dynamic workflows for engines that support them
	// Inline definition fields (populated when engine.runtime is specified in frontmatter)
	IsInlineDefinition bool   // true when the engine is defined inline via engine.runtime + optional engine.provider
	InlineProviderID   string // engine.provider.id  (e.g. "openai", "anthropic")

	// Extended inline auth fields (engine.provider.auth.* beyond the simple secret)
	InlineProviderAuth *AuthDefinition // full auth definition parsed from engine.provider.auth

	// Extended inline request shaping fields (engine.provider.request.*)
	InlineProviderRequest *RequestShape // request shaping parsed from engine.provider.request

	// MCP gateway configuration from engine.mcp sub-object
	MCPSessionTimeout string // session-timeout: Go duration string for MCP gateway sessions (e.g. "4h", "30m")
	MCPToolTimeout    string // tool-timeout: Go duration string for individual MCP tool calls (e.g. "2m", "30s")

	// Models holds main-workflow authored engine.models (default and supported)
	// for compile-time model inventory validation.
	Models ModelSelection

	// Extensions is a list of engine-specific plugin names to install before launching the engine.
	// Currently used by the Pi engine: each entry is passed to `pi install <extension>`.
	Extensions   []string
	Durable      *DurableConfig
	durableError error

	ModelRouting *CopilotModelRoutingConfig
	// ModelRoutingDisabled records an explicit `engine.model-routing: false`,
	// which opts out of the implicit cost/auto routing default.
	ModelRoutingDisabled bool
	// ModelCatalogDisabled records an explicit `engine.model-catalog: false`: the
	// harness passes configured models verbatim instead of resolving aliases against
	// the live model catalogue (for BYOK providers without a /models route).
	ModelCatalogDisabled bool
	FallbackModels       []string

	// CopilotSDK enables the GitHub Copilot SDK integration.
	// When true the compiler enables a harness-managed Copilot CLI headless sidecar
	// and sets COPILOT_SDK_URI on child processes so the SDK can connect to it.
	CopilotSDK    bool
	CopilotSDKPin *copilotSDKNPMProjectPin

	// Cwd is a templatable string that overrides the working directory for the engine's
	// spawned process. When set, it is passed as GH_AW_ENGINE_CWD to the execution
	// environment. JS harness engines read this variable in preference to GITHUB_WORKSPACE;
	// non-harness engines use it as the target of the shell-level cd prefix.
	// Defaults to the repository workspace (GITHUB_WORKSPACE) when empty.
	Cwd string

	// Harness policy fields — templatable integers (literal value or ${{ expr }}).
	// When set, the value is injected as the corresponding GH_AW_HARNESS_* env var so
	// that all harness scripts (copilot, claude, codex) can read it from the environment.
	// The harness falls back to its built-in default when the env var is absent.
	// These are populated from the engine.harness sub-object keys.
	HarnessMaxRetries        string // engine.harness.max-retries        → GH_AW_HARNESS_MAX_RETRIES
	HarnessInitialDelayMs    string // engine.harness.initial-delay-ms   → GH_AW_HARNESS_INITIAL_DELAY_MS
	HarnessBackoffMultiplier string // engine.harness.backoff-multiplier → GH_AW_HARNESS_BACKOFF_MULTIPLIER
	HarnessMaxDelayMs        string // engine.harness.max-delay-ms       → GH_AW_HARNESS_MAX_DELAY_MS
	HarnessWatchdogTimeoutMs string // engine.harness.watchdog-timeout (seconds) → GH_AW_HARNESS_WATCHDOG_TIMEOUT_MS
}

// InlineEngineDriver represents an inline engine.driver source block that gh-aw materializes
// into runtime files before launching the engine.
type InlineEngineDriver struct {
	Runtime         string
	Source          string
	MultipleRuntime bool // true when the driver map contained more than one runtime key
}

// EngineAuthConfig represents engine.auth frontmatter settings that map to
// AWF_AUTH_* environment variables consumed by the AWF API proxy sidecar.
type EngineAuthConfig struct {
	Type     string `json:"type"`
	Audience string `json:"audience"`
	Provider string `json:"provider"` // "azure", "anthropic", "databricks", "gcp", or "openai"
	// Azure WIF fields
	AzureTenantID string `json:"azure-tenant-id"`
	AzureClientID string `json:"azure-client-id"`
	AzureScope    string `json:"azure-scope"`
	AzureCloud    string `json:"azure-cloud"`
	// Anthropic WIF fields
	AnthropicFederationRuleID string `json:"federation-rule-id"`
	AnthropicOrganizationID   string `json:"organization-id"`
	ServiceAccountID          string `json:"service-account-id"`
	AnthropicWorkspaceID      string `json:"workspace-id"`
	// Google / Vertex AI WIF fields
	GoogleWorkloadIdentityProvider string `json:"workload-identity-provider"`
	GoogleServiceAccount           string `json:"service-account"`
	GoogleProject                  string `json:"project"`
	GoogleLocation                 string `json:"location"`
	// OpenAI WIF fields
	OpenAIIdentityProviderID string `json:"identity-provider-id"`
	DatabricksHost           string `json:"databricks-host"`
	DatabricksClientID       string `json:"databricks-client-id"`
}

// NetworkPermissions represents network access permissions for workflow execution
// Controls which domains the workflow can access during execution.
//
// The Allowed field specifies which domains/ecosystems are permitted:
//   - nil/not set: Use default ecosystem domains (backwards compatibility)
//   - []: Empty list means deny all network access
//   - ["defaults"]: Use default ecosystem domains
//   - ["defaults", "github", "python"]: Expand and merge multiple ecosystems
//   - ["example.com"]: Allow specific domain only
//
// Examples:
//
//  1. String format - use default domains only:
//     network: defaults
//     Result: NetworkPermissions{Allowed: ["defaults"], ExplicitlyDefined: true}
//
//  2. Object format - specify allowed ecosystems/domains:
//     network:
//     allowed:
//     - defaults      # Expands to default ecosystem domains (certs, JSON schema, Ubuntu, etc.)
//     - github        # Expands to GitHub ecosystem domains (*.githubusercontent.com, etc.)
//     - example.com   # Literal domain
//     Result: NetworkPermissions{Allowed: ["defaults", "github", "example.com"], ExplicitlyDefined: true}
//
//  3. Empty object - deny all network access:
//     network: {}
//     Result: NetworkPermissions{Allowed: [], ExplicitlyDefined: true}
//
// Ecosystem identifiers in the Allowed list are expanded to their corresponding domain lists.
// See GetAllowedDomains() for the list of supported ecosystem identifiers.
// NetworkPermissions is an alias for network.Config kept for exported domain
// helper signatures and tests.
type NetworkPermissions = network.Config

// HostedWebPolicy is an alias for network.HostedWebPolicy.
type HostedWebPolicy = network.HostedWebPolicy

// EngineNetworkConfig combines engine configuration with top-level network permissions
type EngineNetworkConfig struct {
	Engine  *EngineConfig
	Network *NetworkPermissions
}

type engineTopLevelConfig struct {
	maxTurns           string
	maxToolDenials     string
	maxToolCalls       string
	maxAICredits       int64
	maxTurnCacheMisses int
	maxRuns            int
	model              string
}

// DynamicWorkflowsEnabled reports whether dynamic workflows are enabled in the engine configuration.
// The feature requires explicit opt-in for every engine.
func (e *EngineConfig) DynamicWorkflowsEnabled() bool {
	return e != nil && e.DynamicWorkflows != nil && *e.DynamicWorkflows
}

// GetMaxAICredits returns the configured engine AI credits budget, falling back to the default.
func (e *EngineConfig) GetMaxAICredits() int64 {
	if e == nil || e.MaxAICredits == 0 {
		return constants.DefaultMaxAICredits
	}
	return e.MaxAICredits
}

// GetMaxRuns returns the configured AWF max-runs value, falling back to the default.
func (e *EngineConfig) GetMaxRuns() int {
	if e == nil || e.MaxRuns <= 0 {
		return constants.DefaultMaxRuns
	}
	return e.MaxRuns
}

// GetMaxTurnCacheMisses returns the configured AWF max-turn-cache-misses value, falling back
// to the enterprise override or built-in default.
func (e *EngineConfig) GetMaxTurnCacheMisses() int {
	if e == nil || e.MaxTurnCacheMisses <= 0 {
		return compilerenv.ResolveDefaultMaxTurnCacheMisses(constants.DefaultMaxTurnCacheMisses)
	}
	return e.MaxTurnCacheMisses
}

// decodedMainEngine holds the main workflow's engine configuration alongside
// authored metadata captured during the single engine decode so downstream
// compiler passes never re-read frontmatter["engine"].
type decodedMainEngine struct {
	setting                     string
	config                      *EngineConfig
	model                       string
	authoredEnv                 map[string]string
	hasObject                   bool
	isStringForm                bool
	selectsEngine               bool
	disablesModelRouting        bool
	declaresModelChoice         bool
	canPinGitHubProviderLocally bool
	authoredAutoModelLocally    bool
	modelCatalogExplicit        *bool
	inferenceConflictField      string
}

// importedEnginePrefFact records preference-only engine.model / choice facts
// for one imported Markdown workflow in original breadth-first import order.
type importedEnginePrefFact struct {
	model          string
	choiceDeclared bool
}

// importedEngineSummary holds engine specifications, MCP timeouts, and per-import
// preference facts extracted directly from ordered imported frontmatters.
type importedEngineSummary struct {
	engines           []string
	mcpToolTimeout    string
	mcpSessionTimeout string
	// perImportPrefs aligns 1:1 with ImportsResult.Frontmatters in BFS order.
	perImportPrefs []importedEnginePrefFact
}

// decodeStringEngineName extracts a plain string engine name for pre-schema
// typo diagnostics without exposing raw frontmatter["engine"] lookups to callers.
func decodeStringEngineName(frontmatter map[string]any) (string, bool) {
	if frontmatter == nil {
		return "", false
	}
	engineValue, ok := frontmatter["engine"].(string)
	return engineValue, ok
}

// decodeConnectorInferenceSelection extracts an authored engine.inference value
// at the pre-schema connector normalization boundary.
func decodeConnectorInferenceSelection(frontmatter map[string]any) (any, bool) {
	if frontmatter == nil {
		return nil, false
	}
	engine, ok := frontmatter["engine"].(map[string]any)
	if !ok {
		return nil, false
	}
	raw, selected := engine["inference"]
	return raw, selected
}

// ExtractEngineNames collects sorted unique engine names referenced by a workflow's
// frontmatter engine section (including canonical string, id, runtime.id, pi, and
// multi-engine forecast fallback entries).
func ExtractEngineNames(frontmatter map[string]any) []string {
	if frontmatter == nil {
		return nil
	}
	seen := make(map[string]struct{})
	var names []string
	addName := func(raw string) {
		name := strings.TrimSpace(raw)
		if name == "" {
			return
		}
		if _, exists := seen[name]; exists {
			return
		}
		seen[name] = struct{}{}
		names = append(names, name)
	}
	setting, config, _ := (&Compiler{}).ExtractEngineConfig(frontmatter)
	addName(setting)
	if config != nil {
		addName(config.ID)
	}
	var collect func(any)
	collect = func(value any) {
		switch typed := value.(type) {
		case string:
			addName(typed)
		case []any:
			for _, entry := range typed {
				collect(entry)
			}
		case map[string]any:
			for _, key := range []string{"id", "engine", "fallback", "fallbacks", "engines"} {
				if v, ok := typed[key]; ok {
					collect(v)
				}
			}
		}
	}
	collect(frontmatter["engine"])
	slices.Sort(names)
	return names
}

// ExtractEngineConfig extracts engine configuration from frontmatter, supporting both string and object formats.
// It returns the resolved engine setting, the parsed engine configuration, and the resolved model string.
func (c *Compiler) ExtractEngineConfig(frontmatter map[string]any) (string, *EngineConfig, string) {
	decoded := c.decodeMainEngine(frontmatter, modelpolicy.DecodeTopLevelModel(frontmatter[modelpolicy.ModelFieldName]), decodeTopLevelBudgetsCompat(frontmatter))
	return decoded.setting, decoded.config, decoded.model
}

func (c *Compiler) decodeMainEngine(frontmatter map[string]any, topLevelModel string, resolvedBudgets budgets.Config) decodedMainEngine {
	topLevel := topLevelEngineConfigFromBudgets(topLevelModel, resolvedBudgets)
	engine, exists := frontmatter["engine"]
	_, _, authoredAuto := authoredAutoModelPath(engine, topLevelModel)
	if !exists {
		setting, config, model := buildTopLevelOnlyEngineConfig(topLevel)
		return decodedMainEngine{
			setting:                  setting,
			config:                   config,
			model:                    model,
			authoredAutoModelLocally: authoredAuto,
		}
	}
	engineLog.Print("Extracting engine configuration from frontmatter")
	if engineStr, ok := engine.(string); ok {
		setting, config, model := extractStringEngineConfig(engineStr, topLevel)
		return decodedMainEngine{
			setting:                     setting,
			config:                      config,
			model:                       model,
			isStringForm:                true,
			selectsEngine:               true,
			canPinGitHubProviderLocally: strings.TrimSpace(engineStr) != "",
			authoredAutoModelLocally:    authoredAuto,
		}
	}
	if engineObj, ok := engine.(map[string]any); ok {
		setting, config, model := extractObjectEngineConfig(engineObj, topLevel)
		normalized := normalizedEngineObject(engineObj)
		if config != nil {
			applyEngineModelsField(config, normalized)
		}
		decoded := decodedMainEngine{
			setting:                  setting,
			config:                   config,
			model:                    model,
			authoredEnv:              extractEngineEnvMap(normalized),
			hasObject:                true,
			selectsEngine:            !isPreferenceOnlyEngineObject(engineObj),
			disablesModelRouting:     engineObjectDisablesModelRouting(engineObj),
			declaresModelChoice:      engineObjectDeclaresModelChoice(engineObj),
			authoredAutoModelLocally: authoredAuto,
		}
		if id, ok := engineObj["id"].(string); ok && strings.TrimSpace(id) != "" {
			decoded.canPinGitHubProviderLocally = true
		}
		if catalog, ok := engineObj["model-catalog"].(bool); ok {
			v := catalog
			decoded.modelCatalogExplicit = &v
		}
		for _, field := range connectorInferenceConflictFields {
			if _, conflict := engineObj[field]; conflict {
				decoded.inferenceConflictField = field
				break
			}
		}
		return decoded
	}
	setting, config, model := buildTopLevelOnlyEngineConfig(topLevel)
	return decodedMainEngine{
		setting:                  setting,
		config:                   config,
		model:                    model,
		selectsEngine:            true,
		authoredAutoModelLocally: authoredAuto,
	}
}

// authoredAutoModelPath returns the YAML mapping path and value when an engine
// section or top-level model statically authors `auto` or `copilot/auto`
// (following engine.pi.model > engine.model > top-level model precedence).
func authoredAutoModelPath(engineVal any, topLevelModel string) ([]string, string, bool) {
	if engineObj, ok := engineVal.(map[string]any); ok {
		if piObj, ok := engineObj["pi"].(map[string]any); ok {
			if raw, exists := piObj["model"]; exists {
				if model, ok := raw.(string); ok && strings.TrimSpace(model) != "" {
					if m, isAuto := isAuthoredAutoModelValue(model); isAuto {
						return []string{"engine", "pi", "model"}, m, true
					}
					return nil, "", false
				}
			}
		}
		if raw, exists := engineObj["model"]; exists {
			if model, ok := raw.(string); ok && strings.TrimSpace(model) != "" {
				if m, isAuto := isAuthoredAutoModelValue(model); isAuto {
					return []string{"engine", "model"}, m, true
				}
				return nil, "", false
			}
		}
	}
	if m, isAuto := isAuthoredAutoModelValue(topLevelModel); isAuto {
		return []string{"model"}, m, true
	}
	return nil, "", false
}

// normalizedEngineObject returns the engine options of an engine object,
// unwrapping the `engine.pi` form the same way engine extraction does.
func normalizedEngineObject(engineObj map[string]any) map[string]any {
	if pi, ok := engineObj["pi"].(map[string]any); ok {
		return pi
	}
	return engineObj
}

func engineObjectDisablesModelRouting(engineObj map[string]any) bool {
	disabled, ok := normalizedEngineObject(engineObj)["model-routing"].(bool)
	return ok && !disabled
}

func engineObjectDeclaresModelChoice(engineObj map[string]any) bool {
	engineObj = normalizedEngineObject(engineObj)
	for _, key := range []string{"model", "model-routing", "fallback-models"} {
		if _, ok := engineObj[key]; ok {
			return true
		}
	}
	if env, ok := engineObj["env"].(map[string]any); ok {
		for key := range env {
			if isModelRoutingOverrideEnvKey(key) {
				return true
			}
		}
	}
	return false
}

// isPreferenceOnlyEngineObject reports whether an `engine:` object only expresses
// model/MCP preferences without selecting an engine.
func isPreferenceOnlyEngineObject(engineObj map[string]any) bool {
	if _, hasID := engineObj["id"]; hasID {
		return false
	}
	if _, hasRuntime := engineObj["runtime"]; hasRuntime {
		return false
	}
	hasPreference := false
	for k := range engineObj {
		switch k {
		case "model", "mcp":
			hasPreference = true
		default:
			return false
		}
	}
	return hasPreference
}

// extractImportedEngineSummary extracts engine specifications, first-wins MCP
// timeouts, and per-import preference-only engine facts from ordered imported
// frontmatters in breadth-first order.
func extractImportedEngineSummary(frontmatters []parser.ImportedFrontmatter) importedEngineSummary {
	summary := importedEngineSummary{
		perImportPrefs: make([]importedEnginePrefFact, len(frontmatters)),
	}
	for i, imported := range frontmatters {
		engineVal, hasEngine := imported.Frontmatter["engine"]
		if !hasEngine {
			continue
		}
		engineLog.Printf("Found engine config in import: %s", imported.Path)
		switch v := engineVal.(type) {
		case string:
			if engineJSON, err := json.Marshal(v); err == nil {
				summary.engines = append(summary.engines, string(engineJSON))
			}
		case map[string]any:
			if mcpVal, hasMCP := v["mcp"]; hasMCP {
				extractImportedEngineMCPTimeouts(mcpVal, imported.Path, &summary.mcpToolTimeout, &summary.mcpSessionTimeout)
			}
			_, hasID := v["id"]
			_, hasRuntime := v["runtime"]
			if hasID || hasRuntime {
				if engineJSON, err := json.Marshal(v); err == nil {
					summary.engines = append(summary.engines, string(engineJSON))
				}
			} else {
				var pref importedEnginePrefFact
				for _, key := range []string{"model", "model-routing", "fallback-models"} {
					if _, ok := v[key]; ok {
						pref.choiceDeclared = true
					}
				}
				if modelStr, ok := v["model"].(string); ok && modelStr != "" {
					pref.model = modelStr
				}
				summary.perImportPrefs[i] = pref
			}
		default:
			if engineJSON, err := json.Marshal(engineVal); err == nil {
				summary.engines = append(summary.engines, string(engineJSON))
			}
		}
	}
	return summary
}

func extractImportedEngineMCPTimeouts(mcpVal any, importPath string, toolTimeout, sessionTimeout *string) {
	mcpMap, ok := mcpVal.(map[string]any)
	if !ok {
		return
	}
	if *toolTimeout == "" {
		if ttStr, ok := mcpMap["tool-timeout"].(string); ok && ttStr != "" {
			*toolTimeout = ttStr
			engineLog.Printf("Extracted engine.mcp.tool-timeout from import %s: %s", importPath, ttStr)
		}
	}
	if *sessionTimeout == "" {
		if stStr, ok := mcpMap["session-timeout"].(string); ok && stStr != "" {
			*sessionTimeout = stStr
			engineLog.Printf("Extracted engine.mcp.session-timeout from import %s: %s", importPath, stStr)
		}
	}
}

// foldImportedEngineModelPreferences combines per-import top-level model and
// explicit model-routing: false facts from modelpolicy with preference-only
// engine facts in the original shared breadth-first import order.
func foldImportedEngineModelPreferences(prefs []importedEnginePrefFact, facts []modelpolicy.ImportFact) (string, bool) {
	var mergedModel string
	var choiceDeclared bool
	n := max(len(prefs), len(facts))
	for i := range n {
		if i < len(facts) {
			fact := facts[i]
			if fact.RouterDisabled || fact.ModelDeclared {
				choiceDeclared = true
			}
			if fact.Model != "" && mergedModel == "" {
				mergedModel = fact.Model
			}
		}
		if i < len(prefs) {
			pref := prefs[i]
			if pref.choiceDeclared {
				choiceDeclared = true
			}
			if pref.model != "" && mergedModel == "" {
				mergedModel = pref.model
			}
		}
	}
	return mergedModel, choiceDeclared
}

func topLevelEngineConfigFromBudgets(topLevelModel string, resolved budgets.Config) engineTopLevelConfig {
	return engineTopLevelConfig{
		maxTurns:           resolved.MaxTurns,
		maxToolDenials:     resolved.MaxToolDenials,
		maxToolCalls:       resolved.MaxToolCalls,
		maxAICredits:       resolved.MaxAICredits.Numeric,
		maxTurnCacheMisses: resolved.MaxTurnCacheMisses,
		maxRuns:            resolved.MaxRuns,
		model:              topLevelModel,
	}
}

func extractStringEngineConfig(engineStr string, topLevel engineTopLevelConfig) (string, *EngineConfig, string) {
	engineLog.Printf("Found engine in string format: %s", engineStr)
	return engineStr, &EngineConfig{
		ID:                 engineStr,
		MaxTurns:           topLevel.maxTurns,
		MaxToolDenials:     topLevel.maxToolDenials,
		MaxToolCalls:       topLevel.maxToolCalls,
		MaxRuns:            topLevel.maxRuns,
		MaxTurnCacheMisses: topLevel.maxTurnCacheMisses,
		MaxAICredits:       topLevel.maxAICredits,
	}, topLevel.model
}

func extractObjectEngineConfig(engineObj map[string]any, topLevel engineTopLevelConfig) (string, *EngineConfig, string) {
	engineLog.Print("Found engine in object format, parsing configuration")
	if pi, ok := engineObj["pi"].(map[string]any); ok {
		options := make(map[string]any, len(pi)+1)
		maps.Copy(options, pi)
		options["id"] = "pi"
		return extractReferencedEngineConfig(options, topLevel)
	}
	if runtime, hasRuntime := engineObj["runtime"]; hasRuntime {
		return extractInlineEngineConfig(runtime, engineObj, topLevel)
	}
	return extractReferencedEngineConfig(engineObj, topLevel)
}

func extractInlineEngineConfig(runtime any, engineObj map[string]any, topLevel engineTopLevelConfig) (string, *EngineConfig, string) {
	engineLog.Print("Found inline engine definition (engine.runtime sub-object)")
	config := &EngineConfig{IsInlineDefinition: true}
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
	applyInlineEngineFields(config, engineObj, topLevel)
	resolvedModel = resolveEngineModel(engineObj, topLevel, resolvedModel)
	engineLog.Printf("Extracted inline engine definition: runtimeID=%s, providerID=%s", config.ID, config.InlineProviderID)
	return config.ID, config, resolvedModel
}

func extractInlineProviderConfig(config *EngineConfig, provider any) string {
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

func parseNonEmptyAuthDefinition(authObj map[string]any) *AuthDefinition {
	authDef := parseAuthDefinition(authObj)
	if authDef.Strategy != "" || authDef.Secret != "" || authDef.TokenURL != "" ||
		authDef.ClientIDRef != "" || authDef.ClientSecretRef != "" || authDef.HeaderName != "" ||
		authDef.TokenField != "" {
		return authDef
	}
	return nil
}

func applyInlineEngineFields(config *EngineConfig, engineObj map[string]any, topLevel engineTopLevelConfig) {
	applyEngineDurableField(config, engineObj)
	applyEngineCooldownField(config, engineObj)
	applyEngineBareField(config, engineObj)
	applyEnginePermissionMode(config, engineObj)
	applyEngineContextWindowField(config, engineObj)
	config.MaxTurns = topLevel.maxTurns
	config.MaxToolDenials = topLevel.maxToolDenials
	config.MaxToolCalls = topLevel.maxToolCalls
	config.MaxRuns = topLevel.maxRuns
	config.MaxTurnCacheMisses = topLevel.maxTurnCacheMisses
	config.MaxAICredits = topLevel.maxAICredits
}

func extractReferencedEngineConfig(engineObj map[string]any, topLevel engineTopLevelConfig) (string, *EngineConfig, string) {
	config := &EngineConfig{}
	if id, ok := engineObj["id"].(string); ok {
		config.ID = id
	}
	if version, hasVersion := engineObj["version"]; hasVersion {
		config.Version = stringutil.ParseVersionValue(version)
	}
	if digest, ok := engineObj["checksums-sha256"].(string); ok {
		config.ChecksumsSHA256 = digest
	}
	resolvedModel := resolveEngineModel(engineObj, topLevel, "")
	applyReferencedEngineFields(config, engineObj, topLevel)
	engineLog.Printf("Extracted engine configuration: ID=%s", config.ID)
	return config.ID, config, resolvedModel
}

func applyReferencedEngineFields(config *EngineConfig, engineObj map[string]any, topLevel engineTopLevelConfig) {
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
	applyEngineTurnFields(config, engineObj, topLevel)
	applyEngineConcurrencyField(config, engineObj)
	applyEngineStringFields(config, engineObj)
	applyEngineHarnessField(config, engineObj)
	applyEngineEnvField(config, engineObj)
	applyEngineAuthField(config, engineObj)
	applyEngineArgsField(config, engineObj)
	applyEngineMCPField(config, engineObj)
	applyEngineExtensionsField(config, engineObj)
	applyEngineBooleanFields(config, engineObj)
	applyEngineTopLevelOverrides(config, topLevel)
}

func applyEngineModelRoutingField(config *EngineConfig, engineObj map[string]any) {
	if disabled, ok := engineObj["model-routing"].(bool); ok && !disabled {
		config.ModelRouting = nil
		config.ModelRoutingDisabled = true
		return
	}
	routing, ok := engineObj["model-routing"].(map[string]any)
	if !ok {
		return
	}
	modelRouting := &CopilotModelRoutingConfig{}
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

func resolveEngineModel(engineObj map[string]any, topLevel engineTopLevelConfig, fallback string) string {
	if modelStr, ok := engineObj["model"].(string); ok && modelStr != "" {
		// engine.model is an explicit override for this engine instance and takes
		// precedence over the top-level model (e.g. threat-detection.engine.model
		// selecting a different model than the main agent engine).
		return modelStr
	}
	if topLevel.model != "" {
		return topLevel.model
	}
	return fallback
}

func applyEngineProviderFields(config *EngineConfig, engineObj map[string]any) {
	if providerStr, ok := engineObj["model-provider"].(string); ok {
		config.LLMProvider = normalizeEngineProvider(providerStr)
	}
	if providerStr, ok := engineObj["provider"].(string); ok && !config.IsInlineDefinition {
		config.LLMProvider = normalizeEngineProvider(providerStr)
	}
}

func normalizeEngineProvider(provider string) LLMProvider {
	return LLMProvider(strings.ToLower(strings.TrimSpace(provider)))
}

func applyEnginePermissionMode(config *EngineConfig, engineObj map[string]any) {
	if permissionMode, ok := engineObj["permission-mode"].(string); ok {
		config.PermissionMode = permissionMode
	}
}

func applyEngineContextWindowField(config *EngineConfig, engineObj map[string]any) {
	if contextWindow, ok := engineObj["context-window"]; ok {
		config.ContextWindow = parsePositiveIntValue(contextWindow, "context-window")
	}
}

func applyEngineTurnFields(config *EngineConfig, engineObj map[string]any, topLevel engineTopLevelConfig) {
	if maxTurns, hasMaxTurns := engineObj["max-turns"]; hasMaxTurns {
		if parsed, err := budgets.DecodeMaxTurns(maxTurns); err == nil {
			config.MaxTurns = parsed
		}
	}
	if topLevel.maxTurns != "" {
		config.MaxTurns = topLevel.maxTurns
	}
	config.MaxToolDenials = topLevel.maxToolDenials
	config.MaxToolCalls = topLevel.maxToolCalls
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

func applyEngineConcurrencyField(config *EngineConfig, engineObj map[string]any) {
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

func applyEngineStringFields(config *EngineConfig, engineObj map[string]any) {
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

func applyEngineDriverField(config *EngineConfig, engineObj map[string]any) {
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
	config.InlineDriver = &InlineEngineDriver{
		Runtime:         runtime,
		Source:          source,
		MultipleRuntime: len(matched) > 1,
	}
	config.Driver = inlineCopilotSDKDriverWrapperPath
	engineLog.Printf("Extracted inline engine.driver runtime: %s", runtime)
}

func applyEngineHarnessField(config *EngineConfig, engineObj map[string]any) {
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

func extractEngineEnvMap(engineObj map[string]any) map[string]string {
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

func applyEngineEnvField(config *EngineConfig, engineObj map[string]any) {
	if env := extractEngineEnvMap(engineObj); env != nil {
		config.Env = env
	}
}

func applyEngineAuthField(config *EngineConfig, engineObj map[string]any) {
	authObj, ok := engineObj["auth"].(map[string]any)
	if !ok {
		return
	}
	config.Auth = parseEngineAuthConfig(authObj)
	applyEngineAuthEnv(config)
}

func applyEngineArgsField(config *EngineConfig, engineObj map[string]any) {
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

func applyEngineMCPField(config *EngineConfig, engineObj map[string]any) {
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

func applyEngineModelsField(config *EngineConfig, engineObj map[string]any) {
	models, ok := engineObj["models"].(map[string]any)
	if !ok {
		return
	}
	if defaultModel, ok := models["default"].(string); ok {
		config.Models.Default = defaultModel
	}
	switch supported := models["supported"].(type) {
	case []any:
		for _, entry := range supported {
			if text, ok := entry.(string); ok {
				config.Models.Supported = append(config.Models.Supported, text)
			}
		}
	case []string:
		config.Models.Supported = append(config.Models.Supported, supported...)
	}
}

func applyEngineExtensionsField(config *EngineConfig, engineObj map[string]any) {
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

func applyEngineBooleanFields(config *EngineConfig, engineObj map[string]any) {
	applyEngineBareField(config, engineObj)
	applyEngineDynamicWorkflowsField(config, engineObj)
	if sdkVal, ok := engineObj["copilot-sdk"].(bool); ok {
		config.CopilotSDK = sdkVal
		engineLog.Printf("Extracted copilot-sdk: %v", config.CopilotSDK)
	}
	if sdk, ok := engineObj["copilot-sdk"].(map[string]any); ok {
		config.CopilotSDK = true
		pin := &copilotSDKNPMProjectPin{}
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

func applyEngineDynamicWorkflowsField(config *EngineConfig, engineObj map[string]any) {
	if enabled, ok := engineObj["dynamic-workflows"].(bool); ok {
		config.DynamicWorkflows = &enabled
		engineLog.Printf("Extracted dynamic-workflows: %v", enabled)
	}
}

func applyEngineBareField(config *EngineConfig, engineObj map[string]any) {
	if bare, ok := engineObj["bare"].(bool); ok {
		config.Bare = bare
		engineLog.Printf("Extracted bare mode: %v", config.Bare)
	}
	if catalog, ok := engineObj["model-catalog"].(bool); ok {
		config.ModelCatalogDisabled = !catalog
		engineLog.Printf("Extracted model-catalog: %v", catalog)
	}
}

func applyEngineTopLevelOverrides(config *EngineConfig, topLevel engineTopLevelConfig) {
	if topLevel.maxTurns != "" {
		config.MaxTurns = topLevel.maxTurns
	}
	if topLevel.maxToolCalls != "" {
		config.MaxToolCalls = topLevel.maxToolCalls
	}
	config.MaxRuns = topLevel.maxRuns
	config.MaxTurnCacheMisses = topLevel.maxTurnCacheMisses
	config.MaxAICredits = topLevel.maxAICredits
}

func buildTopLevelOnlyEngineConfig(topLevel engineTopLevelConfig) (string, *EngineConfig, string) {
	if topLevel.maxTurns != "" || topLevel.maxToolDenials != "" || topLevel.maxToolCalls != "" || topLevel.maxAICredits != 0 ||
		topLevel.maxRuns > 0 || topLevel.maxTurnCacheMisses > 0 || topLevel.model != "" {
		return "", &EngineConfig{
			MaxTurns:           topLevel.maxTurns,
			MaxToolDenials:     topLevel.maxToolDenials,
			MaxToolCalls:       topLevel.maxToolCalls,
			MaxRuns:            topLevel.maxRuns,
			MaxTurnCacheMisses: topLevel.maxTurnCacheMisses,
			MaxAICredits:       topLevel.maxAICredits,
		}, topLevel.model
	}
	engineLog.Print("No engine configuration found in frontmatter")
	return "", nil, ""
}

// getAgenticEngine returns the agentic engine for the given engine setting
func (c *Compiler) getAgenticEngine(engineSetting string) (CodingAgentEngine, error) {
	if engineSetting == "" {
		defaultEngine := c.engineRegistry.GetDefaultEngine()
		engineLog.Printf("Using default engine: %s", defaultEngine.GetID())
		return defaultEngine, nil
	}

	engineLog.Printf("Getting agentic engine for setting: %s", engineSetting)

	// First try exact match
	if c.engineRegistry.IsValidEngine(engineSetting) {
		engine, err := c.engineRegistry.GetEngine(engineSetting)
		if err == nil {
			engineLog.Printf("Found engine by exact match: %s", engine.GetID())
		}
		return engine, err
	}

	// Try prefix match for backward compatibility
	engine, err := c.engineRegistry.GetEngineByPrefix(engineSetting)
	if err == nil {
		engineLog.Printf("Found engine by prefix match: %s", engine.GetID())
		return engine, nil
	}

	engineLog.Printf("Failed to find engine for setting %s: %v", engineSetting, err)

	validEngines := c.engineRegistry.GetSupportedEngines()
	suggestions := parser.FindClosestMatches(engineSetting, validEngines, 1)
	enginesStr := strings.Join(validEngines, ", ")

	errMsg := fmt.Sprintf("invalid engine: %s. Valid engines are: %s.\n\nExample:\nengine: copilot\n\nSee: %s",
		engineSetting, enginesStr, constants.DocsEnginesURL)
	if len(suggestions) > 0 {
		errMsg = fmt.Sprintf("invalid engine: %s. Valid engines are: %s.\n\nDid you mean: %s?\n\nExample:\nengine: copilot\n\nSee: %s",
			engineSetting, enginesStr, suggestions[0], constants.DocsEnginesURL)
	}

	return nil, errors.New(errMsg)
}

// extractEngineConfigFromJSON parses engine configuration from JSON string (from included files).
func (c *Compiler) extractEngineConfigFromJSON(engineJSON string) (*EngineConfig, string, error) {
	if engineJSON == "" {
		return nil, "", nil
	}

	var engineData any
	if err := json.Unmarshal([]byte(engineJSON), &engineData); err != nil {
		return nil, "", fmt.Errorf("engine configuration must contain valid JSON: %w", err)
	}

	var (
		config *EngineConfig
		model  string
	)
	switch v := engineData.(type) {
	case string:
		_, config, model = extractStringEngineConfig(v, engineTopLevelConfig{})
	case map[string]any:
		_, config, model = extractObjectEngineConfig(v, engineTopLevelConfig{})
	default:
		_, config, model = buildTopLevelOnlyEngineConfig(engineTopLevelConfig{})
	}
	// Strict policy is validated after merging, using the main workflow's mode.
	if err := validateEngineCooldown(config); err != nil {
		return nil, "", err
	}
	return config, model, nil
}

// applyEngineAuthEnv populates config.Env with AWF_AUTH_* environment variables
// derived from config.Auth. Existing config.Env values take precedence so users
// can explicitly override auth-derived values via engine.env.
func applyEngineAuthEnv(config *EngineConfig) {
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
