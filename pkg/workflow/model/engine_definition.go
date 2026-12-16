package model

// EngineCapabilities captures optional engine features.
// New capabilities should be added here so existing engines inherit the zero-value default.
type EngineCapabilities struct {
	// ToolsAllowlist reports whether the engine supports MCP tool allow-listing.
	ToolsAllowlist bool

	// MCP reports whether the engine supports MCP servers directly.
	MCP bool

	// MCPBootstrapWithFirewall requires proxy configuration even without servers.
	MCPBootstrapWithFirewall bool

	// MCPGatewayTopologyHost keeps the isolated gateway hostname instead of localhost.
	MCPGatewayTopologyHost bool

	// RemoteGitHubTokenAlias exposes the remote MCP token under the CLI's legacy name.
	RemoteGitHubTokenAlias bool

	// GitHubCLIProxy includes GitHub in explicit tools.cli-proxy mounts.
	GitHubCLIProxy bool

	// AutoMCPCLI augments active CLI mounts with GitHub, work-queue and custom servers.
	AutoMCPCLI bool

	// MaxTurns reports whether the engine supports the max-turns feature.
	MaxTurns bool

	// ContextWindow reports whether the engine supports the context-window feature.
	ContextWindow bool

	// WebSearch reports whether the engine has built-in support for the web-search tool.
	WebSearch bool

	// WebFetchFallback opts the engine into the built-in stdio web-fetch MCP server.
	WebFetchFallback bool

	// MaxContinuations reports whether the engine supports the max-continuations feature.
	// When true, max-continuations > 1 enables autopilot/multi-run mode for the engine.
	MaxContinuations bool

	// NativeAgentFile reports whether the engine handles agent-file imports natively
	// in its own execution steps (reading the file, stripping frontmatter, and prepending the
	// content to the prompt at runtime). When false, the compiler is responsible for including
	// the agent file content in prompt.txt during the activation job so that the engine just
	// reads the standard /tmp/gh-aw/aw-prompts/prompt.txt as usual.
	NativeAgentFile bool

	// BareMode reports whether the engine supports the bare mode feature (engine.bare: true),
	// which suppresses automatic loading of context and custom instructions. When false,
	// specifying bare: true emits a warning and has no effect.
	BareMode bool

	// BashCommandAllowlist reports whether the engine enforces a bash command allowlist
	// derived from tools.bash: [cmd1, cmd2, ...]. When true, the engine maps the
	// allowlist to its own CLI syntax (e.g. --allowed-tools Bash(cmd), run_shell_command(cmd)).
	// When false, a restricted tools.bash allowlist is silently ignored at runtime,
	// so the compiler emits an error to prevent the allowlist illusion.
	BashCommandAllowlist bool

	// BashDisable reports whether the engine can fully refuse all bash/shell tool calls
	// when tools.bash is completely disabled (tools.bash: false, or tools.bash: []).
	// This is a coarser capability than BashCommandAllowlist: an engine may be unable to
	// enforce a partial per-command allowlist yet still be able to turn shell execution
	// off entirely (e.g. Codex's `features.shell_tool=false` config flag). When true, the
	// compiler allows a fully-disabled tools.bash even if BashCommandAllowlist is false.
	BashDisable bool

	// Plugins reports whether the engine can install Agent Plugins.
	Plugins bool

	// DynamicWorkflows reports whether the engine supports loading saved dynamic workflows.
	DynamicWorkflows bool
}

// AuthStrategy identifies how an engine authenticates with its provider.
type AuthStrategy string

const (
	// AuthStrategyAPIKey uses a direct API key sent via a header (default when Secret is set).
	AuthStrategyAPIKey AuthStrategy = "api-key"
	// AuthStrategyOAuthClientCreds exchanges client credentials for a bearer token before each call.
	AuthStrategyOAuthClientCreds AuthStrategy = "oauth-client-credentials"
	// AuthStrategyBearer sends a pre-obtained token as a standard Authorization: Bearer header.
	AuthStrategyBearer AuthStrategy = "bearer"
)

// AuthDefinition describes how the engine authenticates with a provider backend.
// It supports OAuth client-credentials flows, custom header injection, and
// template-based secret references.
//
// For backwards compatibility, a plain auth.secret field without a strategy is treated as
// AuthStrategyAPIKey.
type AuthDefinition struct {
	// Strategy selects the authentication flow (api-key, oauth-client-credentials, bearer).
	// Defaults to api-key when Secret is non-empty and Strategy is unset.
	Strategy AuthStrategy `yaml:"strategy,omitempty" json:"strategy"`

	// Secret is the env-var / GitHub Actions secret name that holds the raw API key or token.
	// Required for api-key and bearer strategies.
	Secret string `yaml:"secret,omitempty" json:"secret"`

	// TokenURL is the OAuth token endpoint (e.g. "https://auth.example.com/oauth/token").
	// Required for oauth-client-credentials strategy.
	TokenURL string `yaml:"token-url,omitempty" json:"token-url"`

	// ClientIDRef is the secret name that holds the OAuth client ID.
	// The "Ref" suffix indicates this is a reference to a GitHub Actions secret name,
	// not the secret value itself. Required for oauth-client-credentials strategy.
	ClientIDRef string `yaml:"client-id,omitempty" json:"client-id"`

	// ClientSecretRef is the secret name that holds the OAuth client secret.
	// The "Ref" suffix indicates this is a reference to a GitHub Actions secret name,
	// not the secret value itself. Required for oauth-client-credentials strategy.
	ClientSecretRef string `yaml:"client-secret,omitempty" json:"client-secret"`

	// TokenField is the JSON field name in the token response that contains the access token.
	// Defaults to "access_token" when empty.
	TokenField string `yaml:"token-field,omitempty" json:"token-field"`

	// HeaderName is the HTTP header to inject the token into (e.g. "api-key").
	// Required when strategy is not bearer (bearer always uses Authorization header).
	HeaderName string `yaml:"header-name,omitempty" json:"header-name"`
}

// RequestShape describes non-standard URL and body transformations applied to each
// API call before it is sent to the provider backend.
type RequestShape struct {
	// PathTemplate is a URL path template with {model} and other variable placeholders
	// (e.g. "/openai/deployments/{model}/chat/completions").
	PathTemplate string `yaml:"path-template,omitempty" json:"path-template"`

	// Query holds static or template query-parameter values appended to every request
	// (e.g. {"api-version": "2024-10-01-preview"}).
	Query map[string]string `yaml:"query,omitempty" json:"query"`

	// BodyInject holds key/value pairs injected into the JSON request body before sending
	// (e.g. {"appKey": "{APP_KEY_SECRET}"}).
	BodyInject map[string]string `yaml:"body-inject,omitempty" json:"body-inject"`
}

// ProviderSelection identifies the AI provider for an engine (e.g. "anthropic", "openai").
// It optionally carries advanced authentication and request-shaping configuration for
// non-standard backends.
type ProviderSelection struct {
	Name    string          `yaml:"name,omitempty"`
	Auth    *AuthDefinition `yaml:"auth,omitempty"`
	Request *RequestShape   `yaml:"request,omitempty"`
}

// ModelSelection specifies the default and supported models for an engine.
type ModelSelection struct {
	Default   string   `yaml:"default,omitempty"`
	Supported []string `yaml:"supported,omitempty"`
}

// EngineCapabilitiesDefinition captures declarative engine capabilities loaded from
// engine definition frontmatter.
type EngineCapabilitiesDefinition struct {
	TaskModelRouting     bool `yaml:"task-model-routing,omitempty"`
	ToolsAllowlist       bool `yaml:"tools-allowlist,omitempty"`
	GitHubCLIProxy       bool `yaml:"github-cli-proxy,omitempty"`
	AutoMCPCLI           bool `yaml:"auto-mcp-cli,omitempty"`
	MaxTurns             bool `yaml:"max-turns,omitempty"`
	WebSearch            bool `yaml:"web-search,omitempty"`
	WebFetchFallback     bool `yaml:"web-fetch-fallback,omitempty"`
	MaxContinuations     bool `yaml:"max-continuations,omitempty"`
	NativeAgentFile      bool `yaml:"native-agent-file,omitempty"`
	BareMode             bool `yaml:"bare-mode,omitempty"`
	BashCommandAllowlist bool `yaml:"bash-command-allowlist,omitempty"`
	BashDisable          bool `yaml:"bash-disable,omitempty"`
}

// ToRuntimeCapabilities converts the declarative capabilities definition into the
// runtime EngineCapabilities struct used by CodingAgentEngine implementations.
func (d EngineCapabilitiesDefinition) ToRuntimeCapabilities() EngineCapabilities {
	return EngineCapabilities{
		ToolsAllowlist:       d.ToolsAllowlist,
		GitHubCLIProxy:       d.GitHubCLIProxy,
		AutoMCPCLI:           d.AutoMCPCLI,
		MaxTurns:             d.MaxTurns,
		WebSearch:            d.WebSearch,
		WebFetchFallback:     d.WebFetchFallback,
		MaxContinuations:     d.MaxContinuations,
		NativeAgentFile:      d.NativeAgentFile,
		BareMode:             d.BareMode,
		BashCommandAllowlist: d.BashCommandAllowlist,
		BashDisable:          d.BashDisable,
	}
}

// EnginePluginsDefinition declares how a behavior-defined engine consumes Agent Plugins
// (https://agent-plugins.org). Declaring this block enables the engine's Plugins capability.
// Plugins are always checked out at their pinned commit SHA; `directory` stages each plugin
// in a workspace folder scanned by the engine, and `install-args` runs the engine CLI's
// plugin installation command. When both mechanisms are configured together, both run for
// every plugin: the plugin is staged into `directory` and also installed via the CLI. This
// intentional dual-install flow supports engines that need staged files for discovery plus a
// registration command.
type EnginePluginsDefinition struct {
	// Directory is the workspace-relative folder the engine scans for plugins
	// (for example ".cursor/plugins").
	Directory string `yaml:"directory,omitempty"`
	// CommandName overrides the CLI executable used for `install-args`.
	// Defaults to the execution command name.
	CommandName string `yaml:"command-name,omitempty"`
	// InstallArgs are the CLI arguments placed before the local plugin path
	// (for example ["plugin", "install"]).
	InstallArgs []string `yaml:"install-args,omitempty"`
}

// EngineManifestDefinition describes engine-specific files and folders that alter
// agent behaviour and must be protected from untrusted pull requests.
type EngineManifestDefinition struct {
	Files        []string `yaml:"files,omitempty"`
	PathPrefixes []string `yaml:"path-prefixes,omitempty"`
}

// EngineNetworkDefinition declares the engine's default network requirements.
// Defaults are always included. ProviderDomains maps a "provider/model" prefix
// to the API domain that must additionally be reachable for that provider.
type EngineNetworkDefinition struct {
	Defaults        []string          `yaml:"defaults,omitempty"`
	ProviderDomains map[string]string `yaml:"provider-domains,omitempty"`
	// DefaultProvider names the provider key used when the model carries no
	// "provider/" prefix. When empty, no provider domain is added.
	DefaultProvider string `yaml:"default-provider,omitempty"`
}

// EngineInstallationDefinition describes how an engine CLI is installed.
// EnginePythonRequirement pins one Python distribution to a version and wheel SHA-256.
type EnginePythonRequirement struct {
	Name    string `yaml:"name"`
	Version string `yaml:"version"`
	SHA256  string `yaml:"sha256"`
}

type EngineInstallationDefinition struct {
	PackageManager string `yaml:"package-manager,omitempty"`
	PackageName    string `yaml:"package-name,omitempty"`
	Version        string `yaml:"version,omitempty"`
	// Requirements is the pip-only complete hash-locked dependency list.
	Requirements        []EnginePythonRequirement `yaml:"requirements,omitempty"`
	ExcludeDependencies []string                  `yaml:"exclude-dependencies,omitempty"`
	StepName            string                    `yaml:"step-name,omitempty"`
	BinaryName          string                    `yaml:"binary-name,omitempty"`
	IncludeNodeSetup    bool                      `yaml:"include-node-setup,omitempty"`
	PostInstallScripts  bool                      `yaml:"post-install-scripts,omitempty"`
	// Deprecated: workflow engine.cooldown replaces this compiler-ignored metadata.
	Cooldown         *bool  `yaml:"cooldown,omitempty"`
	VerifyCommand    string `yaml:"verify-command,omitempty"`
	VerifyStepName   string `yaml:"verify-step-name,omitempty"`
	DocumentationURL string `yaml:"docs-url,omitempty"`
}

// EngineConfigFileDefinition describes a configuration file that should be written
// before executing the engine CLI.
type EngineConfigFileDefinition struct {
	Path          string `yaml:"path,omitempty"`
	StepName      string `yaml:"step-name,omitempty"`
	Content       string `yaml:"content,omitempty"`
	MergeStrategy string `yaml:"merge-strategy,omitempty"`
}

// EngineExecutionDefinition describes the common CLI execution pattern used by
// behavior-defined engines.
type EngineExecutionDefinition struct {
	CommandName            string   `yaml:"command-name,omitempty"`
	Args                   []string `yaml:"args,omitempty"`
	StepName               string   `yaml:"step-name,omitempty"`
	ModelEnvVarName        string   `yaml:"model-env-var,omitempty"`
	ModelEnvProviderPrefix string   `yaml:"model-env-provider-prefix,omitempty"`
	ModelFlag              string   `yaml:"model-flag,omitempty"`
	MCPConfigEnvVar        string   `yaml:"mcp-config-env-var,omitempty"`
	MCPConfigFlag          string   `yaml:"mcp-config-flag,omitempty"`
	WriteTimestamp         bool     `yaml:"write-timestamp,omitempty"`
	ProviderEnvMode        string   `yaml:"provider-env-mode,omitempty"`
	// ProtectedSessionCapture parses the final stderr attempt from AWF's native
	// host-only capture. Raw stdout/stderr are not published as artifacts.
	ProtectedSessionCapture bool `yaml:"protected-session-capture,omitempty"`
	// Env holds additional static environment variables to inject into the
	// execution step.  Values are rendered verbatim and are not filtered
	// through the secrets allowlist, so they must not contain secret values.
	Env map[string]string `yaml:"env,omitempty"`
}

// EngineMCPDefinition describes how to render MCP configuration for a
// behavior-defined engine.
type EngineMCPDefinition struct {
	ConfigPath string `yaml:"config-path,omitempty"`
	// ConfigAdapter is the JavaScript source of a Node.js script that converts
	// the MCP gateway's raw output configuration into the format expected by
	// this engine. When non-empty the script is written to
	// ${RUNNER_TEMP}/gh-aw/actions/<engine-id>_mcp_config_adapter.cjs before the
	// MCP gateway starts, and start_mcp_gateway.cjs executes it (instead of a
	// built-in per-engine converter) once the gateway has produced its output.
	// The script can read MCP_GATEWAY_OUTPUT, MCP_GATEWAY_DOMAIN,
	// MCP_GATEWAY_HOST_DOMAIN, MCP_GATEWAY_PORT and GH_AW_MCP_CLI_SERVERS from
	// the environment, mirroring the built-in converters, and is expected to
	// write its own config file (e.g. via ConfigPath above).
	ConfigAdapter string `yaml:"config-adapter,omitempty"`
}

// EngineBehaviorDefinition captures declarative runtime behaviour for a custom
// engine definition.
type EngineBehaviorDefinition struct {
	SecretStrategy      string                        `yaml:"secret-strategy,omitempty"`
	SupportedEnvVarKeys []string                      `yaml:"supported-env-var-keys,omitempty"`
	Capabilities        EngineCapabilitiesDefinition  `yaml:"capabilities,omitempty"`
	Manifest            *EngineManifestDefinition     `yaml:"manifest,omitempty"`
	Network             *EngineNetworkDefinition      `yaml:"network,omitempty"`
	Installation        *EngineInstallationDefinition `yaml:"installation,omitempty"`
	Plugins             *EnginePluginsDefinition      `yaml:"plugins,omitempty"`
	ConfigFile          *EngineConfigFileDefinition   `yaml:"config-file,omitempty"`
	Execution           *EngineExecutionDefinition    `yaml:"execution,omitempty"`
	Durable             *EngineDurableDefinition      `yaml:"durable,omitempty"`
	MCP                 *EngineMCPDefinition          `yaml:"mcp,omitempty"`
	// OutputFiles are untrusted diagnostic files retained by the redaction-gated
	// agent artifact upload; they do not enable structured session parsing.
	OutputFiles []string `yaml:"output-files,omitempty"`
	// HarnessScript is the JavaScript source of a Node.js harness that spawns the
	// engine CLI.  When non-empty the script is written to
	// ${RUNNER_TEMP}/gh-aw/actions/<engine-id>_harness.cjs before execution and the
	// engine is launched via:
	//   node <harness-path> <command-name> [args...]
	// The harness can read process.env.GH_AW_PROMPT for the prompt-file path and
	// process.env.AWF_REFLECT_ENABLED / the AWF reflect JSON file to dynamically
	// configure the engine CLI at runtime.
	HarnessScript string `yaml:"harness-script,omitempty"`
	// LogParser is the JavaScript source of a log-parser function for the engine.
	// When non-empty, the script is written to
	// ${RUNNER_TEMP}/gh-aw/actions/<engine-id>_log_parser.cjs before the post-agent
	// log-parsing step runs.  The script must define a parseLog(logContent) function
	// that returns {markdown, logEntries, mcpFailures, maxTurnsHit} — the same
	// contract used by the built-in engine parsers (e.g. parse_claude_log.cjs).
	// A createEngineLogParser wrapper is automatically appended so the author only
	// needs to provide the parsing function; the wrapper handles exports and bootstrap.
	LogParser string `yaml:"log-parser,omitempty"`
}

// EngineDurableDefinition reuses normal installation and execution behavior for
// engines whose durable harness differs from their ordinary invocation.
type EngineDurableDefinition struct {
	Files         []string                       `yaml:"files,omitempty"`
	Installation  []EngineInstallationDefinition `yaml:"installation,omitempty"`
	Execution     *EngineExecutionDefinition     `yaml:"execution,omitempty"`
	HarnessScript string                         `yaml:"harness-script,omitempty"`
}

// AuthBinding maps a logical authentication role to a secret name.
type AuthBinding struct {
	Role   string `yaml:"role"`
	Secret string `yaml:"secret"`
}

// RequiredSecretNames returns the env-var names that must be provided at runtime for
// this AuthDefinition. Returns an empty slice when Auth is nil.
func (a *AuthDefinition) RequiredSecretNames() []string {
	if a == nil {
		return []string{}
	}
	var secrets []string
	switch a.Strategy {
	case AuthStrategyOAuthClientCreds:
		if a.ClientIDRef != "" {
			secrets = append(secrets, a.ClientIDRef)
		}
		if a.ClientSecretRef != "" {
			secrets = append(secrets, a.ClientSecretRef)
		}
	default:
		// api-key, bearer, or unset strategy – Secret is the raw credential.
		if a.Secret != "" {
			secrets = append(secrets, a.Secret)
		}
	}
	return secrets
}

// EngineDefinition holds the declarative metadata for an AI engine.
// It is separate from the runtime adapter (CodingAgentEngine) to allow the catalog
// layer to carry identity and provider information without coupling to implementation.
type EngineDefinition struct {
	ID           string `yaml:"id"`
	DisplayName  string `yaml:"display-name,omitempty"`
	Description  string `yaml:"description,omitempty"`
	Experimental bool   `yaml:"experimental,omitempty"`
	// Version is the default engine version applied to EngineConfig.Version when
	// the workflow's own frontmatter (or an inline engine override) does not set
	// an explicit version. This lets a shared engine definition (e.g. a
	// behavior-defined engine imported from a Markdown file) carry a pinned
	// default version that downstream steps and env vars (such as
	// GH_AW_ENGINE_VERSION) can rely on even when workflows omit engine.version.
	Version string `yaml:"version,omitempty"`
	// DetectionEngine is accepted for compatibility and ignored. Select a detector
	// with safe-outputs.threat-detection.engine in the consuming workflow.
	DetectionEngine string `yaml:"detection-engine,omitempty"`
	// MCP indicates whether the engine supports MCP. Nil defaults to supported.
	MCP              *bool  `yaml:"mcp,omitempty"`
	GHSkillAgentName string `yaml:"gh-skill-agent-name,omitempty"`
	// RuntimeID maps to the CodingAgentEngine registered in EngineRegistry.
	// Defaults to ID when omitted.
	RuntimeID string                    `yaml:"runtime-id,omitempty"`
	Provider  ProviderSelection         `yaml:"provider,omitempty"`
	Models    ModelSelection            `yaml:"models,omitempty"`
	Auth      []AuthBinding             `yaml:"auth,omitempty"`
	Options   map[string]any            `yaml:"options,omitempty"`
	Behaviors *EngineBehaviorDefinition `yaml:"behaviors,omitempty"`
}

// EngineDefinitions contains the selected definition and workflow-local declarations.
// An inline provider override can refer to a runtime declared by an earlier import.
type EngineDefinitions struct {
	ByID             map[string]*EngineDefinition
	DeclaredRuntimes []*EngineDefinition
}
