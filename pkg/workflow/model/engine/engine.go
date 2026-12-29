// Package engine owns settings shared by the authored engine decoder and the
// resolved workflow. Keeping values here lets engineconfig read one declaration
// without importing the assembled model or its workflow features.
// The model and workflow aliases preserve Go source compatibility, but reflection
// reports this package as the defining package of these settings.
package engine

import "regexp"

type CopilotSDKNPMProjectPin struct {
	Version string
	SHA256  string
}

var copilotSDKPinVersionPattern = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

var copilotSDKPinSHA256Pattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

func (pin *CopilotSDKNPMProjectPin) Valid() bool {
	return copilotSDKPinVersionPattern.MatchString(pin.Version) && copilotSDKPinSHA256Pattern.MatchString(pin.SHA256)
}

// EngineConfig represents the parsed engine configuration
type EngineConfig struct {
	ID                 string
	Version            string
	Cooldown           *int        // Minimum release age in days; nil defaults to 3, zero disables it.
	CooldownError      error       `json:"-" yaml:"-"`
	ChecksumsSHA256    string      // Trusted release checksum-manifest digest (Copilot CLI only)
	LLMProvider        LLMProvider // Inference provider override for this engine (engine.provider / engine.model-provider)
	ContextWindow      int         // Model context window metadata for engines that need explicit model catalog entries
	PermissionMode     string
	DeprecatedMaxTurns string `json:"-" yaml:"-"` // Deprecated engine.max-turns value fed into the budgets slice during resolution
	MaxContinuations   int    // Maximum number of continuations for autopilot mode (copilot engine only; > 1 enables --autopilot)
	Concurrency        JobConcurrency
	UserAgent          string
	Command            string // Custom executable path (when set, skip installation steps)
	HarnessScript      string // Custom Node.js harness script filename (replaces engine default harness script when supported)
	Driver             string // Custom driver script filename or command. For the copilot engine (engine.driver), supports .js/.cjs/.mjs (Node.js), .py (Python), .ts/.mts (TypeScript), .rb (Ruby), or a bare command name. For the pi engine (engine.driver), supports .js/.cjs/.mjs or a bare basename resolved from the setup-action directory.
	InlineDriver       *InlineEngineDriver
	Env                map[string]string
	Features           map[string]any
	FeaturesError      error             `json:"-" yaml:"-"`
	Auth               *EngineAuthConfig // Engine-level auth config (mapped to AWF_AUTH_* env vars for API proxy sidecar auth)
	Config             string
	Args               []string
	Agent              string // Agent identifier for copilot --agent flag (copilot engine only)
	APITarget          string // Custom API endpoint hostname (e.g., "api.acme.ghe.com" or "api.enterprise.githubcopilot.com")
	Bare               bool   // When true, disables automatic loading of context/instructions (copilot: --no-custom-instructions, claude: --bare, codex: --no-system-prompt, gemini: GEMINI_SYSTEM_MD=/dev/null)
	DynamicWorkflows   *bool  // When false, disables dynamic workflows for engines that support them
	ChildSessions      bool   // Expose child-session delegation without requiring named agents.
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
	DurableError error `json:"-" yaml:"-"`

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
	CopilotSDKPin *CopilotSDKNPMProjectPin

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

// DynamicWorkflowsEnabled reports whether dynamic workflows are enabled in the engine configuration.
// The feature requires explicit opt-in for every engine.
func (e *EngineConfig) DynamicWorkflowsEnabled() bool {
	return e != nil && e.DynamicWorkflows != nil && *e.DynamicWorkflows
}

type DurableConfig struct {
	RetentionDays int `json:"retention-days"`
}

// LLMProvider identifies the inference provider used by an engine (e.g. "github", "anthropic", "openai").
type LLMProvider string

// String returns the string representation of the provider, satisfying the fmt.Stringer interface.
func (p LLMProvider) String() string {
	return string(p)
}

type CopilotModelRoutingConfig struct {
	Goal          string
	Mode          string
	AllowedModels []string
	// Implicit marks the compiler's cost/auto default, as opposed to an
	// authored or imported engine.model-routing block. It is never emitted.
	Implicit bool `json:"-" yaml:"-"`
	// Requested is the router value (for example router/economy) that selected
	// routing through the main agent's model, or "" for engine.model-routing.
	Requested string `json:"-" yaml:"-"`
	// SizeAlias preserves the original choice for provider and detector
	// inheritance after the routed main model is cleared.
	SizeAlias string `json:"-" yaml:"-"`
	// Selector is the main agent's model expression, in its downstream-job form,
	// when the activation job decides from it at run time whether routing applies
	// and with which mode. It is never emitted.
	Selector string `json:"-" yaml:"-"`
}

// JobConcurrency retains the distinction between an omitted and an explicit false cancellation policy.
type JobConcurrency struct {
	Group      string
	Cancel     *bool
	Queue      string
	Expression bool
}
