package workflow

import (
	"encoding/json"
	"fmt"
	"maps"
	"strconv"

	"github.com/github/gh-aw/pkg/jsonutil"
	"github.com/github/gh-aw/pkg/workflow/agentrun"
)

// Use the same provider selection and proxy profile as the main Pi job. The
// detector owns its prompt, session and tool policy rather than the main task's.
func configurePiDetection(opts *detectorSettings, source *WorkflowData) {
	if opts.EngineConfig.LLMProvider == "" && runEngineID(workflowEngineSettings(source)) == "pi" && source.Engine != nil {
		opts.EngineConfig.LLMProvider = source.Engine.LLMProvider
	}
	opts.EngineConfig.Driver = ""
	opts.EngineConfig.Config = piDetectionModelConfig(opts.EngineConfig.Config)
	opts.EngineConfig.Args = nil
	opts.EngineConfig.Extensions = nil
	opts.EngineConfig.Bare = true
	data := agentrun.DetectionSettings(source, *opts)
	backend := resolvePiBackend(data)
	profile := piProviderProfile(data)
	env := maps.Clone(opts.EngineConfig.Env)
	opts.EngineConfig.Env = env
	env["GH_AW_LLM_PROVIDER"] = piReflectProviderName(backend)
	env["GH_AW_PI_GATEWAY_SECRET_ENV"] = resolvePiGatewaySecretEnvVar(profile, backend, data)
	env["GH_AW_PI_GATEWAY_FALLBACK_PORT"] = strconv.Itoa(profile.gatewayPort)
	if opts.EngineConfig.ContextWindow > 0 {
		env["GH_AW_PI_CONTEXT_WINDOW"] = strconv.Itoa(opts.EngineConfig.ContextWindow)
	} else {
		delete(env, "GH_AW_PI_CONTEXT_WINDOW")
	}
	opts.BashCommand = "threat_detection_result"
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
