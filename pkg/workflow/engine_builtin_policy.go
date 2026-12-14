package workflow

import (
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/compilerenv"
)

// Compiler-owned parts of the built-in definitions. Imported engines must not
// inherit these policies by prefix or set them through workflow frontmatter.
type builtinEnginePolicy struct {
	harness      string
	agentVar     string
	defaultVar   string
	displayModel string
	catalogFree  string
	routing      engineRoutingPolicy
	detection    engineDetectionPolicy
}

// Activation must check the same fallback that the harness will launch.
func (p builtinEnginePolicy) modelFallbackExpression(phaseVar string) string {
	return compilerenv.BuildModelOverrideExpression(phaseVar, p.defaultVar, p.catalogFree)
}

// Static endpoints and efforts come from the generated engine definitions.
// Only workflow-specific narrowing and native API constraints belong here.
type engineRoutingPolicy struct {
	defaultProvider    LLMProvider
	family             string
	apiRestriction     string
	configuredEndpoint func(*EngineRun) string
	modelConfig        bool
}

func (r engineRoutingPolicy) nativeProvider() LLMProvider {
	if r.defaultProvider == LLMProviderGitHub {
		return ""
	}
	return r.defaultProvider
}

type engineDetectionPolicy struct {
	inlineFallback  string
	standardCLI     bool
	rejectCommand   bool
	cliModel        bool
	coreSecrets     []string
	githubKeyExport string
	configure       func(*EngineRun, *WorkflowData)
}

// Look up only exact built-in IDs, never a prefix or an imported runtime alias.
func builtinEngine(id string) CodingAgentEngine {
	return GetGlobalEngineRegistry().engines[id]
}

// Gateway setup follows the exact engine ID, not an imported replacement's
// adapter. These capabilities cannot be enabled by declarative frontmatter.
func builtinEngineCapabilities(id string) EngineCapabilities {
	if engine := builtinEngine(id); engine != nil {
		return engine.GetCapabilities()
	}
	return EngineCapabilities{}
}

var builtinEnginePolicies = map[string]builtinEnginePolicy{
	"copilot": {
		harness:  NewCopilotEngine().GetHarnessScriptName(),
		agentVar: constants.EnvVarModelAgentCopilot, defaultVar: compilerenv.DefaultModelCopilot,
		displayModel: constants.CopilotBYOKDefaultModel, catalogFree: constants.CopilotBYOKDefaultModel,
		routing:   engineRoutingPolicy{defaultProvider: LLMProviderGitHub, configuredEndpoint: copilotSDKRoutingEndpoint},
		detection: engineDetectionPolicy{standardCLI: true, coreSecrets: []string{constants.CopilotGitHubToken}},
	},
	"claude": {
		harness:  NewClaudeEngine().GetHarnessScriptName(),
		agentVar: constants.EnvVarModelAgentClaude, defaultVar: compilerenv.DefaultModelClaude,
		displayModel: constants.AgentDefaultModel, catalogFree: constants.SonnetDefaultModel,
		routing: engineRoutingPolicy{
			defaultProvider: LLMProviderAnthropic, family: "claude-",
			apiRestriction: "Claude's native Messages API; allow only Claude models",
		},
		detection: engineDetectionPolicy{
			rejectCommand: true, coreSecrets: []string{constants.AnthropicAPIKey},
			githubKeyExport: claudeCopilotAPIKeyExport(),
		},
	},
	"codex": {
		harness:  NewCodexEngine().GetHarnessScriptName(),
		agentVar: constants.EnvVarModelAgentCodex, defaultVar: compilerenv.DefaultModelCodex,
		displayModel: constants.CodexDefaultModel,
		routing: engineRoutingPolicy{
			defaultProvider: LLMProviderOpenAI, family: "gpt-",
			apiRestriction: "Codex's Responses API; allow only GPT models",
		},
		detection: engineDetectionPolicy{
			rejectCommand: true, coreSecrets: []string{constants.OpenAIAPIKey, constants.CodexAPIKey, constants.CopilotGitHubToken},
			githubKeyExport: codexBYOKAPIKeyExport(),
			configure:       configureCodexDetection,
		},
	},
	"pi": {
		harness: "shell_harness.cjs", displayModel: constants.AgentDefaultModel,
		routing: engineRoutingPolicy{defaultProvider: LLMProviderGitHub, configuredEndpoint: piConfiguredModelEndpoint, modelConfig: true},
		detection: engineDetectionPolicy{
			inlineFallback: defaultThreatDetectionEngineID, standardCLI: true,
			coreSecrets: NewPiEngine().GetSupportedEnvVarKeys(),
			configure:   configurePiDetection,
		},
	},
	"gemini": {
		harness: "shell_harness.cjs", displayModel: constants.AgentDefaultModel,
		detection: engineDetectionPolicy{
			standardCLI: true, rejectCommand: true, cliModel: true, coreSecrets: []string{constants.GeminiAPIKey},
			configure: configureGeminiDetection,
		},
	},
	"agy": {
		displayModel: constants.AgyDefaultModel, catalogFree: constants.AgyDefaultModel,
		detection: engineDetectionPolicy{coreSecrets: []string{constants.GeminiAPIKey}},
	},
}
