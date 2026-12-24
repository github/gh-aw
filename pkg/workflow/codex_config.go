package workflow

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"path"
	"strings"
	"time"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
	"github.com/pelletier/go-toml/v2"
)

type codexNativeConfig struct {
	Defaults       map[string]any `json:"defaults"`
	Overrides      map[string]any `json:"overrides"`
	DisablePlugins bool           `json:"disablePlugins"`
}

func parseCodexConfig(config string) (map[string]any, error) {
	result := make(map[string]any)
	if strings.TrimSpace(config) == "" {
		return result, nil
	}
	if strings.Contains(config, "${{") {
		return nil, errors.New("engine.config: GitHub Actions expressions are not supported in Codex TOML; set the value in engine.env and reference it as ${ENV_VAR} instead")
	}
	if err := toml.Unmarshal([]byte(config), &result); err != nil {
		return nil, fmt.Errorf("engine.config: invalid Codex TOML configuration: %w", err)
	}
	if err := validateCodexConfigValues(result); err != nil {
		return nil, err
	}
	if policy, ok := result["shell_environment_policy"].(map[string]any); ok {
		if _, canonical := policy["filters"]; canonical {
			for _, legacy := range []string{"exclude", "include_only"} {
				if _, exists := policy[legacy]; exists {
					return nil, fmt.Errorf("engine.config: shell_environment_policy mixes filters with %s; use either a filters table or legacy exclude/include_only arrays, not both", legacy)
				}
			}
		}
	}
	return result, nil
}

func validateCodexConfigValues(value any) error {
	switch typed := value.(type) {
	case map[string]any:
		for _, entry := range typed {
			if err := validateCodexConfigValues(entry); err != nil {
				return err
			}
		}
	case []any:
		for _, entry := range typed {
			if err := validateCodexConfigValues(entry); err != nil {
				return err
			}
		}
	case string, bool:
	case float64:
		if math.IsNaN(typed) || math.IsInf(typed, 0) {
			return errors.New("engine.config: Codex numeric values must be finite")
		}
	case int64:
		if typed < -9007199254740991 || typed > 9007199254740991 {
			return errors.New("engine.config: Codex integer values must be within the runtime's safe integer range")
		}
	default:
		return fmt.Errorf("engine.config: unsupported Codex TOML value type %T; use strings, booleans, numbers, arrays, or tables", value)
	}
	return nil
}

func (e *CodexEngine) buildNativeConfig(workflowData *EngineRun, mcpTools []string) (*codexNativeConfig, error) {
	config := &codexNativeConfig{
		Defaults: map[string]any{
			"history": map[string]any{"persistence": "none"},
			"otel":    map[string]any{"metrics_exporter": "none"},
			"shell_environment_policy": map[string]any{
				"inherit":                 "all",
				"ignore_default_excludes": false,
				"include_only":            codexShellEnvironmentVars(workflowData),
			},
		},
		Overrides:      make(map[string]any),
		DisablePlugins: !isPluginsEnabled(workflowData),
	}
	features := map[string]any{"plugins": !config.DisablePlugins}
	if e.ResolveLLMProvider(workflowData) == LLMProviderGitHub {
		// Direct mode exposes function-backed exec_command, not the unsupported
		// code-mode exec custom tool.
		features["shell_tool"] = !workflowData.EffectiveTools().BashDisabled
		features["code_mode"] = false
		features["code_mode_only"] = false
		config.Defaults["model_catalog_json"] = path.Join(codexHome(workflowData), "models.json")
	}
	config.Defaults["features"] = features
	if runFirewallEnabled(workflowData) {
		config.Defaults["model_provider"] = codexOpenAIProxyProviderID
		proxy := map[string]any{
			"name":                 codexOpenAIProxyProviderName,
			"base_url":             e.getOpenAIProxyProviderBaseURL(workflowData),
			"wire_api":             "responses",
			"requires_openai_auth": false,
			"supports_websockets":  false,
		}
		configureCodexProxyAuthentication(proxy, workflowData)
		if workflowData.Network().HostedWeb != nil &&
			workflowData.Network().HostedWeb.Enabled && e.ResolveLLMProvider(workflowData) == LLMProviderOpenAI {
			proxy["supports_standalone_web_search"] = true
		}
		config.Defaults["model_providers"] = map[string]any{
			codexOpenAIProxyProviderID: proxy,
		}
	}
	config.Defaults["mcp_servers"] = codexNativeServerDefaults(workflowData, mcpTools)
	if workflowData != nil && workflowData.EngineConfig() != nil {
		var err error
		config.Overrides, err = parseCodexConfig(workflowData.EngineConfig().Config)
		if err != nil {
			return nil, err
		}

		if err := validateCodexManagedConfig(config, runFirewallEnabled(workflowData), e.ResolveLLMProvider(workflowData) == LLMProviderGitHub); err != nil {
			return nil, err
		}
	}
	return config, nil
}

func configureCodexProxyAuthentication(proxy map[string]any, workflowData *EngineRun) {
	if !isCodexAzureOIDC(workflowData) && !isCodexOpenAIWIF(workflowData) {
		proxy["env_key"] = "CODEX_API_KEY"
	}
}

func codexNativeServerDefaults(workflowData *EngineRun, mcpTools []string) map[string]any {
	servers := make(map[string]any)
	if usesWebFetchMCPForEngine(NewCodexEngine(), workflowData) {
		mcpTools = append([]string{webFetchMCPServer}, mcpTools...)
	}
	for _, name := range mcpTools {
		switch name {
		case "safe-outputs":
			name = constants.SafeOutputsMCPServerID.String()
		case "agentic-workflows":
			name = constants.AgenticWorkflowsMCPServerID.String()
		case "mcp-scripts":
			name = constants.MCPScriptsMCPServerID.String()
		case "cache-memory":
			continue
		}
		server := map[string]any{
			"startup_timeout_sec": int(constants.DefaultMCPStartupTimeout / time.Second),
			"tool_timeout_sec":    int(constants.DefaultToolTimeout / time.Second),
		}
		if workflowData != nil {
			if timeout := safeoutputs.TemplatableIntValue(new(workflowData.ToolsStartupTimeout())); timeout > 0 {
				server["startup_timeout_sec"] = timeout
			}
			if timeout := safeoutputs.TemplatableIntValue(new(workflowData.ToolsTimeout())); timeout > 0 {
				server["tool_timeout_sec"] = timeout
			}
		}
		if name == "github" && workflowData != nil {
			userAgent := "github-agentic-workflow"
			if workflowData.Name() != "" {
				userAgent = SanitizeArtifactIdentifier(workflowData.Name())
			}
			if workflowData.EngineConfig() != nil && workflowData.EngineConfig().UserAgent != "" {
				userAgent = workflowData.EngineConfig().UserAgent
			}
			server["http_headers"] = map[string]any{"User-Agent": userAgent}
		}
		servers[name] = server
	}
	return servers
}

func validateCodexGitHubConfig(config *codexNativeConfig) error {
	if _, exists := config.Overrides["model_catalog_json"]; exists {
		return errors.New("engine.config: model_catalog_json is managed for GitHub inference to disable the unsupported Codex exec custom tool")
	}
	features, ok := config.Overrides["features"].(map[string]any)
	if !ok {
		return nil
	}
	for _, name := range []string{"code_mode", "code_mode_only"} {
		if value, exists := features[name]; exists && value != false {
			return fmt.Errorf("engine.config: features.%s is disabled for GitHub inference because the Copilot compatibility adapter does not support the Codex exec custom tool", name)
		}
	}
	defaultFeatures, ok := config.Defaults["features"].(map[string]any)
	if !ok {
		return errors.New("invalid compiler-generated Codex feature defaults: expected a table")
	}
	if defaultFeatures["shell_tool"] == false {
		if value, exists := features["shell_tool"]; exists && value != false {
			return errors.New("engine.config: features.shell_tool cannot be enabled when tools.bash is disabled")
		}
	}
	return nil
}

func validateCodexManagedConfig(config *codexNativeConfig, firewallEnabled, githubProvider bool) error {
	if githubProvider {
		if err := validateCodexGitHubConfig(config); err != nil {
			return err
		}
	}
	if rawServers, exists := config.Overrides["mcp_servers"]; exists {
		servers, ok := rawServers.(map[string]any)
		if !ok {
			return errors.New("engine.config: mcp_servers must be a TOML table")
		}
		declared, ok := config.Defaults["mcp_servers"].(map[string]any)
		if !ok {
			return errors.New("invalid compiler-generated Codex MCP defaults: expected a table")
		}
		for name, raw := range servers {
			if _, exists := declared[name]; !exists {
				return fmt.Errorf("engine.config: MCP server %q is not declared; configure servers through mcp-servers so the MCP gateway can enforce their policies", name)
			}
			options, ok := raw.(map[string]any)
			if !ok {
				return fmt.Errorf("engine.config: mcp_servers.%s must be a TOML table", name)
			}
			for _, key := range []string{"url", "command", "args", "env", "env_vars", "bearer_token_env_var"} {
				if _, exists := options[key]; exists {
					return fmt.Errorf("engine.config: mcp_servers.%s.%s is managed by the MCP gateway; configure connection settings through mcp-servers instead", name, key)
				}
				for _, key := range []string{"http_headers", "env_http_headers"} {
					if headers, ok := options[key].(map[string]any); ok {
						for name := range headers {
							if strings.EqualFold(name, "Authorization") {
								return errors.New("engine.config: MCP gateway authorization is managed; configure upstream credentials through mcp-servers instead")
							}
						}
					}
				}
			}
		}
	}
	if firewallEnabled {
		if provider, exists := config.Overrides["model_provider"]; exists && provider != codexOpenAIProxyProviderID {
			return errors.New("engine.config: model_provider is managed by AWF; configure inference with engine.model-provider or engine.env.OPENAI_BASE_URL instead")
		}
		if providers, ok := config.Overrides["model_providers"].(map[string]any); ok {
			if proxy, ok := providers[codexOpenAIProxyProviderID].(map[string]any); ok {
				for _, key := range []string{"base_url", "env_key", "wire_api", "requires_openai_auth", "supports_websockets"} {
					if _, exists := proxy[key]; exists {
						return fmt.Errorf("engine.config: model_providers.%s.%s is managed by AWF; configure the upstream endpoint through engine.env.OPENAI_BASE_URL instead", codexOpenAIProxyProviderID, key)
					}
				}
			}
		}
	}
	return nil
}

func codexHome(input engineInput) string {
	workflowData := engineSettings(input)
	if workflowData != nil && workflowData.EngineConfig() != nil && workflowData.EngineConfig().Durable != nil {
		return durableSessionDirectory("codex")
	}
	if home := getEngineEnvOverrides(workflowData)["CODEX_HOME"]; home != "" {
		if isSafeCodexHome(home) {
			return home
		}
	}
	return constants.TmpMcpConfigDir
}

func isSafeCodexHome(home string) bool {
	if !path.IsAbs(home) || path.Clean(home) != home {
		return false
	}
	if home == constants.TmpGhAwDir {
		return true
	}
	prefix := constants.TmpGhAwDir + "/"
	if !strings.HasPrefix(home, prefix) {
		return false
	}
	for component := range strings.SplitSeq(strings.TrimPrefix(home, prefix), "/") {
		if component == "" || component == "." || component == ".." {
			return false
		}
		for _, char := range component {
			if (char >= 'a' && char <= 'z') ||
				(char >= 'A' && char <= 'Z') ||
				(char >= '0' && char <= '9') ||
				char == '.' || char == '_' || char == '-' {
				continue
			} else {
				return false
			}
		}
	}
	return true
}

func codexConfigEnv(workflowData *EngineRun) map[string]string {
	result := make(map[string]string)
	if workflowData == nil {
		return result
	}
	config := workflowData.EngineConfig()
	if config == nil {
		return result
	}
	for name, value := range config.Env {
		if strings.Contains(config.Config, "${"+name+"}") {
			result[name] = value
		}
	}
	return result
}

func codexShellEnvironmentVars(workflowData *EngineRun) []string {
	names := map[string]struct{}{}
	for _, name := range []string{
		"PATH", "HOME", "SHELL", "TMPDIR", "TMP", "TEMP", "LANG", "LC_ALL", "LC_CTYPE", "USER", "LOGNAME",
		"GITHUB_WORKSPACE", "RUNNER_TEMP", "RUNNER_TOOL_CACHE", "PLAYWRIGHT_BROWSERS_PATH",
		"GIT_AUTHOR_NAME", "GIT_AUTHOR_EMAIL", "GIT_COMMITTER_NAME", "GIT_COMMITTER_EMAIL",
		"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "all_proxy", "no_proxy",
		"SSL_CERT_FILE", "SSL_CERT_DIR", "CURL_CA_BUNDLE", "REQUESTS_CA_BUNDLE", "NODE_EXTRA_CA_CERTS",
	} {
		names[name] = struct{}{}
	}
	if workflowData != nil {
		env := getEngineEnvOverrides(workflowData)
		for name, value := range env {
			if !strings.Contains(value, "${{ secrets.") && !ContainsJobOutputExpr(value) {
				names[name] = struct{}{}
			} else {
				delete(names, name)
			}
		}
		for _, name := range workflowData.ExcludedEnv().Names {
			delete(names, name)
		}
	}
	return sliceutil.SortedKeys(names)
}

func (e *CodexEngine) renderConfigurationStep(workflowData *EngineRun, mcpTools []string, configOnly bool) (installStep, error) {
	config, err := e.buildNativeConfig(workflowData, mcpTools)
	if err != nil {
		return installStep{}, err
	}
	payload, err := json.Marshal(config)
	if err != nil {
		return installStep{}, fmt.Errorf("failed to serialize Codex configuration: %w", err)
	}
	env := codexConfigEnv(workflowData)
	env["CODEX_HOME"] = codexHome(workflowData)
	env["GH_AW_CODEX_CONFIG_JSON"] = string(payload)
	command := `"$(command -v node)" "${RUNNER_TEMP}/gh-aw/actions/convert_gateway_config_codex.cjs" --bootstrap`
	if configOnly {
		command += "\n" + `"$(command -v node)" "${RUNNER_TEMP}/gh-aw/actions/convert_gateway_config_codex.cjs" --config-only`
	}
	if e.ResolveLLMProvider(workflowData) == LLMProviderGitHub {
		// Model metadata can force code mode even when its feature flags are off.
		command = "set -o pipefail\n" + e.codexCommandName(workflowData) + ` debug models --bundled | "$(command -v node)" "${RUNNER_TEMP}/gh-aw/actions/convert_gateway_config_codex.cjs" --direct-tools` + "\n" + command
	}
	if strings.Contains(command, "${{") {
		// A custom command expression can supply more than one shell word.
		return installStep{lines: FormatStepWithCommandAndEnv([]string{"      - name: Configure Codex"}, command, env)}, nil
	}
	step := actions.RunStep{Run: command + "\n"}
	step.Name = "Configure Codex"
	for _, key := range sliceutil.SortedKeys(env) {
		value := strings.TrimSuffix(env[key], "\n")
		if strings.Contains(value, "\n") {
			value += "\n"
		}
		step.SetEnv(key, actions.Literal(value))
	}
	return installStep{typed: step}, nil
}

func (c *compilation) validateCodexCompatibility(engines engineBinding, workflowData *WorkflowData) error {
	if workflowData == nil || workflowData.Engine == nil {
		return nil
	}
	config := workflowData.Engine
	engineID := ResolveEngineID(workflowData)
	if engineID == "" {
		engineID = config.ID
	}
	engine, err := engines.getAgenticEngine(engineID)
	if err != nil {
		return err
	}
	if _, ok := engine.(*CodexEngine); !ok {
		return nil
	}
	if _, err := parseCodexConfig(config.Config); err != nil {
		return err
	}
	if config.Command != "" {
		return nil
	}
	provider := NewCodexEngine().ResolveLLMProvider(workflowEngineSettings(workflowData))
	if provider != LLMProviderOpenAI && provider != LLMProviderGitHub {
		return NewValidationError("engine.model-provider", string(provider),
			"Codex requires an OpenAI Responses-compatible provider",
			"Use openai or github, or configure a Responses-compatible bridge with engine.env.OPENAI_BASE_URL.\n\nExample:\nengine:\n  id: codex\n  model-provider: openai")
	}
	if provider == LLMProviderGitHub && !workflowFirewallEnabled(workflowData) {
		return NewValidationError("sandbox.agent", "false",
			"Codex with the GitHub provider requires the AWF sandbox",
			"Remove sandbox.agent: false to enable authenticated GitHub inference.\n\nExample:\nengine:\n  id: codex\n  model: copilot/gpt-5.3-codex")
	}
	if tools := workflowData.Tools; tools.IsDisabled("web-fetch") && tools.WebSearch != nil {
		c.settings.emitCountedWarning(console.FormatWarningMessage("Codex web-search includes page fetching; tools.web-fetch: false cannot disable browsing independently. Use network.hosted-web to restrict hosted retrieval."))
	}
	return nil
}
