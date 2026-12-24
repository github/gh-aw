//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/compilerenv"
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

	mp := data.ModelPolicy
	assert.Equal(t, []string{"copilot/gpt-5.6*"}, mp.Aliases["team"], "first import alias should win")
	assert.Equal(t, []string{"copilot/claude-sonnet*", "copilot/gpt-5*"}, mp.Allowed)
	assert.Equal(t, []string{"copilot/gpt-5-pro"}, mp.Blocked)
	require.NotNil(t, mp.DefaultPricing)
	assert.InDelta(t, 2.0, mp.DefaultPricing.Input, 1e-9)
	require.NotNil(t, mp.Costs)
	assert.True(t, mp.ImportedRouterDisabled)
	assert.True(t, data.Engine.ModelRoutingDisabled)
	require.Len(t, mp.ImportFacts, 3)
	assert.Equal(t, []modelpolicy.ImportFact{
		{Path: "shared/first.md", ModelDeclared: true, Model: "", RouterDisabled: false},
		{Path: "shared/second.md", ModelDeclared: true, Model: "gpt-5.4", RouterDisabled: true},
		{Path: "@builtin:engines/copilot.md", ModelDeclared: false, Model: "", RouterDisabled: false},
	}, mp.ImportFacts)
}

func TestModelPolicySlice_CompiledUnroutedFirewallPolicy(t *testing.T) {
	t.Setenv(compilerenv.PolicyModelsAllowed, "")
	t.Setenv(compilerenv.PolicyModelsBlocked, "")

	for _, tc := range []struct {
		name         string
		allowRule    string
		blockRule    string
		imported     bool
		wantAllowed  []string
		wantBlocked  []string
		wantOtherGPT bool
	}{
		{
			name: "partial overlap", allowRule: "gpt-*", blockRule: "gpt-5.4-mini",
			wantAllowed: []string{"gpt-*"}, wantBlocked: []string{"gpt-5.4-mini"}, wantOtherGPT: true,
		},
		{
			name: "fully blocked exact allowlist", allowRule: "gpt-5.4-mini", blockRule: "gpt-5.4-mini",
			wantAllowed: []string{"gpt-5.4-mini"}, wantBlocked: []string{"gpt-5.4-mini"},
		},
		{
			name: "fully blocked glob allowlist", allowRule: "gpt-*", blockRule: "gpt-*",
			wantAllowed: []string{"gpt-*"}, wantBlocked: []string{"gpt-*"},
		},
		{
			name: "merged imports", allowRule: "gpt-*", blockRule: "gpt-5.4-mini", imported: true,
			wantAllowed: []string{"gpt-*", "gpt-5.6-sol"}, wantBlocked: []string{"gpt-5-pro", "gpt-5.4-mini"}, wantOtherGPT: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			policy := "models:\n  allowed: ['" + tc.allowRule + "']\n  blocked: ['" + tc.blockRule + "']\n"
			if tc.imported {
				require.NoError(t, os.WriteFile(filepath.Join(dir, "allow.md"), []byte("---\nmodels:\n  allowed: ['"+tc.allowRule+"']\n---\n"), 0o600))
				require.NoError(t, os.WriteFile(filepath.Join(dir, "block.md"), []byte("---\nmodels:\n  blocked: ['"+tc.blockRule+"']\n---\n"), 0o600))
				policy = "imports: [allow.md, block.md]\nmodels:\n  allowed: [gpt-5.6-sol]\n  blocked: [gpt-5-pro]\n"
			}
			workflowPath := filepath.Join(dir, "workflow.md")
			source := `---
on: workflow_dispatch
permissions:
  contents: read
engine: copilot
model-routing: false
network:
  allowed: [defaults]
sandbox:
  agent:
    id: awf
` + policy + "---\nReport a finding.\n"
			require.NoError(t, os.WriteFile(workflowPath, []byte(source), 0o600))
			require.NoError(t, NewCompiler().CompileWorkflow(workflowPath))
			lock, err := os.ReadFile(filepath.Join(dir, "workflow.lock.yml"))
			require.NoError(t, err)
			proxy := agentAWFConfigFromLock(t, lock)["apiProxy"].(map[string]any)
			require.NotContains(t, proxy, "routing")
			require.Equal(t, anySlice(tc.wantAllowed), proxy["allowedModels"])
			require.Equal(t, anySlice(tc.wantBlocked), proxy["disallowedModels"])

			assert.False(t, awfTestPolicyPermits(proxy, "copilot", "github-copilot/gpt-5.4-mini"))
			assert.False(t, awfTestPolicyPermits(proxy, "copilot", "github-copilot/claude-sonnet-5"))
			assert.Equal(t, tc.wantOtherGPT, awfTestPolicyPermits(proxy, "copilot", "github-copilot/gpt-5.4"))
		})
	}
}

func TestModelPolicySlice_CompiledUnroutedEnvironmentIntersection(t *testing.T) {
	tests := []struct {
		name, allowed, envAllowed, blocked, envBlocked, provider, model string
		workflowSibling                                                 string
		wantAllowed                                                     []any
		importBlock                                                     bool
		want                                                            bool
	}{
		{name: "family narrowed to exact", allowed: "gpt-*", envAllowed: "gpt-5.4", provider: "copilot", model: "github-copilot/gpt-5.4", want: true},
		{name: "family remains narrowed", allowed: "gpt-*", envAllowed: "gpt-5.4", provider: "copilot", model: "gpt-5.6", want: false},
		{name: "case insensitive", allowed: "GPT-5", envAllowed: "gpt-5", provider: "copilot", model: "gpt-5", want: true},
		{name: "provider aliases", allowed: "copilot/GPT-*", envAllowed: "github/gpt-5.4", provider: "copilot", model: "github-copilot/gpt-5.4", want: true},
		{name: "gemini provider aliases", allowed: "google/gemini-*", envAllowed: "gemini/gemini-2.5", provider: "gemini", model: "google/gemini-2.5", want: true},
		{name: "provider narrows bare rule", allowed: "gpt-*", envAllowed: "openai/gpt-5.4", provider: "openai", model: "openai/gpt-5.4", want: true},
		{name: "provider does not widen", allowed: "gpt-*", envAllowed: "openai/gpt-5.4", provider: "copilot", model: "github-copilot/gpt-5.4"},
		{name: "provider glob does not widen", allowed: "gpt-*", envAllowed: "*/gpt-5.4", provider: "copilot", model: "openai/gpt-5.4"},
		{name: "disjoint namespaced model", allowed: "gpt-*", envAllowed: "claude-*", provider: "copilot", model: "github-copilot/gpt-5.4"},
		{name: "empty environment provider denies", allowed: "gpt-*", envAllowed: "/gpt-5.4", provider: "copilot", model: "github-copilot/gpt-5.4"},
		{name: "empty workflow provider denies", allowed: "/gpt-5.4", envAllowed: "gpt-*", provider: "copilot", model: "github-copilot/gpt-5.4"},
		{name: "empty environment provider with sibling denies", allowed: "gpt-*", workflowSibling: "claude-*", envAllowed: "/gpt-5.4,claude-sonnet-5", provider: "copilot", model: "github-copilot/gpt-5.4", wantAllowed: []any{"claude-sonnet-5"}},
		{name: "empty environment provider with sibling permits", allowed: "gpt-*", workflowSibling: "claude-*", envAllowed: "/gpt-5.4,claude-sonnet-5", provider: "copilot", model: "github-copilot/claude-sonnet-5", want: true, wantAllowed: []any{"claude-sonnet-5"}},
		{name: "empty workflow provider with sibling denies", allowed: "/gpt-5.4", workflowSibling: "claude-*", envAllowed: "gpt-*,claude-sonnet-5", provider: "copilot", model: "github-copilot/gpt-5.4", wantAllowed: []any{"claude-sonnet-5"}},
		{name: "empty workflow provider with sibling permits", allowed: "/gpt-5.4", workflowSibling: "claude-*", envAllowed: "gpt-*,claude-sonnet-5", provider: "copilot", model: "github-copilot/claude-sonnet-5", want: true, wantAllowed: []any{"claude-sonnet-5"}},
		{name: "partial block permits other", allowed: "gpt-*", envAllowed: "gpt-*", blocked: "gpt-5.4-mini", provider: "copilot", model: "gpt-5.4", want: true},
		{name: "partial block rejects", allowed: "gpt-*", envAllowed: "gpt-*", blocked: "gpt-5.4-mini", provider: "copilot", model: "gpt-5.4-mini"},
		{name: "unsupported block fails closed", allowed: "gpt-*", blocked: "gpt-5.?*", provider: "copilot", model: "gpt-5.4"},
		{name: "unsupported imported block fails closed", allowed: "gpt-*", blocked: "gpt-5.?*", importBlock: true, provider: "copilot", model: "gpt-5.4"},
		{name: "unsupported environment block fails closed", allowed: "gpt-*", envBlocked: "gpt-5.?*", provider: "copilot", model: "gpt-5.4"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(compilerenv.PolicyModelsAllowed, tc.envAllowed)
			t.Setenv(compilerenv.PolicyModelsBlocked, tc.envBlocked)
			dir := t.TempDir()
			policy := "models:\n  allowed: ['" + tc.allowed + "'"
			if tc.workflowSibling != "" {
				policy += ", '" + tc.workflowSibling + "'"
			}
			policy += "]\n"
			if tc.blocked != "" {
				if tc.importBlock {
					require.NoError(t, os.WriteFile(filepath.Join(dir, "block.md"), []byte("---\nmodels:\n  blocked: ['"+tc.blocked+"']\n---\n"), 0o600))
					policy = "imports: [block.md]\n" + policy
				} else {
					policy += "  blocked: ['" + tc.blocked + "']\n"
				}
			}
			source := "---\non: workflow_dispatch\npermissions:\n  contents: read\nengine: copilot\nmodel-routing: false\nnetwork:\n  allowed: [defaults]\nsandbox:\n  agent:\n    id: awf\n" + policy + "---\nReport a finding.\n"
			workflowPath := filepath.Join(dir, "workflow.md")
			require.NoError(t, os.WriteFile(workflowPath, []byte(source), 0o600))
			require.NoError(t, NewCompiler().CompileWorkflow(workflowPath))
			lock, err := os.ReadFile(filepath.Join(dir, "workflow.lock.yml"))
			require.NoError(t, err)
			proxy := agentAWFConfigFromLock(t, lock)["apiProxy"].(map[string]any)
			require.NotContains(t, proxy, "routing")
			assert.Equal(t, tc.want, awfTestPolicyPermits(proxy, tc.provider, tc.model))
			if tc.wantAllowed != nil {
				assert.Equal(t, tc.wantAllowed, proxy["allowedModels"])
			}
			if strings.Contains(tc.blocked+tc.envBlocked, "?") {
				assert.Contains(t, proxy["disallowedModels"], "gpt-5.?*")
				assert.Contains(t, proxy["disallowedModels"], "*")
				assert.False(t, awfTestPolicyPermits(proxy, "copilot", "github-copilot/claude-sonnet-5"))
			}
		})
	}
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
	assert.Positive(t, compiler.BatchReport().WarningCount)

	t.Run("warning survives a later memory error", func(t *testing.T) {
		path := filepath.Join(dir, "ledger.md")
		require.NoError(t, os.WriteFile(path, []byte(`---
on: workflow_dispatch
strict: false
engine: copilot
imports:
  - policy.md
checkout: false
tools:
  ledger:
    type: log
---
# Ledger
`), 0o600))
		c := NewCompiler()
		warnings := captureStderrOutput(t, func() {
			_, err := c.ParseWorkflowFile(path)
			require.ErrorContains(t, err, "tools.ledger requires the workflow repository checkout")
		})
		assert.Contains(t, warnings, "models.allowed must be an array")
		assert.Positive(t, c.BatchReport().WarningCount)
	})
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

func TestModelPolicySlice_PolicyErrorPrecedesAdaptive(t *testing.T) {
	const source = "---\non: workflow_dispatch\nengine: copilot\n---\nRun.\n"
	compiler := NewCompiler()
	path := filepath.Join(t.TempDir(), "workflow.md")
	parsed, err := compiler.parseFrontmatter(path, new(source))
	require.NoError(t, err)
	// Exercise semantic validation independently of the frontmatter schema.
	ctx := newWorkflowBuildContext(parsed)
	ctx.frontmatter.Frontmatter["models"] = "invalid"
	ctx.frontmatter.Frontmatter["model-routing"] = map[string]any{"adaptive": "invalid"}
	_, err = compiler.setupWorkflowBuildContext(ctx)
	require.ErrorContains(t, err, "models must be an object")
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
	assert.JSONEq(t, `{"providers":{"openai":{"models":{"custom-model":{"cost":{"input":2.5,"output":10}}}}}}`, stepEnv(t, lockJobs(t, lock)["activation"], "generate_aw_info")["GH_AW_INFO_MODEL_COSTS"].(string))
	assert.Contains(t, lock, `\"custom-model\":{\"cost\":{\"input\":2.5,\"output\":10}}`)
}
