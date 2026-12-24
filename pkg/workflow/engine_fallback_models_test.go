package workflow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/feature/modelpolicy"
	"github.com/github/gh-aw/pkg/workflow/permissions"
	"github.com/stretchr/testify/require"
)

func TestEngineFallbackModelsExtractionAndSchema(t *testing.T) {
	engine := map[string]any{"id": "copilot", "model": "primary", "fallback-models": []any{"openai/secondary", "anthropic/last"}}
	_, config, model := NewCompiler().ExtractEngineConfig(map[string]any{"engine": engine})
	require.Equal(t, "primary", model)
	require.Equal(t, []string{"openai/secondary", "anthropic/last"}, config.FallbackModels)
	frontmatter := map[string]any{"on": "workflow_dispatch", "engine": engine}
	require.NoError(t, parser.ValidateMainWorkflowFrontmatterWithSchemaAndLocation(frontmatter, "fallback.md"))
	for _, invalid := range []any{[]any{}, []any{""}, []any{"same", "same"}, []any{5}, []any{"${{ inputs.model }}"}, []any{"model\nINJECT=value"}} {
		engine["fallback-models"] = invalid
		require.Error(t, parser.ValidateMainWorkflowFrontmatterWithSchemaAndLocation(frontmatter, "fallback.md"))
	}
}

func TestEngineFallbackProviderSecrets(t *testing.T) {
	for _, id := range []string{"copilot", "claude", "codex"} {
		t.Run(id, func(t *testing.T) {
			fallbacks := []string{"copilot/secondary", "copilot/last"}
			if id == "copilot" {
				fallbacks = []string{"anthropic/secondary", "openai/last", "openai/another"}
			}
			data := &WorkflowData{
				Engine:  &EngineConfig{ID: id, FallbackModels: fallbacks},
				Network: NetworkPermissions{Firewall: &FirewallConfig{Enabled: true}},
			}
			require.ErrorContains(t, validateEngineFallbackModelsWithPins(workflowEngineSettings(data), actionPinServices{}), "same provider")
			env := map[string]string{}
			applyEngineHarnessRetryEnv(env, NewMainEngineRun(data))
			require.NotContains(t, env, "GH_AW_FALLBACK_MODELS")
			require.NotContains(t, env, "GH_AW_NATIVE_FALLBACK_MODELS")
			engine, err := GetGlobalEngineRegistry().GetEngine(id)
			require.NoError(t, err)
			for _, secret := range fallbackProviderSecretNames(workflowEngineSettings(data)) {
				require.Contains(t, env, secret)
				require.Contains(t, engine.GetRequiredSecretNames(NewMainEngineRun(data)), secret)
				require.Contains(t, ComputeAWFExcludeEnvVarNames(data, nil), secret)
				require.Contains(t, FilterEnvForSecrets(env, engine.GetRequiredSecretNames(NewMainEngineRun(data))), secret)
			}
			steps := buildFallbackProviderValidationSteps(workflowEngineSettings(data), data.Environment)
			require.Len(t, steps, len(fallbackModelProviders(workflowEngineSettings(data)))-1)
			if id != "copilot" {
				require.NotContains(t, env, "MCP_GATEWAY_AGENT_ID")
			}
			data.Permissions = permissions.NewFromMap(map[PermissionScope]PermissionLevel{PermissionCopilotRequests: PermissionWrite})
			applyEngineHarnessRetryEnv(env, NewMainEngineRun(data))
			require.Equal(t, "${{ github.token }}", env["COPILOT_GITHUB_TOKEN"])
			for _, step := range buildFallbackProviderValidationSteps(workflowEngineSettings(data), data.Environment) {
				require.NotEqual(t, "validate-fallback-github", string(step.ID))
				require.Contains(t, renderedSharedStep(step), "id: "+string(step.ID))
			}
		})
	}
}

func TestPiAzureOIDCFallbackDoesNotRequireOpenAIKey(t *testing.T) {
	data := &WorkflowData{
		Model: "openai/gpt-5.4",
		Engine: &EngineConfig{
			ID: "pi", FallbackModels: []string{"openai/gpt-5.4-mini"},
			Auth: &EngineAuthConfig{Type: "github-oidc", Provider: "azure", AzureTenantID: "tenant", AzureClientID: "client"},
		},
		Network: NetworkPermissions{Firewall: &FirewallConfig{Enabled: true}},
	}

	require.Empty(t, fallbackProviderSecretNames(workflowEngineSettings(data)))
	env := map[string]string{}
	applyFallbackProviderEnv(env, NewMainEngineRun(data))
	require.NotContains(t, env, "CODEX_API_KEY")
	require.NotContains(t, env, "OPENAI_API_KEY")
}

func TestCodexAzureOIDCFallbackStillRequiresAnthropicKey(t *testing.T) {
	data := &WorkflowData{
		Model: "gpt-5.4",
		Engine: &EngineConfig{
			ID: "codex", FallbackModels: []string{"anthropic/claude-sonnet-4-6"},
			Auth: &EngineAuthConfig{Type: "github-oidc", Provider: "azure", AzureTenantID: "tenant", AzureClientID: "client"},
			Env:  map[string]string{"ANTHROPIC_BASE_URL": "https://gateway.example.com"},
		},
		Network: NetworkPermissions{Firewall: &FirewallConfig{Enabled: true}},
	}

	require.Contains(t, fallbackProviderSecretNames(workflowEngineSettings(data)), "ANTHROPIC_API_KEY")
	env := map[string]string{}
	applyFallbackProviderEnv(env, NewMainEngineRun(data))
	require.Contains(t, env, "ANTHROPIC_API_KEY")
	steps := buildFallbackProviderValidationSteps(workflowEngineSettings(data), data.Environment)
	require.Len(t, steps, 1)
	require.Equal(t, "validate-fallback-anthropic", string(steps[0].ID))
}

func TestEngineFallbackModelsValidation(t *testing.T) {
	for _, tc := range []struct {
		name     string
		config   EngineConfig
		model    string
		want     string
		disabled bool
	}{
		{"custom harness", EngineConfig{ID: "copilot", HarnessScript: "custom.cjs", FallbackModels: []string{"secondary"}}, "", "", false},
		{"custom driver", EngineConfig{ID: "copilot", Driver: "custom.cjs", FallbackModels: []string{"secondary"}}, "", "", false},
		{"routing", EngineConfig{ID: "copilot", ModelRouting: &CopilotModelRoutingConfig{}, FallbackModels: []string{"secondary"}}, "", "model-routing", false},
		{"no harness", EngineConfig{ID: "gemini", FallbackModels: []string{"secondary"}}, "", "", false},
		{"expression", EngineConfig{ID: "copilot", FallbackModels: []string{"${{ inputs.model }}"}}, "", "literal", false},
		{"glob", EngineConfig{ID: "copilot", FallbackModels: []string{"gpt-*"}}, "", "literal", false},
		{"cross provider without AWF", EngineConfig{ID: "copilot", FallbackModels: []string{"openai/secondary"}}, "", "AWF", true},
		{"Pi Copilot with Codex fallback", EngineConfig{ID: "pi", FallbackModels: []string{"codex/gpt-5.4-mini"}}, "copilot/gpt-5.4", "same provider", false},
		{"same provider without AWF", EngineConfig{ID: "codex", FallbackModels: []string{"openai/secondary"}}, "", "AWF", true},
		{"native unqualified codex", EngineConfig{ID: "codex", FallbackModels: []string{"secondary"}}, "", "", false},
		{"native unqualified claude", EngineConfig{ID: "claude", FallbackModels: []string{"secondary"}}, "", "", false},
		{"single model", EngineConfig{ID: "gemini"}, "", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := validateEngineFallbackModelsWithPins(workflowEngineSettings(&WorkflowData{
				Model:   tc.model,
				Engine:  &tc.config,
				Network: NetworkPermissions{Firewall: &FirewallConfig{Enabled: true}},
				Sandbox: SandboxConfig{Agent: &AgentSandboxConfig{Disabled: tc.disabled}},
			}), actionPinServices{})
			if tc.want == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, tc.want)
			}
		})
	}
}

func TestEngineFallbackAliases(t *testing.T) {
	data := &WorkflowData{
		Engine: &EngineConfig{ID: "copilot", FallbackModels: []string{"recovery", "last"}},
		ModelPolicy: modelpolicy.Resolved{
			Aliases: map[string][]string{"recovery": {"openai/secondary", "anthropic/backup"}},
		},
	}
	require.Equal(t, []LLMProvider{LLMProviderGitHub, LLMProviderOpenAI, LLMProviderAnthropic}, fallbackModelProviders(workflowEngineSettings(data)))
}

func TestEngineFallbackAliasEnvOverrides(t *testing.T) {
	compiler := NewCompiler()
	compiler.strictMode = true
	frontmatter := map[string]any{
		"engine": map[string]any{
			"id": "copilot", "fallback-models": []any{"recovery"},
			"env": map[string]any{"ANTHROPIC_API_KEY": "${{ secrets.CUSTOM_KEY }}"},
		},
	}
	require.NoError(t, compiler.validateEarlyEnvSecrets(frontmatter))
	require.NoError(t, compiler.validateEnvSecretsWithModels(frontmatter, map[string][]string{"recovery": {"anthropic/secondary"}}))
	require.Error(t, compiler.validateEnvSecretsWithModels(frontmatter, nil))
	data := &WorkflowData{
		Engine:  &EngineConfig{ID: "copilot", FallbackModels: []string{"gemini/secondary"}},
		Network: NetworkPermissions{Firewall: &FirewallConfig{Enabled: true}},
	}
	require.ErrorContains(t, validateEngineFallbackModelsWithPins(workflowEngineSettings(data), actionPinServices{}), "same provider")
}

func TestCompileEngineFallbackProviders(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "fallback.md")
	require.NoError(t, os.WriteFile(path, []byte(`---
on: workflow_dispatch
permissions:
  contents: read
  copilot-requests: write
engine:
  id: copilot
  model: primary
  fallback-models: [openai/secondary, anthropic/last]
  env:
    ANTHROPIC_API_KEY: ${{ secrets.CUSTOM_ANTHROPIC_KEY }}
---
Say hello.
`), 0o600))
	require.ErrorContains(t, NewCompiler().CompileWorkflow(path), "same provider")
	_, err := os.Stat(filepath.Join(dir, "fallback.lock.yml"))
	require.ErrorIs(t, err, os.ErrNotExist)
}

func TestCompileEngineFallbackRegisteredProvider(t *testing.T) {
	dir := t.TempDir()
	compiler := NewCompiler()
	engine := NewClaudeEngine()
	engine.id = "registered-provider"
	require.NoError(t, compiler.engineRegistry.Register(engine))
	path := filepath.Join(dir, "fallback.md")
	require.NoError(t, os.WriteFile(path, []byte(`---
on: workflow_dispatch
engine:
  id: registered-provider
  model: anthropic/claude-sonnet-4
  fallback-models: [anthropic/claude-haiku-4]
---
Say hello.
`), 0o600))
	require.NoError(t, compiler.CompileWorkflow(path))
}

func TestCompileEngineFallbackNative(t *testing.T) {
	for _, id := range []string{"copilot", "claude", "codex", "gemini", "pi"} {
		t.Run(id, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "fallback.md")
			require.NoError(t, os.WriteFile(path, []byte(`---
on: workflow_dispatch
permissions:
  contents: read
engine:
  id: `+id+`
  model: primary
  fallback-models: [secondary, last]
---
Say hello.
`), 0o600))
			require.NoError(t, NewCompiler().CompileWorkflow(path))
			lock, err := os.ReadFile(filepath.Join(dir, "fallback.lock.yml"))
			require.NoError(t, err)
			require.Contains(t, string(lock), `\"fallbackModels\":[\"secondary\",\"last\"]`)
			require.NotContains(t, string(lock), "GH_AW_FALLBACK_MODELS:")
			require.NotContains(t, string(lock), "GH_AW_NATIVE_FALLBACK_MODELS:")
		})
	}
}

func TestCodexHasNoImplicitFallbackModel(t *testing.T) {
	require.Empty(t, constants.CodexDefaultModel)
	for _, phase := range []struct {
		modelVar         string
		detection, evals bool
	}{
		{modelVar: constants.EnvVarModelAgentCodex},
		{modelVar: constants.EnvVarModelDetectionCodex, detection: true},
		{modelVar: constants.EnvVarModelEvalsCodex, evals: true},
	} {
		data := testRun(testRunPhase(phase.detection, phase.evals), &WorkflowData{
			Engine: &EngineConfig{ID: "codex"},
			Model:  "${{ vars.POISON_PRIMARY }}",
		})
		env := NewCodexEngine().buildCodexExecutionEnv(data, false, true, phase.modelVar)
		require.Equal(t, data.Model(), env[phase.modelVar])
		require.Equal(t, "${{ vars."+phase.modelVar+" || vars.GH_AW_DEFAULT_MODEL_CODEX || '' }}", env[constants.EnvVarModelFallback])
	}
	require.Equal(t, "${{ vars.GH_AW_DEFAULT_EVALS_MODEL || 'copilot/gpt-6-luna-decisions' }}", buildEvalsModelFallbackExpression())
}

func TestEngineFallbackModelsWithAutomaticPrimaryAndAutoRetryRejection(t *testing.T) {
	for _, tc := range []struct {
		name      string
		engineID  string
		model     string
		fallbacks []string
		mappings  map[string][]string
		wantErr   string
	}{
		{
			name:      "size alias with a transitive provider override still fails single-provider check",
			engineID:  "copilot",
			model:     "small",
			fallbacks: []string{"gpt-5.3-codex"},
			mappings:  MergeImportedModelAliases(nil, map[string][]string{"mini": {"openai/secondary"}}),
			wantErr:   "same provider",
		},
		{
			name:      "copilot unshadowed auto primary",
			engineID:  "copilot",
			model:     "auto",
			fallbacks: []string{"gpt-5.3-codex"},
			mappings:  BuiltinModelAliases(),
		},
		{
			name:      "copilot unshadowed copilot/auto primary",
			engineID:  "copilot",
			model:     "copilot/auto",
			fallbacks: []string{"gpt-5.3-codex"},
			mappings:  BuiltinModelAliases(),
		},
		{
			name:      "copilot unshadowed github-copilot/auto primary",
			engineID:  "copilot",
			model:     "github-copilot/auto",
			fallbacks: []string{"gpt-5.3-codex"},
			mappings:  BuiltinModelAliases(),
		},
		{
			name:      "copilot unshadowed auto?effort=high primary",
			engineID:  "copilot",
			model:     "auto?effort=high",
			fallbacks: []string{"gpt-5.3-codex"},
			mappings:  BuiltinModelAliases(),
		},
		{
			name:      "claude native unshadowed auto primary",
			engineID:  "claude",
			model:     "auto",
			fallbacks: []string{"claude-sonnet-4-6"},
			mappings:  BuiltinModelAliases(),
		},
		{
			name:      "shadowed models.auto pointing to another provider still fails single-provider check",
			engineID:  "copilot",
			model:     "auto",
			fallbacks: []string{"gpt-5.3-codex"},
			mappings:  MergeImportedModelAliases(nil, map[string][]string{"auto": {"openai/gpt-5.3-codex"}}),
			wantErr:   "same provider",
		},
		{
			name:      "transitive models.large override under auto still fails single-provider check",
			engineID:  "copilot",
			model:     "auto",
			fallbacks: []string{"gpt-5.3-codex"},
			mappings:  MergeImportedModelAliases(nil, map[string][]string{"large": {"openai/gpt-5.3-codex"}}),
			wantErr:   "same provider",
		},
		{
			name:      "reject fallback-models auto independently of model_aliases.json",
			engineID:  "copilot",
			model:     "gpt-5.3-codex",
			fallbacks: []string{"auto"},
			mappings:  nil,
			wantErr:   "automatic selector",
		},
		{
			name:      "reject fallback-models copilot/auto independently of model_aliases.json",
			engineID:  "copilot",
			model:     "gpt-5.3-codex",
			fallbacks: []string{"copilot/auto"},
			mappings:  nil,
			wantErr:   "automatic selector",
		},
		{
			name:      "reject fallback-models github-copilot/auto independently of model_aliases.json",
			engineID:  "copilot",
			model:     "gpt-5.3-codex",
			fallbacks: []string{"github-copilot/auto"},
			mappings:  nil,
			wantErr:   "automatic selector",
		},
		{
			name:      "reject fallback-models github/auto independently of model_aliases.json",
			engineID:  "copilot",
			model:     "gpt-5.3-codex",
			fallbacks: []string{"github/auto"},
			mappings:  nil,
			wantErr:   "automatic selector",
		},
		{
			name:      "reject fallback-models openai/auto independently of model_aliases.json",
			engineID:  "codex",
			model:     "gpt-5.3-codex",
			fallbacks: []string{"openai/auto"},
			mappings:  nil,
			wantErr:   "automatic selector",
		},
		{
			name:      "reject fallback-models foo/auto with unknown prefix",
			engineID:  "copilot",
			model:     "gpt-5.3-codex",
			fallbacks: []string{"foo/auto"},
			mappings:  nil,
			wantErr:   "automatic selector",
		},
		{
			name:      "reject fallback-models bar/auto?effort=high with unknown prefix and params",
			engineID:  "copilot",
			model:     "gpt-5.3-codex",
			fallbacks: []string{"bar/auto?effort=high"},
			mappings:  nil,
			wantErr:   "automatic selector",
		},
		{
			name:      "reject fallback-models auto?effort=high independently of model_aliases.json",
			engineID:  "copilot",
			model:     "gpt-5.3-codex",
			fallbacks: []string{"auto?effort=high"},
			mappings:  nil,
			wantErr:   "automatic selector",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := &WorkflowData{
				Model:       tc.model,
				Engine:      &EngineConfig{ID: tc.engineID, FallbackModels: tc.fallbacks},
				Network:     NetworkPermissions{Firewall: &FirewallConfig{Enabled: true}},
				ModelPolicy: modelpolicy.Resolved{Aliases: tc.mappings},
			}
			err := validateEngineFallbackModelsWithPins(workflowEngineSettings(data), actionPinServices{})
			if tc.wantErr == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, tc.wantErr)
			}
		})
	}
}
