package workflow

import (
	"maps"
	"strconv"
)

// Use the same provider selection and proxy profile as the main Pi job. The
// detector owns its prompt, session and tool policy rather than the main task's.
func configurePiDetection(data, source *WorkflowData) {
	if data.EngineConfig.LLMProvider == "" && ResolveEngineID(source) == "pi" && source.EngineConfig != nil {
		data.EngineConfig.LLMProvider = source.EngineConfig.LLMProvider
	}
	data.EngineConfig.Command = ""
	data.EngineConfig.Driver = ""
	data.EngineConfig.Config = ""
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
	data.Tools = map[string]any{"bash": []any{"threat_detection_result"}}
}
