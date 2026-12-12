//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/modelpolicy"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestModelPolicySlice_CompilerResolutionAndImportFacts(t *testing.T) {
	dir := t.TempDir()
	sharedDir := filepath.Join(dir, "shared")
	require.NoError(t, os.MkdirAll(sharedDir, 0o755))

	require.NoError(t, os.WriteFile(filepath.Join(sharedDir, "first.md"), []byte(`---
model: ""
models:
  team:
    - copilot/gpt-5.6*
  allowed:
    - copilot/gpt-5*
  providers:
    openai:
      models:
        gpt-5:
          cost:
            input: 1.5
  default-ai-credits-pricing:
    input: 2.0
    output: 10.0
---
# First import
`), 0o600))

	require.NoError(t, os.WriteFile(filepath.Join(sharedDir, "second.md"), []byte(`---
model: gpt-5.4
model-routing: false
models:
  team:
    - copilot/claude-sonnet*
  blocked:
    - copilot/gpt-5-pro
  default-ai-credits-pricing:
    input: 9.0
    output: 99.0
---
# Second import
`), 0o600))

	workflowPath := filepath.Join(dir, "workflow.md")
	require.NoError(t, os.WriteFile(workflowPath, []byte(`---
on: workflow_dispatch
permissions:
  contents: read
engine: copilot
imports:
  - shared/first.md
  - shared/second.md
models:
  allowed:
    - copilot/claude-sonnet*
---
# Main workflow
`), 0o600))

	compiler := NewCompiler()
	data, err := compiler.ParseWorkflowFile(workflowPath)
	require.NoError(t, err)

	mp := data.Slices.ModelPolicy
	assert.Equal(t, []string{"copilot/gpt-5.6*"}, mp.Aliases["team"], "first import alias should win")
	assert.Equal(t, mp.Aliases, data.ModelMappings)
	// copilot/gpt-5* conflicts with blocked copilot/gpt-5-pro, so only copilot/claude-sonnet* remains.
	assert.Equal(t, []string{"copilot/claude-sonnet*"}, mp.Allowed)
	assert.Equal(t, mp.Allowed, data.ModelPolicyAllowed)
	assert.Equal(t, []string{"copilot/gpt-5-pro"}, mp.Blocked)
	assert.Equal(t, mp.Blocked, data.ModelPolicyBlocked)
	require.NotNil(t, mp.DefaultPricing)
	assert.InDelta(t, 2.0, mp.DefaultPricing.Input, 1e-9)
	assert.Equal(t, mp.DefaultPricing, data.DefaultAiCreditsPricing)
	require.NotNil(t, mp.Costs)
	assert.Equal(t, mp.Costs, data.ModelCosts)
	assert.Equal(t, mp.Costs, data.ModelCostOverrides)
	assert.True(t, mp.ImportedRouterDisabled)
	assert.True(t, data.EngineConfig.ModelRoutingDisabled)
	require.Len(t, mp.ImportFacts, 3)
	assert.Equal(t, []modelpolicy.ImportFact{
		{Path: "shared/first.md", ModelDeclared: true, Model: "", RouterDisabled: false},
		{Path: "shared/second.md", ModelDeclared: true, Model: "gpt-5.4", RouterDisabled: true},
		{Path: "@builtin:engines/copilot.md", ModelDeclared: false, Model: "", RouterDisabled: false},
	}, mp.ImportFacts)
}

func TestModelPolicySlice_ReportsMalformedImportWarning(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "policy.md"), []byte(`---
models:
  allowed: "gpt-5"
---
# Shared policy
`), 0o600))

	workflowPath := filepath.Join(dir, "workflow.md")
	require.NoError(t, os.WriteFile(workflowPath, []byte(`---
on: workflow_dispatch
permissions:
  contents: read
engine: copilot
imports:
  - policy.md
---
# Main workflow
`), 0o600))

	compiler := NewCompiler()
	stderr := captureStderrOutput(t, func() {
		_, err := compiler.ParseWorkflowFile(workflowPath)
		require.NoError(t, err)
	})
	assert.Contains(t, stderr, "models.allowed must be an array")
	assert.Positive(t, compiler.GetWarningCount())
}

func TestModelPolicySlice_DryRunSuppressesAdaptiveRouting(t *testing.T) {
	data := &WorkflowData{
		AdaptiveRouting:   true,
		ParsedFrontmatter: &FrontmatterConfig{},
		Slices: FeatureSlices{
			ModelPolicy: modelpolicy.Resolved{
				AdaptiveRouting: true,
			},
		},
	}

	compiler := NewCompiler()
	compiler.SetDryRun(true)
	dry := compiler.dryRunWorkflowData(data)

	assert.False(t, dry.Slices.ModelPolicy.AdaptiveRouting)
	assert.False(t, dry.AdaptiveRouting)
	assert.True(t, data.Slices.ModelPolicy.AdaptiveRouting, "dry-run must not mutate original slice")
	assert.True(t, data.AdaptiveRouting, "dry-run must not mutate original WorkflowData")
}

func TestParseFrontmatterConfig_IgnoresRetiredModelSections(t *testing.T) {
	cfg, err := ParseFrontmatterConfig(map[string]any{
		"name":   "test-workflow",
		"model":  12345,
		"models": "not-an-object",
	})
	require.NoError(t, err, "retired model/models sections must be ignored by ParseFrontmatterConfig")
	require.NotNil(t, cfg)
	assert.Equal(t, "test-workflow", cfg.Name)
}

func TestResolveEffectiveEngineID_IgnoresUnrelatedInvalidAdaptiveOrModels(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "workflow.md")

	for _, tc := range []struct {
		name    string
		content string
	}{
		{
			name: "non-boolean model-routing.adaptive",
			content: `---
on: workflow_dispatch
engine: copilot
model-routing:
  adaptive: "false"
---
# Test
`,
		},
		{
			name: "non-object models section",
			content: `---
on: workflow_dispatch
engine: copilot
models: "invalid"
---
# Test
`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			engineID, err := NewCompiler().ResolveEffectiveEngineID(tc.content, path)
			require.NoError(t, err, "engine inspection must not fail on unrelated model policy typos")
			assert.Equal(t, "copilot", engineID)
		})
	}
}

func TestModelPolicySlice_EmittedLockContainsNormalizedProviderPricing(t *testing.T) {
	dir := t.TempDir()
	sharedDir := filepath.Join(dir, "shared")
	require.NoError(t, os.MkdirAll(sharedDir, 0o755))

	require.NoError(t, os.WriteFile(filepath.Join(sharedDir, "pricing.md"), []byte(`---
models:
  providers:
    openai:
      models:
        custom-model:
          cost:
            input: 2.5
            output: 10
---
# Shared pricing
`), 0o600))

	workflowPath := filepath.Join(dir, "workflow.md")
	require.NoError(t, os.WriteFile(workflowPath, []byte(`---
on: workflow_dispatch
permissions:
  contents: read
engine: copilot
imports:
  - shared/pricing.md
---
# Main
`), 0o600))

	require.NoError(t, NewCompiler().CompileWorkflow(workflowPath))
	lockBytes, err := os.ReadFile(filepath.Join(dir, "workflow.lock.yml"))
	require.NoError(t, err)
	lock := string(lockBytes)
	assert.Contains(t, lock, `GH_AW_INFO_MODEL_COSTS: '{"providers":{"openai":{"models":{"custom-model":{"cost":{"input":2.5,"output":10}}}}}}'`)
	assert.Contains(t, lock, `\"custom-model\":{\"cost\":{\"input\":2.5,\"output\":10}}`)
}
