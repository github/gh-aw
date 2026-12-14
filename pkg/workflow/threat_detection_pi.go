package workflow

import (
	"encoding/json"
	"fmt"
	"maps"
	"strconv"

	"github.com/github/gh-aw/pkg/jsonutil"
)

// Use the same provider selection and proxy profile as the main Pi job. The
// detector owns its prompt, session and tool policy rather than the main task's.
func configurePiDetection(data, source *WorkflowData) {
	if data.EngineConfig.LLMProvider == "" && ResolveEngineID(source) == "pi" && source.EngineConfig != nil {
		data.EngineConfig.LLMProvider = source.EngineConfig.LLMProvider
	}
	data.EngineConfig.Command = ""
	data.EngineConfig.Driver = ""
	data.EngineConfig.Config = piDetectionModelConfig(data.EngineConfig.Config)
	data.EngineConfig.Args = nil
	data.EngineConfig.Extensions = nil
	data.EngineConfig.Bare = true
	backend := resolvePiBackend(data)
	profile := piProviderProfile(data)
	env := maps.Clone(data.EngineConfig.Env)
	data.EngineConfig.Env = env
	env["GH_AW_LLM_PROVIDER"] = piReflectProviderName(backend)
	env["GH_AW_PI_GATEWAY_SECRET_ENV"] = resolvePiGatewaySecretEnvVar(profile, backend, data)
	env["GH_AW_PI_GATEWAY_FALLBACK_PORT"] = strconv.Itoa(profile.gatewayPort)
	if data.EngineConfig.ContextWindow > 0 {
		env["GH_AW_PI_CONTEXT_WINDOW"] = strconv.Itoa(data.EngineConfig.ContextWindow)
	} else {
		delete(env, "GH_AW_PI_CONTEXT_WINDOW")
	}
	data.Tools = &ToolsConfig{Bash: &BashToolConfig{AllowedCommands: []string{"threat_detection_result"}}}
}

// Retain provider metadata, but never inherit task settings, MCPs or sessions.
func piDetectionModelConfig(raw string) string {
	if raw == "" {
		return ""
	}
	var config struct {
		Model json.RawMessage `json:"model,omitempty"`
	}
	if err := jsonutil.UnmarshalString(raw, &config); err != nil {
		panic(fmt.Sprintf("BUG: invalid validated Pi configuration: %v", err))
	}
	encoded, err := json.Marshal(config)
	if err != nil {
		panic(fmt.Sprintf("BUG: cannot encode Pi detector configuration: %v", err))
	}
	return string(encoded)
}
