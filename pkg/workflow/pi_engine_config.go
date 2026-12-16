package workflow

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
)

type piSessionConfig struct {
	Enabled bool   `json:"enabled"`
	ID      string `json:"id"`
	Resume  string `json:"resume"`
	Fork    string `json:"fork"`
	Export  bool   `json:"export"`
}

func piSessionSettings(input engineInput) piSessionConfig {
	data := engineSettings(input)
	var parsed struct {
		Session piSessionConfig `json:"session"`
	}
	if data != nil && data.EngineConfig != nil && data.EngineConfig.Config != "" {
		if err := json.Unmarshal([]byte(data.EngineConfig.Config), &parsed); err != nil { //nolint:jsonunmarshalbytesconversion // Small configuration requires whole-document validation.
			panic(fmt.Sprintf("BUG: invalid validated Pi configuration: %v", err))
		}
	}
	return parsed.Session
}

func piToolPolicyJSON(data *EngineRun) string {
	policy := make(map[string]any)
	if data != nil {
		// Mounted MCP CLIs (for example github and safeoutputs) must stay executable
		// under a restricted bash allowlist, matching the other engines.
		tools := withMountedCLIShellCommandsInRestrictedBash(data)
		for _, name := range []string{"bash", "edit"} {
			if value, ok := tools[name]; ok {
				policy[name] = value
			}
		}
		if data.effectiveTools().BashDisabled {
			policy["bash"] = false
		}
	}
	encoded, err := json.Marshal(policy)
	if err != nil {
		panic(fmt.Sprintf("BUG: cannot encode Pi tool policy: %v", err))
	}
	return string(encoded)
}

func (c *Compiler) validatePiEngineConfig(data *WorkflowData) error {
	if data == nil || data.Engine == nil || data.Engine.ID != string(constants.PiEngine) {
		return nil
	}
	config := data.Engine
	if isModelRoutingEnabled(data) && config.Driver != "" && config.Driver != "pi_agent_core_driver.cjs" && config.Driver != "pi_rpc_driver.cjs" {
		return errors.New("engine.model-routing requires the built-in Pi CLI, SDK, or RPC driver")
	}
	if config.Driver != "" && config.Driver != "pi_agent_core_driver.cjs" && config.Driver != "pi_rpc_driver.cjs" &&
		(data.EffectiveTools().BashDisabled || data.EffectiveTools().Bash.Restricted() || data.Tools.IsDisabled("edit")) {
		return errors.New("engine 'pi' tool restrictions require the built-in CLI, SDK, or RPC driver; custom drivers must implement their own tool policy")
	}
	if config.Driver == "pi_agent_core_driver.cjs" && len(config.Args) > 0 {
		return errors.New("engine 'pi' SDK mode does not consume CLI arguments; use engine.config.settings or the CLI/RPC execution mode")
	}
	provider := piConfiguredProvider(data)
	if !slices.Contains([]string{"github-copilot", "anthropic", "openai", "google"}, provider) &&
		isFirewallEnabled(data) && config.LLMProvider == "" {
		return fmt.Errorf("engine 'pi' provider %q has no credential-isolated AWF route; configure engine.model-provider and a compatible custom API target, or explicitly disable the agent sandbox for native provider authentication", provider)
	}
	if config.Version != "" && config.Version != "latest" && !isExpression(config.Version) &&
		!versionAtLeast(config.Version, string(constants.DefaultPiVersion), "1.0.0") {
		return errors.New("engine 'pi' requires version 1.0.0 or newer for native MCP and session extensions; update engine.version or omit it")
	}
	return validatePiJSONConfig(config.Config)
}

func validatePiJSONConfig(raw string) error {
	if raw == "" {
		return nil
	}
	var parsed map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil { //nolint:jsonunmarshalbytesconversion // Small configuration requires whole-document validation.
		return fmt.Errorf("engine.config for Pi must be a JSON object: %w", err)
	}
	if parsed == nil {
		return errors.New("engine.config for Pi must be a JSON object, not null")
	}
	for key, value := range parsed {
		if !slices.Contains([]string{"settings", "model", "mcp", "session"}, key) {
			return fmt.Errorf("engine.config for Pi contains unknown field %q; supported fields are settings, model, mcp, session", key)
		}
		var object map[string]json.RawMessage
		if err := json.Unmarshal(value, &object); err != nil || object == nil {
			return fmt.Errorf("engine.config.%s for Pi must be a JSON object", key)
		}
	}
	if err := validatePiNestedConfig(raw); err != nil {
		return err
	}
	if session, ok := parsed["session"]; ok {
		return validatePiSessionConfig(session)
	}
	return nil
}

func validatePiSessionConfig(raw json.RawMessage) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return fmt.Errorf("engine.config.session for Pi is invalid: %w", err)
	}
	for key := range fields {
		if !slices.Contains([]string{"enabled", "id", "resume", "fork", "export"}, key) {
			return fmt.Errorf("engine.config.session for Pi contains unknown field %q", key)
		}
	}
	var session piSessionConfig
	if err := json.Unmarshal(raw, &session); err != nil {
		return fmt.Errorf("engine.config.session for Pi is invalid: %w", err)
	}
	if !session.Enabled && (session.ID != "" || session.Resume != "" || session.Fork != "" || session.Export) {
		return errors.New("engine.config.session for Pi requires enabled: true to resume, fork, name, or export sessions")
	}
	if session.Resume != "" && session.Fork != "" {
		return errors.New("engine.config.session for Pi cannot combine resume and fork")
	}
	if session.ID != "" && session.Resume != "" {
		return errors.New("engine.config.session for Pi cannot combine id and resume")
	}
	if slices.ContainsFunc([]string{session.ID, session.Resume, session.Fork}, containsExpression) {
		return errors.New("engine 'pi' session identifiers and paths must be literal values, not GitHub Actions expressions")
	}
	return nil
}

func piRuntimeConfigJSON(data *EngineRun) string {
	config := make(map[string]json.RawMessage)
	if data.EngineConfig != nil && data.EngineConfig.Config != "" {
		if err := json.Unmarshal([]byte(data.EngineConfig.Config), &config); err != nil || config == nil { //nolint:jsonunmarshalbytesconversion // Small configuration requires whole-document validation.
			panic(fmt.Sprintf("BUG: invalid validated Pi configuration: %v", err))
		}
	}
	mcp := make(map[string]json.RawMessage)
	if raw, ok := config["mcp"]; ok {
		if err := json.Unmarshal(raw, &mcp); err != nil || mcp == nil {
			panic(fmt.Sprintf("BUG: invalid validated Pi MCP configuration: %v", err))
		}
	}
	if _, ok := mcp["exposure"]; !ok {
		mcp["exposure"] = json.RawMessage(`"direct"`)
	}
	encodedMCP, err := json.Marshal(mcp)
	if err != nil {
		panic(fmt.Sprintf("BUG: cannot encode Pi MCP configuration: %v", err))
	}
	config["mcp"] = encodedMCP
	encoded, err := json.Marshal(config)
	if err != nil {
		panic(fmt.Sprintf("BUG: cannot encode Pi configuration: %v", err))
	}
	return string(encoded)
}

func (e *PiEngine) applyPiConfigEnv(env map[string]string, data *EngineRun) {
	env["GH_AW_PI_CONFIG"] = piRuntimeConfigJSON(data)
	applyModelAliasOverridesEnv(env, "GH_AW_PI_MODEL_ALIASES", data)
	applyModelCatalogEnv(env, data)
	childData := *data
	if data.EngineConfig != nil {
		childConfig := *data.EngineConfig
		childConfig.Config = ""
		childConfig.Args = nil
		childConfig.Durable = nil
		childData.EngineConfig = &childConfig
	}
	env["GH_AW_PI_SUBAGENT_ARGS"] = encodePiArgs(e.buildPiArgs(&childData))
	if isExpression(systemPromptMode(data)) && data.promptIsolation == piLazyNativeSkillsIsolation {
		env["GH_AW_PI_LAZY_SUBAGENT_ARGS"] = encodePiArgs(piLazyNativeSkillArgs())
	}
	env["GH_AW_PI_TOOL_BUDGET_DIR"] = constants.TmpPiAgentDir + "/tool-budget"
	if data.EngineConfig == nil {
		return
	}
	config := data.EngineConfig
	if config.Durable != nil && config.Driver == "pi_agent_core_driver.cjs" {
		env["GH_AW_PI_DRIVER"] = config.Driver
	}
	env["GH_AW_PI_BARE"] = strconv.FormatBool(config.Bare)
	if config.Command != "" {
		env["GH_AW_PI_COMMAND"] = config.Command
	}
	routed := isModelRoutingEnabled(data)
	overrides := piModelOverrides(config.Args)
	if routed && len(overrides) > 0 {
		// The routed CLI and RPC driver must never receive these as launch arguments.
		env["GH_AW_PI_BASELINE_ARGS"] = encodePiArgs(overrides)
	}
	if config.Driver == "pi_rpc_driver.cjs" || (!routed && len(overrides) > 0) {
		env["GH_AW_PI_ARGS"] = encodePiArgs(e.buildPiArgs(data))
	}
}

func encodePiArgs(args []string) string {
	encoded, err := json.Marshal(args)
	if err != nil {
		panic(fmt.Sprintf("BUG: cannot encode Pi arguments: %v", err))
	}
	return string(encoded)
}

func piModelOverrides(args []string) []string {
	flags, _ := splitPiArgsAtDoubleDash(args)
	var overrides []string
	for i := 0; i < len(flags); i++ {
		key, _, inline := strings.Cut(flags[i], "=")
		if key == "--thinking" || key == "--model" || key == "-m" {
			overrides = append(overrides, flags[i])
			if !inline && i+1 < len(flags) {
				i++
				overrides = append(overrides, flags[i])
			}
		} else if piValueFlags[flags[i]] {
			i++
		}
	}
	return overrides
}

func applyPiToolPolicyEnv(env map[string]string, data *EngineRun) {
	env["GH_AW_PI_TOOL_POLICY"] = piToolPolicyJSON(data)
	if data.Slices.Budgets.MaxToolCalls != "" {
		env["GH_AW_MAX_TOOL_CALLS"] = data.Slices.Budgets.MaxToolCalls
	}
	if data.Slices.Budgets.MaxToolDenials != "" {
		env["GH_AW_MAX_TOOL_DENIALS"] = data.Slices.Budgets.MaxToolDenials
	}
}
