//go:build !integration

package workflow

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/workflow/compilerenv"
	"github.com/stretchr/testify/require"
)

func TestDetectionModelOverridePrecedence(t *testing.T) {
	compiler := newJobBuilderCompiler()
	for _, engineID := range []string{"claude", "codex", "copilot"} {
		t.Run(engineID, func(t *testing.T) {
			suffix := strings.ToUpper(engineID)
			modelEnv := map[string]string{
				"claude":  "ANTHROPIC_MODEL",
				"codex":   "GH_AW_MODEL_DETECTION_CODEX",
				"copilot": "COPILOT_MODEL",
			}[engineID]
			for _, tc := range []struct {
				name           string
				mainModel      string
				detectionModel string
				compilerModel  string
				want           string
				wantCopilot    string
			}{
				{
					name: "runtime overrides before built-in alias",
					want: fmt.Sprintf("${{ vars.GH_AW_MODEL_DETECTION_%s || vars.GH_AW_DEFAULT_MODEL_%s || 'detection' }}", suffix, suffix),
				},
				{
					name:          "compile-time default remains explicit",
					compilerModel: "compile-model",
					want:          "compile-model",
				},
				{
					name:          "main model before defaults only off Copilot inference",
					mainModel:     "main-model",
					compilerModel: "compile-model",
					want:          "main-model",
					wantCopilot:   "compile-model",
				},
				{
					name:           "detection model before inherited model",
					mainModel:      "main-model",
					detectionModel: "detection-model",
					compilerModel:  "compile-model",
					want:           "detection-model",
				},
				{
					name:           "explicit expression is preserved",
					detectionModel: "${{ inputs.model }}",
					want:           "${{ inputs.model }}",
				},
			} {
				t.Run(tc.name, func(t *testing.T) {
					t.Setenv(compilerenv.DefaultDetectionModel, tc.compilerModel)
					data := &WorkflowData{
						Model:  tc.mainModel,
						Engine: &EngineConfig{ID: engineID},
						SafeOutputs: &SafeOutputsConfig{
							ThreatDetection: &ThreatDetectionConfig{Model: tc.detectionModel},
						},
					}
					for name, build := range map[string]func(*WorkflowData) []string{

						"external": compiler.buildExternalDetectorExecutionStep,
					} {
						t.Run(name, func(t *testing.T) {
							steps := strings.Join(build(data), "")
							want := tc.want
							if engineID == "copilot" && tc.wantCopilot != "" {
								want = tc.wantCopilot
							}
							require.Equal(t, want, detectorEnv(t, steps)[modelEnv])
							require.NotContains(t, steps, "--model ${{", "model expressions must stay in step env, not shell source")
						})
					}
				})
			}
		})
	}
}

func TestCompiledDetectionModelOverrides(t *testing.T) {
	t.Setenv(compilerenv.DefaultDetectionModel, "")
	for _, engineID := range []string{"claude", "codex", "copilot"} {
		for _, external := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/external=%t", engineID, external), func(t *testing.T) {
				workflowPath := filepath.Join(t.TempDir(), "detection-model.md")
				source := fmt.Sprintf("---\non: workflow_dispatch\nengine: %s\nsafe-outputs:\n  create-issue:\nfeatures:\n  gh-aw-detection: %t\n---\nReport a finding.\n", engineID, external)
				require.NoError(t, os.WriteFile(workflowPath, []byte(source), 0644))
				require.NoError(t, NewCompiler().CompileWorkflow(workflowPath))
				lock, err := os.ReadFile(stringutil.MarkdownToLockFile(workflowPath))
				require.NoError(t, err)
				detection := extractJobSection(string(lock), "detection")
				require.NotEmpty(t, detection)
				suffix := strings.ToUpper(engineID)
				require.Contains(t, detection, fmt.Sprintf("${{ vars.GH_AW_MODEL_DETECTION_%s || vars.GH_AW_DEFAULT_MODEL_%s || 'detection' }}", suffix, suffix))
				require.Contains(t, detection, "continue-on-error: true", "the intentional default failure policy must not change")
			})
		}
	}
}

func TestCompiledDetectionAutoAndCatalogDisabledEnv(t *testing.T) {
	cases := []struct {
		name                string
		frontmatter         string
		compilerModel       string
		wantContains        []string
		wantBundledContains []string
		wantNotContain      []string
	}{
		{
			name:           "explicit-auto",
			frontmatter:    "engine: copilot\nsafe-outputs:\n  create-issue:\n  threat-detection:\n    model: auto",
			wantContains:   []string{"AWF_REFLECT_ENABLED: \"1\"", "GH_AW_PHASE: \"detection\"", "COPILOT_MODEL: \"auto\"\n"},
			wantNotContain: []string{"GH_AW_MODEL_CATALOG: \"false\""},
		},
		{
			name:           "main-auto-uses-detection-default",
			frontmatter:    "model-routing: false\nengine:\n  id: copilot\n  model: auto\nsafe-outputs:\n  create-issue:",
			wantContains:   []string{"AWF_REFLECT_ENABLED: \"1\"", "GH_AW_PHASE: \"detection\"", "COPILOT_MODEL: ${{ vars.GH_AW_MODEL_DETECTION_COPILOT || vars.GH_AW_DEFAULT_MODEL_COPILOT || 'detection' }}\n"},
			wantNotContain: []string{"GH_AW_MODEL_CATALOG: \"false\"", "COPILOT_MODEL: \"auto\""},
		},
		{
			name:         "model-catalog-false",
			frontmatter:  "engine:\n  id: copilot\n  model-catalog: false\nsafe-outputs:\n  create-issue:",
			wantContains: []string{"GH_AW_MODEL_CATALOG: \"false\""},
		},
		{
			name:         "explicit-detector-catalog-opt-out",
			frontmatter:  "engine: copilot\nsafe-outputs:\n  create-issue:\n  threat-detection:\n    engine:\n      id: copilot\n      model-catalog: false\n    model: auto",
			wantContains: []string{"GH_AW_MODEL_CATALOG: \"false\"", "COPILOT_MODEL: \"auto\"\n"},
		},
		{
			name:           "explicit-detector-catalog-opt-in",
			frontmatter:    "engine:\n  id: copilot\n  model-catalog: false\nsafe-outputs:\n  create-issue:\n  threat-detection:\n    engine:\n      id: copilot\n      model-catalog: true\n    model: auto",
			wantContains:   []string{"COPILOT_MODEL: \"auto\"\n"},
			wantNotContain: []string{"GH_AW_MODEL_CATALOG: \"false\""},
		},
		{
			name:           "codex-copilot-auto-keeps-github-provider",
			frontmatter:    "model-routing: false\nengine:\n  id: codex\n  model: copilot/auto\nsafe-outputs:\n  create-issue:\n  threat-detection:\n    engine: codex\n    model: copilot/auto",
			wantContains:   []string{"AWF_REFLECT_ENABLED: \"1\"", "GH_AW_PHASE: \"detection\"", "GH_AW_LLM_PROVIDER: \"github\"\n", "GH_AW_MODEL_DETECTION_CODEX: \"auto\"\n"},
			wantNotContain: []string{"GH_AW_LLM_PROVIDER: \"openai\""},
		},
		{
			name: "codex-explicit-github-provider-wins-over-azure-oidc-inference",
			frontmatter: `engine: codex
safe-outputs:
  create-issue:
  threat-detection:
    model: copilot/auto
    engine:
      id: codex
      model-provider: github
      auth:
        type: github-oidc
        provider: azure
        azure-tenant-id: tenant
        azure-client-id: client`,
			wantContains:   []string{"GH_AW_LLM_PROVIDER: \"github\"\n", "GH_AW_MODEL_DETECTION_CODEX: \"auto\"\n"},
			wantNotContain: []string{"GH_AW_LLM_PROVIDER: \"openai\"", "GH_AW_CODEX_OIDC_AUTH: \"azure\""},
		},
		{
			name:                "implicit-detector-keeps-catalog-opt-out",
			frontmatter:         "engine:\n  id: claude\n  model-provider: github\n  model-catalog: false\nsafe-outputs:\n  create-issue:\n  threat-detection:\n    model: auto",
			wantContains:        []string{"GH_AW_MODEL_CATALOG: \"false\"", "COPILOT_MODEL: \"auto\"\n"},
			wantBundledContains: []string{"GH_AW_MODEL_CATALOG: \"false\"", "ANTHROPIC_MODEL: \"auto\"\n"},
		},
		{
			name:           "empty-detector-expression-uses-lightweight-fallback",
			frontmatter:    "engine: copilot\nsafe-outputs:\n  create-issue:\n  threat-detection:\n    model: ${{ inputs.detector_model }}",
			wantContains:   []string{"GH_AW_MODEL_FALLBACK: ${{ vars.GH_AW_MODEL_DETECTION_COPILOT || vars.GH_AW_DEFAULT_MODEL_COPILOT || 'detection' }}"},
			wantNotContain: []string{"GH_AW_MODEL_FALLBACK: ${{ vars.GH_AW_MODEL_DETECTION_COPILOT || vars.GH_AW_DEFAULT_MODEL_COPILOT || 'auto' }}"},
		},
		{
			name:          "empty-detector-expression-keeps-runtime-overrides",
			frontmatter:   "engine: copilot\nsafe-outputs:\n  create-issue:\n  threat-detection:\n    model: ${{ inputs.detector_model }}",
			compilerModel: "compile-model",
			wantContains:  []string{"GH_AW_MODEL_FALLBACK: ${{ vars.GH_AW_MODEL_DETECTION_COPILOT || vars.GH_AW_DEFAULT_MODEL_COPILOT || 'compile-model' }}"},
		},
	}
	for _, tc := range cases {
		for _, external := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/external=%t", tc.name, external), func(t *testing.T) {
				t.Setenv(compilerenv.DefaultDetectionModel, tc.compilerModel)
				source := fmt.Sprintf("---\non: workflow_dispatch\n%s\nfeatures:\n  gh-aw-detection: %t\n---\nReport a finding.\n", tc.frontmatter, external)
				lock := compileWorkflowAndReadLock(t, source)
				detection := extractJobSection(lock, "detection")
				wants := tc.wantContains
				if tc.wantBundledContains != nil {
					wants = tc.wantBundledContains
				}
				for _, want := range wants {
					require.Contains(t, detection, want)
				}
				for _, forbidden := range tc.wantNotContain {
					require.NotContains(t, detection, forbidden)
				}
			})
		}
	}
}

// A pinned main model must not set the cost of detection on Copilot inference, but it
// stays wherever the `detection` alias may not resolve.
func TestCompiledDetectionModelWithPinnedMainModel(t *testing.T) {
	const (
		claudeDefault  = "ANTHROPIC_MODEL: ${{ vars.GH_AW_MODEL_DETECTION_CLAUDE || vars.GH_AW_DEFAULT_MODEL_CLAUDE || 'detection' }}"
		codexDefault   = "GH_AW_MODEL_DETECTION_CODEX: ${{ vars.GH_AW_MODEL_DETECTION_CODEX || vars.GH_AW_DEFAULT_MODEL_CODEX || 'detection' }}"
		piDefault      = "GH_AW_PI_MODEL: ${{ vars.GH_AW_MODEL_DETECTION_PI || vars.GH_AW_DEFAULT_MODEL_PI || 'detection' }}"
		copilotDefault = "COPILOT_MODEL: ${{ vars.GH_AW_MODEL_DETECTION_COPILOT || vars.GH_AW_DEFAULT_MODEL_COPILOT || 'detection' }}"
		githubProvider = `GH_AW_LLM_PROVIDER: "github"`
	)
	for _, tc := range []struct {
		name, frontmatter, detection string
		want, forbidden              []string
	}{
		{
			name:        "codex keeps the provider its copilot/ model selected",
			frontmatter: "engine: codex\nmodel: copilot/gpt-6-astra",
			want:        []string{codexDefault, githubProvider}, forbidden: []string{"gpt-6-astra", "secrets.OPENAI_API_KEY"},
		},
		{
			name:        "claude detector keeps the provider of a pi main model",
			frontmatter: "engine: pi\nmodel: copilot/claude-opus-5.5", detection: "    engine: claude\n",
			want: []string{claudeDefault, githubProvider}, forbidden: []string{"claude-opus-5.5", "secrets.ANTHROPIC_API_KEY"},
		},
		{
			name:        "pi config without model metadata",
			frontmatter: "engine:\n  id: pi\n  config: '{\"mcp\":{\"exposure\":\"direct\"}}'\nmodel: copilot/gpt-6-sol",
			want:        []string{piDefault, githubProvider}, forbidden: []string{"gpt-6-sol"},
		},
		{
			name:        "pi config with metadata for the pinned model",
			frontmatter: "engine:\n  id: pi\n  config: '{\"model\":{\"api\":\"openai-responses\"}}'\nmodel: copilot/gpt-6-sol",
			want:        []string{`GH_AW_PI_MODEL: "copilot/gpt-6-sol"`},
		},
		{
			name:        "native inference",
			frontmatter: "engine: claude\nmodel: claude-opus-5-5",
			want:        []string{`ANTHROPIC_MODEL: "claude-opus-5-5"`, `GH_AW_LLM_PROVIDER: "anthropic"`},
		},
		{
			name:        "disabled catalogue",
			frontmatter: "engine:\n  id: copilot\n  model-catalog: false\nmodel: gpt-6-sol",
			want:        []string{`COPILOT_MODEL: "gpt-6-sol"`},
		},
		{
			name:        "catalogue disabled through engine env",
			frontmatter: "engine:\n  id: copilot\n  env:\n    GH_AW_MODEL_CATALOG: 'false'\nmodel: gpt-6-sol",
			want:        []string{`COPILOT_MODEL: "gpt-6-sol"`},
		},
		{
			name:        "catalogue disabled through detector env",
			frontmatter: "engine: copilot\nmodel: gpt-6-sol", detection: "    engine:\n      id: copilot\n      env:\n        GH_AW_MODEL_CATALOG: 'false'\n",
			want: []string{`COPILOT_MODEL: "gpt-6-sol"`},
		},
		{
			name:        "catalogue disabled through workflow env",
			frontmatter: "env:\n  GH_AW_MODEL_CATALOG: 'false'\nengine: copilot\nmodel: gpt-6-sol",
			want:        []string{`COPILOT_MODEL: "gpt-6-sol"`},
		},
		{
			name:        "catalogue disabled with whitespace",
			frontmatter: "engine:\n  id: copilot\n  env:\n    GH_AW_MODEL_CATALOG: ' false '\nmodel: gpt-6-sol",
			want:        []string{`COPILOT_MODEL: "gpt-6-sol"`},
		},
		{
			name:        "catalogue expression may disable aliases",
			frontmatter: "env:\n  GH_AW_MODEL_CATALOG: '${{ vars.CATALOG_ENABLED }}'\nengine: copilot\nmodel: gpt-6-sol",
			want:        []string{`COPILOT_MODEL: "gpt-6-sol"`},
		},
		{
			name:        "detector enables catalogue over engine override",
			frontmatter: "engine:\n  id: copilot\n  env:\n    GH_AW_MODEL_CATALOG: 'false'\nmodel: gpt-6-sol",
			detection:   "    engine:\n      id: copilot\n      env:\n        GH_AW_MODEL_CATALOG: 'true'\n",
			want:        []string{copilotDefault},
		},
		{
			name:        "detector enables catalogue over workflow fallback",
			frontmatter: "env:\n  GH_AW_MODEL_CATALOG: 'false'\nengine: copilot\nmodel: gpt-6-sol",
			detection:   "    engine:\n      id: copilot\n      env:\n        GH_AW_MODEL_CATALOG: 'true'\n",
			want:        []string{copilotDefault},
		},
		{
			name:        "detector catalogue expression overrides engine setting",
			frontmatter: "engine:\n  id: copilot\n  env:\n    GH_AW_MODEL_CATALOG: 'true'\nmodel: gpt-6-sol",
			detection:   "    engine:\n      id: copilot\n      env:\n        GH_AW_MODEL_CATALOG: '${{ vars.CATALOG_ENABLED }}'\n",
			want:        []string{`COPILOT_MODEL: "gpt-6-sol"`},
		},
		{
			name:        "custom API target",
			frontmatter: "engine:\n  id: copilot\n  api-target: api.acme.ghe.com\nmodel: gpt-6-sol",
			want:        []string{`COPILOT_MODEL: "gpt-6-sol"`},
		},
		{
			name:        "BYOK endpoint in engine env",
			frontmatter: "engine:\n  id: copilot\n  env:\n    COPILOT_PROVIDER_BASE_URL: https://llm.example.com/v1\nmodel: deployment",
			want:        []string{`COPILOT_MODEL: "deployment"`},
		},
		{
			name:        "BYOK endpoint in workflow env",
			frontmatter: "env:\n  COPILOT_PROVIDER_BASE_URL: https://llm.example.com/v1\nengine: copilot\nmodel: deployment",
			want:        []string{`COPILOT_MODEL: "deployment"`},
		},
		{
			name:        "detector clears engine BYOK endpoint",
			frontmatter: "engine:\n  id: copilot\n  env:\n    COPILOT_PROVIDER_BASE_URL: https://llm.example.com/v1\nmodel: gpt-6-sol",
			detection:   "    engine:\n      id: copilot\n      env:\n        COPILOT_PROVIDER_BASE_URL: ''\n",
			want:        []string{copilotDefault},
		},
		{
			name:        "detector clears workflow BYOK endpoint",
			frontmatter: "env:\n  COPILOT_PROVIDER_BASE_URL: https://llm.example.com/v1\nengine: copilot\nmodel: gpt-6-sol",
			detection:   "    engine:\n      id: copilot\n      env:\n        COPILOT_PROVIDER_BASE_URL: ''\n",
			want:        []string{copilotDefault},
		},
		{
			name:        "detector sets BYOK endpoint",
			frontmatter: "engine: copilot\nmodel: deployment",
			detection:   "    engine:\n      id: copilot\n      env:\n        COPILOT_PROVIDER_BASE_URL: https://llm.example.com/v1\n",
			want:        []string{`COPILOT_MODEL: "deployment"`},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(compilerenv.DefaultDetectionModel, "")
			lock := compileWorkflowAndReadLock(t, "---\non: workflow_dispatch\n"+tc.frontmatter+"\nsafe-outputs:\n  create-issue:\n  threat-detection:\n    enabled: true\n"+tc.detection+"---\nReport a finding.\n")
			detection := extractJobSection(lock, "detection")
			for _, want := range tc.want {
				require.Contains(t, detection, want)
			}

			for _, forbidden := range tc.forbidden {
				require.NotContains(t, detection, forbidden)
			}
		})
	}
}

func TestMalformedPiDetectorConfigReturnsValidationError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "malformed-pi.md")
	source := "---\non: workflow_dispatch\nengine: pi\nmodel: copilot/gpt-6-sol\nsafe-outputs:\n  create-issue:\n  threat-detection:\n    engine:\n      id: pi\n      config: '{'\n---\nReport a finding.\n"
	require.NoError(t, os.WriteFile(path, []byte(source), 0644))
	err := NewCompiler().CompileWorkflow(path)
	require.ErrorContains(t, err, "safe-outputs.threat-detection")
	require.ErrorContains(t, err, "JSON")
}
